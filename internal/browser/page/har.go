package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const (
	// harQueueCapacity 是 HAR 事件队列（有界缓冲）的默认容量（SPEC-044 慢消费者隔离量级）。
	// 测试可临时调小以验证丢最旧行为。
	harQueueCapacity = 1024
	// harBodyFetchTimeout 是单条响应体 getResponseBody 的独立超时。
	harBodyFetchTimeout = 5 * time.Second
	// harEnableTimeout 是录制开始时对各 session Network.enable 的超时。
	harEnableTimeout = 3 * time.Second
	// harRedactedPlaceholder 与 internal/browser/redact 的占位符保持一致（SPEC-027 格式）。
	harRedactedPlaceholder = "[REDACTED]"
)

// harQueueCap 是有界事件队列容量（包级变量便于测试覆盖）。
var harQueueCap = harQueueCapacity

var _ core.HARRecorder = (*Page)(nil)

type harState int

const (
	harIdle harState = iota
	harRecording
	harStopping
	harStopped
)

type harEvent struct {
	sessKey   string
	conn      Conn
	method    string
	raw       json.RawMessage
	liveReply chan harLiveSnapshotResult
}

type harLiveSnapshotResult struct {
	doc     core.HAR
	summary core.HARSummary
	err     error
}

// harSlot 是单个请求跳（重定向链中的一跳）的采集状态。
// 仅由消费 goroutine 访问；body 抓取也在消费 goroutine 内同步完成。
type harSlot struct {
	key         string
	requestID   string
	conn        Conn
	entry       core.HAREntry
	requestTS   float64
	responseTS  float64
	responseOK  bool
	responseLen int64
	done        bool
}

type harRecorder struct {
	p *Page

	mu            sync.Mutex
	state         harState
	queue         []harEvent
	capacity      int
	notify        chan struct{}
	stopCh        chan struct{}
	doneCh        chan struct{}
	droppedEvents int64

	// 以下字段由消费 goroutine 独占，仅在 doneCh 关闭后（或锁内交接后）读取。
	opt        core.HAROptions
	startedAt  time.Time
	pageID     string
	maxEntries int
	slots      []*harSlot
	open       map[string]*harSlot
	summary    core.HARSummary

	// 终结结果（state == harStopped 后有效，受 mu 保护）。
	doc        core.HAR
	docSummary core.HARSummary
}

func newHARRecorder(p *Page) *harRecorder {
	return &harRecorder{p: p, state: harIdle, capacity: harQueueCapacity}
}

func (r *harRecorder) isRecording() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state == harRecording
}

// start 进入录制状态并启动消费 goroutine。未录制或已停止时允许开始新一轮录制。
func (r *harRecorder) start(opt core.HAROptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == harRecording || r.state == harStopping {
		return core.NewHarFailed("har", "HAR 已在录制中，不能重复 start", nil)
	}
	r.state = harRecording
	r.queue = nil
	r.capacity = harQueueCap
	if r.capacity <= 0 {
		r.capacity = harQueueCapacity
	}
	r.notify = make(chan struct{}, 1)
	r.stopCh = make(chan struct{})
	r.doneCh = make(chan struct{})
	r.droppedEvents = 0
	r.opt = opt
	r.maxEntries = opt.MaxEntries
	r.startedAt = time.Now()
	r.pageID = "page_" + sanitizeArtifactSegment(r.p.ID())
	r.slots = nil
	r.open = map[string]*harSlot{}
	r.summary = core.HARSummary{}
	r.doc = core.HAR{}
	r.docSummary = core.HARSummary{}
	go r.consume(r.notify, r.stopCh, r.doneCh)
	return nil
}

// enqueue 把事件放入有界缓冲；满了丢最旧并计数告警，绝不阻塞事件 reader。
func (r *harRecorder) enqueue(ev harEvent) {
	r.mu.Lock()
	if r.state != harRecording {
		r.mu.Unlock()
		return
	}
	dropped := false
	if len(r.queue) >= r.capacity {
		copy(r.queue, r.queue[1:])
		r.queue = r.queue[:len(r.queue)-1]
		r.droppedEvents++
		dropped = true
	}
	r.queue = append(r.queue, ev)
	notify := r.notify
	pageID := r.pageID
	droppedCount := r.droppedEvents
	r.mu.Unlock()
	if dropped {
		logf("browser: har_events_dropped=%d page=%s method=%s", droppedCount, pageID, ev.method)
	}
	select {
	case notify <- struct{}{}:
	default:
	}
}

