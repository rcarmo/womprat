//go:build windows

package edge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ICoreWebviewSettings is the merged settings class

type _ICoreWebViewSettingsVtbl struct {
	_ICoreWebView2SettingsVtbl
}

type iCoreWebView2Settings2Vtbl struct {
	_ICoreWebViewSettingsVtbl
	GetUserAgent ComProc
	PutUserAgent ComProc
}
type iCoreWebView2Settings3Vtbl struct {
	iCoreWebView2Settings2Vtbl
	GetAreBrowserAcceleratorKeysEnabled ComProc
	PutAreBrowserAcceleratorKeysEnabled ComProc
}
type iCoreWebView2Settings4Vtbl struct {
	iCoreWebView2Settings3Vtbl
	GetArePasswordAutosaveEnabled ComProc
	PutArePasswordAutosaveEnabled ComProc
	GetIsGeneralAutofillEnabled   ComProc
	PutIsGeneralAutofillEnabled   ComProc
}
type iCoreWebView2Settings5Vtbl struct {
	iCoreWebView2Settings4Vtbl
	GetIsPinchZoomEnabled ComProc
	PutIsPinchZoomEnabled ComProc
}
type iCoreWebView2Settings6Vtbl struct {
	iCoreWebView2Settings5Vtbl
	GetIsSwipeNavigationEnabled ComProc
	PutIsSwipeNavigationEnabled ComProc
}
type iCoreWebView2Settings2 struct{ vtbl *iCoreWebView2Settings2Vtbl }
type iCoreWebView2Settings3 struct{ vtbl *iCoreWebView2Settings3Vtbl }
type iCoreWebView2Settings5 struct{ vtbl *iCoreWebView2Settings5Vtbl }
type iCoreWebView2Settings6 struct{ vtbl *iCoreWebView2Settings6Vtbl }

var (
	iidCoreWebView2Settings2 = NewGUID("{ee9a0f68-f46c-4e32-ac23-ef8cac224d2a}")
	iidCoreWebView2Settings3 = NewGUID("{fdb5ab74-af33-4854-84f0-0a631deb5eba}")
	iidCoreWebView2Settings5 = NewGUID("{183e7052-1d03-43a0-ab99-98e043b66b39}")
	iidCoreWebView2Settings6 = NewGUID("{11cb3acd-9bc8-43b8-83bf-f40753714f87}")
)

type ICoreWebViewSettings struct {
	vtbl *_ICoreWebViewSettingsVtbl
}

func (i *ICoreWebViewSettings) AddRef() uintptr {
	r, _, _ := i.vtbl.AddRef.Call(uintptr(unsafe.Pointer(i)))
	return r
}

func (i *ICoreWebViewSettings) GetIsScriptEnabled() (bool, error) {
	var isScriptEnabled int32
	hr, _, _ := i.vtbl.GetIsScriptEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&isScriptEnabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetIsScriptEnabled", hr)
	}
	return isScriptEnabled != 0, nil
}

