package page

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

func m6TestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func m6AllCaps() core.Capability {
	return core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4 | core.CapabilitiesM5 | core.CapabilitiesM6
}

// m6NewProtoPage 构造带 M6 能力、白名单目录与画像假连接的可测页面。
func m6NewProtoPage(t *testing.T, root string, opts core.EngineOptions, caps ...core.Capability) (*Page, *artifactConn) {
	t.Helper()
	if len(caps) == 0 {
		caps = []core.Capability{m6AllCaps()}
	}
	if opts.AllowedLocalPaths == nil && root != "" {
		opts.AllowedLocalPaths = []string{root}
	}
	if opts.Observer == nil {
		opts.Observer = &core.Recorder{}
	}
	if opts.Timeouts == (core.Timeouts{}) {
		opts.Timeouts = core.Timeouts{Locator: 250 * time.Millisecond, Action: 250 * time.Millisecond, Navigation: time.Second}
	}
	opts = opts.Normalize()
	eng := newProtoEngine(opts, caps[0])
	conn := &artifactConn{
		protoConn: newProtoConn(),
		url:       "http://example.test/page",
		title:     "m6 测试页",
		html:      "<html><body><button id=\"go\">go</button></body></html>",
		shot:      m6TestPNG(t, 8, 8, color.NRGBA{R: 30, G: 120, B: 200, A: 255}),
	}
	p := newPage(eng, Target{ID: "0123456789abcdef", Type: "page", URL: conn.url}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, conn
}

func m6ReadZip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("打开 zip 失败：%v", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 zip 条目 %s 失败：%v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("读取 zip 条目 %s 失败：%v", f.Name, err)
		}
		out[f.Name] = b
	}
	return out
}

func m6ReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取文件 %s 失败：%v", path, err)
	}
	return b
}

func m6WaitUntil(t *testing.T, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", what)
}

func m6EmitConsole(conn *protoConn, typ, text string) {
	payload, _ := json.Marshal(map[string]interface{}{
		"type": typ,
		"args": []map[string]interface{}{{"value": text}},
	})
	conn.emit("Runtime.consoleAPICalled", json.RawMessage(payload))
}

func m6EmitNetRequest(conn *protoConn, requestID, method, url string) {
	payload, _ := json.Marshal(map[string]interface{}{
		"requestId": requestID,
		"request":   map[string]interface{}{"url": url, "method": method, "headers": map[string]string{"Authorization": "Bearer net-header-secret"}},
		"type":      "Fetch",
		"frameId":   conn.targetFrameID(),
	})
	conn.emit("Network.requestWillBeSent", json.RawMessage(payload))
}

func (c *protoConn) targetFrameID() string { return "frame-root" }

func m6EmitNetResponse(conn *protoConn, requestID string, status int, mime string) {
	payload, _ := json.Marshal(map[string]interface{}{
		"requestId": requestID,
		"type":      "Fetch",
		"response":  map[string]interface{}{"url": "http://example.test", "status": status, "mimeType": mime, "headers": map[string]string{"Set-Cookie": "sid=net-cookie-secret"}},
	})
	conn.emit("Network.responseReceived", json.RawMessage(payload))
}

func m6EmitNetFinished(conn *protoConn, requestID string, length float64) {
	payload, _ := json.Marshal(map[string]interface{}{"requestId": requestID, "encodedDataLength": length})
	conn.emit("Network.loadingFinished", json.RawMessage(payload))
}