func (r *harRecorder) consume(notify, stopCh, doneCh chan struct{}) {
	for {
		r.mu.Lock()
		batch := r.queue
		r.queue = nil
		stopping := r.state == harStopping
		r.mu.Unlock()
		if len(batch) > 0 {
			for i := range batch {
				r.handle(batch[i])
			}
			continue
		}
		if stopping {
			break
		}
		select {
		case <-notify:
		case <-stopCh:
		}
	}
	doc, summary := r.buildDoc()
	r.mu.Lock()
	r.doc = doc
	r.docSummary = summary
	r.state = harStopped
	r.mu.Unlock()
	close(doneCh)
}

// stopOnClose 在 page 关闭时结束录制（不等待消费 goroutine 退出，由其自行收尾）。
func (r *harRecorder) stopOnClose() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.state == harRecording {
		r.state = harStopping
		close(r.stopCh)
	}
	r.mu.Unlock()
}

// stop 结束录制并等待消费 goroutine 收尾；未 start 即 stop 返回结构化错误。
func (r *harRecorder) stop() (core.HARSummary, error) {
	r.mu.Lock()
	switch r.state {
	case harIdle:
		r.mu.Unlock()
		return core.HARSummary{}, core.NewHarFailed("har", "HAR 未开始录制，无法 stop", nil)
	case harRecording:
		r.state = harStopping
		close(r.stopCh)
		done := r.doneCh
		r.mu.Unlock()
		<-done
	case harStopping:
		done := r.doneCh
		r.mu.Unlock()
		<-done
	case harStopped:
		s := r.docSummary
		r.mu.Unlock()
		return s, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.docSummary, nil
}

// snapshot 返回已终结录制的文档与摘要；若仍在录制则等待收尾。
func (r *harRecorder) snapshot() (core.HAR, core.HARSummary, error) {
	if _, err := r.stop(); err != nil {
		return core.HAR{}, core.HARSummary{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.doc, r.docSummary, nil
}

// ---- CDP 事件解析 ----

type harRawRequest struct {
	RequestID string `json:"requestId"`
	Request   struct {
		URL      string          `json:"url"`
		Method   string          `json:"method"`
		Headers  json.RawMessage `json:"headers"`
		PostData string          `json:"postData"`
	} `json:"request"`
	Timestamp        float64         `json:"timestamp"`
	WallTime         float64         `json:"wallTime"`
	FrameID          string          `json:"frameId"`
	Type             string          `json:"type"`
	RedirectResponse *harRawResponse `json:"redirectResponse"`
}

type harRawResponse struct {
	URL               string          `json:"url"`
	Status            int             `json:"status"`
	StatusText        string          `json:"statusText"`
	Headers           json.RawMessage `json:"headers"`
	MimeType          string          `json:"mimeType"`
	Protocol          string          `json:"protocol"`
	RemoteIPAddress   string          `json:"remoteIPAddress"`
	EncodedDataLength float64         `json:"encodedDataLength"`
}

type harRawResponseReceived struct {
	RequestID string         `json:"requestId"`
	Timestamp float64        `json:"timestamp"`
	Type      string         `json:"type"`
	Response  harRawResponse `json:"response"`
}

type harRawLoadingFinished struct {
	RequestID         string  `json:"requestId"`
	Timestamp         float64 `json:"timestamp"`
	EncodedDataLength float64 `json:"encodedDataLength"`
}

type harRawLoadingFailed struct {
	RequestID     string  `json:"requestId"`
	Timestamp     float64 `json:"timestamp"`
	ErrorText     string  `json:"errorText"`
	BlockedReason string  `json:"blockedReason"`
}

// parseCDPHeaders 解析 CDP 的 headers 字段：兼容 map[string]string 与
// []{name,value} 两种形态，返回已脱敏且按名称排序的 HAR 键值对。
func parseCDPHeaders(raw json.RawMessage) []core.HARNameValue {
	flat := map[string]string{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &flat); err != nil {
			var pairs []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}
			if err := json.Unmarshal(raw, &pairs); err == nil {
				for _, kv := range pairs {
					flat[kv.Name] = kv.Value
				}
			} else {
				flat = map[string]string{}
			}
		}
	}
	redacted := redact.Headers(flat)
	keys := make([]string, 0, len(redacted))
	for k := range redacted {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]core.HARNameValue, 0, len(keys))
	for _, k := range keys {
		out = append(out, core.HARNameValue{Name: k, Value: redacted[k]})
	}
	return out
}

