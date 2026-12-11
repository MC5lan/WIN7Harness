//go:build windows

package webchat

import (
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
)

func TestEmitForCoalescesStreamingAndPreservesOrder(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	rec := &sessionRecord{ID: "sess-stream", Title: "流式合并"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}

	var mu sync.Mutex
	var events []map[string]interface{}
	b := &Backend{
		cfg:     cfg,
		workDir: dir,
		store:   store,
		session: rec,
		eng:     eng,
		model:   "m",
		dispatchFn: func(fn string, v interface{}) {
			if fn != "agentEvent" {
				return
			}
			m, ok := v.(map[string]interface{})
			if !ok {
				return
			}
			mu.Lock()
			events = append(events, m)
			mu.Unlock()
		},
	}
	b.putRuntime(rt)
	defer b.stopStreamCoalescer()

	// 1. 连续发送 50 个 reasoning 分片：liveSnapshot 应立即可见，而 dispatch 被合并。
	for i := 0; i < 50; i++ {
		b.emitFor(rec.ID, agent.Event{Kind: "reasoning", Text: "思"})
	}
	_, liveR, _, _ := rt.liveSnapshot(true)
	if liveR != strings.Repeat("思", 50) {
		t.Fatalf("liveSnapshot reasoning mismatch: got len=%d", len(liveR))
	}

	// 2. 切到 content → tool_start → turn_end 时，必须按严格顺序先冲刷前序缓冲。
	b.emitFor(rec.ID, agent.Event{Kind: "content", Text: "答"})
	b.emitFor(rec.ID, agent.Event{Kind: "content", Text: "案"})
	b.emitFor(rec.ID, agent.Event{Kind: "tool_start", ID: "t1", Name: "run_command", Args: "{}"})
	b.emitFor(rec.ID, agent.Event{Kind: "turn_end"})

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 4 {
		t.Fatalf("expected 4 coalesced agentEvents (reasoning, content, tool_start, turn_end), got %d: %+v", len(events), events)
	}
	if events[0]["kind"] != "reasoning" || events[0]["text"] != strings.Repeat("思", 50) {
		t.Fatalf("unexpected event[0]: %+v", events[0])
	}
	if events[1]["kind"] != "content" || events[1]["text"] != "答案" {
		t.Fatalf("unexpected event[1]: %+v", events[1])
	}
	if events[2]["kind"] != "tool_start" || events[3]["kind"] != "turn_end" {
		t.Fatalf("unexpected trailing events: %+v %+v", events[2], events[3])
	}
}

func TestEmitForFlushesOnCoalesceTimer(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	rec := &sessionRecord{ID: "sess-timer", Title: "定时冲刷"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}

	done := make(chan string, 1)
	b := &Backend{
		cfg:     cfg,
		workDir: dir,
		store:   store,
		session: rec,
		eng:     eng,
		model:   "m",
		dispatchFn: func(fn string, v interface{}) {
			if fn != "agentEvent" {
				return
			}
			if m, ok := v.(map[string]interface{}); ok && m["kind"] == "content" {
				select {
				case done <- m["text"].(string):
				default:
				}
			}
		},
	}
	b.putRuntime(rt)
	defer b.stopStreamCoalescer()

	b.emitFor(rec.ID, agent.Event{Kind: "content", Text: "hello "})
	b.emitFor(rec.ID, agent.Event{Kind: "content", Text: "win7"})

	select {
	case got := <-done:
		if got != "hello win7" {
			t.Fatalf("expected coalesced text %q, got %q", "hello win7", got)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for coalesce timer flush")
	}
}
