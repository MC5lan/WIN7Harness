//go:build windows

package webchat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestEditResendKeepsSessionInSidebar(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"回复\"},\"finish_reason\":null}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Providers[0].BaseURL = srv.URL + "/v1"
	cfg.Providers[0].APIKey = "sk-test"
	cfg.Providers[0].NoAuth = false
	cfg.Providers[0].Model = "mock"
	cfg.Model = "mock"
	cfg.TimeoutSec = 10
	cfg.MaxToolRounds = 1
	cfg.VerifyMode = "off"
	cfg.PermMode = "auto"
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	rec := &sessionRecord{ID: "s-edit", Title: "编辑重发测试"}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	b.sessionMu.Lock()
	b.session = rec
	b.sessionMu.Unlock()
	if err := b.startEngine(rec); err != nil {
		t.Fatal(err)
	}

	if _, err := b.send("第一条"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, b)
	st, err := b.editResend(0, "重发内容")
	if err != nil {
		t.Fatalf("editResend: %v", err)
	}
	if st == nil || st["session_id"] == "" {
		t.Fatalf("editResend 返回缺少 session_id：%+v", st)
	}
	if list, ok := st["sessions"].([]map[string]interface{}); !ok || len(list) == 0 {
		t.Fatalf("editResend 返回缺少 sessions：%+v", st)
	}
	waitIdle(t, b)

	view := b.sessionsView()
	if len(view) == 0 {
		t.Fatal("编辑重发后 sessionsView 为空，侧栏会话丢失")
	}
	found := false
	for _, s := range view {
		if s["id"] == "s-edit" {
			found = true
		}
	}
	if !found {
		t.Fatalf("编辑重发后会话 s-edit 不在列表：%+v", view)
	}
	loaded, err := b.store.load("s-edit")
	if err != nil {
		t.Fatalf("会话文件读取失败：%v", err)
	}
	if loaded.ID == "" || !strings.Contains(strings.Join(messageTexts(loaded.Messages), "|"), "重发内容") {
		t.Fatalf("重发内容未落盘：%+v", loaded.Messages)
	}
}

func waitIdle(t *testing.T, b *Backend) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if b.eng == nil || !b.eng.Running() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等待引擎空闲超时")
}

func messageTexts(msgs []llm.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if strings.TrimSpace(m.Content) != "" {
			out = append(out, m.Content)
		}
	}
	return out
}
