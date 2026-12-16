package page

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

// protoCall 是一次被记录的 CDP 调用。
type protoCall struct {
	Method string
	Params map[string]interface{}
}

// protoConn 是脚本化的 page.Conn：不启动浏览器、不依赖 Windows，
// 用来在 Linux CI 上锁住输入序列、dialog 决策、事件队列与导航状态机。
type protoConn struct {
	mu      sync.Mutex
	calls   []protoCall
	onEvent func(string, json.RawMessage)
	onCall  func(string)
	closed  bool

	url     string
	ready   string
	matches []map[string]interface{}
	centerX float64
	centerY float64
	rect    map[string]float64
	// emptyUntil 之前 findAll 返回空，用于测试"元素迟到 + 阶段二重试"。
	emptyUntil time.Time
	// callErr 让指定 CDP 方法返回错误，用于测输入故障分类。
	callErr map[string]error
}

type protoTransport struct{}

func (protoTransport) Targets(context.Context) ([]Target, error) { return nil, nil }
func (protoTransport) Dial(context.Context, string) (Conn, error) {
	return nil, errors.New("proto: 不支持建连")
}
func (protoTransport) NewTarget(context.Context, string) (Target, error) {
	return Target{}, errors.New("proto: 不支持新开标签")
}
func (protoTransport) CloseTarget(context.Context, string) error { return nil }

func newProtoEngine(opts core.EngineOptions, caps ...core.Capability) *Engine {
	if len(caps) > 0 {
		opts.Capabilities = caps[0]
	} else if opts.Capabilities == 0 {
		opts.Capabilities = core.CapabilitiesM2
	}
	opts = opts.Normalize()
	return &Engine{
		opts:  opts,
		tr:    protoTransport{},
		name:  "proto",
		pages: map[string]*Page{},
		known: map[string]bool{},
		stop:  make(chan struct{}),
	}
}

func newProtoConn() *protoConn {
	rect := map[string]float64{"x": 100, "y": 200, "w": 20, "h": 40}
	return &protoConn{
		url:     "http://example.test/",
		ready:   "complete",
		centerX: 110,
		centerY: 220,
		rect:    rect,
		matches: []map[string]interface{}{protoMatch(rect)},
	}
}

func protoMatch(rect map[string]float64) map[string]interface{} {
	return map[string]interface{}{
		"index": 0, "tag": "input", "text": "", "id": "a", "testid": "",
		"name": "", "role": "textbox", "a11y": "", "value": "",
		"checked": false, "visible": true, "enabled": true, "editable": true,
		"rect": rect, "blocker": "", "stable_sel": "#a",
	}
}

