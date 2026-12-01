//go:build linux && webkitgui

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime/cgo"
	"strings"
	"testing"
	"time"
)

func TestLinuxDispatchStopsBatchAfterClose(t *testing.T) {
	m := &linuxContentManager{}
	m.handle = cgo.NewHandle(m)
	defer m.handle.Delete()
	called := 0
	m.queue = []linuxDispatchEntry{
		{run: m.closeQueue},
		{run: func() { called++ }},
	}
	m.drainQueue()
	m.dispatch(func() { called++ })
	m.drainQueue()
	if called != 0 || !m.closed || len(m.queue) != 0 {
		t.Fatalf("work ran after close: called=%d closed=%v queued=%d", called, m.closed, len(m.queue))
	}
}

func TestLinuxDispatchOrCancelClosedImmediately(t *testing.T) {
	m := &linuxContentManager{closed: true}
	run, cancelled := false, 0
	m.dispatchOrCancel(func() { run = true }, func() { cancelled++ })
	if run || cancelled != 1 {
		t.Fatalf("closed dispatch: run=%v cancellations=%d", run, cancelled)
	}
}

func TestLinuxCloseQueueCancelsPending(t *testing.T) {
	m := &linuxContentManager{}
	m.handle = cgo.NewHandle(m)
	defer m.handle.Delete()
	run, cancelled := false, 0
	m.dispatchOrCancel(func() { run = true }, func() { cancelled++ })
	m.closeQueue()
	m.closeQueue()
	if run || cancelled != 1 || len(m.queue) != 0 || !m.closed {
		t.Fatalf("pending close: run=%v cancellations=%d queued=%d closed=%v", run, cancelled, len(m.queue), m.closed)
	}
}

func TestLinuxCloseQueueCancelsRemainderMidBatch(t *testing.T) {
	m := &linuxContentManager{}
	first, second, cancelled := 0, 0, 0
	m.queue = []linuxDispatchEntry{
		{run: func() { first++; m.closeQueue() }},
		{run: func() { second++ }, cancel: func() { cancelled++ }},
	}
	m.drainQueue()
	if first != 1 || second != 0 || cancelled != 1 || !m.closed {
		t.Fatalf("mid-batch close: first=%d second=%d cancellations=%d closed=%v", first, second, cancelled, m.closed)
	}
}

func TestLinuxBrowserDataHelpersCancelWithoutHandle(t *testing.T) {
	m := &linuxContentManager{closed: true}
	for name, call := range map[string]func() error{
		"clear": func() error { return m.clearBrowserData(0, "") },
		"cookies": func() error {
			_, err := m.cookieDomains()
			return err
		},
	} {
		start := time.Now()
		if err := call(); err == nil || err.Error() != errLinuxBrowserClosed.Error() {
			t.Fatalf("%s on closed manager: %v", name, err)
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("%s on closed manager took %s", name, elapsed)
		}
	}
	linuxQueryMu.Lock()
	remaining := len(linuxQueries)
	linuxQueryMu.Unlock()
	if remaining != 0 {
		t.Fatalf("closed helpers left %d pending queries", remaining)
	}
}

func TestLinuxCloseQueueRetiresStartedQuery(t *testing.T) {
	m := &linuxContentManager{}
	id, pending := registerLinuxQuery(m)
	result := make(chan error, 1)
	go func() {
		_, err := waitLinuxQuery(id, pending, nil, "unused timeout")
		result <- err
	}()

	m.closeQueue()
	select {
	case err := <-result:
		if err == nil || err.Error() != errLinuxBrowserClosed.Error() {
			t.Fatalf("started query on close: %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("started query did not unblock on close")
	}

	linuxQueryResult(id, "late result")
	linuxQueryMu.Lock()
	remaining := len(linuxQueries)
	linuxQueryMu.Unlock()
	if remaining != 0 {
		t.Fatalf("late result retained %d queries", remaining)
	}
}

func TestLinuxQueryHandlerClosedReturnsJSON(t *testing.T) {
	m := &linuxContentManager{closed: true}
	req := httptest.NewRequest(http.MethodPost, "/query", bytes.NewBufferString(`{"tab":"","script":"1+1"}`))
	res := httptest.NewRecorder()
	m.queryHandler(res, req)

	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed query status=%d body=%s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("closed query content type=%q", got)
	}
	var body map[string]string
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != errLinuxBrowserClosed.Error() {
		t.Fatalf("closed query error=%q", body["error"])
	}
}

func TestLinuxQueryHandlerContextCancellationReturnsJSON(t *testing.T) {
	m := &linuxContentManager{}
	m.handle = cgo.NewHandle(m)
	defer m.handle.Delete()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/query", bytes.NewBufferString(`{"tab":"","script":"1+1"}`)).WithContext(ctx)
	res := httptest.NewRecorder()
	m.queryHandler(res, req)

	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("cancelled query status=%d body=%s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("cancelled query content type=%q", got)
	}
	var body map[string]string
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != errLinuxQueryCancelled.Error() {
		t.Fatalf("cancelled query error=%q", body["error"])
	}
	linuxQueryMu.Lock()
	remaining := len(linuxQueries)
	linuxQueryMu.Unlock()
	if remaining != 0 {
		t.Fatalf("cancelled query retained %d registry entries", remaining)
	}
}

func TestLinuxUnknownRPCResolvesPromise(t *testing.T) {
	m := &linuxContentManager{app: &App{}}
	resolved := make(chan string, 1)
	m.shell = &linuxShell{eval: func(js string) { resolved <- js }}
	m.handle = cgo.NewHandle(m)
	defer m.handle.Delete()

	m.handleMessage("", `{"id":73,"name":"notARegisteredRPC","args":[]}`)

	deadline := time.Now().Add(time.Second)
	for {
		m.queueMu.Lock()
		queued := len(m.queue)
		m.queueMu.Unlock()
		if queued != 0 {
			m.drainQueue()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unknown RPC did not queue a Promise resolution")
		}
		time.Sleep(time.Millisecond)
	}

	select {
	case js := <-resolved:
		if js != "window.__wompratResolve(73,null)" {
			t.Fatalf("unexpected resolution: %q", js)
		}
	case <-time.After(time.Second):
		t.Fatal("queued Promise resolution did not run")
	}
}
