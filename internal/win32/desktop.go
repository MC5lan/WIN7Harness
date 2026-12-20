//go:build windows

package win32

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"strings"
	"syscall"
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
	pPrintWindow  = dUser32.NewProc("PrintWindow")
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

// ClipboardHasFiles 判断剪贴板里是否有文件列表（CF_HDROP，例如资源管理器复制/剪切）。
func ClipboardHasFiles() bool {
	r, _, _ := pcall(pIsClipboardFormatAvailable, uintptr(cfHDrop))
	return r != 0
}

const cfHDrop = 15

// ClipboardFiles 读取剪贴板中的文件列表（CF_HDROP）。
// 剪贴板被占用时返回错误；没有文件列表时返回空切片。
func ClipboardFiles() ([]string, error) {
	if r, _, _ := pcall(pOpenClipboard, 0); r == 0 {
		return nil, errors.New("打开剪贴板失败（剪贴板可能被其他程序占用）")
	}
	defer pcall(pCloseClipboard)
	h, _, _ := pcall(pGetClipboardData, cfHDrop)
	if h == 0 {
		return nil, nil
	}
	// GetClipboardData 返回的 HDROP 只读，不需要也不能 DragFinish（那是 WM_DROPFILES 用的）。
	n, _, _ := pcall(pDragQueryFile, h, 0xFFFFFFFF, 0, 0)
	if n == 0 || n > 1000 {
		return nil, nil
	}
	out := make([]string, 0, int(n))
	for i := uintptr(0); i < n; i++ {
		ln, _, _ := pcall(pDragQueryFile, h, i, 0, 0)
		if ln == 0 || ln > 32767 {
			continue
		}
		buf := make([]uint16, int(ln)+1)
		r, _, _ := pcall(pDragQueryFile, h, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if r == 0 {
			continue
		}
		out = append(out, syscall.UTF16ToString(buf[:r]))
	}
	return out, nil
}

// ClearClipboard 清空剪贴板（EmptyClipboard）。
func ClearClipboard() bool {
	if r, _, _ := pcall(pOpenClipboard, 0); r == 0 {
		return false
	}
	defer pcall(pCloseClipboard)
	r, _, _ := pcall(pEmptyClipboard)
	return r != 0
}

// setClipboardBytes 清空剪贴板并写入一种自定义格式（GlobalAlloc 内存由系统接管）。
func setClipboardBytes(format uintptr, data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if r, _, _ := pcall(pOpenClipboard, 0); r == 0 {
		return false
	}
	defer pcall(pCloseClipboard)
	_, _, _ = pcall(pEmptyClipboard)
	h, _, _ := pcall(pGlobalAlloc, GMEM_MOVEABLE, uintptr(len(data)))
	if h == 0 {
		return false
	}
	lp, _, _ := pcall(pGlobalLock, h)
	if lp == 0 {
		pcall(pGlobalFree, h)
		return false
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(lp)), len(data)), data)
	pcall(pGlobalUnlock, h)
	if r, _, _ := pcall(pSetClipboardData, format, h); r == 0 {
		pcall(pGlobalFree, h)
		return false
	}
	return true
}

// SetClipboardDIB 把图片写入剪贴板（CF_DIB，32bpp 自底向上 BI_RGB）。
func SetClipboardDIB(img image.Image) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w > 20000 || h > 20000 || int64(w)*int64(h) > maxCapturePixels {
		return false
	}
	const headerSize = 40
	data := make([]byte, headerSize+w*h*4)
	binary.LittleEndian.PutUint32(data[0:], headerSize)
	binary.LittleEndian.PutUint32(data[4:], uint32(int32(w)))
	binary.LittleEndian.PutUint32(data[8:], uint32(int32(h)))
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], 32)
	binary.LittleEndian.PutUint32(data[16:], 0) // BI_RGB
	binary.LittleEndian.PutUint32(data[20:], uint32(w*h*4))
	off := headerSize
	for y := h - 1; y >= 0; y-- { // 自底向上
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a != 0 && a != 0xFFFF {
				r = r * 0xFFFF / a
				g = g * 0xFFFF / a
				bl = bl * 0xFFFF / a
			}
			if a == 0 {
				r, g, bl = 0, 0, 0
			}
			data[off] = uint8(bl >> 8)
			data[off+1] = uint8(g >> 8)
			data[off+2] = uint8(r >> 8)
			data[off+3] = 0xFF
			off += 4
		}
	}
	return setClipboardBytes(CF_DIB, data)
}

