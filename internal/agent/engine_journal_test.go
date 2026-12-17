package agent

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/llm"
)

// 真实走一遍引擎循环：第一轮工具调用 -> 第二轮模型收尾。
// 第二轮故意卡住，好在“工具已执行、turn 未结束”的窗口里检查日志。
func TestEngineLoopWritesTurnLog(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var once sync.Once
	second := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		// 用请求体里的 tool 结果判断是第几轮：有 tool 消息就是第二轮。
		buf, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		isSecond := strings.Contains(string(buf), `"role":"tool"`)
		if !isSecond {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"a.txt\"}"}}]},"finish_reason":null}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		once.Do(func() { close(second) })
		<-release
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	// 先放行 handler 再 Close：断言失败时 Close 不会等一个永远不返回的连接。
	defer func() { releaseNow(); srv.Close() }()

	logDir := filepath.Join(dir, "sessions")
	e := New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", dir)
	e.TurnLogDir = logDir
	e.SetSessionID("itest")
	e.Send("read a.txt")

	select {
	case <-second:
	case <-time.After(10 * time.Second):
		t.Fatal("引擎没有进入第二轮模型调用")
	}

	data, err := LoadTurnLog(logDir, "itest")
	if err != nil {
		t.Fatalf("读取轮次日志失败: %v", err)
	}
	var kinds []string
	var toolOut string
	for _, ev := range data.Events {
		// phase 是状态机事件，reasoning 是思考摘要，都不参与消息顺序断言。
		if ev.Kind == turnEventPhase || ev.Kind == turnEventReasoning {
			continue
		}
		kinds = append(kinds, ev.Kind)
		if ev.Kind == turnEventToolResult && ev.Message != nil {
			toolOut = ev.Message.Content
		}
	}
	want := []string{turnEventStart, turnEventMessage, turnEventToolCall, turnEventToolResult}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("事件顺序 = %v，期望 %v", kinds, want)
	}
	if !strings.Contains(toolOut, "hello") {
		t.Fatalf("tool 结果未落盘: %q", toolOut)
	}

	releaseNow()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !e.Running() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e.Running() {
		t.Fatal("引擎在第二轮结束后仍在运行")
	}
	// 正常收尾应删除日志。
	if _, err := os.Stat(filepath.Join(logDir, "itest.turn.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("正常收尾后日志应删除，stat err=%v", err)
	}
}
