package core

import (
	"context"
	"strings"
	"time"
)

const (
	// DefaultMaxRoutes 是单个 context 的路由规则上限，超出返回 route_failed（SPEC-052）。
	DefaultMaxRoutes = 64
	// RouteBodyLimitBytes 是单条 Mock body 的上限（沿 HAR 响应体 1 MiB 口径，超限拒绝）。
	RouteBodyLimitBytes = 1 << 20
)

// RouteAction 是路由规则命中后对请求执行的动作（SPEC-052）。
type RouteAction string

const (
	// RouteActionAllow：放行请求（仅用于覆盖更早规则，不做其它处理）。
	RouteActionAllow RouteAction = "allow"
	// RouteActionBlock：中断请求，页面观察到网络失败。
	RouteActionBlock RouteAction = "block"
	// RouteActionFulfill：以 FulfillOptions 应答请求（Mock）。
	RouteActionFulfill RouteAction = "fulfill"
	// RouteActionContinue：放行请求，可选改写 URL/method/headers/postData。
	RouteActionContinue RouteAction = "continue"
)

// FulfillOptions 是 action=fulfill 的应答参数（Mock 响应，SPEC-052）。
type FulfillOptions struct {
	// ResponseCode 是应答状态码，必须在 100..599。
	ResponseCode int `json:"response_code"`
	// Headers 是附加的响应头。
	Headers []HARNameValue `json:"headers,omitempty"`
	// Body 是应答体，不能为空且不超过 RouteBodyLimitBytes。
	Body []byte `json:"body,omitempty"`
	// ContentType 为空时按 body 内容推断媒体类型。
	ContentType string `json:"content_type,omitempty"`
	// Delay 是 fulfill 前的延迟；零值表示不延迟。
	Delay time.Duration `json:"delay,omitempty"`
}

// RewriteOptions 是 action=continue 的请求改写参数（SPEC-052）。
//
// 全部字段零值表示"不改该字段"。
type RewriteOptions struct {
	// URL 是改写后的请求 URL；空表示不改。
	URL string `json:"url,omitempty"`
	// Method 是改写后的 HTTP 方法；空表示不改。
	Method string `json:"method,omitempty"`
	// Headers 是改写后的请求头；空表示不改。
	Headers []HARNameValue `json:"headers,omitempty"`
	// PostData 是改写后的请求体；空表示不改。
	PostData string `json:"post_data,omitempty"`
}

// RouteRule 是一条路由规则（SPEC-052）。
//
// 匹配语义：pattern 为 glob（** 跨 /、* 段内通配，由 page 层编译）；
// Method 与 ResourceType 为空表示不过滤；按注册序匹配、首条命中生效。
type RouteRule struct {
	// Pattern 是 URL glob pattern，不能为空。
	Pattern string `json:"pattern"`
	// Method 过滤请求方法；空表示不过滤。
	Method string `json:"method,omitempty"`
	// ResourceType 过滤 CDP 资源类型（XHR/Document/...）；空表示不过滤。
	ResourceType string `json:"resource_type,omitempty"`
	// Action 是命中后的动作。
	Action RouteAction `json:"action"`
	// Fulfill 在 Action=fulfill 时必填。
	Fulfill *FulfillOptions `json:"fulfill,omitempty"`
	// Rewrite 在 Action=continue 且需要改写时可选。
	Rewrite *RewriteOptions `json:"rewrite,omitempty"`
}

// Normalize 校验路由规则并在注册前 fail fast，返回可直接使用的副本。
//
// 全部非法输入统一返回 route_pattern_invalid（pattern 为空、action 非法、
// fulfill 参数缺失或超限、block/allow/continue 携带不一致的选项）。
func (r RouteRule) Normalize() (RouteRule, error) {
	if strings.TrimSpace(r.Pattern) == "" {
		return RouteRule{}, NewRoutePatternInvalid("route", "路由 pattern 不能为空")
	}
	switch r.Action {
	case RouteActionAllow, RouteActionBlock:
		if r.Fulfill != nil || r.Rewrite != nil {
			return RouteRule{}, NewRoutePatternInvalid("route",
				"action 为 allow/block 时不能携带 fulfill 或 rewrite 参数")
		}
	case RouteActionContinue:
		if r.Fulfill != nil {
			return RouteRule{}, NewRoutePatternInvalid("route",
				"action 为 continue 时不能携带 fulfill 参数")
		}
	case RouteActionFulfill:
		if r.Fulfill == nil {
			return RouteRule{}, NewRoutePatternInvalid("route", "action 为 fulfill 时缺少应答参数")
		}
		if len(r.Fulfill.Body) == 0 {
			return RouteRule{}, NewRoutePatternInvalid("route", "fulfill body 不能为空")
		}
		if len(r.Fulfill.Body) > RouteBodyLimitBytes {
			return RouteRule{}, NewRoutePatternInvalid("route",
				"fulfill body 超过 1 MiB 上限")
		}
		if r.Fulfill.ResponseCode < 100 || r.Fulfill.ResponseCode > 599 {
			return RouteRule{}, NewRoutePatternInvalid("route",
				"fulfill 状态码必须在 100..599 区间")
		}
	default:
		return RouteRule{}, NewRoutePatternInvalid("route",
			"路由 action 非法："+string(r.Action))
	}
	return r, nil
}

// Validate 报告路由规则是否满足规范化约束。
func (r RouteRule) Validate() error {
	_, err := r.Normalize()
	return err
}

// Router 是 M4 Fetch 路由/Mock 的可选 Context 扩展接口（SPEC-052）。
//
// 保持既有 Context 接口签名不变：调用方对 core.Context 做类型断言后使用，
// 规则挂 BrowserContext，对全部现有及后续（OOPIF/新建）session 生效。
type Router interface {
	// AddRoute 注册一条路由规则（注册前 Normalize，超上限返回 route_failed）。
	AddRoute(ctx context.Context, rule RouteRule) error
	// ClearRoutes 清空全部路由规则并禁用 Fetch 拦截。
	ClearRoutes(ctx context.Context) error
	// Routes 返回当前已注册规则（按注册序）；无规则时返回空切片或 nil。
	Routes() []RouteRule
}

// AuthMaxAttempts 是同一 realm 的认证挑战自动应答上限（SPEC-053）。
// 达到上限后继续挑战将回 Default 放行 401，避免错误凭据死循环。
const AuthMaxAttempts = 3

// AuthCredential 是一组 HTTP Auth 自动应答凭据（SPEC-053）。
// 仅内存持有，不落盘、不进配置，也不会出现在日志/审计中。
type AuthCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// Origin 可选绑定凭据允许自动应答的来源（scheme://host[:port]）；
	// 为空时仍受浏览器 URL 白名单限制，不会向白名单外来源发送凭据。
	Origin string `json:"origin,omitempty"`
}

// Authenticator 是 M4 HTTP Auth 自动应答的可选 Context 扩展接口（SPEC-053）。
//
// 凭据绑定到 BrowserContext 全部现有及后续 session；ClearHTTPAuth 注销凭据，
// 关闭 Context 时凭据随上下文销毁。
type Authenticator interface {
	// SetHTTPAuth 绑定 HTTP Auth 凭据并开启 authRequired 自动应答。
	SetHTTPAuth(ctx context.Context, cred AuthCredential) error
	// ClearHTTPAuth 注销已绑定的凭据并恢复默认认证行为。
	ClearHTTPAuth(ctx context.Context) error
}
