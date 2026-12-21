package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func sha256HexForTest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func testVisualPNG(t *testing.T, w, h int, fill func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func solidVisualPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	return testVisualPNG(t, w, h, func(int, int) color.NRGBA { return c })
}

func decodePNGSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("差分图不是合法 PNG：%v", err)
	}
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

func TestVisualThresholdValidate(t *testing.T) {
	if _, err := (VisualThreshold{}).Normalize(); err != nil {
		t.Fatalf("默认阈值应有效：%v", err)
	}
	if _, err := (VisualThreshold{PixelThreshold: 255, MaxDiffPixels: 10, MaxDiffRatio: 1}).Normalize(); err != nil {
		t.Fatalf("边界阈值应有效：%v", err)
	}
	for _, tc := range []struct {
		name string
		th   VisualThreshold
	}{
		{"neg pixel", VisualThreshold{PixelThreshold: -1}},
		{"big pixel", VisualThreshold{PixelThreshold: 256}},
		{"neg pixels", VisualThreshold{MaxDiffPixels: -1}},
		{"neg ratio", VisualThreshold{MaxDiffRatio: -0.1}},
		{"big ratio", VisualThreshold{MaxDiffRatio: 1.1}},
		{"nan ratio", VisualThreshold{MaxDiffRatio: math.NaN()}},
		{"inf ratio", VisualThreshold{MaxDiffRatio: math.Inf(1)}},
	} {
		if _, err := tc.th.Normalize(); err == nil {
			t.Fatalf("%s 应被拒绝", tc.name)
		}
		if err := tc.th.Validate(); err == nil {
			t.Fatalf("%s Validate 应拒绝", tc.name)
		}
	}
}

