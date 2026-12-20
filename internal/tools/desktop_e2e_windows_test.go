//go:build windows

package tools

import (
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/ocr"
	"win7harness/internal/win32"
)

// 这批 E2E 需要交互桌面；由 CI 的 windows job 显式设置 W7H_DESKTOP_E2E=1 运行。
func desktopE2EGate(t *testing.T) {
	t.Helper()
	if os.Getenv("W7H_DESKTOP_E2E") != "1" {
		t.Skip("未设置 W7H_DESKTOP_E2E=1，跳过桌面 E2E")
	}
}

func startDesktopE2EWindow(t *testing.T, title string) uintptr {
	t.Helper()
	script := `Add-Type -AssemblyName System.Windows.Forms
$f = New-Object System.Windows.Forms.Form
$f.Text = '` + title + `'
$f.Width = 520; $f.Height = 320
$t = New-Object System.Windows.Forms.TextBox
$t.Text = 'e2e-hello-text'
$t.Left = 20; $t.Top = 20; $t.Width = 360
$b = New-Object System.Windows.Forms.Button
$b.Text = 'OK'
$b.Left = 20; $b.Top = 70; $b.Width = 100
$f.Controls.Add($t); $f.Controls.Add($b)
[System.Windows.Forms.Application]::Run($f)`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err := cmd.Start(); err != nil {
		t.Skipf("无法启动 PowerShell 测试窗体：%v", err)
	}
	closed := false
	closeProc := func() {
		if closed || cmd.Process == nil {
			return
		}
		closed = true
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	t.Cleanup(closeProc)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if h, err := resolveGuiWindow(title); err == nil && h != 0 {
			time.Sleep(300 * time.Millisecond)
			return h
		}
		time.Sleep(150 * time.Millisecond)
	}
	closeProc()
	t.Skip("当前会话没有可用的交互桌面（测试窗体未出现）")
	return 0
}

func TestDesktopE2EScreenshotUIAAndBatch(t *testing.T) {
	desktopE2EGate(t)
	title := "W7H Desktop E2E"
	hwnd := startDesktopE2EWindow(t, title)

	res, err := runDesktopScreenshot(nil, map[string]interface{}{
		"window": title, "annotate": true, "max_side": float64(800),
	})
	if err != nil {
		t.Fatalf("annotate screenshot: %v", err)
	}
	for _, want := range []string{"可交互控件标注", "Button", "Edit", "screen_rect=", "[[img:data:image/"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("annotate 输出缺少 %q：\n%s", want, res.Output)
		}
	}

	treeRes, err := runDesktopUIA(nil, map[string]interface{}{
		"window": title, "action": "tree", "return_screenshot": true,
	})
	if err != nil {
		t.Fatalf("uia tree: %v", err)
	}
	if !strings.Contains(treeRes.Output, "动作后验证截图") || !strings.Contains(treeRes.Output, "[[img:data:image/") {
		t.Fatalf("uia tree return_screenshot 未附截图：\n%s", treeRes.Output)
	}
	editPath := ""
	for _, line := range strings.Split(treeRes.Output, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Edit path=") {
			fields := strings.Fields(trimmed)
			for _, f := range fields {
				if strings.HasPrefix(f, "path=") {
					editPath = strings.TrimPrefix(f, "path=")
				}
			}
		}
	}
	if editPath == "" {
		t.Fatalf("tree 输出里找不到 Edit 控件 path：\n%s", treeRes.Output)
	}
	textRes, err := runDesktopUIA(nil, map[string]interface{}{
		"window": title, "action": "text", "path": editPath, "max_chars": float64(100),
	})
	if err != nil {
		t.Fatalf("uia text（ValuePattern 回退）: %v", err)
	}
	if !strings.Contains(textRes.Output, "e2e-hello-text") {
		t.Fatalf("uia text 内容不符：\n%s", textRes.Output)
	}

	batchRes, err := runDesktopBatch(nil, map[string]interface{}{
		"window":            title,
		"return_screenshot": true,
		"delay_ms":          float64(20),
		"actions": []interface{}{
			map[string]interface{}{"tool": "desktop_uia", "args": map[string]interface{}{"action": "tree", "window": title}},
			map[string]interface{}{"tool": "desktop_uia", "args": map[string]interface{}{"action": "get", "window": title, "path": editPath}},
		},
	})
	if err != nil {
		t.Fatalf("desktop_batch: %v", err)
	}
	for _, want := range []string{"批量桌面动作：共 2 步", "汇总：成功 2，失败 0", "动作后验证截图", "[[img:data:image/"} {
		if !strings.Contains(batchRes.Output, want) {
			t.Fatalf("batch 输出缺少 %q：\n%s", want, batchRes.Output)
		}
	}
	if win32.IsWindow(win32.HWND(hwnd)) == false {
		t.Log("测试窗口已提前关闭")
	}
}

