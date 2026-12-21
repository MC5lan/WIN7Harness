package selftest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"win7harness/internal/browser"
	bwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	appcore "win7harness/internal/core"
)

// v1.32 浏览器核心 M4 冒烟（SPEC-057 AC-2）。
// 有 Chromium 109 时执行真实 HAR/Mock 与 Auth/网络仿真；缺运行时、非 Windows 或 386 返回 skip。

// ST82 浏览器核心 M4 HAR 与 Mock：录制请求、Mock fulfill、导出并校验 HAR。
func caseBrowserM4HARAndMock(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M4 HAR/Mock 冒烟"
	}
	root, err := os.MkdirTemp("", "w7h-selftest-m4-har-*")
	if err != nil {
		return StatusFail, "创建 M4 冒烟目录失败：" + clipStr(err.Error(), 200), "检查临时目录权限"
	}
	defer os.RemoveAll(root)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>m4-smoke-har</title><script>window.__m4Data='pending';fetch('/api/data').then(function(r){return r.text().then(function(){window.__m4Data='done';});}).catch(function(){window.__m4Data='error';});</script>`))
	})
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"items":[1,2]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := appcore.BrowserConfig{
		Enabled: true, Engine: "chromium109", Mode: "interactive",
		AllowedHosts: []string{"127.0.0.1"}, AllowedLocalPaths: []string{root}, IdleTimeoutSec: 30,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	cRaw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M4 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = cRaw.Close(context.Background()) }()
	cp, err := cRaw.NewPage(ctx, bwcore.PageOptions{})
	if err != nil {
		return StatusFail, "创建 M4 页面失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建页面"
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	har, ok := any(p).(bwcore.HARRecorder)
	if !ok {
		return StatusFail, "页面未实现 HARRecorder", "检查 internal/browser/page/har.go 装配"
	}
	if err := har.StartHAR(ctx, bwcore.HAROptions{}); err != nil {
		return StatusFail, "StartHAR 失败：" + clipStr(err.Error(), 200), "检查 Network.enable 与页面 session"
	}
	if err := p.Goto(ctx, srv.URL+"/", bwcore.GotoOptions{WaitUntil: bwcore.WaitUntilLoad}); err != nil {
		return StatusFail, "打开 HAR 冒烟页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	waitState := func(expr, want string) error {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			var v string
			if err := p.EvalJS(ctx, expr, &v); err == nil && v == want {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return fmt.Errorf("等待 %s=%s 超时", expr, want)
	}
	if err := waitState("window.__m4Data", "done"); err != nil {
		return StatusFail, clipStr(err.Error(), 200), "检查页面 fetch 与 Network 事件"
	}

	router, ok := any(cRaw).(bwcore.Router)
	if !ok {
		return StatusFail, "Context 未实现 Router", "检查 Context 路由能力装配"
	}
	rule := bwcore.RouteRule{
		Pattern: "**/api/mock", Action: bwcore.RouteActionFulfill,
		Fulfill: &bwcore.FulfillOptions{ResponseCode: 201, Body: []byte(`{"mock":true}`), ContentType: "application/json"},
	}
	if err := router.AddRoute(ctx, rule); err != nil {
		return StatusFail, "注册 Mock 规则失败：" + clipStr(err.Error(), 200), "检查 Fetch 路由与能力位"
	}
	if err := p.EvalJS(ctx, `(function(){window.__m4Mock=null;fetch('/api/mock').then(function(r){return r.text().then(function(b){window.__m4Mock={status:r.status,body:b};});}).catch(function(e){window.__m4Mock={error:String(e)};});})()`, nil); err != nil {
		return StatusFail, "发起 Mock 请求失败：" + clipStr(err.Error(), 200), "检查页面脚本执行"
	}
	deadline := time.Now().Add(15 * time.Second)
	var mockRes map[string]interface{}
	for time.Now().Before(deadline) {
		if err := p.EvalJS(ctx, "window.__m4Mock", &mockRes); err == nil && mockRes != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if mockRes == nil || mockRes["status"] != float64(201) || mockRes["body"] != `{"mock":true}` {
		return StatusFail, fmt.Sprintf("Mock 应答异常：%+v", mockRes), "检查 Fetch.fulfillRequest 与响应头字段"
	}
	_ = router.ClearRoutes(ctx)
	summary, err := har.StopHAR(ctx)
	if err != nil {
		return StatusFail, "StopHAR 失败：" + clipStr(err.Error(), 200), "检查 HAR 录制状态"
	}
	res, err := har.ExportHAR(ctx, bwcore.HARExportOptions{Path: "m4-selftest.har"})
	if err != nil {
		return StatusFail, "ExportHAR 失败：" + clipStr(err.Error(), 200), "检查白名单目录、HAR 校验与产物记录"
	}
	if summary.Entries < 2 || res.Size <= 0 {
		return StatusFail, fmt.Sprintf("HAR 导出结果异常：entries=%d size=%d", summary.Entries, res.Size), "检查 HAR 条目聚合"
	}
	if err := res.Validate(); err != nil {
		return StatusFail, "HARResult 校验失败：" + clipStr(err.Error(), 200), "检查统一产物记录与 SHA256"
	}
	var doc bwcore.HAR
	if b, rerr := os.ReadFile(res.Path); rerr == nil && json.Unmarshal(b, &doc) == nil {
		// 仅为确认可读，详情以统计为准。
		_ = doc
	}
	return StatusPass, fmt.Sprintf("HAR 录制 %d 条并校验落盘；Mock fulfill 201 生效", res.Summary.Entries), ""
}

// ST83 浏览器核心 M4 Auth 与离线仿真：HTTP Basic 自动应答成功登录，offline 失败后恢复 neutral。
func caseBrowserM4AuthAndEmulation(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M4 Auth/仿真冒烟"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/basic", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "pass" {
			w.Header().Set("WWW-Authenticate", `Basic realm="selftest"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>ok</title><div id="protected">protected</div>`))
	})
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := appcore.BrowserConfig{
		Enabled: true, Engine: "chromium109", Mode: "interactive",
		AllowedHosts: []string{"127.0.0.1"}, IdleTimeoutSec: 30,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	cRaw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M4 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = cRaw.Close(context.Background()) }()
	cp, err := cRaw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/api/data", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 Auth 冒烟起点页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	auth, ok := any(cRaw).(bwcore.Authenticator)
	if !ok {
		return StatusFail, "Context 未实现 Authenticator", "检查 Context 认证能力装配"
	}
	if err := auth.SetHTTPAuth(ctx, bwcore.AuthCredential{Username: "user", Password: "pass"}); err != nil {
		return StatusFail, "SetHTTPAuth 失败：" + clipStr(err.Error(), 200), "检查 HTTP Auth 能力位与只读模式"
	}
	defer func() { _ = auth.ClearHTTPAuth(context.Background()) }()
	if err := p.EvalJS(ctx, "location.href='/auth/basic'", nil); err != nil {
		return StatusFail, "导航 Auth 页失败：" + clipStr(err.Error(), 200), "检查页面脚本执行"
	}
	deadline := time.Now().Add(20 * time.Second)
	authed := false
	for time.Now().Before(deadline) {
		var okText string
		if err := p.EvalJS(ctx, "document.getElementById('protected') ? document.getElementById('protected').textContent : ''", &okText); err == nil && okText == "protected" {
			authed = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !authed {
		return StatusFail, "认证自动应答后未进入受保护页", "检查 Fetch.authRequired / continueWithAuth 流程"
	}

	emu, ok := any(cRaw).(bwcore.NetworkEmulator)
	if !ok {
		return StatusFail, "Context 未实现 NetworkEmulator", "检查网络仿真能力装配"
	}
	if err := emu.SetNetworkConditions(ctx, bwcore.NetworkConditionsOffline); err != nil {
		return StatusFail, "设置离线失败：" + clipStr(err.Error(), 200), "检查 Network.emulateNetworkConditions"
	}
	if err := p.EvalJS(ctx, `(function(){window.__offlineProbe=null;fetch('/api/data',{cache:'no-store'}).then(function(r){window.__offlineProbe='ok';}).catch(function(){window.__offlineProbe='failed';});})()`, nil); err != nil {
		return StatusFail, "离线下发起请求失败：" + clipStr(err.Error(), 200), "检查页面脚本执行"
	}
	deadline = time.Now().Add(15 * time.Second)
	offlineResult := ""
	for time.Now().Before(deadline) {
		if err := p.EvalJS(ctx, "window.__offlineProbe", &offlineResult); err == nil && offlineResult != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if offlineResult != "failed" {
		return StatusFail, fmt.Sprintf("offline 下 fetch 结果=%q，期望 failed", offlineResult), "检查 Network.emulateNetworkConditions offline=true"
	}
	if err := emu.ResetNetworkConditions(ctx); err != nil {
		return StatusFail, "恢复 neutral 失败：" + clipStr(err.Error(), 200), "检查复位参数"
	}
	if err := p.EvalJS(ctx, `(function(){window.__onlineProbe=null;fetch('/api/data',{cache:'no-store'}).then(function(r){window.__onlineProbe='ok';}).catch(function(){window.__onlineProbe='failed';});})()`, nil); err != nil {
		return StatusFail, "恢复 neutral 后发起请求失败：" + clipStr(err.Error(), 200), "检查页面脚本执行"
	}
	deadline = time.Now().Add(15 * time.Second)
	onlineResult := ""
	for time.Now().Before(deadline) {
		if err := p.EvalJS(ctx, "window.__onlineProbe", &onlineResult); err == nil && onlineResult != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if onlineResult != "ok" {
		return StatusFail, fmt.Sprintf("恢复 neutral 后 fetch 结果=%q，期望 ok", onlineResult), "检查网络仿真复位"
	}
	return StatusPass, "HTTP Basic 自动应答成功；offline 请求失败且恢复 neutral 后恢复正常", ""
}
