package agent

import (
	"context"
	"strings"
	"time"

	"win7harness/internal/llm"
)

// modelTurn 是一次模型调用的结果，不包含 UI 之外的后续处理。
type modelTurn struct {
	content      string
	reasoning    string
	calls        []pendingCall
	finishReason string
	usage        llm.Usage
	err          error
}

// callModelTurn 执行一次流式模型调用，并把正文/思考/工具调用收集起来。
// 归因统计与 token 校准也在这里完成，loop 只负责状态推进。
func (e *Engine) callModelTurn(ctx context.Context, msgs []llm.Message) modelTurn {
	var content, reasoning strings.Builder
	var calls []pendingCall
	finishReason := ""

	e.emit(Event{Kind: "status", Text: "思考中…"})
	start := time.Now()
	usage, err := e.Client.Chat(ctx, msgs, e.toolDefsForTurn(), e.Temp, e.maxOutputTokens(), llm.Handlers{
		OnReasoning: func(s string) {
			reasoning.WriteString(s)
			e.emit(Event{Kind: "reasoning", Text: s})
		},
		OnContent: func(s string) {
			content.WriteString(s)
			e.emit(Event{Kind: "content", Text: s})
		},
		OnToolCall: func(name, args, id string) {
			calls = append(calls, pendingCall{id: id, name: name, args: args})
		},
		OnFinish: func(reason string) {
			finishReason = reason
		},
	})
	// 这一段是"模型在想"，与工具耗时分开记。
	e.recordModel(time.Since(start), usage.CompletionTokens)
	// 用真实 prompt_tokens 校准本地估算。
	e.calibratePromptTokens(msgs, usage)

	return modelTurn{
		content:      content.String(),
		reasoning:    reasoning.String(),
		calls:        calls,
		finishReason: finishReason,
		usage:        usage,
		err:          err,
	}
}
