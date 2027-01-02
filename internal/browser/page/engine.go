package page

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
)

// discoveryInterval 是多 Page/popup 的轮询周期。
//
// 采用 page 级直连时没有 browser 级 session 路由（ADR-004 的 M2 方案），
// 用 /json/list + Target.getTargets 轮询是最稳的发现方式；250ms 对
// "点击后新标签出现"足够快，也不会给 Win7 带来明显压力。
const discoveryInterval = 250 * time.Millisecond

// maxAttachedPages 是旧 page 级直连传输以及非 Context 动态页面的纳管上限。
//
// Manager 自己还有 1 条主 CDP 连接，旧直连模式下总连接数 ≤4（Win7 x86 上实测的稳定区间）。
// 只有声明 SharedBrowserSessionTransport 且返回 true 的 ContextTransport 才复用单条
// browser socket：Context owned 页面按 MaxContexts / MaxPagesPerContext 单独限额，
// 非 Context 页面（发现/AttachPage）继续使用 maxAttachedPages，两种配额互不挤占。
const maxAttachedPages = 3

// logf 是可选日志钩子，由装配层注入 core.Logf。
//
// page 包不 import 父包（ADR-003），默认静默；这样 panic 等异常仍能被记录，
// 又不会形成依赖方向问题。
var logf = func(format string, args ...interface{}) {}

// SetLogf 安装日志钩子；传 nil 时保持原值。
func SetLogf(fn func(format string, args ...interface{})) {
	if fn != nil {
		logf = fn
	}
}

// Engine 是 core.Engine 的真实实现：通过 Transport 发现/连接页面目标。
//
// 它不启动浏览器进程：进程与 profile 归装配层（Manager 或测试）所有，
// 这样 browser_open/observe/act 能复用同一个浏览器实例（SPEC-026）。
type Engine struct {
	opts core.EngineOptions
	tr   Transport
	name string

	// localPaths 由 opts.AllowedLocalPaths 惰性构建一次；白名单变化由装配层重建 Engine。
	localPathOnce sync.Once
	localPaths    *LocalPathPolicy

	// policy 是动态守卫策略（只读/白名单）。每次请求都会调用，
	// 避免把配置在引擎创建时快照下来导致"改设置必须重启浏览器"。
	policyMu sync.RWMutex
	policy   GuardPolicy

	// downloadPolicyMu 串行化只读策略切换与下载配置下发，避免 deny/allow 反向覆盖。
	// downloadGuardReadOnly 记录当前页面是否处于由本引擎下发的下载 deny 状态。
	downloadPolicyMu      sync.Mutex
	downloadGuardReadOnly bool

	mu          sync.Mutex
	contexts    []*Context
	attachedCtx *Context
	pages       map[string]*Page
	known       map[string]bool
	activeID    string
	closed      bool
	stop        chan struct{}
	stopOnce    sync.Once

	downloadDefaultOnce sync.Once
	downloadDefault     *downloadScope
}

// GuardPolicy 返回当前生效的只读/白名单策略。
type GuardPolicy func() (mode string, blockPost bool, allowedHosts []string)

// NewEngine 构造引擎并启动目标发现循环。
func NewEngine(opts core.EngineOptions, tr Transport) *Engine {
	return NewEngineWithGuardPolicy(opts, tr, nil)
}

// NewEngineWithGuardPolicy 构造引擎并安装动态守卫策略。
//
// policy 为空时退回 EngineOptions 里的静态值（测试/无 Manager 的场景）。
func NewEngineWithGuardPolicy(opts core.EngineOptions, tr Transport, policy GuardPolicy) *Engine {
	opts = opts.Normalize()
	if opts.ArtifactsDir != "" {
		// 启动时先清一次过期产物：即使之后没有新的失败，也不会无限累积。
		pruneArtifactDirs(opts.ArtifactsDir, opts.ArtifactsRetentionDays, time.Now())
	}
	name := opts.Name
	if name == "" {
		name = "cdp"
	}
	e := &Engine{
		opts:   opts,
		tr:     tr,
		name:   name,
		policy: policy,
		pages:  map[string]*Page{},
		known:  map[string]bool{},
		stop:   make(chan struct{}),
	}
	go e.discoveryLoop()
	go e.reapLoop()
	return e
}

// SetGuardPolicy 替换动态守卫策略；新建的页面连接与已安装的 guard 都会读到新值。
func (e *Engine) SetGuardPolicy(policy GuardPolicy) {
	if e == nil {
		return
	}
	e.downloadPolicyMu.Lock()
	defer e.downloadPolicyMu.Unlock()
	e.policyMu.Lock()
	e.policy = policy
	e.policyMu.Unlock()
	e.reconcileDownloadGuardLocked()
}

