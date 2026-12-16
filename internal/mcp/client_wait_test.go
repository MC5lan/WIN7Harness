//go:build windows

package mcp

import (
	"os/exec"
	"testing"
	"time"
)

// TestWaitProcessIsSingleWait 防止 Close/reap 各自再起一个 Wait。
// 重复 Wait 会竞争 exec.Cmd 内部状态，在 Win7 amd64 上表现为退出时堆损坏。
func TestWaitProcessIsSingleWait(t *testing.T) {
	c := &Client{cmd: exec.Command("cmd.exe", "/c", "exit 0")}
	if err := c.cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	first := c.waitProcess()
	second := c.waitProcess()
	if first != second {
		t.Fatal("waitProcess 应复用同一个完成信号")
	}
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("等待子进程超时")
	}
	if err := c.reap(time.Second); err != nil {
		t.Fatalf("reap: %v", err)
	}
	if err := c.reap(time.Second); err != nil {
		t.Fatalf("second reap: %v", err)
	}
}
