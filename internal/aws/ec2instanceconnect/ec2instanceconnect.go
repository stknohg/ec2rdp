// Package ec2instanceconnect implements the EC2 Instance Connect Endpoint (EICE) tunnel natively.
//
// The protocol (wss://<endpoint-dns-name>/openTunnel with a SigV4 presigned query string, raw TCP
// bytes carried in binary WebSocket messages) follows the behaviour of the AWS CLI
// "ec2-instance-connect open-tunnel" command. Credentials never leave the process.
package ec2instanceconnect

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/coder/websocket"
)

const (
	// signingName is the SigV4 service name.
	signingName = "ec2-instance-connect"
	// presignExpires is the lifetime of the presigned URL (the same as the AWS CLI).
	presignExpires = 60 * time.Second
	// MaxTunnelDuration is the longest duration accepted by the service.
	MaxTunnelDuration = 3600 * time.Second
	// DefaultMaxTunnelDuration is the duration used when none is specified (the AWS CLI documents 3600 seconds).
	DefaultMaxTunnelDuration = MaxTunnelDuration

	userAgent    = "ec2rdp"
	dialTimeout  = 30 * time.Second
	closeTimeout = 5 * time.Second
)

// emptyPayloadHash is the SHA-256 of an empty body.
var emptyPayloadHash = func() string {
	h := sha256.Sum256(nil)
	return hex.EncodeToString(h[:])
}()

// TunnelParams describes the tunnel target.
type TunnelParams struct {
	EndpointId       string
	EndpointDnsName  string
	PrivateIpAddress string
	RemotePort       int
	// MaxTunnelDuration is the maximum duration of one tunnel connection (1s to 3600s). Zero omits the parameter.
	MaxTunnelDuration time.Duration
}

func (p TunnelParams) validate() error {
	switch {
	case p.EndpointId == "":
		return errors.New("endpoint id is required")
	case p.EndpointDnsName == "":
		return errors.New("endpoint dns name is required")
	case p.PrivateIpAddress == "":
		return errors.New("private ip address is required")
	case p.RemotePort < 1 || p.RemotePort > 65535:
		return fmt.Errorf("invalid remote port %d", p.RemotePort)
	case p.MaxTunnelDuration < 0 || p.MaxTunnelDuration > MaxTunnelDuration:
		return fmt.Errorf("max tunnel duration must be between 1s and %v", MaxTunnelDuration)
	}
	return nil
}

