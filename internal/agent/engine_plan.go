package agent

import (
	"fmt"
	"strings"
	"win7harness/internal/llm"
	"win7harness/internal/policy"
)

// planApproval 处理计划模式的方案审批闸门。
// 返回 true 表示已把用户反馈写回历史，主循环应继续下一轮。
func (e *Engine) planApproval(content string) bool {
	if !e.PlanMode {
		return false
	}
	txt := strings.TrimSpace(content)
	if !looksLikePlan(txt) {
		return false
	}
	title, steps := planTitle(txt), planStepCount(txt)
	e.emit(Event{Kind: "plan", Text: txt, Name: title, Args: fmt.Sprintf("%d", steps)})
	if e.PlanApprove == nil {
		return false
	}

	decision, modified := e.planApproveGate(title, txt, steps)
	var feedback string
	switch decision {
	case "approve":
		// 退出只读：清 PlanMode，同时恢复进入时的 PermPlan 策略。
		e.PlanMode = false
		if e.Policy != nil && e.Policy.Mode == policy.PermPlan {
			e.Policy.Mode = policy.PermAsk
		}
		feedback = "用户已批准该方案，请立即开始实施。\n\n方案原文：\n" + txt
	case "modify":
		feedback = "用户修改了方案，请按下面的新方案重新给出最终步骤并等待确认：\n" + modified
	default:
		feedback = "用户拒绝了该方案。请先说明拒绝原因或给出另一套方案，不要直接开始写文件。"
	}
	m := llm.Message{Role: "user", Content: feedback}
	e.mu.Lock()
	e.Messages = append(e.Messages, m)
	e.mu.Unlock()
	e.logMessage(m)
	return true
}
