package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/llm"
)

func toolCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func TestTurnLogAppendLoadFinish(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-1")
	user := llm.Message{Role: "user", Content: "修一下构建"}
	if err := l.Start(user); err != nil {
		t.Fatal(err)
	}
	assistant := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{toolCall("c1", "write_file", `{"path":"a.txt"}`)}}
	if err := l.Assistant(assistant); err != nil {
		t.Fatal(err)
	}
	if err := l.ToolCall("c1", "write_file", `{"path":"a.txt"}`); err != nil {
		t.Fatal(err)
	}
	if err := l.ToolResult("c1", "write_file", "已写入", false); err != nil {
		t.Fatal(err)
	}

	data, err := LoadTurnLog(dir, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if data.Complete {
		t.Fatal("未写 turn_end 不应标记完整")
	}
	if len(data.Events) != 4 {
		t.Fatalf("事件数 = %d，期望 4", len(data.Events))
	}
	if data.LastTool() != "write_file" {
		t.Fatalf("LastTool = %q", data.LastTool())
	}
	if data.Events[0].Message == nil || data.Events[0].Message.Content != "修一下构建" {
		t.Fatalf("turn_start 丢失: %+v", data.Events[0])
	}

	if err := l.Finish(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(l.Path); !os.IsNotExist(err) {
		t.Fatalf("Finish 后日志应删除，stat err=%v", err)
	}
}

func TestTurnLogReasoningSummary(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-reasoning")
	if err := l.Start(llm.Message{Role: "user", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Assistant(llm.Message{Role: "assistant", Content: "答", Reasoning: "秘密思考全文"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Reasoning(42, 2, "stop"); err != nil {
		t.Fatal(err)
	}
	data, err := LoadTurnLog(dir, "conv-reasoning")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Events) != 3 {
		t.Fatalf("事件数 = %d，期望 3", len(data.Events))
	}
	ev := data.Events[2]
	if ev.Kind != turnEventReasoning || ev.ReasoningLen != 42 || ev.ReasoningBlocks != 2 || ev.FinishReason != "stop" {
		t.Fatalf("reasoning 摘要 = %+v", ev)
	}
	raw, err := os.ReadFile(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	// 只记摘要，不落全文：journal 可能被外发做诊断，思考里常有敏感上下文。
	if strings.Contains(string(raw), "秘密思考全文") {
		t.Fatalf("journal 不应保存思考全文：%s", raw)
	}
}

func TestTurnLogIgnoresPartialTail(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-2")
	if err := l.Start(llm.Message{Role: "user", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	// 模拟断电：合法行后跟半截 JSON。
	f, err := os.OpenFile(l.Path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":2,"kind":"tool_res`); err != nil {
		t.Fatal(err)
	}
	f.Close()

	data, err := LoadTurnLog(dir, "conv-2")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Events) != 1 || data.Complete {
		t.Fatalf("半截尾行应丢弃且不算完成: events=%d complete=%v", len(data.Events), data.Complete)
	}
}

func TestTurnLogStartTruncatesPrevious(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-5")
	if err := l.Start(llm.Message{Role: "user", Content: "旧任务"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Start(llm.Message{Role: "user", Content: "新任务"}); err != nil {
		t.Fatal(err)
	}
	data, err := LoadTurnLog(dir, "conv-5")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Events) != 1 || data.Events[0].Message == nil || data.Events[0].Message.Content != "新任务" {
		t.Fatalf("新轮次应覆盖旧日志: %+v", data.Events)
	}
}

func TestBuildResumeHistoryFillsMissingToolResult(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-3")
	user := llm.Message{Role: "user", Content: "改两个文件"}
	l.Start(user)
	assistant := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
		toolCall("a", "write_file", `{"path":"a.txt"}`),
		toolCall("b", "write_file", `{"path":"b.txt"}`),
	}}
	l.Assistant(assistant)
	l.ToolCall("a", "write_file", `{"path":"a.txt"}`)
	l.ToolCall("b", "write_file", `{"path":"b.txt"}`)
	l.ToolResult("a", "write_file", "已写入 a", false)

	data, err := LoadTurnLog(dir, "conv-3")
	if err != nil {
		t.Fatal(err)
	}
	base := []llm.Message{
		{Role: "user", Content: "旧任务"},
		{Role: "assistant", Content: "旧回答"},
		user,
	}
	hist, ok := BuildResumeHistory(base, data)
	if !ok {
		t.Fatal("BuildResumeHistory 应返回 true")
	}
	users := 0
	for _, m := range hist {
		if m.Role == "user" && m.Content == "改两个文件" {
			users++
		}
	}
	if users != 1 {
		t.Fatalf("用户消息应只出现一次，实际 %d 次: %+v", users, hist)
	}
	results := map[string]string{}
	for _, m := range hist {
		if m.Role == "tool" {
			results[m.ToolCallID] = m.Content
		}
	}
	if results["a"] != "已写入 a" {
		t.Fatalf("已完成结果应保留: %q", results["a"])
	}
	if !strings.Contains(results["b"], "结果未知") {
		t.Fatalf("缺失结果应补未知占位: %q", results["b"])
	}
	// 每个 tool_call 都必须有对应的 tool 消息，否则下一轮请求会 400。
	if strings.Count(strings.Join(histContents(hist), "|"), "tool:") != 2 {
		t.Fatalf("tool 消息数量不对: %+v", hist)
	}
}

func TestBuildResumeHistoryTruncatesAtTurnStart(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "conv-4")
	user := llm.Message{Role: "user", Content: "新任务"}
	l.Start(user)
	assistant := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{toolCall("a", "read_file", `{"path":"a.txt"}`)}}
	l.Assistant(assistant)
	l.ToolResult("a", "read_file", "内容", false)

	data, _ := LoadTurnLog(dir, "conv-4")
	base := []llm.Message{
		{Role: "user", Content: "旧任务"},
		{Role: "assistant", Content: "旧回答"},
		user,
		{Role: "assistant", Content: "半截"},
	}
	hist, ok := BuildResumeHistory(base, data)
	if !ok {
		t.Fatal("应返回 true")
	}
	if len(hist) != 5 {
		t.Fatalf("历史长度 = %d，期望 5: %+v", len(hist), hist)
	}
	if hist[0].Content != "旧任务" || hist[1].Content != "旧回答" {
		t.Fatalf("旧历史前缀丢失: %+v", hist)
	}
	if hist[2].Content != "新任务" || hist[3].Role != "assistant" || hist[4].Role != "tool" {
		t.Fatalf("本轮历史重建错误: %+v", hist)
	}
	if hist[3].Content == "半截" {
		t.Fatal("turn_start 之后的旧半截消息不应保留")
	}
}

func histContents(msgs []llm.Message) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.Role + ":" + m.Content
	}
	return out
}

func TestEngineTurnLogWiring(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "sessions")
	e := New(nil, "test-model", dir)
	e.TurnLogDir = logDir
	e.SetSessionID("abc123")
	e.beginTurnLog(llm.Message{Role: "user", Content: "hi"})
	e.logAssistant(llm.Message{Role: "assistant", Content: "ok"})
	e.logToolCall("c1", "read_file", `{"path":"a.txt"}`)
	e.logToolResult("c1", "read_file", "done", false)

	data, err := LoadTurnLog(logDir, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Events) != 4 {
		t.Fatalf("事件数 = %d", len(data.Events))
	}
	e.finishTurnLog()
	if _, err := os.Stat(filepath.Join(logDir, "abc123.turn.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("正常收尾应删除日志，stat err=%v", err)
	}
}

func TestEngineTurnLogSkipsSubagent(t *testing.T) {
	dir := t.TempDir()
	e := New(nil, "test-model", dir)
	e.TurnLogDir = filepath.Join(dir, "sessions")
	e.SetSessionID("abc")
	e.depth = 1
	e.beginTurnLog(llm.Message{Role: "user", Content: "hi"})
	if _, err := LoadTurnLog(e.TurnLogDir, "abc"); !os.IsNotExist(err) {
		t.Fatalf("子代理不应写轮次日志，stat err=%v", err)
	}
}
