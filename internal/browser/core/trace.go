package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// Trace 文档版本与默认上限（M6，SPEC-065）。
const (
	TraceVersion                  = "1.0"
	TraceCreatorName              = "win7harness"
	TraceCreatorVersion           = "1.0"
	DefaultTraceMaxEvents         = 2000
	DefaultTraceMaxSteps          = 200
	DefaultTraceMaxNetworkEntries = 500
	MaxTraceEvents                = 10000
	MaxTraceSteps                 = 2000
	MaxTraceNetwork               = 5000
	TraceDOMExcerptMaxBytes       = 8 << 10
)

// Trace 时间线事件类型。
const (
	TraceEventActionStart      = "action.start"
	TraceEventActionEnd        = "action.end"
	TraceEventNavigation       = "navigation"
	TraceEventLoad             = "load"
	TraceEventDOMContentLoaded = "domcontentloaded"
	TraceEventConsole          = "console"
	TraceEventPageError        = "pageerror"
	TraceEventDialog           = "dialog"
)

var validTraceEventTypes = map[string]bool{
	TraceEventActionStart:      true,
	TraceEventActionEnd:        true,
	TraceEventNavigation:       true,
	TraceEventLoad:             true,
	TraceEventDOMContentLoaded: true,
	TraceEventConsole:          true,
	TraceEventPageError:        true,
	TraceEventDialog:           true,
}

// TraceOptions 是单次 Trace 录制参数。零值是合法默认：有界上限开启、采集截图与 DOM。
type TraceOptions struct {
	MaxEvents         int  `json:"max_events,omitempty"`
	MaxSteps          int  `json:"max_steps,omitempty"`
	MaxNetworkEntries int  `json:"max_network_entries,omitempty"`
	SkipScreenshots   bool `json:"skip_screenshots,omitempty"`
	SkipDOM           bool `json:"skip_dom,omitempty"`
}