func harQueryString(rawURL string) []core.HARNameValue {
	out := []core.HARNameValue{}
	u, err := url.Parse(rawURL)
	if err != nil {
		return out
	}
	values := u.Query()
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range values[k] {
			val := redact.Text(v)
			if redact.IsSensitiveQueryKey(k) {
				val = harRedactedPlaceholder
			}
			out = append(out, core.HARNameValue{Name: k, Value: val})
		}
	}
	return out
}

func harHeaderValue(headers []core.HARNameValue, name string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func isHARJSONMime(mime string) bool {
	m := strings.ToLower(mime)
	return strings.Contains(m, "json")
}

func looksLikeJSON(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
}

// harRedactPostData 按 MIME/形态对请求体做生成时脱敏。
func harRedactPostData(mime, text string) string {
	if text == "" {
		return ""
	}
	if isHARJSONMime(mime) || looksLikeJSON(text) {
		return string(redact.JSON([]byte(text)))
	}
	return redact.Text(text)
}

// harTime 格式化为 HAR 要求的 ISO 8601 毫秒精度（UTC）。
func harTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

func harWallTime(sec float64) string {
	if sec <= 0 {
		return harTime(time.Now())
	}
	s := int64(sec)
	ns := int64((sec - float64(s)) * 1e9)
	return harTime(time.Unix(s, ns))
}

func roundHARMS(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return math.Round(v*1000) / 1000
}

func harDeltaMS(from, to float64) float64 {
	if from <= 0 || to <= from {
		return 0
	}
	return roundHARMS((to - from) * 1000)
}

// ---- 事件聚合（消费 goroutine 独占状态） ----

func (r *harRecorder) handle(ev harEvent) {
	switch ev.method {
	case "__snapshot":
		doc, summary := r.buildDocInternal(false)
		if ev.liveReply != nil {
			select {
			case ev.liveReply <- harLiveSnapshotResult{doc: doc, summary: summary}:
			default:
			}
		}
	case "Network.requestWillBeSent":
		r.handleRequestWillBeSent(ev)
	case "Network.responseReceived":
		r.handleResponseReceived(ev)
	case "Network.loadingFinished":
		r.handleLoadingFinished(ev)
	case "Network.loadingFailed":
		r.handleLoadingFailed(ev)
	}
}

func (r *harRecorder) handleRequestWillBeSent(ev harEvent) {
	var raw harRawRequest
	if err := json.Unmarshal(ev.raw, &raw); err != nil || strings.TrimSpace(raw.RequestID) == "" {
		return
	}
	key := ev.sessKey + "|" + raw.RequestID
	redirectFrom := ""
	if raw.RedirectResponse != nil {
		if prev := r.open[key]; prev != nil {
			r.applyResponse(prev, *raw.RedirectResponse, raw.Timestamp, raw.Request.URL)
			prev.entry.Timings = core.HARTimings{
				Blocked: -1, DNS: -1, Connect: -1,
				Send:    0,
				Wait:    harDeltaMS(prev.requestTS, raw.Timestamp),
				Receive: 0,
				SSL:     -1,
			}
			prev.entry.Time = prev.entry.Timings.Wait
			prev.done = true
			redirectFrom = prev.entry.Request.URL
			delete(r.open, key)
		}
	}

	headers := parseCDPHeaders(raw.Request.Headers)
	entry := core.HAREntry{
		PageRef:         r.pageID,
		StartedDateTime: harWallTime(raw.WallTime),
		Request: core.HARRequest{
			Method:      raw.Request.Method,
			URL:         redact.URL(raw.Request.URL),
			HTTPVersion: "HTTP/1.1",
			Cookies:     []core.HARCookie{},
			Headers:     headers,
			QueryString: harQueryString(raw.Request.URL),
			HeadersSize: -1,
			BodySize:    0,
		},
		Response: core.HARResponse{
			HTTPVersion: "HTTP/1.1",
			Cookies:     []core.HARCookie{},
			Headers:     []core.HARNameValue{},
			Content:     core.HARContent{MimeType: "x-unknown"},
			HeadersSize: -1,
			BodySize:    -1,
		},
		Cache:        core.HARCache{},
		Timings:      core.HARTimings{Blocked: -1, DNS: -1, Connect: -1, SSL: -1},
		ResourceType: raw.Type,
		FrameID:      raw.FrameID,
		RedirectFrom: redirectFrom,
	}
	if raw.Request.PostData != "" {
		mime := harHeaderValue(headers, "Content-Type")
		entry.Request.PostData = &core.HARPostData{
			MimeType: mime,
			Text:     harRedactPostData(mime, raw.Request.PostData),
		}
		entry.Request.BodySize = int64(len(raw.Request.PostData))
	}
	slot := &harSlot{
		key:       key,
		requestID: raw.RequestID,
		conn:      ev.conn,
		entry:     entry,
		requestTS: raw.Timestamp,
	}
	if raw.WallTime == 0 {
		slot.entry.StartedDateTime = harTime(time.Now())
	}
	r.appendSlot(slot)
	r.open[key] = slot
}

func (r *harRecorder) appendSlot(slot *harSlot) {
	if r.maxEntries > 0 && len(r.slots) >= r.maxEntries {
		dropped := r.slots[0]
		copy(r.slots, r.slots[1:])
		r.slots[len(r.slots)-1] = nil
		r.slots = r.slots[:len(r.slots)-1]
		if cur, ok := r.open[dropped.key]; ok && cur == dropped {
			delete(r.open, dropped.key)
		}
		r.summary.DroppedEntries++
		logf("browser: har_entries_dropped=%d page=%s", r.summary.DroppedEntries, r.pageID)
	}
	r.slots = append(r.slots, slot)
}

func (r *harRecorder) handleResponseReceived(ev harEvent) {
	var raw harRawResponseReceived
	if err := json.Unmarshal(ev.raw, &raw); err != nil || raw.RequestID == "" {
		return
	}
	slot := r.open[ev.sessKey+"|"+raw.RequestID]
	if slot == nil || slot.done {
		return
	}
	r.applyResponse(slot, raw.Response, raw.Timestamp, "")
	if raw.Type != "" {
		slot.entry.ResourceType = raw.Type
	}
	slot.responseOK = true
	slot.responseTS = raw.Timestamp
	slot.responseLen = int64(raw.Response.EncodedDataLength)
}

func (r *harRecorder) applyResponse(slot *harSlot, resp harRawResponse, ts float64, redirectURL string) {
	mime := resp.MimeType
	if mime == "" {
		mime = "x-unknown"
	}
	protocol := resp.Protocol
	if protocol == "" {
		protocol = "HTTP/1.1"
	}
	slot.entry.Response.Status = resp.Status
	slot.entry.Response.StatusText = redact.Text(resp.StatusText)
	slot.entry.Response.HTTPVersion = protocol
	slot.entry.Response.Headers = parseCDPHeaders(resp.Headers)
	slot.entry.Response.Content = core.HARContent{MimeType: mime}
	slot.entry.Response.RedirectURL = redact.URL(redirectURL)
	slot.entry.ServerIPAddress = resp.RemoteIPAddress
	slot.responseOK = true
	slot.responseTS = ts
	slot.responseLen = int64(resp.EncodedDataLength)
}

func (r *harRecorder) handleLoadingFinished(ev harEvent) {
	var raw harRawLoadingFinished
	if err := json.Unmarshal(ev.raw, &raw); err != nil || raw.RequestID == "" {
		return
	}
	key := ev.sessKey + "|" + raw.RequestID
	slot := r.open[key]
	if slot == nil || slot.done {
		return
	}
	finishedTS := raw.Timestamp
	if slot.responseOK {
		slot.entry.Timings = core.HARTimings{
			Blocked: -1, DNS: -1, Connect: -1,
			Send:    0,
			Wait:    harDeltaMS(slot.requestTS, slot.responseTS),
			Receive: harDeltaMS(slot.responseTS, finishedTS),
			SSL:     -1,
		}
	} else {
		slot.entry.Timings = core.HARTimings{
			Blocked: -1, DNS: -1, Connect: -1,
			Send:    0,
			Wait:    harDeltaMS(slot.requestTS, finishedTS),
			Receive: 0,
			SSL:     -1,
		}
	}
	slot.entry.Time = slot.entry.Timings.Send + slot.entry.Timings.Wait + slot.entry.Timings.Receive
	slot.entry.Response.BodySize = int64(raw.EncodedDataLength)
	if !r.opt.SkipBodies && slot.responseOK && slot.entry.Response.Status > 0 {
		r.fetchBody(slot)
	}
	slot.done = true
	delete(r.open, key)
}

func (r *harRecorder) handleLoadingFailed(ev harEvent) {
	var raw harRawLoadingFailed
	if err := json.Unmarshal(ev.raw, &raw); err != nil || raw.RequestID == "" {
		return
	}
	key := ev.sessKey + "|" + raw.RequestID
	slot := r.open[key]
	if slot == nil || slot.done {
		return
	}
	failedTS := raw.Timestamp
	total := harDeltaMS(slot.requestTS, failedTS)
	slot.entry.Timings = core.HARTimings{
		Blocked: -1, DNS: -1, Connect: -1,
		Send:    0,
		Wait:    total,
		Receive: 0,
		SSL:     -1,
	}
	slot.entry.Time = total
	msg := raw.ErrorText
	if msg == "" {
		msg = raw.BlockedReason
	}
	if msg == "" {
		msg = "request failed"
	}
	slot.entry.ErrorText = redact.Text(msg)
	slot.done = true
	delete(r.open, key)
}

// fetchBody 同步抓取单条响应体（独立超时，不继承调用方 ctx）。
// 失败只记录 _w7hBodyError，不中断录制与导出。
func (r *harRecorder) fetchBody(slot *harSlot) {
	if slot.conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), harBodyFetchTimeout)
	defer cancel()
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := slot.conn.Call(ctx, "Network.getResponseBody", map[string]interface{}{"requestId": slot.requestID}, &body); err != nil {
		slot.entry.BodyError = redact.Text(err.Error())
		r.summary.BodyErrors++
		return
	}
	content := &slot.entry.Response.Content
	limit := core.HARBodyLimitBytes
	if body.Base64Encoded {
		rawBytes, err := base64.StdEncoding.DecodeString(body.Body)
		if err != nil {
			slot.entry.BodyError = "响应体 base64 解码失败"
			r.summary.BodyErrors++
			return
		}
		origLen := len(rawBytes)
		if origLen > limit {
			rawBytes = rawBytes[:limit]
			slot.entry.Truncated = true
			slot.entry.OriginalSize = int64(origLen)
			r.summary.TruncatedBodies++
		}
		content.Size = int64(origLen)
		content.Text = base64.StdEncoding.EncodeToString(rawBytes)
		content.Encoding = "base64"
		return
	}
	origLen := len(body.Body)
	text := body.Body
	if origLen > limit {
		text = truncateUTF8(text, limit)
		slot.entry.Truncated = true
		slot.entry.OriginalSize = int64(origLen)
		r.summary.TruncatedBodies++
	}
	if isHARJSONMime(content.MimeType) {
		text = string(redact.JSON([]byte(text)))
	} else {
		text = redact.Text(text)
	}
	content.Size = int64(origLen)
	content.Text = text
}

