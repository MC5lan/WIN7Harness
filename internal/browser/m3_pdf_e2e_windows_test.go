//go:build windows

package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

func TestM3E2EPDF(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	artifactsRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	cfg.ArtifactsDir = artifactsRoot
	cfg.ArtifactsRetentionDays = 3

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer c.Close(context.Background())
	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/pdf.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)

	headerToken := "PDF-HEADER-045"
	footerToken := "PDF-FOOTER-045"
	baseOpt := pwcore.PDFOptions{
		PaperWidth: 8.27, PaperHeight: 11.69,
		MarginTop: 0.5, MarginBottom: 0.5, MarginLeft: 0.4, MarginRight: 0.4,
		DisplayHeaderFooter: true,
		HeaderTemplate:      `<div style="font-size:10px;width:100%;text-align:center;">` + headerToken + `</div>`,
		FooterTemplate:      `<div style="font-size:10px;width:100%;text-align:right;">` + footerToken + `</div>`,
	}

	t.Run("full multi-page with options", func(t *testing.T) {
		opt := baseOpt
		opt.Path = filepath.Join(exportRoot, "a4-full.pdf")
		opt.PrintBackground = true
		res, err := p.PrintToPDF(ctx, opt)
		if err != nil {
			t.Fatalf("PrintToPDF: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatalf("独立读取 PDF: %v", err)
		}
		sum := sha256.Sum256(raw)
		wantSHA := hex.EncodeToString(sum[:])
		if !filepath.IsAbs(res.Path) || res.Size != int64(len(raw)) || res.SHA256 != wantSHA {
			t.Fatalf("PDF 结果与磁盘不一致：res=%+v len=%d sha=%s", res, len(raw), wantSHA)
		}
		if res.Artifact.Kind != pwcore.ArtifactPDF || res.Artifact.Path != res.Path ||
			res.Artifact.Bytes != res.Size || res.Artifact.SHA256 != res.SHA256 {
			t.Fatalf("统一产物记录不一致：%+v", res.Artifact)
		}
		if err := res.Validate(); err != nil {
			t.Fatalf("PDFResult.Validate: %v", err)
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 4 {
			t.Fatalf("A4 多页 fixture 总页数=%d，期望 4；text=%q", info.PageCount, info.Text)
		}
		if !pdfSummaryHasOnlyPaperBox(info, 8.27*72, 11.69*72) {
			t.Fatalf("A4 MediaBox=%v，期望约 %.1fx%.1f", info.MediaBoxes, 8.27*72, 11.69*72)
		}
		if !strings.Contains(info.Text, headerToken) || !strings.Contains(info.Text, footerToken) {
			t.Fatalf("页眉/页脚模板文本未出现在 PDF 文本层：text=%q", info.Text)
		}
		if !pdfSummaryHasRedFill(info) {
			t.Fatalf("printBackground=true 时未找到背景红色填充；text=%q streams=%d", info.Text, len(info.Streams))
		}
	})

	t.Run("page ranges", func(t *testing.T) {
		opt := baseOpt
		opt.Path = filepath.Join(exportRoot, "a4-pages-2-3.pdf")
		opt.PageRanges = "2-3"
		opt.PrintBackground = true
		res, err := p.PrintToPDF(ctx, opt)
		if err != nil {
			t.Fatalf("PrintToPDF pageRanges: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatalf("读取 range PDF: %v", err)
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 2 {
			t.Fatalf("页码 2-3 输出页数=%d，期望 2", info.PageCount)
		}
		if !pdfSummaryHasOnlyPaperBox(info, 8.27*72, 11.69*72) {
			t.Fatalf("range PDF MediaBox=%v", info.MediaBoxes)
		}
	})

	t.Run("display header footer disabled", func(t *testing.T) {
		opt := baseOpt
		opt.Path = filepath.Join(exportRoot, "a4-header-disabled.pdf")
		opt.PageRanges = "1"
		opt.DisplayHeaderFooter = false
		res, err := p.PrintToPDF(ctx, opt)
		if err != nil {
			t.Fatalf("PrintToPDF displayHeaderFooter=false: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatalf("读取 no-header PDF: %v", err)
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 1 {
			t.Fatalf("页码 1 输出页数=%d，期望 1", info.PageCount)
		}
		if strings.Contains(info.Text, headerToken) || strings.Contains(info.Text, footerToken) {
			t.Fatalf("displayHeaderFooter=false 时不应渲染非空页眉页脚模板：%q", info.Text)
		}
	})

	t.Run("print background disabled", func(t *testing.T) {
		opt := baseOpt
		opt.Path = filepath.Join(exportRoot, "a4-background-disabled.pdf")
		opt.PageRanges = "1"
		opt.PrintBackground = false
		res, err := p.PrintToPDF(ctx, opt)
		if err != nil {
			t.Fatalf("PrintToPDF printBackground=false: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatalf("读取 no-background PDF: %v", err)
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 1 {
			t.Fatalf("页码 1 输出页数=%d，期望 1", info.PageCount)
		}
		if !strings.Contains(info.Text, "PDF-BACKGROUND-045") {
			t.Fatalf("第 1 页未包含背景标记，无法验证 printBackground=false：%q", info.Text)
		}
		if pdfSummaryHasRedFill(info) {
			t.Fatal("printBackground=false 时不应绘制背景标记的红色填充")
		}
	})

	t.Run("different paper size", func(t *testing.T) {
		opt := pwcore.PDFOptions{
			Path:       filepath.Join(exportRoot, "letter-one.pdf"),
			PaperWidth: 8.5, PaperHeight: 11,
			MarginTop: 0.4, MarginBottom: 0.4, MarginLeft: 0.4, MarginRight: 0.4,
			PageRanges: "1",
		}
		res, err := p.PrintToPDF(ctx, opt)
		if err != nil {
			t.Fatalf("PrintToPDF letter: %v", err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatal(err)
		}
		info := inspectTestPDF(t, raw)
		if info.PageCount != 1 {
			t.Fatalf("页码 1 输出页数=%d，期望 1", info.PageCount)
		}
		if !pdfSummaryHasOnlyPaperBox(info, 8.5*72, 11*72) {
			t.Fatalf("Letter MediaBox=%v，期望约 612x792", info.MediaBoxes)
		}
	})

	t.Run("reject outside and link escape before publishing", func(t *testing.T) {
		outside := normalizeExistingPathTreeBrowser(t.TempDir())
		outsideTarget := filepath.Join(outside, "outside.pdf")
		if _, err := p.PrintToPDF(ctx, pwcore.PDFOptions{Path: outsideTarget}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
			t.Fatalf("白名单外应报 path_not_allowed，实际 %v", err)
		}
		if _, statErr := os.Stat(outsideTarget); !os.IsNotExist(statErr) {
			t.Fatalf("白名单外不应生成文件：%v", statErr)
		}
		for _, mode := range []struct {
			name     string
			junction bool
		}{{"symlink", false}, {"junction", true}} {
			if mode.junction && runtime.GOOS != "windows" {
				continue
			}
			t.Run(mode.name, func(t *testing.T) {
				link := filepath.Join(exportRoot, "escape-"+mode.name)
				createBrowserDirLink(t, link, outside, mode.junction)
				target := filepath.Join(link, "escaped.pdf")
				if _, err := p.PrintToPDF(ctx, pwcore.PDFOptions{Path: target}); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
					t.Fatalf("链接逃逸应报 path_not_allowed，实际 %v", err)
				}
				if _, statErr := os.Stat(filepath.Join(outside, "escaped.pdf")); !os.IsNotExist(statErr) {
					t.Fatalf("链接逃逸不应产生文件：%v", statErr)
				}
			})
		}
	})

	t.Run("readonly rejection has no file side effect", func(t *testing.T) {
		roCfg := cfg
		roCfg.Mode = "readonly"
		roMgr := e2eManager(t)
		roPage, err := roMgr.CorePage(ctx, roCfg)
		if err != nil {
			t.Fatalf("readonly CorePage: %v", err)
		}
		if err := roPage.Goto(ctx, srv.URL+"/pdf.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("readonly Goto: %v", err)
		}
		target := filepath.Join(exportRoot, "readonly.pdf")
		if _, err := roPage.PrintToPDF(ctx, pwcore.PDFOptions{Path: target}); !pwcore.IsCode(err, pwcore.CodeReadOnly) {
			t.Fatalf("只读模式应报 read_only，实际 %v", err)
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("只读拒绝不应产生文件：%v", statErr)
		}
	})
}

func normalizeExistingPathTreeBrowser(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func createBrowserDirLink(t *testing.T, link, target string, junction bool) {
	t.Helper()
	if junction && runtime.GOOS == "windows" {
		out, err := exec.Command("cmd", "/C", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("当前环境无法创建目录联接（%v）：%s", err, strings.TrimSpace(string(out)))
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("当前环境无法创建符号链接（%v）", err)
	}
}
