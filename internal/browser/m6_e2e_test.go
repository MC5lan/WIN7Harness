//go:build windows

package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

func m6E2EReadZip(t *testing.T, path string) map[string][]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 zip %s 失败：%v", path, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("打开 zip %s 失败：%v", path, err)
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

func m6E2EPNGSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("PNG 解码失败：%v", err)
	}
	return cfg.Width, cfg.Height
}

func m6E2EAssertNoSecrets(t *testing.T, label string, entries map[string][]byte, secrets []string) {
	t.Helper()
	for name, data := range entries {
		if strings.HasSuffix(strings.ToLower(name), ".png") || strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
			continue
		}
		text := string(data)
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Fatalf("%s 条目 %s 泄漏秘密 %q", label, name, secret)
			}
		}
	}
}

func TestM6E2ETraceAndViewer(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)

	_, p := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, mainSrv.URL+"/trace.html")
	m4WaitJSState(t, p, "window.__traceReady ? 'ready' : ''", "ready", 15*time.Second)
	tr, ok := any(p).(pwcore.TraceRecorder)
	if !ok {
		t.Fatal("Page 未实现 TraceRecorder")
	}
	if err := tr.StartTrace(ctx, pwcore.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace: %v", err)
	}
	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	m4WaitJSState(t, p, "window.__traceReady ? 'ready' : ''", "ready", 15*time.Second)
	if err := p.Locator("#trace-action").Click(ctx, pwcore.ActionOptions{
		StepName: "触发 Trace 动作", Meta: map[string]string{"case": "m6"},
	}); err != nil {
		t.Fatalf("Click trace-action: %v", err)
	}
	m4WaitJSState(t, p, "window.__traceState", "done", 10*time.Second)
	time.Sleep(250 * time.Millisecond)

	sum, err := tr.StopTrace(ctx)
	if err != nil {
		t.Fatalf("StopTrace: %v", err)
	}
	if sum.Steps < 1 || sum.Screenshots < 1 || sum.DOMSnapshots < 1 || sum.Console < 1 || sum.Network < 1 {
		t.Fatalf("Trace 摘要缺失：%+v", sum)
	}
	zipPath := filepath.Join(exportRoot, "trace.zip")
	res, err := tr.ExportTrace(ctx, pwcore.TraceExportOptions{Path: zipPath})
	if err != nil {
		t.Fatalf("ExportTrace: %v", err)
	}
	if res.Artifact.Kind != pwcore.ArtifactTrace || res.Path != zipPath || res.Size <= 0 {
		t.Fatalf("Trace 导出结果异常：%+v", res)
	}
	entries := m6E2EReadZip(t, zipPath)
	traceJSON, ok := entries["trace.json"]
	if !ok {
		t.Fatalf("trace.zip 缺少 trace.json：%v", entries)
	}
	if err := pwcore.ValidateTraceDocument(traceJSON, res.Summary); err != nil {
		t.Fatalf("trace.json 校验失败：%v", err)
	}
	var doc pwcore.TraceDocument
	if err := json.Unmarshal(traceJSON, &doc); err != nil {
		t.Fatalf("解析 trace.json：%v", err)
	}
	foundClick := false
	for _, st := range doc.Steps {
		if st.Action == "click" && st.StepName == "触发 Trace 动作" {
			foundClick = true
			if !st.Success || st.Screenshot == "" || st.DOMFile == "" || st.Meta["case"] != "m6" {
				t.Fatalf("步骤字段异常：%+v", st)
			}
			if _, ok := entries[st.Screenshot]; !ok {
				t.Fatalf("trace.zip 缺少步骤截图 %s", st.Screenshot)
			}
			if w, h := m6E2EPNGSize(t, entries[st.Screenshot]); w <= 0 || h <= 0 {
				t.Fatalf("步骤截图尺寸异常：%dx%d", w, h)
			}
			if _, ok := entries[st.DOMFile]; !ok {
				t.Fatalf("trace.zip 缺少步骤 DOM %s", st.DOMFile)
			}
		}
	}
	if !foundClick {
		t.Fatalf("trace 未记录点击步骤：%+v", doc.Steps)
	}
	hasStart, hasEnd, hasConsole, hasNav, hasLoad := false, false, false, false, false
	for _, ev := range doc.Events {
		switch ev.Type {
		case pwcore.TraceEventActionStart:
			hasStart = true
		case pwcore.TraceEventActionEnd:
			hasEnd = true
		case pwcore.TraceEventConsole:
			hasConsole = true
		case pwcore.TraceEventNavigation:
			hasNav = true
		case pwcore.TraceEventLoad:
			hasLoad = true
		}
	}
	if !hasStart || !hasEnd || !hasConsole || !hasNav || !hasLoad {
		t.Fatalf("时间线事件缺失：start=%v end=%v console=%v nav=%v load=%v", hasStart, hasEnd, hasConsole, hasNav, hasLoad)
	}
	if len(doc.Network) == 0 {
		t.Fatal("trace 缺少网络摘要")
	}
	foundEcho := false
	for _, ne := range doc.Network {
		if strings.Contains(ne.URL, "/m5/echo") {
			foundEcho = true
			if !strings.Contains(ne.URL, "token=[REDACTED]") || ne.Method != "GET" || ne.Status != 200 {
				t.Fatalf("网络条目脱敏/字段异常：%+v", ne)
			}
		}
	}
	if !foundEcho {
		t.Fatalf("网络摘要未包含 /m5/echo：%+v", doc.Network)
	}
	viewer := string(entries["viewer.html"])
	if viewer == "" || !strings.Contains(viewer, "W7H Trace Viewer") || !strings.Contains(viewer, "触发 Trace 动作") || !strings.Contains(viewer, "steps/") {
		t.Fatal("viewer.html 缺少查看器标识/步骤名/图片引用")
	}
	for _, bad := range []string{"<script src=", `<link rel="stylesheet" href="http`} {
		if strings.Contains(viewer, bad) {
			t.Fatalf("viewer 发现外部引用：%q", bad)
		}
	}
	m6E2EAssertNoSecrets(t, "trace.zip", entries, []string{
		"TRACE-CONSOLE-SECRET-M6", "TRACE-URL-SECRET-M6", "TRACE-HEADER-SECRET-M6",
		"TRACE-PASSWORD-SECRET-M6", "TRACE-INPUT-SECRET-M6", "TRACE-TEXTAREA-SECRET-M6",
	})
	// 白名单外拒绝。
	outside := filepath.Join(normalizeExistingPathTreeBrowser(t.TempDir()), "outside-trace.zip")
	if _, err := tr.ExportTrace(ctx, pwcore.TraceExportOptions{Path: outside}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
		t.Fatalf("白名单外导出应 path_not_allowed：%v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("白名单外不应写文件：%v", err)
	}
}

