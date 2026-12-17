package page

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

func TestHandleRetryRejectsDifferentSemanticTarget(t *testing.T) {
	baseRect := map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30}
	sharedTestID := func(id, text string) map[string]interface{} {
		m := protoMatch(baseRect)
		m["tag"] = "button"
		m["role"] = "button"
		m["editable"] = false
		m["testid"] = "submit"
		m["id"] = id
		m["text"] = text
		m["a11y"] = text
		m["stable_sel"] = `[data-testid="submit"]`
		return m
	}
	structuralPath := func(text string) map[string]interface{} {
		m := protoMatch(baseRect)
		m["tag"] = "button"
		m["role"] = "button"
		m["editable"] = false
		m["id"] = ""
		m["testid"] = ""
		m["name"] = ""
		m["text"] = text
		m["a11y"] = text
		m["stable_sel"] = "div:nth-of-type(1) > button:nth-of-type(1)"
		return m
	}
	cases := []struct {
		name             string
		selector         string
		target, newMatch map[string]interface{}
	}{
		{
			name: "候选数从二变一时ID不同", selector: "testid=submit",
			target: sharedTestID("left", "保存"), newMatch: sharedTestID("right", "删除"),
		},
		{
			name: "无强锚点时同位置文案与可访问名变化", selector: "button",
			target: structuralPath("保存"), newMatch: structuralPath("删除"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := newHandleConn("session-root")
			conn.matches = []map[string]interface{}{cloneMatchMap(tc.target)}
			conn.resolveFn = func(_ context.Context, n int) (map[string]interface{}, error) {
				if n == 1 {
					return cloneMatchMap(tc.target), nil
				}
				return cloneMatchMap(tc.newMatch), nil
			}
			conn.findAllFn = func(_ context.Context, n int) ([]map[string]interface{}, error) {
				if n == 1 {
					return []map[string]interface{}{cloneMatchMap(tc.target), cloneMatchMap(tc.newMatch)}, nil
				}
				return []map[string]interface{}{cloneMatchMap(tc.newMatch)}, nil
			}
			conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
				if objectID == "obj-1" && n >= 2 {
					obj.alive = false
					return nil, errors.New("Could not find object with given id")
				}
				return cloneMatchMap(obj.match), nil
			}
			p, _ := newHandleTestPage(t, conn)
			h, err := p.Locator(tc.selector).Nth(0).(*Locator).Resolve(context.Background())
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			err = h.Click(context.Background(), core.ActionOptions{Timeout: 3 * time.Second})
			if !core.IsCode(err, core.CodeDetached) {
				t.Fatalf("不同语义目标应返回 detached，实际 %v", err)
			}
			if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 0 {
				t.Fatalf("拒绝错误目标前仍派发了 %d 个鼠标事件", got)
			}
			wantResolves := 1 + maxHandleRetries
			if conn.resolveCalls != wantResolves || conn.findAllCalls != wantResolves {
				t.Fatalf("重试次数异常：resolve=%d findAll=%d，期望各 %d", conn.resolveCalls, conn.findAllCalls, wantResolves)
			}
		})
	}
}

func TestHandleSucceedsOnThirdRetry(t *testing.T) {
	conn := newHandleConn("session-root")
	base := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	conn.matches = []map[string]interface{}{base}
	conn.findAllFn = func(_ context.Context, n int) ([]map[string]interface{}, error) {
		if n > 1 && n < 1+maxHandleRetries {
			return nil, errors.New("Could not find object with given id")
		}
		return []map[string]interface{}{cloneMatchMap(base)}, nil
	}
	conn.infoFn = func(_ context.Context, n int, objectID string, obj *handleObject) (map[string]interface{}, error) {
		if objectID == "obj-1" && n >= 2 {
			obj.alive = false
			return nil, errors.New("Could not find object with given id")
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)

	got, err := p.Locator("#a").Text(context.Background())
	if err != nil || got != "文案" {
		t.Fatalf("第三次重试成功后应读到文案：got=%q err=%v", got, err)
	}
	wantFindAll := 1 + maxHandleRetries
	if conn.findAllCalls != wantFindAll {
		t.Fatalf("findAll 次数=%d，期望 %d（初次 + 三次重试）", conn.findAllCalls, wantFindAll)
	}
	if conn.resolveCalls != 2 || conn.textCalls != 1 {
		t.Fatalf("resolve=%d text=%d，期望 2/1", conn.resolveCalls, conn.textCalls)
	}
}

func TestHandleFrameOwnerRouteValidation(t *testing.T) {
	frameOwner := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	frameOwner["tag"] = "iframe"
	frameOwner["role"] = ""
	frameOwner["editable"] = false
	frameOwner["id"] = "same-frame"
	frameOwner["stable_sel"] = "#same-frame"
	conn := newHandleConn("session-root")
	conn.matches = []map[string]interface{}{frameOwner}
	conn.backendReply = cloneMatchMap(frameOwner)
	conn.frameID = "child"
	p, _ := newHandleTestPage(t, conn)

	h, err := p.ResolveHandle(context.Background(), "iframe")
	if err != nil {
		t.Fatalf("frame owner 应允许携带子 frame ID：%v", err)
	}
	if h.FrameID != "root" || h.BackendNodeID <= 0 || h.ObjectID == "" {
		t.Fatalf("frame owner 句柄字段异常：%+v", h)
	}
	if got, err := h.Text(context.Background()); err != nil || got != "文案" {
		t.Fatalf("frame owner 句柄读取失败：got=%q err=%v", got, err)
	}
	bh, err := p.ResolveBackendHandle(context.Background(), "root", 889)
	if err != nil {
		t.Fatalf("backend frame owner 应允许携带子 frame ID：%v", err)
	}
	if got, err := bh.Text(context.Background()); err != nil || got != "文案" {
		t.Fatalf("backend frame owner 句柄读取失败：got=%q err=%v", got, err)
	}

	normal := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	conn2 := newHandleConn("session-root")
	conn2.matches = []map[string]interface{}{normal}
	conn2.frameID = "child"
	p2, _ := newHandleTestPage(t, conn2)
	if _, err := p2.ResolveHandle(context.Background(), "#a"); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("普通元素携带其他 frame ID 仍应拒绝，实际 %v", err)
	}
}

