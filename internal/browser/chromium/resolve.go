// Package chromium 负责独立 Chromium 109 的路径解析与进程启动。
//
// 版本策略见 third_party/chromium109/README.md：109 是最后支持 Win7 SP1 的
// 里程碑；官方快照桶只提供 x64 构建，32 位 Win7 走 WebView2（ADR-008）。
package chromium

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// PinnedRevision 是钉死的官方快照 revision；与 scripts/fetch_chromium109.ps1 保持一致。
	PinnedRevision = "1070054"
	// PinnedVersion 是该 revision 的实测版本（chrome.exe FileVersion）。
	PinnedVersion = "109.0.5414.0"
	// VersionPrefix 是允许的版本前缀；109 之后的构建在 Win7 上无法启动。
	VersionPrefix = "109."
	// DefaultArch 是默认架构：官方只提供 x64。
	DefaultArch = "x64"
	// EnvOverride 指向运行时目录（含 chrome.exe），用于测试与内部布署。
	EnvOverride = "WIN7H_CHROMIUM109_DIR"
)

var (
	// ErrNotFound 表示没有解析到可用的 chrome.exe。
	ErrNotFound = errors.New("chromium109: 未找到可用的 Chromium 109")
	// ErrUnsupportedArch 表示请求了官方不提供的架构。
	ErrUnsupportedArch = errors.New("chromium109: 不支持该架构")
)

// Options 是路径解析参数。
type Options struct {
	// Explicit 是 BrowserConfig.ExecutablePath：可以是 chrome.exe 也可以是目录。
	Explicit string
	// Arch 为空时取 DefaultArch。
	Arch string
	// RepoRoot 为空时从工作目录向上查找 go.mod。
	RepoRoot string
	// ExeDir 覆盖"程序所在目录"（发布布局探测）；为空时取 os.Executable。
	ExeDir string
	// LookupEnv 允许测试注入环境变量读取；为空时取 os.LookupEnv。
	LookupEnv func(string) (string, bool)
}

// Resolve 返回 chrome.exe 的绝对路径。
//
// 优先级（ADR-002）：显式路径 > 环境变量覆盖 > 发布布局 > 仓库布局。
func Resolve(opt Options) (string, error) {
	arch := opt.Arch
	if arch == "" {
		arch = DefaultArch
	}
	if arch != "x64" {
		return "", fmt.Errorf("%w: %q（官方快照没有 Win_%s 构建；32 位 Win7 请用 WebView2，见 ADR-008）",
			ErrUnsupportedArch, arch, arch)
	}

	lookup := opt.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}

	if p := opt.Explicit; p != "" {
		if exe, ok := asExe(p); ok {
			return exe, nil
		}
	}

	if dir, ok := lookup(EnvOverride); ok && strings.TrimSpace(dir) != "" {
		if exe, ok := asExe(strings.TrimSpace(dir)); ok {
			return exe, nil
		}
	}

	exeDir := opt.ExeDir
	if exeDir == "" {
		if p, err := os.Executable(); err == nil {
			exeDir = filepath.Dir(p)
		}
	}
	if exeDir != "" {
		// 发布布局：<dist>\chromium109\x64\chrome.exe
		if exe, ok := asExe(filepath.Join(exeDir, "chromium109", arch)); ok {
			return exe, nil
		}
	}

	repo := opt.RepoRoot
	if repo == "" {
		repo = findRepoRoot()
	}
	if repo != "" {
		candidates := []string{
			filepath.Join(repo, "third_party", "chromium109", "runtime", PinnedRevision, arch),
			filepath.Join(repo, "third_party", "chromium109", "runtime", arch),
		}
		for _, c := range candidates {
			if exe, ok := asExe(c); ok {
				return exe, nil
			}
		}
	}

	return "", fmt.Errorf("%w。已尝试：%s\n先运行 scripts\\fetch_chromium109.ps1 获取 Chromium %s（revision %s），或用 %s 指定目录",
		ErrNotFound, strings.Join(attemptedPaths(reportOptions(opt, exeDir, repo), arch, lookup), ", "), PinnedVersion, PinnedRevision, EnvOverride)
}

// asExe 判断 p 是 chrome.exe 还是包含 chrome.exe 的目录。
func asExe(p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		if strings.EqualFold(filepath.Base(abs), "chrome.exe") {
			return abs, true
		}
		return "", false
	}
	cand := filepath.Join(abs, "chrome.exe")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand, true
	}
	return "", false
}

// reportOptions 把实际探测到的目录补进 opt，使错误信息里出现"期望路径"而不是空列表。
// 现场排查时用户看到的是真实尝试过的绝对路径（SPEC-018 AC-2）。
func reportOptions(opt Options, exeDir, repo string) Options {
	if opt.ExeDir == "" {
		opt.ExeDir = exeDir
	}
	if opt.RepoRoot == "" {
		opt.RepoRoot = repo
	}
	return opt
}

// attemptedPaths 只用于补齐错误信息，便于现场排查。
func attemptedPaths(opt Options, arch string, lookup func(string) (string, bool)) []string {
	var out []string
	if opt.Explicit != "" {
		out = append(out, "explicit="+opt.Explicit)
	}
	if dir, ok := lookup(EnvOverride); ok {
		out = append(out, EnvOverride+"="+dir)
	}
	if opt.ExeDir != "" {
		out = append(out, filepath.Join(opt.ExeDir, "chromium109", arch))
	}
	if opt.RepoRoot != "" {
		out = append(out,
			filepath.Join(opt.RepoRoot, "third_party", "chromium109", "runtime", PinnedRevision, arch),
			filepath.Join(opt.RepoRoot, "third_party", "chromium109", "runtime", arch))
	}
	if len(out) == 0 {
		out = append(out, "（未提供显式路径、环境变量、仓库根）")
	}
	return out
}

// findRepoRoot 从工作目录向上找 go.mod。
func findRepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
	return ""
}

// Describe 返回当前平台对 Chromium 109 的支持结论（错误信息与 UI 提示用）。
func Describe() string {
	switch runtime.GOOS {
	case "windows":
		return "Chromium " + PinnedVersion + "（revision " + PinnedRevision + "，x64）"
	default:
		return "Chromium 109 仅在 Windows 上受支持（当前 " + runtime.GOOS + "）"
	}
}
