//go:build windows && 386

package edge

// A double is passed as two stack slots by the x86 stdcall COM ABI, low word
// first. Keep the UINT64 bits separate instead of truncating to one uintptr.
func callPutZoomFactor(proc ComProc, receiver uintptr, bits uint64) uintptr {
	hr, _, _ := proc.Call(receiver, uintptr(uint32(bits)), uintptr(uint32(bits>>32)))
	return hr
}
