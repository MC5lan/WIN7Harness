package page

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// ctxTransport 是同时实现 Transport 与 ContextTransport 的假传输。
// 它不启动浏览器，只记录 Context/目标生命周期调用，供 SPEC-035 的生命周期测试断言。
type ctxTransport struct {
	mu sync.Mutex

	targets   map[string]Target
	seq       int
	dialed    []string
	closed    []string
	createErr error

	createCalls  int
	created      []string
	disposed     []string
	liveContexts []string

	newTargetCalls int
	lastURL        string
	lastContextID  string
}

func newCtxTransport() *ctxTransport {
	return &ctxTransport{targets: map[string]Target{}}
}

func (t *ctxTransport) Targets(context.Context) ([]Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Target, 0, len(t.targets))
	for _, tg := range t.targets {
		out = append(out, tg)
	}
	return out, nil
}

func (t *ctxTransport) Dial(_ context.Context, ws string) (Conn, error) {
	t.mu.Lock()
	t.dialed = append(t.dialed, ws)
	t.mu.Unlock()
	return newProtoConn(), nil
}

func (t *ctxTransport) newTargetLocked(rawURL, contextID string) Target {
	t.seq++
	t.newTargetCalls++
	t.lastURL = rawURL
	t.lastContextID = contextID
	id := fmt.Sprintf("target-%d", t.seq)
	tg := Target{ID: id, Type: "page", URL: rawURL, WSUrl: "ws://" + id}
	t.targets[id] = tg
	return tg
}

func (t *ctxTransport) NewTarget(_ context.Context, rawURL string) (Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.newTargetLocked(rawURL, ""), nil
}

func (t *ctxTransport) NewTargetIn(_ context.Context, rawURL, contextID string) (Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.newTargetLocked(rawURL, contextID), nil
}

func (t *ctxTransport) CloseTarget(_ context.Context, id string) error {
	t.mu.Lock()
	t.closed = append(t.closed, id)
	t.mu.Unlock()
	return nil
}

func (t *ctxTransport) CreateBrowserContext(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.createErr != nil {
		return "", t.createErr
	}
	t.createCalls++
	id := fmt.Sprintf("ctx-%d", t.createCalls)
	t.created = append(t.created, id)
	t.liveContexts = append(t.liveContexts, id)
	return id, nil
}

func (t *ctxTransport) BrowserContexts(context.Context) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.liveContexts...), nil
}

func (t *ctxTransport) DisposeBrowserContext(_ context.Context, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.disposed = append(t.disposed, id)
	live := t.liveContexts[:0]
	for _, existing := range t.liveContexts {
		if existing != id {
			live = append(live, existing)
		}
	}
	t.liveContexts = live
	return nil
}

func (t *ctxTransport) snapshot() (created, disposed, closed []string, createCalls, newTargetCalls int, lastContextID, lastURL string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.created...), append([]string(nil), t.disposed...),
		append([]string(nil), t.closed...), t.createCalls, t.newTargetCalls, t.lastContextID, t.lastURL
}

// newCtxEngine 手工构造引擎，不启动 discovery/reap 循环，便于确定性地断言生命周期。
func newCtxEngine(opts core.EngineOptions, tr Transport) *Engine {
	opts = opts.Normalize()
	return &Engine{
		opts:  opts,
		tr:    tr,
		name:  "ctx",
		pages: map[string]*Page{},
		known: map[string]bool{},
		stop:  make(chan struct{}),
	}
}

