//go:build windows

package edge

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SDK 1.0.3537.50 (WebView2.h). Only the vtable prefix used here is mapped.
type linkMenuCore struct {
	vtbl *struct {
		_IUnknownVtbl
		_                   [97]ComProc
		AddMenu, RemoveMenu ComProc
	}
}
type linkMenuEnvironment struct {
	vtbl *struct {
		_IUnknownVtbl
		_          [16]ComProc
		CreateItem ComProc
	}
}
type webContextMenuArgs struct {
	vtbl *struct {
		_IUnknownVtbl
		Items, Target ComProc
	}
}
type webContextMenuTarget struct {
	vtbl *struct {
		_IUnknownVtbl
		_    [6]ComProc
		Link ComProc
	}
}
type webContextMenuItems struct {
	vtbl *struct {
		_IUnknownVtbl
		Count, At, Remove, Insert ComProc
	}
}
type webContextMenuItem struct {
	vtbl *struct {
		_IUnknownVtbl
		Name                        ComProc
		_                           [10]ComProc
		AddSelected, RemoveSelected ComProc
	}
}

type menuCallback struct {
	vtbl   *menuCallbackVtbl
	iid    *GUID
	invoke func(sender, args uintptr)
}
type menuCallbackVtbl struct {
	_IUnknownVtbl
	Invoke ComProc
}

var menuCallbackFns = menuCallbackVtbl{
	_IUnknownVtbl{
		NewComProc(func(h *menuCallback, iid, out uintptr) uintptr {
			return callbackQueryInterface(uintptr(unsafe.Pointer(h)), iid, out, h.iid, func() uintptr { return 1 })
		}),
		NewComProc(func(*menuCallback) uintptr { return 1 }),
		NewComProc(func(*menuCallback) uintptr { return 1 }),
	},
	NewComProc(func(h *menuCallback, sender, args uintptr) uintptr { h.invoke(sender, args); return 0 }),
}
var (
	iidLinkMenuCore        = NewGUID("{0be78e56-c193-4051-b943-23b460c08bdb}")
	iidLinkMenuEnvironment = NewGUID("{f06f41bf-4b5a-49d8-b9f6-fa16cd29f274}")
	iidMenuRequested       = NewGUID("{04d3fe1d-ab87-42fb-a898-da241d35b63c}")
	iidMenuSelected        = NewGUID("{49e1d0bc-fe9e-4481-b7c2-32324aa21998}")
)

type linkMenuItem struct {
	item     *webContextMenuItem
	callback *menuCallback
	token    _EventRegistrationToken
}

