package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

type handleObject struct {
	alive   bool
	backend int64
	frameID string
	match   map[string]interface{}
}

// handleConn 是 SPEC-037 的脚本化 CDP 传输：
//   - Runtime.evaluate(returnByValue:false) 生成真实 objectId；
//   - DOM.describeNode 给出 backendNodeId；
//   - Runtime.callFunctionOn 只认仍存活的 objectId；
//   - 每次重解析都按配置返回新节点或错误。
type handleConn struct {
	mu sync.Mutex

	sessionID string
	frameID   string
	closed    bool
	calls     []protoCall
	handlers  []func(string, json.RawMessage)

	contextID int
	matches   []map[string]interface{}
	objects   map[string]*handleObject
	nextObj   int

	resolveCalls int
	findAllCalls int
	infoCalls    int
	textCalls    int

	resolveFn    func(ctx context.Context, n int) (map[string]interface{}, error)
	findAllFn    func(ctx context.Context, n int) ([]map[string]interface{}, error)
	infoFn       func(ctx context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error)
	textResult   string
	blockFindAll bool
	backendReply map[string]interface{}

	children          map[string]Conn
	frameOwnerFrameID string
	centerByObject    map[string]float64
}

func newHandleConn(sessionID string) *handleConn {
	return &handleConn{
		sessionID: sessionID, frameID: "root", objects: map[string]*handleObject{},
		textResult: "文案",
	}
}

func (c *handleConn) ID() string { return c.sessionID }

func (c *handleConn) ChildSession(id string) Conn {
	if c.children == nil {
		return nil
	}
	return c.children[id]
}

func toParamMap(params interface{}) map[string]interface{} {
	switch v := params.(type) {
	case nil:
		return nil
	case map[string]interface{}:
		return v
	default:
		b, _ := json.Marshal(v)
		var out map[string]interface{}
		_ = json.Unmarshal(b, &out)
		return out
	}
}

