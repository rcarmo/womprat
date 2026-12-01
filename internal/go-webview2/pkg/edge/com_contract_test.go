//go:build windows

package edge

import (
	"math"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestAddRefPassesReceiver(t *testing.T) {
	var receiver uintptr
	args := &ICoreWebView2NavigationCompletedEventArgs{vtbl: &_ICoreWebView2NavigationCompletedEventArgsVtbl{}}
	args.vtbl.AddRef = testComProc(func(this uintptr) uintptr { receiver = this; return 2 })
	if args.AddRef() != 2 || receiver != uintptr(unsafe.Pointer(args)) {
		t.Fatal("AddRef lost receiver")
	}
}
func TestNavigationGetterFailureIsNotSuccess(t *testing.T) {
	args := &ICoreWebView2NavigationCompletedEventArgs{vtbl: &_ICoreWebView2NavigationCompletedEventArgsVtbl{}}
	args.vtbl.GetIsSuccess = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	if args.IsSuccess() {
		t.Fatal("failed getter reported success")
	}
}
func TestResourceRequestChecksHRESULT(t *testing.T) {
	args := &ICoreWebView2WebResourceRequestedEventArgs{vtbl: &_ICoreWebView2WebResourceRequestedEventArgsVtbl{}}
	args.vtbl.GetRequest = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	if _, err := args.GetRequest(); err == nil {
		t.Fatal("failed HRESULT accepted")
	}
	args.vtbl.PutResponse = testComProc(func(this, response uintptr) uintptr { return 0x80004005 })
	if err := args.PutResponse(nil); err == nil {
		t.Fatal("failed HRESULT accepted")
	}
}

func TestPopupSuppressedEvenWhenURIReadFails(t *testing.T) {
	handled := false
	args := &ICoreWebView2NewWindowRequestedEventArgs{vtbl: &newWindowRequestedArgsVtbl{}}
	args.vtbl.PutHandled = testComProc(func(this, value uintptr) uintptr { handled = value == 1; return 0 })
	args.vtbl.GetUri = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	e := &Chromium{NewWindowRequestedCallback: func(string) { t.Error("callback called with failed URI") }}
	e.NewWindowRequested(nil, args)
	if !handled {
		t.Fatal("default popup was not suppressed")
	}
}

func TestProcessFailureGetterErrorIsReportedAsUnknown(t *testing.T) {
	args := &ICoreWebView2ProcessFailedEventArgs{vtbl: &processFailedArgsVtbl{}}
	args.vtbl.GetProcessFailedKind = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	got := int32(99)
	e := &Chromium{ProcessFailedCallback: func(kind int32) { got = kind }}
	e.ProcessFailed(nil, args)
	if got != -1 {
		t.Fatalf("failure kind=%d", got)
	}
}

func TestDocumentTitleChangedForwardsNativeTitle(t *testing.T) {
	view := &ICoreWebView2{vtbl: &iCoreWebView2Vtbl{}}
	view.vtbl.GetDocumentTitle, _ = comStringProc("Changed by JavaScript")
	var got string
	edge := &Chromium{DocumentTitleChangedCallback: func(title string) { got = title }}
	edge.DocumentTitleChanged(view)
	if got != "Changed by JavaScript" {
		t.Fatalf("title=%q", got)
	}
}

func TestDocumentTitleChangedIgnoresFailedGetter(t *testing.T) {
	view := &ICoreWebView2{vtbl: &iCoreWebView2Vtbl{}}
	view.vtbl.GetDocumentTitle = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	called := false
	edge := &Chromium{DocumentTitleChangedCallback: func(string) { called = true }}
	edge.DocumentTitleChanged(view)
	if called {
		t.Fatal("failed document title getter reached callback")
	}
}

func TestCookieListCallbackChecksHRESULTAndBorrowsList(t *testing.T) {
	if _, err := cookieListToHTTP(0x80004005, nil); err == nil {
		t.Fatal("failed cookie callback accepted")
	}
	released := false
	list := &ICoreWebView2CookieList{vtbl: &iCoreWebView2CookieListVtbl{}}
	list.vtbl.GetCount = testComProc(func(this, out uintptr) uintptr {
		*(*uint32)(comPointer(out)) = 0
		return 0
	})
	list.vtbl.Release = testComProc(func(this uintptr) uintptr { released = true; return 0 })
	cookies, err := cookieListToHTTP(0, list)
	if err != nil || len(cookies) != 0 || released {
		t.Fatalf("cookies=%v err=%v released=%v", cookies, err, released)
	}
}

func comStringProc(value string) (ComProc, func()) {
	utf16, _ := windows.UTF16FromString(value)
	bytes := uintptr(len(utf16) * 2)
	ptr, _, _ := windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemAlloc").Call(bytes)
	for index, char := range utf16 {
		*(*uint16)(comPointer(ptr + uintptr(index*2))) = char
	}
	return testComProc(func(this, out uintptr) uintptr { *(*uintptr)(comPointer(out)) = ptr; return 0 }), func() {}
}

func TestCookieListReleasesOwnedCookiesButNotBorrowedList(t *testing.T) {
	cookieReleased, listReleased := false, false
	cookie := &ICoreWebView2Cookie{vtbl: &iCoreWebView2CookieVtbl{}}
	cookie.vtbl.GetName, _ = comStringProc("session")
	cookie.vtbl.GetValue, _ = comStringProc("secret")
	cookie.vtbl.GetDomain, _ = comStringProc("example.com")
	cookie.vtbl.GetPath, _ = comStringProc("/private")
	cookie.vtbl.GetIsHttpOnly = testComProc(func(this, out uintptr) uintptr { *(*int32)(comPointer(out)) = 1; return 0 })
	cookie.vtbl.GetIsSecure = testComProc(func(this, out uintptr) uintptr { *(*int32)(comPointer(out)) = 1; return 0 })
	cookie.vtbl.GetExpires = testComProc(func(this, out uintptr) uintptr {
		*(*uint64)(comPointer(out)) = math.Float64bits(2_000_000_000)
		return 0
	})
	cookie.vtbl.Release = testComProc(func(this uintptr) uintptr { cookieReleased = true; return 0 })
	list := &ICoreWebView2CookieList{vtbl: &iCoreWebView2CookieListVtbl{}}
	list.vtbl.GetCount = testComProc(func(this, out uintptr) uintptr { *(*uint32)(comPointer(out)) = 1; return 0 })
	list.vtbl.GetItem = testComProc(func(this, index, out uintptr) uintptr {
		*(*uintptr)(comPointer(out)) = uintptr(unsafe.Pointer(cookie))
		return 0
	})
	list.vtbl.Release = testComProc(func(this uintptr) uintptr { listReleased = true; return 0 })
	cookies, err := cookieListToHTTP(0, list)
	if err != nil || len(cookies) != 1 {
		t.Fatalf("cookies=%+v err=%v", cookies, err)
	}
	got := cookies[0]
	if got.Name != "session" || got.Value != "secret" || got.Domain != "example.com" || got.Path != "/private" || !got.HttpOnly || !got.Secure || got.Expires.Unix() != 2_000_000_000 {
		t.Fatalf("cookie=%+v", got)
	}
	if !cookieReleased || listReleased {
		t.Fatalf("released cookie=%v list=%v", cookieReleased, listReleased)
	}
}

func TestCookiePairRejectsHeaderInjection(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"session", "secret", true},
		{"bad\r\nHeader", "secret", false},
		{"session", "bad\r\nHeader", false},
		{"bad=name", "secret", false},
	} {
		if got := validCookiePair(tc.name, tc.value); got != tc.valid {
			t.Fatalf("%q=%q valid=%v", tc.name, tc.value, got)
		}
	}
}

