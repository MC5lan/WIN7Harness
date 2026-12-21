// Package fake 提供 core 接口的内存实现。
//
// 用途：在不启动浏览器的前提下驱动上层单测（工具层、trace、runner），
// 同时作为 SPEC-020 契约测试的被测实现。它不模拟真实渲染，只保证
// 接口语义、错误码与观测事件的行为正确。
//
// 行为约定（与票据对齐，改这里前先看对应票）：
//   - 动作分两段等待：先等选择器出现（LocatorTimeout，SPEC-022 AC-2），
//     再等 actionability 满足（ActionTimeout，SPEC-022 技术说明）；
//   - 元素"出现过又被移除"报 Detached，而不是超时（SPEC-022 AC-6）；
//   - 页面/上下文/引擎关闭后操作报 Detached（SPEC-024 AC-2）；
//   - Wait(hidden) 把"不在 DOM"也算 hidden，Wait(detached) 只认"不在 DOM"。
package fake

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
)

// pollInterval 是轮询间隔。真实实现按 SPEC-022 做指数退避，fake 只需要稳定。
const pollInterval = 2 * time.Millisecond

// Element 是 fake 页面里的一个元素。
type Element struct {
	// Selector 是该元素的定位键；Locator 按字符串精确匹配。
	Selector string
	Tag      string
	Text     string
	// Role/Name/TestID 供 role=/label=/testid= 语义匹配（SPEC-021）。
	Role   string
	Name   string
	TestID string
	// Visible/Enabled/Editable 参与 actionability。
	Visible  bool
	Enabled  bool
	Editable bool
	// BlockedBy 非空表示被该选择器对应的元素遮挡。
	BlockedBy string
	Attrs     map[string]string
	Value     string
	Checked   bool
}

// ClickInfo 记录一次点击的参数，供 SPEC-023 的点击变体断言使用。
type ClickInfo struct {
	Button     core.Button
	ClickCount int
	Modifiers  []core.Modifier
	Position   *core.Position
}

// Engine 是 core.Engine 的内存实现。
type Engine struct {
	name     string
	targetID string
	opts     core.EngineOptions

	mu       sync.Mutex
	contexts []core.Context
	closed   bool
}

// New 构造引擎；opts 会自动补齐默认值（含三类超时）。
func New(opts core.EngineOptions) *Engine {
	return &Engine{name: "fake", targetID: "target-1", opts: opts.Normalize()}
}

func (e *Engine) Name() string { return e.name }

// TargetID 返回引擎对应的调试目标标识（供观测事件填充 TargetID）。
func (e *Engine) TargetID() string { return e.targetID }

// Timeouts 返回生效中的超时（已 normalize）。
func (e *Engine) Timeouts() core.Timeouts { return e.opts.Timeouts }

// Observer 返回引擎绑定的观测器。
func (e *Engine) Observer() core.Observer { return e.opts.Observer }

// Options 返回规范化后的引擎参数。
func (e *Engine) Options() core.EngineOptions { return e.opts }

// NewContext 创建一个空上下文。
//
// M5 字段（StorageState/Viewport/Permissions/Locale/TimezoneID）尚未实现，
// 非零时按契约返回 unsupported_capability；Isolated 可正常创建（fake 不区分
// 真实隔离，只保证 Options() 原样返回）。
func (e *Engine) NewContext(ctx context.Context, opt core.ContextOptions) (core.Context, error) {
	if err := validateContextOptions(opt); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, core.NewClosed("new_context", "引擎")
	}
	if len(e.contexts) >= e.opts.MaxContexts {
		pe := core.NewUnsupported("new_context", "Context 数量")
		pe.Hint = "已达到上限；先关闭不用的 Context 再重试"
		return nil, pe
	}
	c := &Context{engine: e, opts: opt}
	e.contexts = append(e.contexts, c)
	return c, nil
}

// validateContextOptions 与 page.Engine 保持一致的 M5 拒绝语义。
func validateContextOptions(opt core.ContextOptions) error {
	var name string
	switch {
	case opt.StorageState != nil:
		name = "StorageState"
	case opt.Viewport != nil:
		name = "Viewport"
	case len(opt.Permissions) > 0:
		name = "Permissions"
	case opt.Locale != "":
		name = "Locale"
	case opt.TimezoneID != "":
		name = "TimezoneID"
	}
	if name == "" {
		return nil
	}
	pe := core.NewUnsupported("new_context", "ContextOptions."+name)
	pe.Hint = name + " 属于 M5 能力，尚未实现；留空后再创建 Context"
	return pe
}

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

