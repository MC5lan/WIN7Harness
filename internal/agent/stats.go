package agent

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"win7harness/internal/core"
)

// 耗时与 token 归因。
//
// 目的很实际：用户问"为什么这一轮这么慢 / 这么贵"，得能立刻答上来——
// 是模型慢还是工具慢、慢在哪个工具、每轮多少 token。
// 统计只存在内存里，随引擎生命周期走，不落盘（统计本身不该变成负担）。

// ToolStat 单个工具的累计统计。
type ToolStat struct {
	Name  string
	Calls int
	Fails int
	Total time.Duration
	Max   time.Duration
}

// Avg 平均耗时。
func (s ToolStat) Avg() time.Duration {
	if s.Calls == 0 {
		return 0
	}
	return s.Total / time.Duration(s.Calls)
}

// recordTool 记一次工具调用的耗时与成败。
func (e *Engine) recordTool(name string, d time.Duration, failed bool) {
	if name == "" {
		return
	}
	e.toolMu.Lock()
	defer e.toolMu.Unlock()
	if e.toolStats == nil {
		e.toolStats = make(map[string]*ToolStat)
	}
	st, ok := e.toolStats[name]
	if !ok {
		st = &ToolStat{Name: name}
		e.toolStats[name] = st
	}
	st.Calls++
	if failed {
		st.Fails++
	}
	st.Total += d
	if d > st.Max {
		st.Max = d
	}
	ms := d.Milliseconds()
	e.toolTotalMs += ms
	e.toolCalls++
	if ms > 0 {
		end := time.Now().UnixMilli()
		e.appendSpansLocked(TimingSpan{
			Kind:    "tools",
			StartMs: end - ms,
			EndMs:   end,
		})
	}
}

type modelTurnTiming struct {
	ttftMs          int64
	reasoningMs     int64
	textMs          int64
	toolArgMs       int64
	reasoningBlocks int
	textBlocks      int
	toolArgBlocks   int
	outTokens       int // 按实际流出的思考+正文估算的 token，不依赖服务端 usage 字段
	spans           []TimingSpan
}

func (e *Engine) appendSpansLocked(spans ...TimingSpan) {
	for _, sp := range spans {
		if sp.EndMs <= sp.StartMs || sp.Kind == "" {
			continue
		}
		e.spans = append(e.spans, sp)
	}
	if len(e.spans) > maxTimingSpans {
		e.spans = append([]TimingSpan(nil), e.spans[len(e.spans)-maxTimingSpans:]...)
	}
}

// recordModel 记一轮模型调用的耗时，用于算"模型慢还是工具慢"与每秒 token。
func (e *Engine) recordModel(d time.Duration, u int) {
	e.recordModelTurn(d, u, modelTurnTiming{})
}

func (e *Engine) recordModelTurn(d time.Duration, u int, detail modelTurnTiming) {
	ms := d.Milliseconds()
	e.toolMu.Lock()
	defer e.toolMu.Unlock()
	e.modelTotalMs += ms
	e.modelTokens += u
	e.modelOutMs += detail.reasoningMs + detail.textMs
	e.modelOutTokens += detail.outTokens
	e.modelCalls++
	if ms > e.slowestModelMs {
		e.slowestModelMs = ms
	}
	// 防止浮点/时钟抖动导致分项之和超过总耗时
	ttft := detail.ttftMs
	if ttft < 0 {
		ttft = 0
	}
	if ttft > ms {
		ttft = ms
	}
	rem := ms - ttft
	reason := detail.reasoningMs
	if reason < 0 {
		reason = 0
	}
	if reason > rem {
		reason = rem
	}
	rem -= reason
	txt := detail.textMs
	if txt < 0 {
		txt = 0
	}
	if txt > rem {
		txt = rem
	}
	rem -= txt
	targ := detail.toolArgMs
	if targ < 0 {
		targ = 0
	}
	if targ > rem {
		targ = rem
	}
	e.ttftMs += ttft
	e.reasoningMs += reason
	e.textMs += txt
	e.toolArgMs += targ
	e.genMs += reason + txt + targ
	e.reasoningBlocks += detail.reasoningBlocks
	e.textBlocks += detail.textBlocks
	e.toolArgBlocks += detail.toolArgBlocks
	e.appendSpansLocked(detail.spans...)
}

