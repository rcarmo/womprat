//go:build windows

package edge

import (
	"fmt"
	"log"
	"unsafe"
)

// Slots and IIDs from Microsoft.Web.WebView2 1.0.3537.50 WebView2.h.
// These are prefix views of the SDK vtables, ending at the last slot we use.
type findCore struct {
	vtbl *struct {
		_IUnknownVtbl
		_       [132]ComProc
		GetFind ComProc
	}
}
type findEnvironment struct {
	vtbl *struct {
		_IUnknownVtbl
		_                 [26]ComProc
		CreateFindOptions ComProc
	}
}
type findSession struct {
	vtbl *struct {
		_IUnknownVtbl
		_     [6]ComProc
		Start ComProc
		_, _  ComProc
		Stop  ComProc
	}
}
type findOptions struct{ vtbl *_IUnknownVtbl }

var (
	iidFindCore            = NewGUID("{62e50381-5bf5-51a8-aae0-f20a3a9c8a90}") // ICoreWebView2_28
	iidFindEnvironment     = NewGUID("{2ac5ebfb-e654-5961-a667-7971885c7b27}") // ICoreWebView2Environment15
	iidFindStartCompleted  = NewGUID("{6a90ecaf-44b0-5bd9-8f07-1967e17be9fb}")
	findStartCompletedVtbl = struct {
		_IUnknownVtbl
		Invoke ComProc
	}{
		_IUnknownVtbl{
			NewComProc(func(this, iid, out uintptr) uintptr {
				return callbackQueryInterface(this, iid, out, iidFindStartCompleted, func() uintptr { return 1 })
			}),
			NewComProc(func(uintptr) uintptr { return 1 }),
			NewComProc(func(uintptr) uintptr { return 1 }),
		},
		NewComProc(func(_ uintptr, result uintptr) uintptr {
			if hresultFailed(result) {
				log.Printf("find in page: %v", hresultError("Find.Start", result))
			}
			return 0
		}),
	}
	findStartCompleted = struct{ vtbl unsafe.Pointer }{unsafe.Pointer(&findStartCompletedVtbl)}
)

func (e *Chromium) withFind(use func(*findSession) error) error {
	if e.webview == nil {
		return fmt.Errorf("browser view is not available")
	}
	var core *findCore
	hr, _, _ := e.webview.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(e.webview)), uintptr(unsafe.Pointer(iidFindCore)), uintptr(unsafe.Pointer(&core)))
	if queryInterfaceResult(hr, &core) == nil {
		return fmt.Errorf("Find in page requires an updated Microsoft Edge WebView2 Runtime")
	}
	defer core.vtbl.Release.Call(uintptr(unsafe.Pointer(core)))
	var find *findSession
	hr, _, _ = core.vtbl.GetFind.Call(uintptr(unsafe.Pointer(core)), uintptr(unsafe.Pointer(&find)))
	if hresultFailed(hr) || find == nil {
		return hresultError("get_Find", hr)
	}
	defer find.vtbl.Release.Call(uintptr(unsafe.Pointer(find)))
	return use(find)
}

// ShowFind opens WebView2's own Find bar; the default options start with no term.
func (e *Chromium) ShowFind() error {
	return e.withFind(func(find *findSession) error {
		if e.environment == nil {
			return fmt.Errorf("browser environment is not available")
		}
		var env *findEnvironment
		hr, _, _ := e.environment.vtbl.QueryInterface.Call(uintptr(unsafe.Pointer(e.environment)), uintptr(unsafe.Pointer(iidFindEnvironment)), uintptr(unsafe.Pointer(&env)))
		if queryInterfaceResult(hr, &env) == nil {
			return fmt.Errorf("Find in page requires an updated Microsoft Edge WebView2 Runtime")
		}
		defer env.vtbl.Release.Call(uintptr(unsafe.Pointer(env)))
		var opts *findOptions
		hr, _, _ = env.vtbl.CreateFindOptions.Call(uintptr(unsafe.Pointer(env)), uintptr(unsafe.Pointer(&opts)))
		if hresultFailed(hr) || opts == nil {
			return hresultError("CreateFindOptions", hr)
		}
		defer opts.vtbl.Release.Call(uintptr(unsafe.Pointer(opts)))
		hr, _, _ = find.vtbl.Start.Call(uintptr(unsafe.Pointer(find)), uintptr(unsafe.Pointer(opts)), uintptr(unsafe.Pointer(&findStartCompleted)))
		if hresultFailed(hr) {
			return hresultError("Find.Start", hr)
		}
		return nil
	})
}
