//go:build windows

package win32

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// VariantClear 必须已注册进 allProcs，并在释放 VT_BSTR 后把 VARIANT 重置为 VT_EMPTY。
func TestVariantClearRegisteredAndFreesBSTR(t *testing.T) {
	registered := false
	for _, p := range allProcs {
		if p == pVariantClear {
			registered = true
			break
		}
	}
	if !registered {
		t.Fatal("pVariantClear 未登记到 allProcs")
	}
	if err := pVariantClear.Find(); err != nil {
		t.Fatalf("oleaut32!VariantClear 不可用：%v", err)
	}
	b, err := allocBSTR("variant-test")
	if err != nil {
		t.Fatal(err)
	}
	v := uiaVariant{VT: 8, Val: b} // VT_BSTR
	// LazyProc.Call 在成功且 GetLastError==0 时仍会返回非 nil 的 Errno(0)，
	// 因此只以返回的 HRESULT 和 VARIANT 状态为准。
	hr, _, _ := pcall(pVariantClear, uintptr(unsafe.Pointer(&v)))
	if int32(hr) < 0 {
		t.Fatalf("VariantClear 失败：HRESULT=0x%08X", uint32(hr))
	}
	// VariantClear 会把 VT 重置为 VT_EMPTY；联合体字节不保证清零，不做断言。
	if v.VT != 0 {
		t.Fatalf("VariantClear 后 VT 应重置为 VT_EMPTY，实际 %d", v.VT)
	}
}

// uiaGetPropertyString 读取 VT_BSTR 后必须交由 VariantClear 统一释放，
// 不能对同一个 BSTR 再次 SysFreeString（否则 32 位堆会因 double-free 损坏）。
func TestUiaGetPropertyStringClearsVariant(t *testing.T) {
	// BSTR 必须在回调外分配：386 上 runtime 的 syscall 状态挂在 M 上不可重入，
	// 在回调内再调用 SysAllocStringLen 会覆盖外层 COM 调用的返回状态。
	b, err := allocBSTR("hello-uia")
	if err != nil {
		t.Fatal(err)
	}
	var gotProp uintptr
	cb := syscall.NewCallback(func(this, prop, pv uintptr) uintptr {
		gotProp = prop
		v := (*uiaVariant)(unsafe.Pointer(pv))
		v.VT = 8 // VT_BSTR
		v.Val = b
		return 0
	})
	var vtbl [32]uintptr
	vtbl[uiaElemGetPropValue] = cb
	var obj [1]uintptr
	obj[0] = uintptr(unsafe.Pointer(&vtbl[0]))
	s, ok := uiaGetPropertyString(uintptr(unsafe.Pointer(&obj[0])), uiaValueValuePropertyID)
	runtime.KeepAlive(&vtbl)
	runtime.KeepAlive(&obj)
	if !ok || s != "hello-uia" {
		t.Fatalf("uiaGetPropertyString = %q, %v", s, ok)
	}
	if gotProp != uiaValueValuePropertyID {
		t.Fatalf("propID = %d, want %d", gotProp, uiaValueValuePropertyID)
	}
}

// IUIAutomationTextRange::ScrollIntoView 必须带 1 个 BOOL 参数（此处为 alignToTop=1）。
func TestUiaTextRangeScrollIntoViewPassesBOOL(t *testing.T) {
	var gotTop uintptr
	var calls int
	cb := syscall.NewCallback(func(this, top uintptr) uintptr {
		calls++
		gotTop = top
		return 0
	})
	var vtbl [32]uintptr
	vtbl[uiaTextRangeScrollView] = cb
	var obj [1]uintptr
	obj[0] = uintptr(unsafe.Pointer(&vtbl[0]))
	uiaTextRangeScrollIntoView(uintptr(unsafe.Pointer(&obj[0])))
	runtime.KeepAlive(&vtbl)
	runtime.KeepAlive(&obj)
	if calls != 1 {
		t.Fatalf("ScrollIntoView 调用次数 = %d, want 1", calls)
	}
	if gotTop != 1 {
		t.Fatalf("alignToTop = %d, want 1", gotTop)
	}
}