func TestM6E2EScreencastAndVideo(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)

	_, p := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{
		Viewport: &pwcore.Viewport{Width: 320, Height: 240, DeviceScaleFactor: 1},
	}, mainSrv.URL+"/screencast.html")
	m4WaitJSState(t, p, "window.__scReady ? 'ready' : ''", "ready", 15*time.Second)
	sc, ok := any(p).(pwcore.ScreencastRecorder)
	if !ok {
		t.Fatal("Page 未实现 ScreencastRecorder")
	}
	if err := sc.StartScreencast(ctx, pwcore.ScreencastOptions{MaxFrames: 60, MaxBytes: 32 << 20}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	m4WaitJSState(t, p, "window.__scDone ? 'done' : ''", "done", 15*time.Second)
	time.Sleep(250 * time.Millisecond)
	sum, err := sc.StopScreencast(ctx)
	if err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}
	if sum.Format != "png" || sum.Frames <= 0 || sum.Bytes <= 0 || sum.DurationMS < 0 {
		t.Fatalf("录屏摘要异常：%+v", sum)
	}
	zipPath := filepath.Join(exportRoot, "video.zip")
	res, err := sc.ExportScreencast(ctx, pwcore.ScreencastExportOptions{Path: zipPath})
	if err != nil {
		t.Fatalf("ExportScreencast: %v", err)
	}
	if res.Path != zipPath || res.Artifact.Kind != pwcore.ArtifactVideo || res.Summary.Frames != sum.Frames || res.WebM != nil {
		t.Fatalf("录屏导出结果异常：%+v", res)
	}
	entries := m6E2EReadZip(t, zipPath)
	var idx pwcore.ScreencastIndex
	if err := json.Unmarshal(entries["index.json"], &idx); err != nil {
		t.Fatalf("解析 index.json：%v", err)
	}
	if err := idx.Validate(); err != nil {
		t.Fatalf("index.json 校验失败：%v", err)
	}
	if len(idx.Frames) != sum.Frames {
		t.Fatalf("索引帧数=%d，摘要=%d", len(idx.Frames), sum.Frames)
	}
	for _, f := range idx.Frames {
		data, ok := entries[f.File]
		if !ok {
			t.Fatalf("zip 缺少帧文件 %s", f.File)
		}
		if int64(len(data)) != f.Bytes {
			t.Fatalf("帧 %s 字节数=%d，索引=%d", f.File, len(data), f.Bytes)
		}
		if w, h := m6E2EPNGSize(t, data); w <= 0 || h <= 0 {
			t.Fatalf("帧 %s PNG 尺寸异常：%dx%d", f.File, w, h)
		}
	}
	firstFrame := entries[idx.Frames[0].File]
	if w, h := m6E2EPNGSize(t, firstFrame); w <= 0 || h <= 0 {
		t.Fatalf("首帧尺寸异常：%dx%d", w, h)
	}
	viewer := string(entries["viewer.html"])
	if !strings.Contains(viewer, "W7H Screencast Viewer") || !strings.Contains(viewer, "frames/") || !strings.Contains(viewer, idx.Frames[0].File) {
		t.Fatal("viewer.html 缺少播放器标识/帧引用")
	}
	for _, bad := range []string{"<script src=", `<link rel="stylesheet" href="http`, "https://"} {
		if strings.Contains(viewer, bad) {
			t.Fatalf("viewer 发现外部引用：%q", bad)
		}
	}
	// WebM 可选路径缺 FFmpegPath -> invalid_video，且不写文件。
	badZip := filepath.Join(exportRoot, "bad-webm.zip")
	badWebM := filepath.Join(exportRoot, "bad.webm")
	if _, err := sc.ExportScreencast(ctx, pwcore.ScreencastExportOptions{Path: badZip, WebMPath: badWebM}); !pwcore.IsCode(err, pwcore.CodeInvalidVideo) {
		t.Fatalf("WebM 缺 FFmpegPath 应 invalid_video：%v", err)
	}
	if _, err := os.Stat(badWebM); !os.IsNotExist(err) {
		t.Fatalf("invalid_video 不应写 WebM：%v", err)
	}
}