func decodeInto(out interface{}, reply interface{}) error {
	if out == nil || reply == nil {
		return nil
	}
	b, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func cloneMatchMap(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	var out map[string]interface{}
	_ = json.Unmarshal(b, &out)
	return out
}

func (c *handleConn) Call(ctx context.Context, method string, params, out interface{}) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("CDP 连接已关闭")
	}
	pm := toParamMap(params)
	c.calls = append(c.calls, protoCall{Method: method, Params: pm})
	c.mu.Unlock()

	var (
		reply interface{}
		err   error
	)
	switch method {
	case "Runtime.evaluate":
		byValue, _ := pm["returnByValue"].(bool)
		expr, _ := pm["expression"].(string)
		if byValue {
			var value interface{}
			value, err = c.handleEval(ctx, expr)
			if err == nil {
				reply = map[string]interface{}{"result": map[string]interface{}{"value": value}}
			}
		} else {
			reply, err = c.handleResolve(ctx, expr)
		}
	case "Page.createIsolatedWorld":
		c.mu.Lock()
		c.contextID++
		reply = map[string]interface{}{"executionContextId": c.contextID}
		c.mu.Unlock()
	case "DOM.describeNode":
		objectID, _ := pm["objectId"].(string)
		c.mu.Lock()
		if objectID == "frame-owner" && c.frameOwnerFrameID != "" {
			reply = map[string]interface{}{"node": map[string]interface{}{"frameId": c.frameOwnerFrameID}}
			c.mu.Unlock()
			break
		}
		obj := c.objects[objectID]
		if obj == nil || !obj.alive {
			err = errors.New("Could not find object with given id")
		} else {
			reply = map[string]interface{}{"node": map[string]interface{}{
				"backendNodeId": obj.backend, "frameId": obj.frameID,
			}}
		}
		c.mu.Unlock()
	case "Runtime.callFunctionOn":
		objectID, _ := pm["objectId"].(string)
		decl, _ := pm["functionDeclaration"].(string)
		c.mu.Lock()
		obj := c.objects[objectID]
		alive := obj != nil && obj.alive
		c.mu.Unlock()
		if !alive {
			err = errors.New("Could not find object with given id")
			break
		}
		var value interface{}
		switch {
		case strings.Contains(decl, "infoElement"):
			c.mu.Lock()
			c.infoCalls++
			n := c.infoCalls
			hook := c.infoFn
			c.mu.Unlock()
			if hook != nil {
				value, err = hook(ctx, n, objectID, obj)
			} else {
				c.mu.Lock()
				value = cloneMatchMap(obj.match)
				c.mu.Unlock()
			}
		case strings.Contains(decl, "scrollElementIntoView"):
			value = map[string]interface{}{"ok": true, "rect": map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}}
		case strings.Contains(decl, "centerElement"):
			c.mu.Lock()
			x := 60.0
			if got, ok := c.centerByObject[objectID]; ok {
				x = got
			}
			c.mu.Unlock()
			value = map[string]interface{}{"ok": true, "x": x, "y": 35, "rect": map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}}
		case strings.Contains(decl, "textElement"):
			c.mu.Lock()
			c.textCalls++
			text := c.textResult
			c.mu.Unlock()
			value = map[string]interface{}{"ok": true, "text": text}
		case strings.Contains(decl, "attributeElement"):
			value = map[string]interface{}{"ok": true, "found": true, "value": "v"}
		case strings.Contains(decl, "checkedStateElement"):
			value = map[string]interface{}{"ok": true, "checked": false}
		case strings.Contains(decl, "selectOptionElement"):
			value = map[string]interface{}{"ok": true, "value": "v", "label": "label"}
		case strings.Contains(decl, "prepareFillElement"), strings.Contains(decl, "setEmptyElement"),
			strings.Contains(decl, "fireElement"), strings.Contains(decl, "keyTargetElement"),
			strings.Contains(decl, "focusElement"), strings.Contains(decl, "scrollContainerElement"):
			value = map[string]interface{}{"ok": true}
		default:
			value = nil
		}
		if err == nil {
			reply = map[string]interface{}{"result": map[string]interface{}{"value": value}}
		}
	case "DOM.resolveNode":
		c.mu.Lock()
		c.nextObj++
		id := fmt.Sprintf("backend-obj-%d", c.nextObj)
		match := cloneMatchMap(c.backendReply)
		frameID := c.frameID
		backend := int64(intParam(pm["backendNodeId"]))
		c.objects[id] = &handleObject{alive: true, backend: backend, frameID: frameID, match: match}
		reply = map[string]interface{}{"object": map[string]interface{}{"objectId": id}}
		c.mu.Unlock()
	default:
		c.mu.Lock()
		reply = nil
		c.mu.Unlock()
	}
	if err != nil {
		return err
	}
	return decodeInto(out, reply)
}

func (c *handleConn) handleResolve(ctx context.Context, expr string) (interface{}, error) {
	if strings.Contains(expr, "__w7h_sel.frameOwner") {
		return map[string]interface{}{"result": map[string]interface{}{"objectId": "frame-owner"}}, nil
	}
	if !strings.Contains(expr, "__w7h_sel.resolveElement") {
		return nil, nil
	}
	c.mu.Lock()
	c.resolveCalls++
	n := c.resolveCalls
	hook := c.resolveFn
	var base map[string]interface{}
	if len(c.matches) > 0 {
		base = cloneMatchMap(c.matches[0])
	}
	c.mu.Unlock()
	match := base
	var err error
	if hook != nil {
		match, err = hook(ctx, n)
		if err != nil {
			return nil, err
		}
	}
	if match == nil {
		return map[string]interface{}{"result": map[string]interface{}{}}, nil
	}
	c.mu.Lock()
	c.nextObj++
	id := fmt.Sprintf("obj-%d", c.nextObj)
	c.objects[id] = &handleObject{
		alive: true, backend: int64(700 + c.nextObj), frameID: c.frameID,
		match: cloneMatchMap(match),
	}
	c.mu.Unlock()
	return map[string]interface{}{"result": map[string]interface{}{"objectId": id}}, nil
}

