package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"win7harness/internal/core"
)

func (c *Client) protocol() string { return core.NormalizeProtocol(c.Protocol) }

func hasURLPath(base string) bool {
	rest := base
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
	}
	return strings.Contains(rest, "/")
}

// chatEndpoint 保留原有 OpenAI Chat Completions 地址拼接逻辑。
func (c *Client) chatEndpoint() string {
	base := c.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	if !strings.HasSuffix(base, "/v1") && !strings.Contains(base, "/v1/") &&
		!strings.HasSuffix(base, "/v4") && !strings.Contains(base, "/api/") {
		// 常见错误：直接填了域名，补 /v1
		if !strings.Contains(strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://"), "/") {
			base += "/v1"
		}
	}
	return base + "/chat/completions"
}

// openAICompatibleRoot 推导 OpenAI 风格 API 根地址（用于 Responses 与 /models）。
func openAICompatibleRoot(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	base = strings.TrimSuffix(base, "/chat/completions")
	base = strings.TrimSuffix(base, "/responses")
	if !strings.HasSuffix(base, "/v1") && !strings.Contains(base, "/v1/") &&
		!strings.HasSuffix(base, "/v4") && !strings.Contains(base, "/api/") {
		if !hasURLPath(base) {
			base += "/v1"
		}
	}
	return base
}

func (c *Client) responsesEndpoint() string {
	raw := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if raw != "" && strings.HasSuffix(raw, "/responses") {
		return raw
	}
	return openAICompatibleRoot(raw) + "/responses"
}

func (c *Client) anthropicAPIBase() string {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	base = strings.TrimSuffix(base, "/messages")
	if strings.HasSuffix(base, "/v1") {
		return base
	}
	return base + "/v1"
}

func (c *Client) anthropicEndpoint() string { return c.anthropicAPIBase() + "/messages" }

func (c *Client) geminiModel() string {
	return strings.TrimPrefix(strings.TrimSpace(c.Model), "models/")
}

func (c *Client) geminiAPIBase() string {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	low := strings.ToLower(base)
	// 允许用户直接粘贴完整 :generateContent / :streamGenerateContent 地址。
	if i := strings.Index(low, "/models/"); i >= 0 {
		tail := low[i+len("/models/"):]
		if strings.Contains(tail, ":generatecontent") || strings.Contains(tail, ":streamgeneratecontent") {
			base = base[:i]
			low = strings.ToLower(base)
		}
	}
	if strings.HasSuffix(low, "/v1beta") || strings.HasSuffix(low, "/v1alpha") || strings.HasSuffix(low, "/v1") {
		return base
	}
	return base + "/v1beta"
}

func (c *Client) geminiEndpoint(stream bool) string {
	model := url.PathEscape(c.geminiModel())
	if stream {
		return c.geminiAPIBase() + "/models/" + model + ":streamGenerateContent?alt=sse"
	}
	return c.geminiAPIBase() + "/models/" + model + ":generateContent"
}

func (c *Client) modelsURL() string {
	switch c.protocol() {
	case core.ProtocolAnthropic:
		return c.anthropicAPIBase() + "/models"
	case core.ProtocolGemini:
		return c.geminiAPIBase() + "/models"
	default:
		return openAICompatibleRoot(c.BaseURL) + "/models"
	}
}

func (c *Client) nonStreamEndpoint() string {
	if c.protocol() == core.ProtocolGemini {
		return c.geminiEndpoint(false)
	}
	return c.Endpoint()
}

// emitToolCall 统一工具调用回调；OnToolCallExt 存在时携带协议扩展字段。
func emitToolCall(h Handlers, id, name, args, signature string) {
	if h.OnToolCallExt == nil && h.OnToolCall == nil {
		return
	}
	if id == "" {
		id = fmt.Sprintf("call_%d", time.Now().UnixNano())
	}
	if h.OnToolCallExt != nil {
		h.OnToolCallExt(ToolCall{
			ID:               id,
			Type:             "function",
			Function:         FunctionCall{Name: name, Arguments: args},
			ThoughtSignature: signature,
		})
		return
	}
	h.OnToolCall(name, args, id)
}

