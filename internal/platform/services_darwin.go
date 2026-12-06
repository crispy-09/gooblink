//go:build darwin

package platform

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
#include "services_darwin.h"
*/
import "C"

import (
	"strings"
	"sync"
	"unsafe"
)

var services struct {
	mu    sync.Mutex
	files func([]string)
	text  func(string)
}

// RegisterServices makes "Send to Phone" in the Services menu call these: files chosen in Finder, or selected
// text (a link among it). The entry itself is declared in Info.plist (NSServices); call once the app runs.
func RegisterServices(files func([]string), text func(string)) error {
	services.mu.Lock()
	services.files, services.text = files, text
	services.mu.Unlock()
	C.pf_services_register()
	return nil
}

//export goServiceFiles
func goServiceFiles(paths *C.char) {
	list := strings.Split(C.GoString(paths), "\n")
	services.mu.Lock()
	f := services.files
	services.mu.Unlock()
	if f != nil && len(list) > 0 && list[0] != "" {
		go f(list)
	}
}

//export goServiceText
func goServiceText(text *C.char) {
	s := C.GoString(text)
	services.mu.Lock()
	f := services.text
	services.mu.Unlock()
	if f != nil {
		go f(s)
	}
}

// tryService calls the provider as the Services menu would (tests).
func tryService(paths []string, text string) string {
	cp := C.CString(strings.Join(paths, "\n"))
	ct := C.CString(text)
	defer C.free(unsafe.Pointer(cp))
	defer C.free(unsafe.Pointer(ct))
	if e := C.pf_services_try(cp, ct); e != nil {
		defer C.free(unsafe.Pointer(e))
		return C.GoString(e)
	}
	return ""
}
