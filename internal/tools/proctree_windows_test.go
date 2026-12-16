//go:build windows

package tools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	testSynchronize = 0x00100000
	testWaitTimeout = 0x00000102
)

// writeTreeScript 写一个 PowerShell 脚本：启动一个常驻 ping 孙进程，
// 把 PowerShell 自身 PID 与 ping PID 写入 pids.txt，然后睡 60 秒。
func writeTreeScript(t *testing.T, dir string) {
	t.Helper()
	script := `$p = Start-Process -FilePath ping.exe -ArgumentList '-t','127.0.0.1' -PassThru
"$PID $($p.Id)" | Set-Content -Encoding ASCII pids.txt
Start-Sleep -Seconds 60
`
	if err := os.WriteFile(filepath.Join(dir, "spawn.ps1"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
}

func treeCommand() string {
	return `powershell -NoProfile -ExecutionPolicy Bypass -File spawn.ps1`
}

// readPIDs 读取脚本写出的两个 PID；文件未就绪或内容不完整时返回 false。
func readPIDs(path string) ([]int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return nil, false
	}
	a, e1 := strconv.Atoi(fields[0])
	b, e2 := strconv.Atoi(fields[1])
	if e1 != nil || e2 != nil || a <= 0 || b <= 0 {
		return nil, false
	}
	return []int{a, b}, true
}

// waitPIDs 等脚本写出两个 PID。PowerShell 启动慢，慢速 runner 上可能超过 30 秒。
func waitPIDs(t *testing.T, path string, timeout time.Duration) []int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pids, ok := readPIDs(path); ok {
			return pids
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("等待 %s 超时（PowerShell 未启动或脚本失败）", filepath.Base(path))
	return nil
}

// waitPIDsOrDone 和 waitPIDs 一样等 PID 文件，但命令提前结束时立即失败：
// onDone 只在 done 已关闭后调用，可以安全读取命令的返回值。
func waitPIDsOrDone(t *testing.T, path string, timeout time.Duration, done <-chan struct{}, onDone func() string) []int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pids, ok := readPIDs(path); ok {
			return pids
		}
		select {
		case <-done:
			if pids, ok := readPIDs(path); ok {
				return pids
			}
			t.Fatalf("命令在写出 %s 之前结束：%s", filepath.Base(path), onDone())
		default:
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("等待 %s 超时（PowerShell 未启动或脚本失败）", filepath.Base(path))
	return nil
}

func processAlive(pid int) bool {
	h, err := syscall.OpenProcess(testSynchronize, false, uint32(pid))
	if err != nil {
		// 进程不存在时 OpenProcess 会失败；对测试里的自有子进程，视为已死。
		return false
	}
	defer syscall.CloseHandle(h)
	ev, err := syscall.WaitForSingleObject(h, 0)
	if err != nil {
		return false
	}
	return ev == testWaitTimeout
}

func waitDead(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("pid %d 在 %s 内仍存活（孤儿进程）", pid, timeout)
}

func killTestPIDs(pids []int) {
	for _, pid := range pids {
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
	}
}

// 用户停止 run_command 后，不只 cmd.exe 要退出，PowerShell 和它拉起的 ping
// 也必须一起死；只测“函数及时返回”会漏掉真正的孤儿进程。
func TestRunCommandCancelKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	writeTreeScript(t, dir)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tctx := &Context{WorkDir: dir, Ctx: runCtx, PreApproved: true}

	done := make(chan struct{})
	var runRes Result
	var runErr error
	go func() {
		defer close(done)
		runRes, runErr = runCommand(tctx, map[string]interface{}{
			"command": treeCommand(),
			"timeout": 120,
		})
	}()

	pids := waitPIDsOrDone(t, filepath.Join(dir, "pids.txt"), 60*time.Second, done, func() string {
		return fmt.Sprintf("err=%v output=%q", runErr, runRes.Output)
	})
	defer killTestPIDs(pids)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("取消后 run_command 5 秒内未返回")
	}
	for _, pid := range pids {
		waitDead(t, pid, 2*time.Second)
	}
}

// task_kill 同样必须收掉整棵树，而不是只杀 cmd.exe 让 ping 留在后台。
func TestBackgroundTaskKillKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	writeTreeScript(t, dir)

	task, err := StartBackground(treeCommand(), dir, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pids := waitPIDs(t, filepath.Join(dir, "pids.txt"), 60*time.Second)
	defer killTestPIDs(pids)

	res, err := runTaskKill(&Context{WorkDir: dir, PreApproved: true}, map[string]interface{}{"id": task.ID})
	if err != nil {
		t.Fatalf("task_kill 失败: %v", err)
	}
	if !strings.Contains(res.Output, "已终止任务") {
		t.Fatalf("task_kill 未确认终止: %s", res.Output)
	}
	for _, pid := range pids {
		waitDead(t, pid, 2*time.Second)
	}
}

// run_tests 和 run_command 共用 runShell，但入口不同；单独验证它也会
// 把 ctx 取消传给进程树，避免以后重构时只保住 run_command。
func TestRunTestsCancelKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	writeTreeScript(t, dir)
	// 用 cargo 框架 + 当前目录的假 cargo.bat，避免依赖真实工具链。
	bat := "@echo off\r\npowershell -NoProfile -ExecutionPolicy Bypass -File \"%~dp0spawn.ps1\"\r\n"
	if err := os.WriteFile(filepath.Join(dir, "cargo.bat"), []byte(bat), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tctx := &Context{WorkDir: dir, Ctx: runCtx, PreApproved: true}

	done := make(chan struct{})
	var runRes Result
	var runErr error
	go func() {
		defer close(done)
		runRes, runErr = runTests(tctx, map[string]interface{}{
			"cwd":       dir,
			"framework": "cargo",
			"timeout":   120,
		})
	}()

	pids := waitPIDsOrDone(t, filepath.Join(dir, "pids.txt"), 60*time.Second, done, func() string {
		return fmt.Sprintf("err=%v output=%q", runErr, runRes.Output)
	})
	defer killTestPIDs(pids)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("取消后 run_tests 5 秒内未返回")
	}
	for _, pid := range pids {
		waitDead(t, pid, 2*time.Second)
	}
}
