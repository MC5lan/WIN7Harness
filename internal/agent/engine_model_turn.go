package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"win7harness/internal/core"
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
	// 新的一轮模型调用开始：取消上一轮结束后等待中的自动记忆沉淀。
	e.cancelAutoMemory()
	var content, reasoning strings.Builder
	var calls []pendingCall
	finishReason := ""

	e.emit(Event{Kind: "status", Text: "思考中…"})
	start := time.Now()
	defs := e.toolDefsForTurn()
	inputTokens := e.calibratedTokens(estimateMessagesTokens(msgs) + estimateToolDefsTokens(defs))
	if inputTokens+128 >= e.contextWindow() {
		return modelTurn{err: fmt.Errorf("上下文超出模型窗口（估算 %d/%d token，含工具定义）；请先 /compact、缩小提示或换更大上下文模型", inputTokens, e.contextWindow())}
	}
	var (
		firstAt         time.Time
		curPhase        string
		phaseStart      time.Time
		lastEventAt     time.Time
		ttftMs          int64
		reasoningMs     int64
		textMs          int64
		toolArgMs       int64
		reasoningBlocks int
		textBlocks      int
		turnSpans       []TimingSpan
	)
	flushPhase := func(until time.Time) {
		if curPhase == "" || phaseStart.IsZero() {
			return
		}
		d := until.Sub(phaseStart).Milliseconds()
		if d > 0 {
			switch curPhase {
			case "reasoning":
				reasoningMs += d
			case "text":
				textMs += d
			}
			turnSpans = append(turnSpans, TimingSpan{
				Kind:    curPhase,
				StartMs: phaseStart.UnixMilli(),
				EndMs:   until.UnixMilli(),
			})
		}
		curPhase = ""
		phaseStart = time.Time{}
	}
	onPhase := func(kind string) {
		now := time.Now()
		if firstAt.IsZero() {
			firstAt = now
			if d := now.Sub(start).Milliseconds(); d > 0 {
				ttftMs = d
				turnSpans = append(turnSpans, TimingSpan{
					Kind:    "ttft",
					StartMs: start.UnixMilli(),
					EndMs:   now.UnixMilli(),
				})
			}
		}
		if curPhase != kind {
			flushPhase(now)
			curPhase = kind
			phaseStart = now
			if kind == "reasoning" {
				reasoningBlocks++
			} else if kind == "text" {
				textBlocks++
			}
		}
		lastEventAt = now
	}

	maxOut := e.maxOutputTokens()
	if available := e.contextWindow() - inputTokens - 128; maxOut > available {
		maxOut = available
	}
	usage, err := e.Client.Chat(ctx, msgs, defs, e.Temp, maxOut, llm.Handlers{
		OnReasoning: func(s string) {
			onPhase("reasoning")
			reasoning.WriteString(s)
			e.emit(Event{Kind: "reasoning", Text: s})
		},
		OnContent: func(s string) {
			onPhase("text")
			content.WriteString(s)
			e.emit(Event{Kind: "content", Text: s})
		},
		OnToolCallExt: func(tc llm.ToolCall) {
			calls = append(calls, pendingCall{
				id:        tc.ID,
				name:      tc.Function.Name,
				args:      tc.Function.Arguments,
				signature: tc.ThoughtSignature,
			})
		},
		OnFinish: func(reason string) {
			finishReason = reason
		},
	})
	end := time.Now()
	totalDur := end.Sub(start)
	totalMs := totalDur.Milliseconds()
	toolArgBlocks := len(calls)
	if len(calls) > 0 {
		if firstAt.IsZero() {
			if totalMs > 0 {
				ttftMs = totalMs / 2
				toolArgMs = totalMs - ttftMs
				if ttftMs > 0 {
					turnSpans = append(turnSpans, TimingSpan{
						Kind:    "ttft",
						StartMs: start.UnixMilli(),
						EndMs:   start.UnixMilli() + ttftMs,
					})
				}
				if toolArgMs > 0 {
					turnSpans = append(turnSpans, TimingSpan{
						Kind:    "toolarg",
						StartMs: start.UnixMilli() + ttftMs,
						EndMs:   end.UnixMilli(),
					})
				}
			}
		} else {
			if lastEventAt.IsZero() {
				lastEventAt = firstAt
			}
			flushPhase(lastEventAt)
			if d := end.Sub(lastEventAt).Milliseconds(); d > 0 {
				toolArgMs = d
				turnSpans = append(turnSpans, TimingSpan{
					Kind:    "toolarg",
					StartMs: lastEventAt.UnixMilli(),
					EndMs:   end.UnixMilli(),
				})
			}
		}
	} else {
		if firstAt.IsZero() {
			if totalMs > 0 {
				ttftMs = totalMs
				turnSpans = append(turnSpans, TimingSpan{
					Kind:    "ttft",
					StartMs: start.UnixMilli(),
					EndMs:   end.UnixMilli(),
				})
			}
		} else {
			flushPhase(end)
		}
	}
	// 这一段是"模型在想"，与工具耗时分开记。
	// 服务端 usage 在多轮/思考模型下经常不含 reasoning token，直接用它会把 tok/s 算成个位数；
	// 这里按实际流出的思考+正文估算 token，并只除以思考+输出时间（不含工具参数等待）。
	outTokens := estimateTokens(reasoning.String()) + estimateTokens(content.String())
	e.recordModelTurn(totalDur, usage.CompletionTokens, modelTurnTiming{
		ttftMs:          ttftMs,
		reasoningMs:     reasoningMs,
		textMs:          textMs,
		toolArgMs:       toolArgMs,
		reasoningBlocks: reasoningBlocks,
		textBlocks:      textBlocks,
		toolArgBlocks:   toolArgBlocks,
		outTokens:       outTokens,
		spans:           turnSpans,
	})
	// 用真实 prompt_tokens 校准本地估算。
	e.calibratePromptTokens(msgs, usage)

	// 思考的观测：只在日志里留摘要（长度/段数），不落全文。
	// 没有这行，事后无法区分“模型没吐思考”和“harness 丢了思考”。
	if n := reasoning.Len(); n > 0 {
		core.Logf("agent: 模型思考 %d 字节 / %d 段（finish=%q）", n, reasoningBlocks, finishReason)
	} else {
		core.Logf("agent: 模型本轮无思考（finish=%q content=%d tools=%d）", finishReason, content.Len(), len(calls))
	}
	e.logReasoning(reasoning.Len(), reasoningBlocks, finishReason)

	return modelTurn{
		content:      content.String(),
		reasoning:    reasoning.String(),
		calls:        calls,
		finishReason: finishReason,
		usage:        usage,
		err:          err,
	}
}
