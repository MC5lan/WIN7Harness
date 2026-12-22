package page

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// adoptRaceTransport 在 limitTransport 基础上允许指定 Dial 返回的连接与
// NewTarget 返回的目标，用来确定性编排 discovery 与 Context.NewPage 的竞态时序。
type adoptRaceTransport struct {
	*limitTransport
	dialFn            func(ws string) Conn
	newTargetOverride func() (Target, error)
}

func (t *adoptRaceTransport) Dial(_ context.Context, ws string) (Conn, error) {
	if t.dialFn != nil {
		return t.dialFn(ws), nil
	}
	return t.limitTransport.Dial(context.Background(), ws)
}

func (t *adoptRaceTransport) NewTarget(ctx context.Context, rawURL string) (Target, error) {
	if t.newTargetOverride != nil {
		return t.newTargetOverride()
	}
	return t.limitTransport.NewTarget(ctx, rawURL)
}

// adoptScopeTransport 在 adoptRaceTransport 基础上实现 ContextTransport，
// 让隔离 Context 的 NewPage 命中预先由 discovery 注册的同一目标。
type adoptScopeTransport struct {
	*adoptRaceTransport
	newTargetIn Target
	browserCtx  string
}

func (t *adoptScopeTransport) CreateBrowserContext(context.Context) (string, error) {
	return t.browserCtx, nil
}

func (t *adoptScopeTransport) BrowserContexts(context.Context) ([]string, error) {
	return []string{t.browserCtx}, nil
}

func (t *adoptScopeTransport) DisposeBrowserContext(context.Context, string) error { return nil }

func (t *adoptScopeTransport) NewTargetIn(context.Context, string, string) (Target, error) {
	return t.newTargetIn, nil
}

// newAdoptRaceTransport 预置单个页面目标 targetID；Dial 固定返回 conn（若提供）。
func newAdoptRaceTransport(targetID string, conn Conn) *adoptRaceTransport {
	base := &limitTransport{}
	base.add(targetID)
	tr := &adoptRaceTransport{limitTransport: base}
	if conn != nil {
		tr.dialFn = func(string) Conn { return conn }
	}
	// Context.NewPage 通过 NewTarget 拿到的目标就是 discovery 已注册的同一目标。
	tr.newTargetOverride = func() (Target, error) {
		return Target{ID: targetID, Type: "page", URL: "about:blank", WSUrl: "ws://" + targetID}, nil
	}
	return tr
}

// newAdoptRaceEngine 构造不启动 discovery/reap 循环的测试引擎，并声明 M4 路由能力。
func newAdoptRaceEngine(tr Transport) *Engine {
	e := newLimitEngine(tr)
	e.opts.Capabilities = core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4
	return e
}

// adoptRaceTarget 返回预置 race-1 目标的描述。
func adoptRaceTarget() Target {
	return Target{ID: "race-1", Type: "page", URL: "http://example.test/race-1", WSUrl: "ws://race-1"}
}

// gatedNetworkEnableConn 在 Network.enable 调用处阻塞，直到 release 被关闭；
// 其余 CDP 调用照常记录并返回 nil（直接复用 protoConn 的调用记录）。
func gatedNetworkEnableConn() (conn *protoConn, entered chan struct{}, release func()) {
	entered = make(chan struct{}, 1)
	releaseCh := make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(releaseCh) }) }

	conn = newProtoConn()
	conn.onCall = func(method string) {
		if method != "Network.enable" {
			return
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		<-releaseCh
	}
	return conn, entered, release
}

