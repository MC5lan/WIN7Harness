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

func TestCaptureWindowRejectsBadHandle(t *testing.T) {
	if _, err := CaptureWindow(0); err == nil {
		t.Fatal("空句柄应报错")
	}
	if _, err := CaptureWindow(0x7FFFFFF0); err == nil {
		t.Fatal("无效句柄应报错")
	}
}

func TestCaptureWindowSmoke(t *testing.T) {
	hwnd := ForegroundWindow()
	if hwnd == 0 {
		t.Skip("当前会话没有前台窗口")
	}
	rect, ok := WindowRect(hwnd)
	if !ok || rect.Width() <= 0 || rect.Height() <= 0 {
		t.Skip("前台窗口尺寸不可用")
	}
	img, err := CaptureWindow(hwnd)
	if err != nil {
		t.Skipf("当前会话无法 PrintWindow 捕获（无交互桌面或窗口不响应）：%v", err)
	}
	if img.Bounds().Dx() != int(rect.Width()) || img.Bounds().Dy() != int(rect.Height()) {
		t.Fatalf("PrintWindow 尺寸不符：got %v, want %dx%d", img.Bounds(), rect.Width(), rect.Height())
	}
	if img.Pix[3] != 0xFF {
		t.Fatalf("窗口截图 alpha 应固定为不透明，实际 %d", img.Pix[3])
	}
}

func TestDIBHelpers(t *testing.T) {
	// 2×1 像素：像素0 纯蓝(B=255)，像素1 纯白；DIB 内存布局为 B,G,R,A。
	buf := []byte{255, 0, 0, 0, 255, 255, 255, 0}
	if !dibHasPixels(&buf[0], 2, 1) {
		t.Fatal("非零像素应被识别")
	}
	zero := make([]byte, 8)
	if dibHasPixels(&zero[0], 2, 1) {
		t.Fatal("全零帧应识别为空白")
	}
	img := dibBitsToRGBA(&buf[0], 2, 1)
	if img.RGBAAt(0, 0).B != 255 || img.RGBAAt(0, 0).A != 255 || img.RGBAAt(1, 0).R != 255 || img.RGBAAt(1, 0).A != 255 {
		t.Fatalf("BGRA→RGBA 转换异常：%+v", img.Pix)
	}
}
