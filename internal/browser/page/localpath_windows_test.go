//go:build windows

package page

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"win7harness/internal/browser/core"
)

func windowsShortPath(t *testing.T, path string) string {
	t.Helper()
	src, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("UTF16PtrFromString(%q): %v", path, err)
	}
	buf := make([]uint16, len(path)+260)
	n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Fatalf("GetShortPathName(%q): n=%d err=%v", path, n, err)
	}
	return windows.UTF16ToString(buf[:n])
}

func TestLocalPathPolicyWindowsShortLongAliases(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	file := filepath.Join(root, "CaseFile.TXT")
	writeLocalTestFile(t, file, "alias")
	outsideFile := filepath.Join(outside, "secret.txt")
	writeLocalTestFile(t, outsideFile, "outside")

	wantRoot := canonicalLocalTestPath(t, root)
	shortRoot := windowsShortPath(t, root)
	if strings.EqualFold(shortRoot, wantRoot) {
		t.Skip("当前卷未启用 8.3 短路径别名")
	}
	wantFile := canonicalLocalTestPath(t, file)

	cases := []struct {
		name  string
		roots []string
		raw   string
		want  string
	}{
		{"short root from short input", []string{root}, filepath.Join(shortRoot, "CaseFile.TXT"), wantFile},
		{"long root from long input", []string{shortRoot}, file, wantFile},
		{"short root mixed case", []string{shortRoot}, strings.ToUpper(filepath.Join(shortRoot, "CaseFile.TXT")), wantFile},
		{"long root lower case", []string{root}, strings.ToLower(file), wantFile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy := NewLocalPathPolicy(tc.roots)
			if roots := policy.Roots(); len(roots) != 1 || !sameLocalTestPath(roots[0], wantRoot) {
				t.Fatalf("白名单根未归一为长路径: %q，期望 %q", roots, wantRoot)
			}
			got, err := policy.ResolveRead(tc.raw)
			if err != nil {
				t.Fatalf("短/长路径别名应放行 %q: %v", tc.raw, err)
			}
			if !sameLocalTestPath(got, tc.want) {
				t.Fatalf("规范路径=%q，期望 %q", got, tc.want)
			}
			writePath, err := policy.ResolveWrite(filepath.Join("nested", "out.bin"))
			if err != nil {
				t.Fatalf("相对写入应放行: %v", err)
			}
			wantWrite := filepath.Join(wantRoot, "nested", "out.bin")
			if !sameLocalTestPath(writePath, wantWrite) {
				t.Fatalf("相对写规范路径=%q，期望 %q", writePath, wantWrite)
			}
		})
	}

	policy := NewLocalPathPolicy([]string{shortRoot})
	shortOutside := windowsShortPath(t, outsideFile)
	if _, err := policy.ResolveRead(shortOutside); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("短路径形式的白名单外文件应拒绝，实际 %v", err)
	}

	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias-link")
	createDirEscapeLink(t, alias, windowsShortPath(t, realDir), true)
	gotAlias, err := policy.ResolveWrite(filepath.Join(shortRoot, "alias-link", "ok.txt"))
	if err != nil {
		t.Fatalf("短路径根下的白名单内目录联接目标应放行: %v", err)
	}
	wantAlias := filepath.Join(canonicalLocalTestPath(t, realDir), "ok.txt")
	if !sameLocalTestPath(gotAlias, wantAlias) {
		t.Fatalf("链接内短路径规范结果=%q，期望 %q", gotAlias, wantAlias)
	}
}
