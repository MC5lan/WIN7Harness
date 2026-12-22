package page

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

type downloadCall struct {
	method string
	params interface{}
}

type downloadTestConn struct {
	mu          sync.Mutex
	calls       []downloadCall
	onEvent     func(string, json.RawMessage)
	unsupported map[string]error
	onCall      func(string, interface{})
	callHook    func(context.Context, string, interface{}) error
	closed      bool
}

func (c *downloadTestConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.calls = append(c.calls, downloadCall{method: method, params: params})
	err := c.unsupported[method]
	hook := c.onCall
	callHook := c.callHook
	c.mu.Unlock()
	if hook != nil {
		hook(method, params)
	}
	if callHook != nil {
		if hookErr := callHook(ctx, method, params); hookErr != nil {
			return hookErr
		}
	}
	return err
}

func (c *downloadTestConn) Eval(context.Context, string, interface{}) error { return nil }

func (c *downloadTestConn) OnEvent(fn func(string, json.RawMessage)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

func (c *downloadTestConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *downloadTestConn) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *downloadTestConn) emit(method string, payload interface{}) {
	c.mu.Lock()
	fn := c.onEvent
	c.mu.Unlock()
	if fn == nil {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	fn(method, json.RawMessage(raw))
}

func (c *downloadTestConn) callsOf(method string) []downloadCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []downloadCall
	for _, call := range c.calls {
		if call.method == method {
			out = append(out, call)
		}
	}
	return out
}

func (c *downloadTestConn) setUnsupported(method string, err error) {
	c.mu.Lock()
	if c.unsupported == nil {
		c.unsupported = map[string]error{}
	}
	if err == nil {
		delete(c.unsupported, method)
	} else {
		c.unsupported[method] = err
	}
	c.mu.Unlock()
}

type downloadTestTransport struct {
	mu        sync.Mutex
	seq       uint64
	ctxSeq    uint64
	targets   map[string]Target
	conns     map[string]*downloadTestConn
	dialCount int
}

func newDownloadTestTransport() *downloadTestTransport {
	return &downloadTestTransport{targets: map[string]Target{}, conns: map[string]*downloadTestConn{}}
}

func (t *downloadTestTransport) SharedBrowserSession() bool { return true }

func (t *downloadTestTransport) Targets(context.Context) ([]Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Target, 0, len(t.targets))
	for _, target := range t.targets {
		out = append(out, target)
	}
	return out, nil
}

func (t *downloadTestTransport) Dial(_ context.Context, wsURL string) (Conn, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dialCount++
	conn := t.conns[wsURL]
	if conn == nil {
		return nil, fmt.Errorf("没有假连接 %q", wsURL)
	}
	return conn, nil
}

func (t *downloadTestTransport) newTargetLocked(rawURL, contextID string) Target {
	t.seq++
	id := fmt.Sprintf("%032x", uint64(0x1000)+t.seq)
	ws := fmt.Sprintf("fake://%s", id)
	target := Target{ID: id, Type: "page", URL: rawURL, WSUrl: ws, OpenerID: contextID}
	t.targets[id] = target
	t.conns[ws] = &downloadTestConn{unsupported: map[string]error{}}
	return target
}

func (t *downloadTestTransport) NewTarget(_ context.Context, rawURL string) (Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.newTargetLocked(rawURL, ""), nil
}

func (t *downloadTestTransport) NewTargetIn(_ context.Context, rawURL, contextID string) (Target, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.newTargetLocked(rawURL, contextID), nil
}

func (t *downloadTestTransport) CloseTarget(_ context.Context, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.targets, id)
	return nil
}

func (t *downloadTestTransport) CreateBrowserContext(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ctxSeq++
	return fmt.Sprintf("%032X", uint64(0xABC000)+t.ctxSeq), nil
}

func (t *downloadTestTransport) BrowserContexts(context.Context) ([]string, error) { return nil, nil }

func (t *downloadTestTransport) DisposeBrowserContext(context.Context, string) error { return nil }

type downloadHarness struct {
	engine    *Engine
	context   *Context
	page      *Page
	conn      *downloadTestConn
	rec       *core.Recorder
	root      string
	transport *downloadTestTransport
}

func newDownloadHarness(t *testing.T, mutate func(*core.EngineOptions)) *downloadHarness {
	t.Helper()
	root := normalizeExistingPathTree(t.TempDir())
	rec := &core.Recorder{}
	opts := core.EngineOptions{
		Name:              "download-fake",
		Capabilities:      core.CapabilitiesM2,
		Timeouts:          core.DefaultTimeouts(),
		Observer:          rec,
		AllowedLocalPaths: []string{root},
	}.Normalize()
	if mutate != nil {
		mutate(&opts)
	}
	tr := newDownloadTestTransport()
	eng := NewEngineWithGuardPolicy(opts, tr, nil)
	h := &downloadHarness{engine: eng, rec: rec, root: root, transport: tr}
	t.Cleanup(func() {
		_ = eng.Close(context.Background())
	})
	c := h.newContext(t, core.ContextOptions{})
	cp, err := c.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	h.context = c
	h.page = cp.(*Page)
	h.conn = h.page.conn.(*downloadTestConn)
	return h
}

func (h *downloadHarness) newContext(t *testing.T, opt core.ContextOptions) *Context {
	t.Helper()
	c, err := h.engine.NewContext(context.Background(), opt)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	return c.(*Context)
}

func (h *downloadHarness) configure(t *testing.T) string {
	t.Helper()
	if err := h.page.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("ConfigureDownload: %v", err)
	}
	calls := h.conn.callsOf("Browser.setDownloadBehavior")
	if len(calls) == 0 {
		t.Fatal("未调用 Browser.setDownloadBehavior")
	}
	return calls[len(calls)-1].params.(map[string]interface{})["downloadPath"].(string)
}

func dlParams(call downloadCall) map[string]interface{} {
	return call.params.(map[string]interface{})
}

func downloadFrame(p *Page) string {
	_, _, frame := p.auditTarget("")
	return frame
}

func emitWillBegin(conn *downloadTestConn, p *Page, guid, name, rawURL string) {
	conn.emit("Browser.downloadWillBegin", map[string]interface{}{
		"frameId":           downloadFrame(p),
		"guid":              guid,
		"url":               rawURL,
		"suggestedFilename": name,
	})
}

func emitProgress(conn *downloadTestConn, guid string, received, total int64, state string) {
	conn.emit("Browser.downloadProgress", map[string]interface{}{
		"guid":          guid,
		"receivedBytes": received,
		"totalBytes":    total,
		"state":         state,
	})
}