// buildDoc 在消费 goroutine 收尾时把 slots 转为 HAR 文档与摘要。
func (r *harRecorder) buildDoc() (core.HAR, core.HARSummary) {
	return r.buildDocInternal(true)
}

// buildDocInternal 在消费 goroutine 内生成文档；live=true 时不改写 slots 状态（供失败自动归档非停止快照）。
func (r *harRecorder) buildDocInternal(mutate bool) (core.HAR, core.HARSummary) {
	if r.opt.MaxEntries <= 0 {
		// 理论上 start 已 Normalize；这里防御性兜底。
		r.opt.MaxEntries = core.DefaultHARMaxEntries
	}
	entries := make([]core.HAREntry, 0, len(r.slots))
	for _, slot := range r.slots {
		if slot == nil {
			continue
		}
		if !slot.done {
			// 录制结束时仍未完成的请求：用已收到的信息收尾（不混用墙钟与 CDP 单调时钟），避免丢条目。
			entry := slot.entry
			if slot.responseOK {
				entry.Timings = core.HARTimings{
					Blocked: -1, DNS: -1, Connect: -1,
					Send: 0, Wait: harDeltaMS(slot.requestTS, slot.responseTS), Receive: 0, SSL: -1,
				}
				entry.Time = entry.Timings.Wait
			} else {
				entry.Timings = core.HARTimings{Blocked: -1, DNS: -1, Connect: -1, Send: 0, Wait: 0, Receive: 0, SSL: -1}
				entry.Time = 0
			}
			if mutate {
				slot.entry = entry
				slot.done = true
			}
			entries = append(entries, entry)
			continue
		}
		entries = append(entries, slot.entry)
	}
	title := ""
	if r.p != nil {
		r.p.mu.Lock()
		title = r.p.title
		pageURL := r.p.url
		r.p.mu.Unlock()
		if title == "" {
			title = redact.URL(pageURL)
		} else {
			title = redact.Text(title)
		}
	}
	doc := core.HAR{Log: core.HARLog{
		Version: core.HARVersion,
		Creator: core.HARCreator{Name: core.HARCreatorName, Version: core.HARCreatorVersion},
		Pages: []core.HARPage{{
			StartedDateTime: harTime(r.startedAt),
			ID:              r.pageID,
			Title:           title,
			PageTimings:     core.HARPageTimings{OnContentLoad: -1, OnLoad: -1},
		}},
		Entries: entries,
	}}
	summary := r.summary
	summary.Entries = len(entries)
	summary.Pages = 1
	r.mu.Lock()
	summary.DroppedEvents = r.droppedEvents
	r.mu.Unlock()
	return doc, summary
}

