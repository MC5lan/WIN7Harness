package agent

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"win7harness/internal/llm"
)

// MessageAnalytics 汇总一组会话消息的上下文组成、I/O 计数、工具调用与命令程序分布。
type MessageAnalytics struct {
	UserInputs      int
	Answers         int
	Steps           int
	FileReads       int
	FileWrites      int
	FileSearches    int
	Images          int
	ToolCounts      map[string]int
	TotalToolCalls  int
	CommandRuns     int
	CommandCounts   map[string]int
	LastUser        string
	UserTokens      int
	ToolCallTokens  int
	ReasoningTokens int
	AnswerTokens    int
	TotalMsgTokens  int
}

// SessionAnalytics 是单个引擎会话的实时组成与活动快照。
type SessionAnalytics struct {
	Messages       MessageAnalytics
	PromptSections []PromptSection
	SystemTokens   int
	ToolDefCount   int
	ToolDefTokens  int
	ContextMsgs    int
	ContextTokens  int
	ContextWindow  int
	ContextLimit   int
	LoadedSkills   []string
	PrefixHash     string
	PrefixBreaks   int
}

// isImageCaption 判断文本是否为 read_image 图片消息的合成说明。
func isImageCaption(s string) bool {
	return strings.TrimSpace(s) == imageCaptionText
}

// AnalyzeMessages 对消息历史做一次只读分析，提取 I/O、工具、命令分布与分桶 token 估算。
func AnalyzeMessages(msgs []llm.Message) MessageAnalytics {
	out := MessageAnalytics{
		ToolCounts:    make(map[string]int),
		CommandCounts: make(map[string]int),
	}
	for i := range msgs {
		m := &msgs[i]
		switch m.Role {
		case "user":
			out.UserInputs++
			// preview 只在消息层面计算：内容文本优先，其次是 parts 里的文本，
			// 最后才用“有图片”兜底，避免 read_image 的合成说明占掉预览。
			preview := strings.TrimSpace(m.Content)
			if isImageCaption(preview) {
				preview = ""
			}
			tok := estimateTokens(m.Content) + 4
			hasImage := false
			for _, p := range m.Parts {
				switch p.Type {
				case "image_url":
					hasImage = true
					out.Images++
					tok += 800
				default:
					if txt := strings.TrimSpace(p.Text); txt != "" && preview == "" && !isImageCaption(txt) {
						preview = txt
					}
					tok += estimateTokens(p.Text)
				}
			}
			if hasImage && preview == "" {
				preview = "[图片]"
			}
			if preview != "" {
				out.LastUser = singleLineClip(preview, 72)
			}
			out.UserTokens += tok
			out.TotalMsgTokens += tok
		case "assistant":
			out.Steps++
			if strings.TrimSpace(m.Reasoning) != "" {
				out.ReasoningTokens += estimateTokens(m.Reasoning)
			}
			if strings.TrimSpace(m.Content) != "" {
				if len(m.ToolCalls) == 0 {
					out.Answers++
				}
				ansTok := estimateTokens(m.Content) + 4
				out.AnswerTokens += ansTok
				out.TotalMsgTokens += ansTok
			}
			for _, tc := range m.ToolCalls {
				name := strings.TrimSpace(tc.Function.Name)
				if name != "" {
					out.ToolCounts[name]++
					out.TotalToolCalls++
					classifyToolIO(&out, name, tc.Function.Arguments)
				}
				callTok := estimateTokens(tc.Function.Name) + estimateTokens(tc.Function.Arguments) + 6
				out.ToolCallTokens += callTok
				out.TotalMsgTokens += callTok
			}
		case "tool":
			resTok := estimateTokens(m.Content) + 6
			out.ToolCallTokens += resTok
			out.TotalMsgTokens += resTok
		}
	}
	return out
}

func classifyToolIO(out *MessageAnalytics, name, rawArgs string) {
	switch name {
	case "read_file", "list_dir", "read_artifact", "datatable":
		out.FileReads++
	case "read_image":
		out.FileReads++
		out.Images++
	case "desktop_screenshot", "desktop_clipboard", "desktop_mouse", "desktop_window", "desktop_uia", "send_keys":
		out.Images++
	case "write_file", "edit_file", "apply_patch", "delete_path":
		out.FileWrites++
	case "grep", "glob", "code_search", "calls", "repo_map", "web_search", "web_fetch":
		out.FileSearches++
	case "run_command":
		out.CommandRuns++
		if prog := extractCommandProgram(rawArgs); prog != "" {
			out.CommandCounts[prog]++
		}
	}
}

