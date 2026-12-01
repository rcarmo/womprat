//go:build windows
// +build windows

package edge

import (
	"log"
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
)

func (e *Chromium) Resize() {
	if e.controller == nil {
		return
	}
	var bounds w32.Rect
	ret, _, _ := w32.User32GetClientRect.Call(e.hwnd, uintptr(unsafe.Pointer(&bounds)))
	if uint32(ret) == 0 {
		return
	}
	hr := callPutBounds(e.controller, bounds)
	if hresultFailed(hr) {
		log.Printf("Resize failed: %v", hresultError("PutBounds", hr))
	}
}

func callPutBounds(controller *ICoreWebView2Controller, bounds w32.Rect) uintptr {
	hr, _, _ := controller.vtbl.PutBounds.Call(uintptr(unsafe.Pointer(controller)), uintptr(unsafe.Pointer(&bounds)))
	return hr
}
