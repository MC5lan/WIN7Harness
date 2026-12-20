package agent

import (
	"context"
	"fmt"
)

// enforceRoundLimit 检查本轮是否还能继续。
//
// P1 起不再弹窗询问“是否翻倍”：上限本身由 roundLimit() 按 token 预算
// 动态计算，撞顶就停，结果都保留，用户发“继续”即可开始新一轮。
func (e *Engine) enforceRoundLimit(round int) bool {
	limit := e.roundLimit()
	if limit <= 0 || round < limit {
		if limit >= 20 && round == limit/2 {
			e.emit(Event{Kind: "notice", Text: fmt.Sprintf("本次任务已连续执行 %d/%d 轮工具调用，如已偏离预期可随时点停止。", round, limit)})
		}
		return true
	}
	e.emit(Event{Kind: "budget", Text: fmt.Sprintf("已暂停：本次请求达到轮次/预算上限（%d 轮）。结果都保留，发「继续」可开始新一轮。", limit)})
	e.emit(Event{Kind: "error", Err: true,
		Text: fmt.Sprintf("已暂停：本次请求执行到第 %d 轮，达到当前预算允许的上限（%d 轮）。结果都还在，发一句「继续」就能接着做；也可以在设置里调整预算或轮数上限。", round, limit)})
	return false
}

// preflightTurn 在每轮模型调用前做取消与预算检查。
// 自动压缩已移到显式的 phaseCompact 状态，便于把“要压缩”写进 turnlog。
func (e *Engine) preflightTurn(ctx context.Context, round int) bool {
	e.turnState.setRound(round + 1)
	if ctx.Err() != nil {
		// 插话取消由 runAsync 发 turn_interrupted/turn_start，不发“已停止”。
		if !e.isSteerStop() {
			e.emit(Event{Kind: "status", Text: "已停止"})
		}
		return false
	}
	// 预算护栏：每轮调用模型前检查，超限即停，不再产生费用。
	if stop, note := e.CheckBudget(); stop {
		e.emit(Event{Kind: "budget", Text: note})
		// 终止事件：WebView/CLI 靠它解除“生成中”状态。
		e.emit(Event{Kind: "status", Text: "已停止（预算超限）"})
		return false
	} else if note != "" {
		e.emit(Event{Kind: "notice", Text: note})
	}
	return true
}
