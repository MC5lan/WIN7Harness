package tools

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

func TestBrowserM4ToolsRegisteredAndMetadata(t *testing.T) {
	for _, name := range []string{"browser_har", "browser_network"} {
		tool, ok := Find(name)
		if !ok {
			t.Fatalf("%s 未注册", name)
		}
		if tool.Category != "network" {
			t.Fatalf("%s Category=%q，期望 network", name, tool.Category)
		}
		if !IsBuiltin(name) {
			t.Fatalf("%s 应在 builtinNames 中", name)
		}
		if IsPlanSafe(name) {
			t.Fatalf("%s 不应在计划模式白名单里", name)
		}
		if tool.Desc == "" {
			t.Fatalf("%s 缺少描述", name)
		}
		var schema map[string]interface{}
		if err := json.Unmarshal([]byte(tool.Schema), &schema); err != nil {
			t.Fatalf("%s Schema 不是合法 JSON：%v", name, err)
		}
		if schema["type"] != "object" {
			t.Fatalf("%s Schema 缺少 type=object", name)
		}
	}
	// 旧 7 个 + M4 2 个 + M7 10 个 = 19 个浏览器工具（ADR-012 更新旧 9/11 预估口径）。
	count := 0
	for n := range builtinNames {
		if strings.HasPrefix(n, "browser_") {
			count++
		}
	}
	if count != 19 {
		t.Fatalf("浏览器工具总数=%d，期望 19", count)
	}

	cases := []struct {
		name string
		args map[string]interface{}
		want bool
	}{
		{"browser_har", map[string]interface{}{"action": "start"}, false},
		{"browser_har", map[string]interface{}{"action": "stop"}, false},
		{"browser_har", map[string]interface{}{"action": "list"}, false},
		{"browser_har", map[string]interface{}{"action": "export", "path": "a.har"}, true},
		{"browser_network", map[string]interface{}{"action": "route_add", "pattern": "**"}, true},
		{"browser_network", map[string]interface{}{"action": "throttle", "preset": "slow-3g"}, true},
	}
	for _, tc := range cases {
		if got := NeedsApproval(tc.name, tc.args); got != tc.want {
			t.Fatalf("NeedsApproval(%s,%v)=%v，期望 %v", tc.name, tc.args, got, tc.want)
		}
	}
}

func TestParseRouteRuleArgs(t *testing.T) {
	rule, err := parseRouteRuleArgs(map[string]interface{}{"pattern": "**/api/**", "route_action": "block"})
	if err != nil || rule.Action != pwcore.RouteActionBlock || rule.Pattern != "**/api/**" {
		t.Fatalf("block 规则解析异常：%+v err=%v", rule, err)
	}
	// 缺省 route_action = allow。
	rule, err = parseRouteRuleArgs(map[string]interface{}{"pattern": "**/cdn/**"})
	if err != nil || rule.Action != pwcore.RouteActionAllow {
		t.Fatalf("默认 allow 解析异常：%+v err=%v", rule, err)
	}

	fulfill, err := parseRouteRuleArgs(map[string]interface{}{
		"pattern": "**/api/data", "route_action": "fulfill",
		"response_code": float64(201), "body": `{"ok":true}`,
		"content_type": "application/json", "delay_ms": float64(120),
		"headers": map[string]interface{}{"X-Test": "1", "X-Mock": "yes"},
	})
	if err != nil {
		t.Fatalf("fulfill 解析异常：%v", err)
	}
	if fulfill.Action != pwcore.RouteActionFulfill || fulfill.Fulfill == nil ||
		fulfill.Fulfill.ResponseCode != 201 || string(fulfill.Fulfill.Body) != `{"ok":true}` ||
		fulfill.Fulfill.ContentType != "application/json" || fulfill.Fulfill.Delay != 120*time.Millisecond ||
		len(fulfill.Fulfill.Headers) != 2 || fulfill.Fulfill.Headers[0].Name != "X-Mock" || fulfill.Fulfill.Headers[1].Name != "X-Test" {
		t.Fatalf("fulfill 规则字段异常：%+v", fulfill.Fulfill)
	}

	rewrite, err := parseRouteRuleArgs(map[string]interface{}{
		"pattern": "**/old/**", "route_action": "continue",
		"rewrite_url": "https://new.test/api", "rewrite_method": "POST",
		"rewrite_headers":   map[string]interface{}{"X-Rewrite": "1"},
		"rewrite_post_data": "a=1",
	})
	if err != nil {
		t.Fatalf("continue 解析异常：%v", err)
	}
	if rewrite.Action != pwcore.RouteActionContinue || rewrite.Rewrite == nil ||
		rewrite.Rewrite.URL != "https://new.test/api" || rewrite.Rewrite.Method != "POST" ||
		rewrite.Rewrite.PostData != "a=1" || len(rewrite.Rewrite.Headers) != 1 {
		t.Fatalf("continue 规则字段异常：%+v", rewrite)
	}

	// 参数错误消息需给出最小可用示例。
	_, err = parseRouteRuleArgs(map[string]interface{}{})
	if err == nil || !strings.Contains(err.Error(), "最小示例") {
		t.Fatalf("缺 pattern 应报错并带示例，实际 %v", err)
	}
	_, err = parseRouteRuleArgs(map[string]interface{}{"pattern": "**", "route_action": "fulfill"})
	if err == nil || !strings.Contains(err.Error(), "最小示例") {
		t.Fatalf("fulfill 缺 body 应报错并带示例，实际 %v", err)
	}
	// rule 嵌套 JSON 形态也可用（直接对齐 core.RouteRule）。
	rule, err = parseRouteRuleArgs(map[string]interface{}{
		"rule": `{"pattern":"**/x/**","action":"block"}`,
	})
	if err != nil || rule.Pattern != "**/x/**" || rule.Action != pwcore.RouteActionBlock {
		t.Fatalf("嵌套 rule 解析异常：%+v err=%v", rule, err)
	}
}

func TestHeadersFromArg(t *testing.T) {
	h, err := headersFromArg(map[string]interface{}{"B": "2", "A": "1"})
	if err != nil || len(h) != 2 || h[0].Name != "A" || h[1].Name != "B" {
		t.Fatalf("map headers 解析异常：%+v err=%v", h, err)
	}
	h, err = headersFromArg([]interface{}{map[string]interface{}{"name": "X-A", "value": "v"}})
	if err != nil || len(h) != 1 || h[0].Name != "X-A" {
		t.Fatalf("array headers 解析异常：%+v err=%v", h, err)
	}
	h, err = headersFromArg(`{"X-B":"2"}`)
	if err != nil || len(h) != 1 || h[0].Name != "X-B" {
		t.Fatalf("string headers 解析异常：%+v err=%v", h, err)
	}
	if _, err := headersFromArg([]interface{}{"bad"}); err == nil {
		t.Fatal("非法 headers 应报错")
	}
}

func TestFormatHARSummary(t *testing.T) {
	out := formatHARSummary(pwcore.HARSummary{Entries: 3, Pages: 1, TruncatedBodies: 2})
	for _, want := range []string{"entries=3", "pages=1", "truncated_bodies=2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("summary 缺少 %q：%s", want, out)
		}
	}
}
