//go:build windows

package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// m5FixturePair 启动只包含静态 fixture 与 /m5/echo 的主/副监听器。
func m5FixturePair(t *testing.T) (mainSrv, altSrv *httptest.Server) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	build := func(altOrigin string) http.Handler {
		mux := http.NewServeMux()
		mux.HandleFunc("/m5/echo", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Test, X-M5")
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodPost {
				w.Header().Set("Allow", "GET, POST, OPTIONS")
				http.Error(w, "只支持 GET/POST", http.StatusMethodNotAllowed)
				return
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			headers := map[string]string{}
			for name, values := range r.Header {
				headers[strings.ToLower(name)] = strings.Join(values, ",")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok": true, "method": r.Method, "url": r.RequestURI, "headers": headers, "body": string(body),
			})
		})
		mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "只支持 GET/HEAD", http.StatusMethodNotAllowed)
				return
			}
			name := path.Clean("/" + r.URL.Path)
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(name, "/"))))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if strings.HasSuffix(name, ".html") {
				data = []byte(strings.ReplaceAll(string(data), "{{ALT_ORIGIN}}", altOrigin))
			}
			ct := mime.TypeByExtension(path.Ext(name))
			if ct == "" {
				ct = "application/octet-stream"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
		})
		return mux
	}
	altSrv = httptest.NewServer(build(""))
	t.Cleanup(altSrv.Close)
	_, altPort, _ := net.SplitHostPort(strings.TrimPrefix(altSrv.URL, "http://"))
	mainSrv = httptest.NewServer(build("http://localhost:" + altPort))
	t.Cleanup(mainSrv.Close)
	return mainSrv, altSrv
}

// m5OpenContextPage 在已启动的引擎上创建隔离 Context 并打开页面。
func m5OpenContextPage(t *testing.T, eng *page.Engine, ctx context.Context, opt pwcore.ContextOptions, targetURL string) (pwcore.Context, *page.Page) {
	t.Helper()
	opt.Isolated = true
	cRaw, err := eng.NewContext(ctx, opt)
	if err != nil {
		t.Fatalf("NewContext(%+v): %v", opt, err)
	}
	t.Cleanup(func() { _ = cRaw.Close(context.Background()) })
	cp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)
	if targetURL != "" {
		if err := p.Goto(ctx, targetURL, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Goto %s: %v", targetURL, err)
		}
	}
	return cRaw, p
}

func m5StartEngine(t *testing.T, cfg core.BrowserConfig, ctx context.Context) (*Manager, *page.Engine) {
	t.Helper()
	m := e2eManager(t)
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	return m, eng
}

