package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"win7harness/internal/core"
)

// Google Gemini generateContent / streamGenerateContent 请求与响应处理。

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}

type geminiPart struct {
	Text             string                  `json:"text,omitempty"`
	Thought          bool                    `json:"thought,omitempty"`
	InlineData       *geminiInlineData       `json:"inlineData,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiThinkingConfig struct {
	IncludeThoughts bool `json:"includeThoughts,omitempty"`
	ThinkingBudget  *int `json:"thinkingBudget,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature     *float64              `json:"temperature,omitempty"`
	MaxOutputTokens int                   `json:"maxOutputTokens,omitempty"`
	ThinkingConfig  *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiFunctionDeclaration struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDeclaration `json:"functionDeclarations"`
}

type geminiRequest struct {
	Contents          []geminiContent         `json:"contents"`
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
	Tools             []geminiTool            `json:"tools,omitempty"`
}

// sanitizeGeminiSchema 把通用 JSON Schema 收敛到 Gemini Schema 支持的字段与类型名。
func sanitizeGeminiSchema(v interface{}) interface{} {
	m, ok := v.(map[string]interface{})
	if !ok {
		return v
	}
	out := map[string]interface{}{}
	for k, val := range m {
		switch k {
		case "type":
			switch tv := val.(type) {
			case string:
				if t := geminiSchemaType(tv); t != "" {
					out["type"] = t
				}
			case []interface{}:
				nullable := false
				picked := ""
				for _, x := range tv {
					s, ok := x.(string)
					if !ok {
						continue
					}
					if strings.EqualFold(s, "null") {
						nullable = true
					} else if picked == "" {
						picked = geminiSchemaType(s)
					}
				}
				if picked != "" {
					out["type"] = picked
				}
				if nullable {
					out["nullable"] = true
				}
			}
		case "description", "format":
			if s, ok := val.(string); ok && s != "" {
				out[k] = s
			}
		case "nullable":
			if b, ok := val.(bool); ok && b {
				out[k] = true
			}
		case "enum":
			if arr, ok := val.([]interface{}); ok {
				out["enum"] = arr
			}
		case "required":
			if arr, ok := val.([]interface{}); ok {
				var reqs []string
				for _, x := range arr {
					if s, ok := x.(string); ok {
						reqs = append(reqs, s)
					}
				}
				if len(reqs) > 0 {
					out["required"] = reqs
				}
			}
		case "properties":
			if props, ok := val.(map[string]interface{}); ok {
				np := map[string]interface{}{}
				for pk, pv := range props {
					switch pvv := pv.(type) {
					case map[string]interface{}:
						if sm, ok := sanitizeGeminiSchema(pvv).(map[string]interface{}); ok {
							np[pk] = sm
						}
					case bool:
						if pvv {
							np[pk] = map[string]interface{}{"type": "STRING"}
						}
					}
				}
				out["properties"] = np
			}
		case "items":
			switch iv := val.(type) {
			case map[string]interface{}:
				if sm, ok := sanitizeGeminiSchema(iv).(map[string]interface{}); ok {
					out["items"] = sm
				}
			case bool:
				if iv {
					out["items"] = map[string]interface{}{"type": "STRING"}
				}
			}
		case "anyOf":
			if arr, ok := val.([]interface{}); ok {
				var clean []interface{}
				for _, x := range arr {
					if xm, ok := x.(map[string]interface{}); ok {
						if sm, ok := sanitizeGeminiSchema(xm).(map[string]interface{}); ok {
							clean = append(clean, sm)
						}
					}
				}
				if len(clean) > 0 {
					out["anyOf"] = clean
				}
			}
		case "minimum", "maximum", "minItems", "maxItems", "minLength", "maxLength", "propertyOrdering":
			out[k] = val
		case "pattern":
			if s, ok := val.(string); ok && s != "" {
				out[k] = s
			}
		}
	}
	return out
}

func geminiSchemaType(t string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "STRING", "NUMBER", "INTEGER", "BOOLEAN", "ARRAY", "OBJECT", "NULL":
		return strings.ToUpper(strings.TrimSpace(t))
	case "INT":
		return "INTEGER"
	case "FLOAT", "DOUBLE":
		return "NUMBER"
	case "BOOL":
		return "BOOLEAN"
	case "DICT", "MAP":
		return "OBJECT"
	case "LIST":
		return "ARRAY"
	default:
		return "STRING"
	}
}