func (i *ICoreWebViewSettings) PutIsScriptEnabled(isScriptEnabled bool) error {

	hr, _, _ := i.vtbl.PutIsScriptEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(isScriptEnabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutIsScriptEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetIsWebMessageEnabled() (bool, error) {
	var isWebMessageEnabled int32
	hr, _, _ := i.vtbl.GetIsWebMessageEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&isWebMessageEnabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetIsWebMessageEnabled", hr)
	}
	return isWebMessageEnabled != 0, nil
}

func (i *ICoreWebViewSettings) PutIsWebMessageEnabled(isWebMessageEnabled bool) error {

	hr, _, _ := i.vtbl.PutIsWebMessageEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(isWebMessageEnabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutIsWebMessageEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetAreDefaultScriptDialogsEnabled() (bool, error) {
	var areDefaultScriptDialogsEnabled int32
	hr, _, _ := i.vtbl.GetAreDefaultScriptDialogsEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&areDefaultScriptDialogsEnabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetAreDefaultScriptDialogsEnabled", hr)
	}
	return areDefaultScriptDialogsEnabled != 0, nil
}

func (i *ICoreWebViewSettings) PutAreDefaultScriptDialogsEnabled(areDefaultScriptDialogsEnabled bool) error {

	hr, _, _ := i.vtbl.PutAreDefaultScriptDialogsEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(areDefaultScriptDialogsEnabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutAreDefaultScriptDialogsEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetIsStatusBarEnabled() (bool, error) {
	var isStatusBarEnabled int32
	hr, _, _ := i.vtbl.GetIsStatusBarEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&isStatusBarEnabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetIsStatusBarEnabled", hr)
	}
	return isStatusBarEnabled != 0, nil
}

func (i *ICoreWebViewSettings) PutIsStatusBarEnabled(isStatusBarEnabled bool) error {

	hr, _, _ := i.vtbl.PutIsStatusBarEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(isStatusBarEnabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutIsStatusBarEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetAreDevToolsEnabled() (bool, error) {
	var areDevToolsEnabled int32
	hr, _, _ := i.vtbl.GetAreDevToolsEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&areDevToolsEnabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetAreDevToolsEnabled", hr)
	}
	return areDevToolsEnabled != 0, nil
}

func (i *ICoreWebViewSettings) PutAreDevToolsEnabled(areDevToolsEnabled bool) error {
	hr, _, _ := i.vtbl.PutAreDevToolsEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(areDevToolsEnabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutAreDevToolsEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetAreDefaultContextMenusEnabled() (bool, error) {
	var enabled int32
	hr, _, _ := i.vtbl.GetAreDefaultContextMenusEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&enabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetAreDefaultContextMenusEnabled", hr)
	}
	return enabled != 0, nil
}

func (i *ICoreWebViewSettings) PutAreDefaultContextMenusEnabled(enabled bool) error {
	hr, _, _ := i.vtbl.PutAreDefaultContextMenusEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(enabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutAreDefaultContextMenusEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetAreHostObjectsAllowed() (bool, error) {
	var allowed int32
	hr, _, _ := i.vtbl.GetAreHostObjectsAllowed.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&allowed)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetAreHostObjectsAllowed", hr)
	}
	return allowed != 0, nil
}

func (i *ICoreWebViewSettings) PutAreHostObjectsAllowed(allowed bool) error {

	hr, _, _ := i.vtbl.PutAreHostObjectsAllowed.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(allowed)),
	)
	if hresultFailed(hr) {
		return hresultError("PutAreHostObjectsAllowed", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetIsZoomControlEnabled() (bool, error) {
	var enabled int32
	hr, _, _ := i.vtbl.GetIsZoomControlEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&enabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetIsZoomControlEnabled", hr)
	}
	return enabled != 0, nil
}

func (i *ICoreWebViewSettings) PutIsZoomControlEnabled(enabled bool) error {

	hr, _, _ := i.vtbl.PutIsZoomControlEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(enabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutIsZoomControlEnabled", hr)
	}
	return nil
}

func (i *ICoreWebViewSettings) GetIsBuiltInErrorPageEnabled() (bool, error) {
	var enabled int32
	hr, _, _ := i.vtbl.GetIsBuiltInErrorPageEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&enabled)),
	)
	if hresultFailed(hr) {
		return false, hresultError("GetIsBuiltInErrorPageEnabled", hr)
	}
	return enabled != 0, nil
}

func (i *ICoreWebViewSettings) PutIsBuiltInErrorPageEnabled(enabled bool) error {

	hr, _, _ := i.vtbl.PutIsBuiltInErrorPageEnabled.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(boolToInt(enabled)),
	)
	if hresultFailed(hr) {
		return hresultError("PutIsBuiltInErrorPageEnabled", hr)
	}
	return nil
}

func querySettings2(i *ICoreWebViewSettings) (*iCoreWebView2Settings2, error) {
	var ext *iCoreWebView2Settings2
	hr, _, _ := i.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(iidCoreWebView2Settings2)), uintptr(unsafe.Pointer(&ext)))
	if hresultFailed(hr) || ext == nil {
		return nil, hresultError("QueryInterface ICoreWebView2Settings2", hr)
	}
	return ext, nil
}
func querySettings3(i *ICoreWebViewSettings) (*iCoreWebView2Settings3, error) {
	var ext *iCoreWebView2Settings3
	hr, _, _ := i.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(iidCoreWebView2Settings3)), uintptr(unsafe.Pointer(&ext)))
	if hresultFailed(hr) || ext == nil {
		return nil, hresultError("QueryInterface ICoreWebView2Settings3", hr)
	}
	return ext, nil
}
func querySettings5(i *ICoreWebViewSettings) (*iCoreWebView2Settings5, error) {
	var ext *iCoreWebView2Settings5
	hr, _, _ := i.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(iidCoreWebView2Settings5)), uintptr(unsafe.Pointer(&ext)))
	if hresultFailed(hr) || ext == nil {
		return nil, hresultError("QueryInterface ICoreWebView2Settings5", hr)
	}
	return ext, nil
}
func querySettings6(i *ICoreWebViewSettings) (*iCoreWebView2Settings6, error) {
	var ext *iCoreWebView2Settings6
	hr, _, _ := i.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(iidCoreWebView2Settings6)), uintptr(unsafe.Pointer(&ext)))
	if hresultFailed(hr) || ext == nil {
		return nil, hresultError("QueryInterface ICoreWebView2Settings6", hr)
	}
	return ext, nil
}