// SetClipboardFiles 把文件/目录路径列表写入剪贴板（CF_HDROP，资源管理器可粘贴）。
func SetClipboardFiles(paths []string) bool {
	if len(paths) == 0 || len(paths) > 1000 {
		return false
	}
	var units []uint16
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			return false
		}
		u, err := syscall.UTF16FromString(p)
		if err != nil {
			return false
		}
		units = append(units, u...)
	}
	units = append(units, 0) // 双 NUL 结尾
	const dropFilesSize = 20
	data := make([]byte, dropFilesSize+len(units)*2)
	binary.LittleEndian.PutUint32(data[0:], dropFilesSize) // pFiles 偏移
	binary.LittleEndian.PutUint32(data[16:], 1)            // fWide = TRUE
	for i, u := range units {
		binary.LittleEndian.PutUint16(data[dropFilesSize+i*2:], u)
	}
	return setClipboardBytes(cfHDrop, data)
}

// dibBitsToRGBA 把 32bpp 自上而下 DIB 像素转成不透明 RGBA。
func dibBitsToRGBA(bits *byte, w, h int) *image.RGBA {
	src := unsafe.Slice(bits, w*h*4)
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
	return img
}

// dibHasPixels 判断 DIB 里是否有非零 RGB 像素（用于识别 PrintWindow 空白帧）。
func dibHasPixels(bits *byte, w, h int) bool {
	src := unsafe.Slice(bits, w*h*4)
	for i := 0; i < len(src); i += 4 {
		if src[i] != 0 || src[i+1] != 0 || src[i+2] != 0 {
			return true
		}
	}
	return false
}

// CaptureWindow 用 PrintWindow 截取指定窗口的完整画面（窗口离屏捕获）。
// 被其他窗口遮挡时仍可截取；最小化窗口是否可用取决于应用是否响应 WM_PRINT。
// 优先 PW_RENDERFULLCONTENT，失败或得到空白帧时退回经典 PrintWindow。
func CaptureWindow(hwnd HWND) (*image.RGBA, error) {
	if hwnd == 0 || !IsWindow(hwnd) {
		return nil, fmt.Errorf("窗口句柄无效（0x%08X）", uintptr(hwnd))
	}
	rect, ok := WindowRect(hwnd)
	if !ok {
		return nil, fmt.Errorf("无法取得窗口 0x%08X 的位置尺寸", uintptr(hwnd))
	}
	w, h := int(rect.Width()), int(rect.Height())
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("窗口尺寸非法：%d×%d", w, h)
	}
	if int64(w)*int64(h) > maxCapturePixels {
		return nil, fmt.Errorf("窗口截图区域过大（%d×%d，上限 %d 像素）", w, h, maxCapturePixels)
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
	defer DeleteObject(uintptr(bmp))
	old := SelectObject(mem, uintptr(bmp))
	defer func() {
		if old != 0 {
			SelectObject(mem, old)
		}
	}()
	// 先试 PW_RENDERFULLCONTENT（包含 DWM 合成内容），再退回经典 PrintWindow。
	captured := false
	for _, flag := range []uintptr{2, 0} {
		if r, _, _ := pcall(pPrintWindow, uintptr(hwnd), uintptr(mem), flag); r != 0 {
			if dibHasPixels((*byte)(bits), w, h) {
				captured = true
				break
			}
		}
	}
	if !captured {
		return nil, errors.New("PrintWindow 未返回可用的窗口画面（窗口可能已最小化或使用硬件加速渲染）")
	}
	img := dibBitsToRGBA((*byte)(bits), w, h)
	return img, nil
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
	img := dibBitsToRGBA((*byte)(bits), w, h)
	DeleteObject(uintptr(bmp))
	return img, nil
}