var setLastErrorProc = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetLastError")

func setCOMLastError(value uintptr) {
	setLastErrorProc.Call(value)
}

func TestCOMMethodsUseHRESULTInsteadOfLastError(t *testing.T) {
	settings := &ICoreWebView2Settings{vtbl: &_ICoreWebView2SettingsVtbl{}}
	settings.vtbl.PutIsScriptEnabled = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(0)
		return 0x80004005
	})
	if err := settings.PutIsScriptEnabled(true); err == nil || !strings.Contains(err.Error(), "0x80004005") {
		t.Fatalf("E_FAIL hidden by ERROR_SUCCESS: %v", err)
	}
	settings.vtbl.PutIsScriptEnabled = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(87)
		return 0
	})
	if err := settings.PutIsScriptEnabled(true); err != nil {
		t.Fatalf("S_OK rejected by stale LastError: %v", err)
	}

	controller := &ICoreWebView2Controller{vtbl: &_ICoreWebView2ControllerVtbl{}}
	controller.vtbl.PutIsVisible = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(0)
		return 0x80004005
	})
	if err := controller.PutIsVisible(true); err == nil {
		t.Fatal("controller E_FAIL accepted")
	}
	controller.vtbl.PutIsVisible = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(87)
		return 0
	})
	if err := controller.PutIsVisible(true); err != nil {
		t.Fatalf("controller S_OK rejected: %v", err)
	}

	args := &ICoreWebView2AcceleratorKeyPressedEventArgs{vtbl: &_ICoreWebView2AcceleratorKeyPressedEventArgsVtbl{}}
	args.vtbl.PutHandled = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(0)
		return 0x80004005
	})
	if err := args.PutHandled(true); err == nil {
		t.Fatal("event args E_FAIL accepted")
	}
	args.vtbl.PutHandled = testComProc(func(this, value uintptr) uintptr {
		setCOMLastError(87)
		return 0
	})
	if err := args.PutHandled(true); err != nil {
		t.Fatalf("event args S_OK rejected: %v", err)
	}
}

