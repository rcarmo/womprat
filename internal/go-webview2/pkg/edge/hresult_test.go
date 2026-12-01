package edge

import "testing"

func TestHRESULTFailureBit(t *testing.T) {
	for _, tc := range []struct {
		hr     uintptr
		failed bool
	}{
		{0, false},
		{1, false},
		{0x7fffffff, false},
		{0x80000000, true},
		{0x80004005, true},
		{0xffffffff, true},
	} {
		if got := hresultFailed(tc.hr); got != tc.failed {
			t.Fatalf("hresultFailed(%#x)=%v", tc.hr, got)
		}
	}
}

func TestQueryInterfaceResultClearsFailedOutput(t *testing.T) {
	type sample struct{}
	sentinel := &sample{}
	for _, hr := range []uintptr{0x80004002, 0x80004005} {
		out := sentinel
		if got := queryInterfaceResult(hr, &out); got != nil || out != nil {
			t.Fatalf("HRESULT %#x retained output %p", hr, out)
		}
	}
	out := sentinel
	if got := queryInterfaceResult(0, &out); got != sentinel {
		t.Fatalf("S_OK output=%p", got)
	}
	if queryInterfaceResult[sample](0, nil) != nil {
		t.Fatal("nil output slot accepted")
	}
}
