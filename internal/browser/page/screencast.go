package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const screencastCDPTimeout = 5 * time.Second

var _ core.ScreencastRecorder = (*Page)(nil)

type screencastState int

const (
	screencastIdle screencastState = iota
	screencastRecording
	screencastStopped
)

type screencastFrame struct {
	entry core.ScreencastFrameEntry
	data  []byte
}

type screencastRecorder struct {
	p *Page

	mu         sync.Mutex
	state      screencastState
	opt        core.ScreencastOptions
	startedAt  time.Time
	endedAt    time.Time
	frames     []screencastFrame
	totalBytes int64
	dropped    int
}

func newScreencastRecorder(p *Page) *screencastRecorder {
	return &screencastRecorder{p: p, state: screencastIdle}
}

func (r *screencastRecorder) isRecording() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state == screencastRecording
}

func screencastStartParams(opt core.ScreencastOptions) map[string]interface{} {
	params := map[string]interface{}{
		"format":        opt.Format,
		"everyNthFrame": opt.EveryNthFrame,
	}
	if opt.Quality > 0 {
		params["quality"] = opt.Quality
	}
	if opt.MaxWidth > 0 {
		params["maxWidth"] = opt.MaxWidth
	}
	if opt.MaxHeight > 0 {
		params["maxHeight"] = opt.MaxHeight
	}
	return params
}

// StartScreencast 开始通过 Page.startScreencast 捕获帧（SPEC-067）。
func (p *Page) StartScreencast(ctx context.Context, opt core.ScreencastOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.NewVideoFailed("screencast", "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen("screencast"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("screencast", "", err)
	}
	if err := p.requireCapability("screencast", "录屏帧捕获与导出", core.CapabilityVideo); err != nil {
		return err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.NewInvalidVideo("screencast", err.Error())
	}
	if p.screencast == nil {
		p.screencast = newScreencastRecorder(p)
	}
	r := p.screencast
	r.mu.Lock()
	if r.state == screencastRecording {
		r.mu.Unlock()
		return core.NewVideoFailed("screencast", "录屏已在录制中，不能重复 start", nil)
	}
	r.state = screencastRecording
	r.opt = norm
	r.startedAt = time.Now()
	r.endedAt = time.Time{}
	r.frames = nil
	r.totalBytes = 0
	r.dropped = 0
	r.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, screencastCDPTimeout)
	err = p.conn.Call(callCtx, "Page.startScreencast", screencastStartParams(norm), nil)
	cancel()
	if err != nil {
		r.mu.Lock()
		r.state = screencastIdle
		r.frames = nil
		r.totalBytes = 0
		r.startedAt = time.Time{}
		r.mu.Unlock()
		return core.NewVideoFailed("screencast", "Page.startScreencast 失败", err)
	}
	return nil
}

// summaryLocked 生成当前录屏摘要。调用方持有 r.mu。
func (r *screencastRecorder) summaryLocked() core.ScreencastSummary {
	end := r.endedAt
	if end.IsZero() {
		end = time.Now()
	}
	summary := core.ScreencastSummary{
		Format:        r.opt.Format,
		Frames:        len(r.frames),
		Bytes:         r.totalBytes,
		DroppedFrames: r.dropped,
		StartedAt:     r.startedAt,
		EndedAt:       end,
	}
	if summary.Format == "" {
		summary.Format = "png"
	}
	if !r.startedAt.IsZero() && !end.Before(r.startedAt) {
		summary.DurationMS = float64(end.Sub(r.startedAt)) / float64(time.Millisecond)
	}
	if summary.DurationMS > 0 && summary.Frames > 0 {
		summary.FPS = float64(summary.Frames) / (summary.DurationMS / 1000.0)
	}
	return summary
}

// indexLocked 生成帧索引与对应字节副本。调用方持有 r.mu。
func (r *screencastRecorder) indexLocked() (core.ScreencastIndex, [][]byte) {
	idx := core.ScreencastIndex{
		Version: core.ScreencastVersion,
		Creator: core.TraceCreator{Name: core.TraceCreatorName, Version: core.TraceCreatorVersion},
		Summary: r.summaryLocked(),
		Frames:  make([]core.ScreencastFrameEntry, len(r.frames)),
	}
	data := make([][]byte, len(r.frames))
	for i, f := range r.frames {
		idx.Frames[i] = f.entry
		data[i] = append([]byte(nil), f.data...)
	}
	return idx, data
}

// StopScreencast 结束录制并返回摘要。
func (p *Page) StopScreencast(ctx context.Context) (core.ScreencastSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.ScreencastSummary{}, core.NewVideoFailed("screencast", "浏览器页面未初始化", nil)
	}
	if err := ctx.Err(); err != nil {
		return core.ScreencastSummary{}, core.NewCanceled("screencast", "", err)
	}
	if err := p.requireCapability("screencast", "录屏帧捕获与导出", core.CapabilityVideo); err != nil {
		return core.ScreencastSummary{}, err
	}
	if p.screencast == nil {
		return core.ScreencastSummary{}, core.NewVideoFailed("screencast", "录屏未开始录制，无法 stop", nil)
	}
	r := p.screencast
	r.mu.Lock()
	state := r.state
	r.mu.Unlock()
	switch state {
	case screencastIdle:
		return core.ScreencastSummary{}, core.NewVideoFailed("screencast", "录屏未开始录制，无法 stop", nil)
	case screencastStopped:
		r.mu.Lock()
		summary := r.summaryLocked()
		r.mu.Unlock()
		return summary, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, screencastCDPTimeout)
	err := p.conn.Call(callCtx, "Page.stopScreencast", nil, nil)
	cancel()
	if err != nil {
		return core.ScreencastSummary{}, core.NewVideoFailed("screencast", "Page.stopScreencast 失败", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == screencastRecording {
		r.state = screencastStopped
		r.endedAt = time.Now()
	}
	return r.summaryLocked(), nil
}

// stopOnClose 在页面关闭时冻结录屏状态（不发送 CDP）。
func (r *screencastRecorder) stopOnClose() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.state == screencastRecording {
		r.state = screencastStopped
		r.endedAt = time.Now()
	}
	r.mu.Unlock()
}