func TestExtendedSettingsQueryInterfaceDispatch(t *testing.T) {
	base := &ICoreWebViewSettings{vtbl: &_ICoreWebViewSettingsVtbl{}}
	settings2 := &iCoreWebView2Settings2{vtbl: &iCoreWebView2Settings2Vtbl{}}
	settings3 := &iCoreWebView2Settings3{vtbl: &iCoreWebView2Settings3Vtbl{}}
	settings5 := &iCoreWebView2Settings5{vtbl: &iCoreWebView2Settings5Vtbl{}}
	settings6 := &iCoreWebView2Settings6{vtbl: &iCoreWebView2Settings6Vtbl{}}
	queries, releases := 0, 0
	base.vtbl.QueryInterface = testComProc(func(this, iidPtr, out uintptr) uintptr {
		queries++
		if this != uintptr(unsafe.Pointer(base)) {
			t.Fatal("QueryInterface used non-base receiver")
		}
		iid := (*GUID)(comPointer(iidPtr))
		switch *iid {
		case *iidCoreWebView2Settings2:
			*(*uintptr)(comPointer(out)) = uintptr(unsafe.Pointer(settings2))
		case *iidCoreWebView2Settings3:
			*(*uintptr)(comPointer(out)) = uintptr(unsafe.Pointer(settings3))
		case *iidCoreWebView2Settings5:
			*(*uintptr)(comPointer(out)) = uintptr(unsafe.Pointer(settings5))
		case *iidCoreWebView2Settings6:
			*(*uintptr)(comPointer(out)) = uintptr(unsafe.Pointer(settings6))
		default:
			return 0x80004002
		}
		return 0
	})
	for _, v := range []struct {
		ptr  uintptr
		vtbl *_IUnknownVtbl
	}{
		{uintptr(unsafe.Pointer(settings2)), &settings2.vtbl._IUnknownVtbl},
		{uintptr(unsafe.Pointer(settings3)), &settings3.vtbl._IUnknownVtbl},
		{uintptr(unsafe.Pointer(settings5)), &settings5.vtbl._IUnknownVtbl},
		{uintptr(unsafe.Pointer(settings6)), &settings6.vtbl._IUnknownVtbl},
	} {
		want := v.ptr
		v.vtbl.Release = testComProc(func(this uintptr) uintptr {
			if this != want {
				t.Fatalf("release receiver=%x want=%x", this, want)
			}
			releases++
			return 0
		})
	}
	settings2.vtbl.GetUserAgent = testComProc(func(this, out uintptr) uintptr { *(*uintptr)(comPointer(out)) = comStringValue("agent"); return 0 })
	settings2.vtbl.PutUserAgent = testComProc(func(this, value uintptr) uintptr { return 0 })
	settings3.vtbl.GetAreBrowserAcceleratorKeysEnabled = testComProc(func(this, out uintptr) uintptr { *(*int32)(comPointer(out)) = 1; return 0 })
	settings3.vtbl.PutAreBrowserAcceleratorKeysEnabled = testComProc(func(this, value uintptr) uintptr { return 0 })
	settings5.vtbl.GetIsPinchZoomEnabled = testComProc(func(this, out uintptr) uintptr { *(*int32)(comPointer(out)) = 1; return 0 })
	settings5.vtbl.PutIsPinchZoomEnabled = testComProc(func(this, value uintptr) uintptr { return 0 })
	settings6.vtbl.GetIsSwipeNavigationEnabled = testComProc(func(this, out uintptr) uintptr { *(*int32)(comPointer(out)) = 1; return 0 })
	settings6.vtbl.PutIsSwipeNavigationEnabled = testComProc(func(this, value uintptr) uintptr { return 0 })
	if ua, err := base.GetUserAgent(); err != nil || ua != "agent" {
		t.Fatalf("user agent=%q err=%v", ua, err)
	}
	if err := base.PutUserAgent("agent"); err != nil {
		t.Fatal(err)
	}
	if ok, err := base.GetAreBrowserAcceleratorKeysEnabled(); err != nil || !ok {
		t.Fatalf("accelerator=%v err=%v", ok, err)
	}
	if err := base.PutAreBrowserAcceleratorKeysEnabled(true); err != nil {
		t.Fatal(err)
	}
	if ok, err := base.GetIsPinchZoomEnabled(); err != nil || !ok {
		t.Fatalf("pinch=%v err=%v", ok, err)
	}
	if err := base.PutIsPinchZoomEnabled(true); err != nil {
		t.Fatal(err)
	}
	if ok, err := base.GetIsSwipeNavigationEnabled(); err != nil || !ok {
		t.Fatalf("swipe=%v err=%v", ok, err)
	}
	if err := base.PutIsSwipeNavigationEnabled(true); err != nil {
		t.Fatal(err)
	}
	if queries != 8 || releases != 8 {
		t.Fatalf("queries=%d releases=%d", queries, releases)
	}
	word := unsafe.Sizeof(ComProc(0))
	var v iCoreWebView2Settings6Vtbl
	if unsafe.Offsetof(v.GetIsPinchZoomEnabled) != 29*word || unsafe.Offsetof(v.GetIsSwipeNavigationEnabled) != 31*word {
		t.Fatal("Settings4/5/6 vtable slots are not in SDK order")
	}
}

