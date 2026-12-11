//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	webview2edge "github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	browserChromeHeight = 84
	hwndTop             = 0
	swpNoActivate       = 0x0010
	swpNoZOrder         = 0x0004
	swHide              = 0
	swShow              = 5
	wsChild             = 0x40000000
	wsVisible           = 0x10000000
	wsClipChildren      = 0x02000000
	wsClipSiblings      = 0x04000000
)

var (
	contentUser32       = windows.NewLazySystemDLL("user32.dll")
	procCreateWindowExW = contentUser32.NewProc("CreateWindowExW")
	procDestroyWindow   = contentUser32.NewProc("DestroyWindow")
	procGetClientRect   = contentUser32.NewProc("GetClientRect")
	procSetWindowPos    = contentUser32.NewProc("SetWindowPos")
	procShowWindow      = contentUser32.NewProc("ShowWindow")
	procIsWindow        = contentUser32.NewProc("IsWindow")
	procGetDpiForWindow = contentUser32.NewProc("GetDpiForWindow")
)

// reportedChromePx is the shell chrome height in physical pixels, measured by the
// shell itself (chrome bottom * devicePixelRatio) and reported via a binding.
// This is DPI-proof, unlike scaling a CSS constant by GetDpiForWindow which can
// disagree with the WebView's own DPI handling.
var reportedChromePx int32

func setReportedChromePx(px int32) {
	if px > 0 {
		atomic.StoreInt32(&reportedChromePx, clampChromePx(px))
	}
}

func clampChromePx(px int32) int32 {
	const minChromePx int32 = 24
	const maxChromePx int32 = 512
	if px < minChromePx {
		return minChromePx
	}
	if px > maxChromePx {
		return maxChromePx
	}
	return px
}

