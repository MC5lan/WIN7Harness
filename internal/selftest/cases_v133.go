package selftest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"win7harness/internal/browser"
	bwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	appcore "win7harness/internal/core"
)

// v1.33 浏览器核心 M5 冒烟（SPEC-064 AC-2）。
// 有 Chromium 109 时执行真实存储态复用与设备/权限仿真；缺运行时、非 Windows 或 386 返回 skip。

func m5SmokeConfig() appcore.BrowserConfig {
	return appcore.BrowserConfig{
		Enabled: true, Engine: "chromium109", Mode: "interactive",
		AllowedHosts: []string{"127.0.0.1"}, IdleTimeoutSec: 30,
	}
}

func m5SmokeCoreEngine(ctx context.Context, m *browser.Manager, cfg appcore.BrowserConfig) (*page.Engine, error) {
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return eng, nil
}

// ST84 浏览器核心 M5 存储态复用：隔离 Context 写入 Cookie/localStorage 并导出，
// 新隔离 Context 导入后无需重新登录即可看到状态。
func caseBrowserM5StorageReuse(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M5 存储态复用冒烟"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>m5-smoke-storage</title><h1>m5 storage</h1>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := m5SmokeConfig()
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m5SmokeCoreEngine(ctx, m, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}

	c1Raw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M5 存储 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = c1Raw.Close(context.Background()) }()
	cp1, err := c1Raw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M5 存储页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	p1, ok := cp1.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	store, ok := any(c1Raw).(bwcore.CookieStore)
	if !ok {
		return StatusFail, "Context 未实现 CookieStore", "检查 M5 存储扩展接口装配"
	}
	web, ok := any(p1).(bwcore.WebStoragePage)
	if !ok {
		return StatusFail, "Page 未实现 WebStoragePage", "检查 M5 页面存储扩展装配"
	}
	if err := web.SetLocalStorage(ctx, "w7h_st_token", "storage-ok"); err != nil {
		return StatusFail, "SetLocalStorage 失败：" + clipStr(err.Error(), 200), "检查页面存储脚本与 localStorage 可用性"
	}
	if err := store.SetCookies(ctx, []bwcore.Cookie{{
		Name: "w7h_st_sid", Value: "cookie-ok", Domain: "127.0.0.1", Path: "/", Expires: 1893456000, SameSite: "Lax",
	}}); err != nil {
		return StatusFail, "SetCookies 失败：" + clipStr(err.Error(), 200), "检查 Storage.setCookies 与 Context 能力位"
	}
	stateMgr, ok := any(c1Raw).(bwcore.StorageStateManager)
	if !ok {
		return StatusFail, "Context 未实现 StorageStateManager", "检查 M5 存储态扩展接口装配"
	}
	state, err := stateMgr.ExportStorageState(ctx)
	if err != nil {
		return StatusFail, "ExportStorageState 失败：" + clipStr(err.Error(), 200), "检查 Cookie 导出与页面 localStorage 读取"
	}
	foundCookie, foundLocal := false, false
	for _, ck := range state.Cookies {
		if ck.Name == "w7h_st_sid" && ck.Value == "cookie-ok" {
			foundCookie = true
		}
	}
	for _, o := range state.Origins {
		for _, kv := range o.LocalStorage {
			if kv.Name == "w7h_st_token" && kv.Value == "storage-ok" {
				foundLocal = true
			}
		}
	}
	if !foundCookie || !foundLocal {
		return StatusFail, fmt.Sprintf("导出 storageState 缺少 Cookie/localStorage（cookie=%v local=%v）", foundCookie, foundLocal), "检查 StorageState 导出实现"
	}

	c2Raw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true, StorageState: state})
	if err != nil {
		return StatusFail, "导入 StorageState 创建 Context 失败：" + clipStr(err.Error(), 200), "检查 StorageState 校验、Cookie 导入与 localStorage 挂起逻辑"
	}
	defer func() { _ = c2Raw.Close(context.Background()) }()
	cp2, err := c2Raw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "导入 StorageState 后打开页面失败：" + clipStr(err.Error(), 200), "检查新页导航时 localStorage 初始化脚本注入"
	}
	p2 := cp2.(*page.Page)
	var gotLocal string
	if err := p2.EvalJS(ctx, "localStorage.getItem('w7h_st_token') || ''", &gotLocal); err != nil || gotLocal != "storage-ok" {
		return StatusFail, fmt.Sprintf("导入后 localStorage=%q（err=%v）", gotLocal, err), "检查 Page.addScriptToEvaluateOnNewDocument 初始化脚本与 origin 匹配"
	}
	cookies2, err := any(c2Raw).(bwcore.CookieStore).GetCookies(ctx)
	if err != nil {
		return StatusFail, "导入后 GetCookies 失败：" + clipStr(err.Error(), 200), "检查 Storage.getCookies 与 browserContextId"
	}
	foundCookie = false
	for _, ck := range cookies2 {
		if ck.Name == "w7h_st_sid" && ck.Value == "cookie-ok" {
			foundCookie = true
		}
	}
	if !foundCookie {
		return StatusFail, "导入后的 Context 缺少 Cookie", "检查 Storage.setCookies 参数（cookie 域/路径/SameSite）"
	}
	return StatusPass, "Cookie/localStorage 导出并在新隔离 Context 导入生效（免重新登录）", ""
}

