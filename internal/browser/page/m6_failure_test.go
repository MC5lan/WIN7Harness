package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

func m6EmitScreencastFrame(conn *protoConn, sessionID int, data []byte) {
	payload, _ := json.Marshal(map[string]interface{}{
		"data":      base64.StdEncoding.EncodeToString(data),
		"sessionId": sessionID,
		"metadata": map[string]interface{}{
			"offsetTop": 0, "pageScaleFactor": 1, "deviceWidth": 320, "deviceHeight": 240,
			"scrollOffsetX": 0, "scrollOffsetY": 0,
		},
	})
	conn.emit("Page.screencastFrame", json.RawMessage(payload))
}

func m6ReadJSONFile(t *testing.T, path string, out interface{}) []byte {
	t.Helper()
	data := m6ReadFile(t, path)
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("解析 %s 失败：%v", path, err)
	}
	return data
}

func TestFailureArtifactsM6AutoArchiveMinimalAndOldEngineUnchanged(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })

	// 旧 M2 引擎保持既有行为（不生成 trace/har/video）。
	oldRoot := normalizeExistingPathTree(t.TempDir())
	oldPage, oldConn := newArtifactPage(t, oldRoot)
	oldConn.matches = nil
	oldArts, _ := triggerArtifactFailure(t, oldPage)
	if oldArts.TracePath != "" || oldArts.HARPath != "" || oldArts.VideoPath != "" {
		t.Fatalf("旧引擎不应生成 M6 归档字段：%+v", oldArts)
	}
	for _, name := range []string{"trace.zip", "har.har", "video.zip"} {
		if _, err := os.Stat(filepath.Join(oldArts.Dir, name)); !os.IsNotExist(err) {
			t.Fatalf("旧引擎不应生成 %s：%v", name, err)
		}
	}

	// M6 引擎失败：自动写入 screenshot/dom/trace.zip/har.har。
	root := normalizeExistingPathTree(t.TempDir())
	artRoot := filepath.Join(root, "failures")
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{ArtifactsDir: artRoot, ArtifactsRetentionDays: 3})
	conn.matches = nil
	conn.url = "http://example.test/fail?token=fail-url-secret"
	conn.title = "失败页 Authorization: Bearer fail-title-secret"
	conn.html = `<html><body><input type="password" value="fail-pw-secret"><textarea>fail-ta-secret</textarea><div>Authorization: Bearer fail-text-secret</div></body></html>`
	m6EmitConsole(conn.protoConn, "log", "Authorization: Bearer fail-console-secret")

	arts, err := triggerArtifactFailure(t, p)
	if err == nil || !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("应返回 timeout 错误：%v", err)
	}
	if arts.TracePath != filepath.Join(arts.Dir, "trace.zip") || arts.HARPath != filepath.Join(arts.Dir, "har.har") {
		t.Fatalf("自动归档字段异常：%+v", arts)
	}
	if arts.TraceError != "" || arts.HARError != "" || arts.VideoPath != "" || arts.VideoError != "" {
		t.Fatalf("最小归档错误字段异常：%+v", arts)
	}
	for _, path := range []string{arts.ScreenshotPath, arts.TracePath, arts.HARPath, filepath.Join(arts.Dir, "dom.html")} {
		if st, err := os.Stat(path); err != nil || st.Size() == 0 {
			t.Fatalf("归档文件缺失/为空：%s err=%v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(arts.Dir, "video.zip")); !os.IsNotExist(err) {
		t.Fatalf("未启动录屏不应生成 video.zip：%v", err)
	}

	// artifacts.json 包含新字段且无秘密明文。
	manifest := m6ReadFile(t, filepath.Join(arts.Dir, "artifacts.json"))
	var decoded Artifacts
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		t.Fatalf("artifacts.json 解析失败：%v", err)
	}
	if decoded.TracePath != arts.TracePath || decoded.HARPath != arts.HARPath || decoded.VideoPath != "" {
		t.Fatalf("manifest M6 字段不一致：%+v", decoded)
	}

	// trace.zip：最小失败 trace 合法、含失败步骤截图/DOM、viewer 存在。
	entries := m6ReadZip(t, m6ReadFile(t, arts.TracePath))
	traceJSON := entries["trace.json"]
	var doc core.TraceDocument
	if err := json.Unmarshal(traceJSON, &doc); err != nil {
		t.Fatalf("trace.json 解析失败：%v", err)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("最小失败 trace 校验失败：%v", err)
	}
	if len(doc.Steps) != 1 {
		t.Fatalf("最小失败 trace 步骤数=%d", len(doc.Steps))
	}
	st := doc.Steps[0]
	if st.Action != "wait" || st.Success || st.ErrorCode != core.CodeTimeout || st.Screenshot == "" || st.DOMFile == "" {
		t.Fatalf("最小失败步骤异常：%+v", st)
	}
	if _, ok := entries[st.Screenshot]; !ok {
		t.Fatalf("trace.zip 缺少失败截图 %s", st.Screenshot)
	}
	if _, ok := entries[st.DOMFile]; !ok {
		t.Fatalf("trace.zip 缺少失败 DOM %s", st.DOMFile)
	}
	if _, ok := entries["viewer.html"]; !ok {
		t.Fatal("trace.zip 缺少 viewer.html")
	}
	if w, h, err := core.VisualPNGSize(entries[st.Screenshot]); err != nil || w != 8 || h != 8 {
		t.Fatalf("失败截图 PNG 异常：%dx%d err=%v", w, h, err)
	}

	// har.har：最小合法 HAR 1.2（空 entries）。
	harData := m6ReadFile(t, arts.HARPath)
	if err := core.ValidateHAR(harData, core.HARSummary{Entries: 0, Pages: 1}); err != nil {
		t.Fatalf("最小 har.har 校验失败：%v", err)
	}
	var harDoc core.HAR
	_ = json.Unmarshal(harData, &harDoc)
	if len(harDoc.Log.Pages) != 1 || len(harDoc.Log.Entries) != 0 {
		t.Fatalf("最小 HAR 结构异常：%+v", harDoc.Log)
	}

	// 脱敏：所有文本归档、manifest 与错误无固定秘密串。
	secrets := []string{"fail-url-secret", "fail-title-secret", "fail-pw-secret", "fail-ta-secret", "fail-text-secret", "fail-console-secret"}
	for name, data := range entries {
		if strings.HasSuffix(name, ".png") {
			continue
		}
		for _, secret := range secrets {
			if strings.Contains(string(data), secret) {
				t.Fatalf("trace.zip/%s 泄漏秘密 %q", name, secret)
			}
		}
	}
	for _, secret := range secrets {
		if strings.Contains(string(harData), secret) {
			t.Fatalf("har.har 泄漏秘密 %q", secret)
		}
		if strings.Contains(string(manifest), secret) {
			t.Fatalf("artifacts.json 泄漏秘密 %q", secret)
		}
	}
}

