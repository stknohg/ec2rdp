package ec2instanceconnect

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/coder/websocket"
)

var testParams = TunnelParams{
	EndpointId:        "eice-0123456789abcdef0",
	EndpointDnsName:   "eice-0123456789abcdef0.abcdefgh.ec2-instance-connect-endpoint.ap-northeast-1.amazonaws.com",
	PrivateIpAddress:  "10.0.1.5",
	RemotePort:        3389,
	MaxTunnelDuration: 3600 * time.Second,
}

func TestPresignOpenTunnelURL(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	creds := credentials.NewStaticCredentialsProvider("AKIAEXAMPLE", "secret", "session-token")
	got, err := PresignOpenTunnelURL(context.Background(), creds, "ap-northeast-1", testParams, now)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "wss" || u.Host != testParams.EndpointDnsName || u.Path != "/openTunnel" {
		t.Errorf("unexpected url: %v://%v%v", u.Scheme, u.Host, u.Path)
	}
	q := u.Query()
	want := map[string]string{
		"instanceConnectEndpointId": testParams.EndpointId,
		"remotePort":                "3389",
		"privateIpAddress":          "10.0.1.5",
		"maxTunnelDuration":         "3600",
		"X-Amz-Algorithm":           "AWS4-HMAC-SHA256",
		"X-Amz-Expires":             "60",
		"X-Amz-Date":                "20260102T030405Z",
		"X-Amz-Security-Token":      "session-token",
		"X-Amz-SignedHeaders":       "host",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if c := q.Get("X-Amz-Credential"); !strings.HasPrefix(c, "AKIAEXAMPLE/20260102/ap-northeast-1/ec2-instance-connect/aws4_request") {
		t.Errorf("unexpected credential scope %q", c)
	}
	if q.Get("X-Amz-Signature") == "" {
		t.Error("signature is missing")
	}
}

func TestPresignWithoutSessionTokenAndDuration(t *testing.T) {
	p := testParams
	p.MaxTunnelDuration = 0
	creds := credentials.NewStaticCredentialsProvider("AKIAEXAMPLE", "secret", "")
	got, err := PresignOpenTunnelURL(context.Background(), creds, "us-east-1", p, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	q := mustQuery(t, got)
	if q.Has("X-Amz-Security-Token") || q.Has("maxTunnelDuration") {
		t.Errorf("unexpected params: %v", q)
	}
}

func TestPresignErrors(t *testing.T) {
	creds := credentials.NewStaticCredentialsProvider("a", "b", "")
	bad := testParams
	bad.MaxTunnelDuration = 2 * time.Hour
	if _, err := PresignOpenTunnelURL(context.Background(), creds, "us-east-1", bad, time.Now()); err == nil {
		t.Error("expected error for duration")
	}
	failing := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{}, errors.New("boom")
	})
	if _, err := PresignOpenTunnelURL(context.Background(), failing, "us-east-1", testParams, time.Now()); err == nil {
		t.Error("expected retrieve error")
	}
}

func mustQuery(t *testing.T, s string) url.Values {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// echoServer runs a WebSocket server that echoes binary messages and records the request queries.
func echoServer(t *testing.T) (*httptest.Server, *[]url.Values, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query())
		mu.Unlock()
		if r.URL.Path != "/openTunnel" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		nc := websocket.NetConn(r.Context(), c, websocket.MessageBinary)
		io.Copy(nc, nc)
	}))
	t.Cleanup(srv.Close)
	return srv, &queries, &mu
}

func testConfig() aws.Config {
	return aws.Config{
		Region:      "ap-northeast-1",
		Credentials: credentials.NewStaticCredentialsProvider("AKIAEXAMPLE", "secret", "token"),
	}
}

func wsBase(srv *httptest.Server) string { return "ws" + strings.TrimPrefix(srv.URL, "http") }

func TestTunnelEchoAndClose(t *testing.T) {
	srv, queries, mu := echoServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	tun, err := Open(context.Background(), testConfig(), testParams, ln,
		withEndpointOverride(wsBase(srv)), OnError(func(e error) { errs <- e }))
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ { // two connections: each presigns a fresh URL
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		msg := []byte(strings.Repeat("x", 100000)) // larger than the default websocket read limit
		go c.Write(msg)
		buf := make([]byte, len(msg))
		if _, err := io.ReadFull(c, buf); err != nil {
			t.Fatalf("read: %v", err)
		}
		if string(buf) != string(msg) {
			t.Fatal("echo mismatch")
		}
		c.Close()
	}

	mu.Lock()
	if len(*queries) != 2 {
		t.Errorf("expected 2 websocket handshakes, got %d", len(*queries))
	} else if (*queries)[0].Get("X-Amz-Signature") == "" || (*queries)[0].Get("remotePort") != "3389" {
		t.Errorf("unexpected query %v", (*queries)[0])
	}
	mu.Unlock()

	// keep one connection open while closing the tunnel.
	open, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	open.Write([]byte("hi"))
	open.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(open, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}

	closed := make(chan error, 1)
	go func() { closed <- tun.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Errorf("close: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close hung")
	}
	if err := tun.Close(); err != nil { // idempotent
		t.Errorf("second close: %v", err)
	}
	select {
	case e := <-errs:
		t.Errorf("unexpected error: %v", e)
	default:
	}
}

func TestTunnelOnErrorWhenCredentialsFail(t *testing.T) {
	srv, _, _ := echoServer(t)
	cfg := testConfig()
	calls := 0
	cfg.Credentials = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		calls++
		if calls == 1 { // Open does not retrieve; the first connection fails.
			return aws.Credentials{}, errors.New("mfa token expired")
		}
		return aws.Credentials{AccessKeyID: "a", SecretAccessKey: "b"}, nil
	})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	errs := make(chan error, 1)
	tun, err := Open(context.Background(), cfg, testParams, ln,
		withEndpointOverride(wsBase(srv)), OnError(func(e error) {
			select {
			case errs <- e:
			default:
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case e := <-errs:
		if !strings.Contains(e.Error(), "mfa token expired") {
			t.Errorf("unexpected error: %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnError was not called")
	}
}

func TestCheck(t *testing.T) {
	srv, _, _ := echoServer(t)
	if err := Check(context.Background(), testConfig(), testParams, withEndpointOverride(wsBase(srv))); err != nil {
		t.Fatal(err)
	}
	// a rejected handshake is reported without leaking the signed URL.
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not authorized", http.StatusForbidden)
	}))
	defer deny.Close()
	err := Check(context.Background(), testConfig(), testParams, withEndpointOverride(wsBase(deny)))
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "X-Amz-Signature") {
		t.Fatalf("unexpected error: %v", err)
	}
	// connection failure must not contain the signature either.
	deny.Close()
	err = Check(context.Background(), testConfig(), testParams, withEndpointOverride(wsBase(deny)))
	if err == nil || strings.Contains(err.Error(), "X-Amz-") {
		t.Fatalf("unexpected error: %v", err)
	}
}
