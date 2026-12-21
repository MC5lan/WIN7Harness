package core

import (
	"math"
	"testing"
)

func TestDevicePresets(t *testing.T) {
	presets := DevicePresets()
	if len(presets) != 3 {
		t.Fatalf("内置设备预设数=%d，期望 3", len(presets))
	}
	names := map[string]bool{}
	for _, d := range presets {
		names[d.Name] = true
		if d.UserAgent == "" || d.AcceptLanguage == "" || d.Platform == "" {
			t.Fatalf("预设 %s 字段不完整：%+v", d.Name, d)
		}
		if _, err := NormalizeViewport(&d.Viewport); err != nil {
			t.Fatalf("预设 %s viewport 非法：%v", d.Name, err)
		}
		if err := ValidateEmulationText("ua", d.UserAgent); err != nil {
			t.Fatalf("预设 %s UA 非法：%v", d.Name, err)
		}
	}
	for _, want := range []string{"iphone-13", "pixel-5", "win7-small"} {
		if !names[want] {
			t.Fatalf("缺少预设 %s：%v", want, names)
		}
	}
	cases := map[string]string{
		"iphone-13": "iphone-13",
		"IPHONE_13": "iphone-13",
		"iPhone 13": "iphone-13",
		"android":   "pixel-5",
		"pixel5":    "pixel-5",
		"win7":      "win7-small",
	}
	for raw, want := range cases {
		got, ok := LookupDevicePreset(raw)
		if !ok || got.Name != want {
			t.Fatalf("LookupDevicePreset(%q)=%q,%v，期望 %q", raw, got.Name, ok, want)
		}
	}
	if _, ok := LookupDevicePreset("unknown-device"); ok {
		t.Fatal("未知设备应返回 ok=false")
	}
	// Apply 不共享 Viewport 指针，且保留其他选项。
	base := ContextOptions{Locale: "zh-CN", Permissions: []Permission{"geolocation"}}
	d, _ := LookupDevicePreset("iphone-13")
	opt := d.Apply(base)
	if opt.Viewport == &d.Viewport || opt.Viewport.Width != 390 || opt.Viewport.Height != 844 || opt.Viewport.DeviceScaleFactor != 3 ||
		!opt.Viewport.Mobile || !opt.Viewport.HasTouch || opt.Locale != "zh-CN" || len(opt.Permissions) != 1 {
		t.Fatalf("Apply 结果异常：%+v", opt)
	}
	opt.Viewport.Width = 1
	if d.Viewport.Width != 390 {
		t.Fatal("Apply 不应修改预设原值")
	}
}

func TestEmulationValidators(t *testing.T) {
	if vp, err := NormalizeViewport(&Viewport{Width: 400, Height: 300}); err != nil || vp.DeviceScaleFactor != 1 {
		t.Fatalf("DPR 0 应默认 1：%+v err=%v", vp, err)
	}
	if vp, err := NormalizeViewport(nil); err != nil || vp != nil {
		t.Fatalf("nil viewport 应合法：%+v err=%v", vp, err)
	}
	badVP := []*Viewport{
		{Width: 0, Height: 300},
		{Width: 400, Height: 0},
		{Width: 20000, Height: 300},
		{Width: 400, Height: 300, DeviceScaleFactor: -1},
		{Width: 400, Height: 300, DeviceScaleFactor: math.NaN()},
		{Width: 400, Height: 300, DeviceScaleFactor: math.Inf(1)},
		{Width: 400, Height: 300, DeviceScaleFactor: 101},
	}
	for i, vp := range badVP {
		if _, err := NormalizeViewport(vp); err == nil {
			t.Fatalf("非法 viewport #%d 应报错：%+v", i, vp)
		}
	}

	if err := ValidateGeolocation(nil); err != nil {
		t.Fatalf("nil geo 应合法：%v", err)
	}
	if err := ValidateGeolocation(&Geolocation{Latitude: -90, Longitude: 180, Accuracy: 0}); err != nil {
		t.Fatalf("边界 geo 应合法：%v", err)
	}
	for i, g := range []*Geolocation{
		{Latitude: 90.1}, {Latitude: -90.1}, {Longitude: 180.1}, {Longitude: -180.1},
		{Latitude: math.NaN()}, {Longitude: math.Inf(1)}, {Accuracy: -1}, {Accuracy: math.NaN()},
	} {
		if err := ValidateGeolocation(g); err == nil {
			t.Fatalf("非法 geo #%d 应报错：%+v", i, g)
		}
	}

	if v, err := NormalizeColorScheme(" DARK "); err != nil || v != "dark" {
		t.Fatalf("colorScheme 归一异常：%q %v", v, err)
	}
	if _, err := NormalizeColorScheme("blue"); err == nil {
		t.Fatal("非法 colorScheme 应报错")
	}
	if v, err := NormalizeReducedMotion("REDUCE"); err != nil || v != "reduce" {
		t.Fatalf("reducedMotion 归一异常：%q %v", v, err)
	}
	if _, err := NormalizeReducedMotion("sometimes"); err == nil {
		t.Fatal("非法 reducedMotion 应报错")
	}
	for _, ok := range []float64{0, 1, 4, 100} {
		if err := ValidateCPUThrottlingRate(ok); err != nil {
			t.Fatalf("CPU rate %v 应合法：%v", ok, err)
		}
	}
	for _, bad := range []float64{-1, 0.5, 100.1, math.NaN(), math.Inf(1)} {
		if err := ValidateCPUThrottlingRate(bad); err == nil {
			t.Fatalf("CPU rate %v 应拒绝", bad)
		}
	}
	for _, ok := range []string{"", "zh-CN", "en", "zh-Hans-CN", "en_US"} {
		if err := ValidateLocale(ok); err != nil {
			t.Fatalf("locale %q 应合法：%v", ok, err)
		}
	}
	for _, bad := range []string{"zh CN", "z", "zh-CN/evil", "12-CN", "zh-CN-"} {
		if err := ValidateLocale(bad); err == nil {
			t.Fatalf("locale %q 应拒绝", bad)
		}
	}
	for _, ok := range []string{"", "UTC", "Asia/Shanghai"} {
		if err := ValidateTimezoneID(ok); err != nil {
			t.Fatalf("timezone %q 应合法：%v", ok, err)
		}
	}
	for _, bad := range []string{"Asia/Nowhere", "UTC+8", "bad zone"} {
		if err := ValidateTimezoneID(bad); err == nil {
			t.Fatalf("timezone %q 应拒绝", bad)
		}
	}
	for _, name := range []string{"userAgent", "acceptLanguage", "platform"} {
		if err := ValidateEmulationText(name, "ok"); err != nil {
			t.Fatalf("%s 普通文本应合法：%v", name, err)
		}
		if err := ValidateEmulationText(name, "bad\r\nvalue"); err == nil {
			t.Fatalf("%s 含换行应拒绝", name)
		}
	}
}
