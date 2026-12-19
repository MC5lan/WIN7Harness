package page

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// ---- 测试连接：在 protoConn 基础上支持 getResponseBody 的可配置响应与阻塞 ----

type harBodyReply struct {
	body   string
	base64 bool
	err    error
}

type harTestConn struct {
	*protoConn
	bodies map[string]harBodyReply
	block  chan struct{}
}

func (c *harTestConn) setBodies(m map[string]harBodyReply) {
	c.mu.Lock()
	c.bodies = m
	c.mu.Unlock()
}

func (c *harTestConn) setBlock(ch chan struct{}) {
	c.mu.Lock()
	c.block = ch
	c.mu.Unlock()
}

func (c *harTestConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if method != "Network.getResponseBody" {
		return c.protoConn.Call(ctx, method, params, out)
	}
	c.mu.Lock()
	p, _ := params.(map[string]interface{})
	c.calls = append(c.calls, protoCall{Method: method, Params: p})
	id, _ := p["requestId"].(string)
	reply, ok := c.bodies[id]
	block := c.block
	c.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if !ok {
		reply = harBodyReply{err: errors.New("No data found")}
	}
	if reply.err != nil {
		return reply.err
	}
	if out != nil {
		b, _ := json.Marshal(map[string]interface{}{"body": reply.body, "base64Encoded": reply.base64})
		return json.Unmarshal(b, out)
	}
	return nil
}

func newHARTestPage(t *testing.T, opts core.EngineOptions, caps ...core.Capability) (*Page, *harTestConn, *core.Recorder) {
	t.Helper()
	rec := &core.Recorder{}
	opts.Observer = rec
	opts.AllowedLocalPaths = append([]string(nil), opts.AllowedLocalPaths...)
	eng := newProtoEngine(opts)
	if len(caps) > 0 {
		eng.opts.Capabilities = caps[0]
	} else {
		eng.opts.Capabilities = core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4
	}
	conn := &harTestConn{protoConn: newProtoConn(), bodies: map[string]harBodyReply{}}
	p := newPage(eng, Target{ID: localTestTargetID, Type: "page", URL: conn.url}, conn, "", false)
	conn.OnEvent(p.handleEvent)
	return p, conn, rec
}

// ---- CDP 事件载荷构造 ----

func harReq(id, rawURL string, ts, wall float64, frameID, typ string, headers map[string]interface{}, postData string) map[string]interface{} {
	req := map[string]interface{}{
		"url":    rawURL,
		"method": "GET",
		"headers": func() map[string]interface{} {
			if headers == nil {
				return map[string]interface{}{}
			}
			return headers
		}(),
	}
	if postData != "" {
		req["method"] = "POST"
		req["postData"] = postData
	}
	return map[string]interface{}{
		"requestId": id,
		"timestamp": ts,
		"wallTime":  wall,
		"frameId":   frameID,
		"type":      typ,
		"request":   req,
	}
}

func harResp(id string, ts float64, typ string, status int, statusText, mime string, headers map[string]interface{}) map[string]interface{} {
	if headers == nil {
		headers = map[string]interface{}{}
	}
	return map[string]interface{}{
		"requestId": id,
		"timestamp": ts,
		"type":      typ,
		"response": map[string]interface{}{
			"url":               "",
			"status":            status,
			"statusText":        statusText,
			"headers":           headers,
			"mimeType":          mime,
			"protocol":          "http/1.1",
			"encodedDataLength": 100,
		},
	}
}

func harFinished(id string, ts float64, encodedLen float64) map[string]interface{} {
	return map[string]interface{}{"requestId": id, "timestamp": ts, "encodedDataLength": encodedLen}
}

func harFailed(id string, ts float64, errText string) map[string]interface{} {
	return map[string]interface{}{"requestId": id, "timestamp": ts, "errorText": errText}
}

func harEmit(conn *harTestConn, method string, payload interface{}) {
	conn.emit(method, payload)
}

func harStoppedDoc(t *testing.T, p *Page) (core.HAR, core.HARSummary) {
	t.Helper()
	summary, err := p.StopHAR(context.Background())
	if err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	p.har.mu.Lock()
	doc := p.har.doc
	p.har.mu.Unlock()
	return doc, summary
}

func harWaitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", what)
}

func harWall(sec float64) float64 { return 1700000000 + sec }

// ---- AC-1：显式 start/stop 语义 ----

