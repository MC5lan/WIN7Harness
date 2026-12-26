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
	e.mu.Lock()
	hist := make([]llm.Message, len(e.Messages))
	copy(hist, e.Messages)
	n := len(hist)
	e.mu.Unlock()
	raw := estimateMessagesTokens(trimOldToolImages(hist))
	if n < 2 {
		return false
	}
	if retry := e.turnState.compactRetry(); !retry.IsZero() && time.Now().Before(retry) {
		return false
	}
	if n < compactMin {
		// compactIfNeeded 对短历史只会尝试就地压缩超长工具结果；
		// 普通短历史若因固定提示超半窗而返回 true，会在状态机里反复空转。
		return false
	}
	if e.calibratedTokens(raw) < e.contextTokenLimit() {
		plan := e.buildPromptPlan()
		base, budget := e.contextTokenBudget(plan, e.ToolDefsTokens())
		if base > e.contextWindow()-512 {
			return false
		}
		return e.calibratedTokens(raw)+base >= budget
	}
	return true
}
