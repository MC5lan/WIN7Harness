package page

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

const (
	pdfTestTargetID = "d00d004500000045d00d004500000045"
	pdfTestFrameID  = "f0000045"
)

type pdfTestCall struct {
	method string
	params map[string]interface{}
}

type pdfTestConn struct {
	mu       sync.Mutex
	calls    []pdfTestCall
	handlers map[string]func(context.Context, map[string]interface{}, interface{}) error
	closed   bool
}

func (c *pdfTestConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pm, _ := params.(map[string]interface{})
	c.mu.Lock()
	c.calls = append(c.calls, pdfTestCall{method: method, params: pm})
	handler := c.handlers[method]
	c.mu.Unlock()
	if handler == nil {
		return nil
	}
	return handler(ctx, pm, out)
}

func (c *pdfTestConn) Eval(context.Context, string, interface{}) error { return nil }
func (c *pdfTestConn) OnEvent(func(string, json.RawMessage))           {}
func (c *pdfTestConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}
func (c *pdfTestConn) Alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *pdfTestConn) setHandler(method string, fn func(context.Context, map[string]interface{}, interface{}) error) {
	c.mu.Lock()
	if c.handlers == nil {
		c.handlers = map[string]func(context.Context, map[string]interface{}, interface{}) error{}
	}
	c.handlers[method] = fn
	c.mu.Unlock()
}

func (c *pdfTestConn) callsOf(method string) []pdfTestCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []pdfTestCall
	for _, call := range c.calls {
		if call.method == method {
			out = append(out, call)
		}
	}
	return out
}

func (c *pdfTestConn) callMethods() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.calls))
	for i, call := range c.calls {
		out[i] = call.method
	}
	return out
}

func pdfTestSetOut(out interface{}, value map[string]interface{}) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func newPDFTestPage(t *testing.T, readOnly bool, caps core.Capability) (*Page, *pdfTestConn, *core.Recorder, string) {
	t.Helper()
	return newPDFTestPageWith(t, "", readOnly, caps)
}

func newPDFTestPageWith(t *testing.T, artifactsDir string, readOnly bool, caps core.Capability) (*Page, *pdfTestConn, *core.Recorder, string) {
	t.Helper()
	root := normalizeExistingPathTree(t.TempDir())
	rec := &core.Recorder{}
	opts := core.EngineOptions{
		Name:                   "pdf-fake",
		Capabilities:           caps,
		Timeouts:               core.DefaultTimeouts(),
		Observer:               rec,
		AllowedLocalPaths:      []string{root},
		ReadOnly:               readOnly,
		ArtifactsDir:           artifactsDir,
		ArtifactsRetentionDays: 3,
	}
	eng := newProtoEngine(opts, caps)
	conn := &pdfTestConn{handlers: map[string]func(context.Context, map[string]interface{}, interface{}) error{}}
	p := newPage(eng, Target{ID: pdfTestTargetID, Type: "page", URL: "http://example.test/"}, conn, "", false)
	t.Cleanup(func() { p.markClosed("test cleanup") })
	return p, conn, rec, root
}

func installPDFStreamHandlers(conn *pdfTestConn, stream string, chunks []map[string]interface{}) (readCalls *int, closeCalls *int) {
	reads, closes := 0, 0
	conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
		return pdfTestSetOut(out, map[string]interface{}{"stream": stream})
	})
	conn.setHandler("IO.read", func(ctx context.Context, params map[string]interface{}, out interface{}) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		reads++
		if reads > len(chunks) {
			return errors.New("unexpected extra IO.read")
		}
		return pdfTestSetOut(out, chunks[reads-1])
	})
	conn.setHandler("IO.close", func(_ context.Context, _ map[string]interface{}, _ interface{}) error {
		closes++
		return nil
	})
	return &reads, &closes
}

