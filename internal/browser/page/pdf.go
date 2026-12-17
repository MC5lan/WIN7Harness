package page

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

const (
	pdfReadChunkSize = 64 * 1024
	pdfHeaderPrefix  = "%PDF-"
)

var _ core.PDFPrinter = (*Page)(nil)

// PrintToPDF 按参数调用 Page.printToPDF，通过 ReturnAsStream 分块读取并原子落盘。
//
// 路径/只读/能力/选项校验全部发生在 Page.printToPDF 之前；PDF 数据先写入目标
// 同目录的临时文件，校验头部、大小与 SHA256 后再无覆盖发布，失败只清理本次临时文件。
func (p *Page) PrintToPDF(ctx context.Context, opt core.PDFOptions) (res core.PDFResult, err error) {
	start := time.Now()
	defer func() {
		result := core.AuditResultAllowed
		if err != nil {
			result = pdfAuditResult(err)
		}
		p.auditPDF(start, opt.FrameID, result, err)
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		err = core.NewPathNotAllowed(string(core.LocalFilePDF), "浏览器页面未初始化")
		return res, err
	}
	if err = p.checkOpen("pdf"); err != nil {
		return res, err
	}
	if err = ctx.Err(); err != nil {
		err = core.NewCanceled("pdf", "", err)
		return res, err
	}
	norm, normErr := opt.Normalize()
	if normErr != nil {
		err = core.NewInvalidPDF("pdf", normErr.Error())
		return res, err
	}
	if err = p.requireCapability("pdf", "PDF 打印", core.CapabilityPDF); err != nil {
		return res, err
	}
	if p.conn == nil {
		err = core.NewPDFFailed("pdf", "浏览器页面连接未初始化", nil)
		return res, err
	}

	// 路径策略含只读、白名单、链接/目录联接逃逸与失败产物保留目录检查。
	// 必须在 Page.printToPDF 之前执行，拒绝时不得产生浏览器或文件副作用。
	canonical, err := p.localPathDecision(core.LocalFilePDF, core.LocalFileWrite, norm.Path)
	if err != nil {
		return res, err
	}
	if err = ensurePDFTargetAvailable(canonical); err != nil {
		return res, err
	}

	var printRes struct {
		Stream string `json:"stream"`
	}
	if callErr := p.conn.Call(ctx, "Page.printToPDF", pdfPrintParams(norm), &printRes); callErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = core.NewCanceled("pdf", "", ctxErr)
		} else {
			err = pdfPrintCallError("Page.printToPDF 调用失败", callErr)
		}
		return res, err
	}
	stream := strings.TrimSpace(printRes.Stream)
	if stream == "" {
		err = core.NewPDFFailed("pdf", "Page.printToPDF 未返回可读取的 PDF 数据流", nil)
		return res, err
	}
	streamClosed := false
	closeStream := func() error {
		if streamClosed {
			return nil
		}
		streamClosed = true
		return closePDFStream(p.conn, stream)
	}
	defer func() {
		if !streamClosed {
			_ = closeStream()
		}
	}()
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = core.NewCanceled("pdf", "", ctxErr)
		return res, err
	}

	// 任何文件系统写入前先复验，创建目录后再复验一次，避免先写后查。
	parent := filepath.Dir(canonical)
	if err = p.recheckPDFOutputPath(norm.Path, canonical); err != nil {
		return res, err
	}
	if mkErr := os.MkdirAll(parent, 0o755); mkErr != nil {
		err = core.NewPDFFailed("pdf", "创建 PDF 输出目录失败", mkErr)
		return res, err
	}
	if err = p.recheckPDFOutputPath(norm.Path, canonical); err != nil {
		return res, err
	}
	if err = ensurePDFTargetAvailable(canonical); err != nil {
		return res, err
	}

	tmp, tmpErr := os.CreateTemp(parent, ".w7h-pdf-*.tmp")
	if tmpErr != nil {
		err = core.NewPDFFailed("pdf", "创建 PDF 临时文件失败", tmpErr)
		return res, err
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmp != nil {
			_ = tmp.Close()
		}
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	var written int64
	for {
		var readRes struct {
			Data          string `json:"data"`
			Base64Encoded bool   `json:"base64Encoded"`
			EOF           bool   `json:"eof"`
		}
		readErr := p.conn.Call(ctx, "IO.read", map[string]interface{}{
			"handle": stream,
			"size":   pdfReadChunkSize,
		}, &readRes)
		if readErr != nil {
			if ctx.Err() != nil {
				err = core.NewCanceled("pdf", "", ctx.Err())
			} else {
				err = core.NewPDFFailed("pdf", "读取 PDF 数据流失败", readErr)
			}
			return res, err
		}
		var chunk []byte
		if readRes.Base64Encoded {
			chunk, readErr = base64.StdEncoding.DecodeString(readRes.Data)
			if readErr != nil {
				err = core.NewPDFFailed("pdf", "PDF 数据流 base64 解码失败", readErr)
				return res, err
			}
		} else if readRes.Data != "" {
			chunk = []byte(readRes.Data)
		}
		if len(chunk) > 0 {
			n, writeErr := tmp.Write(chunk)
			if writeErr != nil {
				err = core.NewPDFFailed("pdf", "写入 PDF 临时文件失败", writeErr)
				return res, err
			}
			if n != len(chunk) {
				err = core.NewPDFFailed("pdf", "写入 PDF 临时文件不完整", errors.New("short write"))
				return res, err
			}
			_, _ = hasher.Write(chunk)
			written += int64(n)
		}
		if readRes.EOF {
			break
		}
		if len(chunk) == 0 {
			err = core.NewPDFFailed("pdf", "PDF 数据流返回空分块但尚未结束", nil)
			return res, err
		}
	}

	if closeErr := closeStream(); closeErr != nil {
		err = core.NewPDFFailed("pdf", "关闭 PDF 数据流失败", closeErr)
		return res, err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = core.NewCanceled("pdf", "", ctxErr)
		return res, err
	}
	if written < int64(len(pdfHeaderPrefix)) {
		err = core.NewPDFFailed("pdf", "PDF 数据过短，缺少有效文件头", nil)
		return res, err
	}
	var header [len(pdfHeaderPrefix)]byte
	if n, readErr := tmp.ReadAt(header[:], 0); readErr != nil || n != len(header) {
		if readErr == nil {
			readErr = errors.New("short read")
		}
		err = core.NewPDFFailed("pdf", "读取 PDF 临时文件头失败", readErr)
		return res, err
	}
	if string(header[:]) != pdfHeaderPrefix {
		err = core.NewPDFFailed("pdf", "PDF 数据流缺少 %PDF- 文件头", nil)
		return res, err
	}
	if statInfo, statErr := tmp.Stat(); statErr != nil {
		err = core.NewPDFFailed("pdf", "读取 PDF 临时文件元数据失败", statErr)
		return res, err
	} else if statInfo.Size() != written {
		err = core.NewPDFFailed("pdf", "PDF 临时文件字节数与写入量不一致", nil)
		return res, err
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		err = core.NewPDFFailed("pdf", "同步 PDF 临时文件失败", syncErr)
		return res, err
	}
	closeErr := tmp.Close()
	tmp = nil
	if closeErr != nil {
		err = core.NewPDFFailed("pdf", "关闭 PDF 临时文件失败", closeErr)
		return res, err
	}

	digest := hex.EncodeToString(hasher.Sum(nil))
	record, recErr := core.NewFileArtifact(core.ArtifactPDF, canonical, written, digest)
	if recErr != nil {
		err = core.NewPDFFailed("pdf", "构造 PDF 产物记录失败", recErr)
		return res, err
	}
	res = core.PDFResult{
		Path:     canonical,
		Size:     written,
		SHA256:   digest,
		Artifact: record,
	}
	if valErr := res.Validate(); valErr != nil {
		res = core.PDFResult{}
		err = core.NewPDFFailed("pdf", "PDF 结果校验失败", valErr)
		return res, err
	}

	if pubErr := publishPDFTemp(tmpPath, canonical); pubErr != nil {
		res = core.PDFResult{}
		if errors.Is(pubErr, os.ErrExist) {
			err = core.NewPathNotAllowed(string(core.LocalFilePDF), "目标文件已存在，拒绝覆盖")
		} else {
			err = core.NewPDFFailed("pdf", "发布 PDF 文件失败", pubErr)
		}
		return res, err
	}
	return res, nil
}