func comStringValue(value string) uintptr {
	utf16, _ := windows.UTF16FromString(value)
	bytes := uintptr(len(utf16) * 2)
	ptr, _, _ := windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemAlloc").Call(bytes)
	for index, char := range utf16 {
		*(*uint16)(comPointer(ptr + uintptr(index*2))) = char
	}
	return ptr
}

func TestSettingsBOOLGettersUseWin32WidthAndDecodeValues(t *testing.T) {
	settings := &ICoreWebView2Settings{vtbl: &_ICoreWebView2SettingsVtbl{}}
	for _, value := range []int32{0, 1, 0x100} {
		settings.vtbl.GetIsScriptEnabled = testComProc(func(this, out uintptr) uintptr {
			// A full Win32 BOOL write. A one-byte Go bool output would overwrite
			// the three following stack bytes here.
			*(*int32)(comPointer(out)) = value
			return 0
		})
		got, err := settings.GetIsScriptEnabled()
		if err != nil || got != (value != 0) {
			t.Fatalf("value %d decoded as %v, err=%v", value, got, err)
		}
	}

	legacy := &ICoreWebViewSettings{vtbl: &_ICoreWebViewSettingsVtbl{}}
	legacy.vtbl.GetIsScriptEnabled = testComProc(func(this, out uintptr) uintptr {
		*(*int32)(comPointer(out)) = 1
		return 0
	})
	if got, err := legacy.GetIsScriptEnabled(); err != nil || !got {
		t.Fatalf("legacy BOOL getter=%v err=%v", got, err)
	}

	edge := &Chromium{webview: &ICoreWebView2{vtbl: &iCoreWebView2Vtbl{}}}
	edge.webview.vtbl.GetCanGoBack = testComProc(func(this, out uintptr) uintptr {
		*(*int32)(comPointer(out)) = 1
		return 0
	})
	if !edge.CanGoBack() {
		t.Fatal("CanGoBack ignored BOOL=TRUE")
	}
	edge.webview.vtbl.GetCanGoForward = testComProc(func(this, out uintptr) uintptr {
		*(*int32)(comPointer(out)) = 0
		return 0
	})
	if edge.CanGoForward() {
		t.Fatal("CanGoForward decoded BOOL=FALSE as true")
	}
}