func geminiSchema(raw json.RawMessage) json.RawMessage {
	def := json.RawMessage(`{"type":"OBJECT","properties":{}}`)
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return def
	}
	out, ok := sanitizeGeminiSchema(v).(map[string]interface{})
	if !ok || len(out) == 0 {
		return def
	}
	if _, hasType := out["type"]; !hasType {
		if _, hasProps := out["properties"]; hasProps {
			out["type"] = "OBJECT"
		} else if _, hasItems := out["items"]; hasItems {
			out["type"] = "ARRAY"
		} else {
			out["type"] = "OBJECT"
		}
	}
	if out["type"] == "OBJECT" || out["type"] == "ARRAY" {
		if _, has := out["properties"]; !has && out["type"] == "OBJECT" {
			out["properties"] = map[string]interface{}{}
		}
		if _, has := out["items"]; !has && out["type"] == "ARRAY" {
			out["items"] = map[string]interface{}{"type": "STRING"}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return def
	}
	return b
}

func geminiToolResponseJSON(content string) json.RawMessage {
	s := strings.TrimSpace(content)
	if s == "" {
		return json.RawMessage(`{"result":""}`)
	}
	if strings.HasPrefix(s, "{") {
		var v interface{}
		if json.Unmarshal([]byte(s), &v) == nil {
			if _, ok := v.(map[string]interface{}); ok {
				var buf bytes.Buffer
				if json.Compact(&buf, []byte(s)) == nil {
					return json.RawMessage(buf.Bytes())
				}
			}
		}
	}
	b, _ := json.Marshal(map[string]string{"result": content})
	return b
}

func geminiSyntheticCallID(id string) bool {
	return id == "" || strings.HasPrefix(id, "gemcall_")
}

func geminiSupportsGenerate(methods []string) bool {
	for _, m := range methods {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "generatecontent", "streamgeneratecontent":
			return true
		}
	}
	return false
}

func (c *Client) buildGeminiBody(msgs []Message, tools []ToolDef, temp float64, maxTokens int, stream bool) ([]byte, error) {
	req := geminiRequest{}

	callByID := map[string]ToolCall{}
	for _, m := range msgs {
		if m.Role != "assistant" {
			continue
		}
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				callByID[tc.ID] = tc
			}
		}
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
		req.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: strings.Join(systemTexts, "\n\n")}}}
	}

	appendContent := func(role string, parts []geminiPart) {
		if len(parts) == 0 {
			return
		}
		if n := len(req.Contents); n > 0 && req.Contents[n-1].Role == role {
			req.Contents[n-1].Parts = append(req.Contents[n-1].Parts, parts...)
			return
		}
		req.Contents = append(req.Contents, geminiContent{Role: role, Parts: parts})
	}

	for _, m := range msgs {
		switch m.Role {
		case "user":
			var parts []geminiPart
			if text := messageText(m); text != "" {
				parts = append(parts, geminiPart{Text: text})
			}
			for _, p := range m.Parts {
				if p.Type != "image_url" || p.ImageURL == nil {
					continue
				}
				url := strings.TrimSpace(p.ImageURL.URL)
				if url == "" {
					continue
				}
				if mime, data, ok := splitDataURL(url); ok {
					parts = append(parts, geminiPart{InlineData: &geminiInlineData{MimeType: mime, Data: data}})
				} else {
					parts = append(parts, geminiPart{Text: "[图片链接未内联：Gemini 原生协议仅支持 data URL 图片]"})
				}
			}
			appendContent("user", parts)
		case "assistant":
			var parts []geminiPart
			if text := messageText(m); text != "" {
				parts = append(parts, geminiPart{Text: text})
			}
			for _, tc := range m.ToolCalls {
				name := strings.TrimSpace(tc.Function.Name)
				if name == "" {
					continue
				}
				fc := &geminiFunctionCall{Name: name, Args: toolArgsObject(tc.Function.Arguments)}
				if !geminiSyntheticCallID(tc.ID) {
					fc.ID = tc.ID
				}
				part := geminiPart{FunctionCall: fc}
				if tc.ThoughtSignature != "" {
					part.ThoughtSignature = tc.ThoughtSignature
				}
				parts = append(parts, part)
			}
			appendContent("model", parts)
		case "tool":
			tc := callByID[m.ToolCallID]
			name := strings.TrimSpace(tc.Function.Name)
			if name == "" {
				name = strings.TrimSpace(m.Name)
			}
			if name == "" {
				name = "tool"
			}
			fr := &geminiFunctionResponse{Name: name, Response: geminiToolResponseJSON(messageText(m))}
			if !geminiSyntheticCallID(tc.ID) {
				fr.ID = tc.ID
			}
			appendContent("user", []geminiPart{{FunctionResponse: fr}})
		}
	}
	if len(req.Contents) == 0 {
		return nil, fmt.Errorf("llm: 没有可发送的对话消息")
	}

	var decls []geminiFunctionDeclaration
	for _, t := range tools {
		name := strings.TrimSpace(t.Function.Name)
		if name == "" {
			continue
		}
		decls = append(decls, geminiFunctionDeclaration{
			Name:        name,
			Description: t.Function.Description,
			Parameters:  geminiSchema(t.Function.Parameters),
		})
	}
	if len(decls) > 0 {
		req.Tools = []geminiTool{{FunctionDeclarations: decls}}
	}

	gc := &geminiGenerationConfig{}
	tt := temp
	if tt < 0 {
		tt = 0
	}
	if tt > 2 {
		tt = 2
	}
	gc.Temperature = &tt
	if maxTokens > 0 {
		gc.MaxOutputTokens = maxTokens
	}
	if eff := reasoningEffort(c.ReasoningEffort); eff != "" {
		budget := 8192
		switch eff {
		case "low":
			budget = 1024
		case "medium":
			budget = 8192
		case "high":
			budget = 24576
		}
		gc.ThinkingConfig = &geminiThinkingConfig{IncludeThoughts: true, ThinkingBudget: &budget}
	}
	req.GenerationConfig = gc
	return json.Marshal(req)
}