func (c *protoConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	c.mu.Lock()
	call := protoCall{Method: method}
	switch v := params.(type) {
	case map[string]interface{}:
		call.Params = v
	case nil:
	default:
		b, _ := json.Marshal(v)
		var m map[string]interface{}
		if json.Unmarshal(b, &m) == nil {
			call.Params = m
		}
	}
	c.calls = append(c.calls, call)
	hook := c.onCall
	callErr := error(nil)
	if c.callErr != nil {
		callErr = c.callErr[method]
	}
	var reply interface{}
	switch method {
	case "Runtime.evaluate":
		if p, ok := call.Params["returnByValue"].(bool); ok && !p {
			reply = map[string]interface{}{"result": map[string]interface{}{"objectId": "proto-object"}}
		}
	case "DOM.describeNode":
		reply = map[string]interface{}{"node": map[string]interface{}{
			"backendNodeId": 701, "frameId": "",
		}}
	case "Runtime.callFunctionOn":
		decl, _ := call.Params["functionDeclaration"].(string)
		var value interface{}
		switch {
		case strings.Contains(decl, "infoElement"):
			matches := append([]map[string]interface{}(nil), c.matches...)
			empty := !c.emptyUntil.IsZero() && time.Now().Before(c.emptyUntil)
			if !empty && len(matches) > 0 {
				value = matches[0]
			}
		case strings.Contains(decl, "scrollElementIntoView"):
			value = map[string]interface{}{"ok": true, "rect": c.rect}
		case strings.Contains(decl, "centerElement"):
			value = map[string]interface{}{"ok": true, "x": c.centerX, "y": c.centerY, "rect": c.rect}
		case strings.Contains(decl, "textElement"):
			value = map[string]interface{}{"ok": true, "text": "文案"}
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
		if value != nil {
			reply = map[string]interface{}{"result": map[string]interface{}{"value": value}}
		} else {
			reply = map[string]interface{}{"result": map[string]interface{}{"value": nil}}
		}
	}
	c.mu.Unlock()
	if hook != nil {
		hook(method)
	}
	if callErr != nil {
		return callErr
	}
	if reply != nil && out != nil {
		b, err := json.Marshal(reply)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c *protoConn) Eval(ctx context.Context, expr string, out interface{}) error {
	c.mu.Lock()
	c.calls = append(c.calls, protoCall{Method: "Runtime.evaluate", Params: map[string]interface{}{"expression": expr}})
	url, ready := c.url, c.ready
	matches := append([]map[string]interface{}(nil), c.matches...)
	cx, cy, rect := c.centerX, c.centerY, c.rect
	empty := !c.emptyUntil.IsZero() && time.Now().Before(c.emptyUntil)
	c.mu.Unlock()

	var value interface{}
	switch {
	case strings.HasPrefix(strings.TrimSpace(expr), "/*"):
		value = map[string]interface{}{"injected": true, "version": locator.Version}
	case expr == "document.readyState":
		value = ready
	case expr == "location.href":
		value = url
	case expr == "document.title":
		value = "proto"
	case strings.Contains(expr, "__w7h_sel.findAll"):
		if empty {
			value = map[string]interface{}{"ok": true, "matches": []map[string]interface{}{}}
		} else {
			value = map[string]interface{}{"ok": true, "matches": matches}
		}
	case strings.Contains(expr, "__w7h_sel.center"):
		value = map[string]interface{}{"ok": true, "x": cx, "y": cy, "rect": rect}
	case strings.Contains(expr, "__w7h_sel.scroll"):
		value = map[string]interface{}{"ok": true, "rect": rect}
	case strings.Contains(expr, "__w7h_sel."):
		value = map[string]interface{}{"ok": true, "text": "文案", "found": true, "value": "v", "checked": false, "tag": "input"}
	}
	if out == nil || value == nil {
		return nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (c *protoConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

func (c *protoConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *protoConn) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *protoConn) emit(method string, payload interface{}) {
	c.mu.Lock()
	fn := c.onEvent
	c.mu.Unlock()
	if fn == nil {
		return
	}
	b, _ := json.Marshal(payload)
	fn(method, json.RawMessage(b))
}

func (c *protoConn) snapshot() []protoCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]protoCall(nil), c.calls...)
}

func (c *protoConn) callsBy(method string) []protoCall {
	var out []protoCall
	for _, call := range c.snapshot() {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func (c *protoConn) evalExprs() []string {
	var out []string
	for _, call := range c.callsBy("Runtime.evaluate") {
		if expr, ok := call.Params["expression"].(string); ok {
			out = append(out, expr)
		}
	}
	return out
}

// intParam 把脚本化参数里的数字统一成 int（Go map 与 JSON 解码后的类型不同）。
func intParam(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return -1
}

func (c *protoConn) waitFor(t *testing.T, method string, timeout time.Duration) protoCall {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if calls := c.callsBy(method); len(calls) > 0 {
			return calls[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("等不到 %s 调用", method)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// newProtoPage 构造一个已 start 的 Page：事件接收、队列分发都在跑，但不连浏览器。
func newProtoPage(t *testing.T, opts core.EngineOptions) (*Page, *protoConn) {
	t.Helper()
	eng := newProtoEngine(opts)
	conn := newProtoConn()
	p := newPage(eng, Target{ID: "proto-1", Type: "page", URL: conn.url}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, conn
}

// ---- SPEC-023：输入序列 ----

func TestProtocolClickPointMouseSequence(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	if err := p.ClickPoint(context.Background(), 10, 20, core.ActionOptions{ClickCount: 2}); err != nil {
		t.Fatal(err)
	}
	mouse := conn.callsBy("Input.dispatchMouseEvent")
	if len(mouse) != 6 {
		t.Fatalf("双击应产生 6 次鼠标事件，实际 %d", len(mouse))
	}
	wantTypes := []string{"mouseMoved", "mousePressed", "mouseReleased", "mouseMoved", "mousePressed", "mouseReleased"}
	wantCounts := []int{0, 1, 1, 0, 2, 2}
	for i, call := range mouse {
		if got := call.Params["type"]; got != wantTypes[i] {
			t.Fatalf("第 %d 个事件 type=%v，期望 %s", i, got, wantTypes[i])
		}
		if got := intParam(call.Params["clickCount"]); got != wantCounts[i] {
			t.Fatalf("第 %d 个事件 clickCount=%v，期望 %v", i, call.Params["clickCount"], wantCounts[i])
		}
	}
	pressed := mouse[1]
	if pressed.Params["button"] != "left" || intParam(pressed.Params["buttons"]) != 1 {
		t.Fatalf("按下参数异常：%+v", pressed.Params)
	}
}

func TestProtocolModifierMask(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	mods := []core.Modifier{core.ModAlt, core.ModControl, core.ModMeta, core.ModShift}
	if err := p.ClickPoint(context.Background(), 1, 2, core.ActionOptions{Modifiers: mods}); err != nil {
		t.Fatal(err)
	}
	for _, call := range conn.callsBy("Input.dispatchMouseEvent") {
		if got := call.Params["modifiers"]; got != 15 {
			t.Fatalf("修饰键位=%v，期望 15（Alt1|Ctrl2|Meta4|Shift8）：%+v", got, call.Params)
		}
	}
}

func TestProtocolTypeUsesKeyEvents(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	if err := p.Locator("#a").Type(context.Background(), "ab", core.ActionOptions{}); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if got := conn.callsBy("Input.insertText"); len(got) != 0 {
		t.Fatalf("type 不能退化成 Input.insertText：%+v", got)
	}
	var downs, ups int
	for _, call := range conn.callsBy("Input.dispatchKeyEvent") {
		switch call.Params["type"] {
		case "keyDown":
			downs++
		case "keyUp":
			ups++
		}
	}
	if downs != 2 || ups != 2 {
		t.Fatalf("keydown=%d keyup=%d，期望 2/2", downs, ups)
	}
}

// SPEC-026：旧 browser_act select 必须一次 selectOption 完成单遍历匹配，
// 不能退化成 label/value 多轮试探。
func TestProtocolLegacySelectUsesSinglePass(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	if err := p.Locator("#a").(*Locator).SelectLegacyText(context.Background(), "京", core.ActionOptions{}); err != nil {
		t.Fatalf("SelectLegacyText: %v", err)
	}
	var selects []protoCall
	var findAll int
	for _, call := range conn.callsBy("Runtime.evaluate") {
		expr, _ := call.Params["expression"].(string)
		if strings.Contains(expr, "__w7h_sel.findAll") {
			findAll++
		}
	}
	for _, call := range conn.callsBy("Runtime.callFunctionOn") {
		if decl, _ := call.Params["functionDeclaration"].(string); strings.Contains(decl, "selectOptionElement") {
			selects = append(selects, call)
		}
	}
	if len(selects) != 1 {
		t.Fatalf("selectOption 调用 %d 次，期望 1 次：%+v", len(selects), selects)
	}
	payload, _ := json.Marshal(selects[0].Params)
	if !strings.Contains(string(payload), `"legacy"`) || !strings.Contains(string(payload), `"京"`) {
		t.Fatalf("selectOption 未使用 legacy 单遍历参数：%s", payload)
	}
	if findAll == 0 {
		t.Fatal("legacy select 绕过了 Locator 定位链")
	}
}

// SPEC-021 严格模式同样约束 legacy select：多匹配时不得执行 selectOption。
func TestProtocolLegacySelectStrictMode(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.matches = []map[string]interface{}{protoMatch(conn.rect), protoMatch(conn.rect)}
	conn.mu.Unlock()
	err := p.Locator("#a").(*Locator).SelectLegacyText(context.Background(), "京", core.ActionOptions{})
	if !core.IsCode(err, core.CodeStrictMode) {
		t.Fatalf("多匹配应报 strict_mode_violation，实际 %v", err)
	}
	for _, call := range conn.callsBy("Runtime.evaluate") {
		expr, _ := call.Params["expression"].(string)
		if strings.Contains(expr, "__w7h_sel.selectOption") {
			t.Fatalf("严格模式失败后不应执行 selectOption：%s", expr)
		}
	}
	for _, call := range conn.callsBy("Runtime.callFunctionOn") {
		if decl, _ := call.Params["functionDeclaration"].(string); strings.Contains(decl, "selectOptionElement") {
			t.Fatalf("严格模式失败后不应执行 selectOptionElement：%s", decl)
		}
	}
}

// guardProtoConn 记录 Page 安装的守卫策略，用于验证策略是"每次读取"而非启动快照。
type guardProtoConn struct {
	*protoConn
	policy func() (string, bool, []string)
}

func (g *guardProtoConn) InstallGuard(policy func() (string, bool, []string), _ func(string)) error {
	g.policy = policy
	return nil
}

func TestProtocolPageGuardReadsLatestPolicy(t *testing.T) {
	eng := newProtoEngine(core.EngineOptions{ReadOnly: true})
	mode := "readonly"
	eng.SetGuardPolicy(func() (string, bool, []string) { return mode, false, []string{"a.local"} })

	conn := &guardProtoConn{protoConn: newProtoConn()}
	p := newPage(eng, Target{ID: "guard-p"}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })

	if conn.policy == nil {
		t.Fatal("Page.start 应安装 guard 策略")
	}
	if got, _, _ := conn.policy(); got != "readonly" {
		t.Fatalf("初始策略=%q，期望 readonly", got)
	}
	mode = "interactive"
	if got, _, _ := conn.policy(); got != "interactive" {
		t.Fatal("guard 仍在用启动时的配置快照，配置切换不生效")
	}

	// 替换整个 policy 函数（而不是只改旧闭包捕获的变量）也必须对已安装页面生效。
	eng.SetGuardPolicy(func() (string, bool, []string) { return "interactive", true, []string{"b.local"} })
	gotMode, blockPost, hosts := conn.policy()
	if gotMode != "interactive" || !blockPost || len(hosts) != 1 || hosts[0] != "b.local" {
		t.Fatalf("SetGuardPolicy 未作用于已安装页面：mode=%q blockPost=%v hosts=%v", gotMode, blockPost, hosts)
	}
}

// SPEC-021/026：跨 frame 动作在 M1 明确失败，且不会发出任何鼠标事件。
func TestProtocolFrameActionFailsBeforeInput(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	err := p.Frame("iframe").Locator("#x").Click(context.Background(), core.ActionOptions{})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("跨 frame 动作应返回 unsupported，实际 %v", err)
	}
	if got := conn.callsBy("Input.dispatchMouseEvent"); len(got) != 0 {
		t.Fatalf("失败前不应发送鼠标事件：%+v", got)
	}
}

// ---- SPEC-024：dialog 与事件队列 ----
func TestProtocolDialogDefaultDismiss(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.emit("Page.javascriptDialogOpening", map[string]interface{}{"type": "confirm", "message": "m"})
	call := conn.waitFor(t, "Page.handleJavaScriptDialog", 2*time.Second)
	if call.Params["accept"] != false {
		t.Fatalf("默认应 dismiss：%+v", call.Params)
	}
	_ = p
}

func TestProtocolDialogSlowHandlerFallback(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	p.OnDialog(func(DialogInfo) DialogDecision {
		time.Sleep(time.Second)
		return DialogDecision{Accept: true}
	})
	start := time.Now()
	conn.emit("Page.javascriptDialogOpening", map[string]interface{}{"type": "alert", "message": "m"})
	call := conn.waitFor(t, "Page.handleJavaScriptDialog", 2*time.Second)
	if elapsed := time.Since(start); elapsed > 800*time.Millisecond {
		t.Fatalf("慢 handler 应在 180ms 后按 dismiss 兜底，实际 %s", elapsed)
	}
	if call.Params["accept"] != false {
		t.Fatalf("慢 handler 应 dismiss：%+v", call.Params)
	}
}

func TestProtocolDialogHandlerPanicDismisses(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	p.OnDialog(func(DialogInfo) DialogDecision { panic("handler boom") })
	conn.emit("Page.javascriptDialogOpening", map[string]interface{}{"type": "alert", "message": "m"})
	call := conn.waitFor(t, "Page.handleJavaScriptDialog", 2*time.Second)
	if call.Params["accept"] != false {
		t.Fatalf("panic 后应按 dismiss 处理：%+v", call.Params)
	}
}

func TestProtocolEventHandlerPanicDoesNotStopDispatch(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	var n int32
	p.On("load", func(core.Event) { panic("subscriber boom") })
	p.On("load", func(core.Event) { atomic.AddInt32(&n, 1) })

	conn.emit("Page.loadEventFired", map[string]interface{}{})
	conn.emit("Page.loadEventFired", map[string]interface{}{})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&n) >= 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("panic 后事件分发应继续，实际只收到 %d 次", atomic.LoadInt32(&n))
}

func TestProtocolEventQueueDropCount(t *testing.T) {
	// 不启动分发循环，队列不会被消费，丢弃计数是确定的。
	eng := newProtoEngine(core.EngineOptions{})
	conn := newProtoConn()
	p := newPage(eng, Target{ID: "drop"}, conn, "", false)
	const total = 1100
	for i := 0; i < total; i++ {
		p.emit(core.Event{Type: "load"})
	}
	if got := p.DroppedEvents(); got != total-1024 {
		t.Fatalf("dropped=%d，期望 %d", got, total-1024)
	}
}

// ---- SPEC-025：导航与等待 ----

func TestProtocolGotoCommitDoesNotPollReadyState(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	if err := p.Goto(context.Background(), "http://example.test/x", core.GotoOptions{WaitUntil: core.WaitUntilCommit}); err != nil {
		t.Fatalf("Goto(commit): %v", err)
	}
	for _, expr := range conn.evalExprs() {
		if expr == "document.readyState" {
			t.Fatal("commit 档不应轮询 document.readyState")
		}
	}
}

func TestProtocolNetworkIdleQuietWindow(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	// 导航一开始就有一个请求，随后完成 → 从完成时刻起算 500ms 静默。
	conn.mu.Lock()
	conn.onCall = func(method string) {
		if method != "Page.navigate" {
			return
		}
		conn.emit("Network.requestWillBeSent", map[string]interface{}{"requestId": "r1"})
		conn.emit("Network.loadingFinished", map[string]interface{}{"requestId": "r1"})
	}
	conn.mu.Unlock()

	start := time.Now()
	err := p.Goto(context.Background(), "http://example.test/idle", core.GotoOptions{
		WaitUntil: core.WaitUntilNetworkIdle,
		Timeout:   3 * time.Second,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("networkidle 应成功：%v", err)
	}
	if elapsed < 450*time.Millisecond {
		t.Fatalf("networkidle 需要 500ms 静默窗口，实际只等了 %s", elapsed)
	}
}

func TestProtocolNetworkIdleTimeoutHint(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.onCall = func(method string) {
		if method == "Page.navigate" {
			// 请求一直不结束：模拟长轮询。
			conn.emit("Network.requestWillBeSent", map[string]interface{}{"requestId": "lp"})
		}
	}
	conn.mu.Unlock()

	err := p.Goto(context.Background(), "http://example.test/longpoll", core.GotoOptions{
		WaitUntil: core.WaitUntilNetworkIdle,
		Timeout:   300 * time.Millisecond,
	})
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("长轮询应超时，实际 %v", err)
	}
	pe, ok := core.AsPwError(err)
	if !ok || !strings.Contains(pe.Hint, "load") {
		t.Fatalf("超时 hint 应建议改用 load：%q", pe.Hint)
	}
}

// ---- SPEC-022/023：超时预算、读操作、错误分类 ----

// 显式 Timeout 是两阶段共享总预算：阶段一用掉一部分后，阶段二只剩剩余时间。
func TestProtocolActionTimeoutIsSharedBudget(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.emptyUntil = time.Now().Add(200 * time.Millisecond)
	conn.matches[0]["blocker"] = "div#overlay"
	conn.mu.Unlock()

	start := time.Now()
	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: 300 * time.Millisecond})
	elapsed := time.Since(start)
	if !core.IsCode(err, core.CodeBlocked) {
		t.Fatalf("应返回最后一次阻断原因 blocked，实际 %v", err)
	}
	if elapsed > 420*time.Millisecond {
		t.Fatalf("Timeout 被当成「每阶段预算」：总耗时 %s（期望 ≤300ms 量级）", elapsed)
	}
}

// 隐藏元素也能读文本/属性，且读操作不触发 scrollIntoView。
func TestProtocolReadsHiddenElementWithoutScroll(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.matches[0]["visible"] = false
	conn.mu.Unlock()

	ctx := context.Background()
	if got, err := p.Locator("#a").Text(ctx); err != nil || got != "文案" {
		t.Fatalf("Text 隐藏元素：got=%q err=%v", got, err)
	}
	if _, _, err := p.Locator("#a").Attribute(ctx, "value"); err != nil {
		t.Fatalf("Attribute 隐藏元素：%v", err)
	}
	for _, expr := range conn.evalExprs() {
		if strings.Contains(expr, "__w7h_sel.scroll") {
			t.Fatalf("读操作不应滚动页面：%s", expr)
		}
	}
	for _, call := range conn.callsBy("Runtime.callFunctionOn") {
		if decl, _ := call.Params["functionDeclaration"].(string); strings.Contains(decl, "scrollElementIntoView") {
			t.Fatalf("读操作不应滚动页面：%s", decl)
		}
	}
}

// 普通 Input 故障不能被伪装成 detached，也不做无意义重试。
func TestProtocolClickPreservesPermanentInputError(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.callErr = map[string]error{"Input.dispatchMouseEvent": errors.New("Input 通道忙")}
	conn.mu.Unlock()

	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "Input 通道忙") {
		t.Fatalf("应保留原始输入错误，实际 %v", err)
	}
	if core.IsCode(err, core.CodeDetached) {
		t.Fatal("普通输入错误不应伪装成 detached")
	}
	if n := len(conn.callsBy("Input.dispatchMouseEvent")); n != 1 {
		t.Fatalf("不应重试，实际调用 %d 次", n)
	}
}

// 连接/页面已关闭映射为 detached，且不重试。
func TestProtocolClickClosedConnectionIsDetached(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.callErr = map[string]error{"Input.dispatchMouseEvent": errors.New("CDP 连接已关闭")}
	conn.mu.Unlock()

	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: time.Second})
	if !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("连接已关闭应报 detached，实际 %v", err)
	}
	if n := len(conn.callsBy("Input.dispatchMouseEvent")); n != 1 {
		t.Fatalf("不应重试，实际调用 %d 次", n)
	}
}