// AC-2：默认 Context 共享持久 profile，但每次 NewContext 都是独立包装；
// 关闭其中一个不能连带关闭另一个调用方的 Context/页面（fixture 28 的并行场景）。
func TestContextDefaultUsesPersistentProfileIndependently(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	c1, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext default: %v", err)
	}
	c2, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext default #2: %v", err)
	}
	if c1 == c2 {
		t.Fatal("两次默认 NewContext 不应返回同一个包装")
	}
	created, _, _, createCalls, _, _, _ := tr.snapshot()
	if createCalls != 0 || len(created) != 0 {
		t.Fatalf("默认 Context 不应调用 createBrowserContext：calls=%d ids=%v", createCalls, created)
	}
	if got := len(e.Contexts()); got != 2 {
		t.Fatalf("Contexts=%d，期望 2", got)
	}

	p1, err := c1.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	_, _, _, _, _, lastContextID, lastURL := tr.snapshot()
	if lastContextID != "" {
		t.Fatalf("默认 Context 建页必须使用空 browserContextId，实际 %q", lastContextID)
	}
	if lastURL != "about:blank" {
		t.Fatalf("NewPage 初始 URL=%q，期望 about:blank", lastURL)
	}
	if _, err := p1.Title(ctx); err != nil {
		t.Fatalf("默认 Context 页面应可用：%v", err)
	}

	if err := c2.Close(ctx); err != nil {
		t.Fatalf("关闭第二个默认 Context: %v", err)
	}
	if got := len(e.Contexts()); got != 1 {
		t.Fatalf("关闭 c2 后 Contexts=%d，期望 1", got)
	}
	if _, err := p1.Title(ctx); err != nil {
		t.Fatalf("c2.Close 不应影响 c1 的页面：%v", err)
	}

	if err := c1.Close(ctx); err != nil {
		t.Fatalf("关闭 c1: %v", err)
	}
	if _, err := p1.Title(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 后页面应返回 detached，实际 %v", err)
	}
}

// AC-1/AC-3/AC-4：隔离 Context 走 create/dispose，页面在对应 Context 中创建；
// Context 关闭后其页面与 NewPage 都返回 detached。
func TestContextIsolatedLifecycle(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	c, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext isolated: %v", err)
	}
	created, disposed, _, createCalls, _, _, _ := tr.snapshot()
	if createCalls != 1 || len(created) != 1 || created[0] != "ctx-1" {
		t.Fatalf("隔离 Context 创建记录异常：calls=%d ids=%v", createCalls, created)
	}
	if len(disposed) != 0 {
		t.Fatalf("创建阶段不应 dispose：%v", disposed)
	}
	if !c.Options().Isolated {
		t.Fatal("Options 未保留 Isolated")
	}
	if got := len(e.Contexts()); got != 1 {
		t.Fatalf("Contexts=%d，期望 1", got)
	}

	p, err := c.NewPage(ctx, core.PageOptions{URL: "about:blank"})
	if err != nil {
		t.Fatalf("NewPage in isolated context: %v", err)
	}
	_, _, _, _, newTargetCalls, lastContextID, _ := tr.snapshot()
	if newTargetCalls != 1 || lastContextID != "ctx-1" {
		t.Fatalf("建页未携带 ContextId：calls=%d id=%q", newTargetCalls, lastContextID)
	}

	if err := c.Close(ctx); err != nil {
		t.Fatalf("Close isolated context: %v", err)
	}
	_, disposed, _, _, _, _, _ = tr.snapshot()
	if len(disposed) != 1 || disposed[0] != "ctx-1" {
		t.Fatalf("关闭 Context 应 disposeBrowserContext(ctx-1)，实际 %v", disposed)
	}
	if got := len(e.Contexts()); got != 0 {
		t.Fatalf("关闭后 Contexts=%d，期望 0", got)
	}
	if err := c.Close(ctx); err != nil {
		t.Fatalf("重复 Close 应幂等：%v", err)
	}
	_, disposed, _, _, _, _, _ = tr.snapshot()
	if len(disposed) != 1 {
		t.Fatalf("重复 Close 不应重复 dispose：%v", disposed)
	}

	if _, err := p.Title(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("Context 关闭后页面应返回 detached，实际 %v", err)
	}
	if _, err := c.NewPage(ctx, core.PageOptions{}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("Context 关闭后 NewPage 应返回 detached，实际 %v", err)
	}
}

