//go:build windows

package lsp

import (
	"win7harness/internal/sandbox"
	"win7harness/internal/win32"
)

// lspJob 是语言服务器的 Job Object 句柄。
// 常驻服务给内存上限和很宽的 CPU 上限；不设进程数限制，
// 避免 gopls 拉起的 go list 等合法子进程被误杀。
type lspJob struct {
	h  uintptr
	ok bool
}

func assignLSPJob(pid int) lspJob {
	procMem, jobMem := sandbox.MemoryLimits()
	h, ok := win32.AssignJob(pid, win32.JobLimits{
		ProcessMemory: procMem,
		JobMemory:     jobMem,
		CPUTime:       sandbox.LongLivedCPUQuota(),
	})
	return lspJob{h: h, ok: ok}
}

func (j lspJob) terminate() {
	if j.ok && j.h != 0 {
		win32.TerminateJob(j.h, 1)
	}
}

func (j lspJob) close() {
	if j.h != 0 {
		win32.CloseHandle(j.h)
	}
}