// liveSnapshot 生成当前 HAR 文档副本而不停止活动录制（供 M6 失败自动归档复用）。
func (r *harRecorder) liveSnapshot() (core.HAR, core.HARSummary, error) {
	if r == nil {
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "HAR 录制器未初始化", nil)
	}
	r.mu.Lock()
	switch r.state {
	case harIdle:
		r.mu.Unlock()
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "HAR 尚未开始录制", nil)
	case harStopped:
		doc, summary := r.doc, r.docSummary
		r.mu.Unlock()
		return doc, summary, nil
	case harStopping:
		done := r.doneCh
		r.mu.Unlock()
		<-done
		r.mu.Lock()
		doc, summary := r.doc, r.docSummary
		r.mu.Unlock()
		return doc, summary, nil
	}
	reply := make(chan harLiveSnapshotResult, 1)
	r.queue = append(r.queue, harEvent{method: "__snapshot", liveReply: reply})
	notify := r.notify
	r.mu.Unlock()
	select {
	case notify <- struct{}{}:
	default:
	}
	res := <-reply
	return res.doc, res.summary, res.err
}

// snapshotHARForFailure 在失败自动归档路径复用当前/已停止 HAR 快照；未开始录制返回 ok=false。
func (p *Page) snapshotHARForFailure() (core.HAR, core.HARSummary, bool) {
	if p == nil || p.har == nil {
		return core.HAR{}, core.HARSummary{}, false
	}
	doc, summary, err := p.har.liveSnapshot()
	if err != nil {
		return core.HAR{}, core.HARSummary{}, false
	}
	return doc, summary, true
}