func TestM6E2EVisualRegressionAndFailureArchive(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	artifactsRoot := filepath.Join(normalizeExistingPathTreeBrowser(t.TempDir()), "artifacts")
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	cfg.ArtifactsDir = artifactsRoot
	cfg.ArtifactsRetentionDays = 3
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)

	// --- 视觉回归：locator clip、baseline 审批、1px 改动、差分图、再次审批 ---
	_, p := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{
		Viewport: &pwcore.Viewport{Width: 400, Height: 300, DeviceScaleFactor: 1},
	}, mainSrv.URL+"/visual.html")
	m4WaitJSState(t, p, "window.__visualReady ? 'ready' : ''", "ready", 15*time.Second)
	vr, ok := any(p).(pwcore.VisualRegression)
	if !ok {
		t.Fatal("Page 未实现 VisualRegression")
	}
	cap, err := vr.CaptureLocator(ctx, "#visual-target")
	if err != nil {
		t.Fatalf("CaptureLocator: %v", err)
	}
	if cap.Clip.X != 40 || cap.Clip.Y != 30 || cap.Clip.Width != 160 || cap.Clip.Height != 100 || cap.Width != 160 || cap.Height != 100 {
		t.Fatalf("locator clip 参数异常：%+v", cap)
	}
	if w, h := m6E2EPNGSize(t, cap.PNG); w != 160 || h != 100 {
		t.Fatalf("元素 PNG 尺寸=%dx%d，期望 160x100", w, h)
	}
	baseRel := filepath.Join("visual", "base.png")
	if _, err := vr.CompareVisual(ctx, pwcore.VisualCompareOptions{Selector: "#visual-target", BaselinePath: baseRel}); !pwcore.IsCode(err, pwcore.CodeVisualFailed) {
		t.Fatalf("baseline 缺失应 visual_failed：%v", err)
	}
	baseRes, err := vr.ApproveBaseline(ctx, pwcore.VisualApproveOptions{
		Selector: "#visual-target", BaselinePath: baseRel, Approver: "m6-e2e", Note: "initial",
	})
	if err != nil {
		t.Fatalf("ApproveBaseline create: %v", err)
	}
	basePath := filepath.Join(exportRoot, "visual", "base.png")
	if baseRes.Path != basePath || baseRes.Replaced || baseRes.Width != 160 || baseRes.Height != 100 || baseRes.ApprovedBy != "m6-e2e" {
		t.Fatalf("首次审批结果异常：%+v", baseRes)
	}
	baselineBytes, err := os.ReadFile(basePath)
	if err != nil {
		t.Fatalf("读取 baseline：%v", err)
	}
	match, err := vr.CompareVisual(ctx, pwcore.VisualCompareOptions{
		Selector: "#visual-target", BaselinePath: baseRel, DiffPath: filepath.Join("visual", "diff-match.png"),
	})
	if err != nil || !match.Matched || match.DiffPixels != 0 || match.DiffWritten {
		t.Fatalf("baseline 比对匹配失败：res=%+v err=%v", match, err)
	}
	var off int
	if err := p.EvalJS(ctx, "window.__visualShift(1)", &off); err != nil || off != 1 {
		t.Fatalf("__visualShift(1) 失败：off=%d err=%v", off, err)
	}
	diffRel := filepath.Join("visual", "diff-1px.png")
	mis, err := vr.CompareVisual(ctx, pwcore.VisualCompareOptions{
		Selector: "#visual-target", BaselinePath: baseRel, DiffPath: diffRel,
	})
	if err != nil {
		t.Fatalf("CompareVisual mismatch: %v", err)
	}
	diffPath := filepath.Join(exportRoot, "visual", "diff-1px.png")
	if mis.Matched || mis.DiffPixels <= 0 || !mis.DiffWritten || mis.DiffPath != diffPath {
		t.Fatalf("1px 改动未检出：%+v", mis)
	}
	if data, rerr := os.ReadFile(diffPath); rerr != nil {
		t.Fatalf("读取 diff 图失败：%v", rerr)
	} else if w, h := m6E2EPNGSize(t, data); w != 160 || h != 100 {
		t.Fatalf("diff 图尺寸=%dx%d，期望 160x100", w, h)
	}
	if after, rerr := os.ReadFile(basePath); rerr != nil || string(after) != string(baselineBytes) {
		t.Fatalf("compare 不应修改 baseline：%v", rerr)
	}
	baseRes2, err := vr.ApproveBaseline(ctx, pwcore.VisualApproveOptions{
		Selector: "#visual-target", BaselinePath: baseRel, Approver: "m6-e2e", Note: "approve shifted",
	})
	if err != nil {
		t.Fatalf("ApproveBaseline update: %v", err)
	}
	if !baseRes2.Replaced || baseRes2.PreviousSHA256 != baseRes.SHA256 || baseRes2.SHA256 == baseRes.SHA256 {
		t.Fatalf("二次审批更新异常：%+v", baseRes2)
	}
	afterApprove, err := vr.CompareVisual(ctx, pwcore.VisualCompareOptions{Selector: "#visual-target", BaselinePath: baseRel})
	if err != nil || !afterApprove.Matched {
		t.Fatalf("二次审批后应匹配：res=%+v err=%v", afterApprove, err)
	}

	// --- 失败自动归档：活动 Trace/HAR/Screencast 快照 + 最小回退 ---
	_, pFail := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, mainSrv.URL+"/trace.html")
	m4WaitJSState(t, pFail, "window.__traceReady ? 'ready' : ''", "ready", 15*time.Second)
	tr, ok := any(pFail).(pwcore.TraceRecorder)
	if !ok {
		t.Fatal("pFail 未实现 TraceRecorder")
	}
	har, ok := any(pFail).(pwcore.HARRecorder)
	if !ok {
		t.Fatal("pFail 未实现 HARRecorder")
	}
	sc, ok := any(pFail).(pwcore.ScreencastRecorder)
	if !ok {
		t.Fatal("pFail 未实现 ScreencastRecorder")
	}
	if err := tr.StartTrace(ctx, pwcore.TraceOptions{}); err != nil {
		t.Fatalf("StartTrace fail page: %v", err)
	}
	if err := har.StartHAR(ctx, pwcore.HAROptions{SkipBodies: true}); err != nil {
		t.Fatalf("StartHAR fail page: %v", err)
	}
	if err := sc.StartScreencast(ctx, pwcore.ScreencastOptions{MaxFrames: 60, MaxBytes: 32 << 20}); err != nil {
		t.Fatalf("StartScreencast fail page: %v", err)
	}
	// 触发 rAF 动画以便录屏产帧；并发一个带 token 的请求以便 HAR 有真实条目。
	if err := pFail.EvalJS(ctx, `(function(){
	  var el=document.getElementById('trace-action'), n=0;
	  function tick(){ n++; el.style.transform='translate('+(n%24)+'px,0)'; requestAnimationFrame(tick); }
	  requestAnimationFrame(tick);
	})()`, nil); err != nil {
		t.Fatalf("注入 rAF 动画失败：%v", err)
	}
	if res := m4Fetch(t, pFail, "/m5/echo?token=M6-HAR-URL-SECRET", ""); res["ok"] != true {
		t.Fatalf("失败页 fetch 失败：%+v", res)
	}
	time.Sleep(350 * time.Millisecond)
	err = pFail.Locator("#w7h-missing-element").Click(ctx, pwcore.ActionOptions{Timeout: 250 * time.Millisecond, StepName: "失败步骤"})
	if err == nil {
		t.Fatal("不存在的元素点击应失败")
	}
	arts, ok := ArtifactsFromError(err)
	if !ok || arts == nil {
		t.Fatalf("失败错误未携带产物：%v", err)
	}
	if arts.TracePath == "" || arts.HARPath == "" || arts.VideoPath == "" || arts.TraceError != "" || arts.HARError != "" || arts.VideoError != "" {
		t.Fatalf("活动失败归档字段异常：%+v", arts)
	}
	for _, path := range []string{arts.ScreenshotPath, arts.TracePath, arts.HARPath, arts.VideoPath} {
		if st, serr := os.Stat(path); serr != nil || st.Size() == 0 {
			t.Fatalf("归档文件缺失/为空：%s err=%v", path, serr)
		}
	}
	if rel, rerr := filepath.Rel(artifactsRoot, arts.Dir); rerr != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("失败产物目录不在配置的 ArtifactsDir 下：dir=%s root=%s", arts.Dir, artifactsRoot)
	}
	// Trace 快照合法且脱敏；任意文本条目无 TRACE-*SECRET-M6。
	failTraceEntries := m6E2EReadZip(t, arts.TracePath)
	var failTrace pwcore.TraceDocument
	if err := json.Unmarshal(failTraceEntries["trace.json"], &failTrace); err != nil {
		t.Fatalf("失败归档 trace.json 解析失败：%v", err)
	}
	if err := failTrace.Validate(); err != nil {
		t.Fatalf("失败归档 trace 校验失败：%v", err)
	}
	if len(failTrace.Steps) < 1 || failTrace.Steps[len(failTrace.Steps)-1].ErrorCode != pwcore.CodeTimeout {
		t.Fatalf("失败归档 trace 缺少失败步骤：%+v", failTrace.Steps)
	}
	if _, ok := failTraceEntries["viewer.html"]; !ok {
		t.Fatal("失败归档 trace.zip 缺少 viewer.html")
	}
	m6E2EAssertNoSecrets(t, "failure trace.zip", failTraceEntries, []string{
		"TRACE-CONSOLE-SECRET-M6", "TRACE-URL-SECRET-M6", "TRACE-HEADER-SECRET-M6",
		"TRACE-PASSWORD-SECRET-M6", "TRACE-INPUT-SECRET-M6", "TRACE-TEXTAREA-SECRET-M6",
		"M6-HAR-URL-SECRET",
	})
	// HAR 快照合法、含脱敏后的 /m5/echo 条目。
	harData, err := os.ReadFile(arts.HARPath)
	if err != nil {
		t.Fatalf("读取归档 HAR 失败：%v", err)
	}
	var harDoc pwcore.HAR
	if err := json.Unmarshal(harData, &harDoc); err != nil {
		t.Fatalf("解析归档 HAR 失败：%v", err)
	}
	if err := pwcore.ValidateHAR(harData, pwcore.HARSummary{Entries: len(harDoc.Log.Entries), Pages: len(harDoc.Log.Pages)}); err != nil {
		t.Fatalf("归档 HAR 校验失败：%v", err)
	}
	foundHAREcho := false
	for _, entry := range harDoc.Log.Entries {
		if strings.Contains(entry.Request.URL, "/m5/echo") {
			foundHAREcho = true
			if !strings.Contains(entry.Request.URL, "token=[REDACTED]") {
				t.Fatalf("归档 HAR URL 未脱敏：%s", entry.Request.URL)
			}
		}
	}
	if !foundHAREcho || len(harDoc.Log.Entries) == 0 {
		t.Fatalf("归档 HAR 缺少 /m5/echo 条目：%+v", harDoc.Log.Entries)
	}
	if strings.Contains(string(harData), "M6-HAR-URL-SECRET") {
		t.Fatal("归档 HAR 泄漏 M6-HAR-URL-SECRET")
	}
	// Video 快照合法且含 PNG 帧。
	videoEntries := m6E2EReadZip(t, arts.VideoPath)
	var vidx pwcore.ScreencastIndex
	if err := json.Unmarshal(videoEntries["index.json"], &vidx); err != nil {
		t.Fatalf("归档 video index 解析失败：%v", err)
	}
	if err := vidx.Validate(); err != nil || len(vidx.Frames) == 0 {
		t.Fatalf("归档 video 快照异常：idx=%+v err=%v", vidx, err)
	}
	if w, h := m6E2EPNGSize(t, videoEntries[vidx.Frames[0].File]); w <= 0 || h <= 0 {
		t.Fatalf("归档 video 首帧尺寸异常：%dx%d", w, h)
	}

	// 无活动录制的新页面失败：仍自动生成 screenshot + trace.zip + har.har（最小合法回退）。
	_, pPlain := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{}, mainSrv.URL+"/visual.html")
	m4WaitJSState(t, pPlain, "window.__visualReady ? 'ready' : ''", "ready", 15*time.Second)
	err = pPlain.Locator("#w7h-missing-plain").Click(ctx, pwcore.ActionOptions{Timeout: 250 * time.Millisecond})
	if err == nil {
		t.Fatal("无活动录制页面的不存在元素点击应失败")
	}
	plainArts, ok := ArtifactsFromError(err)
	if !ok || plainArts == nil {
		t.Fatalf("无活动录制失败未携带产物：%v", err)
	}
	if plainArts.TracePath == "" || plainArts.HARPath == "" || plainArts.VideoPath != "" || plainArts.TraceError != "" || plainArts.HARError != "" {
		t.Fatalf("最小失败归档字段异常：%+v", plainArts)
	}
	minTraceEntries := m6E2EReadZip(t, plainArts.TracePath)
	var minDoc pwcore.TraceDocument
	if err := json.Unmarshal(minTraceEntries["trace.json"], &minDoc); err != nil {
		t.Fatalf("最小 trace 解析失败：%v", err)
	}
	if err := minDoc.Validate(); err != nil || len(minDoc.Steps) != 1 || minDoc.Steps[0].ErrorCode != pwcore.CodeTimeout {
		t.Fatalf("最小失败 trace 异常：doc=%+v err=%v", minDoc, err)
	}
	minHAR, err := os.ReadFile(plainArts.HARPath)
	if err != nil {
		t.Fatalf("读取最小 HAR 失败：%v", err)
	}
	if err := pwcore.ValidateHAR(minHAR, pwcore.HARSummary{Entries: 0, Pages: 1}); err != nil {
		t.Fatalf("最小 HAR 校验失败：%v", err)
	}
}
