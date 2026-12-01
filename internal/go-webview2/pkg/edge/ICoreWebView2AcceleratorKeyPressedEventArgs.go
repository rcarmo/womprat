//go:build windows

package edge

import "unsafe"

type _ICoreWebView2AcceleratorKeyPressedEventArgsVtbl struct {
	_IUnknownVtbl
	GetKeyEventKind      ComProc
	GetVirtualKey        ComProc
	GetKeyEventLParam    ComProc
	GetPhysicalKeyStatus ComProc
	GetHandled           ComProc
	PutHandled           ComProc
}

type ICoreWebView2AcceleratorKeyPressedEventArgs struct {
	vtbl *_ICoreWebView2AcceleratorKeyPressedEventArgsVtbl
}

func (i *ICoreWebView2AcceleratorKeyPressedEventArgs) AddRef() uintptr {
	r, _, _ := i.vtbl.AddRef.Call(uintptr(unsafe.Pointer(i)))
	return r
}

func (i *ICoreWebView2AcceleratorKeyPressedEventArgs) GetKeyEventKind() (COREWEBVIEW2_KEY_EVENT_KIND, error) {

	var keyEventKind COREWEBVIEW2_KEY_EVENT_KIND
	hr, _, _ := i.vtbl.GetKeyEventKind.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&keyEventKind)),
	)
	if hresultFailed(hr) {
		return 0, hresultError("GetKeyEventKind", hr)
	}
	return keyEventKind, nil
}

func (i *ICoreWebView2AcceleratorKeyPressedEventArgs) GetVirtualKey() (uint, error) {
	var virtualKey uint32
	hr, _, _ := i.vtbl.GetVirtualKey.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&virtualKey)),
	)
	if hresultFailed(hr) {
		return 0, hresultError("GetVirtualKey", hr)
	}
	return uint(virtualKey), nil
}

func (i *ICoreWebView2AcceleratorKeyPressedEventArgs) GetPhysicalKeyStatus() (COREWEBVIEW2_PHYSICAL_KEY_STATUS, error) {
	var raw struct {
		RepeatCount   uint32
		ScanCode      uint32
		IsExtendedKey int32
		IsMenuKeyDown int32
		WasKeyDown    int32
		IsKeyReleased int32
	}
	hr, _, _ := i.vtbl.GetPhysicalKeyStatus.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&raw)),
	)
	if hresultFailed(hr) {
		return COREWEBVIEW2_PHYSICAL_KEY_STATUS{}, hresultError("GetPhysicalKeyStatus", hr)
	}
	return COREWEBVIEW2_PHYSICAL_KEY_STATUS{
		RepeatCount:   raw.RepeatCount,
		ScanCode:      raw.ScanCode,
		IsExtendedKey: raw.IsExtendedKey != 0,
		IsMenuKeyDown: raw.IsMenuKeyDown != 0,
		WasKeyDown:    raw.WasKeyDown != 0,
		IsKeyReleased: raw.IsKeyReleased != 0,
	}, nil
}

func (i *ICoreWebView2AcceleratorKeyPressedEventArgs) PutHandled(handled bool) error {

	hr, _, _ := i.vtbl.PutHandled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(handled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutHandled", hr)
	}
	return nil
}
