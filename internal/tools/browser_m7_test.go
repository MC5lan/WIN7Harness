package tools

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/core"
)

var m7ToolNames = []string{
	"browser_context", "browser_find", "browser_expect", "browser_upload", "browser_download",
	"browser_pdf", "browser_storage", "browser_emulate", "browser_trace", "browser_run",
}

func TestBrowserM7ToolsRegisteredAndSchemas(t *testing.T) {
	for _, name := range m7ToolNames {
		tool, ok := Find(name)
		if !ok {
			t.Fatalf("%s 未注册", name)
		}
		if tool.Category != "network" || !IsBuiltin(name) || IsPlanSafe(name) {
			t.Fatalf("%s 元数据异常：cat=%q builtin=%v planSafe=%v", name, tool.Category, IsBuiltin(name), IsPlanSafe(name))
		}
		if strings.TrimSpace(tool.Desc) == "" {
			t.Fatalf("%s 缺少描述", name)
		}
		var schema map[string]interface{}
		if err := json.Unmarshal([]byte(tool.Schema), &schema); err != nil {
			t.Fatalf("%s Schema 非法 JSON：%v", name, err)
		}
		if schema["type"] != "object" || schema["properties"] == nil {
			t.Fatalf("%s Schema 缺少 type=object/properties", name)
		}
	}
	total := 0
	for n := range builtinNames {
		if strings.HasPrefix(n, "browser_") {
			total++
		}
	}
	if total != 19 {
		t.Fatalf("浏览器工具总数=%d，期望 19（旧 9 + M7 新增 10）", total)
	}
	for _, old := range []string{"browser_open", "browser_observe", "browser_act", "browser_tabs", "browser_close", "browser_export_table", "browser_downloads", "browser_har", "browser_network"} {
		if _, ok := Find(old); !ok {
			t.Fatalf("旧工具 %s 丢失", old)
		}
	}
}

func TestBrowserM7NeedsApprovalMatrix(t *testing.T) {
	cases := []struct {
		name string
		args map[string]interface{}
		want bool
	}{
		{"browser_context", map[string]interface{}{"action": "list"}, false},
		{"browser_context", map[string]interface{}{"action": "create"}, false},
		{"browser_context", map[string]interface{}{"action": "create", "storage_state": "s.json"}, true},
		{"browser_find", map[string]interface{}{"locator": "#a"}, false},
		{"browser_expect", map[string]interface{}{"assertion": "visible", "locator": "#a"}, false},
		{"browser_upload", map[string]interface{}{"locator": "#f", "files": []interface{}{"a.txt"}}, true},
		{"browser_download", map[string]interface{}{}, true},
		{"browser_download", map[string]interface{}{"action": "download"}, true},
		{"browser_download", map[string]interface{}{"action": "configure"}, true},
		{"browser_download", map[string]interface{}{"action": "list"}, false},
		{"browser_pdf", map[string]interface{}{"path": "a.pdf"}, true},
		{"browser_storage", map[string]interface{}{"action": "get_cookies"}, false},
		{"browser_storage", map[string]interface{}{"action": "export_state"}, false},
		{"browser_storage", map[string]interface{}{"action": "get_local"}, false},
		{"browser_storage", map[string]interface{}{"action": "set_cookies"}, true},
		{"browser_storage", map[string]interface{}{"action": "clear_local"}, true},
		{"browser_storage", map[string]interface{}{"action": "save_state", "path": "s.json"}, true},
		{"browser_storage", map[string]interface{}{"action": "load_state", "path": "s.json"}, true},
		{"browser_emulate", map[string]interface{}{"action": "list_devices"}, false},
		{"browser_emulate", map[string]interface{}{"action": "viewport"}, true},
		{"browser_emulate", map[string]interface{}{"action": "permissions"}, true},
		{"browser_trace", map[string]interface{}{"action": "trace_start"}, false},
		{"browser_trace", map[string]interface{}{"action": "trace_stop"}, false},
		{"browser_trace", map[string]interface{}{"action": "visual_capture", "locator": "#a"}, false},
		{"browser_trace", map[string]interface{}{"action": "visual_compare", "baseline_path": "b.png"}, false},
		{"browser_trace", map[string]interface{}{"action": "visual_compare", "baseline_path": "b.png", "diff_path": "d.png"}, true},
		{"browser_trace", map[string]interface{}{"action": "trace_export", "path": "t.zip"}, true},
		{"browser_trace", map[string]interface{}{"action": "video_export", "path": "v.zip"}, true},
		{"browser_trace", map[string]interface{}{"action": "visual_approve", "approver": "me"}, true},
		{"browser_run", map[string]interface{}{}, true},
		{"browser_run", map[string]interface{}{"action": "run"}, true},
		{"browser_run", map[string]interface{}{"action": "validate"}, false},
		{"browser_run", map[string]interface{}{"action": "list"}, false},
	}
	for _, tc := range cases {
		if got := NeedsApproval(tc.name, tc.args); got != tc.want {
			t.Fatalf("NeedsApproval(%s,%v)=%v，期望 %v", tc.name, tc.args, got, tc.want)
		}
	}
}

