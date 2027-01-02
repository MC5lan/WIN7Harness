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

func m6NewM5Page(t *testing.T, root string, opts core.EngineOptions, caps ...core.Capability) (*Page, *m5Conn) {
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
	opts = opts.Normalize()
	tr := newM5Transport()
	eng := newCtxEngine(opts, tr, caps[0])
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	conn := newM5Conn()
	conn.url = "http://example.test/m6"
	conn.ready = "complete"
	p := newPage(eng, Target{ID: "fedcba9876543210", Type: "page", URL: conn.url}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, conn
}

func m6EmitM5(t *testing.T, conn *m5Conn, method string, payload interface{}) {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	conn.mu.Lock()
	fn := conn.onEvent
	conn.mu.Unlock()
	if fn == nil {
		t.Fatalf("m5Conn 未注册事件回调")
	}
	fn(method, json.RawMessage(b))
}

func m6ScreencastFramePayload(sessionID int, data []byte, timestamp float64) map[string]interface{} {
	return map[string]interface{}{
		"data":      base64.StdEncoding.EncodeToString(data),
		"sessionId": sessionID,
		"metadata": map[string]interface{}{
			"offsetTop": 1, "pageScaleFactor": 1,
			"deviceWidth": 320, "deviceHeight": 240,
			"scrollOffsetX": 0, "scrollOffsetY": 0,
			"timestamp": timestamp,
		},
	}
}

func TestScreencastStartStopExportAndIndex(t *testing.T) {
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewM5Page(t, root, core.EngineOptions{})
	ctx := context.Background()

	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	starts := conn.callsBy("Page.startScreencast")
	if len(starts) != 1 || starts[0].Params["format"] != "png" || intParam(starts[0].Params["everyNthFrame"]) != 1 {
		t.Fatalf("startScreencast 默认参数异常：%+v", starts)
	}
	if _, has := starts[0].Params["quality"]; has {
		t.Fatalf("默认不应传 quality：%+v", starts[0].Params)
	}
	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("重复 StartScreencast 应 video_failed：%v", err)
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root, "rec.zip")}); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("录制中导出应 video_failed：%v", err)
	}

	frame1 := m6TestPNG(t, 6, 4, color.NRGBA{R: 20, G: 40, B: 60, A: 255})
	frame2 := m6TestPNG(t, 6, 4, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	now := float64(time.Now().UnixNano()) / 1e9
	m6EmitM5(t, conn, "Page.screencastFrame", m6ScreencastFramePayload(11, frame1, now))
	m6EmitM5(t, conn, "Page.screencastFrame", m6ScreencastFramePayload(12, frame2, now+0.1))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 2 }, "screencastFrameAck x2")
	acks := conn.callsBy("Page.screencastFrameAck")
	seenAck := map[int]bool{}
	for _, a := range acks {
		seenAck[intParam(a.Params["sessionId"])] = true
	}
	if len(acks) < 2 || !seenAck[11] || !seenAck[12] {
		t.Fatalf("ack sessionId 异常：%+v", acks)
	}

	sum, err := p.StopScreencast(ctx)
	if err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}
	if len(conn.callsBy("Page.stopScreencast")) != 1 {
		t.Fatalf("应调用一次 Page.stopScreencast")
	}
	if sum.Format != "png" || sum.Frames != 2 || sum.Bytes != int64(len(frame1)+len(frame2)) || sum.DroppedFrames != 0 || sum.DurationMS < 0 || sum.FPS < 0 {
		t.Fatalf("录屏摘要异常：%+v", sum)
	}
	sum2, err := p.StopScreencast(ctx)
	if err != nil || sum2.Frames != sum.Frames || sum2.Bytes != sum.Bytes {
		t.Fatalf("重复 StopScreencast 应幂等：%+v err=%v", sum2, err)
	}
	if len(conn.callsBy("Page.stopScreencast")) != 1 {
		t.Fatal("重复 Stop 不应再次调用 CDP")
	}

	zipPath := filepath.Join(root, "video.zip")
	res, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: zipPath})
	if err != nil {
		t.Fatalf("ExportScreencast: %v", err)
	}
	if res.Path != zipPath || res.Size <= 0 || res.Artifact.Kind != core.ArtifactVideo || res.Summary.Frames != 2 || res.WebM != nil {
		t.Fatalf("导出结果异常：%+v", res)
	}
	entries := m6ReadZip(t, m6ReadFile(t, zipPath))
	if string(entries["frames/000001.png"]) != string(frame1) || string(entries["frames/000002.png"]) != string(frame2) {
		t.Fatal("zip 帧字节与捕获数据不一致")
	}
	var idx core.ScreencastIndex
	if err := json.Unmarshal(entries["index.json"], &idx); err != nil {
		t.Fatalf("解析 index.json: %v", err)
	}
	if err := idx.Validate(); err != nil {
		t.Fatalf("index.json 校验失败：%v", err)
	}
	if len(idx.Frames) != 2 || idx.Frames[0].File != "frames/000001.png" || idx.Frames[1].Index != 2 ||
		idx.Frames[0].Metadata.DeviceWidth != 320 || idx.Frames[0].Bytes != int64(len(frame1)) {
		t.Fatalf("index 帧描述异常：%+v", idx.Frames)
	}
	viewer := string(entries["viewer.html"])
	if !strings.Contains(viewer, screencastViewerMarker) || !strings.Contains(viewer, "frames/000001.png") {
		t.Fatalf("viewer.html 缺少查看器标识/帧引用")
	}
	for _, bad := range []string{"<script src=", "<link rel=\"stylesheet\" href=\"http", "https://"} {
		if strings.Contains(viewer, bad) {
			t.Fatalf("viewer 应离线自包含，发现外部引用 %q", bad)
		}
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: zipPath}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("覆盖导出应 path_not_allowed：%v", err)
	}
	foundAudit := false
	for _, ev := range p.engine.opts.Observer.(*core.Recorder).Audits() {
		if ev.Action == string(core.LocalFileVideo) && ev.Result == core.AuditResultAllowed {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatal("缺少 video 导出审计")
	}

	// 白名单外拒绝。
	outside := filepath.Join(normalizeExistingPathTree(t.TempDir()), "outside.zip")
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: outside}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外导出应 path_not_allowed：%v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("白名单外不应写文件：%v", err)
	}
}

