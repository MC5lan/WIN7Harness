package page

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func routeEmitAuthRequired(conn *protoConn, id, origin, scheme, realm string) {
	conn.emit("Fetch.authRequired", map[string]interface{}{
		"requestId": id,
		"request": map[string]interface{}{
			"url":     origin + "/auth/basic",
			"method":  "GET",
			"headers": map[string]string{},
		},
		"resourceType": "Document",
		"frameId":      "F1",
		"authChallenge": map[string]interface{}{
			"origin": origin,
			"scheme": scheme,
			"realm":  realm,
			"source": "Server",
		},
	})
}

func routeAuthResponse(t *testing.T, call protoCall) (response, user, pass string) {
	t.Helper()
	chal, ok := call.Params["authChallengeResponse"].(map[string]interface{})
	if !ok {
		t.Fatalf("authChallengeResponse 参数缺失或类型异常：%+v", call.Params)
	}
	response, _ = chal["response"].(string)
	user, _ = chal["username"].(string)
	pass, _ = chal["password"].(string)
	return
}

func routeAssertEnableAuth(t *testing.T, call protoCall, wantAuth bool) {
	t.Helper()
	got, ok := call.Params["handleAuthRequests"].(bool)
	if !ok || got != wantAuth {
		t.Fatalf("Fetch.enable 的 handleAuthRequests=%v（存在=%v），期望 %v；params=%+v", got, ok, wantAuth, call.Params)
	}
}

// ---- 注册 → 自动应答 → 清理恢复 ----

func TestAuthSetAutoRespondAndClear(t *testing.T) {
	logs := captureLogs(t)
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)

	// 未绑定凭据时收到 authRequired：默认空应答 Default。
	routeEmitAuthRequired(conn, "noa1", "http://a.test", "basic", "realm-a")
	call := routeWaitCall(t, conn, "Fetch.continueWithAuth", "noa1")
	if resp, _, _ := routeAuthResponse(t, call); resp != "Default" {
		t.Fatalf("未绑定凭据应 Default，实际 %q", resp)
	}

	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "alice", Password: "s3cr3t-pass-xyz"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	enable := conn.callsBy("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("SetHTTPAuth 应触发 1 次 Fetch.enable，实际 %d", len(enable))
	}
	routeAssertEnableAuth(t, enable[0], true)

	routeEmitAuthRequired(conn, "a1", "http://a.test", "basic", "realm-a")
	call = routeWaitCall(t, conn, "Fetch.continueWithAuth", "a1")
	resp, user, pass := routeAuthResponse(t, call)
	if resp != "ProvideCredentials" || user != "alice" || pass != "s3cr3t-pass-xyz" {
		t.Fatalf("认证应答异常：response=%q user=%q pass=%q", resp, user, pass)
	}

	// 认证接管期间无路由规则：requestPaused 仍由同一管线按 guard 语义放行。
	routeEmitPaused(conn, "p1", "http://a.test/x", "GET", "XHR")
	routeWaitCall(t, conn, "Fetch.continueRequest", "p1")

	// 凭据不得出现在日志/审计中。
	for _, line := range *logs {
		for _, secret := range []string{"s3cr3t-pass-xyz", "alice"} {
			if strings.Contains(line, secret) {
				t.Fatalf("日志泄漏凭据 %q：%s", secret, line)
			}
		}
	}
	if !logsContain(logs, "set_http_auth") {
		t.Fatalf("缺少 set_http_auth 审计日志：%v", *logs)
	}

	// 注销凭据：恢复 guard 全量 enable（handleAuthRequests=false），后续挑战回 Default。
	if err := c.ClearHTTPAuth(ctx); err != nil {
		t.Fatalf("ClearHTTPAuth: %v", err)
	}
	enable = conn.callsBy("Fetch.enable")
	if len(enable) != 2 {
		t.Fatalf("ClearHTTPAuth 应再发 1 次 Fetch.enable，实际共 %d", len(enable))
	}
	routeAssertEnableAuth(t, enable[1], false)
	if !logsContain(logs, "clear_http_auth") {
		t.Fatalf("缺少 clear_http_auth 审计日志：%v", *logs)
	}
	routeEmitAuthRequired(conn, "a2", "http://a.test", "basic", "realm-a")
	call = routeWaitCall(t, conn, "Fetch.continueWithAuth", "a2")
	if resp, user, pass := routeAuthResponse(t, call); resp != "Default" || user != "" || pass != "" {
		t.Fatalf("注销后应 Default，实际 %q/%q/%q", resp, user, pass)
	}
	// 重复 Clear 幂等。
	if err := c.ClearHTTPAuth(ctx); err != nil {
		t.Fatalf("重复 ClearHTTPAuth: %v", err)
	}
	if got := len(conn.callsBy("Fetch.enable")); got != 2 {
		t.Fatalf("重复 Clear 不应再发 Fetch.enable，实际 %d", got)
	}
}

