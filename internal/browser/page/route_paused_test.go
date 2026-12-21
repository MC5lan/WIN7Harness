package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// ---- 事件载荷与等待助手 ----

func routeEmitPaused(conn *protoConn, id, rawURL, method, resType string) {
	conn.emit("Fetch.requestPaused", map[string]interface{}{
		"requestId": id,
		"request": map[string]interface{}{
			"url":     rawURL,
			"method":  method,
			"headers": map[string]string{},
		},
		"resourceType": resType,
		"frameId":      "F1",
	})
}

func routeEmitPausedResponseStage(conn *protoConn, id, rawURL string) {
	conn.emit("Fetch.requestPaused", map[string]interface{}{
		"requestId": id,
		"request": map[string]interface{}{
			"url":     rawURL,
			"method":  "GET",
			"headers": map[string]string{},
		},
		"resourceType":       "XHR",
		"frameId":            "F1",
		"responseStatusCode": 200,
		"responseHeaders":    []map[string]string{},
	})
}

// routeWaitCall 轮询等待某个 requestId 的指定 CDP 调用。
func routeWaitCall(t *testing.T, conn *protoConn, method, requestID string) protoCall {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, call := range conn.callsBy(method) {
			if call.Params["requestId"] == requestID {
				return call
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("等不到 %s(requestId=%s)", method, requestID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// routeAssertNoCall 断言某个 requestId 从未触发指定 CDP 调用。
func routeAssertNoCall(t *testing.T, conn *protoConn, method, requestID string) {
	t.Helper()
	for _, call := range conn.callsBy(method) {
		if call.Params["requestId"] == requestID {
			t.Fatalf("%s 不应被调用（requestId=%s）：%+v", method, requestID, call.Params)
		}
	}
}

func routeHeaderValue(t *testing.T, call protoCall, name string) string {
	t.Helper()
	// fulfillRequest 的响应头参数名是 responseHeaders；continueRequest 的是 headers。
	var hs []map[string]interface{}
	if v, ok := call.Params["responseHeaders"].([]map[string]interface{}); ok {
		hs = v
	} else if v, ok := call.Params["headers"].([]map[string]interface{}); ok {
		hs = v
	} else {
		t.Fatalf("headers/responseHeaders 参数类型异常：%T / %T", call.Params["responseHeaders"], call.Params["headers"])
	}
	for _, h := range hs {
		if h["name"] == name {
			value, _ := h["value"].(string)
			return value
		}
	}
	return ""
}

// ---- 注册序/首条命中 ----

func TestRoutePausedFirstMatchWins(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	// 宽 block 在前、窄 fulfill 在后：命中 block。
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute #1: %v", err)
	}
	if err := c.AddRoute(ctx, core.RouteRule{
		Pattern: "**/api/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
	}); err != nil {
		t.Fatalf("AddRoute #2: %v", err)
	}
	routeEmitPaused(conn, "r1", "https://t.test/api/mock", "GET", "XHR")
	call := routeWaitCall(t, conn, "Fetch.failRequest", "r1")
	if call.Params["errorReason"] != "BlockedByClient" {
		t.Fatalf("block 应带 errorReason=BlockedByClient：%+v", call.Params)
	}
	routeAssertNoCall(t, conn, "Fetch.fulfillRequest", "r1")

	// 反过来：窄 fulfill 在前：命中 fulfill。
	_, tr2, c2 := routeNewContextForTest(t)
	_, conn2 := routeNewPage(t, c2, tr2)
	if err := c2.AddRoute(ctx, core.RouteRule{
		Pattern: "**/api/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 201, Body: []byte("mocked")},
	}); err != nil {
		t.Fatalf("AddRoute #1: %v", err)
	}
	if err := c2.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute #2: %v", err)
	}
	routeEmitPaused(conn2, "r2", "https://t.test/api/mock", "GET", "XHR")
	fulfill := routeWaitCall(t, conn2, "Fetch.fulfillRequest", "r2")
	if fulfill.Params["responseCode"] != 201 {
		t.Fatalf("fulfillRequest responseCode 异常：%+v", fulfill.Params)
	}
	if fulfill.Params["body"] != base64.StdEncoding.EncodeToString([]byte("mocked")) {
		t.Fatalf("fulfillRequest body 应为 base64：%+v", fulfill.Params["body"])
	}

	// allow 规则与未命中一样空参放行。
	if err := c2.AddRoute(ctx, core.RouteRule{Pattern: "**/pass/**", Action: core.RouteActionAllow}); err != nil {
		t.Fatalf("AddRoute allow: %v", err)
	}
	routeEmitPaused(conn2, "r3", "https://t.test/pass/x", "GET", "XHR")
	pass := routeWaitCall(t, conn2, "Fetch.continueRequest", "r3")
	if len(pass.Params) != 1 {
		t.Fatalf("allow 放行应只带 requestId：%+v", pass.Params)
	}

	// 未命中：空参放行，不挂死。
	routeEmitPaused(conn2, "r4", "https://t.test/static/x.js", "GET", "Script")
	miss := routeWaitCall(t, conn2, "Fetch.continueRequest", "r4")
	if len(miss.Params) != 1 {
		t.Fatalf("未命中放行应只带 requestId：%+v", miss.Params)
	}
}

// ---- Method/ResourceType 过滤（大小写不敏感） ----

func TestRoutePausedMethodResourceTypeFilter(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	rule := core.RouteRule{
		Pattern: "**/api/*", Method: "POST", ResourceType: "XHR", Action: core.RouteActionBlock,
	}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	routeEmitPaused(conn, "g1", "https://t.test/api/x", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.continueRequest", "g1")
	routeEmitPaused(conn, "g2", "https://t.test/api/x", "POST", "Document")
	routeWaitCall(t, conn, "Fetch.continueRequest", "g2")
	// method 大小写不敏感。
	routeEmitPaused(conn, "g3", "https://t.test/api/x", "post", "xhr")
	call := routeWaitCall(t, conn, "Fetch.failRequest", "g3")
	if call.Params["errorReason"] != "BlockedByClient" {
		t.Fatalf("block 参数异常：%+v", call.Params)
	}
}

// ---- fulfill：content-type 三分支推断 + 显式 ContentType + 自定义头 ----

func TestRoutePausedFulfillContentTypeInference(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	rules := []core.RouteRule{
		{Pattern: "**/json", Action: core.RouteActionFulfill,
			Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte(`{"a":1}`)}},
		{Pattern: "**/text", Action: core.RouteActionFulfill,
			Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("hello 世界")}},
		{Pattern: "**/bin", Action: core.RouteActionFulfill,
			Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte{0x00, 0xff, 0xfe}}},
		{Pattern: "**/ct", Action: core.RouteActionFulfill,
			Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("<x/>"), ContentType: "application/xml",
				Headers: []core.HARNameValue{{Name: "X-Custom", Value: "v1"}}}},
	}
	for _, rule := range rules {
		if err := c.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute %s: %v", rule.Pattern, err)
		}
	}
	for _, tc := range []struct {
		id, path, contentType string
	}{
		{"j1", "/json", "application/json"},
		{"t1", "/text", "text/plain; charset=utf-8"},
		{"b1", "/bin", "application/octet-stream"},
		{"c1", "/ct", "application/xml"},
	} {
		routeEmitPaused(conn, tc.id, "https://t.test"+tc.path, "GET", "XHR")
		call := routeWaitCall(t, conn, "Fetch.fulfillRequest", tc.id)
		if got := routeHeaderValue(t, call, "Content-Type"); got != tc.contentType {
			t.Fatalf("%s 推断 Content-Type=%q，期望 %q", tc.id, got, tc.contentType)
		}
	}
	custom := routeWaitCall(t, conn, "Fetch.fulfillRequest", "c1")
	if got := routeHeaderValue(t, custom, "X-Custom"); got != "v1" {
		t.Fatalf("自定义响应头丢失：%+v", custom.Params)
	}
}

