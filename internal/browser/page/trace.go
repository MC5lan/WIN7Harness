package page

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const (
	traceCaptureTimeout  = 3 * time.Second
	traceConsoleTailMax  = 10
	traceNetworkBriefMax = 5
	traceEventMsgMax     = 2000
	traceMetaValueMax    = 256
)

// traceStepSettleDelay 让动作触发的异步网络/console 事件有短暂时间进入采集器；
// 仅在 Trace 录制中生效，测试可置 0。
var traceStepSettleDelay = 80 * time.Millisecond

var _ core.TraceRecorder = (*Page)(nil)

type traceState int

const (
	traceIdle traceState = iota
	traceRecording
	traceStopped
)

type traceActionToken struct {
	step        int
	startedAt   time.Time
	consoleMark int
	networkMark int
}

type traceRecorder struct {
	p *Page

	mu             sync.Mutex
	state          traceState
	opt            core.TraceOptions
	startedAt      time.Time
	endedAt        time.Time
	pageID         string
	targetID       string
	url            string
	title          string
	events         []core.TraceEvent
	droppedEvents  int
	steps          []core.TraceStep
	stepFiles      map[string][]byte
	stepsAllocated int
	droppedSteps   int
	network        []core.TraceNetworkEntry
	networkOrders  []int
	netIndex       map[string]int
	netOpen        map[string]time.Time
	networkStarted int
	droppedNetwork int
	consoleTotal   int
	consoleTail    []string
}

func newTraceRecorder(p *Page) *traceRecorder {
	return &traceRecorder{p: p, state: traceIdle, stepFiles: map[string][]byte{}}
}

func (r *traceRecorder) isRecording() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state == traceRecording
}

func traceActionSegment(action string) string {
	action = strings.TrimSpace(action)
	if action == "" {
		return "step"
	}
	return sanitizeArtifactSegment(strings.ToLower(action))
}

func redactMetaCopy(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	out := make(map[string]string, len(meta))
	for k, v := range meta {
		rk := truncateUTF8(redact.Text(k), 64)
		out[rk] = truncateUTF8(redact.Text(v), traceMetaValueMax)
	}
	return out
}

func cloneTraceSteps(in []core.TraceStep) []core.TraceStep {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.TraceStep, len(in))
	copy(out, in)
	for i := range out {
		if in[i].Meta != nil {
			out[i].Meta = make(map[string]string, len(in[i].Meta))
			for k, v := range in[i].Meta {
				out[i].Meta[k] = v
			}
		}
		out[i].ConsoleTail = append([]string(nil), in[i].ConsoleTail...)
		out[i].NetworkBrief = append([]string(nil), in[i].NetworkBrief...)
	}
	return out
}

func cloneTraceEvents(in []core.TraceEvent) []core.TraceEvent {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.TraceEvent, len(in))
	copy(out, in)
	for i := range out {
		if in[i].Meta != nil {
			out[i].Meta = make(map[string]string, len(in[i].Meta))
			for k, v := range in[i].Meta {
				out[i].Meta[k] = v
			}
		}
	}
	return out
}

func cloneTraceNetwork(in []core.TraceNetworkEntry) []core.TraceNetworkEntry {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.TraceNetworkEntry, len(in))
	copy(out, in)
	return out
}

// appendEventLocked 追加时间线事件；超限时丢弃新事件并计数。调用方持有 r.mu。
func (r *traceRecorder) appendEventLocked(ev core.TraceEvent) {
	if r.state != traceRecording {
		return
	}
	if len(r.events) >= r.opt.MaxEvents {
		r.droppedEvents++
		return
	}
	ev.Seq = len(r.events) + 1
	r.events = append(r.events, ev)
}

func (r *traceRecorder) pageURLRedacted() string {
	if r == nil || r.p == nil {
		return ""
	}
	return redact.URL(r.p.URL())
}

