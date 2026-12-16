package agent

import (
	"strings"
	"testing"
	"time"

	"win7harness/internal/llm"
)

func TestToolStatsAggregateAndSort(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.recordTool("read_file", 100*time.Millisecond, false)
	e.recordTool("read_file", 300*time.Millisecond, true)
	e.recordTool("write_file", 50*time.Millisecond, false)
	e.recordTool("grep", 900*time.Millisecond, false)

	stats := e.ToolStats()
	if len(stats) != 3 {
		t.Fatalf("应有 3 个工具，实际 %d", len(stats))
	}
	if stats[0].Name != "grep" {
		t.Fatalf("应按总耗时降序，首位应为 grep，实际 %s", stats[0].Name)
	}
	var read ToolStat
	for _, st := range stats {
		if st.Name == "read_file" {
			read = st
		}
	}
	if read.Calls != 2 || read.Fails != 1 {
		t.Fatalf("read_file 统计不对: %+v", read)
	}
	if read.Total != 400*time.Millisecond || read.Max != 300*time.Millisecond {
		t.Fatalf("耗时累计不对: %+v", read)
	}
	if read.Avg() != 200*time.Millisecond {
		t.Fatalf("均值不对: %v", read.Avg())
	}
}

func TestBreakLineAndThroughput(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	if !strings.Contains(e.BreakLine(), "还没有") {
		t.Fatalf("空统计应给出提示: %s", e.BreakLine())
	}
	if !strings.Contains(e.Throughput(), "尚未") {
		t.Fatalf("空统计应给出提示: %s", e.Throughput())
	}

	e.recordModel(2*time.Second, 800) // 2s 出 800 token
	e.recordTool("read_file", 2*time.Second, false)

	line := e.BreakLine()
	if !strings.Contains(line, "模型 2.0s（50%）") || !strings.Contains(line, "工具 2.0s（50%）") {
		t.Fatalf("占比不对: %s", line)
	}
	tp := e.Throughput()
	if !strings.Contains(tp, "400.0 token/s") {
		t.Fatalf("速度算错: %s", tp)
	}
	if !strings.Contains(tp, "最慢一轮 2.0s") {
		t.Fatalf("最慢一轮不对: %s", tp)
	}
}

func TestToolStatsLineLimit(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	if !strings.Contains(e.ToolStatsLine(3), "还没有") {
		t.Fatal("无统计时应提示")
	}
	for _, name := range []string{"a", "b", "c"} {
		e.recordTool(name, 10*time.Millisecond, false)
	}
	got := e.ToolStatsLine(2)
	if n := strings.Count(got, "\n"); n != 1 {
		t.Fatalf("limit=2 应输出 2 行，实际换行 %d 次: %s", n, got)
	}
}

func TestTimingSnapshotAndRestoreUsageStats(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.recordModelTurn(1500*time.Millisecond, 300, modelTurnTiming{
		ttftMs:          400,
		reasoningMs:     500,
		textMs:          400,
		toolArgMs:       200,
		reasoningBlocks: 1,
		textBlocks:      1,
		toolArgBlocks:   2,
		spans: []TimingSpan{
			{Kind: "ttft", StartMs: 1000, EndMs: 1400},
			{Kind: "reasoning", StartMs: 1400, EndMs: 1900},
			{Kind: "text", StartMs: 1900, EndMs: 2300},
			{Kind: "toolarg", StartMs: 2300, EndMs: 2500},
		},
	})
	e.recordTool("read_file", 250*time.Millisecond, false)

	ts := e.TimingSnapshot()
	if ts.ModelMs != 1500 || ts.ToolMs != 250 || ts.WallMs != 1750 {
		t.Fatalf("TimingSnapshot totals mismatch: %+v", ts)
	}
	if ts.TTFTMs != 400 || ts.ReasoningMs != 500 || ts.TextMs != 400 || ts.ToolArgMs != 200 || ts.GenMs != 1100 {
		t.Fatalf("TimingSnapshot phases mismatch: %+v", ts)
	}
	if ts.ModelCalls != 1 || ts.ToolCalls != 1 || len(ts.Spans) != 5 {
		t.Fatalf("TimingSnapshot counts/spans mismatch: %+v", ts)
	}

	e2 := New(nil, "m", t.TempDir())
	e2.RestoreUsageStats(UsageRestore{
		Turns:        3,
		TokIn:        1200,
		TokOut:       300,
		Cached:       800,
		LastHit:      0.75,
		CompactCount: 1,
		Timing:       ts,
		Tools:        e.ToolStats(),
	})
	snap := e2.CostSnapshot()
	if snap.Turns != 3 || snap.TokIn != 1200 || snap.TokOut != 300 || snap.Cached != 800 || snap.LastHit != 0.75 {
		t.Fatalf("Restored CostSnapshot mismatch: %+v", snap)
	}
	if e2.CompactCount() != 1 {
		t.Fatalf("CompactCount = %d, want 1", e2.CompactCount())
	}
	ts2 := e2.TimingSnapshot()
	if ts2.WallMs != 1750 || ts2.TTFTMs != 400 || len(ts2.Spans) != 5 {
		t.Fatalf("Restored TimingSnapshot mismatch: %+v", ts2)
	}
	if len(e2.ToolStats()) != 1 || e2.ToolStats()[0].Name != "read_file" {
		t.Fatalf("Restored ToolStats mismatch: %+v", e2.ToolStats())
	}
}

