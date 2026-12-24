//go:build linux

package webview

/*
#include "native_linux.h"
*/
import "C"

import (
	"net/http"
	"strings"
	"sync"
	"unsafe"
)

// SchemeHandler answers one outlookgo:// request. It runs on its own goroutine
// and must call finish exactly once.
type SchemeHandler = func(method, uri string, body []byte, finish func(status int, header http.Header, body []byte))

var (
	schemeMu       sync.Mutex
	schemeHandlers = map[uintptr]SchemeHandler{}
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
	schemeMu.Lock()
	fn := schemeHandlers[uintptr(data)]
	schemeMu.Unlock()
	if fn == nil {
		finishScheme(request, http.StatusNotFound, nil, nil)
		return
	}
	go fn(C.GoString(method), C.GoString(uri), payload, func(status int, header http.Header, body []byte) {
		finishScheme(request, status, header, body)
	})
}

func finishScheme(request unsafe.Pointer, status int, header http.Header, body []byte) {
	var lines strings.Builder
	clean := strings.NewReplacer("\n", " ", "\r", " ")
	for name, values := range header {
		for _, v := range values {
			lines.WriteString(name + ": " + clean.Replace(v) + "\n")
		}
	}
	cHeaders := C.CString(lines.String())
	defer C.free(unsafe.Pointer(cHeaders))
	var data *C.char
	if len(body) > 0 {
		data = (*C.char)(unsafe.Pointer(&body[0])) // copied before the call returns
	}
	C.og_scheme_finish(request, data, C.int(len(body)), cHeaders, C.int(status))
}

// SetSchemeHandler registers the handler for outlookgo:// requests (the UI and
// its API, served in-process). The callback may finish asynchronously.
func (w *WebView) SetSchemeHandler(fn SchemeHandler) {
	target := uintptr(w.ptr)
	schemeMu.Lock()
	defer schemeMu.Unlock()
	if fn == nil {
		delete(schemeHandlers, target)
	} else {
		schemeHandlers[target] = fn
	}
}