// chromePx returns the shell chrome height in physical pixels for the given
// window. It prefers the shell-reported value and falls back to scaling the CSS
// chrome height by the window DPI.
func chromePx(hwnd uintptr) int32 {
	if r := atomic.LoadInt32(&reportedChromePx); r > 0 {
		return clampChromePx(r)
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	return int32(browserChromeHeight) * int32(dpi) / 96
}

type winRect struct{ Left, Top, Right, Bottom int32 }

type nativeContentManager struct {
	mu              sync.Mutex
	parent          uintptr
	shellHWND       uintptr
	dataPath        string
	shell           shellWebView
	tsConnected     func() bool
	prepareDownload func(string, []*http.Cookie) (string, error)
	linkMenuAction  func(*nativeContentView, string, bool)
	findOnTab       func(string)
	browserActive   string
	views           map[string]*nativeContentView
}

func newNativeContentManager(parent uintptr, shellHWND uintptr, dataPath string, shell shellWebView) (*nativeContentManager, error) {
	if parent == 0 || shellHWND == 0 {
		return nil, fmt.Errorf("missing parent/shell HWND")
	}
	m := &nativeContentManager{parent: parent, shellHWND: shellHWND, dataPath: dataPath, shell: shell, views: map[string]*nativeContentView{}}
	return m, nil
}

func (m *nativeContentManager) Ensure(tabID string) browserContentView {
	m.mu.Lock()
	if v := m.views[tabID]; v != nil {
		m.mu.Unlock()
		log.Printf("content: Ensure %s -> reusing existing view", tabID)
		return v
	}
	m.mu.Unlock()

	// Create the WebView2 view WITHOUT holding m.mu. newNativeContentView runs a
	// nested message loop inside edge.Embed; while it pumps, the shell can invoke
	// bindings (e.g. womprat_setChromeHeight -> resizeAll) that also lock m.mu on
	// this same UI thread. Holding the lock across the pump self-deadlocks. We
	// re-acquire only to publish the finished view.
	log.Printf("content: Ensure %s -> creating new view (parent=0x%x dataPath=%q)", tabID, m.parent, m.dataPath)
	v, err := newNativeContentView(m.parent, m.dataPath, tabID, m.shell, m.tsConnected, m.prepareDownload, m.linkMenuAction)
	if err != nil {
		log.Printf("content WebView for %s unavailable: %v", tabID, err)
		if m.shell != nil {
			m.shell.Eval(fmt.Sprintf("window.wompratContentError(%s,%s)", jsString(tabID), jsString(err.Error())))
		}
		return nilContentView{}
	}
	v.Hide()
	v.findOnTab = m.findOnTab

	m.mu.Lock()
	if existing := m.views[tabID]; existing != nil {
		// A re-entrant Ensure for the same tab raced during the pump; keep the
		// first view and discard this duplicate.
		m.mu.Unlock()
		v.Destroy()
		return existing
	}
	m.views[tabID] = v
	m.mu.Unlock()
	return v
}

func (m *nativeContentManager) Get(tabID string) browserContentView {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v := m.views[tabID]; v != nil {
		return v
	}
	return nil
}

func (m *nativeContentManager) Show(tabID string) {
	m.mu.Lock()
	m.browserActive = tabID
	views := make(map[string]*nativeContentView, len(m.views))
	for id, v := range m.views {
		views[id] = v
	}
	m.mu.Unlock()
	m.resizeAll()
	for id, v := range views {
		if id == tabID {
			v.Show()
		} else {
			v.Hide()
		}
	}
}

func (m *nativeContentManager) HideAll() {
	m.mu.Lock()
	m.browserActive = ""
	views := make([]*nativeContentView, 0, len(m.views))
	for _, v := range m.views {
		views = append(views, v)
	}
	m.mu.Unlock()
	m.resizeAll()
	for _, v := range views {
		v.Hide()
	}
}

func (m *nativeContentManager) Destroy(tabID string) {
	m.mu.Lock()
	v := m.views[tabID]
	delete(m.views, tabID)
	wasActive := m.browserActive == tabID
	if wasActive {
		m.browserActive = ""
	}
	m.mu.Unlock()
	if v != nil {
		v.Destroy()
	}
	if wasActive {
		// The active browser view is gone; restore the shell to full height so
		// settings/terminal/home are not left clipped behind a stale chrome-only
		// shell layout.
		m.resizeAll()
	}
}

func nativeClientRect(hwnd uintptr, context string) (winRect, bool) {
	var r winRect
	if ret, _, err := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ret == 0 {
		log.Printf("%s get client rect failed: %v", context, err)
		return winRect{}, false
	}
	return r, true
}

func nativeSetWindowPos(hwnd, insertAfter uintptr, x, y, width, height int32, flags uintptr, context string) bool {
	if ret, _, err := procSetWindowPos.Call(hwnd, insertAfter, uintptr(x), uintptr(y), uintptr(width), uintptr(height), flags); ret == 0 {
		log.Printf("%s set window pos failed: %v", context, err)
		return false
	}
	return true
}

func nativeShowWindow(hwnd uintptr, cmd uintptr, context string) bool {
	if ret, _, err := procShowWindow.Call(hwnd, cmd); ret == 0 {
		log.Printf("%s show window failed: %v", context, err)
		return false
	}
	return true
}

func (m *nativeContentManager) resizeAll() {
	if m == nil || m.parent == 0 || m.shellHWND == 0 {
		return
	}
	r, ok := nativeClientRect(m.parent, "content manager resize")
	if !ok {
		return
	}
	width := r.Right - r.Left
	height := r.Bottom - r.Top
	chrome := chromePx(m.parent)
	m.mu.Lock()
	active := m.browserActive
	views := make([]*nativeContentView, 0, len(m.views))
	for _, v := range m.views {
		views = append(views, v)
	}
	m.mu.Unlock()
	if active == "" {
		nativeSetWindowPos(m.shellHWND, hwndTop, 0, 0, width, height, swpNoActivate, "shell full resize")
	} else {
		nativeSetWindowPos(m.shellHWND, hwndTop, 0, 0, width, chrome, swpNoActivate, "shell chrome resize")
	}
	if m.shell != nil {
		m.shell.Resize()
	}
	for _, v := range views {
		v.resize()
	}
}

func (m *nativeContentManager) notifyShellResize() {
	if m == nil || m.shell == nil {
		return
	}
	m.shell.Eval("window.wompratOnHostResize && window.wompratOnHostResize()")
}

type nilContentView struct{}

func (nilContentView) Navigate(string) {}
func (nilContentView) GoBack()         {}
func (nilContentView) GoForward()      {}
func (nilContentView) Reload()         {}
func (nilContentView) Zoom(int)        {}
func (nilContentView) Show()           {}
func (nilContentView) Hide()           {}
func (nilContentView) Destroy()        {}

type nativeContentView struct {
	parent                     uintptr
	hwnd                       uintptr
	tabID                      string
	url                        string
	shell                      shellWebView
	downloadShell              shellWebView
	closeLinkMenu              func()
	findOnTab                  func(string)
	tsConnected                func() bool
	edge                       *webview2edge.Chromium
	certificate                certificateDecision
	closeCertificateEvents     func()
	closeNavigationDiagnostics func()
	navigationURL              string
	navigationFailed           bool
	navigationStatus           int32
	navigationGetterError      string
	chromiumError              string
	certificateDiagnostic      string
	certificateSetupError      string
	networkDiagnosticError     string
}

func newNativeContentView(parent uintptr, dataPath, tabID string, shell shellWebView, tsConnected func() bool, prepareDownload func(string, []*http.Cookie) (string, error), linkMenuAction func(*nativeContentView, string, bool)) (*nativeContentView, error) {
	if err := registerChildClass(); err != nil {
		return nil, err
	}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(childClassName)), 0,
		wsChild|wsVisible|wsClipChildren|wsClipSiblings, 0, browserChromeHeight, 100, 100, parent, 0, 0, 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("create content child window: %w", err)
	}
	log.Printf("content: %s child window hwnd=0x%x created; building WebView2 environment", tabID, hwnd)
	cv := &nativeContentView{parent: parent, hwnd: hwnd, tabID: tabID, shell: shell, downloadShell: shell, tsConnected: tsConnected}
	edge := webview2edge.NewChromium()
	edge.DocumentTitleChangedCallback = func(title string) {
		if clean := sanitizeBrowserTitle(title); clean != "" && cv.shell != nil {
			cv.shell.Eval(fmt.Sprintf("window.wompratSetTabTitle(%s,%s)", jsString(cv.tabID), jsString(clean)))
		}
	}
	edge.ProcessFailedCallback = func(kind int32) {
		cv.certificate.clear()
		cv.reportCertificatePrompt()
		log.Printf("content: process failed tab=%s kind=%d", cv.tabID, kind)
		if cv.shell == nil {
			return
		}
		message := "Browser process failed. Close and reopen this tab; restart Womprat if other tabs are affected."
		if kind == 1 || kind == 2 {
			message = "Page renderer stopped responding or exited. Reload this tab to recover."
		}
		cv.shell.Eval(fmt.Sprintf("window.wompratNavigationDone(%s,%s,false,%d,%s)", jsString(cv.tabID), jsString(""), kind, jsString(message)))
	}
	edge.NewWindowRequestedCallback = func(target string) {
		if cv.secondary() && linkMenuAction != nil {
			linkMenuAction(cv, target, false)
			return
		}
		payload, _ := json.Marshal(map[string]string{"wompratBrowserAction": "open", "wompratURL": target})
		if action, targetURL := parseBrowserActionMessage(string(payload)); action == "open" && cv.shell != nil {
			cv.shell.Eval(fmt.Sprintf("window.womprat_newBrowser(%s)", jsString(targetURL)))
		}
	}
	edge.MessageCallback = func(raw string) {
		if action := parseHotkeyMessage(raw); action != "" && cv.secondary() {
			switch action {
			case "find":
				cv.Find()
			case "reload":
				cv.Reload()
			case "back":
				cv.GoBack()
			case "forward":
				cv.GoForward()
			case "zoom":
				switch parseHotkeyArg(raw) {
				case "in":
					cv.Zoom(1)
				case "out":
					cv.Zoom(-1)
				case "reset":
					cv.Zoom(0)
				}
			}
			return
		}
		if action := parseHotkeyMessage(raw); action != "" && cv.shell != nil {
			if action == "find" {
				if cv.findOnTab != nil {
					cv.findOnTab(cv.tabID)
				}
				return
			}
			arg := parseHotkeyArg(raw)
			log.Printf("content: hotkey %s arg=%q tab=%s", action, arg, cv.tabID)
			cv.shell.Eval(fmt.Sprintf("window.wompratBrowserHotkey(%s,%s)", jsString(action), jsString(arg)))
			return
		}
		if action, targetURL := parseBrowserActionMessage(raw); action != "" {
			switch action {
			case "open":
				if cv.secondary() && linkMenuAction != nil {
					linkMenuAction(cv, targetURL, false)
				}
				if cv.shell != nil {
					cv.shell.Eval(fmt.Sprintf("window.womprat_newBrowser(%s)", jsString(targetURL)))
				}
			case "download":
				cv.prepareManagedDownload(targetURL, prepareDownload)
			}
			return
		}
		// Browser content reports its document title and favicon via postMessage so
		// the shell tab can display the page title and icon instead of the raw URL.
		title, favicon := parseTitleMessage(raw)
		if (title != "" || favicon != "") && cv.shell != nil {
			cv.shell.Eval(fmt.Sprintf("window.wompratSetTabMeta(%s,%s,%s)", jsString(cv.tabID), jsString(title), jsString(favicon)))
		}
		// Same-document navigations (fragment/hash, pushState) report the live URL
		// so the address bar stays in sync even without a NavigationCompleted event.
		if url := parseURLMessage(raw); url != "" && cv.shell != nil {
			cv.url = url
			cv.shell.Eval(fmt.Sprintf("window.wompratSyncTabURL(%s,%s)", jsString(cv.tabID), jsString(url)))
		}
	}
	// All browser tabs share the same WebView2 user-data folder as the shell so
	// they share one browser process and one proxy/network configuration. Using a
	// separate environment/folder per tab spawned multiple browser processes and
	// broke proxy-routed connectivity.
	if err := os.MkdirAll(dataPath, 0700); err != nil {
		procDestroyWindow.Call(hwnd)
		return nil, fmt.Errorf("create content data path: %w", err)
	}
	edge.DataPath = dataPath
	log.Printf("content: %s embedding WebView2 (DataPath=%q) — this may pump a nested loop", tabID, dataPath)
	edge.NavigationCompletedCallback = func(_ *webview2edge.ICoreWebView2, args *webview2edge.ICoreWebView2NavigationCompletedEventArgs) {
		// Re-inject the bridge on every completed navigation as well as via Init,
		// because AddScriptToExecuteOnDocumentCreated can miss the very first page
		// (script registration races the first navigation). The bridge self-guards
		// against duplicate listeners.
		if cv.edge != nil {
			cv.edge.Eval(browserTitleReporterJS)
		}
		if cv.secondary() && cv.edge != nil {
			ok, _, _ := args.Result()
			if ok {
				cv.url = cv.edge.GetSource()
			}
			title := browserWindowTitle(cv.url)
			if !ok {
				title = "Navigation failed — " + browserWindowTitle(cv.navigationURL)
			}
			cv.setTitle(title)
			return
		}
		if cv.shell != nil {
			ok, code, resultErr := args.Result()
			cv.navigationFailed = !ok
			cv.navigationStatus = code
			cv.navigationGetterError = ""
			if resultErr != nil {
				cv.navigationGetterError = resultErr.Error()
			}
			var message string
			if !ok {
				message = cv.navigationFailureMessage()
			}
			// Read the live document URL so in-page link clicks / redirects update the
			// shell address bar and tab, instead of leaving the URL we last passed to
			// Navigate(). Only trust it on success (failures may land on chrome-error://).
			if ok && cv.edge != nil {
				if src := cv.edge.GetSource(); src != "" && !strings.HasPrefix(src, "chrome-error://") {
					cv.url = src
					cv.shell.Eval(fmt.Sprintf("window.wompratSyncTabURL(%s,%s)", jsString(cv.tabID), jsString(src)))
				}
			}
			if ok {
				cv.certificate.clear()
			}
			if !ok && cv.certificate.pending.Token != "" {
				message += " Proceeding allows this host and certificate for this browser session, including other tabs."
			}
			log.Printf("content: %s navigation completed url=%q ok=%t webErrorStatus=%d msg=%q", cv.tabID, cv.url, ok, code, message)
			cv.shell.Eval(fmt.Sprintf("window.wompratNavigationDone(%s,%s,%t,%d,%s)",
				jsString(cv.tabID), jsString(cv.url), ok, code, jsString(message)))
			cv.reportCertificatePrompt()
			cv.reportNavState()
		}
	}
	if !edge.Embed(hwnd) {
		edge.Close()
		procDestroyWindow.Call(hwnd)
		return nil, fmt.Errorf("embed content WebView2")
	}
	log.Printf("content: %s WebView2 embedded", tabID)
	cv.edge = edge
	if edge.EventRegistrationError != nil {
		edge.Close()
		procDestroyWindow.Call(hwnd)
		return nil, edge.EventRegistrationError
	}
	closeDiagnostics, diagErr := edge.EnableNavigationDiagnostics(func(uri string) {
		cv.navigationURL = navigationTarget(uri)
		if cv.secondary() {
			cv.setTitle(browserWindowTitle(uri))
		}
		cv.navigationFailed = false
		cv.navigationGetterError = ""
		cv.chromiumError = ""
		cv.certificateDiagnostic = cv.certificateSetupError
	}, func(failure webview2edge.NetworkFailure) {
		if failure.Canceled || navigationTarget(failure.URL) == "" || navigationTarget(failure.URL) != cv.navigationURL {
			return
		}
		cv.chromiumError = failure.ErrorText
		log.Printf("content[%s] Chromium navigation failure url=%q error=%q", tabID, failure.URL, failure.ErrorText)
		if cv.navigationFailed {
			cv.reportNavigationFailure()
		}
	}, func(err error) {
		cv.networkDiagnosticError = err.Error()
		log.Printf("content[%s] network diagnostics: %v", tabID, err)
		if cv.navigationFailed {
			cv.reportNavigationFailure()
		}
	})
	if diagErr != nil {
		cv.networkDiagnosticError = diagErr.Error()
	} else {
		cv.closeNavigationDiagnostics = closeDiagnostics
	}
	if err := edge.PutAreBrowserAcceleratorKeysEnabled(false); err != nil {
		log.Printf("content: disable browser accelerator keys failed: %v", err)
	}
	if linkMenuAction != nil {
		closeMenu, err := edge.InstallLinkMenu(func(raw string) bool { return browserLink(raw) != nil }, func(raw string, newWindow bool) { linkMenuAction(cv, raw, newWindow) })
		if err != nil {
			log.Printf("browser link menu: %v", err)
		} else {
			cv.closeLinkMenu = closeMenu
		}
	}
	edge.Init(browserTitleReporterJS)
	closeEvents, certErr := edge.EnableCertificateErrors(func(uri string) {
		cv.certificate.starting(uri)
		cv.reportCertificatePrompt()
	}, func(info webview2edge.CertificateError) bool {
		if cv.secondary() {
			return false
		}
		if info.Diagnostic != "" {
			cv.certificateDiagnostic = info.Diagnostic
			cv.certificate.pending = certificatePrompt{}
			cv.certificate.grant = certificatePrompt{}
			log.Printf("content[%s] certificate event failed: %s", tabID, info.Diagnostic)
			return false
		}
		token, err := generateSessionToken()
		if err != nil {
			cv.certificateDiagnostic = "Could not create a consent token"
			return false
		}
		allow := cv.certificate.detected(info.URI, info.PEM, info.Status, token)
		if !allow && cv.certificate.pending.Token == "" && certificateURL(info.URI) == cv.certificate.current {
			cv.certificateDiagnostic = fmt.Sprintf("Certificate error %d could not be safely overridden for this navigation", info.Status)
		}
		log.Printf("content[%s] certificate error: status=%d url=%q allowed=%v", tabID, info.Status, info.URI, allow)
		return allow
	})
	if certErr != nil {
		cv.certificateSetupError = certErr.Error()
		cv.certificateDiagnostic = certErr.Error()
		log.Printf("content[%s] certificate exceptions unavailable: %v", tabID, certErr)
	} else {
		cv.closeCertificateEvents = closeEvents
	}
	cv.resize()
	log.Printf("content: created browser WebView for tab %s hwnd=0x%x", tabID, hwnd)
	return cv, nil
}

