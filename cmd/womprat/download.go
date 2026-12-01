package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

func (a *App) registerDownloadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/download", a.authMiddleware(a.handleDownload))
	mux.HandleFunc("/api/download/status", a.authMiddleware(a.handleDownloadStatus))
}

type downloadState struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	Done     int64  `json:"done"`
	Status   string `json:"status"` // "downloading", "complete", "error"
	Error    string `json:"error,omitempty"`
	Path     string `json:"path,omitempty"`
}

var (
	currentDownload      *downloadState
	downloadStarting     bool
	activeDownload       *downloadState
	activeDownloadApp    *App
	activeDownloadCancel context.CancelFunc
	activeDownloadDone   <-chan struct{}
	downloadMu           sync.Mutex
)

// handleDownload initiates a file download using the same routing policy as the browser.
func (a *App) handleDownload(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}
	a.mu.Lock()
	shuttingDown := a.shuttingDown
	a.mu.Unlock()
	if shuttingDown {
		httpError(w, http.StatusServiceUnavailable, "Shutting down", "")
		return
	}
	targetURL := r.URL.Query().Get("url")
	if targetURL == "" {
		httpError(w, 400, "Missing URL", "")
		return
	}

	parsed, err := parseDownloadURL(targetURL)
	if err != nil {
		httpError(w, 400, "Invalid URL", err.Error())
		return
	}

	downloadMu.Lock()
	if downloadStarting || (currentDownload != nil && currentDownload.Status == "downloading") {
		downloadMu.Unlock()
		httpError(w, http.StatusConflict, "A download is already in progress", "Wait for it to finish before starting another download.")
		return
	}
	downloadStarting = true
	downloadMu.Unlock()
	reserved := true
	defer func() {
		if reserved {
			downloadMu.Lock()
			downloadStarting = false
			downloadMu.Unlock()
		}
	}()

	cookies, err := a.consumeDownloadTicket(r.URL.Query().Get("ticket"), parsed.String())
	if err != nil {
		httpError(w, http.StatusForbidden, "Invalid download ticket", err.Error())
		return
	}

	downloadsDir := getDownloadsDir()
	if err := os.MkdirAll(downloadsDir, 0755); err != nil {
		httpError(w, 500, "Download directory unavailable", err.Error())
		return
	}

	filename := filenameFromURL(parsed)
	savePath := uniqueDownloadPath(downloadsDir, filename)

	st := &downloadState{
		Filename: filepath.Base(savePath),
		Status:   "downloading",
		Path:     savePath,
	}
	run, ok := a.registerActiveDownload(st)
	if !ok {
		downloadMu.Lock()
		downloadStarting = false
		downloadMu.Unlock()
		setDownloadError(st, errAppShuttingDown)
		httpError(w, http.StatusServiceUnavailable, "Shutting down", "")
		return
	}

	downloadMu.Lock()
	currentDownload = st
	downloadStarting = false
	reserved = false
	downloadMu.Unlock()

	go a.downloadToFileRegistered(parsed.String(), savePath, st, run, cookies)

	writeJSON(w, http.StatusOK, map[string]string{
		"status":   "started",
		"filename": filepath.Base(savePath),
	})
}

type activeDownloadRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func (a *App) registerActiveDownload(st *downloadState) (*activeDownloadRun, bool) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &activeDownloadRun{ctx: ctx, cancel: cancel, done: make(chan struct{})}

	a.mu.Lock()
	downloadMu.Lock()
	if a.shuttingDown {
		downloadMu.Unlock()
		a.mu.Unlock()
		cancel()
		close(run.done)
		return nil, false
	}
	activeDownload = st
	activeDownloadApp = a
	activeDownloadCancel = cancel
	activeDownloadDone = run.done
	downloadMu.Unlock()
	a.mu.Unlock()
	return run, true
}

