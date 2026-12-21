package tools

import (
	"encoding/json"
	"testing"
)

func TestDesktopToolsRegisteredAndMetadata(t *testing.T) {
	cases := []struct {
		name      string
		readOnly  bool
		trust     string
		needsAppr []bool // 与下面 probe 对应
	}{
		{"desktop_screenshot", true, "system", nil},
		{"desktop_mouse", false, "system", nil},
		{"desktop_window", false, "system", nil},
		{"desktop_clipboard", false, "external", nil},
		{"desktop_uia", false, "external", nil},
		{"desktop_batch", false, "external", nil},
	}
	for _, tc := range cases {
		tool, ok := Find(tc.name)
		if !ok {
			t.Fatalf("%s 未注册", tc.name)
		}
		if tool.Category != "desktop" {
			t.Errorf("%s Category=%q, want desktop", tc.name, tool.Category)
		}
		if tool.Trust != tc.trust {
			t.Errorf("%s Trust=%q, want %q", tc.name, tool.Trust, tc.trust)
		}
		if IsReadOnly(tc.name) != tc.readOnly {
			t.Errorf("%s ReadOnly=%v, want %v", tc.name, IsReadOnly(tc.name), tc.readOnly)
		}
		if !IsBuiltin(tc.name) {
			t.Errorf("%s 应在 builtinNames 中", tc.name)
		}
		if IsPlanSafe(tc.name) {
			t.Errorf("%s 不应在计划模式白名单里", tc.name)
		}
		if strings := tool.Desc; strings == "" {
			t.Errorf("%s 缺少描述", tc.name)
		}
		var schema map[string]interface{}
		if err := json.Unmarshal([]byte(tool.Schema), &schema); err != nil {
			t.Errorf("%s Schema 不是合法 JSON：%v", tc.name, err)
		}
		if schema["type"] != "object" {
			t.Errorf("%s Schema 缺少 type=object", tc.name)
		}
	}
}

func TestDesktopToolsApprovalByAction(t *testing.T) {
	cases := []struct {
		name string
		args map[string]interface{}
		want bool
	}{
		{"desktop_screenshot", nil, false},
		{"desktop_screenshot", map[string]interface{}{"window": "记事本"}, false},
		{"desktop_mouse", map[string]interface{}{"action": "click"}, true},
		{"desktop_window", map[string]interface{}{"action": "close"}, true},
		{"desktop_clipboard", nil, false},
		{"desktop_clipboard", map[string]interface{}{"action": "get"}, false},
		{"desktop_clipboard", map[string]interface{}{"action": "get_image"}, false},
		{"desktop_clipboard", map[string]interface{}{"action": "get_files"}, false},
		{"desktop_clipboard", map[string]interface{}{"action": "set", "text": "hi"}, true},
		{"desktop_clipboard", map[string]interface{}{"action": "set_image", "path": "x.png"}, true},
		{"desktop_clipboard", map[string]interface{}{"action": "set_files", "paths": []interface{}{"x"}}, true},
		{"desktop_clipboard", map[string]interface{}{"action": "clear"}, true},
		{"desktop_uia", nil, false},
		{"desktop_uia", map[string]interface{}{"action": "tree"}, false},
		{"desktop_uia", map[string]interface{}{"action": "get"}, false},
		{"desktop_uia", map[string]interface{}{"action": "text"}, false},
		{"desktop_uia", map[string]interface{}{"action": "invoke"}, true},
		{"desktop_uia", map[string]interface{}{"action": "scroll_into_view"}, true},
		{"desktop_uia", map[string]interface{}{"action": "scroll", "direction": "down"}, true},
		{"desktop_uia", map[string]interface{}{"action": "find_text", "text": "x"}, true},
		{"desktop_batch", map[string]interface{}{"actions": []interface{}{
			map[string]interface{}{"tool": "desktop_uia", "args": map[string]interface{}{"action": "tree"}},
		}}, false},
		{"desktop_batch", map[string]interface{}{"actions": []interface{}{
			map[string]interface{}{"tool": "desktop_uia", "args": map[string]interface{}{"action": "text"}},
			map[string]interface{}{"tool": "desktop_window", "args": map[string]interface{}{"action": "activate"}},
		}}, true},
		{"desktop_batch", map[string]interface{}{"actions": []interface{}{
			map[string]interface{}{"tool": "desktop_clipboard", "args": map[string]interface{}{"action": "get"}},
		}}, true},
		{"desktop_batch", map[string]interface{}{"actions": "[]"}, true},
		{"desktop_uia", map[string]interface{}{"action": "set_value", "text": "x"}, true},
		{"desktop_uia", map[string]interface{}{"action": "focus"}, true},
		{"browser_act", map[string]interface{}{"action": "click"}, true},
	}
	for _, tc := range cases {
		if got := NeedsApproval(tc.name, tc.args); got != tc.want {
			t.Errorf("NeedsApproval(%s, %v) = %v, want %v", tc.name, tc.args, got, tc.want)
		}
	}
}

