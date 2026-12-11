//go:build windows

package edge

import (
	"testing"
	"unsafe"
)

func TestBrowserUIVtableSlots(t *testing.T) {
	// Slot indexes from the WebView2 1.0.3537.50 SDK header, including IUnknown.
	// These interfaces expose inherited methods; counting only the interface's
	// own methods would call a different COM method on the real runtime.
	var find findCore
	var findEnv findEnvironment
	var session findSession
	var menu linkMenuCore
	var menuEnv linkMenuEnvironment
	var items webContextMenuItems
	var item webContextMenuItem
	var target webContextMenuTarget
	for _, test := range []struct {
		name         string
		offset, slot uintptr
	}{
		{"ICoreWebView2_28.get_Find", unsafe.Offsetof(find.vtbl.GetFind), 135},
		{"ICoreWebView2Environment15.CreateFindOptions", unsafe.Offsetof(findEnv.vtbl.CreateFindOptions), 29},
		{"ICoreWebView2Find.Start", unsafe.Offsetof(session.vtbl.Start), 9},
		{"ICoreWebView2_11.add_ContextMenuRequested", unsafe.Offsetof(menu.vtbl.AddMenu), 100},
		{"ICoreWebView2_11.remove_ContextMenuRequested", unsafe.Offsetof(menu.vtbl.RemoveMenu), 101},
		{"ICoreWebView2Environment9.CreateContextMenuItem", unsafe.Offsetof(menuEnv.vtbl.CreateItem), 19},
		{"ICoreWebView2ContextMenuItemCollection.InsertValueAtIndex", unsafe.Offsetof(items.vtbl.Insert), 6},
		{"ICoreWebView2ContextMenuItem.add_CustomItemSelected", unsafe.Offsetof(item.vtbl.AddSelected), 14},
		{"ICoreWebView2ContextMenuTarget.get_LinkUri", unsafe.Offsetof(target.vtbl.Link), 9},
	} {
		if got := test.offset / unsafe.Sizeof(ComProc(0)); got != test.slot {
			t.Errorf("%s: slot %d, want %d", test.name, got, test.slot)
		}
	}
}
