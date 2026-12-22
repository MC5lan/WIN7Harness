//go:build windows

package mcp

import (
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

func waitPIDs(t *testing.T, path string, timeout time.Duration) []int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			fields := strings.Fields(string(raw))
			if len(fields) >= 2 {
				a, e1 := strconv.Atoi(fields[0])
				b, e2 := strconv.Atoi(fields[1])
				if e1 == nil && e2 == nil && a > 0 && b > 0 {
					return []int{a, b}
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("等待 %s 超时", filepath.Base(path))
	return nil
}

func processAlive(pid int) bool {
	h, err := syscall.OpenProcess(testSynchronize, false, uint32(pid))
	if err != nil {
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

// MCP 的 npx/uvx 经常派生孙进程；Close 超时后 killTree 必须收整棵树。
func TestClientKillTreeKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	writeTreeScript(t, dir)

	cmd := exec.Command("cmd", "/c", `powershell -NoProfile -ExecutionPolicy Bypass -File spawn.ps1`)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// CI 高负载下 PowerShell 启动可能超过 15 秒；超时失败时必须先收掉整棵
	// 进程树再让 t.TempDir 清理，否则 ping/powershell 会锁住临时目录。
	t.Cleanup(func() {
		if cmd.Process != nil && cmd.ProcessState == nil {
			_ = killProcessTreePS(cmd.Process.Pid)
			_ = cmd.Wait()
		}
	})
	pids := waitPIDs(t, filepath.Join(dir, "pids.txt"), 45*time.Second)
	defer killTestPIDs(pids)

	c := &Client{cmd: cmd}
	c.killTree()
	_ = cmd.Wait()

	for _, pid := range pids {
		waitDead(t, pid, 2*time.Second)
	}
}