// Contexts 返回当前上下文副本。
func (e *Engine) Contexts() []core.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.Context, len(e.contexts))
	copy(out, e.contexts)
	return out
}

// Close 关闭引擎与全部上下文。
func (e *Engine) Close(ctx context.Context) error {
	e.mu.Lock()
	e.closed = true
	contexts := append([]core.Context(nil), e.contexts...)
	e.contexts = nil
	e.mu.Unlock()
	for _, c := range contexts {
		_ = c.Close(ctx)
	}
	return nil
}

// Context 是 core.Context 的内存实现。
type Context struct {
	engine *Engine
	opts   core.ContextOptions

	mu     sync.Mutex
	pages  []core.Page
	closed bool
	seq    int
}

// NewPage 创建页面；opt.URL 非空时立即导航。
//
// 导航失败时把刚创建的页面回滚掉，避免调用方拿到 nil 却在 Pages() 里留一个
// 无法关闭的孤儿页。
func (c *Context) NewPage(ctx context.Context, opt core.PageOptions) (core.Page, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, core.NewClosed("new_page", "上下文")
	}
	c.seq++
	p := &Page{
		id:       "page-" + itoa(c.seq),
		targetID: c.engine.TargetID(),
		ctx:      c,
		handlers: map[string][]core.EventHandler{},
		histIdx:  -1,
	}
	c.pages = append(c.pages, p)
	c.mu.Unlock()

	if opt.URL != "" {
		want := opt.WaitUntil
		if want == "" {
			want = core.WaitUntilLoad
		}
		if err := p.Goto(ctx, opt.URL, core.GotoOptions{WaitUntil: want}); err != nil {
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

// Pages 返回页面副本。
func (c *Context) Pages() []core.Page {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]core.Page, len(c.pages))
	copy(out, c.pages)
	return out
}

// Options 返回创建时的选项。
func (c *Context) Options() core.ContextOptions { return c.opts }

// Close 关闭上下文与页面，并从引擎的存活列表摘除（幂等）。
func (c *Context) Close(ctx context.Context) error {
	c.mu.Lock()
	already := c.closed
	c.closed = true
	pages := append([]core.Page(nil), c.pages...)
	c.mu.Unlock()
	if already {
		return nil
	}
	for _, p := range pages {
		_ = p.Close(ctx)
	}
	c.engine.removeContext(c)
	return nil
}

// Page 是 core.Page 的内存实现。
type Page struct {
	id       string
	targetID string
	ctx      *Context

	mu       sync.Mutex
	url      string
	title    string
	history  []string
	histIdx  int
	elements []*Element
	closed   bool
	clicks   int
	clickLog []ClickInfo
	actions  []string
	scrolls  []core.ScrollOptions
	handlers map[string][]core.EventHandler
}

// AddElement 往页面里放一个元素（测试夹具用）。
func (p *Page) AddElement(el Element) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cpy := el
	if cpy.Attrs == nil {
		cpy.Attrs = map[string]string{}
	}
	p.elements = append(p.elements, &cpy)
}

// RemoveElement 移除所有选择器匹配的元素，返回移除数量（测试夹具用）。
//
// 用于验证 SPEC-022 AC-6：等待期间元素被移除要报 Detached 而不是超时。
func (p *Page) RemoveElement(selector string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.elements[:0]
	removed := 0
	for _, el := range p.elements {
		if el.Selector == selector {
			removed++
			continue
		}
		kept = append(kept, el)
	}
	p.elements = kept
	return removed
}

// Clicks 返回被点击次数。
func (p *Page) Clicks() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.clicks
}

// ClickLog 返回点击参数序列（SPEC-023 的点击变体断言用）。
func (p *Page) ClickLog() []ClickInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]ClickInfo, len(p.clickLog))
	copy(out, p.clickLog)
	return out
}

// Actions 返回动作序列（按执行顺序）。
func (p *Page) Actions() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.actions))
	copy(out, p.actions)
	return out
}

// Scrolls 返回滚动参数序列（SPEC-022 AC-5 断言用）。
func (p *Page) Scrolls() []core.ScrollOptions {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]core.ScrollOptions, len(p.scrolls))
	copy(out, p.scrolls)
	return out
}

// SetTitle 设置标题（测试夹具用）。
func (p *Page) SetTitle(title string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.title = title
}

// ID 返回页面标识。
func (p *Page) ID() string { return p.id }

// URL 返回当前 URL。
func (p *Page) URL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.url
}

// Title 返回标题。
func (p *Page) Title(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "", core.NewClosed("title", "页面")
	}
	return p.title, nil
}