func emitCompletedFile(t *testing.T, conn *downloadTestConn, guid string, data []byte, finalPath string, total int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(finalPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	emitProgress(conn, guid, int64(len(data)), total, "completed")
}

func independentSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func waitDownload(t *testing.T, p *Page, opt core.DownloadWaitOptions) core.DownloadRecord {
	t.Helper()
	if opt.Timeout <= 0 {
		opt.Timeout = 3 * time.Second
	}
	rec, err := p.WaitForDownload(context.Background(), opt)
	if err != nil {
		t.Fatalf("WaitForDownload(%+v): %v", opt, err)
	}
	return rec
}

// SPEC-044 AC-1：优先 Browser.setDownloadBehavior，配置参数包含 allowAndName 与事件开关。
func TestDownloadConfigurePrefersBrowserBehavior(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	if got := len(h.conn.callsOf("Browser.setDownloadBehavior")); got != 1 {
		t.Fatalf("Browser 调用次数=%d，期望 1", got)
	}
	if got := len(h.conn.callsOf("Page.setDownloadBehavior")); got != 0 {
		t.Fatalf("Browser 可用时不应回退 Page，调用次数=%d", got)
	}
	params := dlParams(h.conn.callsOf("Browser.setDownloadBehavior")[0])
	if params["behavior"] != "allowAndName" || params["eventsEnabled"] != true {
		t.Fatalf("下载行为参数异常：%+v", params)
	}
	if params["downloadPath"] != dir || !pathWithinRoot(dir, h.root) || !strings.Contains(dir, "contexts") {
		t.Fatalf("下载目录不在 Context 隔离根内：root=%q dir=%q", h.root, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("下载目录未创建：%v", err)
	}
	audits := h.rec.Audits()
	if len(audits) != 1 || audits[0].Action != "download" || audits[0].Result != core.AuditResultAllowed || audits[0].ErrorCode != "" {
		t.Fatalf("允许审计异常：%+v", audits)
	}
	if audits[0].TargetID == "" || audits[0].PageID == "" || audits[0].FrameID == "" {
		t.Fatalf("审计缺少 target/page/frame：%+v", audits[0])
	}
}

// SPEC-044 AC-1/AC-6：Browser 不支持时回退 Page；两者均不可用返回能力错误且不写目录。
func TestDownloadConfigureFallbackAndUnsupported(t *testing.T) {
	t.Run("fallback", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		h.conn.setUnsupported("Browser.setDownloadBehavior", errors.New("method not found"))
		dir := h.configure(t)

		if got := len(h.conn.callsOf("Browser.setDownloadBehavior")); got != 1 {
			t.Fatalf("Browser 调用次数=%d", got)
		}
		pageCalls := h.conn.callsOf("Page.setDownloadBehavior")
		if len(pageCalls) != 1 {
			t.Fatalf("Page 回退次数=%d，期望 1", len(pageCalls))
		}
		params := dlParams(pageCalls[0])
		fallbackDir, _ := params["downloadPath"].(string)
		if params["behavior"] != "allow" || fallbackDir == "" || !pathWithinRoot(fallbackDir, dir) {
			t.Fatalf("Page 回退参数异常：%+v（context root=%q）", params, dir)
		}
		if _, err := os.Stat(fallbackDir); err != nil {
			t.Fatalf("回退目录未创建：%v", err)
		}
		last := h.rec.Audits()[len(h.rec.Audits())-1]
		if last.Result != core.AuditResultAllowed || last.ErrorCode != "" {
			t.Fatalf("回退允许审计异常：%+v", last)
		}
	})

	t.Run("context canceled during page fallback", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		h.conn.setUnsupported("Browser.setDownloadBehavior", errors.New("method not found"))
		ctx, cancel := context.WithCancel(context.Background())
		h.conn.mu.Lock()
		h.conn.callHook = func(callCtx context.Context, method string, _ interface{}) error {
			if method == "Page.setDownloadBehavior" {
				cancel()
				return callCtx.Err()
			}
			return nil
		}
		h.conn.mu.Unlock()
		err := h.page.ConfigureDownload(ctx, core.DownloadOptions{})
		if err == nil || !core.IsCode(err, core.CodeCanceled) {
			t.Fatalf("回退期间取消失败应返回 canceled，实际 %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(h.root, "contexts")); !os.IsNotExist(statErr) {
			t.Fatalf("取消失败不应写目录：%v", statErr)
		}
	})

	t.Run("both unsupported", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		h.conn.setUnsupported("Browser.setDownloadBehavior", errors.New("not implemented"))
		h.conn.setUnsupported("Page.setDownloadBehavior", errors.New("not implemented"))
		err := h.page.ConfigureDownload(context.Background(), core.DownloadOptions{})
		if err == nil || !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("两者不可用应返回 unsupported_capability，实际 %v", err)
		}
		pe, ok := core.AsPwError(err)
		if !ok || !strings.Contains(pe.Error(), "Browser.setDownloadBehavior") || !strings.Contains(pe.Error(), "Page.setDownloadBehavior") {
			t.Fatalf("能力错误缺少两种方法诊断：%v", err)
		}
		if _, statErr := os.Stat(filepath.Join(h.root, "contexts")); !os.IsNotExist(statErr) {
			t.Fatalf("两者不可用时不应写目录：%v", statErr)
		}
		last := h.rec.Audits()[len(h.rec.Audits())-1]
		if last.Result != core.AuditResultFailed || last.ErrorCode != core.CodeUnsupported {
			t.Fatalf("能力失败审计异常：%+v", last)
		}
	})
}

// SPEC-044 AC-2：事件阶段单调、归属明确；慢消费者和页面关闭不阻塞下载状态机。
func TestDownloadEventsMonotonicSlowConsumerAndPageClose(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	var eventsMu sync.Mutex
	var events []core.DownloadEvent
	unsubFast := h.page.OnDownload(func(ev core.DownloadEvent) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	})
	defer unsubFast()

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	unsubSlow := h.page.OnDownload(func(core.DownloadEvent) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
	})
	defer unsubSlow()

	guid := "11111111-1111-1111-1111-111111111111"
	data := []byte("multi-event-download")
	emitWillBegin(h.conn, h.page, guid, "multi.bin", "http://example.test/multi.bin")
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("慢消费者回调未启动")
	}
	emitProgress(h.conn, guid, 5, int64(len(data)), "inProgress")
	emitProgress(h.conn, guid, int64(len(data)), int64(len(data)), "inProgress")
	// 浏览器会同时发送 Page/Browser 域的同值事件，同值重复不能重复推进。
	h.conn.emit("Page.downloadProgress", map[string]interface{}{
		"guid": guid, "receivedBytes": len(data), "totalBytes": len(data), "state": "inProgress",
	})
	emitCompletedFile(t, h.conn, guid, data, filepath.Join(dir, guid), int64(len(data)))

	rec := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "multi.bin", Timeout: 2 * time.Second})
	if rec.ID != guid {
		t.Fatalf("下载标识=%q，期望 %q", rec.ID, guid)
	}

	deadline := time.Now().Add(time.Second)
	for {
		eventsMu.Lock()
		n := len(events)
		eventsMu.Unlock()
		if n >= 4 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	eventsMu.Lock()
	got := append([]core.DownloadEvent(nil), events...)
	eventsMu.Unlock()
	if len(got) != 4 {
		t.Fatalf("事件数=%d，期望 4（去重后）：%+v", len(got), got)
	}
	lastRank := -1
	for i, ev := range got {
		rank := ev.Phase.Rank()
		if rank < lastRank {
			t.Fatalf("阶段倒退：%+v", got)
		}
		lastRank = rank
		if ev.ID != guid || ev.TargetID != h.page.ID() || ev.PageID != h.page.ID() || ev.FrameID == "" {
			t.Fatalf("事件归属异常：%+v", ev)
		}
		if i == len(got)-1 && (ev.Phase != core.DownloadPhaseCompleted || ev.State != "completed") {
			t.Fatalf("最后事件不是 completed：%+v", ev)
		}
	}

	// 页面关闭不等待慢消费者，也不阻塞同 Context 其他页面的下载。
	start := time.Now()
	if err := h.page.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("慢消费者阻塞了页面关闭：%s", elapsed)
	}
	cp2, err := h.context.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("同 Context 新页面: %v", err)
	}
	p2 := cp2.(*Page)
	conn2 := p2.conn.(*downloadTestConn)
	if err := p2.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("新页面 ConfigureDownload: %v", err)
	}
	dir2 := dlParams(conn2.callsOf("Browser.setDownloadBehavior")[0])["downloadPath"].(string)
	guid2 := "22222222-2222-2222-2222-222222222222"
	data2 := []byte("second-page")
	emitWillBegin(conn2, p2, guid2, "second.bin", "http://example.test/second.bin")
	emitCompletedFile(t, conn2, guid2, data2, filepath.Join(dir2, guid2), int64(len(data2)))
	rec2 := waitDownload(t, p2, core.DownloadWaitOptions{FileName: "second.bin", Timeout: 2 * time.Second})
	if rec2.Size != int64(len(data2)) || rec2.PageID != p2.ID() {
		t.Fatalf("新页面下载记录异常：%+v", rec2)
	}
}