func TestBrowserM7WriteGateMatrix(t *testing.T) {
	ro := core.BrowserConfig{Enabled: true, Mode: "readonly"}
	interactive := core.BrowserConfig{Enabled: true, Mode: "interactive"}
	confirmed := 0
	ctx := &Context{Confirm: func(string, string) bool { confirmed++; return true }}
	if err := browserM7WriteGate(ctx, ro, "测试"); err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatalf("只读应拒绝：%v", err)
	}
	if confirmed != 0 {
		t.Fatal("只读模式不得弹确认")
	}
	if err := browserM7WriteGate(ctx, interactive, "测试"); err != nil || confirmed != 1 {
		t.Fatalf("交互模式应确认一次：err=%v confirmed=%d", err, confirmed)
	}
	confirmed = 0
	ctx.PreApproved = true
	if err := browserM7WriteGate(ctx, interactive, "测试"); err != nil || confirmed != 0 {
		t.Fatalf("PreApproved 不应二次确认：err=%v confirmed=%d", err, confirmed)
	}
	ctx.PreApproved = false
	ctx.Confirm = func(string, string) bool { return false }
	if err := browserM7WriteGate(ctx, interactive, "测试"); err == nil || !strings.Contains(err.Error(), "拒绝") {
		t.Fatalf("用户拒绝应报错：%v", err)
	}
	if err := browserM7WriteGate(&Context{}, interactive, "测试"); err == nil || !strings.Contains(err.Error(), "无人值守") {
		t.Fatalf("无确认通道应拒绝：%v", err)
	}
}

func TestM7ContextOptionsParsing(t *testing.T) {
	args := map[string]interface{}{
		"viewport": map[string]interface{}{"width": float64(400), "height": float64(300), "device_scale_factor": float64(2), "mobile": true, "has_touch": true},
		"locale":   "zh-CN", "timezone": "Asia/Shanghai", "user_agent": "UA-Test", "accept_language": "zh-CN",
		"platform": "Test", "color_scheme": "dark", "reduced_motion": "reduce",
		"permissions":         []interface{}{"geolocation"},
		"geolocation":         map[string]interface{}{"latitude": float64(31.2), "longitude": float64(121.4), "accuracy": float64(5)},
		"cpu_throttling_rate": float64(2),
	}
	opt, err := m7ContextOptionsFromArgs(args)
	if err != nil {
		t.Fatalf("m7ContextOptionsFromArgs: %v", err)
	}
	if !opt.Isolated || opt.Viewport == nil || opt.Viewport.Width != 400 || !opt.Viewport.Mobile || !opt.Viewport.HasTouch ||
		opt.Locale != "zh-CN" || opt.TimezoneID != "Asia/Shanghai" || opt.UserAgent != "UA-Test" ||
		opt.ColorScheme != "dark" || opt.ReducedMotion != "reduce" || len(opt.Permissions) != 1 || opt.CPUThrottlingRate != 2 ||
		opt.Geolocation == nil || opt.Geolocation.Latitude != 31.2 || opt.Geolocation.Accuracy != 5 {
		t.Fatalf("解析结果异常：%+v", opt)
	}
	if _, err := m7ContextOptionsFromArgs(map[string]interface{}{"viewport": map[string]interface{}{"width": float64(0), "height": float64(10)}}); err == nil {
		t.Fatal("非法 viewport 应报错")
	}
	if _, err := m7ContextOptionsFromArgs(map[string]interface{}{"locale": "bad locale!"}); err == nil {
		t.Fatal("非法 locale 应报错")
	}
	if _, err := m7ContextOptionsFromArgs(map[string]interface{}{"permissions": []interface{}{"camera"}}); err == nil {
		t.Fatal("非法 permissions 应报错")
	}
	nth, err := m7NthArg(map[string]interface{}{"nth": float64(-1)})
	if err != nil || nth == nil || *nth != -1 {
		t.Fatalf("nth 解析异常：%v %v", nth, err)
	}
	if nth, err := m7NthArg(map[string]interface{}{}); err != nil || nth != nil {
		t.Fatalf("nth 缺省应为 nil：%v %v", nth, err)
	}
	if _, err := m7NthArg(map[string]interface{}{"nth": "abc"}); err == nil {
		t.Fatal("非法 nth 应报错")
	}
}