// AC-5：默认 4/8/10min；自定义值生效；超限返回结构化错误（不 panic、不无界创建）。
func TestContextResourceLimits(t *testing.T) {
	def := core.EngineOptions{}.Normalize()
	if def.MaxContexts != 4 || def.MaxPagesPerContext != 8 || def.ContextIdleTimeout != 10*time.Minute {
		t.Fatalf("默认资源上限不符合票据：%+v", def)
	}

	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{MaxContexts: 2, MaxPagesPerContext: 2, ContextIdleTimeout: 90 * time.Second}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	if e.maxContexts() != 2 || e.maxPagesPerContext() != 2 || e.contextIdleTimeout() != 90*time.Second {
		t.Fatalf("自定义上限未生效：contexts=%d pages=%d idle=%s", e.maxContexts(), e.maxPagesPerContext(), e.contextIdleTimeout())
	}

	c1, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("Context #1: %v", err)
	}
	if _, err := e.NewContext(ctx, core.ContextOptions{Isolated: true}); err != nil {
		t.Fatalf("Context #2: %v", err)
	}
	_, err = e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("超过 MaxContexts 应返回 unsupported_capability，实际 %v", err)
	}
	pe, ok := core.AsPwError(err)
	if !ok || pe.Hint == "" {
		t.Fatalf("超限错误应带结构化 hint：%v", err)
	}
	created, _, _, createCalls, _, _, _ := tr.snapshot()
	if createCalls != 2 || len(created) != 2 {
		t.Fatalf("超限后不应继续创建：calls=%d ids=%v", createCalls, created)
	}

	for i := 0; i < 2; i++ {
		if _, err := c1.NewPage(ctx, core.PageOptions{}); err != nil {
			t.Fatalf("Page #%d: %v", i+1, err)
		}
	}
	if _, err := c1.NewPage(ctx, core.PageOptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("超过 MaxPagesPerContext 应返回 unsupported_capability，实际 %v", err)
	} else if pe, ok := core.AsPwError(err); !ok || pe.Hint == "" {
		t.Fatalf("页面超限错误应带结构化 hint：%v", err)
	}
}

// AC-5/AC-6：空闲回收必须同时满足超过阈值与 Pages()==0；
// 被回收的 Context 后续调用返回 detached，并说明回收原因。
func TestContextIdleReapOnlyEmpty(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{ContextIdleTimeout: 40 * time.Millisecond}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	empty, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	busy, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := busy.NewPage(ctx, core.PageOptions{}); err != nil {
		t.Fatalf("busy.NewPage: %v", err)
	}

	old := time.Now().Add(-time.Hour).UnixNano()
	emptyCtx := empty.(*Context)
	atomic.StoreInt64(&emptyCtx.lastUsed, old)
	busyCtx := busy.(*Context)
	atomic.StoreInt64(&busyCtx.lastUsed, old)

	victims := e.reapIdleContexts(time.Now())
	if len(victims) != 1 || victims[0] != empty {
		t.Fatalf("只应回收空 Context，实际 victims=%v", victims)
	}
	_, disposed, _, _, _, _, _ := tr.snapshot()
	if len(disposed) != 1 || disposed[0] != "ctx-1" {
		t.Fatalf("应 dispose 空 Context(ctx-1)，实际 %v", disposed)
	}
	if got := len(e.Contexts()); got != 1 || e.Contexts()[0] != busy {
		t.Fatalf("有页面的 Context 不应被回收：%v", e.Contexts())
	}
	if got := len(busy.Pages()); got != 1 {
		t.Fatalf("busy.Pages()=%d，期望 1", got)
	}

	_, err = empty.NewPage(ctx, core.PageOptions{})
	if !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("回收后的 Context 应返回 detached，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "已因空闲回收关闭") {
		t.Fatalf("错误消息应说明空闲回收原因，实际 %v", err)
	}

	// 未到阈值的空 Context 不能被回收。
	fresh, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	if victims := e.reapIdleContexts(time.Now()); len(victims) != 0 {
		t.Fatalf("未超时的空 Context 被误回收：%v", victims)
	}
	if _, err := fresh.NewPage(ctx, core.PageOptions{}); err != nil {
		t.Fatalf("未超时的 Context 应可继续使用：%v", err)
	}
}