// SPEC-044 AC-3/AC-4/AC-7：等待筛选、超时/取消/字节不符不误报，成功记录可由独立读取复算。
func TestDownloadWaitValidationAndRecord(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	// 独立读取比对 + URL 脱敏 + Downloads 查询。
	guid := "33333333-3333-3333-3333-333333333333"
	data := []byte("verified-download-payload")
	emitWillBegin(h.conn, h.page, guid, "report.csv", "http://alice:superpass@example.test/report.csv?token=topsecret&safe=1#frag")
	emitProgress(h.conn, guid, 10, int64(len(data)), "inProgress")
	emitCompletedFile(t, h.conn, guid, data, filepath.Join(dir, guid), int64(len(data)))
	rec := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "REPORT.CSV", Size: int64(len(data)), Timeout: 2 * time.Second})
	if !filepath.IsAbs(rec.Path) {
		t.Fatalf("记录路径不是绝对路径：%q", rec.Path)
	}
	onDisk, err := os.ReadFile(rec.Path)
	if err != nil {
		t.Fatalf("os.ReadFile: %v", err)
	}
	if string(onDisk) != string(data) || rec.Size != int64(len(onDisk)) || rec.SHA256 != independentSHA(onDisk) {
		t.Fatalf("记录与独立读取不一致：rec=%+v sha=%s", rec, independentSHA(onDisk))
	}
	if rec.Artifact.Kind != core.ArtifactDownload || rec.Artifact.Path != rec.Path ||
		rec.Artifact.Bytes != rec.Size || rec.Artifact.SHA256 != rec.SHA256 {
		t.Fatalf("统一下载产物记录不一致：%+v", rec.Artifact)
	}
	if err := rec.Validate(); err != nil {
		t.Fatalf("下载记录校验失败：%v", err)
	}
	if strings.Contains(rec.URL, "superpass") || strings.Contains(rec.URL, "alice") ||
		strings.Contains(rec.URL, "topsecret") || strings.Contains(rec.URL, "frag") {
		t.Fatalf("下载记录泄漏敏感 URL：%q", rec.URL)
	}
	auditJSON, _ := json.Marshal(h.rec.Audits())
	if strings.Contains(string(auditJSON), "superpass") || strings.Contains(string(auditJSON), "topsecret") {
		t.Fatalf("审计泄漏敏感 URL：%s", auditJSON)
	}
	listed := h.page.Downloads()
	if len(listed) != 1 || listed[0].Path != rec.Path || listed[0].SHA256 != rec.SHA256 {
		t.Fatalf("Downloads 未返回已完成记录：%+v", listed)
	}

	// 按文件名/大小筛选第二份下载。
	guid2 := "44444444-4444-4444-4444-444444444444"
	data2 := []byte("second-target")
	emitWillBegin(h.conn, h.page, guid2, "other.bin", "http://example.test/other.bin")
	emitCompletedFile(t, h.conn, guid2, data2, filepath.Join(dir, guid2), int64(len(data2)))
	rec2 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "other.bin", Size: int64(len(data2)), Timeout: 2 * time.Second})
	if rec2.ID != guid2 || rec2.Size != int64(len(data2)) {
		t.Fatalf("筛选结果异常：%+v", rec2)
	}

	// 期望字节数不符：不得返回成功。
	guid3 := "55555555-5555-5555-5555-555555555555"
	emitWillBegin(h.conn, h.page, guid3, "mismatch.bin", "http://example.test/mismatch.bin")
	emitCompletedFile(t, h.conn, guid3, []byte("1234"), filepath.Join(dir, guid3), 4)
	_, err = h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "mismatch.bin", Size: 5, Timeout: 2 * time.Second})
	if err == nil || !core.IsCode(err, core.CodeValidationFailed) {
		t.Fatalf("字节数不符应返回 validation_failed，实际 %v", err)
	}
	lastAudit := h.rec.Audits()[len(h.rec.Audits())-1]
	if lastAudit.Result != core.AuditResultFailed || lastAudit.ErrorCode != core.CodeValidationFailed {
		t.Fatalf("校验失败审计异常：%+v", lastAudit)
	}

	// 浏览器取消。
	guid4 := "66666666-6666-6666-6666-666666666666"
	emitWillBegin(h.conn, h.page, guid4, "canceled.bin", "http://example.test/canceled.bin")
	emitProgress(h.conn, guid4, 1, 10, "canceled")
	_, err = h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "canceled.bin", Timeout: time.Second})
	if err == nil || !core.IsCode(err, core.CodeDownloadFailed) {
		t.Fatalf("取消下载应返回 download_failed，实际 %v", err)
	}

	// 上下文取消。
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = h.page.WaitForDownload(cancelCtx, core.DownloadWaitOptions{FileName: "never.bin", Timeout: time.Second})
	if err == nil || !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("调用方取消应返回 canceled，实际 %v", err)
	}
}

func TestDownloadWaitTimeoutTempOnlyAndDelayedStability(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	// 只有临时文件：即使收到 completed 事件也不能记完成或误报成功。
	guid := "77777777-7777-7777-7777-777777777777"
	emitWillBegin(h.conn, h.page, guid, "partial.bin", "http://example.test/partial.bin")
	tempPath := filepath.Join(dir, guid+".crdownload")
	if err := os.WriteFile(tempPath, []byte("temporary"), 0o600); err != nil {
		t.Fatal(err)
	}
	emitProgress(h.conn, guid, 9, 9, "completed")
	_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "partial.bin", Timeout: 120 * time.Millisecond})
	if err == nil || !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("只有临时文件应超时失败，实际 %v", err)
	}
	if len(h.page.Downloads()) != 0 {
		t.Fatalf("只有临时文件却进入完成记录：%+v", h.page.Downloads())
	}
	last := h.rec.Audits()[len(h.rec.Audits())-1]
	if last.Result != core.AuditResultFailed || last.ErrorCode != core.CodeTimeout {
		t.Fatalf("超时审计异常：%+v", last)
	}

	// 完成事件先到、最终文件延迟落盘并保留临时文件：必须等到落稳再返回。
	guid2 := "88888888-8888-8888-8888-888888888888"
	emitWillBegin(h.conn, h.page, guid2, "delayed.bin", "http://example.test/delayed.bin")
	emitProgress(h.conn, guid2, 7, 7, "completed")
	finalPath := filepath.Join(dir, guid2)
	temp2 := finalPath + ".crdownload"
	if err := os.WriteFile(temp2, []byte("delayed"), 0o600); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(80 * time.Millisecond)
		_ = os.WriteFile(finalPath, []byte("delayed"), 0o600)
		time.Sleep(60 * time.Millisecond)
		_ = os.Remove(temp2)
	}()
	start := time.Now()
	rec := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "delayed.bin", Size: 7, Timeout: 3 * time.Second})
	if time.Since(start) < 80*time.Millisecond {
		t.Fatalf("完成事件后文件尚未落稳就提前返回：%s", time.Since(start))
	}
	if rec.SHA256 != independentSHA([]byte("delayed")) || rec.Path != finalPath {
		t.Fatalf("延迟落稳记录异常：%+v", rec)
	}
}

