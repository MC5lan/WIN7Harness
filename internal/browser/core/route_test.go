package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRouteConstantsAndActions(t *testing.T) {
	if DefaultMaxRoutes != 64 {
		t.Fatalf("DefaultMaxRoutes 应为 64，实际 %d", DefaultMaxRoutes)
	}
	if RouteBodyLimitBytes != 1<<20 {
		t.Fatalf("RouteBodyLimitBytes 应为 1 MiB，实际 %d", RouteBodyLimitBytes)
	}
	want := map[RouteAction]string{
		RouteActionAllow:    "allow",
		RouteActionBlock:    "block",
		RouteActionFulfill:  "fulfill",
		RouteActionContinue: "continue",
	}
	for action, value := range want {
		if string(action) != value {
			t.Fatalf("RouteAction 常量 %q 的取值应为 %q", action, value)
		}
	}
	if CodeRouteFailed != "route_failed" || CodeRoutePatternInvalid != "route_pattern_invalid" {
		t.Fatalf("路由错误码不符合 SPEC-049 附录 B：%q %q", CodeRouteFailed, CodeRoutePatternInvalid)
	}
}

func TestRouteRuleNormalizeValid(t *testing.T) {
	cases := []struct {
		name string
		rule RouteRule
	}{
		{"allow", RouteRule{Pattern: "/api/**", Action: RouteActionAllow}},
		{"block 带 method 与 resourceType", RouteRule{
			Pattern: "/api/*", Method: "GET", ResourceType: "XHR", Action: RouteActionBlock,
		}},
		{"continue 不改写", RouteRule{Pattern: "/api/*", Action: RouteActionContinue}},
		{"continue 改写 URL", RouteRule{
			Pattern: "/old/**", Action: RouteActionContinue,
			Rewrite: &RewriteOptions{URL: "https://new.test/api"},
		}},
		{"continue 改写全部字段", RouteRule{
			Pattern: "/old", Method: "POST", Action: RouteActionContinue,
			Rewrite: &RewriteOptions{URL: "/new", Method: "PUT", Headers: []HARNameValue{{Name: "X", Value: "1"}}, PostData: "a=1"},
		}},
		{"fulfill 最小", RouteRule{
			Pattern: "/mock", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 200, Body: []byte("ok")},
		}},
		{"fulfill code 边界 100", RouteRule{
			Pattern: "/mock", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 100, Body: []byte("x")},
		}},
		{"fulfill code 边界 599", RouteRule{
			Pattern: "/mock", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 599, Body: []byte("x")},
		}},
		{"fulfill body 恰好 1 MiB", RouteRule{
			Pattern: "/mock", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{
				ResponseCode: 204, Body: make([]byte, RouteBodyLimitBytes),
				ContentType: "text/plain", Delay: 100 * time.Millisecond,
				Headers: []HARNameValue{{Name: "X-A", Value: "b"}},
			},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			norm, err := tc.rule.Normalize()
			if err != nil {
				t.Fatalf("合法规则被拒绝：%v", err)
			}
			if norm != tc.rule {
				t.Fatalf("Normalize 不应改写字段：%+v -> %+v", tc.rule, norm)
			}
			if err := tc.rule.Validate(); err != nil {
				t.Fatalf("Validate 应通过：%v", err)
			}
		})
	}
}

