//go:build !windows

package chromium

import "os/exec"

// terminate 在非 Windows 平台直接结束进程；子树清理由 M2 的进程管理统一处理。
func terminate(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err != nil {
		return nil
	}
	return nil
}