// AC-7：M5 字段非零返回 unsupported_capability；Options() 原样返回调用方传入值。
func TestContextOptionsSurface(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	state := &core.StorageState{Cookies: []core.Cookie{{Name: "sid", Value: "x"}}}
	cases := []struct {
		name string
		opt  core.ContextOptions
	}{
		{"StorageState", core.ContextOptions{StorageState: state}},
		{"Viewport", core.ContextOptions{Viewport: &core.Viewport{Width: 1280, Height: 800}}},
		{"Permissions", core.ContextOptions{Permissions: []core.Permission{"geolocation"}}},
		{"Locale", core.ContextOptions{Locale: "zh-CN"}},
		{"TimezoneID", core.ContextOptions{TimezoneID: "Asia/Shanghai"}},
	}
	for _, tc := range cases {
		_, err := e.NewContext(ctx, tc.opt)
		if !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("%s 应返回 unsupported_capability，实际 %v", tc.name, err)
		}
		if pe, ok := core.AsPwError(err); !ok || !strings.Contains(pe.Error(), tc.name) {
			t.Fatalf("%s 错误信息应点名字段，实际 %v", tc.name, err)
		}
	}
	if got := len(e.Contexts()); got != 0 {
		t.Fatalf("M5 字段被拒绝后不应留下 Context：%d", got)
	}

	plain, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := plain.Options(); !reflect.DeepEqual(got, core.ContextOptions{}) {
		t.Fatalf("默认 ContextOptions 未原样返回：%+v", got)
	}
	isolated, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := isolated.Options(); !reflect.DeepEqual(got, core.ContextOptions{Isolated: true}) {
		t.Fatalf("Isolated ContextOptions 未原样返回：%+v", got)
	}
}

// 技术说明：传输层不支持 createBrowserContext 时必须明确报 unsupported，
// 不能静默退化成单 Context。
func TestContextIsolatedUnsupportedWithoutTransport(t *testing.T) {
	e := newCtxEngine(core.EngineOptions{}, protoTransport{})
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	if _, err := e.NewContext(ctx, core.ContextOptions{}); err != nil {
		t.Fatalf("默认 Context 不应依赖 ContextTransport：%v", err)
	}
	if _, err := e.NewContext(ctx, core.ContextOptions{Isolated: true}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 ContextTransport 时 Isolated 应返回 unsupported_capability，实际 %v", err)
	}
}

// SPEC-039 兼容适配：AdoptPage 让默认 Context.Pages() 能反映 Engine 已纳管页面，
// 页面关闭后自动从列表过滤，关闭后的 Context 不再接收页面。
func TestContextAdoptPageViewAndPrune(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	c1, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext c1: %v", err)
	}
	p, err := c1.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	c2, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext c2: %v", err)
	}
	adopter, ok := c2.(interface{ AdoptPage(core.Page) bool })
	if !ok {
		t.Fatal("Context 应实现 AdoptPage 兼容能力")
	}
	if !adopter.AdoptPage(p) {
		t.Fatal("AdoptPage 应接受同 Engine 页面")
	}
	if !adopter.AdoptPage(p) {
		t.Fatal("重复 AdoptPage 应幂等成功")
	}
	got := c2.Pages()
	if len(got) != 1 || got[0] != p {
		t.Fatalf("Adopt 后 Pages()=%v，期望仅目标页", got)
	}
	if err := p.Close(ctx); err != nil {
		t.Fatalf("关闭页面: %v", err)
	}
	if got := c2.Pages(); len(got) != 0 {
		t.Fatalf("页面关闭后 Pages() 应过滤，实际 %d", len(got))
	}
	if err := c2.Close(ctx); err != nil {
		t.Fatalf("关闭上下文: %v", err)
	}
	if adopter.AdoptPage(p) {
		t.Fatal("已关闭 Context 不应再接纳页面")
	}
}

// SPEC-039 兼容适配：ClosePage 关闭任意页面 target（含非 owned 的旧页面），
// 立即从注册表摘除并让后续操作返回 detached。
func TestEngineClosePageNonOwnedTarget(t *testing.T) {
	tr := &ctxTransport{targets: map[string]Target{
		"t1": {ID: "t1", Type: "page", URL: "about:blank", WSUrl: "ws://t1"},
	}}
	e := newCtxEngine(core.EngineOptions{}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()

	cp, err := e.AttachPage(ctx, "t1")
	if err != nil {
		t.Fatalf("AttachPage: %v", err)
	}
	p := cp.(*Page)
	if err := e.ClosePage(ctx, "t1"); err != nil {
		t.Fatalf("ClosePage: %v", err)
	}
	if _, ok := e.PageByID("t1"); ok {
		t.Fatal("ClosePage 后页面仍在注册表")
	}
	if _, err := p.Title(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("ClosePage 后页面应 detached，实际 %v", err)
	}
	tr.mu.Lock()
	closed := append([]string(nil), tr.closed...)
	tr.mu.Unlock()
	if len(closed) != 1 || closed[0] != "t1" {
		t.Fatalf("ClosePage 应调用一次 CloseTarget(t1)，实际 %v", closed)
	}
}