func TestDesktopE2EOCR(t *testing.T) {
	desktopE2EGate(t)
	if st := ocr.Probe(); !st.Available {
		t.Skipf("OCR 资产未就绪：%s", st.Reason)
	}
	title := "W7H Desktop OCR E2E"
	script := `Add-Type -AssemblyName System.Windows.Forms
$f = New-Object System.Windows.Forms.Form
$f.Text = '` + title + `'
$f.Width = 700; $f.Height = 380
$l1 = New-Object System.Windows.Forms.Label
$l1.Text = 'HELLO OCR 123'
$l1.Font = New-Object System.Drawing.Font('Arial', 28, [System.Drawing.FontStyle]::Bold)
$l1.Left = 30; $l1.Top = 30; $l1.Width = 600; $l1.Height = 70
$l2 = New-Object System.Windows.Forms.Label
$l2.Text = 'Save Document'
$l2.Font = New-Object System.Drawing.Font('Arial', 20)
$l2.Left = 30; $l2.Top = 130; $l2.Width = 500; $l2.Height = 50
$btn = New-Object System.Windows.Forms.Button
$btn.Text = 'OK'
$btn.Left = 30; $btn.Top = 210; $btn.Width = 120; $btn.Height = 40
$f.Controls.Add($l1); $f.Controls.Add($l2); $f.Controls.Add($btn)
[System.Windows.Forms.Application]::Run($f)`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-Command", script)
	if err := cmd.Start(); err != nil {
		t.Skipf("无法启动 OCR 测试窗体：%v", err)
	}
	closed := false
	closeProc := func() {
		if !closed && cmd.Process != nil {
			closed = true
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}
	t.Cleanup(closeProc)
	var hwnd uintptr
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if h, err := resolveGuiWindow(title); err == nil && h != 0 {
			hwnd = h
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if hwnd == 0 {
		closeProc()
		t.Skip("当前会话没有可用的交互桌面（OCR 测试窗体未出现）")
	}
	time.Sleep(500 * time.Millisecond)
	res, err := runDesktopScreenshot(nil, map[string]interface{}{
		"window": title, "annotate": true, "ocr": true, "max_side": float64(900),
	})
	if err != nil {
		t.Fatalf("OCR screenshot: %v", err)
	}
	if !strings.Contains(res.Output, "可交互控件标注") || !strings.Contains(res.Output, "OCR 文本标注") || !strings.Contains(res.Output, "[[img:data:image/") {
		t.Fatalf("标注+OCR 截图输出缺少 UIA/OCR 清单或图片：\n%s", res.Output)
	}
	low := strings.ToLower(res.Output)
	if !strings.Contains(low, "hello") && !strings.Contains(low, "save") {
		t.Fatalf("OCR 未识别出测试文本：\n%s", res.Output)
	}
}

func TestDesktopE2EClipboardRoundTrip(t *testing.T) {
	desktopE2EGate(t)
	if win32.HasClipboardImage() || win32.ClipboardHasFiles() {
		t.Skip("剪贴板已有图片/文件，跳过避免覆盖用户内容")
	}
	hadText := win32.ClipboardHasText()
	origText := ""
	if hadText {
		origText = win32.GetClipboardText()
	}
	t.Cleanup(func() {
		if hadText {
			clipboardRetry(func() bool { return win32.SetClipboardText(origText) })
		}
	})

	if _, err := runDesktopClipboard(nil, map[string]interface{}{"action": "set", "text": "e2e-clip-text"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	res, err := runDesktopClipboard(nil, map[string]interface{}{"action": "get"})
	if err != nil || !strings.Contains(res.Output, "e2e-clip-text") {
		t.Fatalf("get: %v %q", err, res.Output)
	}

	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	png, err := core.EncodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(dir, "e2e.png")
	if err := os.WriteFile(imgPath, png, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runDesktopClipboard(nil, map[string]interface{}{"action": "set_image", "path": imgPath}); err != nil {
		t.Fatalf("set_image: %v", err)
	}
	if res, err := runDesktopClipboard(nil, map[string]interface{}{"action": "get_image"}); err != nil || !strings.Contains(res.Output, "[[img:data:image/") {
		t.Fatalf("get_image: %v %q", err, res.Output)
	}

	f1 := filepath.Join(dir, "a.txt")
	f2 := filepath.Join(dir, "b.txt")
	_ = os.WriteFile(f1, []byte("a"), 0o644)
	_ = os.WriteFile(f2, []byte("b"), 0o644)
	if _, err := runDesktopClipboard(nil, map[string]interface{}{"action": "set_files", "paths": []interface{}{f1, f2}}); err != nil {
		t.Fatalf("set_files: %v", err)
	}
	if res, err := runDesktopClipboard(nil, map[string]interface{}{"action": "get_files"}); err != nil || !strings.Contains(res.Output, f1) || !strings.Contains(res.Output, f2) {
		t.Fatalf("get_files: %v %q", err, res.Output)
	}
	if _, err := runDesktopClipboard(nil, map[string]interface{}{"action": "clear"}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if win32.ClipboardHasText() || win32.HasClipboardImage() || win32.ClipboardHasFiles() {
		t.Fatal("clear 后剪贴板仍非空")
	}
}