// Goto 导航并刷新 URL。
//
// URL 明显不可用时返回 CodeNavigation（SPEC-025 AC-5 要求导航失败可读），
// 使 NewPage 的回滚路径可以被单测覆盖。
func (p *Page) Goto(ctx context.Context, url string, opt core.GotoOptions) error {
	if err := sleepCtx(ctx); err != nil {
		return core.NewCanceled("goto", url, err)
	}
	if !validURL(url) {
		return core.NewNavigation("goto", url, errors.New("URL 缺少协议前缀（http://、https://、file://、about:、data:）"))
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return core.NewClosed("goto", "页面")
	}
	if p.histIdx+1 < len(p.history) {
		p.history = p.history[:p.histIdx+1]
	}
	p.history = append(p.history, url)
	p.histIdx = len(p.history) - 1
	p.url = url
	p.mu.Unlock()
	p.dispatch("load", core.Event{Type: "load", PageID: p.id, URL: url})
	return nil
}

// Reload 重新记录一次导航。
func (p *Page) Reload(ctx context.Context, opt core.GotoOptions) error {
	return p.Goto(ctx, p.URL(), opt)
}

// GoBack 回退一页。
func (p *Page) GoBack(ctx context.Context, opt core.GotoOptions) error {
	return p.walkHistory(-1, "go_back")
}

// GoForward 前进一页。
func (p *Page) GoForward(ctx context.Context, opt core.GotoOptions) error {
	return p.walkHistory(+1, "go_forward")
}

func (p *Page) walkHistory(delta int, op string) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return core.NewClosed(op, "页面")
	}
	next := p.histIdx + delta
	if p.histIdx < 0 || next < 0 || next >= len(p.history) {
		p.mu.Unlock()
		if delta < 0 {
			return core.NewNotVisible(op, "", "没有更早的历史记录")
		}
		return core.NewNotVisible(op, "", "没有更晚的历史记录")
	}
	p.histIdx = next
	p.url = p.history[next]
	url := p.url
	p.mu.Unlock()
	p.dispatch("load", core.Event{Type: "load", PageID: p.id, URL: url})
	return nil
}

// WaitForURL 等待 URL 命中正则（/.../ ）或 glob（* 通配）或子串；
// 不命中按 NavigationTimeout 返回超时，ctx 取消返回 CodeCanceled。
func (p *Page) WaitForURL(ctx context.Context, pattern string, opt core.WaitOptions) error {
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.ctx.engine.Timeouts().Navigation
	}
	start := time.Now()
	deadline := start.Add(timeout)
	for {
		if matchURLPattern(p.URL(), pattern) {
			return nil
		}
		if err := sleepCtx(ctx); err != nil {
			return core.NewCanceled("wait_for_url", pattern, err)
		}
		if time.Now().After(deadline) {
			return core.NewTimeout("wait_for_url", pattern, time.Since(start), timeout)
		}
	}
}

// Locator 返回主 frame 的定位器。
func (p *Page) Locator(selector string) core.Locator {
	return &locator{page: p, selector: selector}
}

// Frame 返回子 frame 的定位器。
func (p *Page) Frame(selector string) core.FrameLocator {
	return &frame{page: p, selector: selector, id: "frame:" + selector}
}

// Screenshot 返回固定字节，便于断言产物链路。
func (p *Page) Screenshot(ctx context.Context, opt core.ScreenshotOptions) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, core.NewClosed("screenshot", "页面")
	}
	return []byte("fake-png"), nil
}

// On 订阅事件。
func (p *Page) On(eventType string, fn core.EventHandler) (unsubscribe func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[eventType] = append(p.handlers[eventType], fn)
	idx := len(p.handlers[eventType]) - 1
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if idx < len(p.handlers[eventType]) {
			p.handlers[eventType][idx] = nil
		}
	}
}

// Emit 手动触发页面事件（测试夹具用）。
func (p *Page) Emit(ev core.Event) {
	p.dispatch(ev.Type, ev)
}

// dispatch 统一派发事件：跳过已退订（nil）的 handler。
//
// 之前 Goto 直接调用 handler，退订后变成 nil 函数会 panic。
func (p *Page) dispatch(eventType string, ev core.Event) {
	p.mu.Lock()
	handlers := append([]core.EventHandler(nil), p.handlers[eventType]...)
	p.mu.Unlock()
	for _, fn := range handlers {
		if fn != nil {
			fn(ev)
		}
	}
}

// Close 关闭页面。
func (p *Page) Close(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	return nil
}

// frame 同时实现 core.Frame 与 core.FrameLocator。
type frame struct {
	page     *Page
	parent   *frame
	selector string
	id       string
}

