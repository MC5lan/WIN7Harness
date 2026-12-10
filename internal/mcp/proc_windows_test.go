//go:build windows

package mcp

import (
	"strings"
	"testing"
)

func TestNewMCPCommandAllowsUnicodePaths(t *testing.T) {
	path := `C:\Users\张三（测试）\Program Files (x86)\node.exe`
	cmd, err := newMCPCommand(path, []string{"--version"})
	if err != nil {
		t.Fatalf("中文/括号路径应允许：%v", err)
	}
	if !strings.Contains(cmd.Path, "张三") || !strings.Contains(cmd.Path, "(x86)") {
		t.Fatalf("path=%q", cmd.Path)
	}
}

func TestNewMCPCommandRejectsShellMetacharacters(t *testing.T) {
	for _, c := range []string{
		`cmd.exe&whoami`,
		`cmd.exe|whoami`,
		`cmd.exe>out`,
		`cmd.exe<in`,
		`cmd.exe^`,
		`cmd.exe%PATH%`,
		`cmd.exe"`,
		`cmd.exe!x`,
		"cmd.exe\r\nwhoami",
	} {
		if _, err := newMCPCommand(c, nil); err == nil {
			t.Fatalf("应拒绝：%q", c)
		}
	}
}