// reconcileDownloadGuardLocked 在持有 downloadPolicyMu 时同步当前策略到浏览器下载行为。
func (e *Engine) reconcileDownloadGuardLocked() {
	pages := e.Pages()
	if e.localFilesReadOnly() {
		for _, p := range pages {
			p.enforceReadOnlyDownloadGuardLocked()
		}
		e.downloadGuardReadOnly = true
		return
	}
	if !e.downloadGuardReadOnly {
		return
	}
	for _, p := range pages {
		p.restoreInteractiveDownloadGuardLocked()
	}
	e.downloadGuardReadOnly = false
}

func (e *Engine) guardPolicy() GuardPolicy {
	e.policyMu.RLock()
	defer e.policyMu.RUnlock()
	return e.policy
}

// Name 返回引擎标识。
func (e *Engine) Name() string { return e.name }

// Timeouts 返回生效超时。
func (e *Engine) Timeouts() core.Timeouts { return e.opts.Timeouts }

// Options 返回引擎参数。
func (e *Engine) Options() core.EngineOptions { return e.opts }

// requireCapability 按 core 能力声明放行；未声明时立即返回可定位的 unsupported_capability，
// 不进入任何可能退化成单 Context、主文档解析或无关注册的路径。
func (e *Engine) hasCapability(want core.Capability) bool {
	return e != nil && e.opts.Capabilities.Has(want)
}

func (e *Engine) requireCapability(op, capability string, want core.Capability) error {
	if e.hasCapability(want) {
		return nil
	}
	return core.NewUnsupportedChromium109(op, capability)
}

func (p *Page) hasCapability(want core.Capability) bool {
	return p != nil && p.engine.hasCapability(want)
}

func (p *Page) requireCapability(op, capability string, want core.Capability) error {
	if p == nil {
		return core.NewUnsupportedChromium109(op, capability)
	}
	return p.engine.requireCapability(op, capability, want)
}

// callBrowser 通过可选 BrowserCaller 执行 browser 级 CDP 调用（M5 存储/权限）。
func (e *Engine) callBrowser(ctx context.Context, method string, params interface{}, out interface{}) error {
	if e == nil {
		return core.NewUnsupported(method, "浏览器级 CDP 调用（引擎未初始化）")
	}
	caller, ok := e.tr.(BrowserCaller)
	if !ok {
		return core.NewUnsupported(method, "浏览器级 CDP 调用（当前传输未实现 BrowserCaller）")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return caller.CallBrowser(ctx, method, params, out)
}

// NewContext 创建上下文。
//
// 零值 ContextOptions 返回默认持久 Context（复用 user-data-dir，登录窗口使用）；
// Isolated=true 时通过 Target.createBrowserContext 创建临时隔离 Context。
func (e *Engine) NewContext(ctx context.Context, opt core.ContextOptions) (core.Context, error) {
	if err := e.validateContextOptions(opt); err != nil {
		return nil, err
	}
	if !opt.Isolated {
		raw, err := e.defaultContext(opt)
		if err != nil {
			return nil, err
		}
		c := raw.(*Context)
		if err := c.initStorageState(ctx, opt.StorageState); err != nil {
			_ = c.Close(ctx)
			return nil, err
		}
		if err := c.initPermissions(ctx, opt.Permissions); err != nil {
			_ = c.Close(ctx)
			return nil, err
		}
		return c, nil
	}
	if err := e.requireCapability("new_context", "Context 隔离", core.CapabilityContextIsolation); err != nil {
		return nil, err
	}
	tr, ok := e.tr.(ContextTransport)
	if !ok {
		return nil, contextUnsupported("new_context")
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, core.NewClosed("new_context", "引擎")
	}
	if len(e.contexts) >= e.maxContexts() {
		e.mu.Unlock()
		return nil, contextLimitError("new_context", "Context 数量", e.maxContexts())
	}
	e.mu.Unlock()

	id, err := tr.CreateBrowserContext(ctx)
	if err != nil {
		return nil, contextCreateError("new_context", err)
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = tr.DisposeBrowserContext(ctx, id)
		return nil, core.NewClosed("new_context", "引擎")
	}
	// 并发创建时重新检查上限；超出时立即倒掉刚建的 Context，避免泄漏。
	if len(e.contexts) >= e.maxContexts() {
		e.mu.Unlock()
		_ = tr.DisposeBrowserContext(ctx, id)
		return nil, contextLimitError("new_context", "Context 数量", e.maxContexts())
	}
	c := newContext(e, opt, id)
	e.contexts = append(e.contexts, c)
	e.mu.Unlock()
	if err := c.initStorageState(ctx, opt.StorageState); err != nil {
		_ = c.Close(ctx)
		return nil, err
	}
	if err := c.initPermissions(ctx, opt.Permissions); err != nil {
		_ = c.Close(ctx)
		return nil, err
	}
	return c, nil
}

// defaultContext 返回绑定持久 user-data-dir 的 Context。
//
// 每次调用都创建独立包装：它们共享浏览器默认 profile（browserContextID 为空），
// 但生命周期互不影响。登录窗口关闭自己的 Context 时，不能把其它调用方
// 复用的默认 Context 一起关掉（fixture 的并行页面场景依赖这一点）。
func (e *Engine) defaultContext(opt core.ContextOptions) (core.Context, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, core.NewClosed("new_context", "引擎")
	}
	if len(e.contexts) >= e.maxContexts() {
		return nil, contextLimitError("new_context", "Context 数量", e.maxContexts())
	}
	c := newContext(e, opt, "")
	e.contexts = append(e.contexts, c)
	return c, nil
}