func (f *frame) URL() string {
	if f.page != nil {
		return f.page.URL()
	}
	return ""
}

func (f *frame) Name() string { return f.selector }

func (f *frame) Locator(selector string) core.Locator {
	return &locator{page: f.page, frame: f, selector: selector}
}

func (f *frame) Frame(selector string) core.FrameLocator {
	return &frame{page: f.page, parent: f, selector: selector, id: f.id + ">>" + selector}
}

// locator 是 core.Locator 的内存实现。
type locator struct {
	page     *Page
	frame    *frame
	selector string

	// narrowed 表示经过 First/Last/Nth 收窄；index 是相对索引，
	// 负数从末尾数（-1 为最后一个），与 Playwright 一致。
	narrowed bool
	index    int
}

func (l *locator) First() core.Locator { return l.withIndex(0) }

func (l *locator) Last() core.Locator { return l.withIndex(-1) }

func (l *locator) Nth(index int) core.Locator { return l.withIndex(index) }

func (l *locator) withIndex(index int) core.Locator {
	cpy := *l
	cpy.narrowed = true
	cpy.index = index
	return &cpy
}

func (l *locator) Click(ctx context.Context, opt core.ActionOptions) error {
	return l.run(ctx, "click", opt, func(el *Element) error {
		info := ClickInfo{
			Button:     opt.Button,
			ClickCount: opt.ClickCount,
			Modifiers:  append([]core.Modifier(nil), opt.Modifiers...),
			Position:   opt.Position,
		}
		if info.Button == "" {
			info.Button = core.ButtonLeft
		}
		if info.ClickCount <= 0 {
			info.ClickCount = 1
		}
		l.page.mu.Lock()
		l.page.clicks++
		l.page.clickLog = append(l.page.clickLog, info)
		l.page.mu.Unlock()
		return nil
	})
}

func (l *locator) Fill(ctx context.Context, value string, opt core.ActionOptions) error {
	return l.run(ctx, "fill", opt, func(el *Element) error {
		if !el.Editable || !el.Enabled {
			return core.NewNotVisible("fill", l.selector, "元素不可编辑")
		}
		el.Value = value
		return nil
	})
}

func (l *locator) Type(ctx context.Context, text string, opt core.ActionOptions) error {
	return l.run(ctx, "type", opt, func(el *Element) error {
		if !el.Editable || !el.Enabled {
			return core.NewNotVisible("type", l.selector, "元素不可编辑")
		}
		el.Value += text
		return nil
	})
}

func (l *locator) Press(ctx context.Context, key string, opt core.ActionOptions) error {
	return l.run(ctx, "press", opt, func(el *Element) error {
		if !el.Enabled {
			return core.NewNotVisible("press", l.selector, "元素被禁用")
		}
		return nil
	})
}

func (l *locator) Select(ctx context.Context, sel core.SelectOptions, opt core.ActionOptions) error {
	return l.run(ctx, "select", opt, func(el *Element) error {
		switch {
		case len(sel.Values) > 0 && len(sel.Labels) == 0 && len(sel.Indexes) == 0:
			el.Value = sel.Values[0]
		case len(sel.Labels) > 0 && len(sel.Values) == 0 && len(sel.Indexes) == 0:
			el.Value = sel.Labels[0]
		case len(sel.Indexes) > 0 && len(sel.Values) == 0 && len(sel.Labels) == 0:
			el.Value = itoa(sel.Indexes[0])
		case len(sel.Values) == 0 && len(sel.Labels) == 0 && len(sel.Indexes) == 0:
			return core.NewInvalidSelector("select", l.selector, "未指定选中目标")
		default:
			return core.NewInvalidSelector("select", l.selector, "Values/Labels/Indexes 只能指定一种")
		}
		return nil
	})
}

func (l *locator) Check(ctx context.Context, opt core.ActionOptions) error {
	return l.run(ctx, "check", opt, func(el *Element) error {
		if !el.Enabled {
			return core.NewNotVisible("check", l.selector, "元素被禁用")
		}
		el.Checked = true
		return nil
	})
}

// Uncheck 与 Check 成对（SPEC-023 AC-9：已勾选元素重复 check 不产生事件）。
func (l *locator) Uncheck(ctx context.Context, opt core.ActionOptions) error {
	return l.run(ctx, "uncheck", opt, func(el *Element) error {
		if !el.Enabled {
			return core.NewNotVisible("uncheck", l.selector, "元素被禁用")
		}
		el.Checked = false
		return nil
	})
}

func (l *locator) Hover(ctx context.Context, opt core.ActionOptions) error {
	return l.run(ctx, "hover", opt, func(el *Element) error { return nil })
}

