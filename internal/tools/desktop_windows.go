//go:build windows

package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"win7harness/internal/core"
	"win7harness/internal/llm"
	"win7harness/internal/ocr"
	"win7harness/internal/win32"
)

// ---------------------- 截图 ----------------------

func runDesktopScreenshot(ctx *Context, args map[string]interface{}) (Result, error) {
	if wait := GetInt(args, "wait_ms", 0); wait > 0 {
		if wait > 5000 {
			wait = 5000
		}
		time.Sleep(time.Duration(wait) * time.Millisecond)
	}
	method := strings.ToLower(strings.TrimSpace(Get(args, "method")))
	if method == "" {
		method = "auto"
	}
	switch method {
	case "auto", "screen", "print":
	default:
		return Result{}, fmt.Errorf("不支持的截图方式 %q（支持 auto/screen/print）", method)
	}
	virtual := win32.VirtualScreenRect()
	if virtual.Width() <= 0 || virtual.Height() <= 0 {
		return Result{}, fmt.Errorf("无法获取屏幕尺寸（当前会话可能没有交互桌面）")
	}
	var rect win32.RECT
	var label, clipNote, captureNote string
	var img *image.RGBA
	var captureHwnd uintptr
	windowSpec := strings.TrimSpace(Get(args, "window"))
	_, hasX := intArg(args, "x")
	_, hasY := intArg(args, "y")
	wArg, hasW := intArg(args, "width")
	hArg, hasH := intArg(args, "height")
	switch {
	case windowSpec != "":
		h, err := resolveGuiWindow(windowSpec)
		if err != nil {
			return Result{}, err
		}
		hw := win32.HWND(h)
		if !win32.IsWindow(hw) {
			return Result{}, fmt.Errorf("窗口句柄已失效：0x%08X", h)
		}
		captureHwnd = h
		wr, ok := win32.WindowRect(hw)
		if !ok || wr.Width() <= 0 || wr.Height() <= 0 {
			return Result{}, fmt.Errorf("无法取得窗口 0x%08X 的位置尺寸", h)
		}
		label = fmt.Sprintf("窗口 0x%08X %q", h, windowText(h))
		if method != "screen" {
			printed, printErr := win32.CaptureWindow(hw)
			if printErr == nil {
				img = printed
				rect = wr
				captureNote = "PrintWindow 窗口离屏捕获（被遮挡时仍有效）"
			} else if method == "print" {
				return Result{}, fmt.Errorf("PrintWindow 截取窗口 0x%08X 失败：%v", h, printErr)
			} else {
				// auto：PrintWindow 不可用时回退屏幕可见区域捕获。
				if win32.IsIconicWindow(hw) {
					return Result{}, fmt.Errorf("窗口 0x%08X 已最小化且 PrintWindow 不可用（%v）；请先 desktop_window action=restore 或 activate", h, printErr)
				}
				if !win32.IsWindowVisible(hw) {
					return Result{}, fmt.Errorf("窗口 0x%08X 当前不可见且 PrintWindow 不可用（%v）；请先 desktop_window action=activate", h, printErr)
				}
				rect, clipNote = clampDesktopRect(wr, virtual)
				if rect.Width() <= 0 || rect.Height() <= 0 {
					return Result{}, fmt.Errorf("窗口 0x%08X 完全在当前屏幕范围之外", h)
				}
				captureNote = "屏幕可见区域捕获（PrintWindow 不可用：" + printErr.Error() + "）"
			}
		} else {
			if win32.IsIconicWindow(hw) {
				return Result{}, fmt.Errorf("窗口 0x%08X 已最小化，method=screen 无法截取；请先 desktop_window action=restore/activate 或改用 method=print", h)
			}
			if !win32.IsWindowVisible(hw) {
				return Result{}, fmt.Errorf("窗口 0x%08X 当前不可见；请先 desktop_window action=activate", h)
			}
			rect, clipNote = clampDesktopRect(wr, virtual)
			if rect.Width() <= 0 || rect.Height() <= 0 {
				return Result{}, fmt.Errorf("窗口 0x%08X 完全在当前屏幕范围之外", h)
			}
			captureNote = "屏幕可见区域捕获（method=screen）"
		}
	case hasX || hasY || hasW || hasH:
		if method == "print" {
			return Result{}, fmt.Errorf("method=print 仅用于 window 窗口截图；屏幕区域请用 method=auto/screen")
		}
		if !hasW || !hasH || wArg <= 0 || hArg <= 0 {
			return Result{}, fmt.Errorf("截屏幕区域需要同时提供正整数 width 和 height（x/y 可选，默认 0）")
		}
		xv, _ := intArg(args, "x")
		yv, _ := intArg(args, "y")
		want := win32.RECT{Left: int32(xv), Top: int32(yv), Right: int32(xv + wArg), Bottom: int32(yv + hArg)}
		var clipped win32.RECT
		clipped, clipNote = clampDesktopRect(want, virtual)
		if clipped.Width() <= 0 || clipped.Height() <= 0 {
			return Result{}, fmt.Errorf("截取区域 (%d,%d) %d×%d 完全在虚拟屏幕 [%d,%d]-[%d,%d) 之外",
				xv, yv, wArg, hArg, virtual.Left, virtual.Top, virtual.Right, virtual.Bottom)
		}
		rect = clipped
		label = fmt.Sprintf("屏幕区域 (%d,%d) %d×%d", xv, yv, wArg, hArg)
		captureNote = "屏幕 GDI 捕获"
	default:
		if method == "print" {
			return Result{}, fmt.Errorf("method=print 需要 window 参数指定目标窗口")
		}
		if GetBool(args, "all_monitors", false) {
			rect = virtual
			label = "全部显示器（虚拟屏幕）"
		} else {
			rect = win32.PrimaryScreenRect()
			if rect.Width() <= 0 || rect.Height() <= 0 {
				rect = virtual
			}
			label = "主屏幕全屏"
		}
		captureNote = "屏幕 GDI 捕获"
	}
	if img == nil {
		captured, err := win32.CaptureScreen(rect)
		if err != nil {
			return Result{}, err
		}
		img = captured
	}

	maxSide := screenshotMaxSide(args)
	// OCR 视觉检测先跑在未叠加标注的原始截图上，避免 UIA 方框干扰识别。
	ocrOn := GetBool(args, "ocr", false)
	var ocrRaw []ocr.Line
	ocrNote := ""
	if ocrOn {
		if st := ocr.Probe(); !st.Available {
			ocrNote = "（OCR 未启用：" + st.Reason + "）"
		} else if lines, oerr := ocr.Recognize(img); oerr != nil {
			ocrNote = "（OCR 识别失败：" + oerr.Error() + "）"
		} else {
			ocrRaw = lines
		}
	}
	// UIA Set-of-Mark 控件标注：画在缩放前，编号与下方列表一一对应。
	annotate := GetBool(args, "annotate", false)
	var annotated []win32.UIANode
	annotateNote := ""
	if annotate {
		ahwnd := captureHwnd
		if ahwnd == 0 {
			if fg := win32.ForegroundWindow(); fg != 0 {
				ahwnd = uintptr(fg)
			}
		}
		if ahwnd == 0 {
			annotateNote = "（没有可用的目标窗口/前台窗口，跳过 UIA 控件标注）"
		} else if nodes, aerr := collectUIAnnotElements(ahwnd); aerr != nil {
			annotateNote = "（UIA 控件标注获取失败：" + aerr.Error() + "）"
		} else {
			annotated = annotateUIElements(img, nodes, rect, 60)
			if len(annotated) == 0 {
				annotateNote = "（未发现可标注的 UIA 控件）"
			}
		}
	}
	var ocrLines []ocr.Line
	if ocrOn && ocrRaw != nil {
		filtered := dedupeOCRLines(ocrRaw, annotated, rect)
		ocrLines = annotateOCRLines(img, filtered, len(annotated))
		if len(ocrLines) == 0 {
			ocrNote = "（OCR 未识别到文字，或识别结果与 UIA 控件标注重叠已去重）"
		}
	}
	outData, outMime, origW, origH, outW, outH, err := encodeDesktopScreenshot(img, maxSide)
	if err != nil {
		return Result{}, err
	}
	dataURL := llm.ImageDataURL(outMime, outData)
	if dataURL == "" {
		return Result{}, fmt.Errorf("截图编码后超过 12MB，请降低 max_side 后重试")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "已截取桌面：%s%s\n", label, clipNote)
	fmt.Fprintf(&b, "捕获方式：%s\n", captureNote)
	fmt.Fprintf(&b, "截取区域（屏幕坐标）：left=%d top=%d width=%d height=%d\n", rect.Left, rect.Top, rect.Width(), rect.Height())
	fmt.Fprintf(&b, "尺寸：原始 %d×%d → 发送 %d×%d（最长边上限 %d）；格式 %s，体积 %s\n",
		origW, origH, outW, outH, maxSide, strings.TrimPrefix(outMime, "image/"), core.HumanSize(int64(len(outData))))
	if pt, ok := win32.GetCursorPos(); ok {
		fmt.Fprintf(&b, "光标（屏幕坐标）：%d,%d\n", pt.X, pt.Y)
	}
	if fg := uintptr(win32.ForegroundWindow()); fg != 0 {
		fmt.Fprintf(&b, "前台窗口：0x%08X %q\n", fg, windowText(fg))
	}
	prim := win32.PrimaryScreenRect()
	fmt.Fprintf(&b, "主屏：%d×%d；虚拟屏：left=%d top=%d %d×%d\n",
		prim.Width(), prim.Height(), virtual.Left, virtual.Top, virtual.Width(), virtual.Height())
	if outW != origW || outH != origH {
		fmt.Fprintf(&b, "坐标换算：屏幕坐标 = 截取区域左上角 + 图片像素 × (%.3f, %.3f)\n",
			float64(origW)/float64(outW), float64(origH)/float64(outH))
	} else {
		b.WriteString("坐标换算：图片像素与截取区域 1:1，屏幕坐标 = 截取区域左上角 + 图片像素\n")
	}
	if annotate {
		if annotateNote != "" {
			b.WriteString(annotateNote + "\n")
		}
		writeUIAnnotationList(&b, annotated)
	}
	if ocrOn {
		if ocrNote != "" {
			b.WriteString(ocrNote + "\n")
		}
		writeOCRAnnotationList(&b, ocrLines, len(annotated), rect)
	}
	b.WriteString("（图片内容已随本次结果发送给模型）\n")
	b.WriteString("[[img:" + dataURL + "]]")
	return Result{Output: b.String(), Title: "桌面截图"}, nil
}

