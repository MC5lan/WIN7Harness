package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser"
)

// 临时实现：本探测器需要在子会话里执行 Page/DOM/Fetch 等命令，而冻结的
// browser.CDPConn 没有 sessionId 路由（ADR-003）。这里用 flatten=false 的
// Target.attachToTarget + Target.sendMessageToTarget / receivedMessageFromTarget
// 转发命令；M2 由 internal/browser/cdp 的 sessionId 路由接管（见 SPEC-016 技术说明）。

// 子会话不可用时的哨兵错误：用于在探测循环里识别“会话已坏，后续命令不必再发”。
var (
	errSessionClosed   = errors.New("子会话已关闭")
	errSessionBroken   = errors.New("子会话连接已断开")
	errSessionDetached = errors.New("子会话已分离")
)

// AttachedTarget 是 Target.attachedToTarget 的摘要。
type AttachedTarget struct {
	SessionID string
	TargetID  string
	Type      string
	URL       string
	Waiting   bool
}

// DiscoveredTarget 是 Target.targetCreated / Target.getTargets 的摘要。
type DiscoveredTarget struct {
	TargetID string
	Type     string
	URL      string
	Attached bool
}

// sessionHub 处理一个 browser 级 CDP 连接上的子会话与事件。
type sessionHub struct {
	conn *browser.CDPConn

	mu         sync.Mutex
	sessions   map[string]*pageSession
	events     []AttachedTarget
	discovered []DiscoveredTarget
	notify     chan struct{}
}

func newSessionHub(conn *browser.CDPConn) *sessionHub {
	h := &sessionHub{
		conn:     conn,
		sessions: make(map[string]*pageSession),
		notify:   make(chan struct{}, 1),
	}
	conn.OnEvent(h.onEvent)
	return h
}

func (h *sessionHub) onEvent(method string, params json.RawMessage) {
	switch method {
	case "Target.attachedToTarget":
		var ev struct {
			SessionID          string `json:"sessionId"`
			WaitingForDebugger bool   `json:"waitingForDebugger"`
			TargetInfo         struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				URL      string `json:"url"`
			} `json:"targetInfo"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.SessionID == "" {
			return
		}
		h.mu.Lock()
		// 显式 Target.attachToTarget 也会触发本事件；这里必须复用已有会话，
		// 否则会覆盖 hub.attach 刚返回给调用方的 pageSession，导致后续
		// receivedMessageFromTarget 全部投递到孤儿对象（命令挂到超时）。
		h.ensureSessionLocked(ev.SessionID, ev.TargetInfo.TargetID)
		h.events = append(h.events, AttachedTarget{
			SessionID: ev.SessionID,
			TargetID:  ev.TargetInfo.TargetID,
			Type:      ev.TargetInfo.Type,
			URL:       ev.TargetInfo.URL,
			Waiting:   ev.WaitingForDebugger,
		})
		h.mu.Unlock()
		h.signal()
	case "Target.detachedFromTarget":
		var ev struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.SessionID == "" {
			return
		}
		h.mu.Lock()
		ps := h.sessions[ev.SessionID]
		delete(h.sessions, ev.SessionID)
		h.mu.Unlock()
		if ps != nil {
			ps.fail(errSessionDetached)
		}
	case "Target.targetCreated":
		var ev struct {
			TargetInfo struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				URL      string `json:"url"`
				Attached bool   `json:"attached"`
			} `json:"targetInfo"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.TargetInfo.TargetID == "" {
			return
		}
		h.mu.Lock()
		h.discovered = append(h.discovered, DiscoveredTarget{
			TargetID: ev.TargetInfo.TargetID,
			Type:     ev.TargetInfo.Type,
			URL:      ev.TargetInfo.URL,
			Attached: ev.TargetInfo.Attached,
		})
		h.mu.Unlock()
		h.signal()
	case "Target.targetInfoChanged":
		var ev struct {
			TargetInfo struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				URL      string `json:"url"`
				Attached bool   `json:"attached"`
			} `json:"targetInfo"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.TargetInfo.TargetID == "" {
			return
		}
		h.mu.Lock()
		for i := range h.discovered {
			if h.discovered[i].TargetID == ev.TargetInfo.TargetID {
				h.discovered[i].Type = ev.TargetInfo.Type
				h.discovered[i].URL = ev.TargetInfo.URL
				h.discovered[i].Attached = ev.TargetInfo.Attached
			}
		}
		h.mu.Unlock()
		h.signal()
	case "Target.receivedMessageFromTarget":
		var ev struct {
			SessionID string `json:"sessionId"`
			Message   string `json:"message"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.SessionID == "" {
			return
		}
		if ps := h.session(ev.SessionID); ps != nil {
			ps.deliver([]byte(ev.Message))
		}
	}
}

func (h *sessionHub) signal() {
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (h *sessionHub) session(id string) *pageSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[id]
}

// since 返回当前事件列表长度，作为“从这里开始”的游标。
func (h *sessionHub) since() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.events)
}

func (h *sessionHub) eventsSince(from int) []AttachedTarget {
	h.mu.Lock()
	defer h.mu.Unlock()
	if from < 0 || from > len(h.events) {
		return nil
	}
	return append([]AttachedTarget(nil), h.events[from:]...)
}

