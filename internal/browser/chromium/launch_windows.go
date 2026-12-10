//go:build windows

package chromium

import (
	"os/exec"
	"strconv"
)

// terminate 结束整棵进程树。
//
// Chromium 会派生渲染器与 GPU 子进程，只 Kill 父进程会留下孤儿，占用
// profile 目录并让 Close 的文件清理失败。Win7 自带 taskkill，避免引入
// Job Object 依赖（M2 再统一到进程树管理）。
func terminate(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	_ = exec.Command("taskkill", "/T", "/F", "/PID", pid).Run()
	if err := cmd.Process.Kill(); err != nil {
		// 进程可能已被 taskkill 结束，这里不视作失败。
		return nil
	}
	return nil
}
