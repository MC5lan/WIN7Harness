//go:build windows

package page_test

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sort"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

const (
	perfWarmup  = 5
	perfSamples = 210
)

// percentileNearestRank 使用 nearest-rank 法：取升序第 ceil(p/100*n) 个样本。
func percentileNearestRank(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func perfStats(samples []time.Duration) (p50, p95, p99, min, max time.Duration) {
	p50 = percentileNearestRank(samples, 50)
	p95 = percentileNearestRank(samples, 95)
	p99 = percentileNearestRank(samples, 99)
	min, max = samples[0], samples[0]
	for _, d := range samples[1:] {
		if d < min {
			min = d
		}
		if d > max {
			max = d
		}
	}
	return
}

func perfMS(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// TestPerf 采集 SPEC-028 AC-3 的 click/fill 性能基线。
//
// 走 Manager.CoreEngine 的新传输层（SPEC-034 browser 级 CDP + sessionId 路由），
// 统计含 actionability 等待、不含显式 wait；导航完成后前 5 次预热丢弃。
func TestPerf(t *testing.T) {
	requireChromium109(t)
	srv := fixtureSite(t)
	env := newFixtureEnv(t, srv.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c, err := env.eng.NewContext(ctx, pwcore.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer func() { _ = c.Close(context.Background()) }()

	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: env.base + "/form.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage(form.html): %v", err)
	}
	p, ok := cp.(*page.Page)
	if !ok {
		t.Fatalf("页面实现类型异常：%T", cp)
	}

	clickSamples := make([]time.Duration, 0, perfSamples)
	fillSamples := make([]time.Duration, 0, perfSamples)
	lastFill := ""
	total := perfWarmup + perfSamples
	for i := 0; i < total; i++ {
		start := time.Now()
		clickErr := p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second, SkipFailureArtifacts: true})
		clickDur := time.Since(start)
		if clickErr != nil {
			t.Fatalf("第 %d 次 click 失败：%v", i+1, clickErr)
		}

		value := fmt.Sprintf("perf-%d", i)
		start = time.Now()
		fillErr := p.Locator("#name").Fill(ctx, value, pwcore.ActionOptions{Timeout: 5 * time.Second, SkipFailureArtifacts: true})
		fillDur := time.Since(start)
		if fillErr != nil {
			t.Fatalf("第 %d 次 fill 失败：%v", i+1, fillErr)
		}
		if i >= perfWarmup {
			clickSamples = append(clickSamples, clickDur)
			fillSamples = append(fillSamples, fillDur)
		}
		lastFill = value
	}

	var gotClicks int
	if err := p.EvalJS(ctx, "window.__events.filter(function(e){return e.type==='click' && e.target==='login-btn'}).length", &gotClicks); err != nil {
		t.Fatalf("EvalJS clicks: %v", err)
	}
	if gotClicks != total {
		t.Fatalf("实际 click 事件=%d，期望 %d", gotClicks, total)
	}
	var gotFill string
	if err := p.EvalJS(ctx, "document.getElementById('name').value", &gotFill); err != nil {
		t.Fatalf("EvalJS fill: %v", err)
	}
	if gotFill != lastFill {
		t.Fatalf("最终 fill 值=%q，期望 %q", gotFill, lastFill)
	}
	if len(clickSamples) < 200 || len(fillSamples) < 200 {
		t.Fatalf("样本不足：click=%d fill=%d（要求 ≥200）", len(clickSamples), len(fillSamples))
	}

	cp50, cp95, cp99, cmin, cmax := perfStats(clickSamples)
	fp50, fp95, fp99, fmin, fmax := perfStats(fillSamples)

	t.Logf("SPEC-028 性能基线：新传输层(SPEC-034 browser 级 sessionId)，含 actionability，丢弃前 %d 次预热", perfWarmup)
	t.Logf("环境：%s/%s NumCPU=%d GOMAXPROCS=%d %s Chromium 109 (revision 1070054)", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0), runtime.Version())
	t.Logf("click n=%d P50=%.2fms P95=%.2fms P99=%.2fms min=%.2fms max=%.2fms", len(clickSamples), perfMS(cp50), perfMS(cp95), perfMS(cp99), perfMS(cmin), perfMS(cmax))
	t.Logf("fill  n=%d P50=%.2fms P95=%.2fms P99=%.2fms min=%.2fms max=%.2fms", len(fillSamples), perfMS(fp50), perfMS(fp95), perfMS(fp99), perfMS(fmin), perfMS(fmax))

	if cp95 >= 150*time.Millisecond {
		t.Errorf("click P95=%.2fms，未满足 <150ms", perfMS(cp95))
	}
	if fp95 >= 150*time.Millisecond {
		t.Errorf("fill P95=%.2fms，未满足 <150ms", perfMS(fp95))
	}
}
