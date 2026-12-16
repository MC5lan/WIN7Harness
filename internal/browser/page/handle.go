package page

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

// maxHandleRetries 是首次解析失败或句柄失效后最多执行的重解析次数。
// 一次动作的总解析次数最多为 1（首次）+ maxHandleRetries（重试）。
const maxHandleRetries = 3

// handleReleaseTimeout 是内部句柄清理等待 Runtime.releaseObject 的上限；
// 调用仍受动作剩余总预算约束，避免清理绕过 action timeout。
const handleReleaseTimeout = 100 * time.Millisecond

// HandleSource 标识句柄的初始来源，供结构化日志区分 selector 与
// backendNodeId 两种生命周期路径。
type HandleSource string

const (
	HandleSourceSelector      HandleSource = "selector"
	HandleSourceBackendNodeID HandleSource = "backendNodeId"
)

// ElementHandle 是绑定到固定 page/session/frame/loader/world 的元素引用。
//
// backendNodeId/objectId 只在创建它的 CDP session 与 execution context 内
// 有效。句柄在导航、context 销毁或 frame detach 时被置失效；失效后不得
// 直接拿到别的 world 复用。
type ElementHandle struct {
	SessionID     string `json:"sessionId"`
	FrameID       string `json:"frameId"`
	LoaderID      string `json:"loaderId"`
	WorldID       int    `json:"worldId"`
	BackendNodeID int64  `json:"backendNodeId"`
	ObjectID      string `json:"objectId"`

	page        *Page
	source      HandleSource
	raw         string
	spec        locator.Spec
	specOK      bool
	index       int
	identity    handleIdentity
	world       frameWorld
	owners      []frameWorld
	routeOwners []frameOwner
	narrowed    bool
	narrowIndex int
	coordOK     bool

	mu            sync.RWMutex
	invalid       bool
	invalidReason string
}

type handleIdentity struct {
	Tag         string
	ID          string
	TestID      string
	Name        string
	Type        string
	Placeholder string
	Role        string
	A11y        string
	Text        string
	StableSel   string
}

func identityOfMatch(m locator.Match) handleIdentity {
	return handleIdentity{
		Tag: m.Tag, ID: m.ID, TestID: m.TestID, Name: m.Name, Type: m.Type, Placeholder: m.Placeholder,
		Role: m.Role, A11y: m.A11y, Text: m.Text, StableSel: m.StableSel,
	}
}

// sameTarget 用于判断跨 DOM 对象重解析的结果是否仍是同一语义目标。
//
// 所有非易变区分字段始终必须一致，候选数量变化不能放宽身份校验；只有
// 已具备 testid/id/name 强锚点时，才允许跨 DOM 对象容忍文案/可访问名变化。
// 无强锚点时，结构路径、文本与可访问名必须同时一致，避免误认同位置新元素。
func (a handleIdentity) sameTarget(b handleIdentity, multipleCandidates bool) bool {
	if a.Tag != b.Tag || a.Type != b.Type || a.Placeholder != b.Placeholder || a.Role != b.Role {
		return false
	}
	if a.TestID != b.TestID || a.ID != b.ID || a.Name != b.Name {
		return false
	}
	strongAnchor := a.TestID != "" || a.ID != "" || a.Name != ""
	if !strongAnchor &&
		(a.StableSel == "" || a.StableSel != b.StableSel || a.A11y != b.A11y || a.Text != b.Text) {
		return false
	}
	if multipleCandidates &&
		(a.StableSel != b.StableSel || a.A11y != b.A11y || a.Text != b.Text) {
		return false
	}
	return true
}

// Source 返回句柄来源（selector 或 backendNodeId）。
func (h *ElementHandle) Source() HandleSource {
	if h == nil {
		return ""
	}
	return h.source
}

// InvalidReason 返回最近一次失效原因；有效句柄返回空串。
func (h *ElementHandle) InvalidReason() string {
	if h == nil {
		return "nil"
	}
	h.mu.RLock()
	invalid, reason := h.invalid, h.invalidReason
	h.mu.RUnlock()
	if !invalid && !h.fieldsConsistent() {
		return "owner_mismatch"
	}
	if !invalid && h.page != nil && !h.page.handleOwnershipValid(h) {
		return "owner_changed"
	}
	return reason
}

func (h *ElementHandle) fieldsConsistent() bool {
	if h == nil || h.world.session == nil || h.ObjectID == "" || h.BackendNodeID <= 0 {
		return false
	}
	return h.SessionID == h.world.sessionID && h.FrameID == h.world.frameID &&
		h.LoaderID == h.world.loaderID && h.WorldID == h.world.contextID
}

func (h *ElementHandle) touchesState(state *frameState) bool {
	if h == nil || state == nil {
		return false
	}
	if h.world.state == state {
		return true
	}
	for _, owner := range h.owners {
		if owner.state == state {
			return true
		}
	}
	return false
}

func (h *ElementHandle) touchesAnyState(states []*frameState) bool {
	for _, state := range states {
		if h.touchesState(state) {
			return true
		}
	}
	return false
}

