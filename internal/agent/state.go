package agent

import (
	"context"
	"strings"
	"sync"
	"time"

	"win7harness/internal/llm"
	"win7harness/internal/tools"
)

// Engine 的状态按职责拆成若干组件，嵌入 Engine 以保持现有字段
// 访问方式（e.Messages / e.tokIn / e.verifyMu ...）不变。
// 这样后续可以逐个把方法迁到组件上，而不必一次改完 100+ 个调用点。
//
// 这几个组件仍然是同一把锁保护自己的字段；Engine 不再直接持有
// 9 组互不相关的状态。

// stopReason 记录当前 turn 被取消的原因：用户点停止还是生成途中插话。
// 两者的收尾语义不同（插话要保留截断草稿并接着跑新一轮）。
type stopReason int

const (
	stopNone stopReason = iota
	stopUser
	stopSteer
)

// steerRequest 是一次已被接受的插话请求，由 runAsync 在旧调用返回后消费。
type steerRequest struct {
	text      string
	msg       llm.Message
	newTurnID string
}

type sessionState struct {
	mu       sync.Mutex
	Messages []llm.Message
	cancel   context.CancelFunc
	running  bool

	// 以下字段同受 mu 保护。
	// finishing 表示已决定不再续跑，仍持有本轮直到回调、钩子和日志收尾完成。
	finishing bool
	// turnID 是当前（或最近一次）用户请求的标识，随事件下发供界面隔离新旧流。
	turnID  string
	turnSeq uint64
	// stopReason 记录当前 turn 的取消原因；stopSteer 时 pendingSteer 非空。
	stopReason   stopReason
	pendingSteer *steerRequest
	// pendingSoftSteer 是工具执行阶段收到的软转向请求（不取消当前工具，
	// 等当前工具收尾后在下一次模型调用前消费）。
	pendingSoftSteer *steerRequest
	// inToolPhase 表示引擎当前处于工具执行阶段（受 mu 保护）。
	inToolPhase bool
	// userStopped 记录最近一轮是否由用户主动停止结束；在下一次 Send/Retry 时清零。
	userStopped bool
	// resetGen 在 Reset/LoadHistory 时递增，防止耗时后台操作（如 Compact）把旧会话写回新会话。
	resetGen uint64
}

func (s *sessionState) reset() {
	s.mu.Lock()
	s.Messages = nil
	s.cancel = nil
	s.running = false
	s.finishing = false
	s.turnID = ""
	s.stopReason = stopNone
	s.pendingSteer = nil
	s.pendingSoftSteer = nil
	s.inToolPhase = false
	s.userStopped = false
	s.resetGen++
	// turnSeq 故意不归零：避免同一引擎实例里 turn_id 复用，导致旧页面的迟到帧误匹配。
	s.mu.Unlock()
}

type usageLedger struct {
	usageMu sync.Mutex
	tokIn   int
	tokOut  int
	turns   int
	// tokenBias 是“真实 prompt_tokens / 本地估算”的平滑比例；
	// 0 表示尚未校准（按 1.0 处理）。只用于压缩/裁剪预算，不改变成本账本。
	tokenBias    float64
	tokenSamples int
	// 提示缓存命中量（跨轮），用于成本看板算“缓存省了多少”。
	tokCached int
	tokCacheW int
	// 快速模型（压缩/只读子代理）的用量单独记账。
	fastTokIn  int
	fastTokOut int
	fastTurns  int
	// 子代理用量单独累计。
	subTokIn  int
	subTokOut int
	subTurns  int
	// 子代理里命中的快速模型 token。
	subFastTokIn  int
	subFastTokOut int
}

func (u *usageLedger) addMain(us llm.Usage) {
	u.usageMu.Lock()
	u.tokIn += us.PromptTokens
	u.tokOut += us.CompletionTokens
	u.tokCached += us.CachedTokens
	u.tokCacheW += us.CacheWriteTokens
	u.turns++
	u.usageMu.Unlock()
}

func (u *usageLedger) addFast(us llm.Usage) {
	u.usageMu.Lock()
	u.fastTokIn += us.PromptTokens
	u.fastTokOut += us.CompletionTokens
	u.fastTurns++
	u.usageMu.Unlock()
}

func (u *usageLedger) addSub(prompt, completion, fastIn, fastOut, turns int) {
	u.usageMu.Lock()
	u.subTokIn += prompt
	u.subTokOut += completion
	u.subFastTokIn += fastIn
	u.subFastTokOut += fastOut
	u.subTurns += turns
	u.usageMu.Unlock()
}

func (u *usageLedger) usage() (tokIn, tokOut, turns int) {
	u.usageMu.Lock()
	defer u.usageMu.Unlock()
	return u.tokIn, u.tokOut, u.turns
}

func (u *usageLedger) fastUsage() (int, int, int) {
	u.usageMu.Lock()
	defer u.usageMu.Unlock()
	return u.fastTokIn, u.fastTokOut, u.fastTurns
}

