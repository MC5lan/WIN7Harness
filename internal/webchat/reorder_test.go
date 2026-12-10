//go:build windows

package webchat

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"win7harness/internal/core"
)

func writeSessionAt(store *sessionStore, rec *sessionRecord) error {
	rec.Version = sessionFileVersion
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(store.path(rec.ID), data, 0o600)
}

func TestSessionReorderPersistsWithoutBumpingUpdated(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	now := time.Now().Add(-time.Hour)
	for _, rec := range []*sessionRecord{
		{ID: "a", Title: "A", Group: "g", Updated: now},
		{ID: "b", Title: "B", Group: "g", Updated: now.Add(time.Minute)},
		{ID: "c", Title: "C", Group: "g", Updated: now.Add(2 * time.Minute)},
	} {
		if err := store.save(rec); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]time.Time{}
	for _, rec := range store.list() {
		before[rec.ID] = rec.Updated
	}
	cfg := core.DefaultConfig()
	b := &Backend{cfg: cfg, store: store}

	st, err := b.sessionReorder(`["c","a","b"]`)
	if err != nil {
		t.Fatal(err)
	}
	got := store.list()
	if len(got) != 3 || got[0].ID != "c" || got[1].ID != "a" || got[2].ID != "b" {
		t.Fatalf("unexpected order: %+v", got)
	}
	for _, rec := range got {
		if !rec.Updated.Equal(before[rec.ID]) {
			t.Fatalf("reorder changed updated time for %s: %v -> %v", rec.ID, before[rec.ID], rec.Updated)
		}
	}
	sessions, ok := st["sessions"].([]map[string]interface{})
	if !ok || len(sessions) != 3 || sessions[0]["id"] != "c" || sessions[2]["id"] != "b" {
		t.Fatalf("state sessions not reordered: %+v", st["sessions"])
	}
	if info, err := os.Stat(sessionOrderPath()); err != nil || info.Size() > 4096 {
		t.Fatalf("session order file should be small: %v %v", info, err)
	}
}

func TestSessionSwitchDoesNotReorderSidebar(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	now := time.Now().Add(-time.Hour)
	recA := &sessionRecord{ID: "a", Title: "A", Updated: now}
	recB := &sessionRecord{ID: "b", Title: "B", Updated: now.Add(time.Minute)}
	for _, rec := range []*sessionRecord{recA, recB} {
		if err := writeSessionAt(store, rec); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := store.load("a")
	if err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: core.DefaultConfig(), store: store}
	b.session = loaded

	// 来回切换只应切换当前会话，不应刷新 Updated 或改变侧栏顺序。
	for i, target := range []string{"b", "a", "b", "a"} {
		st, err := b.selectSession(target)
		if err != nil {
			t.Fatalf("switch %d to %s: %v", i, target, err)
		}
		got := store.list()
		if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
			t.Fatalf("switch %d to %s reordered sessions: %+v", i, target, got)
		}
		if !got[0].Updated.Equal(recB.Updated) || !got[1].Updated.Equal(recA.Updated) {
			t.Fatalf("switch %d to %s changed updated time: %+v", i, target, got)
		}
		sessions, ok := st["sessions"].([]map[string]interface{})
		if !ok || len(sessions) != 2 || sessions[0]["id"] != "b" || sessions[1]["id"] != "a" {
			t.Fatalf("switch %d to %s state order: %+v", i, target, st["sessions"])
		}
	}
}

func TestSessionReorderRejectsInvalidPayload(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{cfg: core.DefaultConfig(), store: &sessionStore{dir: t.TempDir()}}
	if _, err := b.sessionReorder(`{"bad":true}`); err == nil {
		t.Fatal("expected invalid payload error")
	}
}

func TestSessionListKeepsUnsetOrderNewestFirst(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	now := time.Now()
	for _, rec := range []*sessionRecord{
		{ID: "old", Updated: now.Add(-time.Hour)},
		{ID: "new", Updated: now},
		{ID: "manual", Updated: now.Add(-2 * time.Hour)},
	} {
		if err := writeSessionAt(store, rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveSessionOrders(map[string]int{"manual": 1}); err != nil {
		t.Fatal(err)
	}
	got := store.list()
	// Order=0 视为未手动排序，按 Updated 倒序排在最前；手动排序的会话排在后面。
	if len(got) != 3 || got[0].ID != "new" || got[1].ID != "old" || got[2].ID != "manual" {
		raw, _ := json.Marshal(got)
		t.Fatalf("unexpected order: %s", raw)
	}
}
