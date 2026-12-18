package page

import (
	"context"
	"encoding/base64"
	"math"
	"strings"

	"win7harness/internal/browser/core"
)

const screenshotOp = "screenshot"

type screenshotPlan struct {
	format   string
	quality  int
	fullPage bool
	clip     *core.Clip
	scale    float64
	enhanced bool // 需要 CapabilityScreenshot；默认视口截图不置位
}

type screenshotLayoutRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type screenshotLayoutMetrics struct {
	CSSContentSize *screenshotLayoutRect `json:"cssContentSize"`
	ContentSize    *screenshotLayoutRect `json:"contentSize"`
}

// Screenshot 截取当前视口、全页或 clip 区域。
//
// 默认调用保持 SPEC-027 的当前视口 PNG 语义（captureBeyondViewport=false、无 clip）；
// FullPage/Clip/缩放等 M3 增强能力需要引擎声明 CapabilityScreenshot。
// Clip 的 X/Y/Width/Height 使用页面文档坐标（CSS 像素）；从 getBoundingClientRect()
// 等视口坐标构造时需加上 window.scrollX/scrollY。Clip 非空时由 Clip.Scale 控制裁剪
// 缩放（0 默认 1）；顶层 Scale 仅用于全页缩放（0 或 1 表示默认 1）。
func (p *Page) Screenshot(ctx context.Context, opt core.ScreenshotOptions) ([]byte, error) {
	if err := p.checkOpen(screenshotOp); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, core.NewCanceled(screenshotOp, "", ctxErr)
	}
	plan, err := normalizeScreenshotPlan(opt)
	if err != nil {
		return nil, core.NewInvalidScreenshot(screenshotOp, err.Error())
	}
	if plan.enhanced {
		if err := p.requireCapability(screenshotOp, "M3 截图增强（全页 / clip / 缩放）", core.CapabilityScreenshot); err != nil {
			return nil, err
		}
	}
	if p.conn == nil {
		return nil, core.NewScreenshotFailed(screenshotOp, "浏览器页面连接未初始化", nil)
	}

	params := map[string]interface{}{
		"format":                plan.format,
		"captureBeyondViewport": false,
	}
	if plan.format == "jpeg" && plan.quality > 0 {
		params["quality"] = plan.quality
	}

	switch {
	case plan.fullPage:
		width, height, sizeErr := p.screenshotFullPageSize(ctx)
		if sizeErr != nil {
			return nil, sizeErr
		}
		params["captureBeyondViewport"] = true
		params["clip"] = screenshotClipParams(0, 0, width, height, plan.scale)
	case plan.clip != nil:
		params["captureBeyondViewport"] = true
		params["clip"] = screenshotClipParams(plan.clip.X, plan.clip.Y, plan.clip.Width, plan.clip.Height, plan.clip.Scale)
	}

	var res struct {
		Data string `json:"data"`
	}
	if callErr := p.conn.Call(ctx, "Page.captureScreenshot", params, &res); callErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.NewCanceled(screenshotOp, "", ctxErr)
		}
		return nil, screenshotCallError("Page.captureScreenshot", callErr)
	}
	data, decodeErr := base64.StdEncoding.DecodeString(res.Data)
	if decodeErr != nil {
		return nil, core.NewScreenshotFailed(screenshotOp, "截图数据 base64 解码失败", decodeErr)
	}
	if len(data) == 0 {
		return nil, core.NewScreenshotFailed(screenshotOp, "Page.captureScreenshot 返回空图像", nil)
	}
	return data, nil
}