// ---- Page 公开入口 ----

// StartHAR 显式开始录制当前 page 的网络事件（SPEC-051 AC-1/AC-6）。
func (p *Page) StartHAR(ctx context.Context, opt core.HAROptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.NewHarFailed("har", "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen("har"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("har", "", err)
	}
	if err := p.requireCapability("har", "HAR 采集与导出", core.CapabilityHAR); err != nil {
		return err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.NewHarFailed("har", err.Error(), nil)
	}
	if p.har == nil {
		p.har = newHARRecorder(p)
	}
	if err := p.har.start(norm); err != nil {
		return err
	}
	p.harEnableSessions(ctx)
	return nil
}

// StopHAR 结束录制并返回统计摘要（SPEC-051 AC-1）。
func (p *Page) StopHAR(ctx context.Context) (core.HARSummary, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return core.HARSummary{}, core.NewCanceled("har", "", err)
		}
	}
	if p == nil {
		return core.HARSummary{}, core.NewHarFailed("har", "浏览器页面未初始化", nil)
	}
	if err := p.requireCapability("har", "HAR 采集与导出", core.CapabilityHAR); err != nil {
		return core.HARSummary{}, err
	}
	if p.har == nil {
		return core.HARSummary{}, core.NewHarFailed("har", "HAR 未开始录制，无法 stop", nil)
	}
	return p.har.stop()
}

