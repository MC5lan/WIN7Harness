//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/llm"
)

func TestSessionStoreRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261201-120000.000",
		Title: "测试会话",
		Messages: []llm.Message{
			{Role: "user", Content: "你好"},
			{Role: "assistant", Content: "OK"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != rec.ID || list[0].Title != rec.Title {
		t.Fatalf("session list = %+v", list)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "你好" {
		t.Fatalf("loaded messages = %+v", got.Messages)
	}
	if got.Updated.IsZero() {
		t.Fatal("Updated not set")
	}
}

func TestSessionViewAndSafety(t *testing.T) {
	if got := safeSessionID("../a b"); got != "ab" {
		t.Fatalf("safeSessionID = %q", got)
	}
	if got := sessionTitle("  多个   空格  "); got != "多个 空格" {
		t.Fatalf("sessionTitle = %q", got)
	}
	hist := historyView([]llm.Message{
		{Role: "user", Content: "u"},
		{Role: "tool", Content: "tool-result"},
		{Role: "assistant", Content: "a"},
		{Role: "assistant"},
	})
	if len(hist) != 2 || hist[0]["role"] != "你" || hist[1]["text"] != "a" {
		t.Fatalf("historyView = %+v", hist)
	}
}
