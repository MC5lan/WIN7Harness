package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
)

// 视觉回归限制（M6，SPEC-065/068）。
const (
	VisualMaxFileBytes = 32 << 20 // 单张 PNG 文件上限 32 MiB
	VisualMaxDimension = 4096
	VisualMaxPixels    = 4096 * 4096
)

// VisualThreshold 是像素 diff 阈值；默认全 0 表示精确匹配。
type VisualThreshold struct {
	PixelThreshold int     `json:"pixel_threshold,omitempty"`
	MaxDiffPixels  int     `json:"max_diff_pixels,omitempty"`
	MaxDiffRatio   float64 `json:"max_diff_ratio,omitempty"`
}

// Normalize 校验阈值范围。
func (t VisualThreshold) Normalize() (VisualThreshold, error) {
	if t.PixelThreshold < 0 || t.PixelThreshold > 255 {
		return VisualThreshold{}, errors.New("PixelThreshold 必须在 0..255 之间")
	}
	if t.MaxDiffPixels < 0 {
		return VisualThreshold{}, errors.New("MaxDiffPixels 不能为负数")
	}
	if math.IsNaN(t.MaxDiffRatio) || math.IsInf(t.MaxDiffRatio, 0) || t.MaxDiffRatio < 0 || t.MaxDiffRatio > 1 {
		return VisualThreshold{}, errors.New("MaxDiffRatio 必须是 0..1 之间的有限数值")
	}
	return t, nil
}

// Validate 报告阈值是否有效。
func (t VisualThreshold) Validate() error {
	_, err := t.Normalize()
	return err
}

// VisualCompareOptions 是 CompareVisual 的参数。
type VisualCompareOptions struct {
	Selector     string          `json:"selector"`
	BaselinePath string          `json:"baseline_path"`
	DiffPath     string          `json:"diff_path,omitempty"`
	Threshold    VisualThreshold `json:"threshold,omitempty"`
	FrameID      string          `json:"frame_id,omitempty"`
}

// Normalize 校验比较参数。
func (o VisualCompareOptions) Normalize() (VisualCompareOptions, error) {
	if strings.TrimSpace(o.Selector) == "" {
		return VisualCompareOptions{}, errors.New("Selector 不能为空")
	}
	if strings.TrimSpace(o.BaselinePath) == "" || strings.ContainsRune(o.BaselinePath, 0) {
		return VisualCompareOptions{}, errors.New("BaselinePath 不能为空且不能包含空字符")
	}
	if strings.ContainsRune(o.DiffPath, 0) {
		return VisualCompareOptions{}, errors.New("DiffPath 不能包含空字符")
	}
	th, err := o.Threshold.Normalize()
	if err != nil {
		return VisualCompareOptions{}, err
	}
	o.Threshold = th
	return o, nil
}