func clampDesktopRect(r, bounds win32.RECT) (win32.RECT, string) {
	out := r
	if out.Left < bounds.Left {
		out.Left = bounds.Left
	}
	if out.Top < bounds.Top {
		out.Top = bounds.Top
	}
	if out.Right > bounds.Right {
		out.Right = bounds.Right
	}
	if out.Bottom > bounds.Bottom {
		out.Bottom = bounds.Bottom
	}
	if out == r {
		return out, ""
	}
	return out, fmt.Sprintf("（原区域 %d,%d,%d,%d 超出虚拟屏幕，已裁剪到屏幕内）", r.Left, r.Top, r.Right, r.Bottom)
}

// encodeDesktopScreenshot 缩放截帧并编码：优先 PNG（文字清晰），超过 1.5MB 时改用 JPEG。
func encodeDesktopScreenshot(img image.Image, maxSide int) (data []byte, mime string, ow, oh, nw, nh int, err error) {
	bounds := img.Bounds()
	ow, oh = bounds.Dx(), bounds.Dy()
	nw, nh = ow, oh
	if maxSide > 0 && (ow > maxSide || oh > maxSide) {
		scale := float64(maxSide) / float64(max(ow, oh))
		nw = max(1, int(float64(ow)*scale+0.5))
		nh = max(1, int(float64(oh)*scale+0.5))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Src, nil)
		img = dst
	}
	pngData, perr := core.EncodePNG(img)
	if perr != nil {
		return nil, "", ow, oh, nw, nh, fmt.Errorf("截图编码失败：%v", perr)
	}
	if len(pngData) <= core.MaxImageBytes {
		return pngData, "image/png", ow, oh, nw, nh, nil
	}
	var buf bytes.Buffer
	if jerr := jpeg.Encode(&buf, img, &jpeg.Options{Quality: shrinkQuality}); jerr == nil && buf.Len() < len(pngData) {
		return buf.Bytes(), "image/jpeg", ow, oh, nw, nh, nil
	}
	return pngData, "image/png", ow, oh, nw, nh, nil
}

// ---- UIA 控件标注（Set-of-Mark）与动作后验证截图 ----

var annotatePalette = []color.RGBA{
	{R: 0, G: 170, B: 0, A: 255},
	{R: 230, G: 30, B: 30, A: 255},
	{R: 0, G: 120, B: 255, A: 255},
	{R: 255, G: 140, B: 0, A: 255},
	{R: 160, G: 0, B: 220, A: 255},
	{R: 0, G: 160, B: 160, A: 255},
}

// annotatableControlType 判断控件类型是否值得在截图上标注（可交互或常用控件）。
func annotatableControlType(ct int32) bool {
	switch ct {
	case 50000, // Button
		50002, // CheckBox
		50003, // ComboBox
		50004, // Edit
		50005, // Hyperlink
		50007, // ListItem
		50011, // MenuItem
		50013, // RadioButton
		50015, // Slider
		50016, // Spinner
		50019, // TabItem
		50024, // TreeItem
		50029, // DataItem
		50031: // SplitButton
		return true
	}
	return false
}

func fillImageRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func strokeImageRect(img *image.RGBA, x0, y0, x1, y1, thick int, c color.RGBA) {
	fillImageRect(img, x0, y0, x1, y0+thick, c)
	fillImageRect(img, x0, y1-thick, x1, y1, c)
	fillImageRect(img, x0, y0, x0+thick, y1, c)
	fillImageRect(img, x1-thick, y0, x1, y1, c)
}

func drawAnnotatedBox(img *image.RGBA, x0, y0, x1, y1, idx int) {
	b := img.Bounds()
	c := annotatePalette[(idx-1)%len(annotatePalette)]
	strokeImageRect(img, x0, y0, x1, y1, 2, c)
	label := fmt.Sprintf("%d", idx)
	bw := len(label)*7 + 4
	by0 := y0 - 14
	if by0 < b.Min.Y {
		by0 = y0
	}
	bx0 := x0
	if bx0+bw > b.Max.X {
		bx0 = b.Max.X - bw
	}
	if bx0 < b.Min.X {
		bx0 = b.Min.X
	}
	fillImageRect(img, bx0, by0, bx0+bw, by0+14, c)
	d := font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(color.White),
		Face: basicfont.Face7x13,
		Dot:  fixed.P(bx0+2, by0+11),
	}
	d.DrawString(label)
}

