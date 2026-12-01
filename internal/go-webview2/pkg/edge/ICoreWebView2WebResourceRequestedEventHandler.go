//go:build windows

package edge

import "unsafe"

type _ICoreWebView2WebResourceRequestedEventHandlerVtbl struct {
	_IUnknownVtbl
	Invoke ComProc
}

type iCoreWebView2WebResourceRequestedEventHandler struct {
	vtbl *_ICoreWebView2WebResourceRequestedEventHandlerVtbl
	impl _ICoreWebView2WebResourceRequestedEventHandlerImpl
}

var handlerWebResourceIID = NewGUID("{ab00b74c-15f1-4646-80e8-e76341d25d71}")

func _ICoreWebView2WebResourceRequestedEventHandlerIUnknownQueryInterface(this *iCoreWebView2WebResourceRequestedEventHandler, refiid, object uintptr) uintptr {
	return callbackQueryInterface(uintptr(unsafe.Pointer(this)), refiid, object, handlerWebResourceIID, this.impl.AddRef)
}

func _ICoreWebView2WebResourceRequestedEventHandlerIUnknownAddRef(this *iCoreWebView2WebResourceRequestedEventHandler) uintptr {
	return this.impl.AddRef()
}

func _ICoreWebView2WebResourceRequestedEventHandlerIUnknownRelease(this *iCoreWebView2WebResourceRequestedEventHandler) uintptr {
	return this.impl.Release()
}

func _ICoreWebView2WebResourceRequestedEventHandlerInvoke(this *iCoreWebView2WebResourceRequestedEventHandler, sender *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) uintptr {
	return this.impl.WebResourceRequested(sender, args)
}

type _ICoreWebView2WebResourceRequestedEventHandlerImpl interface {
	_IUnknownImpl
	WebResourceRequested(sender *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) uintptr
}

var _ICoreWebView2WebResourceRequestedEventHandlerFn = _ICoreWebView2WebResourceRequestedEventHandlerVtbl{
	_IUnknownVtbl{
		NewComProc(_ICoreWebView2WebResourceRequestedEventHandlerIUnknownQueryInterface),
		NewComProc(_ICoreWebView2WebResourceRequestedEventHandlerIUnknownAddRef),
		NewComProc(_ICoreWebView2WebResourceRequestedEventHandlerIUnknownRelease),
	},
	NewComProc(_ICoreWebView2WebResourceRequestedEventHandlerInvoke),
}

func newICoreWebView2WebResourceRequestedEventHandler(impl _ICoreWebView2WebResourceRequestedEventHandlerImpl) *iCoreWebView2WebResourceRequestedEventHandler {
	return &iCoreWebView2WebResourceRequestedEventHandler{
		vtbl: &_ICoreWebView2WebResourceRequestedEventHandlerFn,
		impl: impl,
	}
}
