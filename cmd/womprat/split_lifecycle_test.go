package main

import (
	"os"
	"strings"
	"testing"
)

type fakeContentView struct {
	urls      []string
	shown     int
	hidden    int
	destroyed bool
	backs     int
	forwards  int
	reloads   int
	zooms     []int
	finds     int
}

func (v *fakeContentView) Navigate(url string) { v.urls = append(v.urls, url) }
func (v *fakeContentView) GoBack()             { v.backs++ }
func (v *fakeContentView) GoForward()          { v.forwards++ }
func (v *fakeContentView) Reload()             { v.reloads++ }
func (v *fakeContentView) Zoom(direction int)  { v.zooms = append(v.zooms, direction) }
func (v *fakeContentView) Find()               { v.finds++ }
func (v *fakeContentView) Show()               { v.shown++ }
func (v *fakeContentView) Hide()               { v.hidden++ }
func (v *fakeContentView) Destroy()            { v.destroyed = true }

type fakeContentManager struct {
	views     map[string]*fakeContentView
	shownTabs []string
	hideAlls  int
	destroys  []string
}

func newFakeContentManager() *fakeContentManager {
	return &fakeContentManager{views: map[string]*fakeContentView{}}
}
func (m *fakeContentManager) Ensure(tabID string) browserContentView {
	if m.views[tabID] == nil {
		m.views[tabID] = &fakeContentView{}
	}
	return m.views[tabID]
}
func (m *fakeContentManager) Get(tabID string) browserContentView { return m.views[tabID] }
func (m *fakeContentManager) Show(tabID string) {
	m.shownTabs = append(m.shownTabs, tabID)
	for id, v := range m.views {
		if id == tabID {
			v.Show()
		} else {
			v.Hide()
		}
	}
}
func (m *fakeContentManager) HideAll() {
	m.hideAlls++
	for _, v := range m.views {
		v.Hide()
	}
}
func (m *fakeContentManager) Destroy(tabID string) {
	m.destroys = append(m.destroys, tabID)
	if v := m.views[tabID]; v != nil {
		v.Destroy()
	}
	delete(m.views, tabID)
}

func TestBrowserTabsUseSeparateContentViewsAndSwitchWithoutReload(t *testing.T) {
	app := newTestApp(t)
	manager := newFakeContentManager()
	app.contentViews = manager
	app.newBrowserTab("http://one.example")
	firstID := app.activeTab
	app.newBrowserTab("http://two.example")
	secondID := app.activeTab
	if firstID == secondID || len(manager.views) != 2 {
		t.Fatalf("ids %q/%q views=%d", firstID, secondID, len(manager.views))
	}
	app.switchTab(firstID)
	if got := manager.views[firstID].urls; len(got) != 1 || got[0] != "http://one.example" {
		t.Fatalf("first view reloaded or wrong urls: %#v", got)
	}
	if manager.views[firstID].shown == 0 || manager.views[secondID].hidden == 0 {
		t.Fatalf("visibility first=%+v second=%+v", manager.views[firstID], manager.views[secondID])
	}
}

func TestLocalTabsHideBrowserContentAndCloseDestroysOnlyClosedView(t *testing.T) {
	app := newTestApp(t)
	manager := newFakeContentManager()
	app.contentViews = manager
	app.tabs = []Tab{{ID: "b", Type: "browser", URL: "http://b"}, {ID: "t", Type: "terminal", Host: "h"}}
	manager.Ensure("b")
	app.activeTab = "b"
	app.switchTab("t")
	if manager.hideAlls == 0 {
		t.Fatal("terminal switch did not hide browser content")
	}
	app.tabs = []Tab{{ID: "b", Type: "browser", URL: "http://b"}, {ID: "c", Type: "browser", URL: "http://c"}}
	manager.Ensure("c")
	app.activeTab = "b"
	app.closeTab("b")
	if _, ok := manager.views["b"]; ok {
		t.Fatal("closed browser content view still present")
	}
	if _, ok := manager.views["c"]; !ok {
		t.Fatal("remaining browser content view destroyed")
	}
}