func TestTraceLifecycleCapabilityAndErrors(t *testing.T) {
	root := normalizeExistingPathTree(t.TempDir())
	p, _ := m6NewProtoPage(t, root, core.EngineOptions{})
	ctx := context.Background()

	if err := p.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	if err := p.StartTrace(ctx, core.TraceOptions{}); !core.IsCode(err, core.CodeTraceFailed) {
		t.Fatalf("重复 StartTrace 应 trace_failed：%v", err)
	}
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root, "recording.zip")}); !core.IsCode(err, core.CodeTraceFailed) {
		t.Fatalf("录制中导出应 trace_failed：%v", err)
	}
	sum, err := p.StopTrace(ctx)
	if err != nil || sum.Events != 0 || sum.Steps != 0 {
		t.Fatalf("StopTrace: sum=%+v err=%v", sum, err)
	}
	if _, err := p.StopTrace(ctx); err != nil {
		t.Fatalf("重复 StopTrace 应幂等返回摘要：%v", err)
	}
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{}); !core.IsCode(err, core.CodeInvalidTrace) {
		t.Fatalf("空导出路径应 invalid_trace：%v", err)
	}
	outside := filepath.Join(normalizeExistingPathTree(t.TempDir()), "outside.zip")
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: outside}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外导出应 path_not_allowed：%v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("白名单外不应写文件：%v", err)
	}
	zipPath := filepath.Join(root, "trace.zip")
	res, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: zipPath})
	if err != nil {
		t.Fatalf("ExportTrace: %v", err)
	}
	if res.Artifact.Kind != core.ArtifactTrace || res.Path != zipPath || res.Size <= 0 || res.Summary.Events != 0 {
		t.Fatalf("导出结果异常：%+v", res)
	}
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: zipPath}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("覆盖导出应 path_not_allowed：%v", err)
	}
	entries := m6ReadZip(t, m6ReadFile(t, zipPath))
	if _, ok := entries["trace.json"]; !ok {
		t.Fatalf("zip 缺少 trace.json：%v", entries)
	}
	if _, ok := entries["viewer.html"]; !ok {
		t.Fatalf("zip 缺少 viewer.html：%v", entries)
	}
	rec := p.engine.opts.Observer.(*core.Recorder)
	foundAudit := false
	for _, ev := range rec.Audits() {
		if ev.Action == string(core.LocalFileTrace) && ev.Result == core.AuditResultAllowed {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("缺少 trace 导出审计：%+v", rec.Audits())
	}

	// 未 start 即 stop、取消 ctx。
	root2 := normalizeExistingPathTree(t.TempDir())
	p2, _ := m6NewProtoPage(t, root2, core.EngineOptions{})
	if _, err := p2.StopTrace(ctx); !core.IsCode(err, core.CodeTraceFailed) {
		t.Fatalf("未 start 即 stop 应 trace_failed：%v", err)
	}
	if _, err := p2.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root2, "never.zip")}); !core.IsCode(err, core.CodeTraceFailed) {
		t.Fatalf("未 start 导出应 trace_failed：%v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := p2.StartTrace(cctx, core.TraceOptions{}); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 StartTrace 应 canceled：%v", err)
	}
	if _, err := p2.StopTrace(cctx); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 StopTrace 应 canceled：%v", err)
	}
	if _, err := p2.ExportTrace(cctx, core.TraceExportOptions{Path: filepath.Join(root2, "a.zip")}); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 ExportTrace 应 canceled：%v", err)
	}

	// 缺能力 fail closed 且零额外 CDP。
	root3 := normalizeExistingPathTree(t.TempDir())
	p3, conn3 := m6NewProtoPage(t, root3, core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3)
	before := len(conn3.snapshot())
	if err := p3.StartTrace(ctx, core.TraceOptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityTrace StartTrace 应 unsupported：%v", err)
	}
	if _, err := p3.StopTrace(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityTrace StopTrace 应 unsupported：%v", err)
	}
	if _, err := p3.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root3, "no.zip")}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityTrace ExportTrace 应 unsupported：%v", err)
	}
	if len(conn3.snapshot()) != before {
		t.Fatalf("缺能力时不应产生 CDP 调用：%d -> %d", before, len(conn3.snapshot()))
	}

	// 已关闭页面：开始后关闭仍可导出已停止快照；关闭后重新 start detached。
	p4, _ := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	root4 := normalizeExistingPathTree(t.TempDir())
	p4.engine.opts.AllowedLocalPaths = []string{root4}
	if err := p4.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace p4: %v", err)
	}
	p4.markClosed("测试关闭")
	if _, err := p4.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root4, "closed.zip")}); err != nil {
		t.Fatalf("已关闭页停止后导出失败：%v", err)
	}
	if err := p4.StartTrace(ctx, core.TraceOptions{}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭后 StartTrace 应 detached：%v", err)
	}

	// 只读引擎拒绝显式导出。
	root5 := normalizeExistingPathTree(t.TempDir())
	p5, _ := m6NewProtoPage(t, root5, core.EngineOptions{ReadOnly: true})
	if err := p5.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace p5: %v", err)
	}
	if _, err := p5.StopTrace(ctx); err != nil {
		t.Fatalf("StopTrace p5: %v", err)
	}
	if _, err := p5.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root5, "ro.zip")}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读导出应 read_only：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root5, "ro.zip")); !os.IsNotExist(err) {
		t.Fatalf("只读导出不应落盘：%v", err)
	}
}

