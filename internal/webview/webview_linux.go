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

var (
	schemeMu       sync.Mutex
	schemeHandlers = map[uintptr]func(method, uri string, body []byte, finish func(status int, mime string, body []byte)){}
)

//export ogSchemeHook
func ogSchemeHook(method *C.char, uri *C.char, body *C.char, bodyLen C.int, request unsafe.Pointer, data unsafe.Pointer) {
	if request == nil {
		return
	}
	var payload []byte
	if body != nil && bodyLen >= 0 {
		payload = C.GoBytes(unsafe.Pointer(body), bodyLen)
	}
	target := uintptr(data)
	schemeMu.Lock()
	fn := schemeHandlers[target]
	schemeMu.Unlock()
	if fn == nil {
		C.og_scheme_finish(request, nil, 0, nil, C.int(404))
		return
	}
	go fn(C.GoString(method), C.GoString(uri), payload, func(status int, mime string, body []byte) {
		cMime := C.CString(mime)
		defer C.free(unsafe.Pointer(cMime))
		if len(body) > 0 {
			cBody := C.CBytes(body)
			defer C.free(cBody)
			C.og_scheme_finish(request, (*C.char)(cBody), C.int(len(body)), cMime, C.int(status))
			return
		}
		C.og_scheme_finish(request, nil, 0, cMime, C.int(status))
	})
}

// SetSchemeHandler registers the handler for outlookgo:// requests (the UI and
// its API, served in-process). The callback may finish asynchronously.
func (w *WebView) SetSchemeHandler(fn func(method, uri string, body []byte, finish func(status int, mime string, body []byte))) {
	target := uintptr(w.ptr)
	schemeMu.Lock()
	if fn == nil {
		delete(schemeHandlers, target)
	} else {
		schemeHandlers[target] = fn
	}
	schemeMu.Unlock()
}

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

var (
	timeoutMu       sync.Mutex
	timeoutHandlers = map[uintptr]func(){}
)

//export ogTimeoutHook
func ogTimeoutHook(data unsafe.Pointer) {
	target := uintptr(data)
	timeoutMu.Lock()
	fn := timeoutHandlers[target]
	timeoutMu.Unlock()
	if fn != nil {
		fn()
	}
}

// After schedules fn to run on the GTK main thread in ms milliseconds. The
// window must be running (Run must have been called).
func (w *WebView) After(ms int, fn func()) {
	target := uintptr(w.ptr)
	timeoutMu.Lock()
	timeoutHandlers[target] = fn
	timeoutMu.Unlock()
	C.og_timeout(C.int(ms), w.ptr)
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

// New creates the window. It must be called from the main OS thread
// (call runtime.LockOSThread in main).
func New(title string, width, height int, debug bool) *WebView {
	runtime.LockOSThread()
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	w := &WebView{}
	w.ptr = unsafe.Pointer(C.og_new(cTitle, C.int(width), C.int(height), C.gboolean(boolToInt(debug))))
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
