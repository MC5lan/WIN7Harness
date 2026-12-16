package page

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

const worldName = "w7h"

type frameInfo struct {
	ID          string `json:"id"`
	ParentID    string `json:"parentId"`
	LoaderID    string `json:"loaderId"`
	URL         string `json:"url"`
	URLFragment string `json:"urlFragment"`
}

type frameTree struct {
	Frame    frameInfo   `json:"frame"`
	Children []frameTree `json:"childFrames"`
}

type frameState struct {
	frameInfo
	world          int
	session        *frameSession
	previousLoader string
}

type frameSession struct {
	conn   Conn
	id     string
	root   string
	parent *frameSession
	ready  bool // Protected by frameRegistry.mu.
}

type frameContextKey struct {
	session *frameSession
	id      int
}

func (s *frameSession) sessionKey() string {
	if s == nil {
		return ""
	}
	if s.id != "" {
		return s.id
	}
	return s.root
}

type frameRegistry struct {
	mu       sync.Mutex
	root     *frameSession
	frames   map[string]*frameState
	sessions map[string]*frameSession // keyed by iframe target/frame ID
	contexts map[frameContextKey]string
	pending  []frameEvent
	dropped  uint64
}

func newFrameRegistry(id string, conn Conn) *frameRegistry {
	sessionID := id
	if provider, ok := conn.(interface{ ID() string }); ok {
		if got := provider.ID(); got != "" {
			sessionID = got
		}
	}
	return &frameRegistry{
		root:     &frameSession{conn: conn, id: sessionID, root: id},
		frames:   make(map[string]*frameState),
		sessions: make(map[string]*frameSession),
		contexts: make(map[frameContextKey]string),
	}
}

func initFrameSession(ctx context.Context, s *frameSession) (frameTree, error) {
	var res struct {
		Tree frameTree `json:"frameTree"`
	}
	if err := s.conn.Call(ctx, "Page.enable", nil, nil); err != nil {
		return res.Tree, err
	}
	// Runtime.enable 是 SPEC-037 句柄失效事件的前置；子 OOPIF session
	// 也必须启用，否则 executionContextDestroyed/Cleared 不会到达 Page。
	if err := s.conn.Call(ctx, "Runtime.enable", nil, nil); err != nil {
		return res.Tree, err
	}
	if err := s.conn.Call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]string{
		"worldName": worldName, "source": locator.Source(),
	}, nil); err != nil {
		return res.Tree, err
	}
	if err := s.conn.Call(ctx, "Page.getFrameTree", nil, &res); err != nil {
		return res.Tree, err
	}
	return res.Tree, nil
}

func enableChildAutoAttach(ctx context.Context, s *frameSession) error {
	return s.conn.Call(ctx, "Target.setAutoAttach", map[string]bool{
		"autoAttach": true, "flatten": true, "waitForDebuggerOnStart": false,
	}, nil)
}

// frameForContext 把 Runtime.executionContextId 映射到所属 frame。
// 尚未收到 executionContextCreated（或旧直连无 frameRegistry）时退回发起 session 的 root。
func (r *frameRegistry) frameForContext(s *frameSession, contextID int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if contextID != 0 {
		if frameID := r.contexts[frameContextKey{session: s, id: contextID}]; frameID != "" {
			return frameID
		}
	}
	if s != nil {
		return s.root
	}
	return ""
}

func (r *frameRegistry) forgetSessionContextsLocked(s *frameSession) {
	for key := range r.contexts {
		if key.session == s {
			delete(r.contexts, key)
		}
	}
}

func (r *frameRegistry) sessionLocked(frameID string) *frameSession {
	for id := frameID; id != ""; {
		if s := r.sessions[id]; s != nil {
			return s
		}
		f := r.frames[id]
		if f == nil {
			break
		}
		id = f.ParentID
	}
	return r.root
}

// frameWorld pins evaluation to a frame's current isolated context.
// CDP rejects the context ID when the renderer discards it during navigation.
type frameWorld struct {
	session   *frameSession
	contextID int

	// SPEC-037 归属快照。创建句柄与每次重解析都固定携带这些字段，
	// 防止旧 session/frame/loader/world 被跨上下文复用。
	frameID   string
	loaderID  string
	sessionID string
	state     *frameState
	registry  *frameRegistry
}

type runtimeResult struct {
	Result struct {
		Value    json.RawMessage `json:"value"`
		ObjectID string          `json:"objectId"`
	} `json:"result"`
	Exception *struct {
		Text      string
		Exception struct{ Description string }
	} `json:"exceptionDetails"`
}

