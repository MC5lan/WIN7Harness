package core

import (
	"sync"
	"time"
)

// Phase 是观测事件的阶段。
const (
	PhaseActionStart = "action.start"
	PhaseActionEnd   = "action.end"
)

// AuditResult 是审计事件的结果分类。
type AuditResult string

const (
	AuditResultAllowed AuditResult = "allowed"
	AuditResultDenied  AuditResult = "denied"
	AuditResultSuccess AuditResult = "success"
	AuditResultFailed  AuditResult = "failed"
)

// AuditEvent 是路径策略与本地文件操作的固定字段审计记录。
//
// 只包含固定字段，不承载路径、URL 或凭据等可变内容；所有 JSON 字段始终输出，
// 包括允许事件中的空 ErrorCode。
type AuditEvent struct {
	Timestamp time.Time     `json:"timestamp"`
	Action    string        `json:"action"`
	Duration  time.Duration `json:"duration"`
	Result    AuditResult   `json:"result"`
	ErrorCode Code          `json:"error_code"`
	TargetID  string        `json:"target"`
	PageID    string        `json:"page"`
	FrameID   string        `json:"frame"`
}

// AuditSink 接收结构化审计事件；实现必须并发安全。
type AuditSink interface {
	OnAudit(AuditEvent)
}

// ActionEvent 是一个动作的观测记录。
//
// 字段固定，供 NFR-8（结构化日志）与 M6 trace 直接复用：
//   - TargetID / PageID / FrameID 对应 NFR-8 要求的 target/page/frame 标识，
//     多进程（OOPIF）与多标签下靠它们归因（SPEC-024 AC-1）；
//   - StepName 来自 ActionOptions.StepName，M6 trace 用它做步骤对齐，
//     不允许在实现里被静默丢弃；
//   - ErrorCode 为空表示成功，否则是稳定错误码（见 errors.go）。
type ActionEvent struct {
	Phase     string
	Action    string
	StepName  string
	Selector  string
	TargetID  string
	PageID    string
	FrameID   string
	Duration  time.Duration
	ErrorCode Code
	Meta      map[string]string
}

// Observer 接收动作级观测事件。
//
// 实现必须是并发安全的：多 page 并行时 OnAction 会从不同 goroutine 进入
// （SPEC-024 AC-1：两页并行点击 100 次不串事件）。core.Recorder 已按此实现。
type Observer interface {
	OnAction(ActionEvent)
}

// NopObserver 是默认实现，丢弃全部事件。
type NopObserver struct{}

// OnAction 实现 Observer。
func (NopObserver) OnAction(ActionEvent) {}

// OnAudit 实现 AuditSink。
func (NopObserver) OnAudit(AuditEvent) {}

// Recorder 是测试与调试用的内存 Observer。
//
// 与 Observer 的约定一致：并发安全，可被多个 page 同时调用
// （此前实现无锁，`go test -race` 在并行 page 场景会报 DATA RACE）。
type Recorder struct {
	mu     sync.Mutex
	events []ActionEvent
	audits []AuditEvent
}

// OnAction 记录事件。
func (r *Recorder) OnAction(ev ActionEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

// Events 返回已记录事件的副本。
func (r *Recorder) Events() []ActionEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ActionEvent, len(r.events))
	copy(out, r.events)
	return out
}

// OnAudit 记录审计事件。
func (r *Recorder) OnAudit(ev AuditEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.audits = append(r.audits, ev)
}

// Audits 返回已记录审计事件的副本。
func (r *Recorder) Audits() []AuditEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]AuditEvent, len(r.audits))
	copy(out, r.audits)
	return out
}

// Reset 清空动作与审计记录。
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = nil
	r.audits = nil
}
