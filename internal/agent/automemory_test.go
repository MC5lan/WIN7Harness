package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestBuildAutoMemoryTranscript(t *testing.T) {
	msgs := []llm.Message{
		{Role: "system", Content: "系统提示"},
		{Role: "user", Content: "请帮我记住：这个项目部署用 deploy.sh"},
		{Role: "assistant", Content: "好的", Reasoning: "思考内容", ToolCalls: []llm.ToolCall{{
			ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a"}`},
		}}},
		{Role: "tool", ToolCallID: "c1", Content: "很长的工具输出不应该进摘要"},
		{Role: "assistant", Content: "已确认部署脚本是 deploy.sh，并且会先跑测试再发布到服务器，后续会话可以沿用这个约定。"},
		{Role: "user", Content: "隐藏消息", Hidden: true},
	}
	got, ok := buildAutoMemoryTranscript(msgs)
	if !ok {
		t.Fatal("transcript should be accepted")
	}
	for _, want := range []string{"用户：请帮我记住", "助手：好的", "已确认部署脚本是 deploy.sh"} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript missing %q: %s", want, got)
		}
	}
	for _, bad := range []string{"系统提示", "思考内容", "工具输出", "隐藏消息"} {
		if strings.Contains(got, bad) {
			t.Fatalf("transcript should exclude %q: %s", bad, got)
		}
	}
	if strings.Index(got, "用户：请帮我记住") > strings.Index(got, "助手：好的") {
		t.Fatalf("transcript should keep chronological order: %s", got)
	}

	if _, ok := buildAutoMemoryTranscript([]llm.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "ok"}}); ok {
		t.Fatal("trivial short conversation should be skipped")
	}
	if _, ok := buildAutoMemoryTranscript([]llm.Message{{Role: "user", Content: strings.Repeat("长", 200)}}); ok {
		t.Fatal("transcript without assistant message should be skipped")
	}
}

func TestParseAutoMemoryCandidates(t *testing.T) {
	raw := "```json\n[" +
		`{"scope":"user","tag":"pref","text":"回答先给结论"},` +
		`{"scope":"project","tag":"build","text":"构建用 go build ./...","replace_id":"abc-1"},` +
		`{"scope":"user","tag":"","text":""},` +
		`{"scope":"user","tag":"pref","text":"` + strings.Repeat("长", 450) + `"},` +
		`{"scope":"user","tag":"pref","text":"第四条应被截断"}` +
		"]\n```"
	cands := parseAutoMemoryCandidates(raw)
	if len(cands) != 3 {
		t.Fatalf("candidates len = %d: %+v", len(cands), cands)
	}
	if cands[0].Scope != "user" || cands[0].Tag != "pref" || cands[0].Text != "回答先给结论" {
		t.Fatalf("cands[0] = %+v", cands[0])
	}
	if cands[1].ReplaceID != "abc-1" || cands[1].Text != "构建用 go build ./..." {
		t.Fatalf("cands[1] = %+v", cands[1])
	}
	if len([]rune(cands[2].Text)) != autoMemoryPerTextMax {
		t.Fatalf("overlong candidate should be clipped to %d runes, got %d", autoMemoryPerTextMax, len([]rune(cands[2].Text)))
	}
	if got := parseAutoMemoryCandidates("没有 JSON"); len(got) != 0 {
		t.Fatalf("non-json should yield nil: %+v", got)
	}
	if got := parseAutoMemoryCandidates("[broken"); len(got) != 0 {
		t.Fatalf("broken json should yield nil: %+v", got)
	}
}

func TestDynamicRecallInPromptTail(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	work := t.TempDir()
	oldText := "部署脚本用 deploy.sh 发布到服务器，并执行 systemctl restart app"
	if _, err := core.AppendUserMemory("deploy", oldText); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if _, err := core.AppendUserMemory("note", fmt.Sprintf("填充笔记 %d：记录一个较新的普通事实", i)); err != nil {
			t.Fatal(err)
		}
	}
	plan := buildPromptPlan(work, PromptOptions{ContextWindow: 128000, Query: "部署脚本怎么发布"})
	if strings.Contains(plan.StableText(), oldText) {
		t.Fatal("test setup error: old memory should be outside stable digest")
	}
	if !strings.Contains(plan.DynamicText(), "可能相关的长期记忆") || !strings.Contains(plan.DynamicText(), oldText) {
		t.Fatalf("dynamic recall missing from prompt tail: %s", plan.DynamicText())
	}
	empty := buildPromptPlan(work, PromptOptions{ContextWindow: 128000})
	if strings.Contains(empty.DynamicText(), "可能相关的长期记忆") {
		t.Fatal("empty query should not add dynamic recall block")
	}
}