func pdfPrintParams(opt core.PDFOptions) map[string]interface{} {
	return map[string]interface{}{
		"paperWidth":          opt.PaperWidth,
		"paperHeight":         opt.PaperHeight,
		"marginTop":           opt.MarginTop,
		"marginBottom":        opt.MarginBottom,
		"marginLeft":          opt.MarginLeft,
		"marginRight":         opt.MarginRight,
		"printBackground":     opt.PrintBackground,
		"displayHeaderFooter": opt.DisplayHeaderFooter,
		"headerTemplate":      opt.HeaderTemplate,
		"footerTemplate":      opt.FooterTemplate,
		"pageRanges":          opt.PageRanges,
		"transferMode":        "ReturnAsStream",
	}
}

func (p *Page) recheckPDFOutputPath(rawPath, canonical string) error {
	if p == nil || p.engine == nil {
		return core.NewPathNotAllowed(string(core.LocalFilePDF), "浏览器页面未初始化")
	}
	rechecked, err := p.engine.localPathPolicy().resolve(string(core.LocalFilePDF), rawPath)
	if err != nil {
		return err
	}
	if !sameLocalPath(rechecked, canonical) {
		return core.NewPathNotAllowed(string(core.LocalFilePDF), "PDF 输出路径在写入前发生变化")
	}
	return nil
}