// SPEC-044 AC-5/AC-6：同名不覆盖、白名单与只读门禁均发生在副作用之前。
func TestDownloadSameNameNoOverwriteAndPolicy(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	guid1 := "99999999-9999-9999-9999-999999999991"
	guid2 := "99999999-9999-9999-9999-999999999992"
	data1 := []byte("first-file")
	data2 := []byte("second-file-longer")
	emitWillBegin(h.conn, h.page, guid1, "same.bin", "http://example.test/a")
	emitCompletedFile(t, h.conn, guid1, data1, filepath.Join(dir, guid1), int64(len(data1)))
	rec1 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same.bin", Timeout: 2 * time.Second})

	emitWillBegin(h.conn, h.page, guid2, "same.bin", "http://example.test/b")
	emitCompletedFile(t, h.conn, guid2, data2, filepath.Join(dir, guid2), int64(len(data2)))
	rec2 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same.bin", Timeout: 2 * time.Second})
	if rec1.Path == rec2.Path {
		t.Fatalf("同名下载返回了相同路径：%q", rec1.Path)
	}
	got1, err := os.ReadFile(rec1.Path)
	if err != nil || string(got1) != string(data1) {
		t.Fatalf("第一次下载被覆盖或不可读：%q err=%v", got1, err)
	}
	got2, err := os.ReadFile(rec2.Path)
	if err != nil || string(got2) != string(data2) {
		t.Fatalf("第二次下载内容异常：%q err=%v", got2, err)
	}

	// 白名单外路径必须在配置下载行为之前被拒绝。
	outside := filepath.Join(t.TempDir(), "outside")
	before := len(h.conn.callsOf("Browser.setDownloadBehavior")) + len(h.conn.callsOf("Page.setDownloadBehavior"))
	err = h.page.ConfigureDownload(context.Background(), core.DownloadOptions{Directory: outside})
	if err == nil || !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外目录应返回 path_not_allowed，实际 %v", err)
	}
	after := len(h.conn.callsOf("Browser.setDownloadBehavior")) + len(h.conn.callsOf("Page.setDownloadBehavior"))
	if after != before {
		t.Fatalf("路径拒绝前误调用了下载行为：before=%d after=%d", before, after)
	}
	if _, statErr := os.Stat(outside); !os.IsNotExist(statErr) {
		t.Fatalf("白名单外目录不应被创建：%v", statErr)
	}
	last := h.rec.Audits()[len(h.rec.Audits())-1]
	if last.Result != core.AuditResultDenied || last.ErrorCode != core.CodePathNotAllowed {
		t.Fatalf("路径拒绝审计异常：%+v", last)
	}

	// 只读模式拒绝，不调用 CDP、不写目录。
	ro := newDownloadHarness(t, func(opts *core.EngineOptions) { opts.ReadOnly = true })
	err = ro.page.ConfigureDownload(context.Background(), core.DownloadOptions{})
	if err == nil || !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读应返回 read_only，实际 %v", err)
	}
	for _, call := range append(ro.conn.callsOf("Browser.setDownloadBehavior"), ro.conn.callsOf("Page.setDownloadBehavior")...) {
		params := dlParams(call)
		if params["behavior"] != "deny" || params["downloadPath"] != nil {
			t.Fatalf("只读模式只允许无目录的 deny 守卫：%+v", params)
		}
	}
	if _, statErr := os.Stat(filepath.Join(ro.root, "contexts")); !os.IsNotExist(statErr) {
		t.Fatalf("只读模式不应写目录：%v", statErr)
	}
	roLast := ro.rec.Audits()[len(ro.rec.Audits())-1]
	if roLast.Result != core.AuditResultDenied || roLast.ErrorCode != core.CodeReadOnly {
		t.Fatalf("只读拒绝审计异常：%+v", roLast)
	}
}

func TestDownloadFallbackSameNameUsesNextDirectory(t *testing.T) {
	h := newDownloadHarness(t, nil)
	h.conn.setUnsupported("Browser.setDownloadBehavior", errors.New("method not found"))
	rootDir := h.configure(t)

	// 目标根已存在同名用户文件：回退路径必须在新的空子目录下载，不得覆盖旧文件。
	oldData := []byte("existing-user-file")
	oldPath := filepath.Join(rootDir, "same-fallback.bin")
	if err := os.WriteFile(oldPath, oldData, 0o600); err != nil {
		t.Fatal(err)
	}
	pageCalls := h.conn.callsOf("Page.setDownloadBehavior")
	if len(pageCalls) < 1 {
		t.Fatal("未调用 Page.setDownloadBehavior 回退")
	}
	dir1 := dlParams(pageCalls[len(pageCalls)-1])["downloadPath"].(string)
	if dir1 == rootDir || !pathWithinRoot(dir1, rootDir) {
		t.Fatalf("回退首目录异常：root=%q dir1=%q", rootDir, dir1)
	}

	guid1 := "aaaaaaaa-1111-1111-1111-111111111111"
	guid2 := "bbbbbbbb-2222-2222-2222-222222222222"
	data1 := []byte("fallback-one")
	data2 := []byte("fallback-two")

	emitWillBegin(h.conn, h.page, guid1, "same-fallback.bin", "http://example.test/1")
	pageCalls = h.conn.callsOf("Page.setDownloadBehavior")
	dir2 := dlParams(pageCalls[len(pageCalls)-1])["downloadPath"].(string)
	if dir2 == dir1 || !pathWithinRoot(dir2, rootDir) {
		t.Fatalf("下一隔离目录异常：root=%q dir1=%q dir2=%q", rootDir, dir1, dir2)
	}
	emitCompletedFile(t, h.conn, guid1, data1, filepath.Join(dir1, "same-fallback.bin"), int64(len(data1)))
	rec1 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same-fallback.bin", Timeout: 2 * time.Second})

	emitWillBegin(h.conn, h.page, guid2, "same-fallback.bin", "http://example.test/2")
	pageCalls = h.conn.callsOf("Page.setDownloadBehavior")
	thirdDir := dlParams(pageCalls[len(pageCalls)-1])["downloadPath"].(string)
	if thirdDir == dir2 || !pathWithinRoot(thirdDir, rootDir) {
		t.Fatalf("第三隔离目录异常：%q", thirdDir)
	}
	emitCompletedFile(t, h.conn, guid2, data2, filepath.Join(dir2, "same-fallback.bin"), int64(len(data2)))
	rec2 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same-fallback.bin", Timeout: 2 * time.Second})

	if rec1.Path == rec2.Path || !pathWithinRoot(rec1.Path, dir1) || !pathWithinRoot(rec2.Path, dir2) {
		t.Fatalf("回退同名下载路径异常：%q / %q", rec1.Path, rec2.Path)
	}
	got1, _ := os.ReadFile(rec1.Path)
	got2, _ := os.ReadFile(rec2.Path)
	if string(got1) != string(data1) || string(got2) != string(data2) {
		t.Fatalf("回退同名下载内容被覆盖：%q / %q", got1, got2)
	}
	if old, err := os.ReadFile(oldPath); err != nil || string(old) != string(oldData) {
		t.Fatalf("回退下载覆盖了预置用户文件：%q err=%v", old, err)
	}

	// 同一页面重复 ConfigureDownload 时必须沿用当前轮换目录，不能把浏览器
	// 改回已含同名文件的根目录后仍按旧状态找文件。
	if err := h.page.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("重复 ConfigureDownload: %v", err)
	}
	pageCalls = h.conn.callsOf("Page.setDownloadBehavior")
	if got := dlParams(pageCalls[len(pageCalls)-1])["downloadPath"].(string); got != thirdDir {
		t.Fatalf("重复配置应沿用当前轮换目录：got=%q want=%q", got, thirdDir)
	}
	guid3 := "cccccccc-3333-3333-3333-333333333333"
	data3 := []byte("fallback-three")
	emitWillBegin(h.conn, h.page, guid3, "same-fallback.bin", "http://example.test/3")
	thirdPath := filepath.Join(thirdDir, "same-fallback.bin")
	emitCompletedFile(t, h.conn, guid3, data3, thirdPath, int64(len(data3)))
	rec3 := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same-fallback.bin", Timeout: 2 * time.Second})
	if rec3.Path != thirdPath || rec3.Path == rec1.Path || rec3.Path == rec2.Path {
		t.Fatalf("重复配置后的实际保存路径异常：%q", rec3.Path)
	}
	if got, _ := os.ReadFile(rec1.Path); string(got) != string(data1) {
		t.Fatalf("重复配置后第一次文件被改写：%q", got)
	}
}

