package agent

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"win7harness/internal/llm"
)

// 轮次详细日志（append-only JSONL）：
// core.Journal 只回答“上一轮有没有正常收尾”，这里回答“收到/做到哪一步”。
// 崩溃后可以据此重建 assistant(tool_calls) 与 tool 结果，而不是让模型从零猜。
const (
	turnEventStart      = "turn_start"
	turnEventMessage    = "assistant_message"
	turnEventToolCall   = "tool_call"
	turnEventToolResult = "tool_result"
	turnEventPhase      = "phase"
	turnEventReasoning  = "reasoning"
	turnEventEnd        = "turn_end"
)

// TurnEvent 是日志里的一行。Message 只用于 turn_start / assistant_message /
// tool_result；tool_call 单独记录，便于恢复提示展示“最后在跑什么”。
type TurnEvent struct {
	Seq        int          `json:"seq"`
	Kind       string       `json:"kind"`
	At         time.Time    `json:"at"`
	Message    *llm.Message `json:"message,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
	ToolName   string       `json:"tool_name,omitempty"`
	Args       string       `json:"args,omitempty"`
	Err        bool         `json:"err,omitempty"`
	// Phase/Round 只用于 phase 事件：记录显式状态机的迁移点。
	Phase string `json:"phase,omitempty"`
	Round int    `json:"round,omitempty"`
	// 只用于 reasoning 事件：记录本轮思考的长度/段数与结束原因，不保存全文。
	// 目的是事后能区分“模型没吐思考”和“harness 丢了思考”。
	ReasoningLen    int    `json:"reasoning_len,omitempty"`
	ReasoningBlocks int    `json:"reasoning_blocks,omitempty"`
	FinishReason    string `json:"finish_reason,omitempty"`
}

// TurnLog 是单个会话、单轮的日志文件句柄。
type TurnLog struct {
	Path string `json:"path"`

	mu  sync.Mutex
	seq int
}

// TurnLogData 是一次读取结果。
type TurnLogData struct {
	Path     string
	Events   []TurnEvent
	Complete bool
}

// NewTurnLog 创建（但不立即写入）某会话的轮次日志。
func NewTurnLog(dir, convID string) *TurnLog {
	return &TurnLog{Path: filepath.Join(dir, turnLogName(convID)+".turn.jsonl")}
}

// turnLogName 与 core.Journal 的 sanitizeID 保持同样的安全口径：
// 十六进制 ID 原样使用，其它字符整体十六进制化，避免路径穿越/碰撞。
func turnLogName(id string) string {
	if id == "" {
		return "unknown"
	}
	allHex := true
	for _, r := range id {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			allHex = false
		}
		if !allHex {
			break
		}
	}
	if allHex {
		return id
	}
	return "hex-" + hex.EncodeToString([]byte(id))
}

// journalMessage 去掉图片 data URL 与思考全文：恢复时正文/工具调用还在，
// 图片和思考不重复塞进上下文。思考的摘要单独写成 reasoning 事件。
func journalMessage(m llm.Message) llm.Message {
	m.Parts = nil
	m.Reasoning = ""
	return m
}

func (l *TurnLog) appendEvent(ev TurnEvent) error {
	if l == nil || l.Path == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendEventLocked(ev)
}

func (l *TurnLog) appendEventLocked(ev TurnEvent) error {
	l.seq++
	ev.Seq = l.seq
	ev.At = time.Now()
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	// 每条事件都刷盘：崩溃丢一条工具结果，恢复时就可能重复执行/误判。
	// 一轮只有几十条事件，这点开销远小于一次工具调用。
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Start 记录本轮的用户消息；同时清掉同会话上一轮可能残留的日志。
func (l *TurnLog) Start(user llm.Message) error {
	if l == nil || l.Path == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o755); err != nil {
		return err
	}
	l.seq = 0
	// 新的一轮必须从干净文件开始；否则上一轮中断的旧事件会混进来。
	f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	m := journalMessage(user)
	return l.appendEventLocked(TurnEvent{Kind: turnEventStart, Message: &m})
}

// Assistant 记录 assistant 消息（含 tool_calls）。
func (l *TurnLog) Assistant(m llm.Message) error {
	return l.Message(m)
}

// Message 记录一条 assistant 消息；自动验证/计划反馈等合成 user 消息也用它，
// 保证恢复时消息顺序完整。
func (l *TurnLog) Message(m llm.Message) error {
	m = journalMessage(m)
	return l.appendEvent(TurnEvent{Kind: turnEventMessage, Message: &m})
}

// ToolCall 在工具真正执行前记录调用参数；崩溃时据此知道“可能中断在哪个工具”。
func (l *TurnLog) ToolCall(id, name, args string) error {
	return l.appendEvent(TurnEvent{Kind: turnEventToolCall, ToolCallID: id, ToolName: name, Args: args})
}

// ToolResult 在工具返回后记录结果。out 与真正回灌模型的内容一致。
func (l *TurnLog) ToolResult(id, name, out string, isErr bool) error {
	m := llm.Message{Role: "tool", ToolCallID: id, Name: name, Content: out}
	return l.appendEvent(TurnEvent{Kind: turnEventToolResult, Message: &m, ToolCallID: id, ToolName: name, Err: isErr})
}

// Phase 记录一次状态机迁移。phase 事件不进入模型历史，只用于恢复展示。
func (l *TurnLog) Phase(phase loopPhase, round int) error {
	return l.appendEvent(TurnEvent{Kind: turnEventPhase, Phase: phase.String(), Round: round})
}

// Reasoning 记录一次模型调用的思考摘要（长度/段数/结束原因），不含全文。
func (l *TurnLog) Reasoning(length, blocks int, finish string) error {
	return l.appendEvent(TurnEvent{
		Kind: turnEventReasoning, ReasoningLen: length,
		ReasoningBlocks: blocks, FinishReason: finish,
	})
}

// Finish 先写 turn_end 再删文件。即使删除失败，LoadTurnLog 也会把
// turn_end 视为“已正常收尾”，不会误报恢复。
func (l *TurnLog) Finish() error {
	if l == nil || l.Path == "" {
		return nil
	}
	_ = l.appendEvent(TurnEvent{Kind: turnEventEnd})
	err := os.Remove(l.Path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// LoadTurnLog 读取某会话的详细日志。坏行（通常是断电时的半截 JSON）跳过；
// 只有最后一条合法事件是 turn_end 才算完整。
func LoadTurnLog(dir, convID string) (*TurnLogData, error) {
	p := filepath.Join(dir, turnLogName(convID)+".turn.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	out := &TurnLogData{Path: p}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev TurnEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			// 半截尾行：保留前面已落盘的事件。
			continue
		}
		out.Events = append(out.Events, ev)
	}
	// 正常收尾会写 turn_end；如果崩溃恰好发生在 done 事件之后、删除文件之前，
	// 也把它视为完整，避免把已经跑完的一轮误报成“中断”。
	out.Complete = len(out.Events) > 0 &&
		(out.Events[len(out.Events)-1].Kind == turnEventEnd ||
			(out.Events[len(out.Events)-1].Kind == turnEventPhase && out.Events[len(out.Events)-1].Phase == string(phaseDone)))
	return out, nil
}

// Remove 删除日志文件。
func (d *TurnLogData) Remove() error {
	if d == nil || d.Path == "" {
		return nil
	}
	err := os.Remove(d.Path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// LastTool 返回最后一个已开始的工具名（用于恢复提示）。
func (d *TurnLogData) LastTool() string {
	if d == nil {
		return ""
	}
	for i := len(d.Events) - 1; i >= 0; i-- {
		if d.Events[i].Kind == turnEventToolCall && d.Events[i].ToolName != "" {
			return d.Events[i].ToolName
		}
	}
	return ""
}

// LastPhase 返回最后一个显式状态；没有 phase 事件时返回空串。
func (d *TurnLogData) LastPhase() loopPhase {
	if d == nil {
		return ""
	}
	for i := len(d.Events) - 1; i >= 0; i-- {
		if d.Events[i].Kind == turnEventPhase {
			return loopPhase(d.Events[i].Phase)
		}
	}
	return ""
}

// LastRound 返回最后一个 phase 事件记录的轮次。
func (d *TurnLogData) LastRound() int {
	if d == nil {
		return 0
	}
	for i := len(d.Events) - 1; i >= 0; i-- {
		if d.Events[i].Kind == turnEventPhase {
			return d.Events[i].Round
		}
	}
	return 0
}

// BuildResumeHistory 用详细日志重建引擎历史：
//   - 找到本轮 turn_start 在现有历史中的位置并截断，避免重复；
//   - 回放 assistant 消息与已完成的 tool 结果；
//   - 对“已发起但没有结果”的工具调用补一条“结果未知”的 tool 消息，
//     保证 OpenAI 协议不缺 tool 响应，同时明确禁止模型假定它没执行。
func BuildResumeHistory(base []llm.Message, data *TurnLogData) ([]llm.Message, bool) {
	if data == nil || len(data.Events) == 0 {
		return base, false
	}
	var startMsg *llm.Message
	var turn []llm.Message
	for _, ev := range data.Events {
		switch ev.Kind {
		case turnEventStart:
			if ev.Message != nil {
				m := *ev.Message
				startMsg = &m
				turn = append(turn, m)
			}
		case turnEventMessage, turnEventToolResult:
			if ev.Message != nil {
				turn = append(turn, *ev.Message)
			}
		}
	}
	if len(turn) == 0 {
		return base, false
	}
	turn = fillMissingToolResults(turn)

	out := make([]llm.Message, 0, len(base)+len(turn))
	start := -1
	if startMsg != nil {
		for i := len(base) - 1; i >= 0; i-- {
			if sameJournalMessage(base[i], *startMsg) {
				start = i
				break
			}
		}
	}
	if start >= 0 {
		out = append(out, base[:start]...)
	} else {
		out = append(out, base...)
	}
	out = append(out, turn...)
	return out, true
}

func sameJournalMessage(a, b llm.Message) bool {
	if a.Role != b.Role || a.Content != b.Content {
		return false
	}
	if len(a.ToolCalls) != len(b.ToolCalls) {
		return false
	}
	for i := range a.ToolCalls {
		if a.ToolCalls[i].ID != b.ToolCalls[i].ID ||
			a.ToolCalls[i].Function.Name != b.ToolCalls[i].Function.Name ||
			a.ToolCalls[i].Function.Arguments != b.ToolCalls[i].Function.Arguments {
			return false
		}
	}
	return true
}

// fillMissingToolResults 保证每个 assistant(tool_calls) 后面都有对应的 tool 消息。
// 已完成的保持原顺序；缺失的追加在已有 tool 消息之后，内容明确写“结果未知”。
func fillMissingToolResults(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(msgs))
	for i := 0; i < len(msgs); i++ {
		out = append(out, msgs[i])
		if msgs[i].Role != "assistant" || len(msgs[i].ToolCalls) == 0 {
			continue
		}
		j := i + 1
		existing := map[string]llm.Message{}
		for j < len(msgs) && msgs[j].Role == "tool" {
			existing[msgs[j].ToolCallID] = msgs[j]
			j++
		}
		// 按 assistant.tool_calls 的原始顺序回填：既有结果原样复用，
		// 缺失结果补“未知”占位。部分网关对 tool 消息顺序敏感。
		for _, tc := range msgs[i].ToolCalls {
			if m, ok := existing[tc.ID]; ok {
				out = append(out, m)
				continue
			}
			out = append(out, llm.Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       tc.Function.Name,
				Content: fmt.Sprintf("错误：工具 %s 在上次进程异常退出时被中断，结果未知。"+
					"不要假定它已经成功或没有执行；请先读取/检查文件与命令的真实状态，再决定是否重试。", tc.Function.Name),
			})
		}
		i = j - 1
	}
	return out
}

// SessionID 返回当前会话 ID（并发安全）。
func (e *Engine) SessionID() string {
	if e == nil {
		return ""
	}
	e.turnMu.Lock()
	defer e.turnMu.Unlock()
	return e.sessionID
}

// SetSessionID 设置当前会话 ID；详细日志只对主 Agent 生效。
func (e *Engine) SetSessionID(id string) {
	if e == nil {
		return
	}
	e.turnMu.Lock()
	e.sessionID = strings.TrimSpace(id)
	e.turnMu.Unlock()
}

func (e *Engine) turnLogger() *TurnLog {
	if e == nil {
		return nil
	}
	e.turnMu.Lock()
	defer e.turnMu.Unlock()
	return e.turnLog
}

// beginTurnLog 在新用户消息入队后开启本轮日志。子代理、空会话、未注入目录时跳过。
func (e *Engine) beginTurnLog(user llm.Message) {
	if e == nil || e.depth > 0 || e.TurnLogDir == "" {
		return
	}
	e.turnMu.Lock()
	sid := e.sessionID
	if sid == "" {
		e.turnMu.Unlock()
		return
	}
	l := NewTurnLog(e.TurnLogDir, sid)
	e.turnLog = l
	e.turnMu.Unlock()
	_ = l.Start(user)
}

func (e *Engine) logAssistant(m llm.Message) {
	if l := e.turnLogger(); l != nil {
		_ = l.Assistant(m)
	}
}

func (e *Engine) logMessage(m llm.Message) {
	if l := e.turnLogger(); l != nil {
		_ = l.Message(m)
	}
}

func (e *Engine) logToolCall(id, name, args string) {
	if l := e.turnLogger(); l != nil {
		_ = l.ToolCall(id, name, args)
	}
}

func (e *Engine) logToolResult(id, name, out string, isErr bool) {
	if l := e.turnLogger(); l != nil {
		_ = l.ToolResult(id, name, out, isErr)
	}
}

func (e *Engine) logPhase(phase loopPhase, round int) {
	if l := e.turnLogger(); l != nil {
		_ = l.Phase(phase, round)
	}
}

func (e *Engine) logReasoning(length, blocks int, finish string) {
	if l := e.turnLogger(); l != nil {
		_ = l.Reasoning(length, blocks, finish)
	}
}

// finishTurnLog 正常收尾：写 turn_end 并删除日志。panic/进程被杀时不会走到这里，
// 日志留在磁盘上供下次启动恢复。
func (e *Engine) finishTurnLog() {
	if e == nil {
		return
	}
	e.turnMu.Lock()
	l := e.turnLog
	e.turnLog = nil
	e.turnMu.Unlock()
	if l != nil {
		_ = l.Finish()
	}
}
