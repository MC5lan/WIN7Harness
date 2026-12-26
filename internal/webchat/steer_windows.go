//go:build windows

package webchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"win7harness/internal/agent"
)

// steerRequest 是 window.steer 的入参。
type steerRequest struct {
	SessionID   string `json:"session_id"`
	TurnID      string `json:"turn_id"`
	Mode        string `json:"mode"` // inject_now（默认）| queue
	Message     string `json:"message"`
	ClientMsgID string `json:"client_msg_id"`
	// ForceInterrupt 为 true 时，即使在工具执行阶段也强制 cancel() 当前 turn。
	ForceInterrupt bool `json:"force_interrupt"`
}

// steer 是生成途中插话/排队的绑定入口。
// 返回的 status：
//
//	accepted       已打断旧 turn，新一轮随后由引擎在同一 goroutine 内开始
//	soft_accepted  工具执行阶段：已接受为软转向，当前工具完成后立即转向
//	queued         当前不可即时打断（排队模式 / 正在中断 / 等待用户确认）或显式排队
//	sent_as_new    竞态：原 turn 已自然结束，已作为普通新消息发送
//	queue_full     排队消息已达上限
//	duplicate      同一 client_msg_id 重复提交，已忽略
//	stale_turn_id  turn_id 与当前 turn 不匹配，不产生副作用
//	session_busy   会话正被其他发送抢先占用
//	unavailable    会话或模型未就绪
//	empty          内容为空
func (b *Backend) steer(reqJSON string) (map[string]interface{}, error) {
	var req steerRequest
	if strings.TrimSpace(reqJSON) != "" {
		if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
			return nil, fmt.Errorf("插话参数无效：%w", err)
		}
	}
	text := strings.TrimSpace(req.Message)
	if text == "" {
		return map[string]interface{}{"status": "empty"}, nil
	}
	sid := strings.TrimSpace(req.SessionID)
	if sid == "" {
		if rec := b.activeSession(); rec != nil {
			sid = rec.ID
		}
	}
	rt := b.runtimeFor(sid)
	if rt == nil || rt.eng == nil {
		return map[string]interface{}{"status": "unavailable"}, nil
	}

	// 整个判定过程串行化，保证幂等键检查与状态迁移原子。
	b.steerMu.Lock()
	defer b.steerMu.Unlock()
	if rt.seenSteerID(req.ClientMsgID) {
		return map[string]interface{}{"status": "duplicate"}, nil
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "inject_now"
	}
	if mode != "inject_now" && mode != "queue" {
		return nil, fmt.Errorf("未知插话模式：%s", req.Mode)
	}
	if mode == "queue" && rt.eng.Running() {
		if !rt.enqueueSteer(req.ClientMsgID, text) {
			return map[string]interface{}{"status": "queue_full", "message": "排队消息已达上限"}, nil
		}
		rt.rememberSteerID(req.ClientMsgID)
		b.dispatchSteerQueue(sid, rt)
		return map[string]interface{}{
			"status":  "queued",
			"turn_id": rt.eng.CurrentTurnID(),
			"reason":  "queue_mode",
		}, nil
	}

	if mode == "inject_now" && rt.eng.Running() {
		curID := rt.eng.CurrentTurnID()
		if req.TurnID != "" && curID != "" && req.TurnID != curID {
			return map[string]interface{}{"status": "stale_turn_id", "turn_id": curID}, nil
		}
		res := rt.eng.SteerWithOptions(text, nil, req.ForceInterrupt)
		switch res.Status {
		case agent.SteerAccepted:
			rt.rememberSteerID(req.ClientMsgID)
			return map[string]interface{}{
				"status":      "accepted",
				"turn_id":     res.TurnID,
				"new_turn_id": res.NewTurnID,
			}, nil
		case agent.SteerSoftAccepted:
			rt.rememberSteerID(req.ClientMsgID)
			return map[string]interface{}{
				"status":      "soft_accepted",
				"turn_id":     res.TurnID,
				"new_turn_id": res.NewTurnID,
			}, nil
		case agent.SteerNeedsUserInput:
			if !rt.enqueueSteer(req.ClientMsgID, text) {
				return map[string]interface{}{"status": "queue_full", "message": "排队消息已达上限"}, nil
			}
			rt.rememberSteerID(req.ClientMsgID)
			b.dispatchSteerQueue(sid, rt)
			return map[string]interface{}{
				"status":  "queued",
				"turn_id": res.TurnID,
				"reason":  "needs_user_input",
			}, nil
		case agent.SteerAlreadySteering:
			if !rt.enqueueSteer(req.ClientMsgID, text) {
				return map[string]interface{}{"status": "queue_full", "message": "排队消息已达上限"}, nil
			}
			rt.rememberSteerID(req.ClientMsgID)
			b.dispatchSteerQueue(sid, rt)
			return map[string]interface{}{
				"status":  "queued",
				"turn_id": res.TurnID,
				"reason":  "interrupting",
			}, nil
		case agent.SteerNotRunning:
			// 竞态：刚好自然结束，降级为普通新消息发送。
		default:
			return map[string]interface{}{"status": "empty"}, nil
		}
	}

	// 不在运行（或 queue 模式下本轮刚结束的竞态）：作为普通新消息发送，绝不丢消息，
	// 也绝不把消息困死在队列里。steer_sent 事件由后端在真正启动前保序下发。
	turnID, err := b.sendPlainToRuntime(rt, sid, text, req.ClientMsgID, true)
	if err != nil {
		return map[string]interface{}{"status": "session_busy", "message": err.Error()}, nil
	}
	rt.rememberSteerID(req.ClientMsgID)
	return map[string]interface{}{"status": "sent_as_new", "turn_id": turnID}, nil
}

