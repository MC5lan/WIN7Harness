package selftest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

// v1.31 浏览器核心 M3 冒烟（SPEC-048 AC-2）。
// 有 Chromium 109 时执行真实截图/PDF 与上传/下载；缺运行时、非 Windows 或 386 返回 skip。

func m3SmokeMkdir() (string, error) {
	return os.MkdirTemp("", "w7h-selftest-m3-*")
}

// ST80 浏览器核心 M3 截图与 PDF：真实 Chromium 109 完成全页截图落盘与单页 PDF 落盘。
func caseBrowserM3ScreenshotPDF(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M3 截图/PDF 冒烟"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>m3-smoke-shot</title><style>html,body{margin:0;padding:0}body{height:1200px;background:#e3f2fd}#mark{position:absolute;top:1000px;left:10px;width:120px;height:80px;background:#1565c0;color:#fff}</style><div id="mark">M3-SMOKE</div>`))
	}))
	defer srv.Close()

	root, err := m3SmokeMkdir()
	if err != nil {
		return StatusFail, "创建 M3 冒烟目录失败：" + clipStr(err.Error(), 200), "检查临时目录权限"
	}
	defer os.RemoveAll(root)

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := appcore.BrowserConfig{
		Enabled: true, Engine: "chromium109", Mode: "interactive",
		AllowedHosts: []string{"127.0.0.1"}, AllowedLocalPaths: []string{root}, IdleTimeoutSec: 30,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	c, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M3 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = c.Close(context.Background()) }()
	cp, err := c.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M3 截图页失败：" + clipStr(err.Error(), 200), "本地回环服务或浏览器导航异常"
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	shot, err := p.Screenshot(ctx, bwcore.ScreenshotOptions{FullPage: true, Format: "png"})
	if err != nil {
		return StatusFail, "全页截图失败：" + clipStr(err.Error(), 200), "检查 Page.captureScreenshot 与全页布局指标"
	}
	if len(shot) < 8 || shot[0] != 0x89 || string(shot[1:4]) != "PNG" {
		return StatusFail, "全页截图不是有效 PNG 文件头", "检查截图返回数据与格式参数"
	}
	shotPath := filepath.Join(root, "smoke.png")
	shotRecord, err := p.SaveUserArtifact(bwcore.ArtifactScreenshot, shotPath, "", shot)
	if err != nil {
		return StatusFail, "截图落盘失败：" + clipStr(err.Error(), 200), "检查白名单、只读模式与输出目录权限"
	}
	diskShot, err := os.ReadFile(shotRecord.Path)
	if err != nil {
		return StatusFail, "读取截图产物失败：" + clipStr(err.Error(), 200), "检查输出文件是否落盘"
	}
	shotSum := sha256.Sum256(diskShot)
	if shotRecord.Bytes != int64(len(shot)) || shotRecord.SHA256 != hex.EncodeToString(shotSum[:]) || len(diskShot) != len(shot) {
		return StatusFail, "截图产物记录与磁盘不一致", "检查 SaveUserArtifact 产物记录"
	}

	pdfPath := filepath.Join(root, "smoke.pdf")
	pdf, err := p.PrintToPDF(ctx, bwcore.PDFOptions{
		Path: pdfPath, PaperWidth: 8.27, PaperHeight: 11.69, PageRanges: "1", PrintBackground: true,
	})
	if err != nil {
		return StatusFail, "PDF 冒烟失败：" + clipStr(err.Error(), 200), "检查 Page.printToPDF、IO 流读取与发布"
	}
	diskPDF, err := os.ReadFile(pdf.Path)
	if err != nil || !strings.HasPrefix(string(diskPDF), "%PDF-") {
		return StatusFail, "PDF 产物缺少有效 %PDF- 文件头", "检查 PDF 数据流与临时文件发布"
	}
	pdfSum := sha256.Sum256(diskPDF)
	if pdf.Size != int64(len(diskPDF)) || pdf.SHA256 != hex.EncodeToString(pdfSum[:]) {
		return StatusFail, "PDF 产物记录与磁盘不一致", "检查统一产物记录与 SHA256 计算"
	}
	return StatusPass, fmt.Sprintf("全页 PNG %d 字节、PDF %d 字节已落盘并校验 SHA256", len(diskShot), len(diskPDF)), ""
}