// ToolStats 返回按总耗时降序排列的工具统计。
func (e *Engine) ToolStats() []ToolStat {
	e.toolMu.Lock()
	out := make([]ToolStat, 0, len(e.toolStats))
	for _, st := range e.toolStats {
		out = append(out, *st)
	}
	e.toolMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total == out[j].Total {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Total > out[j].Total
	})
	return out
}

// BreakLine 生成耗时归因的一行摘要：模型 vs 工具各占多久。
func (e *Engine) BreakLine() string {
	e.toolMu.Lock()
	modelMs, toolMs := e.modelTotalMs, e.toolTotalMs
	e.toolMu.Unlock()
	total := modelMs + toolMs
	if total == 0 {
		return "还没有可统计的调用"
	}
	pct := func(v int64) float64 { return float64(v) * 100 / float64(total) }
	return fmt.Sprintf("模型 %.1fs（%.0f%%） / 工具 %.1fs（%.0f%%）",
		float64(modelMs)/1000, pct(modelMs), float64(toolMs)/1000, pct(toolMs))
}

// Throughput 生成速度摘要：每秒输出多少 token、最慢一轮多久。
func (e *Engine) Throughput() string {
	e.toolMu.Lock()
	modelMs, toks, slowest := e.modelTotalMs, e.modelTokens, e.slowestModelMs
	e.toolMu.Unlock()
	if modelMs <= 0 {
		return "尚未完成模型调用"
	}
	speed := float64(toks) * 1000 / float64(modelMs)
	s := fmt.Sprintf("平均 %.1f token/s（最慢一轮 %.1fs）", speed, float64(slowest)/1000)
	return s
}

// ToolStatsLine 生成 Top N 工具耗时列表，供 /stats 与 /status 使用。
func (e *Engine) ToolStatsLine(limit int) string {
	stats := e.ToolStats()
	if len(stats) == 0 {
		return "本轮还没有工具调用"
	}
	if limit > 0 && len(stats) > limit {
		stats = stats[:limit]
	}
	var b strings.Builder
	for i, st := range stats {
		if i > 0 {
			b.WriteString("\n")
		}
		fail := ""
		if st.Fails > 0 {
			fail = fmt.Sprintf("，失败 %d", st.Fails)
		}
		b.WriteString(fmt.Sprintf("  %-14s %3d 次  共 %5.1fs  均 %4.0fms  峰 %4.0fms%s",
			st.Name, st.Calls, st.Total.Seconds(),
			float64(st.Avg().Milliseconds()), float64(st.Max.Milliseconds()), fail))
	}
	return b.String()
}

// ModelToolMs 返回模型与工具各自的累计耗时（毫秒），供界面画占比条。
func (e *Engine) ModelToolMs() (modelMs, toolMs int64) {
	e.toolMu.Lock()
	defer e.toolMu.Unlock()
	return e.modelTotalMs, e.toolTotalMs
}

// StatItems 返回 Top N 工具耗时的结构化统计，供表格渲染使用。
// 与 ToolStatsLine 相比，这里不做空格对齐——比例字体下空格对齐必然错位，
// 对齐交给界面按列处理。
func (e *Engine) StatItems(limit int) []ToolStat {
	stats := e.ToolStats()
	if limit > 0 && len(stats) > limit {
		stats = stats[:limit]
	}
	return stats
}

// TimingSnapshot 返回细粒度的耗时快照与时间线片段。
func (e *Engine) TimingSnapshot() TimingSnapshot {
	e.toolMu.Lock()
	defer e.toolMu.Unlock()
	spans := make([]TimingSpan, len(e.spans))
	copy(spans, e.spans)
	return TimingSnapshot{
		WallMs:          e.modelTotalMs + e.toolTotalMs,
		ModelMs:         e.modelTotalMs,
		TTFTMs:          e.ttftMs,
		GenMs:           e.genMs,
		ReasoningMs:     e.reasoningMs,
		TextMs:          e.textMs,
		ToolArgMs:       e.toolArgMs,
		ToolMs:          e.toolTotalMs,
		ModelCalls:      e.modelCalls,
		ReasoningBlocks: e.reasoningBlocks,
		TextBlocks:      e.textBlocks,
		ToolArgBlocks:   e.toolArgBlocks,
		ToolCalls:       e.toolCalls,
		ModelTokens:     e.modelTokens,
		ModelOutTokens:  e.modelOutTokens,
		ModelOutMs:      e.modelOutMs,
		SlowestModelMs:  e.slowestModelMs,
		Spans:           spans,
	}
}

