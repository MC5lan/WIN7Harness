package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/core"
)

// TestMCPHelperProcess 是测试用的最小 MCP stdio 服务（通过测试二进制自身启动）。
// 父测试设置 GO_WANT_MCP_HELPER=1 后才会进入协议循环；结束时直接 os.Exit，避免测试框架往 stdout 打输出。
func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_HELPER") != "1" {
		return
	}
	initDelay := time.Duration(0)
	if v, err := strconv.Atoi(os.Getenv("MCP_HELPER_INIT_DELAY_MS")); err == nil && v > 0 {
		initDelay = time.Duration(v) * time.Millisecond
	}
	logPath := os.Getenv("MCP_HELPER_LOG")
	var logMu sync.Mutex
	logf := func(s string) {
		if logPath == "" {
			return
		}
		logMu.Lock()
		defer logMu.Unlock()
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return
		}
		_, _ = f.WriteString(s + "\n")
		_ = f.Close()
	}
	var outMu sync.Mutex
	send := func(v interface{}) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		outMu.Lock()
		_, _ = os.Stdout.Write(append(b, '\n'))
		outMu.Unlock()
	}

	dec := json.NewDecoder(bufio.NewReaderSize(os.Stdin, 64*1024))
	for {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := dec.Decode(&msg); err != nil {
			os.Exit(0)
		}
		idKey := strings.TrimSpace(string(msg.ID))
		if msg.Method == "" {
			// 客户端对我们发出的服务端请求（如 ping）的响应。
			if idKey == "777" {
				logf("pong:777")
			}
			continue
		}
		switch msg.Method {
		case "initialize":
			if initDelay > 0 {
				time.Sleep(initDelay)
			}
			send(map[string]interface{}{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]interface{}{
					"protocolVersion": "2024-11-05",
					"serverInfo":      map[string]interface{}{"name": "helper", "version": "1"},
				},
			})
		case "notifications/initialized":
		case "notifications/cancelled":
			var p struct {
				RequestID int64 `json:"requestId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			logf("cancelled:" + strconv.FormatInt(p.RequestID, 10))
		case "tools/list":
			send(map[string]interface{}{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]interface{}{"tools": []map[string]interface{}{
					{"name": "echo", "description": "echo", "inputSchema": map[string]interface{}{"type": "object"}},
					{"name": "slow", "description": "slow", "inputSchema": map[string]interface{}{"type": "object"}},
					{"name": "ping_me", "description": "ping", "inputSchema": map[string]interface{}{"type": "object"}},
				}},
			})
		case "tools/call":
			var p struct {
				Name      string                 `json:"name"`
				Arguments map[string]interface{} `json:"arguments"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			text := fmt.Sprint(p.Arguments["text"])
			delayMs := 0
			if v, ok := p.Arguments["delay_ms"].(float64); ok {
				delayMs = int(v)
			}
			respondEcho := func() {
				send(map[string]interface{}{
					"jsonrpc": "2.0", "id": msg.ID,
					"result": map[string]interface{}{"content": []map[string]interface{}{
						{"type": "text", "text": "echo:" + text},
					}},
				})
			}
			if p.Name == "ping_me" {
				// 服务端主动请求：要求客户端应答 ping。
				send(map[string]interface{}{"jsonrpc": "2.0", "id": 777, "method": "ping"})
				send(map[string]interface{}{
					"jsonrpc": "2.0", "id": msg.ID,
					"result": map[string]interface{}{"content": []map[string]interface{}{
						{"type": "text", "text": "sent-ping"},
					}},
				})
				continue
			}
			if delayMs > 0 {
				go func() {
					time.Sleep(time.Duration(delayMs) * time.Millisecond)
					respondEcho()
				}()
				continue
			}
			respondEcho()
		default:
			send(map[string]interface{}{
				"jsonrpc": "2.0", "id": msg.ID,
				"error": map[string]interface{}{"code": -32601, "message": "unknown"},
			})
		}
	}
}

func startMCPHelperClient(t *testing.T) (*Client, string) {
	t.Helper()
	logPath := t.TempDir() + string(os.PathSeparator) + "helper.log"
	c, err := Start(core.MCPServer{
		Name:    "helper",
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPHelperProcess"},
		Env:     []string{"GO_WANT_MCP_HELPER=1", "MCP_HELPER_LOG=" + logPath},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("启动 helper MCP 失败：%v", err)
	}
	return c, logPath
}

func waitFileContains(t *testing.T, path, sub string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), sub) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("等待 %q 写入 %s 超时，当前内容：%q", sub, path, string(data))
}

