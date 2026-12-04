package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCommandCwdOutsideRequiresConfirm(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Dir(dir)
	_, err := runCommand(&Context{WorkDir: dir}, map[string]interface{}{
		"command": "echo hi",
		"cwd":     outside,
	})
	if err == nil || !strings.Contains(err.Error(), "工作区之外") {
		t.Fatalf("工作区外 cwd 应 fail-closed，实际：%v", err)
	}
}

func TestRunCommandUnknownRequiresConfirm(t *testing.T) {
	dir := t.TempDir()
	_, err := runCommand(&Context{WorkDir: dir}, map[string]interface{}{
		"command": "definitely-unknown-command --flag",
	})
	if err == nil || !strings.Contains(err.Error(), "没有确认通道") {
		t.Fatalf("未知命令应默认询问并 fail-closed，实际：%v", err)
	}
}

func TestGuardBroadCommand(t *testing.T) {
	block := []string{
		`where /r C:\ WIN7Harness*.exe`,
		`where /r "C:\" foo`,
		`dir /s C:\`,
		`dir C:\ /s`,
		`findstr /s /i foo C:\*.*`,
		`powershell -Command "Get-ChildItem C:\ -Recurse"`,
		`robocopy C:\ D:\dst /E`,
		`robocopy C:\ D:\dst /MIR`,
		`forfiles /S /P C:\ /C "cmd /c echo @file"`,
		`cipher /w:C:\`,
		`takeown /f C:\`,
		`sdelete C:\`,
	}
	for _, cmd := range block {
		if err := guardBroadCommand(cmd); err == nil {
			t.Fatalf("应拒绝全盘命令: %s", cmd)
		}
	}
	allow := []string{
		`where go`,
		`dir /b "D:\proj"`,
		`where /r D:\proj foo`,
		`dir /s /b D:\proj`,
		`Get-ChildItem . -Recurse`,
		`robocopy D:\proj\a D:\proj\b /E`,
		`forfiles /P D:\proj /S /C "cmd /c echo @file"`,
		`cipher /c D:\proj\a.txt`,
		`takeown /f D:\proj\a.txt`,
		`sdelete D:\proj\a.txt`,
	}
	for _, cmd := range allow {
		if err := guardBroadCommand(cmd); err != nil {
			t.Fatalf("不应拒绝: %s (%v)", cmd, err)
		}
	}
}
