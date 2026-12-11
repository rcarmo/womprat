package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
)

func TestWebSocketOriginRejectsNonLocalAndMalformedOrigins(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptLocalWebSocket(w, r)
		if err == nil {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}
	}))
	defer server.Close()

	for _, path := range []string{"/api/vnc/ws", "/api/rdp/ws", "/api/ssh/ws"} {
		for _, origin := range []string{
			"https://evil.example",
			"null",
			"http://127.0.0.1:9999",
			server.URL + "/path",
			server.URL + "?query=1",
		} {
			t.Run(path+"/"+origin, func(t *testing.T) {
				status := dialWebSocketStatus(t, server, path, origin)
				if status != http.StatusForbidden {
					t.Fatalf("status=%d, want %d", status, http.StatusForbidden)
				}
			})
		}
	}
}

func TestWebSocketOriginRealRoutesRejectAndPreserveSSHConnection(t *testing.T) {
	withDirectDial(t)
	app := newTestApp(t)
	const tabID = "origin-tab"
	sshConn := &ssh.Client{}
	app.sshConns[tabID] = sshConn
	mux := http.NewServeMux()
	app.registerRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	for _, route := range []string{
		"/api/vnc/ws?target=" + "vnc%3A%2F%2F127.0.0.1%3A9",
		"/api/rdp/ws?target=" + "rdp%3A%2F%2F127.0.0.1%3A9",
		"/api/ssh/ws?tab=" + tabID,
	} {
		for _, origin := range []string{"https://evil.example", "null", "http://127.0.0.1:9999"} {
			separator := "&"
			if !strings.Contains(route, "?") {
				separator = "?"
			}
			path := route + separator + "token=" + app.sessionToken
			if status := dialWebSocketStatus(t, server, path, origin); status != http.StatusForbidden {
				t.Fatalf("route=%s origin=%q status=%d", route, origin, status)
			}
		}
	}

	app.mu.Lock()
	got := app.sshConns[tabID]
	app.mu.Unlock()
	if got != sshConn {
		t.Fatal("rejected SSH websocket removed the existing connection")
	}
}

func TestWebSocketOriginAcceptsMatchingAndEmptyOrigins(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptLocalWebSocket(w, r)
		if err == nil {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}
	}))
	defer server.Close()

	for _, path := range []string{"/api/vnc/ws", "/api/rdp/ws", "/api/ssh/ws"} {
		for _, tc := range []struct {
			name   string
			origin string
		}{
			{"matching", server.URL},
			{"empty", ""},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				status := dialWebSocketStatus(t, server, path, tc.origin)
				if status != http.StatusSwitchingProtocols {
					t.Fatalf("status=%d, want %d", status, http.StatusSwitchingProtocols)
				}
			})
		}
	}
}

func dialWebSocketStatus(t *testing.T, server *httptest.Server, path, origin string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+path, &websocket.DialOptions{HTTPHeader: header})
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
	if resp != nil {
		return resp.StatusCode
	}
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	return http.StatusSwitchingProtocols
}
