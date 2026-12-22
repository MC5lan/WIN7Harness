//go:build windows

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"

	"win7harness/internal/win32"
)

const (
	wmAppRefresh    = 0x8000 + 1
	wmNCLButtonDown = 0x00A1
	htCaption       = 2

	wsVisible       = 0x10000000
	wsMinimizeBox   = 0x00020000
	wsSysMenu       = 0x00080000
	wsExAppWindow   = 0x00040000
	csDropshadow    = 0x00020000
	nullPenStockIdx = 8
	wsPopup         = 0x80000000
)

var (
	colPage         = win32.RGB(250, 251, 253)
	colCard         = win32.RGB(255, 255, 255)
	colBorder       = win32.RGB(229, 231, 235)
	colTrack        = win32.RGB(238, 241, 245)
	colTextPrimary  = win32.RGB(17, 24, 39)
	colTextSecond   = win32.RGB(75, 85, 99)
	colTextThird    = win32.RGB(107, 114, 128)
	colAccent       = win32.RGB(217, 119, 87)
	colAccentHover  = win32.RGB(196, 99, 63)
	colAccentSoft   = win32.RGB(251, 240, 235)
	colAccentBorder = win32.RGB(239, 201, 186)
	colOk           = win32.RGB(21, 128, 61)
	colBad          = win32.RGB(220, 38, 38)
	colBadSoft      = win32.RGB(254, 242, 242)
	colBadBorder    = win32.RGB(252, 202, 202)
	colWhite        = win32.RGB(255, 255, 255)
)

var theApp *app

type stateSnapshot struct {
	phase   string
	source  string
	done    int64
	total   int64
	speed   int64
	detail  string
	errText string
	file    string
	tick    int
}

type app struct {
	hwnd  win32.HWND
	opt   DownloadOptions
	scale float64
	fonts map[string]win32.HFONT

	logoDC  win32.HDC
	logoBmp win32.HBITMAP
	logoSz  int32

	mu            sync.Mutex
	phase         string
	source        string
	done          int64
	total         int64
	speed         int64
	detail        string
	errText       string
	file          string
	tick          int
	hoverPrimary  bool
	hoverQuit     bool
	hoverOpen     bool
	hoverClose    bool
	hoverMinimize bool
}

func newApp(opt DownloadOptions) (*app, error) {
	win32.InitDPI()
	scale := 1.0
	if hdc := win32.GetDC(0); hdc != 0 {
		if dpi := win32.GetDeviceCaps(hdc, 88); dpi > 0 {
			scale = float64(dpi) / 96.0
		}
		win32.ReleaseDC(0, hdc)
	}
	if scale < 1 {
		scale = 1
	}
	if scale > 3 {
		scale = 3
	}
	a := &app{opt: opt, scale: scale, phase: "idle", fonts: map[string]win32.HFONT{}}
	a.createFonts()
	a.createLogo()
	if a.fonts["brand"] == 0 {
		return a, fmt.Errorf("创建界面字体失败")
	}

	if opt.Version == "" || opt.SHA == "" {
		a.phase = "error"
		a.errText = "下载器构建参数缺失（版本号或当前架构 SHA256）；请使用 Release workflow 构建的版本"
		return a, nil
	}
	dir := resolveDir(opt)
	file := filepath.Join(dir, assetName(opt.Version, opt.Arch))
	if ok, _ := fileMatches(file, opt.SHA); ok {
		a.phase = "existing"
		a.file = file
	}
	return a, nil
}

func (a *app) createFonts() {
	specs := []struct {
		key    string
		px     int
		weight int32
	}{
		{"title", 22, 600},
		{"sub", 12, 400},
		{"chip", 12, 600},
		{"version", 12, 400},
		{"status", 19, 600},
		{"detail", 13, 400},
		{"small", 12, 400},
		{"button", 14, 600},
		{"brand", 26, 700},
		{"ctrl", 15, 600},
	}
	const face = "Microsoft YaHei"
	for _, sp := range specs {
		a.fonts[sp.key] = win32.CreateFont(a.sc(sp.px), sp.weight, false, face)
	}
}

