//go:build windows

package webchat

import (
	"context"
	"strings"
	"time"

	"win7harness/internal/commands"
	"win7harness/internal/core"
	"win7harness/internal/session"
)

type slashResult struct {
	Handled bool   `json:"handled"`
	Action  string `json:"action,omitempty"`
	Text    string `json:"text,omitempty"`
	Send    string `json:"send,omitempty"`
}

// slashList 给输入框的 "/" 候选面板提供命令清单。
// 内置命令固定在前，自定义命令来自 .harness/commands 与全局目录。
func (b *Backend) slashList() []map[string]interface{} {
	entries := []struct{ name, desc string }{
		{"/help", "显示可用命令"}, {"/new", "新建会话"}, {"/settings", "设置"},
		{"/model", "模型与上下文"}, {"/dir", "工作目录"}, {"/workspace", "工作区"},
		{"/doctor", "自检与诊断"}, {"/selftest", "自检"}, {"/diagnostics", "诊断"},
		{"/update", "检查更新"}, {"/status", "状态与用量"}, {"/usage", "用量"},
		{"/cost", "成本"}, {"/context", "上下文设置"}, {"/perm", "权限设置"},
		{"/remote", "远程指挥台"}, {"/browser", "浏览器自动化"}, {"/theme", "主题（/theme 打开外观，/theme <描述> 由 AI 生成）"}, {"/compare", "并列比较"},
		{"/export", "导出会话"}, {"/resume", "恢复中断任务"},
		{"/undo", "撤销当前会话最近一次文件改动"},
		{"/compact", "压缩早期对话为摘要，释放上下文"},
		{"/plan", "进入/退出只读计划模式（/plan off 退出）"},
		{"/goal", "启动目标收敛循环（/goal <目标>；不带参数回看上次结果）"},
		{"/memory", "管理跨会话长期记忆"}, {"/remember", "记住一条用户级长期记忆"},
	}
	out := make([]map[string]interface{}, 0, len(entries)+8)
	for _, e := range entries {
		out = append(out, map[string]interface{}{"name": e.name, "desc": e.desc, "scope": "builtin"})
	}
	for _, c := range commands.Scan(b.workDir) {
		out = append(out, map[string]interface{}{
			"name": "/" + c.Name, "desc": c.Desc, "scope": c.Scope,
		})
	}
	return out
}

const slashHelp = `可用命令：
/help · /new · /settings · /model · /dir · /workspace
/doctor · /selftest · /diagnostics · /update · /status · /usage · /cost
/context · /perm · /remote · /browser · /theme [描述] · /compare · /export · /resume
/undo · /compact · /plan [off] · /goal <目标>
/memory（管理长期记忆） · /remember <内容>（记住用户级长期记忆）
也可以直接输入 /自定义命令（来自 .harness/commands 或全局 commands 目录）。`

