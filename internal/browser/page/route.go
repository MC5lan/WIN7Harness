package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const (
	// routeEnableTimeout 是注册/清除时对单个 session 发 Fetch.enable/disable 的超时。
	routeEnableTimeout = 3 * time.Second
	// routeQueueCapacity 是 requestPaused 有界队列的默认容量（SPEC-044 慢消费者隔离量级）。
	routeQueueCapacity = 1024
)

// routeQueueCap 是有界队列容量（包级变量便于测试调小）。
var routeQueueCap = routeQueueCapacity

var _ core.Router = (*Context)(nil)
var _ core.Authenticator = (*Context)(nil)

// routeEntry 是注册表中的一条规则：Normalize 后的规则连同编译好的客户端 matcher。
//
// 服务端 Fetch.enable patterns 做第一层过滤；服务端漏掉的请求由客户端
// matcher 兜底匹配（命中与未命中都按 requestPaused 分支处理）。
type routeEntry struct {
	rule core.RouteRule
	// match 是编译好的客户端 URL matcher（** 跨 /、* 段内）。
	match func(string) bool
	// downgraded 标记该规则已被动态只读降级为 block；恢复交互不重置（SPEC-052 AC-4）。
	downgraded bool
}

// routePausedEvent 是一条待处理的 Fetch.requestPaused 事件。
type routePausedEvent struct {
	conn Conn // 暂停发生的 session 连接
	id   string
	url  string
	// method/resourceType 为空时不过滤。
	method  string
	resType string
	// responseStage 表示 Response 阶段暂停（带 responseStatusCode）；本票默认放行。
	responseStage bool
	// auth=true 表示 Fetch.authRequired 认证挑战事件（SPEC-053）。
	auth       bool
	authOrigin string
	authScheme string
	authRealm  string
}

// routeRegistry 是 Context 级路由注册表（按注册序存储，首条命中生效）。
type routeRegistry struct {
	mu      sync.Mutex
	entries []routeEntry

	// 有界队列与消费循环（首个规则注册时启动，ClearRoutes/Close 排空退出）。
	queue  chan routePausedEvent
	stopCh chan struct{}
	doneCh chan struct{}

	// failOpened：队列满时逐出最旧事件同步放行的计数（事件不可丢弃，fail-open）。
	// callFailed：requestPaused 处理中 CDP 调用失败的计数。
	// downgraded：被动态只读降级为 block 的规则数。
	failOpened int64
	callFailed int64
	downgraded int64

	// HTTP Auth 自动应答（SPEC-053）：凭据仅内存持有，不落盘、不写日志。
	authSet      bool
	authUser     string
	authPass     string
	authOrigin   string
	authAttempts map[string]int
}

// RouteStats 是路由拦截的运行统计（供冒烟与工具面读取）。
type RouteStats struct {
	// Rules 是当前注册规则数。
	Rules int `json:"rules"`
	// FailOpened 是队列满时同步放行（fail-open）的事件数。
	FailOpened int64 `json:"fail_opened"`
	// CallFailed 是拦截执行中 CDP 调用失败的次数。
	CallFailed int64 `json:"call_failed"`
	// Downgraded 是被动态只读降级为 block 的规则数（每条规则最多计一次）。
	Downgraded int64 `json:"downgraded"`
}

// RouteStats 返回路由统计快照。
func (c *Context) RouteStats() RouteStats {
	c.routes.mu.Lock()
	rules := len(c.routes.entries)
	c.routes.mu.Unlock()
	return RouteStats{
		Rules:      rules,
		FailOpened: atomic.LoadInt64(&c.routes.failOpened),
		CallFailed: atomic.LoadInt64(&c.routes.callFailed),
		Downgraded: atomic.LoadInt64(&c.routes.downgraded),
	}
}

// routeCount 返回当前规则数。
func (c *Context) routeCount() int {
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	return len(c.routes.entries)
}

// routeInterceptionActive 报告路由或认证自动应答是否需要接管 Fetch 管线。
func (c *Context) routeInterceptionActive() bool {
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	return len(c.routes.entries) > 0 || c.routes.authSet
}

func (c *Context) authActive() bool {
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	return c.routes.authSet
}

// liveRoutePages 返回本 Context 仍存活页面（跳过已关闭页）。
func (c *Context) liveRoutePages() []*Page {
	c.mu.Lock()
	c.pruneClosedLocked()
	out := make([]*Page, 0, len(c.pages))
	for _, cp := range c.pages {
		if p, ok := cp.(*Page); ok {
			out = append(out, p)
		}
	}
	c.mu.Unlock()
	return out
}

// pageSessionConns 枚举单个页面的 root session 与全部 OOPIF 子 session 连接。
func pageSessionConns(p *Page) []Conn {
	if p == nil {
		return nil
	}
	var conns []Conn
	if p.frames != nil {
		p.frames.mu.Lock()
		if p.frames.root != nil && p.frames.root.conn != nil {
			conns = append(conns, p.frames.root.conn)
		}
		for _, s := range p.frames.sessions {
			if s != nil && s.conn != nil {
				conns = append(conns, s.conn)
			}
		}
		p.frames.mu.Unlock()
	} else if p.conn != nil {
		conns = append(conns, p.conn)
	}
	return conns
}

