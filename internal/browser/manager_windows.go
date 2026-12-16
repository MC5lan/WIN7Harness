//go:build windows

package browser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
	"win7harness/internal/win32"
)

type winProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	job   uintptr
	mu    sync.Mutex
	done  chan struct{}
}

func wrapWinProc(cmd *exec.Cmd, stdin io.WriteCloser) *winProc {
	wp := &winProc{
		cmd:   cmd,
		stdin: stdin,
		done:  make(chan struct{}),
	}
	if cmd.Process != nil {
		if j, ok := win32.AssignJob(cmd.Process.Pid, win32.JobLimits{}); ok {
			wp.job = j
		}
	}
	go func() {
		_ = cmd.Wait()
		close(wp.done)
	}()
	return wp
}

func (p *winProc) Alive() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *winProc) Kill() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stdin != nil {
		_ = p.stdin.Close()
		p.stdin = nil
	}
	job := p.job
	p.job = 0
	p.mu.Unlock()

	select {
	case <-p.done:
		if job != 0 {
			win32.CloseHandle(job)
		}
		return
	case <-time.After(600 * time.Millisecond):
	}
	if job != 0 {
		win32.CloseHandle(job) // KILL_ON_JOB_CLOSE 终止整棵进程树
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(1 * time.Second):
	}
}

func startVisibleLoginBrowser(cfg core.BrowserConfig, profileDir, startURL string) (procHandle, error) {
	_ = os.MkdirAll(profileDir, 0o755)
	engine := pickEngine(cfg)
	switch engine {
	case "webview2":
		return startWebViewHost(cfg, profileDir, 0, startURL, true)
	case "chrome", "edge":
		exe, err := resolveBrowserExe(engine, cfg.ExecutablePath)
		if err != nil {
			return nil, err
		}
		return launchVisibleChromium(exe, cfg, profileDir, startURL)
	case "chromium109":
		exe, err := resolveChromium109Path(cfg.ExecutablePath)
		if err != nil {
			return nil, err
		}
		return launchVisibleChromium(exe, cfg, profileDir, startURL)
	case "cdp_url":
		return nil, errors.New("外部 CDP 模式请直接在你自己的浏览器窗口中完成登录")
	default:
		return nil, errors.New("未找到可用的浏览器引擎（请确认 WebView2 运行时或 Chrome/Edge 已安装）")
	}
}

func startHeadlessBrowser(cfg core.BrowserConfig, profileDir string, port int) (procHandle, error) {
	return startHeadlessBrowserWithChromium109(cfg, profileDir, port, chromium109Options(cfg.ExecutablePath))
}

// startHeadlessBrowserWithChromium109 与 startHeadlessBrowser 相同，只是显式传入
// chromium109 的解析参数：单测用它注入隔离目录，避免依赖本机是否 fetch 过运行时，
// 也避免引入包级可变状态。
func startHeadlessBrowserWithChromium109(cfg core.BrowserConfig, profileDir string, port int, c109 chromium.Options) (procHandle, error) {
	_ = os.MkdirAll(profileDir, 0o755)
	engine := pickEngine(cfg)
	switch engine {
	case "webview2":
		return startWebViewHost(cfg, profileDir, port, "", false)
	case "chrome", "edge":
		exe, err := resolveBrowserExe(engine, cfg.ExecutablePath)
		if err != nil {
			return nil, err
		}
		return launchHeadlessChromium(exe, cfg, profileDir, port)
	case "chromium109":
		// 未安装时这里直接返回带期望路径与获取命令的错误，绝不回退到其它浏览器（AC-2）。
		exe, err := chromium.Resolve(c109)
		if err != nil {
			return nil, err
		}
		return launchHeadlessChromium(exe, cfg, profileDir, port)
	default:
		return nil, errors.New("未找到可用的浏览器引擎（请确认随包 WebView2 109 运行时或 Chrome/Edge 可用）")
	}
}

// launchHeadlessChromium 启动带调试端口的无头浏览器；chrome/edge/chromium109 共用同一套参数。
func launchHeadlessChromium(exe string, cfg core.BrowserConfig, profileDir string, port int) (procHandle, error) {
	args := []string{
		"--headless",
		"--site-per-process",
		"--disable-gpu",
		// Win7 上中键自动滚动会吞掉 auxclick（SPEC-023 AC-4）；Playwright 同样禁用。
		"--disable-features=MiddleClickAutoscroll",
		"--remote-debugging-port=" + strconv.Itoa(port),
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=1280,860",
	}
	if cfg.IgnoreCertErrors {
		args = append(args, "--ignore-certificate-errors")
	}
	args = append(args, "about:blank")
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return wrapWinProc(cmd, nil), nil
}

