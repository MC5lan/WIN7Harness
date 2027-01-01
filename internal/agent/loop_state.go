package agent

import (
	"time"

	"win7harness/internal/llm"
)

// loopPhase 是 Agent 主循环的显式状态。
//
// 以前 loop 是一个 for 循环，thinking/tool/await/compact 都靠代码位置隐式表达；
// 崩溃后只能从 turnlog 里猜“最后一次在干什么”。现在每次状态迁移都写一条
// phase 事件，恢复时可以直接告诉用户和模型停在哪一步。
type loopPhase string

const (
	// phaseThinking：构造上下文并调用模型。
	phaseThinking loopPhase = "thinking"
	// phaseTool：执行模型返回的一批工具调用。
	phaseTool loopPhase = "tool"
	// phaseAwait：等待自动验证或计划审批的结果。
	phaseAwait loopPhase = "await"
	// phaseCompact：上下文接近预算，先压缩早期对话。
	phaseCompact loopPhase = "compact"
	// phaseDone：本轮正常结束/停止。
	phaseDone loopPhase = "done"
)

func (p loopPhase) String() string {
	if p == "" {
		return string(phaseThinking)
	}
	return string(p)
}

// compactNeeded 只做判定，不执行压缩；真正的压缩放在 phaseCompact 状态里。
// 这样状态机可以先把“要压缩”记录到 turnlog，再做耗时操作。
func (e *Engine) compactNeeded() bool {
	need, _ := e.compactNeededWithPlan()
	return need
}

// compactNeededWithPlan 在判定是否需要压缩的同时，如已构造了只读 PromptPlan 则一并返回，
// 供同轮 buildContextWithPlan 复用，避免每轮两次读盘/组装系统提示。
func (e *Engine) compactNeededWithPlan() (bool, *PromptPlan) {
	e.mu.Lock()
	hist := make([]llm.Message, len(e.Messages))
	copy(hist, e.Messages)
	n := len(hist)
	e.mu.Unlock()
	if n < 2 {
		return false, nil
	}
	if retry := e.turnState.compactRetry(); !retry.IsZero() && time.Now().Before(retry) {
		return false, nil
	}
	raw := estimateMessagesTokens(trimOldToolImages(hist))
	overLimit := e.calibratedTokens(raw) >= e.contextTokenLimit()
	if n < compactMin {
		// 短历史不做摘要压缩；仅当历史本身超预算且存在可原地裁剪的超大工具输出时才进入 phaseCompact，
		// 避免普通短历史反复空转，同时确保单条超大工具输出能被及时裁剪。
		return overLimit && hasLargeToolMessages(hist), nil
	}
	if overLimit {
		return true, nil
	}
	plan := e.computePromptPlan(false)
	base, budget := e.contextTokenBudget(plan, e.ToolDefsTokens())
	if base > e.contextWindow()-512 {
		return false, &plan
	}
	if e.calibratedTokens(raw)+base >= budget {
		return true, nil
	}
	return false, &plan
}