func (a *app) destroyFonts() {
	for _, f := range a.fonts {
		if f != 0 {
			win32.DeleteObject(uintptr(f))
		}
	}
	a.fonts = map[string]win32.HFONT{}
}

func (a *app) createLogo() {
	img := decodeLogo()
	if img == nil {
		return
	}
	sz := a.sc(46)
	pixels := scaledOpaqueBGRA(img, int(sz), int(sz), 250, 251, 253)
	if len(pixels) == 0 {
		return
	}
	a.logoDC, a.logoBmp = win32.CreateDIBBitmap(sz, sz, pixels)
	a.logoSz = sz
}

func (a *app) destroyLogo() {
	if a.logoDC != 0 {
		win32.DeleteDC(a.logoDC)
		a.logoDC = 0
	}
	if a.logoBmp != 0 {
		win32.DeleteObject(uintptr(a.logoBmp))
		a.logoBmp = 0
	}
}

func loadWindowIcons() (small, big win32.HICON) {
	small = win32.LoadResourceIcon(1, 16, 16)
	big = win32.LoadResourceIcon(1, 0, 0)
	if small == 0 && big == 0 {
		if exe, err := os.Executable(); err == nil {
			dir := filepath.Dir(exe)
			for _, p := range []string{
				filepath.Join(dir, "win7harness.ico"),
				filepath.Join(dir, "..", "win7harness.ico"),
			} {
				if _, err := os.Stat(p); err == nil {
					small = win32.LoadIconFile(p, 16, 16)
					big = win32.LoadIconFile(p, 0, 0)
					if small != 0 || big != 0 {
						break
					}
				}
			}
		}
	}
	if small == 0 && big == 0 {
		small = win32.LoadDefaultIcon()
		big = small
	}
	return small, big
}

func (a *app) sc(v int) int32 {
	return int32(math.Round(float64(v) * a.scale))
}

func (a *app) snapshot() stateSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return stateSnapshot{
		phase: a.phase, source: a.source, done: a.done, total: a.total,
		speed: a.speed, detail: a.detail, errText: a.errText, file: a.file, tick: a.tick,
	}
}

func (a *app) run() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	win32.InitDPI()
	win32.CoInit()
	defer win32.CoUninit()

	w := a.sc(600)
	h := a.sc(404)
	screenW := int(win32.GetSystemMetrics(0))
	screenH := int(win32.GetSystemMetrics(1))
	x := int32((screenW - int(w)) / 2)
	y := int32((screenH - int(h)) / 2)

	const className = "Win7HarnessDownloaderWnd"
	cls, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return 1
	}
	theApp = a
	iconSmall, iconBig := loadWindowIcons()
	wc := win32.WNDCLASSEX{
		Style:         0x0001 | 0x0002 | csDropshadow, // CS_VREDRAW | CS_HREDRAW | CS_DROPSHADOW
		LpfnWndProc:   wndProc,
		HInstance:     win32.HINSTANCE(win32.ModuleHandle()),
		HCursor:       win32.LoadCursor(win32.IDC_ARROW),
		LpszClassName: cls,
		HIcon:         iconBig,
		HIconSm:       iconSmall,
	}
	win32.RegisterClass(&wc)
	hwnd := win32.CreateWindow(
		wsExAppWindow, className, "WIN7 Harness 安装助手",
		wsPopup|wsMinimizeBox|wsSysMenu|wsVisible,
		x, y, w, h, 0, 0, win32.HINSTANCE(win32.ModuleHandle()), 0,
	)
	if hwnd == 0 {
		return 1
	}
	a.hwnd = hwnd
	win32.SetWindowIcon(hwnd, iconSmall, iconBig)
	win32.ShowWindow(hwnd, win32.SW_SHOW)
	win32.UpdateWindow(hwnd)
	win32.SetForeground(hwnd)

	var msg win32.MSG
	for win32.GetMessage(&msg) {
		win32.TranslateMessage(&msg)
		win32.DispatchMessage(&msg)
	}
	a.destroyFonts()
	a.destroyLogo()
	theApp = nil
	return 0
}