func (v *nativeContentView) secondary() bool { return v.shell == nil }

func (v *nativeContentView) setTitle(title string) {
	if text, err := windows.UTF16PtrFromString(title); err == nil {
		procSetHostTitle.Call(v.parent, uintptr(unsafe.Pointer(text)))
	}
}

func (v *nativeContentView) chromeInset() int32 {
	if v.secondary() {
		return 0
	}
	return chromePx(v.parent)
}

func (v *nativeContentView) resize() {
	if v == nil || v.parent == 0 || v.hwnd == 0 {
		return
	}
	isWindow, _, _ := procIsWindow.Call(v.hwnd)
	if isWindow == 0 {
		return
	}
	r, ok := nativeClientRect(v.parent, "content view resize")
	if !ok {
		return
	}
	chrome := v.chromeInset()
	width := r.Right - r.Left
	height := r.Bottom - r.Top - chrome
	if height < 0 {
		height = 0
	}
	nativeSetWindowPos(v.hwnd, hwndTop, 0, chrome, width, height, swpNoActivate|swpNoZOrder, "content view resize")
	if v.edge != nil {
		v.edge.Resize()
	}
}

func (v *nativeContentView) prepareManagedDownload(targetURL string, prepare func(string, []*http.Cookie) (string, error)) {
	shell := v.downloadShell
	if v.edge == nil || shell == nil || prepare == nil {
		return
	}
	if !sameHTTPOrigin(v.edge.GetSource(), targetURL) {
		shell.Eval(fmt.Sprintf("window.triggerDownload(%s)", jsString(targetURL)))
		return
	}
	if err := v.edge.GetCookies(targetURL, func(cookies []*http.Cookie, err error) {
		if v.hwnd == 0 {
			return
		}
		if err != nil {
			shell.Eval(fmt.Sprintf("window.wompratDownloadError(%s)", jsString("Could not read browser cookies: "+err.Error())))
			return
		}
		ticket, err := prepare(targetURL, cookies)
		if err != nil {
			shell.Eval(fmt.Sprintf("window.wompratDownloadError(%s)", jsString("Could not prepare download: "+err.Error())))
			return
		}
		shell.Eval(fmt.Sprintf("window.triggerDownload(%s,%s)", jsString(targetURL), jsString(ticket)))
	}); err != nil {
		shell.Eval(fmt.Sprintf("window.wompratDownloadError(%s)", jsString("Could not read browser cookies: "+err.Error())))
	}
}

