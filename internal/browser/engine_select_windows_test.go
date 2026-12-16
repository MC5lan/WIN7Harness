//go:build windows

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
)

// stubExe 在 dir 下造一个假的 chrome.exe（只校验路径存在，不执行）。
func stubExe(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	exe := filepath.Join(dir, "chrome.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o644); err != nil {
		t.Fatalf("write %s: %v", exe, err)
	}
	return exe
}

// noEnv 模拟没有任何覆盖环境变量的干净机器。
func noEnv(string) (string, bool) { return "", false }

// AC-5 回归：auto 的探测顺序不变，且 chromium109 不会被 auto 选中（必须显式指定）。
func TestPickEngineChromium109ExplicitOnly(t *testing.T) {
	cfg := core.BrowserConfig{Engine: "chromium109"}
	cfg.Normalize()
	if got := pickEngine(cfg); got != "chromium109" {
		t.Fatalf("pickEngine=%q，want chromium109（不得回退其它浏览器）", got)
	}

	auto := core.BrowserConfig{Engine: "auto"}
	auto.Normalize()
	if got := pickEngine(auto); got == "chromium109" {
		t.Fatal("engine=auto 不应解析到 chromium109（灰度必须显式选择）")
	}
}

// ADR-008：386 进程不提供 Chromium 109，解析阶段就该返回 ErrUnsupportedArch。
func TestChromium109OptionsArch(t *testing.T) {
	want := `C:\tools\chromium\chrome.exe`
	opt := chromium109Options("  " + want + "  ")
	if opt.Explicit != want {
		t.Fatalf("Explicit=%q，want %q（应去掉首尾空白）", opt.Explicit, want)
	}

	switch runtime.GOARCH {
	case "386":
		if opt.Arch != "x86" {
			t.Fatalf("386 进程的 Arch=%q，want x86", opt.Arch)
		}
		if _, err := chromium.Resolve(opt); !errors.Is(err, chromium.ErrUnsupportedArch) {
			t.Fatalf("386 进程应返回 ErrUnsupportedArch，实际 %v", err)
		}
	default:
		if opt.Arch != "x64" {
			t.Fatalf("%s 进程的 Arch=%q，want x64", runtime.GOARCH, opt.Arch)
		}
	}
}

// AC-3：ExecutablePath 优先于内置路径（三种组合：仅内置、仅外部、两者都有）。
// 走的是生产链路 chromium109Options → chromium.Resolve，只把探测目录注入成隔离目录。
func TestChromium109PathPrecedence(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("386 进程不提供 Chromium 109（ADR-008）")
	}

	root := t.TempDir()
	builtinRoot := filepath.Join(root, "dist")
	builtinExe := stubExe(t, filepath.Join(builtinRoot, "chromium109", "x64"))
	externalExe := stubExe(t, filepath.Join(root, "external"))
	emptyRoot := filepath.Join(root, "dist-empty") // 发布目录不存在 = 没有内置
	emptyRepo := filepath.Join(root, "repo-empty")

	withDirs := func(custom, exeDir string) chromium.Options {
		opt := chromium109Options(custom)
		opt.ExeDir = exeDir
		opt.RepoRoot = emptyRepo
		opt.LookupEnv = noEnv
		return opt
	}

	t.Run("仅内置", func(t *testing.T) {
		got, err := chromium.Resolve(withDirs("", builtinRoot))
		if err != nil || got != builtinExe {
			t.Fatalf("got=%q err=%v，want %q", got, err, builtinExe)
		}
	})

	t.Run("仅外部", func(t *testing.T) {
		got, err := chromium.Resolve(withDirs(externalExe, emptyRoot))
		if err != nil || got != externalExe {
			t.Fatalf("got=%q err=%v，want %q（没有内置时只能用外部）", got, err, externalExe)
		}
	})

	t.Run("两者都有时外部优先", func(t *testing.T) {
		got, err := chromium.Resolve(withDirs(externalExe, builtinRoot))
		if err != nil || got != externalExe {
			t.Fatalf("got=%q err=%v，want %q（外部路径必须优先）", got, err, externalExe)
		}
		if got == builtinExe {
			t.Fatal("解析结果不应回落到内置路径")
		}
	})
}

// AC-2：未安装 109 时 browser_open 的错误包含期望路径与获取命令，且不启动其它浏览器。
func TestStartHeadlessChromium109Missing(t *testing.T) {
	root := t.TempDir()
	opt := chromium109Options("")
	opt.ExeDir = filepath.Join(root, "dist")
	opt.RepoRoot = filepath.Join(root, "repo")
	opt.LookupEnv = noEnv

	cfg := core.BrowserConfig{Engine: "chromium109"}
	cfg.Normalize()
	proc, err := startHeadlessBrowserWithChromium109(cfg, filepath.Join(root, "profile"), 9222, opt)
	if err == nil {
		if proc != nil {
			proc.Kill()
		}
		t.Fatal("未安装 Chromium 109 时应返回错误，不能启动浏览器")
	}
	if proc != nil {
		t.Fatal("解析失败时不应返回已启动的进程")
	}

	if runtime.GOARCH == "386" {
		// 386 在解析阶段就被 ADR-008 拦下，不会走到"未安装"分支。
		if !errors.Is(err, chromium.ErrUnsupportedArch) {
			t.Fatalf("386 应返回 ErrUnsupportedArch，实际 %v", err)
		}
		return
	}

	if !errors.Is(err, ErrChromium109NotFound) {
		t.Fatalf("错误应匹配 ErrChromium109NotFound，实际 %v", err)
	}
	msg := err.Error()
	t.Logf("未安装时的错误文本：%s", msg)
	if strings.Contains(msg, "引擎不可用") {
		t.Errorf("错误文本不应再套一层前缀（Resolve 已带 chromium109 品牌）：%s", msg)
	}
	wants := []string{
		"scripts\\fetch_chromium109.ps1",                                     // 获取命令
		filepath.Join(opt.RepoRoot, "third_party", "chromium109", "runtime"), // 期望路径（仓库布局）
		filepath.Join(opt.ExeDir, "chromium109", "x64"),                      // 期望路径（发布布局）
	}
	for _, want := range wants {
		if !strings.Contains(msg, want) {
			t.Errorf("错误信息缺少 %q：%s", want, msg)
		}
	}
}