// ExportHAR 把最近一次（或进行中/已关闭页面遗留的）录制校验后经白名单落盘并写审计。
func (p *Page) ExportHAR(ctx context.Context, opt core.HARExportOptions) (core.HARResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.HARResult{}, core.NewHarFailed("har", "浏览器页面未初始化", nil)
	}
	if err := ctx.Err(); err != nil {
		return core.HARResult{}, core.NewCanceled("har", "", err)
	}
	if err := p.requireCapability("har", "HAR 采集与导出", core.CapabilityHAR); err != nil {
		return core.HARResult{}, err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.HARResult{}, core.NewHarFailed("har", err.Error(), nil)
	}
	if p.har == nil {
		return core.HARResult{}, core.NewHarFailed("har", "HAR 尚未开始录制，无法导出", nil)
	}
	doc, summary, err := p.har.snapshot()
	if err != nil {
		return core.HARResult{}, err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return core.HARResult{}, core.NewHarFailed("har", "HAR 序列化失败", err)
	}
	if err := core.ValidateHAR(data, summary); err != nil {
		return core.HARResult{}, core.NewHarFailed("har", "HAR 校验失败", err)
	}
	record, err := p.SaveUserArtifact(core.ArtifactHAR, norm.Path, norm.FrameID, data)
	if err != nil {
		return core.HARResult{}, err
	}
	result := core.HARResult{
		Path:     record.Path,
		Size:     record.Bytes,
		SHA256:   record.SHA256,
		Artifact: record,
		Summary:  summary,
	}
	if err := result.Validate(); err != nil {
		return core.HARResult{}, core.NewHarFailed("har", "HAR 结果校验失败", err)
	}
	return result, nil
}

// HARLog 返回已停止录制（或已关闭页面遗留）的 HAR 文档与摘要，供工具 list 查询。
// 仍在录制时返回结构化错误（不隐式停止，避免 list 改变录制状态）。
func (p *Page) HARLog(ctx context.Context) (core.HAR, core.HARSummary, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return core.HAR{}, core.HARSummary{}, core.NewCanceled("har", "", err)
		}
	}
	if p == nil {
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "浏览器页面未初始化", nil)
	}
	if err := p.requireCapability("har", "HAR 采集与导出", core.CapabilityHAR); err != nil {
		return core.HAR{}, core.HARSummary{}, err
	}
	if p.har == nil {
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "HAR 尚未开始录制，无请求日志", nil)
	}
	p.har.mu.Lock()
	state := p.har.state
	p.har.mu.Unlock()
	switch state {
	case harIdle:
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "HAR 尚未开始录制，无请求日志", nil)
	case harRecording, harStopping:
		return core.HAR{}, core.HARSummary{}, core.NewHarFailed("har", "HAR 正在录制中，请先 stop 再查询请求日志", nil)
	}
	doc, summary, err := p.har.snapshot()
	return doc, summary, err
}

// harEnableSessions 对 root session 与全部 OOPIF 子 session 启用 Network 域。
func (p *Page) harEnableSessions(ctx context.Context) {
	if p == nil {
		return
	}
	var conns []Conn
	if p.frames != nil {
		p.frames.mu.Lock()
		if p.frames.root != nil {
			conns = append(conns, p.frames.root.conn)
		}
		for _, s := range p.frames.sessions {
			if s != nil && s.conn != nil {
				conns = append(conns, s.conn)
			}
		}
		p.frames.mu.Unlock()
	} else if p.conn != nil {
		conns = append(conns, p.conn)
	}
	for _, c := range conns {
		callCtx, cancel := context.WithTimeout(ctx, harEnableTimeout)
		err := c.Call(callCtx, "Network.enable", nil, nil)
		cancel()
		if err != nil {
			logf("browser: HAR Network.enable 失败（已忽略）: %s", redact.Text(err.Error()))
		}
	}
}

func harTrackedMethod(method string) bool {
	switch method {
	case "Network.requestWillBeSent", "Network.responseReceived", "Network.loadingFinished", "Network.loadingFailed":
		return true
	default:
		return false
	}
}

// harObserve 把单个 session 的 Network 事件非阻塞地送入采集器。
// s 为 nil 表示无 frameRegistry 的旧页级直连（root = p.conn）。
func (p *Page) harObserve(s *frameSession, method string, raw json.RawMessage) {
	if p == nil || p.har == nil || !harTrackedMethod(method) {
		return
	}
	key := p.target.ID
	conn := p.conn
	if s != nil {
		key = s.sessionKey()
		conn = s.conn
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	p.har.enqueue(harEvent{sessKey: key, conn: conn, method: method, raw: cp})
}