func TestAnalyzeMessagesAndPreviewPromptStats(t *testing.T) {
	msgs := []llm.Message{
		{
			Role:    "user",
			Content: "check files",
			Parts:   []llm.Part{{Type: "image_url"}},
		},
		{
			Role:      "assistant",
			Reasoning: "let me read and run git",
			ToolCalls: []llm.ToolCall{
				{ID: "1", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.go"}`}},
				{ID: "2", Function: llm.FunctionCall{Name: "edit_file", Arguments: `{"path":"a.go"}`}},
				{ID: "3", Function: llm.FunctionCall{Name: "grep", Arguments: `{"query":"foo"}`}},
				{ID: "4", Function: llm.FunctionCall{Name: "run_command", Arguments: `{"command":"FOO=1 \"C:\\Program Files\\Git\\bin\\git.exe\" status"}`}},
			},
		},
		{Role: "tool", ToolCallID: "1", Name: "read_file", Content: "package main"},
		{Role: "assistant", Content: "all done"},
	}

	an := AnalyzeMessages(msgs)
	if an.UserInputs != 1 || an.Answers != 1 || an.Steps != 2 {
		t.Fatalf("counts mismatch: %+v", an)
	}
	if an.FileReads != 1 || an.FileWrites != 1 || an.FileSearches != 1 || an.Images != 1 {
		t.Fatalf("IO counts mismatch: %+v", an)
	}
	if an.TotalToolCalls != 4 || an.CommandRuns != 1 || an.CommandCounts["git"] != 1 {
		t.Fatalf("tool/command counts mismatch: %+v", an)
	}
	if an.UserTokens <= 0 || an.ToolCallTokens <= 0 || an.ReasoningTokens <= 0 || an.AnswerTokens <= 0 {
		t.Fatalf("token estimates should all be > 0: %+v", an)
	}
	if an.LastUser != "check files" {
		t.Fatalf("LastUser = %q", an.LastUser)
	}

	e := New(nil, "m", t.TempDir())
	sections := e.PreviewPromptStats()
	if len(sections) == 0 {
		t.Fatal("PreviewPromptStats should return sections even before first turn")
	}
	if _, breaks := e.PromptPrefixInfo(); breaks != 0 {
		t.Fatalf("PreviewPromptStats must not mutate prefixBreaks, got %d", breaks)
	}
}

func TestAnalyzeMessagesImageOnlyPreview(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "user", Parts: []llm.Part{
			llm.TextPart(imageCaptionText),
			llm.ImagePart("data:image/png;base64,AAAA"),
		}},
	}
	an := AnalyzeMessages(msgs)
	if an.LastUser != "[图片]" {
		t.Fatalf("LastUser = %q, want [图片]", an.LastUser)
	}
	if an.Images != 1 || an.UserInputs != 2 {
		t.Fatalf("counts mismatch: %+v", an)
	}
}