// SPEC-044 AC-5/风险：隔离 Context 使用不同白名单子目录，不串号。
func TestDownloadContextDirectoriesIsolated(t *testing.T) {
	h := newDownloadHarness(t, nil)
	c1 := h.newContext(t, core.ContextOptions{Isolated: true})
	c2 := h.newContext(t, core.ContextOptions{Isolated: true})
	p1Iface, err := c1.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p2Iface, err := c2.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p1, p2 := p1Iface.(*Page), p2Iface.(*Page)
	conn1, conn2 := p1.conn.(*downloadTestConn), p2.conn.(*downloadTestConn)
	if err := p1.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := p2.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatal(err)
	}
	params1 := dlParams(conn1.callsOf("Browser.setDownloadBehavior")[0])
	params2 := dlParams(conn2.callsOf("Browser.setDownloadBehavior")[0])
	dir1, dir2 := params1["downloadPath"].(string), params2["downloadPath"].(string)
	if dir1 == dir2 || !pathWithinRoot(dir1, h.root) || !pathWithinRoot(dir2, h.root) {
		t.Fatalf("Context 下载目录未隔离：%q / %q", dir1, dir2)
	}
	if params1["browserContextId"] == "" || params2["browserContextId"] == "" || params1["browserContextId"] == params2["browserContextId"] {
		t.Fatalf("隔离 Context 未透传唯一 browserContextId：%+v / %+v", params1, params2)
	}
	guid1, guid2 := "cccccccc-1111-1111-1111-111111111111", "dddddddd-2222-2222-2222-222222222222"
	emitWillBegin(conn1, p1, guid1, "same.bin", "http://example.test/c1")
	emitWillBegin(conn2, p2, guid2, "same.bin", "http://example.test/c2")
	emitCompletedFile(t, conn1, guid1, []byte("ctx-one"), filepath.Join(dir1, guid1), 7)
	emitCompletedFile(t, conn2, guid2, []byte("ctx-two"), filepath.Join(dir2, guid2), 7)
	r1 := waitDownload(t, p1, core.DownloadWaitOptions{FileName: "same.bin", Timeout: 2 * time.Second})
	r2 := waitDownload(t, p2, core.DownloadWaitOptions{FileName: "same.bin", Timeout: 2 * time.Second})
	if !pathWithinRoot(r1.Path, dir1) || !pathWithinRoot(r2.Path, dir2) || r1.PageID == r2.PageID {
		t.Fatalf("Context 下载记录串号：%+v / %+v", r1, r2)
	}
}

func TestDownloadSizeFilterAndEventFileValidation(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	// 两个同名下载都已完成时，按大小筛选应命中对应记录而不是先到先得。
	g1, g2 := "eeeeeeee-1111-1111-1111-111111111111", "ffffffff-2222-2222-2222-222222222222"
	small, large := []byte("1234"), []byte("12345678")
	emitWillBegin(h.conn, h.page, g1, "same-size.bin", "http://example.test/small")
	emitCompletedFile(t, h.conn, g1, small, filepath.Join(dir, g1), 4)
	emitWillBegin(h.conn, h.page, g2, "same-size.bin", "http://example.test/large")
	emitCompletedFile(t, h.conn, g2, large, filepath.Join(dir, g2), 8)
	deadline := time.Now().Add(2 * time.Second)
	for len(h.page.Downloads()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.page.Downloads()) != 2 {
		t.Fatalf("后台落稳未生成两条记录：%+v", h.page.Downloads())
	}
	gotLarge := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same-size.bin", Size: 8, Timeout: time.Second})
	if gotLarge.ID != g2 || gotLarge.Size != 8 {
		t.Fatalf("按大小筛选未命中第二条：%+v", gotLarge)
	}
	gotSmall := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "same-size.bin", Size: 4, Timeout: time.Second})
	if gotSmall.ID != g1 || gotSmall.Size != 4 {
		t.Fatalf("按大小筛选未命中第一条：%+v", gotSmall)
	}

	// 浏览器完成事件声明的字节数与落盘文件不一致：不得登记为完成记录。
	g3 := "12121212-3333-3333-3333-333333333333"
	emitWillBegin(h.conn, h.page, g3, "bad-size.bin", "http://example.test/bad")
	if err := os.WriteFile(filepath.Join(dir, g3), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	emitProgress(h.conn, g3, 10, 10, "completed")
	_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "bad-size.bin", Timeout: 2 * time.Second})
	if err == nil || !core.IsCode(err, core.CodeValidationFailed) {
		t.Fatalf("事件字节数与最终文件不符应返回 validation_failed，实际 %v", err)
	}
	for _, rec := range h.page.Downloads() {
		if rec.ID == g3 {
			t.Fatalf("校验失败下载不应进入记录：%+v", rec)
		}
	}

	// 非法下载标识直接拒绝，不产生路径或事件污染。
	beforeEvents := h.page.DroppedDownloadEvents()
	h.conn.emit("Browser.downloadWillBegin", map[string]interface{}{
		"frameId": downloadFrame(h.page), "guid": "../../secret", "url": "http://example.test/x", "suggestedFilename": "x.bin",
	})
	emitProgress(h.conn, "../../secret", 1, 1, "completed")
	if len(h.page.Downloads()) != 2 || h.page.DroppedDownloadEvents() != beforeEvents {
		t.Fatalf("非法 guid 不应进入下载状态机：records=%d", len(h.page.Downloads()))
	}
}

func TestDownloadConcurrentWaitersWakeIndependently(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)
	type result struct {
		rec core.DownloadRecord
		err error
	}
	results := make(chan result, 2)
	go func() {
		rec, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "alpha.bin", Size: 5, Timeout: 2 * time.Second})
		results <- result{rec, err}
	}()
	go func() {
		rec, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "beta.bin", Size: 4, Timeout: 2 * time.Second})
		results <- result{rec, err}
	}()
	time.Sleep(20 * time.Millisecond)

	g1, g2 := "abababab-1111-1111-1111-111111111111", "cdcdcdcd-2222-2222-2222-222222222222"
	emitWillBegin(h.conn, h.page, g1, "alpha.bin", "http://example.test/a")
	emitCompletedFile(t, h.conn, g1, []byte("alpha"), filepath.Join(dir, g1), 5)
	emitWillBegin(h.conn, h.page, g2, "beta.bin", "http://example.test/b")
	emitCompletedFile(t, h.conn, g2, []byte("beta"), filepath.Join(dir, g2), 4)

	got := map[string]core.DownloadRecord{}
	for i := 0; i < 2; i++ {
		select {
		case r := <-results:
			if r.err != nil {
				t.Fatalf("并发等待失败：%v", r.err)
			}
			got[r.rec.FileName] = r.rec
		case <-time.After(3 * time.Second):
			t.Fatal("并发等待者未被事件广播唤醒")
		}
	}
	if got["alpha.bin"].ID != g1 || got["beta.bin"].ID != g2 {
		t.Fatalf("并发等待结果串号：%+v", got)
	}
}

// SPEC-044 AC-2/AC-5：默认持久 profile 的多个 Context 包装共享实际浏览器上下文与下载作用域。
func TestDownloadDefaultContextSharesBrowserScope(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)
	c2 := h.newContext(t, core.ContextOptions{})
	cp2, err := c2.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("第二个默认 Context NewPage: %v", err)
	}
	p2 := cp2.(*Page)
	conn2 := p2.conn.(*downloadTestConn)
	guid := "d0d0d0d0-1111-1111-1111-111111111111"
	data := []byte("shared-default-profile")
	// 未在第二页重复 Configure：共享默认 profile 的已配置行为必须仍能识别事件。
	emitWillBegin(conn2, p2, guid, "shared.bin", "http://example.test/shared")
	emitCompletedFile(t, conn2, guid, data, filepath.Join(dir, guid), int64(len(data)))
	rec := waitDownload(t, p2, core.DownloadWaitOptions{FileName: "shared.bin", Timeout: 2 * time.Second})
	if rec.PageID != p2.ID() || !pathWithinRoot(rec.Path, dir) {
		t.Fatalf("默认 Context 共享作用域事件串号：%+v dir=%q", rec, dir)
	}
	if err := p2.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("第二页 ConfigureDownload: %v", err)
	}
	params := dlParams(conn2.callsOf("Browser.setDownloadBehavior")[0])
	if params["downloadPath"] != dir {
		t.Fatalf("默认 profile 多个包装应使用同一实际下载目录：got=%v want=%q", params["downloadPath"], dir)
	}
}

