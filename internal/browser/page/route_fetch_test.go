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
)

// ---- 测试传输与连接 ----

// routeTransport 在 ctxTransport 基础上记录每次 Dial 的 protoConn，
// 供 Fetch.enable/disable 的调用序列与参数断言。
type routeTransport struct {
	ctxTransport
	mu    sync.Mutex
	conns []*protoConn
}

func (t *routeTransport) Dial(_ context.Context, ws string) (Conn, error) {
	conn := newProtoConn()
	t.mu.Lock()
	t.conns = append(t.conns, conn)
	t.mu.Unlock()
	return conn, nil
}

func (t *routeTransport) connCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.conns)
}

func (t *routeTransport) connAt(i int) *protoConn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conns[i]
}

func newRouteTestEngine(t *testing.T) (*Engine, *routeTransport) {
	t.Helper()
	tr := &routeTransport{ctxTransport: *newCtxTransport()}
	// 路由属 M4 能力：测试引擎声明全部已实现能力位，能力门禁由
	// TestRouteCapabilityFailClosed 单独用零能力引擎覆盖。
	e := newCtxEngine(core.EngineOptions{}, tr,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e, tr
}

// routeNewPage 在 Context 中新建页面并返回其底层连接（按 Dial 顺序定位）。
func routeNewPage(t *testing.T, c *Context, tr *routeTransport) (*Page, *protoConn) {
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

// routeOOPIFConn 是记录调用参数的 FrameSessionConn（参考 harOOPIFConn）。
type routeOOPIFConn struct {
	mu      sync.Mutex
	calls   []protoCall
	events  []func(string, json.RawMessage)
	child   Conn
	frameID string
}

func (c *routeOOPIFConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	c.mu.Lock()
	call := protoCall{Method: method}
	switch v := params.(type) {
	case map[string]interface{}:
		call.Params = v
	case nil:
	default:
		if b, err := json.Marshal(v); err == nil {
			var m map[string]interface{}
			if json.Unmarshal(b, &m) == nil {
				call.Params = m
			}
		}
	}
	c.calls = append(c.calls, call)
	frameID := c.frameID
	c.mu.Unlock()
	if method == "Page.getFrameTree" && out != nil {
		if frameID == "" {
			frameID = "rootframe"
		}
		raw := `{"frameTree":{"frame":{"id":"` + frameID + `","loaderId":"L1","url":"http://example.test/"}}}`
		return json.Unmarshal([]byte(raw), out)
	}
	return nil
}

func (c *routeOOPIFConn) Eval(ctx context.Context, expr string, out interface{}) error { return nil }

func (c *routeOOPIFConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.events = append(c.events, fn)
	c.mu.Unlock()
}

func (c *routeOOPIFConn) Close() error { return nil }
func (c *routeOOPIFConn) Alive() bool  { return true }

func (c *routeOOPIFConn) ChildSession(id string) Conn { return c.child }

func (c *routeOOPIFConn) callsOf(method string) []protoCall {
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

// routePattern 断言一次 Fetch.enable 调用的 patterns 与 handleAuthRequests。
func routeAssertEnable(t *testing.T, call protoCall, wantPatterns ...string) {
	t.Helper()
	if got, ok := call.Params["handleAuthRequests"]; !ok || got != false {
		t.Fatalf("Fetch.enable 的 handleAuthRequests 应为 false，实际 %v", got)
	}
	raw, err := json.Marshal(call.Params["patterns"])
	if err != nil {
		t.Fatalf("patterns 序列化失败：%v", err)
	}
	var decoded []struct {
		URLPattern string `json:"urlPattern"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("patterns 解码失败：%v（%s）", err, raw)
	}
	if len(decoded) != len(wantPatterns) {
		t.Fatalf("patterns 数=%d，期望 %d（%s）", len(decoded), len(wantPatterns), raw)
	}
	for i, want := range wantPatterns {
		if decoded[i].URLPattern != want {
			t.Fatalf("patterns[%d]=%q，期望 %q", i, decoded[i].URLPattern, want)
		}
	}
}

// ---- enable/disable 恰在 0↔1 切换时发出；参数正确；多 page 扇出 ----

func TestRouteFetchEnableDisableLifecycle(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn1 := routeNewPage(t, c, tr)
	_, conn2 := routeNewPage(t, c, tr)

	// 无规则：行为与 M3 完全一致，不调用 Fetch.enable/disable（AC-2）。
	for _, conn := range []*protoConn{conn1, conn2} {
		if got := len(conn.callsBy("Fetch.enable")); got != 0 {
			t.Fatalf("无规则时不应调用 Fetch.enable，实际 %d 次", got)
		}
		if got := len(conn.callsBy("Fetch.disable")); got != 0 {
			t.Fatalf("无规则时不应调用 Fetch.disable，实际 %d 次", got)
		}
	}

	rule := core.RouteRule{Pattern: "/api/**", Action: core.RouteActionBlock}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	// 多 page：同一 context 的两个 page root session 都收到 enable。
	for _, conn := range []*protoConn{conn1, conn2} {
		enable := conn.callsBy("Fetch.enable")
		if len(enable) != 1 {
			t.Fatalf("AddRoute 应恰好触发 1 次 Fetch.enable，实际 %d 次", len(enable))
		}
		routeAssertEnable(t, enable[0], "/api/**")
		if got := len(conn.callsBy("Fetch.disable")); got != 0 {
			t.Fatalf("规则非空时不应调用 Fetch.disable，实际 %d 次", got)
		}
	}

	// 清空：两个 page 都收到 guard 恢复全量 enable（不发 Fetch.disable——
	// disable 会让 guard 的只读保护静默消失），且规则 enable 不再增加。
	if err := c.ClearRoutes(ctx); err != nil {
		t.Fatalf("ClearRoutes: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		if got := len(conn.callsBy("Fetch.enable")); got != 2 {
			t.Fatalf("ClearRoutes 应重发 1 次 guard 全量 Fetch.enable，实际共 %d 次", got)
		}
		restore := conn.callsBy("Fetch.enable")[1]
		raw, _ := json.Marshal(restore.Params["patterns"])
		if !strings.Contains(string(raw), `"urlPattern":"*"`) {
			t.Fatalf("恢复形态应为 guard 全量 patterns，实际 %s", raw)
		}
		if got := len(conn.callsBy("Fetch.disable")); got != 0 {
			t.Fatalf("ClearRoutes 不应再发 Fetch.disable，实际 %d 次", got)
		}
	}

	// 空注册表重复 Clear 幂等：无新调用。
	if err := c.ClearRoutes(ctx); err != nil {
		t.Fatalf("重复 ClearRoutes: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		if got := len(conn.callsBy("Fetch.enable")); got != 2 {
			t.Fatalf("空注册表 Clear 不应重复 enable，实际 %d 次", got)
		}
	}

	// 清空后再注册（0→1）：重新启用（规则 patterns 覆盖 guard 全量）。
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("重新 AddRoute: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		if got := len(conn.callsBy("Fetch.enable")); got != 3 {
			t.Fatalf("清空后再注册应重新 Fetch.enable，实际 %d 次", got)
		}
	}
}

func routeNewContextForTest(t *testing.T) (*Engine, *routeTransport, *Context) {
	t.Helper()
	e, tr := newRouteTestEngine(t)
	c, err := e.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	return e, tr, c.(*Context)
}

// ---- 注册规则后 NewPage：新页面 root session 自动对齐 ----

func TestRouteFetchNewPageAutoAligns(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn1 := routeNewPage(t, c, tr)

	rule := core.RouteRule{Pattern: "/cdn/*.js", Action: core.RouteActionBlock}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	_, conn2 := routeNewPage(t, c, tr)
	enable := conn2.callsBy("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("注册规则后新建页面应自动收到 1 次 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[0], "/cdn/*.js")
	if got := len(conn2.callsBy("Fetch.disable")); got != 0 {
		t.Fatalf("新页面不应收到 Fetch.disable，实际 %d 次", got)
	}
	if got := len(conn1.callsBy("Fetch.enable")); got != 1 {
		t.Fatalf("既有页面 enable 数不应变化，实际 %d 次", got)
	}
}

// ---- 第二条规则：重发 Fetch.enable 刷新服务端 patterns ----

func TestRouteFetchSecondRuleRefreshesPatterns(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "/a/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute #1: %v", err)
	}
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "/b/*", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute #2: %v", err)
	}
	enable := conn.callsBy("Fetch.enable")
	if len(enable) != 2 {
		t.Fatalf("两条规则应各刷新一次 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[0], "/a/**")
	routeAssertEnable(t, enable[1], "/a/**", "/b/*")
}

// ---- OOPIF：Target.attachedToTarget 新 session 自动补发 Fetch.enable ----

func TestRouteFetchOOPIFSessionEnable(t *testing.T) {
	childConn := &routeOOPIFConn{frameID: "childframe"}
	rootConn := &routeOOPIFConn{child: childConn}
	eng := newProtoEngine(core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	p := newPage(eng, Target{ID: "rootframe", Type: "page", URL: "http://example.test/"}, rootConn, "", false)
	rootConn.OnEvent(p.handleEvent)
	ctx := context.Background()

	c := newContext(eng, core.ContextOptions{}, "")
	p.setOwnerContext(c)
	c.mu.Lock()
	c.pages = append(c.pages, p)
	c.mu.Unlock()

	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	if got := len(rootConn.callsOf("Fetch.enable")); got != 1 {
		t.Fatalf("root session 应收到 1 次 Fetch.enable，实际 %d 次", got)
	}

	// 模拟 Target.attachedToTarget 事件触发 OOPIF session 建立与初始化。
	p.attachFrameSession(p.frames.root, "childframe", "session-child-1")
	harWaitFor(t, func() bool { return len(childConn.callsOf("Fetch.enable")) >= 1 }, "OOPIF session 补发 Fetch.enable")
	enable := childConn.callsOf("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("OOPIF session 应恰好补发 1 次 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[0], "/api/**")
}

// ---- 只读：fulfill/改写注册即 deny，且无任何 Fetch 副作用 ----

func TestRouteReadOnlyDenyAndAllowBlockRegister(t *testing.T) {
	logs := captureLogs(t)
	tr := &routeTransport{ctxTransport: *newCtxTransport()}
	e := NewEngineWithGuardPolicy(core.EngineOptions{
		Capabilities: core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4,
	}, tr, func() (string, bool, []string) {
		return "readonly", true, nil
	})
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	raw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := raw.(*Context)
	_, conn := routeNewPage(t, c, tr)

	fulfillRule := core.RouteRule{
		Pattern: "/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
	}
	if err := c.AddRoute(ctx, fulfillRule); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读下 fulfill 规则应返回 read_only，实际 %v", err)
	}
	rewriteRule := core.RouteRule{
		Pattern: "/api/*", Action: core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{URL: "https://new.test/api"},
	}
	if err := c.AddRoute(ctx, rewriteRule); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读下改写规则应返回 read_only，实际 %v", err)
	}
	// deny 不产生浏览器副作用，也不写注册表。
	if got := len(conn.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("只读 deny 不应调用 Fetch.enable，实际 %d 次", got)
	}
	if got := len(conn.callsBy("Fetch.disable")); got != 0 {
		t.Fatalf("只读 deny 不应调用 Fetch.disable，实际 %d 次", got)
	}
	if rules := c.Routes(); len(rules) != 0 {
		t.Fatalf("deny 的规则不应进入注册表：%+v", rules)
	}
	if !logsContain(logs, "add_route", "read_only") {
		t.Fatalf("只读 deny 应写审计日志：%v", *logs)
	}

	// allow/block 可注册；纯放行 continue 也可注册。
	allowRule := core.RouteRule{Pattern: "/a/**", Action: core.RouteActionAllow}
	blockRule := core.RouteRule{Pattern: "/b/**", Action: core.RouteActionBlock}
	passRule := core.RouteRule{Pattern: "/c/*", Action: core.RouteActionContinue}
	for _, rule := range []core.RouteRule{allowRule, blockRule, passRule} {
		if err := c.AddRoute(ctx, rule); err != nil {
			t.Fatalf("只读下 %s 规则应可注册：%v", rule.Action, err)
		}
	}
	enable := conn.callsBy("Fetch.enable")
	if len(enable) != 3 {
		t.Fatalf("三条可注册规则应各刷新一次 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[2], "/a/**", "/b/**", "/c/*")
	rules := c.Routes()
	if len(rules) != 3 || rules[0].Action != core.RouteActionAllow ||
		rules[1].Action != core.RouteActionBlock || rules[2].Action != core.RouteActionContinue {
		t.Fatalf("注册序不符：%+v", rules)
	}
}

// ---- interactive 引擎注册 fulfill 正常 ----

func TestRouteInteractiveFulfillRegisters(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	fulfillRule := core.RouteRule{
		Pattern: "/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 201, Body: []byte("ok"), ContentType: "text/plain"},
	}
	if err := c.AddRoute(ctx, fulfillRule); err != nil {
		t.Fatalf("interactive 引擎注册 fulfill 应成功：%v", err)
	}
	enable := conn.callsBy("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("fulfill 注册应触发 1 次 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[0], "/mock")
	if rules := c.Routes(); len(rules) != 1 || rules[0].Action != core.RouteActionFulfill {
		t.Fatalf("注册表内容不符：%+v", rules)
	}
}

// ---- 超限：64 条之后第 65 条返回 route_failed ----

func TestRouteLimitExceededReturnsRouteFailed(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	for i := 0; i < core.DefaultMaxRoutes; i++ {
		rule := core.RouteRule{Pattern: fmt.Sprintf("/p%d/*", i), Action: core.RouteActionBlock}
		if err := c.AddRoute(ctx, rule); err != nil {
			t.Fatalf("第 %d 条规则应可注册：%v", i+1, err)
		}
	}
	if got := len(c.Routes()); got != core.DefaultMaxRoutes {
		t.Fatalf("注册数=%d，期望 %d", got, core.DefaultMaxRoutes)
	}
	over := core.RouteRule{Pattern: "/overflow/*", Action: core.RouteActionBlock}
	err := c.AddRoute(ctx, over)
	if !core.IsCode(err, core.CodeRouteFailed) {
		t.Fatalf("超限应返回 route_failed，实际 %v", err)
	}
	if pe, ok := core.AsPwError(err); !ok || !strings.Contains(pe.Error(), "上限") {
		t.Fatalf("超限错误应说明上限：%v", err)
	}
	if got := len(c.Routes()); got != core.DefaultMaxRoutes {
		t.Fatalf("超限规则不应入表：%d", got)
	}
	// 超限前规则已生效；超限这次不额外扇出。
	if got := len(conn.callsBy("Fetch.enable")); got != core.DefaultMaxRoutes {
		t.Fatalf("enable 调用数=%d，期望 %d", got, core.DefaultMaxRoutes)
	}
}

// ---- 非法 pattern/action：route_pattern_invalid 且不扇出 ----

func TestRouteInvalidRuleNoFanout(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	for _, rule := range []core.RouteRule{
		{Action: core.RouteActionBlock},
		{Pattern: "   ", Action: core.RouteActionBlock},
		{Pattern: "/x", Action: core.RouteAction("abort")},
		{Pattern: "/y", Action: core.RouteActionFulfill},
	} {
		if err := c.AddRoute(ctx, rule); !core.IsCode(err, core.CodeRoutePatternInvalid) {
			t.Fatalf("非法规则 %+v 应返回 route_pattern_invalid，实际 %v", rule, err)
		}
	}
	if got := len(conn.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("非法规则不应扇出 Fetch.enable，实际 %d 次", got)
	}
	if rules := c.Routes(); len(rules) != 0 {
		t.Fatalf("非法规则不应进入注册表：%+v", rules)
	}
}

// ---- Routes() 返回注册序副本，外部修改不影响内部 ----

func TestRouteRoutesReturnsOrderedCopy(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	routeNewPage(t, c, tr)

	first := core.RouteRule{Pattern: "/first/**", Action: core.RouteActionBlock}
	second := core.RouteRule{Pattern: "/second/*", Action: core.RouteActionAllow}
	for _, rule := range []core.RouteRule{first, second} {
		if err := c.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute: %v", err)
		}
	}
	rules := c.Routes()
	if len(rules) != 2 || rules[0].Pattern != "/first/**" || rules[1].Pattern != "/second/*" {
		t.Fatalf("注册序不符：%+v", rules)
	}
	rules[0].Pattern = "/hacked"
	rules[1] = core.RouteRule{}
	fresh := c.Routes()
	if len(fresh) != 2 || fresh[0].Pattern != "/first/**" || fresh[1].Pattern != "/second/*" {
		t.Fatalf("外部修改不应影响注册表：%+v", fresh)
	}
}

// ---- 能力位 fail closed：未声明 CapabilityRoute 时注册/清除均拒绝 ----

func TestRouteCapabilityFailClosed(t *testing.T) {
	tr := &routeTransport{ctxTransport: *newCtxTransport()}
	e := newCtxEngine(core.EngineOptions{}, tr, 0)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	raw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := raw.(*Context)
	_, conn := routeNewPage(t, c, tr)

	rule := core.RouteRule{Pattern: "/api/**", Action: core.RouteActionBlock}
	addErr := c.AddRoute(ctx, rule)
	if !core.IsCode(addErr, core.CodeUnsupported) {
		t.Fatalf("未声明能力位时 AddRoute 应返回 unsupported_capability，实际 %v", addErr)
	}
	if !strings.Contains(addErr.Error(), "chromium109") {
		t.Fatalf("错误消息应说明需要 chromium109：%v", addErr)
	}
	clearErr := c.ClearRoutes(ctx)
	if !core.IsCode(clearErr, core.CodeUnsupported) {
		t.Fatalf("未声明能力位时 ClearRoutes 应返回 unsupported_capability，实际 %v", clearErr)
	}
	// 能力门禁必须发生在任何 CDP 副作用之前。
	if got := len(conn.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("能力门禁后不应调用 Fetch.enable，实际 %d 次", got)
	}
	if rules := c.Routes(); len(rules) != 0 {
		t.Fatalf("被拒规则不应入表：%+v", rules)
	}
}

// ---- 单 conn Fetch.enable 失败：不中断其余扇出 ----

func TestRouteFetchEnableFailureDoesNotStopFanout(t *testing.T) {
	logs := captureLogs(t)
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn1 := routeNewPage(t, c, tr)
	_, conn2 := routeNewPage(t, c, tr)
	conn1.mu.Lock()
	conn1.callErr = map[string]error{"Fetch.enable": errors.New("CDP Fetch 通道忙")}
	conn1.mu.Unlock()

	rule := core.RouteRule{Pattern: "/api/**", Action: core.RouteActionBlock}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("单 conn 失败不应让 AddRoute 失败：%v", err)
	}
	// 失败的 conn 记 route_failed 脱敏日志；另一个 conn 正常收到 enable。
	if !logsContain(logs, "route_failed") {
		t.Fatalf("失败应记脱敏 route_failed 日志：%v", *logs)
	}
	enable := conn2.callsBy("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("另一 conn 应正常收到 Fetch.enable，实际 %d 次", len(enable))
	}
	routeAssertEnable(t, enable[0], "/api/**")
	if got := len(c.Routes()); got != 1 {
		t.Fatalf("规则应已入注册表：%d", got)
	}
}

// ---- 非 Context owned 的附加页（Manager.CorePage/AttachPage）归属引擎隐式 Context ----

func TestAttachPageOwnerContextFanout(t *testing.T) {
	e, tr := newRouteTestEngine(t)
	ctx := context.Background()
	tr.mu.Lock()
	targets := []Target{
		{ID: "tab-1", Type: "page", URL: "http://example.test/one", WSUrl: "ws://tab-1"},
		{ID: "tab-2", Type: "page", URL: "http://example.test/two", WSUrl: "ws://tab-2"},
	}
	for _, tg := range targets {
		tr.targets[tg.ID] = tg
	}
	tr.mu.Unlock()

	p1raw, err := e.AttachPage(ctx, "tab-1")
	if err != nil {
		t.Fatalf("AttachPage tab-1: %v", err)
	}
	p1 := p1raw.(*Page)
	oc := p1.OwnerContext()
	if oc == nil {
		t.Fatal("附加页应归属到引擎隐式 Context，不能为 nil")
	}
	if oc.Options().Isolated {
		t.Fatal("附加页隐式 Context 不应是隔离 Context")
	}
	// 同一引擎的第二个附加页共享同一隐式 Context。
	p2raw, err := e.AttachPage(ctx, "tab-2")
	if err != nil {
		t.Fatalf("AttachPage tab-2: %v", err)
	}
	if p2raw.(*Page).OwnerContext() != oc {
		t.Fatal("多个附加页应共享同一隐式 Context")
	}
	conn1, conn2 := tr.connAt(0), tr.connAt(1)

	// 在隐式 Context 上注册规则：两张附加页都应收到 Fetch.enable 扇出。
	if err := oc.AddRoute(ctx, core.RouteRule{Pattern: "/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	for i, conn := range []*protoConn{conn1, conn2} {
		enable := conn.callsBy("Fetch.enable")
		if len(enable) != 1 {
			t.Fatalf("附加页 #%d 应收到 1 次 Fetch.enable，实际 %d", i+1, len(enable))
		}
		routeAssertEnable(t, enable[0], "/api/**")
	}

	// Auth 与网络仿真同样作用于两张附加页。
	if err := oc.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	for i, conn := range []*protoConn{conn1, conn2} {
		enable := conn.callsBy("Fetch.enable")
		routeAssertEnableAuth(t, enable[len(enable)-1], true)
		if got := len(conn.callsBy("Network.emulateNetworkConditions")); got != 0 {
			t.Fatalf("未设置限速不应提前下发仿真：附加页 #%d 调用 %d 次", i+1, got)
		}
	}
	if err := oc.SetNetworkConditions(ctx, core.NetworkConditions{Latency: 250 * time.Millisecond, DownloadThroughput: 64000, UploadThroughput: 32000}); err != nil {
		t.Fatalf("SetNetworkConditions: %v", err)
	}
	for i, conn := range []*protoConn{conn1, conn2} {
		calls := conn.callsBy("Network.emulateNetworkConditions")
		if len(calls) != 1 {
			t.Fatalf("附加页 #%d 应收到 1 次 emulateNetworkConditions，实际 %d", i+1, len(calls))
		}
		if got := calls[0].Params["latency"]; got != float64(250) {
			t.Fatalf("附加页 #%d latency=%v，期望 250", i+1, got)
		}
	}

	// 规则生效后新附加的页面自动对齐 Fetch 与网络状态。
	tr.mu.Lock()
	tr.targets["tab-3"] = Target{ID: "tab-3", Type: "page", URL: "http://example.test/three", WSUrl: "ws://tab-3"}
	tr.mu.Unlock()
	if _, err := e.AttachPage(ctx, "tab-3"); err != nil {
		t.Fatalf("AttachPage tab-3: %v", err)
	}
	conn3 := tr.connAt(2)
	if got := conn3.callsBy("Fetch.enable"); len(got) != 1 {
		t.Fatalf("后附加页应自动收到 Fetch.enable，实际 %d", len(got))
	} else {
		routeAssertEnableAuth(t, got[0], true)
	}
	if got := conn3.callsBy("Network.emulateNetworkConditions"); len(got) != 1 {
		t.Fatalf("后附加页应自动收到网络仿真，实际 %d", len(got))
	}

	// 引擎关闭不得关闭非 owned 的用户标签页（不调用 Target.closeTarget）。
	_ = e.Close(ctx)
	_, _, closed, _, _, _, _ := tr.snapshot()
	if len(closed) != 0 {
		t.Fatalf("关闭引擎不应 Target.closeTarget 附加页，实际 %v", closed)
	}
}
