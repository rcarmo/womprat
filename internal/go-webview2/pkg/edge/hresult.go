package edge

import "fmt"

// hresultFailed reports the COM failure bit. The low 32 bits are significant;
// a syscall's GetLastError value is unrelated to a COM method's return value.
func hresultFailed(hr uintptr) bool {
	return int32(hr) < 0
}

func hresultError(method string, hr uintptr) error {
	return fmt.Errorf("%s: HRESULT %#x", method, hr)
}

// queryInterfaceResult accepts an interface output only when QueryInterface
// succeeded and produced a pointer. A failed COM server must not be trusted to
// leave ppvObject cleared.
func queryInterfaceResult[T any](hr uintptr, out **T) *T {
	if out == nil {
		return nil
	}
	if hresultFailed(hr) || *out == nil {
		*out = nil
		return nil
	}
	return *out
}
