package agent

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// MaxSteerPartialBytes 是插话时保留的截断草稿上限（字节）。
// 超出后保留头部并在末尾标注，避免超长输出把会话文件和 32 位进程内存撑爆。
const MaxSteerPartialBytes = 64 << 10

const steerPartialClippedSuffix = "\n\n…（草稿过长，已截断）"

// SteerStatus 是 Engine.Steer 的结果状态。
type SteerStatus int

const (
	// SteerAccepted：已接受插话并取消当前 turn，新一轮将在旧调用返回后自动开始。
	SteerAccepted SteerStatus = iota
	// SteerNotRunning：没有可继续的 turn（包括已提交终态、正在收尾）。
	SteerNotRunning
	// SteerNeedsUserInput：当前阻塞在等待用户操作的闸门上（确认框/计划审批），只能排队。
	SteerNeedsUserInput
	// SteerAlreadySteering：已有一条插话在中断途中，不能再插一条。
	SteerAlreadySteering
	// SteerEmpty：插话内容为空。
	SteerEmpty
	// SteerSoftAccepted：当前处于工具执行阶段，已接受为软转向；不取消当前工具，
	// 等当前工具完成后在下一次模型调用前消费。
	SteerSoftAccepted
)

// SteerResult 是 Engine.Steer 的返回。
type SteerResult struct {
	Status SteerStatus
	// TurnID 是被插话的旧 turn（SteerNotRunning 时为空）。
	TurnID string
	// NewTurnID 是接受后新一轮的 turn_id（仅 SteerAccepted 时非空）。
	NewTurnID string
}

// CurrentTurnID 返回当前（或最近一次）turn 的标识；空闲时返回最近一次的标识或空串。
func (e *Engine) CurrentTurnID() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.turnID
}

// nextTurnIDLocked 分配新的 turn_id。调用方必须持有 e.mu。
func (e *Engine) nextTurnIDLocked() string {
	e.turnSeq++
	return fmt.Sprintf("t%d", e.turnSeq)
}

// clipSteerPartial 把截断草稿裁剪到上限内，并保证不切坏 UTF-8 多字节字符。
func clipSteerPartial(s string) string {
	if len(s) <= MaxSteerPartialBytes {
		return s
	}
	cut := MaxSteerPartialBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + steerPartialClippedSuffix
}

// Steer 请求在生成途中插话：取消当前模型调用/工具执行，保留已生成的正文草稿，
// 然后以同一引擎 goroutine 继续新一轮生成。
//
// 判定与状态写入在 e.mu 内一次完成，和 loop 的自然结束互斥：
// 返回 SteerNotRunning 说明本轮已经自然结束，调用方应降级为普通新消息发送。
// 处于工具执行阶段时默认走 Soft Steer（不取消当前工具），
// 需要立即强杀当前工具时使用 SteerWithOptions(..., true)。
func (e *Engine) Steer(userText string, images []string) SteerResult {
	return e.SteerWithOptions(userText, images, false)
}

