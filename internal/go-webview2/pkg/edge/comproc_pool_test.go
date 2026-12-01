//go:build windows

package edge

import (
	"reflect"
	"sync"
)

const testComProcSlots = 40

var testComProcState struct {
	sync.RWMutex
	next [7]int
	fn   [7][testComProcSlots]reflect.Value
}

// testComProc accepts the same callback shapes as NewComProc but dispatches
// through package-level callback thunks. This keeps repeated -count test runs
// from exhausting syscall.NewCallback's process-wide callback table.
func testComProc(fn any) ComProc {
	value := reflect.ValueOf(fn)
	arity := value.Type().NumIn()
	if arity >= len(testComProcState.next) {
		panic("test COM callback has too many arguments")
	}
	testComProcState.Lock()
	index := testComProcState.next[arity] % testComProcSlots
	testComProcState.next[arity]++
	testComProcState.fn[arity][index] = value
	testComProcState.Unlock()
	return testComProcPool[arity][index]
}

func callTestComProc(arity, index int, args ...uintptr) uintptr {
	testComProcState.RLock()
	fn := testComProcState.fn[arity][index]
	testComProcState.RUnlock()
	if !fn.IsValid() {
		panic("uninitialized test COM callback")
	}
	fnType := fn.Type()
	in := make([]reflect.Value, arity)
	for i, arg := range args {
		argType := fnType.In(i)
		switch argType.Kind() {
		case reflect.Uintptr:
			in[i] = reflect.ValueOf(arg).Convert(argType)
		case reflect.Pointer:
			in[i] = reflect.NewAt(argType.Elem(), comPointer(arg))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			value := reflect.New(argType).Elem()
			value.SetUint(uint64(arg))
			in[i] = value
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			value := reflect.New(argType).Elem()
			value.SetInt(int64(arg))
			in[i] = value
		default:
			panic("unsupported test COM callback argument type")
		}
	}
	return uintptr(fn.Call(in)[0].Uint())
}

var testComProcPool = [7][testComProcSlots]ComProc{
	{}, {}, {}, {}, {}, {}, {},
}

func init() {
	for slot := 0; slot < testComProcSlots; slot++ {
		i := slot
		testComProcPool[0][i] = NewComProc(func() uintptr { return callTestComProc(0, i) })
		testComProcPool[1][i] = NewComProc(func(a0 uintptr) uintptr { return callTestComProc(1, i, a0) })
		testComProcPool[2][i] = NewComProc(func(a0, a1 uintptr) uintptr { return callTestComProc(2, i, a0, a1) })
		testComProcPool[3][i] = NewComProc(func(a0, a1, a2 uintptr) uintptr { return callTestComProc(3, i, a0, a1, a2) })
		testComProcPool[4][i] = NewComProc(func(a0, a1, a2, a3 uintptr) uintptr { return callTestComProc(4, i, a0, a1, a2, a3) })
		testComProcPool[5][i] = NewComProc(func(a0, a1, a2, a3, a4 uintptr) uintptr { return callTestComProc(5, i, a0, a1, a2, a3, a4) })
		testComProcPool[6][i] = NewComProc(func(a0, a1, a2, a3, a4, a5 uintptr) uintptr { return callTestComProc(6, i, a0, a1, a2, a3, a4, a5) })
	}
}