// slash keeps the most-used local commands out of the model request and
// routes them to the matching WebView2 page. Custom Markdown commands are
// expanded and sent as normal prompts.
func (b *Backend) slash(text string) slashResult {
	trimmed := strings.TrimSpace(text)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return slashResult{}
	}
	cmd := strings.ToLower(fields[0])
	// 容忍手输/粘贴的重复前导斜杠（"//help" 按 "/help" 处理）。
	for strings.HasPrefix(cmd, "//") {
		cmd = cmd[1:]
	}
	rest := strings.TrimSpace(trimmed[len(fields[0]):])

	switch cmd {
	case "/help", "/?", "/h":
		return slashResult{Handled: true, Text: slashHelp}
	case "/new", "/clear":
		return slashResult{Handled: true, Action: "new"}
	case "/settings", "/config":
		return slashResult{Handled: true, Action: "settings:model"}
	case "/model":
		return slashResult{Handled: true, Action: "settings:model"}
	case "/dir", "/workdir", "/workspace":
		return slashResult{Handled: true, Action: "settings:workspace"}
	case "/doctor", "/diagnostics", "/selftest", "/e2e":
		return slashResult{Handled: true, Action: "settings:diagnostics"}
	case "/update", "/crash":
		return slashResult{Handled: true, Action: "settings:notices"}
	case "/status", "/usage", "/cost":
		return slashResult{Handled: true, Action: "settings:usage"}
	case "/context":
		return slashResult{Handled: true, Action: "settings:model"}
	case "/perm", "/permissions", "/policy":
		return slashResult{Handled: true, Action: "settings:perm"}
	case "/remote", "/phone":
		return slashResult{Handled: true, Action: "settings:remote"}
	case "/browser":
		return slashResult{Handled: true, Action: "settings:browser"}
	case "/font":
		return slashResult{Handled: true, Action: "settings:look"}
	case "/theme":
		desc := strings.TrimSpace(rest)
		if desc == "" {
			return slashResult{Handled: true, Action: "settings:look"}
		}
		if b.eng == nil {
			return slashResult{Handled: true, Text: "模型尚未配置，无法由 AI 生成主题；可输入 /theme 打开外观设置手动调整。"}
		}
		return slashResult{Handled: true, Send: "请使用内置的 theme 技能（theme_list / theme_save），为 WIN7Harness 设计并保存一套符合以下描述的声明式 JSON 界面主题：\n" +
			desc + "\n\n要求：\n" +
			"1. 若当前工具列表没有 theme_list / theme_save，先调用 tool_load 加载它们。\n" +
			"2. 只使用纯 CSS 颜色令牌（无壁纸、无动画、无透明度叠层），兼容 Windows 7 与 WebView2 109。\n" +
			"3. 填写合规的 id、name、description、base（light/dark/hc）、核心三色 bg/panel/accent（#RRGGBB），按需补充白名单 tokens，确保文字对比度符合 WCAG AA。\n" +
			"4. 调用 theme_save 保存完成后，简要说明配色并提示我前往「设置 → 外观与交互」（或输入 /theme）点击「应用」。"}
	case "/compare":
		return slashResult{Handled: true, Action: "settings:compare"}
	case "/memory", "/memories":
		return slashResult{Handled: true, Action: "settings:memory"}
	case "/remember":
		text := strings.TrimSpace(rest)
		if text == "" {
			return slashResult{Handled: true, Text: "用法：/remember <要长期记住的内容>"}
		}
		if n := len([]rune(text)); n > 400 {
			return slashResult{Handled: true, Text: "单条记忆请控制在 400 字以内（当前 " + itoa(n) + " 字）"}
		}
		for _, e := range core.LoadUserMemory() {
			if strings.TrimSpace(e.Text) == text {
				return slashResult{Handled: true, Text: "用户级长期记忆里已有相同内容：" + text}
			}
		}
		if _, err := core.AppendUserMemory("note", text); err != nil {
			return slashResult{Handled: true, Text: "保存失败：" + err.Error()}
		}
		return slashResult{Handled: true, Text: "已写入用户级长期记忆（跨会话/跨工作区共享）：" + text}
	case "/resume":
		if b.eng == nil {
			return slashResult{Handled: true, Text: "模型尚未配置，无法恢复任务。"}
		}
		ok, note := b.eng.RecoverTurnLog()
		if !ok {
			return slashResult{Handled: true, Text: note}
		}
		return slashResult{Handled: true, Send: "继续上次中断的任务。\n" + note +
			"\n请先核对当前代码与文件的真实状态，确认哪些已经完成、哪些还差，再从中断处继续；" +
			"已完成的工具结果直接复用，结果未知的工具不要假定它已执行或未执行。"}
	case "/export":
		rec := b.activeSession()
		if rec == nil {
			return slashResult{Handled: true, Text: "当前没有会话可导出。"}
		}
		path, err := b.exportSession(rec.ID)
		if err != nil {
			return slashResult{Handled: true, Text: "导出失败：" + err.Error()}
		}
		return slashResult{Handled: true, Text: "已导出：" + path}
	case "/undo":
		rec := b.activeSession()
		if rec == nil {
			return slashResult{Handled: true, Text: "当前没有会话可撤销。"}
		}
		if b.eng != nil && b.eng.Running() {
			return slashResult{Handled: true, Text: "正在生成，先停止当前任务再撤销文件改动。"}
		}
		b.runGate.Lock()
		defer b.runGate.Unlock()
		// 快照按会话隔离；显式绑定当前会话，避免多会话并行时撤销到别的会话。
		session.SetCurrentConv(rec.ID)
		res, err := session.RestoreSnapshotByID("")
		if err != nil {
			return slashResult{Handled: true, Text: "撤销失败：" + err.Error()}
		}
		if res.Existed {
			return slashResult{Handled: true, Text: "已撤销最近一次文件改动，恢复到修改前版本：" + res.Path}
		}
		return slashResult{Handled: true, Text: "已撤销最近一次新建文件（已删除）：" + res.Path}
	case "/compact":
		if b.eng == nil {
			return slashResult{Handled: true, Text: "模型尚未配置，无法压缩上下文。"}
		}
		if b.eng.Running() {
			return slashResult{Handled: true, Text: "正在生成，先停止当前任务再压缩上下文。"}
		}
		b.runGate.Lock()
		defer b.runGate.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		msg, err := b.eng.Compact(ctx)
		if err != nil {
			return slashResult{Handled: true, Text: "压缩失败：" + err.Error()}
		}
		if !strings.Contains(msg, "无需压缩") {
			if serr := b.saveCurrent(); serr != nil {
				msg += "（保存失败：" + serr.Error() + "）"
			}
		}
		return slashResult{Handled: true, Text: msg}
	case "/plan":
		if b.cfg == nil {
			return slashResult{Handled: true, Text: "配置未加载，无法切换计划模式。"}
		}
		if b.eng != nil && b.eng.Running() {
			return slashResult{Handled: true, Text: "正在生成，先停止当前任务再切换计划模式。"}
		}
		target := "plan"
		switch strings.ToLower(strings.TrimSpace(rest)) {
		case "on", "enter":
			target = "plan"
		case "off", "exit", "ask":
			target = "ask"
		default:
			if strings.EqualFold(strings.TrimSpace(b.cfg.PermMode), "plan") {
				target = "ask"
			}
		}
		if _, err := b.setPermMode(target); err != nil {
			return slashResult{Handled: true, Text: "切换计划模式失败：" + err.Error()}
		}
		if target == "plan" {
			return slashResult{Handled: true, Action: "perm:plan",
				Text: "已进入只读计划模式：只允许读取、检索、诊断等只读工具，写文件与执行命令会被拒绝；请先给出方案，确认后用 /plan 退出。"}
		}
		return slashResult{Handled: true, Action: "perm:ask",
			Text: "已退出计划模式，当前权限模式：每次确认。"}
	case "/goal":
		if b.eng == nil {
			return slashResult{Handled: true, Text: "模型尚未配置，无法执行目标收敛。"}
		}
		goal := strings.TrimSpace(rest)
		if goal == "" {
			rep := b.eng.LastGoal()
			if rep == nil {
				return slashResult{Handled: true, Text: "还没有目标收敛记录。用法：/goal <目标>"}
			}
			return slashResult{Handled: true, Text: "最近一次目标收敛：" + rep.Summary()}
		}
		if b.eng.Running() {
			return slashResult{Handled: true, Text: "已有任务正在运行，先停止或等待完成再启动目标收敛。"}
		}
		b.runGate.Lock()
		ok := b.eng.RunGoalAsync(goal)
		b.runGate.Unlock()
		if !ok {
			return slashResult{Handled: true, Text: "目标收敛未能启动：已有任务在运行。"}
		}
		return slashResult{Handled: true, Action: "goal",
			Text: "已启动目标收敛：" + goal + "\n拆解 → 逐步执行 → 整体验证在后台进行，可随时点停止；输入 /goal 可回看最近结果。"}
	}

	if c, ok := commands.Find(b.workDir, cmd); ok {
		return slashResult{Handled: true, Send: c.Expand(rest)}
	}
	return slashResult{Handled: true, Text: "未支持的斜杠命令；输入 /help 查看当前可用命令。"}
}