// launchVisibleChromium 启动可见浏览器窗口（登录用）；chrome/edge/chromium109 共用。
func launchVisibleChromium(exe string, cfg core.BrowserConfig, profileDir, startURL string) (procHandle, error) {
	args := []string{
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
	}
	if cfg.IgnoreCertErrors {
		args = append(args, "--ignore-certificate-errors")
	}
	if startURL != "" {
		args = append(args, startURL)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return wrapWinProc(cmd, nil), nil
}

// chromium109Options 构造 chromium109 的解析参数。
//
// 架构按运行时映射：386 进程落到 x86，由 chromium.Resolve 返回 ErrUnsupportedArch
// 并提示改用 WebView2（ADR-008：不静默降级；与 WebView2 的 arch 映射保持一致）。
func chromium109Options(custom string) chromium.Options {
	arch := "x64"
	if runtime.GOARCH == "386" {
		arch = "x86"
	}
	return chromium.Options{Explicit: strings.TrimSpace(custom), Arch: arch}
}

// resolveChromium109Path 解析内置/外部 Chromium 109 的 chrome.exe（优先级见 chromium.Resolve）。
// 失败时错误文本已含期望路径与 scripts\fetch_chromium109.ps1 获取命令。
func resolveChromium109Path(custom string) (string, error) {
	return chromium.Resolve(chromium109Options(custom))
}

func startWebViewHost(cfg core.BrowserConfig, profileDir string, port int, startURL string, visible bool) (procHandle, error) {
	rt, err := ResolveWebView2Runtime()
	if err != nil {
		return nil, err
	}
	exe := strings.TrimSpace(os.Getenv("WIN7H_BROWSER_HOST_EXE"))
	if exe == "" {
		exe, err = os.Executable()
		if err != nil {
			return nil, err
		}
	}
	args := []string{
		"--browser-host",
		"--profile", profileDir,
		"--runtime", rt,
	}
	if port > 0 {
		args = append(args, "--port", strconv.Itoa(port))
	}
	if startURL != "" {
		args = append(args, "--url", startURL)
	}
	if visible {
		args = append(args, "--visible")
		if len(cfg.AllowedHosts) > 0 {
			args = append(args, "--hosts", strings.Join(cfg.AllowedHosts, ","))
		}
	}
	if cfg.IgnoreCertErrors {
		args = append(args, "--ignore-cert-errors")
	}
	cmd := exec.Command(exe, args...)
	if !visible {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	return wrapWinProc(cmd, stdin), nil
}

func pickEngine(cfg core.BrowserConfig) string {
	switch cfg.Engine {
	// chromium109 必须显式指定：auto 的探测顺序保持不变（AC-5）。
	case "webview2", "chromium109", "chrome", "edge", "cdp_url":
		return cfg.Engine
	default:
		if _, err := ResolveWebView2Runtime(); err == nil {
			return "webview2"
		}
		if resolveChromePath(cfg.ExecutablePath) != "" {
			return "chrome"
		}
		if resolveEdgePath(cfg.ExecutablePath) != "" {
			return "edge"
		}
		return ""
	}
}

func resolveBrowserExe(engine, custom string) (string, error) {
	switch engine {
	case "chrome":
		if p := resolveChromePath(custom); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("未找到 %s 可执行文件", engine)
	case "edge":
		if p := resolveEdgePath(custom); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("未找到 %s 可执行文件", engine)
	case "chromium109":
		return resolveChromium109Path(custom)
	}
	return "", fmt.Errorf("未知浏览器引擎：%s", engine)
}

func resolveChromePath(custom string) string {
	if custom = strings.TrimSpace(custom); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	for _, root := range []uintptr{win32.HKEY_LOCAL_MACHINE, win32.HKEY_CURRENT_USER} {
		if p, ok := win32.RegGetString(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`, ""); ok && p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func resolveEdgePath(custom string) string {
	if custom = strings.TrimSpace(custom); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	for _, root := range []uintptr{win32.HKEY_LOCAL_MACHINE, win32.HKEY_CURRENT_USER} {
		if p, ok := win32.RegGetString(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`, ""); ok && p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