func extractCommandProgram(rawArgs string) string {
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(rawArgs), &parsed); err != nil {
		return ""
	}
	cmdStr := ""
	for _, k := range []string{"command", "cmd", "script"} {
		if v, ok := parsed[k].(string); ok && strings.TrimSpace(v) != "" {
			cmdStr = v
			break
		}
	}
	cmdStr = strings.TrimSpace(cmdStr)
	if cmdStr == "" {
		return ""
	}
	// 取第一行非空命令
	if idx := strings.IndexAny(cmdStr, "\r\n"); idx >= 0 {
		cmdStr = strings.TrimSpace(cmdStr[:idx])
	}
	fields := splitShellFirstTokens(cmdStr)
	for _, tok := range fields {
		tok = strings.Trim(tok, `"'()`)
		if tok == "" {
			continue
		}
		// 跳过 VAR=val 环境变量前缀或 shell 修饰符
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") {
			continue
		}
		if tok == "&" || tok == "&&" || tok == ";" {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(tok, "\\", "/"))
		base = strings.TrimSuffix(base, ".exe")
		base = strings.TrimSuffix(base, ".cmd")
		base = strings.TrimSuffix(base, ".bat")
		base = strings.TrimSuffix(base, ".ps1")
		if base != "" {
			return strings.ToLower(base)
		}
	}
	return ""
}

func splitShellFirstTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == ' ' || c == '\t' {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
				if len(tokens) >= 6 {
					break
				}
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func singleLineClip(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

// PreviewPromptStats 返回最近一次注入的系统提示分段；若尚未发送过请求，
// 只读计算当前工作区的系统提示分段，不修改 promptState（避免污染 prefixBreaks）。
func (e *Engine) PreviewPromptStats() []PromptSection {
	if existing := e.PromptStats(); len(existing) > 0 {
		return existing
	}
	name, body := e.activeSkillState()
	opt := PromptOptions{
		PlanMode:         e.PlanMode,
		SystemExtra:      e.SystemExtra,
		ActiveSkillName:  name,
		ActiveSkillBody:  body,
		Query:            e.lastUserQuery(),
		ContextWindow:    e.contextWindow(),
		UserInstructions: e.UserInstructions,
	}
	if e.toolAllow != nil {
		opt.AllowedTools = e.allowedToolList()
	}
	plan := buildPromptPlan(e.WorkDir, opt)
	return append([]PromptSection(nil), plan.Sections...)
}

// SessionAnalytics 汇总当前引擎的上下文构成、工具定义与历史活动统计。
func (e *Engine) SessionAnalytics() SessionAnalytics {
	hist := e.History()
	msgStats := AnalyzeMessages(hist)
	sections := e.PreviewPromptStats()
	sysTok := 0
	for _, s := range sections {
		sysTok += s.Tokens
	}
	toolN, toolTok := e.ToolDefsStats()
	ctxMsgs, histTok, ctxWin, ctxLim := e.ContextInfo()
	hash, breaks := e.PromptPrefixInfo()
	return SessionAnalytics{
		Messages:       msgStats,
		PromptSections: sections,
		SystemTokens:   sysTok,
		ToolDefCount:   toolN,
		ToolDefTokens:  toolTok,
		ContextMsgs:    ctxMsgs,
		ContextTokens:  histTok,
		ContextWindow:  ctxWin,
		ContextLimit:   ctxLim,
		LoadedSkills:   e.LoadedSkills(),
		PrefixHash:     hash,
		PrefixBreaks:   breaks,
	}
}

// NameCount 表示工具或命令的计数条目，按次数降序、名称升序排列。
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// SortNameCounts 将计数 map 转为稳定的排序切片。
func SortNameCounts(m map[string]int) []NameCount {
	out := make([]NameCount, 0, len(m))
	for k, v := range m {
		if k == "" || v <= 0 {
			continue
		}
		out = append(out, NameCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	return out
}
