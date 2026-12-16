package page

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

type closedHandleConn struct {
	*handleConn
	connectedRoot map[string]interface{}
	searchIDs     []int64
	nodeDescs     map[int64]map[string]interface{}
	closedMatches map[int64]map[string]interface{}
	failMethod    map[string]error
}

func newClosedHandleConn() *closedHandleConn {
	return &closedHandleConn{
		handleConn:    newHandleConn("session-root"),
		connectedRoot: closedPageTree(false),
		nodeDescs: map[int64]map[string]interface{}{
			21: {"nodeId": 0, "backendNodeId": 21, "nodeType": 1, "nodeName": "BUTTON"},
		},
		closedMatches: map[int64]map[string]interface{}{},
		failMethod:    map[string]error{},
	}
}

func (c *closedHandleConn) record(method string, params interface{}) {
	c.handleConn.mu.Lock()
	c.handleConn.calls = append(c.handleConn.calls, protoCall{Method: method, Params: toParamMap(params)})
	c.handleConn.mu.Unlock()
}

func (c *closedHandleConn) Call(ctx context.Context, method string, params, out interface{}) error {
	if err := c.failMethod[method]; err != nil {
		c.record(method, params)
		return err
	}
	pm := toParamMap(params)
	switch method {
	case "DOM.getDocument":
		c.record(method, params)
		return decodeInto(out, map[string]interface{}{"root": c.connectedRoot})
	case "DOM.performSearch":
		c.record(method, params)
		return decodeInto(out, map[string]interface{}{"searchId": "closed-search", "resultCount": len(c.searchIDs)})
	case "DOM.getSearchResults":
		c.record(method, params)
		from, to := intParam(pm["fromIndex"]), intParam(pm["toIndex"])
		if from < 0 {
			from = 0
		}
		if to > len(c.searchIDs) {
			to = len(c.searchIDs)
		}
		ids := []int64{}
		if from < to {
			ids = append(ids, c.searchIDs[from:to]...)
		}
		return decodeInto(out, map[string]interface{}{"nodeIds": ids})
	case "DOM.describeNode":
		if _, ok := pm["nodeId"]; ok {
			c.record(method, params)
			id := int64(intParam(pm["nodeId"]))
			node := c.nodeDescs[id]
			if node == nil {
				return errors.New("Could not find node")
			}
			return decodeInto(out, map[string]interface{}{"node": node})
		}
	case "DOM.pushNodesByBackendIdsToFrontend":
		c.record(method, params)
		ids, _ := pm["backendNodeIds"].([]interface{})
		outIDs := make([]int64, 0, len(ids))
		for i := range ids {
			outIDs = append(outIDs, int64(100+i))
		}
		return decodeInto(out, map[string]interface{}{"nodeIds": outIDs})
	case "DOM.resolveNode":
		c.record(method, params)
		backend := int64(intParam(pm["backendNodeId"]))
		c.handleConn.mu.Lock()
		c.handleConn.nextObj++
		id := fmt.Sprintf("closed-backend-obj-%d", c.handleConn.nextObj)
		match := cloneMatchMap(c.closedMatches[backend])
		c.handleConn.objects[id] = &handleObject{
			alive: true, backend: backend, frameID: c.handleConn.frameID, match: match,
		}
		c.handleConn.mu.Unlock()
		return decodeInto(out, map[string]interface{}{"object": map[string]interface{}{"objectId": id}})
	case "Runtime.callFunctionOn":
		decl, _ := pm["functionDeclaration"].(string)
		if strings.Contains(decl, "closedCandidate") {
			c.record(method, params)
			objectID, _ := pm["objectId"].(string)
			c.handleConn.mu.Lock()
			obj := c.handleConn.objects[objectID]
			c.handleConn.mu.Unlock()
			var val interface{}
			if obj != nil && obj.alive {
				m := cloneMatchMap(obj.match)
				matched := m != nil
				val = map[string]interface{}{"ok": true, "matches": matched}
				if matched {
					val.(map[string]interface{})["info"] = m
				}
			} else {
				val = map[string]interface{}{"ok": false, "matches": false}
			}
			return decodeInto(out, map[string]interface{}{"result": map[string]interface{}{"value": val}})
		}
	}
	return c.handleConn.Call(ctx, method, params, out)
}

func newClosedTestPage(t *testing.T, conn *closedHandleConn) (*Page, *frameRegistry) {
	t.Helper()
	return newClosedTestPageWithEngine(t, conn, newProtoEngine(core.EngineOptions{}))
}

