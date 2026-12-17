//go:build windows

package page

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsExtendedPath(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"drive", `C:\work\out.pdf`, `\\?\C:\work\out.pdf`},
		{"unc", `\\server\share\out.pdf`, `\\?\UNC\server\share\out.pdf`},
		{"already extended", `\\?\C:\work\out.pdf`, `\\?\C:\work\out.pdf`},
		{"relative", `work\out.pdf`, `work\out.pdf`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := windowsExtendedPath(tc.in); got != tc.want {
				t.Fatalf("windowsExtendedPath(%q)=%q，期望 %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestPublishPDFTempLongPath(t *testing.T) {
	dir := t.TempDir()
	for len(dir) < 300 {
		dir = filepath.Join(dir, strings.Repeat("p", 32))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建长路径目录失败：%v", err)
	}
	tempPath := filepath.Join(dir, ".w7h-pdf-long.tmp")
	finalPath := filepath.Join(dir, "long.pdf")
	payload := []byte("%PDF-1.7\nlong path\n%%EOF\n")
	if err := os.WriteFile(tempPath, payload, 0o600); err != nil {
		t.Fatalf("写入临时文件失败：%v", err)
	}
	if err := publishPDFTemp(tempPath, finalPath); err != nil {
		t.Fatalf("长路径发布失败：%v", err)
	}
	raw, err := os.ReadFile(finalPath)
	if err != nil || string(raw) != string(payload) {
		t.Fatalf("长路径发布内容不一致：len=%d err=%v", len(raw), err)
	}
	if _, err := os.Lstat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("发布后临时文件仍存在：%v", err)
	}
}
