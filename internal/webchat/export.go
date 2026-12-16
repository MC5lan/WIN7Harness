//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"win7harness/internal/llm"
	"win7harness/internal/win32"
)

func sessionExportName(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "session"
	}
	bad := `<>:"/\|?*`
	var b strings.Builder
	for _, r := range title {
		if r < 32 || strings.ContainsRune(bad, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	r := []rune(out)
	if len(r) > 48 {
		out = string(r[:48])
	}
	if out == "" {
		out = "session"
	}
	return out
}

func sessionMarkdown(rec *sessionRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(rec.Title))
	fmt.Fprintf(&b, "- 会话 ID：`%s`\n", rec.ID)
	fmt.Fprintf(&b, "- 导出时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 消息数：%d\n\n", len(rec.Messages))

	results := map[string]string{}
	for _, m := range rec.Messages {
		if m.Role == "tool" && m.ToolCallID != "" {
			results[m.ToolCallID] = m.Content
		}
	}
	for _, m := range rec.Messages {
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" {
				fmt.Fprintf(&b, "---\n\n## 你\n\n%s\n\n", m.Content)
			}
		case "assistant":
			if strings.TrimSpace(m.Content) != "" || strings.TrimSpace(m.Reasoning) != "" || len(m.ToolCalls) > 0 {
				b.WriteString("---\n\n## WIN7 Harness\n\n")
				if strings.TrimSpace(m.Reasoning) != "" {
					b.WriteString("**思考过程**\n\n")
					b.WriteString(m.Reasoning)
					b.WriteString("\n\n")
				}
				for _, call := range m.ToolCalls {
					fmt.Fprintf(&b, "**工具：`%s`**\n\n", call.Function.Name)
					if strings.TrimSpace(call.Function.Arguments) != "" {
						b.WriteString("```json\n")
						b.WriteString(call.Function.Arguments)
						b.WriteString("\n```\n\n")
					}
					if detail, ok := results[call.ID]; ok && strings.TrimSpace(detail) != "" {
						b.WriteString("```text\n")
						b.WriteString(detail)
						b.WriteString("\n```\n\n")
					}
				}
				if strings.TrimSpace(m.Content) != "" {
					b.WriteString(m.Content)
					b.WriteString("\n\n")
				}
			}
		}
	}
	return b.String()
}

// exportSession writes the selected conversation as Markdown through the
// native Save As dialog. A canceled dialog returns an empty path without error.
func (b *Backend) exportSession(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("缺少会话 ID")
	}
	rec, err := b.store.load(id)
	if err != nil {
		return "", err
	}
	defaultName := sessionExportName(rec.Title) + ".md"
	path, ok := win32.SaveMarkdownDialog(0, "导出会话", defaultName)
	if !ok {
		return "", nil
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(sessionMarkdown(rec)), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// exportTaskRun exports a background task run output as a Markdown file.
func (b *Backend) exportTaskRun(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("缺少运行记录 ID")
	}
	r, ok := b.taskRuns().get(id)
	if !ok {
		return "", os.ErrNotExist
	}
	defaultName := sessionExportName(r.Title) + ".md"
	path, ok := win32.SaveMarkdownDialog(0, "导出周报 / 任务报告", defaultName)
	if !ok || strings.TrimSpace(path) == "" {
		return "", nil
	}
	body := strings.TrimSpace(r.Output)
	if body == "" {
		body = strings.TrimSpace(r.Error)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

var _ = llm.Message{}
