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

// Recorder 是测试与调试用的内存 Observer。
//
// 与 Observer 的约定一致：并发安全，可被多个 page 同时调用
// （此前实现无锁，`go test -race` 在并行 page 场景会报 DATA RACE）。
type Recorder struct {
	mu     sync.Mutex
	events []ActionEvent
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

// Reset 清空记录。
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = nil
}