// discoveredSince 返回 Target.setDiscoverTargets 之后发现的目标。
func (h *sessionHub) discoveredSince(from int) []DiscoveredTarget {
	h.mu.Lock()
	defer h.mu.Unlock()
	if from < 0 || from > len(h.discovered) {
		return nil
	}
	return append([]DiscoveredTarget(nil), h.discovered[from:]...)
}

// discoveredMark 返回当前发现列表的长度，作为“从这里开始”的游标。
func (h *sessionHub) discoveredMark() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.discovered)
}

// ensureSessionLocked 返回已有子会话；不存在才新建。调用方必须持有 h.mu。
func (h *sessionHub) ensureSessionLocked(sessionID, targetID string) *pageSession {
	if ps := h.sessions[sessionID]; ps != nil {
		return ps
	}
	ps := newPageSession(h, sessionID, targetID)
	h.sessions[sessionID] = ps
	return ps
}

// attach 显式附着到目标（flatten=false，便于 sendMessageToTarget 转发）。
func (h *sessionHub) attach(ctx context.Context, targetID string) (*pageSession, error) {
	var res struct {
		SessionID string `json:"sessionId"`
	}
	err := h.conn.Call(ctx, "Target.attachToTarget", map[string]interface{}{
		"targetId": targetID,
		"flatten":  false,
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.SessionID == "" {
		return nil, errors.New("attachToTarget 未返回 sessionId")
	}
	h.mu.Lock()
	ps := h.ensureSessionLocked(res.SessionID, targetID)
	h.mu.Unlock()
	return ps, nil
}

// pageSession 通过 Target.sendMessageToTarget 向子会话执行命令。
type pageSession struct {
	hub       *sessionHub
	SessionID string
	TargetID  string

	nextID  int64
	mu      sync.Mutex
	pending map[int64]chan innerMessage
	// eventHandler 观察子会话事件（无 id 的通知消息）；SPEC-049 的
	// Fetch/Network/ServiceWorker 事件可达性探测依赖它。
	eventHandler func(method string, params json.RawMessage)
	closed       atomic.Bool
}

// setEventHandler 注册子会话事件观察者；传 nil 清除。
func (ps *pageSession) setEventHandler(fn func(method string, params json.RawMessage)) {
	ps.mu.Lock()
	ps.eventHandler = fn
	ps.mu.Unlock()
}

type innerMessage struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *innerError     `json:"error"`
}

type innerError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *innerError) Error() string {
	return fmt.Sprintf("子会话错误 (%d): %s", e.Code, e.Message)
}

func newPageSession(h *sessionHub, sessionID, targetID string) *pageSession {
	return &pageSession{
		hub:       h,
		SessionID: sessionID,
		TargetID:  targetID,
		pending:   make(map[int64]chan innerMessage),
	}
}

// Call 在子会话里执行一条命令。target 的响应经 Target.receivedMessageFromTarget 回来。
func (ps *pageSession) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if ps.closed.Load() {
		return errSessionClosed
	}
	id := atomic.AddInt64(&ps.nextID, 1)
	msg := map[string]interface{}{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	ch := make(chan innerMessage, 1)
	ps.mu.Lock()
	ps.pending[id] = ch
	ps.mu.Unlock()

	err = ps.hub.conn.Call(ctx, "Target.sendMessageToTarget", map[string]interface{}{
		"sessionId": ps.SessionID,
		"message":   string(raw),
	}, nil)
	if err != nil {
		ps.remove(id)
		return err
	}

	tctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		tctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	select {
	case im, ok := <-ch:
		if !ok {
			return errSessionBroken
		}
		if im.Error != nil {
			return im.Error
		}
		if out != nil && len(im.Result) > 0 {
			if err := json.Unmarshal(im.Result, out); err != nil {
				return fmt.Errorf("解析子会话 %s 返回失败: %w", method, err)
			}
		}
		return nil
	case <-tctx.Done():
		ps.remove(id)
		return tctx.Err()
	}
}

func (ps *pageSession) remove(id int64) {
	ps.mu.Lock()
	delete(ps.pending, id)
	ps.mu.Unlock()
}

func (ps *pageSession) deliver(raw []byte) {
	var im innerMessage
	if err := json.Unmarshal(raw, &im); err != nil {
		return
	}
	if im.ID != 0 {
		ps.mu.Lock()
		ch := ps.pending[im.ID]
		if ch != nil {
			delete(ps.pending, im.ID)
		}
		ps.mu.Unlock()
		if ch != nil {
			ch <- im
		}
		return
	}
	// 无 id 的是子会话事件；转给观察者（如 SPEC-049 的 requestPaused/authRequired）。
	if im.Method != "" {
		ps.mu.Lock()
		handler := ps.eventHandler
		ps.mu.Unlock()
		if handler != nil {
			handler(im.Method, im.Params)
		}
	}
}

func (ps *pageSession) fail(err error) {
	ps.closed.Store(true)
	ps.mu.Lock()
	for id, ch := range ps.pending {
		close(ch)
		delete(ps.pending, id)
	}
	ps.mu.Unlock()
}

// Close 分离子会话。
func (ps *pageSession) Close(ctx context.Context) error {
	if ps.closed.Swap(true) {
		return nil
	}
	ps.mu.Lock()
	for id, ch := range ps.pending {
		close(ch)
		delete(ps.pending, id)
	}
	ps.mu.Unlock()
	return ps.hub.conn.Call(ctx, "Target.detachFromTarget", map[string]interface{}{
		"sessionId": ps.SessionID,
	}, nil)
}
