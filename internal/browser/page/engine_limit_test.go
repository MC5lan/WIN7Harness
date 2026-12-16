package page

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"win7harness/internal/browser/core"
)

// limitTransport 是带 target 列表的假传输：只验证引擎的连接/淘汰逻辑。
type limitTransport struct {
	mu      sync.Mutex
	targets []Target
	dialed  []string
	closed  []string
	seq     int
}

func (t *limitTransport) add(id string) {
	t.mu.Lock()
	t.targets = append(t.targets, Target{ID: id, Type: "page", URL: "http://example.test/" + id, WSUrl: "ws://" + id})
	t.mu.Unlock()
}

func (t *limitTransport) Targets(context.Context) ([]Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Target(nil), t.targets...), nil
}

func (t *limitTransport) Dial(_ context.Context, ws string) (Conn, error) {
	t.mu.Lock()
	t.dialed = append(t.dialed, ws)
	t.mu.Unlock()
	return newProtoConn(), nil
}

func (t *limitTransport) NewTarget(_ context.Context, rawURL string) (Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	tg := Target{ID: fmt.Sprintf("new-%d", t.seq), Type: "page", URL: rawURL, WSUrl: fmt.Sprintf("ws://new-%d", t.seq)}
	t.targets = append(t.targets, tg)
	return tg, nil
}

func (t *limitTransport) CloseTarget(_ context.Context, id string) error {
	t.mu.Lock()
	t.closed = append(t.closed, id)
	t.mu.Unlock()
	return nil
}

func (t *limitTransport) closeCalls() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.closed...)
}

// newLimitEngine 不启动 discovery 循环：容量逻辑与目标发现解耦。
func newLimitEngine(tr Transport) *Engine {
	return &Engine{
		opts:  core.EngineOptions{Capabilities: core.CapabilitiesM2}.Normalize(),
		tr:    tr,
		name:  "limit",
		pages: map[string]*Page{},
		known: map[string]bool{},
		stop:  make(chan struct{}),
	}
}