// annotateUIElements 在截图上绘制 UIA 控件外框与编号，返回实际标注的控件列表。
// origin 是截图区域对应的屏幕坐标左上角；返回列表的顺序即图中编号 1..N。
func annotateUIElements(img *image.RGBA, nodes []win32.UIANode, origin win32.RECT, maxElements int) []win32.UIANode {
	if img == nil || maxElements <= 0 {
		return nil
	}
	b := img.Bounds()
	out := make([]win32.UIANode, 0, maxElements)
	for _, n := range nodes {
		if len(out) >= maxElements {
			break
		}
		if n.Offscreen {
			continue
		}
		if !annotatableControlType(n.ControlType) {
			continue
		}
		x0 := int(n.Rect.Left - origin.Left)
		y0 := int(n.Rect.Top - origin.Top)
		x1 := int(n.Rect.Right - origin.Left)
		y1 := int(n.Rect.Bottom - origin.Top)
		if x0 < b.Min.X {
			x0 = b.Min.X
		}
		if y0 < b.Min.Y {
			y0 = b.Min.Y
		}
		if x1 > b.Max.X {
			x1 = b.Max.X
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		if x1-x0 < 2 || y1-y0 < 2 {
			continue
		}
		idx := len(out) + 1
		out = append(out, n)
		drawAnnotatedBox(img, x0, y0, x1, y1, idx)
	}
	return out
}

// ---- OCR 视觉检测标注（可选外部/本地 PP-OCRv3） ----

func rectIoU(a, b win32.RECT) float64 {
	ix0 := int64(a.Left)
	if int64(b.Left) > ix0 {
		ix0 = int64(b.Left)
	}
	iy0 := int64(a.Top)
	if int64(b.Top) > iy0 {
		iy0 = int64(b.Top)
	}
	ix1 := int64(a.Right)
	if int64(b.Right) < ix1 {
		ix1 = int64(b.Right)
	}
	iy1 := int64(a.Bottom)
	if int64(b.Bottom) < iy1 {
		iy1 = int64(b.Bottom)
	}
	if ix1 <= ix0 || iy1 <= iy0 {
		return 0
	}
	inter := float64((ix1 - ix0) * (iy1 - iy0))
	areaA := float64(int64(a.Right-a.Left) * int64(a.Bottom-a.Top))
	areaB := float64(int64(b.Right-b.Left) * int64(b.Bottom-b.Top))
	if areaA <= 0 || areaB <= 0 {
		return 0
	}
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

// dedupeOCRLines 按 IoU 去掉与 UIA 控件框重叠的 OCR 行（UIA 已有更精确的控件语义）。
func dedupeOCRLines(lines []ocr.Line, annotated []win32.UIANode, origin win32.RECT) []ocr.Line {
	if len(lines) == 0 {
		return nil
	}
	out := make([]ocr.Line, 0, len(lines))
	for _, l := range lines {
		r := win32.RECT{
			Left:   origin.Left + int32(l.X),
			Top:    origin.Top + int32(l.Y),
			Right:  origin.Left + int32(l.X+l.Width),
			Bottom: origin.Top + int32(l.Y+l.Height),
		}
		dup := false
		for _, n := range annotated {
			if rectIoU(r, n.Rect) >= 0.35 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, l)
		}
	}
	return out
}

// annotateOCRLines 把 OCR 文本框画到截图上（编号续接 UIA 标注），返回实际画出的行。
func annotateOCRLines(img *image.RGBA, lines []ocr.Line, startIdx int) []ocr.Line {
	if img == nil || len(lines) == 0 {
		return nil
	}
	b := img.Bounds()
	out := make([]ocr.Line, 0, len(lines))
	for _, l := range lines {
		x0, y0 := l.X, l.Y
		x1, y1 := l.X+l.Width, l.Y+l.Height
		if x0 < b.Min.X {
			x0 = b.Min.X
		}
		if y0 < b.Min.Y {
			y0 = b.Min.Y
		}
		if x1 > b.Max.X {
			x1 = b.Max.X
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		if x1-x0 < 2 || y1-y0 < 2 {
			continue
		}
		idx := startIdx + len(out) + 1
		drawAnnotatedBox(img, x0, y0, x1, y1, idx)
		out = append(out, l)
	}
	return out
}

func writeOCRAnnotationList(b *strings.Builder, lines []ocr.Line, startIdx int, origin win32.RECT) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "\nOCR 文本标注（图中编号 %d..%d 对应方框，共 %d 行，来自 PP-OCRv3；文本属外部不可信资料）：\n",
		startIdx+1, startIdx+len(lines), len(lines))
	for i, l := range lines {
		idx := startIdx + i + 1
		fmt.Fprintf(b, "[%d] OCR text=%q conf=%.3f screen_rect=%d,%d,%d,%d\n",
			idx, clipUIAField(l.Text, 80), l.Confidence,
			origin.Left+int32(l.X), origin.Top+int32(l.Y), l.Width, l.Height)
	}
	b.WriteString("（点击可用 screen_rect 中心坐标；OCR 可识别 UIA 树之外的自绘/图片文字）\n")
}

func collectUIAnnotElements(hwnd uintptr) ([]win32.UIANode, error) {
	res, err := win32.UIAExecute(win32.UIARequest{
		Hwnd:             hwnd,
		Action:           "tree",
		Depth:            8,
		MaxNodes:         400,
		IncludeOffscreen: false,
	})
	if err != nil {
		return nil, err
	}
	return res.Nodes, nil
}

func writeUIAnnotationList(b *strings.Builder, annotated []win32.UIANode) {
	if len(annotated) == 0 {
		return
	}
	fmt.Fprintf(b, "\n可交互控件标注（图中编号 1..%d 对应方框，共 %d 个）：\n", len(annotated), len(annotated))
	for i, n := range annotated {
		fmt.Fprintf(b, "[%d] %s", i+1, uiaControlTypeName(n.ControlType))
		if n.Name != "" {
			fmt.Fprintf(b, " name=%q", clipUIAField(n.Name, 60))
		}
		if n.AutomationID != "" {
			fmt.Fprintf(b, " id=%q", clipUIAField(n.AutomationID, 40))
		}
		if n.Path != "" {
			fmt.Fprintf(b, " path=%s", n.Path)
		}
		fmt.Fprintf(b, " screen_rect=%d,%d,%d,%d (%d×%d)\n",
			n.Rect.Left, n.Rect.Top, n.Rect.Width(), n.Rect.Height(), n.Rect.Width(), n.Rect.Height())
	}
	b.WriteString("（点击可用 screen_rect 中心坐标，或直接用 desktop_uia action=invoke path=... 操作对应控件）\n")
}

func screenshotMaxSide(args map[string]interface{}) int {
	maxSide := GetInt(args, "max_side", shrinkDefaultSide)
	if maxSide <= 0 {
		maxSide = shrinkDefaultSide
	}
	if maxSide > 2560 {
		maxSide = 2560
	}
	return maxSide
}

