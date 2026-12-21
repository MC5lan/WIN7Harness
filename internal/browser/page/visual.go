package page

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
	"win7harness/internal/browser/redact"
)

var _ core.VisualRegression = (*Page)(nil)

const visualCaptureOp = "visual_capture"

type visualScrollOffset struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CaptureLocator 按 locator 定位并 clip 截取元素 PNG（未落盘，SPEC-068）。
func (p *Page) CaptureLocator(ctx context.Context, selector string) (core.LocatorCapture, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.LocatorCapture{}, core.NewVisualFailed(visualCaptureOp, "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen(visualCaptureOp); err != nil {
		return core.LocatorCapture{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.LocatorCapture{}, core.NewCanceled(visualCaptureOp, "", err)
	}
	if err := p.requireCapability(visualCaptureOp, "视觉回归与 locator clip 截图", core.CapabilityVisual); err != nil {
		return core.LocatorCapture{}, err
	}
	if strings.TrimSpace(selector) == "" {
		return core.LocatorCapture{}, core.NewInvalidVisual(visualCaptureOp, "Selector 不能为空")
	}

	var clip core.Clip
	l := &Locator{page: p, raw: selector}
	err := l.perform(ctx, visualCaptureOp, core.ActionOptions{SkipFailureArtifacts: true}, locator.Requirement{}, func(workCtx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		_, _, rect, cerr := route.centerTarget(workCtx, visualCaptureOp, spec, idx, nil)
		if cerr != nil {
			return cerr
		}
		if rect.W <= 0 || rect.H <= 0 || math.IsNaN(rect.W) || math.IsNaN(rect.H) || math.IsInf(rect.W, 0) || math.IsInf(rect.H, 0) {
			return core.NewVisualFailed(visualCaptureOp, "元素宽高必须大于 0", nil)
		}
		tlX, tlY, perr := route.point(workCtx, rect.X, rect.Y)
		if perr != nil {
			return perr
		}
		brX, brY, perr := route.point(workCtx, rect.X+rect.W, rect.Y+rect.H)
		if perr != nil {
			return perr
		}
		var scroll visualScrollOffset
		_ = p.conn.Eval(workCtx, "({x: (window.scrollX || 0), y: (window.scrollY || 0)})", &scroll)
		cw := math.Round(brX - tlX)
		ch := math.Round(brY - tlY)
		if cw <= 0 || ch <= 0 {
			return core.NewVisualFailed(visualCaptureOp, "元素 clip 宽高必须大于 0", nil)
		}
		clip = core.Clip{
			X:      math.Round(tlX + scroll.X),
			Y:      math.Round(tlY + scroll.Y),
			Width:  cw,
			Height: ch,
		}
		return nil
	})
	if err != nil {
		// locator 严格模式/不可见/非法选择器等保留既有结构化错误码。
		return core.LocatorCapture{}, err
	}

	data, err := p.Screenshot(ctx, core.ScreenshotOptions{Format: "png", Clip: &clip})
	if err != nil {
		if core.IsCode(err, core.CodeUnsupported) || core.IsCode(err, core.CodeCanceled) || core.IsCode(err, core.CodeDetached) {
			return core.LocatorCapture{}, err
		}
		return core.LocatorCapture{}, core.NewVisualFailed(visualCaptureOp, "元素 clip 截图失败", err)
	}
	w, h, err := core.VisualPNGSize(data)
	if err != nil {
		return core.LocatorCapture{}, core.NewVisualFailed(visualCaptureOp, "截图 PNG 校验失败", err)
	}
	sum := sha256.Sum256(data)
	capture := core.LocatorCapture{
		Selector: selector,
		Clip:     clip,
		Width:    w,
		Height:   h,
		Bytes:    len(data),
		SHA256:   hex.EncodeToString(sum[:]),
		PNG:      data,
	}
	if err := capture.Validate(); err != nil {
		return core.LocatorCapture{}, core.NewVisualFailed(visualCaptureOp, "截图结果校验失败", err)
	}
	return capture, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p *Page) auditVisual(action core.LocalFileAction, start time.Time, result core.AuditResult, err error, frameID string) {
	if p == nil || p.engine == nil {
		return
	}
	targetID, pageID, frame := p.auditTarget(frameID)
	p.engine.auditLocalFile(action, start, result, err, targetID, pageID, frame)
}

func visualAuditResult(err error) core.AuditResult {
	if err == nil {
		return core.AuditResultAllowed
	}
	for _, code := range []core.Code{core.CodePathNotAllowed, core.CodeReadOnly, core.CodeUnsupported, core.CodeInvalidVisual} {
		if core.IsCode(err, code) {
			return core.AuditResultDenied
		}
	}
	return core.AuditResultFailed
}

// readVisualBaseline 通过已授权的规范路径读取 baseline PNG（大小/普通文件限制）。
func readVisualBaseline(canonical string) ([]byte, error) {
	info, err := os.Stat(canonical)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, core.NewVisualFailed("compare_visual", "baseline 不存在；请先调用 ApproveBaseline 审批创建/更新 baseline", nil)
		}
		return nil, core.NewVisualFailed("compare_visual", "读取 baseline 元数据失败", err)
	}
	if !info.Mode().IsRegular() {
		return nil, core.NewVisualFailed("compare_visual", "baseline 必须是普通文件", nil)
	}
	if info.Size() > core.VisualMaxFileBytes {
		return nil, core.NewVisualFailed("compare_visual", "baseline 超过最大字节数限制", nil)
	}
	data, err := os.ReadFile(canonical)
	if err != nil {
		return nil, core.NewVisualFailed("compare_visual", "读取 baseline 失败", err)
	}
	if _, _, err := core.VisualPNGSize(data); err != nil {
		return nil, core.NewVisualFailed("compare_visual", "baseline 不是有效的 PNG 或超过尺寸上限", err)
	}
	return data, nil
}