func newContext(e *Engine, opt core.ContextOptions, browserContextID string) *Context {
	scope := defaultDownloadScope(e)
	if browserContextID != "" {
		scope = newDownloadScope(e, browserContextID)
	}
	c := &Context{
		engine:           e,
		opts:             opt,
		browserContextID: browserContextID,
		downloadScope:    scope,
		lastUsed:         time.Now().UnixNano(),
	}
	c.emulation.initFromOptions(opt)
	return c
}

// attachedContext 返回非 Context owned 页面的归属 Context（懒创建，随引擎关闭）。
//
// Manager.CorePage/AttachPage 附加的活动标签页与 discovery 自动纳管的标签页都归它，
// 这样 M4 的 Fetch 路由、HTTP Auth 与网络仿真在活动页上有一致的 Context 级状态。
func (e *Engine) attachedContext() *Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	if e.attachedCtx == nil {
		e.attachedCtx = newContext(e, core.ContextOptions{}, "")
	}
	return e.attachedCtx
}

// adoptAttachedPage 把外部附加页纳入本 Context 的路由与仿真扇出集合。
// 返回是否真的收养：页面已归属其他 Context 时跳过，避免覆盖 runner Context 的归属；
// 归属判定、写入与成员登记在同一对锁内完成，避免与 NewPage 接管交错。
func (c *Context) adoptAttachedPage(p *Page) bool {
	if c == nil || p == nil {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	p.mu.Lock()
	if owner := p.ownerCtx; owner != nil && owner != c {
		p.mu.Unlock()
		c.mu.Unlock()
		logf("browser: 跳过 adopt，页面已归属其他 Context（target=%s）", p.ID())
		return false
	}
	p.ownerCtx = c
	found := false
	for _, cp := range c.pages {
		if cp == p {
			found = true
			break
		}
	}
	if !found {
		c.pages = append(c.pages, p)
	}
	p.mu.Unlock()
	c.mu.Unlock()
	return true
}

// claimOwner 把页面归属切换到 c 并返回原归属；调用方负责从旧 Context 摘除引用。
func (p *Page) claimOwner(c *Context) *Context {
	p.mu.Lock()
	prev := p.ownerCtx
	p.ownerCtx = c
	p.mu.Unlock()
	return prev
}

func (e *Engine) maxContexts() int {
	if e.opts.MaxContexts > 0 {
		return e.opts.MaxContexts
	}
	return core.DefaultMaxContexts
}

func (e *Engine) maxPagesPerContext() int {
	if e.opts.MaxPagesPerContext > 0 {
		return e.opts.MaxPagesPerContext
	}
	return core.DefaultMaxPagesPerContext
}

type pageCapacity struct {
	used  int
	limit int
	kind  string
	evict bool
}

// usesSharedBrowserSession 返回当前传输是否确实复用一条 browser 级连接。
func (e *Engine) usesSharedBrowserSession() bool {
	if _, ok := e.tr.(ContextTransport); !ok {
		return false
	}
	tr, ok := e.tr.(SharedBrowserSessionTransport)
	return ok && tr.SharedBrowserSession()
}

// pageCapacityLocked 返回当前页面所属配额；调用方必须持有 e.mu。
//
// 共享 browser session 的传输把 Context owned 页面与非 Context 动态页面分开计数：
// 前者由 MaxContexts × MaxPagesPerContext 约束且不可 LRU 淘汰；后者沿用 3 页 LRU。
// 其他传输仍按旧 page 级直连的总页面上限计数。
func (e *Engine) pageCapacityLocked(owned bool) pageCapacity {
	if !e.usesSharedBrowserSession() {
		return pageCapacity{used: len(e.pages), limit: maxAttachedPages, kind: "页面连接数", evict: true}
	}
	used := 0
	for _, p := range e.pages {
		if p.owned == owned {
			used++
		}
	}
	if owned {
		return pageCapacity{used: used, limit: e.maxContexts() * e.maxPagesPerContext(), kind: "Context 页面数", evict: false}
	}
	return pageCapacity{used: used, limit: maxAttachedPages, kind: "非 Context 页面连接数", evict: true}
}

func pageCapacityError(c pageCapacity) error {
	pe := core.NewUnsupported("attach_page", c.kind)
	pe.Hint = fmt.Sprintf("已纳管 %d 个页面（上限 %d）；先关闭不用的页面或切换 active 页面再重试", c.used, c.limit)
	return pe
}

func (e *Engine) contextIdleTimeout() time.Duration {
	if e.opts.ContextIdleTimeout > 0 {
		return e.opts.ContextIdleTimeout
	}
	return core.DefaultContextIdleTimeout
}

// Contexts 返回存活上下文副本；Close 或空闲回收后的 Context 不再出现。
func (e *Engine) Contexts() []core.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.Context, 0, len(e.contexts))
	for _, c := range e.contexts {
		if c.isClosed() {
			continue
		}
		out = append(out, c)
	}
	return out
}

