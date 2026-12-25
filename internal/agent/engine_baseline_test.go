package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

const (
	baselineModel    = "opt-001-fixture"
	baselineFile     = "fixture.txt"
	baselineFileText = "OPT-001 fixed tool payload"
	baselineCallID   = "call_opt001"
	baselineCallArgs = `{"path":"fixture.txt"}`
	baselineChunk1   = "baseline "
	baselineChunk2   = "reply"
	baselineReply    = baselineChunk1 + baselineChunk2

	baselineToolSSE = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"` + baselineCallID + `","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"` + baselineFile + `\"}"}}]},"finish_reason":null}]}` + "\n\n" +
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n"
	baselineFirstSSE = `data: {"choices":[{"delta":{"content":"` + baselineChunk1 + `"},"finish_reason":null}]}` + "\n\n"
	baselineLastSSE  = `data: {"choices":[{"delta":{"content":"` + baselineChunk2 + `"},"finish_reason":null}]}` + "\n\n" +
		`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15}}` + "\n\n"
	baselineDoneSSE = "data: [DONE]\n\n"
)

type engineBaselineCase struct {
	name, prompt string
	readFile     bool
}

var engineBaselineCases = []engineBaselineCase{
	{name: "TextOnly", prompt: "Reply with the fixed baseline response."},
	{name: "ReadFile", prompt: "Read fixture.txt and reply with the fixed baseline response.", readFile: true},
}

func (c engineBaselineCase) wantRequests() int32 {
	if c.readFile {
		return 2
	}
	return 1
}

type engineBaselineFixture struct {
	engineBaselineCase
	workDir  string
	client   *llm.Client
	requests atomic.Int32
}

func newEngineBaselineFixture(t testing.TB, c engineBaselineCase) *engineBaselineFixture {
	t.Helper()
	// These are process-wide test settings, so the cases must stay serial.
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("WIN7H_DISABLE_BUILTIN_SKILLS", "0")
	t.Setenv("WIN7H_DISABLED_SKILLS", "")
	old := core.Get()
	core.PublishConfig(core.DefaultConfig())
	t.Cleanup(func() { core.PublishConfig(old) })
	workRoot := t.TempDir()
	// The project-doc search visits the workspace and three parents. Keep all
	// four inside this fixture, and guard that boundary with a synthetic doc.
	workDir := filepath.Join(workRoot, "scope", "fixture", "project", "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workRoot, "AGENTS.md"), []byte("OPT-001 outside the fixture project-doc scope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(core.LoadProjectDocs(workDir)) != 0 {
		t.Fatal("fixture workspace unexpectedly loads project docs")
	}
	f := &engineBaselineFixture{engineBaselineCase: c, workDir: workDir}
	// Both cases see the same workspace. Only ReadFile opens this file as a tool.
	if err := os.WriteFile(filepath.Join(f.workDir, baselineFile), []byte(baselineFileText+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(srv.Close)
	// Avoid probing the user's Windows proxy settings during client setup.
	t.Setenv("HTTP_PROXY", srv.URL)
	f.client = llm.New(srv.URL+"/v1", "", baselineModel, 5*time.Second)
	f.client.SetProxy("direct", "")
	f.client.MaxRetries = -1
	return f
}

func (f *engineBaselineFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	round := f.requests.Add(1)
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || round > f.wantRequests() {
		http.Error(w, "unexpected model request route or round", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Authorization") != "" {
		http.Error(w, "unexpected authorization header", http.StatusBadRequest)
		return
	}
	var req struct {
		Model    string        `json:"model"`
		Stream   bool          `json:"stream"`
		Messages []llm.Message `json:"messages"`
		Tools    []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.Model != baselineModel || !req.Stream {
		http.Error(w, "invalid streaming request", http.StatusBadRequest)
		return
	}
	msgs := req.Messages
	for len(msgs) > 0 && msgs[0].Role == "system" {
		msgs = msgs[1:]
	}
	wantMessages := 1
	if round == 2 {
		wantMessages = 3
	}
	if len(msgs) != wantMessages || msgs[0].Role != "user" || msgs[0].Content != f.prompt {
		http.Error(w, "unexpected conversation history", http.StatusBadRequest)
		return
	}
	if round == 2 {
		calls, result := msgs[1].ToolCalls, msgs[2]
		if msgs[1].Role != "assistant" || len(calls) != 1 || calls[0].ID != baselineCallID || calls[0].Function.Name != "read_file" || calls[0].Function.Arguments != baselineCallArgs ||
			result.Role != "tool" || result.ToolCallID != baselineCallID || !baselineContainsFile(result.Content) {
			http.Error(w, "second model request is missing the read_file result", http.StatusBadRequest)
			return
		}
	}
	if f.readFile && round == 1 {
		advertised := false
		for _, tool := range req.Tools {
			if tool.Function.Name == "read_file" {
				advertised = true
				break
			}
		}
		if !advertised {
			http.Error(w, "first model request does not declare read_file", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if f.readFile && round == 1 {
		_, _ = io.WriteString(w, baselineToolSSE)
	} else {
		_, _ = io.WriteString(w, baselineFirstSSE)
		w.(http.Flusher).Flush() // httptest's real HTTP/1 server supports streaming.
		_, _ = io.WriteString(w, baselineLastSSE)
	}
	_, _ = io.WriteString(w, baselineDoneSSE)
}

func baselineContainsFile(s string) bool {
	// Agent output shaping trims the tool's trailing newline.
	return strings.HasSuffix(strings.TrimSpace(s), "\n    1  "+baselineFileText)
}

type engineBaselineSample struct {
	firstContent, tool time.Duration
	modelMs            int64
}

func (f *engineBaselineFixture) run(t testing.TB, b *testing.B) engineBaselineSample {
	t.Helper()
	f.requests.Store(0)
	e := New(f.client, baselineModel, f.workDir)
	e.VerifyMode = VerifyModeOff
	done := make(chan struct{})
	e.OnRunDone = func() { close(done) }
	events := make([]Event, 0, 5)
	var firstContent time.Time
	e.Emit = func(ev Event) {
		switch ev.Kind {
		case "content", "tool_start", "tool_end", "turn_end", "error":
			if ev.Kind == "content" && firstContent.IsZero() {
				firstContent = time.Now()
			}
			events = append(events, ev)
		}
	}
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	// Time a single Send through OnRunDone, not the test fixture or assertions.
	if b != nil {
		b.StartTimer()
	}
	start := time.Now()
	e.Send(f.prompt)
	select {
	case <-done:
	case <-timer.C:
		if b != nil {
			b.StopTimer()
		}
		e.Stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("engine did not complete within 15s")
	}
	if b != nil {
		b.StopTimer()
	}

	if got := f.requests.Load(); got != f.wantRequests() {
		t.Fatalf("model requests = %d, want %d; events: %+v", got, f.wantRequests(), events)
	}
	var toolDur time.Duration
	if f.readFile {
		if len(events) != 5 || events[0].Kind != "tool_start" || events[0].ID != baselineCallID || events[0].Name != "read_file" || events[0].Args != baselineCallArgs ||
			events[1].Kind != "tool_end" || events[1].ID != baselineCallID || events[1].Name != "read_file" || events[1].Err || !baselineContainsFile(events[1].Text) {
			t.Fatalf("unexpected read_file events: %+v", events)
		}
		toolDur, events = events[1].Dur, events[2:]
	}
	if len(events) != 3 || events[0].Kind != "content" || events[0].Text != baselineChunk1 || events[1].Kind != "content" || events[1].Text != baselineChunk2 ||
		events[2].Kind != "turn_end" || events[2].Err || firstContent.IsZero() || e.Running() {
		t.Fatalf("unexpected completion events or engine still running: %+v", events)
	}
	hist := e.History()
	wantHistory := 2
	if f.readFile {
		wantHistory = 4
	}
	if len(hist) != wantHistory || hist[len(hist)-1].Role != "assistant" || hist[len(hist)-1].Content != baselineReply || len(hist[len(hist)-1].ToolCalls) != 0 {
		t.Fatalf("unexpected final history: %+v", hist)
	}
	modelMs, _ := e.ModelToolMs()
	return engineBaselineSample{firstContent: firstContent.Sub(start), tool: toolDur, modelMs: modelMs}
}

func TestEngineSendBaseline(t *testing.T) {
	for _, c := range engineBaselineCases {
		t.Run(c.name, func(t *testing.T) {
			newEngineBaselineFixture(t, c).run(t, nil)
		})
	}
}

func BenchmarkEngineSendBaseline(b *testing.B) {
	for _, c := range engineBaselineCases {
		b.Run(c.name, func(b *testing.B) {
			b.StopTimer()
			f := newEngineBaselineFixture(b, c)
			f.run(b, nil) // Warm the shared HTTP connection/workspace, not the per-op Engine.
			b.ReportAllocs()
			b.ResetTimer()
			var firstContent, tool time.Duration
			var modelMs int64
			for i := 0; i < b.N; i++ {
				s := f.run(b, b)
				firstContent += s.firstContent
				tool += s.tool
				modelMs += s.modelMs
			}
			b.ReportMetric(float64(firstContent)/float64(b.N), "first-content-ns/op")
			b.ReportMetric(float64(modelMs)/float64(b.N), "model-ms/op")
			if c.readFile {
				b.ReportMetric(float64(tool)/float64(b.N), "read-file-ns/op")
			}
		})
	}
}