func messageText(m Message) string {
	if len(m.Parts) == 0 {
		return m.Content
	}
	var b strings.Builder
	b.WriteString(m.Content)
	for _, p := range m.Parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func defaultToolParameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

// toolParameters 保证工具参数是合法 JSON 对象；空值/非法值回退为空 object schema。
func toolParameters(raw json.RawMessage) json.RawMessage {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 || bytes.Equal(s, []byte("null")) {
		return defaultToolParameters()
	}
	var v interface{}
	if err := json.Unmarshal(s, &v); err != nil {
		return defaultToolParameters()
	}
	m, ok := v.(map[string]interface{})
	if !ok || len(m) == 0 {
		return defaultToolParameters()
	}
	var buf bytes.Buffer
	if json.Compact(&buf, s) == nil {
		return json.RawMessage(buf.Bytes())
	}
	return json.RawMessage(s)
}

// toolArgsObject 把工具调用参数字符串转成协议要求的结构化 JSON 对象。
func toolArgsObject(args string) json.RawMessage {
	s := strings.TrimSpace(args)
	if s == "" {
		return json.RawMessage(`{}`)
	}
	var v interface{}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		b, _ := json.Marshal(map[string]string{"raw": s})
		return b
	}
	if _, ok := v.(map[string]interface{}); !ok {
		b, _ := json.Marshal(map[string]interface{}{"value": v})
		return b
	}
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(s)) == nil {
		return json.RawMessage(buf.Bytes())
	}
	return json.RawMessage(s)
}

// splitDataURL 解析 base64 data URL（webchat 附件均以这种方式内联）。
func splitDataURL(raw string) (mime, data string, ok bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 7 || !strings.EqualFold(raw[:5], "data:") {
		return "", "", false
	}
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return "", "", false
	}
	parts := strings.Split(raw[5:comma], ";")
	mime = strings.ToLower(strings.TrimSpace(parts[0]))
	isB64 := false
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			isB64 = true
		}
	}
	if !isB64 {
		return "", "", false
	}
	data = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, raw[comma+1:])
	if data == "" {
		return "", "", false
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	return mime, data, true
}

// stripToolSignatures 发给 OpenAI Chat 协议前清掉 Gemini 扩展字段，
// 避免历史里残留 thought_signature 被严格网关拒绝。
func stripToolSignatures(msgs []Message) {
	for i := range msgs {
		if len(msgs[i].ToolCalls) == 0 {
			continue
		}
		need := false
		for _, tc := range msgs[i].ToolCalls {
			if tc.ThoughtSignature != "" {
				need = true
				break
			}
		}
		if !need {
			continue
		}
		tcs := make([]ToolCall, len(msgs[i].ToolCalls))
		for j, tc := range msgs[i].ToolCalls {
			tc.ThoughtSignature = ""
			tcs[j] = tc
		}
		msgs[i].ToolCalls = tcs
	}
}

// normalizeProtocolContentType 处理中间盒缺失 Content-Type 的情况：
// 嗅探首字节区分整包 JSON 与 SSE 流，并把首字节回填。
func normalizeProtocolContentType(resp *http.Response) string {
	ctype := resp.Header.Get("Content-Type")
	if ctype != "" {
		return ctype
	}
	peek := make([]byte, 1)
	if n, err := io.ReadAtLeast(resp.Body, peek, 1); err == nil && n == 1 {
		resp.Body = &combinedReadCloser{
			Reader: io.MultiReader(bytes.NewReader(peek), resp.Body),
			Closer: resp.Body,
		}
		if peek[0] == '{' || peek[0] == '[' {
			return "application/json"
		}
		return "text/event-stream"
	}
	return ctype
}

// chatOnceProtocol 是 Chat 与一条非 Chat 协议请求之间的桥：
// 超时、重试、降级与响应分类复用同一套逻辑，差异只在请求体与流解析。
func (c *Client) chatOnceProtocol(ctx context.Context, msgs []Message, tools []ToolDef,
	temp float64, maxTokens int, h Handlers) (Usage, string, bool, error) {
	wireMsgs := wireMessages(msgs)
	body, err := c.buildProtocolBody(wireMsgs, tools, temp, maxTokens, true)
	if err != nil {
		return Usage{}, "", false, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.streamTotalTimeout())
	defer cancel()
	streamCtx, cancelStream := context.WithCancel(reqCtx)
	defer cancelStream()

	resp, err := c.do(streamCtx, body)
	if err != nil {
		return Usage{}, "", false, err
	}
	defer resp.Body.Close()

	ctype := normalizeProtocolContentType(resp)
	if strings.Contains(ctype, "application/json") && !strings.Contains(ctype, "event-stream") {
		u, content, hasTool, err := c.readWholeProtocol(resp, h)
		if err != nil && reqCtx.Err() != nil {
			err = reqCtx.Err()
		}
		return u, content, hasTool, err
	}
	u, content, hasTool, serr := c.readStreamProtocol(streamCtx, cancelStream, resp, h)
	if serr != nil && hasTool {
		serr = errPartialToolCall
	}
	return u, content, hasTool, serr
}