// StartTrace 开始录制 Trace（SPEC-066）。
func (p *Page) StartTrace(ctx context.Context, opt core.TraceOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.NewTraceFailed("trace", "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen("trace"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("trace", "", err)
	}
	if err := p.requireCapability("trace", "Trace 采集与导出", core.CapabilityTrace); err != nil {
		return err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.NewInvalidTrace("trace", err.Error())
	}
	if p.trace == nil {
		p.trace = newTraceRecorder(p)
	}
	title := ""
	if tctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond); true {
		if got, terr := p.Title(tctx); terr == nil {
			title = redact.Text(got)
		}
		cancel()
	}
	now := time.Now()
	r := p.trace
	r.mu.Lock()
	if r.state == traceRecording {
		r.mu.Unlock()
		return core.NewTraceFailed("trace", "Trace 已在录制中，不能重复 start", nil)
	}
	r.state = traceRecording
	r.opt = norm
	r.startedAt = now
	r.endedAt = time.Time{}
	r.pageID = p.target.ID
	r.targetID = p.target.ID
	r.url = redact.URL(p.URL())
	r.title = title
	r.events = nil
	r.droppedEvents = 0
	r.steps = nil
	r.stepFiles = map[string][]byte{}
	r.stepsAllocated = 0
	r.droppedSteps = 0
	r.network = nil
	r.networkOrders = nil
	r.netIndex = map[string]int{}
	r.netOpen = map[string]time.Time{}
	r.networkStarted = 0
	r.droppedNetwork = 0
	r.consoleTotal = 0
	r.consoleTail = nil
	r.mu.Unlock()
	return nil
}

// StopTrace 结束录制并返回统计摘要。
func (p *Page) StopTrace(ctx context.Context) (core.TraceSummary, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return core.TraceSummary{}, core.NewCanceled("trace", "", err)
		}
	}
	if p == nil {
		return core.TraceSummary{}, core.NewTraceFailed("trace", "浏览器页面未初始化", nil)
	}
	if err := p.requireCapability("trace", "Trace 采集与导出", core.CapabilityTrace); err != nil {
		return core.TraceSummary{}, err
	}
	if p.trace == nil {
		return core.TraceSummary{}, core.NewTraceFailed("trace", "Trace 未开始录制，无法 stop", nil)
	}
	r := p.trace
	r.mu.Lock()
	defer r.mu.Unlock()
	switch r.state {
	case traceIdle:
		return core.TraceSummary{}, core.NewTraceFailed("trace", "Trace 未开始录制，无法 stop", nil)
	case traceStopped:
		doc, _ := r.snapshotLocked(time.Now())
		return doc.Summary, nil
	case traceRecording:
		r.state = traceStopped
		r.endedAt = time.Now()
		doc, _ := r.snapshotLocked(r.endedAt)
		return doc.Summary, nil
	}
	return core.TraceSummary{}, core.NewTraceFailed("trace", "Trace 状态异常", nil)
}

// stopOnClose 在页面关闭时冻结录制状态（不阻塞、不发送 CDP）。
func (r *traceRecorder) stopOnClose() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.state == traceRecording {
		r.state = traceStopped
		r.endedAt = time.Now()
	}
	r.mu.Unlock()
}

// snapshotLocked 生成当前文档与步骤文件副本。调用方必须持有 r.mu。
func (r *traceRecorder) snapshotLocked(now time.Time) (core.TraceDocument, map[string][]byte) {
	ended := r.endedAt
	if ended.IsZero() {
		ended = now
	}
	steps := cloneTraceSteps(r.steps)
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Index < steps[j].Index })
	doc := core.TraceDocument{
		Version:   core.TraceVersion,
		Creator:   core.TraceCreator{Name: core.TraceCreatorName, Version: core.TraceCreatorVersion},
		StartedAt: r.startedAt,
		EndedAt:   ended,
		PageID:    r.pageID,
		TargetID:  r.targetID,
		URL:       r.url,
		Title:     r.title,
		Options:   r.opt,
		Steps:     steps,
		Events:    cloneTraceEvents(r.events),
		Network:   cloneTraceNetwork(r.network),
		Summary: core.TraceSummary{
			DroppedEvents:  r.droppedEvents,
			DroppedSteps:   r.droppedSteps,
			DroppedNetwork: r.droppedNetwork,
		},
	}
	doc.Summary = doc.SummaryOf()
	files := make(map[string][]byte, len(r.stepFiles))
	for k, v := range r.stepFiles {
		files[k] = append([]byte(nil), v...)
	}
	return doc, files
}