// CompareVisual 读取 baseline 并与当前 locator clip 截图做像素比较（SPEC-068）。
func (p *Page) CompareVisual(ctx context.Context, opt core.VisualCompareOptions) (core.VisualResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.VisualResult{}, core.NewVisualFailed("compare_visual", "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen("compare_visual"); err != nil {
		return core.VisualResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.VisualResult{}, core.NewCanceled("compare_visual", "", err)
	}
	if err := p.requireCapability("compare_visual", "视觉回归", core.CapabilityVisual); err != nil {
		return core.VisualResult{}, err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.VisualResult{}, core.NewInvalidVisual("compare_visual", err.Error())
	}

	readStart := time.Now()
	canonical, pathErr := p.localPathDecision(core.LocalFileVisualBaseline, core.LocalFileRead, norm.BaselinePath)
	if pathErr != nil {
		p.auditVisual(core.LocalFileVisualBaseline, readStart, visualAuditResult(pathErr), pathErr, norm.FrameID)
		return core.VisualResult{}, pathErr
	}
	baseline, readErr := readVisualBaseline(canonical)
	p.auditVisual(core.LocalFileVisualBaseline, readStart, visualAuditResult(readErr), readErr, norm.FrameID)
	if readErr != nil {
		return core.VisualResult{}, readErr
	}
	baselineSHA := sha256Hex(baseline)

	capture, err := p.CaptureLocator(ctx, norm.Selector)
	if err != nil {
		return core.VisualResult{}, err
	}
	diff, err := core.CompareVisualPNG(baseline, capture.PNG, norm.Threshold)
	if err != nil {
		return core.VisualResult{}, core.NewVisualFailed("compare_visual", "像素比较失败", err)
	}
	result := core.VisualResult{
		Matched:           diff.Matched,
		DimensionMismatch: diff.DimensionMismatch,
		BaselinePath:      canonical,
		BaselineSHA256:    baselineSHA,
		ActualSHA256:      capture.SHA256,
		Width:             diff.Width,
		Height:            diff.Height,
		BaselineWidth:     diff.BaselineWidth,
		BaselineHeight:    diff.BaselineHeight,
		DiffPixels:        diff.DiffPixels,
		TotalPixels:       diff.TotalPixels,
		DiffRatio:         diff.DiffRatio,
		MaxChannelDiff:    diff.MaxChannelDiff,
		Threshold:         norm.Threshold,
	}
	if !diff.Matched && strings.TrimSpace(norm.DiffPath) != "" {
		record, derr := p.SaveUserArtifact(core.ArtifactDiff, norm.DiffPath, norm.FrameID, diff.DiffPNG)
		if derr != nil {
			return core.VisualResult{}, derr
		}
		result.DiffPath = record.Path
		result.DiffWritten = true
	}
	if err := result.Validate(); err != nil {
		return core.VisualResult{}, core.NewVisualFailed("compare_visual", "视觉比较结果校验失败", err)
	}
	return result, nil
}

