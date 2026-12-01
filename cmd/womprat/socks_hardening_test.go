package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"tailscale.com/tsnet"
)

func TestStartSOCKS5ListenerOnUsesEphemeralPortAndSyncsWebView2(t *testing.T) {
	oldAddr := getSOCKSAddr()
	oldArgs := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	defer func() {
		setSOCKSAddr(oldAddr)
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", oldArgs)
	}()

	app := &App{config: defaultConfig()}
	if err := startSOCKS5ListenerOn(app, "127.0.0.1:0"); err != nil {
		t.Fatalf("startSOCKS5ListenerOn: %v", err)
	}
	defer app.shutdown()

	app.mu.Lock()
	ln := app.socksListener
	boundAddr := getSOCKSAddr()
	app.mu.Unlock()
	if ln == nil {
		t.Fatal("app.socksListener was not stored")
	}
	if boundAddr != ln.Addr().String() {
		t.Fatalf("socksAddr = %q, listener address = %q", boundAddr, ln.Addr().String())
	}
	if boundAddr == oldAddr {
		t.Fatalf("SOCKS listener did not move off fixed address %q", oldAddr)
	}
	args := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	if want := "--proxy-server=socks5://" + boundAddr; !strings.Contains(args, want) {
		t.Fatalf("WebView2 arguments %q do not contain %q", args, want)
	}

	app.shutdown()
	if err := dialEventuallyFails(boundAddr, 500*time.Millisecond); err == nil {
		t.Fatal("SOCKS listener still accepted connections after shutdown")
	}
}

func TestStartSOCKS5ListenerOnFailsClosedWhenAddressIsOccupied(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy loopback address: %v", err)
	}
	defer occupied.Close()

	oldAddr := getSOCKSAddr()
	oldArgs := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	app := &App{config: defaultConfig()}
	err = startSOCKS5ListenerOn(app, occupied.Addr().String())
	if err == nil {
		app.shutdown()
		t.Fatal("startSOCKS5ListenerOn succeeded on occupied address")
	}
	if got := getSOCKSAddr(); got != oldAddr {
		t.Fatalf("getSOCKSAddr() = %q, want unchanged %q", got, oldAddr)
	}
	if got := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"); got != oldArgs {
		t.Fatalf("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS changed after bind failure: %q", got)
	}
	app.mu.Lock()
	listener := app.socksListener
	app.mu.Unlock()
	if listener != nil {
		t.Fatal("app.socksListener changed after bind failure")
	}
}

func TestHandleSOCKS5RejectsConnectWhileLockedWithoutDialing(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	app := &App{config: defaultConfig(), locked: true, tsServer: &tsnet.Server{}}
	dialed := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		handleSOCKS5WithDial(server, app, func(context.Context, *tsnet.Server, string) (net.Conn, error) {
			dialed <- struct{}{}
			return nil, nil
		})
		close(done)
	}()

	if _, err := client.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		t.Fatalf("write greeting: %v", err)
	}
	methodReply := make([]byte, 2)
	if _, err := io.ReadFull(client, methodReply); err != nil {
		t.Fatalf("read method reply: %v", err)
	}
	if _, err := client.Write([]byte{0x05, 0x01, 0x00, 0x01, 127, 0, 0, 1, 0, 80}); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}
	reply := make([]byte, 10)
	if _, err := io.ReadFull(client, reply); err != nil {
		t.Fatalf("read CONNECT reply: %v", err)
	}
	if reply[1] != socksReplyNetworkUnreach {
		t.Fatalf("CONNECT reply = %#x, want Network unreachable %#x", reply[1], socksReplyNetworkUnreach)
	}
	<-done
	select {
	case <-dialed:
		t.Fatal("locked SOCKS5 request dialed upstream")
	default:
	}
}

func TestHandleSOCKS5HandshakeTimesOut(t *testing.T) {
	socksStateMu.Lock()
	oldOverride := socksHandshakeTimeoutOverride
	socksHandshakeTimeoutOverride = 50 * time.Millisecond
	socksStateMu.Unlock()

	client, server := net.Pipe()
	done := make(chan struct{})
	defer func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Errorf("SOCKS5 handler did not exit before restoring timeout")
		}
		socksStateMu.Lock()
		socksHandshakeTimeoutOverride = oldOverride
		socksStateMu.Unlock()
	}()
	start := time.Now()
	go func() {
		handleSOCKS5WithDial(server, &App{config: defaultConfig()}, func(context.Context, *tsnet.Server, string) (net.Conn, error) {
			return nil, io.ErrUnexpectedEOF
		})
		close(done)
	}()

	select {
	case <-done:
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("stalled handshake took %s to time out", elapsed)
		}
	case <-time.After(750 * time.Millisecond):
		t.Fatal("stalled SOCKS5 handshake did not time out promptly")
	}
}

func TestLocalHTTPServerReadHeaderTimeoutAndCleanShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mainSource := readFileForRegression(t, "main.go")
	for _, want := range []string{
		"&http.Server{",
		"Handler:           localHostGuard(listener.Addr().String(), mux)",
		"ReadHeaderTimeout: 10 * time.Second",
		"go serveLocalHTTP(listener, app.httpServer)",
	} {
		if !strings.Contains(mainSource, want) {
			t.Fatalf("local HTTP server wiring missing %q", want)
		}
	}

	server := &http.Server{
		Handler:           localHostGuard(listener.Addr().String(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })),
		ReadHeaderTimeout: 10 * time.Second,
	}
	app := &App{config: defaultConfig(), httpServer: server}
	done := make(chan struct{})
	go func() {
		serveLocalHTTP(listener, server)
		close(done)
	}()

	if server.ReadHeaderTimeout != 10*time.Second {
		t.Fatalf("ReadHeaderTimeout = %s, want 10s", server.ReadHeaderTimeout)
	}
	request, err := http.NewRequest(http.MethodGet, "http://"+listener.Addr().String()+"/", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("HTTP request: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("HTTP status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}

	app.shutdown()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("local HTTP server did not stop during shutdown")
	}
	if app.httpServer != nil {
		t.Fatal("app.httpServer was not cleared during shutdown")
	}
}

