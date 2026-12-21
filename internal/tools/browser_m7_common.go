package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/browser/redact"
	core "win7harness/internal/core"
)

// browserM7WriteGate 是 M7 写动作的统一权限闸门（SPEC-076，M7-10）：
// 只读模式直接拒绝；上层策略已确认（PreApproved）时不再二次弹窗；否则必须
// 有确认通道且用户同意。错误文案与旧 browser_act 只读拒绝保持一致口径。
func browserM7WriteGate(ctx *Context, bcfg core.BrowserConfig, desc string) error {
	if bcfg.Mode != "interactive" {
		return fmt.Errorf("当前浏览器处于只读抓取模式，已拦截写操作（%s）。如需执行，请在「设置 → 浏览器自动化」切换为交互模式", desc)
	}
	if ctx != nil && ctx.PreApproved {
		return nil
	}
	if ctx == nil || ctx.Confirm == nil {
		return fmt.Errorf("无人值守或无确认通道时拒绝网页/本地写操作（%s）", desc)
	}
	if !ctx.Confirm("确认浏览器写操作", "即将执行可能修改网页状态或写入本地文件的操作：\n"+desc+"\n\n是否继续？") {
		return fmt.Errorf("用户拒绝了浏览器写操作（%s）", desc)
	}
	return nil
}

// m7RequireWriteMode 先检查启用状态，再走只读/确认闸门；返回当前配置。
func m7RequireWriteMode(ctx *Context, desc string) (core.BrowserConfig, error) {
	bcfg := currentBrowserCfg()
	if !bcfg.Enabled {
		return bcfg, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if err := browserM7WriteGate(ctx, bcfg, desc); err != nil {
		return bcfg, err
	}
	return bcfg, nil
}

func m7ActivePage(ctx *Context) (*page.Page, string, core.BrowserConfig, error) {
	bcfg := currentBrowserCfg()
	if !bcfg.Enabled {
		return nil, "", bcfg, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	p, ctxID, err := browser.Default().M7ActivePage(baseContext(ctx), bcfg)
	if err != nil {
		return nil, "", bcfg, err
	}
	if p == nil {
		return nil, "", bcfg, fmt.Errorf("当前没有可用的活动页面")
	}
	return p, ctxID, bcfg, nil
}

func m7OwnerContext(p *page.Page) (*page.Context, error) {
	if p == nil {
		return nil, fmt.Errorf("页面未初始化")
	}
	c := p.OwnerContext()
	if c == nil {
		return nil, fmt.Errorf("当前页面没有所属 Context")
	}
	return c, nil
}

func m7PageTitle(p *page.Page) string {
	if p == nil {
		return ""
	}
	tctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	t, err := p.Title(tctx)
	if err != nil {
		return ""
	}
	return truncateRunes(runedFix(redact.Text(t)), 120)
}

func runedFix(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
}

func m7PageHeader(ctxID string, p *page.Page) string {
	if p == nil {
		return fmt.Sprintf("context_id=%s page_id=", ctxID)
	}
	return fmt.Sprintf("context_id=%s page_id=%s url=%s title=%q", ctxID, p.ID(), redact.URL(p.URL()), m7PageTitle(p))
}

func m7WrapErr(ctxID string, p *page.Page, err error) error {
	if err == nil {
		return nil
	}
	pid := ""
	if p != nil {
		pid = p.ID()
	}
	return fmt.Errorf("context_id=%s page_id=%s: %w", ctxID, pid, err)
}

func m7Timeout(args map[string]interface{}, defaultMS int) time.Duration {
	ms := GetInt(args, "timeout_ms", defaultMS)
	if ms <= 0 {
		ms = defaultMS
	}
	if ms > 120000 {
		ms = 120000
	}
	return time.Duration(ms) * time.Millisecond
}

func m7NthArg(args map[string]interface{}) (*int, error) {
	raw, ok := args["nth"]
	if !ok || raw == nil {
		return nil, nil
	}
	n, err := intFromAny(raw)
	if err != nil {
		return nil, fmt.Errorf("nth 必须是整数")
	}
	return &n, nil
}

func intFromAny(raw interface{}) (int, error) {
	switch v := raw.(type) {
	case float64:
		if math.Trunc(v) != v {
			return 0, fmt.Errorf("not integer")
		}
		return int(v), nil
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case json.Number:
		n, err := v.Int64()
		return int(n), err
	case string:
		return strconv.Atoi(strings.TrimSpace(v))
	default:
		return 0, fmt.Errorf("unsupported type %T", raw)
	}
}

func m7StringListArg(raw interface{}) ([]string, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, nil
		}
		return []string{v}, nil
	case []string:
		return append([]string(nil), v...), nil
	case []interface{}:
		out := make([]string, 0, len(v))
		for i, it := range v {
			s, ok := it.(string)
			if !ok {
				return nil, fmt.Errorf("第 %d 项必须是字符串", i+1)
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("必须是字符串或字符串数组")
	}
}

func m7StringMapArg(raw interface{}) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("必须是字符串键值对象")
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		switch x := v.(type) {
		case string:
			out[k] = x
		case float64:
			out[k] = strconv.FormatFloat(x, 'f', -1, 64)
		case bool:
			out[k] = strconv.FormatBool(x)
		default:
			return nil, fmt.Errorf("键 %q 的值必须是字符串/数值/布尔", k)
		}
	}
	return out, nil
}

