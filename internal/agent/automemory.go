package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// 会话结束自动沉淀长期记忆（默认关闭，由 Config.MemoryAutoSummary 控制）。
//
// 每轮最终回答结束后延迟一小段时间触发；如果用户马上发下一条消息，
// 新的一轮 callModelTurn 会取消旧定时器并在本轮结束后重新计时。
// 这样连续对话只在真正停下来后调用一次模型，且额外调用会单独计入用量。

var (
	autoMemoryIdleDelay          = 15 * time.Second
	autoMemoryMinRunes           = 80
	autoMemoryTranscriptMaxRunes = 6000
	autoMemoryExistingMaxRunes   = 1800
	autoMemoryResponseMaxTokens  = 1024
	autoMemoryExtractTimeout     = 90 * time.Second
)

const (
	autoMemoryMaxCandidates = 3
	autoMemoryPerMessageMax = 1200
	autoMemoryPerTextMax    = 400
)

func (e *Engine) autoMemoryEnabled() bool {
	if e == nil || e.depth > 0 || e.Client == nil || strings.TrimSpace(e.WorkDir) == "" {
		return false
	}
	cfg := core.Get()
	return cfg != nil && cfg.MemoryAutoSummary
}

// cancelAutoMemory 取消尚未触发的自动沉淀定时器。
func (e *Engine) cancelAutoMemory() {
	if e == nil {
		return
	}
	e.autoMemoryMu.Lock()
	if e.autoMemoryTimer != nil {
		e.autoMemoryTimer.Stop()
		e.autoMemoryTimer = nil
	}
	e.autoMemoryGen++
	e.autoMemoryMu.Unlock()
}

// scheduleAutoMemory 在本轮正常结束后安排一次延迟沉淀；连续短消息会合并到下一轮。
func (e *Engine) scheduleAutoMemory() {
	if !e.autoMemoryEnabled() {
		return
	}
	workDir := e.WorkDir
	e.mu.Lock()
	msgs := append([]llm.Message(nil), e.Messages...)
	e.mu.Unlock()
	transcript, ok := buildAutoMemoryTranscript(msgs)
	if !ok {
		return
	}
	delay := autoMemoryIdleDelay
	e.autoMemoryMu.Lock()
	if e.autoMemoryTimer != nil {
		e.autoMemoryTimer.Stop()
	}
	e.autoMemoryGen++
	gen := e.autoMemoryGen
	e.autoMemoryTimer = time.AfterFunc(delay, func() {
		e.autoMemoryMu.Lock()
		current := e.autoMemoryGen == gen
		e.autoMemoryMu.Unlock()
		if !current || !e.autoMemoryEnabled() {
			return
		}
		e.runAutoMemoryExtractFor(transcript, workDir, gen, true)
	})
	e.autoMemoryMu.Unlock()
}

// buildAutoMemoryTranscript 把会话里最近的用户/助手正文压成摘录，跳过工具输出、
// 思考过程和隐藏消息；没有足够内容时返回 false。
func buildAutoMemoryTranscript(msgs []llm.Message) (string, bool) {
	if len(msgs) == 0 {
		return "", false
	}
	lines := make([]string, 0, 16)
	total := 0
	hasUser, hasAssistant := false, false
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Hidden || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		text := strings.Join(strings.Fields(m.Content), " ")
		if text == "" {
			continue
		}
		if m.Role == "user" {
			hasUser = true
		} else {
			hasAssistant = true
		}
		text = clipRunes(text, autoMemoryPerMessageMax)
		prefix := "用户："
		if m.Role == "assistant" {
			prefix = "助手："
		}
		line := prefix + text
		lr := len([]rune(line))
		if total+lr > autoMemoryTranscriptMaxRunes {
			if len(lines) > 0 {
				break
			}
			line = clipRunes(line, autoMemoryTranscriptMaxRunes)
			lr = len([]rune(line))
		}
		lines = append(lines, line)
		total += lr
	}
	if !hasUser || !hasAssistant || len(lines) == 0 {
		return "", false
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	transcript := strings.Join(lines, "\n")
	if len([]rune(transcript)) < autoMemoryMinRunes {
		return "", false
	}
	return transcript, true
}

type autoMemoryRawCandidate struct {
	Scope     string `json:"scope"`
	Tag       string `json:"tag"`
	Text      string `json:"text"`
	ReplaceID string `json:"replace_id"`
}

