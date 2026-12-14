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

type frameRegistry struct {
	mu       sync.Mutex
	root     *frameSession
	frames   map[string]*frameState
	sessions map[string]*frameSession // keyed by iframe target/frame ID
	pending  []frameEvent
	dropped  uint64
}

func newFrameRegistry(id string, conn Conn) *frameRegistry {
	return &frameRegistry{
		root:     &frameSession{conn: conn, root: id},
		frames:   make(map[string]*frameState),
		sessions: make(map[string]*frameSession),
	}
}

func initFrameSession(ctx context.Context, s *frameSession) (frameTree, error) {
	var res struct {
		Tree frameTree `json:"frameTree"`
	}
	if err := s.conn.Call(ctx, "Page.enable", nil, nil); err != nil {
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
	err := w.session.conn.Call(ctx, "Runtime.evaluate", map[string]interface{}{
		"expression": expr, "contextId": w.contextID, "returnByValue": byValue, "awaitPromise": true,
	}, &res)
	if err == nil && res.Exception != nil {
		err = fmt.Errorf("页面脚本执行异常: %s %s", res.Exception.Text, res.Exception.Exception.Description)
	}
	return res, err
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
	w := frameWorld{session: s, contextID: f.world}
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

type frameOwner struct {
	world    frameWorld
	selector string
}

type locatorRoute struct {
	evaluator locator.Evaluator
	targetID  string
	frameID   string
	owners    []frameOwner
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
	route := locatorRoute{evaluator: p.conn, targetID: p.ID()}
	r := p.frames
	if r == nil {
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