func (w frameWorld) evaluate(ctx context.Context, expr string, byValue bool) (runtimeResult, error) {
	var res runtimeResult
	params := map[string]interface{}{
		"expression": expr, "returnByValue": byValue, "awaitPromise": true,
	}
	if w.contextID != 0 {
		params["contextId"] = w.contextID
	}
	err := w.session.conn.Call(ctx, "Runtime.evaluate", params, &res)
	if err == nil && res.Exception != nil {
		err = fmt.Errorf("页面脚本执行异常: %s %s", res.Exception.Text, res.Exception.Exception.Description)
	}
	return res, err
}

// EvaluateObject 实现 locator.ObjectEvaluator。
func (w frameWorld) EvaluateObject(ctx context.Context, expr string, byValue bool) (locator.RemoteObject, error) {
	res, err := w.evaluate(ctx, expr, byValue)
	return locator.RemoteObject{ObjectID: res.Result.ObjectID, Value: res.Result.Value}, err
}

// CallFunctionOn 实现 locator.ObjectEvaluator；objectId 已绑定所属
// session 与 execution context，此处不再传 contextId。
func (w frameWorld) CallFunctionOn(ctx context.Context, objectID, declaration string, args []interface{}, byValue bool) (locator.RemoteObject, error) {
	var res runtimeResult
	params := map[string]interface{}{
		"objectId": objectID, "functionDeclaration": declaration,
		"returnByValue": byValue, "awaitPromise": true,
	}
	if len(args) > 0 {
		remoteArgs := make([]map[string]interface{}, 0, len(args))
		for _, arg := range args {
			remoteArgs = append(remoteArgs, map[string]interface{}{"value": arg})
		}
		params["arguments"] = remoteArgs
	}
	err := w.session.conn.Call(ctx, "Runtime.callFunctionOn", params, &res)
	if err == nil && res.Exception != nil {
		err = fmt.Errorf("页面脚本执行异常: %s %s", res.Exception.Text, res.Exception.Exception.Description)
	}
	return locator.RemoteObject{ObjectID: res.Result.ObjectID, Value: res.Result.Value}, err
}

func (w frameWorld) Eval(ctx context.Context, expr string, out interface{}) error {
	res, err := w.evaluate(ctx, expr, true)
	if err == nil && out != nil && len(res.Result.Value) != 0 {
		err = json.Unmarshal(res.Result.Value, out)
	}
	return err
}

