package selftest

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser"
	bwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	appcore "win7harness/internal/core"
)

// v1.34 浏览器核心 M6 冒烟（SPEC-071 AC-2）。
// 有 Chromium 109 时执行 Trace/视觉回归与录屏/失败自动归档；缺运行时、非 Windows 或 386 返回 skip。

func m6SmokeConfig(tmpDir string) appcore.BrowserConfig {
	cfg := m5SmokeConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{tmpDir}
	cfg.ArtifactsDir = filepath.Join(tmpDir, "failures")
	cfg.ArtifactsRetentionDays = 3
	cfg.Normalize()
	return cfg
}

func m6SmokeReadZip(path string) (map[string][]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		out[f.Name] = b
	}
	return out, nil
}

func m6SmokeWaitJS(ctx context.Context, p *page.Page, expr, want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		ectx, cancel := context.WithTimeout(ctx, 3*time.Second)
		var v interface{}
		err := p.EvalJS(ectx, expr, &v)
		cancel()
		if err == nil {
			last = strings.TrimSpace(fmt.Sprint(v))
			if last == want {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return fmt.Errorf("等待 %s=%s 超时（最后 %q）", expr, want, last)
}

// ST86 浏览器核心 M6 Trace 与视觉回归：Trace 采集/脱敏/zip/查看器 + locator clip baseline/1px diff/审批。
func caseBrowserM6TraceAndVisual(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M6 Trace/视觉回归冒烟"
	}
	tmpDir, err := os.MkdirTemp("", "w7h-m6-smoke-trace-*")
	if err != nil {
		return StatusFail, "创建临时目录失败：" + clipStr(err.Error(), 180), "检查临时目录权限"
	}
	defer os.RemoveAll(tmpDir)
	tmpDir, _ = filepath.Abs(tmpDir)

	mux := http.NewServeMux()
	mux.HandleFunc("/m6/echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/trace", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>st86-trace</title></head><body>
<button id="m6-go" type="button">go</button>
<input id="m6-pw" type="password" value="ST86-PASSWORD-SECRET">
<pre id="m6-out">idle</pre>
<script>
window.__m6State='idle';
document.getElementById('m6-go').addEventListener('click', function(){
  console.log('Authorization: Bearer ST86-CONSOLE-SECRET');
  fetch('/m6/echo?token=ST86-URL-SECRET').then(function(r){return r.text();}).then(function(){
    window.__m6State='done'; document.getElementById('m6-out').textContent='done';
  }).catch(function(){ window.__m6State='error'; });
});
</script></body></html>`))
	})
	mux.HandleFunc("/visual", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>st86-visual</title>
<style>html,body{margin:0;padding:0;width:100%;height:100%;overflow:hidden;background:#f4f6f8}
#m6-target{position:absolute;left:20px;top:20px;width:80px;height:50px;box-sizing:border-box;border:1px solid #cfd8dc;background:#fff}
#m6-mark{position:absolute;left:10px;top:10px;width:20px;height:20px;background:#1e88e5}</style></head><body>
<div id="m6-target"><div id="m6-mark"></div></div>
<script>window.__m6VisualReady=true;window.__m6Shift=function(){document.getElementById('m6-mark').style.left='11px';return 1;};</script>
</body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := m6SmokeConfig(tmpDir)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	eng, err := m5SmokeCoreEngine(ctx, m, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}

	cRaw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M6 Trace Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = cRaw.Close(context.Background()) }()
	cp, err := cRaw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/trace", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M6 Trace 页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	tr, ok := any(p).(bwcore.TraceRecorder)
	if !ok {
		return StatusFail, "Page 未实现 TraceRecorder", "检查 M6 Trace 扩展接口装配"
	}
	if err := tr.StartTrace(ctx, bwcore.TraceOptions{}); err != nil {
		return StatusFail, "StartTrace 失败：" + clipStr(err.Error(), 200), "检查 CapabilityTrace 与页面状态"
	}
	if err := p.Locator("#m6-go").Click(ctx, bwcore.ActionOptions{StepName: "ST86 触发动作"}); err != nil {
		return StatusFail, "点击 trace 按钮失败：" + clipStr(err.Error(), 200), "检查页面加载与 Locator.Click"
	}
	if err := m6SmokeWaitJS(ctx, p, "window.__m6State", "done", 8*time.Second); err != nil {
		return StatusFail, "等待 trace 页面状态失败：" + clipStr(err.Error(), 200), "检查页面脚本与 fetch"
	}
	time.Sleep(150 * time.Millisecond)
	tsum, err := tr.StopTrace(ctx)
	if err != nil {
		return StatusFail, "StopTrace 失败：" + clipStr(err.Error(), 200), "检查 Trace 状态机"
	}
	if tsum.Steps < 1 || tsum.Screenshots < 1 || tsum.DOMSnapshots < 1 {
		return StatusFail, fmt.Sprintf("Trace 摘要缺少步骤/截图/DOM：%+v", tsum), "检查 Locator.perform trace 钩子与截图/DOM 采集"
	}
	tracePath := filepath.Join(tmpDir, "trace.zip")
	if _, err := tr.ExportTrace(ctx, bwcore.TraceExportOptions{Path: tracePath}); err != nil {
		return StatusFail, "ExportTrace 失败：" + clipStr(err.Error(), 200), "检查白名单绝对路径与 Trace zip 校验"
	}
	entries, err := m6SmokeReadZip(tracePath)
	if err != nil {
		return StatusFail, "读取 trace.zip 失败：" + clipStr(err.Error(), 180), "检查 Trace zip 打包"
	}
	var doc bwcore.TraceDocument
	traceJSON, ok := entries["trace.json"]
	if !ok {
		return StatusFail, "trace.zip 缺少 trace.json", "检查 Trace zip 打包"
	}
	if err := json.Unmarshal(traceJSON, &doc); err != nil {
		return StatusFail, "解析 trace.json 失败：" + clipStr(err.Error(), 180), "检查 Trace 文档序列化"
	}
	if err := bwcore.ValidateTraceDocument(traceJSON, doc.Summary); err != nil {
		return StatusFail, "trace.json 校验失败：" + clipStr(err.Error(), 180), "检查 Trace 文档/摘要一致性"
	}
	if len(doc.Steps) < 1 || doc.Steps[0].Screenshot == "" || doc.Steps[0].DOMFile == "" {
		return StatusFail, fmt.Sprintf("Trace 步骤缺少截图/DOM：%+v", doc.Steps), "检查步骤快照采集"
	}
	for _, ref := range []string{doc.Steps[0].Screenshot, doc.Steps[0].DOMFile} {
		if _, ok := entries[ref]; !ok {
			return StatusFail, "trace.zip 缺少步骤文件 " + ref, "检查步骤文件写入"
		}
	}
	viewer := string(entries["viewer.html"])
	if !strings.Contains(viewer, "W7H Trace Viewer") || !strings.Contains(viewer, "ST86 触发动作") {
		return StatusFail, "viewer.html 缺少查看器标识或步骤名", "检查 HTML 查看器生成"
	}
	for name, data := range entries {
		if strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}
		for _, secret := range []string{"ST86-PASSWORD-SECRET", "ST86-CONSOLE-SECRET", "ST86-URL-SECRET"} {
			if strings.Contains(string(data), secret) {
				return StatusFail, fmt.Sprintf("trace.zip/%s 泄漏敏感值 %s", name, secret), "检查 Trace 生成时脱敏（URL/console/DOM）"
			}
		}
	}

	// 视觉回归：locator clip + baseline 审批 + 1px 改动检出 + 二次审批更新。
	if err := p.Goto(ctx, srv.URL+"/visual", bwcore.GotoOptions{WaitUntil: bwcore.WaitUntilLoad}); err != nil {
		return StatusFail, "导航视觉回归页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	vr, ok := any(p).(bwcore.VisualRegression)
	if !ok {
		return StatusFail, "Page 未实现 VisualRegression", "检查 M6 视觉回归扩展接口装配"
	}
	cap, err := vr.CaptureLocator(ctx, "#m6-target")
	if err != nil {
		return StatusFail, "CaptureLocator 失败：" + clipStr(err.Error(), 200), "检查 locator clip 截图与 Screenshot"
	}
	if cap.Width <= 0 || cap.Height <= 0 || cap.Clip.Width <= 0 || cap.Clip.Height <= 0 {
		return StatusFail, fmt.Sprintf("CaptureLocator 尺寸异常：%+v", cap), "检查元素矩形与 clip 计算"
	}
	basePath := filepath.Join(tmpDir, "base.png")
	diffPath := filepath.Join(tmpDir, "diff.png")
	if _, err := vr.ApproveBaseline(ctx, bwcore.VisualApproveOptions{Selector: "#m6-target", BaselinePath: basePath, Approver: "st86"}); err != nil {
		return StatusFail, "ApproveBaseline 创建失败：" + clipStr(err.Error(), 200), "检查 baseline 白名单写入与审批流程"
	}
	match, err := vr.CompareVisual(ctx, bwcore.VisualCompareOptions{Selector: "#m6-target", BaselinePath: basePath})
	if err != nil || !match.Matched || match.DiffPixels != 0 {
		return StatusFail, fmt.Sprintf("baseline 初始比较应匹配：res=%+v err=%v", match, err), "检查 PNG 像素 diff 精确匹配"
	}
	var shifted int
	if err := p.EvalJS(ctx, "window.__m6Shift()", &shifted); err != nil || shifted != 1 {
		return StatusFail, fmt.Sprintf("移动内部标记失败：%d err=%v", shifted, err), "检查视觉回归页面脚本"
	}
	mis, err := vr.CompareVisual(ctx, bwcore.VisualCompareOptions{Selector: "#m6-target", BaselinePath: basePath, DiffPath: diffPath})
	if err != nil {
		return StatusFail, "1px 改动比较失败：" + clipStr(err.Error(), 200), "检查 CompareVisual/差分图写入"
	}
	if mis.Matched || mis.DiffPixels <= 0 || !mis.DiffWritten {
		return StatusFail, fmt.Sprintf("1px 改动未检出或未写差分图：%+v", mis), "检查像素 diff 与 DiffPath 写入"
	}
	if st, err := os.Stat(diffPath); err != nil || st.Size() == 0 {
		return StatusFail, "差分图文件缺失：" + clipStr(fmt.Sprint(err), 180), "检查差分 PNG 落盘"
	}
	upd, err := vr.ApproveBaseline(ctx, bwcore.VisualApproveOptions{Selector: "#m6-target", BaselinePath: basePath, Approver: "st86"})
	if err != nil || !upd.Replaced {
		return StatusFail, fmt.Sprintf("审批更新 baseline 失败：res=%+v err=%v", upd, err), "检查 baseline 原子替换与 PreviousSHA256"
	}
	after, err := vr.CompareVisual(ctx, bwcore.VisualCompareOptions{Selector: "#m6-target", BaselinePath: basePath})
	if err != nil || !after.Matched {
		return StatusFail, fmt.Sprintf("审批更新后应重新匹配：res=%+v err=%v", after, err), "检查 baseline 更新内容"
	}
	return StatusPass, fmt.Sprintf("Trace %d 步骤/脱敏/zip/查看器生效；locator clip %dx%d、1px diff=%d 像素并完成审批更新",
		tsum.Steps, cap.Width, cap.Height, mis.DiffPixels), ""
}

// ST87 浏览器核心 M6 录屏与失败自动归档：活动 Trace/HAR/Screencast 下失败自动产出 screenshot+trace+har+video。
func caseBrowserM6ScreencastAndFailureArchive(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M6 录屏与失败自动归档冒烟"
	}
	tmpDir, err := os.MkdirTemp("", "w7h-m6-smoke-fail-*")
	if err != nil {
		return StatusFail, "创建临时目录失败：" + clipStr(err.Error(), 180), "检查临时目录权限"
	}
	defer os.RemoveAll(tmpDir)
	tmpDir, _ = filepath.Abs(tmpDir)

	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/anim", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>st87-anim</title>
<style>html,body{margin:0;padding:0;width:100%;height:100%;overflow:hidden;background:#0b1020}
#box{position:absolute;left:20px;top:40px;width:80px;height:50px;background:#ff5252;will-change:transform}</style></head><body>
<div id="box"></div>
<script>
window.__frames=0;
(function(){var el=document.getElementById('box');function tick(ts){var t=ts||0;var p=(t%1000)/1000;
el.style.transform='translate('+Math.round(p*200)+'px,'+Math.round(p*80)+'px)';
el.style.backgroundColor='rgb('+Math.round(80+p*160)+','+Math.round(82+(1-p)*110)+',120)';
window.__frames++;requestAnimationFrame(tick);}requestAnimationFrame(tick);})();
</script></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := m6SmokeConfig(tmpDir)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	eng, err := m5SmokeCoreEngine(ctx, m, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	cRaw, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M6 失败归档 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = cRaw.Close(context.Background()) }()
	cp, err := cRaw.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/anim", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M6 录屏页失败：" + clipStr(err.Error(), 200), "检查本地回环服务与导航"
	}
	p := cp.(*page.Page)
	tr, ok := any(p).(bwcore.TraceRecorder)
	if !ok {
		return StatusFail, "Page 未实现 TraceRecorder", "检查 M6 Trace 扩展接口装配"
	}
	har, ok := any(p).(bwcore.HARRecorder)
	if !ok {
		return StatusFail, "Page 未实现 HARRecorder", "检查 M4 HAR 扩展接口装配"
	}
	sc, ok := any(p).(bwcore.ScreencastRecorder)
	if !ok {
		return StatusFail, "Page 未实现 ScreencastRecorder", "检查 M6 Screencast 扩展接口装配"
	}
	if err := tr.StartTrace(ctx, bwcore.TraceOptions{}); err != nil {
		return StatusFail, "StartTrace 失败：" + clipStr(err.Error(), 200), "检查 CapabilityTrace 与页面状态"
	}
	if err := har.StartHAR(ctx, bwcore.HAROptions{SkipBodies: true}); err != nil {
		return StatusFail, "StartHAR 失败：" + clipStr(err.Error(), 200), "检查 CapabilityHAR 与页面状态"
	}
	if err := sc.StartScreencast(ctx, bwcore.ScreencastOptions{MaxFrames: 60, MaxBytes: 32 << 20}); err != nil {
		return StatusFail, "StartScreencast 失败：" + clipStr(err.Error(), 200), "检查 CapabilityVideo 与 Page.startScreencast"
	}
	if err := m6SmokeWaitJS(ctx, p, "window.__frames > 3 ? 'yes' : 'no'", "yes", 8*time.Second); err != nil {
		return StatusFail, "等待动画帧失败：" + clipStr(err.Error(), 160), "检查录屏 fixture 动画脚本"
	}
	time.Sleep(450 * time.Millisecond)
	err = p.Locator("#m6-missing-element").Click(ctx, bwcore.ActionOptions{Timeout: 150 * time.Millisecond, StepName: "ST87 失败"})
	if err == nil {
		return StatusFail, "不存在的元素点击应超时失败", "检查 Locator 超时与失败归档触发条件"
	}
	arts, ok := page.ArtifactsFromError(err)
	if !ok || arts == nil {
		return StatusFail, "失败错误未携带失败产物", "检查 withFailureArtifacts 与 ArtifactsFromError"
	}
	if arts.TracePath == "" || arts.HARPath == "" || arts.VideoPath == "" || arts.TraceError != "" || arts.HARError != "" || arts.VideoError != "" {
		return StatusFail, fmt.Sprintf("失败自动归档字段异常：%+v", arts), "检查活动 Trace/HAR/Screencast 快照与 best-effort 归档"
	}
	for _, path := range []string{arts.ScreenshotPath, arts.TracePath, arts.HARPath, arts.VideoPath} {
		if st, serr := os.Stat(path); serr != nil || st.Size() == 0 {
			return StatusFail, fmt.Sprintf("归档文件缺失/为空：%s err=%v", path, serr), "检查失败目录写入与 artifacts.json"
		}
	}
	traceEntries, err := m6SmokeReadZip(arts.TracePath)
	if err != nil {
		return StatusFail, "读取失败归档 trace.zip 失败：" + clipStr(err.Error(), 180), "检查失败目录 trace.zip"
	}
	var doc bwcore.TraceDocument
	if err := json.Unmarshal(traceEntries["trace.json"], &doc); err != nil {
		return StatusFail, "解析失败归档 trace.json 失败：" + clipStr(err.Error(), 180), "检查 Trace 快照序列化"
	}
	if err := doc.Validate(); err != nil {
		return StatusFail, "失败归档 trace 校验失败：" + clipStr(err.Error(), 180), "检查活动 Trace 快照"
	}
	if len(doc.Steps) < 1 || doc.Steps[len(doc.Steps)-1].ErrorCode != bwcore.CodeTimeout {
		return StatusFail, fmt.Sprintf("失败归档 trace 缺少超时失败步骤：%+v", doc.Steps), "检查失败动作 trace 步骤与错误码"
	}
	harData, rerr := os.ReadFile(arts.HARPath)
	if rerr != nil {
		return StatusFail, "读取失败归档 har.har 失败：" + clipStr(rerr.Error(), 180), "检查失败目录 har.har"
	}
	var harDoc bwcore.HAR
	if err := json.Unmarshal(harData, &harDoc); err != nil {
		return StatusFail, "解析失败归档 HAR 失败：" + clipStr(err.Error(), 180), "检查 HAR 快照序列化"
	}
	if err := bwcore.ValidateHAR(harData, bwcore.HARSummary{Entries: len(harDoc.Log.Entries), Pages: len(harDoc.Log.Pages)}); err != nil {
		return StatusFail, "失败归档 HAR 校验失败：" + clipStr(err.Error(), 180), "检查活动 HAR 非停止快照"
	}
	videoEntries, err := m6SmokeReadZip(arts.VideoPath)
	if err != nil {
		return StatusFail, "读取失败归档 video.zip 失败：" + clipStr(err.Error(), 180), "检查失败目录 video.zip"
	}
	var vidx bwcore.ScreencastIndex
	if err := json.Unmarshal(videoEntries["index.json"], &vidx); err != nil {
		return StatusFail, "解析失败归档 video index.json 失败：" + clipStr(err.Error(), 180), "检查 Screencast 快照索引"
	}
	if err := vidx.Validate(); err != nil || len(vidx.Frames) < 1 {
		return StatusFail, fmt.Sprintf("失败归档 video 快照异常：idx=%+v err=%v", vidx, err), "检查活动录屏帧快照"
	}
	if _, ok := videoEntries[vidx.Frames[0].File]; !ok {
		return StatusFail, "失败归档 video.zip 缺少帧文件 " + vidx.Frames[0].File, "检查帧序列写入"
	}
	return StatusPass, fmt.Sprintf("活动 Trace/HAR/Screencast 下失败自动归档齐全（trace %d 步、HAR %d 条、video %d 帧）",
		len(doc.Steps), len(harDoc.Log.Entries), len(vidx.Frames)), ""
}
