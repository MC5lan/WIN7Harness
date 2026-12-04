package agent

import (
	"fmt"
	"os"
	"strings"
)

// RecoverTurnLog 用未完成的 turnlog 重建引擎历史，供 /resume 继续中断的任务。
//
// 恢复的是“工具结果与 assistant 轨迹”，不是状态机本身：模型拿到已完成的
// 工具结果和“结果未知”的占位后，先核对现状再继续，避免重复执行。
func (e *Engine) RecoverTurnLog() (bool, string) {
	if e == nil || e.depth > 0 || e.TurnLogDir == "" {
		return false, "当前环境没有可用的轮次日志目录。"
	}
	e.turnMu.Lock()
	sid := strings.TrimSpace(e.sessionID)
	e.turnMu.Unlock()
	if sid == "" {
		return false, "当前会话没有 ID，无法定位轮次日志。"
	}
	data, err := LoadTurnLog(e.TurnLogDir, sid)
	if err != nil {
		if os.IsNotExist(err) {
			return false, "没有找到上次中断的轮次日志。"
		}
		return false, "读取轮次日志失败：" + err.Error()
	}
	if data.Complete {
		_ = data.Remove()
		return false, "上一轮已经正常收尾，没有需要恢复的内容。"
	}
	hist, ok := BuildResumeHistory(e.History(), data)
	if !ok {
		return false, "轮次日志里没有可回放的消息。"
	}
	e.mu.Lock()
	e.Messages = hist
	e.mu.Unlock()
	phase := data.LastPhase()
	if phase == "" {
		phase = phaseThinking
	}
	tool := strings.TrimSpace(data.LastTool())
	note := fmt.Sprintf("已恢复上次中断的轮次（最后状态：%s，轮次：%d", phase.String(), data.LastRound())
	if tool != "" {
		note += "，最后工具：" + tool
	}
	note += "）。"
	return true, note
}

// PendingTurnLog 判断某会话是否有未收尾的 turnlog，供启动提示使用。
func PendingTurnLog(dir, convID string) (phase string, lastTool string, ok bool) {
	data, err := LoadTurnLog(dir, convID)
	if err != nil || data == nil {
		return "", "", false
	}
	if data.Complete {
		_ = data.Remove()
		return "", "", false
	}
	p := data.LastPhase()
	if p == "" {
		p = phaseThinking
	}
	return p.String(), data.LastTool(), true
}