func (h *ElementHandle) touchesSessionInstance(session *frameSession) bool {
	if h == nil || session == nil {
		return false
	}
	if h.world.session == session {
		return true
	}
	for _, owner := range h.owners {
		if owner.session == session {
			return true
		}
	}
	return false
}

// Invalidate 显式置失效；首次原因被保留，后续事件不覆盖它。
func (h *ElementHandle) Invalidate(reason string) {
	if h == nil {
		return
	}
	if reason == "" {
		reason = "invalidated"
	}
	h.mu.Lock()
	if !h.invalid {
		h.invalid = true
		h.invalidReason = reason
	}
	h.mu.Unlock()
}

// Valid 同时检查显式失效标记与 page/frame/session/world/loader 归属。
func (h *ElementHandle) Valid() bool {
	if h == nil || h.page == nil {
		return false
	}
	h.mu.RLock()
	invalid := h.invalid
	h.mu.RUnlock()
	return !invalid && h.fieldsConsistent() && h.page.handleOwnershipValid(h)
}

func (p *Page) handleOwnershipValid(h *ElementHandle) bool {
	if p == nil || h == nil || h.page != p || !p.ownerValid(h.world) {
		return false
	}
	for _, owner := range h.owners {
		if !p.ownerValid(owner) {
			return false
		}
	}
	return true
}

func (p *Page) ownerValid(w frameWorld) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	closed := p.closed
	loader := p.loaderID
	conn := p.conn
	p.mu.Unlock()
	if closed {
		return false
	}
	if w.registry != nil {
		return w.registry.worldValid(w)
	}
	if w.session == nil || w.session.conn == nil || w.session.conn != conn || !w.session.conn.Alive() {
		return false
	}
	if loader != "" && w.loaderID != loader {
		return false
	}
	return true
}

func (p *Page) defaultOwnerWorld() frameWorld {
	p.mu.Lock()
	loader := p.loaderID
	p.mu.Unlock()
	sessionID := p.ID()
	if provider, ok := p.conn.(interface{ ID() string }); ok {
		if got := provider.ID(); got != "" {
			sessionID = got
		}
	}
	return frameWorld{
		session: &frameSession{conn: p.conn, id: sessionID, root: p.ID()},
		frameID: p.ID(), loaderID: loader, sessionID: sessionID,
	}
}

func (p *Page) registerHandle(h *ElementHandle) {
	if p == nil || h == nil {
		return
	}
	p.handleMu.Lock()
	if p.handles == nil {
		p.handles = map[*ElementHandle]struct{}{}
	}
	p.handles[h] = struct{}{}
	p.handleMu.Unlock()
}

func (p *Page) unregisterHandle(h *ElementHandle) {
	if p == nil || h == nil {
		return
	}
	p.handleMu.Lock()
	delete(p.handles, h)
	p.handleMu.Unlock()
}

func (p *Page) invalidateHandles(reason string, match func(*ElementHandle) bool) {
	if p == nil {
		return
	}
	p.handleMu.Lock()
	list := make([]*ElementHandle, 0, len(p.handles))
	for h := range p.handles {
		if match == nil || match(h) {
			list = append(list, h)
			delete(p.handles, h)
		}
	}
	p.handleMu.Unlock()
	for _, h := range list {
		h.Invalidate(reason)
	}
}

func releaseObject(ctx context.Context, world frameWorld, objectID string) {
	if objectID == "" || world.session == nil || world.session.conn == nil || !world.session.conn.Alive() {
		return
	}
	_ = world.session.conn.Call(ctx, "Runtime.releaseObject", map[string]interface{}{"objectId": objectID}, nil)
}

func (p *Page) disposeHandle(ctx context.Context, h *ElementHandle) {
	if p == nil || h == nil {
		return
	}
	p.unregisterHandle(h)
	if ctx != nil && ctx.Err() == nil && p.ownerValid(h.world) {
		cleanupCtx, cancel := context.WithTimeout(ctx, handleReleaseTimeout)
		releaseObject(cleanupCtx, h.world, h.ObjectID)
		cancel()
	}
	h.Invalidate("disposed")
}

// Release 主动注销句柄并释放 CDP 远端对象引用。
func (h *ElementHandle) Release(ctx context.Context) {
	if h == nil || h.page == nil {
		return
	}
	h.page.unregisterHandle(h)
	releaseObject(ctx, h.world, h.ObjectID)
	h.Invalidate("released")
}

func cloneSpec(spec locator.Spec) locator.Spec {
	out := spec
	out.Frames = append([]string(nil), spec.Frames...)
	out.Scope = append([]core.ScopeStep(nil), spec.Scope...)
	return out
}

func normalizeHandleError(op, selector string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := core.AsPwError(err); ok {
		return err
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "-32601"), strings.Contains(msg, "method not found"),
		strings.Contains(msg, "not supported"), strings.Contains(msg, "unsupported"):
		pe := core.NewUnsupported(op, "元素句柄操作")
		pe.Selector = selector
		pe.Cause = err
		return pe
	case strings.Contains(msg, "could not find object"), strings.Contains(msg, "cannot find object"),
		strings.Contains(msg, "cannot find context"), strings.Contains(msg, "execution context"),
		strings.Contains(msg, "inspected target navigated"), strings.Contains(msg, "session closed"),
		strings.Contains(msg, "connection closed"), strings.Contains(msg, "连接已关闭"),
		strings.Contains(msg, "target closed"), strings.Contains(msg, "detached"):
		pe := core.NewDetached(op, selector, err.Error())
		return pe
	}
	return err
}

