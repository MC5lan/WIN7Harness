//go:build windows

package win32

import (
	"errors"
	"fmt"
	"image"
	"unsafe"
)

// 桌面控制（Computer Use）底层：虚拟屏幕、鼠标 SendInput、窗口状态与 GDI 截帧。
// 只使用 Win7 SP1 已有导出函数，新增调用统一经 pcall，缺函数时返回错误而非 panic。

const (
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	inputMouse = 0

	mouseEventfLeftDown   = 0x0002
	mouseEventfLeftUp     = 0x0004
	mouseEventfRightDown  = 0x0008
	mouseEventfRightUp    = 0x0010
	mouseEventfMiddleDown = 0x0020
	mouseEventfMiddleUp   = 0x0040
	mouseEventfWheel      = 0x0800
	mouseEventfHWheel     = 0x1000
	wheelDelta            = 120

	// 截屏像素上限：DIB 与 RGBA 副本同时存在，32 位进程下留足内存余量。
	maxCapturePixels = 16_000_000
)

var (
	pSetCursorPos = dUser32.NewProc("SetCursorPos")
	pIsWindow     = dUser32.NewProc("IsWindow")
	pSendInput    = dUser32.NewProc("SendInput")
)

type desktopMouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

// desktopInput 对应 Win32 INPUT：以 MOUSEINPUT 占满 union，
// 保证 cbSize 在 x86（28 字节）与 x64（40 字节）都正确。
type desktopInput struct {
	Type uint32
	Mi   desktopMouseInput
}