func TestRouteRuleNormalizeInvalid(t *testing.T) {
	cases := []struct {
		name string
		rule RouteRule
	}{
		{"pattern 空", RouteRule{Action: RouteActionBlock}},
		{"pattern 纯空白", RouteRule{Pattern: "   ", Action: RouteActionBlock}},
		{"action 非法", RouteRule{Pattern: "/api/**", Action: RouteAction("abort")}},
		{"action 空", RouteRule{Pattern: "/api/**"}},
		{"fulfill 缺 options", RouteRule{Pattern: "/api", Action: RouteActionFulfill}},
		{"fulfill body 空", RouteRule{
			Pattern: "/api", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 200},
		}},
		{"fulfill body 超限", RouteRule{
			Pattern: "/api", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 200, Body: make([]byte, RouteBodyLimitBytes+1)},
		}},
		{"fulfill code 0", RouteRule{
			Pattern: "/api", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 0, Body: []byte("x")},
		}},
		{"fulfill code 99", RouteRule{
			Pattern: "/api", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 99, Body: []byte("x")},
		}},
		{"fulfill code 600", RouteRule{
			Pattern: "/api", Action: RouteActionFulfill,
			Fulfill: &FulfillOptions{ResponseCode: 600, Body: []byte("x")},
		}},
		{"allow 带 fulfill", RouteRule{
			Pattern: "/api", Action: RouteActionAllow,
			Fulfill: &FulfillOptions{ResponseCode: 200, Body: []byte("x")},
		}},
		{"allow 带 rewrite", RouteRule{
			Pattern: "/api", Action: RouteActionAllow,
			Rewrite: &RewriteOptions{URL: "/new"},
		}},
		{"block 带 fulfill", RouteRule{
			Pattern: "/api", Action: RouteActionBlock,
			Fulfill: &FulfillOptions{ResponseCode: 200, Body: []byte("x")},
		}},
		{"block 带 rewrite", RouteRule{
			Pattern: "/api", Action: RouteActionBlock,
			Rewrite: &RewriteOptions{Method: "POST"},
		}},
		{"continue 带 fulfill", RouteRule{
			Pattern: "/api", Action: RouteActionContinue,
			Fulfill: &FulfillOptions{ResponseCode: 200, Body: []byte("x")},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.rule.Normalize()
			if err == nil {
				t.Fatalf("非法规则应被拒绝：%+v", tc.rule)
			}
			if !IsCode(err, CodeRoutePatternInvalid) {
				t.Fatalf("错误码应为 route_pattern_invalid，实际：%v", err)
			}
			pe, ok := AsPwError(err)
			if !ok || pe.Code() != CodeRoutePatternInvalid {
				t.Fatalf("AsPwError 未取出 route_pattern_invalid：%v", err)
			}
			if !strings.Contains(pe.Error(), "route_pattern_invalid") {
				t.Fatalf("错误文案应含稳定错误码：%v", pe)
			}
			if err := tc.rule.Validate(); err == nil || !IsCode(err, CodeRoutePatternInvalid) {
				t.Fatalf("Validate 应返回 route_pattern_invalid：%v", err)
			}
		})
	}
}

func TestRouteErrorConstructors(t *testing.T) {
	failed := NewRouteFailed("route", "规则数已达上限", nil)
	if failed.Code() != CodeRouteFailed || !IsCode(failed, CodeRouteFailed) {
		t.Fatalf("NewRouteFailed 错误码不符：%v", failed)
	}
	if !strings.Contains(failed.Error(), "route_failed") || !strings.Contains(failed.Error(), "上限") {
		t.Fatalf("NewRouteFailed 文案不符：%v", failed)
	}
	cause := errors.New("session closed")
	wrapped := NewRouteFailed("route", "Fetch.enable 失败", cause)
	if !IsCode(fmt.Errorf("包装: %w", wrapped), CodeRouteFailed) || !errors.Is(wrapped, cause) {
		t.Fatalf("NewRouteFailed 应包装底层错误：%v", wrapped)
	}

	invalid := NewRoutePatternInvalid("route", "")
	if invalid.Code() != CodeRoutePatternInvalid || !IsCode(invalid, CodeRoutePatternInvalid) {
		t.Fatalf("NewRoutePatternInvalid 错误码不符：%v", invalid)
	}
	if !strings.Contains(invalid.Error(), "route_pattern_invalid") {
		t.Fatalf("NewRoutePatternInvalid 文案不符：%v", invalid)
	}
	if !strings.Contains(invalid.Hint, "pattern") {
		t.Fatalf("NewRoutePatternInvalid Hint 应指向 pattern：%q", invalid.Hint)
	}
}

// routeStub 确保 Router 扩展接口签名编译期被实现用例锁定。
type routeStub struct{}

func (routeStub) AddRoute(ctx context.Context, rule RouteRule) error { return nil }
func (routeStub) ClearRoutes(ctx context.Context) error              { return nil }
func (routeStub) Routes() []RouteRule                                { return nil }

var _ Router = routeStub{}
