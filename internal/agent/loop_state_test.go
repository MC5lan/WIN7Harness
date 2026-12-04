package agent

import (
	"os"
	"path/filepath"
	"testing"

	"win7harness/internal/llm"
)

func TestTurnLogPhaseAndLastState(t *testing.T) {
	dir := t.TempDir()
	l := NewTurnLog(dir, "phase-1")
	if err := l.Start(llm.Message{Role: "user", Content: "fix"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Phase(phaseThinking, 0); err != nil {
		t.Fatal(err)
	}
	if err := l.Phase(phaseTool, 0); err != nil {
		t.Fatal(err)
	}
	data, err := LoadTurnLog(dir, "phase-1")
	if err != nil {
		t.Fatal(err)
	}
	if data.Complete {
		t.Fatal("没有 turn_end/done 不应算完整")
	}
	if got := data.LastPhase(); got != phaseTool {
		t.Fatalf("LastPhase=%s want=%s", got, phaseTool)
	}
	if got := data.LastRound(); got != 0 {
		t.Fatalf("LastRound=%d want=0", got)
	}
	if err := l.Phase(phaseDone, 1); err != nil {
		t.Fatal(err)
	}
	data, err = LoadTurnLog(dir, "phase-1")
	if err != nil {
		t.Fatal(err)
	}
	if !data.Complete {
		t.Fatal("done 事件应视为完整")
	}
}

func TestRecoverTurnLogRebuildsHistory(t *testing.T) {
	dir := t.TempDir()
	e := New(nil, "test", dir)
	e.TurnLogDir = filepath.Join(dir, "sessions")
	e.SetSessionID("resume-1")
	e.Messages = []llm.Message{{Role: "user", Content: "fix bug"}}

	e.beginTurnLog(llm.Message{Role: "user", Content: "fix bug"})
	e.logAssistant(llm.Message{
		Role: "assistant",
		ToolCalls: []llm.ToolCall{{
			ID: "call-1", Type: "function",
			Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.go"}`},
		}},
	})
	e.logToolCall("call-1", "read_file", `{"path":"a.go"}`)
	e.logPhase(phaseTool, 1)

	ok, note := e.RecoverTurnLog()
	if !ok {
		t.Fatalf("应恢复中断轮次：%s", note)
	}
	hist := e.History()
	if len(hist) < 3 {
		t.Fatalf("恢复后历史过短：%d", len(hist))
	}
	if hist[len(hist)-1].Role != "tool" {
		t.Fatalf("缺失的工具结果应补成 tool 消息，最后角色=%s", hist[len(hist)-1].Role)
	}
	if note == "" {
		t.Fatal("恢复提示为空")
	}
}

func TestRecoverTurnLogWithoutFile(t *testing.T) {
	dir := t.TempDir()
	e := New(nil, "test", dir)
	e.TurnLogDir = filepath.Join(dir, "sessions")
	e.SetSessionID("missing")
	ok, note := e.RecoverTurnLog()
	if ok || note == "" {
		t.Fatalf("没有日志时应返回 false 和提示，got ok=%v note=%q", ok, note)
	}
	if _, err := os.Stat(filepath.Join(e.TurnLogDir, "missing.turn.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("不应创建日志：%v", err)
	}
}
