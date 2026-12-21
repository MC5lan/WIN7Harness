package llm

import (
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

// OpenAI Responses API（/v1/responses）请求与响应处理。

type responsesInputText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responsesInputImage struct {
	Type     string `json:"type"`
	ImageURL string `json:"image_url"`
	Detail   string `json:"detail,omitempty"`
}

type responsesMessageInput struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type responsesFunctionCallInput struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type responsesFunctionCallOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

type responsesTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type responsesReasoning struct {
	Effort  string `json:"effort,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type responsesRequest struct {
	Model           string              `json:"model"`
	Input           []any               `json:"input"`
	Instructions    string              `json:"instructions,omitempty"`
	Tools           []responsesTool     `json:"tools,omitempty"`
	ToolChoice      string              `json:"tool_choice,omitempty"`
	Temperature     *float64            `json:"temperature,omitempty"`
	MaxOutputTokens int                 `json:"max_output_tokens,omitempty"`
	Stream          bool                `json:"stream,omitempty"`
	Store           *bool               `json:"store,omitempty"`
	Reasoning       *responsesReasoning `json:"reasoning,omitempty"`
}

func (c *Client) buildResponsesBody(msgs []Message, tools []ToolDef, temp float64, maxTokens int, stream bool) ([]byte, error) {
	req := responsesRequest{
		Model:           c.Model,
		MaxOutputTokens: maxTokens,
		Stream:          stream,
	}
	store := false
	req.Store = &store
	t := temp
	req.Temperature = &t
	if eff := reasoningEffort(c.ReasoningEffort); eff != "" {
		req.Reasoning = &responsesReasoning{Effort: eff, Summary: "auto"}
	}

	var systemTexts []string
	for _, m := range msgs {
		switch m.Role {
		case "system":
			if text := messageText(m); strings.TrimSpace(text) != "" {
				systemTexts = append(systemTexts, text)
			}
		case "user":
			text := messageText(m)
			var images []Part
			for _, p := range m.Parts {
				if p.Type == "image_url" && p.ImageURL != nil && strings.TrimSpace(p.ImageURL.URL) != "" {
					images = append(images, p)
				}
			}
			if len(images) == 0 {
				req.Input = append(req.Input, responsesMessageInput{Role: "user", Content: text})
				continue
			}
			content := make([]any, 0, len(images)+1)
			if text != "" {
				content = append(content, responsesInputText{Type: "input_text", Text: text})
			}
			for _, p := range images {
				img := responsesInputImage{Type: "input_image", ImageURL: strings.TrimSpace(p.ImageURL.URL)}
				if p.ImageURL.Detail != "" {
					img.Detail = p.ImageURL.Detail
				}
				content = append(content, img)
			}
			req.Input = append(req.Input, responsesMessageInput{Role: "user", Content: content})
		case "assistant":
			if text := messageText(m); text != "" {
				req.Input = append(req.Input, responsesMessageInput{Role: "assistant", Content: text})
			}
			for i, tc := range m.ToolCalls {
				if strings.TrimSpace(tc.Function.Name) == "" {
					continue
				}
				id := strings.TrimSpace(tc.ID)
				if id == "" {
					id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
				}
				args := tc.Function.Arguments
				if strings.TrimSpace(args) == "" {
					args = "{}"
				}
				req.Input = append(req.Input, responsesFunctionCallInput{
					Type:      "function_call",
					CallID:    id,
					Name:      tc.Function.Name,
					Arguments: args,
				})
			}
		case "tool":
			req.Input = append(req.Input, responsesFunctionCallOutput{
				Type:   "function_call_output",
				CallID: m.ToolCallID,
				Output: messageText(m),
			})
		}
	}
	if len(req.Input) == 0 {
		return nil, fmt.Errorf("llm: 没有可发送的对话消息")
	}
	req.Instructions = strings.Join(systemTexts, "\n\n")

	for _, t := range tools {
		name := strings.TrimSpace(t.Function.Name)
		if name == "" {
			continue
		}
		req.Tools = append(req.Tools, responsesTool{
			Type:        "function",
			Name:        name,
			Description: t.Function.Description,
			Parameters:  toolParameters(t.Function.Parameters),
		})
	}
	if len(req.Tools) > 0 {
		req.ToolChoice = "auto"
	}
	return json.Marshal(req)
}

type responsesUsage struct {
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	TotalTokens        int `json:"total_tokens"`
	InputTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func (u *responsesUsage) toUsage() Usage {
	if u == nil {
		return Usage{}
	}
	out := Usage{
		PromptTokens:     u.InputTokens,
		CompletionTokens: u.OutputTokens,
		TotalTokens:      u.TotalTokens,
	}
	if u.InputTokensDetails != nil {
		out.CachedTokens = u.InputTokensDetails.CachedTokens
	}
	if out.TotalTokens <= 0 {
		out.TotalTokens = out.PromptTokens + out.CompletionTokens
	}
	return out
}

type responsesError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

type responsesContentPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responsesOutputItem struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Role      string                 `json:"role"`
	Status    string                 `json:"status"`
	Content   []responsesContentPart `json:"content"`
	Summary   []responsesContentPart `json:"summary"`
	CallID    string                 `json:"call_id"`
	Name      string                 `json:"name"`
	Arguments string                 `json:"arguments"`
	Text      string                 `json:"text"`
}

type responsesResponse struct {
	ID                string                `json:"id"`
	Status            string                `json:"status"`
	Output            []responsesOutputItem `json:"output"`
	OutputText        string                `json:"output_text"`
	Usage             *responsesUsage       `json:"usage"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *responsesError `json:"error"`
}

type responsesCallPart struct {
	CallID    string
	ItemID    string
	Name      string
	Arguments string
}

func responsesItemText(item *responsesOutputItem) string {
	if item == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range item.Content {
		switch c.Type {
		case "output_text", "text", "":
			b.WriteString(c.Text)
		}
	}
	if b.Len() == 0 && item.Text != "" {
		b.WriteString(item.Text)
	}
	return b.String()
}

func responsesItemReasoning(item *responsesOutputItem) string {
	if item == nil {
		return ""
	}
	var parts []string
	for _, s := range item.Summary {
		if s.Text != "" {
			parts = append(parts, s.Text)
		}
	}
	for _, c := range item.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func responsesExtract(r *responsesResponse) (content, reasoning string, calls []responsesCallPart) {
	if r == nil {
		return "", "", nil
	}
	var cb, rb strings.Builder
	for i := range r.Output {
		item := &r.Output[i]
		switch item.Type {
		case "message":
			cb.WriteString(responsesItemText(item))
		case "reasoning":
			rb.WriteString(responsesItemReasoning(item))
		case "function_call":
			calls = append(calls, responsesCallPart{
				CallID:    item.CallID,
				ItemID:    item.ID,
				Name:      item.Name,
				Arguments: item.Arguments,
			})
		}
	}
	if cb.Len() == 0 && r.OutputText != "" {
		cb.WriteString(r.OutputText)
	}
	return cb.String(), rb.String(), calls
}

func responsesFinishReason(kind string, r *responsesResponse, hasTools bool) string {
	if r != nil {
		if r.IncompleteDetails != nil {
			switch strings.ToLower(strings.TrimSpace(r.IncompleteDetails.Reason)) {
			case "max_output_tokens":
				return "length"
			case "content_filter":
				return "content_filter"
			}
		}
		switch strings.ToLower(strings.TrimSpace(r.Status)) {
		case "incomplete":
			return "length"
		case "failed":
			return "stop"
		}
	}
	if kind == "response.incomplete" {
		return "length"
	}
	if hasTools {
		return "tool_calls"
	}
	return "stop"
}

type responsesCallAcc struct {
	itemID string
	callID string
	name   string
	args   strings.Builder
}

type responsesStreamState struct {
	h                 Handlers
	content           strings.Builder
	reasoning         strings.Builder
	calls             map[int]*responsesCallAcc
	callByItem        map[string]int
	nextIdx           int
	lastIdx           int
	usage             Usage
	finishReason      string
	sawTerminal       bool
	sawTextDelta      bool
	sawReasoningDelta bool
	contentDone       bool
	reasoningDone     bool
	malformed         int
}

func (st *responsesStreamState) appendContent(s string) error {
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

func (st *responsesStreamState) appendReasoning(s string) {
	if s == "" {
		return
	}
	st.reasoning.WriteString(s)
	if st.h.OnReasoning != nil {
		st.h.OnReasoning(s)
	}
}

func (st *responsesStreamState) appendToolArgs(acc *responsesCallAcc, s string) error {
	if s == "" {
		return nil
	}
	if acc.args.Len()+len(s) > maxToolArgsBytes {
		return &APIError{Status: 0, Message: "工具调用参数超过 1MB 上限，已中止（stream too large）"}
	}
	acc.args.WriteString(s)
	return nil
}

func (st *responsesStreamState) allocIdx() int {
	for st.calls[st.nextIdx] != nil {
		st.nextIdx++
	}
	idx := st.nextIdx
	st.nextIdx++
	return idx
}

func (st *responsesStreamState) accFor(outputIndex *int, itemID string) *responsesCallAcc {
	var idx int
	if itemID != "" {
		if v, ok := st.callByItem[itemID]; ok {
			idx = v
			if outputIndex != nil && *outputIndex >= st.nextIdx {
				st.nextIdx = *outputIndex + 1
			}
		} else if outputIndex != nil {
			idx = *outputIndex
		} else {
			idx = st.allocIdx()
		}
	} else if outputIndex != nil {
		idx = *outputIndex
	} else if st.lastIdx >= 0 && st.calls[st.lastIdx] != nil {
		return st.calls[st.lastIdx]
	} else {
		idx = st.allocIdx()
	}
	acc := st.calls[idx]
	if acc == nil {
		acc = &responsesCallAcc{}
		st.calls[idx] = acc
	}
	if outputIndex != nil && *outputIndex >= st.nextIdx {
		st.nextIdx = *outputIndex + 1
	}
	if itemID != "" {
		st.callByItem[itemID] = idx
		if acc.itemID == "" {
			acc.itemID = itemID
		}
	}
	st.lastIdx = idx
	return acc
}

func (st *responsesStreamState) noteItem(outputIndex *int, item *responsesOutputItem) error {
	if item == nil || item.Type != "function_call" {
		return nil
	}
	acc := st.accFor(outputIndex, item.ID)
	if item.ID != "" {
		acc.itemID = item.ID
	}
	if item.CallID != "" {
		acc.callID = item.CallID
	}
	if item.Name != "" {
		acc.name = item.Name
	}
	if acc.args.Len() == 0 && item.Arguments != "" {
		return st.appendToolArgs(acc, item.Arguments)
	}
	return nil
}

func (st *responsesStreamState) finishItem(outputIndex *int, item *responsesOutputItem) error {
	if item == nil {
		return nil
	}
	switch item.Type {
	case "function_call":
		return st.noteItem(outputIndex, item)
	case "message":
		if !st.sawTextDelta && !st.contentDone {
			if text := responsesItemText(item); text != "" {
				st.contentDone = true
				return st.appendContent(text)
			}
		}
	case "reasoning":
		if !st.sawReasoningDelta && !st.reasoningDone {
			if text := responsesItemReasoning(item); text != "" {
				st.reasoningDone = true
				st.appendReasoning(text)
			}
		}
	}
	return nil
}

func (st *responsesStreamState) mergeResponseOutput(r *responsesResponse) error {
	if r == nil {
		return nil
	}
	content, reasoning, calls := responsesExtract(r)
	if !st.sawTextDelta && !st.contentDone && st.content.Len() == 0 && content != "" {
		st.contentDone = true
		if err := st.appendContent(content); err != nil {
			return err
		}
	}
	if !st.sawReasoningDelta && !st.reasoningDone && st.reasoning.Len() == 0 && reasoning != "" {
		st.reasoningDone = true
		st.appendReasoning(reasoning)
	}
	for _, p := range calls {
		var acc *responsesCallAcc
		for _, a := range st.calls {
			if (p.CallID != "" && a.callID == p.CallID) || (p.ItemID != "" && a.itemID == p.ItemID) {
				acc = a
				break
			}
		}
		if acc == nil {
			idx := st.allocIdx()
			acc = &responsesCallAcc{}
			st.calls[idx] = acc
			if p.ItemID != "" {
				st.callByItem[p.ItemID] = idx
			}
		}
		if acc.itemID == "" {
			acc.itemID = p.ItemID
		}
		if acc.callID == "" {
			acc.callID = p.CallID
		}
		if acc.name == "" {
			acc.name = p.Name
		}
		if acc.args.Len() == 0 && p.Arguments != "" {
			if err := st.appendToolArgs(acc, p.Arguments); err != nil {
				return err
			}
		}
	}
	return nil
}

func (st *responsesStreamState) emitCalls() int {
	keys := make([]int, 0, len(st.calls))
	for k := range st.calls {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	emitted := 0
	for i, k := range keys {
		acc := st.calls[k]
		if acc == nil || strings.TrimSpace(acc.name) == "" {
			continue
		}
		args := acc.args.String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		id := acc.callID
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		}
		emitToolCall(st.h, id, acc.name, args, "")
		emitted++
	}
	return emitted
}

type responsesEvent struct {
	Type        string               `json:"type"`
	Delta       string               `json:"delta"`
	Text        string               `json:"text"`
	Arguments   string               `json:"arguments"`
	ItemID      string               `json:"item_id"`
	OutputIndex *int                 `json:"output_index"`
	Item        *responsesOutputItem `json:"item"`
	Response    *responsesResponse   `json:"response"`
	Error       *responsesError      `json:"error"`
	Message     string               `json:"message"`
}

func (st *responsesStreamState) handle(eventName, payload string) (bool, error) {
	var ev responsesEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		st.malformed++
		return false, nil
	}
	typ := ev.Type
	if typ == "" {
		typ = eventName
	}
	if ev.Response != nil && ev.Response.Usage != nil {
		st.usage = ev.Response.Usage.toUsage()
	}
	switch typ {
	case "response.output_text.delta":
		st.sawTextDelta = true
		return false, st.appendContent(ev.Delta)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		st.sawReasoningDelta = true
		st.appendReasoning(ev.Delta)
	case "response.output_text.done":
		if !st.sawTextDelta && !st.contentDone && ev.Text != "" {
			st.contentDone = true
			return false, st.appendContent(ev.Text)
		}
	case "response.reasoning_summary_text.done", "response.reasoning_text.done":
		if !st.sawReasoningDelta && !st.reasoningDone && ev.Text != "" {
			st.reasoningDone = true
			st.appendReasoning(ev.Text)
		}
	case "response.output_item.added":
		return false, st.noteItem(ev.OutputIndex, ev.Item)
	case "response.function_call_arguments.delta":
		acc := st.accFor(ev.OutputIndex, ev.ItemID)
		return false, st.appendToolArgs(acc, ev.Delta)
	case "response.function_call_arguments.done":
		acc := st.accFor(ev.OutputIndex, ev.ItemID)
		if acc.args.Len() == 0 && ev.Arguments != "" {
			return false, st.appendToolArgs(acc, ev.Arguments)
		}
	case "response.output_item.done":
		return false, st.finishItem(ev.OutputIndex, ev.Item)
	case "response.completed", "response.incomplete", "response.failed":
		if ev.Error != nil && ev.Error.Message != "" {
			return true, &APIError{Status: 200, Message: ev.Error.Message}
		}
		if ev.Response != nil {
			if ev.Response.Error != nil && ev.Response.Error.Message != "" {
				return true, &APIError{Status: 200, Message: ev.Response.Error.Message}
			}
			if ev.Response.Usage != nil {
				st.usage = ev.Response.Usage.toUsage()
			}
			if err := st.mergeResponseOutput(ev.Response); err != nil {
				return true, err
			}
		} else if typ == "response.failed" {
			msg := ev.Message
			if msg == "" {
				msg = "Responses 响应失败"
			}
			return true, &APIError{Status: 200, Message: msg}
		}
		st.finishReason = responsesFinishReason(typ, ev.Response, len(st.calls) > 0)
		st.sawTerminal = true
		return true, nil
	case "error":
		msg := ev.Message
		if ev.Error != nil && ev.Error.Message != "" {
			msg = ev.Error.Message
		}
		if msg == "" {
			msg = "Responses 流返回错误事件"
		}
		return true, &APIError{Status: 200, Message: msg}
	}
	return false, nil
}

func (c *Client) readStreamResponses(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response, h Handlers) (Usage, string, bool, error) {
	st := &responsesStreamState{
		h:          h,
		calls:      map[int]*responsesCallAcc{},
		callByItem: map[string]int{},
		lastIdx:    -1,
	}
	sawDone, err := c.scanProtocolSSE(ctx, cancelStream, resp, st.handle)
	usage := st.usage
	content := st.content.String()
	toolSeen := len(st.calls) > 0
	if err != nil {
		if content == "" && st.reasoning.Len() == 0 && !toolSeen && st.malformed > 0 {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", st.malformed)
		}
		return usage, content, toolSeen, err
	}
	if st.malformed > 0 {
		core.Logf("llm: Responses SSE 中有 %d 条事件解析失败（已跳过）", st.malformed)
		if content == "" && st.reasoning.Len() == 0 && !toolSeen {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", st.malformed)
		}
	}
	if !st.sawTerminal && !sawDone {
		return usage, content, toolSeen, io.ErrUnexpectedEOF
	}
	emitted := st.emitCalls()
	finish := st.finishReason
	if finish == "" {
		if emitted > 0 {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	if h.OnFinish != nil {
		h.OnFinish(finish)
	}
	return usage, content, emitted > 0, nil
}

func (c *Client) readWholeResponses(resp *http.Response, h Handlers) (Usage, string, bool, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Usage{}, "", false, err
	}
	var r responsesResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return Usage{}, "", false, fmt.Errorf("解析响应失败: %w", err)
	}
	if r.Error != nil && r.Error.Message != "" {
		return Usage{}, "", false, &APIError{Status: 200, Message: r.Error.Message}
	}
	if strings.EqualFold(r.Status, "failed") {
		return Usage{}, "", false, &APIError{Status: 200, Message: "Responses 响应失败"}
	}
	usage := Usage{}
	if r.Usage != nil {
		usage = r.Usage.toUsage()
	}
	content, reasoning, calls := responsesExtract(&r)
	if reasoning != "" && h.OnReasoning != nil {
		h.OnReasoning(reasoning)
	}
	if content != "" && h.OnContent != nil {
		h.OnContent(content)
	}
	emitted := 0
	for i, cp := range calls {
		if strings.TrimSpace(cp.Name) == "" {
			continue
		}
		id := cp.CallID
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		}
		args := cp.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		emitToolCall(h, id, cp.Name, args, "")
		emitted++
	}
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	finish := responsesFinishReason("", &r, emitted > 0)
	if h.OnFinish != nil {
		h.OnFinish(finish)
	}
	return usage, content, emitted > 0, nil
}
