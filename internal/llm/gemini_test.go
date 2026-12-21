package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestGeminiRequestAndStream(t *testing.T) {
	var gotPath, gotAlt, gotKey, gotAuth string
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAlt = r.URL.Query().Get("alt")
		gotKey = r.Header.Get("x-goog-api-key")
		gotAuth = r.Header.Get("Authorization")
		gotBody = mustDecodeJSONBody(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"先想","thought":true}]},"index":0}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"结果"}]},"index":0}]}`,
			`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"read_file","args":{"path":"d.txt"}},"thoughtSignature":"NEWSIG"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":10,"thoughtsTokenCount":5,"totalTokenCount":115,"cachedContentTokenCount":30}}`,
		}
		for _, ch := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", ch)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "gemini-key", "models/gemini-2.5-pro", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	c.ReasoningEffort = "high"
	c.MaxRetries = -1

	msgs := []Message{
		{Role: "system", Content: "系统提示"},
		{Role: "user", Content: "看图", Parts: []Part{ImagePart("data:image/png;base64,AAAA")}},
		{Role: "assistant", Content: "调用", ToolCalls: []ToolCall{
			{ID: "abc", Type: "function", Function: FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`}, ThoughtSignature: "SIG=="},
			{ID: "gemcall_old", Type: "function", Function: FunctionCall{Name: "list_dir", Arguments: `{"dir":"."}`}},
		}},
		{Role: "tool", ToolCallID: "abc", Content: `{"content":"hello","path":"a.txt"}`},
		{Role: "tool", ToolCallID: "gemcall_old", Content: "plain text"},
	}
	tools := []ToolDef{{
		Type: "function",
		Function: ToolFuncDef{
			Name:        "read_file",
			Description: "Read file",
			Parameters:  json.RawMessage(`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"path":{"type":"string","description":"Path"}},"required":["path"],"additionalProperties":false}`),
		},
	}}

	var content, reasoning strings.Builder
	var calls []ToolCall
	var gotUsage Usage
	finish := ""
	u, err := c.Chat(context.Background(), msgs, tools, 0.5, 2048, Handlers{
		OnReasoning:   func(s string) { reasoning.WriteString(s) },
		OnContent:     func(s string) { content.WriteString(s) },
		OnToolCallExt: func(tc ToolCall) { calls = append(calls, tc) },
		OnUsage:       func(u Usage) { gotUsage = u },
		OnFinish:      func(s string) { finish = s },
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if gotPath != "/v1beta/models/gemini-2.5-pro:streamGenerateContent" || gotAlt != "sse" {
		t.Fatalf("path=%q alt=%q", gotPath, gotAlt)
	}
	if gotKey != "gemini-key" || gotAuth != "" {
		t.Fatalf("headers: x-goog-api-key=%q auth=%q", gotKey, gotAuth)
	}
	sysInstr, _ := gotBody["systemInstruction"].(map[string]interface{})
	sysParts, _ := sysInstr["parts"].([]interface{})
	if len(sysParts) != 1 {
		t.Fatalf("systemInstruction = %+v", gotBody["systemInstruction"])
	}
	sysP0, _ := sysParts[0].(map[string]interface{})
	if sysP0["text"] != "系统提示" {
		t.Fatalf("system part = %+v", sysP0)
	}
	contents, _ := gotBody["contents"].([]interface{})
	if len(contents) != 3 {
		t.Fatalf("contents len = %d: %+v", len(contents), contents)
	}
	c0, _ := contents[0].(map[string]interface{})
	if c0["role"] != "user" {
		t.Fatalf("contents[0] = %+v", c0)
	}
	cp0, _ := c0["parts"].([]interface{})
	if len(cp0) != 2 {
		t.Fatalf("user parts = %+v", c0["parts"])
	}
	// map 反序列化后文本/内联图字段检查
	p0Text, _ := cp0[0].(map[string]interface{})
	p0Img, _ := cp0[1].(map[string]interface{})
	inline, _ := p0Img["inlineData"].(map[string]interface{})
	if p0Text["text"] != "看图" || inline["mimeType"] != "image/png" || inline["data"] != "AAAA" {
		t.Fatalf("user parts wrong: %+v", cp0)
	}
	c1, _ := contents[1].(map[string]interface{})
	if c1["role"] != "model" {
		t.Fatalf("contents[1] = %+v", c1)
	}
	mp, _ := c1["parts"].([]interface{})
	if len(mp) != 3 {
		t.Fatalf("model parts = %+v", c1["parts"])
	}
	mpText, _ := mp[0].(map[string]interface{})
	fc1Part, _ := mp[1].(map[string]interface{})
	fc2Part, _ := mp[2].(map[string]interface{})
	fc1, _ := fc1Part["functionCall"].(map[string]interface{})
	fc2, _ := fc2Part["functionCall"].(map[string]interface{})
	fc1Args, _ := fc1["args"].(map[string]interface{})
	fc2Args, _ := fc2["args"].(map[string]interface{})
	if mpText["text"] != "调用" {
		t.Fatalf("model text part = %+v", mpText)
	}
	if fc1["name"] != "read_file" || fc1["id"] != "abc" || fc1Args["path"] != "a.txt" || fc1Part["thoughtSignature"] != "SIG==" {
		t.Fatalf("functionCall 1 = %+v", fc1Part)
	}
	if fc2["name"] != "list_dir" || fc2Args["dir"] != "." {
		t.Fatalf("functionCall 2 = %+v", fc2Part)
	}
	if _, has := fc2["id"]; has {
		t.Fatalf("synthetic gemini call id should not be sent back: %+v", fc2)
	}
	if _, has := fc2Part["thoughtSignature"]; has {
		t.Fatalf("empty signature should be omitted: %+v", fc2Part)
	}
	c2, _ := contents[2].(map[string]interface{})
	if c2["role"] != "user" {
		t.Fatalf("contents[2] = %+v", c2)
	}
	frp, _ := c2["parts"].([]interface{})
	if len(frp) != 2 {
		t.Fatalf("function response parts = %+v", c2["parts"])
	}
	fr1Part, _ := frp[0].(map[string]interface{})
	fr2Part, _ := frp[1].(map[string]interface{})
	fr1, _ := fr1Part["functionResponse"].(map[string]interface{})
	fr2, _ := fr2Part["functionResponse"].(map[string]interface{})
	fr1Resp, _ := fr1["response"].(map[string]interface{})
	fr2Resp, _ := fr2["response"].(map[string]interface{})
	if fr1["name"] != "read_file" || fr1["id"] != "abc" || fr1Resp["content"] != "hello" || fr1Resp["path"] != "a.txt" {
		t.Fatalf("functionResponse 1 = %+v", fr1Part)
	}
	if fr2["name"] != "list_dir" || fr2Resp["result"] != "plain text" {
		t.Fatalf("functionResponse 2 = %+v", fr2Part)
	}
	if _, has := fr2["id"]; has {
		t.Fatalf("synthetic gemini call response id should be omitted: %+v", fr2)
	}

	toolList, _ := gotBody["tools"].([]interface{})
	if len(toolList) != 1 {
		t.Fatalf("tools = %+v", gotBody["tools"])
	}
	t0, _ := toolList[0].(map[string]interface{})
	decls, _ := t0["functionDeclarations"].([]interface{})
	if len(decls) != 1 {
		t.Fatalf("functionDeclarations = %+v", t0)
	}
	d0, _ := decls[0].(map[string]interface{})
	schema, _ := d0["parameters"].(map[string]interface{})
	props, _ := schema["properties"].(map[string]interface{})
	pathProp, _ := props["path"].(map[string]interface{})
	if d0["name"] != "read_file" || d0["description"] != "Read file" {
		t.Fatalf("declaration = %+v", d0)
	}
	if schema["type"] != "OBJECT" || pathProp["type"] != "STRING" || pathProp["description"] != "Path" {
		t.Fatalf("sanitized schema = %+v", schema)
	}
	if _, has := schema["$schema"]; has {
		t.Fatalf("$schema should be stripped: %+v", schema)
	}
	if _, has := schema["additionalProperties"]; has {
		t.Fatalf("additionalProperties should be stripped: %+v", schema)
	}
	reqs, _ := schema["required"].([]interface{})
	if len(reqs) != 1 || reqs[0] != "path" {
		t.Fatalf("required = %+v", schema["required"])
	}

	gc, _ := gotBody["generationConfig"].(map[string]interface{})
	tc, _ := gc["thinkingConfig"].(map[string]interface{})
	if gc["temperature"] != 0.5 || gc["maxOutputTokens"] != float64(2048) || tc["includeThoughts"] != true || tc["thinkingBudget"] != float64(24576) {
		t.Fatalf("generationConfig = %+v", gc)
	}

	if content.String() != "结果" || reasoning.String() != "先想" {
		t.Fatalf("content=%q reasoning=%q", content.String(), reasoning.String())
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %+v", calls)
	}
	if !strings.HasPrefix(calls[0].ID, "gemcall_") || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments != `{"path":"d.txt"}` || calls[0].ThoughtSignature != "NEWSIG" {
		t.Fatalf("call = %+v", calls[0])
	}
	wantUsage := Usage{PromptTokens: 100, CompletionTokens: 15, TotalTokens: 115, CachedTokens: 30}
	if gotUsage != wantUsage || u != wantUsage {
		t.Fatalf("usage = %+v / %+v, want %+v", gotUsage, u, wantUsage)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish = %q", finish)
	}
}

func TestGeminiNonStreamObjectAndArray(t *testing.T) {
	t.Run("single object", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"答案"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":2,"totalTokenCount":10}}`)
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gemini-2.5-flash", 5*time.Second)
		c.Protocol = core.ProtocolGemini
		c.MaxRetries = -1
		var content strings.Builder
		finish := ""
		u, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 128, Handlers{
			OnContent: func(s string) { content.WriteString(s) },
			OnFinish:  func(s string) { finish = s },
		})
		if err != nil {
			t.Fatal(err)
		}
		if content.String() != "答案" || finish != "stop" {
			t.Fatalf("content=%q finish=%q", content.String(), finish)
		}
		if u != (Usage{PromptTokens: 8, CompletionTokens: 2, TotalTokens: 10}) {
			t.Fatalf("usage = %+v", u)
		}
	})

	t.Run("json array", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"candidates":[{"content":{"parts":[{"text":"A"}]},"index":0}]},{"candidates":[{"content":{"parts":[{"text":"B"}]},"finishReason":"MAX_TOKENS","index":0}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"totalTokenCount":6}}]`)
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gemini-2.5-flash", 5*time.Second)
		c.Protocol = core.ProtocolGemini
		c.MaxRetries = -1
		var content strings.Builder
		finish := ""
		u, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 128, Handlers{
			OnContent: func(s string) { content.WriteString(s) },
			OnFinish:  func(s string) { finish = s },
		})
		if err != nil {
			t.Fatal(err)
		}
		if content.String() != "AB" || finish != "length" {
			t.Fatalf("content=%q finish=%q", content.String(), finish)
		}
		if u != (Usage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6}) {
			t.Fatalf("usage = %+v", u)
		}
	})
}

func TestGeminiListModelsAndPing(t *testing.T) {
	var gotAuth, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("x-goog-api-key")
		if r.Method != http.MethodGet || r.URL.Path != "/v1beta/models" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"models":[{"name":"models/gemini-2.5-pro","inputTokenLimit":1048576,"outputTokenLimit":65536,"supportedGenerationMethods":["generateContent","countTokens"]},{"name":"models/text-embedding-004","supportedGenerationMethods":["embedContent"]},{"name":"models/gemini-2.5-flash","inputTokenLimit":1048576,"outputTokenLimit":65536,"supportedGenerationMethods":["generateContent"]},{"name":"models/gemini-2.0-flash"}]}`)
	}))
	defer srv.Close()

	c := New(srv.URL, "gk", "gemini-2.5-flash", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	models, err := c.ListModelsWithMeta(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %+v", models)
	}
	if models[0].ID != "gemini-2.5-pro" || models[0].ContextWindow != 1048576 || models[0].MaxOutput != 65536 {
		t.Fatalf("models[0] = %+v", models[0])
	}
	if models[1].ID != "gemini-2.5-flash" || models[2].ID != "gemini-2.0-flash" {
		t.Fatalf("models = %+v", models)
	}
	if gotKey != "gk" || gotAuth != "" {
		t.Fatalf("headers: key=%q auth=%q", gotKey, gotAuth)
	}
	out, err := c.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if !strings.Contains(out, "连接成功") || !strings.Contains(out, "gemini-2.5-pro") {
		t.Fatalf("Ping output = %q", out)
	}
}

