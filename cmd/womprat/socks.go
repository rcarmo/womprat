package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"tailscale.com/tsnet"
)

// allowDirectDial enables a testing-only bypass that dials targets directly
// instead of through tsnet. It is gated on a debug build AND the WOMPRAT_DIRECT
// environment variable so release builds remain strictly fail-closed through
// Tailscale. It is a var (not const) so integration tests can toggle it.
var allowDirectDial = debugBuild == "1" && os.Getenv("WOMPRAT_DIRECT") == "1"

const defaultSOCKSAddr = "127.0.0.1:1080"

var socksAddr = defaultSOCKSAddr
var socksStateMu sync.RWMutex

func getSOCKSAddr() string {
	socksStateMu.RLock()
	defer socksStateMu.RUnlock()
	return socksAddr
}

func setSOCKSAddr(addr string) {
	socksStateMu.Lock()
	socksAddr = addr
	socksStateMu.Unlock()
}

const socksDialTimeout = 10 * time.Second
const socksHandshakeTimeout = 10 * time.Second

// socksHandshakeTimeoutOverride is a test hook; production always uses the
// conservative fixed handshake deadline above.
var socksHandshakeTimeoutOverride time.Duration

func currentSOCKSHandshakeTimeout() time.Duration {
	socksStateMu.RLock()
	defer socksStateMu.RUnlock()
	if socksHandshakeTimeoutOverride > 0 {
		return socksHandshakeTimeoutOverride
	}
	return socksHandshakeTimeout
}

// SOCKS5 reply codes (RFC 1928 section 6). Using accurate codes lets the browser
// distinguish failure causes (not connected vs host unreachable vs refused)
// instead of collapsing everything into a single generic error.
const (
	socksReplySucceeded         byte = 0x00
	socksReplyGeneralFailure    byte = 0x01
	socksReplyNetworkUnreach    byte = 0x03
	socksReplyHostUnreachable   byte = 0x04
	socksReplyConnectionRefused byte = 0x05
	socksReplyCommandNotSupp    byte = 0x07
	socksReplyAddrTypeNotSupp   byte = 0x08
)

// socksReplyForDialError classifies a tsnet dial failure into the closest SOCKS5
// reply code so the browser can render an accurate, actionable message.
func socksReplyForDialError(err error) byte {
	if err == nil {
		return socksReplySucceeded
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "no such host"),
		strings.Contains(msg, "name resolution"),
		strings.Contains(msg, "server misbehaving"),
		strings.Contains(msg, "no address"):
		return socksReplyHostUnreachable
	case strings.Contains(msg, "connection refused"):
		return socksReplyConnectionRefused
	case strings.Contains(msg, "network is unreachable"),
		strings.Contains(msg, "no route to host"):
		return socksReplyNetworkUnreach
	case strings.Contains(msg, "timeout"),
		strings.Contains(msg, "deadline exceeded"),
		strings.Contains(msg, "i/o timeout"):
		return socksReplyHostUnreachable
	default:
		return socksReplyGeneralFailure
	}
}

// startSOCKS5Listener starts the SOCKS5 listener on the deterministic
// loopback address. It can serve requests as soon as app.tsServer is non-nil.
func startSOCKS5Listener(app *App) error {
	return startSOCKS5ListenerOn(app, defaultSOCKSAddr)
}

func startSOCKS5ListenerOn(app *App, address string) error {
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", address, err)
	}
	boundAddr := ln.Addr().String()
	if err := setWebView2ProxyArgs(boundAddr); err != nil {
		_ = ln.Close()
		return fmt.Errorf("set WebView2 SOCKS proxy arguments: %w", err)
	}

	setSOCKSAddr(boundAddr)
	app.mu.Lock()
	previous := app.socksListener
	app.socksListener = ln
	if previous != nil {
		_ = previous.Close()
	}
	app.mu.Unlock()

	go acceptSOCKS5(ln, app)
	log.Printf("SOCKS5 proxy on %s (waiting for tailscale)", boundAddr)
	return nil
}

func acceptSOCKS5(ln net.Listener, app *App) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
		if host != "127.0.0.1" && host != "::1" {
			_ = conn.Close()
			continue
		}
		go handleSOCKS5(conn, app)
	}
}

func handleSOCKS5(conn net.Conn, app *App) {
	handleSOCKS5WithDial(conn, app, dialTSNetPreferIPv4)
}

