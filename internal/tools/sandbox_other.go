//go:build !windows

package tools

import "os/exec"

// 非 Windows 平台没有实现受限令牌；返回 nil 表示不改变 cmd。
func applySandbox(cmd *exec.Cmd, mode string) (func(), error) {
	return nil, nil
}
