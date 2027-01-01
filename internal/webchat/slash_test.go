//go:build windows

package webchat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
	"win7harness/internal/policy"
	"win7harness/internal/session"
)

func TestSlashResumeWiresTurnLog(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "sessions")
	e := agent.New(nil, "test-model", dir)
	e.TurnLogDir = logDir
	e.SetSessionID("resume-ui")
	e.Messages = []llm.Message{{Role: "user", Content: "fix bug"}}

	l := agent.NewTurnLog(logDir, "resume-ui")
	if err := l.Start(llm.Message{Role: "user", Content: "fix bug"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Assistant(llm.Message{
		Role: "assistant",
		ToolCalls: []llm.ToolCall{{
			ID: "call-1", Type: "function",
			Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.go"}`},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := l.ToolCall("call-1", "read_file", `{"path":"a.go"}`); err != nil {
		t.Fatal(err)
	}

	b := &Backend{eng: e}
	res := b.slash("/resume")
	if !res.Handled || strings.TrimSpace(res.Send) == "" {
		t.Fatalf("resume 未返回续跑提示：%+v", res)
	}
	if !strings.Contains(res.Send, "继续上次中断的任务") {
		t.Fatalf("resume 提示内容异常：%s", res.Send)
	}
}

func TestSlashToleratesDuplicateLeadingSlash(t *testing.T) {
	b := &Backend{workDir: t.TempDir()}
	res := b.slash("//help")
	if !res.Handled || !strings.Contains(res.Text, "可用命令") {
		t.Fatalf("//help 应按 /help 处理：%+v", res)
	}
}

func TestSlashListNameHasSingleSlash(t *testing.T) {
	b := &Backend{workDir: t.TempDir()}
	for _, it := range b.slashList() {
		name, _ := it["name"].(string)
		if !strings.HasPrefix(name, "/") || strings.HasPrefix(name, "//") {
			t.Fatalf("命令名前导斜杠不规范：%q", name)
		}
	}
}

func TestSlashTheme(t *testing.T) {
	b := &Backend{workDir: t.TempDir()}
	res := b.slash("/theme")
	if !res.Handled || res.Action != "settings:look" {
		t.Fatalf("/theme 无参应跳转外观设置：%+v", res)
	}
	res = b.slash("/theme 复古绿终端")
	if !res.Handled || res.Send != "" || !strings.Contains(res.Text, "模型尚未配置") {
		t.Fatalf("/theme 无引擎应提示配置模型：%+v", res)
	}
	b.eng = &agent.Engine{}
	res = b.slash("/theme 复古绿终端")
	if !res.Handled || !strings.Contains(res.Send, "theme_save") || !strings.Contains(res.Send, "复古绿终端") {
		t.Fatalf("/theme 带描述应展开 AI 生成提示：%+v", res)
	}
}

func TestSlashPlanTogglesPlanModeAcrossEngines(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	eng := &agent.Engine{}
	rtEng := &agent.Engine{}
	b := &Backend{
		cfg:     cfg,
		workDir: t.TempDir(),
		store:   &sessionStore{dir: t.TempDir()},
		eng:     eng,
		runtimes: map[string]*sessionRuntime{
			"other": {eng: rtEng, rec: &sessionRecord{ID: "other"}},
		},
	}
	res := b.slash("/plan")
	if !res.Handled || res.Action != "perm:plan" || !strings.Contains(res.Text, "只读计划模式") {
		t.Fatalf("/plan 进入计划模式返回异常：%+v", res)
	}
	if cfg.PermMode != "plan" || !eng.PlanMode || eng.Policy == nil || eng.Policy.Mode != policy.PermPlan {
		t.Fatalf("当前引擎未进入计划模式：mode=%s plan=%v policy=%+v", cfg.PermMode, eng.PlanMode, eng.Policy)
	}
	if !rtEng.PlanMode || rtEng.Policy == nil || rtEng.Policy.Mode != policy.PermPlan {
		t.Fatalf("其它会话运行时引擎未同步计划模式：plan=%v policy=%+v", rtEng.PlanMode, rtEng.Policy)
	}

	// 再次输入 /plan 应退出计划模式。
	res = b.slash("/plan")
	if res.Action != "perm:ask" || !strings.Contains(res.Text, "已退出计划模式") {
		t.Fatalf("/plan 退出返回异常：%+v", res)
	}
	if cfg.PermMode != "ask" || eng.PlanMode || rtEng.PlanMode {
		t.Fatalf("退出计划模式未同步：mode=%s eng=%v rt=%v", cfg.PermMode, eng.PlanMode, rtEng.PlanMode)
	}
	if eng.Policy == nil || eng.Policy.Mode != policy.PermAsk {
		t.Fatalf("退出后策略未恢复 ask：%+v", eng.Policy)
	}

	// /plan on / /plan off 显式指定。
	res = b.slash("/plan on")
	if res.Action != "perm:plan" || !eng.PlanMode {
		t.Fatalf("/plan on 异常：%+v plan=%v", res, eng.PlanMode)
	}
	res = b.slash("/plan off")
	if res.Action != "perm:ask" || eng.PlanMode {
		t.Fatalf("/plan off 异常：%+v plan=%v", res, eng.PlanMode)
	}
}

func TestSlashUndoRestoresSessionSnapshot(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(f, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	session.SetCurrentConv("undo-slash")
	if err := session.SnapshotFile(f); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &Backend{session: &sessionRecord{ID: "undo-slash"}}
	res := b.slash("/undo")
	if !res.Handled || !strings.Contains(res.Text, "已撤销") {
		t.Fatalf("/undo 返回异常：%+v", res)
	}
	data, _ := os.ReadFile(f)
	if string(data) != "v1" {
		t.Fatalf("/undo 未恢复文件内容：%q", string(data))
	}
	// 没有快照时给出明确失败信息，而不是“未支持的斜杠命令”。
	res = b.slash("/undo")
	if !strings.Contains(res.Text, "撤销失败") {
		t.Fatalf("无快照时 /undo 应明确报错：%+v", res)
	}
}

func TestSlashCompactUsesEngineAndPersists(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		content, _ := json.Marshal("摘要：已整理早期对话")
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s},\"finish_reason\":null}]}\n\n", content)
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	eng := agent.New(llm.New(srv.URL, "k", "m", 5*time.Second), "m", dir)
	eng.VerifyMode = "off"
	msgs := make([]llm.Message, 0, 14)
	for i := 0; i < 7; i++ {
		msgs = append(msgs, llm.Message{Role: "user", Content: fmt.Sprintf("q%d", i)})
		msgs = append(msgs, llm.Message{Role: "assistant", Content: fmt.Sprintf("a%d", i)})
	}
	eng.LoadHistory(msgs)
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{ID: "compact-slash", Title: "压缩", Messages: msgs}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: cfg, workDir: dir, store: store, session: rec, eng: eng}
	res := b.slash("/compact")
	if !res.Handled || !strings.Contains(res.Text, "已压缩") {
		t.Fatalf("/compact 返回异常：%+v", res)
	}
	hist := eng.History()
	if len(hist) != 10 {
		t.Fatalf("压缩后引擎历史条数 = %d，期望 10", len(hist))
	}
	loaded, err := store.load("compact-slash")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 10 || !strings.Contains(loaded.Messages[0].Content, "已压缩为以下摘要") {
		t.Fatalf("压缩结果未落盘：%+v", loaded.Messages)
	}
}

func TestSlashGoalValidationAndEmptyLookback(t *testing.T) {
	b := &Backend{}
	if res := b.slash("/goal 整理"); !strings.Contains(res.Text, "尚未配置") {
		t.Fatalf("未配置模型时 /goal 应提示未配置：%+v", res)
	}
	eng := agent.New(nil, "m", t.TempDir())
	b = &Backend{cfg: core.DefaultConfig(), eng: eng}
	if res := b.slash("/goal"); !strings.Contains(res.Text, "还没有目标收敛记录") {
		t.Fatalf("空回看提示异常：%+v", res)
	}
}

func TestSlashGoalStartsBackgroundConvergence(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 1<<20)
		n, _ := r.Body.Read(body)
		reqText := string(body[:n])
		resp := "步骤完成"
		if strings.Contains(reqText, "任务规划器") {
			resp = `["执行一步"]`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		content, _ := json.Marshal(resp)
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s},\"finish_reason\":null}]}\n\n", content)
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2,\"total_tokens\":7}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	cfg.PermMode = "auto"
	cfg.VerifyMode = "off"
	eng := agent.New(llm.New(srv.URL, "k", "m", 5*time.Second), "m", dir)
	eng.VerifyMode = "off"
	eng.Policy = policy.NewPolicy("auto", nil, nil, nil, nil)
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}, session: &sessionRecord{ID: "goal-slash", Title: "目标"}, eng: eng}
	res := b.slash("/goal 整理代码")
	if !res.Handled || res.Action != "goal" || !strings.Contains(res.Text, "已启动目标收敛") {
		t.Fatalf("/goal 返回异常：%+v", res)
	}
	deadline := time.Now().Add(10 * time.Second)
	for eng.Running() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if eng.Running() {
		t.Fatal("目标收敛未在超时内结束")
	}
	joined := strings.Join(messageTexts(eng.History()), "|")
	if !strings.Contains(joined, "【目标收敛】整理代码") {
		t.Fatalf("目标收敛结果未写入会话：%s", joined)
	}
	rep := eng.LastGoal()
	if rep == nil || !rep.Achieved() {
		t.Fatalf("目标收敛未达成：%+v", rep)
	}
	if res2 := b.slash("/goal"); !strings.Contains(res2.Text, "最近一次目标收敛") {
		t.Fatalf("/goal 回看结果异常：%+v", res2)
	}
}
