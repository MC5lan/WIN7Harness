//go:build windows

package webchat

import (
	"os"
	"runtime"
	"strings"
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
		case win32.WM_TRAYICON_RCLICK:
			showTrayMenu(h)
		case win32.WM_TRAYICON_LCLICK, win32.NIN_BALLOONUSERCLICK:
			showMainWindow()
		}
		return 0
	}
	return win32.DefWindowProc(h, msg, w, l)
})

var trayState struct {
	sync.Mutex
	main    win32.HWND
	host    win32.HWND
	backend *Backend
}

func trayMainWindow() win32.HWND {
	trayState.Lock()
	defer trayState.Unlock()
	return trayState.main
}

func trayBackend() *Backend {
	trayState.Lock()
	defer trayState.Unlock()
	return trayState.backend
}

// trayHostWindow 返回托盘隐藏窗口句柄（气泡提示要用它）。
func trayHostWindow() win32.HWND {
	trayState.Lock()
	defer trayState.Unlock()
	return trayState.host
}

func showMainWindow() {
	if main := trayMainWindow(); main != 0 {
		win32.ShowWindow(main, win32.SW_RESTORE)
		win32.ShowWindow(main, win32.SW_SHOW)
		win32.SetForeground(main)
	}
}

// startTray creates the tray icon once. Failures are non-fatal: a policy or a
// not-yet-ready Explorer must never prevent the WebView window from opening.
func startTray(main win32.HWND, b *Backend) {
	if main == 0 {
		return
	}
	trayState.Lock()
	trayState.main = main
	trayState.backend = b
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
	if h := loadAppIcon(0, 0); h != 0 {
		icon = h
	}
	if !win32.TrayAdd(hwnd, icon, "WIN7 Harness") {
		core.Logf("tray: Shell_NotifyIcon add failed")
		return
	}
	markTrayReady(true)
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

// showTrayMenu mirrors the quick task switcher used by desktop assistants:
// recent sessions, a "more" submenu, new session, open and quit.
func showTrayMenu(h win32.HWND) {
	b := trayBackend()
	if b == nil {
		return
	}

	menu := win32.CreatePopupMenu()
	if menu == 0 {
		return
	}
	defer win32.DestroyMenu(menu)

	records := b.store.list()
	active := make([]sessionRecord, 0, len(records))
	for _, rec := range records {
		if !rec.Archived {
			active = append(active, rec)
		}
	}

	en := false
	if b.cfg != nil {
		en = core.LanguageIsEnglish(b.cfg.Language)
	}
	tr := func(zh, eng string) string {
		if en {
			return eng
		}
		return zh
	}
	win32.AppendMenu(menu, win32.MF_STRING|win32.MF_GRAYED, 0, tr("最近任务", "Recent chats"))
	if len(active) == 0 {
		win32.AppendMenu(menu, win32.MF_STRING|win32.MF_GRAYED, 0, tr("暂无历史会话", "No recent chats"))
	} else {
		for i, rec := range active {
			if i >= trayRecentLimit {
				break
			}
			win32.AppendMenu(menu, win32.MF_STRING, uintptr(100+i), trayMenuTitle(rec.Title, en))
		}
	}
	if len(active) > trayRecentLimit {
		more := win32.CreatePopupMenu()
		if more != 0 {
			for i := trayRecentLimit; i < len(active) && i < trayRecentLimit+trayMoreLimit; i++ {
				win32.AppendMenu(more, win32.MF_STRING, uintptr(200+i), trayMenuTitle(active[i].Title, en))
			}
			win32.AppendSubMenu(menu, more, tr("更多任务 >", "More chats >"))
		}
	}

	win32.AppendMenu(menu, win32.MF_SEPARATOR, 0, "")
	win32.AppendMenu(menu, win32.MF_STRING, 3, tr("新对话", "New chat"))
	win32.AppendMenu(menu, win32.MF_STRING, 4, tr("打开 WIN7 Harness", "Open WIN7 Harness"))
	win32.AppendMenu(menu, win32.MF_SEPARATOR, 0, "")
	win32.AppendMenu(menu, win32.MF_STRING, 5, tr("退出 WIN7 Harness", "Quit WIN7 Harness"))

	pt, ok := win32.GetCursorPos()
	if !ok {
		return
	}
	win32.SetForeground(h)
	cmd := win32.TrackPopupMenu(menu, win32.TPM_RIGHTBUTTON|win32.TPM_RETURNCMD, pt.X, pt.Y, h)
	win32.PostMessage(h, 0, 0, 0) // WM_NULL: required by the shell menu contract.
	if cmd == 0 {
		return
	}

	switch {
	case cmd >= 100 && cmd < 100+trayRecentLimit:
		idx := cmd - 100
		if idx < len(active) {
			traySelectSession(active[idx].ID)
		}
	case cmd >= 200 && cmd < 200+trayMoreLimit:
		idx := cmd - 200
		if idx < len(active) {
			traySelectSession(active[idx].ID)
		}
	case cmd == 3:
		go trayNewSession(b)
	case cmd == 4:
		showMainWindow()
	case cmd == 5:
		go b.requestExit()
	}
}

const (
	trayRecentLimit = 8
	trayMoreLimit   = 12
)

func trayMenuTitle(title string, en bool) string {
	title = strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if title == "" {
		if en {
			return "New chat"
		}
		return "新会话"
	}
	r := []rune(title)
	if len(r) > 32 {
		return string(r[:32]) + "..."
	}
	return title
}

func traySelectSession(id string) {
	b := trayBackend()
	if b == nil {
		return
	}
	go func() {
		st, err := b.selectSession(id)
		if err != nil {
			core.Logf("tray: select session failed: %v", err)
			return
		}
		b.dispatch("sessionState", st)
		b.dispatch("sessionsChanged", b.sessionsView())
		showMainWindow()
	}()
}

func trayNewSession(b *Backend) {
	st, err := b.newSession()
	if err != nil {
		core.Logf("tray: new session failed: %v", err)
		return
	}
	b.dispatch("sessionState", st)
	b.dispatch("sessionsChanged", b.sessionsView())
	showMainWindow()
}

func stopTray() {
	trayState.Lock()
	hwnd := trayState.host
	trayState.host = 0
	trayState.backend = nil
	trayState.Unlock()
	markTrayReady(false)
	if hwnd != 0 {
		win32.TrayRemove(hwnd)
		win32.DestroyWindow(hwnd)
	}
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
