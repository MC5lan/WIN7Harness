package chromium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// LaunchOptions 是启动一个 Chromium 109 进程的参数。
type LaunchOptions struct {
	// Executable 是 chrome.exe 绝对路径（由 Resolve 得到）。
	Executable string
	// UserDataDir 为空时自动创建临时 profile 并在 Close 时清理。
	UserDataDir string
	// Port 为 0 时自动挑一个空闲端口。
	Port int
	// Headless 打开无头模式（默认用于自动化）。
	Headless bool
	// ExtraArgs 追加启动参数。
	ExtraArgs []string
	// StartTimeout 是等待调试端点就绪的上限，默认 20s。
	StartTimeout time.Duration
}

// Process 是一个已启动的 Chromium 进程。
type Process struct {
	cmd     *exec.Cmd
	port    int
	exe     string
	version string
	profile string
	owned   bool

	stderr  *tailBuffer
	done    chan struct{}
	waitErr error

	closeOnce sync.Once
	closeErr  error
}

// DebugURL 返回浏览器级 CDP 调试地址（http://127.0.0.1:<port>）。
func (p *Process) DebugURL() string { return "http://127.0.0.1:" + strconv.Itoa(p.port) }

// Port 返回调试端口。
func (p *Process) Port() int { return p.port }

// Version 返回 /json/version 里的 Browser 字段，例如 "Chrome/109.0.5414.0"。
func (p *Process) Version() string { return p.version }

// Executable 返回被启动的 chrome.exe 路径。
func (p *Process) Executable() string { return p.exe }

// UserDataDir 返回 profile 目录（自动创建时由本进程负责清理）。
func (p *Process) UserDataDir() string { return p.profile }

// Stderr 返回进程输出的尾部（启动失败时用于诊断）。
func (p *Process) Stderr() string { return p.stderr.String() }

// Launch 启动 Chromium 并等待调试端点可用。
//
// 失败时会清理子进程与临时 profile，不留下孤儿进程。
func Launch(ctx context.Context, opt LaunchOptions) (*Process, error) {
	if opt.Executable == "" {
		return nil, ErrNotFound
	}
	exe, err := filepath.Abs(opt.Executable)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(exe); err != nil || st.IsDir() {
		return nil, fmt.Errorf("%w: %s 不存在", ErrNotFound, exe)
	}

	port := opt.Port
	if port == 0 {
		port, err = freePort()
		if err != nil {
			return nil, err
		}
	}

	profile := opt.UserDataDir
	ownedProfile := false
	if profile == "" {
		profile, err = os.MkdirTemp("", "w7h-chromium109-*")
		if err != nil {
			return nil, err
		}
		ownedProfile = true
	} else if err := os.MkdirAll(profile, 0o755); err != nil {
		return nil, err
	}

	args := buildArgs(LaunchOptions{
		Executable:  exe,
		UserDataDir: profile,
		Port:        port,
		Headless:    opt.Headless,
		ExtraArgs:   opt.ExtraArgs,
	})

	cmd := exec.CommandContext(ctx, exe, args...)
	buf := &tailBuffer{max: 8192}
	cmd.Stdout = buf
	cmd.Stderr = buf

	if err := cmd.Start(); err != nil {
		if ownedProfile {
			_ = os.RemoveAll(profile)
		}
		return nil, fmt.Errorf("启动 Chromium 失败: %w", err)
	}

	p := &Process{
		cmd:     cmd,
		port:    port,
		exe:     exe,
		profile: profile,
		owned:   ownedProfile,
		stderr:  buf,
		done:    make(chan struct{}),
	}
	// 用关闭通道而不是发送一次结果：waitEndpoint 与 Close 都可能等待退出，
	// 单值通道会被先到者消费，另一个只能等到 10s 超时。
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()

	timeout := opt.StartTimeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if err := p.waitEndpoint(ctx, timeout); err != nil {
		_ = p.Close()
		return nil, err
	}
	return p, nil
}

// buildArgs 拼启动参数；单独抽出来便于单测在不启动进程的情况下断言。
func buildArgs(opt LaunchOptions) []string {
	args := []string{
		"--remote-debugging-port=" + strconv.Itoa(opt.Port),
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + opt.UserDataDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-background-timer-throttling",
		"--disable-sync",
		"--disable-default-apps",
		// 自动化场景不需要 GPU；Win7 老显卡上也能稳定启动。
		"--disable-gpu",
		// Win7 上中键自动滚动会吞掉 auxclick（SPEC-023 AC-4）；Playwright 同样禁用。
		"--disable-features=MiddleClickAutoscroll",
		"--window-size=1280,860",
	}
	if opt.Headless {
		args = append(args, "--headless")
	}
	args = append(args, opt.ExtraArgs...)
	args = append(args, "about:blank")
	return args
}

func (p *Process) waitEndpoint(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		select {
		case <-p.done:
			// 进程提前退出；把退出码与 stderr 尾部带上。
			// close(done) 先于这里发生，waitErr 的写入对当前 goroutine 可见。
			tail := p.stderr.String()
			if p.waitErr != nil {
				return fmt.Errorf("Chromium 提前退出: %w（stderr: %s）", p.waitErr, tail)
			}
			return fmt.Errorf("Chromium 提前退出（stderr: %s）", tail)
		case <-ctx.Done():
			return fmt.Errorf("等待 Chromium 调试端口被取消: %w", ctx.Err())
		default:
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.DebugURL()+"/json/version", nil)
		if err == nil {
			if resp, err := client.Do(req); err == nil {
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var v struct {
						Browser string `json:"Browser"`
					}
					if json.Unmarshal(body, &v) == nil && v.Browser != "" {
						p.version = v.Browser
						return nil
					}
				}
			}
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("等待 Chromium 调试端口超时（%s，stderr: %s）", timeout, p.stderr.String())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Close 结束进程并清理自动创建的 profile。
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = terminate(p.cmd)
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				p.closeErr = errors.New("Chromium 进程未在 10s 内退出")
			}
		}
		if p.owned && p.profile != "" {
			// Windows 上文件句柄释放有延迟，重试几次。
			for i := 0; i < 5; i++ {
				if err := os.RemoveAll(p.profile); err == nil {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
		}
	})
	return p.closeErr
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// tailBuffer 是有上限的写入缓冲，避免异常进程刷爆内存。
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if t.buf.Len() > t.max {
		keep := t.buf.Bytes()[t.buf.Len()-t.max:]
		next := make([]byte, len(keep))
		copy(next, keep)
		t.buf.Reset()
		t.buf.Write(next)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