func TestGeminiDoctorUsesGenerateContentEndpoint(t *testing.T) {
	var getCalls, postCalls int32
	var toolProbeBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/models":
			atomic.AddInt32(&getCalls, 1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/models/gemini-2.5-flash:generateContent":
			atomic.AddInt32(&postCalls, 1)
			body := mustDecodeJSONBody(t, r)
			if _, has := body["tools"]; has {
				toolProbeBody = body
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`)
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "gk", "gemini-2.5-flash", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	rep := c.Doctor(context.Background())
	if !rep.OK() {
		t.Fatalf("doctor failed: chat=%+v tools=%+v models=%+v", rep.Chat, rep.Tools, rep.Models)
	}
	if rep.Protocol != core.ProtocolGemini || !strings.Contains(rep.Text(), "Google Gemini generateContent") {
		t.Fatalf("report protocol = %q, text = %s", rep.Protocol, rep.Text())
	}
	if atomic.LoadInt32(&getCalls) != 1 || atomic.LoadInt32(&postCalls) != 2 {
		t.Fatalf("calls get=%d post=%d", getCalls, postCalls)
	}
	tools, _ := toolProbeBody["tools"].([]interface{})
	if len(tools) != 1 {
		t.Fatalf("tool probe body = %+v", toolProbeBody)
	}
	t0, _ := tools[0].(map[string]interface{})
	decls, _ := t0["functionDeclarations"].([]interface{})
	if len(decls) != 1 {
		t.Fatalf("tool probe declarations = %+v", tools)
	}
	d0, _ := decls[0].(map[string]interface{})
	if d0["name"] != "ping" {
		t.Fatalf("tool probe declaration = %+v", d0)
	}
}

func TestGeminiThinkingDegradeRetry(t *testing.T) {
	var calls int32
	var firstBody, retryBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		body := mustDecodeJSONBody(t, r)
		if n == 1 {
			firstBody = body
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"Unknown name \"thinkingConfig\": Cannot find field."}}`)
			return
		}
		retryBody = body
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\",\"index\":0}]}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "k", "gemini-2.5-flash", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	c.ReasoningEffort = "high"
	c.MaxRetries = -1
	var content strings.Builder
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.5, 256, Handlers{
		OnContent: func(s string) { content.WriteString(s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "ok" {
		t.Fatalf("content = %q", content.String())
	}
	gc1, _ := firstBody["generationConfig"].(map[string]interface{})
	if _, had := gc1["thinkingConfig"]; !had {
		t.Fatalf("first request should include thinkingConfig: %+v", firstBody)
	}
	gc2, _ := retryBody["generationConfig"].(map[string]interface{})
	if _, still := gc2["thinkingConfig"]; still {
		t.Fatalf("retry should omit thinkingConfig: %+v", retryBody)
	}
	if gc2["temperature"] == nil || gc2["maxOutputTokens"] == nil {
		t.Fatalf("retry lost unrelated generationConfig: %+v", gc2)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
}

func TestGeminiErrorEventNoResume(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"error\":{\"code\":400,\"message\":\"API key not valid\",\"status\":\"INVALID_ARGUMENT\"}}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "k", "gemini-2.5-flash", 5*time.Second)
	c.Protocol = core.ProtocolGemini
	c.MaxRetries = -1
	_, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, 0.2, 128, Handlers{})
	if err == nil || !strings.Contains(err.Error(), "API key not valid") {
		t.Fatalf("err = %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}
