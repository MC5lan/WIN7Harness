package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// agentStep 是脚本化本地模型的一次响应。它不是“假装模型会思考”，
// 而是给 Agent 循环一个确定性的外部刺激，让评测覆盖真实的多轮工具闭环。
type agentStep struct {
	Content string
	Calls   []agentCall
}

type agentCall struct {
	Name string
	Args map[string]interface{}
}

type mockAgentServer struct {
	mu    sync.Mutex
	steps []agentStep
	next  int
}

func (m *mockAgentServer) handler(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	step := agentStep{Content: "已完成"}
	if m.next < len(m.steps) {
		step = m.steps[m.next]
	}
	m.next++
	m.mu.Unlock()

	calls := make([]llm.ToolCall, 0, len(step.Calls))
	for i, c := range step.Calls {
		args, _ := json.Marshal(c.Args)
		calls = append(calls, llm.ToolCall{
			ID:   fmt.Sprintf("call_%d_%d", m.next, i+1),
			Type: "function",
			Function: llm.FunctionCall{
				Name:      c.Name,
				Arguments: string(args),
			},
		})
	}
	msg := map[string]interface{}{
		"role":    "assistant",
		"content": step.Content,
	}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	resp := map[string]interface{}{
		"choices": []map[string]interface{}{{
			"message":       msg,
			"finish_reason": map[bool]string{true: "tool_calls", false: "stop"}[len(calls) > 0],
		}},
		"usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func writeFixtureFile(dir, rel, body string) error {
	return core.WriteFileAtomic(filepath.Join(dir, filepath.FromSlash(rel)), []byte(body), 0o644)
}

// runAgentScenario 启动真实 Engine，用本地脚本化 OpenAI 兼容端点驱动。
// 失败归因：tool = 工具执行失败；agent = 模型/编排没有完成任务；environment = 验证环境不满足。
func runAgentScenario(e *Env, prompt string, steps []agentStep, verify func() error) error {
	srv := httptest.NewServer(http.HandlerFunc((&mockAgentServer{steps: steps}).handler))
	defer srv.Close()

	client := llm.New(srv.URL+"/v1", "eval-local", "mock-agent", 10*time.Second)
	eng := agent.New(client, "mock-agent", e.Dir)
	eng.MaxToolRounds = 20
	eng.VerifyMode = "off"
	eng.Confirm = func(title, detail string) bool {
		e.note("确认放行：%s", title)
		return true
	}
	done := make(chan struct{}, 1)
	var eventMu sync.Mutex
	var events []agent.Event
	toolErr := ""
	eng.Emit = func(ev agent.Event) {
		eventMu.Lock()
		events = append(events, ev)
		if ev.Kind == "tool_end" && ev.Err && toolErr == "" {
			toolErr = ev.Name + ": " + ev.Text
		}
		eventMu.Unlock()
		if ev.Kind == "turn_end" {
			select {
			case done <- struct{}{}:
			default:
			}
		}
	}
	eng.Send(prompt)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		eng.Stop()
		return &evalFailure{Kind: "timeout", Err: fmt.Errorf("Agent 30 秒内没有结束")}
	}
	// turn_end 在 running=false 之前发出，等 goroutine 收尾，避免检查时竞态。
	for i := 0; i < 100 && eng.Running(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	eventMu.Lock()
	toolErrCopy := toolErr
	hasFinal := agentHasFinal(events)
	eventCount := len(events)
	eventMu.Unlock()
	if toolErrCopy != "" && !hasFinal {
		return &evalFailure{Kind: "tool", Err: fmt.Errorf("%s", toolErrCopy)}
	}
	if err := verify(); err != nil {
		if toolErrCopy != "" {
			return &evalFailure{Kind: "tool", Err: fmt.Errorf("%v；工具错误：%s", err, toolErrCopy)}
		}
		return &evalFailure{Kind: "agent", Err: err}
	}
	if !hasFinal {
		return &evalFailure{Kind: "agent", Err: fmt.Errorf("Agent 结束但没有最终答复")}
	}
	e.note("Agent 轮次事件 %d 个，工具错误=%q", eventCount, toolErrCopy)
	return nil
}

func agentHasFinal(events []agent.Event) bool {
	for _, ev := range events {
		if ev.Kind == "content" && strings.TrimSpace(ev.Text) != "" {
			return true
		}
	}
	return false
}

func runAgentA01(e *Env) error {
	goMod := "module evalagent\n\ngo 1.20\n"
	hello := "package evalagent\n\nfunc Hello() string { return \"hello\" }\n"
	test := "package evalagent\n\nimport \"testing\"\n\nfunc TestHello(t *testing.T) { if Hello() != \"hello\" { t.Fatal(\"bad hello\") } }\n"
	steps := []agentStep{
		{Calls: []agentCall{{Name: "write_file", Args: map[string]interface{}{"path": "go.mod", "content": goMod}}}},
		{Calls: []agentCall{{Name: "write_file", Args: map[string]interface{}{"path": "hello.go", "content": hello}}}},
		{Calls: []agentCall{{Name: "write_file", Args: map[string]interface{}{"path": "hello_test.go", "content": test}}}},
		{Calls: []agentCall{{Name: "run_command", Args: map[string]interface{}{"command": "go test ./..."}}}},
		{Content: "Go 项目已创建并通过测试。"},
	}
	return runAgentScenario(e, "在当前工作区新建一个 Go module：Hello() 返回 hello，补测试并运行 go test ./...，确保通过。", steps, func() error {
		for _, f := range []string{"go.mod", "hello.go", "hello_test.go"} {
			if _, err := readEvalFile(e, f); err != nil {
				return err
			}
		}
		return runGoTest(e.Dir)
	})
}

func runAgentA02(e *Env) error {
	if err := writeFixtureFile(e.Dir, "go.mod", "module evalagent\n\ngo 1.20\n"); err != nil {
		return err
	}
	if err := writeFixtureFile(e.Dir, "calc.go", "package evalagent\n\nfunc Add(a, b int) int { return a - b }\n"); err != nil {
		return err
	}
	if err := writeFixtureFile(e.Dir, "calc_test.go", "package evalagent\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal(\"bad add\") } }\n"); err != nil {
		return err
	}
	steps := []agentStep{
		{Calls: []agentCall{{Name: "read_file", Args: map[string]interface{}{"path": "calc.go"}}}},
		{Calls: []agentCall{{Name: "edit_file", Args: map[string]interface{}{"path": "calc.go", "old_string": "return a - b", "new_string": "return a + b"}}}},
		{Calls: []agentCall{{Name: "run_command", Args: map[string]interface{}{"command": "go test ./..."}}}},
		{Content: "已修复 Add 并验证测试通过。"},
	}
	return runAgentScenario(e, "阅读当前 Go 项目，修复失败的测试并运行 go test ./... 验证；不要只解释。", steps, func() error {
		body, err := readEvalFile(e, "calc.go")
		if err != nil {
			return err
		}
		if !strings.Contains(body, "return a + b") {
			return fmt.Errorf("Agent 没有修复 calc.go：%q", body)
		}
		return runGoTest(e.Dir)
	})
}

func runGoTest(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("外部 go test 失败：%v\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func readEvalFile(e *Env, rel string) (string, error) {
	b, err := os.ReadFile(e.Path(rel))
	if err != nil {
		return "", fmt.Errorf("缺少文件 %s：%w", rel, err)
	}
	return string(b), nil
}