// appendReturnScreenshot 在动作类工具输出末尾追加一张验证截图（return_screenshot=true 时）。
// 优先用 PrintWindow 捕获目标窗口（被遮挡也可）；失败时回退屏幕可见区域/主屏。
func appendReturnScreenshot(b *strings.Builder, args map[string]interface{}, targetHwnd uintptr) {
	if !GetBool(args, "return_screenshot", false) {
		return
	}
	time.Sleep(120 * time.Millisecond)
	var img *image.RGBA
	var rect win32.RECT
	capture := ""
	if targetHwnd != 0 && win32.IsWindow(win32.HWND(targetHwnd)) {
		if wr, ok := win32.WindowRect(win32.HWND(targetHwnd)); ok {
			rect = wr
		}
		if printed, err := win32.CaptureWindow(win32.HWND(targetHwnd)); err == nil {
			img = printed
			capture = "PrintWindow 窗口离屏捕获"
		}
	}
	if img == nil {
		if targetHwnd != 0 && rect.Width() > 0 && rect.Height() > 0 {
			rect, _ = clampDesktopRect(rect, win32.VirtualScreenRect())
		}
		if rect.Width() <= 0 || rect.Height() <= 0 {
			rect = win32.PrimaryScreenRect()
			if rect.Width() <= 0 || rect.Height() <= 0 {
				rect = win32.VirtualScreenRect()
			}
			capture = "屏幕 GDI 捕获"
		} else {
			capture = "屏幕可见区域捕获"
		}
		captured, err := win32.CaptureScreen(rect)
		if err != nil {
			fmt.Fprintf(b, "\n（动作后自动截图失败：%v）\n", err)
			return
		}
		img = captured
	}
	maxSide := screenshotMaxSide(args)
	outData, outMime, origW, origH, outW, outH, err := encodeDesktopScreenshot(img, maxSide)
	if err != nil {
		fmt.Fprintf(b, "\n（动作后自动截图编码失败：%v）\n", err)
		return
	}
	dataURL := llm.ImageDataURL(outMime, outData)
	if dataURL == "" {
		b.WriteString("\n（动作后自动截图超过 12MB，请降低 max_side 后重试）\n")
		return
	}
	fmt.Fprintf(b, "\n动作后验证截图（%s）：left=%d top=%d width=%d height=%d；原始 %d×%d → 发送 %d×%d，格式 %s，体积 %s\n",
		capture, rect.Left, rect.Top, rect.Width(), rect.Height(), origW, origH, outW, outH,
		strings.TrimPrefix(outMime, "image/"), core.HumanSize(int64(len(outData))))
	if outW != origW || outH != origH {
		fmt.Fprintf(b, "坐标换算：屏幕坐标 = 截取区域左上角 + 图片像素 × (%.3f, %.3f)\n",
			float64(origW)/float64(outW), float64(origH)/float64(outH))
	} else {
		b.WriteString("坐标换算：图片像素与截取区域 1:1，屏幕坐标 = 截取区域左上角 + 图片像素\n")
	}
	b.WriteString("[[img:" + dataURL + "]]")
}

// ---------------------- 窗口管理 ----------------------

func desktopWindowSummary(h uintptr) string {
	hw := win32.HWND(h)
	state := "normal"
	if win32.IsIconicWindow(hw) {
		state = "minimized"
	} else if win32.IsZoomed(hw) {
		state = "maximized"
	}
	vis := 0
	if win32.IsWindowVisible(hw) {
		vis = 1
	}
	fg := 0
	if uintptr(win32.ForegroundWindow()) == h {
		fg = 1
	}
	r, _ := win32.WindowRect(hw)
	return fmt.Sprintf("hwnd=0x%08X title=%q state=%s visible=%d foreground=%d rect=%d,%d,%d,%d (%d×%d)",
		h, windowText(h), state, vis, fg, r.Left, r.Top, r.Right, r.Bottom, r.Width(), r.Height())
}

// attachVerificationShot 在动作结果末尾附加动作后验证截图（return_screenshot=true 时）。
func attachVerificationShot(res Result, args map[string]interface{}, targetHwnd uintptr) Result {
	if !GetBool(args, "return_screenshot", false) {
		return res
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(res.Output, "\n"))
	appendReturnScreenshot(&b, args, targetHwnd)
	res.Output = b.String()
	return res
}

func runDesktopWindow(ctx *Context, args map[string]interface{}) (Result, error) {
	target := uintptr(win32.ForegroundWindow())
	if strings.TrimSpace(Get(args, "window")) != "" {
		if h, err := resolveGuiWindow(Get(args, "window")); err == nil {
			target = h
		}
	}
	res, err := runDesktopWindowAction(ctx, args)
	if err != nil {
		return res, err
	}
	return attachVerificationShot(res, args, target), nil
}

func runDesktopWindowAction(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if action == "" {
		return Result{}, fmt.Errorf("缺少 action（activate/minimize/maximize/restore/close/move）")
	}
	h, err := resolveGuiWindow(Get(args, "window"))
	if err != nil {
		return Result{}, err
	}
	if !win32.IsWindow(win32.HWND(h)) {
		return Result{}, fmt.Errorf("窗口句柄已失效：0x%08X", h)
	}
	var b strings.Builder
	switch action {
	case "activate":
		if err := focusWindow(h); err != nil {
			return Result{}, err
		}
		fmt.Fprintf(&b, "已激活窗口。\n%s\n", desktopWindowSummary(h))
	case "minimize":
		win32.ShowWindow(win32.HWND(h), win32.SW_MINIMIZE)
		time.Sleep(120 * time.Millisecond)
		fmt.Fprintf(&b, "已最小化窗口。\n%s\n", desktopWindowSummary(h))
	case "maximize":
		win32.ShowWindow(win32.HWND(h), win32.SW_MAXIMIZE)
		time.Sleep(150 * time.Millisecond)
		fmt.Fprintf(&b, "已最大化窗口。\n%s\n", desktopWindowSummary(h))
	case "restore":
		win32.ShowWindow(win32.HWND(h), win32.SW_RESTORE)
		time.Sleep(150 * time.Millisecond)
		fmt.Fprintf(&b, "已还原窗口。\n%s\n", desktopWindowSummary(h))
	case "close":
		win32.PostMessage(win32.HWND(h), win32.WM_CLOSE, 0, 0)
		time.Sleep(100 * time.Millisecond)
		if !win32.IsWindow(win32.HWND(h)) {
			fmt.Fprintf(&b, "已发送 WM_CLOSE，窗口 0x%08X 已关闭。\n", h)
		} else {
			fmt.Fprintf(&b, "已发送 WM_CLOSE（礼貌关闭）；窗口仍存在，可能弹出了保存/确认对话框，请用 desktop_screenshot 查看并用 desktop_uia/desktop_mouse 处理。\n%s\n",
				desktopWindowSummary(h))
		}
	case "move":
		xv, hasX := intArg(args, "x")
		yv, hasY := intArg(args, "y")
		wv, hasW := intArg(args, "width")
		hv, hasH := intArg(args, "height")
		if !hasX && !hasY && !hasW && !hasH {
			return Result{}, fmt.Errorf("move 需要至少提供 x/y/width/height 之一")
		}
		if win32.IsIconicWindow(win32.HWND(h)) || win32.IsZoomed(win32.HWND(h)) {
			win32.ShowWindow(win32.HWND(h), win32.SW_RESTORE)
			time.Sleep(120 * time.Millisecond)
		}
		cur, ok := win32.WindowRect(win32.HWND(h))
		if !ok {
			return Result{}, fmt.Errorf("无法取得窗口 0x%08X 的位置尺寸", h)
		}
		nx, ny := cur.Left, cur.Top
		nw, nh := cur.Width(), cur.Height()
		if hasX {
			nx = int32(xv)
		}
		if hasY {
			ny = int32(yv)
		}
		if hasW {
			nw = int32(wv)
		}
		if hasH {
			nh = int32(hv)
		}
		if nw < 80 || nh < 40 {
			return Result{}, fmt.Errorf("目标尺寸过小（%d×%d）；宽高至少 80×40", nw, nh)
		}
		if nw > 10000 || nh > 10000 {
			return Result{}, fmt.Errorf("目标尺寸过大（%d×%d）", nw, nh)
		}
		if nx < -30000 || ny < -30000 || nx > 30000 || ny > 30000 {
			return Result{}, fmt.Errorf("目标坐标超出合理范围（%d,%d）", nx, ny)
		}
		win32.SetWindowPos(win32.HWND(h), 0, nx, ny, nw, nh, win32.SWP_NOZORDER|win32.SWP_NOACTIVATE)
		time.Sleep(150 * time.Millisecond)
		fmt.Fprintf(&b, "已移动/调整窗口到 x=%d y=%d %d×%d。\n%s\n", nx, ny, nw, nh, desktopWindowSummary(h))
	default:
		return Result{}, fmt.Errorf("不支持的窗口动作 %q（支持 activate/minimize/maximize/restore/close/move）", action)
	}
	return Result{Output: b.String(), Title: "窗口控制"}, nil
}

// ---------------------- 鼠标 ----------------------

func mouseButtonArg(args map[string]interface{}) (string, error) {
	btn := strings.ToLower(strings.TrimSpace(Get(args, "button")))
	if btn == "" {
		btn = "left"
	}
	switch btn {
	case "left", "right", "middle":
		return btn, nil
	}
	return "", fmt.Errorf("不支持的鼠标按键 %q（支持 left/right/middle）", btn)
}