// 收窄后序号越界要立刻 detached，而不是拿零值空等。
func TestProtocolNthOutOfRangeReturnsDetached(t *testing.T) {
	p, _ := newProtoPage(t, core.EngineOptions{})
	start := time.Now()
	err := p.Locator("#a").Nth(5).Click(context.Background(), core.ActionOptions{Timeout: 300 * time.Millisecond})
	if !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("序号越界应报 detached，实际 %v", err)
	}
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		t.Fatalf("越界应立即报错，实际等了 %s", elapsed)
	}
	if n, err := p.Locator("#a").Nth(5).Count(context.Background()); err != nil || n != 0 {
		t.Fatalf("越界 Count=%d err=%v，期望 0/nil", n, err)
	}
}

// SPEC-025：历史导航走 CDP（getNavigationHistory），没有记录时是 navigation 错误而不是 not_visible。
func TestProtocolHistoryUsesCDPNavigation(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	err := p.GoBack(context.Background(), core.GotoOptions{WaitUntil: core.WaitUntilCommit})
	if !core.IsCode(err, core.CodeNavigation) {
		t.Fatalf("没有历史记录应报 navigation 错误，实际 %v", err)
	}
	if len(conn.callsBy("Page.getNavigationHistory")) == 0 {
		t.Fatal("历史导航应调用 Page.getNavigationHistory")
	}
	for _, expr := range conn.evalExprs() {
		if strings.Contains(expr, "history.back") || strings.Contains(expr, "history.forward") {
			t.Fatalf("不应再用页面内 history.back/forward：%s", expr)
		}
	}
}

// SPEC-022：Scroll 作用于元素自身，禁用元素也能滚动，Amount 精确传递。
func TestProtocolScrollUsesElementScroll(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})
	conn.mu.Lock()
	conn.matches[0]["enabled"] = false
	conn.mu.Unlock()

	err := p.Locator("#list").Scroll(context.Background(),
		core.ScrollOptions{Direction: core.ScrollDown, Amount: 120}, core.ActionOptions{})
	if err != nil {
		t.Fatalf("Scroll 禁用元素应成功：%v", err)
	}
	found := false
	for _, call := range conn.callsBy("Runtime.callFunctionOn") {
		decl, _ := call.Params["functionDeclaration"].(string)
		if !strings.Contains(decl, "scrollContainerElement") {
			continue
		}
		found = true
		payload, _ := json.Marshal(call.Params)
		if !strings.Contains(string(payload), `"down"`) || !strings.Contains(string(payload), "120") {
			t.Fatalf("滚动参数未传递：%s", payload)
		}
	}
	if !found {
		t.Fatalf("应通过句柄调用元素滚动而不是 window.scrollBy：%+v", conn.callsBy("Runtime.callFunctionOn"))
	}
}
