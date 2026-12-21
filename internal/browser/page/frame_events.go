package page

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

const maxPendingFrameEvents = 128

type frameEvent struct {
	session   *frameSession
	method    string
	info      frameInfo
	reason    string
	lifecycle string
}

func (r *frameRegistry) seedLocked(tree frameTree, parent string, session *frameSession) {
	f := tree.Frame
	if f.ID == "" {
		return
	}
	if f.ParentID == "" {
		f.ParentID = parent
	}
	if existing := r.frames[f.ID]; existing == nil {
		r.frames[f.ID] = &frameState{frameInfo: f, session: session}
	} else if existing.LoaderID == "" {
		if f.ParentID == "" {
			f.ParentID = existing.ParentID
		}
		existing.frameInfo = f
		existing.session = session
	}
	for _, child := range tree.Children {
		r.seedLocked(child, f.ID, session)
	}
}

func (r *frameRegistry) removeLocked(id string, removeSelf bool) {
	for child, f := range r.frames {
		if f.ParentID == id {
			r.removeLocked(child, true)
		}
	}
	if removeSelf {
		delete(r.frames, id)
		delete(r.sessions, id)
		pending := r.pending[:0]
		for _, ev := range r.pending {
			if ev.info.ID != id && ev.info.ParentID != id && ev.session.root != id {
				pending = append(pending, ev)
			}
		}
		for i := len(pending); i < len(r.pending); i++ {
			r.pending[i] = frameEvent{}
		}
		r.pending = pending
	}
}

func (r *frameRegistry) subtreeLocked(id string) []string {
	out := []string{id}
	for i := 0; i < len(out); i++ {
		parent := out[i]
		for child, f := range r.frames {
			if f.ParentID == parent {
				out = append(out, child)
			}
		}
	}
	return out
}

func (r *frameRegistry) subtreeStatesLocked(id string) []*frameState {
	ids := r.subtreeLocked(id)
	out := make([]*frameState, 0, len(ids))
	for _, frameID := range ids {
		if state := r.frames[frameID]; state != nil {
			out = append(out, state)
		}
	}
	return out
}

func (r *frameRegistry) invalidateSessionWorldsLocked(s *frameSession) []string {
	var ids []string
	for id, f := range r.frames {
		if f.session == s {
			r.invalidateWorldLocked(id)
			ids = append(ids, id)
		}
	}
	return ids
}

// invalidateWorldLocked also changes the state identity so an in-flight
// createIsolatedWorld cannot publish a context from an earlier renderer.
func (r *frameRegistry) invalidateWorldLocked(id string) {
	if f := r.frames[id]; f != nil {
		next := *f
		next.world = 0
		r.frames[id] = &next
	}
}

func (r *frameRegistry) enqueueLocked(ev frameEvent) {
	if len(r.pending) == maxPendingFrameEvents {
		copy(r.pending, r.pending[1:])
		r.pending = r.pending[:len(r.pending)-1]
		r.dropped++
		logf("browser: frame_events_dropped=%d page=%s frame=%s", r.dropped, r.root.root, ev.info.ID)
	}
	r.pending = append(r.pending, ev)
}

