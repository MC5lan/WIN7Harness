//go:build windows

package webchat

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestResearchDepthFor(t *testing.T) {
	for _, raw := range []string{"quick", "快速", "standard", "", "deep", "深入"} {
		d, err := researchDepthFor(raw)
		if err != nil || d.Label == "" || d.Searches <= 0 || d.Rounds <= 0 || d.Timeout <= 0 {
			t.Fatalf("depth %q invalid: %+v err=%v", raw, d, err)
		}
	}
	if _, err := researchDepthFor("bogus"); err == nil {
		t.Fatal("invalid depth should fail")
	}
}

func TestResearchSummary(t *testing.T) {
	report := "# 标题\n\n| 表 |\n\n这是摘要第一段。\n\n## 发现"
	if got := researchSummary(report, 40); got != "这是摘要第一段。" {
		t.Fatalf("summary = %q", got)
	}
}

func TestResearchRunWithMockEndpoint(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"# 探针报告\n\n这是深度研究的摘要。\n\n## 参考来源\n- [example](https://example.com)"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}`))
	}))
	defer srv.Close()

	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Providers[0].BaseURL = srv.URL + "/v1"
	cfg.Providers[0].APIKey = "sk-test"
	cfg.Providers[0].NoAuth = false
	cfg.Model = "test-model"
	cfg.TimeoutSec = 30
	cfg.VerifyMode = "off"
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	if _, err := b.startResearch("探针研究", "quick"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && b.researchBusy.Load(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	runs := b.researchStore().list()
	if len(runs) != 1 {
		t.Fatalf("expected one run, got %d", len(runs))
	}
	if runs[0].Status != "ok" || runs[0].Tokens != 30 {
		t.Fatalf("run not ok: %+v", runs[0])
	}
	path := filepath.Join(b.researchStore().dir, runs[0].File)
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "深度研究的摘要") {
		t.Fatalf("report not written: %v %q", err, data)
	}
	report, err := b.researchReport(runs[0].ID)
	if err != nil || !strings.Contains(report["markdown"].(string), "探针报告") {
		t.Fatalf("researchReport failed: %v %+v", err, report)
	}
}