// ST85 浏览器核心 M5 仿真与权限：viewport/DPR/UA/语言/时区/地理位置/媒体 + 权限授予/重置。
func caseBrowserM5EmulationPermissions(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M5 仿真/权限冒烟"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>m5-smoke-emu</title><h1>m5 emu</h1>`))
	}))
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := m5SmokeConfig()
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m5SmokeCoreEngine(ctx, m, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	cRaw, err := eng.NewContext(ctx, bwcore.ContextOptions{
		Isolated:      true,
		Viewport:      &bwcore.Viewport{Width: 400, Height: 300, DeviceScaleFactor: 2, Mobile: true, HasTouch: true},
		UserAgent:     "ST85-M5-UA/1.0",
		Platform:      "Win32",
		Locale:        "zh-CN",
		TimezoneID:    "Asia/Shanghai",
		Geolocation:   &bwcore.Geolocation{Latitude: 31.2304, Longitude: 121.4737, Accuracy: 10},
		ColorScheme:   "dark",
		ReducedMotion: "reduce",
		Permissions:   []bwcore.Permission{"geolocation"},
	})
	if err != nil {
		return StatusFail, "创建 M5 仿真 Context 失败：" + clipStr(err.Error(), 200), "检查 ContextOptions 仿真字段校验与 Browser.grantPermissions"
	}
	defer func() { _ = cRaw.Close(context.Background()) }()
	cp, err := cRaw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M5 仿真页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	p := cp.(*page.Page)
	var width, height int
	var dpr float64
	var ua, lang, tz, perm string
	if err := p.EvalJS(ctx, "window.innerWidth", &width); err != nil || width != 400 {
		return StatusFail, fmt.Sprintf("viewport width=%d（err=%v），期望 400", width, err), "检查 Emulation.setDeviceMetricsOverride 与 meta viewport"
	}
	if err := p.EvalJS(ctx, "window.innerHeight", &height); err != nil || height != 300 {
		return StatusFail, fmt.Sprintf("viewport height=%d（err=%v），期望 300", height, err), "检查 Emulation.setDeviceMetricsOverride"
	}
	if err := p.EvalJS(ctx, "window.devicePixelRatio", &dpr); err != nil || dpr != 2 {
		return StatusFail, fmt.Sprintf("devicePixelRatio=%v（err=%v），期望 2", dpr, err), "检查 deviceScaleFactor 参数"
	}
	if err := p.EvalJS(ctx, "navigator.userAgent", &ua); err != nil || !strings.Contains(ua, "ST85-M5-UA/1.0") {
		return StatusFail, fmt.Sprintf("userAgent=%q（err=%v）", ua, err), "检查 Emulation.setUserAgentOverride"
	}
	if err := p.EvalJS(ctx, "navigator.language", &lang); err != nil || lang != "zh-CN" {
		return StatusFail, fmt.Sprintf("navigator.language=%q（err=%v），期望 zh-CN", lang, err), "检查 Locale 推导 acceptLanguage 与 Emulation.setUserAgentOverride"
	}
	if err := p.EvalJS(ctx, "Intl.DateTimeFormat().resolvedOptions().timeZone", &tz); err != nil || tz != "Asia/Shanghai" {
		return StatusFail, fmt.Sprintf("timeZone=%q（err=%v），期望 Asia/Shanghai", tz, err), "检查 Emulation.setTimezoneOverride"
	}
	if err := p.EvalJS(ctx, "navigator.permissions.query({name:'geolocation'}).then(function(s){return s.state;})", &perm); err != nil || perm != "granted" {
		return StatusFail, fmt.Sprintf("geolocation permission=%q（err=%v），期望 granted", perm, err), "检查 Browser.grantPermissions 与 browserContextId"
	}
	var geo map[string]interface{}
	script := `new Promise(function(resolve){navigator.geolocation.getCurrentPosition(function(pos){resolve({ok:true,lat:pos.coords.latitude,lon:pos.coords.longitude});},function(err){resolve({ok:false,error:String(err&&err.message||err)});},{timeout:4000,maximumAge:0});})`
	if err := p.EvalJS(ctx, script, &geo); err != nil || geo["ok"] != true {
		return StatusFail, fmt.Sprintf("geolocation 获取失败：%+v（err=%v）", geo, err), "检查 Emulation.setGeolocationOverride 与权限授予"
	}
	lat, _ := geo["lat"].(float64)
	lon, _ := geo["lon"].(float64)
	if lat < 31.2 || lat > 31.26 || lon < 121.4 || lon > 121.55 {
		return StatusFail, fmt.Sprintf("geolocation 坐标异常：lat=%v lon=%v", lat, lon), "检查 setGeolocationOverride 参数"
	}
	if err := any(cRaw).(bwcore.PermissionManager).ResetPermissions(ctx); err != nil {
		return StatusFail, "ResetPermissions 失败：" + clipStr(err.Error(), 200), "检查 Browser.resetPermissions"
	}
	deadline := time.Now().Add(5 * time.Second)
	resetOK := false
	for time.Now().Before(deadline) {
		var state string
		if err := p.EvalJS(ctx, "navigator.permissions.query({name:'geolocation'}).then(function(s){return s.state;})", &state); err == nil && state == "prompt" {
			resetOK = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !resetOK {
		return StatusFail, "ResetPermissions 后 geolocation 权限未回到 prompt", "检查 Browser.resetPermissions 与权限查询时序"
	}
	return StatusPass, "viewport/DPR/UA/语言/时区/地理位置/权限授予与重置均在 Chromium 109 生效", ""
}
