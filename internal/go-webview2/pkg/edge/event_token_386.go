//go:build windows && 386

package edge

// EventRegistrationToken is passed by value as two 32-bit stack words on x86.
func callRemoveEventToken(proc ComProc, receiver uintptr, token _EventRegistrationToken) uintptr {
	bits := uint64(token.Value)
	hr, _, _ := proc.Call(receiver, uintptr(uint32(bits)), uintptr(uint32(bits>>32)))
	return hr
}