func newLimitEngineWithTargets(t *testing.T, ids ...string) (*Engine, *limitTransport) {
	t.Helper()
	tr := &limitTransport{}
	for _, id := range ids {
		tr.add(id)
	}
	e := newLimitEngine(tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e, tr
}

// SPEC-024：最多 3 条 page 连接，第 4 个按 LRU 淘汰而不是无限扩张。
func TestEngineMaxThreePages(t *testing.T) {
	e, tr := newLimitEngineWithTargets(t, "t1", "t2", "t3", "t4")
	ctx := context.Background()
	for _, id := range []string{"t1", "t2", "t3"} {
		if _, err := e.AttachPage(ctx, id); err != nil {
			t.Fatalf("attach %s: %v", id, err)
		}
	}
	if got := len(e.Pages()); got != 3 {
		t.Fatalf("纳管页面数=%d，期望 3", got)
	}
	// 固定使用时间，避免依赖时钟精度（Windows 上 UnixNano 可能同值）。
	setLastUsed(t, e, "t1", 100)
	setLastUsed(t, e, "t2", 200)
	setLastUsed(t, e, "t3", 300)
	p4, err := e.AttachPage(ctx, "t4")
	if err != nil {
		t.Fatalf("第 4 个页面应淘汰 LRU 而不是报错：%v", err)
	}
	if got := len(e.Pages()); got != 3 {
		t.Fatalf("淘汰后页面数=%d，期望 3", got)
	}
	if _, ok := e.PageByID("t1"); ok {
		t.Fatal("最久未用的 t1 应被淘汰")
	}
	if _, ok := e.PageByID(p4.ID()); !ok {
		t.Fatal("t4 应已纳管")
	}
	// 淘汰只能断 WS，不能关用户的标签页。
	if calls := tr.closeCalls(); len(calls) != 0 {
		t.Fatalf("淘汰不应调用 Target.closeTarget：%v", calls)
	}
}

// active 页面不能被淘汰（tools 始终附着同一个活动标签）。
func TestEngineActivePageIsNotEvicted(t *testing.T) {
	e, _ := newLimitEngineWithTargets(t, "t1", "t2", "t3", "t4", "t5")
	ctx := context.Background()
	if _, err := e.AttachPage(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	e.SetActiveTarget("t1")
	for _, id := range []string{"t2", "t3", "t4", "t5"} {
		if _, err := e.AttachPage(ctx, id); err != nil {
			t.Fatalf("attach %s: %v", id, err)
		}
	}
	if _, ok := e.PageByID("t1"); !ok {
		t.Fatal("active 页面被淘汰了")
	}
	if got := len(e.Pages()); got != 3 {
		t.Fatalf("页面数=%d，期望 3", got)
	}
}

// Context 新建的 owned 页面不能被淘汰（否则 Context 里会留下失效引用）。
func TestEngineOwnedPageIsNotEvicted(t *testing.T) {
	e, _ := newLimitEngineWithTargets(t, "t1", "t2", "t3", "t4", "t5")
	ctx := context.Background()
	c, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	owned, err := c.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	for _, id := range []string{"t1", "t2", "t3", "t4"} {
		if _, err := e.AttachPage(ctx, id); err != nil {
			t.Fatalf("attach %s: %v", id, err)
		}
	}
	if _, ok := e.PageByID(owned.ID()); !ok {
		t.Fatal("owned 页面被淘汰了")
	}
	if got := len(e.Pages()); got != 3 {
		t.Fatalf("页面数=%d，期望 3", got)
	}
}

// active + 全 owned 时无对象可淘汰：显式报错，而不是偷偷扩容或关掉用户标签。
func TestEngineReturnsLimitErrorWhenAllPagesPinned(t *testing.T) {
	e, _ := newLimitEngineWithTargets(t, "t1")
	ctx := context.Background()
	c, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxAttachedPages; i++ {
		if _, err := c.NewPage(ctx, core.PageOptions{}); err != nil {
			t.Fatalf("NewPage %d: %v", i, err)
		}
	}
	_, err = e.AttachPage(ctx, "t1")
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("无可淘汰对象时应报 unsupported，实际 %v", err)
	}
}

// 被淘汰的页面可以再次显式接入（known 只阻止自动发现回连）。
func TestEngineEvictedPageCanBeAttachedExplicitly(t *testing.T) {
	e, _ := newLimitEngineWithTargets(t, "t1", "t2", "t3", "t4")
	ctx := context.Background()
	for _, id := range []string{"t1", "t2", "t3"} {
		if _, err := e.AttachPage(ctx, id); err != nil {
			t.Fatalf("attach %s: %v", id, err)
		}
	}
	setLastUsed(t, e, "t1", 100)
	setLastUsed(t, e, "t2", 200)
	setLastUsed(t, e, "t3", 300)
	if _, err := e.AttachPage(ctx, "t4"); err != nil {
		t.Fatalf("attach t4: %v", err)
	}
	if _, ok := e.PageByID("t1"); ok {
		t.Fatal("t1 应已被淘汰")
	}
	if _, err := e.AttachPage(ctx, "t1"); err != nil {
		t.Fatalf("被淘汰页面应能重新接入：%v", err)
	}
	if _, ok := e.PageByID("t1"); !ok {
		t.Fatal("t1 重新接入失败")
	}
}

// M2：共享 browser session 的 ContextTransport 使用独立 Context 配额，
// 不受旧 page 级直连的 3 页上限限制，也不会被 active 外部页面挤占名额。
func TestEngineContextTransportPageLimitFollowsContextConfig(t *testing.T) {
	tr := newCtxTransport()
	tr.mu.Lock()
	external := tr.newTargetLocked("about:blank", "")
	tr.mu.Unlock()
	e := newCtxEngine(core.EngineOptions{MaxContexts: 2, MaxPagesPerContext: 2}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	active, err := e.AttachPage(ctx, external.ID)
	if err != nil {
		t.Fatalf("AttachPage external: %v", err)
	}
	e.SetActiveTarget(active.ID())
	for ci := 0; ci < 2; ci++ {
		c, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("NewContext %d: %v", ci, err)
		}
		for pi := 0; pi < 2; pi++ {
			if _, err := c.NewPage(ctx, core.PageOptions{}); err != nil {
				t.Fatalf("context %d NewPage %d: %v", ci, pi, err)
			}
		}
	}
	if got := len(e.Pages()); got != 5 {
		t.Fatalf("active 外部页 + 2×2 Context 页面数=%d，期望 5", got)
	}
}

// 共享 session 时非 Context 页面沿用 3 页 LRU，与 Context owned 配额分开计算。
func TestEngineContextQuotaSeparatesNonContextPages(t *testing.T) {
	tr := newCtxTransport()
	e := newCtxEngine(core.EngineOptions{MaxContexts: 2, MaxPagesPerContext: 2}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	for ci := 0; ci < 2; ci++ {
		c, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatal(err)
		}
		for pi := 0; pi < 2; pi++ {
			if _, err := c.NewPage(ctx, core.PageOptions{}); err != nil {
				t.Fatalf("context page: %v", err)
			}
		}
	}
	ids := []string{"ext-1", "ext-2", "ext-3", "ext-4"}
	tr.mu.Lock()
	for _, id := range ids {
		tr.targets[id] = Target{ID: id, Type: "page", URL: "http://example.test/" + id, WSUrl: "ws://" + id}
	}
	tr.mu.Unlock()
	for i, id := range ids {
		if _, err := e.AttachPage(ctx, id); err != nil {
			t.Fatalf("attach %s: %v", id, err)
		}
		if i < 3 {
			setLastUsed(t, e, id, int64(i+1))
		}
	}
	if got := len(e.Pages()); got != 7 {
		t.Fatalf("4 owned + 3 非 Context 页面数=%d，期望 7", got)
	}
	if _, ok := e.PageByID(ids[0]); ok {
		t.Fatalf("非 Context 第 4 页接入后应淘汰最久未用的 %s", ids[0])
	}
}

type blockingCtxTransport struct {
	*ctxTransport
	block   int32
	entered chan struct{}
	release chan struct{}
}

// 该假传输实现 ContextTransport 但每页独立 Dial，必须继续受旧 3 页总上限约束。
func (t *blockingCtxTransport) SharedBrowserSession() bool { return false }

func (t *blockingCtxTransport) Dial(ctx context.Context, ws string) (Conn, error) {
	if atomic.LoadInt32(&t.block) == 1 {
		t.entered <- struct{}{}
		<-t.release
	}
	return t.ctxTransport.Dial(ctx, ws)
}

// 并发建连在第二次容量复核时若已满且无 victim，必须拒绝而不是突破上限。
func TestEngineRejectsConcurrentOverflowAfterDial(t *testing.T) {
	base := newCtxTransport()
	tr := &blockingCtxTransport{ctxTransport: base, entered: make(chan struct{}, 2), release: make(chan struct{})}
	base.mu.Lock()
	external := base.newTargetLocked("about:blank", "")
	base.mu.Unlock()
	e := newCtxEngine(core.EngineOptions{MaxContexts: 2, MaxPagesPerContext: 2}, tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	ctx := context.Background()
	active, err := e.AttachPage(ctx, external.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.SetActiveTarget(active.ID())
	c1, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c1.NewPage(ctx, core.PageOptions{}); err != nil {
		t.Fatal(err)
	}

	atomic.StoreInt32(&tr.block, 1)
	errCh := make(chan error, 2)
	go func() {
		_, err := c1.NewPage(ctx, core.PageOptions{})
		errCh <- err
	}()
	go func() {
		_, err := c2.NewPage(ctx, core.PageOptions{})
		errCh <- err
	}()
	<-tr.entered
	<-tr.entered
	close(tr.release)
	errs := []error{<-errCh, <-errCh}
	var okCount, unsupportedCount int
	for _, err := range errs {
		switch {
		case err == nil:
			okCount++
		case core.IsCode(err, core.CodeUnsupported):
			unsupportedCount++
		default:
			t.Fatalf("并发 NewPage 返回意外错误：%v", err)
		}
	}
	if okCount != 1 || unsupportedCount != 1 {
		t.Fatalf("并发 NewPage 结果成功=%d unsupported=%d，期望各 1", okCount, unsupportedCount)
	}
	if got := len(e.Pages()); got != 3 {
		t.Fatalf("并发超限复核后页面数=%d，期望 3", got)
	}
}

// setLastUsed 固定页面的 LRU 时间戳，让淘汰断言不依赖时钟精度。
func setLastUsed(t *testing.T, e *Engine, id string, nanos int64) {
	t.Helper()
	p, ok := e.PageByID(id)
	if !ok {
		t.Fatalf("页面 %s 不在注册表中", id)
	}
	atomic.StoreInt64(&p.lastUsed, nanos)
}