type screencastRawMetadata struct {
	OffsetTop       float64 `json:"offsetTop"`
	PageScaleFactor float64 `json:"pageScaleFactor"`
	DeviceWidth     float64 `json:"deviceWidth"`
	DeviceHeight    float64 `json:"deviceHeight"`
	ScrollOffsetX   float64 `json:"scrollOffsetX"`
	ScrollOffsetY   float64 `json:"scrollOffsetY"`
	Timestamp       float64 `json:"timestamp"`
}

type screencastRawFrame struct {
	Data      string                `json:"data"`
	Metadata  screencastRawMetadata `json:"metadata"`
	SessionID int                   `json:"sessionId"`
}

// screencastObserveFrame 处理 root session 的 Page.screencastFrame 事件：解码、有界入队并 ack。
func (p *Page) screencastObserveFrame(raw json.RawMessage) {
	if p == nil || p.screencast == nil {
		return
	}
	r := p.screencast
	if !r.isRecording() {
		return
	}
	var ev screencastRawFrame
	if err := json.Unmarshal(raw, &ev); err != nil {
		logf("browser: screencastFrame 解析失败：%s", redact.Text(truncateUTF8(err.Error(), 200)))
		return
	}
	// 无论是否保存/解码成功都 ack，避免 Chromium 等待 ack 停止送帧。
	sid := ev.SessionID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := p.conn.Call(ctx, "Page.screencastFrameAck", map[string]interface{}{"sessionId": sid}, nil); err != nil {
			logf("browser: screencastFrameAck 失败：%s", redact.Text(truncateUTF8(err.Error(), 200)))
		}
	}()

	img, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ev.Data))
	if err != nil || len(img) == 0 {
		r.mu.Lock()
		if r.state == screencastRecording {
			r.dropped++
		}
		r.mu.Unlock()
		return
	}
	arrival := time.Now()
	frameTime := arrival
	if ev.Metadata.Timestamp > 0 {
		sec := int64(ev.Metadata.Timestamp)
		nsec := int64((ev.Metadata.Timestamp - float64(sec)) * 1e9)
		frameTime = time.Unix(sec, nsec)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != screencastRecording {
		return
	}
	if len(r.frames) >= r.opt.MaxFrames || (r.opt.MaxBytes > 0 && r.totalBytes+int64(len(img)) > r.opt.MaxBytes) {
		r.dropped++
		return
	}
	idx := len(r.frames) + 1
	ext := "png"
	mime := "image/png"
	if r.opt.Format == "jpeg" {
		ext = "jpg"
		mime = "image/jpeg"
	}
	offset := float64(arrival.Sub(r.startedAt)) / float64(time.Millisecond)
	if offset < 0 {
		offset = 0
	}
	entry := core.ScreencastFrameEntry{
		Index:    idx,
		Time:     frameTime,
		OffsetMS: offset,
		File:     screencastFrameFile(idx, ext),
		MimeType: mime,
		Bytes:    int64(len(img)),
		Metadata: core.ScreencastFrameMetadata{
			OffsetTop:       ev.Metadata.OffsetTop,
			PageScaleFactor: ev.Metadata.PageScaleFactor,
			DeviceWidth:     ev.Metadata.DeviceWidth,
			DeviceHeight:    ev.Metadata.DeviceHeight,
			ScrollOffsetX:   ev.Metadata.ScrollOffsetX,
			ScrollOffsetY:   ev.Metadata.ScrollOffsetY,
			Timestamp:       ev.Metadata.Timestamp,
		},
	}
	r.frames = append(r.frames, screencastFrame{entry: entry, data: img})
	r.totalBytes += int64(len(img))
}

func screencastFrameFile(index int, ext string) string {
	return "frames/" + pad6(index) + "." + ext
}

func pad6(n int) string {
	s := []byte("000000")
	for i := 5; i >= 0 && n > 0; i-- {
		s[i] = byte('0' + n%10)
		n /= 10
	}
	return string(s)
}

// snapshotScreencastForFailure 返回当前帧序列快照（不停止录制）；无帧返回 ok=false。
func (p *Page) snapshotScreencastForFailure() (core.ScreencastIndex, [][]byte, bool) {
	if p == nil || p.screencast == nil {
		return core.ScreencastIndex{}, nil, false
	}
	r := p.screencast
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == screencastIdle || len(r.frames) == 0 {
		return core.ScreencastIndex{}, nil, false
	}
	idx, data := r.indexLocked()
	return idx, data, true
}