// T1a：discovery 先注册页面并卡在 p.start()，Context.NewPage 必须等待 start 完成，
// 不能把帧树/域尚未就绪的页面交给调用方；随后接管时 owner 不得被 adopt 覆盖。
func TestEngineAdoptRaceDiscoveryFirstKeepsRunnerOwner(t *testing.T) {
	conn, entered, release := gatedNetworkEnableConn()
	defer release()

	tr := newAdoptRaceTransport("race-1", conn)
	e := newAdoptRaceEngine(tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	ctx := context.Background()
	c, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	runner := c.(*Context)

	if err := runner.AddRoute(ctx, core.RouteRule{
		Pattern: "**/api/data", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 201, Body: []byte(`{"ok":true}`)},
	}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}

	// 扮演 discovery：owned=false 调 dialAndRegister，p.start() 卡在 Network.enable。
	dialDone := make(chan error, 1)
	go func() {
		_, err := e.dialAndRegister(ctx, adoptRaceTarget(), "", false)
		dialDone <- err
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("discovery 未进入 Network.enable gate")
	}
	p, ok := e.PageByID("race-1")
	if !ok {
		t.Fatal("discovery 尚未把 race-1 注册进 e.pages")
	}

	// 主流程 Context.NewPage 复用 discovery 创建的页面：在 start 完成前不得返回。
	type newPageResult struct {
		page core.Page
		err  error
	}
	npCh := make(chan newPageResult, 1)
	go func() {
		np, err := runner.NewPage(ctx, core.PageOptions{})
		npCh <- newPageResult{page: np, err: err}
	}()
	select {
	case res := <-npCh:
		if res.err == nil && res.page != nil {
			_ = res.page.Close(context.Background())
		}
		t.Fatal("NewPage 在页面 start 完成前返回（帧树/域尚未就绪）")
	case <-time.After(300 * time.Millisecond):
	}

	// 放行 gate：discovery 的 p.start() 完成并走到 adoptAttachedPage。
	release()
	var res newPageResult
	select {
	case res = <-npCh:
	case <-time.After(3 * time.Second):
		t.Fatal("NewPage 在 start 完成后仍未返回")
	}
	if res.err != nil {
		t.Fatalf("NewPage: %v", res.err)
	}
	np := res.page
	if len(conn.callsBy("Page.setLifecycleEventsEnabled")) == 0 {
		t.Fatal("NewPage 返回时 start 尚未完成（CDP 域与帧树未就绪）")
	}
	select {
	case err := <-dialDone:
		if err != nil {
			t.Fatalf("discovery dialAndRegister: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("discovery dialAndRegister 未返回")
	}
	if np.(*Page) != p {
		t.Fatal("NewPage 应复用 discovery 已注册的同一 Page 对象")
	}
	if got := p.ownerContext(); got != runner {
		t.Fatalf("页面 owner 应保持为 runner Context，实际被覆盖为 %p（期望 %p）", got, runner)
	}
	if attached := e.attachedContext(); attached != nil && containsPage(attached.Pages(), p) {
		t.Fatal("attachedContext 不应残留已接管页面的 stale 引用")
	}

	routeEmitPaused(conn, "r1", "http://example.test/api/data", "GET", "XHR")
	call := routeWaitCall(t, conn, "Fetch.fulfillRequest", "r1")
	if intParam(call.Params["responseCode"]) != 201 {
		t.Fatalf("fulfillRequest responseCode 应为 201：%+v", call.Params)
	}
	routeAssertNoCall(t, conn, "Fetch.continueRequest", "r1")
}

// discovery 先注册页面时只挂默认下载作用域；Context.NewPage 接管后必须补挂
// 隔离 Context 的作用域，否则 Browser.setDownloadBehavior 会落到默认上下文。
func TestEngineDiscoveryFirstPageInheritsRunnerDownloadScope(t *testing.T) {
	conn := newProtoConn()
	target := Target{ID: "race-dl", Type: "page", URL: "about:blank", WSUrl: "ws://race-dl"}
	tr := &adoptScopeTransport{
		adoptRaceTransport: newAdoptRaceTransport(target.ID, conn),
		newTargetIn:        target,
		browserCtx:         "ctx-dl",
	}
	e := newAdoptRaceEngine(tr)
	root := normalizeExistingPathTree(t.TempDir())
	e.opts.AllowedLocalPaths = []string{root}
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	ctx := context.Background()
	p, err := e.dialAndRegister(ctx, target, "", false)
	if err != nil {
		t.Fatalf("discovery dialAndRegister: %v", err)
	}
	runnerRaw, err := e.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	runner := runnerRaw.(*Context)

	np, err := runner.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if np.(*Page) != p {
		t.Fatal("NewPage 应复用 discovery 已注册的同一 Page 对象")
	}
	if p.getDownloadScope() != runner.downloadScope {
		t.Fatalf("接管后页面未挂上 runner Context 的下载作用域：got=%p want=%p", p.getDownloadScope(), runner.downloadScope)
	}
	if err := p.ConfigureDownload(ctx, core.DownloadOptions{Directory: filepath.Join(root, "downloads")}); err != nil {
		t.Fatalf("ConfigureDownload: %v", err)
	}
	calls := conn.callsBy("Browser.setDownloadBehavior")
	if len(calls) == 0 {
		t.Fatal("未调用 Browser.setDownloadBehavior")
	}
	if got, _ := calls[len(calls)-1].Params["browserContextId"].(string); got != "ctx-dl" {
		t.Fatalf("下载行为未绑定隔离 browserContextId：got=%q params=%+v", got, calls[len(calls)-1].Params)
	}
}

// containsPage 判断页面切片中是否包含指定页面。
func containsPage(pages []core.Page, target core.Page) bool {
	for _, p := range pages {
		if p == target {
			return true
		}
	}
	return false
}

// T1b：反向时序——discovery 已正常完成 adopt（owner=attachedContext），
// 随后 Context.NewPage 接管同一目标：owned 提升、owner 切换、attachedContext 摘除 stale 引用。
func TestEngineAdoptRaceAttachFirstThenNewPageTakesOver(t *testing.T) {
	conn := newProtoConn()
	tr := newAdoptRaceTransport("race-1", conn)
	e := newAdoptRaceEngine(tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	ctx := context.Background()
	c, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	runner := c.(*Context)

	// discovery 不加 gate 正常完成：owner 应为 attachedContext。
	p, err := e.dialAndRegister(ctx, adoptRaceTarget(), "", false)
	if err != nil {
		t.Fatalf("discovery dialAndRegister: %v", err)
	}
	attached := e.attachedContext()
	if attached == nil {
		t.Fatal("attachedContext 未创建")
	}
	if p.ownerContext() != attached {
		t.Fatalf("discovery 完成后页面应归属 attachedContext")
	}
	if !containsPage(attached.Pages(), p) {
		t.Fatal("attachedContext 应包含 discovery 纳管的页面")
	}

	// Context.NewPage 接管同一 target ID。
	np, err := runner.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if np.(*Page) != p {
		t.Fatal("NewPage 应复用 discovery 已注册的同一 Page 对象")
	}
	if !p.owned {
		t.Fatal("Context.NewPage 接管后 owned 应提升为 true")
	}
	if p.ownerContext() != runner {
		t.Fatalf("接管后页面 owner 应为 runner Context")
	}
	if containsPage(attached.Pages(), p) {
		t.Fatal("attachedContext 不应残留已接管页面的 stale 引用")
	}

	if err := runner.AddRoute(ctx, core.RouteRule{
		Pattern: "**/api/data", Action: core.RouteActionFulfill,
		Fulfill: &core.FulfillOptions{ResponseCode: 201, Body: []byte(`{"ok":true}`)},
	}); err != nil {
		t.Fatalf("AddRoute: %v", err)
	}
	routeEmitPaused(conn, "r1", "http://example.test/api/data", "GET", "XHR")
	call := routeWaitCall(t, conn, "Fetch.fulfillRequest", "r1")
	if intParam(call.Params["responseCode"]) != 201 {
		t.Fatalf("fulfillRequest responseCode 应为 201：%+v", call.Params)
	}
	routeAssertNoCall(t, conn, "Fetch.continueRequest", "r1")
}

// T2：adoptAttachedPage 对已归属其他 Context 的页面必须跳过并返回 false。
func TestAdoptAttachedPageSkipsPageOwnedByOtherContext(t *testing.T) {
	tr := &limitTransport{}
	e := newLimitEngine(tr)
	t.Cleanup(func() { _ = e.Close(context.Background()) })

	ctx := context.Background()
	c, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	runner := c.(*Context)
	pRaw, err := runner.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := pRaw.(*Page)

	attached := e.attachedContext()
	if attached == nil {
		t.Fatal("attachedContext 未创建")
	}
	if attached.adoptAttachedPage(p) {
		t.Fatal("已归属其他 Context 的页面不应被收养")
	}
	if p.ownerContext() != runner {
		t.Fatal("跳过 adopt 不应改变页面 owner")
	}
	if containsPage(attached.Pages(), p) {
		t.Fatal("跳过 adopt 不应把页面加入 attachedContext")
	}
}

// snapshotPatterns 提取快照参数里的 urlPattern 列表。
func snapshotPatterns(t *testing.T, params map[string]interface{}) []string {
	t.Helper()
	raw, ok := params["patterns"].([]map[string]interface{})
	if !ok {
		t.Fatalf("snapshot patterns 类型异常：%T", params["patterns"])
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		pattern, _ := p["urlPattern"].(string)
		out = append(out, pattern)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// T4：fetchEnableSnapshot 一次持锁同时返回 active 与 params。
func TestFetchEnableSnapshotStates(t *testing.T) {
	cases := []struct {
		name         string
		setup        func(t *testing.T, c *Context)
		wantActive   bool
		wantPatterns []string
		wantAuth     bool
	}{
		{
			name:         "无规则",
			setup:        func(*testing.T, *Context) {},
			wantActive:   false,
			wantPatterns: []string{},
			wantAuth:     false,
		},
		{
			name: "注册规则",
			setup: func(t *testing.T, c *Context) {
				if err := c.AddRoute(context.Background(), core.RouteRule{Pattern: "**/api/*", Action: core.RouteActionBlock}); err != nil {
					t.Fatalf("AddRoute: %v", err)
				}
			},
			wantActive:   true,
			wantPatterns: []string{"**/api/*"},
			wantAuth:     false,
		},
		{
			name: "authSet",
			setup: func(t *testing.T, c *Context) {
				if err := c.SetHTTPAuth(context.Background(), core.AuthCredential{Username: "u", Password: "p"}); err != nil {
					t.Fatalf("SetHTTPAuth: %v", err)
				}
			},
			wantActive:   true,
			wantPatterns: []string{"*"},
			wantAuth:     true,
		},
		{
			name: "authSet 覆盖规则 patterns",
			setup: func(t *testing.T, c *Context) {
				if err := c.AddRoute(context.Background(), core.RouteRule{Pattern: "**/api/*", Action: core.RouteActionBlock}); err != nil {
					t.Fatalf("AddRoute: %v", err)
				}
				if err := c.SetHTTPAuth(context.Background(), core.AuthCredential{Username: "u", Password: "p"}); err != nil {
					t.Fatalf("SetHTTPAuth: %v", err)
				}
			},
			wantActive:   true,
			wantPatterns: []string{"*"},
			wantAuth:     true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, c := routeNewContextForTest(t)
			tc.setup(t, c)
			params, active := c.fetchEnableSnapshot()
			if active != tc.wantActive {
				t.Fatalf("active=%v，期望 %v", active, tc.wantActive)
			}
			if got := snapshotPatterns(t, params); !equalStrings(got, tc.wantPatterns) {
				t.Fatalf("patterns=%v，期望 %v", got, tc.wantPatterns)
			}
			auth, ok := params["handleAuthRequests"].(bool)
			if !ok || auth != tc.wantAuth {
				t.Fatalf("handleAuthRequests=%v（存在=%v），期望 %v", auth, ok, tc.wantAuth)
			}
		})
	}
}

// T4 并发回归：AddRoute/ClearRoutes 与 fetchEnableSnapshot 并发时，
// 任何 active=true 的快照都必须携带非空 patterns，auth 语义保持一致。
func TestFetchEnableSnapshotConcurrentWithAddClear(t *testing.T) {
	_, _, c := routeNewContextForTest(t)
	ctx := context.Background()
	done := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			if err := c.AddRoute(ctx, core.RouteRule{Pattern: "**/api/*", Action: core.RouteActionBlock}); err != nil {
				errCh <- err
				return
			}
			if err := c.ClearRoutes(ctx); err != nil {
				errCh <- err
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			select {
			case err := <-errCh:
				t.Fatalf("并发 AddRoute/ClearRoutes 失败：%v", err)
			default:
			}
			return
		default:
		}
		params, active := c.fetchEnableSnapshot()
		patterns := snapshotPatterns(t, params)
		auth, ok := params["handleAuthRequests"].(bool)
		if !ok {
			t.Fatalf("handleAuthRequests 缺失或类型异常：%+v", params)
		}
		if active {
			if len(patterns) == 0 {
				t.Fatalf("active=true 时 patterns 不应为空：%+v", params)
			}
			if auth && (!equalStrings(patterns, []string{"*"})) {
				t.Fatalf("auth 模式 patterns 应为 [*]，实际 %v", patterns)
			}
		} else {
			if len(patterns) != 0 || auth {
				t.Fatalf("active=false 时不应带拦截配置：%+v", params)
			}
		}
	}
}