func TestHARStartStopSemantics(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	ctx := context.Background()

	// 未 start 即 stop / export：结构化错误。
	if _, err := p.StopHAR(ctx); !core.IsCode(err, core.CodeHarFailed) {
		t.Fatalf("未 start 即 stop 应返回 har_failed，实际 %v", err)
	}
	if _, err := p.ExportHAR(ctx, core.HARExportOptions{Path: "trace.har"}); !core.IsCode(err, core.CodeHarFailed) {
		t.Fatalf("未 start 即 export 应返回 har_failed，实际 %v", err)
	}

	if err := p.StartHAR(ctx, core.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	if got := len(conn.callsBy("Network.enable")); got < 1 {
		t.Fatalf("StartHAR 应对 root session 启用 Network，实际调用 %d 次", got)
	}
	// 重复 start：结构化错误。
	if err := p.StartHAR(ctx, core.HAROptions{}); !core.IsCode(err, core.CodeHarFailed) {
		t.Fatalf("重复 start 应返回 har_failed，实际 %v", err)
	}

	harEmit(conn, "Network.requestWillBeSent", harReq("r1", "http://example.test/a", 100.0, harWall(1), "frameA", "XHR", nil, ""))
	harEmit(conn, "Network.requestWillBeSent", harReq("r2", "http://example.test/b", 100.1, harWall(2), "frameA", "XHR", nil, ""))
	harEmit(conn, "Network.responseReceived", harResp("r2", 100.2, "XHR", 200, "OK", "text/plain", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r2", 100.3, 10))
	harEmit(conn, "Network.responseReceived", harResp("r1", 100.2, "XHR", 200, "OK", "text/plain", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r1", 100.3, 10))

	first, err := p.StopHAR(ctx)
	if err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	if first.Entries != 2 || first.Pages != 1 {
		t.Fatalf("首轮录制摘要异常：%+v", first)
	}
	// 已停止后重复 stop 幂等返回同一摘要。
	again, err := p.StopHAR(ctx)
	if err != nil || again.Entries != first.Entries {
		t.Fatalf("重复 stop 应幂等返回同一摘要：%+v err=%v", again, err)
	}

	// 停止后事件不再被采集。
	harEmit(conn, "Network.requestWillBeSent", harReq("r3", "http://example.test/after-stop", 200.0, harWall(3), "frameA", "XHR", nil, ""))
	harEmit(conn, "Network.responseReceived", harResp("r3", 200.1, "XHR", 200, "OK", "text/plain", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r3", 200.2, 10))
	time.Sleep(30 * time.Millisecond)
	doc, summary := harStoppedDoc(t, p)
	if summary.Entries != 2 || len(doc.Log.Entries) != 2 {
		t.Fatalf("停止后不应继续采集：%+v entries=%d", summary, len(doc.Log.Entries))
	}

	// 引擎状态：消费 goroutine 已退出，可重新开始新一轮录制。
	p.har.mu.Lock()
	state := p.har.state
	p.har.mu.Unlock()
	if state != harStopped {
		t.Fatalf("stop 后状态应为 harStopped，实际 %v", state)
	}
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("停止后应可重新 start：%v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq("n1", "http://example.test/new-round", 300.0, harWall(4), "frameA", "Document", nil, ""))
	harEmit(conn, "Network.loadingFailed", harFailed("n1", 300.05, "net::ERR_ABORTED"))
	doc2, summary2 := harStoppedDoc(t, p)
	if summary2.Entries != 1 || len(doc2.Log.Entries) != 1 || !strings.HasSuffix(doc2.Log.Entries[0].Request.URL, "/new-round") {
		t.Fatalf("新一轮录制应独立计数：%+v entries=%+v", summary2, doc2.Log.Entries)
	}
}

func TestHARCloseEndsRecordingAndKeepsExportable(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	ctx := context.Background()
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq("r1", "http://example.test/page", 100.0, harWall(1), "frameA", "Document", nil, ""))
	harEmit(conn, "Network.responseReceived", harResp("r1", 100.1, "Document", 200, "OK", "text/html", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r1", 100.2, 10))

	// 关闭页面：录制终止，消费 goroutine 收尾。
	p.markClosed("已关闭")
	harWaitFor(t, func() bool {
		p.har.mu.Lock()
		defer p.har.mu.Unlock()
		return p.har.state == harStopped
	}, "page 关闭后消费 goroutine 收尾")

	// 关闭后的事件不再入队。
	harEmit(conn, "Network.requestWillBeSent", harReq("r2", "http://example.test/late", 200.0, harWall(2), "frameA", "XHR", nil, ""))
	harEmit(conn, "Network.loadingFinished", harFinished("r2", 200.1, 1))
	time.Sleep(30 * time.Millisecond)

	// 关闭后仍可导出已终结的录制数据（只涉及本地 FS 与审计）。
	res, err := p.ExportHAR(ctx, core.HARExportOptions{Path: "closed.har"})
	if err != nil {
		t.Fatalf("关闭页面后导出应成功：%v", err)
	}
	if res.Summary.Entries != 1 {
		t.Fatalf("关闭后导出条目数=%d，期望 1：%+v", res.Summary.Entries, res)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatalf("读取导出文件失败：%v", err)
	}
	if err := core.ValidateHAR(raw, res.Summary); err != nil {
		t.Fatalf("关闭后导出的 HAR 校验失败：%v", err)
	}
}

// ---- AC-2：事件聚合、timings、frameId、重定向链 ----

func TestHAREventAggregationSuccessFailureRedirect(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	conn.setBodies(map[string]harBodyReply{
		"r-ok": {body: "ok"},
	})

	if err := p.StartHAR(context.Background(), core.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}

	// 1) 成功条目。
	harEmit(conn, "Network.requestWillBeSent", harReq("r-ok", "http://example.test/api/data", 100.00, harWall(1), "frameA", "XHR",
		map[string]interface{}{"X-Custom": "v1", "Accept": "application/json"}, ""))
	harEmit(conn, "Network.responseReceived", harResp("r-ok", 100.05, "XHR", 200, "OK", "text/plain",
		map[string]interface{}{"Content-Type": "text/plain"}))
	harEmit(conn, "Network.loadingFinished", harFinished("r-ok", 100.08, 42))

	// 2) 失败条目。
	harEmit(conn, "Network.requestWillBeSent", harReq("r-fail", "http://example.test/broken", 101.0, harWall(2), "frameB", "Fetch", nil, ""))
	harEmit(conn, "Network.loadingFailed", harFailed("r-fail", 101.02, "net::ERR_FAILED"))

	// 3) 重定向链：同一 requestId 两次 requestWillBeSent，首跳带 redirectResponse。
	harEmit(conn, "Network.requestWillBeSent", harReq("r-redir", "http://example.test/old", 102.0, harWall(3), "frameA", "Document", nil, ""))
	redirectReq := harReq("r-redir", "http://example.test/new", 102.01, harWall(3.01), "frameA", "Document", nil, "")
	redirectReq["redirectResponse"] = map[string]interface{}{
		"url": "http://example.test/old", "status": 302, "statusText": "Found",
		"headers": map[string]interface{}{"Location": "http://example.test/new"}, "mimeType": "text/html", "protocol": "http/1.1",
	}
	harEmit(conn, "Network.requestWillBeSent", redirectReq)
	harEmit(conn, "Network.responseReceived", harResp("r-redir", 102.05, "Document", 200, "OK", "text/html", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r-redir", 102.07, 20))

	doc, summary := harStoppedDoc(t, p)
	if summary.Entries != 4 || summary.Pages != 1 || len(doc.Log.Entries) != 4 {
		t.Fatalf("应聚合 4 条 entries（成功/失败/重定向两跳）：%+v entries=%d", summary, len(doc.Log.Entries))
	}
	if doc.Log.Version != "1.2" || doc.Log.Creator.Name == "" || len(doc.Log.Pages) != 1 {
		t.Fatalf("HAR 头部异常：%+v", doc.Log)
	}
	pageID := doc.Log.Pages[0].ID

	ok := doc.Log.Entries[0]
	if ok.PageRef != pageID || ok.Request.URL != "http://example.test/api/data" || ok.Request.Method != "GET" {
		t.Fatalf("成功条目头部异常：%+v", ok)
	}
	if ok.ResourceType != "XHR" || ok.FrameID != "frameA" {
		t.Fatalf("成功条目 _resourceType/frameId 异常：%+v", ok)
	}
	if ok.Timings.Wait != 50 || ok.Timings.Receive != 30 || ok.Time != 80 || ok.Timings.Send != 0 {
		t.Fatalf("成功条目 timings 异常：%+v time=%v", ok.Timings, ok.Time)
	}
	if ok.Timings.Blocked != -1 || ok.Timings.DNS != -1 || ok.Timings.Connect != -1 || ok.Timings.SSL != -1 {
		t.Fatalf("未知 timings 项应记 -1：%+v", ok.Timings)
	}
	if _, err := time.Parse(time.RFC3339Nano, ok.StartedDateTime); err != nil {
		t.Fatalf("startedDateTime 非法：%q err=%v", ok.StartedDateTime, err)
	}
	if ok.Response.Status != 200 || ok.Response.StatusText != "OK" || ok.Response.BodySize != 42 {
		t.Fatalf("成功条目响应异常：%+v", ok.Response)
	}

	fail := doc.Log.Entries[1]
	if fail.ResourceType != "Fetch" || fail.FrameID != "frameB" || fail.ErrorText != "net::ERR_FAILED" {
		t.Fatalf("失败条目异常：%+v", fail)
	}
	if fail.Response.Status != 0 || fail.Time != 20 || fail.Timings.Wait != 20 || fail.Timings.Receive != 0 {
		t.Fatalf("失败条目 timings/status 异常：%+v time=%v", fail.Timings, fail.Time)
	}

	hop1 := doc.Log.Entries[2]
	if hop1.Request.URL != "http://example.test/old" || hop1.Response.Status != 302 || hop1.Response.RedirectURL != "http://example.test/new" {
		t.Fatalf("重定向首跳异常：%+v", hop1)
	}
	if hop1.Time != 10 || hop1.Timings.Wait != 10 {
		t.Fatalf("重定向首跳 timings 异常：%+v", hop1.Timings)
	}
	hop2 := doc.Log.Entries[3]
	if hop2.Request.URL != "http://example.test/new" || hop2.Response.Status != 200 {
		t.Fatalf("重定向第二跳异常：%+v", hop2)
	}
	if hop2.RedirectFrom != "http://example.test/old" {
		t.Fatalf("第二跳应记录 _w7hRedirectFrom：%+v", hop2)
	}
	if hop2.Timings.Wait != 40 || hop2.Timings.Receive != 20 || hop2.Time != 60 {
		t.Fatalf("重定向第二跳 timings 异常：%+v time=%v", hop2.Timings, hop2.Time)
	}

	// 序列化文档通过自研校验器。
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ValidateHAR(data, summary); err != nil {
		t.Fatalf("聚合结果未通过 HAR 1.2 校验：%v", err)
	}
}

// ---- AC-2：有界事件队列（丢最旧、计数告警、不阻塞 reader） ----

func TestHARQueueBoundedDropOldestDoesNotBlockReader(t *testing.T) {
	oldCap := harQueueCap
	// 容量必须 >= setup 事件的 3 条（req/resp/fin）：单核或高负载下消费 goroutine
	// 可能在这 3 次投递之间不被调度，若容量更小会把 requestWillBeSent 挤出队列，
	// 后续 resp/fin 变成孤儿事件，body 抓取永不发生（CI 单测曾因此超时）。
	harQueueCap = 3
	defer func() { harQueueCap = oldCap }()

	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	block := make(chan struct{})
	conn.setBodies(map[string]harBodyReply{"r1": {body: "slow-body"}})
	conn.setBlock(block)

	if err := p.StartHAR(context.Background(), core.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq("r1", "http://example.test/slow", 100.0, harWall(1), "frameA", "XHR", nil, ""))
	harEmit(conn, "Network.responseReceived", harResp("r1", 100.1, "XHR", 200, "OK", "text/plain", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r1", 100.2, 9))

	// 等消费 goroutine 卡在慢响应体抓取上；此刻 setup 批次已被取走，队列为空。
	harWaitFor(t, func() bool { return len(conn.callsBy("Network.getResponseBody")) >= 1 }, "body 抓取开始")

	// reader（事件回调）继续投递 5 个事件：必须立即返回，不能阻塞；
	// 容量 3 → 保留最新 3 条，丢最旧 2 条并计数。
	start := time.Now()
	for i := 0; i < 5; i++ {
		harEmit(conn, "Network.loadingFinished", harFinished("unknown", 200.0+float64(i), 0))
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("reader 被慢消费者阻塞了 %v", elapsed)
	}

	close(block)
	_, summary := harStoppedDoc(t, p)
	if summary.Entries != 1 {
		t.Fatalf("应保留 1 条已采集条目：%+v", summary)
	}
	if summary.DroppedEvents != 2 {
		t.Fatalf("队列容量 3、投递 5 条应丢最旧 2 条，实际 DroppedEvents=%d", summary.DroppedEvents)
	}
}

// ---- AC-2：entries 达上限丢最旧并计数 ----

func TestHAREntryCapDropsOldest(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	if err := p.StartHAR(context.Background(), core.HAROptions{MaxEntries: 3, SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	for i := 1; i <= 5; i++ {
		id := "r" + string(rune('0'+i))
		ts := 200.0 + float64(i)
		harEmit(conn, "Network.requestWillBeSent", harReq(id, "http://example.test/req/"+id, ts, harWall(float64(i)), "frameA", "XHR", nil, ""))
		harEmit(conn, "Network.responseReceived", harResp(id, ts+0.01, "XHR", 200, "OK", "text/plain", nil))
		harEmit(conn, "Network.loadingFinished", harFinished(id, ts+0.02, 1))
	}
	doc, summary := harStoppedDoc(t, p)
	if summary.Entries != 3 || len(doc.Log.Entries) != 3 {
		t.Fatalf("entries 上限 3 应保留 3 条：%+v", summary)
	}
	if summary.DroppedEntries != 2 {
		t.Fatalf("应丢弃最旧 2 条，实际 DroppedEntries=%d", summary.DroppedEntries)
	}
	for i, want := range []string{"/req/r3", "/req/r4", "/req/r5"} {
		if got := doc.Log.Entries[i].Request.URL; !strings.HasSuffix(got, want) {
			t.Fatalf("entries[%d] URL=%q，期望保留最新条目后缀 %q", i, got, want)
		}
	}
}

// ---- AC-3：响应体采集、文本/二进制、截断与失败元数据 ----

func TestHARResponseBodiesTextJSONBinaryTruncationAndError(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})

	limit := core.HARBodyLimitBytes
	longText := strings.Repeat("a", limit+128)
	rawBinary := make([]byte, limit+64)
	rawBinary[0] = 0x00
	rawBinary[1] = 0xff
	smallBinary := []byte{0x00, 0x01, 0xfe, 0xff}

	conn.setBodies(map[string]harBodyReply{
		"req-text":   {body: "hello world"},
		"req-json":   {body: `{"user":"alice","password":"p@ss","token":"tok"}`},
		"req-bin":    {body: base64.StdEncoding.EncodeToString(smallBinary), base64: true},
		"req-long":   {body: longText},
		"req-bigbin": {body: base64.StdEncoding.EncodeToString(rawBinary), base64: true},
		"req-err":    {err: errors.New("No data found")},
	})

	if err := p.StartHAR(context.Background(), core.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	emit := func(id, mime string) {
		harEmit(conn, "Network.requestWillBeSent", harReq(id, "http://example.test/"+id, 100.0, harWall(1), "frameA", "XHR", nil, ""))
		harEmit(conn, "Network.responseReceived", harResp(id, 100.01, "XHR", 200, "OK", mime, nil))
		harEmit(conn, "Network.loadingFinished", harFinished(id, 100.02, 10))
	}
	emit("req-text", "text/plain")
	emit("req-json", "application/json")
	emit("req-bin", "application/octet-stream")
	emit("req-long", "text/plain")
	emit("req-bigbin", "application/octet-stream")
	emit("req-err", "text/plain")

	doc, summary := harStoppedDoc(t, p)
	byID := map[string]core.HAREntry{}
	for _, e := range doc.Log.Entries {
		byID[strings.TrimPrefix(e.Request.URL, "http://example.test/")] = e
	}

	text := byID["req-text"]
	if text.Response.Content.Text != "hello world" || text.Response.Content.Encoding != "" || text.Response.Content.Size != 11 || text.Truncated {
		t.Fatalf("文本响应体落盘异常：%+v", text.Response.Content)
	}

	js := byID["req-json"]
	if strings.Contains(js.Response.Content.Text, "p@ss") || strings.Contains(js.Response.Content.Text, `"tok"`) {
		t.Fatalf("JSON 响应体未脱敏：%s", js.Response.Content.Text)
	}
	if !strings.Contains(js.Response.Content.Text, "alice") || !strings.Contains(js.Response.Content.Text, "[REDACTED]") {
		t.Fatalf("JSON 响应体脱敏后应保留非敏感字段与占位符：%s", js.Response.Content.Text)
	}

	bin := byID["req-bin"]
	if bin.Response.Content.Encoding != "base64" || bin.Response.Content.Size != int64(len(smallBinary)) {
		t.Fatalf("二进制响应体元数据异常：%+v", bin.Response.Content)
	}
	decoded, err := base64.StdEncoding.DecodeString(bin.Response.Content.Text)
	if err != nil || string(decoded) != string(smallBinary) {
		t.Fatalf("二进制响应体 base64 解码不一致：%v %v", decoded, err)
	}

	long := byID["req-long"]
	if !long.Truncated || long.OriginalSize != int64(len(longText)) {
		t.Fatalf("超限文本应带截断元数据：truncated=%v orig=%d", long.Truncated, long.OriginalSize)
	}
	if len(long.Response.Content.Text) != limit || long.Response.Content.Size != int64(len(longText)) {
		t.Fatalf("超限文本应截断到 1 MiB：len=%d size=%d", len(long.Response.Content.Text), long.Response.Content.Size)
	}

	bigBin := byID["req-bigbin"]
	if !bigBin.Truncated || bigBin.OriginalSize != int64(len(rawBinary)) || bigBin.Response.Content.Encoding != "base64" {
		t.Fatalf("超限二进制应带截断元数据：%+v orig=%d", bigBin.Response.Content, bigBin.OriginalSize)
	}
	decBig, err := base64.StdEncoding.DecodeString(bigBin.Response.Content.Text)
	if err != nil || len(decBig) != limit {
		t.Fatalf("超限二进制截断后解码长度=%d err=%v，期望 %d", len(decBig), err, limit)
	}

	errEntry := byID["req-err"]
	if !strings.Contains(errEntry.BodyError, "No data found") {
		t.Fatalf("响应体抓取失败应记 _w7hBodyError：%+v", errEntry)
	}
	if errEntry.Response.Status != 200 {
		t.Fatalf("响应体失败不应破坏条目响应信息：%+v", errEntry.Response)
	}

	if summary.TruncatedBodies != 2 {
		t.Fatalf("TruncatedBodies=%d，期望 2", summary.TruncatedBodies)
	}
	if summary.BodyErrors != 1 {
		t.Fatalf("BodyErrors=%d，期望 1", summary.BodyErrors)
	}
	if summary.Entries != 6 {
		t.Fatalf("BodyErrors 不应中断采集或丢条目：%+v", summary)
	}

	// 导出后的 JSON 里 _w7hTruncated/_w7hBodyError 元数据可见，且校验器通过。
	res, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: "bodies.har"})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ValidateHAR(raw, res.Summary); err != nil {
		t.Fatalf("导出文件校验失败：%v", err)
	}
	var generic struct {
		Log struct {
			Entries []map[string]interface{} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	seenTruncated, seenBodyErr := false, false
	for _, e := range generic.Log.Entries {
		if e["_w7hTruncated"] == true {
			seenTruncated = true
		}
		if _, ok := e["_w7hBodyError"]; ok {
			seenBodyErr = true
		}
	}
	if !seenTruncated || !seenBodyErr {
		t.Fatalf("导出 JSON 缺少 _w7hTruncated=%v 或 _w7hBodyError=%v", seenTruncated, seenBodyErr)
	}
}

// ---- AC-4：写入前脱敏 + NFR-6 grep 零命中 ----

func TestHARExportRedactionZeroNFR6Hits(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	conn.setBodies(map[string]harBodyReply{
		"r-secure": {body: `{"user":"alice","token":"resp-token-999","clientSecret":"resp-secret-777"}`},
	})

	if err := p.StartHAR(context.Background(), core.HAROptions{}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq(
		"r-secure",
		"http://user:basic-auth-pass@example.test/v1/login?token=qs-secret-value&sign=signed-val&api_key=key-value-xyz&ok=1",
		100.0, harWall(1), "frameA", "XHR",
		map[string]interface{}{
			"Authorization": "Bearer supersecrettoken",
			"Cookie":        "sid=cookie-secret-value",
			"X-Auth-Token":  "xauth-secret-4",
			"Content-Type":  "application/json",
			"X-Keep":        "visible-marker",
		},
		`{"username":"alice","password":"p@ssw0rd","secret":"s3cr3t","accessToken":"tok-123","note":"Bearer embedded-bearer-555"}`,
	))
	harEmit(conn, "Network.responseReceived", harResp("r-secure", 100.05, "XHR", 200, "OK", "application/json",
		map[string]interface{}{
			"Set-Cookie":   "sid=set-cookie-secret; HttpOnly",
			"Content-Type": "application/json",
		}))
	harEmit(conn, "Network.loadingFinished", harFinished("r-secure", 100.08, 120))

	res, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: "secure.har"})
	if err != nil {
		t.Fatalf("ExportHAR: %v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ValidateHAR(raw, res.Summary); err != nil {
		t.Fatalf("脱敏后 HAR 校验失败：%v", err)
	}
	rendered := string(raw)

	// NFR-6 grep 关键字：植入的敏感值必须零命中。
	keywords := []string{
		"supersecrettoken", "cookie-secret-value", "xauth-secret-4", "qs-secret-value",
		"signed-val", "key-value-xyz", "basic-auth-pass", "p@ssw0rd", "s3cr3t",
		"tok-123", "embedded-bearer-555", "set-cookie-secret", "resp-token-999", "resp-secret-777",
	}
	for _, kw := range keywords {
		if strings.Contains(rendered, kw) {
			t.Fatalf("NFR-6 扫描命中 %q：\n%s", kw, rendered)
		}
	}
	schemeToken := regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{6,}`)
	if loc := schemeToken.FindString(rendered); loc != "" {
		t.Fatalf("NFR-6 扫描命中方案令牌 %q", loc)
	}
	// 脱敏痕迹与非敏感保留标记（防"零命中"因输出为空而假通过）。
	for _, marker := range []string{"[REDACTED]", "application/json", "visible-marker", "alice", "ok=1"} {
		if !strings.Contains(rendered, marker) {
			t.Fatalf("导出结果缺少非敏感保留标记 %q：\n%s", marker, rendered)
		}
	}
}

// ---- AC-5：导出路径门禁与审计 ----

func TestHARExportPathPolicyAndAudit(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	p, conn, rec := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}})
	if err := p.StartHAR(context.Background(), core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq("r1", "http://example.test/p", 100.0, harWall(1), "frameA", "Document", nil, ""))
	harEmit(conn, "Network.loadingFailed", harFailed("r1", 100.01, "net::ERR_ABORTED"))
	if _, err := p.StopHAR(context.Background()); err != nil {
		t.Fatalf("StopHAR: %v", err)
	}

	// 1) 白名单外。
	outsidePath := filepath.Join(outside, "trace.har")
	before := len(rec.Audits())
	if _, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: outsidePath, FrameID: "f0000030"}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外导出应拒绝，实际 %v", err)
	}
	if _, err := os.Stat(outsidePath); !os.IsNotExist(err) {
		t.Fatalf("越界拒绝不应产生文件：%v", err)
	}
	audits := rec.Audits()
	if len(audits) != before+1 {
		t.Fatalf("越界拒绝应写 1 条审计，实际 %d", len(audits)-before)
	}
	a := audits[len(audits)-1]
	if a.Action != string(core.LocalFileHAR) || a.Result != core.AuditResultDenied || a.ErrorCode != core.CodePathNotAllowed || a.FrameID != "f0000030" {
		t.Fatalf("越界拒绝审计异常：%+v", a)
	}

	// 2) `..` 逃逸。
	dotdot := root + string(os.PathSeparator) + "nested" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "escape.har"
	if _, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: dotdot}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("`..` 逃逸应拒绝，实际 %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.har")); !os.IsNotExist(err) {
		t.Fatalf("`..` 逃逸不应产生文件：%v", err)
	}

	// 3) 符号链接/目录联接逃逸。
	link := filepath.Join(root, "escape-link")
	createDirEscapeLink(t, link, outside, runtime.GOOS == "windows")
	linkTarget := filepath.Join(link, "escaped.har")
	if _, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: linkTarget}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("链接逃逸应拒绝，实际 %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped.har")); !os.IsNotExist(err) {
		t.Fatalf("链接逃逸不应在目标目录产生文件：%v", err)
	}

	// 4) 已存在文件拒绝覆盖。
	existing := filepath.Join(root, "existing.har")
	writeLocalTestFile(t, existing, "keep-me")
	if _, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: existing}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("已存在文件应拒绝覆盖，实际 %v", err)
	}
	if raw, _ := os.ReadFile(existing); string(raw) != "keep-me" {
		t.Fatalf("拒绝覆盖不得改动既有文件：%q", raw)
	}
	denied := rec.Audits()
	for _, a := range denied[len(denied)-3:] {
		if a.Action != string(core.LocalFileHAR) || a.Result != core.AuditResultDenied || a.ErrorCode != core.CodePathNotAllowed {
			t.Fatalf("拒绝审计异常：%+v", a)
		}
	}

	// 5) 合法导出：产物记录、文件内容、审计。
	beforeOK := len(rec.Audits())
	res, err := p.ExportHAR(context.Background(), core.HARExportOptions{Path: filepath.Join("out", "trace.har"), FrameID: "f0000031"})
	if err != nil {
		t.Fatalf("合法导出失败：%v", err)
	}
	wantPath := filepath.Join(canonicalLocalTestPath(t, root), "out", "trace.har")
	if !sameLocalTestPath(res.Path, wantPath) {
		t.Fatalf("导出路径=%q，期望 %q", res.Path, wantPath)
	}
	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if res.Size != int64(len(data)) || res.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("产物记录与落盘文件不一致：%+v", res)
	}
	if res.Artifact.Kind != core.ArtifactHAR || res.Summary.Entries != 1 {
		t.Fatalf("HAR 结果异常：%+v", res)
	}
	if err := res.Validate(); err != nil {
		t.Fatalf("HAR 结果未通过校验：%v", err)
	}
	if err := core.ValidateHAR(data, res.Summary); err != nil {
		t.Fatalf("落盘 HAR 未通过校验：%v", err)
	}
	okAudits := rec.Audits()
	if len(okAudits) != beforeOK+1 {
		t.Fatalf("合法导出应写 1 条审计，实际 %d", len(okAudits)-beforeOK)
	}
	last := okAudits[len(okAudits)-1]
	if last.Action != string(core.LocalFileHAR) || last.Result != core.AuditResultAllowed || last.ErrorCode != "" || last.FrameID != "f0000031" {
		t.Fatalf("合法导出审计异常：%+v", last)
	}
}

// ---- AC-6：只读模式允许采集与导出；既有只读门禁不回归 ----

func TestHARReadOnlyAllowsCollectAndExport(t *testing.T) {
	root := t.TempDir()
	p, conn, rec := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}, ReadOnly: true})
	ctx := context.Background()

	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("只读模式应允许采集：%v", err)
	}
	harEmit(conn, "Network.requestWillBeSent", harReq("r1", "http://example.test/ro", 100.0, harWall(1), "frameA", "Document", nil, ""))
	harEmit(conn, "Network.responseReceived", harResp("r1", 100.01, "Document", 200, "OK", "text/html", nil))
	harEmit(conn, "Network.loadingFinished", harFinished("r1", 100.02, 10))
	if _, err := p.StopHAR(ctx); err != nil {
		t.Fatalf("只读模式应允许 stop：%v", err)
	}

	res, err := p.ExportHAR(ctx, core.HARExportOptions{Path: "readonly.har"})
	if err != nil {
		t.Fatalf("只读模式应允许 HAR 导出（SPEC-049 R2）：%v", err)
	}
	if res.Summary.Entries != 1 {
		t.Fatalf("只读导出摘要异常：%+v", res.Summary)
	}
	if _, err := os.Stat(res.Path); err != nil {
		t.Fatalf("只读导出文件不存在：%v", err)
	}
	audits := rec.Audits()
	last := audits[len(audits)-1]
	if last.Action != string(core.LocalFileHAR) || last.Result != core.AuditResultAllowed {
		t.Fatalf("只读 HAR 导出审计异常：%+v", last)
	}
	// 只读拒绝能力保留：白名单外 HAR 导出仍拒绝。
	outside := filepath.Join(t.TempDir(), "x.har")
	if _, err := p.ExportHAR(ctx, core.HARExportOptions{Path: outside}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("只读模式白名单外 HAR 导出仍应拒绝，实际 %v", err)
	}

	// 既有 M3 动作的只读 deny 不回归（HAR 豁免仅限 LocalFileHAR）。
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, filepath.Join(root, "shot.png"), "", []byte("png")); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读截图导出仍应返回 read_only，实际 %v", err)
	}
}

func TestHARCapabilityFailClosed(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}}, core.CapabilitiesM2)
	ctx := context.Background()

	if err := p.StartHAR(ctx, core.HAROptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明 HAR 能力位 start 应返回 unsupported_capability，实际 %v", err)
	}
	if _, err := p.StopHAR(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明 HAR 能力位 stop 应返回 unsupported_capability，实际 %v", err)
	}
	if _, err := p.ExportHAR(ctx, core.HARExportOptions{Path: "x.har"}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明 HAR 能力位 export 应返回 unsupported_capability，实际 %v", err)
	}
	if got := len(conn.callsBy("Network.enable")); got != 0 {
		t.Fatalf("能力门禁后不应调用 Network.enable，实际 %d", got)
	}
	// 只声明 M3 能力同样 fail closed。
	p2, _, _ := newHARTestPage(t, core.EngineOptions{AllowedLocalPaths: []string{root}}, core.CapabilitiesM2|core.CapabilitiesM3)
	if err := p2.StartHAR(ctx, core.HAROptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("只声明 M3 能力时应 fail closed，实际 %v", err)
	}
}

// ---- root session + 全部 OOPIF session 启用 Network，子 session 事件入 HAR ----

type harOOPIFConn struct {
	mu      sync.Mutex
	calls   []protoCall
	events  []func(string, json.RawMessage)
	child   Conn
	frameID string
}

func (c *harOOPIFConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	c.mu.Lock()
	c.calls = append(c.calls, protoCall{Method: method})
	frameID := c.frameID
	c.mu.Unlock()
	if method == "Page.getFrameTree" && out != nil {
		if frameID == "" {
			frameID = "rootframe"
		}
		raw := `{"frameTree":{"frame":{"id":"` + frameID + `","loaderId":"L1","url":"http://example.test/"}}}`
		return json.Unmarshal([]byte(raw), out)
	}
	return nil
}

func (c *harOOPIFConn) Eval(ctx context.Context, expr string, out interface{}) error { return nil }

func (c *harOOPIFConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.events = append(c.events, fn)
	c.mu.Unlock()
}

func (c *harOOPIFConn) Close() error { return nil }
func (c *harOOPIFConn) Alive() bool  { return true }

func (c *harOOPIFConn) ChildSession(id string) Conn { return c.child }

func (c *harOOPIFConn) emit(method string, payload interface{}) {
	c.mu.Lock()
	handlers := make([]func(string, json.RawMessage), len(c.events))
	copy(handlers, c.events)
	c.mu.Unlock()
	b, _ := json.Marshal(payload)
	for _, fn := range handlers {
		fn(method, json.RawMessage(b))
	}
}

func (c *harOOPIFConn) callCount(method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, call := range c.calls {
		if call.Method == method {
			n++
		}
	}
	return n
}

func TestHAROOPIFSessionsEnableNetworkAndTagFrameID(t *testing.T) {
	childConn := &harOOPIFConn{frameID: "childframe"}
	rootConn := &harOOPIFConn{child: childConn}
	eng := newProtoEngine(core.EngineOptions{AllowedLocalPaths: []string{t.TempDir()}})
	eng.opts.Capabilities = core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4
	p := newPage(eng, Target{ID: "rootframe", Type: "page", URL: "http://example.test/"}, rootConn, "", false)
	rootConn.OnEvent(p.handleEvent)

	ctx := context.Background()
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	if got := rootConn.callCount("Network.enable"); got != 1 {
		t.Fatalf("root session 应被启用 Network 1 次，实际 %d", got)
	}

	// 录制期间新挂载 OOPIF 子 session：应自动补启用 Network 域。
	p.attachFrameSession(p.frames.root, "childframe", "session-child-1")
	harWaitFor(t, func() bool { return childConn.callCount("Network.enable") >= 1 }, "子 session 补启用 Network")

	// 子 session 的事件经 handleFrameEvent 进入 HAR，并标注 frameId。
	childConn.emit("Network.requestWillBeSent", harReq("c1", "http://cdn.example.test/lib.js", 100.0, harWall(1), "childframe", "Script", nil, ""))
	childConn.emit("Network.responseReceived", harResp("c1", 100.05, "Script", 200, "OK", "application/javascript", nil))
	childConn.emit("Network.loadingFinished", harFinished("c1", 100.1, 50))

	// root session 的事件同样被采集。
	rootConn.emit("Network.requestWillBeSent", harReq("root1", "http://example.test/", 100.0, harWall(1), "rootframe", "Document", nil, ""))
	rootConn.emit("Network.loadingFailed", harFailed("root1", 100.02, "net::ERR_ABORTED"))

	doc, summary := harStoppedDoc(t, p)
	if summary.Entries != 2 || len(doc.Log.Entries) != 2 {
		t.Fatalf("root 与 OOPIF 事件都应进入 HAR：%+v entries=%+v", summary, doc.Log.Entries)
	}
	var childEntry, rootEntry *core.HAREntry
	for i := range doc.Log.Entries {
		e := &doc.Log.Entries[i]
		switch e.Request.URL {
		case "http://cdn.example.test/lib.js":
			childEntry = e
		case "http://example.test/":
			rootEntry = e
		}
	}
	if childEntry == nil || childEntry.FrameID != "childframe" || childEntry.ResourceType != "Script" {
		t.Fatalf("OOPIF 条目 frameId/resourceType 异常：%+v", childEntry)
	}
	if rootEntry == nil || rootEntry.FrameID != "rootframe" {
		t.Fatalf("root 条目 frameId 异常：%+v", rootEntry)
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"_w7hFrameId":"childframe"`) {
		t.Fatalf("导出 JSON 应包含 _w7hFrameId：%s", string(data))
	}
	if err := core.ValidateHAR(data, summary); err != nil {
		t.Fatalf("OOPIF 采集结果未通过校验：%v", err)
	}
}