func TestTraceCollectsStepsEventsNetworkAndRedaction(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })

	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	conn.url = "http://example.test/page?token=url-secret-123"
	conn.title = "Trace 页面 Authorization: Bearer title-secret-000"
	conn.html = `<html><body>` +
		`<input type="password" value="hunter2">` +
		`<input name="q" value="input-secret-456">` +
		`<textarea>textarea-secret-789</textarea>` +
		`<div>Authorization: Bearer header-secret-000</div>` +
		`<button id="go">go</button></body></html>`

	emitted := false
	conn.mu.Lock()
	conn.onCall = func(method string) {
		if method == "Input.dispatchMouseEvent" && !emitted {
			emitted = true
			m6EmitConsole(conn.protoConn, "log", "Authorization: Bearer console-secret-111")
			m6EmitNetRequest(conn.protoConn, "req-1", "GET", "http://example.test/api?token=net-secret-222")
			m6EmitNetResponse(conn.protoConn, "req-1", 200, "application/json")
			m6EmitNetFinished(conn.protoConn, "req-1", 128)
		}
	}
	conn.mu.Unlock()

	ctx := context.Background()
	if err := p.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	if err := p.Locator("#go").Click(ctx, core.ActionOptions{StepName: "点击按钮", Meta: map[string]string{"note": "token=meta-secret-333"}}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	sum, err := p.StopTrace(ctx)
	if err != nil {
		t.Fatalf("StopTrace: %v", err)
	}
	if sum.Steps != 1 || sum.Screenshots != 1 || sum.DOMSnapshots != 1 || sum.Events < 3 || sum.Network != 1 || sum.Console != 1 {
		t.Fatalf("摘要异常：%+v", sum)
	}
	zipPath := filepath.Join(root, "trace.zip")
	res, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: zipPath})
	if err != nil {
		t.Fatalf("ExportTrace: %v", err)
	}
	entries := m6ReadZip(t, m6ReadFile(t, zipPath))
	traceJSON, ok := entries["trace.json"]
	if !ok {
		t.Fatalf("zip 缺少 trace.json：%v", entries)
	}
	if err := core.ValidateTraceDocument(traceJSON, res.Summary); err != nil {
		t.Fatalf("trace.json 校验失败：%v", err)
	}
	var doc core.TraceDocument
	if err := json.Unmarshal(traceJSON, &doc); err != nil {
		t.Fatalf("解析 trace.json: %v", err)
	}
	if len(doc.Steps) != 1 {
		t.Fatalf("步骤数=%d", len(doc.Steps))
	}
	step := doc.Steps[0]
	if step.Action != "click" || step.StepName != "点击按钮" || !step.Success || step.Meta["note"] == "" {
		t.Fatalf("步骤字段异常：%+v", step)
	}
	if step.Screenshot == "" || step.DOMFile == "" || len(step.ConsoleTail) == 0 || len(step.NetworkBrief) == 0 || step.ConsoleCount < 1 || step.NetworkCount < 1 {
		t.Fatalf("步骤摘要缺失：%+v", step)
	}
	if _, ok := entries[step.Screenshot]; !ok {
		t.Fatalf("zip 缺少步骤截图 %s：%v", step.Screenshot, entries)
	}
	if _, ok := entries[step.DOMFile]; !ok {
		t.Fatalf("zip 缺少步骤 DOM %s：%v", step.DOMFile, entries)
	}
	if w, h, err := core.VisualPNGSize(entries[step.Screenshot]); err != nil || w != 8 || h != 8 {
		t.Fatalf("步骤截图不是合法 PNG：%dx%d err=%v", w, h, err)
	}
	hasStart, hasEnd, hasConsole := false, false, false
	for _, ev := range doc.Events {
		switch ev.Type {
		case core.TraceEventActionStart:
			hasStart = true
		case core.TraceEventActionEnd:
			hasEnd = true
		case core.TraceEventConsole:
			hasConsole = true
		}
	}
	if !hasStart || !hasEnd || !hasConsole {
		t.Fatalf("时间线事件缺失：%+v", doc.Events)
	}
	if len(doc.Network) != 1 {
		t.Fatalf("网络条目数=%d", len(doc.Network))
	}
	ne := doc.Network[0]
	if ne.Method != "GET" || ne.Status != 200 || ne.MIMEType != "application/json" || ne.DurationMS < 0 || ne.URL != "http://example.test/api?token=[REDACTED]" {
		t.Fatalf("网络摘要异常：%+v", ne)
	}

	// 全 zip 文本条目无固定秘密串明文。
	secrets := []string{
		"url-secret-123", "title-secret-000", "hunter2", "input-secret-456", "textarea-secret-789",
		"header-secret-000", "console-secret-111", "net-secret-222", "net-header-secret", "net-cookie-secret", "meta-secret-333",
	}
	for name, data := range entries {
		if strings.HasSuffix(name, ".png") {
			continue
		}
		text := string(data)
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Fatalf("zip 条目 %s 泄漏秘密 %q", name, secret)
			}
		}
	}
	viewer := string(entries["viewer.html"])
	if !strings.Contains(viewer, traceViewerMarker) || !strings.Contains(viewer, "点击按钮") || !strings.Contains(viewer, "steps/") {
		t.Fatalf("viewer.html 缺少查看器标识/步骤名/相对引用")
	}
	for _, bad := range []string{"<script src=", "<link rel=\"stylesheet\" href=\"http", "https://"} {
		if strings.Contains(viewer, bad) {
			t.Fatalf("viewer 应离线自包含，发现外部引用 %q", bad)
		}
	}
	if strings.Contains(viewer, "</script><script>") {
		t.Fatal("viewer 内联 JSON 未转义 </script>")
	}
	// 审计成功。
	found := false
	for _, ev := range p.engine.opts.Observer.(*core.Recorder).Audits() {
		if ev.Action == string(core.LocalFileTrace) && ev.Result == core.AuditResultAllowed {
			found = true
		}
	}
	if !found {
		t.Fatal("缺少 trace 导出审计")
	}
}