func checkScreenPoint(x, y int32) error {
	v := win32.VirtualScreenRect()
	if int(x) < int(v.Left) || int(x) >= int(v.Right) || int(y) < int(v.Top) || int(y) >= int(v.Bottom) {
		return fmt.Errorf("坐标 (%d,%d) 超出虚拟屏幕范围 [%d,%d]-[%d,%d)；可用 desktop_screenshot 确认坐标", x, y, v.Left, v.Top, v.Right, v.Bottom)
	}
	return nil
}

func moveDesktopCursor(x, y int32) error {
	if !win32.SetCursorPos(x, y) {
		return fmt.Errorf("移动光标到 (%d,%d) 失败", x, y)
	}
	return nil
}

func clickDesktopMouse(button string, count int) error {
	for i := 0; i < count; i++ {
		if err := win32.MouseButton(button, true); err != nil {
			return err
		}
		time.Sleep(25 * time.Millisecond)
		if err := win32.MouseButton(button, false); err != nil {
			return err
		}
		if i+1 < count {
			time.Sleep(60 * time.Millisecond)
		}
	}
	return nil
}

func mouseActionOutput(action string, targetWin uintptr, sx, sy int32, note string) Result {
	var b strings.Builder
	fmt.Fprintf(&b, "action=%s\n", action)
	if targetWin != 0 {
		fmt.Fprintf(&b, "window=0x%08X title=%q（坐标相对窗口外框左上角）\n", targetWin, windowText(targetWin))
	}
	fmt.Fprintf(&b, "screen_point=%d,%d\n", sx, sy)
	if pt, ok := win32.GetCursorPos(); ok {
		fmt.Fprintf(&b, "cursor=%d,%d\n", pt.X, pt.Y)
	}
	if note != "" {
		b.WriteString(note + "\n")
	}
	return Result{Output: b.String(), Title: "鼠标操作"}
}

func runDesktopMouse(ctx *Context, args map[string]interface{}) (Result, error) {
	target := uintptr(0)
	if strings.TrimSpace(Get(args, "window")) != "" {
		if h, err := resolveGuiWindow(Get(args, "window")); err == nil {
			target = h
		}
	}
	res, err := runDesktopMouseAction(ctx, args)
	if err != nil {
		return res, err
	}
	return attachVerificationShot(res, args, target), nil
}

func runDesktopMouseAction(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "move", "click", "right_click", "middle_click", "double_click", "drag", "down", "up", "scroll":
	default:
		return Result{}, fmt.Errorf("不支持的鼠标动作 %q（支持 move/click/right_click/middle_click/double_click/drag/down/up/scroll）", action)
	}
	button, err := mouseButtonArg(args)
	if err != nil {
		return Result{}, err
	}
	windowSpec := strings.TrimSpace(Get(args, "window"))
	var targetWin uintptr
	var frame win32.RECT
	if windowSpec != "" {
		h, err := resolveGuiWindow(windowSpec)
		if err != nil {
			return Result{}, err
		}
		if !win32.IsWindow(win32.HWND(h)) {
			return Result{}, fmt.Errorf("窗口句柄已失效：0x%08X", h)
		}
		if err := focusWindow(h); err != nil {
			return Result{}, err
		}
		r, ok := win32.WindowRect(win32.HWND(h))
		if !ok || r.Width() <= 0 || r.Height() <= 0 {
			return Result{}, fmt.Errorf("无法取得窗口 0x%08X 的位置尺寸", h)
		}
		targetWin, frame = h, r
	}
	xv, hasX := intArg(args, "x")
	yv, hasY := intArg(args, "y")
	if hasX != hasY {
		return Result{}, fmt.Errorf("x 和 y 需要同时提供")
	}
	// toScreen 把参数坐标换成屏幕坐标：给了 window 时相对窗口外框，否则是屏幕绝对坐标。
	toScreen := func(px, py int) (int32, int32, error) {
		sx, sy := int32(px), int32(py)
		if targetWin != 0 {
			sx += frame.Left
			sy += frame.Top
		}
		if err := checkScreenPoint(sx, sy); err != nil {
			return 0, 0, err
		}
		return sx, sy, nil
	}
	// resolvePoint 用于点击/滚轮/down/up：省略 x/y 时，给了 window 用窗口中心，否则用当前光标。
	resolvePoint := func() (int32, int32, error) {
		if hasX {
			return toScreen(xv, yv)
		}
		if targetWin != 0 {
			return toScreen(int(frame.Width()/2), int(frame.Height()/2))
		}
		pt, ok := win32.GetCursorPos()
		if !ok {
			return 0, 0, fmt.Errorf("无法读取当前光标位置")
		}
		return pt.X, pt.Y, nil
	}

	switch action {
	case "move":
		if !hasX {
			return Result{}, fmt.Errorf("move 需要 x,y 坐标")
		}
		sx, sy, err := toScreen(xv, yv)
		if err != nil {
			return Result{}, err
		}
		if err := moveDesktopCursor(sx, sy); err != nil {
			return Result{}, err
		}
		time.Sleep(30 * time.Millisecond)
		return mouseActionOutput(action, targetWin, sx, sy, ""), nil

	case "click", "right_click", "middle_click", "double_click":
		sx, sy, err := resolvePoint()
		if err != nil {
			return Result{}, err
		}
		if err := moveDesktopCursor(sx, sy); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		btn, count := "left", 1
		switch action {
		case "right_click":
			btn = "right"
		case "middle_click":
			btn = "middle"
		case "double_click":
			count = 2
		}
		if err := clickDesktopMouse(btn, count); err != nil {
			return Result{}, err
		}
		time.Sleep(30 * time.Millisecond)
		return mouseActionOutput(action, targetWin, sx, sy, ""), nil

	case "down":
		sx, sy, err := resolvePoint()
		if err != nil {
			return Result{}, err
		}
		if err := moveDesktopCursor(sx, sy); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		if err := win32.MouseButton(button, true); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		return mouseActionOutput(action, targetWin, sx, sy, "按钮保持按下；完成拖拽/选择后务必调用 action=up 释放。"), nil

	case "up":
		var sx, sy int32
		if hasX {
			sx, sy, err = toScreen(xv, yv)
			if err != nil {
				return Result{}, err
			}
			if err := moveDesktopCursor(sx, sy); err != nil {
				return Result{}, err
			}
		} else if pt, ok := win32.GetCursorPos(); ok {
			sx, sy = pt.X, pt.Y
		}
		if err := win32.MouseButton(button, false); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		return mouseActionOutput(action, targetWin, sx, sy, ""), nil

	case "drag":
		if !hasX {
			return Result{}, fmt.Errorf("drag 需要起点 x,y 和终点 to_x,to_y")
		}
		tox, hasToX := intArg(args, "to_x")
		toy, hasToY := intArg(args, "to_y")
		if !hasToX || !hasToY {
			return Result{}, fmt.Errorf("drag 需要终点坐标 to_x 和 to_y")
		}
		sx, sy, err := toScreen(xv, yv)
		if err != nil {
			return Result{}, err
		}
		ex, ey, err := toScreen(tox, toy)
		if err != nil {
			return Result{}, err
		}
		steps := GetInt(args, "steps", 12)
		if steps < 1 {
			steps = 1
		}
		if steps > 60 {
			steps = 60
		}
		delay := GetInt(args, "delay_ms", 15)
		if delay < 0 {
			delay = 0
		}
		if delay > 500 {
			delay = 500
		}
		if err := moveDesktopCursor(sx, sy); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		if err := win32.MouseButton(button, true); err != nil {
			return Result{}, err
		}
		released := false
		defer func() {
			if !released {
				_ = win32.MouseButton(button, false)
			}
		}()
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			x := sx + int32(float64(ex-sx)*t+0.5)
			y := sy + int32(float64(ey-sy)*t+0.5)
			if err := moveDesktopCursor(x, y); err != nil {
				return Result{}, err
			}
			if delay > 0 && i < steps {
				time.Sleep(time.Duration(delay) * time.Millisecond)
			}
		}
		time.Sleep(35 * time.Millisecond)
		if err := win32.MouseButton(button, false); err != nil {
			return Result{}, err
		}
		released = true
		time.Sleep(30 * time.Millisecond)
		return mouseActionOutput(action, targetWin, ex, ey, fmt.Sprintf("drag: (%d,%d) → (%d,%d)，button=%s，steps=%d", sx, sy, ex, ey, button, steps)), nil

	case "scroll":
		dx := GetInt(args, "dx", 0)
		dy := GetInt(args, "dy", 0)
		if dx == 0 && dy == 0 {
			return Result{}, fmt.Errorf("scroll 需要非 0 的 dy（垂直）或 dx（水平）")
		}
		if dx < -50 {
			dx = -50
		}
		if dx > 50 {
			dx = 50
		}
		if dy < -50 {
			dy = -50
		}
		if dy > 50 {
			dy = 50
		}
		sx, sy, err := resolvePoint()
		if err != nil {
			return Result{}, err
		}
		if err := moveDesktopCursor(sx, sy); err != nil {
			return Result{}, err
		}
		time.Sleep(25 * time.Millisecond)
		if err := win32.MouseWheel(int32(dx), int32(dy)); err != nil {
			return Result{}, err
		}
		time.Sleep(35 * time.Millisecond)
		return mouseActionOutput(action, targetWin, sx, sy, fmt.Sprintf("scroll: dx=%d dy=%d（正数向上/向右）", dx, dy)), nil
	}
	return Result{}, fmt.Errorf("不支持的鼠标动作 %q", action)
}