func (c *handleConn) handleEval(ctx context.Context, expr string) (interface{}, error) {
	switch {
	case strings.HasPrefix(strings.TrimSpace(expr), "/*"):
		return map[string]interface{}{"injected": true, "version": locator.Version}, nil
	case strings.Contains(expr, "__w7h_sel.findAll"):
		c.mu.Lock()
		c.findAllCalls++
		n := c.findAllCalls
		hook := c.findAllFn
		block := c.blockFindAll && n > 1
		var matches []map[string]interface{}
		for _, match := range c.matches {
			matches = append(matches, cloneMatchMap(match))
		}
		c.mu.Unlock()
		if block {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if hook != nil {
			var err error
			matches, err = hook(ctx, n)
			if err != nil {
				return nil, err
			}
		}
		return map[string]interface{}{"ok": true, "matches": matches}, nil
	case strings.Contains(expr, "__w7h_sel.text"):
		c.mu.Lock()
		c.textCalls++
		text := c.textResult
		c.mu.Unlock()
		return map[string]interface{}{"ok": true, "text": text}, nil
	case strings.Contains(expr, "__w7h_sel.scroll"):
		return map[string]interface{}{"ok": true, "rect": map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}}, nil
	case strings.Contains(expr, "__w7h_sel.center"):
		return map[string]interface{}{"ok": true, "x": 60, "y": 35, "rect": map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}}, nil
	case strings.Contains(expr, "__w7h_sel.prepareFill"), strings.Contains(expr, "__w7h_sel.setEmpty"),
		strings.Contains(expr, "__w7h_sel.fire"), strings.Contains(expr, "__w7h_sel.keyTarget"):
		return map[string]interface{}{"ok": true}, nil
	default:
		return nil, nil
	}
}

func (c *handleConn) Eval(ctx context.Context, expr string, out interface{}) error {
	reply, err := c.handleEval(ctx, expr)
	if err != nil {
		return err
	}
	return decodeInto(out, reply)
}

func (c *handleConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.handlers = append(c.handlers, fn)
	c.mu.Unlock()
}

func (c *handleConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *handleConn) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *handleConn) callsOf(method string) []protoCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []protoCall
	for _, call := range c.calls {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func newHandleTestPage(t *testing.T, conn *handleConn) (*Page, *frameRegistry) {
	t.Helper()
	eng := newProtoEngine(core.EngineOptions{})
	p := newPage(eng, Target{ID: "root", Type: "page", URL: "http://example.test/"}, conn, "", false)
	r := p.frames
	if r == nil {
		t.Fatal("handleConn 应启用 frameRegistry")
	}
	r.root.ready = true
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "loader-1", URL: "http://example.test/"}}, "", r.root)
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, r
}

func captureLogs(t *testing.T) *[]string {
	t.Helper()
	old := logf
	var mu sync.Mutex
	logs := []string{}
	logf = func(format string, args ...interface{}) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	t.Cleanup(func() { logf = old })
	return &logs
}

