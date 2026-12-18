//go:build windows

package webchat

import (
	"strings"

	"win7harness/internal/commands"
	"win7harness/internal/core"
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
		{"/remote", "远程指挥台"}, {"/browser", "浏览器自动化"}, {"/theme", "主题"}, {"/compare", "并列比较"},
		{"/export", "导出会话"}, {"/resume", "恢复中断任务"},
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
/context · /perm · /remote · /browser · /theme · /compare · /export · /resume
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
	case "/theme", "/font":
		return slashResult{Handled: true, Action: "settings:look"}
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
	}

	if c, ok := commands.Find(b.workDir, cmd); ok {
		return slashResult{Handled: true, Send: c.Expand(rest)}
	}
	return slashResult{Handled: true, Text: "未支持的斜杠命令；输入 /help 查看当前可用命令。"}
}