func TestHandleDelayedOOPIFSwapKeepsFreshHandle(t *testing.T) {
	rootConn := newHandleConn("session-root")
	childConn := newHandleConn("session-child")
	rootConn.children = map[string]Conn{"remote-child": childConn}
	p, r := newHandleTestPage(t, rootConn)
	remote := &frameSession{conn: childConn, id: "session-child", root: "child", parent: r.root, ready: true}
	r.mu.Lock()
	r.sessions["child"] = remote
	r.frames["child"] = &frameState{
		frameInfo: frameInfo{ID: "child", ParentID: "root", LoaderID: "remote-doc"},
		session:   remote,
	}
	r.mu.Unlock()

	p.handleFrameEvent(r.root, "Page.frameNavigated",
		json.RawMessage(`{"frame":{"id":"child","parentId":"root","loaderId":"local-doc","url":"http://example.test/"}}`))
	if len(r.pending) != 1 {
		t.Fatalf("本地 commit 应等待旧 OOPIF detach 后被回放，pending=%d", len(r.pending))
	}
	p.handleFrameEvent(r.root, "Target.detachedFromTarget", json.RawMessage(`{"sessionId":"session-child","targetId":"child"}`))
	r.mu.Lock()
	local := r.frames["child"]
	r.mu.Unlock()
	if local == nil || local.LoaderID != "local-doc" || local.session != r.root {
		t.Fatalf("本地 commit 未安装：%+v", local)
	}

	ctx := context.Background()
	rootWorld, err := r.world(ctx, "root")
	if err != nil {
		t.Fatalf("root world: %v", err)
	}
	childWorld, err := r.world(ctx, "child")
	if err != nil {
		t.Fatalf("child world: %v", err)
	}
	h := &ElementHandle{
		SessionID: childWorld.sessionID, FrameID: childWorld.frameID,
		LoaderID: childWorld.loaderID, WorldID: childWorld.contextID,
		BackendNodeID: 1, ObjectID: "local-object", page: p,
		source: HandleSourceSelector, world: childWorld,
		owners: []frameWorld{rootWorld, childWorld}, coordOK: true,
	}
	p.registerHandle(h)
	if !h.Valid() {
		t.Fatalf("新本地句柄创建后即失效：%s", h.InvalidReason())
	}

	// 旧 remote session 的延迟 swap 不得影响已经绑定新本地 state 的句柄。
	p.handleFrameEvent(remote, "Page.frameDetached", json.RawMessage(`{"frameId":"child","reason":"swap"}`))
	if !h.Valid() {
		t.Fatalf("旧 session 延迟 swap 误失效新句柄：%s", h.InvalidReason())
	}

	// 当前 session 的真实 swap 仍必须失效旧 state 上的句柄。
	p.handleFrameEvent(r.root, "Page.frameDetached", json.RawMessage(`{"frameId":"child","reason":"swap"}`))
	if h.Valid() {
		t.Fatal("当前 session swap 后旧句柄仍有效")
	}
}

type blockingReleaseConn struct {
	*handleConn
	mu           sync.Mutex
	attempted    bool
	releaseLimit time.Time
}