func (r *frameRegistry) world(ctx context.Context, id string) (frameWorld, error) {
	r.mu.Lock()
	f := r.frames[id]
	s := r.sessionLocked(id)
	if f == nil || f.session != s || f.LoaderID == "" || !s.ready || !s.conn.Alive() {
		r.mu.Unlock()
		return frameWorld{}, core.NewUnsupported("locator", "frame isolated world 或 OOPIF session 不可用")
	}
	w := frameWorld{
		session: s, contextID: f.world, frameID: id, loaderID: f.LoaderID,
		sessionID: s.sessionKey(), state: f, registry: r,
	}
	r.mu.Unlock()
	if w.contextID != 0 {
		return w, nil
	}

	var res struct {
		ContextID int `json:"executionContextId"`
	}
	if err := s.conn.Call(ctx, "Page.createIsolatedWorld", map[string]string{"frameId": id, "worldName": worldName}, &res); err != nil {
		return frameWorld{}, err
	}
	if res.ContextID == 0 {
		return frameWorld{}, core.NewUnsupported("locator", "frame isolated world 不可用")
	}
	w.contextID = res.ContextID
	if _, err := locator.Ensure(ctx, w); err != nil {
		return frameWorld{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frames[id] != f || r.sessionLocked(id) != s {
		return frameWorld{}, core.NewDetached("locator", "", "frame 已导航或脱离")
	}
	f.world = w.contextID
	return w, nil
}

// worldValid 只认创建句柄时捕获的同一 frameState、session 与 world。
// frameState 在导航/context 销毁时会被替换，因此即使 CDP 复用数字 ID，
// 旧句柄也不会重新变为有效。
func (r *frameRegistry) worldValid(w frameWorld) bool {
	if r == nil || w.session == nil || w.state == nil || w.contextID == 0 || w.frameID == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.frames[w.frameID]
	s := r.sessionLocked(w.frameID)
	return f == w.state && f != nil && f.session == w.session && f.world == w.contextID &&
		f.LoaderID == w.loaderID && s == w.session && s.ready && s.conn.Alive()
}

type frameOwner struct {
	world    frameWorld
	selector string
}

type locatorRoute struct {
	evaluator locator.Evaluator
	world     frameWorld
	page      *Page
	targetID  string
	frameID   string
	owners    []frameOwner
	handle    *ElementHandle
}

// point converts the final frame's viewport coordinates to the top-level input
// viewport. Resolving each owner at dispatch time accounts for ancestor scroll.
func (r locatorRoute) point(ctx context.Context, x, y float64) (float64, float64, error) {
	for i := len(r.owners) - 1; i >= 0; i-- {
		owner := r.owners[i]
		m, err := locator.FrameOffset(ctx, owner.world, owner.selector)
		if err != nil {
			return 0, 0, err
		}
		x = m.X + x*m.ScaleX
		y = m.Y + y*m.ScaleY
	}
	return x, y, nil
}

func (r locatorRoute) scrollOwners(ctx context.Context) error {
	for _, owner := range r.owners {
		if err := locator.ScrollFrameOwner(ctx, owner.world, owner.selector); err != nil {
			return err
		}
	}
	return nil
}

func (l *Locator) route(ctx context.Context, spec *locator.Spec) (locatorRoute, error) {
	p := l.page
	route := locatorRoute{evaluator: p.conn, page: p, targetID: p.ID(), frameID: p.ID()}
	r := p.frames
	if r == nil {
		route.world = p.defaultOwnerWorld()
		if len(spec.Frames) != 0 {
			return route, core.NewUnsupported("locator", "跨 frame session")
		}
		_, err := locator.Ensure(ctx, p.conn)
		return route, err
	}
	id := r.root.root
	world, err := r.world(ctx, id)
	if err != nil {
		return route, err
	}
	route.frameID = id
	route.world = world
	route.evaluator = world
	for _, selector := range spec.Frames {
		// The same-origin probe uses contentDocument directly. The owner node
		// gives an exact frame ID without guessing from its URL or name.
		same, err := locator.FrameLocal(ctx, world, selector)
		if err != nil {
			return route, err
		}
		quoted, _ := json.Marshal(selector)
		node, err := world.evaluate(ctx, "__w7h_sel.frameOwner("+string(quoted)+")", false)
		if err != nil {
			return route, err
		}
		if node.Result.ObjectID == "" {
			return route, core.NewNotVisible("locator", selector, "找不到目标 iframe")
		}
		if !same {
			// 只有 owner 存在且确实不可通过 contentDocument 访问时才按跨域 OOPIF
			// 做能力门禁；缺失/未加载的 iframe 继续走 not_visible 轮询。
			if err := p.requireCapability("locator", "跨域 OOPIF", core.CapabilityOOPIF); err != nil {
				return route, err
			}
		}
		var described struct {
			Node struct {
				FrameID string `json:"frameId"`
			} `json:"node"`
		}
		err = world.session.conn.Call(ctx, "DOM.describeNode", map[string]string{"objectId": node.Result.ObjectID}, &described)
		_ = world.session.conn.Call(ctx, "Runtime.releaseObject", map[string]string{"objectId": node.Result.ObjectID}, nil)
		if err != nil {
			return route, err
		}
		child := described.Node.FrameID
		route.frameID = child
		r.mu.Lock()
		childSession := r.sessionLocked(child)
		state := r.frames[child]
		available := state != nil && state.session == childSession && state.LoaderID != "" && childSession.ready && childSession.conn.Alive()
		r.mu.Unlock()
		if !same && (!available || childSession == world.session) {
			return route, core.NewUnsupported("locator", "跨域 iframe 缺少可用的 OOPIF session")
		}
		if !available {
			return route, core.NewNotVisible("locator", selector, "iframe 文档尚未就绪")
		}
		route.owners = append(route.owners, frameOwner{world, selector})
		world, err = r.world(ctx, child)
		if err != nil {
			return route, err
		}
		route.evaluator = world
		route.world = world
		route.frameID = child
		route.targetID = world.session.root
	}
	spec.Frames = nil
	return route, nil
}

func (l *Locator) resolveRoute(ctx context.Context, spec *locator.Spec, budget time.Duration) (locatorRoute, error) {
	// Only retry a temporarily missing frame element. Cross-origin routing
	// failures are terminal and never invoke the selector engine in the parent.
	original := *spec
	start := time.Now()
	for {
		*spec = original
		route, err := l.route(ctx, spec)
		if !core.IsCode(err, core.CodeNotVisible) || time.Since(start) >= budget {
			return route, err
		}
		if err := sleepCtx(ctx, clampSleep(locator.PollInterval(0), budget-time.Since(start))); err != nil {
			return route, err
		}
	}
}