func m7ContextOptionsFromArgs(args map[string]interface{}) (pwcore.ContextOptions, error) {
	opt := pwcore.ContextOptions{Isolated: GetBool(args, "isolated", true)}
	if raw, ok := args["viewport"]; ok && raw != nil {
		vm, ok := jsonObjectArg(raw)
		if !ok {
			return opt, fmt.Errorf("viewport 必须是对象 {width,height,device_scale_factor,mobile,has_touch}")
		}
		vp := &pwcore.Viewport{}
		width, hasW := numArg(vm, "width")
		height, hasH := numArg(vm, "height")
		if !hasW || !hasH {
			return opt, fmt.Errorf("viewport 需要 width 与 height")
		}
		vp.Width, vp.Height = int(width), int(height)
		if dpr, ok := numArg(vm, "device_scale_factor", "deviceScaleFactor"); ok {
			vp.DeviceScaleFactor = dpr
		}
		vp.Mobile = GetBool(vm, "mobile", false)
		vp.HasTouch = GetBool(vm, "has_touch", GetBool(vm, "hasTouch", false))
		norm, err := pwcore.NormalizeViewport(vp)
		if err != nil {
			return opt, fmt.Errorf("viewport 无效：%v", err)
		}
		opt.Viewport = norm
	}
	opt.Locale = firstNonEmptyString(Get(args, "locale"))
	if opt.Locale != "" {
		if err := pwcore.ValidateLocale(opt.Locale); err != nil {
			return opt, fmt.Errorf("locale 无效：%v", err)
		}
	}
	opt.TimezoneID = firstNonEmptyString(Get(args, "timezone"))
	if opt.TimezoneID != "" {
		if err := pwcore.ValidateTimezoneID(opt.TimezoneID); err != nil {
			return opt, fmt.Errorf("timezone 无效：%v", err)
		}
	}
	opt.UserAgent = Get(args, "user_agent")
	opt.AcceptLanguage = Get(args, "accept_language")
	opt.Platform = Get(args, "platform")
	for _, kv := range []struct{ n, v string }{
		{"user_agent", opt.UserAgent}, {"accept_language", opt.AcceptLanguage}, {"platform", opt.Platform},
	} {
		if kv.v != "" {
			if err := pwcore.ValidateEmulationText(kv.n, kv.v); err != nil {
				return opt, fmt.Errorf("%s 无效：%v", kv.n, err)
			}
		}
	}
	cs, err := pwcore.NormalizeColorScheme(Get(args, "color_scheme"))
	if err != nil {
		return opt, err
	}
	rm, err := pwcore.NormalizeReducedMotion(Get(args, "reduced_motion"))
	if err != nil {
		return opt, err
	}
	opt.ColorScheme, opt.ReducedMotion = cs, rm
	if raw, ok := args["permissions"]; ok {
		list, err := m7StringListArg(raw)
		if err != nil {
			return opt, fmt.Errorf("permissions 无效：%v", err)
		}
		if len(list) > 0 {
			perms := make([]pwcore.Permission, 0, len(list))
			for _, p := range list {
				perms = append(perms, pwcore.Permission(strings.TrimSpace(p)))
			}
			if _, err := pwcore.PermissionCDPNames(perms); err != nil {
				return opt, fmt.Errorf("permissions 无效：%v", err)
			}
			opt.Permissions = perms
		}
	}
	if raw, ok := args["geolocation"]; ok && raw != nil {
		gm, ok := jsonObjectArg(raw)
		if !ok {
			return opt, fmt.Errorf("geolocation 必须是对象 {latitude,longitude,accuracy}")
		}
		lat, hasLat := numArg(gm, "latitude")
		lon, hasLon := numArg(gm, "longitude")
		if !hasLat || !hasLon {
			return opt, fmt.Errorf("geolocation 需要 latitude 与 longitude")
		}
		geo := &pwcore.Geolocation{Latitude: lat, Longitude: lon}
		if acc, ok := numArg(gm, "accuracy"); ok {
			geo.Accuracy = acc
		}
		if err := pwcore.ValidateGeolocation(geo); err != nil {
			return opt, err
		}
		opt.Geolocation = geo
	}
	if rate, ok := numArg(args, "cpu_throttling_rate", "cpu_rate"); ok {
		if err := pwcore.ValidateCPUThrottlingRate(rate); err != nil {
			return opt, err
		}
		opt.CPUThrottlingRate = rate
	}
	return opt, nil
}

func m7LocatorArg(args map[string]interface{}) string {
	return firstNonEmptyString(Get(args, "locator"), Get(args, "selector"))
}

func m7OutputJSON(v interface{}) string {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}