// Validate 报告参数是否有效。
func (o VisualCompareOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// VisualApproveOptions 是 ApproveBaseline 的审批参数。
type VisualApproveOptions struct {
	Selector     string `json:"selector"`
	BaselinePath string `json:"baseline_path"`
	Approver     string `json:"approver"`
	Note         string `json:"note,omitempty"`
	FrameID      string `json:"frame_id,omitempty"`
}

// Normalize 校验审批参数（Approver 必填，长度受限）。
func (o VisualApproveOptions) Normalize() (VisualApproveOptions, error) {
	if strings.TrimSpace(o.Selector) == "" {
		return VisualApproveOptions{}, errors.New("Selector 不能为空")
	}
	if strings.TrimSpace(o.BaselinePath) == "" || strings.ContainsRune(o.BaselinePath, 0) {
		return VisualApproveOptions{}, errors.New("BaselinePath 不能为空且不能包含空字符")
	}
	o.Approver = strings.TrimSpace(o.Approver)
	if o.Approver == "" {
		return VisualApproveOptions{}, errors.New("Approver 不能为空（baseline 更新需要显式审批）")
	}
	if len([]rune(o.Approver)) > 128 {
		return VisualApproveOptions{}, errors.New("Approver 过长（上限 128 字符）")
	}
	if len([]rune(o.Note)) > 1024 {
		return VisualApproveOptions{}, errors.New("Note 过长（上限 1024 字符）")
	}
	return o, nil
}

// Validate 报告审批参数是否有效。
func (o VisualApproveOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// LocatorCapture 是按 locator clip 截图的未落盘结果。
type LocatorCapture struct {
	Selector string `json:"selector"`
	Clip     Clip   `json:"clip"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Bytes    int    `json:"bytes"`
	SHA256   string `json:"sha256"`
	PNG      []byte `json:"-"`
}

// Validate 校验截图结果与实际 PNG 一致。
func (c LocatorCapture) Validate() error {
	if strings.TrimSpace(c.Selector) == "" {
		return errors.New("Selector 不能为空")
	}
	if math.IsNaN(c.Clip.X) || math.IsNaN(c.Clip.Y) || math.IsNaN(c.Clip.Width) || math.IsNaN(c.Clip.Height) ||
		math.IsInf(c.Clip.Width, 0) || math.IsInf(c.Clip.Height, 0) || c.Clip.Width <= 0 || c.Clip.Height <= 0 {
		return errors.New("Clip 尺寸非法")
	}
	if c.Width <= 0 || c.Height <= 0 {
		return errors.New("截图宽高必须大于 0")
	}
	if len(c.PNG) == 0 || c.Bytes != len(c.PNG) {
		return errors.New("PNG 数据为空或字节数不一致")
	}
	sum := sha256.Sum256(c.PNG)
	if c.SHA256 != hex.EncodeToString(sum[:]) {
		return errors.New("SHA256 与 PNG 数据不一致")
	}
	w, h, err := VisualPNGSize(c.PNG)
	if err != nil {
		return err
	}
	if w != c.Width || h != c.Height {
		return fmt.Errorf("PNG 尺寸 %dx%d 与 Width/Height %dx%d 不一致", w, h, c.Width, c.Height)
	}
	return nil
}

// VisualResult 是 CompareVisual 的结果。
type VisualResult struct {
	Matched           bool            `json:"matched"`
	DimensionMismatch bool            `json:"dimension_mismatch,omitempty"`
	BaselinePath      string          `json:"baseline_path"`
	BaselineSHA256    string          `json:"baseline_sha256"`
	ActualSHA256      string          `json:"actual_sha256"`
	Width             int             `json:"width"`
	Height            int             `json:"height"`
	BaselineWidth     int             `json:"baseline_width"`
	BaselineHeight    int             `json:"baseline_height"`
	DiffPath          string          `json:"diff_path,omitempty"`
	DiffWritten       bool            `json:"diff_written,omitempty"`
	DiffPixels        int             `json:"diff_pixels"`
	TotalPixels       int             `json:"total_pixels"`
	DiffRatio         float64         `json:"diff_ratio"`
	MaxChannelDiff    int             `json:"max_channel_diff"`
	Threshold         VisualThreshold `json:"threshold"`
}

// Validate 校验结果内部一致性。
func (r VisualResult) Validate() error {
	if strings.TrimSpace(r.BaselinePath) == "" {
		return errors.New("BaselinePath 不能为空")
	}
	if r.Width <= 0 || r.Height <= 0 || r.BaselineWidth <= 0 || r.BaselineHeight <= 0 || r.TotalPixels <= 0 {
		return errors.New("视觉比较尺寸统计无效")
	}
	if r.DiffPixels < 0 || r.DiffPixels > r.TotalPixels || r.MaxChannelDiff < 0 || r.MaxChannelDiff > 255 {
		return errors.New("视觉比较像素统计无效")
	}
	if math.IsNaN(r.DiffRatio) || math.IsInf(r.DiffRatio, 0) || r.DiffRatio < 0 || r.DiffRatio > 1 {
		return errors.New("DiffRatio 必须在 0..1 之间")
	}
	if err := r.Threshold.Validate(); err != nil {
		return err
	}
	if r.Matched && (r.DimensionMismatch || (r.DiffPixels > r.Threshold.MaxDiffPixels && r.DiffRatio > r.Threshold.MaxDiffRatio)) {
		return errors.New("Matched 与差异统计/阈值不一致")
	}
	if r.DiffWritten && strings.TrimSpace(r.DiffPath) == "" {
		return errors.New("DiffWritten 为 true 时 DiffPath 不能为空")
	}
	return nil
}

// BaselineResult 是 ApproveBaseline 的审批结果。
type BaselineResult struct {
	Path           string         `json:"path"`
	Size           int64          `json:"size"`
	SHA256         string         `json:"sha256"`
	Width          int            `json:"width"`
	Height         int            `json:"height"`
	Replaced       bool           `json:"replaced"`
	PreviousSHA256 string         `json:"previous_sha256,omitempty"`
	Artifact       ArtifactRecord `json:"artifact"`
	ApprovedBy     string         `json:"approved_by"`
	Note           string         `json:"note,omitempty"`
}

// Validate 校验审批结果与产物记录一致。
func (r BaselineResult) Validate() error {
	if r.Size <= 0 || r.Width <= 0 || r.Height <= 0 {
		return errors.New("Baseline 统计无效")
	}
	if strings.TrimSpace(r.ApprovedBy) == "" {
		return errors.New("ApprovedBy 不能为空")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("Baseline 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactBaseline, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 || r.Artifact != artifact {
		return errors.New("Baseline 结果与产物记录不一致")
	}
	if !r.Replaced && r.PreviousSHA256 != "" {
		return errors.New("未替换时不应返回 PreviousSHA256")
	}
	return nil
}

// VisualRegression 是 M6 视觉回归的可选 Page 扩展接口。
type VisualRegression interface {
	CaptureLocator(ctx context.Context, selector string) (LocatorCapture, error)
	CompareVisual(ctx context.Context, opt VisualCompareOptions) (VisualResult, error)
	ApproveBaseline(ctx context.Context, opt VisualApproveOptions) (BaselineResult, error)
}

// VisualDiff 是纯 Go PNG 比较结果。
type VisualDiff struct {
	Matched           bool
	DimensionMismatch bool
	Width             int
	Height            int
	BaselineWidth     int
	BaselineHeight    int
	DiffPixels        int
	TotalPixels       int
	DiffRatio         float64
	MaxChannelDiff    int
	DiffPNG           []byte
}

// VisualPNGSize 校验 PNG 大小限制并返回宽高。
func VisualPNGSize(data []byte) (int, int, error) {
	if len(data) == 0 {
		return 0, 0, errors.New("PNG 数据为空")
	}
	if len(data) > VisualMaxFileBytes {
		return 0, 0, fmt.Errorf("PNG 超过最大字节数 %d", VisualMaxFileBytes)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("PNG 解码失败: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, errors.New("PNG 宽高必须大于 0")
	}
	if cfg.Width > VisualMaxDimension || cfg.Height > VisualMaxDimension || int64(cfg.Width)*int64(cfg.Height) > VisualMaxPixels {
		return 0, 0, fmt.Errorf("PNG 尺寸 %dx%d 超过视觉回归上限", cfg.Width, cfg.Height)
	}
	return cfg.Width, cfg.Height, nil
}

func visualNRGBAAt(img image.Image, x, y int) color.NRGBA {
	b := img.Bounds()
	if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
		return color.NRGBA{}
	}
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

func visualChannelDiff(a, b color.NRGBA) int {
	d := 0
	for _, pair := range [4][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}, {a.A, b.A}} {
		v := int(pair[0]) - int(pair[1])
		if v < 0 {
			v = -v
		}
		if v > d {
			d = v
		}
	}
	return d
}

// CompareVisualPNG 解码两张 PNG 并按阈值比较；mismatch 时返回差分 PNG。
func CompareVisualPNG(baselinePNG, actualPNG []byte, threshold VisualThreshold) (VisualDiff, error) {
	th, err := threshold.Normalize()
	if err != nil {
		return VisualDiff{}, err
	}
	bw, bh, err := VisualPNGSize(baselinePNG)
	if err != nil {
		return VisualDiff{}, fmt.Errorf("基准 PNG 无效: %w", err)
	}
	aw, ah, err := VisualPNGSize(actualPNG)
	if err != nil {
		return VisualDiff{}, fmt.Errorf("实际 PNG 无效: %w", err)
	}
	baseImg, err := png.Decode(bytes.NewReader(baselinePNG))
	if err != nil {
		return VisualDiff{}, fmt.Errorf("基准 PNG 解码失败: %w", err)
	}
	actualImg, err := png.Decode(bytes.NewReader(actualPNG))
	if err != nil {
		return VisualDiff{}, fmt.Errorf("实际 PNG 解码失败: %w", err)
	}
	diff := VisualDiff{
		Width: aw, Height: ah,
		BaselineWidth: bw, BaselineHeight: bh,
		DimensionMismatch: bw != aw || bh != ah,
	}
	unionW, unionH := aw, ah
	if bw > unionW {
		unionW = bw
	}
	if bh > unionH {
		unionH = bh
	}
	if unionW <= 0 || unionH <= 0 || unionW > VisualMaxDimension || unionH > VisualMaxDimension ||
		int64(unionW)*int64(unionH) > VisualMaxPixels {
		return VisualDiff{}, errors.New("视觉比较联合画布超过上限")
	}
	diff.TotalPixels = unionW * unionH
	diffImg := image.NewNRGBA(image.Rect(0, 0, unionW, unionH))
	for y := 0; y < unionH; y++ {
		for x := 0; x < unionW; x++ {
			bp := visualNRGBAAt(baseImg, x, y)
			ap := visualNRGBAAt(actualImg, x, y)
			delta := visualChannelDiff(bp, ap)
			if delta > diff.MaxChannelDiff {
				diff.MaxChannelDiff = delta
			}
			if delta > th.PixelThreshold {
				diff.DiffPixels++
				diffImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
				continue
			}
			gray := uint8((int(ap.R) + int(ap.G) + int(ap.B)) / 3)
			diffImg.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: 255})
		}
	}
	if diff.TotalPixels > 0 {
		diff.DiffRatio = float64(diff.DiffPixels) / float64(diff.TotalPixels)
	}
	// 阈值语义：DiffPixels<=MaxDiffPixels 或 DiffRatio<=MaxDiffRatio 任一满足即视为在容忍范围
	// （两者默认 0 时要求 DiffPixels==0 的精确匹配；尺寸不一致始终 mismatch）。
	diff.Matched = !diff.DimensionMismatch && (diff.DiffPixels <= th.MaxDiffPixels || diff.DiffRatio <= th.MaxDiffRatio)
	if !diff.Matched {
		var buf bytes.Buffer
		if err := png.Encode(&buf, diffImg); err != nil {
			return VisualDiff{}, fmt.Errorf("差分 PNG 编码失败: %w", err)
		}
		diff.DiffPNG = buf.Bytes()
	}
	return diff, nil
}