// describedNodeInRoute 校验 DOM.describeNode 返回的 frame 归属。
// CDP 对 frame owner 元素返回其子 frame 的 ID，因此 iframe/frame 节点允许
// 携带子 frame ID；普通元素仍只能为空或位于当前路由 frame。
func describedNodeInRoute(route locatorRoute, nodeFrameID, tag string) bool {
	if nodeFrameID == "" || route.world.frameID == "" || nodeFrameID == route.world.frameID {
		return true
	}
	tag = strings.ToLower(tag)
	if tag != "iframe" && tag != "frame" {
		return false
	}
	if r := route.world.registry; r != nil {
		r.mu.Lock()
		child := r.frames[nodeFrameID]
		parentMatches := child == nil || child.ParentID == route.world.frameID
		r.mu.Unlock()
		return parentMatches
	}
	return true
}

func (h *ElementHandle) ensureLive(op string) error {
	if h == nil {
		return core.NewDetached(op, "", "元素句柄为空")
	}
	if h.Valid() {
		return nil
	}
	reason := h.InvalidReason()
	if reason == "" {
		reason = "归属已变化"
	}
	return core.NewDetached(op, h.raw, "元素句柄已失效（"+reason+"）")
}

func (h *ElementHandle) inspect(ctx context.Context, op string) (locator.Match, error) {
	if err := h.ensureLive(op); err != nil {
		return locator.Match{}, err
	}
	m, err := locator.ObjectInfo(ctx, h.world, h.ObjectID)
	if err != nil {
		return locator.Match{}, normalizeHandleError(op, h.raw, err)
	}
	if m.Tag != h.identity.Tag {
		return locator.Match{}, core.NewDetached(op, h.raw, "元素节点类型与句柄捕获时不一致")
	}
	m.Index = h.index
	return m, nil
}

func (h *ElementHandle) callObject(ctx context.Context, op, fn string, args []interface{}, out interface{}) error {
	if err := h.ensureLive(op); err != nil {
		return err
	}
	decl := "function(){return window.__w7h_sel && window.__w7h_sel." + fn +
		" ? window.__w7h_sel." + fn +
		".apply(window.__w7h_sel,[this].concat(Array.prototype.slice.call(arguments))) : null;}"
	res, err := h.world.CallFunctionOn(ctx, h.ObjectID, decl, args, true)
	if err != nil {
		return normalizeHandleError(op, h.raw, err)
	}
	if len(res.Value) == 0 || string(res.Value) == "null" {
		return core.NewDetached(op, h.raw, "元素句柄已失效或不在当前文档")
	}
	if out != nil {
		if err := json.Unmarshal(res.Value, out); err != nil {
			return core.NewDetached(op, h.raw, "元素句柄返回数据无法解析")
		}
	}
	return nil
}

type handleOKResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func handleResultError(op, selector string, res handleOKResult) error {
	if res.OK {
		return nil
	}
	if res.Error != "" {
		return core.NewDetached(op, selector, "元素句柄已失效（"+res.Error+"）")
	}
	return core.NewDetached(op, selector, "元素句柄已失效或不在当前文档")
}

func (h *ElementHandle) scrollIntoView(ctx context.Context, op string) (locator.Rect, error) {
	var res struct {
		handleOKResult
		Rect locator.Rect `json:"rect"`
	}
	if err := h.callObject(ctx, op, "scrollElementIntoView", nil, &res); err != nil {
		return locator.Rect{}, err
	}
	return res.Rect, handleResultError(op, h.raw, res.handleOKResult)
}

func (h *ElementHandle) center(ctx context.Context, op string, offset *core.Position) (float64, float64, locator.Rect, error) {
	if !h.coordOK {
		return 0, 0, locator.Rect{}, core.NewUnsupported(op, "OOPIF backendNodeId 句柄缺少父 frame 坐标路由")
	}
	var args []interface{}
	if offset != nil {
		args = []interface{}{offset.X, offset.Y}
	}
	var res struct {
		handleOKResult
		X    float64      `json:"x"`
		Y    float64      `json:"y"`
		Rect locator.Rect `json:"rect"`
	}
	if err := h.callObject(ctx, op, "centerElement", args, &res); err != nil {
		return 0, 0, locator.Rect{}, err
	}
	if err := handleResultError(op, h.raw, res.handleOKResult); err != nil {
		return 0, 0, locator.Rect{}, err
	}
	return res.X, res.Y, res.Rect, nil
}