func newClosedTestPageWithEngine(t *testing.T, conn *closedHandleConn, eng *Engine) (*Page, *frameRegistry) {
	t.Helper()
	p := newPage(eng, Target{ID: "root", Type: "page", URL: "http://example.test/"}, conn, "", false)
	r := p.frames
	if r == nil {
		t.Fatal("closedHandleConn 应启用 frameRegistry")
	}
	r.root.ready = true
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "loader-1", URL: "http://example.test/"}}, "", r.root)
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, r
}

func closedPageMatch() map[string]interface{} {
	m := protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})
	m["tag"] = "button"
	m["id"] = "closed"
	m["text"] = "Closed"
	m["role"] = "button"
	m["a11y"] = "Closed"
	m["stable_sel"] = "#closed"
	return m
}

func closedPageTree(two bool) map[string]interface{} {
	closedChildren := []interface{}{
		map[string]interface{}{"nodeId": 21, "backendNodeId": 21, "nodeType": 1, "nodeName": "BUTTON"},
	}
	if two {
		closedChildren = append(closedChildren, map[string]interface{}{
			"nodeId": 23, "backendNodeId": 23, "nodeType": 1, "nodeName": "BUTTON",
		})
	}
	root := map[string]interface{}{
		"nodeId": 20, "backendNodeId": 20, "nodeType": 11, "nodeName": "#document-fragment",
		"shadowRootType": "closed", "children": closedChildren,
	}
	host := map[string]interface{}{
		"nodeId": 10, "backendNodeId": 10, "nodeType": 1, "nodeName": "DIV",
		"shadowRoots": []interface{}{root},
	}
	body := map[string]interface{}{
		"nodeId": 3, "backendNodeId": 3, "nodeType": 1, "nodeName": "BODY",
		"children": []interface{}{host},
	}
	return map[string]interface{}{
		"nodeId": 1, "backendNodeId": 1, "nodeType": 9, "nodeName": "#document",
		"frameId": "root", "children": []interface{}{
			map[string]interface{}{
				"nodeId": 2, "backendNodeId": 2, "nodeType": 1, "nodeName": "HTML",
				"children": []interface{}{body},
			},
		},
	}
}

func (c *closedHandleConn) enableClosed(match bool) {
	c.searchIDs = []int64{21}
	if match {
		c.closedMatches[21] = closedPageMatch()
	}
}

type scopeFailClosedConn struct{ *closedHandleConn }

func (c *scopeFailClosedConn) Call(ctx context.Context, method string, params, out interface{}) error {
	if method == "Runtime.evaluate" {
		if pm, ok := params.(map[string]interface{}); ok {
			if expr, _ := pm["expression"].(string); strings.Contains(expr, "__w7h_sel.findAll.apply") {
				return decodeInto(out, map[string]interface{}{
					"result": map[string]interface{}{"value": map[string]interface{}{
						"ok": false, "error": "frame_not_found", "matches": []interface{}{},
					}},
				})
			}
		}
	}
	return c.closedHandleConn.Call(ctx, method, params, out)
}

func TestClosedShadowPageOpenPathSkipsCDP(t *testing.T) {
	conn := newClosedHandleConn()
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	conn.enableClosed(true)
	p, _ := newClosedTestPage(t, conn)
	ctx := context.Background()
	if n, err := p.Locator("#open").Count(ctx); err != nil || n != 1 {
		t.Fatalf("open Count=%d err=%v", n, err)
	}
	if err := p.Locator("#open").Click(ctx, core.ActionOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("open Click: %v", err)
	}
	for _, method := range []string{"DOM.getDocument", "DOM.performSearch", "DOM.getSearchResults", "DOM.pushNodesByBackendIdsToFrontend", "DOM.resolveNode"} {
		if got := len(conn.callsOf(method)); got != 0 {
			t.Fatalf("open 命中不应触发 closed CDP %s：%d 次", method, got)
		}
	}
}

func TestClosedShadowPageExplicitSelectorUsesClosedPath(t *testing.T) {
	conn := newClosedHandleConn()
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	conn.enableClosed(true)
	p, _ := newClosedTestPage(t, conn)
	ctx := context.Background()

	n, err := p.Locator("closed=#closed").Count(ctx)
	if err != nil || n != 1 {
		t.Fatalf("显式 closed 选择器应命中 closed root：Count=%d err=%v", n, err)
	}
	h, err := p.Locator("closed=#closed").(*Locator).Resolve(ctx)
	if err != nil || h.Source() != HandleSourceBackendNodeID {
		t.Fatalf("显式 closed 句柄解析异常：handle=%+v err=%v", h, err)
	}
	if got := len(conn.callsOf("DOM.performSearch")); got == 0 {
		t.Fatal("显式 closed 选择器应走 closed CDP 旁路")
	}
	for _, call := range conn.callsOf("Runtime.evaluate") {
		if expr, _ := call.Params["expression"].(string); strings.Contains(expr, "__w7h_sel.findAll.apply") {
			t.Fatalf("显式 closed 选择器不应先走普通 findAll：%s", expr)
		}
	}
}