func ensurePDFTargetAvailable(canonical string) error {
	if _, err := os.Lstat(canonical); err == nil {
		return core.NewPathNotAllowed(string(core.LocalFilePDF), "目标文件已存在，拒绝覆盖")
	} else if !os.IsNotExist(err) {
		return core.NewPathNotAllowed(string(core.LocalFilePDF), "输出路径无法访问")
	}
	return nil
}

func closePDFStream(conn Conn, handle string) error {
	if conn == nil || strings.TrimSpace(handle) == "" {
		return nil
	}
	// 清理不能继承调用方 context：取消/超时恰恰是必须可靠关闭流的主要场景。
	closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return conn.Call(closeCtx, "IO.close", map[string]interface{}{"handle": handle}, nil)
}

func pdfPrintCallError(reason string, cause error) error {
	if cause == nil {
		return core.NewPDFFailed("pdf", reason, nil)
	}
	msg := strings.ToLower(cause.Error())
	if strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found") {
		return core.NewUnsupportedChromium109("pdf", "PDF 打印")
	}
	return core.NewPDFFailed("pdf", reason, cause)
}

func pdfAuditResult(err error) core.AuditResult {
	if err == nil {
		return core.AuditResultAllowed
	}
	for _, code := range []core.Code{
		core.CodePathNotAllowed,
		core.CodeReadOnly,
		core.CodeUnsupported,
		core.CodeInvalidPDF,
	} {
		if core.IsCode(err, code) {
			return core.AuditResultDenied
		}
	}
	return core.AuditResultFailed
}

func (p *Page) auditPDF(start time.Time, frameID string, result core.AuditResult, err error) {
	if p == nil || p.engine == nil {
		return
	}
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	p.engine.auditLocalFile(core.LocalFilePDF, start, result, err, targetID, pageID, resolvedFrame)
}