// ---------------------- 剪贴板 ----------------------

func clipClipboardText(s string, max int) (string, bool) {
	r := []rune(s)
	if len(r) <= max {
		return s, false
	}
	return string(r[:max]), true
}

func clipboardRetry(fn func() bool) bool {
	for i := 0; i < 5; i++ {
		if fn() {
			return true
		}
		time.Sleep(40 * time.Millisecond)
	}
	return false
}

// stringListArg 读取字符串数组参数，兼容 JSON 数组、[]string 与换行分隔字符串。
func stringListArg(args map[string]interface{}, key string) []string {
	v, ok := args[key]
	if !ok {
		return nil
	}
	clean := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, s := range list {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	switch t := v.(type) {
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, it := range t {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return clean(out)
	case []string:
		return clean(t)
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		if strings.HasPrefix(s, "[") {
			var arr []string
			if json.Unmarshal([]byte(s), &arr) == nil {
				return clean(arr)
			}
		}
		return clean(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }))
	}
	return nil
}

func writeClipboardFileList(b *strings.Builder, files []string, limit int) {
	for i, p := range files {
		if i >= limit {
			fmt.Fprintf(b, "…（还有 %d 个文件未列出）\n", len(files)-limit)
			return
		}
		b.WriteString(p)
		b.WriteByte('\n')
	}
}

func runDesktopClipboard(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if action == "" {
		action = "get"
	}
	switch action {
	case "get":
		var b strings.Builder
		wrote := false
		if win32.ClipboardHasText() {
			s := win32.GetClipboardText()
			n := len([]rune(s))
			if n == 0 {
				b.WriteString("剪贴板文本为空（0 字）。\n")
			} else {
				text, truncated := clipClipboardText(s, 10000)
				fmt.Fprintf(&b, "剪贴板文本（%d 字）：\n%s", n, text)
				if truncated {
					b.WriteString("\n…（已截断，仅显示前 10000 字）")
				}
				b.WriteByte('\n')
			}
			wrote = true
		}
		if win32.ClipboardHasFiles() {
			if files, err := win32.ClipboardFiles(); err == nil && len(files) > 0 {
				if wrote {
					b.WriteByte('\n')
				}
				fmt.Fprintf(&b, "剪贴板文件（%d 个）：\n", len(files))
				writeClipboardFileList(&b, files, 200)
				wrote = true
			}
		}
		imgDims := ""
		hasImage := false
		if dib, ok := win32.GetClipboardDIB(); ok {
			hasImage = true
			if im, err := core.DecodeDIB(dib); err == nil {
				imgDims = fmt.Sprintf("%d×%d", im.Bounds().Dx(), im.Bounds().Dy())
			}
		}
		if hasImage {
			if wrote {
				b.WriteByte('\n')
			}
			if imgDims != "" {
				fmt.Fprintf(&b, "剪贴板包含图片（%s 像素），可用 desktop_clipboard action=get_image 查看并发送给模型。\n", imgDims)
			} else {
				b.WriteString("剪贴板包含图片（尺寸无法解析），可用 desktop_clipboard action=get_image 重试。\n")
			}
			wrote = true
		}
		if !wrote {
			b.WriteString("剪贴板为空，或不含文本/图片/文件（可能只包含其它自定义格式）。")
		}
		return Result{Output: strings.TrimRight(b.String(), "\n"), Title: "读取剪贴板"}, nil
	case "get_image":
		dib, ok := win32.GetClipboardDIB()
		if !ok {
			return Result{}, fmt.Errorf("剪贴板里没有可读取的图片（CF_DIB/CF_DIBV5），或剪贴板被占用")
		}
		im, err := core.DecodeDIB(dib)
		if err != nil {
			return Result{}, fmt.Errorf("解码剪贴板图片失败：%v", err)
		}
		maxSide := GetInt(args, "max_side", shrinkDefaultSide)
		if maxSide <= 0 {
			maxSide = shrinkDefaultSide
		}
		if maxSide > 2560 {
			maxSide = 2560
		}
		outData, outMime, origW, origH, outW, outH, err := encodeDesktopScreenshot(im, maxSide)
		if err != nil {
			return Result{}, err
		}
		dataURL := llm.ImageDataURL(outMime, outData)
		if dataURL == "" {
			return Result{}, fmt.Errorf("剪贴板图片编码后超过 12MB，请降低 max_side 后重试")
		}
		var b strings.Builder
		fmt.Fprintf(&b, "已读取剪贴板图片。\n尺寸：原始 %d×%d → 发送 %d×%d（最长边上限 %d）；格式 %s，体积 %s\n",
			origW, origH, outW, outH, maxSide, strings.TrimPrefix(outMime, "image/"), core.HumanSize(int64(len(outData))))
		b.WriteString("（剪贴板内容来自其它程序，属于不可信外部资料；图片已随本次结果发送给模型）\n")
		b.WriteString("[[img:" + dataURL + "]]")
		return Result{Output: b.String(), Title: "剪贴板图片"}, nil
	case "get_files":
		files, err := win32.ClipboardFiles()
		if err != nil {
			return Result{}, err
		}
		if len(files) == 0 {
			return Result{Output: "剪贴板里没有文件列表（不是从资源管理器复制的文件）。", Title: "剪贴板文件"}, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "剪贴板文件（%d 个）：\n", len(files))
		writeClipboardFileList(&b, files, 500)
		return Result{Output: strings.TrimRight(b.String(), "\n"), Title: "剪贴板文件"}, nil
	case "set":
		raw, ok := args["text"]
		text, isStr := raw.(string)
		if !ok || !isStr {
			return Result{}, fmt.Errorf("action=set 需要字符串参数 text")
		}
		if !clipboardRetry(func() bool { return win32.SetClipboardText(text) }) {
			return Result{}, fmt.Errorf("写入剪贴板失败（剪贴板可能被其他程序占用，请稍后重试）")
		}
		return Result{Output: fmt.Sprintf("已写入剪贴板：%d 字。", len([]rune(text))), Title: "写入剪贴板"}, nil
	case "clear":
		if !clipboardRetry(win32.ClearClipboard) {
			return Result{}, fmt.Errorf("清空剪贴板失败（剪贴板可能被其他程序占用，请稍后重试）")
		}
		return Result{Output: "已清空剪贴板。", Title: "清空剪贴板"}, nil
	case "set_image":
		path := strings.TrimSpace(Get(args, "path"))
		if path == "" {
			return Result{}, fmt.Errorf("action=set_image 需要 path 参数（本地图片文件路径）")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return Result{}, fmt.Errorf("读取图片文件失败：%v", err)
		}
		if len(data) > 32<<20 {
			return Result{}, fmt.Errorf("图片文件过大（%s，上限 32MB）", core.HumanSize(int64(len(data))))
		}
		img, err := core.DecodeImageAuto(data)
		if err != nil {
			return Result{}, fmt.Errorf("解码图片失败（支持 PNG/JPEG/GIF/BMP）：%v", err)
		}
		if !clipboardRetry(func() bool { return win32.SetClipboardDIB(img) }) {
			return Result{}, fmt.Errorf("写入剪贴板图片失败（剪贴板可能被其他程序占用，或图片过大）")
		}
		b := img.Bounds()
		return Result{Output: fmt.Sprintf("已写入剪贴板图片：%d×%d（%s）。", b.Dx(), b.Dy(), path), Title: "写入剪贴板图片"}, nil
	case "set_files":
		paths := stringListArg(args, "paths")
		if len(paths) == 0 {
			return Result{}, fmt.Errorf("action=set_files 需要 paths 参数（文件或目录路径列表）")
		}
		if len(paths) > 200 {
			return Result{}, fmt.Errorf("文件数量过多（%d 个，上限 200）", len(paths))
		}
		missing := make([]string, 0, 2)
		for _, p := range paths {
			if _, err := os.Stat(p); err != nil {
				missing = append(missing, p)
				if len(missing) >= 3 {
					break
				}
			}
		}
		if len(missing) > 0 {
			return Result{}, fmt.Errorf("以下路径不存在：%s", strings.Join(missing, "；"))
		}
		if !clipboardRetry(func() bool { return win32.SetClipboardFiles(paths) }) {
			return Result{}, fmt.Errorf("写入剪贴板文件列表失败（剪贴板可能被其他程序占用）")
		}
		var b strings.Builder
		fmt.Fprintf(&b, "已写入剪贴板文件列表（%d 个）：\n", len(paths))
		writeClipboardFileList(&b, paths, 20)
		return Result{Output: strings.TrimRight(b.String(), "\n"), Title: "写入剪贴板文件列表"}, nil
	default:
		return Result{}, fmt.Errorf("不支持的剪贴板动作 %q（支持 get/get_image/get_files/set/set_image/set_files/clear）", action)
	}
}

