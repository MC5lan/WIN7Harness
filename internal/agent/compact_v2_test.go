package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"win7harness/internal/llm"
)

func TestStablePromptHashIgnoresDynamicSections(t *testing.T) {
	base := PromptPlan{Sections: []PromptSection{
		{ID: "core", body: "core", Stable: true},
		{ID: "project", body: "project", Stable: true},
		{ID: "dynamic", body: "date=2026-11-30", Stable: false},
	}}
	same := base
	same.Sections = append([]PromptSection(nil), base.Sections...)
	same.Sections[2].body = "date=2026-12-01"
	if stablePromptHash(base) != stablePromptHash(same) {
		t.Fatal("动态段变化不应改变稳定前缀签名")
	}
	changed := base
	changed.Sections = append([]PromptSection(nil), base.Sections...)
	changed.Sections[0].body = "core-v2"
	if stablePromptHash(base) == stablePromptHash(changed) {
		t.Fatal("稳定段变化必须改变签名")
	}
}

func TestPromptPrefixInfoCountsRealChanges(t *testing.T) {
	e := New(nil, "test", t.TempDir())
	e.buildPromptPlan()
	h1, breaks := e.PromptPrefixInfo()
	if h1 == "" || breaks != 0 {
		t.Fatalf("首次构建应有签名且无 break: hash=%q breaks=%d", h1, breaks)
	}
	e.buildPromptPlan()
	h2, breaks := e.PromptPrefixInfo()
	if h2 != h1 || breaks != 0 {
		t.Fatalf("相同输入不应变化: %q -> %q breaks=%d", h1, h2, breaks)
	}
	e.UserInstructions = "新的用户指令"
	e.buildPromptPlan()
	h3, breaks := e.PromptPrefixInfo()
	if h3 == h1 || breaks != 1 {
		t.Fatalf("用户指令变化应计一次: hash=%q breaks=%d", h3, breaks)
	}
	// minimal 计划故意省略稳定段，不能算缓存前缀破坏。
	e.buildPromptPlanWith(true)
	if _, breaks = e.PromptPrefixInfo(); breaks != 1 {
		t.Fatalf("minimal 计划不应增加 break: %d", breaks)
	}
}

func TestTokenCalibrationSmoothsAndClamps(t *testing.T) {
	e := New(nil, "test", t.TempDir())
	msgs := []llm.Message{{Role: "user", Content: "hello world"}}
	est := estimateMessagesTokens(msgs) + e.ToolDefsTokens()
	if est <= 0 {
		t.Fatal("估算应大于 0")
	}
	e.tokenBias = 1.0
	e.calibratePromptTokens(msgs, llm.Usage{PromptTokens: est * 2})
	bias, samples := e.TokenCalibration()
	if samples != 1 || bias < 1.25 || bias > 1.35 {
		t.Fatalf("平滑后的 bias = %.3f samples=%d，期望约 1.3", bias, samples)
	}
	if got := e.calibratedTokens(10); got < 12 || got > 14 {
		t.Fatalf("calibratedTokens(10) = %d", got)
	}
}

func TestTokenBiasResets(t *testing.T) {
	e := New(nil, "test", t.TempDir())
	e.tokenBias, e.tokenSamples = 1.5, 3
	e.Reset()
	if bias, samples := e.TokenCalibration(); bias != 1 || samples != 0 {
		t.Fatalf("Reset 后应回到未校准: %.2f/%d", bias, samples)
	}
}

func TestCompactFailureKeepsHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"upstream says no"}}`)
	}))
	defer srv.Close()

	e := New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", t.TempDir())
	var msgs []llm.Message
	for i := 0; i < 12; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, llm.Message{Role: role, Content: fmt.Sprintf("重要上下文 %d：路径 internal/fix.go", i)})
	}
	e.Messages = msgs
	before := e.History()

	if _, err := e.Compact(context.Background()); err == nil {
		t.Fatal("摘要失败应返回错误")
	}
	after := e.History()
	if len(after) != len(before) {
		t.Fatalf("摘要失败后历史被改动：before=%d after=%d", len(before), len(after))
	}
	for i := range before {
		if after[i].Content != before[i].Content {
			t.Fatalf("摘要失败后第 %d 条内容被改动", i)
		}
	}
}

func TestCompactIncludesDeterministicFacts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"模型摘要"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	e := New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", t.TempDir())
	var msgs []llm.Message
	msgs = append(msgs, llm.Message{Role: "user", Content: "修好构建"})
	msgs = append(msgs, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
		{ID: "c1", Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"internal/fix.go","content":"x"}`}},
	}})
	msgs = append(msgs, llm.Message{Role: "tool", Name: "run_command", Content: "错误：build failed"})
	for i := 0; i < 9; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, llm.Message{Role: role, Content: fmt.Sprintf("m%d", i)})
	}
	e.Messages = msgs
	if _, err := e.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.Messages) == 0 || e.Messages[0].Role != "user" {
		t.Fatalf("压缩后首条应为摘要: %+v", e.Messages)
	}
	got := e.Messages[0].Content
	for _, want := range []string{"模型摘要", "本地提取的确定性事实", "internal/fix.go", "build failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("压缩摘要缺少 %q:\n%s", want, got)
		}
	}
}
