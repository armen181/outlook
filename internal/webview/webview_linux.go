//go:build linux

// Package webview is a minimal GTK3 + WebKitGTK-4.1 window used by the desktop
// app. It embeds the outlookgo UI in a real native window.
package webview

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include "native_linux.h"
*/
import "C"

import (
	"runtime"
	"sync"
	"unsafe"
)

// WebView is a native window hosting a WebKitGTK view.
type WebView struct {
	ptr unsafe.Pointer
	mu  sync.Mutex
}

var (
	captureMu       sync.Mutex
	captureHandlers = map[uintptr]func(string){}
	captureMarker   byte
)

//export ogCaptureHook
func ogCaptureHook(uri *C.char, data unsafe.Pointer) {
	if uri == nil {
		return
	}
	target := uintptr(data)
	captureMu.Lock()
	fn := captureHandlers[target]
	captureMu.Unlock()
	if fn != nil {
		fn(C.GoString(uri))
	}
}

// EvalJS runs JavaScript in the view and returns the result as a string.
// It must be called from the GTK main thread.
func (w *WebView) EvalJS(script string) string {
	cScript := C.CString(script)
	defer C.free(unsafe.Pointer(cScript))
	res := C.og_eval((*C.og_webview)(w.ptr), cScript)
	if res == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(res))
	return C.GoString(res)
}

// RunJS runs JavaScript in the app's own page without waiting for it. It does
// nothing while another page (sign-in) is shown. Safe from any goroutine.
func (w *WebView) RunJS(script string) {
	w.Dispatch(func() {
		cScript := C.CString(script)
		defer C.free(unsafe.Pointer(cScript))
		C.og_run_js((*C.og_webview)(w.ptr), cScript)
	})
}

// Unload discards the page and ends its web process, which holds most of the
// application's memory. Navigate brings it back. GTK main thread only.
func (w *WebView) Unload() {
	C.og_unload((*C.og_webview)(w.ptr))
}

// SetAuthCapture registers a callback for the app's OAuth redirect
// (msauth://…); the web view never loads such a URL itself.
func (w *WebView) SetAuthCapture(fn func(string)) {
	target := uintptr(w.ptr)
	captureMu.Lock()
	if fn == nil {
		delete(captureHandlers, target)
	} else {
		captureHandlers[target] = fn
	}
	captureMu.Unlock()
	var marker unsafe.Pointer
	if fn != nil {
		marker = unsafe.Pointer(&captureMarker) // non-nil marker
	}
	C.og_set_capture((*C.og_webview)(w.ptr), marker, w.ptr)
}

// Options selects optional features of the window.
type Options struct {
	Debug bool // web inspector
	GPU   bool // draw with the graphics card
}

// New creates the window. It must be called from the main OS thread
// (call runtime.LockOSThread in main).
func New(title string, width, height int, opts Options) *WebView {
	runtime.LockOSThread()
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	w := &WebView{}
	w.ptr = unsafe.Pointer(C.og_new(cTitle, C.int(width), C.int(height), C.gboolean(boolToInt(opts.Debug)), C.gboolean(boolToInt(opts.GPU))))
	return w
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetAppOrigin marks the app's own origin; links outside it open in the
// system browser.
func (w *WebView) SetAppOrigin(origin string) {
	cOrigin := C.CString(origin)
	defer C.free(unsafe.Pointer(cOrigin))
	C.og_set_origin((*C.og_webview)(w.ptr), cOrigin)
}

// SetIcon sets the window icon from a PNG file.
func (w *WebView) SetIcon(path string) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	C.og_set_icon((*C.og_webview)(w.ptr), cPath)
}

// Navigate loads a URL.
func (w *WebView) Navigate(uri string) {
	cURI := C.CString(uri)
	defer C.free(unsafe.Pointer(cURI))
	C.og_navigate((*C.og_webview)(w.ptr), cURI)
}

// Run shows the window and blocks in the GTK main loop until the window closes
// or Terminate is called. When show is false the window starts hidden (the
// tray icon or Present can reveal it).
func (w *WebView) Run(show bool) {
	C.og_run((*C.og_webview)(w.ptr), C.gboolean(boolToInt(show)))
}

// SetCloseToTray keeps the app running (hidden) when the window is closed.
func (w *WebView) SetCloseToTray(v bool) {
	C.og_set_close_to_tray((*C.og_webview)(w.ptr), C.gboolean(boolToInt(v)))
}

// LoadFromThread navigates the webview from any goroutine.
func (w *WebView) LoadFromThread(uri string) {
	cURI := C.CString(uri)
	defer C.free(unsafe.Pointer(cURI))
	C.og_load_from_thread((*C.og_webview)(w.ptr), cURI)
}

// Terminate ends the main loop. Safe to call from any goroutine.
func (w *WebView) Terminate() {
	C.og_terminate_from_thread((*C.og_webview)(w.ptr))
}

// Present raises the window. Safe to call from any goroutine.
func (w *WebView) Present() {
	C.og_show_from_thread((*C.og_webview)(w.ptr))
}

// Destroy releases the native window.
func (w *WebView) Destroy() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ptr != nil {
		C.og_destroy((*C.og_webview)(w.ptr))
		w.ptr = nil
	}
}