// SPEC-044 AC-6：只读模式在未显式 ConfigureDownload 时也设置 deny 并取消实际下载事件。
func TestDownloadReadOnlyGuardBlocksUnconfiguredDownload(t *testing.T) {
	ro := newDownloadHarness(t, func(opts *core.EngineOptions) { opts.ReadOnly = true })
	allowCalls := 0
	for _, call := range append(ro.conn.callsOf("Browser.setDownloadBehavior"), ro.conn.callsOf("Page.setDownloadBehavior")...) {
		params := dlParams(call)
		if params["behavior"] == "deny" {
			continue
		}
		if params["behavior"] == "allow" || params["behavior"] == "allowAndName" {
			allowCalls++
		}
	}
	if allowCalls != 0 {
		t.Fatalf("只读页面启动时不应存在 allow 下载配置：%+v", ro.conn.calls)
	}
	guid := "e0e0e0e0-1111-1111-1111-111111111111"
	emitWillBegin(ro.conn, ro.page, guid, "blocked.bin", "http://example.test/blocked")
	emitCompletedFile(t, ro.conn, guid, []byte("must-not-complete"), filepath.Join(ro.root, "contexts", "blocked.bin"), 17)
	if len(ro.page.Downloads()) != 0 {
		t.Fatalf("只读页面不得登记下载记录：%+v", ro.page.Downloads())
	}
	if len(ro.conn.callsOf("Browser.cancelDownload")) != 1 {
		t.Fatalf("只读页面应请求取消下载：%+v", ro.conn.calls)
	}
	last := ro.rec.Audits()[len(ro.rec.Audits())-1]
	if last.Result != core.AuditResultDenied || last.ErrorCode != core.CodeReadOnly {
		t.Fatalf("只读取消审计异常：%+v", last)
	}
	if err := ro.page.ConfigureDownload(context.Background(), core.DownloadOptions{}); err == nil || !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读 ConfigureDownload 应拒绝：%v", err)
	}
	for _, call := range ro.conn.callsOf("Browser.setDownloadBehavior") {
		params := dlParams(call)
		if params["behavior"] != "deny" {
			t.Fatalf("只读页面出现非 deny 下载配置：%+v", params)
		}
	}

	// 动态切到只读后同样重新下发 deny，并拒绝实际下载事件。
	dyn := newDownloadHarness(t, nil)
	dyn.configure(t)
	dyn.engine.SetGuardPolicy(func() (string, bool, []string) { return "readonly", false, nil })
	denySeen := false
	for _, call := range dyn.conn.callsOf("Browser.setDownloadBehavior") {
		if dlParams(call)["behavior"] == "deny" {
			denySeen = true
		}
	}
	if !denySeen {
		t.Fatalf("动态 readonly 未重新配置 deny 守卫：%+v", dyn.conn.calls)
	}
	g2 := "e1e1e1e1-2222-2222-2222-222222222222"
	emitWillBegin(dyn.conn, dyn.page, g2, "dyn.bin", "http://example.test/dyn")
	if len(dyn.page.Downloads()) != 0 || len(dyn.conn.callsOf("Browser.cancelDownload")) != 1 {
		t.Fatalf("动态 readonly 未取消下载：%+v calls=%+v", dyn.page.Downloads(), dyn.conn.calls)
	}
	lastDyn := dyn.rec.Audits()[len(dyn.rec.Audits())-1]
	if lastDyn.Result != core.AuditResultDenied || lastDyn.ErrorCode != core.CodeReadOnly {
		t.Fatalf("动态 readonly 审计异常：%+v", lastDyn)
	}
}

func TestDownloadWaitCancelRaceMismatchRetryAndConflictTemp(t *testing.T) {
	t.Run("wrong size then correct size", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		dir := h.configure(t)
		guid := "f0f0f0f0-1111-1111-1111-111111111111"
		data := []byte("12345")
		emitWillBegin(h.conn, h.page, guid, "retry.bin", "http://example.test/retry")
		emitCompletedFile(t, h.conn, guid, data, filepath.Join(dir, guid), int64(len(data)))
		if _, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{FileName: "retry.bin", Size: 99, Timeout: time.Second}); err == nil || !core.IsCode(err, core.CodeValidationFailed) {
			t.Fatalf("错误大小等待失败：%v", err)
		}
		rec := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "retry.bin", Size: 5, Timeout: time.Second})
		if rec.ID != guid || rec.Size != 5 {
			t.Fatalf("错误大小失败后再次用正确大小等待应成功：%+v", rec)
		}
	})

	t.Run("canceled context cannot return completed record", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		dir := h.configure(t)
		guid := "f1f1f1f1-2222-2222-2222-222222222222"
		data := []byte("already-finalized")
		emitWillBegin(h.conn, h.page, guid, "final.bin", "http://example.test/final")
		emitCompletedFile(t, h.conn, guid, data, filepath.Join(dir, guid), int64(len(data)))
		deadline := time.Now().Add(2 * time.Second)
		for len(h.page.Downloads()) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if len(h.page.Downloads()) != 1 {
			t.Fatalf("下载未在后台完成落稳：%+v", h.page.Downloads())
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := h.page.WaitForDownload(ctx, core.DownloadWaitOptions{FileName: "final.bin", Timeout: time.Second}); err == nil || !core.IsCode(err, core.CodeCanceled) {
			t.Fatalf("已取消 context 不得返回已完成记录，实际 %v", err)
		}
		rec := waitDownload(t, h.page, core.DownloadWaitOptions{FileName: "final.bin", Timeout: time.Second})
		if rec.ID != guid {
			t.Fatalf("取消后记录被错误占用：%+v", rec)
		}
	})

	t.Run("conflicting suffix temp blocks completion", func(t *testing.T) {
		dir := t.TempDir()
		snap := downloadSnapshot{id: "guid-1", fileName: "report.csv", dir: dir}
		if hasDownloadTemp(snap) {
			t.Fatal("空目录不应检测到临时文件")
		}
		temp := filepath.Join(dir, "report (1).csv.crdownload")
		if err := os.WriteFile(temp, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !hasDownloadTemp(snap) {
			t.Fatal("同名冲突后缀的临时文件必须阻止提前完成")
		}
		if err := os.Remove(temp); err != nil {
			t.Fatal(err)
		}
		if hasDownloadTemp(snap) {
			t.Fatal("临时文件移除后不应继续误判")
		}
	})
}
func TestDownloadGuardReconcilesPolicyAndSerializesConfigure(t *testing.T) {
	t.Run("interactive restores configured browser behavior", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		dir := h.configure(t)
		h.engine.SetGuardPolicy(func() (string, bool, []string) { return "readonly", false, nil })
		h.engine.SetGuardPolicy(func() (string, bool, []string) { return "interactive", false, nil })
		calls := h.conn.callsOf("Browser.setDownloadBehavior")
		last := dlParams(calls[len(calls)-1])
		if last["behavior"] != "allowAndName" || last["downloadPath"] != dir || last["eventsEnabled"] != true {
			t.Fatalf("切回交互模式未恢复下载配置：%+v", last)
		}
	})

	t.Run("interactive restores page fallback behavior", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		h.conn.setUnsupported("Browser.setDownloadBehavior", errors.New("not implemented"))
		rootDir := h.configure(t)
		h.page.downloadMu.Lock()
		fallbackDir := h.page.fallbackDir
		h.page.downloadMu.Unlock()
		if fallbackDir == "" || !pathWithinRoot(fallbackDir, rootDir) {
			t.Fatalf("回退目录未初始化：%q", fallbackDir)
		}
		h.engine.SetGuardPolicy(func() (string, bool, []string) { return "readonly", false, nil })
		h.engine.SetGuardPolicy(func() (string, bool, []string) { return "interactive", false, nil })
		calls := h.conn.callsOf("Page.setDownloadBehavior")
		last := dlParams(calls[len(calls)-1])
		if last["behavior"] != "allow" || last["downloadPath"] != fallbackDir {
			t.Fatalf("切回交互模式未恢复 Page 回退配置：%+v want=%q", last, fallbackDir)
		}
	})

	t.Run("readonly waits for in-flight configure", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		entered := make(chan struct{})
		release := make(chan struct{})
		var blockOnce sync.Once
		var behaviorMu sync.Mutex
		behavior := ""
		h.conn.mu.Lock()
		h.conn.callHook = func(_ context.Context, method string, params interface{}) error {
			if method != "Browser.setDownloadBehavior" {
				return nil
			}
			raw, _ := params.(map[string]interface{})
			mode, _ := raw["behavior"].(string)
			if mode == "allowAndName" {
				blockOnce.Do(func() {
					close(entered)
					<-release
				})
			}
			behaviorMu.Lock()
			behavior = mode
			behaviorMu.Unlock()
			return nil
		}
		h.conn.mu.Unlock()

		configureDone := make(chan error, 1)
		go func() {
			configureDone <- h.page.ConfigureDownload(context.Background(), core.DownloadOptions{})
		}()
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("ConfigureDownload 未进入 allow 调用")
		}
		policyDone := make(chan struct{})
		go func() {
			h.engine.SetGuardPolicy(func() (string, bool, []string) { return "readonly", false, nil })
			close(policyDone)
		}()
		select {
		case <-policyDone:
			t.Fatal("只读切换越过进行中的 ConfigureDownload")
		case <-time.After(50 * time.Millisecond):
		}
		close(release)
		if err := <-configureDone; err != nil {
			t.Fatalf("ConfigureDownload: %v", err)
		}
		select {
		case <-policyDone:
		case <-time.After(2 * time.Second):
			t.Fatal("只读切换等待超时")
		}
		behaviorMu.Lock()
		got := behavior
		behaviorMu.Unlock()
		if got != "deny" {
			t.Fatalf("只读切换后最终行为=%q，期望 deny", got)
		}
	})

	t.Run("policy change after allow rolls back", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		var modeMu sync.Mutex
		mode := "interactive"
		policy := func() (string, bool, []string) {
			modeMu.Lock()
			defer modeMu.Unlock()
			return mode, false, nil
		}
		h.engine.SetGuardPolicy(policy)
		h.conn.mu.Lock()
		h.conn.callHook = func(_ context.Context, method string, params interface{}) error {
			if method == "Browser.setDownloadBehavior" {
				if raw, ok := params.(map[string]interface{}); ok && raw["behavior"] == "allowAndName" {
					modeMu.Lock()
					mode = "readonly"
					modeMu.Unlock()
				}
			}
			return nil
		}
		h.conn.mu.Unlock()

		err := h.page.ConfigureDownload(context.Background(), core.DownloadOptions{})
		if err == nil || !core.IsCode(err, core.CodeReadOnly) {
			t.Fatalf("allow 后切只读应返回 read_only，实际 %v", err)
		}
		method, _ := h.page.downloadConfiguration()
		if method != "" {
			t.Fatalf("失败的配置不应提交：%q", method)
		}
		calls := h.conn.callsOf("Browser.setDownloadBehavior")
		if got := dlParams(calls[len(calls)-1])["behavior"]; got != "deny" {
			t.Fatalf("策略变化后未回滚 deny：%v", got)
		}
		last := h.rec.Audits()[len(h.rec.Audits())-1]
		if last.Result != core.AuditResultDenied || last.ErrorCode != core.CodeReadOnly {
			t.Fatalf("回滚审计异常：%+v", last)
		}
		if _, statErr := os.Stat(filepath.Join(h.root, "contexts")); !os.IsNotExist(statErr) {
			t.Fatalf("只读回滚不应创建目录：%v", statErr)
		}
	})
}