// fetchEnableSnapshot 在同一把 routes.mu 内同时返回"是否需要接管 Fetch 管线"与 Fetch.enable 参数，
// 消除 active 判定与参数快照之间的 ClearRoutes 竞态窗口。
//
// urlPattern 沿用规则 glob 原样（CDP 只认 * 跨任意字符，语义比本项目 glob 宽松，
// 精确过滤由客户端 matcher 兜底）；handleAuthRequests 归 SPEC-053。
func (c *Context) fetchEnableSnapshot() (params map[string]interface{}, active bool) {
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	active = len(c.routes.entries) > 0 || c.routes.authSet
	if c.routes.authSet {
		// 认证自动应答需要全局拦截 authRequired（patterns=*，路由匹配仍由客户端 matcher 兜底）。
		return map[string]interface{}{
			"patterns":           []map[string]interface{}{{"urlPattern": "*"}},
			"handleAuthRequests": true,
		}, active
	}
	patterns := make([]map[string]interface{}, 0, len(c.routes.entries))
	for _, e := range c.routes.entries {
		patterns = append(patterns, map[string]interface{}{"urlPattern": e.rule.Pattern})
	}
	return map[string]interface{}{
		"patterns":           patterns,
		"handleAuthRequests": false,
	}, active
}

// fetchEnableAllSessions 对全部 page 的 root + OOPIF session 逐 conn 发 Fetch.enable。
//
// 单个 conn 失败只记 route_failed 脱敏日志并继续，不中断其余扇出。
func (c *Context) fetchEnableAllSessions(ctx context.Context) {
	params, _ := c.fetchEnableSnapshot()
	for _, p := range c.liveRoutePages() {
		c.fetchEnableConns(ctx, pageSessionConns(p), params)
	}
}

// fetchEnableConns 向一组连接发送同一份 Fetch.enable 参数。
//
// 同时对实现了 RouteClaimSetter 的连接安装"路由接管声明"（live 闭包）：
// 规则清零后闭包自动返回 false，guard 恢复管辖，无需重置。
func (c *Context) fetchEnableConns(ctx context.Context, conns []Conn, params map[string]interface{}) {
	for _, conn := range conns {
		if conn == nil {
			continue
		}
		if setter, ok := conn.(RouteClaimSetter); ok {
			// SPEC-052/053 单所有者仲裁：路由或认证管线活跃时既有 Fetch guard 对该连接让位。
			setter.SetRouteClaim(func() bool { return c.routeInterceptionActive() })
		}
		callCtx, cancel := context.WithTimeout(ctx, routeEnableTimeout)
		err := conn.Call(callCtx, "Fetch.enable", params, nil)
		cancel()
		if err != nil {
			logf("browser: 路由 Fetch.enable 失败（route_failed，已忽略）: %s", redact.Text(err.Error()))
		}
	}
}

// fetchEnableConn 给单个新 session（新建 page 的 root 或新挂载 OOPIF）补发 Fetch 拦截。
func (c *Context) fetchEnableConn(ctx context.Context, conn Conn) {
	if c == nil || conn == nil {
		return
	}
	params, active := c.fetchEnableSnapshot()
	if !active {
		return
	}
	c.fetchEnableConns(ctx, []Conn{conn}, params)
}

// routeRuleMutates 判断规则是否会改写请求或应答（只读模式下 deny 的判据）。
func routeRuleMutates(rule core.RouteRule) bool {
	if rule.Action == core.RouteActionFulfill {
		return true
	}
	return rule.Action == core.RouteActionContinue && rewriteActive(rule.Rewrite)
}

// rewriteActive 判断改写参数是否有实际内容（全零值视作纯放行）。
func rewriteActive(r *core.RewriteOptions) bool {
	if r == nil {
		return false
	}
	return r.URL != "" || r.Method != "" || len(r.Headers) > 0 || r.PostData != ""
}