// Normalize 补齐默认值并校验范围。
func (o TraceOptions) Normalize() (TraceOptions, error) {
	if o.MaxEvents < 0 || o.MaxEvents > MaxTraceEvents {
		return TraceOptions{}, fmt.Errorf("Trace MaxEvents 必须在 0..%d 之间", MaxTraceEvents)
	}
	if o.MaxSteps < 0 || o.MaxSteps > MaxTraceSteps {
		return TraceOptions{}, fmt.Errorf("Trace MaxSteps 必须在 0..%d 之间", MaxTraceSteps)
	}
	if o.MaxNetworkEntries < 0 || o.MaxNetworkEntries > MaxTraceNetwork {
		return TraceOptions{}, fmt.Errorf("Trace MaxNetworkEntries 必须在 0..%d 之间", MaxTraceNetwork)
	}
	if o.MaxEvents == 0 {
		o.MaxEvents = DefaultTraceMaxEvents
	}
	if o.MaxSteps == 0 {
		o.MaxSteps = DefaultTraceMaxSteps
	}
	if o.MaxNetworkEntries == 0 {
		o.MaxNetworkEntries = DefaultTraceMaxNetworkEntries
	}
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o TraceOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// TraceCreator 标识生成工具。
type TraceCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// TraceEvent 是 Trace 时间线中的一条事件。
type TraceEvent struct {
	Seq        int               `json:"seq"`
	Time       time.Time         `json:"time"`
	Type       string            `json:"type"`
	Action     string            `json:"action,omitempty"`
	Step       int               `json:"step,omitempty"`
	StepName   string            `json:"step_name,omitempty"`
	Selector   string            `json:"selector,omitempty"`
	URL        string            `json:"url,omitempty"`
	TargetID   string            `json:"target_id,omitempty"`
	PageID     string            `json:"page_id,omitempty"`
	FrameID    string            `json:"frame_id,omitempty"`
	DurationMS float64           `json:"duration_ms,omitempty"`
	ErrorCode  Code              `json:"error_code,omitempty"`
	Message    string            `json:"message,omitempty"`
	Meta       map[string]string `json:"meta,omitempty"`
}

// TraceStep 是一个 locator 动作步骤的采集快照。
type TraceStep struct {
	Index           int               `json:"index"`
	Action          string            `json:"action"`
	StepName        string            `json:"step_name,omitempty"`
	Selector        string            `json:"selector,omitempty"`
	TargetID        string            `json:"target_id,omitempty"`
	PageID          string            `json:"page_id,omitempty"`
	FrameID         string            `json:"frame_id,omitempty"`
	URL             string            `json:"url,omitempty"`
	StartedAt       time.Time         `json:"started_at"`
	DurationMS      float64           `json:"duration_ms"`
	Success         bool              `json:"success"`
	ErrorCode       Code              `json:"error_code,omitempty"`
	Meta            map[string]string `json:"meta,omitempty"`
	Screenshot      string            `json:"screenshot,omitempty"`
	ScreenshotError string            `json:"screenshot_error,omitempty"`
	DOMFile         string            `json:"dom_file,omitempty"`
	DOMExcerpt      string            `json:"dom_excerpt,omitempty"`
	DOMError        string            `json:"dom_error,omitempty"`
	ConsoleCount    int               `json:"console_count"`
	ConsoleTail     []string          `json:"console_tail,omitempty"`
	NetworkCount    int               `json:"network_count"`
	NetworkBrief    []string          `json:"network_brief,omitempty"`
}

// TraceNetworkEntry 是网络摘要条目（不含请求头/响应体与敏感原值）。
type TraceNetworkEntry struct {
	RequestID         string    `json:"request_id,omitempty"`
	Method            string    `json:"method,omitempty"`
	URL               string    `json:"url,omitempty"`
	ResourceType      string    `json:"resource_type,omitempty"`
	Status            int       `json:"status,omitempty"`
	MIMEType          string    `json:"mime_type,omitempty"`
	Failed            bool      `json:"failed,omitempty"`
	ErrorText         string    `json:"error_text,omitempty"`
	StartedAt         time.Time `json:"started_at"`
	DurationMS        float64   `json:"duration_ms,omitempty"`
	EncodedDataLength float64   `json:"encoded_data_length,omitempty"`
}

// TraceSummary 是 Trace 的统计摘要。
type TraceSummary struct {
	Events          int       `json:"events"`
	Steps           int       `json:"steps"`
	Screenshots     int       `json:"screenshots"`
	DOMSnapshots    int       `json:"dom_snapshots"`
	Console         int       `json:"console"`
	PageErrors      int       `json:"page_errors"`
	Navigations     int       `json:"navigations"`
	Network         int       `json:"network"`
	NetworkFailures int       `json:"network_failures"`
	DroppedEvents   int       `json:"dropped_events"`
	DroppedSteps    int       `json:"dropped_steps"`
	DroppedNetwork  int       `json:"dropped_network"`
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	DurationMS      float64   `json:"duration_ms"`
}

// TraceDocument 是 trace.json 的根结构。
type TraceDocument struct {
	Version   string              `json:"version"`
	Creator   TraceCreator        `json:"creator"`
	StartedAt time.Time           `json:"started_at"`
	EndedAt   time.Time           `json:"ended_at"`
	PageID    string              `json:"page_id,omitempty"`
	TargetID  string              `json:"target_id,omitempty"`
	URL       string              `json:"url,omitempty"`
	Title     string              `json:"title,omitempty"`
	Options   TraceOptions        `json:"options"`
	Steps     []TraceStep         `json:"steps"`
	Events    []TraceEvent        `json:"events"`
	Network   []TraceNetworkEntry `json:"network"`
	Summary   TraceSummary        `json:"summary"`
}

// SummaryOf 按文档内容计算统计摘要（保留 Dropped* 计数）。
func (d TraceDocument) SummaryOf() TraceSummary {
	s := TraceSummary{
		DroppedEvents:  d.Summary.DroppedEvents,
		DroppedSteps:   d.Summary.DroppedSteps,
		DroppedNetwork: d.Summary.DroppedNetwork,
		StartedAt:      d.StartedAt,
		EndedAt:        d.EndedAt,
	}
	s.Events = len(d.Events)
	s.Steps = len(d.Steps)
	s.Network = len(d.Network)
	for _, st := range d.Steps {
		if st.Screenshot != "" {
			s.Screenshots++
		}
		if st.DOMFile != "" {
			s.DOMSnapshots++
		}
	}
	for _, ev := range d.Events {
		switch ev.Type {
		case TraceEventConsole:
			s.Console++
		case TraceEventPageError:
			s.PageErrors++
		case TraceEventNavigation:
			s.Navigations++
		}
	}
	for _, ne := range d.Network {
		if ne.Failed {
			s.NetworkFailures++
		}
	}
	if !d.StartedAt.IsZero() && !d.EndedAt.IsZero() && !d.EndedAt.Before(d.StartedAt) {
		s.DurationMS = float64(d.EndedAt.Sub(d.StartedAt)) / float64(time.Millisecond)
	}
	return s
}

func traceZipPathSafe(p string) error {
	if p == "" || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") {
		return errors.New("zip 内路径必须是安全相对路径")
	}
	if path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "/../") {
		return errors.New("zip 内路径不能包含 .. 或未规范化段")
	}
	return nil
}

