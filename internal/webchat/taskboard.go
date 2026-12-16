//go:build windows

package webchat

// taskBoard 把主引擎的任务看板快照转成界面可直接渲染的结构。
// 只读；todo_write / 目标收敛 / 子任务派发在引擎里更新，界面按需拉取。
func (b *Backend) taskBoard() map[string]interface{} {
	if b.eng == nil {
		return map[string]interface{}{
			"todos": []map[string]interface{}{}, "done": 0, "total": 0,
			"running": 0, "phase": "", "goal_run": "", "goal": nil,
		}
	}
	snap := b.eng.Board().Snapshot()
	todos := make([]map[string]interface{}, 0, len(snap.Todos))
	for _, it := range snap.Todos {
		todos = append(todos, map[string]interface{}{"text": it.Text, "status": it.Status})
	}
	var goal interface{}
	if snap.Goal != nil {
		goal = map[string]interface{}{
			"summary":  snap.Goal.Summary(),
			"progress": snap.Goal.Progress(),
			"stop":     snap.Goal.Stop,
		}
	}
	return map[string]interface{}{
		"todos": todos, "done": snap.DoneCount, "total": snap.AllCount,
		"running": snap.Running, "phase": snap.Phase,
		"goal_run": snap.GoalRun, "goal": goal,
	}
}