// ---- 同一 realm 重试上限 3 次，超限 Default 放行 401；不同 realm 独立预算 ----

func TestAuthRetryLimitPerRealm(t *testing.T) {
	logs := captureLogs(t)
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "wrong-pass-999"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	for i := 1; i <= core.AuthMaxAttempts; i++ {
		id := "r" + string(rune('0'+i))
		routeEmitAuthRequired(conn, id, "http://a.test", "basic", "realm-a")
		call := routeWaitCall(t, conn, "Fetch.continueWithAuth", id)
		if resp, _, _ := routeAuthResponse(t, call); resp != "ProvideCredentials" {
			t.Fatalf("第 %d 次挑战应 ProvideCredentials，实际 %q", i, resp)
		}
	}
	// 第 4/5 次：超限 → Default 放行 401，不再带凭据。
	for i := 4; i <= 5; i++ {
		id := "r" + string(rune('0'+i))
		routeEmitAuthRequired(conn, id, "http://a.test", "basic", "realm-a")
		call := routeWaitCall(t, conn, "Fetch.continueWithAuth", id)
		if resp, user, pass := routeAuthResponse(t, call); resp != "Default" || user != "" || pass != "" {
			t.Fatalf("超限后应 Default 空应答，实际 %q/%q/%q", resp, user, pass)
		}
	}
	if !logsContain(logs, "retry_limit") {
		t.Fatalf("超限应写审计日志：%v", *logs)
	}
	for _, line := range *logs {
		if strings.Contains(line, "wrong-pass-999") {
			t.Fatalf("日志泄漏密码：%s", line)
		}
	}
	// 不同 realm 独立预算。
	routeEmitAuthRequired(conn, "b1", "http://a.test", "basic", "realm-b")
	call := routeWaitCall(t, conn, "Fetch.continueWithAuth", "b1")
	if resp, _, _ := routeAuthResponse(t, call); resp != "ProvideCredentials" {
		t.Fatalf("不同 realm 应重新 ProvideCredentials，实际 %q", resp)
	}
	// 重新绑定凭据重置预算。
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u2", Password: "p2"}); err != nil {
		t.Fatalf("重绑 SetHTTPAuth: %v", err)
	}
	routeEmitAuthRequired(conn, "r9", "http://a.test", "basic", "realm-a")
	call = routeWaitCall(t, conn, "Fetch.continueWithAuth", "r9")
	if resp, user, _ := routeAuthResponse(t, call); resp != "ProvideCredentials" || user != "u2" {
		t.Fatalf("重绑后应重置尝试计数，实际 %q/%q", resp, user)
	}
}

// ---- 只读拒绝 / 能力门禁 / 新页自动对齐 ----

func TestAuthReadOnlyAndCapabilityFailClosed(t *testing.T) {
	logs := captureLogs(t)
	rt := &routeTransport{ctxTransport: *newCtxTransport()}
	eng := newCtxEngine(core.EngineOptions{ReadOnly: true}, rt,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	ctx := context.Background()
	c0, err := eng.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := c0.(*Context)
	_, conn := routeNewPage(t, c, rt)
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读模式应返回 read_only，实际 %v", err)
	}
	if got := len(conn.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("只读拒绝不应有 Fetch.enable 副作用，实际 %d 次", got)
	}
	if !logsContain(logs, "set_http_auth") || !logsContain(logs, "read_only") {
		t.Fatalf("只读拒绝应写审计日志：%v", *logs)
	}
	// 只读下 ClearHTTPAuth（恢复默认）允许且幂等。
	if err := c.ClearHTTPAuth(ctx); err != nil {
		t.Fatalf("只读下 ClearHTTPAuth 应允许：%v", err)
	}

	// 未声明 CapabilityAuth 的引擎 fail closed。
	rt2 := &routeTransport{ctxTransport: *newCtxTransport()}
	eng2 := newCtxEngine(core.EngineOptions{}, rt2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilityHAR|core.CapabilityRoute)
	t.Cleanup(func() { _ = eng2.Close(context.Background()) })
	c2raw, err := eng2.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext2: %v", err)
	}
	c2 := c2raw.(*Context)
	_, conn2 := routeNewPage(t, c2, rt2)
	if err := c2.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明 CapabilityAuth 应返回 unsupported_capability，实际 %v", err)
	}
	if got := len(conn2.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("能力门禁拒绝不应有副作用，实际 %d 次", got)
	}
	// 空用户名参数校验（交互引擎上返回 auth_failed）。
	_, tr3, c3 := routeNewContextForTest(t)
	_, conn3 := routeNewPage(t, c3, tr3)
	if err := c3.SetHTTPAuth(ctx, core.AuthCredential{Username: " ", Password: "p"}); !core.IsCode(err, core.CodeAuthFailed) {
		t.Fatalf("空用户名应返回 auth_failed，实际 %v", err)
	}
	if got := len(conn3.callsBy("Fetch.enable")); got != 0 {
		t.Fatalf("参数非法不应有 Fetch.enable 副作用，实际 %d 次", got)
	}
}

