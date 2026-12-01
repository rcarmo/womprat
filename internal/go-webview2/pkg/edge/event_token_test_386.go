//go:build windows && 386

package edge

func testRemoveEventProc(fn func(uintptr, _EventRegistrationToken) uintptr) ComProc {
	return testComProc(func(receiver, low, high uintptr) uintptr {
		return fn(receiver, _EventRegistrationToken{Value: int64(uint64(low) | uint64(high)<<32)})
	})
}