func TestScreencastOptionsLimitsAndErrors(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewM5Page(t, root, core.EngineOptions{})

	// 非法选项零 CDP。
	for _, opt := range []core.ScreencastOptions{
		{Format: "gif"}, {Quality: -1}, {MaxWidth: -1}, {EveryNthFrame: -1}, {MaxFrames: -1}, {MaxBytes: -1},
		{MaxFrames: core.MaxScreencastFrames + 1}, {MaxBytes: core.MaxScreencastBytes + 1},
	} {
		if err := p.StartScreencast(ctx, opt); !core.IsCode(err, core.CodeInvalidVideo) {
			t.Fatalf("非法选项 %+v 应 invalid_video：%v", opt, err)
		}
	}
	if got := len(conn.callsBy("Page.startScreencast")); got != 0 {
		t.Fatalf("非法选项不应调用 CDP：%d", got)
	}
	if _, err := p.StopScreencast(ctx); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("未 start 即 stop 应 video_failed：%v", err)
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root, "never.zip")}); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("未 start 导出应 video_failed：%v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := p.StartScreencast(cctx, core.ScreencastOptions{}); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 Start 应 canceled：%v", err)
	}

	// 自定义 JPEG 参数 + MaxFrames 丢帧 + ack 不丢。
	if err := p.StartScreencast(ctx, core.ScreencastOptions{Format: "JPEG", Quality: 80, MaxWidth: 640, MaxHeight: 480, EveryNthFrame: 2, MaxFrames: 2, MaxBytes: 100000}); err != nil {
		t.Fatalf("自定义 StartScreencast: %v", err)
	}
	starts := conn.callsBy("Page.startScreencast")
	last := starts[len(starts)-1]
	if last.Params["format"] != "jpeg" || intParam(last.Params["quality"]) != 80 || intParam(last.Params["maxWidth"]) != 640 ||
		intParam(last.Params["maxHeight"]) != 480 || intParam(last.Params["everyNthFrame"]) != 2 {
		t.Fatalf("自定义参数映射异常：%+v", last.Params)
	}
	for i, payload := range [][]byte{[]byte("jpeg-1"), []byte("jpeg-22"), []byte("jpeg-333")} {
		m6EmitM5(t, conn, "Page.screencastFrame", m6ScreencastFramePayload(20+i, payload, 0))
	}
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 3 }, "ack x3")
	sum, err := p.StopScreencast(ctx)
	if err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}
	if sum.Format != "jpeg" || sum.Frames != 2 || sum.DroppedFrames != 1 || sum.Bytes != int64(len("jpeg-1")+len("jpeg-22")) {
		t.Fatalf("MaxFrames 丢帧摘要异常：%+v", sum)
	}
	res, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root, "jpeg.zip")})
	if err != nil {
		t.Fatalf("ExportScreencast jpeg: %v", err)
	}
	entries := m6ReadZip(t, m6ReadFile(t, res.Path))
	if string(entries["frames/000001.jpg"]) != "jpeg-1" || string(entries["frames/000002.jpg"]) != "jpeg-22" {
		t.Fatal("jpeg 帧文件名/字节异常")
	}
	if _, ok := entries["frames/000003.jpg"]; ok {
		t.Fatal("超出 MaxFrames 的帧不应写入")
	}

	// MaxBytes 丢帧 + 非法 base64 帧计入 dropped 且仍 ack。
	root2 := normalizeExistingPathTree(t.TempDir())
	p2, conn2 := m6NewM5Page(t, root2, core.EngineOptions{})
	if err := p2.StartScreencast(ctx, core.ScreencastOptions{MaxFrames: 10, MaxBytes: 7}); err != nil {
		t.Fatalf("Start p2: %v", err)
	}
	m6EmitM5(t, conn2, "Page.screencastFrame", m6ScreencastFramePayload(31, []byte("12345"), 0))
	m6EmitM5(t, conn2, "Page.screencastFrame", m6ScreencastFramePayload(32, []byte("12345"), 0))
	m6EmitM5(t, conn2, "Page.screencastFrame", map[string]interface{}{"data": "%%%notbase64", "sessionId": 33, "metadata": map[string]interface{}{}})
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn2.callsBy("Page.screencastFrameAck")) >= 3 }, "ack x3")
	sum2, err := p2.StopScreencast(ctx)
	if err != nil {
		t.Fatalf("Stop p2: %v", err)
	}
	if sum2.Frames != 1 || sum2.Bytes != 5 || sum2.DroppedFrames != 2 {
		t.Fatalf("MaxBytes/非法帧丢帧摘要异常：%+v", sum2)
	}

	// start CDP 失败：video_failed 且状态保持未开始。
	root3 := normalizeExistingPathTree(t.TempDir())
	p3, conn3 := m6NewM5Page(t, root3, core.EngineOptions{})
	conn3.setCallErr("Page.startScreencast", errors.New("cdp start boom"))
	if err := p3.StartScreencast(ctx, core.ScreencastOptions{}); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("start CDP 失败应 video_failed：%v", err)
	}
	if _, err := p3.StopScreencast(ctx); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("start 失败后 stop 应 video_failed：%v", err)
	}

	// stop CDP 失败后重试成功。
	conn3.setCallErr("Page.startScreencast", nil)
	if err := p3.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("Start p3 retry: %v", err)
	}
	m6EmitM5(t, conn3, "Page.screencastFrame", m6ScreencastFramePayload(41, []byte("abc"), 0))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn3.callsBy("Page.screencastFrameAck")) >= 1 }, "ack p3")
	conn3.setCallErr("Page.stopScreencast", errors.New("cdp stop boom"))
	if _, err := p3.StopScreencast(ctx); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("stop CDP 失败应 video_failed：%v", err)
	}
	conn3.setCallErr("Page.stopScreencast", nil)
	sum3, err := p3.StopScreencast(ctx)
	if err != nil || sum3.Frames != 1 {
		t.Fatalf("stop 重试应成功：sum=%+v err=%v", sum3, err)
	}

	// 缺能力 fail closed 零 CDP。
	root4 := normalizeExistingPathTree(t.TempDir())
	p4, conn4 := m6NewM5Page(t, root4, core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3)
	before := len(conn4.snapshot())
	if err := p4.StartScreencast(ctx, core.ScreencastOptions{}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVideo Start 应 unsupported：%v", err)
	}
	if _, err := p4.StopScreencast(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVideo Stop 应 unsupported：%v", err)
	}
	if _, err := p4.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root4, "no.zip")}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVideo Export 应 unsupported：%v", err)
	}
	if len(conn4.snapshot()) != before {
		t.Fatalf("缺能力时不应调用 CDP：%d -> %d", before, len(conn4.snapshot()))
	}

	// 关闭页面后重新 Start detached；已停止快照可导出。
	root5 := normalizeExistingPathTree(t.TempDir())
	p5, conn5 := m6NewM5Page(t, root5, core.EngineOptions{})
	if err := p5.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("Start p5: %v", err)
	}
	m6EmitM5(t, conn5, "Page.screencastFrame", m6ScreencastFramePayload(51, []byte("xyz"), 0))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn5.callsBy("Page.screencastFrameAck")) >= 1 }, "ack p5")
	p5.markClosed("测试关闭")
	if _, err := p5.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(root5, "closed.zip")}); err != nil {
		t.Fatalf("关闭后导出已停止录屏失败：%v", err)
	}
	if err := p5.StartScreencast(ctx, core.ScreencastOptions{}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭后 Start 应 detached：%v", err)
	}
}