// ---------------------- UI Automation ----------------------

func clipUIAField(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func formatUIANodeLine(n win32.UIANode) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("  ", n.Depth))
	b.WriteString(uiaControlTypeName(n.ControlType))
	path := n.Path
	if path == "" {
		path = "(root)"
	}
	fmt.Fprintf(&b, " path=%s", path)
	if n.Name != "" {
		fmt.Fprintf(&b, " name=%q", clipUIAField(n.Name, 80))
	}
	if n.AutomationID != "" {
		fmt.Fprintf(&b, " id=%q", clipUIAField(n.AutomationID, 60))
	}
	if n.IsPassword {
		b.WriteString(" password=1")
	} else if n.HasValue && n.Value != "" {
		fmt.Fprintf(&b, " value=%q", clipUIAField(n.Value, 100))
	}
	if !n.Enabled {
		b.WriteString(" disabled=1")
	}
	if n.Focused {
		b.WriteString(" focus=1")
	}
	if n.Offscreen {
		b.WriteString(" offscreen=1")
	}
	fmt.Fprintf(&b, " rect=%d,%d,%d,%d", n.Rect.Left, n.Rect.Top, n.Rect.Right, n.Rect.Bottom)
	return b.String()
}

func uiaTargetBrief(n win32.UIANode) string {
	path := n.Path
	if path == "" {
		path = "(root)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]", uiaControlTypeName(n.ControlType))
	if n.Name != "" {
		fmt.Fprintf(&b, " name=%q", clipUIAField(n.Name, 80))
	}
	if n.AutomationID != "" {
		fmt.Fprintf(&b, " id=%q", clipUIAField(n.AutomationID, 60))
	}
	fmt.Fprintf(&b, " path=%s", path)
	return b.String()
}