func normalizeScreenshotPlan(opt core.ScreenshotOptions) (screenshotPlan, error) {
	format := "png"
	if raw := strings.TrimSpace(opt.Format); raw != "" {
		format = strings.ToLower(raw)
	}
	if format != "png" && format != "jpeg" {
		return screenshotPlan{}, &screenshotOptionError{"Format 必须是 png 或 jpeg"}
	}
	if opt.Quality < 0 || opt.Quality > 100 {
		return screenshotPlan{}, &screenshotOptionError{"Quality 必须在 0..100 之间（0 表示浏览器默认）"}
	}
	if opt.FullPage && opt.Clip != nil {
		return screenshotPlan{}, &screenshotOptionError{"FullPage 与 Clip 不能同时设置"}
	}

	scale := opt.Scale
	if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 {
		return screenshotPlan{}, &screenshotOptionError{"Scale 必须为有限且非负的数值（0 或 1 表示默认 1）"}
	}
	if scale == 0 {
		scale = 1
	}

	plan := screenshotPlan{
		format:   format,
		fullPage: opt.FullPage,
		scale:    1,
	}
	if format == "jpeg" && opt.Quality > 0 {
		plan.quality = opt.Quality
	}
	if opt.FullPage {
		plan.scale = scale
		plan.enhanced = true
	} else if opt.Clip == nil && scale != 1 {
		return screenshotPlan{}, &screenshotOptionError{"Scale 仅用于全页截图；非全页/无 Clip 的视口缩放不支持，元素裁剪缩放请使用 Clip.Scale"}
	}

	if opt.Clip != nil {
		clip := *opt.Clip
		if err := validateScreenshotClip(clip); err != nil {
			return screenshotPlan{}, err
		}
		if clip.Scale == 0 {
			clip.Scale = 1
		}
		if clip.Scale != 1 {
			plan.enhanced = true
		}
		plan.clip = &clip
		plan.enhanced = true
	}
	return plan, nil
}

type screenshotOptionError struct{ reason string }

func (e *screenshotOptionError) Error() string { return e.reason }

func validateScreenshotClip(clip core.Clip) error {
	for _, field := range []struct {
		name  string
		value float64
	}{
		{"Clip.X", clip.X},
		{"Clip.Y", clip.Y},
		{"Clip.Width", clip.Width},
		{"Clip.Height", clip.Height},
		{"Clip.Scale", clip.Scale},
	} {
		if math.IsNaN(field.value) || math.IsInf(field.value, 0) {
			return &screenshotOptionError{field.name + " 必须为有限数值"}
		}
		if field.value < 0 {
			return &screenshotOptionError{field.name + " 不能为负数"}
		}
	}
	if clip.Width <= 0 || clip.Height <= 0 {
		return &screenshotOptionError{"Clip.Width 与 Clip.Height 必须大于 0"}
	}
	return nil
}

func screenshotClipParams(x, y, width, height, scale float64) map[string]interface{} {
	return map[string]interface{}{
		"x":      x,
		"y":      y,
		"width":  width,
		"height": height,
		"scale":  scale,
	}
}

func (p *Page) screenshotLayoutMetrics(ctx context.Context) (screenshotLayoutMetrics, error) {
	var metrics screenshotLayoutMetrics
	if err := p.conn.Call(ctx, "Page.getLayoutMetrics", nil, &metrics); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return metrics, core.NewCanceled(screenshotOp, "", ctxErr)
		}
		return metrics, screenshotCallError("Page.getLayoutMetrics", err)
	}
	return metrics, nil
}

func (p *Page) screenshotFullPageSize(ctx context.Context) (float64, float64, error) {
	metrics, err := p.screenshotLayoutMetrics(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, rect := range []*screenshotLayoutRect{metrics.CSSContentSize, metrics.ContentSize} {
		if rect == nil || !validScreenshotSize(rect.Width, rect.Height) {
			continue
		}
		// 与 Playwright/CDP 约定一致：向上取整，保证覆盖完整滚动内容且不丢小数像素区域。
		return math.Ceil(rect.Width), math.Ceil(rect.Height), nil
	}
	return 0, 0, core.NewScreenshotFailed(screenshotOp, "Page.getLayoutMetrics 未返回有效的全页内容尺寸", nil)
}

func validScreenshotSize(width, height float64) bool {
	return !math.IsNaN(width) && !math.IsInf(width, 0) &&
		!math.IsNaN(height) && !math.IsInf(height, 0) && width > 0 && height > 0
}

func screenshotCallError(method string, cause error) error {
	if cause == nil {
		return core.NewScreenshotFailed(screenshotOp, "截图失败", nil)
	}
	msg := strings.ToLower(cause.Error())
	if strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found") {
		return core.NewUnsupportedChromium109(screenshotOp, "截图")
	}
	if method == "" {
		method = "截图"
	}
	return core.NewScreenshotFailed(screenshotOp, method+" 调用失败", cause)
}
