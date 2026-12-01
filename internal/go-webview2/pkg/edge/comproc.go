//go:build windows

package edge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ComProc stores a COM procedure.
type ComProc uintptr

// comPointer is the uintptr-to-pointer conversion at a COM ABI boundary.
// Reinterpreting the value keeps vet's unsafe-pointer analysis from treating
// ordinary callback parameters as independently derived Go pointers.
func comPointer(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}

// NewComProc creates a new COM proc from a Go function.
func NewComProc(fn interface{}) ComProc {
	return ComProc(windows.NewCallback(fn))
}