// PriceInfo 返回当前生效的计价配置与是否为用户精确配置。
func (e *Engine) PriceInfo() (core.Price, bool) {
	return e.price()
}

// LoadedSkills 返回本会话通过 skill_use 加载过的技能名（已排序）。
func (e *Engine) LoadedSkills() []string {
	e.skillMu.Lock()
	out := make([]string, 0, len(e.loadedSkills))
	for name := range e.loadedSkills {
		out = append(out, name)
	}
	e.skillMu.Unlock()
	sort.Strings(out)
	return out
}

// UsageRestore 用于切换或恢复会话时回填引擎统计。
type UsageRestore struct {
	Turns        int
	TokIn        int
	TokOut       int
	Cached       int
	CacheW       int
	LastHit      float64
	FastTurns    int
	FastTokIn    int
	FastTokOut   int
	SubTurns     int
	SubTokIn     int
	SubTokOut    int
	CompactCount int
	Timing       TimingSnapshot
	Tools        []ToolStat
}

// RestoreUsageStats 将持久化的用量与耗时统计回填到当前引擎。
func (e *Engine) RestoreUsageStats(r UsageRestore) {
	e.usageMu.Lock()
	e.turns = r.Turns
	e.tokIn = r.TokIn
	e.tokOut = r.TokOut
	e.tokCached = r.Cached
	e.tokCacheW = r.CacheW
	e.fastTurns = r.FastTurns
	e.fastTokIn = r.FastTokIn
	e.fastTokOut = r.FastTokOut
	e.subTurns = r.SubTurns
	e.subTokIn = r.SubTokIn
	e.subTokOut = r.SubTokOut
	e.usageMu.Unlock()

	e.turnState.setLastHit(r.LastHit)
	e.turnState.verifyMu.Lock()
	e.turnState.compactCount = r.CompactCount
	e.turnState.verifyMu.Unlock()

	e.toolMu.Lock()
	e.modelTotalMs = r.Timing.ModelMs
	e.toolTotalMs = r.Timing.ToolMs
	e.ttftMs = r.Timing.TTFTMs
	e.genMs = r.Timing.GenMs
	e.reasoningMs = r.Timing.ReasoningMs
	e.textMs = r.Timing.TextMs
	e.toolArgMs = r.Timing.ToolArgMs
	e.modelCalls = r.Timing.ModelCalls
	e.reasoningBlocks = r.Timing.ReasoningBlocks
	e.textBlocks = r.Timing.TextBlocks
	e.toolArgBlocks = r.Timing.ToolArgBlocks
	e.toolCalls = r.Timing.ToolCalls
	e.modelTokens = r.Timing.ModelTokens
	e.modelOutTokens = r.Timing.ModelOutTokens
	e.modelOutMs = r.Timing.ModelOutMs
	e.slowestModelMs = r.Timing.SlowestModelMs
	if len(r.Timing.Spans) > 0 {
		start := 0
		if len(r.Timing.Spans) > maxTimingSpans {
			start = len(r.Timing.Spans) - maxTimingSpans
		}
		e.spans = append([]TimingSpan(nil), r.Timing.Spans[start:]...)
	} else {
		e.spans = nil
	}
	if len(r.Tools) > 0 {
		e.toolStats = make(map[string]*ToolStat, len(r.Tools))
		for _, st := range r.Tools {
			if st.Name == "" {
				continue
			}
			cp := st
			e.toolStats[st.Name] = &cp
		}
	} else {
		e.toolStats = nil
	}
	e.toolMu.Unlock()
}