var wndProc = win32.NewWndProc(func(h win32.HWND, msg uint32, w, l uintptr) uintptr {
	a := theApp
	if a == nil {
		return win32.DefWindowProc(h, msg, w, l)
	}
	switch msg {
	case win32.WM_ERASEBKGND:
		return 1
	case win32.WM_PAINT:
		a.paint(h)
		return 0
	case wmAppRefresh:
		win32.InvalidateRect(h, nil, false)
		return 0
	case win32.WM_MOUSEMOVE:
		a.onMouseMove(l)
		return 0
	case win32.WM_LBUTTONDOWN:
		a.onClick(l)
		return 0
	case win32.WM_TIMER:
		a.onTimer()
		return 0
	case win32.WM_KEYDOWN:
		a.onKey(int(w))
		return 0
	case win32.WM_CLOSE:
		win32.DestroyWindow(h)
		return 0
	case win32.WM_DESTROY:
		win32.KillTimer(h, 1)
		win32.PostQuitMessage(0)
		return 0
	}
	return win32.DefWindowProc(h, msg, w, l)
})

type uiLayout struct {
	closeR, minR           win32.RECT
	primaryR, quitR, openR win32.RECT
	primaryEnabled         bool
	hasOpen                bool
	primaryLabel           string
	cardR                  win32.RECT
	trackR                 win32.RECT
}

func (a *app) layout(s stateSnapshot) uiLayout {
	w := a.sc(600)
	primaryLabel := "开始下载并安装"
	primaryEnabled := true
	switch s.phase {
	case "idle":
	case "existing":
		primaryLabel = "启动安装程序"
	case "connecting":
		primaryLabel = "正在连接…"
		primaryEnabled = false
	case "downloading":
		primaryLabel = "正在下载…"
		primaryEnabled = false
	case "verifying":
		primaryLabel = "正在校验…"
		primaryEnabled = false
	case "launching":
		primaryLabel = "正在启动…"
		primaryEnabled = false
	case "launched":
		primaryLabel = "再次运行安装程序"
	case "error":
		primaryLabel = "重试下载"
		if a.opt.Version == "" || a.opt.SHA == "" {
			primaryLabel = "无法下载"
			primaryEnabled = false
		}
	case "launch_error":
		primaryLabel = "重试启动安装程序"
	}
	btnTop := a.sc(324)
	btnBottom := btnTop + a.sc(42)
	primaryR := win32.RECT{Left: w - a.sc(32) - a.sc(196), Top: btnTop, Right: w - a.sc(32), Bottom: btnBottom}
	quitR := win32.RECT{Left: a.sc(32), Top: btnTop, Right: a.sc(32) + a.sc(88), Bottom: btnBottom}
	openR := win32.RECT{Left: quitR.Right + a.sc(12), Top: btnTop, Right: quitR.Right + a.sc(12) + a.sc(132), Bottom: btnBottom}
	return uiLayout{
		closeR:         win32.RECT{Left: w - a.sc(46), Top: a.sc(14), Right: w - a.sc(14), Bottom: a.sc(46)},
		minR:           win32.RECT{Left: w - a.sc(84), Top: a.sc(14), Right: w - a.sc(52), Bottom: a.sc(46)},
		primaryR:       primaryR,
		quitR:          quitR,
		openR:          openR,
		primaryEnabled: primaryEnabled,
		hasOpen:        s.file != "",
		primaryLabel:   primaryLabel,
		cardR:          win32.RECT{Left: a.sc(32), Top: a.sc(104), Right: w - a.sc(32), Bottom: a.sc(304)},
		trackR:         win32.RECT{Left: a.sc(56), Top: a.sc(242), Right: w - a.sc(56), Bottom: a.sc(250)},
	}
}

