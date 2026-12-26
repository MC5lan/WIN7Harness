// Package llm 提供与 OpenAI Chat Completions 协议完全兼容的流式客户端。
// 任何实现了 /v1/chat/completions 的服务（DeepSeek、Moonshot、通义、GLM、
// SiliconFlow、Ollama、LM Studio、vLLM、llama.cpp server、one-api 等）都可直接使用。
package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"win7harness/internal/core"
)

// Message 对话消息。
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	Reasoning  string     `json:"reasoning_content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Parts 多模态内容段（图片等）。为空时消息按纯文本发送；
	// 序列化逻辑见 multimodal.go 的 MarshalJSON。
	Parts []Part `json:"-"`
	// 仅本地 UI 使用，不序列化
	Hidden bool `json:"-"`
	// Cache 表示把这条 system 消息按 Anthropic 风格 content block 发送，
	// 并附带 cache_control: ephemeral。仅对支持的网关启用；普通消息保持字符串。
	Cache bool `json:"-"`
	// Interrupted 标记这条 assistant 消息是用户插话/中断时保留的截断草稿。
	// 仅用于本地持久化与界面展示；发给模型前由 wireMessages 清除。
	Interrupted bool `json:"interrupted,omitempty"`
	// Steer 标记这条 user 消息是生成途中插入的“插话”。
	// 仅用于本地持久化与界面展示；发给模型前由 wireMessages 改写为带说明的普通消息。
	Steer bool `json:"is_steer,omitempty"`
}

// ToolCall 模型发起的工具调用。
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
	// ThoughtSignature 是 Gemini 思考模型的函数调用签名（其他协议为空）。
	// 回放历史时必须原样带回对应的 functionCall part，否则 Gemini 3 等模型会拒绝工具调用。
	ThoughtSignature string `json:"thought_signature,omitempty"`
}

// FunctionCall 工具调用内容。
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDef 工具定义（JSON Schema）。
type ToolDef struct {
	Type     string      `json:"type"`
	Function ToolFuncDef `json:"function"`
}

// ToolFuncDef 工具函数描述。
type ToolFuncDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Usage token 用量。
//
// CachedTokens / CacheWriteTokens 是提示缓存的命中与写入学段：
// 各家字段名不同（OpenAI 的 prompt_tokens_details.cached_tokens、
// DeepSeek 的 prompt_cache_hit_tokens、Anthropic 的 cache_read_input_tokens），
// 统一在 usageUnmarshal 里归一，上层只认这两个值。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	CachedTokens     int `json:"cached_tokens,omitempty"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// Client 是模型 API 客户端，可按 Protocol 使用 OpenAI Chat Completions、
// OpenAI Responses、Anthropic Messages 或 Google Gemini 协议。
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	Org     string
	// Protocol 选择模型 API 协议：空/chat 为 OpenAI Chat Completions（默认），
	// responses 为 OpenAI Responses API，anthropic 为 Anthropic Messages，
	// gemini 为 Google Gemini generateContent。
	Protocol string
	// SessionID 是 OpenCode Go 要求的稳定会话标识（x-opencode-session）。
	// 每个会话一个，用于上游路由与提示缓存；其他端点忽略此字段。
	SessionID string
	// PromptCache 控制是否给 system 消息附加 Anthropic 风格 cache_control：
	// off / auto / anthropic。auto 只在已知支持的网关上启用，避免普通端点 400。
	PromptCache string
	// mergeSystem 记录端点是否只接受一条位于开头的 system 消息（1 = 是）。
	// 一些 OpenAI 兼容端点会以 400 "system message must be at the beginning"
	// 拒绝「稳定段 + 动态段」两条 system 消息；首次撞上时自动合并重发，
	// 成功后记住，后续请求直接合并，不再多打一次必失败的请求。
	mergeSystem int32
	// ReasoningEffort 是 OpenAI 兼容的思考强度扩展：auto/空表示不发送，
	// low / medium / high 会写入请求体；不支持该字段的端点由 degrade 自动去掉。
	ReasoningEffort  string
	Timeout          time.Duration
	IdleTimeout      time.Duration
	WatchdogInterval time.Duration

	// RetryBase 是重试退避的基础间隔（0 用默认 1s），MaxRetries 是重试次数
	// （0 用默认 3，负数表示关闭重试）。测试里调小以加快速度。
	RetryBase  time.Duration
	MaxRetries int

	tr   *http.Transport
	http *http.Client
}

func reasoningEffort(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "low", "medium", "high":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return ""
	}
}

func (c *Client) retryBase() time.Duration {
	if c.RetryBase > 0 {
		return c.RetryBase
	}
	return defaultRetryBase
}

func (c *Client) streamIdleTimeout() time.Duration {
	if c != nil && c.IdleTimeout > 0 {
		return c.IdleTimeout
	}
	if c != nil && c.Timeout > 0 {
		return c.Timeout
	}
	return 300 * time.Second
}

func (c *Client) streamTotalTimeout() time.Duration {
	var base time.Duration
	if c != nil {
		base = c.Timeout
	}
	if base <= 0 {
		base = 300 * time.Second
	}
	total := base * 4
	if base >= 30*time.Second && total < 30*time.Minute {
		total = 30 * time.Minute
	}
	return total
}

func (c *Client) maxRetries() int {
	switch {
	case c.MaxRetries < 0:
		return 0
	case c.MaxRetries == 0:
		return 3
	}
	return c.MaxRetries
}