// snapshotTraceForFailure 返回当前 Trace 快照（录制中不停止录制）；未启动返回 ok=false。
func (p *Page) snapshotTraceForFailure() (core.TraceDocument, map[string][]byte, bool) {
	if p == nil || p.trace == nil {
		return core.TraceDocument{}, nil, false
	}
	r := p.trace
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == traceIdle {
		return core.TraceDocument{}, nil, false
	}
	doc, files := r.snapshotLocked(time.Now())
	return doc, files, true
}

func cloneTraceActionEvent(ev core.ActionEvent, now time.Time) core.TraceEvent {
	return core.TraceEvent{
		Time:     now,
		Action:   truncateUTF8(redact.Text(ev.Action), 128),
		StepName: truncateUTF8(redact.Text(ev.StepName), 256),
		Selector: truncateUTF8(redact.Text(ev.Selector), 512),
		TargetID: ev.TargetID,
		PageID:   ev.PageID,
		FrameID:  ev.FrameID,
		Meta:     redactMetaCopy(ev.Meta),
	}
}

// traceActionStart 在 locator 动作开始时创建步骤令牌并追加 action.start 事件。
func (p *Page) traceActionStart(ev core.ActionEvent) *traceActionToken {
	if p == nil || p.trace == nil {
		return nil
	}
	r := p.trace
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != traceRecording || ev.Action == "visual_capture" {
		return nil
	}
	now := time.Now()
	token := &traceActionToken{
		startedAt:   now,
		consoleMark: r.consoleTotal,
		networkMark: r.networkStarted,
	}
	if r.stepsAllocated >= r.opt.MaxSteps {
		r.droppedSteps++
	} else {
		r.stepsAllocated++
		token.step = r.stepsAllocated
	}
	te := cloneTraceActionEvent(ev, now)
	te.Type = core.TraceEventActionStart
	te.Step = token.step
	te.URL = r.pageURLRedacted()
	r.appendEventLocked(te)
	return token
}

type traceDOMSnapshot struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	HTML   string `json:"html"`
	Target string `json:"target"`
}