func m5EchoFetch(t *testing.T, p *page.Page, rawURL string) (int, map[string]string) {
	t.Helper()
	res := m4Fetch(t, p, rawURL, "cache: 'no-store'")
	if res["ok"] != true {
		t.Fatalf("fetch %s 失败：%+v", rawURL, res)
	}
	body, _ := res["body"].(string)
	var doc struct {
		OK      bool              `json:"ok"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("解析 %s 回显失败：%v body=%s", rawURL, err, body)
	}
	status := int(res["status"].(float64))
	return status, doc.Headers
}

type m5EmuState struct {
	InnerWidth    int      `json:"innerWidth"`
	InnerHeight   int      `json:"innerHeight"`
	DPR           float64  `json:"dpr"`
	MaxTouch      int      `json:"maxTouchPoints"`
	HasTouch      bool     `json:"hasTouch"`
	UserAgent     string   `json:"userAgent"`
	Language      string   `json:"language"`
	Languages     []string `json:"languages"`
	Platform      string   `json:"platform"`
	Timezone      string   `json:"timezone"`
	ColorScheme   string   `json:"colorScheme"`
	ReducedMotion string   `json:"reducedMotion"`
}

func m5ReadEmuState(t *testing.T, ctx context.Context, p *page.Page) m5EmuState {
	t.Helper()
	var st m5EmuState
	if err := p.EvalJS(ctx, "window.__emuRefresh()", &st); err != nil {
		t.Fatalf("读取 __emuState: %v", err)
	}
	return st
}

func m5Geo(t *testing.T, ctx context.Context, p *page.Page) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := p.EvalJS(ctx, "window.__emuGeo()", &out); err != nil {
		t.Fatalf("__emuGeo: %v", err)
	}
	return out
}

func TestM5E2EStorageStateReuse(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	m, eng := m5StartEngine(t, cfg, ctx)
	_ = m
	siteURL := mainSrv.URL + "/context.html"

	cA, pA := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, siteURL)
	m4WaitJSState(t, pA, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	storeA := any(cA).(pwcore.CookieStore)
	webA := any(pA).(pwcore.WebStoragePage)
	const cookieSecret = "m5-cookie-secret"
	if err := storeA.SetCookies(ctx, []pwcore.Cookie{{
		Name: "w7h_m5_sid", Value: cookieSecret, Domain: "127.0.0.1", Path: "/", Expires: 1893456000, SameSite: "Lax",
	}}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
	if err := webA.SetLocalStorage(ctx, "w7h_m5_token", "m5-storage-secret"); err != nil {
		t.Fatalf("SetLocalStorage: %v", err)
	}
	if err := webA.SetSessionStorage(ctx, "w7h_m5_sess", "sess-value"); err != nil {
		t.Fatalf("SetSessionStorage: %v", err)
	}
	if items, err := webA.SessionStorage(ctx); err != nil || len(items) != 1 || items[0].Value != "sess-value" {
		t.Fatalf("SessionStorage 读取异常：%+v err=%v", items, err)
	}
	if err := webA.RemoveSessionStorage(ctx, "w7h_m5_sess"); err != nil {
		t.Fatalf("RemoveSessionStorage: %v", err)
	}
	if items, _ := webA.SessionStorage(ctx); len(items) != 0 {
		t.Fatalf("SessionStorage 删除后应为空：%+v", items)
	}
	var cookieJS string
	if err := pA.EvalJS(ctx, "document.cookie", &cookieJS); err != nil || !strings.Contains(cookieJS, "w7h_m5_sid="+cookieSecret) {
		t.Fatalf("Storage.setCookies 未在页面生效：%q err=%v", cookieJS, err)
	}
	if status, headers := m5EchoFetch(t, pA, "/m5/echo"); status != 200 {
		t.Fatalf("/m5/echo status=%d", status)
	} else if !strings.Contains(headers["cookie"], "w7h_m5_sid="+cookieSecret) {
		t.Fatalf("/m5/echo 未收到 Cookie：%+v", headers)
	}

	stateMgrA := any(cA).(pwcore.StorageStateManager)
	state, err := stateMgrA.ExportStorageState(ctx)
	if err != nil {
		t.Fatalf("ExportStorageState: %v", err)
	}
	foundCookie, foundOrigin := false, false
	for _, ck := range state.Cookies {
		if ck.Name == "w7h_m5_sid" && ck.Value == cookieSecret {
			foundCookie = true
		}
	}
	for _, o := range state.Origins {
		if o.Origin == mainSrv.URL {
			for _, kv := range o.LocalStorage {
				if kv.Name == "w7h_m5_token" && kv.Value == "m5-storage-secret" {
					foundOrigin = true
				}
			}
		}
	}
	if !foundCookie || !foundOrigin {
		t.Fatalf("导出 storageState 缺少 Cookie/localStorage：%+v", state)
	}

	// 文件保存/加载（明文）与防覆盖/白名单拒绝。
	plainRes, err := stateMgrA.SaveStorageStateFile(ctx, "m5-state.json", pwcore.StorageStateFileOptions{})
	if err != nil {
		t.Fatalf("SaveStorageStateFile: %v", err)
	}
	if plainRes.Encrypted || plainRes.Format != "playwright" || plainRes.Cookies < 1 || plainRes.Origins < 1 {
		t.Fatalf("明文保存结果异常：%+v", plainRes)
	}
	plainRaw, err := os.ReadFile(plainRes.Path)
	if err != nil || !strings.Contains(string(plainRaw), cookieSecret) {
		t.Fatalf("明文文件读取异常：%v body=%s", err, plainRaw)
	}
	if _, err := stateMgrA.SaveStorageStateFile(ctx, "m5-state.json", pwcore.StorageStateFileOptions{}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
		t.Fatalf("覆盖已有文件应 path_not_allowed：%v", err)
	}
	if _, err := stateMgrA.SaveStorageStateFile(ctx, "../escape.json", pwcore.StorageStateFileOptions{}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
		t.Fatalf("目录逃逸应 path_not_allowed：%v", err)
	}
	loaded, err := stateMgrA.LoadStorageStateFile(ctx, "m5-state.json", pwcore.StorageStateFileOptions{})
	if err != nil {
		t.Fatalf("LoadStorageStateFile: %v", err)
	}
	if len(loaded.Cookies) != len(state.Cookies) || len(loaded.Origins) != len(state.Origins) {
		t.Fatalf("明文加载内容不一致：loaded=%+v want=%+v", loaded, state)
	}

	// DPAPI 加密保存/加载（Windows）。
	encRes, err := stateMgrA.SaveStorageStateFile(ctx, "m5-state.dpapi", pwcore.StorageStateFileOptions{Encrypt: true})
	if err != nil {
		t.Fatalf("DPAPI SaveStorageStateFile: %v", err)
	}
	if !encRes.Encrypted {
		t.Fatalf("DPAPI 结果应标记 Encrypted：%+v", encRes)
	}
	encRaw, err := os.ReadFile(encRes.Path)
	if err != nil {
		t.Fatalf("读取密文：%v", err)
	}
	if strings.Contains(string(encRaw), cookieSecret) || strings.Contains(string(encRaw), "m5-storage-secret") {
		t.Fatalf("DPAPI 密文包含明文凭据：%s", encRaw)
	}
	encLoaded, err := stateMgrA.LoadStorageStateFile(ctx, "m5-state.dpapi", pwcore.StorageStateFileOptions{Encrypt: true})
	if err != nil {
		t.Fatalf("DPAPI LoadStorageStateFile: %v", err)
	}
	if _, err := stateMgrA.LoadStorageStateFile(ctx, "m5-state.dpapi", pwcore.StorageStateFileOptions{}); !pwcore.IsCode(err, pwcore.CodeStorageStateInvalid) {
		t.Fatalf("明文方式读 DPAPI 密文应 storage_state_invalid：%v", err)
	}

	// Context B：内存 StorageState 导入后免重新登录（Cookie 随请求发送 + localStorage 可见）。
	cB, pB := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{StorageState: state}, siteURL)
	m4WaitJSState(t, pB, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	var localB string
	if err := pB.EvalJS(ctx, "localStorage.getItem('w7h_m5_token') || ''", &localB); err != nil || localB != "m5-storage-secret" {
		t.Fatalf("Context B localStorage 未导入：%q err=%v", localB, err)
	}
	if status, headers := m5EchoFetch(t, pB, "/m5/echo"); status != 200 || !strings.Contains(headers["cookie"], "w7h_m5_sid="+cookieSecret) {
		t.Fatalf("Context B 未带登录 Cookie：status=%d headers=%+v", status, headers)
	}

	// Context C：独立无状态 Context 不继承 A/B。
	cC, pC := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, siteURL)
	m4WaitJSState(t, pC, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	var localC, cookieC string
	_ = pC.EvalJS(ctx, "localStorage.getItem('w7h_m5_token') || ''", &localC)
	_ = pC.EvalJS(ctx, "document.cookie", &cookieC)
	if localC != "" || strings.Contains(cookieC, cookieSecret) {
		t.Fatalf("独立 Context C 泄漏存储态：local=%q cookie=%q", localC, cookieC)
	}
	_ = cC.Close(ctx)

	// Context D：从加密文件加载的 state 导入后同样免登录。
	cD, pD := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{StorageState: encLoaded}, siteURL)
	m4WaitJSState(t, pD, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	var localD string
	if err := pD.EvalJS(ctx, "localStorage.getItem('w7h_m5_token') || ''", &localD); err != nil || localD != "m5-storage-secret" {
		t.Fatalf("Context D(DPAPI) localStorage 未导入：%q err=%v", localD, err)
	}
	if _, headers := m5EchoFetch(t, pD, "/m5/echo"); !strings.Contains(headers["cookie"], "w7h_m5_sid="+cookieSecret) {
		t.Fatalf("Context D(DPAPI) 未带 Cookie：%+v", headers)
	}
	_ = cA.Close(ctx)
	_ = cB.Close(ctx)
	_ = cD.Close(ctx)
}

func TestM5E2EDeviceAndLocaleEmulation(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)
	opt := pwcore.ContextOptions{
		Viewport:          &pwcore.Viewport{Width: 400, Height: 300, DeviceScaleFactor: 2, Mobile: true, HasTouch: true},
		UserAgent:         "M5E2E-UA/1.0 (Fixture)",
		AcceptLanguage:    "zh-CN,zh;q=0.9",
		Platform:          "Win32",
		Locale:            "zh-CN",
		TimezoneID:        "Asia/Shanghai",
		Geolocation:       &pwcore.Geolocation{Latitude: 31.2304, Longitude: 121.4737, Accuracy: 10},
		ColorScheme:       "dark",
		ReducedMotion:     "reduce",
		Permissions:       []pwcore.Permission{"geolocation"},
		CPUThrottlingRate: 0,
	}
	cRaw, p := m5OpenContextPage(t, eng, ctx, opt, mainSrv.URL+"/emulation.html")
	m4WaitJSState(t, p, "window.__emuState ? 'ready' : ''", "ready", 15*time.Second)
	st := m5ReadEmuState(t, ctx, p)
	if st.InnerWidth != 400 || st.InnerHeight != 300 || math.Abs(st.DPR-2) > 0.01 {
		t.Fatalf("viewport/DPR 未生效：%+v", st)
	}
	if st.MaxTouch <= 0 && !st.HasTouch {
		t.Fatalf("touch 仿真未生效：%+v", st)
	}
	if !strings.Contains(st.UserAgent, "M5E2E-UA/1.0") || st.Platform != "Win32" {
		t.Fatalf("UA/platform 未生效：%+v", st)
	}
	if st.Language != "zh-CN" || st.Timezone != "Asia/Shanghai" {
		t.Fatalf("locale/timezone 未生效：%+v", st)
	}
	if st.ColorScheme != "dark" || st.ReducedMotion != "reduce" {
		t.Fatalf("media 仿真未生效：%+v", st)
	}
	// HTTP 层 Accept-Language/User-Agent。
	if status, headers := m5EchoFetch(t, p, "/m5/echo"); status != 200 ||
		!strings.Contains(strings.ToLower(headers["accept-language"]), "zh-cn") ||
		!strings.Contains(headers["user-agent"], "M5E2E-UA/1.0") {
		t.Fatalf("/m5/echo 头仿真未生效：status=%d headers=%+v", status, headers)
	}
	// 仿真截图尺寸 = CSS 视口 × DPR。
	shot, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{Format: "png"})
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	cfgImg, err := png.DecodeConfig(bytes.NewReader(shot))
	if err != nil {
		t.Fatalf("PNG 解码失败：%v", err)
	}
	if cfgImg.Width != 800 || cfgImg.Height != 600 {
		t.Fatalf("仿真截图尺寸=%dx%d，期望 800x600", cfgImg.Width, cfgImg.Height)
	}

	// 权限与地理位置。
	m4WaitJSState(t, p, "window.__emuPermission('geolocation')", "granted", 10*time.Second)
	geo := m5Geo(t, ctx, p)
	if geo["ok"] != true {
		t.Fatalf("geolocation 获取失败：%+v", geo)
	}
	lat, _ := geo["latitude"].(float64)
	lon, _ := geo["longitude"].(float64)
	if math.Abs(lat-31.2304) > 1e-3 || math.Abs(lon-121.4737) > 1e-3 {
		t.Fatalf("geolocation 坐标不符：%+v", geo)
	}

	// 运行时更新仿真：viewport/UA/locale/timezone/media/geo/CPU。
	emu := any(cRaw).(pwcore.EmulationController)
	if err := emu.SetViewport(ctx, &pwcore.Viewport{Width: 500, Height: 400, DeviceScaleFactor: 1, Mobile: false, HasTouch: false}); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	st = m5ReadEmuState(t, ctx, p)
	if st.InnerWidth != 500 || st.InnerHeight != 400 || math.Abs(st.DPR-1) > 0.01 {
		t.Fatalf("运行时 SetViewport 未生效：%+v", st)
	}
	if err := emu.SetUserAgent(ctx, "M5-RUNTIME-UA/2.0", "en-US,en;q=0.9", "Linux x86_64"); err != nil {
		t.Fatalf("SetUserAgent: %v", err)
	}
	if err := emu.SetLocale(ctx, "en-US"); err != nil {
		t.Fatalf("SetLocale: %v", err)
	}
	if err := emu.SetTimezone(ctx, "UTC"); err != nil {
		t.Fatalf("SetTimezone: %v", err)
	}
	if err := emu.SetEmulatedMedia(ctx, "light", "no-preference"); err != nil {
		t.Fatalf("SetEmulatedMedia: %v", err)
	}
	st = m5ReadEmuState(t, ctx, p)
	if !strings.Contains(st.UserAgent, "M5-RUNTIME-UA/2.0") || st.Platform != "Linux x86_64" ||
		st.Timezone != "UTC" || st.ColorScheme != "light" || st.ReducedMotion != "no-preference" {
		t.Fatalf("运行时仿真更新未生效：%+v", st)
	}
	var intlLocale string
	if err := p.EvalJS(ctx, "Intl.DateTimeFormat().resolvedOptions().locale", &intlLocale); err != nil || intlLocale != "en-US" {
		t.Fatalf("运行时 SetLocale 未即时更新 Intl locale：%q err=%v", intlLocale, err)
	}
	if status, headers := m5EchoFetch(t, p, "/m5/echo"); status != 200 ||
		!strings.Contains(strings.ToLower(headers["accept-language"]), "en-us") ||
		!strings.Contains(headers["user-agent"], "M5-RUNTIME-UA/2.0") {
		t.Fatalf("/m5/echo 运行时头更新未生效：status=%d headers=%+v", status, headers)
	}
	// 已加载文档的 navigator.language 缓存至重载；重载后应继承运行时 UA/locale/viewport/timezone。
	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	m4WaitJSState(t, p, "window.__emuState ? 'ready' : ''", "ready", 15*time.Second)
	st = m5ReadEmuState(t, ctx, p)
	if !strings.Contains(st.UserAgent, "M5-RUNTIME-UA/2.0") || st.Platform != "Linux x86_64" ||
		st.Language != "en-US" || st.Timezone != "UTC" ||
		st.InnerWidth != 500 || st.InnerHeight != 400 || math.Abs(st.DPR-1) > 0.01 {
		t.Fatalf("重载后运行时仿真未生效：%+v", st)
	}
	if err := emu.SetGeolocation(ctx, &pwcore.Geolocation{Latitude: 40.7128, Longitude: -74.006, Accuracy: 20}); err != nil {
		t.Fatalf("SetGeolocation: %v", err)
	}
	geo = m5Geo(t, ctx, p)
	lat, _ = geo["latitude"].(float64)
	lon, _ = geo["longitude"].(float64)
	if geo["ok"] != true || math.Abs(lat-40.7128) > 1e-3 || math.Abs(lon-(-74.006)) > 1e-3 {
		t.Fatalf("运行时 geolocation 未生效：%+v", geo)
	}
	if err := emu.SetCPUThrottlingRate(ctx, 4); err != nil {
		t.Fatalf("SetCPUThrottlingRate: %v", err)
	}
	var sum int
	if err := p.EvalJS(ctx, "(function(){return 1+1;})()", &sum); err != nil || sum != 2 {
		t.Fatalf("CPU 限速后页面脚本异常：%d err=%v", sum, err)
	}
	if err := emu.SetCPUThrottlingRate(ctx, 0); err != nil {
		t.Fatalf("SetCPUThrottlingRate reset: %v", err)
	}

	// 权限重置默认 prompt。
	if err := any(cRaw).(pwcore.PermissionManager).ResetPermissions(ctx); err != nil {
		t.Fatalf("ResetPermissions: %v", err)
	}
	m4WaitJSState(t, p, "window.__emuPermission('geolocation')", "prompt", 10*time.Second)

	// M4 离线/恢复回归（M5-13 复用）。
	netEmu := any(cRaw).(pwcore.NetworkEmulator)
	if err := netEmu.SetNetworkConditions(ctx, pwcore.NetworkConditionsOffline); err != nil {
		t.Fatalf("offline: %v", err)
	}
	if res := m4Fetch(t, p, "/m5/echo", "cache: 'no-store'"); res["ok"] == true {
		t.Fatalf("offline 下 fetch 应失败：%+v", res)
	}
	if err := netEmu.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("reset network: %v", err)
	}
	if res := m4Fetch(t, p, "/m5/echo", "cache: 'no-store'"); res["ok"] != true || res["status"] != float64(200) {
		t.Fatalf("恢复 neutral 后 fetch 应成功：%+v", res)
	}
}

func TestM5E2EDevicePresetsAndIsolation(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)

	// 3 个设备预设逐一在真实 Chromium 生效。
	for _, name := range []string{"iphone-13", "pixel-5", "win7-small"} {
		preset, ok := pwcore.LookupDevicePreset(name)
		if !ok {
			t.Fatalf("缺少预设 %s", name)
		}
		cRaw, p := m5OpenContextPage(t, eng, ctx, preset.Apply(pwcore.ContextOptions{}), mainSrv.URL+"/emulation.html")
		m4WaitJSState(t, p, "window.__emuState ? 'ready' : ''", "ready", 15*time.Second)
		st := m5ReadEmuState(t, ctx, p)
		if st.InnerWidth != preset.Viewport.Width || st.InnerHeight != preset.Viewport.Height ||
			math.Abs(st.DPR-preset.Viewport.DeviceScaleFactor) > 0.01 {
			t.Fatalf("预设 %s viewport 未生效：state=%+v preset=%+v", name, st, preset.Viewport)
		}
		if st.UserAgent != preset.UserAgent || st.Platform != preset.Platform {
			t.Fatalf("预设 %s UA/platform 未生效：state=%+v preset=%+v", name, st, preset)
		}
		if preset.Viewport.HasTouch && st.MaxTouch <= 0 && !st.HasTouch {
			t.Fatalf("预设 %s touch 未生效：%+v", name, st)
		}
		_ = cRaw.Close(ctx)
	}

	// StorageState 与权限不泄漏到独立新 Context。
	origin := mainSrv.URL
	state := &pwcore.StorageState{
		Cookies: []pwcore.Cookie{{Name: "w7h_iso_sid", Value: "iso-cookie", Domain: "127.0.0.1", Path: "/", Expires: 1893456000}},
		Origins: []pwcore.OriginStorage{{Origin: origin, LocalStorage: []pwcore.KeyValue{{Name: "w7h_iso_k", Value: "A"}}}},
	}
	cA, pA := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{StorageState: state, Permissions: []pwcore.Permission{"geolocation"}}, mainSrv.URL+"/context.html")
	m4WaitJSState(t, pA, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	var localA string
	if err := pA.EvalJS(ctx, "localStorage.getItem('w7h_iso_k') || ''", &localA); err != nil || localA != "A" {
		t.Fatalf("带 StorageState 的 Context localStorage=%q err=%v", localA, err)
	}
	m4WaitJSState(t, pA, "window.__contextProbe.refresh().then(function(s){return s.permission;})", "granted", 10*time.Second)
	_ = cA.Close(ctx)

	cB, pB := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, mainSrv.URL+"/context.html")
	m4WaitJSState(t, pB, "window.__contextProbe ? 'ready' : ''", "ready", 15*time.Second)
	var localB, cookieB string
	_ = pB.EvalJS(ctx, "localStorage.getItem('w7h_iso_k') || ''", &localB)
	_ = pB.EvalJS(ctx, "document.cookie", &cookieB)
	if localB != "" || strings.Contains(cookieB, "w7h_iso_sid") {
		t.Fatalf("独立 Context 泄漏 Cookie/localStorage：local=%q cookie=%q", localB, cookieB)
	}
	m4WaitJSState(t, pB, "window.__contextProbe.refresh().then(function(s){return s.permission;})", "prompt", 10*time.Second)
	_ = cB.Close(ctx)
}