func TestPDFOptionsProtocolPassThroughAndStreaming(t *testing.T) {
	p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)

	payload := []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n")
	parts := [][]byte{payload[:7], payload[7:30], payload[30:]}
	chunks := []map[string]interface{}{
		{"data": base64.StdEncoding.EncodeToString(parts[0]), "base64Encoded": true, "eof": false},
		{"data": string(parts[1]), "base64Encoded": false, "eof": false},
		{"data": base64.StdEncoding.EncodeToString(parts[2]), "base64Encoded": true, "eof": true},
	}
	reads, closes := installPDFStreamHandlers(conn, "stream-045", chunks)

	headerSecret := "HEADER-045-SECRET"
	footerSecret := "FOOTER-045-SECRET"
	opt := core.PDFOptions{
		Path:                filepath.Join("nested", "doc.pdf"),
		FrameID:             pdfTestFrameID,
		PaperWidth:          5.83,
		PaperHeight:         8.27,
		MarginTop:           0.1,
		MarginBottom:        0.2,
		MarginLeft:          0.3,
		MarginRight:         0.4,
		PrintBackground:     true,
		DisplayHeaderFooter: true,
		HeaderTemplate:      "<div>" + headerSecret + "</div>",
		FooterTemplate:      "<div>" + footerSecret + "</div>",
		PageRanges:          "2-3",
	}

	logs := captureLogs(t)
	res, err := p.PrintToPDF(context.Background(), opt)
	if err != nil {
		t.Fatalf("PrintToPDF: %v", err)
	}

	printCalls := conn.callsOf("Page.printToPDF")
	if len(printCalls) != 1 {
		t.Fatalf("Page.printToPDF 调用次数=%d，期望 1", len(printCalls))
	}
	params := printCalls[0].params
	wants := map[string]interface{}{
		"paperWidth":          5.83,
		"paperHeight":         8.27,
		"marginTop":           0.1,
		"marginBottom":        0.2,
		"marginLeft":          0.3,
		"marginRight":         0.4,
		"printBackground":     true,
		"displayHeaderFooter": true,
		"headerTemplate":      "<div>" + headerSecret + "</div>",
		"footerTemplate":      "<div>" + footerSecret + "</div>",
		"pageRanges":          "2-3",
		"transferMode":        "ReturnAsStream",
	}
	for key, want := range wants {
		if got := params[key]; got != want {
			t.Fatalf("Page.printToPDF 参数 %s=%#v，期望 %#v", key, got, want)
		}
	}

	readCalls := conn.callsOf("IO.read")
	if len(readCalls) != len(chunks) || *reads != len(chunks) {
		t.Fatalf("IO.read 调用次数=%d，期望 %d", len(readCalls), len(chunks))
	}
	for _, call := range readCalls {
		if call.params["handle"] != "stream-045" || call.params["size"] != pdfReadChunkSize {
			t.Fatalf("IO.read 参数异常：%+v", call.params)
		}
	}
	closeCalls := conn.callsOf("IO.close")
	if len(closeCalls) != 1 || *closes != 1 {
		t.Fatalf("IO.close 调用次数=%d，期望 1", len(closeCalls))
	}
	if closeCalls[0].params["handle"] != "stream-045" {
		t.Fatalf("IO.close handle=%v", closeCalls[0].params["handle"])
	}
	methods := conn.callMethods()
	wantMethods := []string{"Page.printToPDF", "IO.read", "IO.read", "IO.read", "IO.close"}
	if len(methods) != len(wantMethods) {
		t.Fatalf("调用顺序=%v，期望 %v", methods, wantMethods)
	}
	for i := range wantMethods {
		if methods[i] != wantMethods[i] {
			t.Fatalf("调用顺序=%v，期望 %v", methods, wantMethods)
		}
	}

	target := filepath.Join(root, "nested", "doc.pdf")
	wantPath := canonicalLocalTestPath(t, target)
	if !filepath.IsAbs(res.Path) || !sameLocalTestPath(res.Path, wantPath) {
		t.Fatalf("结果路径=%q，期望规范绝对路径 %q", res.Path, wantPath)
	}
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])
	if res.Size != int64(len(payload)) || res.SHA256 != wantSHA {
		t.Fatalf("结果元数据异常：size=%d sha=%s", res.Size, res.SHA256)
	}
	if res.Artifact.Kind != core.ArtifactPDF || res.Artifact.Path != res.Path ||
		res.Artifact.Bytes != res.Size || res.Artifact.SHA256 != res.SHA256 {
		t.Fatalf("统一产物记录不一致：%+v", res.Artifact)
	}
	if err := res.Validate(); err != nil {
		t.Fatalf("PDFResult.Validate: %v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil || string(raw) != string(payload) {
		t.Fatalf("独立读取落盘 PDF 不一致：len=%d err=%v", len(raw), err)
	}
	entries, err := os.ReadDir(filepath.Dir(res.Path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "doc.pdf" {
		t.Fatalf("输出目录存在多余/临时文件：%+v", entries)
	}

	audits := rec.Audits()
	if len(audits) != 1 {
		t.Fatalf("成功 PDF 审计条数=%d，期望 1：%+v", len(audits), audits)
	}
	a := audits[0]
	if a.Action != string(core.LocalFilePDF) || a.Result != core.AuditResultAllowed || a.ErrorCode != "" ||
		a.TargetID != pdfTestTargetID || a.PageID != pdfTestTargetID || a.FrameID != pdfTestFrameID {
		t.Fatalf("成功审计字段异常：%+v", a)
	}
	if logsContain(logs, headerSecret) || logsContain(logs, footerSecret) {
		t.Fatalf("审计/日志泄漏了页眉页脚模板：%v", *logs)
	}
}

func TestPDFInvalidOptionsRejectedBeforeCDP(t *testing.T) {
	cases := []struct {
		name string
		opt  core.PDFOptions
	}{
		{"empty path", core.PDFOptions{}},
		{"space path", core.PDFOptions{Path: "  "}},
		{"negative paper", core.PDFOptions{Path: "out.pdf", PaperWidth: -1}},
		{"nan paper", core.PDFOptions{Path: "out.pdf", PaperHeight: math.NaN()}},
		{"inf margin", core.PDFOptions{Path: "out.pdf", MarginLeft: math.Inf(1)}},
		{"negative margin", core.PDFOptions{Path: "out.pdf", MarginRight: -0.5}},
		{"nul page ranges", core.PDFOptions{Path: "out.pdf", PageRanges: "1\x00"}},
		{"nul header", core.PDFOptions{Path: "out.pdf", HeaderTemplate: "\x00"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
			res, err := p.PrintToPDF(context.Background(), tc.opt)
			if !core.IsCode(err, core.CodeInvalidPDF) {
				t.Fatalf("错误码=%v，期望 invalid_pdf", err)
			}
			if res != (core.PDFResult{}) {
				t.Fatalf("失败结果应为空：%+v", res)
			}
			if len(conn.calls) != 0 {
				t.Fatalf("无效选项不得触发 CDP：%+v", conn.calls)
			}
			if strings.TrimSpace(tc.opt.Path) != "" {
				if _, statErr := os.Stat(filepath.Join(root, tc.opt.Path)); !os.IsNotExist(statErr) {
					t.Fatalf("无效选项不应创建文件：%v", statErr)
				}
			}
			audits := rec.Audits()
			if len(audits) != 1 {
				t.Fatalf("拒绝审计条数=%d，期望 1", len(audits))
			}
			a := audits[0]
			if a.Action != "pdf" || a.Result != core.AuditResultDenied || a.ErrorCode != core.CodeInvalidPDF ||
				a.TargetID != pdfTestTargetID || a.PageID != pdfTestTargetID || a.FrameID != pdfTestTargetID {
				t.Fatalf("拒绝审计异常：%+v", a)
			}
		})
	}
}

func TestPDFPolicyReadOnlyAndCapabilityRejectedBeforeCDP(t *testing.T) {
	t.Run("outside whitelist", func(t *testing.T) {
		p, conn, rec, _ := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
		outside := filepath.Join(t.TempDir(), "secret.pdf")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: outside, FrameID: pdfTestFrameID})
		if !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("白名单外应报 path_not_allowed，实际 %v", err)
		}
		if res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf("拒绝不应产生结果/CDP：res=%+v calls=%+v", res, conn.calls)
		}
		if _, statErr := os.Stat(outside); !os.IsNotExist(statErr) {
			t.Fatalf("白名单外不应创建文件：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
	})

	t.Run("dotdot escape", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
		outsideDir := t.TempDir()
		escape := filepath.Join(root, "..", filepath.Base(outsideDir), "secret.pdf")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: escape})
		if !core.IsCode(err, core.CodePathNotAllowed) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf(".. 逃逸应预检拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
		}
		if _, statErr := os.Stat(filepath.Join(outsideDir, "secret.pdf")); !os.IsNotExist(statErr) {
			t.Fatalf(".. 逃逸不应写入：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
	})

	for _, mode := range []struct {
		name     string
		junction bool
	}{{"symlink escape", false}, {"junction escape", true}} {
		if mode.junction && runtime.GOOS != "windows" {
			continue
		}
		t.Run(mode.name, func(t *testing.T) {
			p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
			outside := t.TempDir()
			link := filepath.Join(root, "escape-link")
			createDirEscapeLink(t, link, outside, mode.junction)
			target := filepath.Join(link, "escaped.pdf")
			res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
			if !core.IsCode(err, core.CodePathNotAllowed) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
				t.Fatalf("链接逃逸应预检拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
			}
			if _, statErr := os.Stat(filepath.Join(outside, "escaped.pdf")); !os.IsNotExist(statErr) {
				t.Fatalf("链接逃逸不应写入目标：%v", statErr)
			}
			assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
		})
	}

	t.Run("link created during print rejected before mkdir", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
		outside := t.TempDir()
		guard := filepath.Join(root, "guard-race")
		target := filepath.Join(guard, "sub", "out.pdf")
		conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
			createDirEscapeLink(t, guard, outside, true)
			return pdfTestSetOut(out, map[string]interface{}{"stream": "s-path-race"})
		})
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
		if !core.IsCode(err, core.CodePathNotAllowed) || res != (core.PDFResult{}) {
			t.Fatalf("打印期间出现的链接应在建目录前拒绝：res=%+v err=%v", res, err)
		}
		if _, statErr := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(statErr) {
			t.Fatalf("拒绝前不得沿联接在白名单外创建目录：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
	})

	t.Run("existing target not overwritten", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
		target := filepath.Join(root, "existing.pdf")
		writeLocalTestFile(t, target, "user-existing")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
		if !core.IsCode(err, core.CodePathNotAllowed) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf("已存在目标应预检拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
		}
		raw, readErr := os.ReadFile(target)
		if readErr != nil || string(raw) != "user-existing" {
			t.Fatalf("已有用户文件被修改：%q err=%v", raw, readErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
	})

	t.Run("failure artifact directory reserved", func(t *testing.T) {
		root := normalizeExistingPathTree(t.TempDir())
		artifactsDir := filepath.Join(root, "artifacts")
		p, conn, rec, _ := newPDFTestPageWith(t, artifactsDir, false, core.CapabilitiesM2|core.CapabilityPDF)
		// 临时覆盖白名单根，使目标位于白名单内但与失败产物根重叠。
		p.engine.opts.AllowedLocalPaths = []string{root}
		p.engine.localPathOnce = sync.Once{}
		target := filepath.Join(artifactsDir, "20260101", "user.pdf")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
		if !core.IsCode(err, core.CodePathNotAllowed) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf("失败产物目录必须拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("不应在失败产物目录产生产物：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodePathNotAllowed)
	})

	t.Run("readonly", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, true, core.CapabilitiesM2|core.CapabilityPDF)
		target := filepath.Join(root, "out.pdf")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
		if !core.IsCode(err, core.CodeReadOnly) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf("只读模式应拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("只读拒绝不应创建文件：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodeReadOnly)
	})

	t.Run("capability missing", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		target := filepath.Join(root, "out.pdf")
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
		if !core.IsCode(err, core.CodeUnsupported) || res != (core.PDFResult{}) || len(conn.calls) != 0 {
			t.Fatalf("未声明 PDF 能力应拒绝：res=%+v err=%v calls=%d", res, err, len(conn.calls))
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Fatalf("能力缺失拒绝不应创建文件：%v", statErr)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodeUnsupported)
	})

	t.Run("nil page", func(t *testing.T) {
		var nilPage *Page
		if _, err := nilPage.PrintToPDF(context.Background(), core.PDFOptions{Path: "x.pdf"}); !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("nil Page 应返回结构化拒绝，实际 %v", err)
		}
	})
}

