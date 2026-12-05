//go:build windows

package win32

import (
	"runtime"
	"testing"
	"unsafe"
)

// 32/64 位布局必须和 Win32 头文件一致，否则 SetInformationJobObject
// 返回 ERROR_BAD_LENGTH，内存/CPU 限额和 KillOnClose 会静默失效。
func TestJobExtendedLimitLayout(t *testing.T) {
	wantBasic := uintptr(44)
	wantFull := uintptr(112)
	if runtime.GOARCH == "amd64" {
		wantBasic = 64
		wantFull = 144
	}
	if got := unsafe.Sizeof(jobBasicLimit{}); got != wantBasic {
		t.Fatalf("jobBasicLimit 大小 = %d，期望 %d", got, wantBasic)
	}
	if got := unsafe.Sizeof(jobExtendedLimit{}); got != wantFull {
		t.Fatalf("jobExtendedLimit 大小 = %d，期望 %d", got, wantFull)
	}
}