func buildAutoMemoryMessages(transcript string, existing []core.MemEntry) []llm.Message {
	sys := fmt.Sprintf(`你是 WIN7 Harness 的长期记忆整理器。请从对话摘录中提取值得长期保存的记忆，只输出严格 JSON 数组，不要 Markdown 代码块，不要解释；没有值得保存的就输出 []。

每项格式：
{"scope":"user"|"project","tag":"pref|env|build|gotcha|api|note","text":"一句可独立理解的陈述（不超过 300 字）","replace_id":"可选：纠正/更新已有记忆时填对应 id，否则省略"}

规则：
- scope=user 只用于跨项目适用的用户偏好、习惯和长期约定；项目技术细节/命令/踩坑用 project。
- 不要记录一次性任务细节、临时文件名、密钥/密码/令牌、个人隐私或工具原始输出。
- 不要重复已有记忆；已有记忆过时或冲突时，输出纠正后的内容并填写对应 replace_id。
- 最多 %d 条，宁缺毋滥。`, autoMemoryMaxCandidates)

	var user strings.Builder
	if len(existing) > 0 {
		user.WriteString("【已有记忆（id | scope | tag | 内容）】\n")
		used := 0
		for i, e := range existing {
			if i >= 40 {
				break
			}
			tag := e.Tag
			if tag == "" {
				tag = "note"
			}
			line := fmt.Sprintf("- %s | %s | %s | %s", e.ID, e.Scope, tag, clipRunes(e.Text, 160))
			lr := len([]rune(line))
			if used+lr > autoMemoryExistingMaxRunes {
				break
			}
			user.WriteString(line + "\n")
			used += lr
		}
		user.WriteString("\n")
	}
	user.WriteString("【对话摘录】\n")
	user.WriteString(transcript)
	return []llm.Message{
		{Role: "system", Content: sys},
		{Role: "user", Content: user.String()},
	}
}

func parseAutoMemoryCandidates(raw string) []core.MemoryCandidate {
	start := strings.Index(raw, "[")
	end := strings.LastIndex(raw, "]")
	if start < 0 || end <= start {
		return nil
	}
	var items []autoMemoryRawCandidate
	if err := json.Unmarshal([]byte(raw[start:end+1]), &items); err != nil {
		return nil
	}
	out := make([]core.MemoryCandidate, 0, autoMemoryMaxCandidates)
	for _, it := range items {
		text := strings.TrimSpace(it.Text)
		if text == "" {
			continue
		}
		if r := []rune(text); len(r) > autoMemoryPerTextMax {
			text = string(r[:autoMemoryPerTextMax])
		}
		out = append(out, core.MemoryCandidate{
			Scope:     strings.TrimSpace(it.Scope),
			Tag:       strings.TrimSpace(it.Tag),
			Text:      text,
			ReplaceID: strings.TrimSpace(it.ReplaceID),
		})
		if len(out) >= autoMemoryMaxCandidates {
			break
		}
	}
	return out
}

// runAutoMemoryExtract 调用模型提取候选记忆并应用去重/合并。可在测试里直接调用。
func (e *Engine) runAutoMemoryExtract(transcript string) {
	if e == nil {
		return
	}
	e.runAutoMemoryExtractFor(transcript, e.WorkDir, 0, false)
}

func (e *Engine) runAutoMemoryExtractFor(transcript, workDir string, gen uint64, checkGen bool) {
	if e == nil || strings.TrimSpace(transcript) == "" || strings.TrimSpace(workDir) == "" {
		return
	}
	if !atomic.CompareAndSwapInt32(&e.autoMemoryBusy, 0, 1) {
		return
	}
	defer atomic.StoreInt32(&e.autoMemoryBusy, 0)

	isCurrent := func() bool {
		if !checkGen {
			return true
		}
		e.autoMemoryMu.Lock()
		ok := e.autoMemoryGen == gen
		e.autoMemoryMu.Unlock()
		return ok
	}
	if !isCurrent() {
		return
	}

	client, usedModel := e.ClientFor(JobCompact)
	if client == nil {
		return
	}
	existing, _ := core.LoadMemories(core.MemoryScopeAll, workDir)
	msgs := buildAutoMemoryMessages(transcript, existing)
	ctx, cancel := context.WithTimeout(context.Background(), autoMemoryExtractTimeout)
	defer cancel()
	var out strings.Builder
	usage, err := client.Chat(ctx, msgs, nil, 0.1, autoMemoryResponseMaxTokens, llm.Handlers{
		OnContent: func(s string) { out.WriteString(s) },
	})
	if !isCurrent() {
		// 后台提取期间已发生 Reset 或开启新轮：放弃写回和记账，避免跨会话串扰。
		return
	}
	if usage.TotalTokens > 0 {
		e.addUsageFor(usedModel, usage)
	}
	if err != nil {
		core.Logf("agent: 自动记忆提取失败: %v", err)
		return
	}
	cands := parseAutoMemoryCandidates(out.String())
	if len(cands) == 0 {
		return
	}
	added, updated, skipped := core.ApplyMemoryCandidates(workDir, cands)
	core.Logf("agent: 自动记忆提取完成 model=%s added=%d updated=%d skipped=%d tokens=%d/%d",
		usedModel, added, updated, skipped, usage.PromptTokens, usage.CompletionTokens)
}