func TestFrontendSplitWebViewShellContracts(t *testing.T) {
	b, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"function activateTab(id, options = {})",
		"womprat_switchTab(id)",
		"window.showBrowserTab = function",
		"womprat_browserBack",
		"womprat_browserReload",
		"browser-placeholder",
		"function setURLProgress(active, _done = false)",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("frontend missing %q", want)
		}
	}
	if strings.Contains(s, "womprat_closeTab(id);\n    return;") {
		t.Fatal("closeTab returns before local UI update")
	}
}

func TestBrowserZoomUsesActiveNativeViewAndDispatch(t *testing.T) {
	a := newTestApp(t)
	manager := newFakeContentManager()
	a.contentViews = manager
	a.tabs = []Tab{{ID: "first", Type: "browser"}, {ID: "second", Type: "browser"}}
	a.activeTab = "first"
	first := manager.Ensure("first").(*fakeContentView)
	second := manager.Ensure("second").(*fakeContentView)
	var queued []func()
	a.dispatch = func(fn func()) { queued = append(queued, fn) }
	for _, direction := range []int{1, -1, 0, 2, -2} {
		a.zoomBrowser(direction)
	}
	if len(queued) != 3 || len(first.zooms) != 0 {
		t.Fatal("zoom bypassed dispatch or accepted invalid direction")
	}
	for _, fn := range queued {
		fn()
	}
	if len(first.zooms) != 3 || first.zooms[0] != 1 || first.zooms[1] != -1 || first.zooms[2] != 0 || len(second.zooms) != 0 {
		t.Fatalf("zoom routing first=%v second=%v", first.zooms, second.zooms)
	}
	a.locked = true
	a.zoomBrowser(1)
	if len(queued) != 3 {
		t.Fatal("zoom accepted while locked")
	}
}

func TestFindUsesOnlyTheActiveUnlockedView(t *testing.T) {
	m := newFakeContentManager()
	view := m.Ensure("browser-1").(*fakeContentView)
	m.Ensure("browser-2")
	var queued func()
	a := &App{contentViews: m, activeTab: "browser-1", dispatch: func(fn func()) { queued = fn }}
	a.findInPage("browser-1")
	a.activeTab = "browser-2"
	queued()
	a.activeTab = "browser-1"
	a.locked = true
	a.findInPage("browser-1")
	queued()
	if view.finds != 0 {
		t.Fatal("stale or locked request reached the view")
	}
	a.locked = false
	a.findInPage("browser-1")
	queued()
	if view.finds != 1 {
		t.Fatalf("view received %d find calls, want 1", view.finds)
	}
}

func TestNativeLinkMenuPolicy(t *testing.T) {
	a := &App{activeTab: "active"}
	if !a.canOpenBrowserLink("active", false) || a.canOpenBrowserLink("inactive", false) || !a.canOpenBrowserLink("secondary", true) {
		t.Fatal("link action did not respect window and tab scope")
	}
	a.locked = true
	if a.canOpenBrowserLink("active", false) || a.canOpenBrowserLink("secondary", true) {
		t.Fatal("locked link action was accepted")
	}
	for _, raw := range []string{"file:///tmp/private", "javascript:alert(1)", "data:text/html,test", "https://user@host/", "https://:443/path", "https://example.com/" + strings.Repeat("q", 4096)} {
		if browserLink(raw) != nil {
			t.Errorf("accepted %q", truncateUTF8Bytes(raw, 90))
		}
	}
	if target := browserLink(" https://host.example:8080/a#anchor "); target == nil || target.Fragment != "anchor" {
		t.Fatalf("lost link destination: %v", target)
	}
	if title := browserWindowTitle("https://host.example:8080/a#anchor"); title != "https://host.example:8080 — Womprat" {
		t.Errorf("title = %q", title)
	}
}