// ---- fulfill Delay 生效 ----

func TestRoutePausedFulfillDelayTakesEffect(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	rule := core.RouteRule{
		Pattern: "**/slow", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok"), Delay: 250 * time.Millisecond},
	}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	start := time.Now()
	routeEmitPaused(conn, "d1", "https://t.test/slow", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.fulfillRequest", "d1")
	if elapsed := time.Since(start); elapsed < 180*time.Millisecond {
		t.Fatalf("Delay 250ms 未生效，实际 %s 后 fulfill", elapsed)
	}
}

// ---- continue+Rewrite：改写字段传参、缺省字段不出现 ----

func TestRoutePausedContinueRewriteParams(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	full := core.RouteRule{
		Pattern: "**/old/**", Action: core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{
			URL: "https://new.test/api", Method: "PUT",
			Headers: []core.HARNameValue{{Name: "X-Test", Value: "1"}}, PostData: "a=1",
		},
	}
	partial := core.RouteRule{
		Pattern: "**/partial/*", Action: core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{URL: "/p"},
	}
	for _, rule := range []core.RouteRule{full, partial} {
		if err := c.AddRoute(ctx, rule); err != nil {
			t.Fatalf("AddRoute %s: %v", rule.Pattern, err)
		}
	}
	routeEmitPaused(conn, "w1", "https://t.test/old/x", "GET", "XHR")
	w1 := routeWaitCall(t, conn, "Fetch.continueRequest", "w1")
	if w1.Params["url"] != "https://new.test/api" || w1.Params["method"] != "PUT" ||
		w1.Params["postData"] != base64.StdEncoding.EncodeToString([]byte("a=1")) || routeHeaderValue(t, w1, "X-Test") != "1" {
		t.Fatalf("改写参数异常：%+v", w1.Params)
	}
	// 只设置 URL 的改写：相对路径按原请求 URL 解析成绝对 URL，其余字段不出现在参数里。
	routeEmitPaused(conn, "w2", "https://t.test/partial/y", "GET", "XHR")
	w2 := routeWaitCall(t, conn, "Fetch.continueRequest", "w2")
	if w2.Params["url"] != "https://t.test/p" {
		t.Fatalf("部分改写 url 异常：%+v", w2.Params)
	}
	for _, key := range []string{"method", "headers", "postData"} {
		if _, ok := w2.Params[key]; ok {
			t.Fatalf("缺省字段 %q 不应出现在参数里：%+v", key, w2.Params)
		}
	}
}

// ---- Response 阶段事件默认放行；无规则防御性放行 ----

func TestRoutePausedResponseStageAndNoRulesPass(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	routeEmitPausedResponseStage(conn, "s1", "https://t.test/anything")
	pass := routeWaitCall(t, conn, "Fetch.continueRequest", "s1")
	if len(pass.Params) != 1 {
		t.Fatalf("Response 阶段应空参放行：%+v", pass.Params)
	}
	routeAssertNoCall(t, conn, "Fetch.failRequest", "s1")

	// 无规则（注册表为空且消费循环未启动）：防御性放行。
	_, tr2, c2 := routeNewContextForTest(t)
	_, conn2 := routeNewPage(t, c2, tr2)
	routeEmitPaused(conn2, "s2", "https://t.test/none", "GET", "XHR")
	defensive := routeWaitCall(t, conn2, "Fetch.continueRequest", "s2")
	if len(defensive.Params) != 1 {
		t.Fatalf("无规则应防御性放行：%+v", defensive.Params)
	}
}

// ---- 动态只读降级：deny → block，恢复交互不还原，审计只写一次 ----

func TestRoutePausedDynamicReadOnlyDowngrade(t *testing.T) {
	logs := captureLogs(t)
	e, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	fulfillRule := core.RouteRule{
		Pattern: "**/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
	}
	if err := c.AddRoute(ctx, fulfillRule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	// interactive 初始：fulfill 正常。
	routeEmitPaused(conn, "m1", "https://t.test/mock", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.fulfillRequest", "m1")

	// 切只读：降级 block。
	e.SetGuardPolicy(func() (string, bool, []string) { return "readonly", true, nil })
	routeEmitPaused(conn, "m2", "https://t.test/mock", "GET", "XHR")
	blocked := routeWaitCall(t, conn, "Fetch.failRequest", "m2")
	if blocked.Params["errorReason"] != "BlockedByClient" {
		t.Fatalf("只读降级应 failRequest：%+v", blocked.Params)
	}
	routeAssertNoCall(t, conn, "Fetch.fulfillRequest", "m2")
	if !logsContain(logs, "result=downgraded", "pattern=**/mock") {
		t.Fatalf("降级应写一次审计：%v", *logs)
	}

	// 切回 interactive：不自动还原，仍 block，且不重复写审计。
	e.SetGuardPolicy(func() (string, bool, []string) { return "interactive", false, nil })
	routeEmitPaused(conn, "m3", "https://t.test/mock", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.failRequest", "m3")
	routeAssertNoCall(t, conn, "Fetch.fulfillRequest", "m3")
	downgradedLines := 0
	for _, line := range *logs {
		if strings.Contains(line, "result=downgraded") {
			downgradedLines++
		}
	}
	if downgradedLines != 1 {
		t.Fatalf("降级审计应只写一次，实际 %d 次：%v", downgradedLines, *logs)
	}

	// allow 规则不受只读影响。
	e.SetGuardPolicy(func() (string, bool, []string) { return "readonly", true, nil })
	allowRule := core.RouteRule{Pattern: "**/pass/**", Action: core.RouteActionAllow}
	if err := c.AddRoute(ctx, allowRule); err != nil {
		t.Fatalf("只读下 allow 规则应可注册：%v", err)
	}
	routeEmitPaused(conn, "m4", "https://t.test/pass/x", "GET", "XHR")
	pass := routeWaitCall(t, conn, "Fetch.continueRequest", "m4")
	if len(pass.Params) != 1 {
		t.Fatalf("allow 在只读下应正常放行：%+v", pass.Params)
	}
}

// ---- 慢消费：队列满 fail-open，reader 不阻塞 ----

type blockingRouteConn struct {
	*protoConn
	mu      sync.Mutex
	gates   map[string]chan struct{}
	entered map[string]int
}

func (b *blockingRouteConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	b.mu.Lock()
	b.entered[method]++
	gate := b.gates[method]
	b.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return b.protoConn.Call(ctx, method, params, out)
}

func (b *blockingRouteConn) enteredCount(method string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.entered[method]
}

func routeWaitCond(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待超时：%s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRouteQueueBoundedFailOpenDoesNotBlockReader(t *testing.T) {
	oldCap := routeQueueCap
	routeQueueCap = 2
	defer func() { routeQueueCap = oldCap }()

	gate := make(chan struct{})
	conn := &blockingRouteConn{
		protoConn: newProtoConn(),
		gates:     map[string]chan struct{}{"Fetch.fulfillRequest": gate},
		entered:   map[string]int{},
	}
	eng := newProtoEngine(core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	p := newPage(eng, Target{ID: "slow-1", Type: "page", URL: "http://example.test/"}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	c := newContext(eng, core.ContextOptions{}, "")
	p.setOwnerContext(c)
	c.mu.Lock()
	c.pages = append(c.pages, p)
	c.mu.Unlock()

	rule := core.RouteRule{
		Pattern: "**/slow", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
	}
	if err := c.AddRoute(context.Background(), rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	// e1 被消费并卡在 fulfillRequest 上。
	routeEmitPaused(conn.protoConn, "e1", "https://t.test/slow", "GET", "XHR")
	routeWaitCond(t, func() bool { return conn.enteredCount("Fetch.fulfillRequest") >= 1 }, "消费方卡在 fulfillRequest")

	// 队列容量 2：e2/e3 入队，e4/e5 触发逐出最旧 → 同步 fail-open 放行。
	start := time.Now()
	for _, id := range []string{"e2", "e3", "e4", "e5"} {
		routeEmitPaused(conn.protoConn, id, "https://t.test/slow", "GET", "XHR")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("reader 被慢消费者阻塞了 %v", elapsed)
	}
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "e2")
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "e3")
	routeWaitCond(t, func() bool { return c.RouteStats().FailOpened >= 2 }, "fail-open 计数应至少为 2")

	// 释放闸门：e1/e4/e5 正常 fulfill。
	close(gate)
	routeWaitCall(t, conn.protoConn, "Fetch.fulfillRequest", "e1")
	routeWaitCall(t, conn.protoConn, "Fetch.fulfillRequest", "e4")
	routeWaitCall(t, conn.protoConn, "Fetch.fulfillRequest", "e5")
	stats := c.RouteStats()
	if stats.FailOpened < 2 {
		t.Fatalf("FailOpened=%d，期望 >= 2", stats.FailOpened)
	}
}

// ---- ClearRoutes：未决 fulfill 放行、排空退出、可重启 ----

func TestRouteClearDrainsPendingAndRestarts(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	rule := core.RouteRule{
		Pattern: "**/mock", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 200, Body: []byte("ok"), Delay: 400 * time.Millisecond},
	}
	if err := c.AddRoute(ctx, rule); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	// e1 进入延迟等待，e2 留在队列。
	routeEmitPaused(conn, "p1", "https://t.test/mock", "GET", "XHR")
	routeEmitPaused(conn, "p2", "https://t.test/mock", "GET", "XHR")
	time.Sleep(60 * time.Millisecond)

	if err := c.ClearRoutes(ctx); err != nil {
		t.Fatalf("ClearRoutes: %v", err)
	}
	// 未决事件放行而非 fulfill。
	p1 := routeWaitCall(t, conn, "Fetch.continueRequest", "p1")
	if len(p1.Params) != 1 {
		t.Fatalf("未决 e1 应空参放行：%+v", p1.Params)
	}
	routeWaitCall(t, conn, "Fetch.continueRequest", "p2")
	routeAssertNoCall(t, conn, "Fetch.fulfillRequest", "p1")
	routeAssertNoCall(t, conn, "Fetch.fulfillRequest", "p2")
	// 消费循环已退出。
	c.routes.mu.Lock()
	stopped := c.routes.queue == nil && c.routes.stopCh == nil
	c.routes.mu.Unlock()
	if !stopped {
		t.Fatal("ClearRoutes 后消费循环应退出")
	}

	// 重新注册：消费循环重启并正常拦截。
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("重新 AddRoute: %v", err)
	}
	routeEmitPaused(conn, "p3", "https://t.test/api/x", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.failRequest", "p3")
}

// ---- Context.Close：消费循环关停，不留泄漏 ----

func TestRouteCloseStopsConsumer(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	routeNewPage(t, c, tr)

	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	c.routes.mu.Lock()
	done := c.routes.doneCh
	c.routes.mu.Unlock()
	if done == nil {
		t.Fatal("注册规则后消费循环应已启动")
	}
	if err := c.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		select {
		case <-done:
			return // 消费 goroutine 已退出
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Close 后消费 goroutine 未退出")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- guard 与路由的单所有者仲裁（SPEC-052 CI 修复）----

// routeGuardConn 模拟真实 sessionConn 的完整 guard 链（cdp.installFetchGuard 语义）：
// 事件多播（Page 与 guard 各自的 OnEvent 处理器都收到）、requestPaused 自动放行、
// 并实现 RouteClaimSetter 供路由管线声明接管。
type routeGuardConn struct {
	*protoConn
	mu       sync.Mutex
	handlers []func(string, json.RawMessage)
	claim    func() bool
	claims   int
}

func (c *routeGuardConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.handlers = append(c.handlers, fn)
	c.mu.Unlock()
}

func (c *routeGuardConn) emitToAll(method string, payload interface{}) {
	c.mu.Lock()
	handlers := append([]func(string, json.RawMessage){}, c.handlers...)
	c.mu.Unlock()
	b, _ := json.Marshal(payload)
	for _, fn := range handlers {
		fn(method, json.RawMessage(b))
	}
}

func (c *routeGuardConn) currentClaim() bool {
	c.mu.Lock()
	fn := c.claim
	c.mu.Unlock()
	return fn != nil && fn()
}

func (c *routeGuardConn) SetRouteClaim(claim func() bool) {
	c.mu.Lock()
	c.claim = claim
	c.claims++
	c.mu.Unlock()
}

func (c *routeGuardConn) claimCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims
}

// InstallGuard 仿 cdp.installFetchGuard（cdp.go）：注册 requestPaused 自动放行处理器，
// 路由管线声明接管时让位（deferToRoutes 语义）。
func (c *routeGuardConn) InstallGuard(policy func() (string, bool, []string), _ func(string)) error {
	_ = policy
	c.OnEvent(func(method string, raw json.RawMessage) {
		if method != "Fetch.requestPaused" {
			return
		}
		if c.currentClaim() {
			return // 路由管线活跃：guard 让位，事件由路由消费侧处置
		}
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = c.Call(ctx, "Fetch.continueRequest", map[string]interface{}{"requestId": ev.RequestID}, nil)
	})
	return nil
}

func TestRouteGuardDefersToRoutesAndRestores(t *testing.T) {
	conn := &routeGuardConn{protoConn: newProtoConn()}
	eng := newProtoEngine(core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	p := newPage(eng, Target{ID: "guard-route", Type: "page", URL: "http://example.test/"}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	c := newContext(eng, core.ContextOptions{}, "")
	p.setOwnerContext(c)
	c.mu.Lock()
	c.pages = append(c.pages, p)
	c.mu.Unlock()
	ctx := context.Background()
	emit := func(id, rawURL, method, resType string) {
		conn.emitToAll("Fetch.requestPaused", map[string]interface{}{
			"requestId": id,
			"request": map[string]interface{}{
				"url":     rawURL,
				"method":  method,
				"headers": map[string]string{},
			},
			"resourceType": resType,
			"frameId":      "F1",
		})
	}

	// 无规则：guard 自动放行（旧行为保留，无保护空窗）。
	emit("g0", "https://t.test/x", "GET", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "g0")
	routeAssertNoCall(t, conn.protoConn, "Fetch.failRequest", "g0")

	// AddRoute：guard 让位，路由 action 胜出（不再被抢先 continueRequest）。
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	if got := conn.claimCount(); got == 0 {
		t.Fatal("fetchEnableConns 应通过 SetRouteClaim 安装路由接管声明")
	}
	emit("g1", "https://t.test/api/x", "GET", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.failRequest", "g1")
	routeAssertNoCall(t, conn.protoConn, "Fetch.continueRequest", "g1")

	// ClearRoutes：不发 Fetch.disable，改发 guard 的原始全量 enable("*)；
	// claim 闭包已回 false，guard 恢复自动放行。
	if err := c.ClearRoutes(ctx); err != nil {
		t.Fatalf("ClearRoutes: %v", err)
	}
	if got := len(conn.protoConn.callsBy("Fetch.disable")); got != 0 {
		t.Fatalf("ClearRoutes 不应再发 Fetch.disable，实际 %d 次", got)
	}
	enable := conn.protoConn.callsBy("Fetch.enable")
	if len(enable) < 2 {
		t.Fatalf("ClearRoutes 应重发 guard 全量 Fetch.enable，实际 enable 共 %d 次", len(enable))
	}
	last := enable[len(enable)-1]
	raw, _ := json.Marshal(last.Params["patterns"])
	if !strings.Contains(string(raw), `"urlPattern":"*"`) {
		t.Fatalf("恢复形态应为 guard 原始全量 patterns:{urlPattern:*}，实际 %s", raw)
	}
	emit("g2", "https://t.test/y", "GET", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "g2")
	routeAssertNoCall(t, conn.protoConn, "Fetch.failRequest", "g2")

	// 只读 + allow 规则：未命中与 allow 命中的写请求由路由管线按 guard 语义接管拦截。
	eng.SetGuardPolicy(func() (string, bool, []string) { return "readonly", true, nil })
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/pass/**", Action: core.RouteActionAllow}); err != nil {
		t.Fatalf("只读下 allow 规则应可注册: %v", err)
	}
	emit("g3", "https://t.test/other", "PUT", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.failRequest", "g3")
	routeAssertNoCall(t, conn.protoConn, "Fetch.continueRequest", "g3")
	emit("g4", "https://t.test/pass/x", "PUT", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.failRequest", "g4")
	routeAssertNoCall(t, conn.protoConn, "Fetch.continueRequest", "g4")
	emit("g5", "https://t.test/pass/x", "GET", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "g5")
	routeAssertNoCall(t, conn.protoConn, "Fetch.failRequest", "g5")

	// 只读 + 纯放行 continue 规则：与 allow 同口径过 guard，写请求仍被拦截。
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/soft/**", Action: core.RouteActionContinue}); err != nil {
		t.Fatalf("只读下纯放行 continue 规则应可注册: %v", err)
	}
	emit("g6", "https://t.test/soft/x", "PUT", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.failRequest", "g6")
	routeAssertNoCall(t, conn.protoConn, "Fetch.continueRequest", "g6")
	emit("g7", "https://t.test/soft/x", "GET", "XHR")
	routeWaitCall(t, conn.protoConn, "Fetch.continueRequest", "g7")
	routeAssertNoCall(t, conn.protoConn, "Fetch.failRequest", "g7")
}

// routeGuardAllows 表驱动：镜像 cdp.DecideFetchAction 的三个维度
// （Document 白名单、只读方法拦截、blockPost）。
func TestRouteGuardAllows(t *testing.T) {
	allowURL := func(string) error { return nil }
	denyURL := func(rawURL string) error { return errors.New("地址不在白名单: " + rawURL) }
	cases := []struct {
		name      string
		mode      string
		blockPost bool
		check     func(string) error
		method    string
		reqURL    string
		resType   string
		allow     bool
	}{
		{"interactive GET 放行", "interactive", false, allowURL, "GET", "http://a.test/x", "XHR", true},
		{"Document 白名单命中", "interactive", false, allowURL, "GET", "http://a.test/x", "Document", true},
		{"Document 白名单拒绝", "interactive", false, denyURL, "GET", "http://b.test/x", "Document", false},
		{"about:blank 豁免白名单", "interactive", false, denyURL, "GET", "about:blank", "Document", true},
		{"data: 豁免白名单", "interactive", false, denyURL, "GET", "data:text/plain,x", "Document", true},
		{"非 Document 不查白名单", "interactive", false, denyURL, "GET", "http://b.test/x", "XHR", true},
		{"readonly 拦 PUT", "readonly", false, allowURL, "PUT", "http://a.test/x", "XHR", false},
		{"readonly 拦 DELETE（大小写不敏感）", "readonly", false, allowURL, "delete", "http://a.test/x", "XHR", false},
		{"readonly 拦 PATCH", "readonly", false, allowURL, "PATCH", "http://a.test/x", "XHR", false},
		{"readonly blockPost 拦 POST", "readonly", true, allowURL, "POST", "http://a.test/x", "XHR", false},
		{"readonly 默认放行 POST", "readonly", false, allowURL, "POST", "http://a.test/x", "XHR", true},
		{"readonly 放行 GET", "readonly", false, allowURL, "GET", "http://a.test/x", "XHR", true},
		{"interactive 放行 POST", "interactive", true, allowURL, "POST", "http://a.test/x", "XHR", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routeGuardAllows(tc.mode, tc.blockPost, tc.check, tc.method, tc.reqURL, tc.resType); got != tc.allow {
				t.Fatalf("routeGuardAllows 期望 %v，实际 %v", tc.allow, got)
			}
		})
	}
}