// validateContextOptions 按引擎能力声明门禁 M5 字段（fail closed），并校验参数。
func (e *Engine) validateContextOptions(opt core.ContextOptions) error {
	if opt.StorageState != nil {
		if err := e.requireCapability("new_context", "ContextOptions.StorageState", core.CapabilityStorage); err != nil {
			return err
		}
	}
	emulationField := ""
	switch {
	case opt.Viewport != nil:
		emulationField = "Viewport"
	case len(opt.Permissions) > 0:
		emulationField = "Permissions"
	case opt.Locale != "":
		emulationField = "Locale"
	case opt.TimezoneID != "":
		emulationField = "TimezoneID"
	case opt.UserAgent != "":
		emulationField = "UserAgent"
	case opt.AcceptLanguage != "":
		emulationField = "AcceptLanguage"
	case opt.Platform != "":
		emulationField = "Platform"
	case opt.Geolocation != nil:
		emulationField = "Geolocation"
	case opt.ColorScheme != "":
		emulationField = "ColorScheme"
	case opt.ReducedMotion != "":
		emulationField = "ReducedMotion"
	case opt.CPUThrottlingRate != 0:
		emulationField = "CPUThrottlingRate"
	}
	if emulationField != "" {
		if err := e.requireCapability("new_context", "ContextOptions."+emulationField, core.CapabilityEmulation); err != nil {
			return err
		}
	}
	return validateM5ContextOptions(opt)
}

// validateM5ContextOptions 校验 M5 字段取值；具体规则由各能力票补充（SPEC-061/062）。
func validateM5ContextOptions(opt core.ContextOptions) error {
	if opt.StorageState != nil {
		if _, err := core.NormalizeStorageState(opt.StorageState); err != nil {
			return err
		}
	}
	if err := validatePermissionOptions(opt); err != nil {
		return err
	}
	return validateEmulationOptions(opt)
}

func contextUnsupported(op string) error {
	return core.NewUnsupported(op, "隔离 BrowserContext（当前传输未实现 Target.createBrowserContext）")
}

func contextCreateError(op string, err error) error {
	if pe, ok := core.AsPwError(err); ok && pe.Code() == core.CodeUnsupported {
		return err
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "-32601") || strings.Contains(msg, "not found") ||
		strings.Contains(msg, "not supported") || strings.Contains(msg, "unsupported") {
		pe := core.NewUnsupported(op, "隔离 BrowserContext")
		pe.Cause = err
		return pe
	}
	return fmt.Errorf("创建 BrowserContext 失败: %w", err)
}

func contextLimitError(op, what string, limit int) error {
	pe := core.NewUnsupported(op, what)
	pe.Hint = fmt.Sprintf("已达到上限 %d；先关闭不用的 Context 或页面再重试", limit)
	return pe
}

// AttachPage 连接一个已存在的页面目标（不新开标签）。
//
// 用于 tools 复用 Manager 已经打开的页面；targetID 为空时取第一个 page 目标。
func (e *Engine) AttachPage(ctx context.Context, targetID string) (core.Page, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, core.NewClosed("attach_page", "引擎")
	}
	if targetID != "" {
		if p, ok := e.pages[targetID]; ok {
			p.touch()
			e.mu.Unlock()
			return p, nil
		}
	}
	e.mu.Unlock()

	targets, err := e.tr.Targets(ctx)
	if err != nil {
		return nil, core.NewNavigation("attach_page", "", err)
	}
	var chosen *Target
	for i := range targets {
		t := targets[i]
		if t.Type != "page" || t.WSUrl == "" {
			continue
		}
		if targetID != "" && t.ID != targetID {
			continue
		}
		chosen = &t
		break
	}
	if chosen == nil {
		if targetID != "" {
			return nil, core.NewNotVisible("attach_page", targetID, "找不到目标页面")
		}
		return nil, core.NewNavigation("attach_page", "", errNoPage)
	}
	return e.dialAndRegister(ctx, *chosen, "", false)
}

