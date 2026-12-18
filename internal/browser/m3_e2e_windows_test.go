//go:build windows

package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

func m3RegressionFindAudit(t *testing.T, rec *pwcore.Recorder, action pwcore.LocalFileAction, result pwcore.AuditResult) pwcore.AuditEvent {
	t.Helper()
	audits := rec.Audits()
	for i := len(audits) - 1; i >= 0; i-- {
		if audits[i].Action == string(action) && audits[i].Result == result {
			return audits[i]
		}
	}
	t.Fatalf("未找到审计 action=%s result=%s；已有：%+v", action, result, audits)
	return pwcore.AuditEvent{}
}

func m3RegressionAssertAudit(t *testing.T, ev pwcore.AuditEvent, action pwcore.LocalFileAction, result pwcore.AuditResult, wantErr pwcore.Code, pageID string) {
	t.Helper()
	if ev.Action != string(action) || ev.Result != result || ev.ErrorCode != wantErr {
		t.Fatalf("审计核心字段异常：%+v，期望 action=%s result=%s error=%q", ev, action, result, wantErr)
	}
	if ev.TargetID == "" || ev.PageID != pageID || ev.FrameID == "" || ev.Timestamp.IsZero() || ev.Duration < 0 {
		t.Fatalf("审计归因/耗时字段异常：%+v（pageID=%s）", ev, pageID)
	}
}