func TestM7CookieParsing(t *testing.T) {
	cookies, err := m7ParseCookiesArg(map[string]interface{}{
		"cookies": []interface{}{
			map[string]interface{}{"name": "sid", "value": "v", "domain": "example.test", "path": "/", "expires": float64(1893456000), "http_only": true, "secure": true, "same_site": "lax"},
		},
	})
	if err != nil || len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].SameSite != "Lax" || !cookies[0].HTTPOnly || !cookies[0].Secure {
		t.Fatalf("cookie 解析异常：%+v err=%v", cookies, err)
	}
	cookies, err = m7ParseCookiesArg(map[string]interface{}{"name": "a", "value": "b", "domain": "x.test"})
	if err != nil || len(cookies) != 1 || cookies[0].Path != "/" {
		t.Fatalf("单 cookie 解析异常：%+v err=%v", cookies, err)
	}
	if _, err := m7ParseCookiesArg(map[string]interface{}{"cookies": []interface{}{map[string]interface{}{"name": "x"}}}); err == nil {
		t.Fatal("缺 domain 应报错")
	}
	filters, err := m7ParseCookieFilters(map[string]interface{}{"name": "sid", "domain": "a.test"})
	if err != nil || len(filters) != 1 || filters[0].Name != "sid" || filters[0].Domain != "a.test" {
		t.Fatalf("filters 解析异常：%+v err=%v", filters, err)
	}
	if _, err := m7ParseCookieFilters(map[string]interface{}{}); err == nil {
		t.Fatal("空过滤器应报错")
	}
}

