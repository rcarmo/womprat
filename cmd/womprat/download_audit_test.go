package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadPreservesFileCreatedAfterPathSelection(t *testing.T) {
	app := newTestApp(t)
	old := allowDirectDial
	allowDirectDial = true
	t.Cleanup(func() { allowDirectDial = old })
	path := uniqueDownloadPath(t.TempDir(), "file.txt")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Simulate another process occupying the selected name during the request.
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte("replacement"))
	}))
	defer server.Close()
	st := &downloadState{Status: "downloading"}
	app.downloadToFile(server.URL, path, st)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing" || st.Status != "error" {
		t.Fatalf("data=%q err=%v status=%s", data, err, st.Status)
	}
}

func TestDownloadRejectsInvalidRedirectTargets(t *testing.T) {
	withDirectDial(t)
	for _, tc := range []struct {
		name     string
		location string
	}{
		{"ftp", "ftp://example.com/file.txt"},
		{"file", "file:///tmp/file.txt"},
		{"userinfo", "http://user@example.com/file.txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, tc.location, http.StatusFound)
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "file.txt")
			st := &downloadState{Status: "downloading"}
			newTestApp(t).downloadToFile(server.URL, path, st)
			if st.Status != "error" || !strings.Contains(st.Error, "invalid download redirect URL") {
				t.Fatalf("state=%+v", st)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("download path created: %v", err)
			}
		})
	}
}

func TestDownloadRedirectAcceptsLocationFragment(t *testing.T) {
	withDirectDial(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("Location", "/file.zip#section")
			w.WriteHeader(http.StatusFound)
			return
		}
		if r.URL.Fragment != "" {
			t.Errorf("request retained URL fragment %q", r.URL.Fragment)
		}
		_, _ = w.Write([]byte("payload"))
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "file.zip")
	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(server.URL+"/start", path, st)
	if st.Status != "complete" {
		t.Fatalf("state=%+v", st)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "payload" {
		t.Fatalf("data=%q err=%v", data, err)
	}
}

func TestDownloadRejectsMoreThanTenRedirects(t *testing.T) {
	withDirectDial(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var hop int
		_, _ = fmt.Sscanf(r.URL.Path, "/%d", &hop)
		http.Redirect(w, r, fmt.Sprintf("/%d", hop+1), http.StatusFound)
	}))
	defer server.Close()

	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(server.URL+"/0", filepath.Join(t.TempDir(), "file.txt"), st)
	if st.Status != "error" || !strings.Contains(st.Error, "stopped after 10 redirects") {
		t.Fatalf("state=%+v", st)
	}
}

func TestDownloadRedirectCookieIsolationByOriginAndPort(t *testing.T) {
	withDirectDial(t)
	for _, tc := range []struct {
		name       string
		sameOrigin bool
		wantCookie bool
	}{
		{"same-origin", true, true},
		{"different-port", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var destinationCookie, redirectCookie string
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				destinationCookie = r.Header.Get("Cookie")
				_, _ = w.Write([]byte("ok"))
			}))
			defer destination.Close()

			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/start" {
					redirectCookie = r.Header.Get("Cookie")
					if tc.sameOrigin {
						http.Redirect(w, r, "/final", http.StatusFound)
						return
					}
					http.Redirect(w, r, destination.URL+"/final", http.StatusFound)
					return
				}
				destinationCookie = r.Header.Get("Cookie")
				_, _ = w.Write([]byte("ok"))
			}))
			defer origin.Close()

			path := filepath.Join(t.TempDir(), "file.txt")
			st := &downloadState{Status: "downloading"}
			newTestApp(t).downloadToFile(origin.URL+"/start", path, st, []*http.Cookie{{Name: "ticket", Value: "secret", Path: "/"}})
			if st.Status != "complete" {
				t.Fatalf("state=%+v", st)
			}
			if !strings.Contains(redirectCookie, "ticket=secret") {
				t.Fatalf("initial cookie=%q", redirectCookie)
			}
			gotCookie := strings.Contains(destinationCookie, "ticket=secret")
			if gotCookie != tc.wantCookie {
				t.Fatalf("redirect cookie=%q, want cookie=%t", destinationCookie, tc.wantCookie)
			}
		})
	}
}