func (i *ICoreWebViewSettings) GetUserAgent() (string, error) {
	ext, err := querySettings2(i)
	if err != nil {
		return "", err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	var value *uint16
	hr, _, _ := ext.vtbl.GetUserAgent.Call(uintptr(unsafe.Pointer(ext)), uintptr(unsafe.Pointer(&value)))
	if hresultFailed(hr) || value == nil {
		return "", hresultError("GetUserAgent", hr)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(value))
	return windows.UTF16PtrToString(value), nil
}
func (i *ICoreWebViewSettings) PutUserAgent(value string) error {
	ptr, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	ext, err := querySettings2(i)
	if err != nil {
		return err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	hr, _, _ := ext.vtbl.PutUserAgent.Call(uintptr(unsafe.Pointer(ext)), uintptr(unsafe.Pointer(ptr)))
	if hresultFailed(hr) {
		return hresultError("PutUserAgent", hr)
	}
	return nil
}
func (i *ICoreWebViewSettings) GetAreBrowserAcceleratorKeysEnabled() (bool, error) {
	ext, err := querySettings3(i)
	if err != nil {
		return false, err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	var value int32
	hr, _, _ := ext.vtbl.GetAreBrowserAcceleratorKeysEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(unsafe.Pointer(&value)))
	if hresultFailed(hr) {
		return false, hresultError("GetAreBrowserAcceleratorKeysEnabled", hr)
	}
	return value != 0, nil
}
func (i *ICoreWebViewSettings) PutAreBrowserAcceleratorKeysEnabled(value bool) error {
	ext, err := querySettings3(i)
	if err != nil {
		return err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	hr, _, _ := ext.vtbl.PutAreBrowserAcceleratorKeysEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(boolToInt(value)))
	if hresultFailed(hr) {
		return hresultError("PutAreBrowserAcceleratorKeysEnabled", hr)
	}
	return nil
}
func (i *ICoreWebViewSettings) GetIsPinchZoomEnabled() (bool, error) {
	ext, err := querySettings5(i)
	if err != nil {
		return false, err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	var value int32
	hr, _, _ := ext.vtbl.GetIsPinchZoomEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(unsafe.Pointer(&value)))
	if hresultFailed(hr) {
		return false, hresultError("GetIsPinchZoomEnabled", hr)
	}
	return value != 0, nil
}
func (i *ICoreWebViewSettings) PutIsPinchZoomEnabled(value bool) error {
	ext, err := querySettings5(i)
	if err != nil {
		return err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	hr, _, _ := ext.vtbl.PutIsPinchZoomEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(boolToInt(value)))
	if hresultFailed(hr) {
		return hresultError("PutIsPinchZoomEnabled", hr)
	}
	return nil
}
func (i *ICoreWebViewSettings) GetIsSwipeNavigationEnabled() (bool, error) {
	ext, err := querySettings6(i)
	if err != nil {
		return false, err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	var value int32
	hr, _, _ := ext.vtbl.GetIsSwipeNavigationEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(unsafe.Pointer(&value)))
	if hresultFailed(hr) {
		return false, hresultError("GetIsSwipeNavigationEnabled", hr)
	}
	return value != 0, nil
}
func (i *ICoreWebViewSettings) PutIsSwipeNavigationEnabled(value bool) error {
	ext, err := querySettings6(i)
	if err != nil {
		return err
	}
	defer ext.vtbl.Release.Call(uintptr(unsafe.Pointer(ext)))
	hr, _, _ := ext.vtbl.PutIsSwipeNavigationEnabled.Call(uintptr(unsafe.Pointer(ext)), uintptr(boolToInt(value)))
	if hresultFailed(hr) {
		return hresultError("PutIsSwipeNavigationEnabled", hr)
	}
	return nil
}