func (h *ElementHandle) prepareFill(ctx context.Context, op string) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "prepareFillElement", nil, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) setEmpty(ctx context.Context, op string) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "setEmptyElement", nil, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) fire(ctx context.Context, op, kind string) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "fireElement", []interface{}{kind}, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) keyTarget(ctx context.Context, op string) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "keyTargetElement", nil, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) checkedState(ctx context.Context, op string) (bool, error) {
	var res struct {
		handleOKResult
		Checked bool `json:"checked"`
	}
	if err := h.callObject(ctx, op, "checkedStateElement", nil, &res); err != nil {
		return false, err
	}
	if err := handleResultError(op, h.raw, res.handleOKResult); err != nil {
		return false, err
	}
	return res.Checked, nil
}

func (h *ElementHandle) selectBy(ctx context.Context, op, by, want string) (string, string, error) {
	var res struct {
		handleOKResult
		Value string `json:"value"`
		Label string `json:"label"`
	}
	if err := h.callObject(ctx, op, "selectOptionElement", []interface{}{by, want}, &res); err != nil {
		return "", "", err
	}
	if !res.OK {
		if res.Error == "detached" || res.Error == "" {
			return "", "", core.NewDetached(op, h.raw, "元素已不在页面中")
		}
		if res.Error == "option_not_found" {
			return "", "", core.NewInvalidSelector(op, h.raw, "未找到匹配的 option")
		}
		return "", "", core.NewInvalidSelector(op, h.raw, "目标不是 select 元素")
	}
	return res.Value, res.Label, nil
}

func (h *ElementHandle) focus(ctx context.Context, op string) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "focusElement", nil, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) scrollContainer(ctx context.Context, op, dir string, amount int) error {
	var res handleOKResult
	if err := h.callObject(ctx, op, "scrollContainerElement", []interface{}{dir, amount}, &res); err != nil {
		return err
	}
	return handleResultError(op, h.raw, res)
}

func (h *ElementHandle) textOf(ctx context.Context, op string) (string, error) {
	var res struct {
		handleOKResult
		Text string `json:"text"`
	}
	if err := h.callObject(ctx, op, "textElement", nil, &res); err != nil {
		return "", err
	}
	if err := handleResultError(op, h.raw, res.handleOKResult); err != nil {
		return "", err
	}
	return res.Text, nil
}

