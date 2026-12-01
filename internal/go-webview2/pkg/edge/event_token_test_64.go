//go:build windows && (amd64 || arm64)

package edge

func testRemoveEventProc(fn func(uintptr, _EventRegistrationToken) uintptr) ComProc {
	return testComProc(func(receiver, value uintptr) uintptr {
		return fn(receiver, _EventRegistrationToken{Value: int64(value)})
	})
}