func TestFailureArtifactsM6ActiveSnapshotsDoNotStopRecordings(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })

	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	artRoot := filepath.Join(root, "failures")
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{ArtifactsDir: artRoot, ArtifactsRetentionDays: 3})
	conn.shot = m6TestPNG(t, 10, 10, color.NRGBA{R: 50, G: 60, B: 70, A: 255})

	if err := p.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	// 前置一次成功动作。
	if err := p.Locator("#go").Click(ctx, core.ActionOptions{StepName: "前置动作"}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	// 活动 HAR 一条请求；活动录屏一帧。
	m6EmitNetRequest(conn.protoConn, "h1", "GET", "http://example.test/api?token=har-run-secret")
	m6EmitNetResponse(conn.protoConn, "h1", 200, "application/json")
	m6EmitNetFinished(conn.protoConn, "h1", 64)
	m6EmitScreencastFrame(conn.protoConn, 101, m6TestPNG(t, 4, 4, color.NRGBA{R: 1, G: 2, B: 3, A: 255}))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 1 }, "ack active")

	// 触发失败：活动 Trace/HAR/Screencast 都进入自动归档。
	conn.mu.Lock()
	conn.matches = nil
	conn.mu.Unlock()
	arts, err := triggerArtifactFailure(t, p)
	if err == nil || !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("失败错误异常：%v", err)
	}
	if arts.TracePath == "" || arts.HARPath == "" || arts.VideoPath == "" || arts.TraceError != "" || arts.HARError != "" || arts.VideoError != "" {
		t.Fatalf("活动归档字段异常：%+v", arts)
	}
	entries := m6ReadZip(t, m6ReadFile(t, arts.TracePath))
	var doc core.TraceDocument
	if err := json.Unmarshal(entries["trace.json"], &doc); err != nil {
		t.Fatalf("活动 trace 解析失败：%v", err)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("活动 trace 校验失败：%v", err)
	}
	if len(doc.Steps) < 2 {
		t.Fatalf("活动 trace 应包含前置+失败步骤，实际 %d", len(doc.Steps))
	}
	harData := m6ReadFile(t, arts.HARPath)
	var harDoc core.HAR
	if err := json.Unmarshal(harData, &harDoc); err != nil {
		t.Fatalf("活动 har 解析失败：%v", err)
	}
	if err := core.ValidateHAR(harData, core.HARSummary{Entries: len(harDoc.Log.Entries), Pages: len(harDoc.Log.Pages)}); err != nil {
		t.Fatalf("活动 har 校验失败：%v", err)
	}
	if len(harDoc.Log.Entries) != 1 || !strings.Contains(harDoc.Log.Entries[0].Request.URL, "token=[REDACTED]") {
		t.Fatalf("活动 HAR 条目异常：%+v", harDoc.Log.Entries)
	}
	videoEntries := m6ReadZip(t, m6ReadFile(t, arts.VideoPath))
	var vidx core.ScreencastIndex
	if err := json.Unmarshal(videoEntries["index.json"], &vidx); err != nil {
		t.Fatalf("活动 video index 解析失败：%v", err)
	}
	if err := vidx.Validate(); err != nil || len(vidx.Frames) != 1 {
		t.Fatalf("活动 video 快照异常：idx=%+v err=%v", vidx, err)
	}

	// 录制未被终止：继续追加数据后 Stop/Export 仍包含旧+新数据。
	if !p.trace.isRecording() || !p.screencast.isRecording() {
		t.Fatal("失败归档不应停止活动 Trace/Screencast 录制")
	}
	conn.mu.Lock()
	conn.matches = []map[string]interface{}{protoMatch(conn.rect)}
	conn.mu.Unlock()
	if err := p.Locator("#go").Click(ctx, core.ActionOptions{StepName: "后续动作"}); err != nil {
		t.Fatalf("Click after failure: %v", err)
	}
	traceSum, err := p.StopTrace(ctx)
	if err != nil {
		t.Fatalf("StopTrace after failure: %v", err)
	}
	if traceSum.Steps < 3 {
		t.Fatalf("后续 Trace 停止摘要步骤数=%d，期望 >=3", traceSum.Steps)
	}
	if _, err := p.ExportTrace(ctx, core.TraceExportOptions{Path: filepath.Join(root, "after-trace.zip")}); err != nil {
		t.Fatalf("ExportTrace after failure: %v", err)
	}
	m6EmitNetRequest(conn.protoConn, "h2", "GET", "http://example.test/api/two")
	m6EmitNetResponse(conn.protoConn, "h2", 200, "application/json")
	m6EmitNetFinished(conn.protoConn, "h2", 10)
	harSum, err := p.StopHAR(ctx)
	if err != nil {
		t.Fatalf("StopHAR after failure: %v", err)
	}
	if harSum.Entries != 2 {
		t.Fatalf("HAR 录制未保留状态/未继续累计：%+v", harSum)
	}
	m6EmitScreencastFrame(conn.protoConn, 102, m6TestPNG(t, 4, 4, color.NRGBA{R: 9, G: 8, B: 7, A: 255}))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 2 }, "ack active 2")
	scSum, err := p.StopScreencast(ctx)
	if err != nil {
		t.Fatalf("StopScreencast after failure: %v", err)
	}
	if scSum.Frames != 2 {
		t.Fatalf("Screencast 录制未保留状态/未继续累计：%+v", scSum)
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root, "after-video.zip")}); err != nil {
		t.Fatalf("ExportScreencast after failure: %v", err)
	}
}