func (l *locator) Focus(ctx context.Context, opt core.ActionOptions) error {
	return l.run(ctx, "focus", opt, func(el *Element) error {
		if !el.Enabled {
			return core.NewNotVisible("focus", l.selector, "元素被禁用")
		}
		return nil
	})
}

func (l *locator) Scroll(ctx context.Context, opt core.ScrollOptions, act core.ActionOptions) error {
	return l.run(ctx, "scroll", act, func(el *Element) error {
		switch opt.Direction {
		case "", core.ScrollDown, core.ScrollUp, core.ScrollTop, core.ScrollBottom:
		default:
			return core.NewInvalidSelector("scroll", l.selector, "未知滚动方向 "+string(opt.Direction))
		}
		l.page.mu.Lock()
		l.page.scrolls = append(l.page.scrolls, opt)
		l.page.mu.Unlock()
		return nil
	})
}

// Wait 等待元素进入指定状态。
//
// 语义与 Playwright 对齐：
//   - visible / ""：元素存在且可见；
//   - attached：元素存在（不要求可见）；
//   - hidden：元素不存在，或存在但不可见；
//   - detached：元素不存在。
//
// 超时取 opt.Timeout 或引擎的 LocatorTimeout；ctx 取消返回 CodeCanceled。
func (l *locator) Wait(ctx context.Context, state core.WaitState, opt core.ActionOptions) error {
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = l.page.ctx.engine.Timeouts().Locator
	}
	start := time.Now()
	obs := l.page.ctx.engine.Observer()
	l.page.recordAction("wait")
	obs.OnAction(l.event(core.PhaseActionStart, "wait", opt, 0, ""))

	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			lastErr = core.NewCanceled("wait", l.selector, err)
			break
		}
		met, err := l.waitMet("wait", state)
		if err == nil && met {
			break
		}
		if err != nil {
			if !retryable(err) {
				lastErr = err
				break
			}
			lastErr = err
		} else {
			lastErr = core.NewNotVisible("wait", l.selector, waitStateReason(state))
		}
		if time.Since(start) >= timeout {
			te := core.NewTimeout("wait", l.selector, time.Since(start), timeout)
			te.Cause = lastErr
			lastErr = te
			break
		}
		if err := sleepCtx(ctx); err != nil {
			lastErr = core.NewCanceled("wait", l.selector, err)
			break
		}
	}
	obs.OnAction(l.event(core.PhaseActionEnd, "wait", opt, time.Since(start), errCode(lastErr)))
	return lastErr
}

func (l *locator) Count(ctx context.Context) (int, error) {
	matches, err := l.snapshot("count")
	if err != nil {
		return 0, err
	}
	if l.narrowed {
		el, perr := l.pick("count", matches)
		if perr != nil {
			return 0, perr
		}
		if el == nil {
			return 0, nil
		}
		return 1, nil
	}
	return len(matches), nil
}

func (l *locator) Text(ctx context.Context) (string, error) {
	var text string
	err := l.run(ctx, "text", core.ActionOptions{}, func(el *Element) error {
		text = el.Text
		return nil
	})
	return text, err
}

// Value 返回元素当前值（M7 ValueReader）。
func (l *locator) Value(ctx context.Context) (string, error) {
	var value string
	err := l.run(ctx, "value", core.ActionOptions{}, func(el *Element) error {
		value = el.Value
		return nil
	})
	return value, err
}

func (l *locator) Attribute(ctx context.Context, name string) (string, bool, error) {
	var (
		value string
		ok    bool
	)
	err := l.run(ctx, "attribute", core.ActionOptions{}, func(el *Element) error {
		value, ok = el.Attrs[name]
		return nil
	})
	return value, ok, err
}

// run 统一处理：记录动作、上报观测事件、两段等待后执行 fn。
func (l *locator) run(ctx context.Context, op string, act core.ActionOptions, fn func(*Element) error) error {
	start := time.Now()
	obs := l.page.ctx.engine.Observer()
	l.page.recordAction(op)
	obs.OnAction(l.event(core.PhaseActionStart, op, act, 0, ""))

	err := l.perform(ctx, op, act, fn)

	obs.OnAction(l.event(core.PhaseActionEnd, op, act, time.Since(start), errCode(err)))
	return err
}

