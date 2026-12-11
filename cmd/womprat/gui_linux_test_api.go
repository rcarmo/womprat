//go:build linux && webkitgui && guittest

package main

/*
#cgo CFLAGS: -DWOMPRAT_GUI_TEST
#include "webkit_linux.h"
#include <stdlib.h>
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"unsafe"
)

func init() { installLinuxGUIAcceptance = installLinuxGUITest }
func installLinuxGUITest(m *linuxContentManager) {
	mux := http.NewServeMux()
	if os.Getenv("WOMPRAT_GUI_FIXTURES") == "1" {
		// guittest-only fixture path. It does not enable release direct dialing.
		allowDirectDial = true
		// Immutable fixture: encode once, rather than distort allocation
		// profiles with PNG compression on each icon request.
		icon := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				icon.SetRGBA(x, y, color.RGBA{R: 80, G: 160, B: 240, A: 255})
			}
		}
		var iconPNG bytes.Buffer
		if err := png.Encode(&iconPNG, icon); err != nil {
			panic(err)
		}
		mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write(iconPNG.Bytes())
		})
		mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			http.SetCookie(w, &http.Cookie{Name: "native", Value: "fixture", Path: "/", HttpOnly: true})
			fmt.Fprintf(w, `<!doctype html><title>Native %s</title><link rel="icon" href="/favicon.ico"><p id="content">Native fixture %s</p><a id="next" href="/page?name=next">Next</a><a id="popup" target="_blank" href="/page?name=popup">Popup</a><a id="download" download href="/download">Download</a>`, r.URL.Query().Get("name"), r.URL.Query().Get("name"))
		})
		mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie("native")
			if err != nil || cookie.Value != "fixture" {
				http.Error(w, "Cookie required", 403)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="native.txt"`)
			fmt.Fprint(w, "native managed download fixture")
		})
		tls := httptest.NewTLSServer(mux)
		fmt.Printf("WOMPRAT_GUI_TLS_URL=%s\n", tls.URL)

	}
	mux.Handle("/quit", m.app.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		m.dispatch(func() { C.womprat_gtk_quit(m.host) })
	})))
	mux.Handle("/fixture-state", m.app.authMiddleware(http.HandlerFunc(m.fixtureState)))
	mux.Handle("/query", m.app.authMiddleware(http.HandlerFunc(m.queryHandler)))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Printf("WOMPRAT_GUI_TEST_URL=http://%s/\n", ln.Addr())
	go http.Serve(ln, mux)
}

func (m *linuxContentManager) fixtureState(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Tab string `json:"tab"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil || !validTabID(request.Tab) {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	text, err := m.awaitLinuxQuery(func(id uintptr) {
		tab := C.CString(request.Tab)
		defer C.free(unsafe.Pointer(tab))
		state := C.womprat_gtk_fixture_state(m.host, tab)
		linuxQueryResult(id, jsString(map[string]any{
			"findOpen": state.open != 0, "findFocused": state.entry_focused != 0,
			"active": state.active != 0, "contentX": int(state.content_x), "contentY": int(state.content_y),
		}))
	}, r.Context().Done(), "native fixture state timed out")
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, text)
}
