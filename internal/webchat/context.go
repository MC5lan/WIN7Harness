//go:build windows

package webchat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"win7harness/internal/commands"
	"win7harness/internal/skills"
)

// contextItem 是输入框里 @ 选中的一条上下文。Kind 取 file / session / skill / command。
// 通过 JSON 字符串传入，避免 WebView2 绑定对复杂切片参数的可移植性问题。
type contextItem struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

const (
	contextFileLimit  = 12000
	contextTotalLimit = 24000
	contextSessionN   = 8
)

// contextList 给 @ 面板提供候选：工作区文件、会话、技能、命令。
// 文件只列工作区顶层与一层子目录，最多 160 条，避免大仓库卡住界面。
func (b *Backend) contextList() map[string]interface{} {
	sessions := make([]map[string]interface{}, 0)
	for _, rec := range b.store.list() {
		if rec.Archived {
			continue
		}
		sessions = append(sessions, map[string]interface{}{
			"id": rec.ID, "title": rec.Title, "group": rec.Group,
		})
		if len(sessions) >= 40 {
			break
		}
	}
	skillItems := make([]map[string]interface{}, 0)
	for _, sk := range skills.ScanMeta(b.workDir) {
		skillItems = append(skillItems, map[string]interface{}{
			"name": sk.Name, "desc": sk.Desc, "scope": sk.Scope,
		})
	}
	commandItems := make([]map[string]interface{}, 0)
	for _, c := range commands.Scan(b.workDir) {
		commandItems = append(commandItems, map[string]interface{}{
			"name": c.Name, "desc": c.Desc, "scope": c.Scope,
		})
	}
	return map[string]interface{}{
		"files":     b.contextFiles(),
		"sessions":  sessions,
		"skills":    skillItems,
		"commands":  commandItems,
		"knowledge": b.knowledge().items(),
	}
}

const (
	contextFileMaxDepth   = 4
	contextFileMaxItems   = 400
	contextFileScanBudget = 150 * time.Millisecond
)

var contextSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"third_party":  true,
	"vendor":       true,
	"target":       true,
	"bin":          true,
	"obj":          true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	".idea":        true,
	".vscode":      true,
	".next":        true,
	".cache":       true,
	"coverage":     true,
	"out":          true,
}

func (b *Backend) contextFiles() []map[string]interface{} {
	root := strings.TrimSpace(b.workDir)
	out := make([]map[string]interface{}, 0)
	if root == "" {
		return out
	}
	type queueItem struct {
		abs   string
		rel   string
		depth int
	}
	started := time.Now()
	queue := []queueItem{{abs: root, rel: "", depth: 0}}
	names := make([]string, 0, 160)
	for len(queue) > 0 && len(names) < contextFileMaxItems && time.Since(started) < contextFileScanBudget {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur.abs)
		if err != nil {
			continue
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, e := range entries {
			if len(names) >= contextFileMaxItems || time.Since(started) >= contextFileScanBudget {
				break
			}
			name := e.Name()
			low := strings.ToLower(name)
			if strings.HasPrefix(name, ".") && name != ".harness" {
				continue
			}
			rel := name
			if cur.rel != "" {
				rel = cur.rel + "/" + name
			}
			if e.IsDir() {
				if contextSkipDirs[low] {
					continue
				}
				names = append(names, rel+"/")
				if cur.depth+1 < contextFileMaxDepth {
					queue = append(queue, queueItem{
						abs:   filepath.Join(cur.abs, name),
						rel:   rel,
						depth: cur.depth + 1,
					})
				}
				continue
			}
			names = append(names, filepath.ToSlash(rel))
		}
	}
	for _, n := range names {
		out = append(out, map[string]interface{}{"name": n, "dir": strings.HasSuffix(n, "/")})
	}
	return out
}

// contextResolve 把选中的上下文拼成文本块，由前端放在本轮消息最前面。
// 正文限制在工作区内；文件/会话/技能都做长度截断，防止一次把上下文吃满。
func (b *Backend) contextResolve(raw string) (string, error) {
	if len(raw) > 20000 {
		return "", fmt.Errorf("上下文条目过多")
	}
	var items []contextItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return "", err
	}
	var buf strings.Builder
	used := 0
	for _, it := range items {
		if used >= contextTotalLimit {
			break
		}
		ref := strings.TrimSpace(it.Ref)
		if ref == "" {
			continue
		}
		var block string
		switch strings.ToLower(strings.TrimSpace(it.Kind)) {
		case "file", "f", "path":
			block = b.contextFileBlock(ref)
		case "session", "s", "chat":
			block = b.contextSessionBlock(ref)
		case "skill", "k":
			block = b.contextSkillBlock(ref)
		case "command", "cmd", "c":
			block = b.contextCommandBlock(ref)
		case "knowledge", "kb", "doc":
			block = b.knowledge().contextBlock(ref)
		default:
			continue
		}
		if block == "" {
			continue
		}
		buf.WriteString(block)
		buf.WriteString("\n\n")
		used += len([]rune(block))
	}
	out := strings.TrimSpace(buf.String())
	if r := []rune(out); len(r) > contextTotalLimit {
		out = string(r[:contextTotalLimit]) + "\n…（上下文已截断）"
	}
	return out, nil
}