// TestM3E2ERegression 是 SPEC-047 的 M3 汇合回归：在一次真实 Chromium 109 会话中
// 顺序验证上传、流式下载、PDF、截图、统一审计、敏感日志脱敏、失败产物清理与用户产物保留。
func TestM3E2ERegression(t *testing.T) {
	srv := fixtureServer(t)
	dlSrv := m3DownloadFixtureServer(t)
	requireChromium109(t)

	baseDir := normalizeExistingPathTreeBrowser(t.TempDir())
	uploadRoot := filepath.Join(baseDir, "uploads")
	exportRoot := filepath.Join(baseDir, "exports")
	failRoot := filepath.Join(baseDir, "failures")
	for _, dir := range []string{uploadRoot, exportRoot, failRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	uploadSecret := "UPLOAD-CONTENT-SECRET-047"
	uploadFile := writeM3UploadFixture(t, uploadRoot, "m3-secret.txt", uploadSecret)
	oldDayName := time.Now().AddDate(0, 0, -10).Format("20060102")
	oldFailure := filepath.Join(failRoot, oldDayName, "old-case")
	if err := os.MkdirAll(oldFailure, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldFailure, "artifacts.json"), []byte(`{"old":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{uploadRoot, exportRoot}
	cfg.ArtifactsDir = failRoot
	cfg.ArtifactsRetentionDays = 3
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := m.CoreEngine(ctx, cfg); err != nil {
		t.Fatalf("CoreEngine 启动失败：%v", err)
	}

	base := &managerTransport{mgr: m, baseURL: m.coreBaseURL}
	auditRec := &pwcore.Recorder{}
	opts := coreEngineOptions(cfg)
	opts.Observer = auditRec
	eng := page.NewEngineWithGuardPolicy(opts, base, m.guardSnapshot())
	defer func() {
		_ = eng.Close(context.Background())
		_ = base.Close()
	}()
	if _, err := os.Stat(filepath.Join(failRoot, oldDayName)); !os.IsNotExist(err) {
		t.Fatalf("过期失败产物目录应由启动清理移除：%v", err)
	}

	c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer c.Close(context.Background())
	cp, err := c.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)

	var (
		downloadPath   string
		downloadRecord pwcore.DownloadRecord
		pdfPath        string
		screenshotPath string
	)

	t.Run("upload and audit", func(t *testing.T) {
		if err := p.Goto(ctx, srv.URL+"/multipart.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 multipart.html: %v", err)
		}
		res, err := p.Upload(ctx, p.Locator("#one"), []string{uploadFile}, pwcore.UploadOptions{Timeout: 8 * time.Second})
		if err != nil {
			t.Fatalf("Upload: %v", err)
		}
		if len(res.Snapshots) != 1 || res.Snapshots[0].SourcePath != uploadFile ||
			res.Snapshots[0].FileName != "m3-secret.txt" || len(res.Artifacts) != 1 {
			t.Fatalf("上传结果异常：%+v", res)
		}
		if got := evalValue[string](t, p, "document.getElementById('one').files[0].name"); got != "m3-secret.txt" {
			t.Fatalf("页面读取上传文件名=%q", got)
		}
		if got := evalValue[string](t, p, "(async()=>await document.getElementById('one').files[0].text())()"); got != uploadSecret {
			t.Fatalf("页面读取上传内容=%q", got)
		}
		ev := m3RegressionFindAudit(t, auditRec, pwcore.LocalFileUpload, pwcore.AuditResultAllowed)
		m3RegressionAssertAudit(t, ev, pwcore.LocalFileUpload, pwcore.AuditResultAllowed, "", p.ID())
		if res.FrameID == "" {
			t.Fatal("上传结果缺少 frame 归属")
		}
	})

	t.Run("download events hash whitelist and record", func(t *testing.T) {
		if err := p.Goto(ctx, dlSrv.URL+"/download.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 download.html: %v", err)
		}
		outsideDir := normalizeExistingPathTreeBrowser(t.TempDir())
		if err := p.ConfigureDownload(ctx, pwcore.DownloadOptions{Directory: outsideDir}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
			t.Fatalf("白名单外下载目录应报 path_not_allowed，实际 %v", err)
		}
		if entries, err := os.ReadDir(outsideDir); err != nil || len(entries) != 0 {
			t.Fatalf("白名单外目录不应产生文件：entries=%d err=%v", len(entries), err)
		}
		denied := m3RegressionFindAudit(t, auditRec, pwcore.LocalFileDownload, pwcore.AuditResultDenied)
		m3RegressionAssertAudit(t, denied, pwcore.LocalFileDownload, pwcore.AuditResultDenied, pwcore.CodePathNotAllowed, p.ID())

		var eventsMu sync.Mutex
		var events []pwcore.DownloadEvent
		unsub := p.OnDownload(func(ev pwcore.DownloadEvent) {
			eventsMu.Lock()
			events = append(events, ev)
			eventsMu.Unlock()
		})
		defer unsub()
		if err := p.ConfigureDownload(ctx, pwcore.DownloadOptions{}); err != nil {
			t.Fatalf("ConfigureDownload: %v", err)
		}
		const size = int64(512 << 10)
		if err := p.EvalJS(ctx, "window.__triggerDownload(524288, 'big.bin')", nil); err != nil {
			t.Fatalf("触发流式下载失败：%v", err)
		}
		rec, err := p.WaitForDownload(ctx, pwcore.DownloadWaitOptions{
			FileName: "big.bin", Size: size, Timeout: 30 * time.Second,
		})
		if err != nil {
			t.Fatalf("WaitForDownload: %v", err)
		}
		raw, err := os.ReadFile(rec.Path)
		if err != nil {
			t.Fatalf("独立读取下载文件：%v", err)
		}
		sum := sha256.Sum256(raw)
		if !filepath.IsAbs(rec.Path) || rec.Size != size || int64(len(raw)) != size ||
			rec.SHA256 != hex.EncodeToString(sum[:]) || rec.Artifact.Path != rec.Path ||
			rec.Artifact.Bytes != rec.Size || rec.Artifact.SHA256 != rec.SHA256 {
			t.Fatalf("下载记录与磁盘不一致：rec=%+v diskLen=%d sha=%s", rec, len(raw), hex.EncodeToString(sum[:]))
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			eventsMu.Lock()
			view := append([]pwcore.DownloadEvent(nil), events...)
			eventsMu.Unlock()
			progress, begin, completed := 0, false, false
			for _, ev := range view {
				if ev.ID != rec.ID {
					continue
				}
				switch ev.Phase {
				case pwcore.DownloadPhaseWillBegin:
					begin = true
				case pwcore.DownloadPhaseProgress:
					progress++
				case pwcore.DownloadPhaseCompleted:
					completed = true
				}
			}
			if begin && completed && progress >= 2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("下载未观察到 begin + 多次 progress + completed：%+v", view)
			}
			time.Sleep(20 * time.Millisecond)
		}
		listed := p.Downloads()
		if len(listed) != 1 || listed[0].ID != rec.ID || listed[0].Path != rec.Path || listed[0].SHA256 != rec.SHA256 {
			t.Fatalf("SPEC-039 依赖的 core 下载记录读取异常：%+v", listed)
		}
		ev := m3RegressionFindAudit(t, auditRec, pwcore.LocalFileDownload, pwcore.AuditResultAllowed)
		m3RegressionAssertAudit(t, ev, pwcore.LocalFileDownload, pwcore.AuditResultAllowed, "", p.ID())
		downloadPath = rec.Path
		downloadRecord = rec
	})

	t.Run("pdf and audit", func(t *testing.T) {
		if err := p.Goto(ctx, srv.URL+"/pdf.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 pdf.html: %v", err)
		}
		pdfPath = filepath.Join(exportRoot, "regression.pdf")
		res, err := p.PrintToPDF(ctx, pwcore.PDFOptions{
			Path: pdfPath, PaperWidth: 8.27, PaperHeight: 11.69,
			PageRanges: "1", PrintBackground: true,
		})
		if err != nil {
			t.Fatalf("PrintToPDF: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
			t.Fatalf("PDF 文件无效：err=%v prefix=%q", err, raw[:minIntM3Shot(8, len(raw))])
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 1 {
			t.Fatalf("PDF PageRanges=1 页数=%d", info.PageCount)
		}
		sum := sha256.Sum256(raw)
		if res.Size != int64(len(raw)) || res.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("PDF 结果与磁盘不一致：res=%+v diskLen=%d", res, len(raw))
		}
		ev := m3RegressionFindAudit(t, auditRec, pwcore.LocalFilePDF, pwcore.AuditResultAllowed)
		m3RegressionAssertAudit(t, ev, pwcore.LocalFilePDF, pwcore.AuditResultAllowed, "", p.ID())
		pdfPath = res.Path
	})

	t.Run("screenshot and audit", func(t *testing.T) {
		if err := p.Goto(ctx, srv.URL+"/screenshot.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 screenshot.html: %v", err)
		}
		var state struct {
			DPR float64 `json:"dpr"`
			SW  float64 `json:"sw"`
			SH  float64 `json:"sh"`
		}
		if err := p.EvalJS(ctx, `({dpr:devicePixelRatio,sw:document.documentElement.scrollWidth,sh:document.documentElement.scrollHeight})`, &state); err != nil {
			t.Fatalf("读取截图尺寸状态：%v", err)
		}
		shot, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{FullPage: true, Format: "png"})
		if err != nil {
			t.Fatalf("Screenshot: %v", err)
		}
		m3ShotAssertImage(t, shot, "png", int(state.SW*state.DPR), int(state.SH*state.DPR))
		target := filepath.Join(exportRoot, "regression.png")
		record, err := p.SaveUserArtifact(pwcore.ArtifactScreenshot, target, "", shot)
		if err != nil {
			t.Fatalf("SaveUserArtifact: %v", err)
		}
		disk, err := os.ReadFile(record.Path)
		if err != nil {
			t.Fatalf("读取截图产物：%v", err)
		}
		sum := sha256.Sum256(disk)
		if record.Kind != pwcore.ArtifactScreenshot || record.Path != target || record.Bytes != int64(len(disk)) ||
			record.SHA256 != hex.EncodeToString(sum[:]) || string(disk) != string(shot) {
			t.Fatalf("截图产物与磁盘不一致：rec=%+v diskLen=%d", record, len(disk))
		}
		ev := m3RegressionFindAudit(t, auditRec, pwcore.LocalFileScreenshot, pwcore.AuditResultAllowed)
		m3RegressionAssertAudit(t, ev, pwcore.LocalFileScreenshot, pwcore.AuditResultAllowed, "", p.ID())
		screenshotPath = record.Path
	})

	t.Run("sensitive logs cleanup and user artifact retention", func(t *testing.T) {
		if downloadPath == "" || pdfPath == "" || screenshotPath == "" {
			t.Fatal("前置产物未生成，无法验证保留策略")
		}
		consoleSeen := make(chan struct{}, 1)
		unsub := p.On("console", func(ev pwcore.Event) {
			select {
			case consoleSeen <- struct{}{}:
			default:
			}
		})
		defer unsub()
		secretURL := srv.URL + "/sensitive.html?token=URL-SECRET-047"
		if err := p.Goto(ctx, secretURL, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 sensitive.html: %v", err)
		}
		select {
		case <-consoleSeen:
		case <-time.After(5 * time.Second):
			t.Fatal("未收到 sensitive fixture 的 console 事件")
		}
		_ = ctx
		err := p.Locator("#missing-m3-regression").Wait(ctx, pwcore.StateVisible, pwcore.ActionOptions{Timeout: 80 * time.Millisecond})
		if err == nil {
			t.Fatal("不存在的元素应超时失败以触发失败产物")
		}
		arts, ok := page.ArtifactsFromError(err)
		if !ok || arts == nil || arts.Dir == "" {
			t.Fatalf("失败错误未携带失败产物：%v", err)
		}
		if _, statErr := os.Stat(filepath.Join(arts.Dir, "artifacts.json")); statErr != nil {
			t.Fatalf("新失败产物未落盘：%v", statErr)
		}
		if _, statErr := os.Stat(filepath.Join(failRoot, oldDayName)); !os.IsNotExist(statErr) {
			t.Fatalf("失败产物清理后旧日期目录仍存在：%v", statErr)
		}
		secrets := []string{
			"DOM-PASSWORD-SECRET-047", "DOM-INPUT-SECRET-047", "DOM-TEXTAREA-SECRET-047",
			"CONSOLE-SECRET-047", "URL-SECRET-047", uploadSecret,
		}
		manifest, err := os.ReadFile(filepath.Join(arts.Dir, "artifacts.json"))
		if err != nil {
			t.Fatalf("读取失败产物 manifest：%v", err)
		}
		blobs := []struct {
			name string
			text string
		}{
			{"URL", arts.URL},
			{"DOMExcerpt", arts.DOMExcerpt},
			{"TargetHTML", arts.TargetHTML},
			{"ConsoleTail", strings.Join(arts.ConsoleTail, "\n")},
			{"manifest", string(manifest)},
		}
		for _, secret := range secrets {
			for _, blob := range blobs {
				if strings.Contains(blob.text, secret) {
					t.Fatalf("失败产物 %s 泄漏敏感值 %q：%s", blob.name, secret, blob.text)
				}
			}
		}
		auditsJSON, err := json.Marshal(auditRec.Audits())
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range append(secrets, baseDir) {
			if strings.Contains(string(auditsJSON), secret) {
				t.Fatalf("结构化审计泄漏敏感值 %q：%s", secret, auditsJSON)
			}
		}
		for _, info := range []struct {
			name string
			path string
		}{
			{"上传来源", uploadFile},
			{"下载产物", downloadPath},
			{"PDF 产物", pdfPath},
			{"截图产物", screenshotPath},
		} {
			if _, statErr := os.Stat(info.path); statErr != nil {
				t.Fatalf("失败产物清理删除了用户%s %s：%v", info.name, info.path, statErr)
			}
		}
		raw, err := os.ReadFile(downloadPath)
		if err != nil || int64(len(raw)) != downloadRecord.Size {
			t.Fatalf("下载产物在清理后损坏：err=%v len=%d", err, len(raw))
		}
	})
}