func TestHandleSOCKS5ClearsHandshakeDeadlineBeforeDial(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dial      func(context.Context, *tsnet.Server, string) (net.Conn, error)
		wantReply byte
		relay     bool
	}{
		{
			name: "successful dial retains reply and relay",
			dial: func(ctx context.Context, _ *tsnet.Server, _ string) (net.Conn, error) {
				select {
				case <-time.After(100 * time.Millisecond):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				serverSide, peer := net.Pipe()
				go func() {
					defer peer.Close()
					payload := make([]byte, len("relay-ok"))
					if _, err := io.ReadFull(peer, payload); err != nil {
						return
					}
					_, _ = peer.Write(payload)
				}()
				return serverSide, nil
			},
			wantReply: socksReplySucceeded,
			relay:     true,
		},
		{
			name: "timed out dial retains failure reply",
			dial: func(context.Context, *tsnet.Server, string) (net.Conn, error) {
				time.Sleep(100 * time.Millisecond)
				return nil, context.DeadlineExceeded
			},
			wantReply: socksReplyHostUnreachable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socksStateMu.Lock()
			oldOverride := socksHandshakeTimeoutOverride
			socksHandshakeTimeoutOverride = 60 * time.Millisecond
			socksStateMu.Unlock()

			client, server := net.Pipe()
			done := make(chan struct{})
			app := &App{config: defaultConfig(), tsServer: &tsnet.Server{}}
			go func() {
				handleSOCKS5WithDial(server, app, tc.dial)
				close(done)
			}()
			defer func() {
				_ = client.Close()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Errorf("SOCKS5 handler did not exit before restoring timeout")
				}
				socksStateMu.Lock()
				socksHandshakeTimeoutOverride = oldOverride
				socksStateMu.Unlock()
			}()

			_ = client.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := client.Write([]byte{0x05, 0x01, 0x00}); err != nil {
				t.Fatalf("write greeting: %v", err)
			}
			var methodReply [2]byte
			if _, err := io.ReadFull(client, methodReply[:]); err != nil {
				t.Fatalf("read method reply: %v", err)
			}
			if _, err := client.Write([]byte{0x05, 0x01, 0x00, 0x01, 127, 0, 0, 1, 0, 80}); err != nil {
				t.Fatalf("write CONNECT: %v", err)
			}
			var reply [10]byte
			if _, err := io.ReadFull(client, reply[:]); err != nil {
				t.Fatalf("read CONNECT reply: %v", err)
			}
			if reply[1] != tc.wantReply {
				t.Fatalf("CONNECT reply = %#x, want %#x", reply[1], tc.wantReply)
			}
			if tc.relay {
				if _, err := client.Write([]byte("relay-ok")); err != nil {
					t.Fatalf("write relay payload: %v", err)
				}
				payload := make([]byte, len("relay-ok"))
				if _, err := io.ReadFull(client, payload); err != nil {
					t.Fatalf("read relay payload: %v", err)
				}
				if string(payload) != "relay-ok" {
					t.Fatalf("relayed payload = %q", payload)
				}
				_ = client.Close()
			}
		})
	}
}

func TestShutdownDoesNotInvertTailscaleStartLockOrResurrectServer(t *testing.T) {
	app := &App{config: defaultConfig()}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	entered := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		if err := app.startTailscaleContext(context.Background()); err == nil {
			t.Error("startTailscaleContext unexpectedly succeeded during shutdown")
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	app.httpServer = server
	serveDone := make(chan struct{})
	go func() {
		_ = server.Serve(listener)
		close(serveDone)
	}()

	app.tsStartMu.Lock()
	requestDone := make(chan struct{})
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String() + "/")
		if err == nil {
			_ = resp.Body.Close()
		}
		close(requestDone)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		app.tsStartMu.Unlock()
		t.Fatal("HTTP handler did not contend on tailscale startup")
	}

	shutdownDone := make(chan struct{})
	go func() {
		app.shutdown()
		close(shutdownDone)
	}()
	start := time.Now()
	time.Sleep(20 * time.Millisecond)
	app.tsStartMu.Unlock()

	select {
	case <-shutdownDone:
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("shutdown took %s while handler was contending", elapsed)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("shutdown stalled on contending tailscale startup")
	}
	select {
	case <-requestDone:
	case <-time.After(time.Second):
		t.Fatal("in-flight HTTP handler did not finish")
	}
	select {
	case <-serveDone:
	case <-time.After(time.Second):
		t.Fatal("HTTP server did not stop")
	}
	if err := app.startTailscaleContext(context.Background()); !errors.Is(err, errAppShuttingDown) {
		t.Fatalf("startTailscaleContext after shutdown = %v, want %v", err, errAppShuttingDown)
	}
	app.scheduleTailscaleRetry()
	app.tsRetryMu.Lock()
	retrying := app.tsRetrying
	app.tsRetryMu.Unlock()
	if retrying {
		t.Fatal("scheduleTailscaleRetry started after shutdown")
	}
}

func dialEventuallyFails(address string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", address, 25*time.Millisecond)
		if err != nil {
			return err
		}
		conn.Close()
		if time.Now().After(deadline) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}
