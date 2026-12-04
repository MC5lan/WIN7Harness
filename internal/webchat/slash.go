//go:build windows

package webchat

import (
	"strings"

	"win7harness/internal/commands"
)

type slashResult struct {
	Handled bool   `json:"handled"`
	Action  string `json:"action,omitempty"`
	Text    string `json:"text,omitempty"`
	Send    string `json:"send,omitempty"`
}

const slashHelp = `可用命令：
/help · /new · /settings · /model · /dir · /workspace
/doctor · /selftest · /diagnostics · /update · /status · /usage · /cost
/context · /perm · /remote · /theme · /compare · /export · /resume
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
	case "/theme", "/font":
		return slashResult{Handled: true, Action: "settings:look"}
	case "/compare":
		return slashResult{Handled: true, Action: "settings:compare"}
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