func TestDownloadAllowAndNameRejectsPreexistingSuggestedFile(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)
	oldData := []byte("old-data")
	newData := []byte("new-data")
	if len(oldData) != len(newData) {
		t.Fatal("测试数据长度必须一致")
	}
	oldPath := filepath.Join(dir, "report.bin")
	if err := os.WriteFile(oldPath, oldData, 0o600); err != nil {
		t.Fatal(err)
	}
	guid := "12345678-1111-1111-1111-111111111111"
	emitWillBegin(h.conn, h.page, guid, "report.bin", "http://example.test/report.bin")
	emitProgress(h.conn, guid, int64(len(newData)), int64(len(newData)), "completed")

	_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
		FileName: "report.bin", Size: int64(len(newData)), Timeout: 120 * time.Millisecond,
	})
	if err == nil || !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("GUID 文件未出现时不得返回同名旧文件，实际 %v", err)
	}
	if got := h.page.Downloads(); len(got) != 0 {
		t.Fatalf("旧文件被错误登记为下载：%+v", got)
	}

	finalPath := filepath.Join(dir, guid)
	if err := os.WriteFile(finalPath, newData, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := waitDownload(t, h.page, core.DownloadWaitOptions{
		FileName: "report.bin", Size: int64(len(newData)), Timeout: 2 * time.Second,
	})
	if rec.Path != finalPath || rec.SHA256 != independentSHA(newData) {
		t.Fatalf("返回的不是 GUID 下载产物：%+v", rec)
	}
	if old, readErr := os.ReadFile(oldPath); readErr != nil || string(old) != string(oldData) {
		t.Fatalf("旧文件被改写：%q err=%v", old, readErr)
	}
}

func TestDownloadFinalizeFailureDoesNotBlockLaterWait(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)

	badGUID := "22222222-1111-1111-1111-111111111111"
	emitWillBegin(h.conn, h.page, badGUID, "bad.bin", "http://example.test/bad.bin")
	if err := os.WriteFile(filepath.Join(dir, badGUID), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	emitProgress(h.conn, badGUID, 10, 10, "completed")
	_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
		FileName: "bad.bin", Timeout: 2 * time.Second,
	})
	if err == nil || !core.IsCode(err, core.CodeValidationFailed) {
		t.Fatalf("无效下载应返回 validation_failed，实际 %v", err)
	}

	goodGUID := "33333333-2222-2222-2222-222222222222"
	goodData := []byte("valid-download")
	emitWillBegin(h.conn, h.page, goodGUID, "good.bin", "http://example.test/good.bin")
	emitCompletedFile(t, h.conn, goodGUID, goodData, filepath.Join(dir, goodGUID), int64(len(goodData)))
	rec := waitDownload(t, h.page, core.DownloadWaitOptions{Timeout: 2 * time.Second})
	if rec.ID != goodGUID || rec.FileName != "good.bin" {
		t.Fatalf("失败记录阻塞了后续有效下载：%+v", rec)
	}
}

