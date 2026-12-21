//go:build windows

package webchat

import (
	"fmt"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/jchv/go-webview2"

	"win7harness/internal/win32"
)

func TestShouldHideToTray(t *testing.T) {
	prevReady := trayReady.Load()
	prevAllow := allowExit.Load()
	t.Cleanup(func() {
		trayReady.Store(prevReady)
		allowExit.Store(prevAllow)
	})

	cases := []struct {
		name      string
		ready     bool
		allowExit bool
		env       string
		want      bool
	}{
		{name: "tray_not_ready", ready: false, allowExit: false, env: "", want: false},
		{name: "tray_ready_normal_close", ready: true, allowExit: false, env: "", want: true},
		{name: "env_zero_disables", ready: true, allowExit: false, env: "0", want: false},
		{name: "env_false_disables", ready: true, allowExit: false, env: "false", want: false},
		{name: "env_off_disables", ready: true, allowExit: false, env: "off", want: false},
		{name: "env_no_disables", ready: true, allowExit: false, env: "no", want: false},
		{name: "allow_exit_bypasses", ready: true, allowExit: true, env: "", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WIN7H_CLOSE_TO_TRAY", tc.env)
			trayReady.Store(tc.ready)
			allowExit.Store(tc.allowExit)
			if got := shouldHideToTray(); got != tc.want {
				t.Fatalf("shouldHideToTray() = %v, want %v", got, tc.want)
			}
		})
	}
}

type stubExitWebView struct {
	webview2.WebView
	destroyed     bool
	hideAtDestroy bool
}

func (s *stubExitWebView) Destroy() {
	s.destroyed = true
	s.hideAtDestroy = shouldHideToTray()
}

func TestBackendRequestExitBypassesCloseToTray(t *testing.T) {
	prevReady := trayReady.Load()
	prevAllow := allowExit.Load()
	t.Cleanup(func() {
		trayReady.Store(prevReady)
		allowExit.Store(prevAllow)
	})

	t.Setenv("WIN7H_CLOSE_TO_TRAY", "")
	trayReady.Store(true)
	allowExit.Store(false)

	if !shouldHideToTray() {
		t.Fatal("expected shouldHideToTray() == true before requestExit")
	}

	stub := &stubExitWebView{}
	b := &Backend{w: stub}
	b.requestExit()

	if !stub.destroyed {
		t.Fatal("expected requestExit to call w.Destroy()")
	}
	if stub.hideAtDestroy {
		t.Fatal("expected shouldHideToTray() == false when Destroy() was called")
	}
	if shouldHideToTray() {
		t.Fatal("expected shouldHideToTray() == false after requestExit")
	}
}

func TestMainCloseProcInterceptsThenAllowsExit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	prevOrig := closeOrigProc
	prevReady := trayReady.Load()
	prevAllow := allowExit.Load()
	prevTip := trayTipShown.Load()
	t.Cleanup(func() {
		closeOrigProc = prevOrig
		trayReady.Store(prevReady)
		allowExit.Store(prevAllow)
		trayTipShown.Store(prevTip)
	})

	var origGotClose bool
	origProc := win32.NewWndProc(func(h win32.HWND, msg uint32, w, l uintptr) uintptr {
		if msg == win32.WM_CLOSE {
			origGotClose = true
			win32.DestroyWindow(h)
			return 0
		}
		return win32.DefWindowProc(h, msg, w, l)
	})

	// 窗口类名唯一：RegisterClass 对已注册类名会失败（忽略返回值），
	// 导致 -count>1 时复用到上一轮创建的旧 WndProc，断言永远等不到新回调。
	clsName := fmt.Sprintf("Win7HarnessCloseToTrayTestWnd_%d", time.Now().UnixNano())
	cls, _ := syscall.UTF16PtrFromString(clsName)
	wc := win32.WNDCLASSEX{
		LpfnWndProc:   origProc,
		HInstance:     win32.HINSTANCE(win32.ModuleHandle()),
		LpszClassName: cls,
	}
	win32.RegisterClass(&wc)

	h := win32.CreateWindow(0, clsName, "", 0, 0, 0, 0, 0, 0, 0, win32.HINSTANCE(win32.ModuleHandle()), 0)
	if h == 0 {
		t.Fatal("CreateWindow failed")
	}
	defer win32.DestroyWindow(h)

	orig, ok := win32.SubclassWindow(h, win32.NewWndProc(mainCloseProc))
	if !ok {
		t.Fatal("SubclassWindow failed")
	}
	closeOrigProc = orig

	t.Setenv("WIN7H_CLOSE_TO_TRAY", "")
	trayReady.Store(true)
	allowExit.Store(false)
	trayTipShown.Store(true)

	// 正常关闭（点 X / Alt+F4）：应被拦下并收进托盘，不转发给原 WndProc。
	win32.SendMessage(h, win32.WM_CLOSE, 0, 0)
	if origGotClose {
		t.Fatal("expected WM_CLOSE to be intercepted by mainCloseProc before allowCloseExit")
	}

	// 主动退出（托盘退出 / 安装更新）：放行后应转发给原 WndProc 并销毁窗口。
	allowCloseExit()
	win32.SendMessage(h, win32.WM_CLOSE, 0, 0)
	if !origGotClose {
		t.Fatal("expected WM_CLOSE to reach original WndProc after allowCloseExit")
	}
}
