package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/internal/cdpwire"
)

// TargetInfo 描述 CDP 暴露的一个页面或目标。
type TargetInfo struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

type VersionInfo = cdpwire.VersionInfo

var localHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	// 本机 127.0.0.1 CDP 绝不走系统或企业代理。
	Transport: &http.Transport{Proxy: nil},
}

// DiscoverTargets 查询本机 CDP 调试端口上的页面列表。
func DiscoverTargets(ctx context.Context, baseURL string) ([]TargetInfo, error) {
	u, err := CheckCDPURL(baseURL)
	if err != nil {
		return nil, err
	}
	u.Path = "/json/list"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := localHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CDP /json/list 返回 %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var list []TargetInfo
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("解析 CDP 目标列表失败: %w", err)
	}
	return list, nil
}

// DiscoverVersion queries the loopback CDP /json/version endpoint.
func DiscoverVersion(ctx context.Context, baseURL string) (VersionInfo, error) {
	return cdpwire.DiscoverVersion(ctx, baseURL)
}

type cdpRequest struct {
	ID     int64       `json:"id"`
	Method string      `json:"method"`
	Params interface{} `json:"params,omitempty"`
}

type cdpMessage struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *cdpError       `json:"error"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string {
	return fmt.Sprintf("CDP 错误 (%d): %s", e.Code, e.Message)
}

type cdpEvent struct {
	method string
	params json.RawMessage
}

// CDPConn 是一个并发安全的轻量 CDP 会话连接。
type CDPConn struct {
	ws     *wsConn
	nextID int64

	pendMu  sync.Mutex
	pending map[int64]chan cdpMessage

	evMu       sync.RWMutex
	evHandlers []func(method string, params json.RawMessage)
	evCh       chan cdpEvent

	done   chan struct{}
	closed atomic.Bool
}

// DialCDP 连接指定的 CDP WebSocket 调试地址。
func DialCDP(ctx context.Context, wsURL string) (*CDPConn, error) {
	if _, err := CheckCDPURL(wsURL); err != nil {
		return nil, err
	}
	ws, err := dialWS(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	c := &CDPConn{
		ws:      ws,
		pending: make(map[int64]chan cdpMessage),
		evCh:    make(chan cdpEvent, 64),
		done:    make(chan struct{}),
	}
	go c.readLoop()
	go c.eventLoop()
	return c, nil
}

func (c *CDPConn) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	close(c.done)
	c.pendMu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.pendMu.Unlock()
	return c.ws.Close()
}

func (c *CDPConn) Alive() bool {
	return !c.closed.Load()
}

func (c *CDPConn) OnEvent(fn func(method string, params json.RawMessage)) {
	if fn == nil {
		return
	}
	c.evMu.Lock()
	c.evHandlers = append(c.evHandlers, fn)
	c.evMu.Unlock()
}

func (c *CDPConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if c.closed.Load() {
		return errors.New("CDP 连接已关闭")
	}
	id := atomic.AddInt64(&c.nextID, 1)
	ch := make(chan cdpMessage, 1)
	c.pendMu.Lock()
	if c.closed.Load() {
		c.pendMu.Unlock()
		return errors.New("CDP 连接已关闭")
	}
	c.pending[id] = ch
	c.pendMu.Unlock()

	payload, err := json.Marshal(cdpRequest{ID: id, Method: method, Params: params})
	if err != nil {
		c.removePending(id)
		return err
	}
	if err := c.ws.WriteText(payload); err != nil {
		c.removePending(id)
		return err
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return errors.New("CDP 连接已断开")
		}
		if msg.Error != nil {
			return msg.Error
		}
		if out != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, out); err != nil {
				return fmt.Errorf("解析 %s 返回失败: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.done:
		return errors.New("CDP 连接已关闭")
	}
}

func (c *CDPConn) removePending(id int64) {
	c.pendMu.Lock()
	delete(c.pending, id)
	c.pendMu.Unlock()
}

func (c *CDPConn) readLoop() {
	defer func() {
		_ = c.Close()
	}()
	for {
		raw, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if msg.ID != 0 {
			c.pendMu.Lock()
			ch := c.pending[msg.ID]
			if ch != nil {
				delete(c.pending, msg.ID)
			}
			c.pendMu.Unlock()
			if ch != nil {
				ch <- msg
			}
			continue
		}
		if msg.Method != "" {
			select {
			case c.evCh <- cdpEvent{method: msg.Method, params: msg.Params}:
			case <-c.done:
				return
			default:
				// 事件队列满时丢弃最旧的非关键事件，避免阻塞读循环
			}
		}
	}
}

func (c *CDPConn) eventLoop() {
	for {
		select {
		case ev := <-c.evCh:
			c.evMu.RLock()
			handlers := append([]func(string, json.RawMessage){}, c.evHandlers...)
			c.evMu.RUnlock()
			for _, h := range handlers {
				h(ev.method, ev.params)
			}
		case <-c.done:
			return
		}
	}
}

// Navigate 导航到目标网址。
func (c *CDPConn) Navigate(ctx context.Context, rawURL string) error {
	var res struct {
		ErrorText string `json:"errorText"`
	}
	if err := c.Call(ctx, "Page.navigate", map[string]interface{}{"url": rawURL}, &res); err != nil {
		return err
	}
	if res.ErrorText != "" {
		return fmt.Errorf("页面导航失败: %s", res.ErrorText)
	}
	return nil
}

// Eval 在页面上下文执行 JS 并返回反序列化结果。
func (c *CDPConn) Eval(ctx context.Context, expr string, out interface{}) error {
	return evalRuntime(ctx, c, expr, out)
}

func evalRuntime(ctx context.Context, c interface {
	Call(context.Context, string, interface{}, interface{}) error
}, expr string, out interface{}) error {
	var res struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := c.Call(ctx, "Runtime.evaluate", map[string]interface{}{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	}, &res)
	if err != nil {
		return err
	}
	if res.ExceptionDetails != nil {
		msg := res.ExceptionDetails.Text
		if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
			msg = res.ExceptionDetails.Exception.Description
		}
		return fmt.Errorf("页面脚本执行异常: %s", msg)
	}
	if out != nil && len(res.Result.Value) > 0 && string(res.Result.Value) != "null" {
		return json.Unmarshal(res.Result.Value, out)
	}
	return nil
}

// Screenshot 截取当前可见页面 PNG。
func (c *CDPConn) Screenshot(ctx context.Context) ([]byte, error) {
	var res struct {
		Data string `json:"data"`
	}
	if err := c.Call(ctx, "Page.captureScreenshot", map[string]interface{}{"format": "png"}, &res); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(res.Data)
}

// ClickPoint 在指定视口坐标模拟鼠标左键单击。
func (c *CDPConn) ClickPoint(ctx context.Context, x, y float64) error {
	for _, step := range []map[string]interface{}{
		{"type": "mouseMoved", "x": x, "y": y, "button": "none", "clickCount": 0},
		{"type": "mousePressed", "x": x, "y": y, "button": "left", "clickCount": 1},
		{"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1},
	} {
		if err := c.Call(ctx, "Input.dispatchMouseEvent", step, nil); err != nil {
			return err
		}
	}
	return nil
}

// InsertText 向当前焦点元素输入文本。
func (c *CDPConn) InsertText(ctx context.Context, text string) error {
	return c.Call(ctx, "Input.insertText", map[string]interface{}{"text": text}, nil)
}

// PressKey 发送按键（如 Enter / Tab / Escape）。
func (c *CDPConn) PressKey(ctx context.Context, key string) error {
	code, vk := resolveKey(key)
	for _, typ := range []string{"keyDown", "keyUp"} {
		p := map[string]interface{}{
			"type":                  typ,
			"key":                   key,
			"code":                  code,
			"windowsVirtualKeyCode": vk,
			"nativeVirtualKeyCode":  vk,
		}
		if strings.EqualFold(key, "Enter") && typ == "keyDown" {
			p["text"] = "\r"
		}
		if err := c.Call(ctx, "Input.dispatchKeyEvent", p, nil); err != nil {
			return err
		}
	}
	return nil
}

func resolveKey(key string) (code string, vk int) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "enter", "return":
		return "Enter", 13
	case "tab":
		return "Tab", 9
	case "escape", "esc":
		return "Escape", 27
	case "backspace":
		return "Backspace", 8
	case "arrowdown", "down":
		return "ArrowDown", 40
	case "arrowup", "up":
		return "ArrowUp", 38
	case "pagedown":
		return "PageDown", 34
	case "pageup":
		return "PageUp", 33
	default:
		return key, 0
	}
}

type fetchPausedEvent struct {
	RequestID    string `json:"requestId"`
	ResourceType string `json:"resourceType"`
	Request      struct {
		URL    string `json:"url"`
		Method string `json:"method"`
	} `json:"request"`
}

// DecideFetchAction 判断 Fetch.requestPaused 是否放行。
// 抽成纯函数便于离线单测。
func DecideFetchAction(mode string, blockPost bool, allowedHosts []string, method, reqURL, resourceType string) (allow bool, reason string) {
	m := strings.ToUpper(strings.TrimSpace(method))
	if strings.EqualFold(resourceType, "Document") {
		low := strings.ToLower(strings.TrimSpace(reqURL))
		if low != "about:blank" && !strings.HasPrefix(low, "data:") {
			if _, err := CheckURL(reqURL, allowedHosts); err != nil {
				return false, err.Error()
			}
		}
	}
	if strings.EqualFold(mode, "readonly") {
		switch m {
		case "PUT", "DELETE", "PATCH":
			return false, "只读抓取模式已拦截 " + m + " 请求: " + reqURL
		case "POST":
			if blockPost {
				return false, "严格只读模式已拦截 POST 请求: " + reqURL
			}
		}
	}
	return true, ""
}

// InstallFetchGuard 启用 CDP Fetch 拦截器，保障只读模式与主文档白名单。
//
// 冻结路径：deferToRoutes 恒为 nil，行为与 SPEC-052 之前完全一致。
func (c *CDPConn) InstallFetchGuard(ctx context.Context, getPolicy func() (mode string, blockPost bool, allowedHosts []string), onBlocked func(string)) error {
	return installFetchGuard(ctx, c, getPolicy, onBlocked, nil)
}

// installFetchGuard 启用 Fetch 全量拦截并注册 requestPaused 处置器。
//
// deferToRoutes 是 SPEC-052 的单所有者仲裁扩展：非 nil 且返回 true 时
// （路由管线活跃）guard 让位，事件由路由消费侧处置；nil 或 false 时
// guard 继续按只读/白名单语义处置。旧调用点全部传 nil，行为零变更。
func installFetchGuard(ctx context.Context, c interface {
	Call(context.Context, string, interface{}, interface{}) error
	OnEvent(func(string, json.RawMessage))
}, getPolicy func() (string, bool, []string), onBlocked func(string), deferToRoutes func() bool) error {
	c.OnEvent(func(method string, params json.RawMessage) {
		if method != "Fetch.requestPaused" {
			return
		}
		if deferToRoutes != nil && deferToRoutes() {
			// 路由管线活跃：guard 让位，请求由路由管线接管
			//（未命中/allow 路径会执行同等的只读/白名单语义，无保护空窗）。
			return
		}
		var ev fetchPausedEvent
		if err := json.Unmarshal(params, &ev); err != nil || ev.RequestID == "" {
			return
		}
		go func() {
			mode, blockPost, allowed := getPolicy()
			allow, reason := DecideFetchAction(mode, blockPost, allowed, ev.Request.Method, ev.Request.URL, ev.ResourceType)
			callCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if allow {
				_ = c.Call(callCtx, "Fetch.continueRequest", map[string]interface{}{"requestId": ev.RequestID}, nil)
				return
			}
			if onBlocked != nil {
				onBlocked(reason)
			}
			_ = c.Call(callCtx, "Fetch.failRequest", map[string]interface{}{
				"requestId":   ev.RequestID,
				"errorReason": "BlockedByClient",
			}, nil)
		}()
	})
	return c.Call(ctx, "Fetch.enable", map[string]interface{}{
		"patterns": []map[string]interface{}{{"urlPattern": "*"}},
	}, nil)
}