func (h *ElementHandle) attributeOf(ctx context.Context, op, name string) (string, bool, error) {
	var res struct {
		handleOKResult
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := h.callObject(ctx, op, "attributeElement", []interface{}{name}, &res); err != nil {
		return "", false, err
	}
	if err := handleResultError(op, h.raw, res.handleOKResult); err != nil {
		return "", false, err
	}
	return res.Value, res.Found, nil
}

func (r locatorRoute) scrollTarget(ctx context.Context, op string, spec locator.Spec, idx int) (locator.Rect, error) {
	if r.handle != nil {
		return r.handle.scrollIntoView(ctx, op)
	}
	return locator.ScrollIntoView(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) centerTarget(ctx context.Context, op string, spec locator.Spec, idx int, offset *core.Position) (float64, float64, locator.Rect, error) {
	if r.handle != nil {
		return r.handle.center(ctx, op, offset)
	}
	return locator.Center(ctx, r.evaluator, spec, idx, offset)
}

func (r locatorRoute) prepareFillTarget(ctx context.Context, op string, spec locator.Spec, idx int) error {
	if r.handle != nil {
		return r.handle.prepareFill(ctx, op)
	}
	return locator.PrepareFill(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) setEmptyTarget(ctx context.Context, op string, spec locator.Spec, idx int) error {
	if r.handle != nil {
		return r.handle.setEmpty(ctx, op)
	}
	return locator.SetEmpty(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) fireTarget(ctx context.Context, op string, spec locator.Spec, idx int, kind string) error {
	if r.handle != nil {
		return r.handle.fire(ctx, op, kind)
	}
	return locator.Fire(ctx, r.evaluator, spec, idx, kind)
}

func (r locatorRoute) keyTarget(ctx context.Context, op string, spec locator.Spec, idx int) error {
	if r.handle != nil {
		return r.handle.keyTarget(ctx, op)
	}
	return locator.KeyTarget(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) selectTarget(ctx context.Context, op string, spec locator.Spec, idx int, by, want string) (string, string, error) {
	if r.handle != nil {
		return r.handle.selectBy(ctx, op, by, want)
	}
	return locator.SelectBy(ctx, r.evaluator, spec, idx, by, want)
}

func (r locatorRoute) checkedTarget(ctx context.Context, op string, spec locator.Spec, idx int) (bool, error) {
	if r.handle != nil {
		return r.handle.checkedState(ctx, op)
	}
	return locator.CheckedState(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) focusTarget(ctx context.Context, op string, spec locator.Spec, idx int) error {
	if r.handle != nil {
		return r.handle.focus(ctx, op)
	}
	return locator.Focus(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) scrollContainerTarget(ctx context.Context, op string, spec locator.Spec, idx int, dir string, amount int) error {
	if r.handle != nil {
		return r.handle.scrollContainer(ctx, op, dir, amount)
	}
	return locator.ScrollElement(ctx, r.evaluator, spec, idx, dir, amount)
}

func (r locatorRoute) textTarget(ctx context.Context, op string, spec locator.Spec, idx int) (string, error) {
	if r.handle != nil {
		return r.handle.textOf(ctx, op)
	}
	return locator.TextOf(ctx, r.evaluator, spec, idx)
}

func (r locatorRoute) attributeTarget(ctx context.Context, op, name string, spec locator.Spec, idx int) (string, bool, error) {
	if r.handle != nil {
		return r.handle.attributeOf(ctx, op, name)
	}
	return locator.AttributeOf(ctx, r.evaluator, spec, idx, name)
}

func (p *Page) routeForFrame(ctx context.Context, frameID string) (locatorRoute, error) {
	if p.frames == nil {
		route := locatorRoute{evaluator: p.conn, world: p.defaultOwnerWorld(), page: p, targetID: p.ID(), frameID: p.ID()}
		if frameID != "" && frameID != p.ID() {
			return route, core.NewUnsupported("handle", "frame session")
		}
		return route, nil
	}
	if frameID == "" {
		frameID = p.frames.root.root
	}
	if frameID != p.frames.root.root {
		p.frames.mu.Lock()
		session := p.frames.sessionLocked(frameID)
		p.frames.mu.Unlock()
		if session != nil && session != p.frames.root {
			if err := p.requireCapability("handle", "跨域 OOPIF", core.CapabilityOOPIF); err != nil {
				return locatorRoute{page: p, targetID: p.ID(), frameID: frameID}, err
			}
		}
	}
	w, err := p.frames.world(ctx, frameID)
	if err != nil {
		return locatorRoute{page: p, targetID: p.ID(), frameID: frameID}, err
	}
	return locatorRoute{evaluator: w, world: w, page: p, targetID: p.ID(), frameID: frameID}, nil
}

func captureSelectorHandle(ctx context.Context, p *Page, route locatorRoute, original, final locator.Spec, raw string, m locator.Match, narrowed bool, narrowIndex int) (*ElementHandle, error) {
	if !p.ownerValid(route.world) {
		return nil, core.NewDetached("locator", raw, "解析期间 page/frame/world 已失效")
	}
	objectID, err := locator.ResolveObject(ctx, route.world, final, m.Index)
	if err != nil {
		return nil, normalizeHandleError("locator", raw, err)
	}
	var described struct {
		Node struct {
			BackendNodeID int64  `json:"backendNodeId"`
			FrameID       string `json:"frameId"`
		} `json:"node"`
	}
	if err := route.world.session.conn.Call(ctx, "DOM.describeNode", map[string]interface{}{
		"objectId": objectID,
	}, &described); err != nil {
		releaseObject(ctx, route.world, objectID)
		return nil, normalizeHandleError("locator", raw, err)
	}
	if described.Node.BackendNodeID == 0 {
		releaseObject(ctx, route.world, objectID)
		return nil, core.NewDetached("locator", raw, "DOM.describeNode 未返回 backendNodeId")
	}
	info, err := locator.ObjectInfo(ctx, route.world, objectID)
	if err != nil {
		releaseObject(ctx, route.world, objectID)
		return nil, normalizeHandleError("locator", raw, err)
	}
	if !describedNodeInRoute(route, described.Node.FrameID, info.Tag) {
		releaseObject(ctx, route.world, objectID)
		return nil, core.NewDetached("locator", raw, "元素所属 frame 与句柄路由不一致")
	}
	if !identityOfMatch(m).sameTarget(identityOfMatch(info), false) {
		releaseObject(ctx, route.world, objectID)
		return nil, core.NewDetached("locator", raw, "捕获的对象与匹配结果不是同一语义目标")
	}
	if !p.ownerValid(route.world) {
		releaseObject(ctx, route.world, objectID)
		return nil, core.NewDetached("locator", raw, "捕获句柄期间 page/frame/world 已失效")
	}
	owners := make([]frameWorld, 0, len(route.owners)+1)
	for _, owner := range route.owners {
		owners = append(owners, owner.world)
	}
	owners = append(owners, route.world)
	h := &ElementHandle{
		SessionID: route.world.sessionID, FrameID: route.world.frameID,
		LoaderID: route.world.loaderID, WorldID: route.world.contextID,
		BackendNodeID: described.Node.BackendNodeID, ObjectID: objectID,
		page: p, source: HandleSourceSelector, raw: raw,
		spec: cloneSpec(original), specOK: true, index: m.Index,
		identity: identityOfMatch(info), world: route.world, owners: owners,
		routeOwners: append([]frameOwner(nil), route.owners...),
		narrowed:    narrowed, narrowIndex: narrowIndex, coordOK: true,
	}
	p.registerHandle(h)
	if !h.Valid() {
		p.disposeHandle(ctx, h)
		return nil, core.NewDetached("locator", raw, "句柄注册时已失效")
	}
	return h, nil
}

// ResolveBackendHandle 在指定 frame 的当前 isolated world 内解析
// backendNodeId。它供 closed shadow 等 CDP 侧解析路径复用；重试仍受同一
// session/frame/world 归属限制。
func (p *Page) ResolveBackendHandle(ctx context.Context, frameID string, backendNodeID int64) (*ElementHandle, error) {
	if err := p.checkOpen("resolve_handle"); err != nil {
		logHandleFailureForPage(p, "resolve_handle", HandleSourceBackendNodeID,
			locatorRoute{page: p, frameID: p.ID()}, err, 0)
		return nil, err
	}
	if backendNodeID <= 0 {
		err := core.NewInvalidSelector("resolve_handle", "", "backendNodeId 必须大于 0")
		logHandleFailureForPage(p, "resolve_handle", HandleSourceBackendNodeID,
			locatorRoute{page: p, frameID: p.ID()}, err, 0)
		return nil, err
	}
	route, err := p.routeForFrame(ctx, frameID)
	if err != nil {
		logHandleFailureForPage(p, "resolve_handle", HandleSourceBackendNodeID, route, err, 0)
		return nil, err
	}
	h, err := captureBackendHandle(ctx, p, route, backendNodeID)
	if err != nil {
		logHandleFailureForPage(p, "resolve_handle", HandleSourceBackendNodeID, route, err, 0)
		return nil, err
	}
	return h, nil
}

func captureBackendHandle(ctx context.Context, p *Page, route locatorRoute, backendNodeID int64) (*ElementHandle, error) {
	params := map[string]interface{}{"backendNodeId": backendNodeID}
	if route.world.contextID != 0 {
		params["executionContextId"] = route.world.contextID
	}
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := route.world.session.conn.Call(ctx, "DOM.resolveNode", params, &resolved); err != nil {
		return nil, normalizeHandleError("locator", "", err)
	}
	if resolved.Object.ObjectID == "" {
		return nil, core.NewDetached("locator", "", "DOM.resolveNode 未返回 objectId")
	}
	var described struct {
		Node struct {
			BackendNodeID int64  `json:"backendNodeId"`
			FrameID       string `json:"frameId"`
		} `json:"node"`
	}
	if err := route.world.session.conn.Call(ctx, "DOM.describeNode", map[string]interface{}{
		"objectId": resolved.Object.ObjectID,
	}, &described); err != nil {
		releaseObject(ctx, route.world, resolved.Object.ObjectID)
		return nil, normalizeHandleError("locator", "", err)
	}
	if described.Node.BackendNodeID != backendNodeID {
		releaseObject(ctx, route.world, resolved.Object.ObjectID)
		return nil, core.NewDetached("locator", "", "DOM.resolveNode 返回的节点与 backendNodeId 不一致")
	}
	info, err := locator.ObjectInfo(ctx, route.world, resolved.Object.ObjectID)
	if err != nil {
		releaseObject(ctx, route.world, resolved.Object.ObjectID)
		return nil, normalizeHandleError("locator", "", err)
	}
	if !describedNodeInRoute(route, described.Node.FrameID, info.Tag) {
		releaseObject(ctx, route.world, resolved.Object.ObjectID)
		return nil, core.NewDetached("locator", "", "backendNodeId 所属 frame 与句柄路由不一致")
	}
	owners := make([]frameWorld, 0, len(route.owners)+1)
	for _, owner := range route.owners {
		owners = append(owners, owner.world)
	}
	owners = append(owners, route.world)
	h := &ElementHandle{
		SessionID: route.world.sessionID, FrameID: route.world.frameID,
		LoaderID: route.world.loaderID, WorldID: route.world.contextID,
		BackendNodeID: backendNodeID, ObjectID: resolved.Object.ObjectID,
		page: p, source: HandleSourceBackendNodeID,
		identity: identityOfMatch(info), world: route.world, owners: owners,
		routeOwners: append([]frameOwner(nil), route.owners...),
	}
	h.coordOK = p.frames == nil || route.frameID == p.frames.root.root || len(route.owners) > 0
	p.registerHandle(h)
	if !h.Valid() {
		p.disposeHandle(ctx, h)
		return nil, core.NewDetached("locator", "", "backendNodeId 句柄注册时已失效")
	}
	return h, nil
}

// Resolve 把当前 Locator 固定为一个元素句柄。
func (l *Locator) Resolve(ctx context.Context) (*ElementHandle, error) {
	if err := l.page.checkOpen("resolve_handle"); err != nil {
		return nil, err
	}
	if err := l.checkScopeSupport("resolve_handle"); err != nil {
		logHandleFailure("resolve_handle", HandleSourceSelector, defaultHandleLogOwner(l.page, locatorRoute{page: l.page}), err, 0)
		return nil, err
	}
	sel, err := l.parse()
	if err != nil {
		return nil, err
	}
	original := locator.SpecOf(sel)
	final := cloneSpec(original)
	route, err := l.route(ctx, &final)
	if err != nil {
		logHandleFailure("resolve_handle", HandleSourceSelector, defaultHandleLogOwner(l.page, route), err, 0)
		return nil, err
	}
	regular, closed, err := l.findMatches(ctx, route, final)
	if err != nil {
		err = normalizeHandleError("resolve_handle", l.raw, err)
		logHandleFailure("resolve_handle", HandleSourceSelector, route, err, 0)
		return nil, err
	}
	if len(regular) == 0 && len(closed) == 0 {
		err = core.NewNotVisible("resolve_handle", l.raw, "未找到匹配元素")
		return nil, err
	}
	if len(regular) > 0 {
		if err := l.strictError("resolve_handle", regular); err != nil {
			return nil, err
		}
		m, ok := l.pickMatch(regular)
		if !ok {
			err = core.NewDetached("resolve_handle", l.raw, "收窄后的序号超出匹配范围")
			logHandleFailure("resolve_handle", HandleSourceSelector, route, err, 0)
			return nil, err
		}
		h, err := captureSelectorHandle(ctx, l.page, route, original, final, l.raw, m, l.narrowed, l.index)
		if err != nil {
			logHandleFailure("resolve_handle", HandleSourceSelector, route, err, 1)
			return nil, err
		}
		return h, nil
	}

	if err := l.strictClosedError("resolve_handle", closed); err != nil {
		return nil, err
	}
	cm, ok := l.pickClosedMatch(closed)
	if !ok {
		err = core.NewDetached("resolve_handle", l.raw, "closed shadow 收窄后的序号超出匹配范围")
		logHandleFailure("resolve_handle", HandleSourceBackendNodeID, route, err, 0)
		return nil, err
	}
	h, err := captureClosedHandle(ctx, l.page, route, original, l.raw, cm, l.narrowed, l.index)
	if err != nil {
		logHandleFailure("resolve_handle", HandleSourceBackendNodeID, route, err, 1)
		return nil, err
	}
	return h, nil
}

// ResolveHandle 解析主文档选择器并返回绑定到当前 world 的元素句柄。
func (p *Page) ResolveHandle(ctx context.Context, selector string) (*ElementHandle, error) {
	return p.ResolveHandleScoped(ctx, selector, nil)
}

// ResolveHandleScoped 在显式作用域链内解析句柄。
func (p *Page) ResolveHandleScoped(ctx context.Context, selector string, scope []core.ScopeStep) (*ElementHandle, error) {
	return (&Locator{page: p, raw: selector, scope: append([]core.ScopeStep(nil), scope...)}).Resolve(ctx)
}

// Click 在句柄的固定归属内执行点击。已失效句柄直接返回 detached，不会
// 自动转去点击同选择器的新元素。
func (h *ElementHandle) Click(ctx context.Context, opt core.ActionOptions) error {
	return h.runSelectorAction(ctx, "click", func(l *Locator) error {
		return l.Click(ctx, opt)
	})
}

// Fill 在句柄的固定归属内填写输入框。
func (h *ElementHandle) Fill(ctx context.Context, value string, opt core.ActionOptions) error {
	return h.runSelectorAction(ctx, "fill", func(l *Locator) error {
		return l.Fill(ctx, value, opt)
	})
}

// Text 读取句柄仍指向元素的文本。
func (h *ElementHandle) Text(ctx context.Context) (string, error) {
	var text string
	err := h.runSelectorAction(ctx, "text", func(l *Locator) error {
		var err error
		text, err = l.Text(ctx)
		return err
	})
	return text, err
}

func (h *ElementHandle) runSelectorAction(ctx context.Context, op string, fn func(*Locator) error) error {
	if h == nil {
		err := core.NewDetached(op, "", "元素句柄为空")
		logHandleFailure(op, HandleSourceSelector, locatorRoute{}, err, 0)
		return err
	}
	source := h.source
	route := h.ownerRoute()
	if err := h.ensureLive(op); err != nil {
		logHandleFailure(op, source, route, err, 0)
		return err
	}
	l := &Locator{page: h.page, raw: h.raw, bound: h, narrowed: h.narrowed, index: h.narrowIndex}
	return fn(l)
}

func (h *ElementHandle) ownerRoute() locatorRoute {
	if h == nil || h.page == nil {
		return locatorRoute{}
	}
	targetID := h.page.ID()
	if h.world.session != nil && h.world.session.root != "" {
		targetID = h.world.session.root
	}
	return locatorRoute{
		evaluator: h.world, world: h.world, page: h.page, targetID: targetID,
		frameID: h.FrameID, owners: append([]frameOwner(nil), h.routeOwners...), handle: h,
	}
}

type actionHandleState struct {
	op      string
	source  HandleSource
	route   locatorRoute
	handle  *ElementHandle
	retries int
}

func sameWorld(a, b frameWorld) bool {
	if a.sessionID != b.sessionID || a.frameID != b.frameID || a.loaderID != b.loaderID ||
		a.contextID != b.contextID || a.registry != b.registry || a.state != b.state {
		return false
	}
	return a.session != nil && b.session != nil && a.session.conn == b.session.conn
}

func routeMatchesHandle(route locatorRoute, h *ElementHandle) bool {
	if route.page == nil || h == nil || h.page != route.page || !h.Valid() || !sameWorld(route.world, h.world) {
		return false
	}
	if len(h.owners) == 0 {
		return len(route.owners) == 0
	}
	final := h.owners[len(h.owners)-1]
	if !sameWorld(final, h.world) || len(route.owners) != len(h.owners)-1 {
		return false
	}
	for i, owner := range route.owners {
		if !sameWorld(owner.world, h.owners[i]) {
			return false
		}
	}
	return true
}

// resolveHandleAttempt 执行一次完整重解析：重建 route、限制在同一作用域、
// 捕获远端对象，并校验语义身份与旧句柄一致。
func (l *Locator) resolveHandleAttempt(ctx context.Context, original locator.Spec, old *ElementHandle) (locatorRoute, *ElementHandle, error) {
	final := cloneSpec(original)
	route, err := l.route(ctx, &final)
	if err != nil {
		return route, nil, normalizeHandleError("locator", l.raw, err)
	}
	regular, closed, err := l.findMatches(ctx, route, final)
	if err != nil {
		return route, nil, normalizeHandleError("locator", l.raw, err)
	}
	if len(regular) == 0 && len(closed) == 0 {
		return route, nil, core.NewNotVisible("locator", l.raw, "重新解析时未找到目标元素")
	}
	var (
		h     *ElementHandle
		total int
	)
	if len(regular) > 0 {
		if err := l.strictError("locator", regular); err != nil {
			return route, nil, err
		}
		m, ok := l.pickMatch(regular)
		if !ok {
			return route, nil, core.NewDetached("locator", l.raw, "重解析后的序号超出匹配范围")
		}
		h, err = captureSelectorHandle(ctx, l.page, route, original, final, l.raw, m, l.narrowed, l.index)
		total = len(regular)
	} else {
		if err := l.strictClosedError("locator", closed); err != nil {
			return route, nil, err
		}
		cm, ok := l.pickClosedMatch(closed)
		if !ok {
			return route, nil, core.NewDetached("locator", l.raw, "closed shadow 重解析后的序号超出匹配范围")
		}
		h, err = captureClosedHandle(ctx, l.page, route, original, l.raw, cm, l.narrowed, l.index)
		total = len(closed)
	}
	if err != nil {
		return route, nil, err
	}
	if old != nil && !old.identity.sameTarget(h.identity, total > 1) {
		l.page.disposeHandle(ctx, h)
		return route, nil, core.NewDetached("locator", l.raw, "重新解析命中了不同语义目标，已拒绝动作")
	}
	return route, h, nil
}

func defaultHandleLogOwner(p *Page, route locatorRoute) locatorRoute {
	if p == nil {
		p = route.page
	}
	if p == nil {
		return route
	}
	route.page = p
	if route.world.session == nil && route.world.frameID == "" {
		route.world = p.defaultOwnerWorld()
	}
	if route.frameID == "" {
		route.frameID = route.world.frameID
	}
	if route.targetID == "" {
		route.targetID = p.ID()
	}
	return route
}

func logHandleRetry(op string, state *actionHandleState, attempt int, cause error) {
	if state == nil {
		return
	}
	owner := defaultHandleLogOwner(nil, state.route)
	pageID := owner.world.sessionID
	if owner.page != nil {
		pageID = owner.page.ID()
	}
	logf("browser: handle_retry op=%s error_code=%s failure_class=handle_detached retryable=true session=%s page=%s frame=%s handle_source=%s retry=%d max_retries=%d detail=%q",
		op, core.CodeDetached, owner.world.sessionID, pageID, owner.frameID, state.source, attempt, maxHandleRetries, causeText(cause))
}

func logHandleFailure(op string, source HandleSource, route locatorRoute, err error, retries int) {
	if err == nil {
		return
	}
	code := core.CodeUnknown
	if pe, ok := core.AsPwError(err); ok {
		code = pe.Code()
	}
	if source == "" {
		source = HandleSourceSelector
	}
	owner := defaultHandleLogOwner(nil, route)
	pageID := owner.world.sessionID
	if owner.page != nil {
		pageID = owner.page.ID()
	}
	failureClass := string(code)
	retryable := false
	if code == core.CodeDetached {
		failureClass = "handle_detached"
		retryable = source != HandleSourceBackendNodeID
	} else if code == core.CodeUnsupported {
		failureClass = "unsupported_capability"
	}
	logf("browser: handle_failure op=%s error_code=%s failure_class=%s retryable=%t session=%s page=%s frame=%s handle_source=%s retries=%d max_retries=%d detail=%q",
		op, code, failureClass, retryable, owner.world.sessionID, pageID, owner.frameID, source, retries, maxHandleRetries, causeText(err))
}

func logHandleFailureForPage(p *Page, op string, source HandleSource, route locatorRoute, err error, retries int) {
	logHandleFailure(op, source, defaultHandleLogOwner(p, route), err, retries)
}

func causeText(err error) string {
	if err == nil {
		return ""
	}
	if pe, ok := core.AsPwError(err); ok {
		if pe.Cause != nil {
			return pe.Cause.Error()
		}
		return pe.Op + " " + string(pe.Code())
	}
	return err.Error()
}

type staleHandleError struct{ err error }

func (e *staleHandleError) Error() string { return e.err.Error() }
func (e *staleHandleError) Unwrap() error { return e.err }
func (e *staleHandleError) RetryableHandle() bool {
	return true
}

func markStaleHandle(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := core.AsPwError(err); !ok {
		return err
	}
	return &staleHandleError{err: err}
}

func isStaleHandle(err error) bool {
	var marked interface{ RetryableHandle() bool }
	return errors.As(err, &marked) && marked.RetryableHandle()
}
