package agent

import (
	"context"
	"fmt"
)

// enforceRoundLimit 处理单次请求的工具轮数上限：到点先问用户是否翻倍，
// 用户拒绝或没有确认通道时才停止。
func (e *Engine) enforceRoundLimit(round int, limit *int) bool {
	if *limit <= 0 || round < *limit {
		return true
	}
	note := fmt.Sprintf("已连续执行 %d 轮工具调用，达到上限。", round)
	if e.Confirm != nil && e.Confirm("继续执行？", note+"\n\n继续会消耗更多 token；也可以先停下看结果。") {
		*limit += *limit
		e.emit(Event{Kind: "notice", Text: fmt.Sprintf("%s已延长到 %d 轮。", note, *limit)})
		return true
	}
	e.emit(Event{Kind: "error", Err: true,
		Text: fmt.Sprintf("已暂停：本次请求执行了 %d 轮工具调用，达到上限（%d 轮）。"+
			"结果都还在，发一句「继续」就能接着做；也可以在设置里把上限调大。", round, e.roundLimit())})
	return false
}

// preflightTurn 在每轮模型调用前做取消、预算与自动压缩检查。
// 返回 false 表示本轮应停止。
func (e *Engine) preflightTurn(ctx context.Context, round int) bool {
	e.turnState.setRound(round + 1)
	if ctx.Err() != nil {
		e.emit(Event{Kind: "status", Text: "已停止"})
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
	// 自动压缩：接近上下文水线就先压缩早期对话。
	if e.compactIfNeeded(ctx) {
		e.emit(Event{Kind: "notice", Text: "上下文已自动压缩（早期对话转摘要），token 用量已重置。"})
	}
	return true
}
