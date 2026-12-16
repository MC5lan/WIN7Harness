//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestStateUsesLiveEngineHistoryAndLiveBuffers(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	rec := &sessionRecord{
		ID:       "sess-live",
		Title:    "测试",
		Messages: []llm.Message{{Role: "user", Content: "旧历史"}},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}

	eng := agent.New(nil, "m", dir)
	eng.LoadHistory([]llm.Message{
		{Role: "user", Content: "新提问"},
		{Role: "assistant", Content: "工具已完成前段"},
	})
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	b := &Backend{
		cfg:     cfg,
		workDir: dir,
		store:   store,
		session: rec,
		eng:     eng,
		model:   "m",
	}
	b.putRuntime(rt)

	// 模拟后台流式输出事件，且尚未 turn_end
	b.emitFor(rec.ID, agent.Event{Kind: "status", Text: "思考中…"})
	b.emitFor(rec.ID, agent.Event{Kind: "reasoning", Text: "正在推理"})
	b.emitFor(rec.ID, agent.Event{Kind: "content", Text: "已流出的半截正文"})

	// state() 在 !running 时不返回 live_content，但在有 live 缓冲时（例如运行中）应返回；
	// 这里直接验证 recordEvent + liveSnapshot(true) 以及 state() 使用了 eng.History()
	c, r, s, e := rt.liveSnapshot(true)
	if c != "已流出的半截正文" || r != "正在推理" || s != "思考中…" || e != "" {
		t.Fatalf("unexpected liveSnapshot: c=%q r=%q s=%q e=%q", c, r, s, e)
	}

	st := b.state()
	hist, ok := st["history"].([]map[string]interface{})
	if !ok || len(hist) != 2 || hist[0]["text"] != "新提问" || hist[1]["text"] != "工具已完成前段" {
		t.Fatalf("state() did not use live engine history: %+v", st["history"])
	}
}

// tool_start 会清空 live 缓冲（避免与 History 重复），前提是引擎已经把带
// reasoning 的 assistant 消息写入 History。这个不变量没有类型保证，只能钉测试：
// 清空后 state() 仍必须能从 History 看到那段思考。
func TestToolStartClearsLiveReasoningButHistoryKeepsIt(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	rec := &sessionRecord{
		ID:       "sess-tool-round",
		Title:    "工具轮",
		Messages: []llm.Message{{Role: "user", Content: "hi"}},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	eng := agent.New(nil, "m", dir)
	eng.LoadHistory([]llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "先看看", Reasoning: "已落历史的思考",
			ToolCalls: []llm.ToolCall{{ID: "c1", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}}}},
	})
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	b := &Backend{cfg: cfg, workDir: dir, store: store, session: rec, eng: eng, model: "m"}
	b.putRuntime(rt)

	b.emitFor(rec.ID, agent.Event{Kind: "reasoning", Text: "在途思考"})
	if _, r, _, _ := rt.liveSnapshot(true); r != "在途思考" {
		t.Fatalf("live reasoning = %q", r)
	}
	b.emitFor(rec.ID, agent.Event{Kind: "tool_start", ID: "c1", Name: "read_file", Args: `{"path":"a.txt"}`})
	if _, r, _, _ := rt.liveSnapshot(true); r != "" {
		t.Fatalf("tool_start 后 live reasoning 应清空，实际 %q", r)
	}

	st := b.state()
	hist, ok := st["history"].([]map[string]interface{})
	if !ok || len(hist) != 2 || hist[1]["reasoning"] != "已落历史的思考" {
		t.Fatalf("History 里的思考丢了：%+v", st["history"])
	}
}

func TestBackgroundErrorPersistedAndExposedInState(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	rec := &sessionRecord{
		ID:       "sess-bg-err",
		Title:    "后台报错",
		Messages: []llm.Message{{Role: "user", Content: "hi"}},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	eng := agent.New(nil, "m", dir)
	eng.LoadHistory([]llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "中间结果"},
	})
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	b := &Backend{
		cfg:     cfg,
		workDir: dir,
		store:   store,
		session: rec,
		eng:     eng,
		model:   "m",
	}
	b.putRuntime(rt)

	b.emitFor(rec.ID, agent.Event{Kind: "error", Err: true, Text: "模型只返回了思考过程"})

	st := b.state()
	if st["last_error"] != "模型只返回了思考过程" {
		t.Fatalf("expected last_error in state, got %v", st["last_error"])
	}
	loaded, err := store.load(rec.ID)
	if err != nil || len(loaded.Messages) != 2 {
		t.Fatalf("background error should persist session history, got %+v err=%v", loaded, err)
	}

	rt.resetLive(true)
	if st2 := b.state(); st2["last_error"] != "" {
		t.Fatalf("expected cleared last_error after resetLive, got %v", st2["last_error"])
	}
}
