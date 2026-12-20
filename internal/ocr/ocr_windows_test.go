//go:build windows

package ocr

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestToNchwBGR(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	out := toNchw(img, detMean, detStd)
	if len(out) != 3 {
		t.Fatalf("len=%d", len(out))
	}
	wantB := (float32(0)/255 - detMean[0]) / detStd[0]
	wantG := (float32(0)/255 - detMean[1]) / detStd[1]
	wantR := (float32(1) - detMean[2]) / detStd[2]
	if math.Abs(float64(out[0]-wantB)) > 1e-6 || math.Abs(float64(out[1]-wantG)) > 1e-6 || math.Abs(float64(out[2]-wantR)) > 1e-6 {
		t.Fatalf("BGR 通道归一化异常：%v", out)
	}
}

func TestDetectBoxesMapsBackToOriginalCoords(t *testing.T) {
	// 原图 128×64，检测尺度 64×32，概率图里一块 24×16 的区域应还原到原图对应位置。
	rw, rh, w, h := 64, 32, 128, 64
	prob := make([]float32, rw*rh)
	for y := 8; y < 24; y++ {
		for x := 8; x < 32; x++ {
			prob[y*rw+x] = 0.9
		}
	}
	boxes := detectBoxes(prob, rw, rh, w, h, 10)
	if len(boxes) != 1 {
		t.Fatalf("应检出 1 个框，实际 %d：%v", len(boxes), boxes)
	}
	rc := boxes[0]
	// det 框 x=8..32（右上开区间）→ 原图 x=16..64，y=16..48，再加 padding。
	if rc.Min.X > 16 || rc.Max.X < 64 || rc.Min.Y > 16 || rc.Max.Y < 48 {
		t.Fatalf("坐标还原异常：%v", rc)
	}
	if rc.Min.X < 0 || rc.Min.Y < 0 || rc.Max.X > w || rc.Max.Y > h {
		t.Fatalf("框越界：%v", rc)
	}
}

func TestDetectBoxesFiltersNoise(t *testing.T) {
	rw, rh := 64, 32
	prob := make([]float32, rw*rh)
	// 单个小点面积/高度不足，应被过滤。
	prob[10*rw+10] = 0.9
	if boxes := detectBoxes(prob, rw, rh, 128, 64, 10); len(boxes) != 0 {
		t.Fatalf("小噪声不应成框：%v", boxes)
	}
}

func TestAssetFiles(t *testing.T) {
	dir := t.TempDir()
	if assetFiles(dir) {
		t.Fatal("空目录不应判定为资产就绪")
	}
	for _, rel := range []string{
		filepath.Join("ocr", "ch_PP-OCRv3_det_infer.onnx"),
		filepath.Join("ocr", "ch_PP-OCRv3_rec_infer.onnx"),
		filepath.Join("ocr", "keys.txt"),
		"onnxruntime.dll",
	} {
		p := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !assetFiles(dir) {
		t.Fatal("必要文件齐全时应判定就绪")
	}
}