func (c *blockingReleaseConn) Call(ctx context.Context, method string, params, out interface{}) error {
	if method == "Runtime.releaseObject" {
		deadline, _ := ctx.Deadline()
		c.mu.Lock()
		c.attempted = true
		c.releaseLimit = deadline
		c.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	return c.handleConn.Call(ctx, method, params, out)
}

func (c *blockingReleaseConn) snapshot() (bool, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.attempted, c.releaseLimit
}

func TestHandleCleanupHonorsActionTimeout(t *testing.T) {
	base := newHandleConn("session-root")
	base.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	p, r := newHandleTestPage(t, base)
	wrapped := &blockingReleaseConn{handleConn: base}
	p.mu.Lock()
	p.conn = wrapped
	p.mu.Unlock()
	r.mu.Lock()
	r.root.conn = wrapped
	r.mu.Unlock()

	const budget = 80 * time.Millisecond
	start := time.Now()
	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: budget})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Click: %v", err)
	}
	attempted, releaseLimit := wrapped.snapshot()
	if !attempted {
		t.Fatal("动作结束时未尝试释放远端对象")
	}
	if latest := start.Add(budget + 150*time.Millisecond); releaseLimit.IsZero() || releaseLimit.After(latest) {
		t.Fatalf("清理超时上限 %s 晚于动作总截止时间 %s", releaseLimit, latest)
	}
	if elapsed > 350*time.Millisecond {
		t.Fatalf("清理阻塞使 %s 动作耗时 %s", budget, elapsed)
	}
}

func TestHandleInspectTimeoutReturnsTimeoutCode(t *testing.T) {
	conn := newHandleConn("session-root")
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	conn.infoFn = func(ctx context.Context, n int, _ string, obj *handleObject) (map[string]interface{}, error) {
		if n >= 2 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return cloneMatchMap(obj.match), nil
	}
	p, _ := newHandleTestPage(t, conn)
	start := time.Now()
	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{
		Timeout: 100 * time.Millisecond, SkipFailureArtifacts: true,
	})
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("inspect 超时应返回 timeout，实际 %T %v", err, err)
	}
	// 预算耗尽后最多再补一次只读归因（actionabilityGraceTimeout = 1s），
	// 用于把裸 timeout 归因为 not_visible/blocked；1.5s 是含该归因的上界。
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("inspect 超时返回过晚：%s", elapsed)
	}
}

func TestHandleNilAndZeroValueReturnDetached(t *testing.T) {
	ctx := context.Background()
	var nilHandle *ElementHandle
	if err := nilHandle.Click(ctx, core.ActionOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("nil handle Click 应返回 detached，实际 %v", err)
	}
	if _, err := nilHandle.Text(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("nil handle Text 应返回 detached，实际 %v", err)
	}
	var zero ElementHandle
	if err := zero.Click(ctx, core.ActionOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("零值 handle Click 应返回 detached，实际 %v", err)
	}
}

func TestHandleBackendRetryDoesNotLogPhantomRetry(t *testing.T) {
	logs := captureLogs(t)
	conn := newHandleConn("session-root")
	base := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	conn.matches = []map[string]interface{}{base}
	conn.backendReply = cloneMatchMap(base)
	p, _ := newHandleTestPage(t, conn)
	bh, err := p.ResolveBackendHandle(context.Background(), "root", 888)
	if err != nil {
		t.Fatalf("ResolveBackendHandle: %v", err)
	}
	conn.mu.Lock()
	if obj := conn.objects[bh.ObjectID]; obj != nil {
		obj.alive = false
	}
	conn.mu.Unlock()
	if err := bh.Click(context.Background(), core.ActionOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("陈旧 backendNodeId 句柄应返回 detached，实际 %v", err)
	}
	for _, line := range *logs {
		if strings.Contains(line, "handle_retry") {
			t.Fatalf("backendNodeId 未实际重解析却记录 handle_retry：%s", line)
		}
	}
	if !logsContain(logs, "error_code=detached", "failure_class=handle_detached", "retryable=false",
		"session=session-root", "page=root", "frame=root",
		"handle_source=backendNodeId", "retries=0") {
		t.Fatalf("缺少 backendNodeId 最终失败日志：%v", *logs)
	}
}

func TestHandleScopeCapabilityFailureLogs(t *testing.T) {
	logs := captureLogs(t)
	p, _ := newProtoPage(t, core.EngineOptions{})
	ctx := context.Background()
	err := p.Frame("#outer").Locator("#x").Click(ctx, core.ActionOptions{
		Timeout: time.Second, SkipFailureArtifacts: true,
	})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("无 frame routing 的跨 frame 点击应返回 unsupported，实际 %v", err)
	}
	if !logsContain(logs, "op=click", "error_code=unsupported_capability",
		"failure_class=unsupported_capability", "retryable=false",
		"session=proto-1", "page=proto-1", "frame=proto-1",
		"handle_source=selector", "retries=0") {
		t.Fatalf("缺少动作能力缺失日志：%v", *logs)
	}

	if _, err := p.Frame("#outer").Locator("#x").(*Locator).Resolve(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("无 frame routing 的跨 frame Resolve 应返回 unsupported，实际 %v", err)
	}
	if !logsContain(logs, "op=resolve_handle", "error_code=unsupported_capability",
		"failure_class=unsupported_capability", "retryable=false",
		"session=proto-1", "page=proto-1", "frame=proto-1",
		"handle_source=selector", "retries=0") {
		t.Fatalf("缺少 Resolve 能力缺失日志：%v", *logs)
	}
}
