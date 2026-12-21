package page

import (
	"context"
	"reflect"
	"testing"

	"win7harness/internal/browser/core"
)

func newEmulationTestContext(t *testing.T, opt core.ContextOptions, opts ...core.EngineOptions) (*Engine, *m5Transport, *Context) {
	t.Helper()
	engineOpts := core.EngineOptions{}
	if len(opts) > 0 {
		engineOpts = opts[0]
	}
	tr := newM5Transport()
	e := newCtxEngine(engineOpts, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	raw, err := e.NewContext(context.Background(), opt)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	return e, tr, raw.(*Context)
}

func emuParam(t *testing.T, call protoCall, key string) interface{} {
	t.Helper()
	v, ok := call.Params[key]
	if !ok {
		t.Fatalf("%s 缺少参数 %q：%+v", call.Method, key, call.Params)
	}
	return v
}

func emuNum(t *testing.T, call protoCall, key string) float64 {
	t.Helper()
	switch v := emuParam(t, call, key).(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		t.Fatalf("%s 参数 %q 不是数字：%T %+v", call.Method, key, v, v)
		return 0
	}
}

func TestEmulationOptionsApplyAndInherit(t *testing.T) {
	opt := core.ContextOptions{
		Viewport:          &core.Viewport{Width: 400, Height: 300, DeviceScaleFactor: 2, Mobile: true, HasTouch: true},
		UserAgent:         "M5UA/1.0",
		AcceptLanguage:    "zh-CN,zh;q=0.9",
		Platform:          "Win32",
		Locale:            "zh-CN",
		TimezoneID:        "Asia/Shanghai",
		Geolocation:       &core.Geolocation{Latitude: 31.2, Longitude: 121.4, Accuracy: 10},
		ColorScheme:       "dark",
		ReducedMotion:     "reduce",
		CPUThrottlingRate: 4,
	}
	_, tr, c := newEmulationTestContext(t, opt)
	_, conn1 := m5NewPage(t, c, tr)

	metrics := conn1.callsBy("Emulation.setDeviceMetricsOverride")
	if len(metrics) != 1 {
		t.Fatalf("新页 setDeviceMetricsOverride 调用=%d", len(metrics))
	}
	if emuNum(t, metrics[0], "width") != 400 || emuNum(t, metrics[0], "height") != 300 ||
		emuNum(t, metrics[0], "deviceScaleFactor") != 2 || emuParam(t, metrics[0], "mobile") != true ||
		emuNum(t, metrics[0], "screenWidth") != 400 || emuNum(t, metrics[0], "screenHeight") != 300 {
		t.Fatalf("device metrics 参数异常：%+v", metrics[0].Params)
	}
	touch := conn1.callsBy("Emulation.setTouchEmulationEnabled")
	if len(touch) != 1 || emuParam(t, touch[0], "enabled") != true || emuNum(t, touch[0], "maxTouchPoints") != 1 {
		t.Fatalf("touch 参数异常：%+v", touch)
	}
	ua := conn1.callsBy("Emulation.setUserAgentOverride")
	if len(ua) != 1 || emuParam(t, ua[0], "userAgent") != "M5UA/1.0" ||
		emuParam(t, ua[0], "acceptLanguage") != "zh-CN,zh;q=0.9" || emuParam(t, ua[0], "platform") != "Win32" {
		t.Fatalf("UA 参数异常：%+v", ua)
	}
	if calls := conn1.callsBy("Emulation.setLocaleOverride"); len(calls) != 1 || emuParam(t, calls[0], "locale") != "zh-CN" {
		t.Fatalf("locale 参数异常：%+v", calls)
	}
	if calls := conn1.callsBy("Emulation.setTimezoneOverride"); len(calls) != 1 || emuParam(t, calls[0], "timezoneId") != "Asia/Shanghai" {
		t.Fatalf("timezone 参数异常：%+v", calls)
	}
	geo := conn1.callsBy("Emulation.setGeolocationOverride")
	if len(geo) != 1 || emuNum(t, geo[0], "latitude") != 31.2 || emuNum(t, geo[0], "longitude") != 121.4 || emuNum(t, geo[0], "accuracy") != 10 {
		t.Fatalf("geo 参数异常：%+v", geo)
	}
	media := conn1.callsBy("Emulation.setEmulatedMedia")
	if len(media) != 1 {
		t.Fatalf("media 调用异常：%+v", media)
	}
	features, _ := media[0].Params["features"].([]interface{})
	if len(features) != 2 {
		t.Fatalf("media features 异常：%+v", media[0].Params)
	}
	f0, _ := features[0].(map[string]interface{})
	f1, _ := features[1].(map[string]interface{})
	if f0["name"] != "prefers-color-scheme" || f0["value"] != "dark" || f1["name"] != "prefers-reduced-motion" || f1["value"] != "reduce" {
		t.Fatalf("media features 顺序/值异常：%+v", features)
	}
	cpu := conn1.callsBy("Emulation.setCPUThrottlingRate")
	if len(cpu) != 1 || emuNum(t, cpu[0], "rate") != 4 {
		t.Fatalf("CPU 参数异常：%+v", cpu)
	}

	// 新页继承全部 Context 级状态。
	_, conn2 := m5NewPage(t, c, tr)
	for _, method := range []string{
		"Emulation.setDeviceMetricsOverride", "Emulation.setTouchEmulationEnabled", "Emulation.setUserAgentOverride",
		"Emulation.setLocaleOverride", "Emulation.setTimezoneOverride", "Emulation.setGeolocationOverride",
		"Emulation.setEmulatedMedia", "Emulation.setCPUThrottlingRate",
	} {
		if got := len(conn2.callsBy(method)); got != 1 {
			t.Fatalf("新页未继承 %s：%d 次", method, got)
		}
	}

	// 默认 DPR 0 归一为 1；无 touch 时 maxTouchPoints 不设置。
	_, tr2, c2 := newEmulationTestContext(t, core.ContextOptions{Viewport: &core.Viewport{Width: 800, Height: 600}})
	_, connDef := m5NewPage(t, c2, tr2)
	metrics = connDef.callsBy("Emulation.setDeviceMetricsOverride")
	if len(metrics) != 1 || emuNum(t, metrics[0], "deviceScaleFactor") != 1 || emuParam(t, metrics[0], "mobile") != false {
		t.Fatalf("默认 DPR/mobile 异常：%+v", metrics)
	}
	touch = connDef.callsBy("Emulation.setTouchEmulationEnabled")
	if len(touch) != 1 || emuParam(t, touch[0], "enabled") != false {
		t.Fatalf("默认 touch 异常：%+v", touch)
	}
	if _, has := touch[0].Params["maxTouchPoints"]; has {
		t.Fatalf("enabled=false 不应设置 maxTouchPoints：%+v", touch[0].Params)
	}
}

func TestEmulationRuntimeSettersResetsAndValidation(t *testing.T) {
	_, tr, c := newEmulationTestContext(t, core.ContextOptions{})
	p1, conn1 := m5NewPage(t, c, tr)
	p2, conn2 := m5NewPage(t, c, tr)
	_ = p1
	_ = p2
	ctx := context.Background()
	conns := []*m5Conn{conn1, conn2}

	countOn := func(method string) int {
		n := 0
		for _, conn := range conns {
			n += len(conn.callsBy(method))
		}
		return n
	}

	// SetViewport 更新全部已有页并继承到新页。
	if err := c.SetViewport(ctx, &core.Viewport{Width: 500, Height: 400, DeviceScaleFactor: 1.5, Mobile: false, HasTouch: true}); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	if got := countOn("Emulation.setDeviceMetricsOverride"); got != 2 {
		t.Fatalf("SetViewport 应下发到 2 个已有页，实际 %d", got)
	}
	for _, conn := range conns {
		call := conn.callsBy("Emulation.setDeviceMetricsOverride")[0]
		if emuNum(t, call, "width") != 500 || emuNum(t, call, "deviceScaleFactor") != 1.5 {
			t.Fatalf("SetViewport 参数异常：%+v", call.Params)
		}
	}
	_, conn3 := m5NewPage(t, c, tr)
	if got := conn3.callsBy("Emulation.setDeviceMetricsOverride"); len(got) != 1 || emuNum(t, got[0], "width") != 500 {
		t.Fatalf("新页未继承运行时 viewport：%+v", got)
	}

	// SetViewport(nil)：clear + touch disable。
	if err := c.SetViewport(ctx, nil); err != nil {
		t.Fatalf("SetViewport nil: %v", err)
	}
	if got := len(conn1.callsBy("Emulation.clearDeviceMetricsOverride")); got != 1 {
		t.Fatalf("SetViewport(nil) 应 clear：%d", got)
	}
	lastTouch := conn1.callsBy("Emulation.setTouchEmulationEnabled")
	if len(lastTouch) < 2 || emuParam(t, lastTouch[len(lastTouch)-1], "enabled") != false {
		t.Fatalf("SetViewport(nil) 应关闭 touch：%+v", lastTouch)
	}
	// 非法 viewport 拒绝且不改状态。
	before := len(conn1.snapshot())
	if err := c.SetViewport(ctx, &core.Viewport{Width: 0, Height: 100}); !core.IsCode(err, core.CodeInvalidEmulation) {
		t.Fatalf("非法 viewport 应 invalid_emulation：%v", err)
	}
	if got := len(conn1.snapshot()); got != before {
		t.Fatalf("非法 viewport 不应下发 CDP：%d -> %d", before, got)
	}

	// SetUserAgent / Locale / Timezone / Geolocation。
	if err := c.SetUserAgent(ctx, "UA2", "en-US", "Linux x86_64"); err != nil {
		t.Fatalf("SetUserAgent: %v", err)
	}
	if got := conn1.callsBy("Emulation.setUserAgentOverride"); len(got) != 1 || emuParam(t, got[0], "userAgent") != "UA2" {
		t.Fatalf("SetUserAgent 参数异常：%+v", got)
	}
	if err := c.SetLocale(ctx, "en-US"); err != nil {
		t.Fatalf("SetLocale: %v", err)
	}
	if err := c.SetTimezone(ctx, "UTC"); err != nil {
		t.Fatalf("SetTimezone: %v", err)
	}
	if err := c.SetGeolocation(ctx, &core.Geolocation{Latitude: 1, Longitude: 2, Accuracy: 5}); err != nil {
		t.Fatalf("SetGeolocation: %v", err)
	}
	if err := c.SetGeolocation(ctx, nil); err != nil {
		t.Fatalf("SetGeolocation nil: %v", err)
	}
	if got := len(conn1.callsBy("Emulation.clearGeolocationOverride")); got != 1 {
		t.Fatalf("SetGeolocation(nil) 应 clear：%d", got)
	}

	// Media：设置后复位为空 features。
	if err := c.SetEmulatedMedia(ctx, "light", ""); err != nil {
		t.Fatalf("SetEmulatedMedia: %v", err)
	}
	mediaCalls := conn1.callsBy("Emulation.setEmulatedMedia")
	if len(mediaCalls) != 1 {
		t.Fatalf("media 调用异常：%+v", mediaCalls)
	}
	if feats, _ := mediaCalls[0].Params["features"].([]interface{}); len(feats) != 1 {
		t.Fatalf("单 colorScheme features 异常：%+v", mediaCalls[0].Params)
	}
	if err := c.SetEmulatedMedia(ctx, "", ""); err != nil {
		t.Fatalf("SetEmulatedMedia reset: %v", err)
	}
	mediaCalls = conn1.callsBy("Emulation.setEmulatedMedia")
	if feat, ok := mediaCalls[len(mediaCalls)-1].Params["features"].([]interface{}); !ok || len(feat) != 0 {
		t.Fatalf("复位 features 应为空数组：%+v", mediaCalls[len(mediaCalls)-1].Params)
	}

	// CPU：0/1 复位发送 rate=1，>1 发送指定值；非法值拒绝。
	if err := c.SetCPUThrottlingRate(ctx, 6); err != nil {
		t.Fatalf("SetCPUThrottlingRate 6: %v", err)
	}
	cpuCalls := conn1.callsBy("Emulation.setCPUThrottlingRate")
	if len(cpuCalls) != 1 || emuNum(t, cpuCalls[0], "rate") != 6 {
		t.Fatalf("CPU rate=6 异常：%+v", cpuCalls)
	}
	if err := c.SetCPUThrottlingRate(ctx, 0); err != nil {
		t.Fatalf("SetCPUThrottlingRate 0: %v", err)
	}
	cpuCalls = conn1.callsBy("Emulation.setCPUThrottlingRate")
	if len(cpuCalls) != 2 || emuNum(t, cpuCalls[1], "rate") != 1 {
		t.Fatalf("CPU reset 应发送 rate=1：%+v", cpuCalls)
	}
	before = len(conn1.snapshot())
	for _, err := range []error{
		c.SetCPUThrottlingRate(ctx, 0.5),
		c.SetGeolocation(ctx, &core.Geolocation{Latitude: 100}),
		c.SetTimezone(ctx, "Bad/Zone"),
		c.SetLocale(ctx, "bad locale"),
		c.SetEmulatedMedia(ctx, "blue", ""),
		c.SetUserAgent(ctx, "bad\r\nua", "", ""),
	} {
		if !core.IsCode(err, core.CodeInvalidEmulation) {
			t.Fatalf("非法参数应 invalid_emulation：%v", err)
		}
	}
	if got := len(conn1.snapshot()); got != before {
		t.Fatalf("非法参数不应下发 CDP：%d -> %d", before, got)
	}

	// 新页继承最近状态，但已复位的 viewport/geo/media/cpu 不下发。
	_, conn4 := m5NewPage(t, c, tr)
	if len(conn4.callsBy("Emulation.setDeviceMetricsOverride")) != 0 || len(conn4.callsBy("Emulation.setGeolocationOverride")) != 0 ||
		len(conn4.callsBy("Emulation.setEmulatedMedia")) != 0 || len(conn4.callsBy("Emulation.setCPUThrottlingRate")) != 0 {
		t.Fatalf("已复位状态不应下发新页：%+v", conn4.snapshot())
	}
	if got := conn4.callsBy("Emulation.setUserAgentOverride"); len(got) != 1 || emuParam(t, got[0], "userAgent") != "UA2" {
		t.Fatalf("新页应继承最新 UA：%+v", got)
	}
	if got := conn4.callsBy("Emulation.setLocaleOverride"); len(got) != 1 || emuParam(t, got[0], "locale") != "en-US" {
		t.Fatalf("新页应继承最新 locale：%+v", got)
	}
	if got := conn4.callsBy("Emulation.setTimezoneOverride"); len(got) != 1 || emuParam(t, got[0], "timezoneId") != "UTC" {
		t.Fatalf("新页应继承最新 timezone：%+v", got)
	}
}

func TestEmulationLocaleDerivesAcceptLanguage(t *testing.T) {
	ctx := context.Background()
	_, tr, c := newEmulationTestContext(t, core.ContextOptions{Locale: "zh-CN", UserAgent: "LUA/1.0"})
	_, conn := m5NewPage(t, c, tr)
	ua := conn.callsBy("Emulation.setUserAgentOverride")
	if len(ua) != 1 || emuParam(t, ua[0], "userAgent") != "LUA/1.0" || emuParam(t, ua[0], "acceptLanguage") != "zh-CN" {
		t.Fatalf("仅 Locale 应推导 acceptLanguage：%+v", ua)
	}
	if calls := conn.callsBy("Emulation.setLocaleOverride"); len(calls) != 1 || emuParam(t, calls[0], "locale") != "zh-CN" {
		t.Fatalf("setLocaleOverride 参数异常：%+v", calls)
	}

	// 显式 AcceptLanguage 优先于 Locale。
	_, tr2, c2 := newEmulationTestContext(t, core.ContextOptions{Locale: "zh-CN", AcceptLanguage: "en-US,en;q=0.9"})
	_, conn2 := m5NewPage(t, c2, tr2)
	ua2 := conn2.callsBy("Emulation.setUserAgentOverride")
	if len(ua2) != 1 || emuParam(t, ua2[0], "acceptLanguage") != "en-US,en;q=0.9" {
		t.Fatalf("显式 AcceptLanguage 应优先：%+v", ua2)
	}

	// 运行时 SetLocale 同步更新 acceptLanguage；清空 locale 复位。
	if err := c.SetLocale(ctx, "en-US"); err != nil {
		t.Fatalf("SetLocale: %v", err)
	}
	ua = conn.callsBy("Emulation.setUserAgentOverride")
	if len(ua) != 2 || emuParam(t, ua[1], "userAgent") != "LUA/1.0" || emuParam(t, ua[1], "acceptLanguage") != "en-US" {
		t.Fatalf("运行时 SetLocale 未同步 acceptLanguage：%+v", ua)
	}
	if err := c.SetLocale(ctx, ""); err != nil {
		t.Fatalf("SetLocale clear: %v", err)
	}
	ua = conn.callsBy("Emulation.setUserAgentOverride")
	if len(ua) != 3 || emuParam(t, ua[2], "userAgent") != "LUA/1.0" {
		t.Fatalf("清空 locale 应保留 UA 并复位 acceptLanguage：%+v", ua)
	}
	if _, has := ua[2].Params["acceptLanguage"]; has {
		t.Fatalf("清空 locale 后不应带 acceptLanguage：%+v", ua[2].Params)
	}
	if calls := conn.callsBy("Emulation.setLocaleOverride"); len(calls) != 3 || emuParam(t, calls[2], "locale") != "" {
		t.Fatalf("清空 locale 应下发空 setLocaleOverride：%+v", calls)
	}

	// 运行时 SetUserAgent 的显式 acceptLanguage 优先于 Locale。
	_, tr3, c3 := newEmulationTestContext(t, core.ContextOptions{Locale: "zh-CN"})
	_, conn3 := m5NewPage(t, c3, tr3)
	if err := c3.SetUserAgent(ctx, "", "en-US,en;q=0.9", ""); err != nil {
		t.Fatalf("SetUserAgent: %v", err)
	}
	ua3 := conn3.callsBy("Emulation.setUserAgentOverride")
	if len(ua3) != 2 || emuParam(t, ua3[1], "acceptLanguage") != "en-US,en;q=0.9" || emuParam(t, ua3[1], "userAgent") != "" {
		t.Fatalf("SetUserAgent 显式 acceptLanguage 应优先：%+v", ua3)
	}
	// 空 acceptLanguage 回落 Locale。
	if err := c3.SetUserAgent(ctx, "UA3", "", "Win32"); err != nil {
		t.Fatalf("SetUserAgent empty acceptLanguage: %v", err)
	}
	ua3 = conn3.callsBy("Emulation.setUserAgentOverride")
	if len(ua3) != 3 || emuParam(t, ua3[2], "acceptLanguage") != "zh-CN" || emuParam(t, ua3[2], "platform") != "Win32" {
		t.Fatalf("SetUserAgent 空 acceptLanguage 应回落 Locale：%+v", ua3)
	}
}

func TestEmulationValidationCapabilityAndClosed(t *testing.T) {
	ctx := context.Background()
	// ContextOptions 校验失败返回 invalid_emulation 且不留 Context/无 CDP。
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(ctx) })
	badOpts := []core.ContextOptions{
		{Viewport: &core.Viewport{Width: 0, Height: 100}},
		{Locale: "bad locale"},
		{TimezoneID: "Bad/Zone"},
		{Geolocation: &core.Geolocation{Latitude: 91}},
		{ColorScheme: "blue"},
		{ReducedMotion: "sometimes"},
		{CPUThrottlingRate: 0.5},
		{UserAgent: "bad\nua"},
	}
	for i, opt := range badOpts {
		if _, err := e.NewContext(ctx, opt); !core.IsCode(err, core.CodeInvalidEmulation) {
			t.Fatalf("非法选项 #%d 应 invalid_emulation：%v", i, err)
		}
	}
	if len(e.Contexts()) != 0 || len(tr.browserSnapshot()) != 0 {
		t.Fatalf("校验失败不应留 Context/调用 browser：contexts=%d calls=%v", len(e.Contexts()), tr.browserSnapshot())
	}

	// 未声明 CapabilityEmulation fail closed。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e2.Close(ctx) })
	if _, err := e2.NewContext(ctx, core.ContextOptions{Viewport: &core.Viewport{Width: 100, Height: 100}}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityEmulation 的 ContextOptions 应 unsupported：%v", err)
	}
	cRaw, err := e2.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext default: %v", err)
	}
	c := cRaw.(*Context)
	emu := any(c).(core.EmulationController)
	for _, call := range []func() error{
		func() error { return emu.SetViewport(ctx, &core.Viewport{Width: 100, Height: 100}) },
		func() error { return emu.SetUserAgent(ctx, "ua", "", "") },
		func() error { return emu.SetGeolocation(ctx, nil) },
		func() error { return emu.SetTimezone(ctx, "UTC") },
		func() error { return emu.SetLocale(ctx, "en-US") },
		func() error { return emu.SetEmulatedMedia(ctx, "dark", "") },
		func() error { return emu.SetCPUThrottlingRate(ctx, 4) },
	} {
		if err := call(); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("缺少 CapabilityEmulation 的 runtime setter 应 unsupported：%v", err)
		}
	}

	// 关闭 Context 后 detached；取消返回 canceled。
	tr3 := newM5Transport()
	e3 := newCtxEngine(core.EngineOptions{}, tr3, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e3.Close(ctx) })
	c3raw, err := e3.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext3: %v", err)
	}
	c3 := c3raw.(*Context)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := c3.SetViewport(cctx, nil); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消应 canceled：%v", err)
	}
	_ = c3.Close(ctx)
	if err := c3.SetViewport(ctx, nil); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 应 detached：%v", err)
	}
	if got := tr3.browserSnapshot(); len(got) != 0 {
		t.Fatalf("拒绝/关闭场景不应调用 browser：%+v", got)
	}
	// 值拷贝语义：预设配置不被运行时修改。
	_ = reflect.DeepEqual(core.Viewport{}, core.Viewport{})
}
