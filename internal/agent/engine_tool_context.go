package agent

import (
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/policy"
	"win7harness/internal/tools"
)

// authorizeToolCall 执行权限策略：deny/ask/allow 与高危风险判定。
// 返回 preApproved 或可直接回灌的错误文本。调用方已完成工具存在性、
// 参数解析与子代理白名单检查。
func (e *Engine) authorizeToolCall(name string, args map[string]interface{}) (preApproved bool, errOut string) {
	if e.Policy == nil {
		return false, ""
	}
	needsApproval := tools.NeedsApproval(name, args)
	risk := permRisk(name, args)

	var dec policy.PermDecision
	if name == "apply_patch" {
		// 补丁可能同时修改多个文件：逐一校验每个归一化路径，避免第 2+ 个文件绕过 deny/ask 或目录白名单。
		paths := patchPaths(args)
		if len(paths) == 0 {
			dec = e.Policy.Decide(name, "", needsApproval, risk, e.WorkDir)
		} else {
			dec = policy.PermDecision{Kind: "allow"}
			for _, p := range paths {
				target := core.ResolvePath(e.WorkDir, p)
				d := e.Policy.Decide(name, target, needsApproval, risk, e.WorkDir)
				if d.Kind == "deny" {
					dec = d
					break
				}
				if d.Kind == "ask" && dec.Kind != "ask" {
					dec = d
				}
			}
		}
	} else {
		dec = e.Policy.Decide(name, permTarget(name, args, e.WorkDir), needsApproval, risk, e.WorkDir)
	}
	switch dec.Kind {
	case "allow":
		// 策略已批准，工具内部（如 run_command 风险分级）不再二次确认。
		return true, ""
	case "deny":
		return false, "错误：权限策略拒绝执行 " + name + "（" + dec.Reason + "）。需要放行请让用户用 /perm 调整规则。"
	case "ask":
		if e.Confirm == nil {
			return false, "错误：" + name + " 需要用户授权，但当前没有可用的确认通道，已拒绝。"
		}
		if !e.confirmGate(permBanner("需要授权："+name, dec.Reason), permDetail(name, args)) {
			return false, "错误：用户拒绝了 " + name + " 的这次调用。不要再重复尝试，改走别的方案或询问用户。"
		}
		return true, ""
	}
	return false, ""
}

// toolContext 构造一次工具调用的 Context，包含取消信号、审批回调、
// 子任务/技能/读取追踪等依赖。execToolRaw 只负责执行与结果处理。
func (e *Engine) toolContext(preApproved bool) *tools.Context {
	ctx := &tools.Context{
		PreApproved: preApproved,
		SessionID:   e.SessionID(),
		// Ctx 必须注入当前引擎循环的取消上下文：Stop 才能杀整棵进程树。
		Ctx:     e.parentCtx(),
		Agents:  core.LoadAgentDefsCached(e.WorkDir),
		WorkDir: e.WorkDir,
		Confirm: func(title, detail string) bool {
			if e.Confirm == nil {
				return false
			}
			return e.confirmGate(title, detail)
		},
		ConfirmDiff: func(title, path string, hunks []core.DiffHunk, allowPartial bool) []int {
			if e.ConfirmDiff == nil {
				// 未注入富差分 UI 时退化为旧的纯文本确认。
				if e.Confirm == nil {
					return nil
				}
				var body strings.Builder
				body.WriteString(core.UnifiedDiff("", "", path, 3))
				for _, h := range hunks {
					for _, l := range h.Lines {
						body.WriteByte(l.Prefix)
						body.WriteString(l.Text)
						body.WriteByte('\n')
					}
				}
				if e.confirmGate(title, body.String()) {
					all := make([]int, len(hunks))
					for i := range all {
						all[i] = i
					}
					return all
				}
				return nil
			}
			return e.confirmDiffGate(title, path, hunks, allowPartial)
		},
		Progress: func(s string) {
			e.emit(Event{Kind: "status", Text: s})
		},
		MaxSubTasks:     e.MaxSubTasks,
		HistoryDir:      core.SessionsDir(),
		SubTaskMaxChars: e.SubTaskMaxChars,
		SkillLoaded:     e.SkillLoaded,
		MarkSkillLoaded: e.MarkSkillLoaded,
		LoadTool:        e.LoadTool,
		Reads:           e.reads,
		SandboxMode:     e.SandboxMode,
	}
	if e.depth == 0 {
		ctx.Spawn = e.spawnSub
		ctx.SpawnNamed = e.spawnSubWithDef
		ctx.SpawnBatch = e.SpawnBatch
	}
	return ctx
}
