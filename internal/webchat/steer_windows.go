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
}

// steer 是生成途中插话/排队的绑定入口。
// 返回的 status：
//
//	accepted       已打断旧 turn，新一轮随后由引擎在同一 goroutine 内开始
//	queued         当前不可即时打断（排队模式 / 正在中断 / 等待用户确认）或显式排队
//	sent_as_new    竞态：原 turn 已自然结束，已作为普通新消息发送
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
	if mode == "queue" {
		rt.enqueueSteer(req.ClientMsgID, text)
		rt.rememberSteerID(req.ClientMsgID)
		return map[string]interface{}{
			"status":  "queued",
			"turn_id": rt.eng.CurrentTurnID(),
			"reason":  "queue_mode",
		}, nil
	}
	if mode != "inject_now" {
		return nil, fmt.Errorf("未知插话模式：%s", req.Mode)
	}

	if rt.eng.Running() {
		curID := rt.eng.CurrentTurnID()
		if req.TurnID != "" && curID != "" && req.TurnID != curID {
			return map[string]interface{}{"status": "stale_turn_id", "turn_id": curID}, nil
		}
		res := rt.eng.Steer(text, nil)
		switch res.Status {
		case agent.SteerAccepted:
			rt.rememberSteerID(req.ClientMsgID)
			return map[string]interface{}{
				"status":      "accepted",
				"turn_id":     res.TurnID,
				"new_turn_id": res.NewTurnID,
			}, nil
		case agent.SteerNeedsUserInput:
			rt.enqueueSteer(req.ClientMsgID, text)
			rt.rememberSteerID(req.ClientMsgID)
			return map[string]interface{}{
				"status":  "queued",
				"turn_id": res.TurnID,
				"reason":  "needs_user_input",
			}, nil
		case agent.SteerAlreadySteering:
			rt.enqueueSteer(req.ClientMsgID, text)
			rt.rememberSteerID(req.ClientMsgID)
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

	// 不在运行（或竞态刚好结束）：作为普通新消息发送，绝不丢消息。
	turnID, err := b.sendPlainToRuntime(rt, text)
	if err != nil {
		return map[string]interface{}{"status": "session_busy", "message": err.Error()}, nil
	}
	rt.rememberSteerID(req.ClientMsgID)
	return map[string]interface{}{"status": "sent_as_new", "turn_id": turnID}, nil
}

// sendPlainToRuntime 向指定会话发送一条普通用户消息（不带附件）。
// 活动会话走完整的 sendWithAttachments 路径；后台会话走最小等价路径。
func (b *Backend) sendPlainToRuntime(rt *sessionRuntime, text string) (string, error) {
	if rt == nil || rt.eng == nil {
		return "", errors.New("模型未配置")
	}
	if b.eng != nil && b.eng == rt.eng {
		if _, err := b.sendWithAttachments(text, "[]"); err != nil {
			return "", err
		}
		return rt.eng.CurrentTurnID(), nil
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

// drainSteerQueue 在本轮真正结束后消费一条排队消息。
// 若被并发发送抢先，则放回队首等待下一次 OnRunDone。
func (b *Backend) drainSteerQueue(sid string) {
	rt := b.runtimeFor(sid)
	if rt == nil || rt.eng == nil || rt.eng.Running() {
		return
	}
	item, ok := rt.popSteer()
	if !ok {
		return
	}
	// 先通知界面把排队的用户消息画出来，随后 sendPlainToRuntime 里的 turn_start/流式帧
	// 才会追加到这条消息之后（dispatch 队列保序）。
	b.dispatch("agentEvent", map[string]interface{}{
		"kind":       "steer_sent",
		"session_id": sid,
		"turn_id":    "",
		"text":       item.text,
	})
	if _, err := b.sendPlainToRuntime(rt, item.text); err != nil {
		if rt.eng.Running() {
			rt.pushFrontSteer(item)
			return
		}
		if rt.rec != nil {
			b.emitFor(sid, agent.Event{Kind: "error", Err: true, Text: "排队的插话发送失败：" + err.Error()})
		}
	}
}