func (a *App) cancelDownloadsAndWait(timeout time.Duration) {
	downloadMu.Lock()
	cancel := activeDownloadCancel
	done := activeDownloadDone
	owner := activeDownloadApp
	downloadMu.Unlock()
	if cancel == nil || done == nil || owner != a {
		return
	}
	cancel()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func (a *App) downloadToFile(targetURL, savePath string, st *downloadState, cookies ...[]*http.Cookie) {
	run, ok := a.registerActiveDownload(st)
	if !ok {
		setDownloadError(st, errAppShuttingDown)
		return
	}
	a.downloadToFileRegistered(targetURL, savePath, st, run, cookies...)
}

func (a *App) downloadToFileRegistered(targetURL, savePath string, st *downloadState, run *activeDownloadRun, cookies ...[]*http.Cookie) {
	defer func() {
		run.cancel()
		downloadMu.Lock()
		if activeDownload == st {
			activeDownload = nil
			activeDownloadApp = nil
			activeDownloadCancel = nil
			activeDownloadDone = nil
		}
		downloadMu.Unlock()
		close(run.done)
	}()

	transport := &http.Transport{
		ResponseHeaderTimeout: 30 * time.Second,
		DisableKeepAlives:     true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			a.mu.Lock()
			ts := a.tsServer
			shuttingDown := a.shuttingDown
			a.mu.Unlock()
			if shuttingDown {
				return nil, errAppShuttingDown
			}
			if ts == nil && !allowDirectDial {
				return nil, fmt.Errorf("tailscale not connected")
			}
			return dialTSNetPreferIPv4(ctx, ts, addr)
		},
	}
	defer transport.CloseIdleConnections()
	jar, err := cookiejar.New(nil)
	if err != nil {
		setDownloadError(st, err)
		return
	}
	var client *http.Client
	client = &http.Client{
		Transport: transport,
		Timeout:   5 * time.Minute,
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			req.URL.Fragment = ""
			req.URL.RawFragment = ""
			if _, err := parseDownloadURL(req.URL.String()); err != nil {
				return fmt.Errorf("invalid download redirect URL: %w", err)
			}
			if len(via) > 0 && !sameHTTPOrigin(via[len(via)-1].URL.String(), req.URL.String()) {
				req.Header.Del("Cookie")
				freshJar, err := cookiejar.New(nil)
				if err != nil {
					return fmt.Errorf("create redirect cookie jar: %w", err)
				}
				client.Jar = freshJar
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(run.ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		setDownloadError(st, err)
		return
	}
	if len(cookies) > 0 {
		jar.SetCookies(req.URL, cookiesForDownloadURL(req.URL, cookies[0]))
	}
	resp, err := client.Do(req)
	if err != nil {
		if certificateErr := downloadCertificateError(err); certificateErr != nil {
			setDownloadError(st, certificateErr)
		} else {
			setDownloadError(st, err)
		}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		setDownloadError(st, fmt.Errorf("HTTP %s", resp.Status))
		return
	}

	downloadMu.Lock()
	st.Size = resp.ContentLength
	downloadMu.Unlock()

	// Never truncate a file created after uniqueDownloadPath checked the path.
	f, err := os.OpenFile(savePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		setDownloadError(st, err)
		return
	}
	completed := false
	defer func() {
		if err := f.Close(); err != nil {
			setDownloadError(st, err)
			completed = false
		}
		if completed {
			downloadMu.Lock()
			st.Status = "complete"
			downloadMu.Unlock()
		}
		if !completed {
			if err := os.Remove(savePath); err != nil && !os.IsNotExist(err) {
				log.Printf("download: remove incomplete file %s failed: %v", savePath, err)
			}
		}
	}()

	buf := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				setDownloadError(st, werr)
				return
			}
			downloadMu.Lock()
			st.Done += int64(n)
			downloadMu.Unlock()
		}
		if err != nil {
			if err == io.EOF {
				completed = true
			} else {
				setDownloadError(st, err)
			}
			return
		}
	}
}

func downloadCertificateError(err error) error {
	var tlsVerification *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if !errors.As(err, &tlsVerification) &&
		!errors.As(err, &unknownAuthority) &&
		!errors.As(err, &hostname) &&
		!errors.As(err, &invalid) {
		return nil
	}
	if errors.As(err, &unknownAuthority) {
		return fmt.Errorf("managed download TLS certificate verification failed: %w; browser-tab Proceed anyway exceptions do not apply to managed downloads; install the issuing CA in the OS trust store", err)
	}
	return fmt.Errorf("managed download TLS certificate verification failed: %w; browser-tab Proceed anyway exceptions do not apply to managed downloads", err)
}

func cookiesForDownloadURL(target *url.URL, cookies []*http.Cookie) []*http.Cookie {
	now := time.Now()
	out := make([]*http.Cookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil || (cookie.Secure && target.Scheme != "https") || (!cookie.Expires.IsZero() && !cookie.Expires.After(now)) {
			continue
		}
		copy := *cookie
		// WebView2 has already matched Domain for target. Keep the private jar
		// host-only so redirect handling cannot widen that decision to subdomains.
		copy.Domain = ""
		out = append(out, &copy)
	}
	return out
}

func setDownloadError(st *downloadState, err error) {
	downloadMu.Lock()
	defer downloadMu.Unlock()
	st.Status = "error"
	st.Error = err.Error()
}

func (a *App) handleDownloadStatus(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}
	downloadMu.Lock()
	defer downloadMu.Unlock()
	if currentDownload == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "idle"})
		return
	}
	copy := *currentDownload
	writeJSON(w, http.StatusOK, &copy)
}

func parseDownloadURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported scheme %q", parsed.Scheme)
	}
	if parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("download URL must include only http(s) scheme, host, path, and query")
	}
	return parsed, nil
}

func filenameFromURL(parsed *url.URL) string {
	filename := filepath.Base(parsed.EscapedPath())
	if unescaped, err := url.PathUnescape(filename); err == nil {
		filename = unescaped
	}
	return sanitizeDownloadFilename(filename)
}

func sanitizeDownloadFilename(filename string) string {
	filename = strings.ToValidUTF8(strings.TrimSpace(filename), "")
	if filename == "" || filename == "/" || filename == "." || filename == ".." {
		filename = "download"
	}
	filename = strings.Map(func(r rune) rune {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return '_'
		}
		if r < 32 || r == 127 {
			return '_'
		}
		return r
	}, filename)
	filename = strings.Trim(filename, " .")
	if filename == "" {
		filename = "download"
	}
	reserved := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true, "LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true}
	base := strings.ToUpper(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if reserved[base] {
		filename = "_" + filename
	}
	if len(filename) > 180 {
		ext := truncateUTF8Bytes(filepath.Ext(filename), 32)
		base := strings.TrimSuffix(filename, filepath.Ext(filename))
		maxBase := 180 - len(ext)
		if maxBase < 1 {
			maxBase = 1
		}
		filename = truncateUTF8Bytes(base, maxBase) + ext
	}
	return filename
}

func truncateUTF8Bytes(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	value = strings.ToValidUTF8(value, "")
	if len(value) <= maxBytes {
		return value
	}
	for i := range value {
		if i > maxBytes {
			break
		}
		if i == maxBytes {
			return value[:i]
		}
	}
	for len(value) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(value)
		if size <= 0 {
			return ""
		}
		value = value[:len(value)-size]
	}
	return value
}

func uniqueDownloadPath(dir, filename string) string {
	filename = sanitizeDownloadFilename(filename)
	savePath := filepath.Join(dir, filename)
	if _, err := os.Stat(savePath); os.IsNotExist(err) {
		return savePath
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano(), ext))
}

func getDownloadsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}
