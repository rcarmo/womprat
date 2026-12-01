//go:build windows && (amd64 || arm64)

package edge

func callRemoveEventToken(proc ComProc, receiver uintptr, token _EventRegistrationToken) uintptr {
	hr, _, _ := proc.Call(receiver, uintptr(uint64(token.Value)))
	return hr
}
