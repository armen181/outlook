//go:build linux

package webview

/*
#include "native_linux.h"
*/
import "C"

import (
	"sync"
	"unsafe"
)

// C code cannot hold Go functions; it gets a number to look them up with.
var (
	callbackMu   sync.Mutex
	nextCallback uintptr
	callbacks    = map[uintptr]func(){}
	windowHooks  = map[uintptr]hooks{}
)

type hooks struct {
	visibility func(bool)
	crash      func()
}

//export ogTimeoutHook
func ogTimeoutHook(id C.uintptr_t) {
	callbackMu.Lock()
	fn := callbacks[uintptr(id)]
	delete(callbacks, uintptr(id))
	callbackMu.Unlock()
	if fn != nil {
		fn()
	}
}

//export ogWindowHook
func ogWindowHook(data unsafe.Pointer, event C.int) {
	callbackMu.Lock()
	h := windowHooks[uintptr(data)]
	callbackMu.Unlock()
	switch {
	case event == C.OG_EVENT_CRASHED && h.crash != nil:
		h.crash()
	case event != C.OG_EVENT_CRASHED && h.visibility != nil:
		h.visibility(event == C.OG_EVENT_SHOWN)
	}
}

// After runs fn on the GTK main thread in ms milliseconds.
func (w *WebView) After(ms int, fn func()) {
	callbackMu.Lock()
	nextCallback++
	id := nextCallback
	callbacks[id] = fn
	callbackMu.Unlock()
	C.og_timeout(C.int(ms), C.uintptr_t(id))
}

// Dispatch runs fn on the GTK main thread. Safe to call from any goroutine.
func (w *WebView) Dispatch(fn func()) { w.After(0, fn) }

// OnVisibility registers a callback for the window being shown or hidden. It
// runs on the GTK main thread.
func (w *WebView) OnVisibility(fn func(visible bool)) {
	w.setHooks(func(h *hooks) { h.visibility = fn })
}

// OnCrash registers a callback for the page's process ending unexpectedly. It
// runs on the GTK main thread.
func (w *WebView) OnCrash(fn func()) {
	w.setHooks(func(h *hooks) { h.crash = fn })
}

func (w *WebView) setHooks(change func(*hooks)) {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	h := windowHooks[uintptr(w.ptr)]
	change(&h)
	windowHooks[uintptr(w.ptr)] = h
}

// DownloadsDir returns the user's downloads folder ("" if there is none).
func DownloadsDir() string {
	return C.GoString(C.og_downloads_dir())
}