// applyLocked returns whether the event is resolved and any navigation to emit.
// A parent is committed only after its loader is known. FIFO replay preserves
// event order while still allowing a later parent event to unlock its children.
func (r *frameRegistry) applyLocked(ev frameEvent) (bool, *frameInfo) {
	f := ev.info
	s := ev.session
	if s != r.root && r.sessions[s.root] != s {
		return true, nil
	}
	old := r.frames[f.ID]
	switch ev.method {
	case "Page.frameAttached":
		if old == nil {
			r.frames[f.ID] = &frameState{frameInfo: f}
		} else if old.ParentID == "" {
			old.ParentID = f.ParentID
		}
	case "Page.frameDetached":
		if old == nil {
			return false, nil
		}
		if ev.reason == "swap" {
			// A remote renderer can commit before the parent sends its swap event.
			if r.sessionLocked(f.ID) == s {
				r.invalidateWorldLocked(f.ID)
			}
		} else if s == r.root || r.sessionLocked(f.ID) == s {
			r.removeLocked(f.ID, true)
		}
	case "Page.lifecycleEvent":
		if old == nil || old.session != s || old.LoaderID != f.LoaderID {
			return old != nil && old.session == s && old.previousLoader == f.LoaderID, nil
		}
		return true, &old.frameInfo
	case "Page.frameNavigated":
		if s != r.sessionLocked(f.ID) {
			// A local commit may arrive before the old remote session detaches.
			child := r.sessions[f.ID]
			if child != nil && child.parent == s {
				return false, nil
			}
			return true, nil
		}
		if f.ParentID == "" && old != nil {
			f.ParentID = old.ParentID
		}
		if f.ID != r.root.root && (f.ParentID == "" || r.frames[f.ParentID] == nil || r.frames[f.ParentID].LoaderID == "") {
			return false, nil
		}
		if old != nil && old.session == s && old.LoaderID == f.LoaderID && old.URL == f.URL && old.ParentID == f.ParentID && old.URLFragment == f.URLFragment {
			return true, nil
		}
		state := &frameState{frameInfo: f, session: s}
		if old != nil {
			state.previousLoader = old.previousLoader
			if old.LoaderID != "" && old.LoaderID != f.LoaderID {
				state.previousLoader = old.LoaderID
				r.removeLocked(f.ID, false)
			}
		}
		r.frames[f.ID] = state
		return true, &f
	}
	return true, nil
}

func (p *Page) publishFrameNavigation(s *frameSession, f frameInfo) {
	url := f.URL + f.URLFragment
	if s == p.frames.root && f.ID == s.root {
		p.mu.Lock()
		p.url = url
		p.mu.Unlock()
	}
	p.emit(core.Event{Type: "framenavigated", PageID: p.ID(), URL: url, Data: map[string]string{"targetId": s.root, "frameId": f.ID}})
}

func (p *Page) publishFrameEvent(ev frameEvent, frame *frameInfo) {
	if frame == nil {
		return
	}
	if ev.lifecycle == "" {
		p.publishFrameNavigation(ev.session, *frame)
		return
	}
	if frame.ID == p.ID() {
		return
	}
	p.emit(core.Event{Type: "framelifecycle", PageID: p.ID(), URL: frame.URL + frame.URLFragment, Data: map[string]string{
		"targetId": ev.session.root, "frameId": frame.ID, "loaderId": frame.LoaderID, "name": ev.lifecycle,
	}})
}

func (p *Page) applyFrameEventLocked(ev frameEvent) {
	r := p.frames
	ok, nav := r.applyLocked(ev)
	p.publishFrameEvent(ev, nav)
	if !ok {
		r.enqueueLocked(ev)
	}
	p.replayFrameEventsLocked()
}

func (p *Page) replayFrameEventsLocked() {
	r := p.frames
	for len(r.pending) != 0 {
		pending := r.pending
		r.pending = nil
		progress := false
		for _, queued := range pending {
			ok, nav := r.applyLocked(queued)
			p.publishFrameEvent(queued, nav)
			if ok {
				progress = true
			} else {
				r.pending = append(r.pending, queued)
			}
		}
		if !progress {
			return
		}
	}
}