func TestFailureArtifactsM6StoppedSnapshotsAndBestEffortError(t *testing.T) {
	old := traceStepSettleDelay
	traceStepSettleDelay = 0
	t.Cleanup(func() { traceStepSettleDelay = old })
	ctx := context.Background()

	// 已停止的 Trace/HAR/Screencast 也能被归档。
	root := normalizeExistingPathTree(t.TempDir())
	artRoot := filepath.Join(root, "failures")
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{ArtifactsDir: artRoot, ArtifactsRetentionDays: 3})
	if err := p.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	if _, err := p.StopTrace(ctx); err != nil {
		t.Fatalf("StopTrace: %v", err)
	}
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	m6EmitNetRequest(conn.protoConn, "s1", "GET", "http://example.test/stopped")
	m6EmitNetResponse(conn.protoConn, "s1", 204, "text/plain")
	m6EmitNetFinished(conn.protoConn, "s1", 0)
	if _, err := p.StopHAR(ctx); err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	m6EmitScreencastFrame(conn.protoConn, 201, m6TestPNG(t, 3, 3, color.NRGBA{R: 4, G: 5, B: 6, A: 255}))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 1 }, "ack stopped")
	if _, err := p.StopScreencast(ctx); err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}
	conn.mu.Lock()
	conn.matches = nil
	conn.mu.Unlock()
	arts, err := triggerArtifactFailure(t, p)
	if err == nil || arts.TracePath == "" || arts.HARPath == "" || arts.VideoPath == "" {
		t.Fatalf("已停止录制归档异常：arts=%+v err=%v", arts, err)
	}
	var harDoc core.HAR
	harData := m6ReadFile(t, arts.HARPath)
	if err := json.Unmarshal(harData, &harDoc); err != nil || len(harDoc.Log.Entries) != 1 {
		t.Fatalf("已停止 HAR 快照异常：doc=%+v err=%v", harDoc.Log, err)
	}
	videoEntries := m6ReadZip(t, m6ReadFile(t, arts.VideoPath))
	var vidx core.ScreencastIndex
	if err := json.Unmarshal(videoEntries["index.json"], &vidx); err != nil || len(vidx.Frames) != 1 {
		t.Fatalf("已停止 video 快照异常：idx=%+v err=%v", vidx, err)
	}

	// 单类归档失败只写 *_error：破坏活动 Trace 文档（步骤索引不连续），HAR 仍成功，原错误保持。
	root2 := normalizeExistingPathTree(t.TempDir())
	artRoot2 := filepath.Join(root2, "failures")
	p2, _ := m6NewProtoPage(t, root2, core.EngineOptions{ArtifactsDir: artRoot2, ArtifactsRetentionDays: 3})
	if err := p2.StartTrace(ctx, core.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace p2: %v", err)
	}
	p2.trace.mu.Lock()
	p2.trace.steps = append(p2.trace.steps, core.TraceStep{Index: 99, Action: "bad"})
	p2.trace.mu.Unlock()
	cause := core.NewTimeout("click", "#x", time.Millisecond, time.Second)
	wrapped := p2.withFailureArtifacts("click", "#x", cause)
	if !core.IsCode(wrapped, core.CodeTimeout) || wrapped.Error() != cause.Error() {
		t.Fatalf("归档失败不应改变原错误：%v", wrapped)
	}
	arts2, ok := ArtifactsFromError(wrapped)
	if !ok || arts2 == nil {
		t.Fatal("应携带失败产物")
	}
	if arts2.TraceError == "" || arts2.TracePath != "" {
		t.Fatalf("损坏 trace 应只记录 trace_error：%+v", arts2)
	}
	if arts2.HARPath == "" || arts2.HARError != "" {
		t.Fatalf("trace 失败不应影响 HAR 归档：%+v", arts2)
	}
	if _, err := os.Stat(filepath.Join(arts2.Dir, "trace.zip")); !os.IsNotExist(err) {
		t.Fatalf("trace 失败不应留下 trace.zip：%v", err)
	}
	manifest2 := m6ReadFile(t, filepath.Join(arts2.Dir, "artifacts.json"))
	var dec Artifacts
	if err := json.Unmarshal(manifest2, &dec); err != nil {
		t.Fatalf("artifacts.json 解析失败：%v", err)
	}
	if dec.TraceError == "" || dec.HARPath != arts2.HARPath {
		t.Fatalf("manifest 未包含最佳努力字段：%+v", dec)
	}
	if strings.Contains(arts2.TraceError, "bad") {
		// 错误文本只描述索引/校验问题，绝不能回显 DOM/路径内容。
		t.Fatalf("trace_error 文案异常：%q", arts2.TraceError)
	}
}