// ST81 浏览器核心 M3 上传与下载：真实 Chromium 109 完成文件选择上传与受控流式下载。
func caseBrowserM3UploadDownload(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M3 上传/下载冒烟"
	}
	root, err := m3SmokeMkdir()
	if err != nil {
		return StatusFail, "创建 M3 冒烟目录失败：" + clipStr(err.Error(), 200), "检查临时目录权限"
	}
	defer os.RemoveAll(root)
	uploadPath := filepath.Join(root, "smoke-upload.txt")
	if err := os.WriteFile(uploadPath, []byte("m3-selftest-upload"), 0o600); err != nil {
		return StatusFail, "写入上传文件失败：" + clipStr(err.Error(), 200), "检查临时目录可写性"
	}
	downloadDir := filepath.Join(root, "downloads")
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		return StatusFail, "创建下载目录失败：" + clipStr(err.Error(), 200), "检查临时目录可写性"
	}
	const payload = 128 * 1024
	handler := http.NewServeMux()
	handler.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>m3-smoke-upload</title><input id="file" type="file" onchange="document.getElementById('picked').textContent=this.files[0]?this.files[0].name:''"><div id="picked"></div>`))
	})
	handler.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="smoke.bin"`)
		w.Header().Set("Content-Length", fmt.Sprint(payload))
		chunk := make([]byte, 16*1024)
		for i := range chunk {
			chunk[i] = byte('a' + i%26)
		}
		flusher, _ := w.(http.Flusher)
		for remaining := payload; remaining > 0; {
			n := len(chunk)
			if remaining < n {
				n = remaining
			}
			if _, err := w.Write(chunk[:n]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			remaining -= n
		}
	})
	handler.HandleFunc("/download-page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>m3-smoke-download</title><script>window.__start=function(){var a=document.createElement('a');a.href='/download';a.download='smoke.bin';document.body.appendChild(a);a.click();a.remove();};</script>`))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := appcore.BrowserConfig{
		Enabled: true, Engine: "chromium109", Mode: "interactive",
		AllowedHosts: []string{"127.0.0.1"}, AllowedLocalPaths: []string{root}, IdleTimeoutSec: 30,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	c, err := eng.NewContext(ctx, bwcore.ContextOptions{Isolated: true})
	if err != nil {
		return StatusFail, "创建 M3 Context 失败：" + clipStr(err.Error(), 200), "浏览器核心引擎未能创建隔离上下文"
	}
	defer func() { _ = c.Close(context.Background()) }()
	cp, err := c.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/upload", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开 M3 上传页失败：" + clipStr(err.Error(), 200), "本地回环服务或浏览器导航异常"
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return StatusFail, "页面类型不是 core Page 实现", "检查 internal/browser/page 装配"
	}
	if _, err := p.Upload(ctx, p.Locator("#file"), []string{uploadPath}, bwcore.UploadOptions{Timeout: 8 * time.Second}); err != nil {
		return StatusFail, "文件上传冒烟失败：" + clipStr(err.Error(), 200), "检查文件选择器拦截、白名单与 DOM.setFileInputFiles"
	}
	var picked string
	if err := p.EvalJS(ctx, "document.getElementById('picked').textContent", &picked); err != nil || picked != "smoke-upload.txt" {
		return StatusFail, fmt.Sprintf("上传后页面文件名=%q err=%v", picked, err), "检查上传事件后的页面 DOM 回读"
	}

	if err := p.Goto(ctx, srv.URL+"/download-page", bwcore.GotoOptions{WaitUntil: bwcore.WaitUntilLoad}); err != nil {
		return StatusFail, "打开 M3 下载页失败：" + clipStr(err.Error(), 200), "本地回环服务或浏览器导航异常"
	}
	if err := p.ConfigureDownload(ctx, bwcore.DownloadOptions{Directory: downloadDir}); err != nil {
		return StatusFail, "配置受控下载失败：" + clipStr(err.Error(), 200), "检查下载目录白名单与 CDP setDownloadBehavior"
	}
	if err := p.EvalJS(ctx, "window.__start()", nil); err != nil {
		return StatusFail, "触发下载失败：" + clipStr(err.Error(), 200), "检查页面脚本与下载事件接线"
	}
	rec, err := p.WaitForDownload(ctx, bwcore.DownloadWaitOptions{
		FileName: "smoke.bin", Size: payload, Timeout: 20 * time.Second,
	})
	if err != nil {
		return StatusFail, "等待下载完成失败：" + clipStr(err.Error(), 200), "检查下载事件、完成落稳与大小校验"
	}
	disk, err := os.ReadFile(rec.Path)
	if err != nil {
		return StatusFail, "读取下载文件失败：" + clipStr(err.Error(), 200), "检查下载产物路径"
	}
	sum := sha256.Sum256(disk)
	if rec.Size != payload || int64(len(disk)) != payload || rec.SHA256 != hex.EncodeToString(sum[:]) {
		return StatusFail, "下载产物记录与磁盘不一致", "检查下载完成校验与产物记录"
	}
	return StatusPass, fmt.Sprintf("上传文件名回读正确；流式下载 %d 字节并校验 SHA256", len(disk)), ""
}
