package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/lamlam86/recon_console/agent"
	"github.com/lamlam86/recon_console/config"
)

func TestShutdownContextPreservesNamedCause(t *testing.T) {
	signalCtx, signalCancel := context.WithCancel(context.Background())
	ctx, shutdown := shutdownContext(signalCtx)
	defer shutdown(nil)
	signalCancel()
	<-ctx.Done()
	if code, _, _, ok := agent.AbortReason(ctx); !ok || code != "shutdown" {
		t.Fatalf("code=%q ok=%v, want shutdown", code, ok)
	}
}

func TestShutdownHTTPServerForceClosesStalledRequest(t *testing.T) {
	handlerStarted := make(chan struct{})
	handlerDone := make(chan struct{})
	httpSrv := &http.Server{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(handlerStarted)
		_, _ = io.Copy(io.Discard, r.Body)
		close(handlerDone)
	})}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- httpSrv.Serve(listener) }()

	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 100\r\n\r\nx"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("partial-body request did not reach the handler")
	}

	shutdownCtx, cancel := context.WithCancel(context.Background())
	cancel()
	shutdownDone := make(chan struct{})
	go func() {
		shutdownHTTPServer(httpSrv, shutdownCtx)
		close(shutdownDone)
	}()
	select {
	case <-shutdownDone:
	case <-time.After(time.Second):
		t.Fatal("HTTP shutdown remained blocked on the partial request body")
	}
	select {
	case <-handlerDone:
	case <-time.After(time.Second):
		t.Fatal("forced HTTP close did not release the stalled handler")
	}
	if err := <-serveDone; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("Serve returned %v, want http.ErrServerClosed", err)
	}
}

func TestDefaultHTTPAddrIsLoopbackOnly(t *testing.T) {
	if defaultHTTPAddr != "127.0.0.1:8787" {
		t.Fatalf("default HTTP address = %q", defaultHTTPAddr)
	}
}

func TestIsAddrInUse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	_, err = net.Listen("tcp", listener.Addr().String())
	if err == nil {
		t.Fatal("second listen on a busy address unexpectedly succeeded")
	}
	if !isAddrInUse(err) {
		t.Fatalf("isAddrInUse(%v) = false, want true", err)
	}
	if isAddrInUse(errors.New("connection refused")) {
		t.Fatal("isAddrInUse matched an unrelated error")
	}
	if isAddrInUse(nil) {
		t.Fatal("isAddrInUse(nil) = true, want false")
	}
}

func TestListenFailureReturnsPermanentCodeForBusyPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().String()

	_, err = net.Listen("tcp", addr)
	if err == nil {
		t.Fatal("second listen on a busy address unexpectedly succeeded")
	}
	if code := listenFailure(addr, err); code != exitAddrInUse {
		t.Fatalf("listenFailure on a busy port = %d, want %d", code, exitAddrInUse)
	}
	if code := listenFailure(addr, errors.New("permission denied")); code != 1 {
		t.Fatalf("listenFailure on an unrelated error = %d, want 1", code)
	}
}

func TestJWTKeyDir(t *testing.T) {
	for _, tc := range []struct {
		name, env, want string
		unset           bool
	}{
		{name: "unset", want: config.BaseDir(), unset: true},
		{name: "empty", want: config.BaseDir()},
		{name: "whitespace", env: " \t\n", want: config.BaseDir()},
		{name: "override", env: "/app/auth", want: "/app/auth"},
		{name: "trimmed override", env: " \t/app/auth \n", want: "/app/auth"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LNARC_JWT_KEY_DIR", tc.env)
			if tc.unset {
				if err := os.Unsetenv("LNARC_JWT_KEY_DIR"); err != nil {
					t.Fatal(err)
				}
			}
			if got := jwtKeyDir(); got != tc.want {
				t.Fatalf("JWT key directory = %q, want %q", got, tc.want)
			}
		})
	}
}
