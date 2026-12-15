//go:build macapp && cgo

package macos

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
void runWindow(const char *url);
void showError(const char *message);
*/
import "C"
import "unsafe"

func Run(address string) {
	s := C.CString(address)
	defer C.free(unsafe.Pointer(s))
	C.runWindow(s)
}

func Alert(message string) {
	s := C.CString(message)
	defer C.free(unsafe.Pointer(s))
	C.showError(s)
}
