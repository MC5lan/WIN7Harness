//go:build windows

package chromium

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// repoRootOf 从测试工作目录向上找仓库根。
func repoRootOf(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// resolveRuntime 解析仓库里的 Chromium 109；缺失时跳过（CI/未 fetch 的机器）。
func resolveRuntime(t *testing.T) string {
	t.Helper()
	exe, err := Resolve(Options{
		RepoRoot:  repoRootOf(t),
		LookupEnv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatalf("W7H_REQUIRE_BROWSER=1 但本机没有 Chromium 109 运行时（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
		}
		t.Skipf("本机没有 Chromium 109 运行时，跳过真实启动：%v", err)
	}
	return exe
}

func TestLaunchReportsVersionAndCloses(t *testing.T) {
	exe := resolveRuntime(t)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	start := time.Now()
	p, err := Launch(ctx, LaunchOptions{Executable: exe, Headless: true, StartTimeout: 40 * time.Second})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	t.Logf("启动耗时 %s，端口 %d，版本 %s", time.Since(start).Round(time.Millisecond), p.Port(), p.Version())

	if p.Port() <= 0 {
		t.Fatalf("端口异常：%d", p.Port())
	}
	if !strings.Contains(p.Version(), "Chrome/"+VersionPrefix) {
		t.Fatalf("/json/version 返回 %q，期望 Chrome/109.x", p.Version())
	}
	if !strings.HasPrefix(p.DebugURL(), "http://127.0.0.1:") {
		t.Fatalf("DebugURL 异常：%s", p.DebugURL())
	}

	profile := p.UserDataDir()
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// 关闭后端口必须不再接受连接（进程真的退出了）。
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(p.Port()), 300*time.Millisecond)
		if err != nil {
			break
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatalf("Close 后端口 %d 仍可连接，进程未退出", p.Port())
		}
		time.Sleep(200 * time.Millisecond)
	}

	// 自动创建的 profile 应被清理。
	if _, err := os.Stat(profile); err == nil {
		t.Fatalf("自动 profile 未清理：%s", profile)
	}
}

func TestLaunchEarlyExitReturnsWithoutCloseTimeout(t *testing.T) {
	// 用一个立即退出的 chrome.exe 替身验证失败路径：waitEndpoint 与 Close
	// 都会等进程退出，单值通道被先到者消费后另一个会白等 10s。
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		t.Skip("SystemRoot 未设置")
	}
	raw, err := os.ReadFile(filepath.Join(sysRoot, "System32", "cmd.exe"))
	if err != nil {
		t.Skipf("读取 cmd.exe 失败：%v", err)
	}
	fake := filepath.Join(t.TempDir(), "chrome.exe")
	if err := os.WriteFile(fake, raw, 0o755); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	_, err = Launch(context.Background(), LaunchOptions{
		Executable:   fake,
		ExtraArgs:    []string{"/c", "exit", "7"},
		StartTimeout: 5 * time.Second,
	})
	if err == nil {
		t.Fatal("提前退出的进程不应返回成功")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("提前退出后 Launch 耗时 %s，Close 不应再等 10s", elapsed)
	}
}

func TestLaunchRejectsMissingExe(t *testing.T) {
	_, err := Launch(context.Background(), LaunchOptions{Executable: filepath.Join(t.TempDir(), "nope", "chrome.exe")})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("应报 ErrNotFound，实际 %v", err)
	}
}

func TestLaunchWithExplicitPortAndProfile(t *testing.T) {
	exe := resolveRuntime(t)
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(t.TempDir(), "profile")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	p, err := Launch(ctx, LaunchOptions{
		Executable:   exe,
		UserDataDir:  profile,
		Port:         port,
		Headless:     true,
		StartTimeout: 40 * time.Second,
		ExtraArgs:    []string{"--lang=zh-CN"},
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if p.Port() != port {
		t.Fatalf("应使用指定端口 %d，实际 %d", port, p.Port())
	}
	if p.UserDataDir() != profile {
		t.Fatalf("应使用指定 profile：%s", p.UserDataDir())
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// 外部 profile 不由进程清理。
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("显式 profile 不应被删除：%v", err)
	}
}