// sendPlainToRuntime 向指定会话发送一条普通用户消息（不带附件）。
// emitBubble 为 true 时，会在确认引擎空闲后、真正启动新一轮之前下发 steer_sent 事件，
// 保证前端用户气泡严格早于 turn_start/流式帧且不会被并发抢先后重复绘制。
func (b *Backend) sendPlainToRuntime(rt *sessionRuntime, sid, text, clientMsgID string, emitBubble bool) (string, error) {
	if rt == nil || rt.eng == nil {
		return "", errors.New("模型未配置")
	}
	emit := func() {
		if !emitBubble {
			return
		}
		b.dispatch("agentEvent", map[string]interface{}{
			"kind":          "steer_sent",
			"session_id":    sid,
			"turn_id":       "",
			"text":          text,
			"client_msg_id": clientMsgID,
			"id":            "",
			"name":          "",
			"args":          "",
			"err":           false,
		})
	}
	if b.eng != nil && b.eng == rt.eng {
		sent, err := b.sendWithAttachmentsEx(text, "[]", emit)
		if err != nil {
			return "", err
		}
		// 暂存设置可能重建当前运行时；返回实际发送结果，不再读取旧引擎。
		turnID, _ := sent["turn_id"].(string)
		return turnID, nil
	}
	b.runGate.Lock()
	defer b.runGate.Unlock()
	if rt.eng.Running() {
		return "", errors.New("该会话正在生成，请稍后重试")
	}
	if rt.rec != nil {
		b.sessionMu.Lock()
		if rt.rec.Title == "" || rt.rec.Title == "新会话" {
			rt.rec.Title = sessionTitle(text)
		}
		b.sessionMu.Unlock()
	}
	rt.resetLive(true)
	emit()
	if !rt.eng.TrySendWithImages(text, nil) {
		return "", errors.New("该会话正在生成，请稍后重试")
	}
	if rt.rec != nil {
		if err := b.saveSessionByID(rt.rec.ID); err == nil {
			b.dispatch("sessionsChanged", b.sessionsView())
		}
	}
	return rt.eng.CurrentTurnID(), nil
}

// dispatchSteerQueue 轻量广播会话队列变化，不触发 sessionsChanged 全量重绘。
func (b *Backend) dispatchSteerQueue(sid string, rt *sessionRuntime) {
	items := []map[string]interface{}{}
	paused := false
	if rt != nil {
		items = rt.steerQueueView()
		paused = rt.isSteerPaused()
	}
	b.dispatch("steerQueueChanged", map[string]interface{}{
		"session_id": sid,
		"items":      items,
		"paused":     paused,
	})
}

func (b *Backend) resolveSteerQueueRuntime(sessionID string) (string, *sessionRuntime) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		if rec := b.activeSession(); rec != nil {
			sid = rec.ID
		}
	}
	return sid, b.runtimeFor(sid)
}

// clearSteerQueueFor 清空指定会话的排队消息并广播队列变化。
func (b *Backend) clearSteerQueueFor(sid string) {
	rt := b.runtimeFor(sid)
	if rt == nil {
		return
	}
	b.steerMu.Lock()
	rt.clearSteerQueue()
	b.steerMu.Unlock()
	b.dispatchSteerQueue(sid, rt)
}

// steerQueueRemove 删除指定排队消息并广播队列变化。
func (b *Backend) steerQueueRemove(sessionID, id string) map[string]interface{} {
	sid, rt := b.resolveSteerQueueRuntime(sessionID)
	if rt == nil {
		return map[string]interface{}{"status": "unavailable"}
	}
	b.steerMu.Lock()
	ok := rt.removeSteer(id)
	b.steerMu.Unlock()
	if ok {
		b.dispatchSteerQueue(sid, rt)
	}
	status := "not_found"
	if ok {
		status = "ok"
	}
	return map[string]interface{}{
		"status": status,
		"items":  rt.steerQueueView(),
		"paused": rt.isSteerPaused(),
	}
}

// steerQueueClear 清空指定会话的排队消息并广播队列变化。
func (b *Backend) steerQueueClear(sessionID string) map[string]interface{} {
	sid, rt := b.resolveSteerQueueRuntime(sessionID)
	if rt == nil {
		return map[string]interface{}{"status": "unavailable"}
	}
	b.steerMu.Lock()
	n := rt.clearSteerQueue()
	b.steerMu.Unlock()
	b.dispatchSteerQueue(sid, rt)
	return map[string]interface{}{
		"status":  "ok",
		"removed": n,
		"items":   rt.steerQueueView(),
		"paused":  rt.isSteerPaused(),
	}
}