func (c *Client) buildProtocolBody(msgs []Message, tools []ToolDef, temp float64, maxTokens int, stream bool) ([]byte, error) {
	switch c.protocol() {
	case core.ProtocolResponses:
		return c.buildResponsesBody(msgs, tools, temp, maxTokens, stream)
	case core.ProtocolAnthropic:
		return c.buildAnthropicBody(msgs, tools, temp, maxTokens, stream)
	case core.ProtocolGemini:
		return c.buildGeminiBody(msgs, tools, temp, maxTokens, stream)
	default:
		return nil, fmt.Errorf("llm: 非 Chat 协议分发收到 %q", c.Protocol)
	}
}

func (c *Client) readWholeProtocol(resp *http.Response, h Handlers) (Usage, string, bool, error) {
	switch c.protocol() {
	case core.ProtocolResponses:
		return c.readWholeResponses(resp, h)
	case core.ProtocolAnthropic:
		return c.readWholeAnthropic(resp, h)
	case core.ProtocolGemini:
		return c.readWholeGemini(resp, h)
	default:
		return Usage{}, "", false, fmt.Errorf("llm: 非 Chat 协议分发收到 %q", c.Protocol)
	}
}

func (c *Client) readStreamProtocol(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response, h Handlers) (Usage, string, bool, error) {
	switch c.protocol() {
	case core.ProtocolResponses:
		return c.readStreamResponses(ctx, cancelStream, resp, h)
	case core.ProtocolAnthropic:
		return c.readStreamAnthropic(ctx, cancelStream, resp, h)
	case core.ProtocolGemini:
		return c.readStreamGemini(ctx, cancelStream, resp, h)
	default:
		return Usage{}, "", false, fmt.Errorf("llm: 非 Chat 协议分发收到 %q", c.Protocol)
	}
}

// scanProtocolSSE 读取 SSE 并逐事件回调，带与 Chat 协议一致的空闲看门狗。
// 返回是否见到 [DONE]；handler 返回 stop=true 或 error 时提前结束。
func (c *Client) scanProtocolSSE(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response,
	handle func(eventName, payload string) (bool, error)) (bool, error) {

	act := &streamActivity{lastNano: time.Now().UnixNano()}
	var idleTimedOut int32

	scanner := bufio.NewScanner(&activityReader{r: resp.Body, act: act})
	scanner.Buffer(make([]byte, 0, 64*1024), maxSSELineBytes)

	idleLimit := c.streamIdleTimeout()
	tickInterval := c.WatchdogInterval
	if tickInterval <= 0 {
		tickInterval = 5 * time.Second
	}
	if half := idleLimit / 2; half > 0 && tickInterval > half {
		tickInterval = half
	}
	if tickInterval < 5*time.Millisecond {
		tickInterval = 5 * time.Millisecond
	}
	idleDone := make(chan struct{})
	core.SafeGo("llm/protocol.go:idle-watchdog", func() {
		t := time.NewTicker(tickInterval)
		defer t.Stop()
		for {
			select {
			case <-idleDone:
				return
			case <-t.C:
				if time.Now().UnixNano()-atomicLoad64(&act.lastNano) >= int64(idleLimit) {
					atomic.StoreInt32(&idleTimedOut, 1)
					if cancelStream != nil {
						cancelStream()
					} else {
						_ = resp.Body.Close()
					}
					return
				}
			}
		}
	})
	defer close(idleDone)

	sawDone := false
	eventName := ""
	var dataLines bytes.Buffer
	flush := func() (bool, error) {
		if dataLines.Len() == 0 {
			eventName = ""
			return false, nil
		}
		payload := dataLines.String()
		event := eventName
		dataLines.Reset()
		eventName = ""
		if payload == "[DONE]" {
			sawDone = true
			return true, nil
		}
		return handle(event, payload)
	}

	var handlerErr error
	stopped := false
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			stop, err := flush()
			if err != nil {
				handlerErr = err
				break
			}
			if stop {
				stopped = true
				break
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			payload := strings.TrimPrefix(line, "data:")
			payload = strings.TrimPrefix(payload, " ")
			if dataLines.Len() > 0 {
				_ = dataLines.WriteByte('\n')
			}
			_, _ = dataLines.WriteString(payload)
		}
	}
	if handlerErr == nil && !stopped {
		if _, err := flush(); err != nil {
			handlerErr = err
		}
	}
	if handlerErr != nil {
		return sawDone, handlerErr
	}
	if atomic.LoadInt32(&idleTimedOut) != 0 {
		return sawDone, &StreamIdleError{Duration: idleLimit, WaitFirst: atomic.LoadInt32(&act.gotBytes) == 0}
	}
	if err := scanner.Err(); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return sawDone, ctx.Err()
		}
		return sawDone, err
	}
	return sawDone, nil
}
