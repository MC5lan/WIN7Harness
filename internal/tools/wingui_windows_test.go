//go:build windows

package tools

import (
	"strconv"
	"testing"
	"unsafe"
)

// INPUT 的 union 必须按最大的 MOUSEINPUT 占位：x86 28 字节，x64 40 字节。
// 声明成 KEYBDINPUT 会少算 padding，SendInput 直接报参数错误。
func TestWinInputSize(t *testing.T) {
	want := uintptr(28)
	if strconv.IntSize == 64 {
		want = 40
	}
	if got := unsafe.Sizeof(winInput{}); got != want {
		t.Fatalf("INPUT 大小 %d，期望 %d", got, want)
	}
}

// 冒烟：枚举窗口不崩溃、类名能读出来。没有交互桌面时跳过。
func TestListWindowsSmoke(t *testing.T) {
	wins := listWindows()
	if len(wins) == 0 {
		t.Skip("当前会话没有可枚举的顶层窗口")
	}
	withClass := 0
	for _, w := range wins {
		if w.Class != "" {
			withClass++
		}
	}
	if withClass == 0 {
		t.Fatalf("枚举到 %d 个窗口，但类名全为空", len(wins))
	}
	t.Logf("枚举到 %d 个顶层窗口，%d 个有类名", len(wins), withClass)
}