// SetActiveTarget 标记 Manager 当前活动页面：该页面不会被 LRU 淘汰。
func (e *Engine) SetActiveTarget(id string) {
	e.mu.Lock()
	e.activeID = id
	e.mu.Unlock()
}

// PageByID 返回已注册页面。
func (e *Engine) PageByID(id string) (*Page, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.pages[id]
	return p, ok
}

// Pages 返回已注册页面。
func (e *Engine) Pages() []*Page {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*Page, 0, len(e.pages))
	for _, p := range e.pages {
		out = append(out, p)
	}
	return out
}

// Close 关闭所有页面连接与上下文；不关闭被别人拥有的浏览器进程/目标。
func (e *Engine) Close(ctx context.Context) error {
	e.stopOnce.Do(func() { close(e.stop) })
	e.mu.Lock()
	e.closed = true
	pages := make([]*Page, 0, len(e.pages))
	for _, p := range e.pages {
		pages = append(pages, p)
	}
	e.pages = map[string]*Page{}
	contexts := e.contexts
	e.contexts = nil
	if e.attachedCtx != nil {
		contexts = append(contexts, e.attachedCtx)
		e.attachedCtx = nil
	}
	e.mu.Unlock()
	// 先让 Context 失效并 disposeBrowserContext：其下目标会随 Context 消失，
	// 此时再把页面引用标记为 detached 即可，不逐页等待 Target.closeTarget。
	for _, c := range contexts {
		c.closeFromEngine(ctx)
	}
	for _, p := range pages {
		_ = p.detach(ctx)
	}
	// 释放浏览器级连接（managerTransport.browserConn）；页面连接已由 detach 关闭。
	if closer, ok := e.tr.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	return nil
}

func (e *Engine) discoveryLoop() {
	ticker := time.NewTicker(discoveryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-ticker.C:
			e.discoverOnce()
		}
	}
}

func (e *Engine) discoverOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	targets, err := e.tr.Targets(ctx)
	if err != nil {
		return
	}
	live := map[string]bool{}
	for _, t := range targets {
		if t.Type != "page" || t.WSUrl == "" {
			continue
		}
		live[t.ID] = true
		e.mu.Lock()
		known := e.known[t.ID]
		e.known[t.ID] = true
		_, attached := e.pages[t.ID]
		e.mu.Unlock()
		if known || attached {
			continue
		}
		_, _ = e.dialAndRegister(context.Background(), t, t.OpenerID, false)
	}
	// 目标消失：标记页面失效（后续操作返回 Detached，SPEC-024 AC-2）。
	e.mu.Lock()
	for id, p := range e.pages {
		if live[id] {
			continue
		}
		// /json/list 可能短暂漏掉刚创建的目标（HTTP 列表与 target 初始化有竞态），
		// 此时把活着的页面判死会让紧接着的 Goto 报 detached。只要 WS 连接还活着
		// 就先保留；真正关闭的 target 会先断开连接，下一轮再清。
		if p.conn != nil && p.conn.Alive() {
			continue
		}
		p.markClosed("目标已关闭")
		delete(e.pages, id)
	}
	for id := range e.known {
		if !live[id] {
			delete(e.known, id)
		}
	}
	e.mu.Unlock()
}

func (e *Engine) dialAndRegister(ctx context.Context, t Target, opener string, owned bool) (*Page, error) {
	return e.dialAndRegisterWithScope(ctx, t, opener, owned, nil)
}

