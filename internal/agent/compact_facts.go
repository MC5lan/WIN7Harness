package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"win7harness/internal/llm"
	"win7harness/internal/tools"
)

// 压缩时的确定性事实提取：模型摘要可能漂移，但文件路径、命令、失败原因、
// 待办清单可以从结构化消息里直接抽出来。把这些事实与模型摘要一起保留，
// 比“让模型记得自己改过哪些文件”可靠得多。
type compactionFacts struct {
	Goals    []string
	Files    []string
	Commands []string
	Failures []string
	Todos    []string
}

func appendUnique(list []string, seen map[string]bool, s string, limit int) []string {
	s = strings.TrimSpace(s)
	if s == "" || seen[s] || len(list) >= limit {
		return list
	}
	seen[s] = true
	return append(list, s)
}

func parseArgsMap(raw string) map[string]interface{} {
	var m map[string]interface{}
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

func collectCompactionFacts(msgs []llm.Message) compactionFacts {
	var f compactionFacts
	goalSeen := map[string]bool{}
	fileSeen := map[string]bool{}
	cmdSeen := map[string]bool{}
	failSeen := map[string]bool{}
	var latestTodos []string

	for _, m := range msgs {
		switch m.Role {
		case "user":
			f.Goals = appendUnique(f.Goals, goalSeen, firstLine(m.Content, 180), 4)
		case "assistant":
			for _, tc := range m.ToolCalls {
				args := parseArgsMap(tc.Function.Arguments)
				switch tc.Function.Name {
				case "write_file", "edit_file", "delete_path", "move_path":
					if p, _ := args["path"].(string); p != "" {
						f.Files = appendUnique(f.Files, fileSeen, p, 16)
					}
				case "apply_patch":
					if patch, _ := args["patch"].(string); patch != "" {
						for _, p := range tools.PatchPaths(patch) {
							f.Files = appendUnique(f.Files, fileSeen, p, 16)
						}
					}
				case "run_command":
					if cmd, _ := args["command"].(string); cmd != "" {
						f.Commands = appendUnique(f.Commands, cmdSeen, firstLine(cmd, 180), 10)
					}
				case "run_tests":
					label := "run_tests"
					if fw, _ := args["framework"].(string); fw != "" {
						label += " " + fw
					}
					if cwd, _ := args["cwd"].(string); cwd != "" {
						label += " (cwd=" + cwd + ")"
					}
					f.Commands = appendUnique(f.Commands, cmdSeen, label, 10)
				case "todo_write":
					if items, ok := args["items"].([]interface{}); ok {
						latestTodos = latestTodos[:0]
						for _, it := range items {
							obj, _ := it.(map[string]interface{})
							text, _ := obj["text"].(string)
							status, _ := obj["status"].(string)
							if strings.TrimSpace(text) != "" {
								latestTodos = append(latestTodos, "["+status+"] "+firstLine(text, 160))
							}
						}
					}
				}
			}
		case "tool":
			txt := strings.TrimSpace(m.Content)
			if strings.HasPrefix(txt, "错误：") || strings.HasPrefix(txt, "错误:") {
				f.Failures = appendUnique(f.Failures, failSeen, firstLine(txt, 180), 8)
			}
		}
	}
	// 最新待办优先；只保留最后 12 条，避免摘要本身膨胀。
	if len(latestTodos) > 12 {
		latestTodos = latestTodos[len(latestTodos)-12:]
	}
	f.Todos = latestTodos
	return f
}

// Render 只输出非空小节；没有事实时返回空串。
func (f compactionFacts) Render() string {
	var b strings.Builder
	section := func(title string, list []string) {
		if len(list) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("### " + title + "\n")
		for _, s := range list {
			b.WriteString("- " + s + "\n")
		}
	}
	section("用户目标与约束", f.Goals)
	section("已涉及的文件", f.Files)
	section("已执行/尝试的命令", f.Commands)
	section("失败与未解决", f.Failures)
	section("当前待办", f.Todos)
	return strings.TrimSpace(b.String())
}

func compactionFactsBlock(msgs []llm.Message) string {
	return collectCompactionFacts(msgs).Render()
}

// 给测试与日志用的短摘要。
func (f compactionFacts) String() string {
	return fmt.Sprintf("goals=%d files=%d commands=%d failures=%d todos=%d",
		len(f.Goals), len(f.Files), len(f.Commands), len(f.Failures), len(f.Todos))
}