func TestClosedShadowPageUnsupportedOnNonChromium109(t *testing.T) {
	conn := newClosedHandleConn()
	conn.enableClosed(true)
	p, _ := newClosedTestPageWithEngine(t, conn, newProtoEngine(core.EngineOptions{}, 0))
	ctx := context.Background()

	// 普通匹配/open shadow 不依赖 closed 能力。
	conn.matches = []map[string]interface{}{protoMatch(map[string]float64{"x": 10, "y": 20, "w": 100, "h": 30})}
	if n, err := p.Locator("#open").Count(ctx); err != nil || n != 1 {
		t.Fatalf("普通匹配不应受 closed 能力门禁影响：Count=%d err=%v", n, err)
	}

	// 普通选择器零命中在非 Chromium109 上保持普通 no-match 语义。
	conn.matches = nil
	if n, err := p.Locator("#closed").Count(ctx); err != nil || n != 0 {
		t.Fatalf("普通零命中应返回 0，不应误报能力缺失：Count=%d err=%v", n, err)
	}

	// 显式 closed= 请求在能力缺失时必须在 closed CDP 前返回 chromium109 说明。
	_, err := p.Locator("closed=#closed").Count(ctx)
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("显式 closed 请求在未声明能力时应返回 unsupported_capability，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("错误消息应说明需要 chromium109：%v", err)
	}
	for _, method := range []string{"DOM.getDocument", "DOM.performSearch", "DOM.getSearchResults", "DOM.pushNodesByBackendIdsToFrontend", "DOM.resolveNode"} {
		if got := len(conn.callsOf(method)); got != 0 {
			t.Fatalf("能力门禁必须在 closed CDP 前生效，%s 调用 %d 次", method, got)
		}
	}
}

