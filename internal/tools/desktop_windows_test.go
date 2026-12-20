//go:build windows

package tools

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestEncodeDesktopScreenshotResize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	data, mime, ow, oh, nw, nh, err := encodeDesktopScreenshot(src, 50)
	if err != nil {
		t.Fatalf("encodeDesktopScreenshot: %v", err)
	}
	if ow != 200 || oh != 100 || nw != 50 || nh != 25 {
		t.Fatalf("尺寸不符：orig=%dx%d out=%dx%d", ow, oh, nw, nh)
	}
	if !strings.HasPrefix(mime, "image/") || len(data) == 0 {
		t.Fatalf("编码结果异常：mime=%q len=%d", mime, len(data))
	}
}

func TestWriteClipboardFileListTruncates(t *testing.T) {
	var b strings.Builder
	writeClipboardFileList(&b, []string{`C:\a.txt`, `C:\b.txt`, `C:\c.txt`}, 2)
	out := b.String()
	if !strings.Contains(out, `C:\a.txt`) || !strings.Contains(out, `C:\b.txt`) || strings.Contains(out, `C:\c.txt`) {
		t.Fatalf("文件列表截断异常：%q", out)
	}
	if !strings.Contains(out, "还有 1 个文件未列出") {
		t.Fatalf("缺少截断提示：%q", out)
	}
}
