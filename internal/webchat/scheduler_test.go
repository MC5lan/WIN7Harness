//go:build windows

package webchat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestExecuteTaskWithMockEndpoint(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"后台任务完成输出"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`))
	}))
	defer srv.Close()

	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Providers[0].BaseURL = srv.URL + "/v1"
	cfg.Providers[0].APIKey = "sk-test"
	cfg.Providers[0].NoAuth = false
	cfg.Model = "test-model"
	cfg.TimeoutSec = 30
	cfg.MaxToolRounds = 2
	cfg.VerifyMode = "off"
	cfg.PermMode = "ask"
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	run := b.executeTask("manual", "probe", "say hi", cfg.WorkDir)
	if run.Status != "ok" {
		t.Fatalf("status=%s err=%s output=%q", run.Status, run.Error, run.Output)
	}
	if !strings.Contains(run.Output, "后台任务完成输出") {
		t.Fatalf("output missing: %q", run.Output)
	}
	if run.Tokens != 7 {
		t.Fatalf("token usage not captured: %d", run.Tokens)
	}
	if run.DurationMS <= 0 {
		t.Fatalf("duration not recorded: %d", run.DurationMS)
	}
}

func TestTickSchedulerRunsDueTask(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"调度器跑通了"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.Providers[0].BaseURL = srv.URL + "/v1"
	cfg.Providers[0].APIKey = "sk-test"
	cfg.Providers[0].NoAuth = false
	cfg.Model = "test-model"
	cfg.TimeoutSec = 30
	cfg.MaxToolRounds = 2
	cfg.VerifyMode = "off"
	cfg.PermMode = "ask"
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}

	st := core.LoadSchedules(core.SchedulesPath())
	if _, err := st.Add("30s", "定时器测试", cfg.WorkDir, time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	b.tickScheduler()

	// 调度器现在异步启动任务（允许多任务并行），等它落盘后再断言。
	deadline := time.Now().Add(10 * time.Second)
	var runs []taskRun
	for time.Now().Before(deadline) {
		runs = b.taskRuns().list(5)
		if len(runs) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(runs) != 1 {
		t.Fatalf("expected one run, got %d", len(runs))
	}
	if runs[0].Status != "ok" || !strings.Contains(runs[0].Output, "调度器跑通了") {
		t.Fatalf("run not ok: %+v", runs[0])
	}
	if due := core.LoadSchedules(core.SchedulesPath()).DueCatchup(time.Now()); len(due) != 0 {
		t.Fatalf("schedule not advanced: %+v", due)
	}
}

func TestScheduleWhenWeeklyAndAddScheduleOutputDir(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}

	if _, err := b.addSchedule("weekly fri 17:30", "生成周报", `..\escape`); err == nil {
		t.Fatal("expected escaping output dir to fail")
	}
	view, err := b.addSchedule("weekly fri 17:30", "生成周报", "reports")
	if err != nil {
		t.Fatal(err)
	}
	scheds := view["schedules"].([]map[string]interface{})
	if len(scheds) != 1 || scheds[0]["when"] != "每周五 17:30" || scheds[0]["output_dir"] != "reports" {
		t.Fatalf("unexpected schedule view: %+v", scheds)
	}
}

func TestProbeEndpointWithMockServer(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen-coder"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: &sessionStore{dir: t.TempDir()}}
	res, err := b.probeEndpoint(doctorForm{
		ProviderID: cfg.Providers[0].ID,
		BaseURL:    srv.URL + "/v1",
		NoAuth:     true,
		Model:      "qwen-coder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true {
		t.Fatalf("probeEndpoint failed: %+v", res)
	}
}
