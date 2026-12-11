package main

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
)

// acceptLocalWebSocket upgrades a loopback WebSocket request after enforcing
// same-host loopback Origin matching when an Origin header is present.
// Note: nhooyr.io/websocket's AcceptOptions.InsecureSkipVerify only disables
// HTTP Origin CSRF checks on the local upgrade; it does not affect TLS, X.509
// certificates, custom CAs, or upstream RDP/browser certificate handling.
func acceptLocalWebSocket(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		invalid := strings.EqualFold(origin, "null")
		u, err := url.Parse(origin)
		if err != nil || u == nil {
			invalid = true
		} else {
			host := u.Hostname()
			loopback := strings.EqualFold(host, "localhost")
			if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
				loopback = true
			}
			invalid = invalid ||
				(u.Scheme != "http" && u.Scheme != "https") ||
				u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
				u.Host == "" || !strings.EqualFold(u.Host, r.Host) || !loopback
		}
		if invalid {
			http.Error(w, "Invalid WebSocket origin", http.StatusForbidden)
			return nil, fmt.Errorf("invalid WebSocket origin %q", origin)
		}
	}
	return websocket.Accept(w, r, nil)
}