func logsContain(logs *[]string, parts ...string) bool {
	for _, line := range *logs {
		ok := true
		for _, part := range parts {
			if !strings.Contains(line, part) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// AC-1/AC-5/AC-6：句柄字段、backendNodeId 来源与归属校验。
func TestHandleOwnershipAndBackendSource(t *testing.T) {
	logs := captureLogs(t)
	conn := newHandleConn("session-root")
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	conn.backendReply = protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	p, r := newHandleTestPage(t, conn)
	ctx := context.Background()

	h, err := p.ResolveHandle(ctx, "#a")
	if err != nil {
		t.Fatalf("ResolveHandle: %v", err)
	}
	if h.SessionID != "session-root" || h.FrameID != "root" || h.LoaderID != "loader-1" ||
		h.WorldID != r.frames["root"].world || h.BackendNodeID != 701 || h.ObjectID == "" || h.Source() != HandleSourceSelector {
		t.Fatalf("句柄字段异常：%+v source=%s", h, h.Source())
	}
	if !h.Valid() {
		t.Fatal("刚捕获的句柄应有效")
	}

	// 跨 world 复用必须直接拒绝，且不得发出鼠标事件。
	cross := &ElementHandle{
		SessionID: h.SessionID, FrameID: h.FrameID, LoaderID: h.LoaderID,
		WorldID: h.WorldID + 1, BackendNodeID: h.BackendNodeID, ObjectID: h.ObjectID,
		page: h.page, source: h.source, raw: h.raw, spec: cloneSpec(h.spec), specOK: h.specOK,
		index: h.index, identity: h.identity, world: h.world, owners: append([]frameWorld(nil), h.owners...),
	}
	if cross.Valid() {
		t.Fatal("跨 world 句柄不应有效")
	}
	before := len(conn.callsOf("Input.dispatchMouseEvent"))
	if err := cross.Click(ctx, core.ActionOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("跨 world 句柄应 detached，实际 %v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != before {
		t.Fatalf("无效句柄发出了鼠标事件：%d -> %d", before, got)
	}

	bh, err := p.ResolveBackendHandle(ctx, "root", 888)
	if err != nil {
		t.Fatalf("ResolveBackendHandle: %v", err)
	}
	if bh.Source() != HandleSourceBackendNodeID || bh.BackendNodeID != 888 ||
		bh.SessionID != "session-root" || bh.FrameID != "root" || bh.WorldID == 0 {
		t.Fatalf("backendNodeId 句柄字段异常：%+v", bh)
	}
	if err := bh.Click(ctx, core.ActionOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("backendNodeId 根句柄应可通过 objectId 执行动作：%v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 3 {
		t.Fatalf("backendNodeId 点击事件数=%d，期望 3", got)
	}
	bh.Invalidate("reload")
	if err := bh.Click(ctx, core.ActionOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("失效 backend 句柄应 detached，实际 %v", err)
	}
	if !logsContain(logs, "error_code=detached", "failure_class=handle_detached",
		"session=session-root", "page=root", "frame=root", "handle_source=backendNodeId") {
		t.Fatalf("缺少 backendNodeId 句柄失效日志：%v", *logs)
	}
	if _, err := p.ResolveBackendHandle(ctx, "missing-frame", 889); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 session/world 应返回 unsupported，实际 %v", err)
	}
	if !logsContain(logs, "error_code=unsupported_capability", "failure_class=unsupported_capability",
		"session=session-root", "page=root", "frame=missing-frame", "handle_source=backendNodeId") {
		t.Fatalf("缺少 backendNodeId capability 日志：%v", *logs)
	}
}

// AC-2：三类生命周期事件各自置失效，同 loader 事件不误伤。
func TestHandleLifecycleInvalidatesOnNavigationAndContextEvents(t *testing.T) {
	conn := newHandleConn("session-root")
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	p, r := newHandleTestPage(t, conn)
	ctx := context.Background()

	cases := []struct {
		name   string
		reason string
		emit   func(*ElementHandle)
	}{
		{
			name: "frameNavigated", reason: "frame_navigated",
			emit: func(*ElementHandle) {
				p.handleEvent("Page.frameNavigated", json.RawMessage(`{"frame":{"id":"root","loaderId":"loader-2","url":"http://example.test/next"}}`))
			},
		},
		{
			name: "executionContextDestroyed", reason: "execution_context_destroyed",
			emit: func(h *ElementHandle) {
				p.handleEvent("Runtime.executionContextDestroyed", json.RawMessage(fmt.Sprintf(`{"executionContextId":%d}`, h.WorldID)))
			},
		},
		{
			name: "executionContextsCleared", reason: "execution_contexts_cleared",
			emit: func(*ElementHandle) {
				p.handleEvent("Runtime.executionContextsCleared", json.RawMessage(`{}`))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, err := p.ResolveHandle(ctx, "#a")
			if err != nil {
				t.Fatalf("ResolveHandle: %v", err)
			}
			if !h.Valid() || h.InvalidReason() != "" {
				t.Fatalf("前置句柄应有效：%+v", h)
			}
			tc.emit(h)
			if h.Valid() {
				t.Fatalf("%s 后旧句柄仍有效", tc.name)
			}
			if got := h.InvalidReason(); got != tc.reason {
				t.Fatalf("InvalidReason=%q，期望 %q", got, tc.reason)
			}
			if got := r.frames["root"].world; got != 0 {
				t.Fatalf("%s 后旧 world 未清理：%d", tc.name, got)
			}
		})
	}

	// 同一 loader 的重复事件不改变 frameState，也不得误判句柄失效。
	h, err := p.ResolveHandle(ctx, "#a")
	if err != nil {
		t.Fatal(err)
	}
	loader := r.frames["root"].LoaderID
	currentURL := r.frames["root"].URL
	p.handleEvent("Page.frameNavigated", json.RawMessage(fmt.Sprintf(`{"frame":{"id":"root","loaderId":%q,"url":%q}}`, loader, currentURL)))
	if !h.Valid() {
		t.Fatalf("同 loader 事件不应使句柄失效：%s", h.InvalidReason())
	}
}

func TestHandleLegacyRuntimeContextEventsInvalidate(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	h, err := p.ResolveHandle(context.Background(), "#a")
	if err != nil {
		t.Fatalf("legacy ResolveHandle: %v", err)
	}
	if h.SessionID != "proto-1" || h.FrameID != "proto-1" || h.LoaderID != "" || h.WorldID != 0 || !h.Valid() {
		t.Fatalf("legacy 句柄字段异常：%+v", h)
	}
	p.handleEvent("Runtime.executionContextDestroyed", json.RawMessage(`{"executionContextId":1}`))
	if h.Valid() || h.InvalidReason() != "Runtime.executionContextDestroyed" {
		t.Fatalf("legacy context 销毁未置失效：valid=%v reason=%q", h.Valid(), h.InvalidReason())
	}
	h2, err := p.ResolveHandle(context.Background(), "#a")
	if err != nil {
		t.Fatal(err)
	}
	p.handleEvent("Runtime.executionContextsCleared", json.RawMessage(`{}`))
	if h2.Valid() || h2.InvalidReason() != "Runtime.executionContextsCleared" {
		t.Fatalf("legacy contexts clear 未置失效：valid=%v reason=%q", h2.Valid(), h2.InvalidReason())
	}
	_ = conn
}

// AC-1/AC-2：OOPIF 句柄固定到子 session/frame/loader/world，子 session
// 的 context 销毁只影响该句柄，新解析重新进入原 frame 而非退回主文档。
func TestHandleOOPIFStaysInChildSessionWorld(t *testing.T) {
	rootConn := newHandleConn("session-root")
	childConn := newHandleConn("session-child")
	childConn.frameID = "child"
	rootConn.children = map[string]Conn{"remote-child": childConn}
	rootConn.frameOwnerFrameID = "child"
	childConn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 5, "y": 6, "w": 80, "h": 20})}

	p, r := newHandleTestPage(t, rootConn)
	r.frames["root"].world = 11
	childSession := &frameSession{conn: childConn, id: "session-child", root: "child", parent: r.root, ready: true}
	r.sessions["child"] = childSession
	r.frames["child"] = &frameState{
		frameInfo: frameInfo{ID: "child", ParentID: "root", LoaderID: "loader-child", URL: "http://child.test/"},
		world:     22, session: childSession,
	}

	ctx := context.Background()
	h, err := p.Frame("#outer").Locator("#child-btn").(*Locator).Resolve(ctx)
	if err != nil {
		t.Fatalf("OOPIF Resolve: %v", err)
	}
	if h.SessionID != "session-child" || h.FrameID != "child" || h.LoaderID != "loader-child" ||
		h.WorldID != 22 || h.Source() != HandleSourceSelector {
		t.Fatalf("OOPIF 句柄未绑定子归属：%+v", h)
	}
	if len(rootConn.callsOf("Runtime.callFunctionOn")) != 0 {
		t.Fatal("子 frame 句柄的节点读取不应落到主 session")
	}
	if len(childConn.callsOf("Runtime.callFunctionOn")) == 0 {
		t.Fatal("子 frame 句柄应在子 session 内读取对象")
	}

	p.handleFrameEvent(childSession, "Runtime.executionContextDestroyed", json.RawMessage(`{"executionContextId":22}`))
	if h.Valid() || h.InvalidReason() != "execution_context_destroyed" {
		t.Fatalf("子 context 销毁后句柄未失效：valid=%v reason=%q", h.Valid(), h.InvalidReason())
	}
	// 重新解析必须仍走子 session，并取得新的 isolated world。
	fresh, err := p.Frame("#outer").Locator("#child-btn").(*Locator).Resolve(ctx)
	if err != nil {
		t.Fatalf("OOPIF 重新解析: %v", err)
	}
	if fresh.SessionID != "session-child" || fresh.FrameID != "child" || fresh.WorldID == h.WorldID {
		t.Fatalf("重新解析未回到子 frame 的新 world：%+v", fresh)
	}
}

// AC-3/AC-4：副作用前失效可重解析，保持同一语义目标，且只执行一次动作。
func TestHandleRetrySucceedsForSameSemanticTarget(t *testing.T) {
	conn := newHandleConn("session-root")
	base := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	conn.matches = []map[string]interface{}{base}
	conn.resolveFn = func(_ context.Context, n int) (map[string]interface{}, error) {
		return protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}), nil
	}
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	conn.matches = []map[string]interface{}{base}
	p, _ := newHandleTestPage(t, conn)
	ctx := context.Background()

	got, err := p.Locator("#a").Text(ctx)
	if err != nil || got != "文案" {
		t.Fatalf("句柄重解析后读取失败：got=%q err=%v", got, err)
	}
	if conn.resolveCalls != 2 {
		t.Fatalf("解析次数=%d，期望 2（初次 + 1 次重试）", conn.resolveCalls)
	}
	if conn.findAllCalls != 2 {
		t.Fatalf("定位次数=%d，期望 2", conn.findAllCalls)
	}
	if conn.textCalls != 1 {
		t.Fatalf("副作用次数=%d，期望 1", conn.textCalls)
	}
}