func pointIn(x, y int32, r win32.RECT) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

func pointFromLParam(l uintptr) (int32, int32) {
	return int32(l & 0xFFFF), int32((l >> 16) & 0xFFFF)
}

func (a *app) onMouseMove(l uintptr) {
	x, y := pointFromLParam(l)
	s := a.snapshot()
	lay := a.layout(s)
	hp := lay.primaryEnabled && pointIn(x, y, lay.primaryR)
	hq := pointIn(x, y, lay.quitR)
	ho := lay.hasOpen && pointIn(x, y, lay.openR)
	hc := pointIn(x, y, lay.closeR)
	hm := pointIn(x, y, lay.minR)
	a.mu.Lock()
	changed := a.hoverPrimary != hp || a.hoverQuit != hq || a.hoverOpen != ho || a.hoverClose != hc || a.hoverMinimize != hm
	a.hoverPrimary, a.hoverQuit, a.hoverOpen, a.hoverClose, a.hoverMinimize = hp, hq, ho, hc, hm
	a.mu.Unlock()
	if hp || hq || ho || hc || hm {
		win32.SetCursor(win32.LoadCursor(win32.IDC_HAND))
	} else {
		win32.SetCursor(win32.LoadCursor(win32.IDC_ARROW))
	}
	if changed && a.hwnd != 0 {
		win32.InvalidateRect(a.hwnd, nil, false)
	}
}

func (a *app) onClick(l uintptr) {
	x, y := pointFromLParam(l)
	s := a.snapshot()
	lay := a.layout(s)
	switch {
	case pointIn(x, y, lay.closeR):
		win32.PostMessage(a.hwnd, win32.WM_CLOSE, 0, 0)
	case pointIn(x, y, lay.minR):
		win32.ShowWindow(a.hwnd, win32.SW_MINIMIZE)
	case lay.primaryEnabled && pointIn(x, y, lay.primaryR):
		a.handlePrimary()
	case pointIn(x, y, lay.quitR):
		win32.PostMessage(a.hwnd, win32.WM_CLOSE, 0, 0)
	case lay.hasOpen && pointIn(x, y, lay.openR):
		openDownloadDir(s.file)
	case y < a.sc(76):
		win32.ReleaseCapture()
		win32.SendMessage(a.hwnd, wmNCLButtonDown, htCaption, 0)
	}
}

func openDownloadDir(file string) {
	if file == "" {
		return
	}
	win32.ShellOpen(filepath.Dir(file))
}

func (a *app) onKey(vk int) {
	switch vk {
	case win32.VK_ESCAPE:
		win32.PostMessage(a.hwnd, win32.WM_CLOSE, 0, 0)
	case win32.VK_RETURN:
		s := a.snapshot()
		lay := a.layout(s)
		if lay.primaryEnabled {
			a.handlePrimary()
		}
	}
}

func (a *app) onTimer() {
	a.mu.Lock()
	a.tick++
	phase := a.phase
	a.mu.Unlock()
	switch phase {
	case "connecting", "downloading", "verifying", "launching":
		if a.hwnd != 0 {
			win32.InvalidateRect(a.hwnd, nil, false)
		}
	}
}

func (a *app) handlePrimary() {
	s := a.snapshot()
	switch s.phase {
	case "idle", "error":
		if a.opt.Version == "" || a.opt.SHA == "" {
			return
		}
		a.startDownload()
	case "existing", "launched", "launch_error":
		if s.file != "" {
			a.launchFile(s.file)
		}
	}
}