func TestClientConcurrentCallsAndServerPing(t *testing.T) {
	c, logPath := startMCPHelperClient(t)
	defer c.Close()

	// 一个慢请求在途时，快请求必须并发完成（旧实现持锁等慢响应会串行阻塞）。
	type callRes struct {
		out string
		err error
	}
	slowDone := make(chan callRes, 1)
	go func() {
		out, err := c.CallTool("slow", map[string]interface{}{"text": "slow", "delay_ms": 700})
		slowDone <- callRes{out, err}
	}()
	time.Sleep(80 * time.Millisecond)
	start := time.Now()
	out, err := c.CallTool("echo", map[string]interface{}{"text": "fast"})
	elapsed := time.Since(start)
	if err != nil || out != "echo:fast" {
		t.Fatalf("快请求失败：out=%q err=%v", out, err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("快请求被慢请求串行阻塞：%v", elapsed)
	}
	slow := <-slowDone
	if slow.err != nil || slow.out != "echo:slow" {
		t.Fatalf("慢请求失败：%+v", slow)
	}

	// 服务端主动发起 ping 请求，客户端应主动应答，不阻塞后续工具调用。
	out, err = c.CallTool("ping_me", nil)
	if err != nil || out != "sent-ping" {
		t.Fatalf("ping_me 返回异常：out=%q err=%v", out, err)
	}
	waitFileContains(t, logPath, "pong:777", 2*time.Second)
}

func TestClientContextCancelKeepsServerAlive(t *testing.T) {
	c, logPath := startMCPHelperClient(t)
	defer c.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.CallToolContext(ctx, "slow", map[string]interface{}{"text": "wait", "delay_ms": 5000})
		done <- err
	}()
	time.Sleep(120 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
			t.Fatalf("取消应返回 context.Canceled，实际 %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("取消未及时返回（可能仍在等待 120s 超时）")
	}
	waitFileContains(t, logPath, "cancelled:", 2*time.Second)
	if !c.Alive() {
		t.Fatal("取消单次调用不应把共享 MCP 连接标记为已关闭")
	}
	out, err := c.CallTool("echo", map[string]interface{}{"text": "alive"})
	if err != nil || out != "echo:alive" {
		t.Fatalf("取消后同一连接应继续可用：out=%q err=%v", out, err)
	}
}

func TestClientTimeoutKeepsServerAlive(t *testing.T) {
	c, logPath := startMCPHelperClient(t)
	defer c.Close()

	var res map[string]interface{}
	err := c.callContext(context.Background(), "tools/call",
		map[string]interface{}{"name": "slow", "arguments": map[string]interface{}{"text": "t", "delay_ms": 5000}},
		&res, 120*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("应返回超时错误，实际 %v", err)
	}
	waitFileContains(t, logPath, "cancelled:", 2*time.Second)
	if !c.Alive() {
		t.Fatal("单次超时不应杀掉共享 MCP 进程")
	}
	out, err := c.CallTool("echo", map[string]interface{}{"text": "after-timeout"})
	if err != nil || out != "echo:after-timeout" {
		t.Fatalf("超时后同一连接应继续可用：out=%q err=%v", out, err)
	}
}

func TestBootConnectsServersInParallel(t *testing.T) {
	specs := []core.MCPServer{
		{
			Name: "boot-a", Command: os.Args[0], Args: []string{"-test.run=TestMCPHelperProcess"},
			Env: []string{"GO_WANT_MCP_HELPER=1", "MCP_HELPER_INIT_DELAY_MS=500"}, Enabled: true,
		},
		{
			Name: "boot-b", Command: os.Args[0], Args: []string{"-test.run=TestMCPHelperProcess"},
			Env: []string{"GO_WANT_MCP_HELPER=1", "MCP_HELPER_INIT_DELAY_MS=500"}, Enabled: true,
		},
	}
	defer Shutdown()
	start := time.Now()
	statuses := Boot(specs, "off")
	elapsed := time.Since(start)
	if len(statuses) != 2 {
		t.Fatalf("statuses = %d", len(statuses))
	}
	for _, st := range statuses {
		if st.Err != "" || !st.Alive || st.Tools != 3 {
			t.Fatalf("服务 %s 状态异常：%+v", st.Name, st)
		}
	}
	// 串行握手至少 1000ms；并行应明显低于该值（留出进程启动与 CI 抖动余量）。
	if elapsed >= 900*time.Millisecond {
		t.Fatalf("Boot 仍是串行握手：耗时 %v", elapsed)
	}
}