// perform 实现 SPEC-022 的两段等待：
//  1. 等选择器命中（LocatorTimeout，可用 act.Timeout 覆盖）；
//  2. 等 actionability 满足（ActionTimeout，可用 act.Timeout 覆盖）。
//
// 阶段 1 用尽预算 → Timeout（cause 说明没找到什么）；
// 阶段 2 用尽预算 → 返回最后一次具体原因（NotVisible/Blocked），
// 因为 SPEC-022 AC-1 要求遮挡时返回 ErrBlocked；
// 元素在阶段 2 消失 → Detached（SPEC-022 AC-6）。
func (l *locator) perform(ctx context.Context, op string, act core.ActionOptions, fn func(*Element) error) error {
	eng := l.page.ctx.engine
	locateBudget := act.Timeout
	if locateBudget <= 0 {
		locateBudget = eng.Timeouts().Locator
	}
	actionBudget := act.Timeout
	if actionBudget <= 0 {
		actionBudget = eng.Timeouts().Action
	}

	// 阶段一：等待元素出现。
	locateStart := time.Now()
	var (
		el      *Element
		lastErr error = core.NewNotVisible(op, l.selector, "未找到匹配元素")
	)
	for {
		if err := ctx.Err(); err != nil {
			return core.NewCanceled(op, l.selector, err)
		}
		var err error
		el, err = l.resolve(op)
		if err != nil {
			if !retryable(err) {
				return err
			}
			lastErr = err
		}
		if el != nil {
			break
		}
		if time.Since(locateStart) >= locateBudget {
			te := core.NewTimeout(op, l.selector, time.Since(locateStart), locateBudget)
			te.Cause = lastErr
			return te
		}
		if err := sleepCtx(ctx); err != nil {
			return core.NewCanceled(op, l.selector, err)
		}
	}

	// 阶段二：等待 actionability 满足。
	actionStart := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return core.NewCanceled(op, l.selector, err)
		}
		cur, err := l.resolve(op)
		if err != nil {
			if !retryable(err) {
				return err
			}
			lastErr = err
		} else if cur == nil {
			return core.NewDetached(op, l.selector, "元素在等待期间被移除")
		} else if !cur.Visible && !act.Force {
			lastErr = core.NewNotVisible(op, l.selector, "元素不可见")
		} else if cur.BlockedBy != "" && !act.Force {
			lastErr = core.NewBlocked(op, l.selector, cur.BlockedBy)
		} else if aerr := fn(cur); aerr != nil {
			if !retryable(aerr) {
				return aerr
			}
			lastErr = aerr
		} else {
			return nil
		}
		if time.Since(actionStart) >= actionBudget {
			return lastErr
		}
		if err := sleepCtx(ctx); err != nil {
			return core.NewCanceled(op, l.selector, err)
		}
	}
}

// resolve 解析 frame 链与选择器，并按收窄规则选出目标元素。
// (nil, nil) 表示还没匹配到（调用方决定重试或超时）。
func (l *locator) resolve(op string) (*Element, error) {
	matches, err := l.snapshot(op)
	if err != nil {
		return nil, err
	}
	return l.pick(op, matches)
}

// pick 应用严格模式与 First/Last/Nth 收窄。
func (l *locator) pick(op string, matches []*Element) (*Element, error) {
	if len(matches) == 0 {
		return nil, nil
	}
	if !l.narrowed {
		if len(matches) > 1 {
			return nil, core.NewStrictMode(op, l.selector, len(matches))
		}
		return matches[0], nil
	}
	idx := l.index
	if idx < 0 {
		idx = len(matches) + idx
	}
	if idx < 0 || idx >= len(matches) {
		return nil, nil
	}
	return matches[idx], nil
}

// snapshot 解析 frame 链并返回当前匹配集合（按页面顺序）。
func (l *locator) snapshot(op string) ([]*Element, error) {
	if err := l.page.checkOpen(op); err != nil {
		return nil, err
	}
	l.page.mu.Lock()
	defer l.page.mu.Unlock()
	for f := l.frame; f != nil; f = f.parent {
		matches, err := matchLocked(l.page, f.selector)
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			return nil, core.NewNotVisible("frame", f.selector, "找不到 iframe")
		}
	}
	return matchLocked(l.page, l.selector)
}

// waitMet 判断当前状态是否已满足等待条件。
func (l *locator) waitMet(op string, state core.WaitState) (bool, error) {
	matches, err := l.snapshot(op)
	if err != nil {
		// frame 尚未加载：按未满足处理，交给外层重试。
		if retryable(err) {
			return false, nil
		}
		return false, err
	}
	switch state {
	case core.StateAttached:
		return len(matches) > 0, nil
	case core.StateDetached:
		return len(matches) == 0, nil
	case core.StateHidden:
		return len(matches) == 0 || !matches[0].Visible, nil
	case core.StateVisible, "":
		el, perr := l.pick(op, matches)
		if perr != nil {
			return false, perr
		}
		return el != nil && el.Visible, nil
	default:
		return false, core.NewInvalidSelector(op, l.selector, "未知等待状态 "+string(state))
	}
}