func TestPDFStreamFailuresCleanupAndAudit(t *testing.T) {
	type failureCase struct {
		name       string
		setup      func(t *testing.T, conn *pdfTestConn, ctx context.Context, cancel context.CancelFunc)
		useCancel  bool
		wantCode   core.Code
		wantAudit  core.AuditResult
		wantClose  int
		wantMethod int
	}
	validChunk := func(eof bool) map[string]interface{} {
		return map[string]interface{}{
			"data":          base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n")),
			"base64Encoded": true,
			"eof":           eof,
		}
	}
	cases := []failureCase{
		{
			name: "printToPDF error",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(context.Context, map[string]interface{}, interface{}) error {
					return errors.New("protocol print failure")
				})
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantMethod: 1,
		},
		{
			name: "canceled during printToPDF",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, cancel context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(callCtx context.Context, _ map[string]interface{}, _ interface{}) error {
					cancel()
					return callCtx.Err()
				})
			},
			useCancel: true, wantCode: core.CodeCanceled, wantAudit: core.AuditResultFailed, wantClose: 0, wantMethod: 1,
		},
		{
			name: "missing stream",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": ""})
				})
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantMethod: 1,
		},
		{
			name: "read fails after chunks",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-read-fail"})
				})
				n := 0
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					n++
					if n <= 2 {
						return pdfTestSetOut(out, map[string]interface{}{
							"data": base64.StdEncoding.EncodeToString([]byte("%PDF-1.7\nchunk")), "base64Encoded": true, "eof": false,
						})
					}
					return errors.New("simulated read failure")
				})
				conn.setHandler("IO.close", func(context.Context, map[string]interface{}, interface{}) error { return nil })
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "base64 decode failure",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-b64"})
				})
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"data": "!!!not-base64!!!", "base64Encoded": true, "eof": false})
				})
				conn.setHandler("IO.close", func(context.Context, map[string]interface{}, interface{}) error { return nil })
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "close stream failure",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-close-fail"})
				})
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, validChunk(true))
				})
				conn.setHandler("IO.close", func(context.Context, map[string]interface{}, interface{}) error {
					return errors.New("simulated close failure")
				})
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "invalid pdf header",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-header"})
				})
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"data": "not-a-pdf", "base64Encoded": false, "eof": true})
				})
				conn.setHandler("IO.close", func(context.Context, map[string]interface{}, interface{}) error { return nil })
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "empty non-eof chunk",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, _ context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-empty"})
				})
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"data": "", "base64Encoded": false, "eof": false})
				})
				conn.setHandler("IO.close", func(context.Context, map[string]interface{}, interface{}) error { return nil })
			},
			wantCode: core.CodePDFFailed, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "canceled during close",
			setup: func(t *testing.T, conn *pdfTestConn, _ context.Context, cancel context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-cancel-close"})
				})
				conn.setHandler("IO.read", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, validChunk(true))
				})
				conn.setHandler("IO.close", func(closeCtx context.Context, _ map[string]interface{}, _ interface{}) error {
					cancel()
					if err := closeCtx.Err(); err != nil {
						return err
					}
					if _, ok := closeCtx.Deadline(); !ok {
						return errors.New("IO.close 缺少独立超时")
					}
					return nil
				})
			},
			useCancel: true, wantCode: core.CodeCanceled, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
		{
			name: "canceled mid stream",
			setup: func(t *testing.T, conn *pdfTestConn, ctx context.Context, cancel context.CancelFunc) {
				conn.setHandler("Page.printToPDF", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
					return pdfTestSetOut(out, map[string]interface{}{"stream": "s-cancel"})
				})
				n := 0
				conn.setHandler("IO.read", func(callCtx context.Context, _ map[string]interface{}, out interface{}) error {
					if err := callCtx.Err(); err != nil {
						return err
					}
					n++
					if n == 1 {
						cancel()
						return pdfTestSetOut(out, validChunk(false))
					}
					return callCtx.Err()
				})
				conn.setHandler("IO.close", func(closeCtx context.Context, _ map[string]interface{}, _ interface{}) error {
					if closeCtx.Err() != nil {
						return closeCtx.Err()
					}
					return nil
				})
			},
			useCancel: true, wantCode: core.CodeCanceled, wantAudit: core.AuditResultFailed, wantClose: 1, wantMethod: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
			outDir := filepath.Join(root, "out")
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				t.Fatal(err)
			}
			keepPath := filepath.Join(outDir, "keep.txt")
			writeLocalTestFile(t, keepPath, "same-directory-user-file")
			target := filepath.Join(outDir, "out.pdf")

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			tc.setup(t, conn, ctx, cancel)
			res, err := p.PrintToPDF(ctx, core.PDFOptions{Path: target, FrameID: pdfTestFrameID})
			if !core.IsCode(err, tc.wantCode) {
				t.Fatalf("错误码=%v，期望 %s（err=%v）", err, tc.wantCode, err)
			}
			if res != (core.PDFResult{}) {
				t.Fatalf("失败结果应为空：%+v", res)
			}
			if len(conn.callsOf("Page.printToPDF")) != tc.wantMethod {
				t.Fatalf("Page.printToPDF 调用次数=%d，期望 %d", len(conn.callsOf("Page.printToPDF")), tc.wantMethod)
			}
			if got := len(conn.callsOf("IO.close")); got != tc.wantClose {
				t.Fatalf("IO.close 调用次数=%d，期望 %d", got, tc.wantClose)
			}
			if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
				t.Fatalf("失败不应发布最终文件：%v", statErr)
			}
			raw, readErr := os.ReadFile(keepPath)
			if readErr != nil || string(raw) != "same-directory-user-file" {
				t.Fatalf("失败清理不应删除/改动同目录用户文件：%q err=%v", raw, readErr)
			}
			entries, readDirErr := os.ReadDir(outDir)
			if readDirErr != nil {
				t.Fatal(readDirErr)
			}
			if len(entries) != 1 || entries[0].Name() != "keep.txt" {
				names := make([]string, len(entries))
				for i, e := range entries {
					names[i] = e.Name()
				}
				t.Fatalf("失败后遗留临时文件：%v", names)
			}
			audits := rec.Audits()
			if len(audits) != 1 {
				t.Fatalf("失败审计条数=%d，期望 1：%+v", len(audits), audits)
			}
			a := audits[0]
			if a.Action != "pdf" || a.Result != tc.wantAudit || a.ErrorCode != tc.wantCode ||
				a.TargetID != pdfTestTargetID || a.PageID != pdfTestTargetID || a.FrameID != pdfTestFrameID {
				t.Fatalf("失败审计异常：%+v，期望 result=%s code=%s", a, tc.wantAudit, tc.wantCode)
			}
		})
	}

	t.Run("protocol method missing", func(t *testing.T) {
		p, conn, rec, root := newPDFTestPage(t, false, core.CapabilitiesM2|core.CapabilityPDF)
		conn.setHandler("Page.printToPDF", func(context.Context, map[string]interface{}, interface{}) error {
			return errors.New("CDP error (-32601): 'Page.printToPDF' wasn't found")
		})
		res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: filepath.Join(root, "x.pdf")})
		if !core.IsCode(err, core.CodeUnsupported) || res != (core.PDFResult{}) {
			t.Fatalf("协议缺失应映射 unsupported_capability：res=%+v err=%v", res, err)
		}
		assertPDFAudit(t, rec, core.AuditResultDenied, core.CodeUnsupported)
	})
}