// SteerWithOptions 与 Steer 相同，但允许显式指定是否强制打断当前工具执行。
// forceInterrupt=true 时即使在工具阶段也会立即 cancel() 当前 turn。
func (e *Engine) SteerWithOptions(userText string, images []string, forceInterrupt bool) SteerResult {
	text := strings.TrimSpace(userText)
	if text == "" && len(images) == 0 {
		return SteerResult{Status: SteerEmpty}
	}
	msg, imgErr := BuildUserMessage(text, images)
	if strings.TrimSpace(msg.Content) == "" && len(msg.Parts) == 0 {
		msg.Content = "（附件）"
	}
	msg.Role = "user"
	msg.Steer = true

	e.mu.Lock()
	if !e.running || e.finishing || e.turnID == "" || e.stopReason == stopUser {
		e.mu.Unlock()
		return SteerResult{Status: SteerNotRunning}
	}
	oldID := e.turnID
	if e.stopReason == stopSteer {
		e.mu.Unlock()
		return SteerResult{Status: SteerAlreadySteering, TurnID: oldID}
	}
	if e.userGateActive() {
		e.mu.Unlock()
		return SteerResult{Status: SteerNeedsUserInput, TurnID: oldID}
	}
	if e.inToolPhase && !forceInterrupt {
		if e.pendingSoftSteer != nil {
			e.mu.Unlock()
			return SteerResult{Status: SteerAlreadySteering, TurnID: oldID}
		}
		newID := e.nextTurnIDLocked()
		e.pendingSoftSteer = &steerRequest{text: text, msg: msg, newTurnID: newID}
		e.mu.Unlock()
		if imgErr != nil {
			e.emit(Event{Kind: "notice", Text: "插话附件未能附加：" + imgErr.Error()})
		}
		return SteerResult{Status: SteerSoftAccepted, TurnID: oldID, NewTurnID: newID}
	}
	newID := e.nextTurnIDLocked()
	// 硬打断覆盖任何尚未消费的软转向，避免旧请求残留到下一轮。
	e.pendingSoftSteer = nil
	e.pendingSteer = &steerRequest{text: text, msg: msg, newTurnID: newID}
	e.stopReason = stopSteer
	c := e.cancel
	e.mu.Unlock()

	if imgErr != nil {
		e.emit(Event{Kind: "notice", Text: "插话附件未能附加：" + imgErr.Error()})
	}
	if c != nil {
		c()
	}
	return SteerResult{Status: SteerAccepted, TurnID: oldID, NewTurnID: newID}
}

// setToolPhase 标记引擎是否处于工具执行阶段（受 e.mu 保护）。
func (e *Engine) setToolPhase(on bool) {
	e.mu.Lock()
	e.inToolPhase = on
	e.mu.Unlock()
}

// hasSoftSteer 报告是否有尚未消费的工具期软转向。
func (e *Engine) hasSoftSteer() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pendingSoftSteer != nil
}

// consumeSoftSteer 在工具阶段结束后消费软转向：把用户插话写入历史并切换 turn_id，
// 随后由 loop 带着已完成工具的结果进入下一次 callModelTurn。
func (e *Engine) consumeSoftSteer() bool {
	e.mu.Lock()
	req := e.pendingSoftSteer
	if req == nil {
		e.mu.Unlock()
		return false
	}
	oldID := e.turnID
	e.pendingSoftSteer = nil
	e.Messages = append(e.Messages, req.msg)
	e.turnID = req.newTurnID
	e.stopReason = stopNone
	e.setTurnLabel(req.newTurnID)
	e.mu.Unlock()

	e.logMessage(req.msg)
	e.emit(Event{Kind: "turn_soft_steered", TurnID: oldID, NewTurnID: req.newTurnID,
		SteerText: req.text, Reason: "soft_steered"})
	e.emit(Event{Kind: "turn_start", TurnID: req.newTurnID, Steer: true})
	return true
}

// isSteerStop 判断当前取消是否由插话触发且插话请求仍在等待消费。
func (e *Engine) isSteerStop() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopReason == stopSteer && e.pendingSteer != nil
}

// userGate 是主引擎与子代理共享的"等待用户操作"计数器：任何一层弹确认框/计划审批时
// 递增，插话看到 >0 就转排队（这类阻塞不响应 ctx 取消，强行打断只会卡住状态机）。
type userGate struct{ n atomic.Int32 }

func (g *userGate) begin() {
	if g != nil {
		g.n.Add(1)
	}
}

func (g *userGate) end() {
	if g == nil {
		return
	}
	if g.n.Add(-1) < 0 {
		g.n.Store(0)
	}
}

func (g *userGate) active() bool { return g != nil && g.n.Load() > 0 }

// beginUserGate / endUserGate 标记引擎（或其子代理）正阻塞在等待用户操作的闸门上。
func (e *Engine) beginUserGate() {
	e.userGate.begin()
}

func (e *Engine) endUserGate() {
	e.userGate.end()
}

func (e *Engine) userGateActive() bool {
	return e != nil && e.userGate.active()
}

// confirmGate 是 e.Confirm 的网关包装：等待用户确认期间拒绝即时插话。
func (e *Engine) confirmGate(title, detail string) bool {
	e.beginUserGate()
	defer e.endUserGate()
	if e.Confirm == nil {
		return false
	}
	return e.Confirm(title, detail)
}

