//go:build !windows

package sandbox

import "os/exec"

// Normalize 在非 Windows 平台只返回空：没有受限令牌实现。
func Normalize(mode string) string { return "" }

// Apply 在非 Windows 平台不改变 cmd。
func Apply(cmd *exec.Cmd, mode string) (func(), error) { return nil, nil }
