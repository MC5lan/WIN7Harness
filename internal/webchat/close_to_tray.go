//go:build windows

package webchat

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"win7harness/internal/core"
	"win7harness/internal/win32"
)

// 关闭按钮 = 收进托盘，而不是退出。
//
// 为什么需要子类化：go-webview2 的窗口过程在收到 WM_CLOSE 时直接销毁窗口，
// 主窗口一销毁程序就退出。我们不改它的源码，而是在外面套一层窗口过程，只拦
// WM_CLOSE / SC_CLOSE（标题栏 X、Alt+F4），其余消息原样转发给原过程。
//
// 真正的退出仍然走原有路径：托盘菜单「退出 WIN7 Harness」和安装更新都是
// DestroyWindow，不经过 WM_CLOSE，所以不会被这里拦住。

var (
	closeHookOnce sync.Once
	closeOrigProc uintptr
	closeProc     uintptr
	trayReady     atomic.Bool
	trayTipShown  atomic.Bool
)

// markTrayReady 托盘图标添加成功后调用；没有托盘时不允许把窗口藏起来，
// 否则用户会找不到窗口、只能杀进程。
func markTrayReady(ok bool) { trayReady.Store(ok) }

// installCloseToTray 给主窗口装上「关闭收进托盘」的窗口过程。
func installCloseToTray(h win32.HWND) {
	if h == 0 {
		return
	}
	closeHookOnce.Do(func() {
		closeProc = win32.NewWndProc(mainCloseProc)
		orig, ok := win32.SubclassWindow(h, closeProc)
		if !ok {
			core.Logf("webchat: 关闭收托盘未启用（子类化失败或校验未通过）")
			return
		}
		closeOrigProc = orig
		core.Logf("webchat: 关闭按钮改为收进托盘")
	})
}

func mainCloseProc(h win32.HWND, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case win32.WM_CLOSE:
		if hideToTray(h) {
			return 0
		}
	case win32.WM_SYSCOMMAND:
		if uint32(w)&0xFFF0 == win32.SC_CLOSE && hideToTray(h) {
			return 0
		}
	}
	return win32.CallWindowProc(closeOrigProc, h, msg, w, l)
}

// closeToTrayEnabled 默认开启；WIN7H_CLOSE_TO_TRAY=0 可以关掉（自动化、远程桌面）。
func closeToTrayEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("WIN7H_CLOSE_TO_TRAY")))
	switch v {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// hideToTray 隐藏窗口并保留托盘图标；返回是否真的拦下了这次关闭。
func hideToTray(h win32.HWND) bool {
	if !closeToTrayEnabled() || !trayReady.Load() {
		return false
	}
	win32.ShowWindow(h, win32.SW_HIDE)
	core.Logf("webchat: 窗口已收进托盘")
	if trayTipShown.CompareAndSwap(false, true) {
		if host := trayHostWindow(); host != 0 {
			win32.TrayBalloon(host, "WIN7 Harness 仍在后台运行",
				"点托盘图标可以重新打开；右键托盘图标选「退出 WIN7 Harness」才会真正关闭。", win32.NIIF_INFO)
		}
	}
	return true
}
