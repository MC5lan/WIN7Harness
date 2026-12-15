package page

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

type fakeCall struct {
	method string
	params interface{}
}

type fakeConn struct {
	mu     sync.Mutex
	calls  []fakeCall
	events []func(string, json.RawMessage)
	eval   func(expr string) (interface{}, error)
	closed bool
	onCall func(method string, params interface{})
}

func (f *fakeConn) Call(_ context.Context, method string, params interface{}, out interface{}) error {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{method: method, params: params})
	if f.onCall != nil {
		f.onCall(method, params)
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeConn) Eval(_ context.Context, expr string, out interface{}) error {
	if f.eval != nil {
		v, err := f.eval(expr)
		if err != nil {
			return err
		}
		if v != nil && out != nil {
			b, _ := json.Marshal(v)
			return json.Unmarshal(b, out)
		}
	}
	return nil
}

func (f *fakeConn) OnEvent(fn func(string, json.RawMessage)) {
	f.mu.Lock()
	f.events = append(f.events, fn)
	f.mu.Unlock()
}

func (f *fakeConn) Close() error { f.closed = true; return nil }
func (f *fakeConn) Alive() bool  { return !f.closed }

func (f *fakeConn) callsOf(method string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, c := range f.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
}

func newTestPage(t *testing.T) (*Page, *fakeConn) {
	t.Helper()
	fc := &fakeConn{}
	opts := core.EngineOptions{
		Capabilities: core.CapabilitiesM2,
		Timeouts:     core.DefaultTimeouts(),
		Observer:     core.NopObserver{},
	}.Normalize()
	eng := &Engine{opts: opts}
	p := newPage(eng, Target{ID: "page-1", Type: "page"}, fc, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("test") })
	return p, fc
}