func TestHARLiveSnapshotKeepsRecording(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	if err := p.StartHAR(ctx, core.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR: %v", err)
	}
	m6EmitNetRequest(conn.protoConn, "open-1", "GET", "http://example.test/open?token=live-secret")
	// 未收到 response/loadingFinished 时做 live 快照：应包含挂起请求且不终结录制。
	doc1, sum1, err := p.har.liveSnapshot()
	if err != nil {
		t.Fatalf("liveSnapshot: %v", err)
	}
	if len(doc1.Log.Entries) != 1 || sum1.Entries != 1 || !strings.Contains(doc1.Log.Entries[0].Request.URL, "token=[REDACTED]") {
		t.Fatalf("live 快照内容异常：doc=%+v sum=%+v", doc1.Log, sum1)
	}
	if !p.har.isRecording() {
		t.Fatal("liveSnapshot 不应停止 HAR 录制")
	}
	// 继续完成同一请求并追加第二个请求，Stop 后仍完整。
	m6EmitNetResponse(conn.protoConn, "open-1", 200, "application/json")
	m6EmitNetFinished(conn.protoConn, "open-1", 32)
	m6EmitNetRequest(conn.protoConn, "open-2", "POST", "http://example.test/two")
	m6EmitNetResponse(conn.protoConn, "open-2", 201, "text/plain")
	m6EmitNetFinished(conn.protoConn, "open-2", 8)
	sum, err := p.StopHAR(ctx)
	if err != nil {
		t.Fatalf("StopHAR: %v", err)
	}
	if sum.Entries != 2 {
		t.Fatalf("StopHAR 条目数=%d，期望 2（liveSnapshot 不应破坏录制）", sum.Entries)
	}
	doc, _, err := p.HARLog(ctx)
	if err != nil || len(doc.Log.Entries) != 2 || doc.Log.Entries[0].Response.Status != 200 || doc.Log.Entries[1].Response.Status != 201 {
		t.Fatalf("停止后 HAR 数据异常：doc=%+v err=%v", doc.Log, err)
	}
	// liveSnapshot 未启动时返回错误。
	p2, _ := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	if _, _, err := p2.har.liveSnapshot(); !core.IsCode(err, core.CodeHarFailed) {
		t.Fatalf("未启动 liveSnapshot 应 har_failed：%v", err)
	}
	var _ = errors.New
}
