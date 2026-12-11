//go:build windows

package main

import (
	"fmt"
	"log"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	hostUser32              = windows.NewLazySystemDLL("user32.dll")
	hostGdi32               = windows.NewLazySystemDLL("gdi32.dll")
	procCreateSolidBrush    = hostGdi32.NewProc("CreateSolidBrush")
	procRegisterClassExW    = hostUser32.NewProc("RegisterClassExW")
	procCreateWindowExWHost = hostUser32.NewProc("CreateWindowExW")
	procDefWindowProcW      = hostUser32.NewProc("DefWindowProcW")
	procShowWindowHost      = hostUser32.NewProc("ShowWindow")
	procUpdateWindow        = hostUser32.NewProc("UpdateWindow")
	procGetMessageW         = hostUser32.NewProc("GetMessageW")
	procTranslateMessage    = hostUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = hostUser32.NewProc("DispatchMessageW")
	procPostQuitMessage     = hostUser32.NewProc("PostQuitMessage")
	procPostHostMessage     = hostUser32.NewProc("PostMessageW")
	procSetHostTitle        = hostUser32.NewProc("SetWindowTextW")
	procSetFocus            = hostUser32.NewProc("SetFocus")
)

// wompratDarkColor is the Fluent dark surface used so the native host/child
// windows do not flash white before WebView2 paints.
const wompratDarkColor = 0x00202020 // COLORREF 0x00BBGGRR for #202020

func darkBrush() windows.Handle {
	h, _, _ := procCreateSolidBrush.Call(uintptr(wompratDarkColor))
	return windows.Handle(h)
}

var childClassName *uint16

func registerChildClass() error {
	if childClassName != nil {
		return nil
	}
	var hinstance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &hinstance); err != nil {
		return fmt.Errorf("get module handle: %w", err)
	}
	var err error
	childClassName, err = windows.UTF16PtrFromString("womprat-child")
	if err != nil {
		return fmt.Errorf("child class name: %w", err)
	}
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		HInstance:     hinstance,
		LpszClassName: childClassName,
		LpfnWndProc: windows.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
			r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
			return r
		}),
		HbrBackground: darkBrush(),
	}
	ret, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if ret == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		return fmt.Errorf("register child class: %w", err)
	}
	return nil
}

const (
	wmDestroy          = 0x0002
	wmClose            = 0x0010
	wmSize             = 0x0005
	wmExitSizeMove     = 0x0232
	wmDpiChanged       = 0x02E0
	wsOverlappedWindow = 0x00CF0000
	cwUseDefault       = ^uintptr(0x7fffffff)
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// This state is owned by the UI thread, including all host callbacks.
var (
	activeHost                                 *nativeContentManager
	primaryHost                                uintptr
	browserWindows                             = map[uintptr]*nativeContentView{}
	creatingBrowserWindow, primaryClosePending bool
	hostClassName                              *uint16
)

func hostWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmSize, wmExitSizeMove, wmDpiChanged:
		if v := browserWindows[hwnd]; v != nil {
			v.resize()
		} else if hwnd == primaryHost && activeHost != nil {
			activeHost.resizeAll()
			activeHost.notifyShellResize()
		}
		return 0
	case wmClose:
		if hwnd == primaryHost {
			// WebView2 embedding pumps messages; don't let its loop consume WM_QUIT.
			if creatingBrowserWindow {
				primaryClosePending = true
				return 0
			}
			for window := range browserWindows {
				closeBrowserWindow(window)
			}
		} else if browserWindows[hwnd] != nil {
			closeBrowserWindow(hwnd)
			return 0
		}
	case wmDestroy:
		if hwnd == primaryHost {
			procPostQuitMessage.Call(0)
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func createHostWindow(title string, width, height int, visible bool) (uintptr, error) {
	var hinstance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &hinstance); err != nil {
		return 0, fmt.Errorf("get module handle: %w", err)
	}
	if hostClassName == nil {
		className, err := windows.UTF16PtrFromString("womprat-host")
		if err != nil {
			return 0, err
		}
		wc := wndClassExW{CbSize: uint32(unsafe.Sizeof(wndClassExW{})), HInstance: hinstance, LpszClassName: className, LpfnWndProc: windows.NewCallback(hostWndProc), HbrBackground: darkBrush()}
		ret, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if ret == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
			return 0, fmt.Errorf("register host class: %w", err)
		}
		hostClassName = className
	}
	windowName, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0, fmt.Errorf("host window title: %w", err)
	}
	hwnd, _, err := procCreateWindowExWHost.Call(0, uintptr(unsafe.Pointer(hostClassName)), uintptr(unsafe.Pointer(windowName)), wsOverlappedWindow,
		cwUseDefault, cwUseDefault, uintptr(width), uintptr(height), 0, 0, uintptr(hinstance), 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("create host window: %w", err)
	}
	if visible {
		showHostWindow(hwnd)
	}
	return hwnd, nil
}

