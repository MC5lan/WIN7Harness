//go:build windows

package tools

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"win7harness/internal/ocr"
	"win7harness/internal/win32"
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

func TestStringListArg(t *testing.T) {
	got := stringListArg(map[string]interface{}{"paths": []interface{}{"C:\\a.txt", " C:\\b.txt ", 42}}, "paths")
	if len(got) != 2 || got[0] != "C:\\a.txt" || got[1] != "C:\\b.txt" {
		t.Fatalf("数组参数解析异常：%+v", got)
	}
	got = stringListArg(map[string]interface{}{"paths": "C:\\a.txt\n\nC:\\b.txt\r\n"}, "paths")
	if len(got) != 2 {
		t.Fatalf("换行字符串解析异常：%+v", got)
	}
	got = stringListArg(map[string]interface{}{"paths": `["C:\\a.txt","C:\\c.txt"]`}, "paths")
	if len(got) != 2 || got[1] != "C:\\c.txt" {
		t.Fatalf("JSON 数组字符串解析异常：%+v", got)
	}
	if got := stringListArg(map[string]interface{}{}, "paths"); got != nil {
		t.Fatalf("缺省应返回 nil：%+v", got)
	}
}

func TestParseDesktopBatchSteps(t *testing.T) {
	raw := []interface{}{
		map[string]interface{}{"tool": "desktop_uia", "args": map[string]interface{}{"action": "tree", "return_screenshot": true}},
		map[string]interface{}{"tool": "send_keys", "args": map[string]interface{}{"text": "hi"}},
	}
	steps, err := parseDesktopBatchSteps(raw)
	if err != nil || len(steps) != 2 || steps[0].Tool != "desktop_uia" || steps[1].Tool != "send_keys" {
		t.Fatalf("解析异常：%+v err=%v", steps, err)
	}
	if _, ok := steps[0].Args["return_screenshot"]; ok {
		t.Fatal("子动作 return_screenshot 应被移除")
	}
	fromJSON, err := parseDesktopBatchSteps(`[{"tool":"desktop_mouse","args":{"action":"click"}}]`)
	if err != nil || len(fromJSON) != 1 || fromJSON[0].Tool != "desktop_mouse" {
		t.Fatalf("JSON 字符串解析异常：%+v err=%v", fromJSON, err)
	}
	if _, err := parseDesktopBatchSteps(nil); err == nil {
		t.Fatal("空 actions 应报错")
	}
	if _, err := parseDesktopBatchSteps([]interface{}{map[string]interface{}{"tool": "desktop_clipboard"}}); err == nil {
		t.Fatal("不允许的批量工具应报错")
	}
	many := make([]interface{}, 21)
	for i := range many {
		many[i] = map[string]interface{}{"tool": "send_keys", "args": map[string]interface{}{}}
	}
	if _, err := parseDesktopBatchSteps(many); err == nil {
		t.Fatal("超过 20 步应报错")
	}
}

func TestAnnotateUIElements(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 60))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	origin := win32.RECT{Left: 100, Top: 200}
	nodes := []win32.UIANode{
		{ControlType: 50000, Name: "OK", Path: "0.1", Rect: win32.RECT{Left: 110, Top: 210, Right: 150, Bottom: 230}},
		{ControlType: 50033, Name: "Pane", Path: "0.2", Rect: win32.RECT{Left: 100, Top: 200, Right: 200, Bottom: 260}}, // 容器不标注
		{ControlType: 50004, Name: "Input", Path: "0.3", Offscreen: true, Rect: win32.RECT{Left: 120, Top: 220, Right: 180, Bottom: 240}},
		{ControlType: 50000, Name: "Cancel", Path: "0.4", Rect: win32.RECT{Left: 160, Top: 210, Right: 190, Bottom: 230}},
		{ControlType: 50000, Name: "Outside", Path: "0.5", Rect: win32.RECT{Left: 500, Top: 500, Right: 520, Bottom: 520}},
	}
	got := annotateUIElements(img, nodes, origin, 60)
	if len(got) != 2 || got[0].Name != "OK" || got[1].Name != "Cancel" {
		t.Fatalf("标注筛选异常：%+v", got)
	}
	// 区域 (10,10)-(50,30) 被画了框/编号，像素应不再是纯白。
	changed := false
	for y := 10; y < 34 && !changed; y++ {
		for x := 10; x < 56; x++ {
			if r, g, b, _ := img.At(x, y).RGBA(); r != 0xFFFF || g != 0xFFFF || b != 0xFFFF {
				changed = true
				break
			}
		}
	}
	if !changed {
		t.Fatal("标注没有修改图像像素")
	}
	if got := annotateUIElements(img, nodes, origin, 1); len(got) != 1 || got[0].Name != "OK" {
		t.Fatalf("maxElements 限制异常：%+v", got)
	}
}

func TestDedupeAndAnnotateOCRLines(t *testing.T) {
	origin := win32.RECT{Left: 100, Top: 200}
	uia := []win32.UIANode{{
		ControlType: 50000,
		Rect:        win32.RECT{Left: 110, Top: 210, Right: 190, Bottom: 230},
	}}
	lines := []ocr.Line{
		{X: 12, Y: 12, Width: 70, Height: 18, Text: "dup", Confidence: 0.9},      // 与 UIA 框重叠
		{X: 30, Y: 50, Width: 60, Height: 18, Text: "custom", Confidence: 0.8},   // 保留
		{X: 90, Y: 50, Width: 10, Height: 10, Text: "outside?", Confidence: 0.7}, // 在 100×60 内
	}
	kept := dedupeOCRLines(lines, uia, origin)
	if len(kept) != 2 || kept[0].Text != "custom" || kept[1].Text != "outside?" {
		t.Fatalf("OCR 去重异常：%+v", kept)
	}
	img := image.NewRGBA(image.Rect(0, 0, 100, 60))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	got := annotateOCRLines(img, append(kept, ocr.Line{X: 200, Y: 200, Width: 10, Height: 10, Text: "clip"}), 3)
	if len(got) != 2 {
		t.Fatalf("越界 OCR 行应被过滤，实际 %+v", got)
	}
	var text strings.Builder
	writeOCRAnnotationList(&text, got, 3, origin)
	out := text.String()
	for _, want := range []string{"OCR 文本标注", "[4] OCR text=\"custom\"", "screen_rect=130,250,60,18", "[5] OCR text=\"outside?\""} {
		if !strings.Contains(out, want) {
			t.Fatalf("OCR 标注清单缺少 %q：%s", want, out)
		}
	}
}