func (e *Engine) dialAndRegisterWithScope(ctx context.Context, t Target, opener string, owned bool, scope *downloadScope) (*Page, error) {
	e.mu.Lock()
	if existing, ok := e.pages[t.ID]; ok {
		// discovery 先以 owned=false 抢注、Context.NewPage 后接管时提升归属，
		// 避免页面被计入非 Context 配额或被 LRU 淘汰。
		if owned && !existing.owned {
			existing.owned = true
		}
		// discovery 建页时只挂了默认下载作用域；接管时补挂 runner Context 的
		// 隔离作用域，否则 Browser.setDownloadBehavior 会作用于默认上下文。
		rebound := owned && scope != nil && existing.getDownloadScope() != scope
		if rebound {
			existing.setDownloadScope(scope)
		}
		existing.touch()
		e.mu.Unlock()
		if err := existing.waitStarted(ctx); err != nil {
			return nil, err
		}
		if rebound {
			existing.reconcileDownloadScopeAfterStart()
		}
		return existing, nil
	}
	if e.closed {
		e.mu.Unlock()
		return nil, core.NewClosed("attach_page", "引擎")
	}
	// 先确认容量可用：没有可淘汰对象时直接失败，不白白建连。
	capacity := e.pageCapacityLocked(owned)
	if capacity.used >= capacity.limit && (!capacity.evict || e.pickVictimLocked(t.ID) == nil) {
		e.mu.Unlock()
		return nil, pageCapacityError(capacity)
	}
	// 先占位，避免发现循环与 AttachPage/NewPage 并发重复建连。
	e.known[t.ID] = true
	e.mu.Unlock()

	conn, err := e.tr.Dial(ctx, t.WSUrl)
	if err != nil {
		e.mu.Lock()
		delete(e.known, t.ID)
		e.mu.Unlock()
		return nil, err
	}
	p := newPage(e, t, conn, opener, owned)
	if scope != nil {
		p.setDownloadScope(scope)
	}

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = conn.Close()
		delete(e.known, t.ID)
		return nil, core.NewClosed("attach_page", "引擎")
	}
	if existing, ok := e.pages[t.ID]; ok {
		// 并发下已经有别的协程接上了，复用它的连接。
		if owned && !existing.owned {
			existing.owned = true
		}
		rebound := owned && scope != nil && existing.getDownloadScope() != scope
		if rebound {
			existing.setDownloadScope(scope)
		}
		e.mu.Unlock()
		_ = conn.Close()
		if err := existing.waitStarted(ctx); err != nil {
			return nil, err
		}
		if rebound {
			existing.reconcileDownloadScopeAfterStart()
		}
		return existing, nil
	}
	// 建连成功后再次校验容量：并发建连可能已经占满配额，不能静默突破上限。
	capacity = e.pageCapacityLocked(owned)
	var evicted *Page
	if capacity.used >= capacity.limit {
		if !capacity.evict {
			delete(e.known, t.ID)
			e.mu.Unlock()
			_ = conn.Close()
			return nil, pageCapacityError(capacity)
		}
		if victim := e.pickVictimLocked(t.ID); victim != nil {
			delete(e.pages, victim.target.ID)
			// 保留 known：避免下一轮 discovery 立刻把它接回来（否则会反复驱逐）。
			e.known[victim.target.ID] = true
			evicted = victim
		} else {
			delete(e.known, t.ID)
			e.mu.Unlock()
			_ = conn.Close()
			return nil, pageCapacityError(capacity)
		}
	}
	openerPage := e.pages[opener]
	if scope == nil && openerPage != nil {
		scope = openerPage.getDownloadScope()
	}
	if scope != nil {
		p.setDownloadScope(scope)
	}
	e.pages[t.ID] = p
	e.known[t.ID] = true
	e.mu.Unlock()

	if evicted != nil {
		// 只断开 WS，不 Target.closeTarget：用户的标签页不能被自动化关掉。
		evicted.markClosed("页面连接数达到上限，已断开连接")
	}

	p.start()
	if !owned {
		if oc := e.attachedContext(); oc != nil && oc.adoptAttachedPage(p) {
			enableCtx := ctx
			if enableCtx == nil {
				enableCtx = context.Background()
			}
			if params, active := oc.fetchEnableSnapshot(); active {
				oc.fetchEnableConns(enableCtx, pageSessionConns(p), params)
			}
			for _, conn := range pageSessionConns(p) {
				oc.applyNetworkEmulationConn(enableCtx, conn)
			}
		}
	}
	if opener != "" && openerPage != nil {
		openerPage.emit(core.Event{
			Type:   "popup",
			PageID: t.ID,
			URL:    t.URL,
			Data:   map[string]string{"opener": opener},
		})
	}
	return p, nil
}

// pickVictimLocked 选出可淘汰的页面：排除 active、owned 与正在接入的 target，取最久未用。
func (e *Engine) pickVictimLocked(excludeID string) *Page {
	var victim *Page
	var oldest int64
	for id, p := range e.pages {
		if id == excludeID || id == e.activeID || p.owned {
			continue
		}
		used := p.lastUsedNano()
		if victim == nil || used < oldest {
			victim = p
			oldest = used
		}
	}
	return victim
}