func TestScreencastWebMAndReadOnly(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewM5Page(t, root, core.EngineOptions{})
	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	frame1 := m6TestPNG(t, 5, 5, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	m6EmitM5(t, conn, "Page.screencastFrame", m6ScreencastFramePayload(61, frame1, 0))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 1 }, "ack")
	if _, err := p.StopScreencast(ctx); err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}

	// WebMPath 缺 FFmpegPath -> invalid_video，且不写文件。
	badZip := filepath.Join(root, "badwebm.zip")
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: badZip, WebMPath: filepath.Join(root, "bad.webm")}); !core.IsCode(err, core.CodeInvalidVideo) {
		t.Fatalf("WebM 缺 FFmpegPath 应 invalid_video：%v", err)
	}
	if _, err := os.Stat(badZip); !os.IsNotExist(err) {
		t.Fatal("invalid_video 不应写出 zip")
	}

	oldRun := screencastRunFFmpeg
	t.Cleanup(func() { screencastRunFFmpeg = oldRun })
	var gotName string
	var gotArgs []string
	screencastRunFFmpeg = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		gotName = name
		gotArgs = append([]string(nil), args...)
		out := ""
		if len(args) > 0 {
			out = args[len(args)-1]
		}
		if err := os.WriteFile(out, []byte("FAKE-WEBM"), 0o600); err != nil {
			return nil, err
		}
		return nil, nil
	}
	zipPath := filepath.Join(root, "video.zip")
	webmPath := filepath.Join(root, "video.webm")
	res, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: zipPath, WebMPath: webmPath, FFmpegPath: "/fake/ffmpeg.exe", FPS: 30})
	if err != nil {
		t.Fatalf("ExportScreencast WebM: %v", err)
	}
	if gotName != "/fake/ffmpeg.exe" || !containsString(gotArgs, "-framerate") || !containsString(gotArgs, "30") ||
		!containsString(gotArgs, "libvpx-vp9") || !containsArgSuffix(gotArgs, "frame-%06d.png") {
		t.Fatalf("ffmpeg 调用参数异常：name=%q args=%v", gotName, gotArgs)
	}
	if res.WebM == nil || res.WebM.Path != webmPath || res.WebM.Size != int64(len("FAKE-WEBM")) || res.WebM.Artifact.Kind != core.ArtifactVideo {
		t.Fatalf("WebM 结果异常：%+v", res.WebM)
	}
	if string(m6ReadFile(t, webmPath)) != "FAKE-WEBM" {
		t.Fatal("WebM 文件内容不符")
	}
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatalf("帧序列 zip 未生成：%v", err)
	}

	// 编码失败 -> video_failed，错误文本脱敏，不写出目标文件。
	screencastRunFFmpeg = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("boom Authorization: Bearer webm-header-secret"), errors.New("exit status 1")
	}
	webm2 := filepath.Join(root, "fail.webm")
	zip2 := filepath.Join(root, "fail.zip")
	_, err = p.ExportScreencast(ctx, core.ScreencastExportOptions{Path: zip2, WebMPath: webm2, FFmpegPath: "ffmpeg"})
	if !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("ffmpeg 失败应 video_failed：%v", err)
	}
	if strings.Contains(err.Error(), "webm-header-secret") {
		t.Fatalf("编码失败错误泄漏秘密：%v", err)
	}
	if _, statErr := os.Stat(webm2); !os.IsNotExist(statErr) {
		t.Fatalf("编码失败不应写 WebM：%v", statErr)
	}

	// WebM 目标已存在 -> path_not_allowed 且不覆盖。
	existing := filepath.Join(root, "existing.webm")
	if err := os.WriteFile(existing, []byte("ORIGINAL"), 0o600); err != nil {
		t.Fatal(err)
	}
	screencastRunFFmpeg = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		out := args[len(args)-1]
		_ = os.WriteFile(out, []byte("NEW"), 0o600)
		return nil, nil
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{
		Path: filepath.Join(root, "overwrite.zip"), WebMPath: existing, FFmpegPath: "ffmpeg",
	}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("WebM 覆盖应 path_not_allowed：%v", err)
	}
	if string(m6ReadFile(t, existing)) != "ORIGINAL" {
		t.Fatal("已有 WebM 文件被覆盖")
	}

	// 只读引擎拒绝导出。
	rootRO := normalizeExistingPathTree(t.TempDir())
	pRO, connRO := m6NewM5Page(t, rootRO, core.EngineOptions{ReadOnly: true})
	if err := pRO.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("RO Start: %v", err)
	}
	m6EmitM5(t, connRO, "Page.screencastFrame", m6ScreencastFramePayload(71, frame1, 0))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(connRO.callsBy("Page.screencastFrameAck")) >= 1 }, "ack RO")
	if _, err := pRO.StopScreencast(ctx); err != nil {
		t.Fatalf("RO Stop: %v", err)
	}
	roZip := filepath.Join(rootRO, "ro.zip")
	if _, err := pRO.ExportScreencast(ctx, core.ScreencastExportOptions{Path: roZip}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读导出应 read_only：%v", err)
	}
	if _, err := os.Stat(roZip); !os.IsNotExist(err) {
		t.Fatal("只读导出不应写文件")
	}

	// 零帧导出 -> video_failed。
	rootZ := normalizeExistingPathTree(t.TempDir())
	pZ, _ := m6NewM5Page(t, rootZ, core.EngineOptions{})
	if err := pZ.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("Z Start: %v", err)
	}
	if _, err := pZ.StopScreencast(ctx); err != nil {
		t.Fatalf("Z Stop: %v", err)
	}
	if _, err := pZ.ExportScreencast(ctx, core.ScreencastExportOptions{Path: filepath.Join(rootZ, "zero.zip")}); !core.IsCode(err, core.CodeVideoFailed) {
		t.Fatalf("零帧导出应 video_failed：%v", err)
	}
}