// PresignOpenTunnelURL builds a SigV4 presigned wss URL for the openTunnel API.
// The result contains the signature and the session token, so it must never be logged.
func PresignOpenTunnelURL(ctx context.Context, creds aws.CredentialsProvider, region string, p TunnelParams, now time.Time) (string, error) {
	if creds == nil {
		return "", errors.New("credentials provider is not configured")
	}
	if err := p.validate(); err != nil {
		return "", err
	}
	credential, err := creds.Retrieve(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to retrieve AWS credentials: %w", err)
	}
	q := url.Values{}
	q.Set("instanceConnectEndpointId", p.EndpointId)
	q.Set("remotePort", strconv.Itoa(p.RemotePort))
	q.Set("privateIpAddress", p.PrivateIpAddress)
	if p.MaxTunnelDuration > 0 {
		q.Set("maxTunnelDuration", strconv.Itoa(int(p.MaxTunnelDuration/time.Second)))
	}
	q.Set("X-Amz-Expires", strconv.Itoa(int(presignExpires/time.Second)))
	u := url.URL{Scheme: "https", Host: p.EndpointDnsName, Path: "/openTunnel", RawQuery: q.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	signed, _, err := v4.NewSigner().PresignHTTP(ctx, credential, req, emptyPayloadHash, signingName, region, now)
	if err != nil {
		return "", fmt.Errorf("failed to presign request: %w", err)
	}
	su, err := url.Parse(signed)
	if err != nil {
		return "", err
	}
	su.Scheme = "wss"
	return su.String(), nil
}

type options struct {
	onError func(error)
	// endpointOverride (tests only) replaces the scheme and host of the dial URL, e.g. "ws://127.0.0.1:1234".
	endpointOverride string
	now              func() time.Time
}

// Option customizes Open and Check.
type Option func(*options)

// OnError sets a callback for errors of individual connections. It may be called concurrently.
func OnError(f func(error)) Option {
	return func(o *options) { o.onError = f }
}

func withEndpointOverride(base string) Option {
	return func(o *options) { o.endpointOverride = base }
}

func newOptions(opts []Option) options {
	o := options{now: time.Now}
	for _, f := range opts {
		f(&o)
	}
	return o
}

// dial presigns a fresh URL and opens a WebSocket to the endpoint.
func dial(ctx context.Context, cfg aws.Config, p TunnelParams, o options) (*websocket.Conn, error) {
	signed, err := PresignOpenTunnelURL(ctx, cfg.Credentials, cfg.Region, p, o.now())
	if err != nil {
		return nil, err
	}
	target := signed
	if o.endpointOverride != "" {
		base, err := url.Parse(o.endpointOverride)
		if err != nil {
			return nil, err
		}
		su, err := url.Parse(signed)
		if err != nil {
			return nil, err
		}
		su.Scheme, su.Host = base.Scheme, base.Host
		target = su.String()
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	c, resp, err := websocket.Dial(dctx, target, &websocket.DialOptions{
		HTTPHeader: http.Header{"User-Agent": []string{userAgent}},
	})
	if err != nil {
		return nil, sanitizeDialError(err, resp, p.EndpointDnsName)
	}
	// RDP traffic may produce large messages; do not limit them.
	c.SetReadLimit(-1)
	return c, nil
}

// sanitizeDialError removes the presigned URL (signature, session token) from dial errors.
func sanitizeDialError(err error, resp *http.Response, host string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = fmt.Errorf("%s %s: %w", ue.Op, host, ue.Err)
	}
	if resp != nil {
		msg := fmt.Sprintf("websocket handshake failed (HTTP %d)", resp.StatusCode)
		if resp.Body != nil {
			if b, _ := io.ReadAll(io.LimitReader(resp.Body, 512)); len(b) > 0 {
				msg += ": " + string(b)
			}
		}
		return errors.New(msg)
	}
	return err
}

// Check performs a preflight: it presigns, opens a WebSocket once and closes it normally, so that
// credential, permission and endpoint errors are reported before the RDP client is launched.
// Note that this briefly opens a TCP connection from the endpoint to the remote port.
func Check(ctx context.Context, cfg aws.Config, p TunnelParams, opts ...Option) error {
	c, err := dial(ctx, cfg, p, newOptions(opts))
	if err != nil {
		return err
	}
	c.Close(websocket.StatusNormalClosure, "")
	return nil
}

// Tunnel forwards every TCP connection accepted by a local listener through the endpoint.
type Tunnel struct {
	cfg      aws.Config
	params   TunnelParams
	opts     options
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu     sync.Mutex
	conns  map[io.Closer]struct{}
	closed bool

	closeOnce sync.Once
	closeErr  error
}

// Open starts forwarding connections accepted by listener. The Tunnel owns the listener and closes it on Close.
func Open(ctx context.Context, cfg aws.Config, p TunnelParams, listener net.Listener, opts ...Option) (*Tunnel, error) {
	if listener == nil {
		return nil, errors.New("listener is required")
	}
	if cfg.Credentials == nil {
		return nil, errors.New("credentials provider is not configured")
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithCancel(ctx)
	t := &Tunnel{
		cfg: cfg, params: p, opts: newOptions(opts), listener: listener,
		ctx: tctx, cancel: cancel, conns: map[io.Closer]struct{}{},
	}
	t.wg.Add(1)
	go t.acceptLoop()
	return t, nil
}

func (t *Tunnel) report(err error) {
	if err == nil || t.ctx.Err() != nil || t.opts.onError == nil {
		return
	}
	t.opts.onError(err)
}

func (t *Tunnel) acceptLoop() {
	defer t.wg.Done()
	for {
		conn, err := t.listener.Accept()
		if err != nil {
			if t.ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
				t.report(fmt.Errorf("accept failed: %w", err))
			}
			return
		}
		if !t.track(conn) {
			conn.Close()
			return
		}
		t.wg.Add(1)
		go t.handle(conn)
	}
}

// track registers a closer; it returns false when the tunnel is already closed.
func (t *Tunnel) track(c io.Closer) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.conns[c] = struct{}{}
	return true
}

func (t *Tunnel) untrack(c io.Closer) {
	t.mu.Lock()
	delete(t.conns, c)
	t.mu.Unlock()
}

func (t *Tunnel) handle(local net.Conn) {
	defer t.wg.Done()
	defer t.untrack(local)
	defer local.Close()

	ws, err := dial(t.ctx, t.cfg, t.params, t.opts)
	if err != nil {
		t.report(fmt.Errorf("failed to open tunnel connection: %w", err))
		return
	}
	remote := websocket.NetConn(t.ctx, ws, websocket.MessageBinary)
	if !t.track(remote) {
		remote.Close()
		return
	}
	defer t.untrack(remote)
	defer remote.Close()

	done := make(chan struct{}, 2)
	pipe := func(dst io.Writer, src io.Reader) {
		io.Copy(dst, src)
		done <- struct{}{}
	}
	go pipe(remote, local)
	go pipe(local, remote)
	// when either side ends, close both so that the other copy returns.
	<-done
	local.Close()
	remote.Close()
	<-done
}

// Close stops accepting, closes active connections and waits for all goroutines. It is idempotent.
func (t *Tunnel) Close() error {
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		conns := make([]io.Closer, 0, len(t.conns))
		for c := range t.conns {
			conns = append(conns, c)
		}
		t.mu.Unlock()

		t.cancel()
		if err := t.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.closeErr = err
		}
		for _, c := range conns {
			c.Close()
		}
		t.wg.Wait()
	})
	return t.closeErr
}
