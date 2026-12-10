package chromium

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeExe 在 dir 下造一个假的 chrome.exe（只校验路径存在，不执行）。
func makeExe(t *testing.T, dir string) string {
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

func TestResolvePrecedence(t *testing.T) {
	root := t.TempDir()
	explicitDir := filepath.Join(root, "explicit")
	explicitExe := makeExe(t, explicitDir)
	envDir := filepath.Join(root, "env")
	envExe := makeExe(t, envDir)
	distDir := filepath.Join(root, "dist", "chromium109", "x64")
	distExe := makeExe(t, distDir)
	repoRoot := filepath.Join(root, "repo")
	repoExe := makeExe(t, filepath.Join(repoRoot, "third_party", "chromium109", "runtime", PinnedRevision, "x64"))

	env := func(string) (string, bool) { return envDir, true }
	noEnv := func(string) (string, bool) { return "", false }

	t.Run("显式 exe 优先", func(t *testing.T) {
		got, err := Resolve(Options{Explicit: explicitExe, ExeDir: filepath.Dir(distExe), RepoRoot: repoRoot, LookupEnv: env})
		if err != nil || got != explicitExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("显式目录", func(t *testing.T) {
		got, err := Resolve(Options{Explicit: explicitDir, LookupEnv: noEnv})
		if err != nil || got != explicitExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("环境变量覆盖", func(t *testing.T) {
		got, err := Resolve(Options{ExeDir: filepath.Dir(distExe), RepoRoot: repoRoot, LookupEnv: env})
		if err != nil || got != envExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("发布布局", func(t *testing.T) {
		exeDir := filepath.Join(root, "dist")
		got, err := Resolve(Options{ExeDir: exeDir, RepoRoot: repoRoot, LookupEnv: noEnv})
		if err != nil || got != distExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("仓库布局", func(t *testing.T) {
		got, err := Resolve(Options{RepoRoot: repoRoot, LookupEnv: noEnv})
		if err != nil || got != repoExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("仓库扁平布局兼容", func(t *testing.T) {
		flatRoot := filepath.Join(root, "flat")
		flatExe := makeExe(t, filepath.Join(flatRoot, "third_party", "chromium109", "runtime", "x64"))
		got, err := Resolve(Options{RepoRoot: flatRoot, LookupEnv: noEnv})
		if err != nil || got != flatExe {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("显式路径不是 chrome.exe 时继续降级", func(t *testing.T) {
		other := filepath.Join(root, "other", "msedge.exe")
		if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(other, []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := Resolve(Options{
			Explicit:  other,
			ExeDir:    filepath.Join(root, "dist"),
			RepoRoot:  filepath.Join(root, "empty-repo"),
			LookupEnv: noEnv,
		})
		if err != nil || got != distExe {
			t.Fatalf("got=%q err=%v want=%q", got, err, distExe)
		}
	})
}

func TestResolveUnsupportedArch(t *testing.T) {
	_, err := Resolve(Options{Arch: "x86"})
	if !errors.Is(err, ErrUnsupportedArch) {
		t.Fatalf("x86 应报 ErrUnsupportedArch，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "ADR-008") {
		t.Fatalf("错误信息应指向 32 位策略：%v", err)
	}
}

func TestResolveNotFoundMessage(t *testing.T) {
	empty := t.TempDir()
	_, err := Resolve(Options{
		ExeDir:    filepath.Join(empty, "dist"),
		RepoRoot:  empty,
		LookupEnv: func(string) (string, bool) { return "", false },
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("应报 ErrNotFound，实际 %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"fetch_chromium109.ps1", PinnedRevision, EnvOverride} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误信息缺少 %q：%s", want, msg)
		}
	}
}

func TestResolveRepoRootAutoDetect(t *testing.T) {
	// 当前测试的工作目录在 internal/browser/chromium，向上应能发现 go.mod。
	if got := findRepoRoot(); got == "" {
		t.Fatal("未从工作目录向上找到 go.mod")
	} else if _, err := os.Stat(filepath.Join(got, "go.mod")); err != nil {
		t.Fatalf("repo root 不含 go.mod：%s", got)
	}
}

func TestBuildArgs(t *testing.T) {
	args := buildArgs(LaunchOptions{
		Port:        9222,
		UserDataDir: `C:\tmp\profile`,
		Headless:    true,
		ExtraArgs:   []string{"--lang=zh-CN"},
	})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--remote-debugging-port=9222",
		"--remote-debugging-address=127.0.0.1",
		`--user-data-dir=C:\tmp\profile`,
		"--no-first-run",
		"--headless",
		"--lang=zh-CN",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("启动参数缺少 %q：%s", want, joined)
		}
	}
	if !strings.HasSuffix(joined, "about:blank") {
		t.Errorf("最后一个参数应为 about:blank：%s", joined)
	}
	if strings.Contains(strings.Join(buildArgs(LaunchOptions{Port: 1}), " "), "--headless") {
		t.Error("Headless=false 时不应出现 --headless")
	}
}

func TestDescribe(t *testing.T) {
	if got := Describe(); !strings.Contains(got, PinnedVersion) && !strings.Contains(got, "Windows") {
		t.Fatalf("Describe 输出异常：%s", got)
	}
}
