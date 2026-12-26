package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"win7harness/internal/llm"
)

// OPT-003 固定上下文 fixture：不访问网络，专门测发送前的上下文/工具预算路径。
func opt003ContextFixture(window, turns int) *Engine {
	e := &Engine{WorkDir: "C:\\opt003-fixture", ContextWindow: window}
	for i := 0; i < turns; i++ {
		e.Messages = append(e.Messages,
			llm.Message{Role: "user", Content: fmt.Sprintf("第 %d 轮用户任务：%s", i, strings.Repeat("保留路径和约束。", 20))},
			llm.Message{Role: "assistant", Content: fmt.Sprintf("第 %d 轮结果：%s", i, strings.Repeat("已完成检查。", 20))},
		)
	}
	return e
}

func BenchmarkBuildContextOPT003(b *testing.B) {
	for _, turns := range []int{8, 40, 160} {
		b.Run(fmt.Sprintf("turns_%d", turns), func(b *testing.B) {
			e := opt003ContextFixture(128000, turns)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = e.buildContext()
			}
		})
	}
}

func BenchmarkBuildContextSmallWindowOPT003(b *testing.B) {
	for _, turns := range []int{8, 40, 160} {
		b.Run(fmt.Sprintf("turns_%d", turns), func(b *testing.B) {
			e := opt003ContextFixture(8000, turns)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = e.buildContext()
			}
		})
	}
}

func BenchmarkContextPiecesOPT003(b *testing.B) {
	e := opt003ContextFixture(8000, 160)
	b.Run("buildPromptPlan", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = e.buildPromptPlan()
		}
	})
	b.Run("toolDefsTokens", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = e.ToolDefsTokens()
		}
	})
	b.Run("estimateHistory", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = estimateMessagesTokens(e.Messages)
		}
	})
}

func TestOPT003OutputBudgetIncludesTools(t *testing.T) {
	e := opt003ContextFixture(8000, 160)
	got := e.buildContext()
	var total int
	for i := range got {
		total += estimateMessageTokens(&got[i])
	}
	total += e.ToolDefsTokens()
	maxOut := e.maxOutputTokens()
	if available := e.contextWindow() - total - 128; maxOut > available {
		maxOut = available
	}
	t.Logf("msgs=%d input=%d prompt=%d limit=%d defs=%d profile=%s max_out=%d", len(got), total, e.PromptTokens(), e.contextTokenLimit(), len(e.toolDefsForTurn()), e.effectiveToolProfile(), maxOut)
	if total+maxOut+128 > e.contextWindow() {
		t.Fatalf("context plus tool definitions plus output exceeds window: %d + %d + 128 > %d", total, maxOut, e.contextWindow())
	}
	if maxOut >= e.maxOutputTokens() {
		t.Fatalf("oversized input should reduce output cap: got=%d base=%d", maxOut, e.maxOutputTokens())
	}
}

func TestOPT003RejectsInputThatCannotFitWindowBeforeHTTP(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer srv.Close()
	e := New(llm.New(srv.URL, "", "fixture", 2e9), "fixture", t.TempDir())
	e.ContextWindow = 1024
	res := e.callModelTurn(context.Background(), []llm.Message{{Role: "user", Content: "hello"}})
	if res.err == nil || !strings.Contains(res.err.Error(), "上下文超出模型窗口") {
		t.Fatalf("expected diagnostic over-window error, got %v", res.err)
	}
	if requests != 0 {
		t.Fatalf("over-window request must not reach HTTP server: %d", requests)
	}
}

func TestOPT003CompactDecisionAccountsForFixedPrompt(t *testing.T) {
	e := opt003ContextFixture(8000, 6)
	if !e.compactNeeded() {
		t.Fatal("history plus fixed prompt/tool definitions should trigger compact")
	}
	e.Messages = e.Messages[:2]
	if e.compactNeeded() {
		t.Fatal("short history must not repeatedly enter compact state")
	}
}

func TestOPT003NormalWindowKeepsConfiguredOutputCap(t *testing.T) {
	e := opt003ContextFixture(128000, 1)
	input := e.calibratedTokens(estimateMessagesTokens(e.Messages) + e.ToolDefsTokens())
	got := e.maxOutputTokens()
	if available := e.contextWindow() - input - 128; got > available {
		got = available
	}
	if want := e.maxOutputTokens(); got != want {
		t.Fatalf("normal window changed configured output cap: got=%d want=%d", got, want)
	}
}