func waitCall(t *testing.T, fc *fakeConn, method string, timeout time.Duration) fakeCall {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if calls := fc.callsOf(method); len(calls) > 0 {
			return calls[len(calls)-1]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("未等到 %s 调用", method)
	return fakeCall{}
}

func dialogParams(t *testing.T, c fakeCall) map[string]interface{} {
	t.Helper()
	m, ok := c.params.(map[string]interface{})
	if !ok {
		t.Fatalf("params 类型异常：%T", c.params)
	}
	return m
}

// SPEC-024 AC-4：未注册 handler 时 alert 自动 dismiss。
func TestDialogDefaultDismiss(t *testing.T) {
	p, fc := newTestPage(t)
	p.handleEvent("Page.javascriptDialogOpening", json.RawMessage(`{"type":"alert","message":"hi"}`))
	call := waitCall(t, fc, "Page.handleJavaScriptDialog", time.Second)
	if call.params.(map[string]interface{})["accept"] != false {
		t.Fatalf("默认应 dismiss：%+v", call.params)
	}
}

// SPEC-024 AC-5/AC-6：handler 可 accept confirm，prompt 可填值。
func TestDialogHandlerAcceptAndPrompt(t *testing.T) {
	p, fc := newTestPage(t)
	p.OnDialog(func(info DialogInfo) DialogDecision {
		if info.Type == "prompt" {
			return DialogDecision{Accept: true, PromptText: "北京"}
		}
		return DialogDecision{Accept: true}
	})
	p.handleEvent("Page.javascriptDialogOpening", json.RawMessage(`{"type":"confirm","message":"ok?"}`))
	call := waitCall(t, fc, "Page.handleJavaScriptDialog", time.Second)
	if call.params.(map[string]interface{})["accept"] != true {
		t.Fatalf("confirm 应 accept：%+v", call.params)
	}

	fc.mu.Lock()
	fc.calls = nil
	fc.mu.Unlock()
	p.handleEvent("Page.javascriptDialogOpening", json.RawMessage(`{"type":"prompt","message":"city","defaultPrompt":"x"}`))
	deadline := time.Now().Add(time.Second)
	for {
		calls := fc.callsOf("Page.handleJavaScriptDialog")
		if len(calls) > 0 {
			m := dialogParams(t, calls[len(calls)-1])
			if m["accept"] != true || m["promptText"] != "北京" {
				t.Fatalf("prompt 参数异常：%+v", m)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("未等到 prompt 处理")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// SPEC-024 AC-7：console.error 记 level=error。
func TestConsoleEventLevel(t *testing.T) {
	p, _ := newTestPage(t)
	got := make(chan core.Event, 2)
	p.On("console", func(ev core.Event) { got <- ev })
	p.handleEvent("Runtime.consoleAPICalled", json.RawMessage(`{"type":"error","args":[{"value":"boom"}]}`))
	select {
	case ev := <-got:
		if ev.Data["level"] != "error" || ev.Data["frameId"] != "page-1" || ev.Message != "boom" {
			t.Fatalf("console 事件异常：%+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("未收到 console 事件")
	}

	p.On("pageerror", func(ev core.Event) { got <- ev })
	p.handleEvent("Runtime.exceptionThrown", json.RawMessage(`{"exceptionDetails":{"text":"TypeError: x"}}`))
	select {
	case ev := <-got:
		if ev.Type != "pageerror" || ev.Message == "" {
			t.Fatalf("pageerror 事件异常：%+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("未收到 pageerror 事件")
	}
}

func TestConsoleEventFrameIDFromExecutionContext(t *testing.T) {
	p, _ := newTestPage(t)
	p.frames = newFrameRegistry(p.ID(), p.conn)
	got := make(chan core.Event, 1)
	p.On("console", func(ev core.Event) { got <- ev })
	p.handleEvent("Runtime.executionContextCreated", json.RawMessage(`{"context":{"id":7,"auxData":{"frameId":"child-frame"}}}`))
	p.handleEvent("Runtime.consoleAPICalled", json.RawMessage(`{"type":"log","executionContextId":7,"args":[{"value":"nested"}]}`))
	select {
	case ev := <-got:
		if ev.PageID != p.ID() || ev.Data["frameId"] != "child-frame" {
			t.Fatalf("console frameId 归属错误：%+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("未收到 console 事件")
	}
}

// SPEC-023：组合键解析与点击参数。
func TestParseKeyChord(t *testing.T) {
	kc, err := parseKeyChord("Control+A", nil)
	if err != nil {
		t.Fatal(err)
	}
	if kc.Key != "a" || kc.Code != "KeyA" || modifierMask(kc.Modifiers) != int(core.ModControl) {
		t.Fatalf("Control+A 解析异常：%+v", kc)
	}
	kc, _ = parseKeyChord("Shift+Enter", []core.Modifier{core.ModAlt})
	if kc.Text != "\r" || modifierMask(kc.Modifiers) != int(core.ModShift|core.ModAlt) {
		t.Fatalf("Shift+Enter 解析异常：%+v", kc)
	}
	kc, _ = parseKeyChord("F12", nil)
	if kc.VK != 123 {
		t.Fatalf("F12 VK 异常：%+v", kc)
	}
	if _, err := parseKeyChord("Hyper+A", nil); err == nil {
		t.Fatal("未知修饰键应报错")
	}
	if _, err := parseKeyChord("", nil); err == nil {
		t.Fatal("空按键应报错")
	}
}

func TestClickParams(t *testing.T) {
	if b, c := clickParams(core.ActionOptions{}); b != "left" || c != 1 {
		t.Fatalf("默认点击参数异常：%s %d", b, c)
	}
	if b, c := clickParams(core.ActionOptions{Button: core.ButtonRight, ClickCount: 2}); b != "right" || c != 2 {
		t.Fatalf("右键双击参数异常：%s %d", b, c)
	}
	if b, _ := clickParams(core.ActionOptions{Button: core.ButtonMiddle}); b != "middle" {
		t.Fatalf("中键参数异常：%s", b)
	}
}

func TestURLPatterns(t *testing.T) {
	glob, _ := compileURLPattern("*/home")
	if !glob("https://x/home") || glob("https://x/login") {
		t.Fatal("glob 匹配异常")
	}
	re, err := compileURLPattern(`/^https:\/\/.*\/home$/`)
	if err != nil || !re("https://a/home") || re("https://a/home/x") {
		t.Fatal("正则匹配异常")
	}
	sub, _ := compileURLPattern("home")
	if !sub("https://a/home?x=1") {
		t.Fatal("子串匹配异常")
	}
	if _, err := compileURLPattern("/[/"); err == nil {
		t.Fatal("非法正则应报错，不能静默降级")
	}
}

func TestReadyAtLeast(t *testing.T) {
	if !readyAtLeast("complete", "interactive") || !readyAtLeast("interactive", "interactive") {
		t.Fatal("readyState 阈值判断异常")
	}
	if readyAtLeast("loading", "interactive") || readyAtLeast("bogus", "load") {
		t.Fatal("loading/未知状态不应满足")
	}
}
