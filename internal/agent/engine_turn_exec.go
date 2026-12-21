package agent

import (
	"context"
	"fmt"
	"strings"

	"win7harness/internal/llm"
)

// appendAssistant 把一条 assistant 消息写回历史并记录轮次日志。
func (e *Engine) appendAssistant(content, reasoning string, calls []pendingCall) {
	m := llm.Message{Role: "assistant", Content: content, Reasoning: reasoning}
	for _, c := range calls {
		m.ToolCalls = append(m.ToolCalls, llm.ToolCall{
			ID:   c.id,
			Type: "function",
			Function: llm.FunctionCall{
				Name:      c.name,
				Arguments: c.args,
			},
			ThoughtSignature: c.signature,
		})
	}
	e.mu.Lock()
	e.Messages = append(e.Messages, m)
	e.mu.Unlock()
	e.logAssistant(m)
}

// handleModelError 处理模型调用错误：保留已生成正文、计入 token、发出错误事件。
func (e *Engine) handleModelError(ctx context.Context, turn modelTurn) {
	// 出错的那次调用也产生了真实 token（尤其 reasoning-only 会烧掉一整轮推理预算）。
	if turn.usage.PromptTokens > 0 || turn.usage.CompletionTokens > 0 {
		e.addUsage(turn.usage)
	}
	if ctx.Err() != nil {
		e.emit(Event{Kind: "status", Text: "已停止"})
		return
	}
	msg := friendlyErr(turn.err)
	if e.hasImagesInContext() {
		msg += visionHint(turn.err)
	}
	e.emit(Event{Kind: "error", Text: msg, Err: true})
	// 保留已生成正文，避免用户丢失；reasoning-only 不写回历史。
	if turn.content != "" {
		e.appendAssistant(turn.content, "", nil)
	}
}

// handleLengthFinish 处理 finish_reason=length/max_tokens：丢弃可能残缺的工具调用。
func (e *Engine) handleLengthFinish(turn modelTurn) {
	e.addUsage(turn.usage)
	if turn.content != "" {
		e.appendAssistant(turn.content, turn.reasoning, nil)
	}
	reason := strings.TrimSpace(turn.finishReason)
	if reason == "" {
		reason = "length"
	}
	msg := fmt.Sprintf("模型输出被截断（finish_reason=%s），本轮工具调用已丢弃，未写入任何文件。请调大“最大输出 token”、缩小改动范围，或让模型分多次修改后重试。", reason)
	if len(turn.calls) > 0 {
		msg = fmt.Sprintf("模型输出被截断（finish_reason=%s），已丢弃 %d 个可能不完整的工具调用，未写入任何文件。请调大“最大输出 token”或缩小改动范围后重试。", reason, len(turn.calls))
	}
	e.emit(Event{Kind: "error", Text: msg, Err: true})
}

// finishTurn 处理"模型不再调用工具"的收尾：自动验证、计划审批。
// 返回 continueLoop=true 表示已把反馈写回历史，应继续下一轮；
// ended=true 表示本轮正常完成（turn_end 由 runAsync 在确认没有插话竞态后发出，
// 避免刚发出 turn_end 就收到插话造成事件顺序错乱）。
func (e *Engine) finishTurn(ctx context.Context, turn modelTurn, verifyTries *int) (continueLoop, ended bool, endUsage llm.Usage) {
	if ctx.Err() != nil {
		return false, false, llm.Usage{}
	}
	if report, ran := e.autoVerify(ctx, verifyTries); ran && report != "" {
		if ctx.Err() != nil {
			// 自动验证途中被停止/插话：不再把验证报告写回上下文。
			return false, false, llm.Usage{}
		}
		m := llm.Message{Role: "user", Content: report}
		e.mu.Lock()
		e.Messages = append(e.Messages, m)
		e.mu.Unlock()
		e.logMessage(m)
		return true, false, llm.Usage{}
	}
	if ctx.Err() != nil {
		return false, false, llm.Usage{}
	}
	if e.planApproval(turn.content) {
		return true, false, llm.Usage{}
	}
	// 正常完成的 turn_end / runTurnEndHooks / scheduleAutoMemory 由 runAsync 的
	// afterLoop 在确认没有插话竞态后统一发出，避免先发 turn_end 再收到插话。
	return false, true, turn.usage
}

// 跳过未执行工具时回填给模型的占位文本：必须区分「插话打断」「工具期软转向」
// 和「用户主动停止」，同时保证 assistant(tool_calls) 与 tool 消息严格闭合。
const (
	toolSkipBySteer     = "（因用户插话跳过未执行的工具调用）"
	toolSkipBySoftSteer = "（因用户中途插话，跳过后续未执行工具）"
	toolSkipByStop      = "错误：任务已停止，未执行"
)

// toolSkipText 返回当前取消原因对应的跳过文案。
func (e *Engine) toolSkipText() string {
	if e.isSteerStop() || e.hasSoftSteer() {
		return toolSkipBySteer
	}
	return toolSkipByStop
}

// appendToolMessage 追加一条 tool 结果消息并写入轮次日志。
func (e *Engine) appendToolMessage(c pendingCall, out string) {
	e.mu.Lock()
	e.Messages = append(e.Messages, llm.Message{
		Role:       "tool",
		ToolCallID: c.id,
		Name:       c.name,
		Content:    out,
	})
	e.mu.Unlock()
	e.logToolResult(c.id, c.name, out, strings.HasPrefix(out, "错误："))
}

// executeToolRound 执行一批工具调用，并按原始顺序回填 tool 消息。
func (e *Engine) executeToolRound(ctx context.Context, calls []pendingCall) {
	if len(calls) == 0 {
		return
	}
	if ctx.Err() != nil {
		// 批次尚未开始就已被取消（插话/用户停止）：跳过全部工具，不发 tool_start，
		// 但仍为每个 tool_call 补齐 tool 消息，保证协议闭合。
		skip := e.toolSkipText()
		for _, c := range calls {
			e.logToolCall(c.id, c.name, c.args)
			e.appendToolMessage(c, skip)
		}
		return
	}
	for _, c := range calls {
		e.logToolCall(c.id, c.name, c.args)
		e.emit(Event{Kind: "tool_start", ID: c.id, Name: c.name, Args: c.args})
	}
	outs, details, durs := e.execBatch(ctx, calls)
	for i, c := range calls {
		out := outs[i]
		e.emit(Event{Kind: "tool_end", ID: c.id, Name: c.name, Text: out,
			Err: strings.HasPrefix(out, "错误："), Dur: durs[i], Detail: details[i]})
		e.appendToolMessage(c, out)
	}
	e.flushPendingImages()
}
