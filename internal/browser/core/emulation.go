package core

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	_ "time/tzdata"
)

// EmulationController 是 Context 级运行时仿真的可选扩展接口（SPEC-061，M5-07..M5-10）。
type EmulationController interface {
	SetViewport(ctx context.Context, viewport *Viewport) error
	SetUserAgent(ctx context.Context, userAgent, acceptLanguage, platform string) error
	SetGeolocation(ctx context.Context, geo *Geolocation) error
	SetTimezone(ctx context.Context, timezoneID string) error
	SetLocale(ctx context.Context, locale string) error
	SetEmulatedMedia(ctx context.Context, colorScheme, reducedMotion string) error
	SetCPUThrottlingRate(ctx context.Context, rate float64) error
}

// NormalizeViewport 校验并规范化 viewport（DPR 0 归一为 1）。
func NormalizeViewport(vp *Viewport) (*Viewport, error) {
	if vp == nil {
		return nil, nil
	}
	if vp.Width <= 0 || vp.Width > 16384 || vp.Height <= 0 || vp.Height > 16384 {
		return nil, fmt.Errorf("viewport 宽高必须在 1..16384 之间")
	}
	dpr := vp.DeviceScaleFactor
	if dpr == 0 {
		dpr = 1
	}
	if math.IsNaN(dpr) || math.IsInf(dpr, 0) || dpr < 0 || dpr > 100 {
		return nil, fmt.Errorf("viewport deviceScaleFactor 必须为 0 或 (0,100] 内的有限数")
	}
	out := *vp
	out.DeviceScaleFactor = dpr
	return &out, nil
}

// ValidateGeolocation 校验地理位置参数；nil 表示未设置。
func ValidateGeolocation(geo *Geolocation) error {
	if geo == nil {
		return nil
	}
	if math.IsNaN(geo.Latitude) || math.IsInf(geo.Latitude, 0) || geo.Latitude < -90 || geo.Latitude > 90 {
		return fmt.Errorf("geolocation latitude 必须在 -90..90 之间")
	}
	if math.IsNaN(geo.Longitude) || math.IsInf(geo.Longitude, 0) || geo.Longitude < -180 || geo.Longitude > 180 {
		return fmt.Errorf("geolocation longitude 必须在 -180..180 之间")
	}
	if math.IsNaN(geo.Accuracy) || math.IsInf(geo.Accuracy, 0) || geo.Accuracy < 0 {
		return fmt.Errorf("geolocation accuracy 不能为负数或非有限数")
	}
	return nil
}

// NormalizeColorScheme 校验颜色方案（空/light/dark）。
func NormalizeColorScheme(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "light", "dark":
		return s, nil
	default:
		return "", fmt.Errorf("colorScheme 仅支持 light/dark，实际 %q", raw)
	}
}

// NormalizeReducedMotion 校验减少动画选项（空/reduce/no-preference）。
func NormalizeReducedMotion(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "reduce", "no-preference":
		return s, nil
	default:
		return "", fmt.Errorf("reducedMotion 仅支持 reduce/no-preference，实际 %q", raw)
	}
}

// ValidateCPUThrottlingRate 校验 CPU 降速倍率（0 表示不设置，>=1 且 <=100 生效）。
func ValidateCPUThrottlingRate(rate float64) error {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 100 {
		return fmt.Errorf("cpuThrottlingRate 必须在 0..100 之间且为有限数")
	}
	if rate > 0 && rate < 1 {
		return fmt.Errorf("cpuThrottlingRate 必须为 0 或 >=1")
	}
	return nil
}

// ValidateLocale 校验 BCP47 风格的 locale（空串表示默认，不使用空白/路径字符）。
func ValidateLocale(locale string) error {
	if locale == "" {
		return nil
	}
	if len(locale) > 35 || strings.ContainsAny(locale, " \t\r\n/\\") {
		return fmt.Errorf("locale 格式非法：%q", locale)
	}
	normalized := strings.ReplaceAll(locale, "_", "-")
	parts := strings.Split(normalized, "-")
	if len(parts) == 0 {
		return fmt.Errorf("locale 格式非法：%q", locale)
	}
	for i, part := range parts {
		if len(part) < 1 || len(part) > 8 {
			return fmt.Errorf("locale 段长度非法：%q", locale)
		}
		for _, r := range part {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')) {
				return fmt.Errorf("locale 含非法字符：%q", locale)
			}
		}
	}
	if len(parts[0]) < 2 || len(parts[0]) > 3 {
		return fmt.Errorf("locale 主语言应为 2..3 个字母：%q", locale)
	}
	return nil
}