func (b *Backend) contextFileBlock(ref string) string {
	header := "【上下文·文件 " + ctxOneLine(ref) + "】"
	root := strings.TrimSpace(b.workDir)
	if root == "" {
		return header + "\n（尚未设置工作区）"
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return header + "\n（工作区路径无效）"
	}
	p := filepath.Clean(ref)
	if !filepath.IsAbs(p) {
		p = filepath.Join(rootAbs, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return header + "\n（路径解析失败）"
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return header + "\n（已拒绝：路径不在工作区内）"
	}
	st, err := os.Stat(abs)
	if err != nil {
		return header + "\n（读取失败：" + err.Error() + "）"
	}
	if st.IsDir() {
		entries, derr := os.ReadDir(abs)
		if derr != nil {
			return header + "\n（目录读取失败：" + derr.Error() + "）"
		}
		names := make([]string, 0, 80)
		for _, e := range entries {
			if len(names) >= 80 {
				break
			}
			names = append(names, e.Name())
		}
		return "【上下文·目录 " + filepath.ToSlash(rel) + "】\n" + strings.Join(names, "\n")
	}
	if st.Size() > 4*1024*1024 {
		return header + "\n（文件超过 4 MB，未注入正文；请用工具按范围读取）"
	}
	data, rerr := os.ReadFile(abs)
	if rerr != nil {
		return header + "\n（读取失败：" + rerr.Error() + "）"
	}
	if strings.IndexByte(string(data), 0) >= 0 {
		return header + "\n（二进制文件，未注入正文）"
	}
	text := string(data)
	if r := []rune(text); len(r) > contextFileLimit {
		text = string(r[:contextFileLimit]) + "\n…（文件已截断）"
	}
	return "【上下文·文件 " + filepath.ToSlash(rel) + "】\n" + text
}

func (b *Backend) contextSessionBlock(ref string) string {
	header := "【上下文·会话 " + ctxOneLine(ref) + "】"
	for _, meta := range b.store.list() {
		if meta.ID != ref && !strings.EqualFold(meta.Title, ref) {
			continue
		}
		rec, err := b.store.load(meta.ID)
		if err != nil {
			continue
		}
		var sb strings.Builder
		sb.WriteString("【上下文·会话 " + ctxOneLine(rec.Title) + "】\n")
		start := len(rec.Messages) - contextSessionN
		if start < 0 {
			start = 0
		}
		for _, m := range rec.Messages[start:] {
			role := ""
			switch m.Role {
			case "user":
				role = "你"
			case "assistant":
				role = "WIN7 Harness"
			default:
				continue
			}
			text := strings.TrimSpace(m.Content)
			if text == "" {
				continue
			}
			if r := []rune(text); len(r) > 600 {
				text = string(r[:600]) + "…"
			}
			sb.WriteString(role + "：" + text + "\n")
		}
		out := sb.String()
		if r := []rune(out); len(r) > 5000 {
			out = string(r[:5000]) + "\n…（会话已截断）"
		}
		return out
	}
	return header + "\n（未找到该会话）"
}

func (b *Backend) contextSkillBlock(ref string) string {
	sk, ok := skills.Find(b.workDir, ref)
	if !ok {
		return "【上下文·技能 " + ctxOneLine(ref) + "】\n（未找到该技能）"
	}
	body := strings.TrimSpace(sk.Body)
	if body == "" {
		return "【上下文·技能 " + ctxOneLine(sk.Name) + "】\n（技能正文为空）"
	}
	if r := []rune(body); len(r) > 6000 {
		body = string(r[:6000]) + "\n…（技能已截断）"
	}
	return "【上下文·技能 " + ctxOneLine(sk.Name) + "】\n" + body
}

func (b *Backend) contextCommandBlock(ref string) string {
	name := strings.TrimPrefix(strings.TrimSpace(ref), "/")
	c, ok := commands.Find(b.workDir, name)
	if !ok {
		return "【上下文·指令 " + ctxOneLine(ref) + "】\n（未找到该指令）"
	}
	body := c.Expand("")
	if r := []rune(body); len(r) > 4000 {
		body = string(r[:4000]) + "\n…（指令已截断）"
	}
	return "【上下文·指令 " + ctxOneLine(c.Name) + "】\n" + body
}

func ctxOneLine(s string) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	r := []rune(s)
	if len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}