// traceActionEnd 在动作结束后采集截图/DOM/console/网络摘要并追加步骤与 action.end。
func (p *Page) traceActionEnd(token *traceActionToken, ev core.ActionEvent) {
	if p == nil || p.trace == nil || token == nil {
		return
	}
	r := p.trace
	r.mu.Lock()
	if r.state != traceRecording {
		r.mu.Unlock()
		return
	}
	opt := r.opt
	r.mu.Unlock()

	if traceStepSettleDelay > 0 {
		time.Sleep(traceStepSettleDelay)
	}

	var shot []byte
	shotErr := ""
	if !opt.SkipScreenshots {
		ctx, cancel := context.WithTimeout(context.Background(), traceCaptureTimeout)
		data, err := p.Screenshot(ctx, core.ScreenshotOptions{Format: "png"})
		cancel()
		if err != nil {
			shotErr = truncateUTF8(redact.Text(err.Error()), 512)
		} else if len(data) == 0 {
			shotErr = "截图返回空数据"
		} else {
			shot = data
		}
	}

	domExcerpt := ""
	domErr := ""
	stepURL := ""
	if !opt.SkipDOM {
		ctx, cancel := context.WithTimeout(context.Background(), traceCaptureTimeout)
		var dom traceDOMSnapshot
		err := p.conn.Eval(ctx, buildArtifactJS(""), &dom)
		cancel()
		if err != nil {
			domErr = truncateUTF8(redact.Text(err.Error()), 512)
		} else {
			domExcerpt = truncateUTF8(redact.DOMExcerpt(dom.HTML, false), core.TraceDOMExcerptMaxBytes)
			stepURL = redact.URL(dom.URL)
		}
	}

	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != traceRecording {
		return
	}
	if stepURL == "" {
		stepURL = r.pageURLRedacted()
	}
	endEvent := cloneTraceActionEvent(ev, now)
	endEvent.Type = core.TraceEventActionEnd
	endEvent.Step = token.step
	endEvent.URL = stepURL
	endEvent.DurationMS = float64(ev.Duration) / float64(time.Millisecond)
	endEvent.ErrorCode = ev.ErrorCode
	r.appendEventLocked(endEvent)

	if token.step == 0 {
		return
	}
	step := core.TraceStep{
		Index:        token.step,
		Action:       truncateUTF8(redact.Text(ev.Action), 128),
		StepName:     truncateUTF8(redact.Text(ev.StepName), 256),
		Selector:     truncateUTF8(redact.Text(ev.Selector), 512),
		TargetID:     ev.TargetID,
		PageID:       ev.PageID,
		FrameID:      ev.FrameID,
		URL:          stepURL,
		StartedAt:    token.startedAt,
		DurationMS:   float64(ev.Duration) / float64(time.Millisecond),
		Success:      ev.ErrorCode == "",
		ErrorCode:    ev.ErrorCode,
		Meta:         redactMetaCopy(ev.Meta),
		DOMExcerpt:   domExcerpt,
		DOMError:     domErr,
		ConsoleCount: maxInt(0, r.consoleTotal-token.consoleMark),
		NetworkCount: maxInt(0, r.networkStarted-token.networkMark),
	}
	if len(r.consoleTail) > 0 {
		step.ConsoleTail = append([]string(nil), r.consoleTail...)
	}
	seg := fmt.Sprintf("%03d-%s", token.step, traceActionSegment(ev.Action))
	if len(shot) > 0 {
		step.Screenshot = "steps/" + seg + ".png"
		r.stepFiles[step.Screenshot] = append([]byte(nil), shot...)
	}
	if shotErr != "" {
		step.ScreenshotError = shotErr
	}
	if domExcerpt != "" {
		step.DOMFile = "steps/" + seg + ".html"
		r.stepFiles[step.DOMFile] = []byte(domExcerpt)
	}
	step.NetworkBrief = r.networkBriefLocked(token.networkMark)
	r.steps = append(r.steps, step)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// networkBriefLocked 返回 order > mark 的最近若干网络摘要。调用方持有 r.mu。
func (r *traceRecorder) networkBriefLocked(mark int) []string {
	var out []string
	start := 0
	if len(r.network) > traceNetworkBriefMax {
		start = len(r.network) - traceNetworkBriefMax
	}
	for i := start; i < len(r.network); i++ {
		if i < len(r.networkOrders) && r.networkOrders[i] > mark {
			ne := r.network[i]
			line := strings.TrimSpace(ne.Method + " " + ne.URL)
			switch {
			case ne.Failed:
				line += " -> failed"
				if ne.ErrorText != "" {
					line += ": " + ne.ErrorText
				}
			case ne.Status > 0:
				line += fmt.Sprintf(" -> %d", ne.Status)
			}
			out = append(out, line)
		}
	}
	if len(out) > traceNetworkBriefMax {
		out = out[len(out)-traceNetworkBriefMax:]
	}
	return out
}

// traceObserveEvent 由 Page.emit 旁路调用，记录 navigation/load/console/pageerror/dialog。
func (p *Page) traceObserveEvent(ev core.Event) {
	if p == nil || p.trace == nil {
		return
	}
	now := time.Now()
	frameID := ""
	if ev.Data != nil {
		frameID = ev.Data["frameId"]
	}
	var te core.TraceEvent
	switch ev.Type {
	case "framenavigated":
		te = core.TraceEvent{Type: core.TraceEventNavigation, URL: redact.URL(ev.URL), PageID: ev.PageID, FrameID: frameID, TargetID: ev.Data["targetId"]}
	case "load":
		te = core.TraceEvent{Type: core.TraceEventLoad, URL: redact.URL(ev.URL), PageID: ev.PageID, FrameID: frameID}
	case "domcontentloaded":
		te = core.TraceEvent{Type: core.TraceEventDOMContentLoaded, URL: redact.URL(ev.URL), PageID: ev.PageID, FrameID: frameID}
	case "console":
		level := ""
		if ev.Data != nil {
			level = ev.Data["level"]
		}
		msg := truncateUTF8(redact.Text(ev.Message), traceEventMsgMax)
		te = core.TraceEvent{Type: core.TraceEventConsole, Message: msg, PageID: ev.PageID, FrameID: frameID, Meta: map[string]string{"level": truncateUTF8(redact.Text(level), 32)}}
	case "pageerror":
		msg := truncateUTF8(redact.Text(ev.Message), traceEventMsgMax)
		te = core.TraceEvent{Type: core.TraceEventPageError, Message: msg, PageID: ev.PageID, FrameID: frameID}
	case "dialog":
		msg := truncateUTF8(redact.Text(ev.Message), traceEventMsgMax)
		te = core.TraceEvent{Type: core.TraceEventDialog, Message: msg, PageID: ev.PageID, FrameID: frameID}
	default:
		return
	}
	r := p.trace
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != traceRecording {
		return
	}
	if ev.Type == "console" || ev.Type == "pageerror" {
		r.consoleTotal++
		line := te.Message
		if ev.Type == "console" {
			level := "log"
			if ev.Data != nil && ev.Data["level"] != "" {
				level = ev.Data["level"]
			}
			line = "[" + redact.Text(level) + "] " + te.Message
		} else {
			line = "[pageerror] " + te.Message
		}
		r.consoleTail = append(r.consoleTail, truncateUTF8(redact.Text(line), 1000))
		if len(r.consoleTail) > traceConsoleTailMax {
			r.consoleTail = r.consoleTail[len(r.consoleTail)-traceConsoleTailMax:]
		}
	}
	te.Time = now
	r.appendEventLocked(te)
}

type traceRawRequest struct {
	RequestID string `json:"requestId"`
	Request   struct {
		URL    string `json:"url"`
		Method string `json:"method"`
	} `json:"request"`
	FrameID string `json:"frameId"`
	Type    string `json:"type"`
}

type traceRawResponse struct {
	RequestID string `json:"requestId"`
	Type      string `json:"type"`
	Response  struct {
		MimeType string `json:"mimeType"`
		Status   int    `json:"status"`
	} `json:"response"`
}

type traceRawFinished struct {
	RequestID         string  `json:"requestId"`
	EncodedDataLength float64 `json:"encodedDataLength"`
}

type traceRawFailed struct {
	RequestID     string `json:"requestId"`
	ErrorText     string `json:"errorText"`
	BlockedReason string `json:"blockedReason"`
}

// traceObserveNetwork 由网络事件旁路调用（root 与 OOPIF），只记录脱敏摘要。
func (p *Page) traceObserveNetwork(s *frameSession, method string, raw json.RawMessage) {
	if p == nil || p.trace == nil {
		return
	}
	if !p.trace.isRecording() {
		return
	}
	sess := ""
	if s != nil {
		sess = s.sessionKey()
	}
	now := time.Now()
	switch method {
	case "Network.requestWillBeSent":
		var ev traceRawRequest
		if json.Unmarshal(raw, &ev) != nil || strings.TrimSpace(ev.RequestID) == "" {
			return
		}
		url := redact.URL(ev.Request.URL)
		key := sess + "|" + ev.RequestID
		r := p.trace
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.state != traceRecording {
			return
		}
		r.networkStarted++
		order := r.networkStarted
		if idx, ok := r.netIndex[key]; ok && idx >= 0 && idx < len(r.network) {
			r.network[idx].Method = truncateUTF8(redact.Text(ev.Request.Method), 32)
			r.network[idx].URL = url
			r.network[idx].ResourceType = truncateUTF8(redact.Text(ev.Type), 64)
			r.network[idx].StartedAt = now
			r.network[idx].Status = 0
			r.network[idx].Failed = false
			r.network[idx].ErrorText = ""
			r.network[idx].DurationMS = 0
			r.netIndex[key] = idx
			if idx < len(r.networkOrders) {
				r.networkOrders[idx] = order
			}
			r.netOpen[key] = now
			return
		}
		if len(r.network) >= r.opt.MaxNetworkEntries {
			r.droppedNetwork++
			return
		}
		entry := core.TraceNetworkEntry{
			RequestID:    truncateUTF8(redact.Text(ev.RequestID), 128),
			Method:       truncateUTF8(redact.Text(ev.Request.Method), 32),
			URL:          url,
			ResourceType: truncateUTF8(redact.Text(ev.Type), 64),
			StartedAt:    now,
		}
		r.netIndex[key] = len(r.network)
		r.network = append(r.network, entry)
		r.networkOrders = append(r.networkOrders, order)
		r.netOpen[key] = now
	case "Network.responseReceived":
		var ev traceRawResponse
		if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
			return
		}
		key := sess + "|" + ev.RequestID
		r := p.trace
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.state != traceRecording {
			return
		}
		if idx, ok := r.netIndex[key]; ok && idx >= 0 && idx < len(r.network) {
			r.network[idx].Status = ev.Response.Status
			r.network[idx].MIMEType = truncateUTF8(redact.Text(ev.Response.MimeType), 128)
			if ev.Type != "" {
				r.network[idx].ResourceType = truncateUTF8(redact.Text(ev.Type), 64)
			}
			if start, ok := r.netOpen[key]; ok && !start.IsZero() {
				r.network[idx].DurationMS = float64(now.Sub(start)) / float64(time.Millisecond)
			}
		}
	case "Network.loadingFinished":
		var ev traceRawFinished
		if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
			return
		}
		key := sess + "|" + ev.RequestID
		r := p.trace
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.state != traceRecording {
			return
		}
		if idx, ok := r.netIndex[key]; ok && idx >= 0 && idx < len(r.network) {
			r.network[idx].EncodedDataLength = ev.EncodedDataLength
			if start, ok := r.netOpen[key]; ok && !start.IsZero() {
				r.network[idx].DurationMS = float64(now.Sub(start)) / float64(time.Millisecond)
			}
			delete(r.netOpen, key)
		}
	case "Network.loadingFailed":
		var ev traceRawFailed
		if json.Unmarshal(raw, &ev) != nil || ev.RequestID == "" {
			return
		}
		key := sess + "|" + ev.RequestID
		msg := ev.ErrorText
		if msg == "" {
			msg = ev.BlockedReason
		}
		r := p.trace
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.state != traceRecording {
			return
		}
		if idx, ok := r.netIndex[key]; ok && idx >= 0 && idx < len(r.network) {
			r.network[idx].Failed = true
			r.network[idx].ErrorText = truncateUTF8(redact.Text(msg), 512)
			if start, ok := r.netOpen[key]; ok && !start.IsZero() {
				r.network[idx].DurationMS = float64(now.Sub(start)) / float64(time.Millisecond)
			}
			delete(r.netOpen, key)
		}
	}
}