func (v *nativeContentView) Navigate(url string) {
	if v != nil && v.edge != nil {
		v.certificate.clear()
		v.reportCertificatePrompt()
		v.url = url
		log.Printf("content: tab %s navigate %s", v.tabID, url)
		v.edge.Navigate(url)
	}
}
func (v *nativeContentView) GoBack() {
	if v != nil && v.edge != nil {
		v.certificate.clear()
		v.reportCertificatePrompt()
		v.edge.GoBack()
	}
}
func (v *nativeContentView) GoForward() {
	if v != nil && v.edge != nil {
		v.certificate.clear()
		v.reportCertificatePrompt()
		v.edge.GoForward()
	}
}
func (v *nativeContentView) Find() {
	if v.edge == nil {
		return
	}
	v.edge.Focus()
	if err := v.edge.ShowFind(); err != nil {
		log.Printf("find in page: %v", err)
		if v.shell != nil {
			v.shell.Eval(fmt.Sprintf("window.wompratContentError(%s,%s)", jsString(v.tabID), jsString(err.Error())))
		}
	}
}

func (v *nativeContentView) Zoom(direction int) {
	if v.edge == nil {
		return
	}
	zoom, err := v.edge.GetZoomFactor()
	if err != nil {
		log.Printf("browser zoom read failed: %v", err)
		return
	}
	if direction == 0 {
		zoom = 1
	} else {
		zoom = math.Max(0.3, math.Min(3, math.Round((zoom+float64(direction)*0.1)*10)/10))
	}
	if err := v.edge.PutZoomFactor(zoom); err != nil {
		log.Printf("browser zoom write failed: %v", err)
	}
}