// confirmDiffGate 是 e.ConfirmDiff 的网关包装。
func (e *Engine) confirmDiffGate(title, path string, hunks []core.DiffHunk, allowPartial bool) []int {
	e.beginUserGate()
	defer e.endUserGate()
	if e.ConfirmDiff == nil {
		return nil
	}
	return e.ConfirmDiff(title, path, hunks, allowPartial)
}

// planApproveGate 是 e.PlanApprove 的网关包装。
func (e *Engine) planApproveGate(title, plan string, steps int) (decision, modified string) {
	e.beginUserGate()
	defer e.endUserGate()
	if e.PlanApprove == nil {
		return "", ""
	}
	return e.PlanApprove(title, plan, steps)
}

// afterLoop 在 loop 返回后决定收尾还是「插话续跑」。
// 返回新 ctx 且 ok=true 表示旧 turn 已收束、新一轮已在同一 goroutine 内开始。
func (e *Engine) afterLoop(res loopResult) (context.Context, bool) {
	e.mu.Lock()
	req := e.pendingSteer
	oldID := e.turnID
	if req == nil {
		// 不再收插话或改写回复终态，继续拒绝新 Send/Retry，直到日志收尾完成。
		e.finishing = true
		e.mu.Unlock()
		if res.kind == loopEndDone {
			// 先交付已有回答，不让钩子延迟把正常结果送给调用方；回调、钩子
			// 与日志全都结束后才允许下一轮取得所有权。
			e.emit(Event{Kind: "turn_end", TurnID: oldID,
				Text: fmt.Sprintf("%d", res.usage.TotalTokens), Usage: res.usage})
			e.runTurnEndHooks()
			e.scheduleAutoMemory()
		}
		return nil, false
	}
	// 有插话：切到新一轮（turn_id 在 Steer 接受时已预分配）。
	e.pendingSteer = nil
	e.pendingSoftSteer = nil
	e.inToolPhase = false
	e.userStopped = false
	e.turnID = req.newTurnID
	e.stopReason = stopNone
	newCtx, newCancel := context.WithCancel(context.Background())
	e.cancel = newCancel
	e.runCtx = newCtx
	e.setTurnLabel(req.newTurnID)
	e.mu.Unlock()

	switch res.kind {
	case loopEndSteered:
		// 旧 turn 被插话打断：先把截断草稿（服务端权威）写入历史，再写入插话消息。
		partial := clipSteerPartial(res.partial)
		if strings.TrimSpace(partial) != "" {
			am := llm.Message{Role: "assistant", Content: partial, Interrupted: true}
			e.mu.Lock()
			e.Messages = append(e.Messages, am)
			e.mu.Unlock()
			e.logMessage(am)
		}
		e.mu.Lock()
		e.Messages = append(e.Messages, req.msg)
		e.mu.Unlock()
		e.logMessage(req.msg)
		e.emit(Event{Kind: "turn_interrupted", TurnID: oldID, NewTurnID: req.newTurnID,
			Partial: partial, SteerText: req.text, Reason: "steered"})
		e.emit(Event{Kind: "turn_start", TurnID: req.newTurnID, Steer: true})
		return newCtx, true

	case loopEndDone:
		// 竞态：插话到达时旧 turn 其实已经自然完成。旧回答保持完整、
		// 不标记截断；插话作为紧随其后的新一轮继续。
		e.emit(Event{Kind: "turn_end", TurnID: oldID,
			Text: fmt.Sprintf("%d", res.usage.TotalTokens), Usage: res.usage})
		e.runTurnEndHooks()
		e.scheduleAutoMemory()
		e.mu.Lock()
		e.Messages = append(e.Messages, req.msg)
		e.mu.Unlock()
		e.logMessage(req.msg)
		e.emit(Event{Kind: "turn_start", TurnID: req.newTurnID, Steer: true, SteerText: req.text})
		return newCtx, true

	default:
		// 旧 turn 已因停止/出错/预算收束：不补截断草稿，直接开启插话的新一轮。
		e.mu.Lock()
		e.Messages = append(e.Messages, req.msg)
		e.mu.Unlock()
		e.logMessage(req.msg)
		e.emit(Event{Kind: "turn_start", TurnID: req.newTurnID, Steer: true, SteerText: req.text})
		return newCtx, true
	}
}