// New 创建客户端（TLS 使用系统池 + 内置根证书兜底）。
func New(baseURL, apiKey, model string, timeout time.Duration) *Client {
	c, err := NewWithTLS(baseURL, apiKey, model, timeout, TLSOptions{})
	if err != nil {
		// 内置兜底配置理论上不会失败，真失败时退回无自定义 TLS 的客户端，
		// 报错留给实际请求阶段（错误信息更贴近用户操作）。
		c = &Client{}
		c.BaseURL = core.NormalizeBaseURL(baseURL)
		c.APIKey = strings.TrimSpace(apiKey)
		c.Model = core.NormalizeModelID(c.BaseURL, model)
		c.SessionID = newSessionID()
		c.Timeout = timeout
		if c.Timeout <= 0 {
			c.Timeout = 300 * time.Second
		}
		c.tr = newTransport(nil, c.Timeout)
		c.http = &http.Client{Transport: c.tr}
	}
	return c
}

// NewWithTLS 创建客户端并显式指定 TLS 设置。
func NewWithTLS(baseURL, apiKey, model string, timeout time.Duration, tlsOpt TLSOptions) (*Client, error) {
	baseURL = core.NormalizeBaseURL(baseURL)
	model = core.NormalizeModelID(baseURL, model)
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	tlsCfg, err := NewTLSConfig(tlsOpt)
	if err != nil {
		return nil, err
	}
	c := &Client{
		BaseURL:   baseURL,
		APIKey:    strings.TrimSpace(apiKey),
		Model:     model,
		SessionID: newSessionID(),
		Timeout:   timeout,
		tr:        newTransport(tlsCfg, timeout),
	}
	c.init()
	return c, nil
}

func (c *Client) init() {
	if c.tr == nil {
		// 兜底分支（NewTLSConfig 理论上不会失败）：仍然给一个完整 TLS 配置，
		// 否则就是“裸 TLS + 无下限 + 无内置根”的客户端——
		// 与本设计的兜底意图直接相反。顺序与 NewTLSConfig 一致：内置根优先。
		pool := x509.NewCertPool()
		_ = addPEM(pool, bundledRoots)
		_ = addPEM(pool, systemCertsPEM())
		if len(pool.Subjects()) == 0 {
			if sys, perr := x509.SystemCertPool(); perr == nil && sys != nil {
				pool = sys
			}
		}
		c.tr = newTransport(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, c.Timeout)
	}
	c.http = &http.Client{Transport: c.tr}
}

// newTransport 统一的 HTTP 传输层：系统代理 + TLS 配置。
// 注意：不在此开启 TLS 会话缓存（ClientSessionCache）——经拦截型网关实测
// 会话票据会让网关在聊天渠道直接 401；且 LLM 串行调用几乎用不上握手复用。
func newTransport(tlsCfg *tls.Config, headerTimeout time.Duration) *http.Transport {
	if headerTimeout <= 0 {
		headerTimeout = 300 * time.Second
	}
	return &http.Transport{
		Proxy: systemProxy(),
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// 不强开 HTTP/2：实测（2026-11，v1.30.0 自检）部分 OpenAI 兼容网关
		// 收到 h2 请求会在入口网关直接 401（"governor"），而 h1 一切正常。
		// 退回默认行为 = h1；Safe for Win7 且与 v1.29.x 行为一致。
		ResponseHeaderTimeout: headerTimeout,
		DisableCompression:    false,
		TLSClientConfig:       tlsCfg,
	}
}

// Handlers 流式回调。所有回调都在调用 Chat 的 goroutine 中串行触发。
type Handlers struct {
	OnReasoning func(string)
	OnContent   func(string)
	// OnToolCall 在流结束时对每个完整工具调用回调一次
	OnToolCall func(name, args, id string)
	// OnToolCallExt 与 OnToolCall 相同，但携带协议扩展字段（如 Gemini 工具调用的
	// ThoughtSignature）。非空时优先于 OnToolCall。
	OnToolCallExt func(ToolCall)
	OnUsage       func(Usage)
	// OnFinish 在收到 finish_reason 时回调（如 stop / length / tool_calls）。
	// length 表示输出被 max_tokens 截断，调用方应丢弃工具调用并提示用户。
	OnFinish func(reason string)
}