func handleSOCKS5WithDial(conn net.Conn, app *App, dial func(context.Context, *tsnet.Server, string) (net.Conn, error)) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(currentSOCKSHandshakeTimeout()))

	// RFC 1928 greeting: VER, NMETHODS, METHODS...
	head := make([]byte, 2)
	if _, err := io.ReadFull(conn, head); err != nil || head[0] != 0x05 {
		return
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	if !socksMethodsContain(methods, 0x00) {
		if _, err := conn.Write([]byte{0x05, 0xff}); err != nil {
			log.Printf("SOCKS5 method rejection write failed: %v", err)
		}
		return
	}
	// No-auth method.
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	// Request: VER, CMD, RSV, ATYP, DST.ADDR, DST.PORT.
	req := make([]byte, 4)
	if _, err := io.ReadFull(conn, req); err != nil || req[0] != 0x05 {
		return
	}
	if req[1] != 0x01 { // CONNECT only
		writeSOCKSReply(conn, socksReplyCommandNotSupp)
		return
	}

	host, port, err := readSOCKSAddr(conn, req[3])
	if err != nil {
		writeSOCKSReply(conn, socksReplyAddrTypeNotSupp)
		return
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	_ = conn.SetDeadline(time.Time{})

	app.mu.Lock()
	locked := app.locked
	ts := app.tsServer
	exitNode := ""
	if app.config != nil {
		exitNode = app.config.ExitNode
	}
	app.mu.Unlock()
	if locked {
		writeSOCKSReply(conn, socksReplyNetworkUnreach)
		return
	}
	if ts == nil && !allowDirectDial {
		// tsnet not connected: report Network unreachable so the browser can guide
		// the user to connect Tailscale rather than showing a generic failure.
		writeSOCKSReply(conn, socksReplyNetworkUnreach)
		return
	}

	// WebView browser hostnames use the embedded Tailscale DNS resolver and
	// resulting IPs are dialled via tsnet. Womprat has no host-OS DNS fallback;
	// tsnet decides the route for each resolved IP.
	routing := "tailnet-only (no exit node)"
	if exitNode != "" {
		routing = fmt.Sprintf("exit node %q", exitNode)
	}
	log.Printf("SOCKS5 connect %s via tsnet [%s]", addr, routing)
	dialCtx, cancelDial := context.WithTimeout(context.Background(), socksDialTimeout)
	defer cancelDial()
	remote, err := dial(dialCtx, ts, addr)
	if err != nil {
		log.Printf("SOCKS5 tsnet dial failed for %s: %v", addr, err)
		writeSOCKSReply(conn, socksReplyForDialError(err))
		return
	}
	defer remote.Close()

	if err := writeSOCKSReply(conn, socksReplySucceeded); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})

	// Relay both directions. Critically, when one direction reaches EOF we must
	// half-close only the write side of its destination (TCP FIN) and keep the
	// other direction running until it also finishes. Tearing down both sockets
	// as soon as the first direction ends truncates in-flight responses (the
	// browser commonly half-closes its upload side right after sending a request),
	// which manifests as assets intermittently failing to load.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		relay(remote, conn)
		halfCloseWrite(remote)
	}()
	go func() {
		defer wg.Done()
		relay(conn, remote)
		halfCloseWrite(conn)
	}()
	wg.Wait()
}

// halfCloseWrite sends a TCP FIN on the write side if supported, signalling EOF
// to the peer without dropping the read side of the connection.
func halfCloseWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// dialTSNetPreferIPv4 queries tsnet's configured DNS resolver for hostnames
// before routing through tsnet, preferring IPv4 then IPv6. Unknown names must
// not fall back to the host OS resolver, which can miss split-DNS routes.
func dialTSNetPreferIPv4(ctx context.Context, ts *tsnet.Server, addr string) (net.Conn, error) {
	if allowDirectDial {
		// Testing bypass: dial the target directly, preferring IPv4.
		var d net.Dialer
		var lastErr error
		for _, network := range []string{"tcp4", "tcp6", "tcp"} {
			if ctx.Err() != nil {
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, ctx.Err()
			}
			conn, err := d.DialContext(ctx, network, addr)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
	if ts == nil {
		return nil, fmt.Errorf("tailscale not connected")
	}
	resolver, err := resolverForTSNet(ts)
	if err != nil {
		return nil, err
	}
	return dialTailnetResolved(ctx, addr, func(ctx context.Context, name, record string) ([]byte, error) {
		packet, _, _, _, _, err := resolver.Query(ctx, name, record)
		return packet, err
	}, resolver.dialAddress)
}

func socksMethodsContain(methods []byte, method byte) bool {
	for _, m := range methods {
		if m == method {
			return true
		}
	}
	return false
}

func readSOCKSAddr(r io.Reader, atyp byte) (string, uint16, error) {
	switch atyp {
	case 0x01: // IPv4
		buf := make([]byte, 4+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", 0, err
		}
		return validateSOCKSTarget(net.IP(buf[:4]).String(), binary.BigEndian.Uint16(buf[4:]))
	case 0x03: // domain
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return "", 0, err
		}
		if l[0] == 0 {
			return "", 0, fmt.Errorf("empty domain")
		}
		buf := make([]byte, int(l[0])+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", 0, err
		}
		return validateSOCKSTarget(string(buf[:len(buf)-2]), binary.BigEndian.Uint16(buf[len(buf)-2:]))
	case 0x04: // IPv6
		buf := make([]byte, 16+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", 0, err
		}
		return validateSOCKSTarget(net.IP(buf[:16]).String(), binary.BigEndian.Uint16(buf[16:]))
	default:
		return "", 0, fmt.Errorf("unsupported address type %d", atyp)
	}
}

func validateSOCKSTarget(host string, port uint16) (string, uint16, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", 0, fmt.Errorf("empty host")
	}
	if port == 0 {
		return "", 0, fmt.Errorf("invalid port")
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), port, nil
	}
	if len(host) > 253 || strings.ContainsAny(host, " /?#\\@%") {
		return "", 0, fmt.Errorf("invalid host")
	}
	return host, port, nil
}

func writeSOCKSReply(w io.Writer, rep byte) error {
	if conn, ok := w.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = conn.SetWriteDeadline(time.Now().Add(currentSOCKSHandshakeTimeout()))
	}
	_, err := w.Write([]byte{0x05, rep, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	return err
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func relay(dst, src net.Conn) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if werr := writeFull(dst, buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