func closeBrowserWindow(hwnd uintptr) {
	if v := browserWindows[hwnd]; v != nil {
		delete(browserWindows, hwnd)
		v.Destroy()
		procDestroyWindow.Call(hwnd)
	}
}

func (m *nativeContentManager) openBrowserWindow(raw string) {
	target := browserLink(raw)
	if target == nil || creatingBrowserWindow || len(browserWindows) >= maxBrowserWindows {
		return
	}
	creatingBrowserWindow = true
	defer func() {
		creatingBrowserWindow = false
		if primaryClosePending {
			primaryClosePending = false
			procPostHostMessage.Call(primaryHost, wmClose, 0, 0)
		}
	}()
	hwnd, err := createHostWindow(browserWindowTitle(target.String()), 1000, 720, false)
	if err != nil {
		log.Printf("browser window: %v", err)
		return
	}
	applyDarkModeToHWND(hwnd)
	applyAppIconToHWND(hwnd)
	view, err := newNativeContentView(hwnd, m.dataPath, newTabID("window"), nil, m.tsConnected, m.prepareDownload, m.linkMenuAction)
	if err != nil || primaryClosePending {
		if view != nil {
			view.Destroy()
		}
		procDestroyWindow.Call(hwnd)
		if err != nil {
			log.Printf("browser window: %v", err)
		}
		return
	}
	view.downloadShell = m.shell
	browserWindows[hwnd] = view
	view.Navigate(target.String())
	view.Show()
	showHostWindow(hwnd)
	view.edge.Focus()
}

func showHostWindow(hwnd uintptr) {
	if ret, _, err := procShowWindowHost.Call(hwnd, swShow); ret == 0 {
		log.Printf("show host window failed: %v", err)
	}
	if ret, _, err := procUpdateWindow.Call(hwnd); ret == 0 {
		log.Printf("update host window failed: %v", err)
	}
}

func resizeChildToClient(parent, child uintptr, top, bottomInset int32) {
	var r winRect
	if ret, _, err := procGetClientRect.Call(parent, uintptr(unsafe.Pointer(&r))); ret == 0 {
		log.Printf("resize child get client rect failed: %v", err)
		return
	}
	width := r.Right - r.Left
	height := r.Bottom - r.Top - top - bottomInset
	if height < 0 {
		height = 0
	}
	if ret, _, err := procSetWindowPos.Call(child, hwndTop, 0, uintptr(top), uintptr(width), uintptr(height), swpNoActivate); ret == 0 {
		log.Printf("resize child set window pos failed: %v", err)
	}
}

func createHostChild(parent uintptr) (uintptr, error) {
	if err := registerChildClass(); err != nil {
		return 0, err
	}
	hwnd, _, err := procCreateWindowExWHost.Call(0, uintptr(unsafe.Pointer(childClassName)), 0,
		wsChild|wsVisible|wsClipChildren|wsClipSiblings, 0, 0, 100, 100, parent, 0, 0, 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("create child window: %w", err)
	}
	return hwnd, nil
}

// uintptrToPointer converts a Win32 handle (HWND as uintptr) to unsafe.Pointer
// for the WebView2 Window option without the direct uintptr->Pointer conversion
// that go vet flags. Window handles are opaque identifiers, not Go pointers.
func uintptrToPointer(u uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}

