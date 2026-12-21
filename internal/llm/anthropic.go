package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"win7harness/internal/core"
)

// Anthropic Messages API（/v1/messages）请求与响应处理。

type anthropicTextBlock struct {
	Type         string        `json:"type"`
	Text         string        `json:"text"`
	CacheControl *CacheControl `json:"cache_control,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type anthropicImageBlock struct {
	Type   string               `json:"type"`
	Source anthropicImageSource `json:"source"`
}

type anthropicToolUseBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type anthropicToolResultBlock struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   any    `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens"`
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	System      any                `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	ToolChoice  any                `json:"tool_choice,omitempty"`
	Temperature *float64           `json:"temperature,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
	Thinking    *anthropicThinking `json:"thinking,omitempty"`
}

func anthropicImageBlockFromPart(url string) anthropicImageBlock {
	if mime, data, ok := splitDataURL(url); ok {
		return anthropicImageBlock{
			Type:   "image",
			Source: anthropicImageSource{Type: "base64", MediaType: mime, Data: data},
		}
	}
	return anthropicImageBlock{
		Type:   "image",
		Source: anthropicImageSource{Type: "url", URL: strings.TrimSpace(url)},
	}
}

func (c *Client) buildAnthropicBody(msgs []Message, tools []ToolDef, temp float64, maxTokens int, stream bool) ([]byte, error) {
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	req := anthropicRequest{
		Model:     c.Model,
		MaxTokens: maxTokens,
		Stream:    stream,
	}

	var systemTexts []string
	for _, m := range msgs {
		if m.Role == "system" {
			if text := messageText(m); strings.TrimSpace(text) != "" {
				systemTexts = append(systemTexts, text)
			}
		}
	}
	if len(systemTexts) > 0 {
		if c.shouldCacheSystem() {
			blocks := make([]anthropicTextBlock, 0, len(systemTexts))
			for i, text := range systemTexts {
				b := anthropicTextBlock{Type: "text", Text: text}
				if i == 0 {
					b.CacheControl = &CacheControl{Type: "ephemeral"}
				}
				blocks = append(blocks, b)
			}
			req.System = blocks
		} else {
			req.System = strings.Join(systemTexts, "\n\n")
		}
	}

	appendMsg := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == role {
			req.Messages[n-1].Content = append(req.Messages[n-1].Content, blocks...)
			return
		}
		req.Messages = append(req.Messages, anthropicMessage{Role: role, Content: blocks})
	}

	for _, m := range msgs {
		switch m.Role {
		case "user":
			var blocks []any
			if text := messageText(m); text != "" {
				blocks = append(blocks, anthropicTextBlock{Type: "text", Text: text})
			}
			for _, p := range m.Parts {
				if p.Type == "image_url" && p.ImageURL != nil && strings.TrimSpace(p.ImageURL.URL) != "" {
					blocks = append(blocks, anthropicImageBlockFromPart(p.ImageURL.URL))
				}
			}
			appendMsg("user", blocks)
		case "assistant":
			var blocks []any
			if text := messageText(m); text != "" {
				blocks = append(blocks, anthropicTextBlock{Type: "text", Text: text})
			}
			for i, tc := range m.ToolCalls {
				name := strings.TrimSpace(tc.Function.Name)
				if name == "" {
					continue
				}
				id := strings.TrimSpace(tc.ID)
				if id == "" {
					id = fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), i)
				}
				blocks = append(blocks, anthropicToolUseBlock{
					Type:  "tool_use",
					ID:    id,
					Name:  name,
					Input: toolArgsObject(tc.Function.Arguments),
				})
			}
			appendMsg("assistant", blocks)
		case "tool":
			appendMsg("user", []any{anthropicToolResultBlock{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Content:   messageText(m),
			}})
		}
	}
	if len(req.Messages) == 0 {
		return nil, fmt.Errorf("llm: 没有可发送的对话消息")
	}

	for _, t := range tools {
		name := strings.TrimSpace(t.Function.Name)
		if name == "" {
			continue
		}
		req.Tools = append(req.Tools, anthropicTool{
			Name:        name,
			Description: t.Function.Description,
			InputSchema: toolParameters(t.Function.Parameters),
		})
	}
	if len(req.Tools) > 0 {
		req.ToolChoice = map[string]string{"type": "auto"}
	}

	if eff := reasoningEffort(c.ReasoningEffort); eff != "" && maxTokens >= 2048 {
		budget := 0
		switch eff {
		case "low":
			budget = 1024
		case "medium":
			budget = 4096
		case "high":
			budget = 8192
		}
		if maxBudget := maxTokens - 1024; budget > maxBudget {
			budget = maxBudget
		}
		if budget >= 1024 {
			req.Thinking = &anthropicThinking{Type: "enabled", BudgetTokens: budget}
		}
	}
	if req.Thinking == nil {
		t := temp
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		req.Temperature = &t
	}
	return json.Marshal(req)
}

