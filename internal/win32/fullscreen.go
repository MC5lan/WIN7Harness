//go:build windows

package win32

import (
	"sync"
	"unsafe"
)

// 窗口全屏：把窗口变成无边框并铺满所在显示器；退出时恢复进入前的位置、尺寸与样式。
// 只用 Win7 SP1 就有的导出函数（GetWindowLongW / SetWindowLongW / SetWindowPos /
// IsZoomed），不用 Win10 才有的全屏 API，32/64 位都能跑。

// gwlStyle 必须是变量：负常量直接转 uintptr 会在编译期报溢出。
var gwlStyle = int32(-16)

var (
	pGetWindowLongW = dUser32.NewProc("GetWindowLongW")
	pSetWindowLongW = dUser32.NewProc("SetWindowLongW")
	pIsZoomed       = dUser32.NewProc("IsZoomed")
)

type savedWindow struct {
	rect   RECT
	style  uint32
	zoomed bool
}

var (
	fsMu    sync.Mutex
	fsSaved = map[HWND]savedWindow{}
)

// WindowRect 返回窗口外框矩形（屏幕坐标）。
func WindowRect(h HWND) (RECT, bool) {
	if h == 0 {
		return RECT{}, false
	}
	var r RECT
	ok, _, _ := pcall(pGetWindowRect, uintptr(h), uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return RECT{}, false
	}
	return r, true
}

// MonitorRectForWindow 返回窗口所在显示器的完整矩形（含任务栏区域）。
func MonitorRectForWindow(h HWND) (RECT, bool) {
	if h == 0 {
		return RECT{}, false
	}
	hm, _, _ := pcall(pMonitorFromWindow, uintptr(h), monitorDefaultToNearest)
	if hm == 0 {
		return RECT{}, false
	}
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	r, _, _ := pcall(pGetMonitorInfoW, hm, uintptr(unsafe.Pointer(&mi)))
	if r == 0 {
		return RECT{}, false
	}
	return mi.rcMonitor, true
}

func windowStyle(h HWND) uint32 {
	r, _, _ := pcall(pGetWindowLongW, uintptr(h), uintptr(gwlStyle))
	return uint32(r)
}

func setWindowStyle(h HWND, style uint32) {
	_, _, _ = pcall(pSetWindowLongW, uintptr(h), uintptr(gwlStyle), uintptr(style))
}

// SetFullscreen 进入或退出全屏。退出时把窗口恢复到进入前的位置、尺寸与样式
// （含最大化状态），所以「切回窗口」看到的就是原来的样子。返回切换后是否处于全屏。
func SetFullscreen(h HWND, full bool) bool {
	if h == 0 {
		return false
	}
	fsMu.Lock()
	defer fsMu.Unlock()

	if !full {
		saved, ok := fsSaved[h]
		if !ok {
			return false
		}
		delete(fsSaved, h)
		setWindowStyle(h, saved.style)
		SetWindowPos(h, 0, saved.rect.Left, saved.rect.Top, saved.rect.Width(), saved.rect.Height(),
			SWP_FRAMECHANGED|SWP_SHOWWINDOW)
		if saved.zoomed {
			ShowWindow(h, SW_MAXIMIZE)
		}
		return false
	}

	if _, ok := fsSaved[h]; ok {
		return true // 已经是全屏，重复进入不覆盖最初的还原点
	}
	rect, ok := WindowRect(h)
	if !ok {
		return false
	}
	mon, ok := MonitorRectForWindow(h)
	if !ok {
		return false
	}
	style := windowStyle(h)
	fsSaved[h] = savedWindow{rect: rect, style: style, zoomed: isZoomedWindow(h)}
	// 去掉标题栏、系统菜单、可拖拽边框与最大/最小化按钮，得到真正的无边框窗口。
	setWindowStyle(h, style&^(WS_CAPTION|WS_SYSMENU|WS_THICKFRAME|WS_MINIMIZEBOX|WS_MAXIMIZEBOX))
	// HWND_TOP（0）+ SWP_FRAMECHANGED：铺满显示器并让系统重算边框。
	SetWindowPos(h, 0, mon.Left, mon.Top, mon.Width(), mon.Height(), SWP_FRAMECHANGED|SWP_SHOWWINDOW)
	return true
}

func isZoomedWindow(h HWND) bool {
	r, _, _ := pcall(pIsZoomed, uintptr(h))
	return r != 0
}

// IsZoomed reports whether the window is currently maximized.
func IsZoomed(h HWND) bool { return isZoomedWindow(h) }

// RestoreWindowPlacement restores window position, size, and maximized state,
// clamping into the nearest monitor work area so offscreen coordinates are avoided.
func RestoreWindowPlacement(h HWND, x, y, w, ht int, maximized bool) {
	if h == 0 || w < 640 || ht < 480 {
		return
	}
	work, ok := MonitorWorkAreaAt(int32(x+w/2), int32(y+ht/2))
	if !ok {
		work, ok = MonitorWorkAreaAt(0, 0)
	}
	if ok {
		maxW := int(work.Right - work.Left)
		maxH := int(work.Bottom - work.Top)
		if w > maxW {
			w = maxW
		}
		if ht > maxH {
			ht = maxH
		}
		if x < int(work.Left) {
			x = int(work.Left)
		}
		if y < int(work.Top) {
			y = int(work.Top)
		}
		if x+w > int(work.Right) {
			x = int(work.Right) - w
		}
		if y+ht > int(work.Bottom) {
			y = int(work.Bottom) - ht
		}
	}
	SetWindowPos(h, 0, int32(x), int32(y), int32(w), int32(ht), SWP_NOZORDER|SWP_SHOWWINDOW)
	if maximized {
		ShowWindow(h, SW_MAXIMIZE)
	}
}

// IsFullscreen 返回窗口当前是否由 SetFullscreen 置于全屏。
func IsFullscreen(h HWND) bool {
	fsMu.Lock()
	defer fsMu.Unlock()
	_, ok := fsSaved[h]
	return ok
}

// ForgetFullscreen 窗口销毁后清掉还原点，避免句柄复用时误还原。
func ForgetFullscreen(h HWND) {
	fsMu.Lock()
	delete(fsSaved, h)
	fsMu.Unlock()
}
