//go:build windows

package win32

import (
	"syscall"
	"time"
	"unsafe"
)

// Job Object 辅助：把子进程挂到 KILL_ON_JOB_CLOSE 的 Job 里，
// 父进程（含崩溃）退出时 Windows 自动杀掉整棵进程树。
//
// 注意 Win7 语义：嵌套 Job 不支持——如果本进程已经在别的 Job 里
// （被启动器/IDE 托管时很常见），AssignProcessToJobObject 会失败。
// 失败时返回 false 并关闭句柄，调用方必须走 taskkill /T 兜底，
// 不能把“以为绑上了、其实空 Job”当成有效防护。

var (
	pCreateJobObjectW      = dKernel32.NewProc("CreateJobObjectW")
	pSetInformationJobObj  = dKernel32.NewProc("SetInformationJobObject")
	pAssignProcessToJobObj = dKernel32.NewProc("AssignProcessToJobObject")
	pTerminateJobObject    = dKernel32.NewProc("TerminateJobObject")
)

const (
	jobObjectLimitKillOnClose  = 0x2000
	jobObjectLimitJobTime      = 0x00000004
	jobObjectLimitProcessMem   = 0x00000100
	jobObjectLimitJobMem       = 0x00000200
	jobObjectLimitActiveProc   = 0x00000008
	jobObjectLimitPriority     = 0x00000020
	belowNormalPriorityClass   = 0x00004000
	jobObjectExtendedLimitInfo = 9
)

type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

// JobLimits 是可选的 Job 资源上限。零值只启用 KILL_ON_JOB_CLOSE。
type JobLimits struct {
	ProcessMemory   uintptr
	JobMemory       uintptr
	CPUTime         time.Duration
	ActiveProcesses uint32
	PriorityClass   uint32
}

// AssignJob 把 pid 挂到新建的 Job，并设置 KILL_ON_JOB_CLOSE 与传入的资源上限。
//
// 完整限额被系统拒绝时（Win7 某些环境禁用 Job 限额）退回 KillOnClose，
// 保证“父进程退出带走整棵进程树”这条最低保障仍在。返回句柄由调用方 CloseHandle。
func AssignJob(pid int, l JobLimits) (uintptr, bool) {
	job, _, _ := pcall(pCreateJobObjectW, 0, 0)
	if job == 0 {
		return 0, false
	}
	info := jobExtendedLimit{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnClose
	if l.ProcessMemory > 0 {
		info.BasicLimitInformation.LimitFlags |= jobObjectLimitProcessMem
		info.ProcessMemoryLimit = l.ProcessMemory
	}
	if l.JobMemory > 0 {
		info.BasicLimitInformation.LimitFlags |= jobObjectLimitJobMem
		info.JobMemoryLimit = l.JobMemory
	}
	if l.CPUTime > 0 {
		// 单位：100ns。PerJobUserTimeLimit 统计整个 Job 的用户态 CPU 时间。
		info.BasicLimitInformation.LimitFlags |= jobObjectLimitJobTime
		info.BasicLimitInformation.PerJobUserTimeLimit = int64(l.CPUTime / (100 * time.Nanosecond))
	}
	if l.ActiveProcesses > 0 {
		info.BasicLimitInformation.LimitFlags |= jobObjectLimitActiveProc
		info.BasicLimitInformation.ActiveProcessLimit = l.ActiveProcesses
	}
	if l.PriorityClass > 0 {
		info.BasicLimitInformation.LimitFlags |= jobObjectLimitPriority
		info.BasicLimitInformation.PriorityClass = l.PriorityClass
	}
	setOK := pcallSetJob(job, &info)
	if !setOK && info.BasicLimitInformation.LimitFlags != jobObjectLimitKillOnClose {
		fallback := jobExtendedLimit{}
		fallback.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnClose
		setOK = pcallSetJob(job, &fallback)
	}
	if !setOK {
		CloseHandle(job)
		return 0, false
	}
	if !AssignPIDToJob(job, pid) {
		CloseHandle(job)
		return 0, false
	}
	return job, true
}

// AssignPIDToJob opens a real process handle for the native API. The caller
// owns the existing Job; this function owns only the temporary process handle.
func AssignPIDToJob(job uintptr, pid int) bool {
	if job == 0 || pid <= 0 {
		return false
	}
	const processSetQuota = 0x0100
	h, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	ok, _, _ := pcall(pAssignProcessToJobObj, job, uintptr(h))
	return ok != 0
}

func pcallSetJob(job uintptr, info *jobExtendedLimit) bool {
	r, _, _ := pcall(pSetInformationJobObj, job,
		uintptr(jobObjectExtendedLimitInfo),
		uintptr(unsafe.Pointer(info)),
		unsafe.Sizeof(*info))
	return r != 0
}

// AssignKillOnCloseJob 是 AssignJob 的零限额兼容入口。
func AssignKillOnCloseJob(pid int) (uintptr, bool) {
	return AssignJob(pid, JobLimits{})
}

// TerminateJob 按 job 句柄终止整个 Job 里的进程树。
func TerminateJob(job uintptr, exitCode uint32) bool {
	r, _, _ := pcall(pTerminateJobObject, job, uintptr(exitCode))
	return r != 0
}
