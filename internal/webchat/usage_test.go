//go:build windows

package webchat

import (
	"encoding/json"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestSessionUsageStatsRoundTripAndDailyDelta(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	e := agent.New(nil, "deepseek-chat", t.TempDir())
	e.RecordModelUsageForTest("deepseek-chat", 1000, 600, 200)

	now := time.Date(2026, 12, 6, 14, 0, 0, 0, time.Local)
	st := snapshotSessionStats(e, nil, now)
	if st == nil || st.TokIn != 1000 || st.TokOut != 200 || st.Cached != 600 {
		t.Fatalf("unexpected snapshot: %+v", st)
	}
	dayKey := "2026-12-06"
	if got := st.Daily[dayKey]; got.Tokens != 1200 || got.Turns != 1 {
		t.Fatalf("daily bucket mismatch: %+v", got)
	}

	// 重复保存同一引擎状态不应重复累加 Daily
	st2 := snapshotSessionStats(e, st, now)
	if got := st2.Daily[dayKey]; got.Tokens != 1200 || got.Turns != 1 {
		t.Fatalf("repeated snapshot double-counted daily: %+v", got)
	}

	// 新一轮后应只增量累加
	e.RecordModelUsageForTest("deepseek-chat", 500, 300, 100)
	st3 := snapshotSessionStats(e, st2, now)
	if got := st3.Daily[dayKey]; got.Tokens != 1800 || got.Turns != 2 {
		t.Fatalf("incremental daily mismatch: %+v", got)
	}

	rec := &sessionRecord{
		ID:    "web-test-stats",
		Title: "Stats Test",
		Stats: st3,
		Messages: []llm.Message{
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "hello"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Created.IsZero() {
		t.Fatal("Created should be populated on save")
	}
	if loaded.Stats == nil || loaded.Stats.TokIn != 1500 || loaded.Stats.Daily[dayKey].Tokens != 1800 {
		t.Fatalf("loaded stats mismatch: %+v", loaded.Stats)
	}
}

func TestUsageAndOverviewAggregation(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	now := time.Now()
	dayToday := now.Format("2006-01-02")
	oldTime := now.AddDate(0, 0, -40)

	// 1. 当前活跃会话
	eng := agent.New(nil, "deepseek-chat", t.TempDir())
	eng.LoadHistory([]llm.Message{
		{Role: "user", Content: "check repo"},
		{
			Role:      "assistant",
			Reasoning: "thinking",
			ToolCalls: []llm.ToolCall{
				{ID: "c1", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.go"}`}},
				{ID: "c2", Function: llm.FunctionCall{Name: "run_command", Arguments: `{"command":"git status"}`}},
			},
		},
		{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "package a"},
		{Role: "tool", ToolCallID: "c2", Name: "run_command", Content: "clean"},
		{Role: "assistant", Content: "done"},
	})
	eng.RecordModelUsageForTest("deepseek-chat", 2000, 1000, 400)
	curRec := &sessionRecord{
		ID:       "web-active-1",
		Title:    "Active Session",
		Group:    "win7",
		Updated:  now,
		Messages: eng.History(),
		Stats:    snapshotSessionStats(eng, nil, now),
	}
	if err := store.save(curRec); err != nil {
		t.Fatal(err)
	}

	// 2. 已归档的旧会话（无 Stats，走消息估算兜底；40 天前，应在 30d 中被过滤、在 all 中出现）
	archRec := &sessionRecord{
		ID:       "web-arch-1",
		Title:    "Archived Legacy",
		Group:    "legacy",
		Archived: true,
		Messages: []llm.Message{
			{Role: "user", Content: "legacy question"},
			{Role: "assistant", Content: "legacy answer"},
		},
	}
	if err := store.save(archRec); err != nil {
		t.Fatal(err)
	}
	// 手动把 archRec.Updated 改写为 40 天前（save 会刷新 Updated）
	archRec.Updated = oldTime
	if err := writeLegacySessionWithTime(store, archRec); err != nil {
		t.Fatal(err)
	}

	// 未配置引擎时也应返回 session_count
	bNoEng := &Backend{store: store}
	uNoEng := bNoEng.usage()
	if uNoEng["ready"] != false || uNoEng["session_count"] != 2 {
		t.Fatalf("unready usage mismatch: %+v", uNoEng)
	}

	b := &Backend{
		store:   store,
		eng:     eng,
		model:   "deepseek-chat",
		session: curRec,
	}

	u := b.usage()
	if u["ready"] != true || u["session_id"] != "web-active-1" {
		t.Fatalf("usage ready/session_id mismatch: %+v", u)
	}
	for _, key := range []string{"context_stats", "token_parts", "current_context", "timing", "pricing", "budget", "tool_stats", "break_line", "throughput"} {
		if _, ok := u[key]; !ok {
			t.Fatalf("usage missing key %q", key)
		}
	}

	ov30 := b.usageOverview("30d", "all")
	sum30 := ov30["summary"].(map[string]interface{})
	if sum30["sessions"] != 1 || sum30["sessions_total"] != 2 || sum30["archived_count"] != 1 {
		t.Fatalf("ov30 summary mismatch: %+v", sum30)
	}
	if sum30["tokens"] != 2400 {
		t.Fatalf("ov30 tokens = %v, want 2400", sum30["tokens"])
	}

	ovAll := b.usageOverview("all", "all")
	sumAll := ovAll["summary"].(map[string]interface{})
	if sumAll["sessions"] != 2 {
		t.Fatalf("ovAll sessions = %v, want 2", sumAll["sessions"])
	}

	ovArch := b.usageOverview("all", "archived")
	sumArch := ovArch["summary"].(map[string]interface{})
	if sumArch["sessions"] != 1 {
		t.Fatalf("ovArch sessions = %v, want 1", sumArch["sessions"])
	}

	days := ov30["days"].([]map[string]interface{})
	foundToday := false
	for _, d := range days {
		if d["key"] == dayToday && d["tokens"] == 2400 {
			foundToday = true
		}
	}
	if !foundToday {
		t.Fatalf("expected today %s with 2400 tokens in days: %+v", dayToday, days)
	}
}

func writeLegacySessionWithTime(s *sessionStore, rec *sessionRecord) error {
	// 直接序列化，不调用 s.save 以保留指定的 Updated 时间戳
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(s.path(rec.ID), b, 0o600)
}

func TestUsageOverviewYearAndDaysByGroup(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	now := time.Now()

	eng := agent.New(nil, "deepseek-chat", t.TempDir())
	eng.LoadHistory([]llm.Message{
		{Role: "user", Content: "hello year"},
		{Role: "assistant", Content: "hi"},
	})
	eng.RecordModelUsageForTest("deepseek-chat", 800, 0, 200)
	rec := &sessionRecord{
		ID:       "web-year-1",
		Title:    "Year Session",
		Group:    "win7",
		Updated:  now,
		Messages: eng.History(),
		Stats:    snapshotSessionStats(eng, nil, now),
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}

	b := &Backend{store: store, eng: eng, model: "deepseek-chat", session: rec}
	ov := b.usageOverview("year", "all")

	if ov["range"] != "year" {
		t.Fatalf("range = %v, want year", ov["range"])
	}
	if ov["year"] != now.Year() {
		t.Fatalf("year = %v, want %d", ov["year"], now.Year())
	}
	sum := ov["summary"].(map[string]interface{})
	if sum["sessions"] != 1 {
		t.Fatalf("year summary sessions = %v, want 1", sum["sessions"])
	}

	dbg, ok := ov["days_by_group"].(map[string][]map[string]interface{})
	if !ok {
		t.Fatalf("days_by_group missing or wrong type: %T", ov["days_by_group"])
	}
	list := dbg["win7"]
	if len(list) == 0 {
		t.Fatalf("days_by_group[win7] empty: %+v", dbg)
	}
	dayKey := now.Format("2006-01-02")
	found := false
	for _, d := range list {
		if d["day"] == dayKey && d["tokens"] == 1000 && d["sessions"] == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s with 1000 tokens / 1 session in days_by_group[win7]: %+v", dayKey, list)
	}
	if _, has := dbg["未分组"]; has {
		t.Fatalf("unexpected 未分组 bucket: %+v", dbg["未分组"])
	}
}