func TestOrdinarySelectorsOnNonChromium109KeepWaitSemantics(t *testing.T) {
	conn := newProtoConn()
	conn.mu.Lock()
	conn.emptyUntil = time.Now().Add(150 * time.Millisecond)
	conn.mu.Unlock()
	p := newPage(newProtoEngine(core.EngineOptions{}, 0),
		Target{ID: "page-1", Type: "page", URL: conn.url}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	ctx := context.Background()

	if n, err := p.Locator("#missing").Count(ctx); err != nil || n != 0 {
		t.Fatalf("非 Chromium109 普通缺失选择器 Count 应为 0：Count=%d err=%v", n, err)
	}
	if err := p.Locator("#a").Click(ctx, core.ActionOptions{Timeout: time.Second, SkipFailureArtifacts: true}); err != nil {
		t.Fatalf("延迟出现的普通元素应可等待并点击：%v", err)
	}
	conn.mu.Lock()
	conn.matches = nil
	conn.mu.Unlock()
	if err := p.Locator("#missing").Wait(ctx, core.StateDetached, core.ActionOptions{
		Timeout: 150 * time.Millisecond, SkipFailureArtifacts: true,
	}); err != nil {
		t.Fatalf("不存在元素 Wait(detached) 应成功：%v", err)
	}
}

func TestClosedShadowPageResolveClickAndActionability(t *testing.T) {
	conn := newClosedHandleConn()
	conn.enableClosed(true)
	p, _ := newClosedTestPage(t, conn)
	ctx := context.Background()

	if n, err := p.Locator("#closed").Count(ctx); err != nil || n != 1 {
		t.Fatalf("closed Count=%d err=%v", n, err)
	}
	if err := p.Locator("#closed").Wait(ctx, core.StateVisible, core.ActionOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("closed Wait visible: %v", err)
	}
	h, err := p.Locator("text=Closed").(*Locator).Resolve(ctx)
	if err != nil {
		t.Fatalf("closed Resolve: %v", err)
	}
	if h.Source() != HandleSourceBackendNodeID || h.BackendNodeID != 21 || h.ObjectID == "" || h.WorldID == 0 {
		t.Fatalf("closed 句柄字段异常：%+v source=%s", h, h.Source())
	}
	if conn.resolveCalls != 0 {
		t.Fatalf("closed 句柄不应调用页面内 resolveElement：%d", conn.resolveCalls)
	}
	if err := h.Click(ctx, core.ActionOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("closed 句柄 Click: %v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 3 {
		t.Fatalf("closed Click 鼠标事件=%d，期望 3", got)
	}
	calls := conn.callsOf("DOM.resolveNode")
	if len(calls) == 0 {
		t.Fatal("closed 查找未调用 DOM.resolveNode")
	}
	if _, ok := calls[0].Params["executionContextId"]; !ok {
		t.Fatalf("resolveNode 缺少 executionContextId：%+v", calls[0].Params)
	}
}

func TestClosedShadowPageStrictAndFailClosed(t *testing.T) {
	conn := newClosedHandleConn()
	conn.connectedRoot = closedPageTree(true)
	conn.nodeDescs[23] = map[string]interface{}{"nodeId": 0, "backendNodeId": 23, "nodeType": 1, "nodeName": "BUTTON"}
	conn.searchIDs = []int64{21, 23}
	conn.closedMatches[21] = closedPageMatch()
	m2 := closedPageMatch()
	m2["id"] = "closed-2"
	conn.closedMatches[23] = m2
	// 让两个 closed 候选都通过 fake 的精确匹配条件。
	conn.closedMatches[23] = m2
	p, _ := newClosedTestPage(t, conn)
	ctx := context.Background()
	if n, err := p.Locator("#closed").Count(ctx); err != nil || n != 2 {
		t.Fatalf("closed strict Count=%d err=%v，期望 2", n, err)
	}
	err := p.Locator("#closed").Click(ctx, core.ActionOptions{Timeout: 200 * time.Millisecond})
	if !core.IsCode(err, core.CodeStrictMode) {
		t.Fatalf("closed 多匹配应严格模式，实际 %v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 0 {
		t.Fatalf("严格模式不应点击：%d", got)
	}

	miss := newClosedHandleConn()
	miss.searchIDs = []int64{}
	mp, _ := newClosedTestPage(t, miss)
	err = mp.Locator("#missing").Click(ctx, core.ActionOptions{Timeout: 120 * time.Millisecond, SkipFailureArtifacts: true})
	if core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("普通无匹配不应报 unsupported：%v", err)
	}
	if err == nil {
		t.Fatal("普通无匹配应失败")
	}
	if got := len(miss.callsOf("Input.dispatchMouseEvent")); got != 0 {
		t.Fatalf("无匹配不应点击宿主/主文档：%d", got)
	}
}

func TestClosedShadowPageScopedUnsupportedMessageOnNonChromium109(t *testing.T) {
	base := newClosedHandleConn()
	base.enableClosed(true)
	conn := &scopeFailClosedConn{base}
	p := newPage(newProtoEngine(core.EngineOptions{}, 0),
		Target{ID: "root", URL: "http://example.test/"}, conn, "", false)
	r := p.frames
	if r == nil {
		t.Fatal("scopeFailClosedConn 应启用 frameRegistry")
	}
	r.root.ready = true
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "loader-1", URL: "http://example.test/"}}, "", r.root)
	t.Cleanup(func() { p.markClosed("测试结束") })
	loc := p.LocatorScoped("#closed", []core.ScopeStep{{Kind: "shadow", Selector: "#host"}})
	_, err := loc.Count(context.Background())
	if !core.IsCode(err, core.CodeUnsupported) || !strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("非 Chromium109 的 closed scope 应返回 chromium109 能力说明，实际 %v", err)
	}
	if got := len(conn.callsOf("DOM.getDocument")); got != 0 {
		t.Fatalf("Scope 能力门禁不应调用 closed CDP：DOM.getDocument=%d", got)
	}
}

func TestClosedShadowPageScopedScopeFailsClosed(t *testing.T) {
	conn := newClosedHandleConn()
	conn.enableClosed(true)
	p, _ := newClosedTestPage(t, conn)
	loc := p.LocatorScoped("#closed", []core.ScopeStep{{Kind: "shadow", Selector: "#host"}})
	err := loc.Click(context.Background(), core.ActionOptions{Timeout: 150 * time.Millisecond, SkipFailureArtifacts: true})
	if !core.IsCode(err, core.CodeNotVisible) && !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("closed scope 应 fail closed，实际 %v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 0 {
		t.Fatalf("不支持的 scope 不应点击：%d", got)
	}
	if got := len(conn.callsOf("DOM.getDocument")); got != 0 {
		t.Fatalf("Scope 不属于 closed 旁路，不应调用 getDocument：%d", got)
	}
}

func TestClosedShadowPageCapabilityFailureFailsClosed(t *testing.T) {
	conn := newClosedHandleConn()
	conn.enableClosed(true)
	conn.failMethod["DOM.performSearch"] = errors.New("Method not found")
	p, _ := newClosedTestPage(t, conn)
	err := p.Locator("#closed").Click(context.Background(), core.ActionOptions{Timeout: 200 * time.Millisecond, SkipFailureArtifacts: true})
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("closed CDP 能力缺失应返回 unsupported，实际 %v", err)
	}
	if got := len(conn.callsOf("Input.dispatchMouseEvent")); got != 0 {
		t.Fatalf("能力缺失不应点击宿主：%d", got)
	}
}
