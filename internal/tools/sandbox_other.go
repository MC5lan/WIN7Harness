//go:build !windows

package tools

import (
	"os/exec"

	"win7harness/internal/sandbox"
)

func applySandbox(cmd *exec.Cmd, mode string) (func(), error) {
	return sandbox.Apply(cmd, mode)
}