// AddRoute 注册一条路由规则（core.Router，SPEC-052 阶段 2）。
//
// 顺序：注册前 Normalize（非法返回 route_pattern_invalid）→ 只读 deny
// （fulfill/改写返回 read_only，不写表、无浏览器副作用）→ 上限检查
// （超限返回 route_failed）→ 入表 → 全 session 扇出 Fetch.enable。
// 每次成功注册都会重发 Fetch.enable 刷新服务端 patterns 列表
// （CDP Fetch.enable 的 patterns 是整组覆盖语义）。
func (c *Context) AddRoute(ctx context.Context, rule core.RouteRule) error {
	if c == nil {
		return core.NewRouteFailed("add_route", "上下文未初始化", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked("add_route")
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()

	// 能力门禁 fail closed（仿 HAR 先例）：未声明 CapabilityRoute 直接拒绝。
	if err := c.engine.requireCapability("add_route", "Fetch 路由与 Mock", core.CapabilityRoute); err != nil {
		return err
	}

	norm, err := rule.Normalize()
	if err != nil {
		return err // route_pattern_invalid，注册前 fail fast
	}
	matcher, err := compileRoutePattern(norm.Pattern)
	if err != nil {
		return core.NewRoutePatternInvalid("add_route", err.Error())
	}
	// 只读判定沿用 updateGuardLocked 口径：非 interactive 一律视为只读。
	if c.engine.localFilesReadOnly() && routeRuleMutates(norm) {
		logf("browser.audit route op=add_route result=denied reason=read_only pattern=%s action=%s",
			redact.Text(norm.Pattern), norm.Action)
		return core.NewReadOnly("add_route", "注册路由规则（"+string(norm.Action)+"）")
	}

	c.routes.mu.Lock()
	if len(c.routes.entries) >= core.DefaultMaxRoutes {
		c.routes.mu.Unlock()
		return core.NewRouteFailed("add_route",
			fmt.Sprintf("路由规则数已达上限 %d", core.DefaultMaxRoutes), nil)
	}
	c.routes.entries = append(c.routes.entries, routeEntry{rule: norm, match: matcher})
	c.startRouteConsumerLocked()
	c.routes.mu.Unlock()

	c.fetchEnableAllSessions(ctx)
	return nil
}

// ClearRoutes 清空全部路由规则，并对全部 session 发 Fetch.disable（core.Router）。
//
// 空注册表时幂等无副作用；关闭的 Context 返回 detached。
func (c *Context) ClearRoutes(ctx context.Context) error {
	if c == nil {
		return core.NewRouteFailed("clear_routes", "上下文未初始化", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked("clear_routes")
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()

	// 能力门禁 fail closed：与 AddRoute 同口径。
	if err := c.engine.requireCapability("clear_routes", "Fetch 路由与 Mock", core.CapabilityRoute); err != nil {
		return err
	}

	c.routes.mu.Lock()
	had := len(c.routes.entries) > 0
	c.routes.entries = nil
	authStillActive := c.routes.authSet
	c.routes.mu.Unlock()
	if !had {
		return nil
	}
	if authStillActive {
		// 路由清空但认证自动应答仍绑定：保持消费循环，重发带 handleAuthRequests 的全量拦截。
		c.fetchEnableAllSessions(ctx)
		return nil
	}
	// 先排空消费循环（未决事件 fail-open 放行），再恢复 guard 的原始全量拦截。
	c.stopRouteConsumer()
	c.restoreGuardFetchAllSessions(ctx)
	return nil
}

// restoreGuardFetchAllSessions 恢复 guard 的原始全量 Fetch.enable（不发送 Fetch.disable，
// 避免只读保护静默消失；此时 claim 闭包已回 false，guard 重新接管 requestPaused）。
func (c *Context) restoreGuardFetchAllSessions(ctx context.Context) {
	for _, p := range c.liveRoutePages() {
		for _, conn := range pageSessionConns(p) {
			if conn == nil {
				continue
			}
			callCtx, cancel := context.WithTimeout(ctx, routeEnableTimeout)
			err := conn.Call(callCtx, "Fetch.enable", map[string]interface{}{
				"patterns":           []map[string]interface{}{{"urlPattern": "*"}},
				"handleAuthRequests": false,
			}, nil)
			cancel()
			if err != nil {
				logf("browser: 路由 Fetch.enable 恢复 guard 失败（route_failed，已忽略）: %s", redact.Text(err.Error()))
			}
		}
	}
}

// SetHTTPAuth 绑定 HTTP Auth 凭据并开启认证挑战自动应答（core.Authenticator，SPEC-053）。
//
// 凭据仅内存持有，只绑定当前 Context；只读模式返回 read_only 且无副作用。
func (c *Context) SetHTTPAuth(ctx context.Context, cred core.AuthCredential) error {
	if c == nil {
		return core.NewAuthFailed("set_http_auth", "上下文未初始化", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked("set_http_auth")
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()
	if err := c.engine.requireCapability("set_http_auth", "HTTP Auth 自动应答", core.CapabilityAuth); err != nil {
		return err
	}
	if c.engine.localFilesReadOnly() {
		logf("browser.audit auth op=set_http_auth result=denied reason=read_only")
		return core.NewReadOnly("set_http_auth", "HTTP Auth 自动应答")
	}
	if strings.TrimSpace(cred.Username) == "" {
		return core.NewAuthFailed("set_http_auth", "用户名不能为空", nil)
	}
	normalizedOrigin, err := core.NormalizePermissionOrigin(cred.Origin)
	if err != nil {
		return core.NewAuthFailed("set_http_auth", "origin 无效: "+err.Error(), nil)
	}
	c.routes.mu.Lock()
	c.routes.authSet = true
	c.routes.authUser = cred.Username
	c.routes.authPass = cred.Password
	c.routes.authOrigin = normalizedOrigin
	c.routes.authAttempts = map[string]int{}
	c.startRouteConsumerLocked()
	c.routes.mu.Unlock()
	logf("browser.audit auth op=set_http_auth result=allowed")
	c.fetchEnableAllSessions(ctx)
	return nil
}

// ClearHTTPAuth 注销已绑定的 HTTP Auth 凭据并恢复默认认证行为（core.Authenticator，SPEC-053）。
// 恢复默认状态属于清理路径，只读模式下也允许。
func (c *Context) ClearHTTPAuth(ctx context.Context) error {
	if c == nil {
		return core.NewAuthFailed("clear_http_auth", "上下文未初始化", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked("clear_http_auth")
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()
	if err := c.engine.requireCapability("clear_http_auth", "HTTP Auth 自动应答", core.CapabilityAuth); err != nil {
		return err
	}
	c.routes.mu.Lock()
	was := c.routes.authSet
	c.routes.authSet = false
	c.routes.authUser = ""
	c.routes.authPass = ""
	c.routes.authOrigin = ""
	c.routes.authAttempts = nil
	routesLeft := len(c.routes.entries) > 0
	c.routes.mu.Unlock()
	if !was {
		return nil
	}
	logf("browser.audit auth op=clear_http_auth result=allowed")
	if routesLeft {
		c.fetchEnableAllSessions(ctx)
		return nil
	}
	c.stopRouteConsumer()
	c.restoreGuardFetchAllSessions(ctx)
	return nil
}

// Routes 返回当前规则的注册序副本；外部修改不影响内部状态（core.Router）。
func (c *Context) Routes() []core.RouteRule {
	if c == nil {
		return nil
	}
	c.routes.mu.Lock()
	defer c.routes.mu.Unlock()
	out := make([]core.RouteRule, 0, len(c.routes.entries))
	for _, e := range c.routes.entries {
		out = append(out, e.rule)
	}
	return out
}

// setOwnerContext 把页面归属到 Context（Fetch 拦截按 Context 扇出）。
func (p *Page) setOwnerContext(c *Context) {
	p.mu.Lock()
	p.ownerCtx = c
	p.mu.Unlock()
}

// ownerContext 返回页面所属 Context；非 Context owned 页面为 nil。
func (p *Page) ownerContext() *Context {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ownerCtx
}

// OwnerContext 是 ownerContext 的导出入口（供装配层访问 Context 级 M4 能力）。
func (p *Page) OwnerContext() *Context { return p.ownerContext() }

// ---- requestPaused 事件分发（SPEC-052 阶段 3）----

// routeObservePaused 解析 Fetch.requestPaused 事件并投递进所属 Context 的有界队列。
//
// reader goroutine 内调用，绝不阻塞：队列满时逐出最旧事件同步 fail-open 放行。
func (p *Page) routeObservePaused(s *frameSession, raw json.RawMessage) {
	if p == nil {
		return
	}
	var ev struct {
		RequestID string `json:"requestId"`
		Request   struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
		ResourceType       string `json:"resourceType"`
		ResponseStatusCode int    `json:"responseStatusCode"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
		return
	}
	conn := p.conn
	if s != nil && s.conn != nil {
		conn = s.conn
	}
	if conn == nil {
		return
	}
	paused := routePausedEvent{
		conn: conn, id: ev.RequestID,
		url: ev.Request.URL, method: ev.Request.Method, resType: ev.ResourceType,
		responseStage: ev.ResponseStatusCode != 0,
	}
	c := p.ownerContext()
	if c == nil {
		// 无归属 Context（防御）：直接放行，不挂死请求。
		routePassConn(conn, paused.id)
		return
	}
	c.routeEnqueue(paused)
}

// routeObserveAuth 解析 Fetch.authRequired 认证挑战事件并投递进所属 Context 的队列（SPEC-053）。
func (p *Page) routeObserveAuth(s *frameSession, raw json.RawMessage) {
	if p == nil {
		return
	}
	var ev struct {
		RequestID string `json:"requestId"`
		Request   struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
		ResourceType  string `json:"resourceType"`
		AuthChallenge struct {
			Origin string `json:"origin"`
			Scheme string `json:"scheme"`
			Realm  string `json:"realm"`
			Source string `json:"source"`
		} `json:"authChallenge"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
		return
	}
	conn := p.conn
	if s != nil && s.conn != nil {
		conn = s.conn
	}
	if conn == nil {
		return
	}
	paused := routePausedEvent{
		conn: conn, id: ev.RequestID,
		url: ev.Request.URL, method: ev.Request.Method, resType: ev.ResourceType,
		auth: true, authOrigin: ev.AuthChallenge.Origin,
		authScheme: ev.AuthChallenge.Scheme, authRealm: ev.AuthChallenge.Realm,
	}
	c := p.ownerContext()
	if c == nil {
		// 无归属 Context（防御）：空应答放行，不挂死。
		routeAuthContinueConn(conn, paused.id, "Default", "", "")
		return
	}
	c.routeEnqueue(paused)
}

// routeAuthContinueConn 在无 Context 归属时以默认应答放行认证挑战。
func routeAuthContinueConn(conn Conn, requestID, response, user, pass string) {
	if conn == nil || requestID == "" {
		return
	}
	challenge := map[string]interface{}{"response": response}
	if response == "ProvideCredentials" {
		challenge["username"] = user
		challenge["password"] = pass
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := conn.Call(callCtx, "Fetch.continueWithAuth", map[string]interface{}{
		"requestId":             requestID,
		"authChallengeResponse": challenge,
	}, nil)
	cancel()
	if err != nil {
		logf("browser: %s", redact.Text(core.NewAuthFailed("continue_with_auth", "应答认证挑战失败", err).Error()))
	}
}

// routePassConn 在无 Context 归属时对单个连接放行请求。
func routePassConn(conn Conn, requestID string) {
	if conn == nil || requestID == "" {
		return
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := conn.Call(callCtx, "Fetch.continueRequest", map[string]interface{}{"requestId": requestID}, nil)
	cancel()
	if err != nil {
		logf("browser: 路由放行失败（route_failed，已忽略）: %s", redact.Text(err.Error()))
	}
}

// startRouteConsumerLocked 启动消费 goroutine（调用方持有 routes.mu）。
func (c *Context) startRouteConsumerLocked() {
	if c.routes.queue != nil {
		return
	}
	c.routes.queue = make(chan routePausedEvent, routeQueueCap)
	c.routes.stopCh = make(chan struct{})
	c.routes.doneCh = make(chan struct{})
	go c.routeConsumeLoop(c.routes.queue, c.routes.stopCh, c.routes.doneCh)
}

// stopRouteConsumer 排空队列并等待消费 goroutine 退出；未启动时幂等。
//
// 未决事件由消费侧 fail-open 放行，不留挂死请求。
func (c *Context) stopRouteConsumer() {
	c.routes.mu.Lock()
	if c.routes.queue == nil {
		c.routes.mu.Unlock()
		return
	}
	queue, stop, done := c.routes.queue, c.routes.stopCh, c.routes.doneCh
	c.routes.queue = nil
	c.routes.stopCh = nil
	c.routes.doneCh = nil
	close(stop)
	c.routes.mu.Unlock()
	<-done
	_ = queue
}

// routeEnqueue 把 requestPaused 事件投递进有界队列。
//
// 事件不可丢弃：队列满时逐出最旧未处理事件同步 fail-open 放行并计数告警。
func (c *Context) routeEnqueue(ev routePausedEvent) {
	c.routes.mu.Lock()
	queue, stop := c.routes.queue, c.routes.stopCh
	c.routes.mu.Unlock()
	if queue == nil || stop == nil {
		if ev.auth {
			c.routeAuthContinue(ev, "Default", "", "")
		} else {
			c.routePass(ev)
		}
		return
	}
	for {
		select {
		case queue <- ev:
			return
		default:
		}
		// 队列满：同步放行最旧事件，再重试投递。
		select {
		case <-stop:
			if ev.auth {
				c.routeAuthContinue(ev, "Default", "", "")
			} else {
				c.routePass(ev)
			}
			return
		case oldest := <-queue:
			atomic.AddInt64(&c.routes.failOpened, 1)
			if oldest.auth {
				c.routeAuthContinue(oldest, "Default", "", "")
			} else {
				c.routePass(oldest)
			}
		default:
			// 消费者刚好清空队列：回到投递重试。
		}
	}
}

// routeConsumeLoop 是每个 Context 一个的事件消费 goroutine。
func (c *Context) routeConsumeLoop(queue <-chan routePausedEvent, stop chan struct{}, done chan struct{}) {
	defer close(done)
	for {
		select {
		case ev := <-queue:
			c.routeHandlePaused(ev)
		case <-stop:
			// 排空剩余事件：fail-open 放行，不留挂死请求。
			for {
				select {
				case ev := <-queue:
					if ev.auth {
						c.routeAuthContinue(ev, "Default", "", "")
					} else {
						c.routePass(ev)
					}
					continue
				default:
				}
				return
			}
		}
	}
}

// routeAuthContinue 以某形态应答 Fetch.authRequired（凭据只作为 CDP 参数发送，不写日志）。
func (c *Context) routeAuthContinue(ev routePausedEvent, response, user, pass string) {
	if ev.conn == nil || ev.id == "" {
		return
	}
	challenge := map[string]interface{}{"response": response}
	if response == "ProvideCredentials" {
		challenge["username"] = user
		challenge["password"] = pass
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := ev.conn.Call(callCtx, "Fetch.continueWithAuth", map[string]interface{}{
		"requestId":             ev.id,
		"authChallengeResponse": challenge,
	}, nil)
	cancel()
	if err != nil {
		atomic.AddInt64(&c.routes.callFailed, 1)
		logf("browser: %s", redact.Text(core.NewAuthFailed("continue_with_auth", "应答认证挑战失败", err).Error()))
	}
}

// routeHandleAuth 处理认证挑战：仅在挑战 origin 合法、命中显式绑定 origin（若有）
// 且通过引擎 URL 白名单、同时同一 realm 未达上限时 ProvideCredentials；
// 否则以 Default 空应答放行 401，避免跨源凭据泄漏与死循环。
func (c *Context) routeHandleAuth(ev routePausedEvent) {
	if ev.conn == nil || ev.id == "" {
		return
	}
	key := strings.ToLower(ev.authOrigin) + "\x00" + strings.ToLower(ev.authScheme) + "\x00" + ev.authRealm
	c.routes.mu.Lock()
	enabled := c.routes.authSet
	user, pass, boundOrigin := c.routes.authUser, c.routes.authPass, c.routes.authOrigin
	c.routes.mu.Unlock()
	if !enabled {
		logf("browser.audit auth op=continue_with_auth result=default reason=no_credentials realm=%s", redact.Text(ev.authRealm))
		c.routeAuthContinue(ev, "Default", "", "")
		return
	}
	challengeOrigin, err := core.NormalizeOrigin(ev.authOrigin)
	if err != nil {
		logf("browser.audit auth op=continue_with_auth result=default reason=invalid_origin realm=%s origin=%s",
			redact.Text(ev.authRealm), redact.Text(ev.authOrigin))
		c.routeAuthContinue(ev, "Default", "", "")
		return
	}
	if boundOrigin != "" && !strings.EqualFold(challengeOrigin, boundOrigin) {
		logf("browser.audit auth op=continue_with_auth result=default reason=origin_mismatch realm=%s origin=%s",
			redact.Text(ev.authRealm), redact.Text(challengeOrigin))
		c.routeAuthContinue(ev, "Default", "", "")
		return
	}
	if c.engine != nil {
		if err := c.engine.checkURL(challengeOrigin); err != nil {
			logf("browser.audit auth op=continue_with_auth result=default reason=origin_not_allowed realm=%s origin=%s",
				redact.Text(ev.authRealm), redact.Text(challengeOrigin))
			c.routeAuthContinue(ev, "Default", "", "")
			return
		}
	}
	c.routes.mu.Lock()
	provide, overLimit := false, false
	if c.routes.authSet && c.routes.authUser == user && c.routes.authPass == pass && c.routes.authOrigin == boundOrigin {
		if c.routes.authAttempts == nil {
			c.routes.authAttempts = map[string]int{}
		}
		if attempts := c.routes.authAttempts[key]; attempts < core.AuthMaxAttempts {
			c.routes.authAttempts[key] = attempts + 1
			provide = true
		} else {
			overLimit = true
		}
	}
	c.routes.mu.Unlock()
	if provide {
		logf("browser.audit auth op=continue_with_auth result=provide_credentials realm=%s", redact.Text(ev.authRealm))
		c.routeAuthContinue(ev, "ProvideCredentials", user, pass)
		return
	}
	if overLimit {
		logf("browser.audit auth op=continue_with_auth result=default reason=retry_limit attempts=%d realm=%s origin=%s",
			core.AuthMaxAttempts, redact.Text(ev.authRealm), redact.Text(ev.authOrigin))
	} else {
		logf("browser.audit auth op=continue_with_auth result=default reason=no_credentials realm=%s", redact.Text(ev.authRealm))
	}
	c.routeAuthContinue(ev, "Default", "", "")
}

// routePass 空参放行单个暂停请求（未命中/allow/防御路径共用）。
func (c *Context) routePass(ev routePausedEvent) {
	if ev.conn == nil || ev.id == "" {
		return
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := ev.conn.Call(callCtx, "Fetch.continueRequest", map[string]interface{}{"requestId": ev.id}, nil)
	cancel()
	if err != nil {
		atomic.AddInt64(&c.routes.callFailed, 1)
		logf("browser: %s", redact.Text(core.NewRouteFailed("route", "放行请求失败", err).Error()))
	}
}

// routeBlock 以 BlockedByClient 中断单个暂停请求。
func (c *Context) routeBlock(ev routePausedEvent) {
	if ev.conn == nil || ev.id == "" {
		return
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := ev.conn.Call(callCtx, "Fetch.failRequest", map[string]interface{}{
		"requestId":   ev.id,
		"errorReason": "BlockedByClient",
	}, nil)
	cancel()
	if err != nil {
		atomic.AddInt64(&c.routes.callFailed, 1)
		logf("browser: %s", redact.Text(core.NewRouteFailed("route", "中断请求失败", err).Error()))
	}
}

// routeHandlePaused 按注册序匹配并执行命中的 action。
func (c *Context) routeHandlePaused(ev routePausedEvent) {
	if ev.conn == nil || ev.id == "" {
		return
	}
	if ev.auth {
		c.routeHandleAuth(ev)
		return
	}
	// Response 阶段暂停本票默认放行（只处理请求阶段）。
	if ev.responseStage {
		c.routePass(ev)
		return
	}
	c.routes.mu.Lock()
	snapshot := append([]routeEntry(nil), c.routes.entries...)
	stop := c.routes.stopCh
	c.routes.mu.Unlock()
	if len(snapshot) == 0 {
		// 防御：注册表已空（如认证接管期间无规则）→ 同样经过 guard 语义放行/拦截。
		c.routeGuardDispatch(ev)
		return
	}
	matched := -1
	for i := range snapshot {
		e := snapshot[i]
		if e.match == nil || !e.match(ev.url) {
			continue
		}
		if e.rule.Method != "" && !strings.EqualFold(e.rule.Method, ev.method) {
			continue
		}
		if e.rule.ResourceType != "" && !strings.EqualFold(e.rule.ResourceType, ev.resType) {
			continue
		}
		matched = i
		break
	}
	// guard 让位期间由路由管线接管同等保护语义（SPEC-049 决策表 R3/R4/R5 的运行时路径）：
	// 未命中与 allow-action 都先过 guard 语义再决定放行/拦截，不产生保护空窗。
	if matched < 0 {
		c.routeGuardDispatch(ev)
		return
	}
	rule := snapshot[matched].rule
	switch rule.Action {
	case core.RouteActionAllow:
		c.routeGuardDispatch(ev)
	case core.RouteActionBlock:
		c.routeBlock(ev)
	case core.RouteActionFulfill:
		if snapshot[matched].downgraded {
			// 已降级的规则维持 block（恢复交互不自动还原）。
			c.routeBlock(ev)
			return
		}
		if c.engine.localFilesReadOnly() {
			c.routeDowngrade(matched, rule, ev)
			return
		}
		c.routeFulfill(ev, rule.Fulfill, stop)
	case core.RouteActionContinue:
		if !rewriteActive(rule.Rewrite) {
			// 纯放行与 allow 等价：必须继续执行 guard 语义（只读方法/主文档白名单），
			// 否则只读模式下的 PUT/DELETE/PATCH 会借 continue 规则绕过拦截。
			c.routeGuardDispatch(ev)
			return
		}
		if snapshot[matched].downgraded {
			c.routeBlock(ev)
			return
		}
		if c.engine.localFilesReadOnly() {
			c.routeDowngrade(matched, rule, ev)
			return
		}
		c.routeContinueRewrite(ev, rule.Rewrite)
	default:
		c.routePass(ev)
	}
}

// routeDowngrade 把 fulfill/改写规则降级为 block 执行，并按规则写一次性审计。
//
// 降级标记持久（恢复交互不重置、不自动还原）；Clear 后重新注册的规则是全新条目。
func (c *Context) routeDowngrade(idx int, rule core.RouteRule, ev routePausedEvent) {
	c.routes.mu.Lock()
	fresh := false
	if idx < len(c.routes.entries) && !c.routes.entries[idx].downgraded {
		c.routes.entries[idx].downgraded = true
		fresh = true
	}
	c.routes.mu.Unlock()
	if fresh {
		atomic.AddInt64(&c.routes.downgraded, 1)
		logf("browser.audit route op=fetch_paused result=downgraded reason=read_only pattern=%s action=%s",
			redact.Text(rule.Pattern), rule.Action)
	}
	c.routeBlock(ev)
}

// routeFulfill 在 Delay 到期后以自定义应答 fulfill 请求。
func (c *Context) routeFulfill(ev routePausedEvent, opt *core.FulfillOptions, stop chan struct{}) {
	if opt == nil {
		c.routePass(ev)
		return
	}
	if opt.Delay > 0 {
		timer := time.NewTimer(opt.Delay)
		select {
		case <-timer.C:
		case <-stop:
			timer.Stop()
			// 关停时提前退出并放行未决事件。
			c.routePass(ev)
			return
		}
	}
	contentType := opt.ContentType
	if contentType == "" {
		contentType = inferRouteContentType(opt.Body)
	}
	headers := make([]map[string]interface{}, 0, len(opt.Headers)+1)
	seenType := false
	for _, h := range opt.Headers {
		if strings.EqualFold(h.Name, "Content-Type") {
			seenType = true
		}
		headers = append(headers, map[string]interface{}{"name": h.Name, "value": h.Value})
	}
	if !seenType {
		headers = append(headers, map[string]interface{}{"name": "Content-Type", "value": contentType})
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	// CDP 字段名注意：fulfillRequest 的响应头参数是 responseHeaders（非 headers），
	// body 是 binary 必须 base64。
	err := ev.conn.Call(callCtx, "Fetch.fulfillRequest", map[string]interface{}{
		"requestId":       ev.id,
		"responseCode":    opt.ResponseCode,
		"responseHeaders": headers,
		"body":            base64.StdEncoding.EncodeToString(opt.Body),
	}, nil)
	cancel()
	if err != nil {
		atomic.AddInt64(&c.routes.callFailed, 1)
		logf("browser: %s", redact.Text(core.NewRouteFailed("route", "Mock 应答失败", err).Error()))
	}
}

// routeContinueRewrite 改写请求后放行；缺省字段不传（表示不改）。
// 改写后的 URL 必须为 http/https 且通过引擎 URL 白名单，Document 请求原地址也须通过 guard 校验。
func (c *Context) routeContinueRewrite(ev routePausedEvent, r *core.RewriteOptions) {
	if r == nil {
		c.routeGuardDispatch(ev)
		return
	}
	params := map[string]interface{}{"requestId": ev.id}
	if r.URL != "" {
		rewritten := resolveRewriteURL(ev.url, r.URL)
		u, err := url.Parse(strings.TrimSpace(rewritten))
		scheme := ""
		if u != nil {
			scheme = strings.ToLower(strings.TrimSpace(u.Scheme))
		}
		if err != nil || (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Hostname()) == "" {
			logf("browser.audit route op=continue_rewrite result=blocked reason=invalid_scheme url=%s", redact.URL(rewritten))
			c.routeBlock(ev)
			return
		}
		if c.engine != nil {
			if err := c.engine.checkURL(rewritten); err != nil {
				logf("browser.audit route op=continue_rewrite result=blocked reason=url_not_allowed url=%s", redact.URL(rewritten))
				c.routeBlock(ev)
				return
			}
		}
		params["url"] = rewritten
	} else if strings.EqualFold(ev.resType, "Document") && !c.routeGuardVerdict(ev) {
		logf("browser.audit route op=continue_rewrite result=blocked reason=guard_denied url=%s", redact.URL(ev.url))
		c.routeBlock(ev)
		return
	}
	if r.Method != "" {
		params["method"] = r.Method
	}
	if len(r.Headers) > 0 {
		headers := make([]map[string]interface{}, 0, len(r.Headers))
		for _, h := range r.Headers {
			headers = append(headers, map[string]interface{}{"name": h.Name, "value": h.Value})
		}
		params["headers"] = headers
	}
	if r.PostData != "" {
		// CDP 的 continueRequest.postData 是 binary 类型：必须 base64 编码。
		params["postData"] = base64.StdEncoding.EncodeToString([]byte(r.PostData))
	}
	callCtx, cancel := context.WithTimeout(context.Background(), routeEnableTimeout)
	err := ev.conn.Call(callCtx, "Fetch.continueRequest", params, nil)
	cancel()
	if err != nil {
		atomic.AddInt64(&c.routes.callFailed, 1)
		logf("browser: %s", redact.Text(core.NewRouteFailed("route", "改写请求失败", err).Error()))
	}
}

// resolveRewriteURL 把相对改写目标按原请求 URL 解析成绝对 URL（Fetch.continueRequest 要求绝对 URL）。
func resolveRewriteURL(reqURL, rewrite string) string {
	u, err := url.Parse(rewrite)
	if err == nil && u.IsAbs() {
		return rewrite
	}
	base, err := url.Parse(reqURL)
	if err != nil || !base.IsAbs() {
		return rewrite
	}
	ref, err := url.Parse(rewrite)
	if err != nil {
		return rewrite
	}
	return base.ResolveReference(ref).String()
}

// inferRouteContentType 按 body 推断媒体类型：
// 合法 UTF-8 文本先试 JSON，否则 text/plain；非 UTF-8 一律 octet-stream。
func inferRouteContentType(body []byte) string {
	if !utf8.Valid(body) {
		return "application/octet-stream"
	}
	if json.Valid(body) {
		return "application/json"
	}
	return "text/plain; charset=utf-8"
}

// routeGuardAllows 镜像 cdp 侧 guard 的 DecideFetchAction 语义（page 包内实现，
// 不得 import browser 包）：①Document 且非 about:/data: 时校验导航白名单
// （复用 Engine.checkURL，与 Goto 的既有校验同一入口）；②只读模式拦
// PUT/DELETE/PATCH，POST 看 blockPost；③其余放行。
func routeGuardAllows(mode string, blockPost bool, checkURL func(string) error, method, reqURL, resourceType string) bool {
	if strings.EqualFold(resourceType, "Document") {
		low := strings.ToLower(strings.TrimSpace(reqURL))
		if low != "about:blank" && !strings.HasPrefix(low, "data:") {
			if err := checkURL(reqURL); err != nil {
				return false
			}
		}
	}
	if strings.EqualFold(mode, "readonly") {
		switch strings.ToUpper(strings.TrimSpace(method)) {
		case "PUT", "DELETE", "PATCH":
			return false
		case "POST":
			if blockPost {
				return false
			}
		}
	}
	return true
}

// routeGuardVerdict 以当前 guard 策略快照判定单个暂停请求是否满足 guard 语义。
//
// 策略来源与 installGuard 的 fallback 一致：动态 policy 优先，
// 无 policy 时回退 EngineOptions 的 ReadOnly/BlockPost。
func (c *Context) routeGuardVerdict(ev routePausedEvent) bool {
	mode, blockPost := "interactive", c.engine.opts.BlockPost
	if current := c.engine.guardPolicy(); current != nil {
		mode, blockPost, _ = current()
	} else if c.engine.opts.ReadOnly {
		mode = "readonly"
	}
	return routeGuardAllows(mode, blockPost, c.engine.checkURL, ev.method, ev.url, ev.resType)
}

// routeGuardDispatch 处理"未命中或 allow-action"的事件：先过 guard 语义，
// 不满足则按 guard 同款 BlockedByClient 拦截（guard 让位期间无保护空窗）。
func (c *Context) routeGuardDispatch(ev routePausedEvent) {
	if c.routeGuardVerdict(ev) {
		c.routePass(ev)
		return
	}
	logf("browser: 路由接管期间 guard 拦截: %s %s", strings.ToUpper(strings.TrimSpace(ev.method)), redact.Text(ev.url))
	c.routeBlock(ev)
}
