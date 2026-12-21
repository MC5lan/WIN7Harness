package page

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"win7harness/internal/browser/core"
)

// m5BrowserHandler 模拟 browser-level CDP 回复；handled=false 时走默认（不填充 out）。
type m5BrowserHandler func(method string, params map[string]interface{}, out interface{}) (bool, error)

type m5Transport struct {
	ctxTransport

	callMu       sync.Mutex
	conns        []*m5Conn
	browserCalls []protoCall
	browserHook  m5BrowserHandler
	browserErrs  map[string]error
}

func newM5Transport() *m5Transport {
	return &m5Transport{ctxTransport: *newCtxTransport()}
}

func (t *m5Transport) Dial(_ context.Context, ws string) (Conn, error) {
	t.callMu.Lock()
	defer t.callMu.Unlock()
	conn := newM5Conn()
	t.conns = append(t.conns, conn)
	return conn, nil
}

func (t *m5Transport) CallBrowser(_ context.Context, method string, params interface{}, out interface{}) error {
	call := protoCall{Method: method}
	if params != nil {
		if b, err := json.Marshal(params); err == nil {
			var m map[string]interface{}
			if json.Unmarshal(b, &m) == nil {
				call.Params = m
			}
		}
	}
	t.callMu.Lock()
	t.browserCalls = append(t.browserCalls, call)
	hook := t.browserHook
	err := t.browserErrs[method]
	t.callMu.Unlock()
	if err != nil {
		return err
	}
	if hook != nil {
		handled, herr := hook(method, call.Params, out)
		if handled || herr != nil {
			return herr
		}
	}
	return nil
}

func (t *m5Transport) browserSnapshot() []protoCall {
	t.callMu.Lock()
	defer t.callMu.Unlock()
	return append([]protoCall(nil), t.browserCalls...)
}

func (t *m5Transport) browserCallsBy(method string) []protoCall {
	var out []protoCall
	for _, c := range t.browserSnapshot() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (t *m5Transport) connAt(i int) *m5Conn {
	t.callMu.Lock()
	defer t.callMu.Unlock()
	return t.conns[i]
}

func (t *m5Transport) connCount() int {
	t.callMu.Lock()
	defer t.callMu.Unlock()
	return len(t.conns)
}

func (t *m5Transport) setBrowserHook(fn m5BrowserHandler) {
	t.callMu.Lock()
	t.browserHook = fn
	t.callMu.Unlock()
}

func (t *m5Transport) setBrowserErr(method string, err error) {
	t.callMu.Lock()
	if t.browserErrs == nil {
		t.browserErrs = map[string]error{}
	}
	t.browserErrs[method] = err
	t.callMu.Unlock()
}

type m5Conn struct {
	mu      sync.Mutex
	calls   []protoCall
	onEvent func(string, json.RawMessage)
	closed  bool
	url     string
	ready   string

	callHook func(method string, params map[string]interface{}, out interface{}) error
	evalHook func(expr string, out interface{}) error
	callErrs map[string]error
}

func newM5Conn() *m5Conn {
	return &m5Conn{url: "http://example.test/", ready: "complete"}
}

func (c *m5Conn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	call := protoCall{Method: method}
	if params != nil {
		if b, err := json.Marshal(params); err == nil {
			var m map[string]interface{}
			if json.Unmarshal(b, &m) == nil {
				call.Params = m
			}
		}
	}
	c.mu.Lock()
	c.calls = append(c.calls, call)
	hook := c.callHook
	err := c.callErrs[method]
	c.mu.Unlock()
	if ctx != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
	}
	if err != nil {
		return err
	}
	if hook != nil {
		return hook(method, call.Params, out)
	}
	if method == "Page.addScriptToEvaluateOnNewDocument" && out != nil {
		return m5JSON(out, map[string]interface{}{"identifier": "script-1"})
	}
	return nil
}

func (c *m5Conn) Eval(ctx context.Context, expr string, out interface{}) error {
	c.mu.Lock()
	c.calls = append(c.calls, protoCall{Method: "Runtime.evaluate", Params: map[string]interface{}{"expression": expr}})
	hook := c.evalHook
	url := c.url
	ready := c.ready
	c.mu.Unlock()
	if ctx != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
	}
	var value interface{}
	switch expr {
	case "location.href":
		value = url
	case "document.readyState":
		value = ready
	case "document.title":
		value = "m5"
	}
	if value != nil {
		if out == nil {
			return nil
		}
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	if hook != nil {
		return hook(expr, out)
	}
	return nil
}

func (c *m5Conn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

func (c *m5Conn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *m5Conn) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *m5Conn) snapshot() []protoCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]protoCall(nil), c.calls...)
}

func (c *m5Conn) callsBy(method string) []protoCall {
	var out []protoCall
	for _, call := range c.snapshot() {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func (c *m5Conn) setCallHook(fn func(method string, params map[string]interface{}, out interface{}) error) {
	c.mu.Lock()
	c.callHook = fn
	c.mu.Unlock()
}

func (c *m5Conn) setEvalHook(fn func(expr string, out interface{}) error) {
	c.mu.Lock()
	c.evalHook = fn
	c.mu.Unlock()
}

func (c *m5Conn) setCallErr(method string, err error) {
	c.mu.Lock()
	if c.callErrs == nil {
		c.callErrs = map[string]error{}
	}
	c.callErrs[method] = err
	c.mu.Unlock()
}

func newM5Engine(t *testing.T, opts core.EngineOptions, caps ...core.Capability) (*Engine, *m5Transport) {
	t.Helper()
	if len(caps) == 0 {
		caps = []core.Capability{core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4 | core.CapabilitiesM5}
	}
	tr := newM5Transport()
	e := newCtxEngine(opts, tr, caps...)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e, tr
}

func m5NewContextEngine(t *testing.T, opts core.EngineOptions, caps ...core.Capability) (*Engine, *m5Transport, *Context) {
	t.Helper()
	e, tr := newM5Engine(t, opts, caps...)
	raw, err := e.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	return e, tr, raw.(*Context)
}

func m5NewPage(t *testing.T, c *Context, tr *m5Transport) (*Page, *m5Conn) {
	t.Helper()
	before := tr.connCount()
	p, err := c.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if got := tr.connCount(); got != before+1 {
		t.Fatalf("NewPage 应新建一条连接：%d -> %d", before, got)
	}
	return p.(*Page), tr.connAt(before)
}

func m5JSON(out interface{}, value interface{}) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func missingBrowserCallerErr() error { return errors.New("unused") }