func (a *app) startDownload() {
	a.mu.Lock()
	if a.phase == "connecting" || a.phase == "downloading" || a.phase == "verifying" || a.phase == "launching" {
		a.mu.Unlock()
		return
	}
	a.phase = "connecting"
	a.source = "镜像站 github.tbap.top"
	a.done, a.total, a.speed = 0, 0, 0
	a.detail, a.errText = "正在连接下载源…", ""
	a.tick = 0
	a.mu.Unlock()
	win32.SetTimer(a.hwnd, 1, 100)

	go func() {
		opt := a.opt
		opt.Progress = func(p Progress) {
			a.mu.Lock()
			a.phase = p.Phase
			if p.Source != "" {
				a.source = p.Source
			}
			a.done, a.total, a.speed = p.Done, p.Total, p.Speed
			if p.Phase == "ready" {
				a.detail = ""
			} else if p.Detail != "" {
				a.detail = p.Detail
			}
			a.mu.Unlock()
			win32.PostMessage(a.hwnd, wmAppRefresh, 0, 0)
		}
		path, err := downloadInstaller(context.Background(), opt)
		win32.KillTimer(a.hwnd, 1)
		if err != nil {
			a.mu.Lock()
			a.phase = "error"
			a.errText = err.Error()
			a.mu.Unlock()
			win32.PostMessage(a.hwnd, wmAppRefresh, 0, 0)
			return
		}
		a.launchFile(path)
	}()
}

func (a *app) launchFile(path string) {
	if path == "" {
		return
	}
	a.mu.Lock()
	a.file = path
	a.phase = "launching"
	a.errText = ""
	a.done, a.total = 1, 1
	a.mu.Unlock()
	win32.PostMessage(a.hwnd, wmAppRefresh, 0, 0)

	ok := win32.ShellOpen(path)
	a.mu.Lock()
	if !ok {
		a.phase = "launch_error"
		a.errText = "启动安装程序失败：无法通过系统打开安装包（可能被安全策略拦截）"
	} else {
		a.phase = "launched"
		a.errText = ""
	}
	a.mu.Unlock()
	win32.PostMessage(a.hwnd, wmAppRefresh, 0, 0)
}

func (a *app) paint(h win32.HWND) {
	dc, ps := win32.BeginPaint(h)
	defer win32.EndPaint(h, &ps)
	cr := win32.ClientRect(h)
	w, hh := cr.Width(), cr.Height()
	if w <= 0 || hh <= 0 {
		return
	}
	mem := win32.CreateCompatibleDC(dc)
	bmp, _ := win32.CreateDIBSection(dc, w, hh)
	old := win32.SelectObject(mem, uintptr(bmp))
	a.draw(mem, w, hh)
	win32.BitBlt(dc, 0, 0, w, hh, mem, 0, 0, win32.SRCCOPY)
	win32.SelectObject(mem, old)
	win32.DeleteObject(uintptr(bmp))
	win32.DeleteDC(mem)
}

func drawRoundRect(dc win32.HDC, r win32.RECT, rad int32, fill, border uint32) {
	br := win32.CreateSolidBrush(fill)
	pen := win32.CreatePen(0, 1, border)
	oldB := win32.SelectObject(dc, uintptr(br))
	oldP := win32.SelectObject(dc, uintptr(pen))
	win32.RoundRect(dc, r, rad)
	win32.SelectObject(dc, oldB)
	win32.SelectObject(dc, oldP)
	win32.DeleteObject(uintptr(br))
	win32.DeleteObject(uintptr(pen))
}

func fillSolid(dc win32.HDC, r win32.RECT, color uint32) {
	br := win32.CreateSolidBrush(color)
	win32.FillRect(dc, r, win32.HBRUSH(br))
	win32.DeleteObject(uintptr(br))
}

func fillEllipse(dc win32.HDC, r win32.RECT, color uint32) {
	br := win32.CreateSolidBrush(color)
	oldB := win32.SelectObject(dc, uintptr(br))
	oldP := win32.SelectObject(dc, win32.GetStockObject(nullPenStockIdx))
	win32.Ellipse(dc, r)
	win32.SelectObject(dc, oldB)
	win32.SelectObject(dc, oldP)
	win32.DeleteObject(uintptr(br))
}

