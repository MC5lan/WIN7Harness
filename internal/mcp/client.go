// Package mcp 实现一个极简的 MCP（Model Context Protocol）stdio 客户端。
// 只依赖标准库与 Go 1.20 之前的语法，保证 Win7 32/64 位可用。
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/sandbox"
)

var (
	sandboxModeMu      sync.RWMutex
	defaultSandboxMode string
)

// SetSandboxMode 设置本地 MCP 子进程使用的降权模式；由 Boot 或 UI 重载时调用。
func SetSandboxMode(mode string) {
	sandboxModeMu.Lock()
	defaultSandboxMode = mode
	sandboxModeMu.Unlock()
}

func effectiveSandboxMode(override []string) string {
	if len(override) > 0 {
		return override[0]
	}
	sandboxModeMu.RLock()
	defer sandboxModeMu.RUnlock()
	return defaultSandboxMode
}

// protocolVersion 使用 MCP 2024-11-05 版协议（stdio 传输）。
// 注意：与 internal/mcp/remote.go 的 remote 协议刻意不同——
// stdio 侧用 2024-11-05（主流 npx/uvx MCP 服务器都支持，最稳），
// remote Streamable HTTP 侧用 2025-03-26（其 MCP-Protocol-Version 头是规范强制的）。
// 两个版本不是矛盾，分别对应两种传输各自的最佳兼容档位。
const protocolVersion = "2024-11-05"

// ToolInfo 一个 MCP 工具的描述。
type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("MCP 错误码 %d", e.Code)
	}
	return fmt.Sprintf("MCP 错误 %d：%s", e.Code, e.Message)
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Client 一个已启动的 MCP 服务连接。
type Client struct {
	Name string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	stderr *ringBuffer

	// writeMu 只串行化 stdin 写入（请求行/通知/服务端请求响应），不覆盖等待响应的时间。
	writeMu sync.Mutex
	// mu 保护 closed/readErr/seq/pending；请求等待期间不持锁，多个调用可并发在途。
	mu      sync.Mutex
	seq     int64
	closed  bool
	readErr error
	pending map[int64]*pendingCall
	// readerOnce 保证每个 stdio 连接只有一个常驻读协程，按响应 id 分发。
	readerOnce sync.Once

	// waitOnce 保证 exec.Cmd.Wait 只调用一次。Close/reap 都可能收尸，
	// 并发或重复 Wait 会破坏 Cmd 内部状态（Win7 amd64 上表现为退出时堆损坏）。
	waitOnce sync.Once
	waitDone chan struct{}

	// job 与 jobOK：子进程挂到 KILL_ON_JOB_CLOSE 的 Job Object（Windows）。
	// 父进程崩溃/退出时 Windows 自动杀整棵进程树，避免孤儿 MCP 常驻。
	job   uintptr
	jobOK bool

	// remote 非 nil 表示这是远程 MCP（HTTP/SSE），没有子进程。
	remote *remoteConn
}

type pendingCall struct {
	ch chan rpcResult
}

type rpcResult struct {
	result json.RawMessage
	rpcErr *rpcError
	err    error
}