func runGUI(app *App, shellURL string) {
	log.Printf("gui: creating native host window")
	host, err := createHostWindow("womprat", 1200, 800, true)
	if err != nil {
		log.Fatal(err)
	}
	primaryHost = host
	log.Printf("gui: host hwnd=0x%x", host)
	applyDarkModeToHWND(host)
	applyAppIconToHWND(host)
	shellChild, err := createHostChild(host)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("gui: shell child hwnd=0x%x", shellChild)
	resizeChildToClient(host, shellChild, 0, 0)
	w := webview2.NewWithOptions(webview2.WebViewOptions{Debug: app.config.DebugLog, AutoFocus: true, Window: uintptrToPointer(shellChild), DataPath: webviewDataPath()})
	if w == nil {
		log.Fatal("Failed to create shell WebView2")
	}
	log.Printf("gui: shell WebView2 created")
	defer w.Destroy()
	app.webview = w
	app.dispatch = w.Dispatch
	applyDarkMode(w)
	applyAppIcon(w)
	contentViews, err := newNativeContentManager(host, shellChild, webviewDataPath(), w)
	if err != nil {
		log.Printf("content WebView manager unavailable: %v", err)
	} else {
		contentViews.tsConnected = app.tailscaleConnected
		contentViews.prepareDownload = app.createDownloadTicket
		contentViews.findOnTab = app.findInPage
		contentViews.linkMenuAction = func(source *nativeContentView, raw string, newWindow bool) {
			// Leave the COM callback before creating another controller or changing tabs.
			w.Dispatch(func() {
				if source.hwnd == 0 || !app.canOpenBrowserLink(source.tabID, source.secondary()) {
					return
				}
				if source.secondary() && browserWindows[source.parent] != source {
					return
				}
				if newWindow {
					contentViews.openBrowserWindow(raw)
				} else if target := browserLink(raw); target != nil {
					app.newBrowserTab(target.String())
				}
			})
		}
		app.contentViews = contentViews
		activeHost = contentViews
		contentViews.HideAll()
		log.Printf("gui: native content manager ready (host=0x%x shellChild=0x%x dataPath=%q)", host, shellChild, webviewDataPath())
	}

	w.Bind("womprat_getTabs", app.shellTabs)
	w.Bind("womprat_getNetworkState", func() string {
		app.mu.Lock()
		defer app.mu.Unlock()
		return jsString(map[string]interface{}{"exitNode": app.config.ExitNode, "exitActive": app.exitNodeActive, "tsConnected": app.tsServer != nil})
	})
	w.Bind("womprat_navigate", func(url string) { app.navigateBrowser(url) })
	w.Bind("womprat_switchTab", func(tabID string) { app.switchTab(tabID) })
	w.Bind("womprat_browserBack", func() {
		log.Printf("hotkey: browserBack (active=%s)", app.activeTab)
		if view := app.activeContentView(); view != nil {
			view.GoBack()
		}
	})
	w.Bind("womprat_browserForward", func() {
		log.Printf("hotkey: browserForward (active=%s)", app.activeTab)
		if view := app.activeContentView(); view != nil {
			view.GoForward()
		}
	})
	w.Bind("womprat_browserZoom", app.zoomBrowser)
	w.Bind("womprat_findInPage", app.findInPage)
	w.Bind("womprat_browserReload", func() {
		log.Printf("hotkey: browserReload (active=%s)", app.activeTab)
		if view := app.activeContentView(); view != nil {
			view.Reload()
		}
	})
	w.Bind("womprat_proceedCertificate", func(tabID, token string) bool {
		app.mu.Lock()
		active := app.activeTab == tabID && !app.locked
		app.mu.Unlock()
		if !active {
			return false
		}
		v, ok := app.activeContentView().(*nativeContentView)
		return ok && v.tabID == tabID && v.ProceedCertificate(token)
	})
	w.Bind("womprat_updateTitle", func(title, url, favicon string) { app.updateActiveBrowserTitle(title, url, favicon) })
	w.Bind("womprat_closeTab", func(tabID string) { app.closeTab(tabID) })
	w.Bind("womprat_reorderTab", func(tabID, beforeID string) { app.reorderTab(tabID, beforeID) })
	w.Bind("womprat_forgetTab", func(tabID string) { app.forgetTab(tabID) })
	w.Bind("womprat_newBrowser", func(url string) { app.newBrowserTab(url) })
	w.Bind("womprat_openSettings", func() { app.openSettingsTab() })
	w.Bind("womprat_newTerminal", func(host, user string, port int) { app.newTerminalTab(host, user, port) })
	w.Bind("womprat_newVNC", func(target string) { app.newVNCTab(target) })
	w.Bind("womprat_newRDP", func(target string) { app.newRDPTab(target) })
	w.Bind("womprat_registerLocalTab", func(tabJSON string) { app.registerLocalTab(tabJSON) })
	w.Bind("womprat_goHome", func() { app.goHome() })
	w.Bind("womprat_clearActiveTab", func() { app.clearActiveTab() })
	w.Bind("womprat_setChromeHeight", func(px int) {
		setReportedChromePx(int32(px))
		if activeHost != nil {
			activeHost.resizeAll()
		}
	})
	w.Bind("womprat_focusShell", func() {
		// Move OS keyboard focus to the shell child so the URL bar can receive the
		// caret when triggered from a focused browser content WebView.
		procSetFocus.Call(shellChild)
	})

	log.Printf("gui: navigating shell to %s", shellURL)
	w.Navigate(fmt.Sprintf("%s?v=%d", shellURL, time.Now().UnixMilli()))
	if contentViews != nil {
		contentViews.HideAll()
	}
	// Lay out the shell WebView against the visible host so it paints.
	resizeChildToClient(host, shellChild, 0, 0)
	w.Resize()
	log.Printf("gui: entering run loop")
	w.Run()
}