// Context 是 core.Context 的实现。
type Context struct {
	engine *Engine
	opts   core.ContextOptions
	// browserContextID 为空表示默认持久 Context（user-data-dir）；非空为临时隔离 Context。
	browserContextID string
	downloadScope    *downloadScope
	// routes 是 Context 级路由注册表（SPEC-052）；零值可用。
	routes routeRegistry
	// networkEmu 是 Context 级网络仿真状态（SPEC-054）；零值可用。
	networkEmu networkEmulation
	// storage 保存尚未应用到页面的 localStorage 挂起状态（SPEC-060）。
	storage contextStorageState
	// emulation 保存 Context 级仿真状态（SPEC-061）。
	emulation emulationState

	mu           sync.Mutex
	pages        []core.Page
	creating     int
	closed       bool
	closedReason string
	lastUsed     int64
}

func (c *Context) touch() { atomic.StoreInt64(&c.lastUsed, time.Now().UnixNano()) }

func (c *Context) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *Context) closedErrorLocked(op string) error {
	if c.closedReason != "" {
		return core.NewClosed(op, "上下文（"+c.closedReason+"）")
	}
	return core.NewClosed(op, "上下文")
}

// pruneClosedLocked 移除已关闭的页面；调用方必须持有 c.mu。
func (c *Context) pruneClosedLocked() bool {
	live := c.pages[:0]
	changed := false
	for _, p := range c.pages {
		if pg, ok := p.(*Page); ok && pg.isClosed() {
			changed = true
			continue
		}
		live = append(live, p)
	}
	c.pages = live
	return changed
}

func (c *Context) livePageCountLocked() int {
	c.pruneClosedLocked()
	return len(c.pages)
}

// NewPage 在所属 Context 中新建标签页（owned=true，Close 时会关闭目标）。
func (c *Context) NewPage(ctx context.Context, opt core.PageOptions) (core.Page, error) {
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked("new_page")
		c.mu.Unlock()
		return nil, err
	}
	if c.livePageCountLocked()+c.creating >= c.engine.maxPagesPerContext() {
		limit := c.engine.maxPagesPerContext()
		c.mu.Unlock()
		return nil, contextLimitError("new_page", "单个 Context 的页面数量", limit)
	}
	c.creating++
	c.touch()
	contextID := c.browserContextID
	c.mu.Unlock()

	tr, hasContexts := c.engine.tr.(ContextTransport)
	var (
		t   Target
		err error
	)
	if hasContexts {
		t, err = tr.NewTargetIn(ctx, "about:blank", contextID)
	} else if contextID == "" {
		t, err = c.engine.tr.NewTarget(ctx, "about:blank")
	} else {
		err = contextUnsupported("new_page")
	}
	if err != nil {
		c.finishCreating()
		return nil, err
	}

	p, err := c.engine.dialAndRegisterWithScope(ctx, t, "", true, c.downloadScope)
	if err != nil {
		c.finishCreating()
		_ = c.engine.tr.CloseTarget(ctx, t.ID)
		return nil, err
	}
	// 收口：反向时序下 adopt 可能已把页面挂到别的 Context（如 attachedContext），
	// 原子认领归属后摘除旧引用，避免旧 Context 残留 stale 页面导致错误扇出。
	if prev := p.claimOwner(c); prev != nil && prev != c {
		prev.removePage(p)
	}

	c.mu.Lock()
	c.creating--
	if c.closed {
		err := c.closedErrorLocked("new_page")
		c.mu.Unlock()
		_ = p.Close(ctx)
		return nil, err
	}
	c.pages = append(c.pages, p)
	c.mu.Unlock()
	// 页面关闭后刷新 Context 的空闲计时，避免把"刚关完页"的空壳立刻回收。
	p.setOnClose(c.touch)
	// 导入的 storageState 中 localStorage 在首个页面导航前写入（SPEC-060）。
	if err := c.applyPendingStorageToPage(ctx, p); err != nil {
		_ = p.Close(ctx)
		c.removePage(p)
		return nil, err
	}
	// Context 级仿真在首个页面导航前应用（SPEC-061）。
	if err := c.applyEmulationToPage(ctx, p); err != nil {
		_ = p.Close(ctx)
		c.removePage(p)
		return nil, err
	}
	// 路由或认证管线活跃：新页自动对齐 Fetch 拦截（SPEC-052 AC-2 / SPEC-053）。
	if params, active := c.fetchEnableSnapshot(); active {
		c.fetchEnableConns(ctx, pageSessionConns(p), params)
	}
	// Context 级网络仿真状态对新页生效（SPEC-054）。
	for _, conn := range pageSessionConns(p) {
		c.applyNetworkEmulationConn(ctx, conn)
	}

	if opt.URL != "" {
		want := opt.WaitUntil
		if want == "" {
			want = core.WaitUntilLoad
		}
		if err := p.Goto(ctx, opt.URL, core.GotoOptions{WaitUntil: want}); err != nil {
			_ = p.Close(ctx)
			c.removePage(p)
			return nil, err
		}
	}
	return p, nil
}