// event 构造观测事件，统一填充 target/page/frame 与 step 信息（NFR-8）。
func (l *locator) event(phase, op string, act core.ActionOptions, dur time.Duration, code core.Code) core.ActionEvent {
	return core.ActionEvent{
		Phase:     phase,
		Action:    op,
		StepName:  act.StepName,
		Selector:  l.selector,
		TargetID:  l.page.targetID,
		PageID:    l.page.id,
		FrameID:   l.frameID(),
		Duration:  dur,
		ErrorCode: code,
		Meta:      act.Meta,
	}
}

func (l *locator) frameID() string {
	if l.frame == nil {
		return ""
	}
	return l.frame.id
}

func (p *Page) recordAction(op string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.actions = append(p.actions, op)
}

func (p *Page) checkOpen(op string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return core.NewClosed(op, "页面")
	}
	return nil
}

func matchLocked(p *Page, selector string) ([]*Element, error) {
	if _, err := core.ParseSelector(selector); err != nil {
		return nil, err
	}
	out := make([]*Element, 0, 2)
	for _, el := range p.elements {
		if matchesSelector(el, selector) {
			out = append(out, el)
		}
	}
	return out, nil
}

// matchesSelector 实现 SPEC-021 的语义匹配子集，供上层无浏览器单测使用。
//
// 兼容历史用法：Element.Selector 与传入串完全相等时视为命中（旧测试的
// "#login" / ".item" 都依赖它）。其余语法按 core.ParseSelector 的结果匹配。
func matchesSelector(el *Element, raw string) bool {
	if el.Selector == raw {
		return true
	}
	sel, err := core.ParseSelector(raw)
	if err != nil {
		return false
	}
	if sel.ClosedShadow {
		// fake 不模拟 closed shadow root；显式 closed= 不得误命中普通元素。
		return false
	}
	switch sel.Kind {
	case core.KindCSS:
		return matchCSS(el, sel.Value)
	case core.KindXPath:
		return false
	case core.KindText:
		return strings.Contains(core.CompactText(el.Text), core.CompactText(sel.Value))
	case core.KindRole:
		return roleOf(el) == strings.ToLower(sel.Role) &&
			(sel.Name == "" || core.EqualText(accessibleName(el), sel.Name))
	case core.KindLabel:
		return core.ContainsText(accessibleName(el), sel.Value)
	case core.KindPlaceholder:
		return core.ContainsText(el.Attrs["placeholder"], sel.Value)
	case core.KindAlt:
		return core.ContainsText(el.Attrs["alt"], sel.Value)
	case core.KindTitle:
		return core.ContainsText(el.Attrs["title"], sel.Value)
	case core.KindTestID:
		return core.EqualText(testIDOf(el), sel.Value)
	}
	return false
}

func matchCSS(el *Element, css string) bool {
	css = strings.TrimSpace(css)
	if css == "" {
		return false
	}
	for _, part := range strings.Split(css, ",") {
		if matchCompound(el, strings.TrimSpace(part)) {
			return true
		}
	}
	return false
}

func matchCompound(el *Element, part string) bool {
	if part == "" {
		return false
	}
	tag, rest := splitTag(part)
	if tag != "" && tag != "*" && !strings.EqualFold(el.Tag, tag) {
		return false
	}
	for rest != "" {
		switch rest[0] {
		case '#':
			end := strings.IndexAny(rest[1:], "#.[:")
			id := rest[1:]
			if end >= 0 {
				id = rest[1 : 1+end]
				rest = rest[1+end:]
			} else {
				rest = ""
			}
			if attrOf(el, "id") != id && el.Selector != "#"+id {
				return false
			}
		case '.':
			end := strings.IndexAny(rest[1:], "#.[:")
			cls := rest[1:]
			if end >= 0 {
				cls = rest[1 : 1+end]
				rest = rest[1+end:]
			} else {
				rest = ""
			}
			if !hasClass(el, cls) {
				return false
			}
		case '[':
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return false
			}
			spec := rest[1:end]
			rest = rest[end+1:]
			name, want := spec, ""
			if i := strings.IndexByte(spec, '='); i >= 0 {
				name = spec[:i]
				want = strings.Trim(spec[i+1:], `"'`)
			}
			have := attrOf(el, strings.TrimSpace(name))
			if want == "" {
				if have == "" && !hasAttr(el, name) {
					return false
				}
			} else if !strings.EqualFold(have, want) {
				return false
			}
		default:
			// 不支持的伪类/组合符：保守返回 false，避免误命中。
			return false
		}
	}
	return true
}