func TestScreencastWebMPrecheckBlocksFFmpegExecution(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	outsideRoot := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewM5Page(t, root, core.EngineOptions{})
	if err := p.StartScreencast(ctx, core.ScreencastOptions{}); err != nil {
		t.Fatalf("StartScreencast: %v", err)
	}
	frame1 := m6TestPNG(t, 4, 4, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	m6EmitM5(t, conn, "Page.screencastFrame", m6ScreencastFramePayload(81, frame1, 0))
	m6WaitUntil(t, 3*time.Second, func() bool { return len(conn.callsBy("Page.screencastFrameAck")) >= 1 }, "ack")
	if _, err := p.StopScreencast(ctx); err != nil {
		t.Fatalf("StopScreencast: %v", err)
	}

	oldRun := screencastRunFFmpeg
	t.Cleanup(func() { screencastRunFFmpeg = oldRun })
	called := 0
	screencastRunFFmpeg = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		called++
		return nil, nil
	}

	// 1. WebM 路径越界：必须在执行 ffmpeg 之前拒绝。
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{
		Path:       filepath.Join(root, "ok1.zip"),
		WebMPath:   filepath.Join(outsideRoot, "escape.webm"),
		FFmpegPath: "ffmpeg",
	}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("越界 WebM 应 path_not_allowed：%v", err)
	}
	// 2. Zip 路径越界：必须在执行 ffmpeg 之前拒绝。
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{
		Path:       filepath.Join(outsideRoot, "escape.zip"),
		WebMPath:   filepath.Join(root, "ok2.webm"),
		FFmpegPath: "ffmpeg",
	}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("越界 Zip 应 path_not_allowed：%v", err)
	}
	// 3. 目标 WebM 已存在：必须在执行 ffmpeg 之前拒绝。
	existing := filepath.Join(root, "already.webm")
	if err := os.WriteFile(existing, []byte("KEEP"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ExportScreencast(ctx, core.ScreencastExportOptions{
		Path:       filepath.Join(root, "ok3.zip"),
		WebMPath:   existing,
		FFmpegPath: "ffmpeg",
	}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("已有 WebM 应 path_not_allowed：%v", err)
	}
	if called != 0 {
		t.Fatalf("预检拒绝时绝不应启动外部 ffmpeg，实际调用 %d 次", called)
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func containsArgSuffix(list []string, suffix string) bool {
	for _, s := range list {
		if strings.HasSuffix(strings.ReplaceAll(s, "\\", "/"), suffix) {
			return true
		}
	}
	return false
}
