package agent

import (
	"sync/atomic"

	"win7harness/internal/llm"
)

// Tokenizer 是可选的、模型相关的 token 计数器。
// 未设置时所有估算走下面的 CJK/ASCII 启发式。
type Tokenizer interface {
	Count(string) int
}

type tokenizerState struct{ tk Tokenizer }

var activeTokenizer atomic.Value

func init() { activeTokenizer.Store(tokenizerState{}) }

// SetTokenizer 设置当前进程使用的模型 tokenizer；传 nil 回到启发式估算。
// 一个桌面实例同一时刻只跑一个主模型，因此用全局状态即可。
func SetTokenizer(t Tokenizer) { activeTokenizer.Store(tokenizerState{tk: t}) }

func currentTokenizer() Tokenizer {
	return activeTokenizer.Load().(tokenizerState).tk
}

// Token 估算：不同脚本的字符/token 比例差异很大。
// 统一按 2.5 字符/token 会把大量中文低估（中文常常 1 字符≈1 token），
// 也会把英文高估；这里按 CJK / 非 CJK 分开估，宁可略保守。
const (
	tokensPerCJKChar   = 1.25
	tokensPerASCIIChar = 3.6
)

// EstimateTokens 是 estimateTokens 的导出版本，供 app/UI 与测试直接调用。
// 若通过 SetTokenizer 设置了模型 tokenizer，则返回它的真实计数；否则是保守估算。
func EstimateTokens(s string) int { return estimateTokens(s) }

func isCJK(r rune) bool {
	switch {
	case r >= 0x2E80 && r <= 0x9FFF: // CJK 部首、标点、汉字
		return true
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	case r >= 0x3040 && r <= 0x30FF: // 日文假名
		return true
	case r >= 0xAC00 && r <= 0xD7AF: // 韩文
		return true
	case r >= 0xFF00 && r <= 0xFFEF: // 全角字符
		return true
	default:
		return false
	}
}

// estimateTokens 估算一段文本的 token 数。
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	if tk := currentTokenizer(); tk != nil {
		if n := tk.Count(s); n >= 0 {
			return n
		}
	}
	cjk, other := 0, 0
	for _, r := range s {
		if isCJK(r) {
			cjk++
		} else {
			other++
		}
	}
	n := int(float64(cjk)/tokensPerCJKChar + float64(other)/tokensPerASCIIChar)
	if n < 1 {
		n = 1
	}
	return n
}

// estimateMessageTokens 估算一条消息的 token 成本（含工具参数与多模态文本）。
func estimateMessageTokens(m *llm.Message) int {
	// Reasoning 不进入后续请求（见 llm.Message.MarshalJSON），也不计预算。
	n := estimateTokens(m.Content) + 8
	for _, tc := range m.ToolCalls {
		n += estimateTokens(tc.Function.Arguments) + 6
	}
	for _, p := range m.Parts {
		switch p.Type {
		case "image_url":
			// 图片按固定视觉 token 粗估；具体值因模型而异，这里只用于预算。
			n += 800
		default:
			n += estimateTokens(p.Text)
		}
	}
	return n
}

// estimateMessagesTokens 估算一组消息的 token 成本。
func estimateMessagesTokens(msgs []llm.Message) int {
	total := 0
	for i := range msgs {
		total += estimateMessageTokens(&msgs[i])
	}
	return total
}

// EstimateMessageTokens 是给 app 层会话持久化裁剪用的导出版本。
func EstimateMessageTokens(m *llm.Message) int { return estimateMessageTokens(m) }

// EstimateMessagesTokens 是给 app 层会话持久化裁剪用的导出版本。
func EstimateMessagesTokens(msgs []llm.Message) int { return estimateMessagesTokens(msgs) }

// calibratedTokens 把本地估算按真实 prompt_tokens 的平滑比例校正。
// 只在压缩/裁剪预算里使用；UI 展示的“估算 token”仍保留原始估算，便于对照。
func (e *Engine) calibratedTokens(n int) int {
	return e.usageLedger.calibrated(n)
}

// calibratePromptTokens 用一次真实请求的 prompt_tokens 校准估算器。
// 采样比例限制在 0.5~2.0，避免网关把缓存/工具定义算进出口时把预算带偏。
func (e *Engine) calibratePromptTokens(msgs []llm.Message, usage llm.Usage) {
	if usage.PromptTokens <= 0 {
		return
	}
	est := estimateMessagesTokens(msgs) + e.ToolDefsTokens()
	if est <= 0 {
		return
	}
	sample := float64(usage.PromptTokens) / float64(est)
	if sample < 0.5 {
		sample = 0.5
	}
	if sample > 2.0 {
		sample = 2.0
	}
	e.usageLedger.observeSample(sample)
}

// TokenCalibration 返回当前估算校正比例与样本数；1.0/0 表示尚未校准。
func (e *Engine) TokenCalibration() (bias float64, samples int) {
	return e.usageLedger.calibration()
}