// steerQueuePromote 把指定排队消息取出并立即按 inject_now 执行（引擎空闲时直接发送）。
func (b *Backend) steerQueuePromote(sessionID, id string) map[string]interface{} {
	sid, rt := b.resolveSteerQueueRuntime(sessionID)
	if rt == nil || rt.eng == nil {
		return map[string]interface{}{"status": "unavailable"}
	}
	b.steerMu.Lock()
	item, ok := rt.popSteerByID(id)
	if !ok {
		b.steerMu.Unlock()
		return map[string]interface{}{"status": "not_found"}
	}
	b.dispatchSteerQueue(sid, rt)
	if rt.eng.Running() {
		curID := rt.eng.CurrentTurnID()
		res := rt.eng.SteerWithOptions(item.text, nil, false)
		switch res.Status {
		case agent.SteerAccepted:
			b.steerMu.Unlock()
			return map[string]interface{}{"status": "accepted", "turn_id": res.TurnID, "new_turn_id": res.NewTurnID}
		case agent.SteerSoftAccepted:
			b.steerMu.Unlock()
			return map[string]interface{}{"status": "soft_accepted", "turn_id": res.TurnID, "new_turn_id": res.NewTurnID}
		case agent.SteerNeedsUserInput, agent.SteerAlreadySteering:
			rt.pushFrontSteer(item)
			b.dispatchSteerQueue(sid, rt)
			b.steerMu.Unlock()
			reason := "interrupting"
			if res.Status == agent.SteerNeedsUserInput {
				reason = "needs_user_input"
			}
			return map[string]interface{}{"status": "queued", "turn_id": curID, "reason": reason}
		case agent.SteerNotRunning:
			// 竞态：本轮刚好结束，走下方直接发送。
		default:
			b.steerMu.Unlock()
			return map[string]interface{}{"status": "empty"}
		}
	}
	turnID, err := b.sendPlainToRuntime(rt, sid, item.text, item.id, true)
	if err != nil {
		if rt.eng.Running() {
			rt.pushFrontSteer(item)
			b.dispatchSteerQueue(sid, rt)
		} else if rt.rec != nil {
			b.emitFor(sid, agent.Event{Kind: "error", Err: true, Text: "排队的插话发送失败：" + err.Error()})
		}
		b.steerMu.Unlock()
		return map[string]interface{}{"status": "session_busy", "message": err.Error()}
	}
	b.steerMu.Unlock()
	return map[string]interface{}{"status": "sent_as_new", "turn_id": turnID}
}

// steerQueueDrain 解除用户停止后的队列暂停，并尝试消费队首消息。
func (b *Backend) steerQueueDrain(sessionID string) map[string]interface{} {
	sid, rt := b.resolveSteerQueueRuntime(sessionID)
	if rt == nil || rt.eng == nil {
		return map[string]interface{}{"status": "unavailable"}
	}
	rt.setSteerPaused(false)
	b.dispatchSteerQueue(sid, rt)
	if rt.queuedSteerCount() == 0 {
		return map[string]interface{}{"status": "empty", "items": rt.steerQueueView(), "paused": rt.isSteerPaused()}
	}
	if rt.eng.Running() {
		// 引擎还在收尾：本轮真正结束后 onSessionRunDone 会自动消费（暂停已解除）。
		return map[string]interface{}{"status": "pending", "items": rt.steerQueueView(), "paused": rt.isSteerPaused()}
	}
	b.drainSteerQueue(sid)
	return map[string]interface{}{"status": "started", "items": rt.steerQueueView(), "paused": rt.isSteerPaused()}
}

// drainSteerQueue 在本轮真正结束后消费一条排队消息。
// 取队与发送在同一把 steerMu 内完成；若被并发发送抢先，则放回队首等待下一次 OnRunDone。
// steer_sent 事件由 sendPlainToRuntime 在确认空闲并真正启动前下发，因此被抢先时不会误画气泡。
func (b *Backend) drainSteerQueue(sid string) {
	rt := b.runtimeFor(sid)
	if rt == nil || rt.eng == nil || rt.eng.Running() || rt.isSteerPaused() {
		return
	}
	b.steerMu.Lock()
	defer b.steerMu.Unlock()
	if rt.eng.Running() || rt.isSteerPaused() {
		return
	}
	item, ok := rt.popSteer()
	if !ok {
		return
	}
	b.dispatchSteerQueue(sid, rt)
	if _, err := b.sendPlainToRuntime(rt, sid, item.text, item.id, true); err != nil {
		if rt.eng.Running() {
			rt.pushFrontSteer(item)
			b.dispatchSteerQueue(sid, rt)
			return
		}
		if rt.rec != nil {
			b.emitFor(sid, agent.Event{Kind: "error", Err: true, Text: "排队的插话发送失败：" + err.Error()})
		}
	}
}
