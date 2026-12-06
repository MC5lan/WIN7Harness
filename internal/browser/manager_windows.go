//go:build windows

package browser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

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
		exe := resolveBrowserExe(engine, cfg.ExecutablePath)
		if exe == "" {
			return nil, fmt.Errorf("未找到 %s 可执行文件", engine)
		}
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
	case "cdp_url":
		return nil, errors.New("外部 CDP 模式请直接在你自己的浏览器窗口中完成登录")
	default:
		return nil, errors.New("未找到可用的浏览器引擎（请确认 WebView2 运行时或 Chrome/Edge 已安装）")
	}
}

func startHeadlessBrowser(cfg core.BrowserConfig, profileDir string, port int) (procHandle, error) {
	_ = os.MkdirAll(profileDir, 0o755)
	engine := pickEngine(cfg)
	switch engine {
	case "webview2":
		return startWebViewHost(cfg, profileDir, port, "", false)
	case "chrome", "edge":
		exe := resolveBrowserExe(engine, cfg.ExecutablePath)
		if exe == "" {
			return nil, fmt.Errorf("未找到 %s 可执行文件", engine)
		}
		args := []string{
			"--headless",
			"--disable-gpu",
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
	default:
		return nil, errors.New("未找到可用的浏览器引擎（请确认随包 WebView2 109 运行时或 Chrome/Edge 可用）")
	}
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
	case "webview2", "chrome", "edge", "cdp_url":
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

func resolveBrowserExe(engine, custom string) string {
	if engine == "chrome" {
		return resolveChromePath(custom)
	}
	if engine == "edge" {
		return resolveEdgePath(custom)
	}
	return ""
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