type anthropicUsage struct {
	InputTokens              *int `json:"input_tokens"`
	OutputTokens             *int `json:"output_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
}

func intPtrVal(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func (u *anthropicUsage) merge(raw *anthropicUsage) {
	if raw == nil {
		return
	}
	if raw.InputTokens != nil {
		u.InputTokens = raw.InputTokens
	}
	if raw.OutputTokens != nil {
		u.OutputTokens = raw.OutputTokens
	}
	if raw.CacheReadInputTokens != nil {
		u.CacheReadInputTokens = raw.CacheReadInputTokens
	}
	if raw.CacheCreationInputTokens != nil {
		u.CacheCreationInputTokens = raw.CacheCreationInputTokens
	}
}

func (u *anthropicUsage) toUsage() Usage {
	if u == nil {
		return Usage{}
	}
	in := intPtrVal(u.InputTokens)
	read := intPtrVal(u.CacheReadInputTokens)
	write := intPtrVal(u.CacheCreationInputTokens)
	outTok := intPtrVal(u.OutputTokens)
	prompt := in + read + write
	return Usage{
		PromptTokens:     prompt,
		CompletionTokens: outTok,
		TotalTokens:      prompt + outTok,
		CachedTokens:     read,
		CacheWriteTokens: write,
	}
}

type anthropicError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type anthropicContentBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

type anthropicResponse struct {
	Type       string                  `json:"type"`
	Content    []anthropicContentBlock `json:"content"`
	StopReason string                  `json:"stop_reason"`
	Usage      *anthropicUsage         `json:"usage"`
	Error      *anthropicError         `json:"error"`
}

func anthropicInputArgs(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "{}"
	}
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(s)) == nil {
		return buf.String()
	}
	return s
}

func anthropicFinishReason(stopReason string, hasTools bool) string {
	switch strings.ToLower(strings.TrimSpace(stopReason)) {
	case "end_turn", "stop_sequence", "pause_turn":
		return "stop"
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	case "refusal":
		return "content_filter"
	}
	if hasTools {
		return "tool_calls"
	}
	return "stop"
}

type anthropicBlockAcc struct {
	kind         string
	id           string
	name         string
	args         strings.Builder
	initialInput string
}

type anthropicStreamState struct {
	h          Handlers
	blocks     map[int]*anthropicBlockAcc
	content    strings.Builder
	reasoning  strings.Builder
	usage      anthropicUsage
	stopReason string
	sawStop    bool
	toolSeen   bool
	malformed  int
}

type anthropicStreamEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message *struct {
		StopReason string          `json:"stop_reason"`
		Usage      *anthropicUsage `json:"usage"`
	} `json:"message"`
	ContentBlock *anthropicContentBlock `json:"content_block"`
	Delta        *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *anthropicUsage `json:"usage"`
	Error *anthropicError `json:"error"`
}

func (st *anthropicStreamState) appendContent(s string) error {
	if s == "" {
		return nil
	}
	if st.content.Len()+len(s) > maxContentBytes {
		return &APIError{Status: 0, Message: "模型输出超过 8MB 上限，已中止（stream too large）"}
	}
	st.content.WriteString(s)
	if st.h.OnContent != nil {
		st.h.OnContent(s)
	}
	return nil
}

func (st *anthropicStreamState) appendReasoning(s string) {
	if s == "" {
		return
	}
	st.reasoning.WriteString(s)
	if st.h.OnReasoning != nil {
		st.h.OnReasoning(s)
	}
}

func (st *anthropicStreamState) blockAt(index int, kind string) *anthropicBlockAcc {
	if st.blocks == nil {
		st.blocks = map[int]*anthropicBlockAcc{}
	}
	acc := st.blocks[index]
	if acc == nil {
		acc = &anthropicBlockAcc{kind: kind}
		st.blocks[index] = acc
	}
	return acc
}

func (st *anthropicStreamState) handle(eventName, payload string) (bool, error) {
	var ev anthropicStreamEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		st.malformed++
		return false, nil
	}
	st.usage.merge(ev.Usage)
	typ := ev.Type
	if typ == "" {
		typ = eventName
	}
	switch typ {
	case "message_start":
		if ev.Message != nil {
			st.usage.merge(ev.Message.Usage)
			if ev.Message.StopReason != "" {
				st.stopReason = ev.Message.StopReason
			}
		}
	case "content_block_start":
		b := ev.ContentBlock
		if b == nil {
			return false, nil
		}
		acc := st.blockAt(ev.Index, b.Type)
		acc.kind = b.Type
		if b.ID != "" {
			acc.id = b.ID
		}
		if b.Name != "" {
			acc.name = b.Name
		}
		switch b.Type {
		case "text":
			if b.Text != "" {
				return false, st.appendContent(b.Text)
			}
		case "thinking":
			if b.Thinking != "" {
				st.appendReasoning(b.Thinking)
			}
		case "tool_use":
			st.toolSeen = true
			if len(bytes.TrimSpace(b.Input)) > 0 {
				acc.initialInput = strings.TrimSpace(string(b.Input))
			}
		}
	case "content_block_delta":
		if ev.Delta == nil {
			return false, nil
		}
		switch ev.Delta.Type {
		case "text_delta":
			st.blockAt(ev.Index, "text")
			return false, st.appendContent(ev.Delta.Text)
		case "thinking_delta":
			st.blockAt(ev.Index, "thinking")
			st.appendReasoning(ev.Delta.Thinking)
		case "input_json_delta":
			acc := st.blockAt(ev.Index, "tool_use")
			acc.kind = "tool_use"
			st.toolSeen = true
			if ev.Delta.PartialJSON != "" {
				if acc.args.Len()+len(ev.Delta.PartialJSON) > maxToolArgsBytes {
					return true, &APIError{Status: 0, Message: "工具调用参数超过 1MB 上限，已中止（stream too large）"}
				}
				acc.args.WriteString(ev.Delta.PartialJSON)
			}
		}
	case "message_delta":
		if ev.Delta != nil && ev.Delta.StopReason != "" {
			st.stopReason = ev.Delta.StopReason
		}
		st.usage.merge(ev.Usage)
	case "message_stop":
		st.sawStop = true
		return true, nil
	case "error":
		msg := "Anthropic 流返回错误事件"
		if ev.Error != nil && ev.Error.Message != "" {
			msg = ev.Error.Message
		}
		return true, &APIError{Status: 200, Message: msg}
	}
	return false, nil
}

func (c *Client) readStreamAnthropic(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response, h Handlers) (Usage, string, bool, error) {
	st := &anthropicStreamState{h: h, blocks: map[int]*anthropicBlockAcc{}}
	_, err := c.scanProtocolSSE(ctx, cancelStream, resp, st.handle)
	usage := st.usage.toUsage()
	content := st.content.String()
	if err != nil {
		if content == "" && st.reasoning.Len() == 0 && !st.toolSeen && st.malformed > 0 {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", st.malformed)
		}
		return usage, content, st.toolSeen, err
	}
	if st.malformed > 0 {
		core.Logf("llm: Anthropic SSE 中有 %d 条事件解析失败（已跳过）", st.malformed)
		if content == "" && st.reasoning.Len() == 0 && !st.toolSeen {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", st.malformed)
		}
	}
	if !st.sawStop && st.stopReason == "" {
		return usage, content, st.toolSeen, io.ErrUnexpectedEOF
	}

	keys := make([]int, 0, len(st.blocks))
	for k := range st.blocks {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	emitted := 0
	for i, k := range keys {
		acc := st.blocks[k]
		if acc == nil || acc.kind != "tool_use" || strings.TrimSpace(acc.name) == "" {
			continue
		}
		args := acc.args.String()
		if strings.TrimSpace(args) == "" {
			args = acc.initialInput
		}
		if strings.TrimSpace(args) == "" || strings.TrimSpace(args) == "null" {
			args = "{}"
		}
		id := acc.id
		if id == "" {
			id = fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), i)
		}
		emitToolCall(h, id, acc.name, args, "")
		emitted++
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	finish := anthropicFinishReason(st.stopReason, emitted > 0)
	if h.OnFinish != nil {
		h.OnFinish(finish)
	}
	return usage, content, emitted > 0, nil
}

func (c *Client) readWholeAnthropic(resp *http.Response, h Handlers) (Usage, string, bool, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Usage{}, "", false, err
	}
	var r anthropicResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return Usage{}, "", false, fmt.Errorf("解析响应失败: %w", err)
	}
	if r.Error != nil && r.Error.Message != "" {
		return Usage{}, "", false, &APIError{Status: 200, Message: r.Error.Message}
	}
	if r.Type == "error" {
		return Usage{}, "", false, &APIError{Status: 200, Message: "Anthropic 返回错误响应"}
	}
	usage := r.Usage.toUsage()
	var content, reasoning strings.Builder
	type call struct {
		id, name, args string
	}
	var calls []call
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			content.WriteString(b.Text)
		case "thinking":
			reasoning.WriteString(b.Thinking)
		case "tool_use":
			if strings.TrimSpace(b.Name) == "" {
				continue
			}
			calls = append(calls, call{id: b.ID, name: b.Name, args: anthropicInputArgs(b.Input)})
		}
	}
	if reasoning.Len() > 0 && h.OnReasoning != nil {
		h.OnReasoning(reasoning.String())
	}
	if content.Len() > 0 && h.OnContent != nil {
		h.OnContent(content.String())
	}
	emitted := 0
	for i, cp := range calls {
		id := cp.id
		if id == "" {
			id = fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), i)
		}
		emitToolCall(h, id, cp.name, cp.args, "")
		emitted++
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	if h.OnFinish != nil {
		h.OnFinish(anthropicFinishReason(r.StopReason, emitted > 0))
	}
	return usage, content.String(), emitted > 0, nil
}