func (u *usageLedger) subUsage() (int, int, int) {
	u.usageMu.Lock()
	defer u.usageMu.Unlock()
	return u.subTokIn, u.subTokOut, u.subTurns
}

func (u *usageLedger) turnCount() int {
	u.usageMu.Lock()
	defer u.usageMu.Unlock()
	return u.turns
}

func (u *usageLedger) calibrated(n int) int {
	if n <= 0 {
		return n
	}
	u.usageMu.Lock()
	bias := u.tokenBias
	u.usageMu.Unlock()
	if bias <= 0 {
		return n
	}
	return int(float64(n)*bias + 0.5)
}

func (u *usageLedger) observeSample(sample float64) {
	u.usageMu.Lock()
	if u.tokenBias <= 0 {
		u.tokenBias = sample
	} else {
		u.tokenBias = 0.7*u.tokenBias + 0.3*sample
	}
	u.tokenSamples++
	u.usageMu.Unlock()
}

func (u *usageLedger) calibration() (bias float64, samples int) {
	u.usageMu.Lock()
	defer u.usageMu.Unlock()
	if u.tokenBias <= 0 {
		return 1, u.tokenSamples
	}
	return u.tokenBias, u.tokenSamples
}

func (u *usageLedger) reset() {
	u.usageMu.Lock()
	u.tokIn, u.tokOut, u.turns = 0, 0, 0
	u.tokenBias, u.tokenSamples = 0, 0
	u.tokCached, u.tokCacheW = 0, 0
	u.fastTokIn, u.fastTokOut, u.fastTurns = 0, 0, 0
	u.subTokIn, u.subTokOut, u.subTurns = 0, 0, 0
	u.subFastTokIn, u.subFastTokOut = 0, 0
	u.usageMu.Unlock()
}

type turnState struct {
	verifyMu      sync.Mutex
	wroteThisTurn bool
	// autoVerifyTrusted 记录用户在 ask 模式下是否已批准本会话的自动验证。
	autoVerifyTrusted bool
	// changedPaths 是本轮写类工具涉及的文件；writeUntracked 表示无法定位。
	changedPaths   map[string]bool
	writeUntracked bool
	lastHitRate    float64
	curRound       int
	// compactCount 本次会话累计自动压缩次数。
	compactCount int
	// compactFailUntil 是摘要失败后的退避截止时间。
	compactFailUntil time.Time
}

func (t *turnState) markWrite(name string, paths ...string) {
	if name == "" || !tools.HasEffect(name, tools.EffectWrite) {
		return
	}
	t.verifyMu.Lock()
	t.wroteThisTurn = true
	if t.changedPaths == nil {
		t.changedPaths = map[string]bool{}
	}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p != "" {
			t.changedPaths[p] = true
		}
	}
	if len(paths) == 0 {
		t.writeUntracked = true
	}
	t.verifyMu.Unlock()
}

func (t *turnState) changed() []string {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	if t.writeUntracked || len(t.changedPaths) == 0 {
		return nil
	}
	out := make([]string, 0, len(t.changedPaths))
	for p := range t.changedPaths {
		out = append(out, p)
	}
	return out
}

func (t *turnState) resetWrite() {
	t.verifyMu.Lock()
	t.wroteThisTurn = false
	t.changedPaths = nil
	t.writeUntracked = false
	t.verifyMu.Unlock()
}

func (t *turnState) wrote() bool {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.wroteThisTurn
}

func (t *turnState) round() int {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.curRound
}

func (t *turnState) setRound(n int) {
	t.verifyMu.Lock()
	t.curRound = n
	t.verifyMu.Unlock()
}

func (t *turnState) compactValue() int {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.compactCount
}

func (t *turnState) incCompact() {
	t.verifyMu.Lock()
	t.compactCount++
	t.verifyMu.Unlock()
}

func (t *turnState) compactRetry() time.Time {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.compactFailUntil
}

func (t *turnState) setCompactRetry(at time.Time) {
	t.verifyMu.Lock()
	t.compactFailUntil = at
	t.verifyMu.Unlock()
}

func (t *turnState) trusted() bool {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.autoVerifyTrusted
}

func (t *turnState) trust() {
	t.verifyMu.Lock()
	t.autoVerifyTrusted = true
	t.verifyMu.Unlock()
}

func (t *turnState) setLastHit(r float64) {
	t.verifyMu.Lock()
	t.lastHitRate = r
	t.verifyMu.Unlock()
}

func (t *turnState) lastHit() float64 {
	t.verifyMu.Lock()
	defer t.verifyMu.Unlock()
	return t.lastHitRate
}

func (t *turnState) reset() {
	t.verifyMu.Lock()
	t.wroteThisTurn = false
	t.autoVerifyTrusted = false
	t.changedPaths = nil
	t.writeUntracked = false
	t.lastHitRate = 0
	t.curRound = 0
	t.compactCount = 0
	t.compactFailUntil = time.Time{}
	t.verifyMu.Unlock()
}

