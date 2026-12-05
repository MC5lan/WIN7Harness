package sandbox

import (
	"runtime"
	"testing"
	"time"
)

func TestMemoryLimits(t *testing.T) {
	proc, job := MemoryLimits()
	if proc == 0 || job == 0 || proc >= job {
		t.Fatalf("内存上限异常：proc=%d job=%d", proc, job)
	}
	if runtime.GOARCH == "386" && job > 3<<30 {
		t.Fatalf("386 上 Job 上限不能超过 3GB：%d", job)
	}
}

func TestCPUQuota(t *testing.T) {
	short := CPUQuota(0)
	if short < 10*time.Minute {
		t.Fatalf("默认 CPU 上限过低：%s", short)
	}
	if got := CPUQuota(2 * time.Minute); got != 10*time.Minute {
		t.Fatalf("短命令应抬到 10 分钟，实际 %s", got)
	}
	if got := CPUQuota(30 * time.Minute); got != 2*time.Hour {
		t.Fatalf("30 分钟墙钟应折算 2 小时 CPU，实际 %s", got)
	}
	if got := CPUQuota(4 * time.Hour); got != 4*time.Hour {
		t.Fatalf("CPU 上限应封顶 4 小时，实际 %s", got)
	}
	if LongLivedCPUQuota() != 4*time.Hour {
		t.Fatal("常驻服务 CPU 上限应为 4 小时")
	}
}
