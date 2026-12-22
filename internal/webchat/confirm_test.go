//go:build windows

package webchat

import (
	"strings"
	"testing"
)

func TestConfirmToolName(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"需要授权：run_command（高风险）", "run_command"},
		{"需要授权: write_file", "write_file"},
		{"需要授权：apply_patch（修改 2 个文件）", "apply_patch"},
		{"预算即将用完", ""},
		{"需要授权：", ""},
	}
	for _, tc := range cases {
		if got := confirmToolName(tc.title); got != tc.want {
			t.Fatalf("confirmToolName(%q)=%q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestTrayMenuTitle(t *testing.T) {
	if got := trayMenuTitle("  ", false); got != "新会话" {
		t.Fatalf("empty title=%q", got)
	}
	if got := trayMenuTitle("  ", true); got != "New chat" {
		t.Fatalf("empty English title=%q", got)
	}
	long := strings.Repeat("很长的会话标题", 8)
	got := trayMenuTitle(long, false)
	if len([]rune(got)) > 35 || got[len(got)-3:] != "..." {
		t.Fatalf("truncated title=%q", got)
	}
}