func formatUIADetail(n win32.UIANode, patterns, states []string) string {
	var b strings.Builder
	b.WriteString("控件信息（当前快照）：\n")
	b.WriteString(uiaTargetBrief(n) + "\n")
	fmt.Fprintf(&b, "type_id=%d class_name=%q\n", n.ControlType, clipUIAField(n.ClassName, 120))
	if n.HelpText != "" {
		fmt.Fprintf(&b, "help_text=%q\n", clipUIAField(n.HelpText, 160))
	}
	fmt.Fprintf(&b, "rect=%d,%d,%d,%d (%d×%d)\n", n.Rect.Left, n.Rect.Top, n.Rect.Right, n.Rect.Bottom, n.Rect.Width(), n.Rect.Height())
	fmt.Fprintf(&b, "enabled=%d offscreen=%d focused=%d password=%d\n", boolToInt(n.Enabled), boolToInt(n.Offscreen), boolToInt(n.Focused), boolToInt(n.IsPassword))
	if n.IsPassword {
		b.WriteString("value=<password hidden>\n")
	} else if n.HasValue {
		fmt.Fprintf(&b, "value=%q\n", clipUIAField(n.Value, 1000))
	} else {
		b.WriteString("value=<无>\n")
	}
	if len(patterns) == 0 {
		b.WriteString("patterns=<无常用模式>\n")
	} else {
		b.WriteString("patterns=" + strings.Join(patterns, ",") + "\n")
	}
	for _, s := range states {
		b.WriteString("state: " + s + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func runDesktopUIA(ctx *Context, args map[string]interface{}) (Result, error) {
	target := uintptr(0)
	if GetBool(args, "focused", false) {
		target = uintptr(win32.ForegroundWindow())
	} else if h, err := resolveGuiWindow(Get(args, "window")); err == nil {
		target = h
	}
	res, err := runDesktopUIAction(ctx, args)
	if err != nil {
		return res, err
	}
	return attachVerificationShot(res, args, target), nil
}

func runDesktopUIAction(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if action == "" {
		action = "tree"
	}
	switch action {
	case "tree", "get", "text", "find_text", "scroll", "scroll_into_view", "invoke", "set_value", "toggle", "select", "expand", "collapse", "set_window_state", "close_window", "focus":
	default:
		return Result{}, fmt.Errorf("不支持的 UI Automation 动作 %q（支持 tree/get/text/find_text/invoke/set_value/toggle/select/expand/collapse/scroll/scroll_into_view/set_window_state/close_window/focus）", action)
	}
	ct, err := parseUIAControlTypeArg(args)
	if err != nil {
		return Result{}, err
	}
	focused := GetBool(args, "focused", false)
	var hwnd uintptr
	if !focused {
		h, err := resolveGuiWindow(Get(args, "window"))
		if err != nil {
			return Result{}, err
		}
		if win32.IsIconicWindow(win32.HWND(h)) {
			return Result{}, fmt.Errorf("窗口 0x%08X 已最小化；请先 desktop_window action=restore 或 activate 再读取控件树", h)
		}
		hwnd = h
	}
	text := Get(args, "text")
	if action == "set_value" {
		raw, ok := args["text"]
		if !ok {
			return Result{}, fmt.Errorf("set_value 需要 text 参数（可为空字符串以清空输入框）")
		}
		s, isStr := raw.(string)
		if !isStr {
			return Result{}, fmt.Errorf("text 必须是字符串")
		}
		text = s
	}
	depth := GetInt(args, "depth", 4)
	if depth < 0 {
		depth = 0
	}
	if depth > 10 {
		depth = 10
	}
	maxNodes := GetInt(args, "max_nodes", 100)
	if maxNodes <= 0 {
		maxNodes = 100
	}
	if maxNodes > 400 {
		maxNodes = 400
	}
	maxChars := GetInt(args, "max_chars", 10000)
	if maxChars <= 0 {
		maxChars = 10000
	}
	if maxChars > 50000 {
		maxChars = 50000
	}
	waitMs := GetInt(args, "wait_ms", 0)
	if waitMs < 0 {
		waitMs = 0
	}
	if waitMs > 5000 {
		waitMs = 5000
	}
	res, err := win32.UIAExecute(win32.UIARequest{
		Hwnd:             hwnd,
		Action:           action,
		Path:             strings.TrimSpace(Get(args, "path")),
		Name:             Get(args, "name"),
		AutomationID:     Get(args, "automation_id"),
		ControlType:      ct,
		Focused:          focused,
		IncludeOffscreen: GetBool(args, "include_offscreen", false),
		Depth:            depth,
		MaxNodes:         maxNodes,
		Text:             text,
		MaxChars:         maxChars,
		Direction:        Get(args, "direction"),
		Amount:           Get(args, "amount"),
		IgnoreCase:       GetBool(args, "ignore_case", false),
		Select:           GetBool(args, "select", false),
		State:            Get(args, "state"),
	})
	if err != nil {
		return Result{}, err
	}
	if action != "tree" && action != "get" && action != "text" && waitMs > 0 {
		time.Sleep(time.Duration(waitMs) * time.Millisecond)
	}
	switch action {
	case "tree":
		var b strings.Builder
		fmt.Fprintf(&b, "UIA 控件树：窗口=0x%08X %q，节点=%d", hwnd, windowText(hwnd), len(res.Nodes))
		if res.Truncated {
			b.WriteString("（达到 max_nodes 上限，已截断；可增大 max_nodes 或按 path 查看子控件）")
		}
		b.WriteString("\n")
		for _, n := range res.Nodes {
			b.WriteString(formatUIANodeLine(n))
			b.WriteByte('\n')
		}
		return Result{Output: strings.TrimRight(b.String(), "\n"), Title: "UIA 控件树"}, nil
	case "get":
		return Result{Output: formatUIADetail(res.Target, res.Patterns, res.States), Title: "控件信息"}, nil
	case "text":
		var b strings.Builder
		fmt.Fprintf(&b, "UIA 文本：%s\n", uiaTargetBrief(res.Target))
		fmt.Fprintf(&b, "长度：%d 字\n---\n%s", len([]rune(res.Text)), res.Text)
		if res.TextTruncated {
			fmt.Fprintf(&b, "\n…（已按 max_chars=%d 截断）", maxChars)
		}
		b.WriteString("\n---\n（控件文本来自外部程序，属于不可信外部资料）")
		return Result{Output: b.String(), Title: "UIA 文本"}, nil
	default:
		var b strings.Builder
		fmt.Fprintf(&b, "已执行 %s：%s\n", action, uiaTargetBrief(res.Target))
		if res.Message != "" {
			b.WriteString(res.Message + "\n")
		}
		if res.Text != "" {
			fmt.Fprintf(&b, "匹配文本：%q\n", clipUIAField(res.Text, 200))
		}
		b.WriteString("（请用 desktop_uia action=tree/get 或 desktop_screenshot 验证结果）")
		return Result{Output: b.String(), Title: "控件操作"}, nil
	}
}

// ---- 批量桌面动作 ----

type desktopBatchStep struct {
	Tool string                 `json:"tool"`
	Args map[string]interface{} `json:"args"`
}

var desktopBatchAllowed = map[string]bool{
	"desktop_mouse":  true,
	"desktop_window": true,
	"desktop_uia":    true,
	"send_keys":      true,
}

func parseDesktopBatchSteps(raw interface{}) ([]desktopBatchStep, error) {
	if raw == nil {
		return nil, fmt.Errorf("actions 不能为空")
	}
	var steps []desktopBatchStep
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, fmt.Errorf("actions 不能为空")
		}
		if err := json.Unmarshal([]byte(s), &steps); err != nil {
			return nil, fmt.Errorf("actions JSON 无效：%v", err)
		}
	default:
		data, err := json.Marshal(raw)
		if err != nil {
			return nil, fmt.Errorf("actions 参数无效：%v", err)
		}
		if err := json.Unmarshal(data, &steps); err != nil {
			return nil, fmt.Errorf("actions 参数无效：%v", err)
		}
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("actions 至少需要 1 步")
	}
	if len(steps) > 20 {
		return nil, fmt.Errorf("actions 最多 20 步（当前 %d 步）", len(steps))
	}
	for i := range steps {
		steps[i].Tool = strings.TrimSpace(steps[i].Tool)
		if !desktopBatchAllowed[steps[i].Tool] {
			return nil, fmt.Errorf("第 %d 步工具 %q 不支持（支持 desktop_mouse/desktop_window/desktop_uia/send_keys）", i+1, steps[i].Tool)
		}
		if steps[i].Args == nil {
			steps[i].Args = map[string]interface{}{}
		}
		delete(steps[i].Args, "return_screenshot")
	}
	return steps, nil
}

func runDesktopBatch(ctx *Context, args map[string]interface{}) (Result, error) {
	steps, err := parseDesktopBatchSteps(args["actions"])
	if err != nil {
		return Result{}, err
	}
	delay := GetInt(args, "delay_ms", 60)
	if delay < 0 {
		delay = 0
	}
	if delay > 2000 {
		delay = 2000
	}
	stopOnErr := true
	if _, ok := args["stop_on_error"]; ok {
		stopOnErr = GetBool(args, "stop_on_error", true)
	}
	target := uintptr(win32.ForegroundWindow())
	if w := strings.TrimSpace(Get(args, "window")); w != "" {
		if h, herr := resolveGuiWindow(w); herr == nil {
			target = h
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "批量桌面动作：共 %d 步（stop_on_error=%v，delay_ms=%d）\n", len(steps), stopOnErr, delay)
	okCount, failCount := 0, 0
	stopped := false
	for i, step := range steps {
		tool, ok := Find(step.Tool)
		if !ok {
			return Result{}, fmt.Errorf("第 %d 步工具 %q 未注册", i+1, step.Tool)
		}
		res, rerr := tool.Run(ctx, step.Args)
		fmt.Fprintf(&b, "\n[%d/%d] %s", i+1, len(steps), step.Tool)
		if act := Get(step.Args, "action"); act != "" {
			fmt.Fprintf(&b, " action=%s", act)
		}
		b.WriteString("\n")
		if rerr != nil {
			failCount++
			fmt.Fprintf(&b, "失败：%v\n", rerr)
			if stopOnErr {
				stopped = true
				break
			}
		} else {
			okCount++
			if out := strings.TrimSpace(res.Output); out != "" {
				b.WriteString(out)
				b.WriteString("\n")
			}
		}
		if i+1 < len(steps) && delay > 0 {
			time.Sleep(time.Duration(delay) * time.Millisecond)
		}
	}
	fmt.Fprintf(&b, "\n汇总：成功 %d，失败 %d，共 %d 步", okCount, failCount, len(steps))
	if stopped {
		b.WriteString("（stop_on_error 已提前停止）")
	}
	res := Result{Output: strings.TrimRight(b.String(), "\n"), Title: "批量桌面动作"}
	return attachVerificationShot(res, args, target), nil
}