// ValidateTimezoneID 校验 IANA 时区名（空串表示默认）。
func ValidateTimezoneID(timezoneID string) error {
	if timezoneID == "" {
		return nil
	}
	if strings.ContainsAny(timezoneID, " \t\r\n") {
		return fmt.Errorf("timezoneID 不能包含空白：%q", timezoneID)
	}
	if _, err := time.LoadLocation(timezoneID); err != nil {
		return fmt.Errorf("未知 timezoneID %q", timezoneID)
	}
	return nil
}

func validateHeaderSafeText(name, value string) error {
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("%s 不能包含换行或空字符", name)
	}
	return nil
}

// ValidateEmulationText 校验 UserAgent/AcceptLanguage/Platform 文本参数。
func ValidateEmulationText(name, value string) error {
	return validateHeaderSafeText(name, value)
}

// DevicePreset 是内置设备预设（SPEC-061，M5-12）。
type DevicePreset struct {
	Name           string   `json:"name"`
	UserAgent      string   `json:"userAgent"`
	AcceptLanguage string   `json:"acceptLanguage"`
	Platform       string   `json:"platform"`
	Viewport       Viewport `json:"viewport"`
}

// Apply 把预设字段写入 ContextOptions 副本（覆盖对应仿真字段）。
func (d DevicePreset) Apply(opt ContextOptions) ContextOptions {
	vp := d.Viewport
	opt.Viewport = &vp
	opt.UserAgent = d.UserAgent
	opt.AcceptLanguage = d.AcceptLanguage
	opt.Platform = d.Platform
	return opt
}

var devicePresets = []DevicePreset{
	{
		Name:           "iphone-13",
		UserAgent:      "Mozilla/5.0 (iPhone; CPU iPhone OS 16_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.0 Mobile/15E148 Safari/604.1",
		AcceptLanguage: "en-US,en;q=0.9",
		Platform:       "iPhone",
		Viewport:       Viewport{Width: 390, Height: 844, DeviceScaleFactor: 3, Mobile: true, HasTouch: true},
	},
	{
		Name:           "pixel-5",
		UserAgent:      "Mozilla/5.0 (Linux; Android 13; Pixel 5) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/109.0.0.0 Mobile Safari/537.36",
		AcceptLanguage: "en-US,en;q=0.9",
		Platform:       "Linux armv8l",
		Viewport:       Viewport{Width: 393, Height: 851, DeviceScaleFactor: 2.75, Mobile: true, HasTouch: true},
	},
	{
		Name:           "win7-small",
		UserAgent:      "Mozilla/5.0 (Windows NT 6.1; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/109.0.0.0 Safari/537.36",
		AcceptLanguage: "zh-CN,zh;q=0.9,en;q=0.8",
		Platform:       "Win32",
		Viewport:       Viewport{Width: 1024, Height: 768, DeviceScaleFactor: 1, Mobile: false, HasTouch: false},
	},
}

// DevicePresets 返回内置设备预设副本（每次调用独立拷贝）。
func DevicePresets() []DevicePreset {
	out := make([]DevicePreset, len(devicePresets))
	copy(out, devicePresets)
	return out
}

// LookupDevicePreset 按名称查找设备预设（大小写不敏感，支持少量别名）。
func LookupDevicePreset(name string) (DevicePreset, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	key = strings.ReplaceAll(key, "_", "-")
	key = strings.Join(strings.Fields(key), "-")
	switch key {
	case "iphone", "iphone13", "iphone-13":
		key = "iphone-13"
	case "pixel", "pixel5", "pixel-5", "android":
		key = "pixel-5"
	case "win7", "win7-small", "small-win7":
		key = "win7-small"
	}
	for _, d := range devicePresets {
		if d.Name == key {
			return d, true
		}
	}
	return DevicePreset{}, false
}