func TestCompareVisualPNGExactAndOnePixel(t *testing.T) {
	base := solidVisualPNG(t, 16, 16, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	diff := testVisualPNG(t, 16, 16, func(x, y int) color.NRGBA {
		if x == 7 && y == 9 {
			return color.NRGBA{R: 11, G: 20, B: 30, A: 255}
		}
		return color.NRGBA{R: 10, G: 20, B: 30, A: 255}
	})
	th := VisualThreshold{}
	got, err := CompareVisualPNG(base, base, th)
	if err != nil {
		t.Fatalf("CompareVisualPNG equal: %v", err)
	}
	if !got.Matched || got.DiffPixels != 0 || got.DiffRatio != 0 || got.MaxChannelDiff != 0 || got.DiffPNG != nil {
		t.Fatalf("相同图应匹配且不产差分图：%+v", got)
	}
	if got.Width != 16 || got.Height != 16 || got.BaselineWidth != 16 || got.BaselineHeight != 16 || got.TotalPixels != 256 {
		t.Fatalf("尺寸统计不符：%+v", got)
	}

	got, err = CompareVisualPNG(base, diff, th)
	if err != nil {
		t.Fatalf("CompareVisualPNG 1px: %v", err)
	}
	if got.Matched || got.DiffPixels != 1 || got.MaxChannelDiff != 1 || got.TotalPixels != 256 || got.DiffRatio != 1.0/256 || len(got.DiffPNG) == 0 {
		t.Fatalf("1px 改动应检出并生成差分图：%+v", got)
	}
	if w, h := decodePNGSize(t, got.DiffPNG); w != 16 || h != 16 {
		t.Fatalf("差分图尺寸=%dx%d，期望 16x16", w, h)
	}
	// 阈值边界：PixelThreshold=1 容忍 1 通道差；MaxDiffPixels=1 / MaxDiffRatio=1/256 容忍该像素。
	for _, tc := range []struct {
		name string
		th   VisualThreshold
		want bool
	}{
		{"pixel threshold tolerate", VisualThreshold{PixelThreshold: 1}, true},
		{"max pixels tolerate", VisualThreshold{MaxDiffPixels: 1}, true},
		{"max ratio tolerate", VisualThreshold{MaxDiffRatio: 1.0 / 256}, true},
		{"max ratio just below", VisualThreshold{MaxDiffRatio: 1.0/256 - 0.0001}, false},
	} {
		res, err := CompareVisualPNG(base, diff, tc.th)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.Matched != tc.want {
			t.Fatalf("%s Matched=%v，期望 %v（stats=%+v）", tc.name, res.Matched, tc.want, res)
		}
		if !res.Matched && len(res.DiffPNG) == 0 {
			t.Fatalf("%s mismatch 应生成差分图", tc.name)
		}
	}
}

func TestCompareVisualPNGDimensionMismatchAndErrors(t *testing.T) {
	a := solidVisualPNG(t, 8, 6, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	b := solidVisualPNG(t, 10, 6, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	res, err := CompareVisualPNG(a, b, VisualThreshold{MaxDiffPixels: 100, MaxDiffRatio: 1})
	if err != nil {
		t.Fatalf("尺寸不一致不应返回解码错误：%v", err)
	}
	if res.Matched || !res.DimensionMismatch || res.DiffPixels != 12 || res.TotalPixels != 60 || len(res.DiffPNG) == 0 {
		t.Fatalf("尺寸不一致统计不符：%+v", res)
	}
	if w, h := decodePNGSize(t, res.DiffPNG); w != 10 || h != 6 {
		t.Fatalf("尺寸不一致差分图=%dx%d，期望 10x6", w, h)
	}
	if _, err := CompareVisualPNG([]byte("not png"), a, VisualThreshold{}); err == nil {
		t.Fatal("畸形基准 PNG 应报错")
	}
	if _, err := CompareVisualPNG(a, []byte("not png"), VisualThreshold{}); err == nil {
		t.Fatal("畸形实际 PNG 应报错")
	}
	if _, err := CompareVisualPNG(a, b, VisualThreshold{PixelThreshold: -1}); err == nil {
		t.Fatal("非法阈值应报错")
	}
	if w, h, err := VisualPNGSize(a); err != nil || w != 8 || h != 6 {
		t.Fatalf("VisualPNGSize=%dx%d err=%v", w, h, err)
	}
	if _, _, err := VisualPNGSize([]byte("junk")); err == nil {
		t.Fatal("VisualPNGSize 应拒绝畸形数据")
	}
}

func TestVisualOptionsAndResultsValidate(t *testing.T) {
	if _, err := (VisualCompareOptions{Selector: "#x", BaselinePath: "vis/base.png"}).Normalize(); err != nil {
		t.Fatalf("有效 Compare 选项应通过：%v", err)
	}
	for _, tc := range []struct {
		name string
		opt  VisualCompareOptions
	}{
		{"no selector", VisualCompareOptions{BaselinePath: "vis/base.png"}},
		{"no baseline", VisualCompareOptions{Selector: "#x"}},
		{"nul baseline", VisualCompareOptions{Selector: "#x", BaselinePath: "a\x00.png"}},
		{"nul diff", VisualCompareOptions{Selector: "#x", BaselinePath: "a.png", DiffPath: "d\x00.png"}},
		{"bad threshold", VisualCompareOptions{Selector: "#x", BaselinePath: "a.png", Threshold: VisualThreshold{MaxDiffRatio: 2}}},
	} {
		if _, err := tc.opt.Normalize(); err == nil {
			t.Fatalf("%s 应被拒绝", tc.name)
		}
	}
	okApprove := VisualApproveOptions{Selector: "#x", BaselinePath: "vis/base.png", Approver: "alice", Note: "ok"}
	if _, err := okApprove.Normalize(); err != nil {
		t.Fatalf("有效 Approve 选项应通过：%v", err)
	}
	for _, tc := range []struct {
		name string
		opt  VisualApproveOptions
	}{
		{"no selector", VisualApproveOptions{BaselinePath: "a.png", Approver: "alice"}},
		{"no baseline", VisualApproveOptions{Selector: "#x", Approver: "alice"}},
		{"no approver", VisualApproveOptions{Selector: "#x", BaselinePath: "a.png"}},
		{"space approver", VisualApproveOptions{Selector: "#x", BaselinePath: "a.png", Approver: "   "}},
		{"long approver", VisualApproveOptions{Selector: "#x", BaselinePath: "a.png", Approver: strings.Repeat("a", 129)}},
		{"long note", VisualApproveOptions{Selector: "#x", BaselinePath: "a.png", Approver: "a", Note: strings.Repeat("n", 1025)}},
	} {
		if _, err := tc.opt.Normalize(); err == nil {
			t.Fatalf("%s 应被拒绝", tc.name)
		}
	}

	pngBytes := solidVisualPNG(t, 4, 4, color.NRGBA{R: 9, G: 9, B: 9, A: 255})
	sum := sha256HexForTest(pngBytes)
	capture := LocatorCapture{Selector: "#x", Clip: Clip{X: 1, Y: 2, Width: 4, Height: 4}, Width: 4, Height: 4, Bytes: len(pngBytes), SHA256: sum, PNG: pngBytes}
	if err := capture.Validate(); err != nil {
		t.Fatalf("有效 LocatorCapture 应通过：%v", err)
	}
	badCapture := capture
	badCapture.SHA256 = strings.Repeat("0", 64)
	if err := badCapture.Validate(); err == nil {
		t.Fatal("SHA 不一致的 LocatorCapture 应被拒绝")
	}

	abs := filepath.Join(t.TempDir(), "base.png")
	rec, _ := NewFileArtifact(ArtifactBaseline, abs, 12, sum)
	baseRes := BaselineResult{Path: abs, Size: 12, SHA256: rec.SHA256, Width: 4, Height: 4, Artifact: rec, ApprovedBy: "alice"}
	_ = rec
	out := VisualResult{
		Matched: true, BaselinePath: abs, BaselineSHA256: sum, ActualSHA256: sum,
		Width: 4, Height: 4, BaselineWidth: 4, BaselineHeight: 4,
		TotalPixels: 16, Threshold: VisualThreshold{},
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("有效 VisualResult 应通过：%v", err)
	}
	badOut := out
	badOut.DiffRatio = 2
	if err := badOut.Validate(); err == nil {
		t.Fatal("非法 VisualResult 应被拒绝")
	}
	_ = baseRes
}