func (c *Context) finishCreating() {
	c.mu.Lock()
	if c.creating > 0 {
		c.creating--
	}
	c.mu.Unlock()
}

func (c *Context) removePage(target core.Page) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, p := range c.pages {
		if p == target {
			c.pages = append(c.pages[:i], c.pages[i+1:]...)
			return
		}
	}
}

// Pages 返回本上下文仍存活的页面。
func (c *Context) Pages() []core.Page {
	c.mu.Lock()
	c.pruneClosedLocked()
	out := make([]core.Page, len(c.pages))
	copy(out, c.pages)
	c.mu.Unlock()
	c.touch()
	return out
}

// Options 返回创建时的选项（原样返回调用方传入值）。
func (c *Context) Options() core.ContextOptions { return c.opts }

// Close 关闭上下文及其页面；对临时 Context 调 disposeBrowserContext，幂等。
func (c *Context) Close(ctx context.Context) error {
	err := c.shutdown(ctx, "", true)
	c.engine.removeContext(c)
	return err
}

// closeIdle 由回收器调用；此时 Context 已从引擎列表摘除，不再重复 remove。
func (c *Context) closeIdle(ctx context.Context) {
	_ = c.shutdown(ctx, "已因空闲回收关闭", true)
}

func (c *Context) closeFromEngine(ctx context.Context) { _ = c.shutdown(ctx, "引擎已关闭", true) }

// shutdown 先标记失效（不持 Page 锁），再关闭页面或 dispose Context。
func (c *Context) shutdown(ctx context.Context, reason string, dispose bool) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.closedReason = reason
	pages := append([]core.Page(nil), c.pages...)
	c.pages = nil
	contextID := c.browserContextID
	c.mu.Unlock()

	// 关停路由消费循环（排空未决事件并放行，不留挂死请求与 goroutine）。
	c.stopRouteConsumer()
	// 认证凭据随 Context 销毁（仅内存持有）。
	c.routes.mu.Lock()
	c.routes.authSet = false
	c.routes.authUser = ""
	c.routes.authPass = ""
	c.routes.authOrigin = ""
	c.routes.authAttempts = nil
	c.routes.mu.Unlock()

	for _, p := range pages {
		if pg, ok := p.(*Page); ok {
			pg.markClosed(reason)
		}
	}
	if !dispose {
		return nil
	}
	if contextID == "" {
		// 持久 Context 没有 dispose；owned 页面需要显式关 target。
		for _, p := range pages {
			_ = p.Close(ctx)
		}
		return nil
	}
	if tr, ok := c.engine.tr.(ContextTransport); ok {
		return tr.DisposeBrowserContext(ctx, contextID)
	}
	return nil
}

// expired 判断空 Context 是否已超过空闲阈值；有页面或正在建页的一律不回收。
func (c *Context) expired(now time.Time, timeout time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.creating > 0 {
		return false
	}
	c.pruneClosedLocked()
	if len(c.pages) > 0 {
		return false
	}
	last := atomic.LoadInt64(&c.lastUsed)
	return now.Sub(time.Unix(0, last)) >= timeout
}

// removeContext 从引擎的存活列表摘除。
func (e *Engine) removeContext(target *Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, c := range e.contexts {
		if c == target {
			e.contexts = append(e.contexts[:i], e.contexts[i+1:]...)
			return
		}
	}
}

// reapLoop 周期扫描空 Context；默认最多每分钟一次，测试可调小 IdleTimeout。
func (e *Engine) reapLoop() {
	interval := e.contextIdleTimeout() / 4
	if interval > time.Minute {
		interval = time.Minute
	}
	if interval < 25*time.Millisecond {
		interval = 25 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-e.stop:
			return
		case now := <-ticker.C:
			e.reapIdleContexts(now)
		}
	}
}

// reapIdleContexts 回收满足"超过阈值且 Pages()==0"的 Context。
//
// 先在引擎锁内摘除，再在不持任何 Page 锁的情况下 dispose，避免互锁。
func (e *Engine) reapIdleContexts(now time.Time) []*Context {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	timeout := e.contextIdleTimeout()
	live := e.contexts[:0]
	var victims []*Context
	for _, c := range e.contexts {
		if c.expired(now, timeout) {
			victims = append(victims, c)
			continue
		}
		live = append(live, c)
	}
	e.contexts = live
	e.mu.Unlock()

	for _, c := range victims {
		c.closeIdle(context.Background())
	}
	return victims
}