func TestDesktopMouseAndWindowDoNotMarkWorkspaceWrite(t *testing.T) {
	for _, name := range []string{"desktop_mouse", "desktop_window", "desktop_clipboard", "desktop_uia"} {
		if HasEffect(name, EffectWrite) {
			t.Errorf("%s 不应带 EffectWrite（否则桌面操作会触发无意义的代码构建验证）", name)
		}
	}
	for _, name := range []string{"desktop_uia", "desktop_clipboard"} {
		if IsParallelSafe(name) {
			t.Errorf("%s 不应并行执行", name)
		}
	}
	if IsParallelSafe("desktop_screenshot") {
		t.Fatal("desktop_screenshot 涉及屏幕时序，不应并行执行")
	}
}

func TestParseUIAControlType(t *testing.T) {
	good := map[string]int32{
		"":                  0,
		"Button":            50000,
		"edit":              50004,
		"ListItem":          50007,
		"list_item":         50007,
		"menu-item":         50011,
		"TabItemControl":    0, // 下面单独验证不接受未知后缀
		"Window":            50032,
		"ButtonControlType": 50000,
		"50004":             50004,
	}
	for in, want := range good {
		got, err := parseUIAControlType(in)
		if in == "TabItemControl" {
			if err == nil {
				t.Fatalf("%q 应报错", in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseUIAControlType(%q) 报错：%v", in, err)
		}
		if got != want {
			t.Fatalf("parseUIAControlType(%q)=%d, want %d", in, got, want)
		}
	}
	for _, bad := range []string{"nope", "1", "99999"} {
		if _, err := parseUIAControlType(bad); err == nil {
			t.Fatalf("parseUIAControlType(%q) 应报错", bad)
		}
	}
}

func TestParseUIAControlTypeArg(t *testing.T) {
	if id, err := parseUIAControlTypeArg(map[string]interface{}{}); err != nil || id != 0 {
		t.Fatalf("缺省应返回 0，nil：%d %v", id, err)
	}
	if id, err := parseUIAControlTypeArg(map[string]interface{}{"control_type": float64(50004)}); err != nil || id != 50004 {
		t.Fatalf("数字参数解析失败：%d %v", id, err)
	}
	if id, err := parseUIAControlTypeArg(map[string]interface{}{"control_type": "Edit"}); err != nil || id != 50004 {
		t.Fatalf("字符串参数解析失败：%d %v", id, err)
	}
	if _, err := parseUIAControlTypeArg(map[string]interface{}{"control_type": true}); err == nil {
		t.Fatal("布尔类型应报错")
	}
}

func TestIntArgPresence(t *testing.T) {
	args := map[string]interface{}{"x": float64(0), "y": "12"}
	if v, ok := intArg(args, "x"); !ok || v != 0 {
		t.Fatalf("x 应被识别为已提供且为 0：%d %v", v, ok)
	}
	if v, ok := intArg(args, "y"); !ok || v != 12 {
		t.Fatalf("y 应解析为 12：%d %v", v, ok)
	}
	if _, ok := intArg(args, "width"); ok {
		t.Fatal("未提供 width 不应被当成已提供")
	}
}