func TestTraceFailedStepAndSkipSnapshots(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })

	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	ctx := context.Background()
	if err := p.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	conn.mu.Lock()
	conn.matches = nil
	conn.mu.Unlock()
	err := p.Locator("#missing").Wait(ctx, core.StateVisible, core.ActionOptions{Timeout: 25 * time.Millisecond, StepName: "等待失败"})
	if err == nil {
		t.Fatal("不存在元素应超时")
	}
	if _, err2 := p.StopTrace(ctx); err2 != nil {
		t.Fatalf("StopTrace: %v", err2)
	}
	zipPath := filepath.Join(root, "failed.zip")
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: zipPath}); err != nil {
		t.Fatalf("ExportTrace: %v", err)
	}
	entries := m6ReadZip(t, m6ReadFile(t, zipPath))
	var doc core.TraceDocument
	if err := json.Unmarshal(entries["trace.json"], &doc); err != nil {
		t.Fatalf("解析 trace.json: %v", err)
	}
	if len(doc.Steps) != 1 {
		t.Fatalf("失败步骤数=%d", len(doc.Steps))
	}
	st := doc.Steps[0]
	if st.Success || st.ErrorCode != core.CodeTimeout || st.Screenshot == "" || st.DOMFile == "" {
		t.Fatalf("失败步骤未记录错误/截图/DOM：%+v", st)
	}
	endErr := false
	for _, ev := range doc.Events {
		if ev.Type == core.TraceEventActionEnd && ev.ErrorCode == core.CodeTimeout {
			endErr = true
		}
	}
	if !endErr {
		t.Fatalf("action.end 未记录错误码：%+v", doc.Events)
	}

	// SkipScreenshots/SkipDOM 生效。
	root2 := normalizeExistingPathTree(t.TempDir())
	p2, _ := m6NewProtoPage(t, root2, core.EngineOptions{})
	if err := p2.StartTrace(ctx, core.TraceOptions{SkipScreenshots: true, SkipDOM: true}); err != nil {
		t.Fatalf("StartTrace p2: %v", err)
	}
	if err := p2.Locator("#go").Click(ctx, core.ActionOptions{StepName: "无图"}); err != nil {
		t.Fatalf("Click p2: %v", err)
	}
	sum, err := p2.StopTrace(ctx)
	if err != nil {
		t.Fatalf("StopTrace p2: %v", err)
	}
	if sum.Steps != 1 || sum.Screenshots != 0 || sum.DOMSnapshots != 0 {
		t.Fatalf("Skip 选项未生效：%+v", sum)
	}
	if _, err := p2.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root2, "skip.zip")}); err != nil {
		t.Fatalf("ExportTrace p2: %v", err)
	}
}