// ChatRequest 内部请求体。
type chatRequest struct {
	Model           string         `json:"model"`
	Messages        []Message      `json:"messages"`
	Stream          bool           `json:"stream"`
	Temperature     float64        `json:"temperature,omitempty"`
	MaxTokens       int            `json:"max_tokens,omitempty"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	Tools           []ToolDef      `json:"tools,omitempty"`
	ToolChoice      string         `json:"tool_choice,omitempty"`
	StreamOpt       *streamOptions `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role             string          `json:"role"`
			Content          string          `json:"content"`
			ReasoningContent string          `json:"reasoning_content"`
			Reasoning        string          `json:"reasoning"`
			ToolCalls        []toolCallDelta `json:"tool_calls"`
		} `json:"delta"`
		Message struct {
			Content          string          `json:"content"`
			ReasoningContent string          `json:"reasoning_content"`
			Reasoning        string          `json:"reasoning"`
			ToolCalls        []toolCallDelta `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type toolCallDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// APIError 表示服务端返回的错误。
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Status == 407 {
		msg := "代理要求认证（NTLM/Kerberos 集成认证由本机 SSPI 转发桥自动处理；若仍失败，请检查系统代理/代理模式配置或桥是否启动，也可改用 Basic 代理、VPN/透明网关）"
		if e.Message != "" {
			msg += "：" + e.Message
		}
		return "HTTP 407: " + msg
	}
	if e.Message == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
}

// Endpoint 返回当前协议流式请求的完整地址（兼容用户只填根域名的情形）。
func (c *Client) Endpoint() string {
	switch c.protocol() {
	case core.ProtocolResponses:
		return c.responsesEndpoint()
	case core.ProtocolAnthropic:
		return c.anthropicEndpoint()
	case core.ProtocolGemini:
		return c.geminiEndpoint(true)
	default:
		return c.chatEndpoint()
	}
}

// cleartextAPIKeyWarn 判断端点是否走明文且不在回环/私网内；是则返回警告文案。
func cleartextAPIKeyWarn(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return ""
	}
	h := u.Hostname()
	if isLocalHostname(h) {
		return "" // localhost/127.0.0.1/::1/私网地址：局域网自建，明文可接受
	}
	return fmt.Sprintf("端点 %s 使用明文 http 且不在私网内：API Key 会被明文发出去，请改用 https 或局域网地址", u.Host)
}

// isLocalHostname 判断主机名是否明显是本机或私网。
func isLocalHostname(h string) bool {
	h = strings.ToLower(strings.Trim(h, "[]"))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	for _, p := range []string{"10.", "192.168.", "169.254.", "fd", "fc", "fe80"} {
		if strings.HasPrefix(h, p) {
			return true
		}
	}
	// 172.16.0.0/12：第二个字节 16~31
	if strings.HasPrefix(h, "172.") {
		parts := strings.Split(h, ".")
		if len(parts) >= 2 {
			if n, err := strconv.Atoi(parts[1]); err == nil && n >= 16 && n <= 31 {
				return true
			}
		}
	}
	return false
}

func newSessionID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "win7h-" + hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("win7h-%d", time.Now().UnixNano())
}

// shouldCacheSystem 判断本次请求是否启用 Anthropic 风格 cache_control。
// auto 只对已知会解析该字段的网关/模型启用；不认识的一律保持纯字符串，
// 避免把合法请求变成 400。
func (c *Client) shouldCacheSystem() bool {
	switch strings.ToLower(strings.TrimSpace(c.PromptCache)) {
	case "1", "on", "true", "anthropic":
		return true
	case "off", "0", "false":
		return false
	}
	base := strings.ToLower(c.BaseURL)
	model := strings.ToLower(c.Model)
	if strings.Contains(base, "openrouter.ai") {
		return strings.Contains(model, "anthropic/") || strings.Contains(model, "claude")
	}
	if strings.Contains(base, "anthropic") {
		return true
	}
	return false
}

// markPromptCache 只给 system 消息打缓存标记；system 在消息列表最前面，
// 缓存它等价于缓存稳定前缀（历史与工具结果仍按普通消息发送）。
func (c *Client) markPromptCache(msgs []Message) {
	if !c.shouldCacheSystem() || len(msgs) == 0 || msgs[0].Role != "system" {
		return
	}
	msgs[0].Cache = true
}

// systemMerged 报告本客户端是否已确认端点只接受单条 system 消息。
func (c *Client) systemMerged() bool { return atomic.LoadInt32(&c.mergeSystem) != 0 }

// noteSystemMerged 记住端点要求单条、且位于开头的 system 消息。
func (c *Client) noteSystemMerged() { atomic.StoreInt32(&c.mergeSystem, 1) }

// mergeSystemMessages 把列表里的 system 消息合并成开头的一条，其余消息保持原顺序。
// buildContext 有意把系统提示拆成「稳定段 + 动态段」两条，以便缓存稳定前缀；
// 但部分 OpenAI 兼容端点只接受一条、且必须位于首位的 system 消息
// （400 "system message must be at the beginning"），合并是兼容这类端点的标准做法。
// 返回新切片与是否发生变化；不修改入参。
func mergeSystemMessages(msgs []Message) ([]Message, bool) {
	first, count := -1, 0
	for i := range msgs {
		if msgs[i].Role == "system" {
			if first < 0 {
				first = i
			}
			count++
		}
	}
	if count == 0 || (count == 1 && first == 0) {
		return msgs, false
	}

	merged := Message{Role: "system"}
	var text []string
	for _, m := range msgs {
		if m.Role != "system" {
			continue
		}
		if t := strings.TrimSpace(m.Content); t != "" {
			text = append(text, t)
		}
		merged.Parts = append(merged.Parts, m.Parts...)
		merged.Cache = merged.Cache || m.Cache
	}
	merged.Content = strings.Join(text, "\n\n")

	out := make([]Message, 0, len(msgs)-count+1)
	out = append(out, merged)
	for _, m := range msgs {
		if m.Role != "system" {
			out = append(out, m)
		}
	}
	return out, true
}

// systemMessageOrderErr 判断 400 是否在说 system 消息的位置/数量不合法
// （例如 "system message must be at the beginning"）。只认明确的措辞，
// 避免把其它 system 相关错误（如提示过长）也当成可合并修复的问题。
func systemMessageOrderErr(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	low := strings.ToLower(apiErr.Message)
	if !strings.Contains(low, "system") {
		return false
	}
	return strings.Contains(low, "beginning") ||
		strings.Contains(low, "first message") ||
		strings.Contains(low, "must be first") ||
		strings.Contains(low, "only one")
}

// setHeaders 按协议统一认证与扩展请求头。OpenCode Go 要求稳定会话 ID；
// Anthropic 用 x-api-key + anthropic-version，Gemini 用 x-goog-api-key。
func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("User-Agent", "WIN7Harness/"+core.Version)
	switch c.protocol() {
	case core.ProtocolAnthropic:
		if c.APIKey != "" {
			req.Header.Set("x-api-key", c.APIKey)
		}
		req.Header.Set("anthropic-version", "2023-06-01")
		return
	case core.ProtocolGemini:
		if c.APIKey != "" {
			req.Header.Set("x-goog-api-key", c.APIKey)
		}
		return
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	if c.Org != "" {
		req.Header.Set("OpenAI-Organization", c.Org)
	}
	if core.IsOpenCodeGo(c.BaseURL) {
		sid := c.SessionID
		if sid == "" {
			sid = newSessionID()
		}
		req.Header.Set("x-opencode-session", sid)
	}
}

func (c *Client) newRequest(ctx context.Context, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// http:// 且目标不是回环/私网：API Key 会以明文 Bearer 出网，
	// 不拒绝（局域网自建服务是合法场景），但必须让用户知道。
	if warn := cleartextAPIKeyWarn(c.Endpoint()); warn != "" {
		core.Logf("llm: %s", warn)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	c.setHeaders(req)
	return req, nil
}

// Chat 发起一次流式对话。stop 用于外部取消（用户点停止）。
func (c *Client) Chat(ctx context.Context, msgs []Message, tools []ToolDef,
	temp float64, maxTokens int, h Handlers) (Usage, error) {
	// 断线续写的细节在 resume.go：连接中途断开且已收到部分正文时自动接上。
	return c.ChatWithResume(ctx, msgs, tools, temp, maxTokens, h)
}

func (c *Client) do(ctx context.Context, body []byte) (*http.Response, error) {
	var resp *http.Response
	var err error
	// 建连阶段允许重试：限流、上游 5xx、网络抖动各退避再试，最多 3 次。
	for attempt := 0; ; attempt++ {
		resp, err = c.tryPost(ctx, body)
		if err == nil && !retryableStatus(resp.StatusCode) {
			break
		}
		if attempt >= c.maxRetries() {
			break
		}
		var wait time.Duration
		if err != nil {
			if !retryableNetErr(ctx, err) {
				break
			}
			wait = backoff(c.retryBase(), attempt)
			core.Logf("llm: 建连失败，第 %d 次重试，等待 %v：%v", attempt+1, wait, err)
		} else {
			wait = retryAfter(resp.Header)
			if wait <= 0 {
				wait = backoff(c.retryBase(), attempt)
			}
			core.Logf("llm: 上游返回 %d，第 %d 次重试，等待 %v", resp.StatusCode, attempt+1, wait)
			// Drain the complete retry response before closing it. Merely reading
			// the first few KB prevents net/http from reusing the keep-alive
			// connection, so every retry pays a new TCP/TLS handshake.
			drainResponse(resp)
		}
		if !sleepCtx(ctx, wait) {
			if err != nil {
				return nil, FriendlyNetErr(err)
			}
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, FriendlyNetErr(err)
	}
	if resp.StatusCode >= 400 {
		data := readResponseError(resp)
		msg := extractErr(data)
		// 端点不支持 tools / max_tokens / stream_options 等参数时按协议自动降级重试一次
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			if trimmed, stripped, changed := c.degradeBody(body, msg); changed {
				core.Logf("llm: 上游 %d，已自动降级重试（剥离 %s 后重发一次）", resp.StatusCode, strings.Join(stripped, "、"))
				resp2, err2 := c.tryPost(ctx, trimmed)
				if err2 == nil && resp2.StatusCode < 400 {
					return resp2, nil
				}
				if resp2 != nil {
					d2 := readResponseError(resp2)
					return nil, &APIError{Status: resp2.StatusCode, Message: extractErr(d2)}
				}
			}
		}
		return nil, &APIError{Status: resp.StatusCode, Message: msg}
	}
	return resp, nil
}

const maxErrorBodyBytes = 8192

// drainResponse consumes and closes a response so the HTTP transport can put
// the connection back in its idle pool.
func drainResponse(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

// readResponseError keeps a bounded diagnostic snippet while draining any
// remaining bytes for connection reuse.
func readResponseError(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return data
}

func (c *Client) tryPost(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := c.newRequest(ctx, body)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

func extractErr(data []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
	}
	if json.Unmarshal(data, &e) == nil {
		if e.Error.Message != "" {
			return e.Error.Message
		}
		if e.Message != "" {
			return e.Message
		}
		if e.Detail != "" {
			return e.Detail
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// degrade 去掉可能导致 400 的高级参数。
func degrade(body []byte, errMsg string) ([]byte, []string, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return body, nil, false
	}
	low := strings.ToLower(errMsg)
	var stripped []string
	changed := false
	if strings.Contains(low, "tool") || strings.Contains(low, "function") {
		delete(m, "tools")
		delete(m, "tool_choice")
		stripped = append(stripped, "tools", "tool_choice")
		changed = true
	}
	if strings.Contains(low, "max_tokens") || strings.Contains(low, "max_completion") {
		delete(m, "max_tokens")
		stripped = append(stripped, "max_tokens")
		changed = true
	}
	if strings.Contains(low, "stream_options") {
		delete(m, "stream_options")
		stripped = append(stripped, "stream_options")
		changed = true
	}
	if strings.Contains(low, "temperature") {
		delete(m, "temperature")
		stripped = append(stripped, "temperature")
		changed = true
	}
	if strings.Contains(low, "reasoning") || strings.Contains(low, "thinking") {
		delete(m, "reasoning_effort")
		stripped = append(stripped, "reasoning_effort")
		changed = true
	}
	if !changed {
		// 未知原因：不再盲目降级。
		// 此前会把 tools 整个剥掉再发一次——模型失去工具能力、任务照样跑完、
		// 用户却以为模型"不肯用工具"，且这次重发额外计费。现在按原错误返回。
		return body, nil, false
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body, nil, false
	}
	return out, stripped, true
}

// sanitize 清理非法消息（空 tool_calls 等），并按角色顺序保证 tool 消息有对应调用。
func sanitize(msgs []Message) []Message {
	out := make([]Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Role == "assistant" && m.Content == "" && len(m.ToolCalls) == 0 {
			continue
		}
		if m.Role == "tool" && m.ToolCallID == "" {
			continue
		}
		if m.Role == "assistant" {
			for i := range m.ToolCalls {
				if m.ToolCalls[i].Type == "" {
					m.ToolCalls[i].Type = "function"
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// SteerInstruction 是插话消息发给模型前统一追加的说明。只在本地序列化前注入，
// 不写进会话正文（界面/导出仍显示用户原话）。
const SteerInstruction = "[用户在你上一条回复生成途中追加了消息；上一条若未完成，已作为截断草稿保留在上文。请先阅读草稿与用户插话，按插话要求修正方向后继续回答；此前已经执行的工具改动不会回滚，不要重复已完成的写入。]"

// SteerHistoryTag 是已经沉淀为历史的旧插话所保留的极简静态标签。
// 旧插话不再重复注入整段 SteerInstruction，既符合多轮语义，也避免每轮请求
// 都在历史中部改写长文本、破坏 Prompt Cache 前缀。
const SteerHistoryTag = "[途中插话] "

// wireMessages 返回真正发给模型的消息：清理非法结构，剥掉本地保存的
// reasoning_content 与插话/截断标记（见 Message.MarshalJSON），并给插话消息加上说明。
// 若插话消息前面紧邻的也是 user 消息（例如上一轮没有留下截断草稿），合并成一条，
// 兼容要求 user/assistant 严格交替的端点。
// 不修改入参 msgs 及其 Parts 底层数组。
func wireMessages(msgs []Message) []Message {
	out := sanitize(msgs)
	// 最后一条插话：只有它（且尚未被后续 assistant 完整回复消费）需要完整指令；
	// 其它历史插话只保留静态标签。
	lastSteer := -1
	for i := range out {
		if out[i].Steer {
			lastSteer = i
		}
	}
	lastSteerActive := lastSteer >= 0
	if lastSteerActive {
		for i := lastSteer + 1; i < len(out); i++ {
			m := out[i]
			if m.Role == "assistant" && !m.Interrupted && len(m.ToolCalls) == 0 {
				lastSteerActive = false
				break
			}
		}
	}
	filtered := make([]Message, 0, len(out))
	for i := range out {
		m := out[i]
		m.Reasoning = ""
		m.Interrupted = false
		steer := m.Steer
		m.Steer = false
		if steer {
			text := m.Content
			if i == lastSteer && lastSteerActive {
				text = SteerInstruction + "\n\n" + text
			} else {
				text = SteerHistoryTag + text
			}
			if len(filtered) > 0 && filtered[len(filtered)-1].Role == "user" {
				last := &filtered[len(filtered)-1]
				last.Content = strings.TrimRight(last.Content, "\n") + "\n\n" + text
				if len(m.Parts) > 0 {
					// 合并 Part 时复制到新切片，绝不 append 进入参共享的底层数组。
					parts := make([]Part, 0, len(last.Parts)+len(m.Parts))
					parts = append(parts, last.Parts...)
					parts = append(parts, m.Parts...)
					last.Parts = parts
				}
				continue
			}
			m.Content = text
		}
		filtered = append(filtered, m)
	}
	return filtered
}

const (
	maxContentBytes  = 8 << 20 // 单次回复正文上限 8MB
	maxToolArgsBytes = 1 << 20 // 单个工具调用参数上限 1MB
	// SSE providers may coalesce a whole completion into one data line. Leave
	// room for JSON framing while keeping Scanner bounded; decoded content is
	// still capped by maxContentBytes below.
	maxSSELineBytes = maxContentBytes + 64<<10
)

// StreamIdleError 表示流式响应在规定空闲时间内未收到任何新字节。
type StreamIdleError struct {
	Duration  time.Duration
	WaitFirst bool // true = 等待首包（prefill/排队）；false = 流式输出中途静默
}

func (e *StreamIdleError) Error() string {
	var durStr string
	if e.Duration >= time.Second {
		durStr = fmt.Sprintf("%ds", int(e.Duration.Round(time.Second)/time.Second))
	} else {
		durStr = e.Duration.Round(time.Millisecond).String()
	}
	if e.WaitFirst {
		return fmt.Sprintf("等待模型首包响应超时（连续 %s 未收到数据，可能是大上下文预填充、服务端排队或模型推理过慢）", durStr)
	}
	return fmt.Sprintf("流式输出中途超时（连续 %s 未收到新数据，连接已安全中止）", durStr)
}

// streamActivity 堆分配以保证 64 位原子字段在 32 位 386 架构下 8 字节对齐。
type streamActivity struct {
	lastNano int64
	gotBytes int32
}

type activityReader struct {
	r   io.Reader
	act *streamActivity
}

func (a *activityReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		atomicStore64(&a.act.lastNano, time.Now().UnixNano())
		atomic.StoreInt32(&a.act.gotBytes, 1)
	}
	return n, err
}

func (c *Client) readSSETraced(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response, h Handlers) (Usage, string, bool, error) {
	var usage Usage
	var contentBuf strings.Builder
	var reasoningBuf strings.Builder

	type acc struct {
		id      string
		name    string
		args    strings.Builder
		emitted bool
	}
	calls := map[int]*acc{}
	var order []int

	act := &streamActivity{lastNano: time.Now().UnixNano()}
	var idleTimedOut int32

	scanner := bufio.NewScanner(&activityReader{r: resp.Body, act: act})
	scanner.Buffer(make([]byte, 0, 64*1024), maxSSELineBytes)

	// 判断"这条流是正常说完的，还是半路被掐断的"：
	// 正常结束时服务端一定会给出 [DONE] 或 finish_reason，两者都没有就到 EOF 的，
	// 属于静默截断（代理超时、NAT 断链最常见），必须当错误处理才能触发续写。
	sawDone := false
	sawFinish := false
	finishSent := false
	malformed := 0

	// 空闲看门狗：按 streamIdleTimeout() 检测流静默，触发时通过 cancelStream() 线程安全地中止请求。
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
	core.SafeGo("llm/client.go:idle-watchdog", func() {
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

	// SSE 规范（WHATWG §服务器发送事件）：一个事件块由多行组成，
	// 以空行分隔；同一事件里多个 data: 行必须用 \n 拼接后再解析。
	// 之前按"一行 data 即一个完整 JSON"处理，多行 data 会被拆成两半、
	// 两次解析失败、正文无声丢失。
	type event struct{ data bytes.Buffer }
	var cur event
	flush := func() (done bool, err error) {
		if cur.data.Len() == 0 {
			return false, nil
		}
		payload := cur.data.Bytes()
		if bytes.Equal(payload, []byte("[DONE]")) {
			cur.data.Reset()
			sawDone = true
			return true, nil
		}
		var ch chatChunk
		if err := json.Unmarshal(payload, &ch); err != nil {
			cur.data.Reset()
			malformed++
			return false, nil
		}
		cur.data.Reset()
		if ch.Error != nil && ch.Error.Message != "" {
			return false, &APIError{Status: 200, Message: ch.Error.Message}
		}
		if ch.Usage != nil {
			usage = *ch.Usage
		}
		for _, choice := range ch.Choices {
			if choice.FinishReason != "" {
				sawFinish = true
				if !finishSent {
					finishSent = true
					if h.OnFinish != nil {
						h.OnFinish(choice.FinishReason)
					}
				}
			}
			d := choice.Delta
			// 思考的字段名各家不同（reasoning_content / reasoning），
			// 且有的端点放在 delta、有的只在 message 里给一次。
			// 与正文/工具调用一样做回退，避免静默丢弃。
			reasoningText := d.ReasoningContent
			if reasoningText == "" {
				reasoningText = d.Reasoning
			}
			if reasoningText == "" {
				reasoningText = choice.Message.ReasoningContent
			}
			if reasoningText == "" {
				reasoningText = choice.Message.Reasoning
			}
			if reasoningText != "" {
				reasoningBuf.WriteString(reasoningText)
				if h.OnReasoning != nil {
					h.OnReasoning(reasoningText)
				}
			}
			content := d.Content
			if content == "" {
				content = choice.Message.Content
			}
			if content != "" {
				if contentBuf.Len()+len(content) > maxContentBytes {
					return false, &APIError{Status: 0, Message: "模型输出超过 8MB 上限，已中止（stream too large）"}
				}
				contentBuf.WriteString(content)
				if h.OnContent != nil {
					h.OnContent(content)
				}
			}
			tcs := d.ToolCalls
			if len(tcs) == 0 {
				tcs = choice.Message.ToolCalls
			}
			for _, tc := range tcs {
				a, ok := calls[tc.Index]
				if !ok {
					a = &acc{}
					calls[tc.Index] = a
					order = append(order, tc.Index)
				}
				if tc.ID != "" {
					a.id = tc.ID
				}
				if tc.Function.Name != "" {
					a.name = tc.Function.Name
				}
				if a.args.Len()+len(tc.Function.Arguments) > maxToolArgsBytes {
					return false, &APIError{Status: 0, Message: "工具调用参数超过 1MB 上限，已中止（stream too large）"}
				}
				a.args.WriteString(tc.Function.Arguments)
			}
		}
		return false, nil
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		switch {
		case line == "":
			// 空行 = 事件块结束
			done, err := flush()
			if err != nil {
				return usage, contentBuf.String(), len(order) > 0, err
			}
			if done {
				goto out
			}
			continue
		case strings.HasPrefix(line, ":"):
			// 注释行（心跳）
			continue
		case strings.HasPrefix(line, "event:"):
			// 事件名：本实现按 data 内的 type 字段区分，忽略 event 字段
			continue
		case strings.HasPrefix(line, "data:"):
			payload := strings.TrimPrefix(line, "data:")
			payload = strings.TrimPrefix(payload, " ")
			if cur.data.Len() > 0 {
				_ = cur.data.WriteByte('\n')
			}
			_, _ = cur.data.WriteString(payload)
		default:
			// 未知字段（id:/retry: 等）：忽略
			continue
		}
	}
	// 流结束时不足一个完整事件块：全部 flush
	if _, err := flush(); err != nil {
		return usage, contentBuf.String(), len(order) > 0, err
	}

out:
	if atomic.LoadInt32(&idleTimedOut) != 0 {
		return usage, contentBuf.String(), len(order) > 0, &StreamIdleError{
			Duration:  idleLimit,
			WaitFirst: atomic.LoadInt32(&act.gotBytes) == 0,
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return usage, contentBuf.String(), len(order) > 0, ctx.Err()
		}
		// 把已收到的正文一并带回：上层据此决定能不能续写
		return usage, contentBuf.String(), len(order) > 0, err
	}
	if malformed > 0 {
		core.Logf("llm: SSE 中有 %d 行解析失败（已跳过），正文完整性不保证", malformed)
		if contentBuf.Len() == 0 && reasoningBuf.Len() == 0 && len(order) == 0 {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", malformed)
		}
	}
	if !sawDone && !sawFinish {
		return usage, contentBuf.String(), len(order) > 0, io.ErrUnexpectedEOF
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	if h.OnToolCall != nil || h.OnToolCallExt != nil {
		for i, idx := range order {
			a := calls[idx]
			id := a.id
			if id == "" {
				id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
			}
			emitToolCall(h, id, a.name, a.args.String(), "")
		}
	}
	return usage, contentBuf.String(), len(order) > 0, nil
}

// atomicStore64 / atomicLoad64 封装 atomic 操作（llm 包避免直接依赖 sync/atomic 类型）。
func atomicStore64(p *int64, v int64) { atomic.StoreInt64(p, v) }
func atomicLoad64(p *int64) int64     { return atomic.LoadInt64(p) }

// readWhole 处理非流式（整包）响应。返回用量、正文与是否出现工具调用。
func (c *Client) readWhole(resp *http.Response, h Handlers) (Usage, string, bool, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Usage{}, "", false, err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content          string          `json:"content"`
				ReasoningContent string          `json:"reasoning_content"`
				Reasoning        string          `json:"reasoning"`
				ToolCalls        []toolCallDelta `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage *Usage `json:"usage"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Usage{}, "", false, fmt.Errorf("解析响应失败: %w", err)
	}
	var usage Usage
	if out.Usage != nil {
		usage = *out.Usage
	}
	if len(out.Choices) == 0 {
		return usage, "", false, errors.New("响应中没有 choices")
	}
	m := out.Choices[0].Message
	reasoning := m.ReasoningContent
	if reasoning == "" {
		reasoning = m.Reasoning
	}
	if reasoning != "" && h.OnReasoning != nil {
		h.OnReasoning(reasoning)
	}
	if m.Content != "" && h.OnContent != nil {
		h.OnContent(m.Content)
	}
	hasTool := len(m.ToolCalls) > 0
	if h.OnToolCall != nil || h.OnToolCallExt != nil {
		for _, tc := range m.ToolCalls {
			id := tc.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", time.Now().UnixNano())
			}
			emitToolCall(h, id, tc.Function.Name, tc.Function.Arguments, "")
		}
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	return usage, m.Content, hasTool, nil
}

// Ping 测试连通性：优先 GET /models，回退空对话。
func (c *Client) Ping(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.modelsURL(), nil)
	if err != nil {
		return "", err
	}
	c.setHeaders(req)
	ctx2, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req = req.WithContext(ctx2)
	resp, err := c.http.Do(req)
	if err != nil {
		// 不发“hi”测试对话回退：/models 连不上多半是网络/证书/代理问题，
		// 发对话只会在用户毫无察觉的情况下真实计费一次。
		return "", fmt.Errorf("连通性探测失败（无法到达 /models）：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 400 {
		var out struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			Models []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.Unmarshal(data, &out) == nil {
			if len(out.Data) > 0 {
				return fmt.Sprintf("连接成功，可用模型 %d 个（如 %s）", len(out.Data), out.Data[0].ID), nil
			}
			if len(out.Models) > 0 {
				id := out.Models[0].ID
				if id == "" {
					id = strings.TrimPrefix(out.Models[0].Name, "models/")
				}
				return fmt.Sprintf("连接成功，可用模型 %d 个（如 %s）", len(out.Models), id), nil
			}
		}
		return "连接成功", nil
	}
	// /models 走不通（404/401/5xx——部分 OpenAI 兼容网关对 /models 鉴权或路径处理与聊天接口不一致，
	// 实测有则 401 但 chat 渠道 200 的网关）：退回一次极短对话验证（max_tokens=1 ≈ 2 token），
	// 用 core.Logf 明示这笔最小验证，不静默烧钱也不误判“端点就废了”。
	modelsErr := fmt.Sprintf("HTTP %d", resp.StatusCode)
	ctx3, cancel2 := context.WithTimeout(ctx, 20*time.Second)
	defer cancel2()
	msgs := []Message{{Role: "user", Content: "hi"}}
	if _, err := c.Chat(ctx3, msgs, nil, 0, 16, Handlers{}); err != nil {
		return "", fmt.Errorf("连通性探测失败：/models 返回 %s，极短对话验证也失败：%w", modelsErr, err)
	}
	core.Logf("llm: /models 返回 %s，已退回一次极短对话验证连通性（max_tokens=1，约几个 token）", modelsErr)
	return "连接成功（/models 不可用，已通过极短对话验证）", nil
}

// ModelInfo 是 /models 返回的模型元信息（ID 与可选上下文窗口/最大输出上限）。
type ModelInfo struct {
	ID            string
	ContextWindow int
	MaxOutput     int
}

// ListModels 从 GET {base}/models 拉取模型 ID 列表。
// 只读元数据，不产生对话 token；端点不实现 /models 时返回错误，由界面提示用户手填。
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	infos, err := c.ListModelsWithMeta(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(infos))
	for i, info := range infos {
		ids[i] = info.ID
	}
	return ids, nil
}

// ListModelsWithMeta 从 GET {base}/models 拉取模型 ID 及可选的窗口/输出上限元数据。
func (c *Client) ListModelsWithMeta(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.modelsURL(), nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(req)
	ctx2, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req = req.WithContext(ctx2)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取模型列表失败：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		snip := strings.TrimSpace(string(data))
		if len([]rune(snip)) > 200 {
			snip = string([]rune(snip)[:200]) + "…"
		}
		if snip == "" {
			return nil, fmt.Errorf("拉取模型列表失败：HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("拉取模型列表失败：HTTP %d：%s", resp.StatusCode, snip)
	}
	type rawModel struct {
		ID                    string   `json:"id"`
		Name                  string   `json:"name"`
		ContextLength         int      `json:"context_length"`
		MaxModelLen           int      `json:"max_model_len"`
		ContextWindow         int      `json:"context_window"`
		InputTokenLimit       int      `json:"input_token_limit"`
		MaxOutputTokens       int      `json:"max_output_tokens"`
		MaxCompletionTokens   int      `json:"max_completion_tokens"`
		OutputTokenLimit      int      `json:"output_token_limit"`
		InputTokenLimitCamel  int      `json:"inputTokenLimit"`
		OutputTokenLimitCamel int      `json:"outputTokenLimit"`
		SupportedMethods      []string `json:"supportedGenerationMethods"`
		TopProvider           struct {
			ContextLength       int `json:"context_length"`
			MaxCompletionTokens int `json:"max_completion_tokens"`
			MaxOutputTokens     int `json:"max_output_tokens"`
		} `json:"top_provider"`
	}
	var out struct {
		Data   []rawModel `json:"data"`
		Models []rawModel `json:"models"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("模型列表不是合法 JSON：%w", err)
	}
	pickCtx := func(vals ...int) int {
		for _, v := range vals {
			if v >= 1024 && v <= 16_000_000 {
				return v
			}
		}
		return 0
	}
	pickOut := func(vals ...int) int {
		for _, v := range vals {
			if v >= 256 && v <= 2_000_000 {
				return v
			}
		}
		return 0
	}
	indexByID := map[string]int{}
	var infos []ModelInfo
	protocol := c.protocol()
	add := func(m rawModel) {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			id = strings.TrimSpace(m.Name)
		}
		if protocol == core.ProtocolGemini {
			id = strings.TrimPrefix(id, "models/")
			if len(m.SupportedMethods) > 0 && !geminiSupportsGenerate(m.SupportedMethods) {
				return
			}
		}
		if id == "" {
			return
		}
		cw := pickCtx(m.ContextLength, m.MaxModelLen, m.ContextWindow, m.InputTokenLimit, m.InputTokenLimitCamel, m.TopProvider.ContextLength)
		mo := pickOut(m.MaxOutputTokens, m.MaxCompletionTokens, m.OutputTokenLimit, m.OutputTokenLimitCamel, m.TopProvider.MaxCompletionTokens, m.TopProvider.MaxOutputTokens)
		if idx, ok := indexByID[id]; ok {
			if infos[idx].ContextWindow == 0 && cw > 0 {
				infos[idx].ContextWindow = cw
			}
			if infos[idx].MaxOutput == 0 && mo > 0 {
				infos[idx].MaxOutput = mo
			}
			return
		}
		indexByID[id] = len(infos)
		infos = append(infos, ModelInfo{
			ID:            id,
			ContextWindow: cw,
			MaxOutput:     mo,
		})
	}
	for _, m := range out.Data {
		add(m)
	}
	for _, m := range out.Models {
		add(m)
	}
	if len(infos) == 0 {
		return nil, fmt.Errorf("端点返回成功，但没有可识别的模型 ID")
	}
	return infos, nil
}

// WithModel 返回绑定到另一个模型的客户端副本，用于同一次会话里按任务
// 切换主/快模型。副本共用底层连接池与 TLS 配置，不会额外建连；
// 传空串时原样返回，方便调用方不必判空。
func (c *Client) WithModel(model string) *Client {
	if c == nil || model == "" || model == c.Model {
		return c
	}
	cp := *c
	cp.Model = model
	return &cp
}