type geminiUsage struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	ToolUsePromptTokenCount int `json:"toolUsePromptTokenCount"`
}

func (u *geminiUsage) toUsage() Usage {
	if u == nil {
		return Usage{}
	}
	prompt := u.PromptTokenCount + u.ToolUsePromptTokenCount
	completion := u.CandidatesTokenCount + u.ThoughtsTokenCount
	total := u.TotalTokenCount
	if total <= 0 {
		total = prompt + completion
	}
	return Usage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      total,
		CachedTokens:     u.CachedContentTokenCount,
	}
}

type geminiResponse struct {
	Candidates []struct {
		Content *struct {
			Role  string       `json:"role"`
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
		Index        int    `json:"index"`
	} `json:"candidates"`
	UsageMetadata  *geminiUsage `json:"usageMetadata"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

type geminiCallAcc struct {
	id        string
	name      string
	signature string
	args      string
}

type geminiAccState struct {
	h         Handlers
	content   strings.Builder
	reasoning strings.Builder
	calls     []geminiCallAcc
	usage     Usage
	finishRaw string
	hasFinish bool
	malformed int
}

func (s *geminiAccState) appendContent(text string) error {
	if text == "" {
		return nil
	}
	if s.content.Len()+len(text) > maxContentBytes {
		return &APIError{Status: 0, Message: "模型输出超过 8MB 上限，已中止（stream too large）"}
	}
	s.content.WriteString(text)
	if s.h.OnContent != nil {
		s.h.OnContent(text)
	}
	return nil
}

func (s *geminiAccState) appendReasoning(text string) {
	if text == "" {
		return
	}
	s.reasoning.WriteString(text)
	if s.h.OnReasoning != nil {
		s.h.OnReasoning(text)
	}
}

func (s *geminiAccState) feed(r *geminiResponse) (bool, error) {
	if r == nil {
		return false, nil
	}
	if r.Error != nil {
		msg := strings.TrimSpace(r.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(r.Error.Status)
		}
		if msg == "" {
			msg = "Gemini 返回错误响应"
		}
		return true, &APIError{Status: 200, Message: msg}
	}
	if len(r.Candidates) == 0 && r.PromptFeedback != nil && strings.TrimSpace(r.PromptFeedback.BlockReason) != "" {
		return true, &APIError{Status: 200, Message: "Gemini 安全策略拦截：" + strings.TrimSpace(r.PromptFeedback.BlockReason)}
	}
	if r.UsageMetadata != nil {
		s.usage = r.UsageMetadata.toUsage()
	}
	stop := false
	if len(r.Candidates) > 0 {
		cand := r.Candidates[0]
		if cand.Index != 0 {
			for _, c := range r.Candidates {
				if c.Index == 0 {
					cand = c
					break
				}
			}
		}
		if cand.Content != nil {
			for _, p := range cand.Content.Parts {
				if p.FunctionCall != nil && strings.TrimSpace(p.FunctionCall.Name) != "" {
					args := strings.TrimSpace(string(p.FunctionCall.Args))
					if args == "" || args == "null" {
						args = "{}"
					}
					if len(args) > maxToolArgsBytes {
						return true, &APIError{Status: 0, Message: "工具调用参数超过 1MB 上限，已中止（stream too large）"}
					}
					s.calls = append(s.calls, geminiCallAcc{
						id:        p.FunctionCall.ID,
						name:      p.FunctionCall.Name,
						signature: p.ThoughtSignature,
						args:      args,
					})
					continue
				}
				if p.InlineData != nil {
					continue
				}
				if p.Text == "" {
					continue
				}
				if p.Thought {
					s.appendReasoning(p.Text)
				} else if err := s.appendContent(p.Text); err != nil {
					return true, err
				}
			}
		}
		if cand.FinishReason != "" {
			s.finishRaw = cand.FinishReason
			s.hasFinish = true
		}
	}
	if s.hasFinish && r.UsageMetadata != nil {
		stop = true
	}
	return stop, nil
}

func (s *geminiAccState) emitCalls() int {
	emitted := 0
	for i, c := range s.calls {
		if strings.TrimSpace(c.name) == "" {
			continue
		}
		id := c.id
		if id == "" {
			id = fmt.Sprintf("gemcall_%d_%d", time.Now().UnixNano(), i)
		}
		emitToolCall(s.h, id, c.name, c.args, c.signature)
		emitted++
	}
	return emitted
}

func geminiFinishReason(raw string, hasTools bool) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "MAX_TOKENS":
		return "length"
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY", "CONTENT_FILTER":
		return "content_filter"
	}
	if hasTools {
		return "tool_calls"
	}
	return "stop"
}

func (c *Client) readStreamGemini(ctx context.Context, cancelStream context.CancelFunc, resp *http.Response, h Handlers) (Usage, string, bool, error) {
	st := &geminiAccState{h: h}
	handler := func(_, payload string) (bool, error) {
		var r geminiResponse
		if err := json.Unmarshal([]byte(payload), &r); err != nil {
			st.malformed++
			return false, nil
		}
		return st.feed(&r)
	}
	sawDone, err := c.scanProtocolSSE(ctx, cancelStream, resp, handler)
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
		core.Logf("llm: Gemini SSE 中有 %d 条数据块解析失败（已跳过）", st.malformed)
		if content == "" && st.reasoning.Len() == 0 && !toolSeen {
			return usage, "", false, fmt.Errorf("流式响应解析异常：跳过 %d 条损坏数据块且未收到有效内容", st.malformed)
		}
	}
	if !st.hasFinish && !sawDone {
		return usage, content, toolSeen, io.ErrUnexpectedEOF
	}
	emitted := st.emitCalls()
	if h.OnUsage != nil {
		h.OnUsage(usage)
	}
	if h.OnFinish != nil {
		h.OnFinish(geminiFinishReason(st.finishRaw, emitted > 0))
	}
	return usage, content, emitted > 0, nil
}

func (c *Client) readWholeGemini(resp *http.Response, h Handlers) (Usage, string, bool, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Usage{}, "", false, err
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return Usage{}, "", false, fmt.Errorf("解析响应失败: 空响应")
	}
	var chunks []geminiResponse
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &chunks); err != nil {
			return Usage{}, "", false, fmt.Errorf("解析响应失败: %w", err)
		}
	} else {
		var one geminiResponse
		if err := json.Unmarshal(trimmed, &one); err != nil {
			return Usage{}, "", false, fmt.Errorf("解析响应失败: %w", err)
		}
		chunks = []geminiResponse{one}
	}
	st := &geminiAccState{h: h}
	for i := range chunks {
		if _, err := st.feed(&chunks[i]); err != nil {
			return st.usage, st.content.String(), len(st.calls) > 0, err
		}
	}
	emitted := st.emitCalls()
	if h.OnUsage != nil {
		h.OnUsage(st.usage)
	}
	if h.OnFinish != nil {
		h.OnFinish(geminiFinishReason(st.finishRaw, emitted > 0))
	}
	return st.usage, st.content.String(), emitted > 0, nil
}
