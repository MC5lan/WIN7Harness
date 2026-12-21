package page

import (
	"context"
	"encoding/json"
)

// Target 是一个 CDP 页面目标。
type Target struct {
	ID       string
	Type     string
	Title    string
	URL      string
	WSUrl    string
	OpenerID string
}

// Conn 是 page 包所需的最小 CDP 连接能力。
//
// 真实实现由 internal/browser 的 CDPConn 适配；测试可注入内存实现。
// 注意：本包不 import internal/browser，避免父包装配 core 时形成 import cycle
// （ADR-003）。
type Conn interface {
	Call(ctx context.Context, method string, params interface{}, out interface{}) error
	Eval(ctx context.Context, expr string, out interface{}) error
	OnEvent(fn func(method string, params json.RawMessage))
	Close() error
	Alive() bool
}

// GuardInstaller 允许装配层在每条页面连接上安装只读/白名单拦截器。
type GuardInstaller interface {
	InstallGuard(policy func() (mode string, blockPost bool, allowed []string), onBlocked func(string)) error
}

// RouteClaimSetter 由装配层实现：路由管线活跃时既有 Fetch guard 对该连接让位（SPEC-052）。
//
// 背景是单所有者仲裁：同一 session 上 guard 与路由管线都会处理
// Fetch.requestPaused，若 guard 抢先 continueRequest，路由的
// failRequest/fulfillRequest/改写会因 Invalid state 失败。claim 返回 true
// 时 guard 让位；false 时 guard 继续按只读/白名单语义处置。
type RouteClaimSetter interface {
	SetRouteClaim(claim func() bool)
}

// Transport 提供目标的发现、建连与创建/关闭。
type Transport interface {
	Targets(ctx context.Context) ([]Target, error)
	Dial(ctx context.Context, wsURL string) (Conn, error)
	NewTarget(ctx context.Context, url string) (Target, error)
	CloseTarget(ctx context.Context, id string) error
}

// BrowserCaller 是 Transport 的可选扩展：提供 browser 级 CDP 调用（M5）。
//
// Storage.* / Browser.grantPermissions 等命令只能在浏览器端点执行，且可带
// browserContextId 精确作用于某个 Context；未实现时依赖这些命令的 M5 能力
// 返回 unsupported_capability。该接口只扩展可选能力，不改变 Transport。
type BrowserCaller interface {
	CallBrowser(ctx context.Context, method string, params interface{}, out interface{}) error
}

// ContextTransport 是 Transport 的可选扩展：提供 browser 级 Context 生命周期。
//
// Transport 未实现该接口时，NewContext 只能返回默认持久 Context；请求
// Isolated=true 必须失败为 unsupported_capability，不能静默退化成单 Context。
type ContextTransport interface {
	CreateBrowserContext(ctx context.Context) (string, error)
	BrowserContexts(ctx context.Context) ([]string, error)
	DisposeBrowserContext(ctx context.Context, id string) error
	// NewTargetIn 在指定 Context 中创建页面；contextID 为空表示默认持久 Context。
	NewTargetIn(ctx context.Context, rawURL, contextID string) (Target, error)
}

// SharedBrowserSessionTransport 声明页面会话复用同一条 browser 级连接。
//
// ContextTransport 只描述 BrowserContext 生命周期，不代表每个 page 连接都共享
// 一条 socket。只有同时实现本接口且 SharedBrowserSession() 返回 true 时，
// Engine 才用 MaxContexts × MaxPagesPerContext 约束 Context owned 页面；
// 其他传输仍保留旧 page 级直连的 3 页预算。
type SharedBrowserSessionTransport interface {
	SharedBrowserSession() bool
}

// FrameSessionConn resolves flattened child sessions from attachment events.
// Transports without it cannot safely operate on out-of-process frames.
type FrameSessionConn interface {
	Conn
	ChildSession(sessionID string) Conn
}