func TestHandleNarrowedBindingSurvivesRetry(t *testing.T) {
	conn := newHandleConn("session-root")
	other := protoMatch(map[string]float64{"x": 0, "y": 0, "w": 100, "h": 30})
	other["id"] = "twin"
	other["text"] = "同构"
	target := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	target["id"] = "target"
	target["text"] = "目标"
	conn.matches = []map[string]interface{}{other, target}
	conn.findAllFn = func(context.Context, int) ([]map[string]interface{}, error) {
		return []map[string]interface{}{cloneMatchMap(other), cloneMatchMap(target)}, nil
	}
	conn.resolveFn = func(context.Context, int) (map[string]interface{}, error) {
		return cloneMatchMap(target), nil
	}
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)

	h, err := p.Locator("button").Nth(1).(*Locator).Resolve(context.Background())
	if err != nil {
		t.Fatalf("Nth(1).Resolve: %v", err)
	}
	got, err := h.Text(context.Background())
	if err != nil || got != "文案" {
		t.Fatalf("收窄句柄重试失败：got=%q err=%v", got, err)
	}
	if conn.resolveCalls != 2 || conn.textCalls != 1 {
		t.Fatalf("重试统计异常：resolve=%d text=%d", conn.resolveCalls, conn.textCalls)
	}
}