func TestAuthNewPageAutoAlignedAndClearedOnClose(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	_, conn := routeNewPage(t, c, tr)
	enable := conn.callsBy("Fetch.enable")
	if len(enable) != 1 {
		t.Fatalf("绑定凭据后新建页面应自动收到 Fetch.enable，实际 %d", len(enable))
	}
	routeAssertEnableAuth(t, enable[0], true)
	// 关闭 Context 后凭据从内存清除，且再次注册返回 detached。
	if err := c.Close(ctx); err != nil {
		t.Fatalf("Close Context: %v", err)
	}
	c.routes.mu.Lock()
	authSet, user, pass := c.routes.authSet, c.routes.authUser, c.routes.authPass
	c.routes.mu.Unlock()
	if authSet || user != "" || pass != "" {
		t.Fatalf("Context 关闭后凭据应清除：set=%v user=%q pass=%q", authSet, user, pass)
	}
}

func TestAuthClearKeepsRouteRules(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn := routeNewPage(t, c, tr)
	if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/**", Action: core.RouteActionBlock}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	if err := c.ClearHTTPAuth(ctx); err != nil {
		t.Fatalf("ClearHTTPAuth: %v", err)
	}
	enable := conn.callsBy("Fetch.enable")
	last := enable[len(enable)-1]
	routeAssertEnableAuth(t, last, false)
	raw, _ := json.Marshal(last.Params["patterns"])
	if !strings.Contains(string(raw), "**/api/**") {
		t.Fatalf("ClearHTTPAuth 后应恢复路由 patterns：%s", raw)
	}
	// ClearRoutes 仍能把带认证的清空流程恢复成认证全量拦截，且队列继续处理挑战。
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p"}); err != nil {
		t.Fatalf("SetHTTPAuth2: %v", err)
	}
	if err := c.ClearRoutes(ctx); err != nil {
		t.Fatalf("ClearRoutes: %v", err)
	}
	enable = conn.callsBy("Fetch.enable")
	last = enable[len(enable)-1]
	routeAssertEnableAuth(t, last, true)
	if c.routeCount() != 0 || !c.authActive() {
		t.Fatalf("ClearRoutes 后路由应为空且认证仍绑定：rules=%d auth=%v", c.routeCount(), c.authActive())
	}
	routeEmitAuthRequired(conn, "afterclear", "http://a.test", "basic", "realm-a")
	call := routeWaitCall(t, conn, "Fetch.continueWithAuth", "afterclear")
	if resp, user, _ := routeAuthResponse(t, call); resp != "ProvideCredentials" || user != "u" {
		t.Fatalf("ClearRoutes 后认证应答异常：%q/%q", resp, user)
	}
}

type policyRouteTransport struct {
	routeTransport
	check func(string) error
}

func (p *policyRouteTransport) CheckURL(raw string) error {
	if p.check != nil {
		return p.check(raw)
	}
	return nil
}

func TestAuthOriginBindingAndAllowlistGuard(t *testing.T) {
	logs := captureLogs(t)
	rt := &policyRouteTransport{
		routeTransport: routeTransport{ctxTransport: *newCtxTransport()},
		check: func(raw string) error {
			if strings.Contains(raw, "corp.local") {
				return nil
			}
			return core.NewNavigation("check_url", raw, nil)
		},
	}
	eng := newCtxEngine(core.EngineOptions{}, rt,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	ctx := context.Background()
	c0, err := eng.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := c0.(*Context)
	_, conn := routeNewPage(t, c, &rt.routeTransport)

	// 1. 非法 Origin 在 SetHTTPAuth 阶段即拒绝。
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "p", Origin: "file:///C:/Windows"}); !core.IsCode(err, core.CodeAuthFailed) {
		t.Fatalf("非法 origin 应返回 auth_failed，实际 %v", err)
	}

	// 2. 未显式绑定 Origin 时，仍受引擎白名单限制：白名单外 origin 拒绝发送凭据。
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "top-secret-password"}); err != nil {
		t.Fatalf("SetHTTPAuth: %v", err)
	}
	routeEmitAuthRequired(conn, "ext1", "https://evil.example", "basic", "realm-ext")
	call := routeWaitCall(t, conn, "Fetch.continueWithAuth", "ext1")
	if resp, user, pass := routeAuthResponse(t, call); resp != "Default" || user != "" || pass != "" {
		t.Fatalf("白名单外 origin 不应获得凭据：resp=%q user=%q pass=%q", resp, user, pass)
	}
	if !logsContain(logs, "origin_not_allowed") {
		t.Fatalf("缺少 origin_not_allowed 审计日志：%v", *logs)
	}

	// 3. 显式绑定 Origin 时，仅向匹配 origin 提供凭据；同白名单内其他子域也被拒绝。
	if err := c.SetHTTPAuth(ctx, core.AuthCredential{Username: "u", Password: "top-secret-password", Origin: "https://oa.corp.local"}); err != nil {
		t.Fatalf("SetHTTPAuth with origin: %v", err)
	}
	routeEmitAuthRequired(conn, "other1", "https://other.corp.local", "basic", "realm-other")
	call = routeWaitCall(t, conn, "Fetch.continueWithAuth", "other1")
	if resp, user, pass := routeAuthResponse(t, call); resp != "Default" || user != "" || pass != "" {
		t.Fatalf("未命中绑定 origin 不应获得凭据：resp=%q user=%q pass=%q", resp, user, pass)
	}
	if !logsContain(logs, "origin_mismatch") {
		t.Fatalf("缺少 origin_mismatch 审计日志：%v", *logs)
	}

	routeEmitAuthRequired(conn, "ok1", "https://oa.corp.local", "basic", "realm-oa")
	call = routeWaitCall(t, conn, "Fetch.continueWithAuth", "ok1")
	if resp, user, _ := routeAuthResponse(t, call); resp != "ProvideCredentials" || user != "u" {
		t.Fatalf("匹配绑定 origin 应提供凭据：resp=%q user=%q", resp, user)
	}
}

func TestRouteRewriteEnforcesSchemeAndAllowlist(t *testing.T) {
	rt := &policyRouteTransport{
		routeTransport: routeTransport{ctxTransport: *newCtxTransport()},
		check: func(raw string) error {
			if strings.Contains(raw, "corp.local") {
				return nil
			}
			return core.NewNavigation("check_url", raw, nil)
		},
	}
	eng := newCtxEngine(core.EngineOptions{}, rt,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	ctx := context.Background()
	c0, err := eng.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := c0.(*Context)
	_, conn := routeNewPage(t, c, &rt.routeTransport)

	// 1. 改写到白名单外 URL -> BlockedByClient。
	if err := c.AddRoute(ctx, core.RouteRule{
		Pattern: "**/to-evil",
		Action:  core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{URL: "https://evil.example/steal"},
	}); err != nil {
		t.Fatalf("AddRoute evil: %v", err)
	}
	// 2. 改写到 file:// 协议 -> BlockedByClient。
	if err := c.AddRoute(ctx, core.RouteRule{
		Pattern: "**/to-file",
		Action:  core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{URL: "file:///C:/Windows/win.ini"},
	}); err != nil {
		t.Fatalf("AddRoute file: %v", err)
	}
	// 3. 改写到白名单内 URL -> 正常 continueRequest。
	if err := c.AddRoute(ctx, core.RouteRule{
		Pattern: "**/to-ok",
		Action:  core.RouteActionContinue,
		Rewrite: &core.RewriteOptions{URL: "https://api.corp.local/v2"},
	}); err != nil {
		t.Fatalf("AddRoute ok: %v", err)
	}

	routeEmitPaused(conn, "rw-evil", "https://oa.corp.local/to-evil", "GET", "XHR")
	call := routeWaitCall(t, conn, "Fetch.failRequest", "rw-evil")
	if call.Params["errorReason"] != "BlockedByClient" {
		t.Fatalf("白名单外改写应 BlockedByClient：%+v", call.Params)
	}

	routeEmitPaused(conn, "rw-file", "https://oa.corp.local/to-file", "GET", "Document")
	call = routeWaitCall(t, conn, "Fetch.failRequest", "rw-file")
	if call.Params["errorReason"] != "BlockedByClient" {
		t.Fatalf("file:// 改写应 BlockedByClient：%+v", call.Params)
	}

	routeEmitPaused(conn, "rw-ok", "https://oa.corp.local/to-ok", "GET", "XHR")
	call = routeWaitCall(t, conn, "Fetch.continueRequest", "rw-ok")
	if call.Params["url"] != "https://api.corp.local/v2" {
		t.Fatalf("白名单内改写应放行并带新 URL：%+v", call.Params)
	}
}
