package sandbox

import (
	"runtime"
	"time"

	"win7harness/internal/core"
)

// MemoryLimits 返回子进程与整个 Job 的内存上限。
// 这里与机器档位挂钩：32 位地址空间小，不能照搬 64 位的额度。
func MemoryLimits() (procMem, jobMem uintptr) {
	switch {
	case runtime.GOARCH == "386":
		return 512 << 20, 1200 << 20
	case core.DetectProfile().Tier == "2G":
		return 768 << 20, 1400 << 20
	case core.DetectProfile().Tier == "4G":
		return 1 << 30, 2 << 30
	default:
		// 32 位编译目标下 uintptr 存不下 4GB 常量，统一封顶 3GB。
		return 2 << 30, 3 << 30
	}
}

// CPUQuota 把墙钟超时折算成 Job 的用户态 CPU 时间上限。
// 多线程构建在短期内可能用掉数倍墙钟 CPU，这里给 4 倍余量，
// 但至少 10 分钟、最多 4 小时，避免短命令误杀或长任务无限占用。
func CPUQuota(wall time.Duration) time.Duration {
	if wall <= 0 {
		wall = 10 * time.Minute
	}
	q := wall * 4
	if q < 10*time.Minute {
		q = 10 * time.Minute
	}
	if q > 4*time.Hour {
		q = 4 * time.Hour
	}
	return q
}

// LongLivedCPUQuota 给 MCP / LSP 这类常驻子进程一个很宽的 CPU 上限：
// 正常空闲服务远达不到；失控进程 burning 4 小时 CPU 后会被 Job 终止。
func LongLivedCPUQuota() time.Duration { return 4 * time.Hour }