func splitTag(part string) (tag, rest string) {
	i := 0
	for i < len(part) && part[i] != '#' && part[i] != '.' && part[i] != '[' && part[i] != ':' {
		i++
	}
	return strings.ToLower(part[:i]), part[i:]
}

func attrOf(el *Element, name string) string {
	name = strings.ToLower(name)
	if name == "id" && el.Attrs != nil {
		if v, ok := el.Attrs["id"]; ok {
			return v
		}
	}
	if name == "data-testid" {
		return testIDOf(el)
	}
	if el.Attrs == nil {
		return ""
	}
	for k, v := range el.Attrs {
		if strings.ToLower(k) == name {
			return v
		}
	}
	return ""
}

func hasAttr(el *Element, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "data-testid" && testIDOf(el) != "" {
		return true
	}
	if el.Attrs == nil {
		return false
	}
	for k := range el.Attrs {
		if strings.ToLower(k) == name {
			return true
		}
	}
	return false
}

func hasClass(el *Element, cls string) bool {
	for _, c := range strings.Fields(attrOf(el, "class")) {
		if c == cls {
			return true
		}
	}
	return false
}

func roleOf(el *Element) string {
	if el.Role != "" {
		return strings.ToLower(el.Role)
	}
	switch strings.ToLower(el.Tag) {
	case "button":
		return "button"
	case "a":
		return "link"
	case "select":
		return "combobox"
	case "textarea":
		return "textbox"
	case "img":
		return "img"
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return "heading"
	case "input":
		switch strings.ToLower(attrOf(el, "type")) {
		case "checkbox":
			return "checkbox"
		case "radio":
			return "radio"
		case "button", "submit", "reset":
			return "button"
		default:
			return "textbox"
		}
	}
	return ""
}

func accessibleName(el *Element) string {
	if el.Name != "" {
		return el.Name
	}
	if v := attrOf(el, "aria-label"); v != "" {
		return v
	}
	if v := attrOf(el, "alt"); v != "" {
		return v
	}
	if v := attrOf(el, "title"); v != "" {
		return v
	}
	return el.Text
}

func testIDOf(el *Element) string {
	if el.TestID != "" {
		return el.TestID
	}
	return attrOfRaw(el, "data-testid")
}

func attrOfRaw(el *Element, name string) string {
	if el.Attrs == nil {
		return ""
	}
	for k, v := range el.Attrs {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// retryable 表示"继续等等看"的错误：不可见、被遮挡、找不到 frame。
// 严格模式/选择器语法/关闭/导航失败等一律立即返回。
func retryable(err error) bool {
	return core.IsCode(err, core.CodeNotVisible) || core.IsCode(err, core.CodeBlocked)
}

func errCode(err error) core.Code {
	if err == nil {
		return ""
	}
	if pe, ok := core.AsPwError(err); ok {
		return pe.Code()
	}
	return core.CodeUnknown
}

func waitStateReason(state core.WaitState) string {
	switch state {
	case core.StateAttached:
		return "元素尚未出现"
	case core.StateDetached:
		return "元素仍存在"
	case core.StateHidden:
		return "元素仍可见"
	default:
		return "元素不可见"
	}
}

func sleepCtx(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func validURL(url string) bool {
	if url == "" {
		return false
	}
	if strings.Contains(url, "://") {
		return true
	}
	for _, prefix := range []string{"about:", "data:", "file:", "javascript:"} {
		if strings.HasPrefix(url, prefix) {
			return true
		}
	}
	return false
}

// matchURLPattern 支持 SPEC-025 的三种写法：/regex/、含 * 的 glob、纯子串。
func matchURLPattern(url, pattern string) bool {
	if pattern == "" {
		return true
	}
	if len(pattern) >= 2 && strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		re, err := regexp.Compile(pattern[1 : len(pattern)-1])
		if err != nil {
			return false
		}
		return re.MatchString(url)
	}
	return globMatch(url, pattern)
}

func globMatch(url, pattern string) bool {
	if pattern == "" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return strings.Contains(url, pattern)
	}
	parts := strings.Split(pattern, "*")
	rest := url
	for i, part := range parts {
		if part == "" {
			continue
		}
		idx := strings.Index(rest, part)
		if idx < 0 {
			return false
		}
		if i == 0 && idx != 0 {
			return false
		}
		rest = rest[idx+len(part):]
	}
	if last := parts[len(parts)-1]; last != "" && !strings.HasSuffix(url, last) {
		return false
	}
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
