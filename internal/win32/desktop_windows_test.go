//go:build windows

package win32

import (
	"strconv"
	"testing"
	"unsafe"
)

func TestDesktopInputSize(t *testing.T) {
	want := uintptr(28)
	if strconv.IntSize == 64 {
		want = 40
	}
	if got := unsafe.Sizeof(desktopInput{}); got != want {
		t.Fatalf("INPUT 大小 %d，期望 %d", got, want)
	}
}

func TestUIAVariantSize(t *testing.T) {
	want := uintptr(16)
	if strconv.IntSize == 64 {
		want = 24
	}
	if got := unsafe.Sizeof(uiaVariant{}); got != want {
		t.Fatalf("VARIANT 大小 %d，期望 %d", got, want)
	}
}

func TestVirtualScreenRect(t *testing.T) {
	prim := PrimaryScreenRect()
	if prim.Width() <= 0 || prim.Height() <= 0 {
		t.Skip("当前会话没有可用屏幕尺寸")
	}
	v := VirtualScreenRect()
	if v.Width() < prim.Width() || v.Height() < prim.Height() {
		t.Fatalf("虚拟屏幕 %+v 不应小于主屏 %+v", v, prim)
	}
	if v.Left > 0 || v.Top > 0 || v.Right < prim.Right || v.Bottom < prim.Bottom {
		t.Fatalf("虚拟屏幕 %+v 应包含主屏 %+v", v, prim)
	}
}

func TestCaptureScreenSmoke(t *testing.T) {
	v := VirtualScreenRect()
	if v.Width() <= 0 || v.Height() <= 0 {
		t.Skip("当前会话没有可用屏幕")
	}
	rect := RECT{Left: v.Left, Top: v.Top, Right: v.Left + 8, Bottom: v.Top + 8}
	img, err := CaptureScreen(rect)
	if err != nil {
		t.Skipf("当前会话无法截屏（无交互桌面？）：%v", err)
	}
	b := img.Bounds()
	if b.Dx() != 8 || b.Dy() != 8 {
		t.Fatalf("截屏尺寸 %dx%d，期望 8x8", b.Dx(), b.Dy())
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xFF {
			t.Fatalf("截屏 alpha 应固定为不透明，实际 offset %d = %d", i, img.Pix[i])
		}
	}
}

func TestCaptureScreenRejectsBadRect(t *testing.T) {
	if _, err := CaptureScreen(RECT{Left: 0, Top: 0, Right: 0, Bottom: 10}); err == nil {
		t.Fatal("零宽区域应报错")
	}
	if _, err := CaptureScreen(RECT{Left: 0, Top: 0, Right: 200000, Bottom: 200000}); err == nil {
		t.Fatal("超大区域应报错")
	}
}

func TestUIAExecuteRejectsUnknownAction(t *testing.T) {
	if _, err := UIAExecute(UIARequest{Action: "bogus"}); err == nil {
		t.Fatal("未知动作应报错")
	}
}