func TestDownloadRedirectPreservesCookiesAcrossAdjacentDestinationHops(t *testing.T) {
	withDirectDial(t)
	var serverA, serverB *httptest.Server
	var atB1, atB2 string
	serverA = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "fromA", Value: "one", Path: "/"})
		http.Redirect(w, r, serverB.URL+"/1", http.StatusFound)
	}))
	defer serverA.Close()
	serverB = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/1":
			atB1 = r.Header.Get("Cookie")
			http.SetCookie(w, &http.Cookie{Name: "fromB", Value: "two", Path: "/"})
			http.Redirect(w, r, "/2", http.StatusFound)
		case "/2":
			atB2 = r.Header.Get("Cookie")
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer serverB.Close()

	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(serverA.URL+"/start", filepath.Join(t.TempDir(), "adjacent"), st, []*http.Cookie{{Name: "ticket", Value: "secret", Path: "/"}})
	if st.Status != "complete" {
		t.Fatalf("state=%+v", st)
	}
	for _, cookie := range []string{"ticket=secret", "fromA=one"} {
		if strings.Contains(atB1, cookie) {
			t.Fatalf("cookie %q leaked to B/1: %q", cookie, atB1)
		}
	}
	if !strings.Contains(atB2, "fromB=two") {
		t.Fatalf("B/1 cookie missing on B/2: %q", atB2)
	}
	for _, cookie := range []string{"ticket=secret", "fromA=one"} {
		if strings.Contains(atB2, cookie) {
			t.Fatalf("cookie %q leaked to B/2: %q", cookie, atB2)
		}
	}
}

func TestDownloadRedirectRoundTripDoesNotRestoreCookies(t *testing.T) {
	withDirectDial(t)
	var serverA, serverB *httptest.Server
	var atAStart, atB, atAFinal string
	serverA = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			atAStart = r.Header.Get("Cookie")
			http.SetCookie(w, &http.Cookie{Name: "fromA", Value: "one", Path: "/"})
			http.Redirect(w, r, serverB.URL+"/bridge", http.StatusFound)
		case "/final":
			atAFinal = r.Header.Get("Cookie")
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer serverA.Close()
	serverB = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atB = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "fromB", Value: "two", Path: "/"})
		http.Redirect(w, r, serverA.URL+"/final", http.StatusFound)
	}))
	defer serverB.Close()

	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(serverA.URL+"/start", filepath.Join(t.TempDir(), "round-trip"), st, []*http.Cookie{{Name: "ticket", Value: "secret", Path: "/"}})
	if st.Status != "complete" {
		t.Fatalf("state=%+v", st)
	}
	if !strings.Contains(atAStart, "ticket=secret") {
		t.Fatalf("initial A cookie=%q", atAStart)
	}
	for _, cookie := range []string{"ticket=secret", "fromA=one"} {
		if strings.Contains(atB, cookie) {
			t.Fatalf("cookie %q leaked to B: %q", cookie, atB)
		}
	}
	for _, cookie := range []string{"ticket=secret", "fromA=one", "fromB=two"} {
		if strings.Contains(atAFinal, cookie) {
			t.Fatalf("cookie %q survived round trip: %q", cookie, atAFinal)
		}
	}
}

func TestDownloadSameOriginRedirectPreservesCookies(t *testing.T) {
	withDirectDial(t)
	var finalCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/step1" {
			http.SetCookie(w, &http.Cookie{Name: "fromA", Value: "one", Path: "/"})
			http.Redirect(w, r, "/step2", http.StatusFound)
			return
		}
		finalCookie = r.Header.Get("Cookie")
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(server.URL+"/step1", filepath.Join(t.TempDir(), "same-origin"), st, []*http.Cookie{{Name: "ticket", Value: "secret", Path: "/"}})
	if st.Status != "complete" {
		t.Fatalf("state=%+v", st)
	}
	for _, cookie := range []string{"ticket=secret", "fromA=one"} {
		if !strings.Contains(finalCookie, cookie) {
			t.Fatalf("missing cookie %q from %q", cookie, finalCookie)
		}
	}
}