func (p *Page) handleFrameEvent(s *frameSession, method string, raw json.RawMessage) {
	if method == "Fetch.requestPaused" {
		// Fetch 拦截事件进入所属 Context 的有界队列（SPEC-052）；
		// Response 阶段由消费侧防御性放行。
		p.routeObservePaused(s, raw)
		return
	}
	if method == "Fetch.authRequired" {
		// HTTP Auth 认证挑战进入同一有界队列（SPEC-053）。
		p.routeObserveAuth(s, raw)
		return
	}
	if strings.HasPrefix(method, "Network.") {
		// root session 与 OOPIF 子 session 的 Network 事件统一从这里进入 HAR/Trace 采集器。
		p.harObserve(s, method, raw)
		p.traceObserveNetwork(s, method, raw)
		return
	}
	if method == "Page.fileChooserOpened" {
		p.handleFileChooserOpened(s, raw)
		return
	}
	switch method {
	case "Target.attachedToTarget":
		var ev struct {
			ID     string `json:"sessionId"`
			Target struct {
				ID   string `json:"targetId"`
				Type string `json:"type"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.Target.Type == "iframe" {
			p.attachFrameSession(s, ev.Target.ID, ev.ID)
		}
	case "Target.detachedFromTarget":
		var ev struct {
			ID string `json:"sessionId"`
		}
		if json.Unmarshal(raw, &ev) != nil {
			return
		}
		var (
			detachedStates  []*frameState
			detachedSession *frameSession
		)
		p.frames.mu.Lock()
		for frame, child := range p.frames.sessions {
			if child.sessionKey() == ev.ID {
				detachedStates = p.frames.subtreeStatesLocked(frame)
				detachedSession = child
				p.frames.invalidateWorldLocked(frame)
				p.frames.removeLocked(frame, false)
				delete(p.frames.sessions, frame)
				p.replayFrameEventsLocked()
				break
			}
		}
		if detachedSession != nil {
			p.frames.forgetSessionContextsLocked(detachedSession)
		}
		p.frames.mu.Unlock()
		p.cancelFileChooserWaitForDetachedSession(detachedSession)
		p.invalidateHandles("target_detached", func(h *ElementHandle) bool {
			return h.touchesAnyState(detachedStates) || h.touchesSessionInstance(detachedSession)
		})
	case "Page.frameAttached", "Page.frameDetached", "Page.frameNavigated", "Page.lifecycleEvent":
		var ev struct {
			FrameID   string    `json:"frameId"`
			ParentID  string    `json:"parentFrameId"`
			Reason    string    `json:"reason"`
			LoaderID  string    `json:"loaderId"`
			Lifecycle string    `json:"name"`
			Frame     frameInfo `json:"frame"`
		}
		if json.Unmarshal(raw, &ev) != nil {
			return
		}
		if ev.Frame.ID == "" {
			ev.Frame.ID = ev.FrameID
			ev.Frame.ParentID = ev.ParentID
			ev.Frame.LoaderID = ev.LoaderID
		}
		if ev.Frame.ID == "" {
			return
		}
		switch method {
		case "Page.frameNavigated":
			p.cancelFileChooserWaitForFrame(ev.Frame.ID, ev.Frame.ParentID == "" && (p.frames == nil || s == nil || s == p.frames.root), s)
		case "Page.frameDetached":
			p.cancelFileChooserWaitForFrame(ev.Frame.ID, ev.Frame.ID == p.ID(), s)
		}
		var (
			oldState  *frameState
			oldStates []*frameState
		)
		p.frames.mu.Lock()
		if method == "Page.frameNavigated" || method == "Page.frameDetached" {
			oldState = p.frames.frames[ev.Frame.ID]
		}
		switch method {
		case "Page.frameNavigated":
			oldStates = p.frames.subtreeStatesLocked(ev.Frame.ID)
		case "Page.frameDetached":
			if ev.Reason == "swap" {
				// 只认事件来源 session 仍拥有的旧 state；延迟到达的旧 OOPIF
				// swap 不得失效已经安装到新 session 的句柄。
				for _, state := range p.frames.subtreeStatesLocked(ev.Frame.ID) {
					if state.session == s {
						oldStates = append(oldStates, state)
					}
				}
			} else if s == p.frames.root || p.frames.sessionLocked(ev.Frame.ID) == s {
				oldStates = p.frames.subtreeStatesLocked(ev.Frame.ID)
			}
		}
		p.applyFrameEventLocked(frameEvent{session: s, method: method, info: ev.Frame, reason: ev.Reason, lifecycle: ev.Lifecycle})
		current := p.frames.frames[ev.Frame.ID]
		stateReplaced := method == "Page.frameNavigated" && oldState != nil && current != oldState
		p.frames.mu.Unlock()
		switch {
		case stateReplaced && len(oldStates) != 0:
			p.invalidateHandles("frame_navigated", func(h *ElementHandle) bool {
				return h.touchesAnyState(oldStates)
			})
		case method == "Page.frameDetached" && len(oldStates) != 0:
			p.invalidateHandles("frame_detached", func(h *ElementHandle) bool {
				return h.touchesAnyState(oldStates)
			})
		}
	case "Runtime.executionContextCreated":
		var ev struct {
			Context struct {
				ID      int `json:"id"`
				AuxData struct {
					FrameID string `json:"frameId"`
				} `json:"auxData"`
			} `json:"context"`
		}
		if json.Unmarshal(raw, &ev) != nil || ev.Context.ID == 0 || ev.Context.AuxData.FrameID == "" {
			return
		}
		p.frames.mu.Lock()
		if p.frames.contexts == nil {
			p.frames.contexts = make(map[frameContextKey]string)
		}
		p.frames.contexts[frameContextKey{session: s, id: ev.Context.ID}] = ev.Context.AuxData.FrameID
		p.frames.mu.Unlock()
	case "Runtime.executionContextDestroyed":
		var ev struct {
			ContextID int `json:"executionContextId"`
		}
		if json.Unmarshal(raw, &ev) != nil {
			return
		}
		p.frames.mu.Lock()
		delete(p.frames.contexts, frameContextKey{session: s, id: ev.ContextID})
		var oldStates []*frameState
		for id, f := range p.frames.frames {
			if f.session == s && f.world == ev.ContextID {
				oldStates = append(oldStates, f)
				p.frames.invalidateWorldLocked(id)
			}
		}
		p.frames.mu.Unlock()
		p.invalidateHandles("execution_context_destroyed", func(h *ElementHandle) bool {
			return h.touchesAnyState(oldStates)
		})
	case "Runtime.executionContextsCleared":
		p.frames.mu.Lock()
		p.frames.forgetSessionContextsLocked(s)
		var oldStates []*frameState
		for _, state := range p.frames.frames {
			if state.session == s {
				oldStates = append(oldStates, state)
			}
		}
		p.frames.invalidateSessionWorldsLocked(s)
		p.frames.mu.Unlock()
		p.invalidateHandles("execution_contexts_cleared", func(h *ElementHandle) bool {
			return h.touchesAnyState(oldStates)
		})
	}
}

func (p *Page) attachFrameSession(parent *frameSession, frameID, sessionID string) {
	provider, ok := parent.conn.(FrameSessionConn)
	if !ok || frameID == "" || sessionID == "" {
		return
	}
	conn := provider.ChildSession(sessionID)
	if conn == nil {
		return
	}
	r := p.frames
	r.mu.Lock()
	defer r.mu.Unlock()
	if parent != r.root && r.sessions[parent.root] != parent {
		return
	}
	if old := r.sessions[frameID]; old != nil && old.id == sessionID {
		return
	}
	s := &frameSession{conn: conn, id: sessionID, root: frameID, parent: parent}
	r.sessions[frameID] = s
	r.invalidateWorldLocked(frameID)
	conn.OnEvent(func(method string, raw json.RawMessage) { p.handleFrameEvent(s, method, raw) })
	go p.startFrameSession(s)
}

func (p *Page) startFrameSession(s *frameSession) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.installGuard(s.conn)
	tree, err := initFrameSession(ctx, s)
	if err != nil {
		logf("browser: frame session %s initialization: %v", s.root, err)
		return
	}
	p.frames.mu.Lock()
	if p.frames.sessions[s.root] != s {
		p.frames.mu.Unlock()
		return
	}
	s.ready = true
	f := tree.Frame
	if current := p.frames.frames[s.root]; current == nil || current.session != s {
		p.applyFrameEventLocked(frameEvent{session: s, method: "Page.frameNavigated", info: f})
	}
	if current := p.frames.frames[s.root]; current != nil && current.LoaderID == f.LoaderID {
		for _, child := range tree.Children {
			p.frames.seedLocked(child, s.root, s)
		}
		p.replayFrameEventsLocked()
	}
	p.frames.mu.Unlock()
	p.noteFrameSessionReady(s)
	_ = s.conn.Call(ctx, "Page.setLifecycleEventsEnabled", map[string]bool{"enabled": true}, nil)
	if p.har.isRecording() || (p.trace != nil && p.trace.isRecording()) {
		// 录制期间新挂载的 OOPIF session 补启用 Network 域（SPEC-051/SPEC-066）。
		_ = s.conn.Call(ctx, "Network.enable", nil, nil)
	}
	if oc := p.ownerContext(); oc != nil {
		// 路由注册表非空时新挂载的 OOPIF session 补发 Fetch 拦截（SPEC-052）。
		oc.fetchEnableConn(ctx, s.conn)
		// Context 级网络仿真状态对新 OOPIF session 生效（SPEC-054）。
		oc.applyNetworkEmulationConn(ctx, s.conn)
	}
	if err := enableChildAutoAttach(ctx, s); err != nil {
		logf("browser: frame session %s auto-attach: %v", s.root, err)
	}
}
