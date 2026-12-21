package page

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

// SPEC-058 AC-2：未声明 CapabilitiesM5 时所有 M5 ContextOptions 字段 fail closed。
func TestM5ContextOptionCapabilityGate(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	geo := &core.Geolocation{Latitude: 31.2, Longitude: 121.4}
	cases := []struct {
		name string
		opt  core.ContextOptions
	}{
		{"StorageState", core.ContextOptions{StorageState: &core.StorageState{Cookies: []core.Cookie{{Name: "sid", Value: "x"}}}}},
		{"Viewport", core.ContextOptions{Viewport: &core.Viewport{Width: 1280, Height: 800}}},
		{"Permissions", core.ContextOptions{Permissions: []core.Permission{"geolocation"}}},
		{"Locale", core.ContextOptions{Locale: "zh-CN"}},
		{"TimezoneID", core.ContextOptions{TimezoneID: "Asia/Shanghai"}},
		{"UserAgent", core.ContextOptions{UserAgent: "ua"}},
		{"AcceptLanguage", core.ContextOptions{AcceptLanguage: "zh-CN"}},
		{"Platform", core.ContextOptions{Platform: "Win32"}},
		{"Geolocation", core.ContextOptions{Geolocation: geo}},
		{"ColorScheme", core.ContextOptions{ColorScheme: "dark"}},
		{"ReducedMotion", core.ContextOptions{ReducedMotion: "reduce"}},
		{"CPUThrottlingRate", core.ContextOptions{CPUThrottlingRate: 4}},
	}
	for _, tc := range cases {
		_, err := e.NewContext(ctx, tc.opt)
		if !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("%s 应返回 unsupported_capability，实际 %v", tc.name, err)
		}
		if !strings.Contains(err.Error(), tc.name) {
			t.Fatalf("%s 错误信息应点名字段，实际 %v", tc.name, err)
		}
	}
	if got := len(e.Contexts()); got != 0 {
		t.Fatalf("能力门禁拒绝后不应留下 Context：%d", got)
	}
	if got := len(tr.browserSnapshot()); got != 0 {
		t.Fatalf("能力门禁拒绝不应有 browser-level CDP 调用：%+v", tr.browserSnapshot())
	}
}

// SPEC-058 AC-2：声明 M5 能力后默认 Context 接受并原样保留新字段（业务应用由后续票实现）。
func TestM5ContextOptionsAcceptedWhenCapable(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	opt := core.ContextOptions{
		Viewport:          &core.Viewport{Width: 400, Height: 300, DeviceScaleFactor: 2, Mobile: true, HasTouch: true},
		Locale:            "zh-CN",
		TimezoneID:        "Asia/Shanghai",
		UserAgent:         "M5Test/1.0",
		AcceptLanguage:    "zh-CN,zh;q=0.9",
		Platform:          "Win32",
		Geolocation:       &core.Geolocation{Latitude: 31.23, Longitude: 121.47, Accuracy: 10},
		ColorScheme:       "dark",
		ReducedMotion:     "reduce",
		CPUThrottlingRate: 4,
	}
	raw, err := e.NewContext(context.Background(), opt)
	if err != nil {
		t.Fatalf("NewContext(M5 capable): %v", err)
	}
	if got := raw.Options(); !reflect.DeepEqual(got, opt) {
		t.Fatalf("Options() 未原样返回 M5 字段：%+v", got)
	}
}

// SPEC-058 AC-4：BrowserCaller 透传 browser-level 调用；缺失时 fail closed。
func TestBrowserCallerDispatch(t *testing.T) {
	e, tr, _ := m5NewContextEngine(t, core.EngineOptions{})
	var gotMethod string
	var gotParams map[string]interface{}
	tr.setBrowserHook(func(method string, params map[string]interface{}, out interface{}) (bool, error) {
		gotMethod, gotParams = method, params
		return true, m5JSON(out, map[string]interface{}{"cookies": []map[string]interface{}{{"name": "sid"}}})
	})
	var out struct {
		Cookies []map[string]interface{} `json:"cookies"`
	}
	params := map[string]interface{}{"browserContextId": "ctx-1"}
	if err := e.callBrowser(context.Background(), "Storage.getCookies", params, &out); err != nil {
		t.Fatalf("callBrowser: %v", err)
	}
	if gotMethod != "Storage.getCookies" || gotParams["browserContextId"] != "ctx-1" {
		t.Fatalf("browser 调用参数异常：method=%q params=%+v", gotMethod, gotParams)
	}
	if len(out.Cookies) != 1 || out.Cookies[0]["name"] != "sid" {
		t.Fatalf("browser 调用 out 未填充：%+v", out.Cookies)
	}
	if calls := tr.browserSnapshot(); len(calls) != 1 || calls[0].Method != "Storage.getCookies" {
		t.Fatalf("browserCalls 记录异常：%+v", calls)
	}

	boom := errors.New("cdp browser boom")
	tr.setBrowserErr("Browser.resetPermissions", boom)
	if err := e.callBrowser(context.Background(), "Browser.resetPermissions", map[string]interface{}{}, nil); !errors.Is(err, boom) {
		t.Fatalf("browser 错误应透传，实际 %v", err)
	}

	// 未实现 BrowserCaller 的传输必须 fail closed，不静默成功。
	plain := newCtxEngine(core.EngineOptions{}, protoTransport{}, core.CapabilitiesM2|core.CapabilitiesM5)
	t.Cleanup(func() { _ = plain.Close(context.Background()) })
	err := plain.callBrowser(context.Background(), "Storage.getCookies", nil, nil)
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 BrowserCaller 应返回 unsupported_capability，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "BrowserCaller") {
		t.Fatalf("错误应说明 BrowserCaller：%v", err)
	}
}