func TestHandleLiveNodeMayChangeVolatileText(t *testing.T) {
	conn := newHandleConn("session-root")
	base := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	base["text"] = "提交"
	base["a11y"] = "提交"
	conn.matches = []map[string]interface{}{base}
	conn.textResult = "提交"
	conn.infoFn = func(_ context.Context, n int, _ string, obj *handleObject) (map[string]interface{}, error) {
		if n >= 2 {
			obj.match["text"] = "提交中"
			obj.match["a11y"] = "提交中"
			conn.textResult = "提交中"
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)
	h, err := p.ResolveHandle(context.Background(), "#a")
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Text(context.Background())
	if err != nil || got != "提交中" {
		t.Fatalf("存活节点文案变化不应被当作失效：got=%q err=%v", got, err)
	}
	if conn.resolveCalls != 1 {
		t.Fatalf("同一存活节点不应重解析，resolveCalls=%d", conn.resolveCalls)
	}
}

func TestHandleClickUsesBoundObjectAfterDOMOrderChanges(t *testing.T) {
	conn := newHandleConn("session-root")
	target := protoMatch(map[string]float64{"x": 100, "y": 100, "w": 20, "h": 20})
	target["id"] = "target"
	conn.matches = []map[string]interface{}{target}
	conn.centerByObject = map[string]float64{"obj-1": 222}
	p, _ := newHandleTestPage(t, conn)

	h, err := p.ResolveHandle(context.Background(), "#target")
	if err != nil {
		t.Fatal(err)
	}
	// 捕获后选择器若重新求值会命中排在前面的同构节点；动作必须继续使用
	// 已绑定的 objectId。
	conn.mu.Lock()
	other := protoMatch(map[string]float64{"x": 1, "y": 1, "w": 20, "h": 20})
	other["id"] = "new-first"
	other["text"] = "同构"
	conn.matches = []map[string]interface{}{other, target}
	conn.mu.Unlock()
	if err := h.Click(context.Background(), core.ActionOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	mouse := conn.callsOf("Input.dispatchMouseEvent")
	if len(mouse) != 3 || intParam(mouse[1].Params["x"]) != 222 {
		t.Fatalf("点击坐标未绑定 objectId：%+v", mouse)
	}
	for _, call := range conn.callsOf("Runtime.evaluate") {
		if expr, _ := call.Params["expression"].(string); strings.Contains(expr, "__w7h_sel.center") {
			t.Fatalf("动作仍通过 selector 重新计算坐标：%s", expr)
		}
	}
}

// AC-3/AC-4：重试不得命中不同语义目标，重试封顶 3 次且不触发任何输入。
func TestHandleRetryStopsAtBudgetWithoutTwinClick(t *testing.T) {
	logs := captureLogs(t)
	conn := newHandleConn("session-root")
	expected := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	expected["id"] = "expected"
	expected["text"] = "目标"
	other := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	other["id"] = "twin"
	other["text"] = "同构"
	conn.matches = []map[string]interface{}{expected}
	conn.resolveFn = func(_ context.Context, n int) (map[string]interface{}, error) {
		if n == 1 {
			return expected, nil
		}
		return other, nil
	}
	conn.findAllFn = func(_ context.Context, n int) ([]map[string]interface{}, error) {
		if n == 1 {
			return []map[string]interface{}{expected}, nil
		}
		return []map[string]interface{}{other}, nil
	}
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)
	ctx := context.Background()

	scope := []core.ScopeStep{{Kind: "shadow", Selector: "#host"}}
	err := p.LocatorScoped("#twin", scope).Click(ctx, core.ActionOptions{Timeout: 2 * time.Second})
	if !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("语义目标变化应返回 detached，实际 %v", err)
	}
	wantResolves := 1 + maxHandleRetries
	if conn.resolveCalls != wantResolves || conn.findAllCalls != wantResolves {
		t.Fatalf("解析次数 resolve=%d findAll=%d，应为首次 1 次 + 重试 %d 次", conn.resolveCalls, conn.findAllCalls, maxHandleRetries)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 0 {
		t.Fatalf("语义目标变化后仍发出 %d 次鼠标事件", got)
	}
	// 每次重解析都必须携带原始 scope，禁止退回主文档。
	var scoped int
	for _, call := range conn.callsOf("Runtime.evaluate") {
		expr, _ := call.Params["expression"].(string)
		if strings.Contains(expr, "__w7h_sel.findAll") && strings.Contains(expr, `"kind":"shadow"`) &&
			strings.Contains(expr, `"selector":"#host"`) {
			scoped++
		}
	}
	if scoped != wantResolves {
		t.Fatalf("带 scope 的定位=%d，期望 %d", scoped, wantResolves)
	}
	if !logsContain(logs, "error_code=detached", "handle_source=selector", "retries=3") {
		t.Fatalf("缺少最终 detached 日志：%v", *logs)
	}
}

// AC-3：总超时覆盖重解析等待，超时返回 timeout 而非无限 detached。
func TestHandleRetryHonorsActionTotalTimeout(t *testing.T) {
	conn := newHandleConn("session-root")
	base := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	conn.matches = []map[string]interface{}{base}
	conn.blockFindAll = true
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)

	const budget = 120 * time.Millisecond
	start := time.Now()
	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: budget})
	elapsed := time.Since(start)
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("总预算耗尽应返回 timeout，实际 %v", err)
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("重试突破动作总超时：%s（预算 %s）", elapsed, budget)
	}
}

