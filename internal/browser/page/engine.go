package page

import (
	"context"
	"sync"
	"time"

	"win7harness/internal/browser/core"
)

// discoveryInterval 是多 Page/popup 的轮询周期。
//
// 采用 page 级直连时没有 browser 级 session 路由（ADR-004 的 M2 方案），
// 用 /json/list + Target.getTargets 轮询是最稳的发现方式；250ms 对
// "点击后新标签出现"足够快，也不会给 Win7 带来明显压力。
const discoveryInterval = 250 * time.Millisecond

// maxAttachedPages 是 Engine 同时纳管的 page 连接上限。
//
// Manager 自己还有 1 条主 CDP 连接，所以总连接数 ≤4（Win7 x86 上实测的稳定区间）。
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

	// policy 是动态守卫策略（只读/白名单）。每次请求都会调用，
	// 避免把配置在引擎创建时快照下来导致"改设置必须重启浏览器"。
	policyMu sync.RWMutex
	policy   GuardPolicy

	mu       sync.Mutex
	contexts []*Context
	pages    map[string]*Page
	known    map[string]bool
	activeID string
	closed   bool
	stop     chan struct{}
	stopOnce sync.Once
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
	return e
}

// SetGuardPolicy 替换动态守卫策略；新建的页面连接与已安装的 guard 都会读到新值。
func (e *Engine) SetGuardPolicy(policy GuardPolicy) {
	e.policyMu.Lock()
	e.policy = policy
	e.policyMu.Unlock()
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

// NewContext 创建上下文。
func (e *Engine) NewContext(ctx context.Context, opt core.ContextOptions) (core.Context, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, core.NewClosed("new_context", "引擎")
	}
	c := &Context{engine: e, opts: opt}
	e.contexts = append(e.contexts, c)
	return c, nil
}

// Contexts 返回上下文副本。
func (e *Engine) Contexts() []core.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.Context, len(e.contexts))
	for i, c := range e.contexts {
		out[i] = c
	}
	return out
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
	e.contexts = nil
	e.mu.Unlock()
	for _, p := range pages {
		_ = p.detach(ctx)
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
		if !live[id] {
			p.markClosed("目标已关闭")
			delete(e.pages, id)
		}
	}
	for id := range e.known {
		if !live[id] {
			delete(e.known, id)
		}
	}
	e.mu.Unlock()
}

func (e *Engine) dialAndRegister(ctx context.Context, t Target, opener string, owned bool) (*Page, error) {
	e.mu.Lock()
	if existing, ok := e.pages[t.ID]; ok {
		existing.touch()
		e.mu.Unlock()
		return existing, nil
	}
	if e.closed {
		e.mu.Unlock()
		return nil, core.NewClosed("attach_page", "引擎")
	}
	// 先确认容量可用：没有可淘汰对象时直接失败，不白白建连。
	if len(e.pages) >= maxAttachedPages && e.pickVictimLocked(t.ID) == nil {
		e.mu.Unlock()
		pe := core.NewUnsupported("attach_page", "页面连接数")
		pe.Hint = "已纳管 3 个页面连接（Manager 另有 1 条主连接）；先关闭不用的标签页或切换 active 页面"
		return nil, pe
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

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = conn.Close()
		delete(e.known, t.ID)
		return nil, core.NewClosed("attach_page", "引擎")
	}
	if existing, ok := e.pages[t.ID]; ok {
		// 并发下已经有别的协程接上了，复用它的连接。
		e.mu.Unlock()
		_ = conn.Close()
		return existing, nil
	}
	// 建连成功后再淘汰：连接失败不能把还能用的页面赶走。
	var evicted *Page
	if len(e.pages) >= maxAttachedPages {
		if victim := e.pickVictimLocked(t.ID); victim != nil {
			delete(e.pages, victim.target.ID)
			// 保留 known：避免下一轮 discovery 立刻把它接回来（否则会反复驱逐）。
			e.known[victim.target.ID] = true
			evicted = victim
		}
	}
	e.pages[t.ID] = p
	e.known[t.ID] = true
	openerPage := e.pages[opener]
	e.mu.Unlock()

	if evicted != nil {
		// 只断开 WS，不 Target.closeTarget：用户的标签页不能被自动化关掉。
		evicted.markClosed("页面连接数达到上限，已断开连接")
	}

	p.start()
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

	mu     sync.Mutex
	pages  []core.Page
	closed bool
}

// NewPage 新开一个标签页（owned=true，Close 时会关闭目标）。
func (c *Context) NewPage(ctx context.Context, opt core.PageOptions) (core.Page, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, core.NewClosed("new_page", "上下文")
	}
	c.mu.Unlock()

	t, err := c.engine.tr.NewTarget(ctx, "about:blank")
	if err != nil {
		return nil, core.NewNavigation("new_page", "about:blank", err)
	}
	p, err := c.engine.dialAndRegister(ctx, t, "", true)
	if err != nil {
		_ = c.engine.tr.CloseTarget(ctx, t.ID)
		return nil, err
	}
	c.mu.Lock()
	c.pages = append(c.pages, p)
	c.mu.Unlock()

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

// Pages 返回本上下文打开的页面。
func (c *Context) Pages() []core.Page {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]core.Page, len(c.pages))
	copy(out, c.pages)
	return out
}

// Options 返回上下文选项。
func (c *Context) Options() core.ContextOptions { return c.opts }

// Close 关闭本上下文的页面。
func (c *Context) Close(ctx context.Context) error {
	c.mu.Lock()
	c.closed = true
	pages := append([]core.Page(nil), c.pages...)
	c.pages = nil
	c.mu.Unlock()
	for _, p := range pages {
		_ = p.Close(ctx)
	}
	return nil
}