func (v *nativeContentView) Reload() {
	if v != nil && v.edge != nil {
		v.certificate.clear()
		v.reportCertificatePrompt()
		v.edge.Reload()
	}
}

// reportNavState pushes current back/forward availability for this tab to the
// shell so the chrome nav buttons can reflect real session history.
func (v *nativeContentView) reportNavState() {
	if v == nil || v.edge == nil || v.shell == nil {
		return
	}
	v.shell.Eval(fmt.Sprintf("window.wompratSetNavState(%s,%t,%t)",
		jsString(v.tabID), v.edge.CanGoBack(), v.edge.CanGoForward()))
}
func (v *nativeContentView) Show() {
	if v != nil && v.hwnd != 0 {
		r, ok := nativeClientRect(v.parent, "content view show")
		if !ok {
			return
		}
		chrome := v.chromeInset()
		width := r.Right - r.Left
		height := r.Bottom - r.Top - chrome
		if height < 0 {
			height = 0
		}
		// Position with the DPI-correct chrome offset (same as resize) and raise the
		// active browser child above the shell WebView content area. Using the raw
		// CSS constant here previously made the content jump on every tab switch.
		nativeSetWindowPos(v.hwnd, hwndTop, 0, chrome, width, height, swpNoActivate, "content view show")
		nativeShowWindow(v.hwnd, swShow, "content view show")
		if v.edge != nil {
			v.edge.Resize()
			v.reportNavState()
		}
	}
}
func (v *nativeContentView) Hide() {
	if v != nil && v.hwnd != 0 {
		nativeShowWindow(v.hwnd, swHide, "content view hide")
	}
}
func (v *nativeContentView) Destroy() {
	if v != nil && v.hwnd != 0 {
		v.certificate.clear()
		if v.closeCertificateEvents != nil {
			v.closeCertificateEvents()
			v.closeCertificateEvents = nil
		}
		if v.closeNavigationDiagnostics != nil {
			v.closeNavigationDiagnostics()
			v.closeNavigationDiagnostics = nil
		}
		if v.closeLinkMenu != nil {
			v.closeLinkMenu()
			v.closeLinkMenu = nil
		}
		if v.edge != nil {
			v.edge.Close()
		}
		procDestroyWindow.Call(v.hwnd)
		v.hwnd = 0
		v.edge = nil
	}
}