// ringBuffer 保留最近若干字节的 stderr，便于报错时回显。
type ringBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newRing(max int) *ringBuffer { return &ringBuffer{max: max} }

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > r.max {
		r.buf = r.buf[len(r.buf)-r.max:]
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

// mcpBaseEnv 只给 MCP 子进程传递运行所需的基础环境变量。
// 直接继承 os.Environ() 会把 OPENAI_API_KEY、GITHUB_TOKEN、云凭据等
// 一起交给第三方 MCP 服务；这里按白名单过滤，服务自己的变量用 spec.Env 显式传。
func mcpBaseEnv() []string {
	allow := map[string]bool{
		"PATH": true, "PATHEXT": true, "SYSTEMROOT": true, "WINDIR": true,
		"TEMP": true, "TMP": true, "USERPROFILE": true, "HOMEDRIVE": true,
		"HOMEPATH": true, "APPDATA": true, "LOCALAPPDATA": true, "COMSPEC": true,
		"HOME": true, "LANG": true, "LC_ALL": true, "TZ": true,
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
	}
	out := make([]string, 0, len(allow))
	for _, kv := range os.Environ() {
		k := kv
		if i := strings.IndexByte(k, '='); i >= 0 {
			k = k[:i]
		}
		if allow[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return out
}

// Start 建立 MCP 连接并完成初始化握手。
// 配了 url 走远程 HTTP/SSE，否则按 command 起本地子进程。
func Start(spec core.MCPServer, mode ...string) (*Client, error) {
	if strings.TrimSpace(spec.URL) != "" {
		return startRemote(spec)
	}
	if strings.TrimSpace(spec.Command) == "" {
		return nil, fmt.Errorf("服务 %s 既没有 command 也没有 url，无法连接", spec.Name)
	}
	cmd, err := newMCPCommand(spec.Command, spec.Args)
	if err != nil {
		return nil, err
	}
	// 插件等本地服务可能需要把相对参数锚定在自己的目录；远程服务不用 Dir。
	if dir := strings.TrimSpace(spec.Dir); dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(mcpBaseEnv(), spec.Env...)
	cmd.Env = append(cmd.Env, "PYTHONIOENCODING=utf-8")
	hideMCPWindow(cmd)
	sandboxMode := effectiveSandboxMode(mode)
	cleanup, serr := sandbox.Apply(cmd, sandboxMode)
	if serr != nil {
		core.Logf("mcp: 沙箱 %q 启用失败，回退普通子进程：%v", sandboxMode, serr)
	} else if cleanup != nil {
		defer cleanup()
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("创建 stdin 管道失败：%s", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("创建 stdout 管道失败：%s", err)
	}
	er := newRing(16 * 1024)
	cmd.Stderr = er

	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, fmt.Errorf("启动失败（%s）：%s", spec.Command, err)
	}
	// 挂到 KILL_ON_JOB_CLOSE 的 Job：父进程退出时 Windows 自动杀整棵树。
	// 绑不上（Win7 不支持嵌套 Job）则走 taskkill /T 兜底，kill 时按 PID 收割。
	job, jobOK := assignJob(cmd.Process.Pid)

	c := &Client{
		Name:    spec.Name,
		cmd:     cmd,
		stdin:   stdin,
		reader:  bufio.NewReaderSize(stdout, 64*1024),
		stderr:  er,
		job:     job,
		jobOK:   jobOK,
		pending: map[int64]*pendingCall{},
	}
	c.startReader()

	if err := c.initialize(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// startRemote 建立远程 MCP 连接（HTTP/SSE）。
func startRemote(spec core.MCPServer) (*Client, error) {
	rc, err := newRemote(spec)
	if err != nil {
		return nil, err
	}
	c := &Client{Name: spec.Name, remote: rc}
	if err := c.initialize(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) initialize() error {
	params := map[string]interface{}{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]interface{}{},
		"clientInfo": map[string]interface{}{
			"name":    "WIN7Harness",
			"version": core.Version,
		},
	}
	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := c.callContext(context.Background(), "initialize", params, &res, 30*time.Second); err != nil {
		return fmt.Errorf("初始化失败：%s（%s）", err, c.stderrTail())
	}
	// 按协议补一条 initialized 通知，失败不影响使用
	_ = c.notify("notifications/initialized", map[string]interface{}{})
	return nil
}

// ListTools 拉取工具清单。
func (c *Client) ListTools() ([]ToolInfo, error) {
	var res struct {
		Tools []ToolInfo `json:"tools"`
	}
	if err := c.callContext(context.Background(), "tools/list", map[string]interface{}{}, &res, 30*time.Second); err != nil {
		return nil, err
	}
	return res.Tools, nil
}

// CallTool 调用一个工具并返回文本结果。
func (c *Client) CallTool(name string, args map[string]interface{}) (string, error) {
	return c.CallToolContext(context.Background(), name, args)
}

// CallToolContext 与 CallTool 相同，但接收调用方 ctx：用户点停止时立即
// 取消本次等待并通知服务端取消该请求（notifications/cancelled），
// 不会杀掉多个会话共享的 MCP 服务进程；服务进程异常/显式 Close 时才退出。
func (c *Client) CallToolContext(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if args == nil {
		args = map[string]interface{}{}
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	params := map[string]interface{}{"name": name, "arguments": args}
	if err := c.callContext(ctx, "tools/call", params, &res, 120*time.Second); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, item := range res.Content {
		if item.Type == "text" || item.Type == "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(item.Text)
		} else {
			fmt.Fprintf(&b, "\n[%s 内容已省略]", item.Type)
		}
	}
	out := b.String()
	if res.IsError {
		return "", fmt.Errorf("%s", strings.TrimSpace(out))
	}
	return out, nil
}

// notify 发送通知（无 id，不等待响应）。
func (c *Client) notify(method string, params interface{}) error {
	if c.remote != nil {
		return c.remote.notify(method, params)
	}
	msg := map[string]interface{}{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	line, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.writeLine(append(line, '\n'))
}

// writeLine 串行写入 stdin；close 后拒绝写入。
func (c *Client) writeLine(line []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return fmt.Errorf("连接已关闭")
	}
	if c.stdin == nil {
		return fmt.Errorf("stdin 不可用")
	}
	_, err := c.stdin.Write(line)
	return err
}

// startReader 启动唯一的常驻读协程：按响应 id 分发给对应 pending 调用，
// 服务端主动请求（如 ping）做最小应答，非 JSON 行（日志）忽略。
func (c *Client) startReader() {
	if c.remote != nil || c.reader == nil {
		return
	}
	c.readerOnce.Do(func() {
		core.SafeGo("mcp/client.go:reader", func() { c.readLoop() })
	})
}

func (c *Client) readLoop() {
	for {
		raw, err := readMCPLine(c.reader)
		if err != nil {
			c.failPending(fmt.Errorf("读取响应失败：%s%s", err, c.stderrTail()))
			return
		}
		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			continue
		}
		var probe struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if json.Unmarshal(line, &probe) != nil {
			continue // 非 JSON 行（日志等）直接忽略
		}
		if len(probe.ID) == 0 || string(probe.ID) == "null" {
			continue // 服务端通知
		}
		if probe.Method != "" {
			c.replyServerRequest(probe.ID, probe.Method)
			continue
		}
		var id int64
		if json.Unmarshal(probe.ID, &id) != nil {
			continue
		}
		c.mu.Lock()
		p := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if p == nil {
			continue // 已超时/取消的迟到响应
		}
		select {
		case p.ch <- rpcResult{result: probe.Result, rpcErr: probe.Error}:
		default:
		}
	}
}

func (c *Client) replyServerRequest(id json.RawMessage, method string) {
	reply := map[string]interface{}{"jsonrpc": "2.0", "id": id}
	switch method {
	case "ping":
		reply["result"] = map[string]interface{}{}
	default:
		reply["error"] = map[string]interface{}{"code": -32601, "message": "method not found: " + method}
	}
	if line, err := json.Marshal(reply); err == nil {
		_ = c.writeLine(append(line, '\n'))
	}
}

// failPending 标记连接不可用，并唤醒所有在途请求；只在进程退出/管道损坏/Close 时调用。
func (c *Client) failPending(err error) {
	c.mu.Lock()
	c.closed = true
	if c.readErr == nil {
		c.readErr = err
	}
	pending := c.pending
	c.pending = map[int64]*pendingCall{}
	c.mu.Unlock()
	for _, p := range pending {
		select {
		case p.ch <- rpcResult{err: err}:
		default:
		}
	}
}

// sendCancel 通知服务端取消某次请求；只取消该 requestId，不影响连接与其他调用。
func (c *Client) sendCancel(id int64, reason string) {
	params := map[string]interface{}{"requestId": id}
	if reason != "" {
		params["reason"] = reason
	}
	_ = c.notify("notifications/cancelled", params)
}

// call 发送请求并读取匹配 id 的响应。请求串行化，读到不匹配的通知帧直接跳过。
// maxMCPLineBytes 限制单条 stdio JSON 行的大小；恶意/损坏服务发一行超长
// 输出时，ReadBytes 会无限扩容，32 位进程直接 OOM。
const maxMCPLineBytes = 8 << 20

func readMCPLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(out)+len(frag) > maxMCPLineBytes {
			return nil, fmt.Errorf("MCP 单行输出超过 %d 字节", maxMCPLineBytes)
		}
		out = append(out, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return out, err
	}
}

func (c *Client) callContext(ctx context.Context, method string, params interface{}, out interface{}, timeout time.Duration) error {
	if c.remote != nil {
		return c.remote.callContext(ctx, method, params, out, timeout)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.startReader()
	c.mu.Lock()
	if c.closed {
		readErr := c.readErr
		c.mu.Unlock()
		if readErr != nil {
			return readErr
		}
		return fmt.Errorf("连接已关闭")
	}
	c.seq++
	id := c.seq
	pc := &pendingCall{ch: make(chan rpcResult, 1)}
	if c.pending == nil {
		c.pending = map[int64]*pendingCall{}
	}
	c.pending[id] = pc
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	msg := map[string]interface{}{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	line, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := c.writeLine(append(line, '\n')); err != nil {
		werr := fmt.Errorf("写入失败：%s", err)
		c.failPending(werr)
		return werr
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		timerC = timer.C
		defer timer.Stop()
	}
	select {
	case r := <-pc.ch:
		if r.err != nil {
			return r.err
		}
		if r.rpcErr != nil {
			return r.rpcErr
		}
		if out != nil && len(r.result) > 0 {
			if err := json.Unmarshal(r.result, out); err != nil {
				return fmt.Errorf("解析结果失败：%s", err)
			}
		}
		return nil
	case <-timerC:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		c.sendCancel(id, fmt.Sprintf("%s 超时", method))
		return fmt.Errorf("%s 超时（%s）%s", method, timeout, c.stderrTail())
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		c.sendCancel(id, "cancelled")
		return ctx.Err()
	}
}

func (c *Client) stderrTail() string {
	if c.remote != nil {
		if tail := strings.TrimSpace(c.remote.tail()); tail != "" {
			return "\n最近一次错误：" + tail
		}
		return ""
	}
	s := strings.TrimSpace(c.stderr.String())
	if s == "" {
		return ""
	}
	if len(s) > 600 {
		s = s[len(s)-600:]
	}
	return "\n服务端 stderr：" + s
}

// killTree 收割整棵进程树：先 taskkill /T（按 PID 树枚举），
// 再 TerminateJobObject 收口（Job 真绑上时），最后 Process.Kill 兜底。
func (c *Client) killTree() {
	if c.cmd == nil || c.cmd.Process == nil {
		return
	}
	okTask := killProcessTreePS(c.cmd.Process.Pid)
	okJob := false
	if c.jobOK && c.job != 0 {
		okJob = terminateJob(c.job)
	}
	// taskkill / Job 已经收掉进程时不要再 Kill：
	// Win7 amd64 上对已退出进程重复 TerminateProcess 会在退出时触发堆损坏。
	// taskkill 可能刚好在进程退出时返回非零，先给 Wait 一个短暂窗口再兜底。
	if !okTask && !okJob {
		select {
		case <-c.waitProcess():
		case <-time.After(500 * time.Millisecond):
			_ = c.cmd.Process.Kill()
		}
	}
}

// reap 等待子进程收尸（含超时保护），并关闭 Job 句柄。
// 此前 Close/timeout 两条路径都漏了 Wait——超时 kill 的进程
// 句柄与 stderr 读取 goroutine 永远泄漏，长跑低配机句柄数缓慢上涨。
func (c *Client) reap(timeout time.Duration) error {
	if c.cmd == nil {
		return nil
	}
	done := c.waitProcess()
	select {
	case <-done:
	case <-time.After(timeout):
	}
	if c.job != 0 {
		closeHandle(c.job)
		c.job = 0
	}
	return nil
}

// Close 关闭连接并结束子进程。
func (c *Client) Close() error {
	if c.remote != nil {
		return c.remote.close()
	}
	c.mu.Lock()
	already := c.closed
	c.mu.Unlock()
	// 先唤醒在途请求；否则调用方可能一直等到各自超时。
	c.failPending(fmt.Errorf("连接已关闭"))
	if already {
		// 之前超时/异常路径标记过 closed：只补收尸，不能直接 return。
		return c.reap(3 * time.Second)
	}
	if c.stdin != nil {
		c.writeMu.Lock()
		_ = c.stdin.Close()
		c.writeMu.Unlock()
	}
	// 先等 3 秒自行退出（多数 MCP 收到 stdin 关闭后会自己退），
	// 3 秒没退就收整棵树，最后统一收尸并关 Job。
	done := c.waitProcess()
	select {
	case <-done:
		if c.job != 0 {
			closeHandle(c.job)
			c.job = 0
		}
		return nil
	case <-time.After(3 * time.Second):
		c.killTree()
		return c.reap(3 * time.Second)
	}
}

// waitProcess 启动且只启动一次 Wait，返回其完成信号。
// Close 与 reap 共享同一个信号，避免重复 Wait 竞争 exec.Cmd 内部状态。
func (c *Client) waitProcess() <-chan struct{} {
	if c.cmd == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	c.waitOnce.Do(func() {
		c.waitDone = make(chan struct{})
		core.SafeGo("mcp/client.go:wait", func() {
			_ = c.cmd.Wait()
			close(c.waitDone)
		})
	})
	return c.waitDone
}

// Alive 连接是否仍可用。
func (c *Client) Alive() bool {
	if c.remote != nil {
		return c.remote.alive()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	return c.cmd != nil && c.cmd.Process != nil
}
