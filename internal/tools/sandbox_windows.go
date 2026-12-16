//go:build windows

package tools

import (
	"os/exec"

	"win7harness/internal/sandbox"
)

// applySandbox 是 tools 包内部的历史入口；实现已抽到 internal/sandbox，
// 让 LSP / MCP 子进程也能用同一套受限令牌。
func applySandbox(cmd *exec.Cmd, mode string) (func(), error) {
	return sandbox.Apply(cmd, mode)
}