func TestDownloadClaimReleaseWakesPeer(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)
	guid := "44444444-1111-1111-1111-111111111111"
	data := []byte("wake-peer")
	emitWillBegin(h.conn, h.page, guid, "wake.bin", "http://example.test/wake.bin")
	emitProgress(h.conn, guid, int64(len(data)), int64(len(data)), "completed")

	aCtx, cancelA := context.WithCancel(context.Background())
	aDone := make(chan error, 1)
	go func() {
		_, err := h.page.WaitForDownload(aCtx, core.DownloadWaitOptions{
			FileName: "wake.bin", Size: int64(len(data)), Timeout: 2 * time.Second,
		})
		aDone <- err
	}()
	deadline := time.Now().Add(time.Second)
	for !downloadStateClaimed(h.page, guid) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !downloadStateClaimed(h.page, guid) {
		t.Fatal("等待者 A 未认领下载")
	}

	type waitResult struct {
		rec core.DownloadRecord
		err error
	}
	bDone := make(chan waitResult, 1)
	go func() {
		rec, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
			FileName: "wake.bin", Size: int64(len(data)), Timeout: 2 * time.Second,
		})
		bDone <- waitResult{rec: rec, err: err}
	}()
	time.Sleep(40 * time.Millisecond)
	cancelA()
	select {
	case err := <-aDone:
		if err == nil || !core.IsCode(err, core.CodeCanceled) {
			t.Fatalf("等待者 A 应被取消，实际 %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("等待者 A 取消超时")
	}
	deadline = time.Now().Add(300 * time.Millisecond)
	for !downloadStateClaimed(h.page, guid) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !downloadStateClaimed(h.page, guid) {
		t.Fatal("释放 claim 后等待者 B 未被唤醒")
	}
	finalPath := filepath.Join(dir, guid)
	if err := os.WriteFile(finalPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-bDone:
		if got.err != nil || got.rec.ID != guid || got.rec.SHA256 != independentSHA(data) {
			t.Fatalf("等待者 B 未取得下载：rec=%+v err=%v", got.rec, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待者 B 等待超时")
	}
}

func downloadStateClaimed(p *Page, id string) bool {
	p.downloadMu.Lock()
	defer p.downloadMu.Unlock()
	st := p.downloadStates[id]
	return st != nil && st.claimed
}

func TestDownloadMismatchedHistoryDoesNotBlockInProgressDownload(t *testing.T) {
	h := newDownloadHarness(t, nil)
	dir := h.configure(t)
	firstGUID := "55555555-1111-1111-1111-111111111111"
	firstData := []byte("1234")
	emitWillBegin(h.conn, h.page, firstGUID, "same.bin", "http://example.test/first")
	emitCompletedFile(t, h.conn, firstGUID, firstData, filepath.Join(dir, firstGUID), int64(len(firstData)))
	deadline := time.Now().Add(time.Second)
	for len(h.page.Downloads()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.page.Downloads()) != 1 {
		t.Fatal("第一条下载未完成落稳")
	}

	secondGUID := "66666666-2222-2222-2222-222222222222"
	secondData := []byte("12345678")
	emitWillBegin(h.conn, h.page, secondGUID, "same.bin", "http://example.test/second")
	emitProgress(h.conn, secondGUID, 1, int64(len(secondData)), "inProgress")
	type waitResult struct {
		rec core.DownloadRecord
		err error
	}
	result := make(chan waitResult, 1)
	go func() {
		rec, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
			FileName: "same.bin", Size: int64(len(secondData)), Timeout: 2 * time.Second,
		})
		result <- waitResult{rec: rec, err: err}
	}()
	select {
	case got := <-result:
		t.Fatalf("进行中的匹配下载尚未完成就提前返回：rec=%+v err=%v", got.rec, got.err)
	case <-time.After(80 * time.Millisecond):
	}
	emitCompletedFile(t, h.conn, secondGUID, secondData, filepath.Join(dir, secondGUID), int64(len(secondData)))
	select {
	case got := <-result:
		if got.err != nil || got.rec.ID != secondGUID || got.rec.Size != int64(len(secondData)) {
			t.Fatalf("未命中目标下载：rec=%+v err=%v", got.rec, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待目标下载超时")
	}
}
func TestDownloadPopupInheritsOpenerScope(t *testing.T) {
	h := newDownloadHarness(t, nil)
	c := h.newContext(t, core.ContextOptions{Isolated: true})
	openerIface, err := c.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage opener: %v", err)
	}
	opener := openerIface.(*Page)
	if err := opener.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("opener ConfigureDownload: %v", err)
	}
	scope := opener.getDownloadScope()

	tr := h.transport
	tr.mu.Lock()
	target := tr.newTargetLocked("about:blank", "")
	target.OpenerID = opener.ID()
	tr.targets[target.ID] = target
	tr.mu.Unlock()
	popupIface, err := h.engine.dialAndRegister(context.Background(), target, opener.ID(), false)
	if err != nil {
		t.Fatalf("dial popup: %v", err)
	}
	popup := popupIface
	if popup.getDownloadScope() != scope {
		t.Fatalf("popup 未继承 opener 作用域")
	}
	if err := popup.ConfigureDownload(context.Background(), core.DownloadOptions{}); err != nil {
		t.Fatalf("popup ConfigureDownload: %v", err)
	}
	popupConn := popup.conn.(*downloadTestConn)
	calls := popupConn.callsOf("Browser.setDownloadBehavior")
	if len(calls) == 0 {
		t.Fatal("popup 未复用继承作用域配置")
	}
	last := dlParams(calls[len(calls)-1])
	if last["browserContextId"] != scope.browserContextID {
		t.Fatalf("popup 使用错误浏览器上下文：params=%+v want=%q", last, scope.browserContextID)
	}
}

type blockingDownloadAuditSink struct {
	*core.Recorder
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *blockingDownloadAuditSink) OnAudit(ev core.AuditEvent) {
	if ev.Action == string(core.LocalFileDownload) && ev.Result == core.AuditResultFailed && ev.ErrorCode == core.CodeDownloadFailed {
		s.once.Do(func() {
			close(s.entered)
			<-s.release
		})
	}
	s.Recorder.OnAudit(ev)
}

func TestDownloadCanceledAuditCompletesBeforeWaiterReturns(t *testing.T) {
	sink := &blockingDownloadAuditSink{
		Recorder: &core.Recorder{},
		entered:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	h := newDownloadHarness(t, func(opts *core.EngineOptions) { opts.Observer = sink })
	h.configure(t)
	guid := "77777777-1111-1111-1111-111111111111"
	emitWillBegin(h.conn, h.page, guid, "cancel-audit.bin", "http://example.test/cancel-audit")
	eventDone := make(chan struct{})
	go func() {
		emitProgress(h.conn, guid, 1, 10, "canceled")
		close(eventDone)
	}()
	select {
	case <-sink.entered:
	case <-time.After(time.Second):
		t.Fatal("取消审计未开始")
	}
	waitDone := make(chan error, 1)
	go func() {
		_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
			FileName: "cancel-audit.bin", Timeout: 2 * time.Second,
		})
		waitDone <- err
	}()
	select {
	case err := <-waitDone:
		t.Fatalf("审计尚未完成时等待已返回：%v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(sink.release)
	select {
	case <-eventDone:
	case <-time.After(time.Second):
		t.Fatal("取消事件处理未完成")
	}
	var gotErr error
	select {
	case gotErr = <-waitDone:
	case <-time.After(time.Second):
		t.Fatal("等待取消下载超时")
	}
	if gotErr == nil || !core.IsCode(gotErr, core.CodeDownloadFailed) {
		t.Fatalf("取消下载错误异常：%v", gotErr)
	}
	found := false
	for _, ev := range sink.Audits() {
		if ev.ErrorCode == core.CodeDownloadFailed && ev.Result == core.AuditResultFailed {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("等待返回时取消审计尚未落账：%+v", sink.Audits())
	}
}

func TestDownloadFinalizeSoftTimeoutRetries(t *testing.T) {
	oldTimeout := downloadFinalizeTimeout
	downloadFinalizeTimeout = 80 * time.Millisecond
	defer func() { downloadFinalizeTimeout = oldTimeout }()

	t.Run("within caller timeout", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		dir := h.configure(t)
		guid := "88888888-1111-1111-1111-111111111111"
		data := []byte("soft-timeout-retry")
		emitWillBegin(h.conn, h.page, guid, "retry-soft.bin", "http://example.test/retry-soft")
		emitProgress(h.conn, guid, int64(len(data)), int64(len(data)), "completed")
		go func() {
			time.Sleep(100 * time.Millisecond)
			_ = os.WriteFile(filepath.Join(dir, guid), data, 0o600)
		}()
		rec := waitDownload(t, h.page, core.DownloadWaitOptions{
			FileName: "retry-soft.bin", Size: int64(len(data)), Timeout: 2 * time.Second,
		})
		if rec.ID != guid || rec.SHA256 != independentSHA(data) {
			t.Fatalf("软超时重试结果异常：%+v", rec)
		}
	})

	t.Run("caller timeout remains retryable", func(t *testing.T) {
		h := newDownloadHarness(t, nil)
		dir := h.configure(t)
		guid := "99999999-2222-2222-2222-222222222222"
		data := []byte("caller-timeout-retry")
		emitWillBegin(h.conn, h.page, guid, "caller-retry.bin", "http://example.test/caller-retry")
		emitProgress(h.conn, guid, int64(len(data)), int64(len(data)), "completed")
		_, err := h.page.WaitForDownload(context.Background(), core.DownloadWaitOptions{
			FileName: "caller-retry.bin", Size: int64(len(data)), Timeout: 30 * time.Millisecond,
		})
		if err == nil || !core.IsCode(err, core.CodeTimeout) {
			t.Fatalf("调用方超时应返回 timeout，实际 %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, guid), data, 0o600); err != nil {
			t.Fatal(err)
		}
		rec := waitDownload(t, h.page, core.DownloadWaitOptions{
			FileName: "caller-retry.bin", Size: int64(len(data)), Timeout: 2 * time.Second,
		})
		if rec.ID != guid || rec.SHA256 != independentSHA(data) {
			t.Fatalf("超时后再次等待应成功：%+v", rec)
		}
	})
}