func TestPDFUserFileSurvivesFailureArtifactsRetention(t *testing.T) {
	root := normalizeExistingPathTree(t.TempDir())
	artifactsRoot := filepath.Join(root, "artifacts")
	oldDay := filepath.Join(artifactsRoot, time.Now().AddDate(0, 0, -10).Format("20060102"))
	writeLocalTestFile(t, filepath.Join(oldDay, "case", "screenshot.png"), "old-failure")
	recentDay := filepath.Join(artifactsRoot, time.Now().Format("20060102"))
	writeLocalTestFile(t, filepath.Join(recentDay, "case", "screenshot.png"), "recent-failure")

	rec := &core.Recorder{}
	opts := core.EngineOptions{
		Name: "pdf-fake", Capabilities: core.CapabilitiesM2 | core.CapabilityPDF,
		Timeouts: core.DefaultTimeouts(), Observer: rec,
		AllowedLocalPaths: []string{root}, ArtifactsDir: artifactsRoot, ArtifactsRetentionDays: 3,
	}
	eng := newProtoEngine(opts, core.CapabilitiesM2|core.CapabilityPDF)
	conn := &pdfTestConn{handlers: map[string]func(context.Context, map[string]interface{}, interface{}) error{}}
	p := newPage(eng, Target{ID: pdfTestTargetID, Type: "page", URL: "http://example.test/"}, conn, "", false)
	t.Cleanup(func() { p.markClosed("test cleanup") })

	payload := []byte("%PDF-1.7\nuser-pdf\n%%EOF\n")
	installPDFStreamHandlers(conn, "stream-retention", []map[string]interface{}{
		{"data": base64.StdEncoding.EncodeToString(payload), "base64Encoded": true, "eof": true},
	})
	target := filepath.Join(root, "exports", "user.pdf")
	res, err := p.PrintToPDF(context.Background(), core.PDFOptions{Path: target})
	if err != nil {
		t.Fatalf("PrintToPDF: %v", err)
	}
	pruneArtifactDirs(artifactsRoot, 3, time.Now())
	if _, err := os.Stat(oldDay); !os.IsNotExist(err) {
		t.Fatalf("过期失败产物应被清理：%v", err)
	}
	if _, err := os.Stat(recentDay); err != nil {
		t.Fatalf("保留期内失败产物不应被清理：%v", err)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil || string(raw) != string(payload) {
		t.Fatalf("用户 PDF 不应受失败产物保留策略影响：len=%d err=%v", len(raw), err)
	}
}

func assertPDFAudit(t *testing.T, rec *core.Recorder, result core.AuditResult, code core.Code) {
	t.Helper()
	audits := rec.Audits()
	if len(audits) != 1 {
		t.Fatalf("审计条数=%d，期望 1：%+v", len(audits), audits)
	}
	a := audits[0]
	if a.Action != string(core.LocalFilePDF) || a.Result != result || a.ErrorCode != code ||
		a.TargetID != pdfTestTargetID || a.PageID != pdfTestTargetID {
		t.Fatalf("审计异常：%+v，期望 result=%s code=%s", a, result, code)
	}
	if a.FrameID == "" {
		t.Fatalf("审计缺少 frame 归因：%+v", a)
	}
}

func mathNaN() float64   { return 0.0 / zeroFloat() }
func mathInf() float64   { return 1.0 / zeroFloat() }
func zeroFloat() float64 { return 0 }

var _ = strings.TrimSpace