func sendDesktopInputs(ins []desktopInput) error {
	if len(ins) == 0 {
		return nil
	}
	n, _, err := pcall(pSendInput, uintptr(len(ins)), ptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
	if int(n) != len(ins) {
		return fmt.Errorf("SendInput 只接受了 %d/%d 个事件：%v", int(n), len(ins), err)
	}
	return nil
}

// PrimaryScreenRect 返回主显示器矩形（原点固定为 0,0）。
func PrimaryScreenRect() RECT {
	w := GetSystemMetrics(SM_CXSCREEN)
	h := GetSystemMetrics(SM_CYSCREEN)
	return RECT{Left: 0, Top: 0, Right: w, Bottom: h}
}

// VirtualScreenRect 返回所有显示器组成的虚拟屏幕矩形（多显示器时左/上可能为负）。
func VirtualScreenRect() RECT {
	x := GetSystemMetrics(SM_XVIRTUALSCREEN)
	y := GetSystemMetrics(SM_YVIRTUALSCREEN)
	w := GetSystemMetrics(SM_CXVIRTUALSCREEN)
	h := GetSystemMetrics(SM_CYVIRTUALSCREEN)
	if w <= 0 || h <= 0 {
		return PrimaryScreenRect()
	}
	return RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

// SetCursorPos 把光标移到屏幕坐标（虚拟屏幕坐标系）。
func SetCursorPos(x, y int32) bool {
	r, _, _ := pcall(pSetCursorPos, uintptr(x), uintptr(y))
	return r != 0
}

// IsWindow 判断句柄是否仍是有效窗口。
func IsWindow(h HWND) bool {
	r, _, _ := pcall(pIsWindow, uintptr(h))
	return r != 0
}

// IsIconicWindow 判断窗口是否最小化。
func IsIconicWindow(h HWND) bool {
	r, _, _ := pcall(pIsIconic, uintptr(h))
	return r != 0
}

// MouseButton 发送鼠标按键按下/抬起事件；button 支持 left/right/middle。
func MouseButton(button string, down bool) error {
	var fDown, fUp uint32
	switch button {
	case "", "left":
		fDown, fUp = mouseEventfLeftDown, mouseEventfLeftUp
	case "right":
		fDown, fUp = mouseEventfRightDown, mouseEventfRightUp
	case "middle":
		fDown, fUp = mouseEventfMiddleDown, mouseEventfMiddleUp
	default:
		return fmt.Errorf("不支持的鼠标按键 %q（支持 left/right/middle）", button)
	}
	flags := fDown
	if !down {
		flags = fUp
	}
	return sendDesktopInputs([]desktopInput{{
		Type: inputMouse,
		Mi:   desktopMouseInput{Flags: flags},
	}})
}

// MouseWheel 发送滚轮事件，单位为刻度（正数 dy 向上滚、正数 dx 向右滚）。
func MouseWheel(notchesX, notchesY int32) error {
	var ins []desktopInput
	if notchesY != 0 {
		ins = append(ins, desktopInput{
			Type: inputMouse,
			Mi:   desktopMouseInput{Flags: mouseEventfWheel, MouseData: uint32(notchesY * wheelDelta)},
		})
	}
	if notchesX != 0 {
		ins = append(ins, desktopInput{
			Type: inputMouse,
			Mi:   desktopMouseInput{Flags: mouseEventfHWheel, MouseData: uint32(notchesX * wheelDelta)},
		})
	}
	return sendDesktopInputs(ins)
}

// ClipboardHasText 判断剪贴板里是否有 CF_UNICODETEXT。
func ClipboardHasText() bool {
	r, _, _ := pcall(pIsClipboardFormatAvailable, uintptr(CF_UNICODETEXT))
	return r != 0
}

// CaptureScreen 用 GDI 截取屏幕矩形（屏幕坐标，可为负），返回不透明 RGBA 图。
// 抓取的是屏幕上当前可见内容（被遮挡的窗口需要先激活到前台）。
func CaptureScreen(rect RECT) (*image.RGBA, error) {
	w, h := int(rect.Width()), int(rect.Height())
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("截图区域尺寸非法：%d×%d", w, h)
	}
	if int64(w)*int64(h) > maxCapturePixels {
		return nil, fmt.Errorf("截图区域过大（%d×%d，上限 %d 像素）；可用 max_side 缩小输出或只截单屏/窗口", w, h, maxCapturePixels)
	}
	screen := GetDC(0)
	if screen == 0 {
		return nil, errors.New("无法获取屏幕 DC（当前会话可能没有交互桌面）")
	}
	defer ReleaseDC(0, screen)
	mem := CreateCompatibleDC(screen)
	if mem == 0 {
		return nil, errors.New("无法创建内存 DC")
	}
	defer DeleteDC(mem)
	bmp, bits := CreateDIBSection(mem, int32(w), int32(h))
	if bmp == 0 || bits == nil {
		if bmp != 0 {
			DeleteObject(uintptr(bmp))
		}
		return nil, errors.New("无法创建截图位图（内存不足）")
	}
	old := SelectObject(mem, uintptr(bmp))
	r, _, _ := pcall(pBitBlt, uintptr(mem), 0, 0, uintptr(w), uintptr(h),
		uintptr(screen), uintptr(rect.Left), uintptr(rect.Top), uintptr(SRCCOPY|CAPTUREBLT))
	if r == 0 {
		// 部分远程桌面/受限会话不接受 CAPTUREBLT，退回普通 SRCCOPY。
		r, _, _ = pcall(pBitBlt, uintptr(mem), 0, 0, uintptr(w), uintptr(h),
			uintptr(screen), uintptr(rect.Left), uintptr(rect.Top), uintptr(SRCCOPY))
	}
	if old != 0 {
		SelectObject(mem, old)
	}
	if r == 0 {
		DeleteObject(uintptr(bmp))
		return nil, errors.New("BitBlt 截屏失败（当前会话可能没有可见桌面）")
	}
	// 32bpp 自上而下 DIB：每像素 B,G,R,A；转成 RGBA 并把 alpha 固定为不透明。
	src := unsafe.Slice((*byte)(bits), w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		s := src[y*w*4 : (y+1)*w*4]
		d := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w; x++ {
			si, di := x*4, x*4
			d[di] = s[si+2]
			d[di+1] = s[si+1]
			d[di+2] = s[si]
			d[di+3] = 0xFF
		}
	}
	DeleteObject(uintptr(bmp))
	return img, nil
}
