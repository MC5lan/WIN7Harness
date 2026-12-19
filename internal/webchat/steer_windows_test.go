//go:build windows

package webchat

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// 排队模式、幂等键与队列消费。
func TestBackendSteerQueueAndIdempotency(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	rec := &sessionRecord{ID: "sess-q", Title: "排队"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}, session: rec, eng: eng, model: "m"}
	b.putRuntime(rt)

	req := `{"session_id":"sess-q","turn_id":"t1","mode":"queue","message":"下轮再做","client_msg_id":"k1"}`
	r, err := b.steer(req)
	if err != nil {
		t.Fatal(err)
	}
	if r["status"] != "queued" || r["reason"] != "queue_mode" {
		t.Fatalf("排队响应不对：%+v", r)
	}
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("队列长度应为 1，实际 %d", rt.queuedSteerCount())
	}
	// 同一幂等键重复提交：忽略，不重复入队。
	r2, err := b.steer(req)
	if err != nil {
		t.Fatal(err)
	}
	if r2["status"] != "duplicate" {
		t.Fatalf("重复提交应返回 duplicate：%+v", r2)
	}
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("重复提交后队列长度仍应为 1，实际 %d", rt.queuedSteerCount())
	}
	item, ok := rt.popSteer()
	if !ok || item.text != "下轮再做" {
		t.Fatalf("出队内容不对：%+v ok=%v", item, ok)
	}
	if _, ok := rt.popSteer(); ok {
		t.Fatal("队列应已清空")
	}
	// 空消息。
	r3, _ := b.steer(`{"session_id":"sess-q","mode":"inject_now","message":"   "}`)
	if r3["status"] != "empty" {
		t.Fatalf("空消息应返回 empty：%+v", r3)
	}
	// 不存在的会话。
	r4, _ := b.steer(`{"session_id":"nope","mode":"inject_now","message":"hi"}`)
	if r4["status"] != "unavailable" {
		t.Fatalf("不存在的会话应返回 unavailable：%+v", r4)
	}
}

// 插话时：旧 turn 合并缓冲里的残帧必须被丢弃，权威草稿与 turn_id 随事件下发，
// 新 turn 的帧带新 turn_id。
func TestEmitForInterruptionDropsStaleTurnBuffer(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{ID: "sess-int", Title: "插话隔离"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}

	var mu sync.Mutex
	var events []map[string]interface{}
	b := &Backend{
		cfg: cfg, workDir: dir, store: store, session: rec, eng: eng, model: "m",
		dispatchFn: func(fn string, v interface{}) {
			if fn != "agentEvent" {
				return
			}
			if m, ok := v.(map[string]interface{}); ok {
				mu.Lock()
				events = append(events, m)
				mu.Unlock()
			}
		},
	}
	b.putRuntime(rt)
	defer b.stopStreamCoalescer()

	b.emitFor(rec.ID, agent.Event{Kind: "content", TurnID: "t1", Text: "旧草稿"})
	b.emitFor(rec.ID, agent.Event{
		Kind: "turn_interrupted", TurnID: "t1", NewTurnID: "t2",
		Partial: "旧草稿全文", SteerText: "插话内容", Reason: "steered",
	})
	b.emitFor(rec.ID, agent.Event{Kind: "turn_start", TurnID: "t2", Steer: true})
	b.emitFor(rec.ID, agent.Event{Kind: "content", TurnID: "t2", Text: "新内容"})
	b.emitFor(rec.ID, agent.Event{Kind: "turn_end", TurnID: "t2"})

	mu.Lock()
	defer mu.Unlock()
	var kinds []string
	for _, ev := range events {
		kinds = append(kinds, ev["kind"].(string))
		if ev["kind"] == "content" && ev["text"] == "旧草稿" {
			t.Fatalf("旧 turn 的缓冲残帧不应再下发：%+v", events)
		}
	}
	if len(events) < 4 {
		t.Fatalf("事件太少：%v", kinds)
	}
	intr := events[0]
	if intr["kind"] != "turn_interrupted" || intr["turn_id"] != "t1" || intr["new_turn_id"] != "t2" ||
		intr["partial_text"] != "旧草稿全文" || intr["steer_message"] != "插话内容" || intr["reason"] != "steered" {
		t.Fatalf("turn_interrupted 载荷不对：%+v", intr)
	}
	start := events[1]
	if start["kind"] != "turn_start" || start["turn_id"] != "t2" || start["steer"] != true {
		t.Fatalf("turn_start 不对：%+v", start)
	}
	content := events[2]
	if content["kind"] != "content" || content["turn_id"] != "t2" || content["text"] != "新内容" {
		t.Fatalf("新 turn 内容帧不对：%+v", content)
	}
	end := events[3]
	if end["kind"] != "turn_end" || end["turn_id"] != "t2" {
		t.Fatalf("turn_end 不对：%+v", end)
	}
}

// 刷新页面/重启后，插话与截断草稿标记能从会话文件还原并映射到前端可见字段。
func TestHistoryViewSteerFlagsRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "sess-rt",
		Title: "往返",
		Messages: []llm.Message{
			{Role: "user", Content: "原问题"},
			{Role: "assistant", Content: "截断草稿", Interrupted: true},
			{Role: "user", Content: "插话内容", Steer: true},
			{Role: "assistant", Content: "最终回答"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	back, err := store.load("sess-rt")
	if err != nil {
		t.Fatal(err)
	}
	view := historyView(back.Messages)
	if len(view) != 4 {
		t.Fatalf("历史视图条数不对：%+v", view)
	}
	if view[1]["interrupted"] != true {
		t.Fatalf("截断草稿标记丢失：%+v", view[1])
	}
	if view[2]["steer"] != true || view[2]["text"] != "插话内容" {
		t.Fatalf("插话标记丢失：%+v", view[2])
	}
	if _, ok := view[3]["interrupted"]; ok {
		t.Fatalf("普通回答不应带 interrupted：%+v", view[3])
	}
}

// 排队消息端到端：drainSteerQueue 在本轮结束后真的把它作为下一条用户消息发出。
func TestDrainSteerQueueSendsNextTurn(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"排队后的回答"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	rec := &sessionRecord{ID: "sess-drain", Title: "排队"}
	eng := agent.New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "test-model"}
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}, session: rec, model: "test-model"}
	b.putRuntime(rt)

	rt.enqueueSteer("k1", "下一轮再做这个")
	b.drainSteerQueue(rec.ID)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("排队的消息没有被自动发送")
	}
	hist := eng.History()
	if len(hist) != 2 {
		t.Fatalf("历史条数应为 2，实际 %d：%+v", len(hist), hist)
	}
	if hist[0].Role != "user" || hist[0].Content != "下一轮再做这个" {
		t.Fatalf("排队的用户消息不对：%+v", hist[0])
	}
	if hist[1].Role != "assistant" || hist[1].Content != "排队后的回答" {
		t.Fatalf("回答不对：%+v", hist[1])
	}
	if rt.queuedSteerCount() != 0 {
		t.Fatalf("队列应已清空，实际 %d", rt.queuedSteerCount())
	}
}