func TestBrowserM7ReadOnlyRejectsBeforeBrowser(t *testing.T) {
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = true
	cfg.Browser.Engine = "chromium109"
	cfg.Browser.Mode = "readonly"
	core.PublishConfig(cfg)
	t.Cleanup(func() { core.PublishConfig(core.DefaultConfig()) })

	confirmed := 0
	ctx := &Context{WorkDir: dir, Confirm: func(string, string) bool { confirmed++; return true }}
	calls := []struct {
		name string
		args map[string]interface{}
	}{
		{"browser_upload", map[string]interface{}{"locator": "#f", "files": []interface{}{"a.txt"}}},
		{"browser_pdf", map[string]interface{}{"path": "a.pdf"}},
		{"browser_download", map[string]interface{}{"locator": "#dl"}},
		{"browser_storage", map[string]interface{}{"action": "set_cookies", "name": "sid", "value": "v", "domain": "x.test"}},
		{"browser_storage", map[string]interface{}{"action": "save_state", "path": "s.json"}},
		{"browser_emulate", map[string]interface{}{"action": "viewport"}},
		{"browser_trace", map[string]interface{}{"action": "trace_export", "path": "t.zip"}},
		{"browser_trace", map[string]interface{}{"action": "visual_approve", "locator": "#a", "baseline_path": "b.png", "approver": "me"}},
		{"browser_run", map[string]interface{}{"scenario": "name: x\nsteps: []\n"}},
		{"browser_context", map[string]interface{}{"action": "create", "storage_state": "s.json"}},
	}
	for _, tc := range calls {
		tool, ok := Find(tc.name)
		if !ok {
			t.Fatalf("%s 未注册", tc.name)
		}
		_, err := tool.Run(ctx, tc.args)
		if err == nil || !strings.Contains(err.Error(), "只读") {
			t.Fatalf("%s 只读模式应拒绝，实际 err=%v", tc.name, err)
		}
	}
	if confirmed != 0 {
		t.Fatalf("只读模式不应进入确认：confirmed=%d", confirmed)
	}

	// 只读/无浏览器安全的读动作：browser_run validate/list 与 browser_emulate list_devices 可用。
	tool, _ := Find("browser_run")
	res, err := tool.Run(ctx, map[string]interface{}{"action": "validate", "scenario": "name: inline-ok\ntags: [smoke]\nsteps:\n  - goto: http://example.test/\n"})
	if err != nil || !strings.Contains(res.Output, "inline-ok") {
		t.Fatalf("validate 失败：res=%+v err=%v", res, err)
	}
	res, err = tool.Run(ctx, map[string]interface{}{"action": "list", "scenario": "name: inline-ok\ntags: [smoke]\nsteps: []\n"})
	if err != nil || !strings.Contains(res.Output, "inline-ok") || !strings.Contains(res.Output, "smoke") {
		t.Fatalf("list 失败：res=%+v err=%v", res, err)
	}
	emu, _ := Find("browser_emulate")
	res, err = emu.Run(ctx, map[string]interface{}{"action": "list_devices"})
	if err != nil || !strings.Contains(res.Output, "iphone-13") {
		t.Fatalf("list_devices 失败：res=%+v err=%v", res, err)
	}
}

func TestBrowserRunWorkDirGuards(t *testing.T) {
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = true
	cfg.Browser.Mode = "readonly"
	core.PublishConfig(cfg)
	t.Cleanup(func() { core.PublishConfig(core.DefaultConfig()) })
	ctx := &Context{WorkDir: dir}
	tool, _ := Find("browser_run")

	// path 逃逸工作区（validate 阶段即拒绝）。
	_, err := tool.Run(ctx, map[string]interface{}{"action": "validate", "path": "../outside.yaml"})
	if err == nil || !strings.Contains(err.Error(), "工作区") {
		t.Fatalf("逃逸路径应拒绝：%v", err)
	}
	// 工作区内坏场景返回 invalid_scenario 错误。
	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("name: bad\nsteps:\n  - action: click\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = tool.Run(ctx, map[string]interface{}{"action": "validate", "path": "bad.yaml"})
	if err == nil || !pwcore.IsCode(err, pwcore.CodeInvalidScenario) {
		t.Fatalf("坏场景应 invalid_scenario：%v", err)
	}
	// 内联与 path 二选一。
	if _, err := tool.Run(ctx, map[string]interface{}{"action": "validate", "path": "bad.yaml", "scenario": "name: x"}); err == nil {
		t.Fatal("同时给 scenario 与 path 应报错")
	}
	// 合法工作区内文件。
	good := filepath.Join(dir, "good.json")
	if err := os.WriteFile(good, []byte(`{"name":"json-scenario","steps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := tool.Run(ctx, map[string]interface{}{"action": "validate", "path": "good.json"})
	if err != nil || !strings.Contains(res.Output, "json-scenario") {
		t.Fatalf("工作区内 JSON 场景应有效：res=%+v err=%v", res, err)
	}
}

func TestBrowserM7OutputHeaderUsesSanitizedContext(t *testing.T) {
	// 简单校验工具错误包装保留错误码并带 context/page ID。
	err := m7WrapErr("ctx-1", nil, pwcore.NewExpectationFailed("expect.text", "bad", nil))
	if !pwcore.IsCode(err, pwcore.CodeExpectationFailed) || !strings.Contains(err.Error(), "context_id=ctx-1") {
		t.Fatalf("错误包装异常：%v", err)
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]string{"ok": "1"})
	if !strings.Contains(buf.String(), "ok") {
		t.Fatal("json encoder sanity failed")
	}
}
