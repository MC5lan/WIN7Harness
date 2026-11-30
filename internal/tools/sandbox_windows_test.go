//go:build windows

package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxRestrictedRunsCommand(t *testing.T) {
	out, code, err := runShellSandboxed("whoami", "", 10*time.Second, nil, "restricted")
	if err != nil {
		t.Fatalf("restricted 子进程启动失败: %v", err)
	}
	if code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("restricted 子进程异常: code=%d out=%q", code, out)
	}
}

func TestSandboxLowIntegrityToken(t *testing.T) {
	out, code, err := runShellSandboxed("whoami /groups", "", 15*time.Second, nil, "low")
	if err != nil {
		t.Fatalf("low 子进程启动失败: %v", err)
	}
	if code != 0 {
		t.Fatalf("low 子进程退出码 %d: %s", code, out)
	}
	// whoami 的本地化文本会变，但完整性级别 SID 是稳定的。
	if !strings.Contains(strings.ToUpper(out), "S-1-16-4096") {
		t.Fatalf("子进程没有 Low Integrity 标签:\n%s", out)
	}
}

func TestSandboxRestrictedCanWriteWorkspace(t *testing.T) {
	dir := t.TempDir()
	out, code, err := runShellSandboxed("echo ok > allowed.txt", dir, 10*time.Second, nil, "restricted")
	if err != nil || code != 0 {
		t.Fatalf("restricted 应能写工作区: code=%d err=%v out=%s", code, err, out)
	}
	if got, rerr := os.ReadFile(filepath.Join(dir, "allowed.txt")); rerr != nil || !strings.Contains(string(got), "ok") {
		t.Fatalf("工作区文件异常: %v %q", rerr, got)
	}
}

func TestSandboxLowIntegrityCannotWriteWorkspace(t *testing.T) {
	dir := t.TempDir()
	out, code, err := runShellSandboxed("echo sandbox > blocked.txt", dir, 10*time.Second, nil, "low")
	if err != nil {
		t.Fatalf("low 子进程启动失败: %v", err)
	}
	if code == 0 {
		t.Fatalf("Low IL 不应能写普通中完整性工作区: %s", out)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "blocked.txt")); statErr == nil {
		t.Fatal("Low IL 竟然在工作区留下了文件")
	}
}

func TestBackgroundSandboxRestricted(t *testing.T) {
	dir := t.TempDir()
	task, err := StartBackgroundSandboxed("echo bg-ok", dir, time.Minute, "restricted")
	if err != nil {
		t.Fatalf("后台沙箱启动失败: %v", err)
	}
	for i := 0; i < 100 && !task.isDone(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !task.isDone() {
		_, _ = runTaskKill(&Context{WorkDir: dir, PreApproved: true}, map[string]interface{}{"id": task.ID})
		t.Fatal("后台任务未在 2 秒内结束")
	}
	out, _ := task.readFrom(0)
	if !strings.Contains(out, "bg-ok") {
		t.Fatalf("后台输出异常: %q", out)
	}
}

func TestSandboxOffAndInvalidModeStayNormal(t *testing.T) {
	for _, mode := range []string{"", "off", "bogus"} {
		out, code, err := runShellSandboxed("whoami", "", 10*time.Second, nil, mode)
		if err != nil || code != 0 || strings.TrimSpace(out) == "" {
			t.Fatalf("mode=%q 不应改变普通行为: code=%d err=%v out=%q", mode, code, err, out)
		}
	}
}