// ApproveBaseline 是唯一创建/更新 baseline 的审批入口：重新截取 locator clip 并原子写入（SPEC-068）。
func (p *Page) ApproveBaseline(ctx context.Context, opt core.VisualApproveOptions) (core.BaselineResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.BaselineResult{}, core.NewVisualFailed("approve_baseline", "浏览器页面未初始化", nil)
	}
	if err := p.checkOpen("approve_baseline"); err != nil {
		return core.BaselineResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return core.BaselineResult{}, core.NewCanceled("approve_baseline", "", err)
	}
	if err := p.requireCapability("approve_baseline", "视觉回归与 baseline 审批", core.CapabilityVisual); err != nil {
		return core.BaselineResult{}, err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.BaselineResult{}, core.NewInvalidVisual("approve_baseline", err.Error())
	}

	start := time.Now()
	canonical, pathErr := p.localPathDecision(core.LocalFileVisualBaseline, core.LocalFileWrite, norm.BaselinePath)
	if pathErr != nil {
		p.auditVisual(core.LocalFileVisualBaseline, start, visualAuditResult(pathErr), pathErr, norm.FrameID)
		return core.BaselineResult{}, pathErr
	}
	capture, err := p.CaptureLocator(ctx, norm.Selector)
	if err != nil {
		return core.BaselineResult{}, err
	}

	var (
		replaced bool
		prevSHA  string
	)
	if info, lerr := os.Lstat(canonical); lerr == nil {
		if !info.Mode().IsRegular() {
			rerr := core.NewVisualFailed("approve_baseline", "baseline 目标必须是普通文件", nil)
			p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultDenied, rerr, norm.FrameID)
			return core.BaselineResult{}, rerr
		}
		prevSHA, err = fileSHA256(canonical)
		if err != nil {
			rerr := core.NewVisualFailed("approve_baseline", "读取既有 baseline 摘要失败", err)
			p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
			return core.BaselineResult{}, rerr
		}
		replaced = true
	} else if !os.IsNotExist(lerr) {
		rerr := core.NewVisualFailed("approve_baseline", "检查 baseline 目标失败", lerr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}

	dir := filepath.Dir(canonical)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		rerr := core.NewVisualFailed("approve_baseline", "创建 baseline 目录失败", err)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	rechecked, rerr := p.engine.localPathPolicy().resolve(string(core.LocalFileVisualBaseline), norm.BaselinePath)
	if rerr != nil || !sameLocalPath(rechecked, canonical) {
		if rerr == nil {
			rerr = core.NewPathNotAllowed(string(core.LocalFileVisualBaseline), "baseline 路径在写入前发生变化")
		}
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultDenied, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}

	tmp, terr := os.CreateTemp(dir, ".w7h-baseline-*")
	if terr != nil {
		rerr := core.NewVisualFailed("approve_baseline", "创建 baseline 临时文件失败", terr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	tmpName := tmp.Name()
	cleanup := func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}
	if _, werr := tmp.Write(capture.PNG); werr != nil {
		_ = tmp.Close()
		cleanup()
		rerr := core.NewVisualFailed("approve_baseline", "写入 baseline 临时文件失败", werr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	if cerr := tmp.Close(); cerr != nil {
		cleanup()
		rerr := core.NewVisualFailed("approve_baseline", "关闭 baseline 临时文件失败", cerr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	if rerr := os.Rename(tmpName, canonical); rerr != nil {
		cleanup()
		ferr := core.NewVisualFailed("approve_baseline", "原子更新 baseline 失败", rerr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, ferr, norm.FrameID)
		return core.BaselineResult{}, ferr
	}
	tmpName = ""

	info, statErr := os.Stat(canonical)
	digest := sha256Hex(capture.PNG)
	if statErr == nil {
		if got, herr := fileSHA256(canonical); herr == nil {
			digest = got
		}
	}
	if statErr != nil {
		rerr := core.NewVisualFailed("approve_baseline", "读取新 baseline 元数据失败", statErr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	record, aerr := core.NewFileArtifact(core.ArtifactBaseline, canonical, info.Size(), digest)
	if aerr != nil {
		rerr := core.NewVisualFailed("approve_baseline", "构造 baseline 产物记录失败", aerr)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	result := core.BaselineResult{
		Path:           canonical,
		Size:           info.Size(),
		SHA256:         record.SHA256,
		Width:          capture.Width,
		Height:         capture.Height,
		Replaced:       replaced,
		PreviousSHA256: prevSHA,
		Artifact:       record,
		ApprovedBy:     norm.Approver,
		Note:           norm.Note,
	}
	if err := result.Validate(); err != nil {
		rerr := core.NewVisualFailed("approve_baseline", "baseline 审批结果校验失败", err)
		p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultFailed, rerr, norm.FrameID)
		return core.BaselineResult{}, rerr
	}
	p.auditVisual(core.LocalFileVisualBaseline, start, core.AuditResultAllowed, nil, norm.FrameID)
	return result, nil
}

// visualErrorText 保留给错误包装的脱敏辅助，避免路径/页面内容进入错误文本。
func visualErrorText(err error) string {
	if err == nil {
		return ""
	}
	return truncateUTF8(redact.Text(err.Error()), 500)
}
