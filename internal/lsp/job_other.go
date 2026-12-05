//go:build !windows

package lsp

// 非 Windows 开发/测试环境没有 Job Object，保持零值即可。
type lspJob struct{}

func assignLSPJob(pid int) lspJob { return lspJob{} }
func (j lspJob) terminate()       {}
func (j lspJob) close()           {}