func TestAutoMemoryExtractAppliesCandidatesAndDedupes(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	work := t.TempDir()
	if _, err := core.AppendUserMemory("pref", "回答先给结论"); err != nil {
		t.Fatal(err)
	}
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&req)
		b, _ := json.Marshal(req)
		gotBody = string(b)
		// 非流式 JSON 响应，客户端会自动识别并解析。
		w.Header().Set("Content-Type", "application/json")
		content := `[{"scope":"user","tag":"pref","text":"回答先给结论"},` +
			`{"scope":"user","tag":"pref","text":"回答先给结论，代码示例使用中文注释"},` +
			`{"scope":"project","tag":"env","text":"常用工具链是 Go 1.20.14 和 Git"}]`
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]interface{}{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"prompt_tokens": 20, "completion_tokens": 10, "total_tokens": 30},
		})
	}))
	defer srv.Close()

	client := llm.New(srv.URL+"/v1", "k", "test-model", 5*time.Second)
	client.MaxRetries = -1
	e := New(client, "test-model", work)
	e.runAutoMemoryExtract("用户：请记住回答先给结论，代码示例用中文注释。\n助手：好的，我已经记住，后续会按这个约定回答，并在代码示例里使用中文注释。")

	if !strings.Contains(gotBody, "对话摘录") || !strings.Contains(gotBody, "回答先给结论") {
		t.Fatalf("extraction request missing transcript/existing memories: %s", gotBody)
	}
	user := core.LoadUserMemory()
	if len(user) != 1 || user[0].Text != "回答先给结论，代码示例使用中文注释" {
		t.Fatalf("user memory after merge = %+v", user)
	}
	project := core.LoadMemory(work)
	if len(project) != 1 || project[0].Text != "常用工具链是 Go 1.20.14 和 Git" {
		t.Fatalf("project memory after extract = %+v", project)
	}
	if in, out, _ := e.Usage(); in != 20 || out != 10 {
		t.Fatalf("auto memory usage should be counted: in=%d out=%d", in, out)
	}
}

func TestAutoMemoryEnabledSwitchAndDebounce(t *testing.T) {
	oldCfg := core.Get()
	defer core.PublishConfig(oldCfg)
	oldDelay := autoMemoryIdleDelay
	autoMemoryIdleDelay = 30 * time.Millisecond
	defer func() { autoMemoryIdleDelay = oldDelay }()

	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	work := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]interface{}{
				"role": "assistant", "content": `[{"scope":"user","tag":"pref","text":"自动沉淀测试偏好"}]`,
			}}},
		})
	}))
	defer srv.Close()
	client := llm.New(srv.URL+"/v1", "k", "m", 5*time.Second)
	client.MaxRetries = -1
	e := New(client, "m", work)
	e.Messages = []llm.Message{
		{Role: "user", Content: strings.Repeat("以后回答请先给结论并保持简洁，这是一个需要长期记住的偏好。", 4)},
		{Role: "assistant", Content: strings.Repeat("好的，我已经记住这个长期偏好，后续对话都会先给结论并保持简洁。", 4)},
	}

	cfg := oldCfg.Clone()
	cfg.MemoryAutoSummary = false
	core.PublishConfig(cfg)
	if e.autoMemoryEnabled() {
		t.Fatal("auto memory should be disabled by default")
	}
	e.scheduleAutoMemory()
	time.Sleep(120 * time.Millisecond)
	if len(core.LoadUserMemory()) != 0 {
		t.Fatalf("disabled auto memory should not write: %+v", core.LoadUserMemory())
	}

	cfg.MemoryAutoSummary = true
	core.PublishConfig(cfg)
	if !e.autoMemoryEnabled() {
		t.Fatal("auto memory should be enabled via config")
	}
	e.scheduleAutoMemory()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(core.LoadUserMemory()) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	user := core.LoadUserMemory()
	if len(user) != 1 || user[0].Text != "自动沉淀测试偏好" {
		t.Fatalf("auto memory not saved: %+v", user)
	}

	// 取消定时器后不应再触发。
	if err := core.ClearMemories(core.MemoryScopeUser, ""); err != nil {
		t.Fatal(err)
	}
	autoMemoryIdleDelay = 80 * time.Millisecond
	e.scheduleAutoMemory()
	e.cancelAutoMemory()
	time.Sleep(180 * time.Millisecond)
	if len(core.LoadUserMemory()) != 0 {
		t.Fatalf("cancelled auto memory should not write: %+v", core.LoadUserMemory())
	}

	// 子代理不自动沉淀。
	e.depth = 1
	if e.autoMemoryEnabled() {
		t.Fatal("subagent should not auto-summarize memory")
	}
}