func TestProductionHandlerVtablesAreSingletons(t *testing.T) {
	impl := &Chromium{}
	environment := newICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler(impl)
	controller := newICoreWebView2CreateCoreWebView2ControllerCompletedHandler(impl)
	accelerator := newICoreWebView2AcceleratorKeyPressedEventHandler(impl)
	message := newICoreWebView2WebMessageReceivedEventHandler(impl)
	permission := newICoreWebView2PermissionRequestedEventHandler(impl)
	resource := newICoreWebView2WebResourceRequestedEventHandler(impl)
	navigation := newICoreWebView2NavigationCompletedEventHandler(impl)
	newWindow := newICoreWebView2NewWindowRequestedEventHandler(impl)
	process := newICoreWebView2ProcessFailedEventHandler(impl)
	for iteration := 0; iteration < 100; iteration++ {
		if newICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler(impl).vtbl != environment.vtbl ||
			newICoreWebView2CreateCoreWebView2ControllerCompletedHandler(impl).vtbl != controller.vtbl ||
			newICoreWebView2AcceleratorKeyPressedEventHandler(impl).vtbl != accelerator.vtbl ||
			newICoreWebView2WebMessageReceivedEventHandler(impl).vtbl != message.vtbl ||
			newICoreWebView2PermissionRequestedEventHandler(impl).vtbl != permission.vtbl ||
			newICoreWebView2WebResourceRequestedEventHandler(impl).vtbl != resource.vtbl ||
			newICoreWebView2NavigationCompletedEventHandler(impl).vtbl != navigation.vtbl ||
			newICoreWebView2NewWindowRequestedEventHandler(impl).vtbl != newWindow.vtbl ||
			newICoreWebView2ProcessFailedEventHandler(impl).vtbl != process.vtbl {
			t.Fatalf("handler vtable changed on construction %d", iteration)
		}
	}
}

func TestCallbackHandlersQueryInterfaceCorrectly(t *testing.T) {
	chromium := &Chromium{}
	out := uintptr(123)
	if hr := chromium.QueryInterface(uintptr(unsafe.Pointer(iidIUnknown)), uintptr(unsafe.Pointer(&out))); hr != 0x80004002 || out != 0 {
		t.Fatalf("Chromium IUnknown QueryInterface hr=%#x out=%#x", hr, out)
	}
	if hr := chromium.QueryInterface(0, 0); hr != 0x80004003 {
		t.Fatalf("Chromium null output QueryInterface hr=%#x", hr)
	}

	e := &Chromium{}
	h := newICoreWebView2NavigationCompletedEventHandler(e)
	for _, tc := range []struct {
		iid  *GUID
		want uintptr
	}{{iidIUnknown, uintptr(unsafe.Pointer(h))}, {handlerNavigationCompletedIID, uintptr(unsafe.Pointer(h))}} {
		if hr, _, _ := h.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(tc.iid)), uintptr(unsafe.Pointer(&out))); hr != 0 || out != tc.want {
			t.Fatalf("QueryInterface hr=%#x out=%x", hr, out)
		}
	}
	other := NewGUID("{01234567-89ab-cdef-0123-456789abcdef}")
	out = 123
	if hr, _, _ := h.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(other)), uintptr(unsafe.Pointer(&out))); hr != 0x80004002 || out != 0 {
		t.Fatalf("wrong IID hr=%#x out=%x", hr, out)
	}
}