// Validate 校验 Trace 文档结构、事件序号、步骤索引与摘要一致性。
func (d TraceDocument) Validate() error {
	if d.Version != TraceVersion {
		return fmt.Errorf("Trace 版本 %q 不受支持", d.Version)
	}
	if strings.TrimSpace(d.Creator.Name) == "" || strings.TrimSpace(d.Creator.Version) == "" {
		return errors.New("Trace creator 不能为空")
	}
	if !d.StartedAt.IsZero() && !d.EndedAt.IsZero() && d.EndedAt.Before(d.StartedAt) {
		return errors.New("Trace EndedAt 不能早于 StartedAt")
	}
	if _, err := d.Options.Normalize(); err != nil {
		return err
	}
	for i, step := range d.Steps {
		if step.Index != i+1 {
			return fmt.Errorf("Trace 步骤索引不连续：第 %d 项为 %d", i+1, step.Index)
		}
		if strings.TrimSpace(step.Action) == "" {
			return fmt.Errorf("Trace 步骤 #%d 缺少 action", step.Index)
		}
		if step.DurationMS < 0 {
			return fmt.Errorf("Trace 步骤 #%d DurationMS 不能为负数", step.Index)
		}
		if step.ConsoleCount < 0 || step.NetworkCount < 0 {
			return fmt.Errorf("Trace 步骤 #%d 摘要计数不能为负数", step.Index)
		}
		if step.Screenshot != "" {
			if err := traceZipPathSafe(step.Screenshot); err != nil {
				return fmt.Errorf("Trace 步骤 #%d Screenshot：%w", step.Index, err)
			}
		}
		if step.DOMFile != "" {
			if err := traceZipPathSafe(step.DOMFile); err != nil {
				return fmt.Errorf("Trace 步骤 #%d DOMFile：%w", step.Index, err)
			}
		}
	}
	for i, ev := range d.Events {
		if ev.Seq != i+1 {
			return fmt.Errorf("Trace 事件序号不连续：第 %d 项为 %d", i+1, ev.Seq)
		}
		if !validTraceEventTypes[ev.Type] {
			return fmt.Errorf("Trace 事件 #%d 类型 %q 不受支持", ev.Seq, ev.Type)
		}
		if ev.DurationMS < 0 {
			return fmt.Errorf("Trace 事件 #%d DurationMS 不能为负数", ev.Seq)
		}
	}
	for i, ne := range d.Network {
		if ne.DurationMS < 0 || ne.EncodedDataLength < 0 || ne.Status < 0 {
			return fmt.Errorf("Trace 网络条目 #%d 含负数统计", i)
		}
	}
	if d.Summary.DroppedEvents < 0 || d.Summary.DroppedSteps < 0 || d.Summary.DroppedNetwork < 0 {
		return errors.New("Trace Dropped* 计数不能为负数")
	}
	computed := d.SummaryOf()
	if d.Summary.Events != computed.Events || d.Summary.Steps != computed.Steps ||
		d.Summary.Screenshots != computed.Screenshots || d.Summary.DOMSnapshots != computed.DOMSnapshots ||
		d.Summary.Console != computed.Console || d.Summary.PageErrors != computed.PageErrors ||
		d.Summary.Navigations != computed.Navigations || d.Summary.Network != computed.Network ||
		d.Summary.NetworkFailures != computed.NetworkFailures {
		return errors.New("Trace 摘要与文档内容计数不一致")
	}
	return nil
}

