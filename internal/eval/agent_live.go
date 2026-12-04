package eval

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// modelConfigSkip 只有显式 -model 时才会被调用；避免在默认/CI 评测里
// 触碰用户本机配置或发起真实扣费请求。
func modelConfigSkip() string {
	cfg := core.Load()
	p := cfg.Provider()
	if strings.TrimSpace(p.BaseURL) == "" {
		return "未配置模型 Base URL，跳过真实模型用例"
	}
	if strings.TrimSpace(p.APIKey) == "" && !p.NoAuth && !p.Local {
		return "未配置 API Key，跳过真实模型用例"
	}
	return ""
}

// runAgentA03 使用用户当前配置的模型驱动真实 Agent。
// 这不是 CI 基线：需要显式 -model，并会产生真实 token 费用。
func runAgentA03(e *Env) error {
	cfg := core.Load()
	p := cfg.Provider()
	model := core.NormalizeModelID(p.BaseURL, strings.TrimSpace(p.Model))
	if model == "" && len(p.Models) > 0 {
		model = core.NormalizeModelID(p.BaseURL, strings.TrimSpace(p.Models[0]))
	}
	if model == "" {
		model = "eval-live"
	}
	client := llm.New(p.BaseURL, p.APIKey, model, 120*time.Second)
	eng := agent.New(client, model, e.Dir)
	eng.MaxToolRounds = 12
	eng.VerifyMode = "off"
	eng.Confirm = func(title, detail string) bool {
		e.note("放行：%s", title)
		return true
	}
	done := make(chan struct{}, 1)
	var mu sync.Mutex
	modelErr := ""
	hasContent := false
	eng.Emit = func(ev agent.Event) {
		mu.Lock()
		if ev.Kind == "error" && modelErr == "" {
			modelErr = ev.Text
		}
		if ev.Kind == "content" && strings.TrimSpace(ev.Text) != "" {
			hasContent = true
		}
		mu.Unlock()
		if ev.Kind == "turn_end" {
			select {
			case done <- struct{}{}:
			default:
			}
		}
	}
	eng.Send("在当前工作区新建 Go module：实现 Hello() 返回 hello，补上单元测试，运行 go test ./... 并确保通过。")
	select {
	case <-done:
	case <-time.After(150 * time.Second):
		eng.Stop()
		return &evalFailure{Kind: "timeout", Err: fmt.Errorf("真实模型 150 秒内没有结束")}
	}
	for i := 0; i < 100 && eng.Running(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	errText, answered := modelErr, hasContent
	mu.Unlock()
	if errText != "" {
		return &evalFailure{Kind: "agent", Err: fmt.Errorf("模型报告错误：%s", errText)}
	}
	if err := runGoTest(e.Dir); err != nil {
		return &evalFailure{Kind: "agent", Err: err}
	}
	if _, err := readEvalFile(e, "hello.go"); err != nil {
		return &evalFailure{Kind: "agent", Err: err}
	}
	if !answered {
		return &evalFailure{Kind: "agent", Err: fmt.Errorf("模型没有返回最终答复")}
	}
	e.note("真实模型用例通过，model=%s", model)
	return nil
}
