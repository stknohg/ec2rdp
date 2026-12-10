//go:build windows

package connector

import (
	"net"
	"os"
	"testing"
	"time"
)

// openLoopbackConn creates an ESTABLISHED loopback TCP connection within this process.
func openLoopbackConn(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
}

func TestHasEstablishedTCP(t *testing.T) {
	openLoopbackConn(t)
	ok, err := hasEstablishedTCP(uint32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("expected an established TCP connection for the current process")
	}
}

func TestWaitForEstablishedTCP_Established(t *testing.T) {
	openLoopbackConn(t)
	exited := make(chan struct{})
	if !waitForEstablishedTCP(uint32(os.Getpid()), exited, 5*time.Second, 50*time.Millisecond) {
		t.Error("expected true while a connection is open")
	}
}

func TestWaitForEstablishedTCP_Exited(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	start := time.Now()
	if waitForEstablishedTCP(0, exited, 10*time.Second, 50*time.Millisecond) {
		t.Error("expected false when exited is closed")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("returned too slowly: %v", d)
	}
}

func TestWaitForEstablishedTCP_Timeout(t *testing.T) {
	exited := make(chan struct{})
	start := time.Now()
	if waitForEstablishedTCP(0, exited, 300*time.Millisecond, 50*time.Millisecond) {
		t.Error("expected false on timeout")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("returned too slowly: %v", d)
	}
}