func TestTraceLimitsDropNewAndTruncate(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })

	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	ctx := context.Background()
	if err := p.StartTrace(ctx, core.TraceOptions{MaxEvents: 2, MaxSteps: 1, MaxNetworkEntries: 1, SkipScreenshots: true, SkipDOM: true}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	// 两次请求，第二个因 MaxNetworkEntries=1 被丢弃。
	conn.onCall = nil
	conn.mu.Lock()
	conn.onCall = func(method string) { _ = method }
	conn.mu.Unlock()
	m6EmitNetRequest(conn.protoConn, "r1", "GET", "http://example.test/one")
	m6EmitNetRequest(conn.protoConn, "r2", "GET", "http://example.test/two")
	if err := p.Locator("#go").Click(ctx, core.ActionOptions{StepName: "步骤1"}); err != nil {
		t.Fatalf("Click 1: %v", err)
	}
	if err := p.Locator("#go").Click(ctx, core.ActionOptions{StepName: "步骤2"}); err != nil {
		t.Fatalf("Click 2: %v", err)
	}
	res, err := p.StopTrace(ctx)
	if err != nil {
		t.Fatalf("StopTrace: %v", err)
	}
	if res.Steps != 1 || res.DroppedSteps != 1 || res.DroppedEvents < 2 || res.DroppedNetwork != 1 || res.Screenshots != 0 || res.DOMSnapshots != 0 {
		t.Fatalf("超限丢新计数异常：%+v", res)
	}
	if res.Events != 2 || res.Network != 1 {
		t.Fatalf("保留条目数异常：%+v", res)
	}
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root, "limits.zip")}); err != nil {
		t.Fatalf("超限导出应通过校验：%v", err)
	}
}