func TestDownloadReportsUntrustedCertificateTrustStoreAction(t *testing.T) {
	withDirectDial(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("must not be downloaded"))
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "file.txt")
	st := &downloadState{Status: "downloading"}
	newTestApp(t).downloadToFile(server.URL, path, st)
	if st.Status != "error" {
		t.Fatalf("state=%+v", st)
	}
	for _, want := range []string{
		"TLS certificate verification failed",
		"Proceed anyway",
		"do not apply to managed downloads",
		"install the issuing CA in the OS trust store",
	} {
		if !strings.Contains(st.Error, want) {
			t.Fatalf("certificate error %q missing %q", st.Error, want)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("download path created: %v", err)
	}
}

func TestDownloadCertificateErrorWordingAndWrapping(t *testing.T) {
	certificate := &x509.Certificate{DNSNames: []string{"valid.example"}}
	unknown := x509.UnknownAuthorityError{Cert: certificate}
	hostname := x509.HostnameError{Certificate: certificate, Host: "download.example"}
	expired := x509.CertificateInvalidError{Cert: certificate, Reason: x509.Expired, Detail: "expired"}
	tlsVerification := &tls.CertificateVerificationError{Err: errors.New("certificate policy rejection")}

	for _, tc := range []struct {
		name       string
		err        error
		wantRemedy bool
	}{
		{"unknown authority", unknown, true},
		{"hostname mismatch", hostname, false},
		{"expired certificate", expired, false},
		{"TLS verification wrapper", tlsVerification, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := downloadCertificateError(tc.err)
			if got == nil {
				t.Fatal("downloadCertificateError returned nil")
			}
			for _, want := range []string{"TLS certificate verification failed", "Proceed anyway", "do not apply to managed downloads"} {
				if !strings.Contains(got.Error(), want) {
					t.Fatalf("certificate error %q missing %q", got, want)
				}
			}
			if remedy := strings.Contains(got.Error(), "install the issuing CA in the OS trust store"); remedy != tc.wantRemedy {
				t.Fatalf("certificate error %q contains CA remedy=%t, want %t", got, remedy, tc.wantRemedy)
			}
			if !errors.Is(got, tc.err) {
				t.Fatalf("certificate error does not wrap %v: %v", tc.err, got)
			}
		})
	}
}

func TestDownloadCancelsDuringShutdown(t *testing.T) {
	withDirectDial(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1048576")
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	app := newTestApp(t)
	path := filepath.Join(t.TempDir(), "file.txt")
	st := &downloadState{Status: "downloading"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.downloadToFile(server.URL, path, st)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		downloadMu.Lock()
		written := st.Done > 0
		downloadMu.Unlock()
		info, err := os.Stat(path)
		if written && err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("download did not write initial bytes")
		}
		time.Sleep(10 * time.Millisecond)
	}

	app.shutdown()

	downloadMu.Lock()
	status, downloadErr := st.Status, st.Error
	_, statErr := os.Stat(path)
	downloadMu.Unlock()
	if status != "error" {
		t.Fatalf("status=%s error=%q", status, downloadErr)
	}
	if !os.IsNotExist(statErr) {
		t.Fatalf("partial file retained: %v", statErr)
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("download worker did not return after shutdown cleanup")
	}
}

func TestDownloadHandlerRejectsWhileShuttingDown(t *testing.T) {
	app := newTestApp(t)
	app.shuttingDown = true
	rr := performJSON(app.handleDownload, http.MethodGet, "/api/download?url=http://127.0.0.1/file", nil)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestDownloadCompletesAndRemovesTruncatedResponse(t *testing.T) {
	app := newTestApp(t)
	old := allowDirectDial
	allowDirectDial = true
	t.Cleanup(func() { allowDirectDial = old })
	for _, truncated := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if truncated {
				w.Header().Set("Content-Length", "100")
			}
			_, _ = w.Write([]byte("payload"))
		}))
		path := filepath.Join(t.TempDir(), "file.txt")
		st := &downloadState{Status: "downloading"}
		app.downloadToFile(server.URL, path, st)
		server.Close()
		data, err := os.ReadFile(path)
		if truncated {
			if !os.IsNotExist(err) || st.Status != "error" {
				t.Fatalf("partial file retained: err=%v status=%s", err, st.Status)
			}
		} else if err != nil || string(data) != "payload" || st.Status != "complete" {
			t.Fatalf("data=%q err=%v status=%s", data, err, st.Status)
		}
	}
}
