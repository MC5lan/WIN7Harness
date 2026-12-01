//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"

	"win7harness/internal/core"
	"win7harness/internal/win32"
)

// The tray icon lives on a tiny hidden Win32 window because go-webview2 owns
// the main window's WndProc. This keeps the tray implementation independent of
// the browser host and avoids subclassing the WebView2 window.
var trayOnce sync.Once

var trayProc = win32.NewWndProc(func(h win32.HWND, msg uint32, w, l uintptr) uintptr {
	if msg == win32.TrayMsg {
		switch uint32(l) & 0xFFFF {
		case win32.WM_TRAYICON_LCLICK, win32.WM_TRAYICON_RCLICK, win32.NIN_BALLOONUSERCLICK:
			if main := trayMainWindow(); main != 0 {
				win32.ShowWindow(main, win32.SW_RESTORE)
				win32.ShowWindow(main, win32.SW_SHOW)
				win32.SetForeground(main)
			}
		}
		return 0
	}
	return win32.DefWindowProc(h, msg, w, l)
})

var trayState struct {
	sync.Mutex
	main win32.HWND
	host win32.HWND
}

func trayMainWindow() win32.HWND {
	trayState.Lock()
	defer trayState.Unlock()
	return trayState.main
}

// startTray creates the tray icon once. Failures are non-fatal: a policy or a
// not-yet-ready Explorer must never prevent the WebView window from opening.
func startTray(main win32.HWND) {
	if main == 0 {
		return
	}
	trayState.Lock()
	trayState.main = main
	trayState.Unlock()

	trayOnce.Do(func() {
		go trayLoop()
	})
}

func trayLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	clsName := "Win7HarnessTrayWnd"
	cls, _ := syscall.UTF16PtrFromString(clsName)
	wc := win32.WNDCLASSEX{
		LpfnWndProc:   trayProc,
		HInstance:     win32.HINSTANCE(win32.ModuleHandle()),
		HCursor:       win32.LoadCursor(win32.IDC_ARROW),
		LpszClassName: cls,
	}
	win32.RegisterClass(&wc)
	hwnd := win32.CreateWindow(0, clsName, "", 0, 0, 0, 0, 0, 0, 0, win32.HINSTANCE(win32.ModuleHandle()), 0)
	if hwnd == 0 {
		core.Logf("tray: hidden window creation failed")
		return
	}
	trayState.Lock()
	trayState.host = hwnd
	trayState.Unlock()

	icon := win32.LoadDefaultIcon()
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "win7harness.ico"); fileExists(p) {
			if h := win32.LoadIconFile(p, 0, 0); h != 0 {
				icon = h
			}
		}
	}
	if !win32.TrayAdd(hwnd, icon, "WIN7 Harness") {
		core.Logf("tray: Shell_NotifyIcon add failed")
		return
	}
	core.Logf("tray: icon added")
	for {
		var msg win32.MSG
		if !win32.GetMessage(&msg) {
			return
		}
		win32.TranslateMessage(&msg)
		win32.DispatchMessage(&msg)
	}
}

func stopTray() {
	trayState.Lock()
	hwnd := trayState.host
	trayState.host = 0
	trayState.Unlock()
	if hwnd != 0 {
		win32.TrayRemove(hwnd)
		win32.DestroyWindow(hwnd)
	}
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