// InstallLinkMenu replaces the stock open-window command on web links with two
// distinct choices. The rest of the WebView2 menu remains native. Only a native
// CustomItemSelected event can trigger the callback, not a WebView message.
// Install and remove on the controller's UI thread (remove before Close).
func (e *Chromium) InstallLinkMenu(valid func(string) bool, open func(string, bool)) (func(), error) {
	noop := func() {}
	if e.webview == nil || e.environment == nil {
		return noop, fmt.Errorf("browser view is not available")
	}
	var view *linkMenuCore
	hr, _, _ := e.webview.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(e.webview)), uintptr(unsafe.Pointer(iidLinkMenuCore)), uintptr(unsafe.Pointer(&view)))
	if queryInterfaceResult(hr, &view) == nil {
		return noop, hresultError("ICoreWebView2_11", hr)
	}
	var env *linkMenuEnvironment
	hr, _, _ = e.environment.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(e.environment)), uintptr(unsafe.Pointer(iidLinkMenuEnvironment)), uintptr(unsafe.Pointer(&env)))
	if queryInterfaceResult(hr, &env) == nil {
		view.vtbl.Release.Call(uintptr(unsafe.Pointer(view)))
		return noop, hresultError("ICoreWebView2Environment9", hr)
	}
	defer env.vtbl.Release.Call(uintptr(unsafe.Pointer(env)))
	var entries [2]linkMenuItem
	var menuRegistered bool
	var menuToken _EventRegistrationToken
	var target string
	var closed bool
	closeMenu := func() {
		if closed {
			return
		}
		closed = true
		target = ""
		if menuRegistered {
			callRemoveEventToken(view.vtbl.RemoveMenu, uintptr(unsafe.Pointer(view)), menuToken)
		}
		for _, entry := range entries {
			if entry.item == nil {
				continue
			}
			if entry.callback != nil {
				callRemoveEventToken(entry.item.vtbl.RemoveSelected, uintptr(unsafe.Pointer(entry.item)), entry.token)
			}
			entry.item.vtbl.Release.Call(uintptr(unsafe.Pointer(entry.item)))
		}
		view.vtbl.Release.Call(uintptr(unsafe.Pointer(view)))
	}
	for index, label := range []string{"Open Link in New Tab", "Open Link in New Window"} {
		text, _ := windows.UTF16PtrFromString(label)
		entry := &entries[index]
		// COREWEBVIEW2_CONTEXT_MENU_ITEM_KIND_COMMAND = 0.
		hr, _, _ = env.vtbl.CreateItem.Call(uintptr(unsafe.Pointer(env)), uintptr(unsafe.Pointer(text)), 0, 0, uintptr(unsafe.Pointer(&entry.item)))
		if hresultFailed(hr) || entry.item == nil {
			closeMenu()
			return noop, hresultError("CreateContextMenuItem", hr)
		}
		callback := &menuCallback{vtbl: &menuCallbackFns, iid: iidMenuSelected, invoke: func(_, _ uintptr) {
			if !closed && target != "" {
				raw := target
				target = ""
				open(raw, index == 1)
			}
		}}
		hr, _, _ = entry.item.vtbl.AddSelected.Call(uintptr(unsafe.Pointer(entry.item)), uintptr(unsafe.Pointer(callback)), uintptr(unsafe.Pointer(&entry.token)))
		if hresultFailed(hr) {
			closeMenu()
			return noop, hresultError("add_CustomItemSelected", hr)
		}
		entry.callback = callback
	}
	callback := &menuCallback{vtbl: &menuCallbackFns, iid: iidMenuRequested, invoke: func(_, args uintptr) {
		target = ""
		if closed || args == 0 {
			return
		}
		a := (*webContextMenuArgs)(comPointer(args))
		var hit *webContextMenuTarget
		hr, _, _ := a.vtbl.Target.Call(args, uintptr(unsafe.Pointer(&hit)))
		if hresultFailed(hr) || hit == nil {
			return
		}
		defer hit.vtbl.Release.Call(uintptr(unsafe.Pointer(hit)))
		uri := readMenuString(hit.vtbl.Link, uintptr(unsafe.Pointer(hit)))
		if !valid(uri) {
			return
		}
		var items *webContextMenuItems
		hr, _, _ = a.vtbl.Items.Call(args, uintptr(unsafe.Pointer(&items)))
		if hresultFailed(hr) || items == nil {
			return
		}
		defer items.vtbl.Release.Call(uintptr(unsafe.Pointer(items)))
		if !replaceOpenLinkItem(items, entries) {
			return
		}
		target = uri
	}}
	hr, _, _ = view.vtbl.AddMenu.Call(uintptr(unsafe.Pointer(view)), uintptr(unsafe.Pointer(callback)), uintptr(unsafe.Pointer(&menuToken)))
	if hresultFailed(hr) {
		closeMenu()
		return noop, hresultError("add_ContextMenuRequested", hr)
	}
	menuRegistered = true
	return func() { closeMenu(); runtime.KeepAlive(callback) }, nil
}

func readMenuString(proc ComProc, receiver uintptr) string {
	var text *uint16
	hr, _, _ := proc.Call(receiver, uintptr(unsafe.Pointer(&text)))
	if hresultFailed(hr) || text == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(text))
	return windows.UTF16PtrToString(text)
}

func replaceOpenLinkItem(items *webContextMenuItems, entries [2]linkMenuItem) bool {
	receiver := uintptr(unsafe.Pointer(items))
	var count uint32
	hr, _, _ := items.vtbl.Count.Call(receiver, uintptr(unsafe.Pointer(&count)))
	if hresultFailed(hr) {
		return false
	}
	var index uint32
	for ; index < count; index++ {
		var item *webContextMenuItem
		hr, _, _ = items.vtbl.At.Call(receiver, uintptr(index), uintptr(unsafe.Pointer(&item)))
		if hresultFailed(hr) || item == nil {
			continue
		}
		name := readMenuString(item.vtbl.Name, uintptr(unsafe.Pointer(item)))
		item.vtbl.Release.Call(uintptr(unsafe.Pointer(item)))
		if name == "openLinkInNewWindow" {
			break
		}
	}
	var offset uint32
	if index == count {
		index = 0
	} else {
		offset = 1
	}
	for i, entry := range entries {
		hr, _, _ = items.vtbl.Insert.Call(receiver, uintptr(index)+uintptr(i), uintptr(unsafe.Pointer(entry.item)))
		if hresultFailed(hr) {
			for j := 0; j < i; j++ {
				items.vtbl.Remove.Call(receiver, uintptr(index))
			}
			return false
		}
	}
	if offset != 0 {
		items.vtbl.Remove.Call(receiver, uintptr(index)+uintptr(len(entries)))
	}
	return true
}