// ValidateTraceDocument 解析 trace.json 并校验文档与预期摘要一致。
func ValidateTraceDocument(data []byte, summary TraceSummary) error {
	if len(data) == 0 {
		return errors.New("Trace 数据为空")
	}
	var doc TraceDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("Trace JSON 解析失败: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return err
	}
	computed := doc.SummaryOf()
	if computed.Events != summary.Events || computed.Steps != summary.Steps ||
		computed.Screenshots != summary.Screenshots || computed.DOMSnapshots != summary.DOMSnapshots ||
		computed.Console != summary.Console || computed.PageErrors != summary.PageErrors ||
		computed.Navigations != summary.Navigations || computed.Network != summary.Network ||
		computed.NetworkFailures != summary.NetworkFailures {
		return errors.New("Trace 摘要与预期统计不一致")
	}
	if computed.DroppedEvents != summary.DroppedEvents || computed.DroppedSteps != summary.DroppedSteps ||
		computed.DroppedNetwork != summary.DroppedNetwork {
		return errors.New("Trace 丢弃计数与预期不一致")
	}
	return nil
}

// TraceExportOptions 是 Trace 显式导出的参数。
type TraceExportOptions struct {
	Path    string `json:"path"`
	FrameID string `json:"frame_id,omitempty"`
}

// Normalize 校验导出路径输入。
func (o TraceExportOptions) Normalize() (TraceExportOptions, error) {
	if strings.TrimSpace(o.Path) == "" {
		return TraceExportOptions{}, errors.New("Trace 导出路径不能为空")
	}
	if strings.ContainsRune(o.Path, 0) {
		return TraceExportOptions{}, errors.New("Trace 导出路径包含非法空字符")
	}
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o TraceExportOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// TraceResult 是落盘并校验完成的 Trace 产物记录。
type TraceResult struct {
	Path     string         `json:"path"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256"`
	Artifact ArtifactRecord `json:"artifact"`
	Summary  TraceSummary   `json:"summary"`
}

// Validate 校验 Trace 结果字段与统一产物记录一致性。
func (r TraceResult) Validate() error {
	if r.Size <= 0 {
		return errors.New("Trace 字节数必须大于 0")
	}
	if r.Summary.Events < 0 || r.Summary.Steps < 0 || r.Summary.Network < 0 ||
		r.Summary.DroppedEvents < 0 || r.Summary.DroppedSteps < 0 || r.Summary.DroppedNetwork < 0 {
		return errors.New("Trace 统计不能为负数")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("Trace 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactTrace, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 {
		return errors.New("Trace SHA256 必须是统一的小写十六进制字符串")
	}
	if r.Artifact != artifact {
		return errors.New("Trace 结果与产物记录不一致")
	}
	return nil
}

// TraceRecorder 是 M6 Trace 采集与导出的可选 Page 扩展接口。
type TraceRecorder interface {
	StartTrace(ctx context.Context, opt TraceOptions) error
	StopTrace(ctx context.Context) (TraceSummary, error)
	ExportTrace(ctx context.Context, opt TraceExportOptions) (TraceResult, error)
}