func TestCOMIntegerAndPackedStructABIs(t *testing.T) {
	args := &ICoreWebView2AcceleratorKeyPressedEventArgs{vtbl: &_ICoreWebView2AcceleratorKeyPressedEventArgsVtbl{}}
	args.vtbl.GetVirtualKey = testComProc(func(this, out uintptr) uintptr {
		*(*uint32)(comPointer(out)) = 0x10000
		return 0
	})
	if key, err := args.GetVirtualKey(); err != nil || key != 0x10000 {
		t.Fatalf("virtual key=%#x err=%v", key, err)
	}
	args.vtbl.GetPhysicalKeyStatus = testComProc(func(this, out uintptr) uintptr {
		raw := (*struct{ RepeatCount, ScanCode, Extended, Menu, WasDown, Released int32 })(comPointer(out))
		raw.RepeatCount, raw.ScanCode = 2, 0x1f
		raw.Extended, raw.Menu, raw.WasDown, raw.Released = 0x100, 1, 0x10000, 1
		return 0
	})
	status, err := args.GetPhysicalKeyStatus()
	if err != nil || status.RepeatCount != 2 || status.ScanCode != 0x1f || !status.IsExtendedKey || !status.IsMenuKeyDown || !status.WasKeyDown || !status.IsKeyReleased {
		t.Fatalf("physical status=%+v err=%v", status, err)
	}

	controller := &ICoreWebView2Controller2{vtbl: &_ICoreWebView2Controller2Vtbl{}}
	controller.vtbl.GetDefaultBackgroundColor = testComProc(func(this, out uintptr) uintptr {
		*(*COREWEBVIEW2_COLOR)(comPointer(out)) = COREWEBVIEW2_COLOR{A: 0x11, R: 0x22, G: 0x33, B: 0x44}
		return 0
	})
	color, err := controller.GetDefaultBackgroundColor()
	if err != nil || *color != (COREWEBVIEW2_COLOR{A: 0x11, R: 0x22, G: 0x33, B: 0x44}) {
		t.Fatalf("color=%+v err=%v", color, err)
	}
	var packed uintptr
	controller.vtbl.PutDefaultBackgroundColor = testComProc(func(this, value uintptr) uintptr { packed = value; return 0 })
	if err := controller.PutDefaultBackgroundColor(*color); err != nil || packed != 0x44332211 {
		t.Fatalf("packed color=%#x err=%v", packed, err)
	}
}

func TestQueryInterfaceFailuresClearGarbageOutputs(t *testing.T) {
	controllerSentinel := &ICoreWebView2Controller2{}
	controller := &ICoreWebView2Controller{vtbl: &_ICoreWebView2ControllerVtbl{}}
	controller.vtbl.QueryInterface = testComProc(func(this, iid, out uintptr) uintptr {
		*(**ICoreWebView2Controller2)(comPointer(out)) = controllerSentinel
		return 0x80004002
	})
	if controller.GetICoreWebView2Controller2() != nil {
		t.Fatal("controller QueryInterface failure returned garbage pointer")
	}
	if (*ICoreWebView2Controller)(nil).GetICoreWebView2Controller2() != nil {
		t.Fatal("nil controller QueryInterface returned an interface")
	}

	viewSentinel := &ICoreWebView2_3{}
	view := &ICoreWebView2{vtbl: &iCoreWebView2Vtbl{}}
	view.vtbl.QueryInterface = testComProc(func(this, iid, out uintptr) uintptr {
		*(**ICoreWebView2_3)(comPointer(out)) = viewSentinel
		return 0x80004002
	})
	if view.GetICoreWebView2_3() != nil {
		t.Fatal("WebView QueryInterface failure returned garbage pointer")
	}
	if (*ICoreWebView2)(nil).GetICoreWebView2_3() != nil {
		t.Fatal("nil WebView QueryInterface returned an interface")
	}
}

func TestUnreadablePermissionKindCannotUseGlobalGrant(t *testing.T) {
	args := &iCoreWebView2PermissionRequestedEventArgs{vtbl: &iCoreWebView2PermissionRequestedEventArgsVtbl{}}
	args.vtbl.GetPermissionKind = testComProc(func(this, out uintptr) uintptr { return 0x80004005 })
	var state uintptr
	args.vtbl.PutState = testComProc(func(this, value uintptr) uintptr { state = value; return 0 })
	grant := CoreWebView2PermissionStateAllow
	e := &Chromium{globalPermission: &grant}
	e.PermissionRequested(nil, args)
	if state != uintptr(CoreWebView2PermissionStateDeny) {
		t.Fatalf("state=%d", state)
	}
}
