//go:build windows

package webchat

import (
	"path/filepath"

	webview2 "github.com/jchv/go-webview2"

	"win7harness/internal/core"
	"win7harness/internal/win32"
)

// appIconPath 查找随包分发的 win7harness.ico。发布包和便携目录都把
// ico 放在 exe 同级或上一级；开发构建也可能只放在 LocalDataDir。
func appIconPath() string {
	exeDir := core.ExeDir()
	for _, p := range []string{
		filepath.Join(exeDir, "win7harness.ico"),
		filepath.Join(exeDir, "..", "win7harness.ico"),
		filepath.Join(core.LocalDataDir(), "win7harness.ico"),
		filepath.Join(core.DataDir(), "win7harness.ico"),
	} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func loadAppIcon(w, h int32) win32.HICON {
	p := appIconPath()
	if p == "" {
		return 0
	}
	return win32.LoadIconFile(p, w, h)
}

// applyWindowIcon 给 WebView2 主窗口设置标题栏小图标与任务栏大图标。
// go-webview2 默认只加载 EXE 资源里的 IDI_APPLICATION，开发构建/便携目录
// 没有资源时会显示空白或系统默认图标。
func applyWindowIcon(w webview2.WebView) {
	hwnd := win32.HWND(uintptr(w.Window()))
	if hwnd == 0 {
		return
	}
	small := loadAppIcon(16, 16)
	big := loadAppIcon(32, 32)
	if small == 0 && big == 0 {
		return
	}
	win32.SetWindowIcon(hwnd, small, big)
	win32.SetClassIcon(hwnd, small, big)
	if p := appIconPath(); p != "" {
		core.Logf("webchat: window icon loaded from %s", p)
	}
}