func (a *app) drawText(dc win32.HDC, s string, r win32.RECT, fontKey string, color uint32, flags uint32) {
	f := a.fonts[fontKey]
	if f == 0 || s == "" {
		return
	}
	old := win32.SelectObject(dc, uintptr(f))
	win32.SetBkMode(dc, win32.TRANSPARENT)
	win32.SetTextColor(dc, color)
	rr := r
	win32.DrawText(dc, s, &rr, flags|win32.DT_NOPREFIX)
	win32.SelectObject(dc, old)
}

func (a *app) textWidth(dc win32.HDC, s, fontKey string) int32 {
	f := a.fonts[fontKey]
	if f == 0 {
		return 0
	}
	old := win32.SelectObject(dc, uintptr(f))
	w := win32.TextWidth(dc, s)
	win32.SelectObject(dc, old)
	return w
}

func (a *app) draw(dc win32.HDC, w, h int32) {
	s := a.snapshot()
	lay := a.layout(s)
	a.mu.Lock()
	hp, hq, ho, hc, hm := a.hoverPrimary, a.hoverQuit, a.hoverOpen, a.hoverClose, a.hoverMinimize
	a.mu.Unlock()

	full := win32.RECT{Left: 0, Top: 0, Right: w, Bottom: h}
	fillSolid(dc, full, colPage)
	// 细边框，替代系统标题栏。
	fillSolid(dc, win32.RECT{Left: 0, Top: 0, Right: w, Bottom: a.sc(1)}, colBorder)
	fillSolid(dc, win32.RECT{Left: 0, Top: h - a.sc(1), Right: w, Bottom: h}, colBorder)
	fillSolid(dc, win32.RECT{Left: 0, Top: 0, Right: a.sc(1), Bottom: h}, colBorder)
	fillSolid(dc, win32.RECT{Left: w - a.sc(1), Top: 0, Right: w, Bottom: h}, colBorder)

	// 顶部品牌区
	brand := win32.RECT{Left: a.sc(32), Top: a.sc(26), Right: a.sc(78), Bottom: a.sc(72)}
	if a.logoDC != 0 {
		win32.BitBlt(dc, brand.Left, brand.Top, a.logoSz, a.logoSz, a.logoDC, 0, 0, win32.SRCCOPY)
	} else {
		drawRoundRect(dc, brand, a.sc(11), colAccent, colAccent)
		a.drawText(dc, "W", brand, "brand", colWhite, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	}
	a.drawText(dc, "WIN7 Harness", win32.RECT{Left: a.sc(92), Top: a.sc(20), Right: w - a.sc(100), Bottom: a.sc(50)}, "title", colTextPrimary, win32.DT_LEFT|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_END_ELLIPSIS)
	a.drawText(dc, "Windows 7 SP1 安装助手 · 自动识别系统架构", win32.RECT{Left: a.sc(92), Top: a.sc(49), Right: w - a.sc(100), Bottom: a.sc(70)}, "sub", colTextThird, win32.DT_LEFT|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_END_ELLIPSIS)

	// 窗口控制按钮
	if hm {
		drawRoundRect(dc, lay.minR, a.sc(8), colTrack, colTrack)
	}
	if hc {
		drawRoundRect(dc, lay.closeR, a.sc(8), colBadSoft, colBadBorder)
	}
	a.drawText(dc, "–", lay.minR, "ctrl", colTextSecond, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	closeColor := colTextSecond
	if hc {
		closeColor = colBad
	}
	a.drawText(dc, "×", lay.closeR, "ctrl", closeColor, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)

	// 主卡片
	drawRoundRect(dc, lay.cardR, a.sc(12), colCard, colBorder)
	cardPadL := a.sc(56)
	cardPadR := w - a.sc(56)

	// 架构胶囊 + 版本
	chipText := "检测到 " + archLabel(a.opt.Arch)
	cw := a.textWidth(dc, chipText, "chip") + a.sc(24)
	chip := win32.RECT{Left: cardPadL, Top: a.sc(124), Right: cardPadL + cw, Bottom: a.sc(150)}
	drawRoundRect(dc, chip, a.sc(13), colAccentSoft, colAccentBorder)
	a.drawText(dc, chipText, chip, "chip", colAccentHover, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	verText := "v" + a.opt.Version
	a.drawText(dc, verText, win32.RECT{Left: cardPadR - a.sc(160), Top: a.sc(124), Right: cardPadR, Bottom: a.sc(150)}, "version", colTextThird, win32.DT_RIGHT|win32.DT_VCENTER|win32.DT_SINGLELINE)

	// 状态标题与圆点
	statusTitle, statusDetail, dotColor, detailColor := a.statusTexts(s)
	dotSize := a.sc(8)
	dotR := win32.RECT{Left: cardPadL, Top: a.sc(173), Right: cardPadL + dotSize, Bottom: a.sc(173) + dotSize}
	fillEllipse(dc, dotR, dotColor)
	a.drawText(dc, statusTitle, win32.RECT{Left: cardPadL + a.sc(16), Top: a.sc(158), Right: cardPadR, Bottom: a.sc(192)}, "status", colTextPrimary, win32.DT_LEFT|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_END_ELLIPSIS)
	detailFlags := uint32(win32.DT_LEFT | win32.DT_WORDBREAK)
	if s.phase == "error" || s.phase == "launch_error" {
		detailFlags = win32.DT_LEFT | win32.DT_WORDBREAK
	}
	a.drawText(dc, statusDetail, win32.RECT{Left: cardPadL, Top: a.sc(197), Right: cardPadR, Bottom: a.sc(234)}, "detail", detailColor, detailFlags)

	// 进度条
	drawRoundRect(dc, lay.trackR, a.sc(4), colTrack, colTrack)
	trackW := lay.trackR.Right - lay.trackR.Left
	trackH := lay.trackR.Bottom - lay.trackR.Top
	indeterminate := false
	var ratio float64
	switch s.phase {
	case "connecting", "verifying", "launching":
		indeterminate = true
	case "downloading":
		if s.total > 0 {
			ratio = float64(s.done) / float64(s.total)
			if ratio > 1 {
				ratio = 1
			}
		} else {
			indeterminate = true
		}
	case "launched", "existing":
		ratio = 1
	}
	fillColor := colAccent
	if s.phase == "launched" || s.phase == "existing" {
		fillColor = colOk
	}
	if indeterminate {
		segW := a.sc(132)
		span := int(trackW) + int(segW)
		pos := int32((s.tick * int(a.sc(16))) % span)
		x0 := lay.trackR.Left + pos - segW
		x1 := lay.trackR.Left + pos
		if x0 < lay.trackR.Left {
			x0 = lay.trackR.Left
		}
		if x1 > lay.trackR.Right {
			x1 = lay.trackR.Right
		}
		if x1 > x0 {
			seg := win32.RECT{Left: x0, Top: lay.trackR.Top, Right: x1, Bottom: lay.trackR.Bottom}
			drawRoundRect(dc, seg, a.sc(4), fillColor, fillColor)
		}
	} else if ratio > 0 {
		fw := int32(float64(trackW) * ratio)
		if fw < trackH {
			fw = trackH
		}
		if fw > trackW {
			fw = trackW
		}
		fill := win32.RECT{Left: lay.trackR.Left, Top: lay.trackR.Top, Right: lay.trackR.Left + fw, Bottom: lay.trackR.Bottom}
		drawRoundRect(dc, fill, a.sc(4), fillColor, fillColor)
	}

	// 卡片底行：下载源 / 百分比
	footLine := "镜像站 github.tbap.top 等多线优先 · 失败自动切换 GitHub 直连"
	switch s.phase {
	case "existing", "launched":
		footLine = "SHA-256 校验通过 · " + filepath.Base(s.file)
	case "connecting", "downloading", "verifying", "launching", "error", "launch_error":
		if s.source != "" {
			footLine = "下载源：" + s.source
		}
	}
	a.drawText(dc, footLine, win32.RECT{Left: cardPadL, Top: a.sc(264), Right: cardPadR - a.sc(64), Bottom: a.sc(284)}, "small", colTextThird, win32.DT_LEFT|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_END_ELLIPSIS)
	if s.phase == "downloading" && s.total > 0 {
		pct := int(float64(s.done) * 100 / float64(s.total))
		if pct > 100 {
			pct = 100
		}
		a.drawText(dc, fmt.Sprintf("%d%%", pct), win32.RECT{Left: cardPadR - a.sc(60), Top: a.sc(264), Right: cardPadR, Bottom: a.sc(284)}, "small", colAccentHover, win32.DT_RIGHT|win32.DT_VCENTER|win32.DT_SINGLELINE)
	}

	// 底部按钮
	buttonBg(dc, a, lay.quitR, colCard, colBorder, hq)
	a.drawText(dc, "退出", lay.quitR, "button", colTextSecond, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	if lay.hasOpen {
		buttonBg(dc, a, lay.openR, colCard, colBorder, ho)
		a.drawText(dc, "打开下载目录", lay.openR, "button", colTextSecond, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	}
	if lay.primaryEnabled {
		bg := colAccent
		border := colAccent
		if hp {
			bg = colAccentHover
			border = colAccentHover
		}
		drawRoundRect(dc, lay.primaryR, a.sc(8), bg, border)
		a.drawText(dc, lay.primaryLabel, lay.primaryR, "button", colWhite, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	} else {
		drawRoundRect(dc, lay.primaryR, a.sc(8), colTrack, colBorder)
		a.drawText(dc, lay.primaryLabel, lay.primaryR, "button", colTextThird, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE)
	}

	// 页面底部说明
	a.drawText(dc, "小分发包负责识别架构、从镜像站下载并校验 SHA-256，安装由官方安装向导完成", win32.RECT{Left: a.sc(32), Top: a.sc(374), Right: w - a.sc(32), Bottom: a.sc(394)}, "small", colTextThird, win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_END_ELLIPSIS)
}

func buttonBg(dc win32.HDC, a *app, r win32.RECT, fill, border uint32, hover bool) {
	if hover {
		fill = colTrack
	}
	drawRoundRect(dc, r, a.sc(8), fill, border)
}

func (a *app) statusTexts(s stateSnapshot) (title, detail string, dotColor, detailColor uint32) {
	dotColor = colTextThird
	detailColor = colTextSecond
	switch s.phase {
	case "idle":
		title = "准备开始安装"
		detail = "将下载 " + assetName(a.opt.Version, a.opt.Arch) + "，校验通过后自动启动安装向导。"
	case "existing":
		title = "安装包已就绪"
		detail = "已找到校验通过的安装包，可以直接启动安装。"
		dotColor = colOk
	case "connecting":
		title = "正在连接镜像站…"
		detail = s.detail
		dotColor = colAccent
	case "downloading":
		title = "正在下载安装包"
		if s.total > 0 {
			detail = fmt.Sprintf("已下载 %s / %s · %s/s", humanBytes(s.done), humanBytes(s.total), humanBytes(s.speed))
		} else {
			detail = fmt.Sprintf("已下载 %s · %s/s", humanBytes(s.done), humanBytes(s.speed))
		}
		dotColor = colAccent
	case "verifying":
		title = "正在校验安装包"
		detail = "正在校验 SHA-256 完整性，请稍候…"
		dotColor = colAccent
	case "launching":
		title = "正在启动安装程序…"
		detail = "正在打开官方安装向导，请稍候。"
		dotColor = colAccent
	case "launched":
		title = "安装程序已启动"
		detail = "请按安装向导完成安装；本窗口可以关闭或再次运行安装程序。"
		dotColor = colOk
	case "error":
		title = "下载失败"
		detail = s.errText
		dotColor = colBad
		detailColor = colBad
	case "launch_error":
		title = "启动安装程序失败"
		detail = s.errText
		dotColor = colBad
		detailColor = colBad
	}
	return
}