// AC-5/AC-6：拿不到 OOPIF session 时立即 unsupported，不进入句柄重试。
func TestHandleUnsupportedCapabilityIsNotRetried(t *testing.T) {
	logs := captureLogs(t)
	conn := &frameTestConn{}
	conn.handle = func(method string, params, out interface{}) error {
		switch method {
		case "Runtime.evaluate":
			args := params.(map[string]interface{})
			if args["contextId"] != 1 {
				return fmt.Errorf("missing isolated context: %v", args)
			}
			switch expr := args["expression"].(string); {
			case strings.HasPrefix(expr, "__w7h_sel.frameLocal"):
				return frameReply(out, `{"result":{"value":false}}`)
			case strings.HasPrefix(expr, "__w7h_sel.frameOwner"):
				return frameReply(out, `{"result":{"objectId":"owner"}}`)
			default:
				return fmt.Errorf("unexpected selector evaluation: %s", expr)
			}
		case "DOM.describeNode":
			return frameReply(out, `{"node":{"frameId":"child"}}`)
		case "Runtime.releaseObject":
			return nil
		default:
			return fmt.Errorf("unexpected CDP command: %s", method)
		}
	}
	eng := newProtoEngine(core.EngineOptions{})
	p := newPage(eng, Target{ID: "root"}, conn, "", false)
	r := p.frames
	r.root.ready = true
	r.frames["root"] = &frameState{frameInfo: frameInfo{ID: "root", LoaderID: "main"}, world: 1, session: r.root}
	r.frames["child"] = &frameState{frameInfo: frameInfo{ID: "child", ParentID: "root", LoaderID: "child"}, session: r.root}

	err := p.Frame("#outer").Locator("#x").Click(context.Background(), core.ActionOptions{Timeout: time.Second})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 OOPIF session 应返回 unsupported，实际 %v", err)
	}
	if len(conn.callsOf("Runtime.callFunctionOn")) != 0 || len(conn.callsOf("DOM.describeNode")) != 1 {
		t.Fatalf("能力缺失不应进入句柄解析重试：%+v", conn.calls)
	}
	if !logsContain(logs, "error_code=unsupported_capability", "failure_class=unsupported_capability",
		"retryable=false", "session=root", "page=root", "frame=child", "handle_source=selector", "retries=0") {
		t.Fatalf("缺少 unsupported 分类日志：%v", *logs)
	}
}

// AC-5：句柄失效后重解析期间若发现 session/world 不可用，立即返回
// unsupported_capability，不消耗重试预算，也不记录 handle_retry。
func TestHandleCapabilityLossDuringRetryDoesNotConsumeBudget(t *testing.T) {
	logs := captureLogs(t)
	conn := newHandleConn("session-root")
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	var r *frameRegistry
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			r.root.ready = false // 模拟重解析前 session/world 能力消失。
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	p, rr := newHandleTestPage(t, conn)
	r = rr

	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: 2 * time.Second})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("重解析能力缺失应返回 unsupported，实际 %v", err)
	}
	if len(conn.callsOf("Input.dispatchMouseEvent")) != 0 {
		t.Fatal("能力缺失后不应派发点击")
	}
	for _, line := range *logs {
		if strings.Contains(line, "handle_retry") {
			t.Fatalf("能力缺失不应消耗重试预算：%s", line)
		}
	}
	if !logsContain(logs, "error_code=unsupported_capability", "failure_class=unsupported_capability",
		"handle_source=selector", "retries=0") {
		t.Fatalf("缺少 capability 终止日志：%v", *logs)
	}
}