// TimingSpan 记录一次阶段性耗时片段，供时间线占比条展示。
type TimingSpan struct {
	Kind    string `json:"kind"` // ttft | reasoning | text | toolarg | tools | other
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
}

// TimingSnapshot 汇总会话的细分耗时与时间线片段。
type TimingSnapshot struct {
	WallMs          int64        `json:"wall_ms"`
	ModelMs         int64        `json:"model_ms"`
	TTFTMs          int64        `json:"ttft_ms"`
	GenMs           int64        `json:"gen_ms"`
	ReasoningMs     int64        `json:"reasoning_ms"`
	TextMs          int64        `json:"text_ms"`
	ToolArgMs       int64        `json:"tool_arg_ms"`
	ToolMs          int64        `json:"tool_ms"`
	ModelCalls      int          `json:"model_calls"`
	ReasoningBlocks int          `json:"reasoning_blocks"`
	TextBlocks      int          `json:"text_blocks"`
	ToolArgBlocks   int          `json:"tool_arg_blocks"`
	ToolCalls       int          `json:"tool_calls"`
	ModelTokens     int          `json:"model_tokens"`
	ModelOutTokens  int          `json:"model_out_tokens"`
	ModelOutMs      int64        `json:"model_out_ms"`
	SlowestModelMs  int64        `json:"slowest_model_ms"`
	Spans           []TimingSpan `json:"spans,omitempty"`
}

const maxTimingSpans = 400

type toolStatsState struct {
	toolMu          sync.Mutex
	toolStats       map[string]*ToolStat
	toolTotalMs     int64
	modelTotalMs    int64
	modelTokens     int
	modelOutTokens  int
	modelOutMs      int64
	slowestModelMs  int64
	ttftMs          int64
	genMs           int64
	reasoningMs     int64
	textMs          int64
	toolArgMs       int64
	modelCalls      int
	reasoningBlocks int
	textBlocks      int
	toolArgBlocks   int
	toolCalls       int
	spans           []TimingSpan
}

func (s *toolStatsState) reset() {
	s.toolMu.Lock()
	s.toolStats = nil
	s.toolTotalMs = 0
	s.modelTotalMs = 0
	s.modelTokens = 0
	s.modelOutTokens = 0
	s.modelOutMs = 0
	s.slowestModelMs = 0
	s.ttftMs = 0
	s.genMs = 0
	s.reasoningMs = 0
	s.textMs = 0
	s.toolArgMs = 0
	s.modelCalls = 0
	s.reasoningBlocks = 0
	s.textBlocks = 0
	s.toolArgBlocks = 0
	s.toolCalls = 0
	s.spans = nil
	s.toolMu.Unlock()
}

type toolCacheState struct {
	toolsMu    sync.Mutex
	toolsKey   string
	toolsCache []llm.ToolDef
	extraTools map[string]bool
}

func (s *toolCacheState) reset() {
	s.toolsMu.Lock()
	s.toolsKey = ""
	s.toolsCache = nil
	s.extraTools = nil
	s.toolsMu.Unlock()
}

type skillState struct {
	skillMu      sync.Mutex
	loadedSkills map[string]bool
	activeSkill  string
	activeBody   string
}

func (s *skillState) reset() {
	s.skillMu.Lock()
	s.loadedSkills = nil
	s.activeSkill = ""
	s.activeBody = ""
	s.skillMu.Unlock()
}

type promptState struct {
	promptMu         sync.Mutex
	promptStats      []PromptSection
	promptTotal      int
	lastPrompt       string
	prefixChars      int
	promptPrefixHash string
	prefixBreaks     int
}

func (s *promptState) reset() {
	s.promptMu.Lock()
	s.promptStats = nil
	s.promptTotal = 0
	s.lastPrompt = ""
	s.prefixChars = 0
	s.promptPrefixHash = ""
	s.prefixBreaks = 0
	s.promptMu.Unlock()
}

type contextCacheState struct {
	ctxMu     sync.Mutex
	ctxAt     time.Time
	ctxMsgs   int
	ctxTokens int
}

func (s *contextCacheState) reset() {
	s.ctxMu.Lock()
	s.ctxAt = time.Time{}
	s.ctxMsgs = 0
	s.ctxTokens = 0
	s.ctxMu.Unlock()
}

type imageBufferState struct {
	imgMu       sync.Mutex
	pendingImgs []string
}

func (s *imageBufferState) reset() {
	s.imgMu.Lock()
	s.pendingImgs = nil
	s.imgMu.Unlock()
}

type turnLogState struct {
	turnMu    sync.Mutex
	sessionID string
	turnLog   *TurnLog
}

func (s *turnLogState) reset() {
	s.turnMu.Lock()
	// 只放弃内存里的句柄，不删日志：崩溃恢复需要文件留在磁盘上。
	s.turnLog = nil
	s.turnMu.Unlock()
}
