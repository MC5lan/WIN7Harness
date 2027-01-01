//go:build windows

package webchat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func makeTestPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestParseLocalTarget(t *testing.T) {
	wd := t.TempDir()
	cases := []struct {
		raw  string
		want string
		err  bool
	}{
		{"docs/report.md", filepath.Join(wd, "docs", "report.md"), false},
		{"docs/report.md#L10-L20", filepath.Join(wd, "docs", "report.md"), false},
		{"docs/report.md:42:3", filepath.Join(wd, "docs", "report.md"), false},
		{"file:///C:/tmp/my%20doc.md", filepath.Clean(`C:\tmp\my doc.md`), false},
		{`C:\tmp\a.txt`, filepath.Clean(`C:\tmp\a.txt`), false},
		{`C:\tmp\a.txt"bad`, "", true},
		{"  ", "", true},
	}
	for _, tc := range cases {
		got, err := parseLocalTarget(tc.raw, wd)
		if tc.err {
			if err == nil {
				t.Fatalf("parseLocalTarget(%q) expected error, got %q", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseLocalTarget(%q) unexpected err: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("parseLocalTarget(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestRevealPathAndOpenPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	wd := t.TempDir()
	outside := t.TempDir()
	b := &Backend{
		workDir: wd,
		cfg:     &core.Config{},
		store:   newSessionStore(),
		session: &sessionRecord{ID: "sess-1"},
	}

	var revealed, opened []string
	origReveal, origOpen := revealInExplorerFunc, shellOpenFunc
	revealInExplorerFunc = func(p string) bool { revealed = append(revealed, p); return true }
	shellOpenFunc = func(p string) bool { opened = append(opened, p); return true }
	defer func() { revealInExplorerFunc = origReveal; shellOpenFunc = origOpen }()

	// 工作区内文件：高亮选中。
	doc := filepath.Join(wd, "docs", "report.md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte("# ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.revealPath("docs/report.md#L1-L5"); err != nil {
		t.Fatalf("revealPath rel file: %v", err)
	}
	if len(revealed) != 1 || revealed[0] != doc {
		t.Fatalf("revealed = %v, want [%s]", revealed, doc)
	}

	// 工作区内目录：直接打开文件夹。
	if err := b.revealPath(filepath.Dir(doc)); err != nil {
		t.Fatalf("revealPath dir: %v", err)
	}
	if len(opened) != 1 || opened[0] != filepath.Dir(doc) {
		t.Fatalf("opened = %v, want [%s]", opened, filepath.Dir(doc))
	}

	// 工作区外文件：拒绝。
	extFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(extFile, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.revealPath(extFile); err == nil {
		t.Fatal("expected outside path to be denied")
	}

	// 缺失文件：revealPath 报错；openPath 回退父目录。
	missing := filepath.Join(wd, "docs", "gone.md")
	if err := b.revealPath(missing); err == nil {
		t.Fatal("expected revealPath on missing file to fail")
	}
	opened = nil
	if err := b.openPath(missing); err != nil {
		t.Fatalf("openPath missing fallback: %v", err)
	}
	if len(opened) != 1 || opened[0] != filepath.Dir(missing) {
		t.Fatalf("openPath fallback opened = %v, want [%s]", opened, filepath.Dir(missing))
	}

	// 会话附件目录与全文产物目录允许定位。
	attDir, err := core.EnsureAttachDir("sess-1")
	if err != nil {
		t.Fatal(err)
	}
	attFile := filepath.Join(attDir, "a.png")
	if err := os.WriteFile(attFile, makeTestPNGBytes(t, 4, 4), 0o644); err != nil {
		t.Fatal(err)
	}
	revealed = nil
	if err := b.revealPath(attFile); err != nil {
		t.Fatalf("revealPath attach file: %v", err)
	}
	if len(revealed) != 1 || revealed[0] != attFile {
		t.Fatalf("attach reveal = %v", revealed)
	}

	artPath, err := core.SpillArtifact(wd, "run_command", "output text")
	if err != nil {
		t.Fatal(err)
	}
	revealed = nil
	if err := b.revealPath(artPath); err != nil {
		t.Fatalf("revealPath artifact file: %v", err)
	}
	if len(revealed) != 1 || revealed[0] != artPath {
		t.Fatalf("artifact reveal = %v", revealed)
	}
}

func TestPreviewImagePathsAndSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	wd := t.TempDir()
	outside := t.TempDir()
	store := newSessionStore()
	pngRaw := makeTestPNGBytes(t, 1200, 600)
	b64 := base64.StdEncoding.EncodeToString(pngRaw)

	rec := &sessionRecord{
		ID:    "sess-img",
		Title: "img",
		Messages: []llm.Message{
			{
				Role:    "user",
				Content: "看图\n- 图片「shot.png」：原图「C:\\x\\shot.png」",
				Parts: []llm.Part{
					llm.ImagePart("data:image/png;base64," + b64),
				},
			},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	b := &Backend{
		workDir: wd,
		cfg:     &core.Config{LowMemory: true},
		store:   store,
		session: loaded,
	}

	// 低内存/VM 模式限制预览长边为 1024。
	if got := b.previewMaxSide(); got != 1024 {
		t.Fatalf("previewMaxSide(LowMemory) = %d, want 1024", got)
	}

	// 工作区内 PNG。
	imgPath := filepath.Join(wd, "pic.png")
	if err := os.WriteFile(imgPath, pngRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]interface{}{"path": "pic.png"})
	res, err := b.previewImage(string(req))
	if err != nil {
		t.Fatalf("previewImage workdir: %v", err)
	}
	du, _ := res["data_url"].(string)
	if !strings.HasPrefix(du, "data:image/png;base64,") || res["can_reveal"] != true || res["path"] != imgPath {
		t.Fatalf("unexpected preview result: %+v", res)
	}
	// 验证实际缩放后宽 <= 1024。
	dec, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(du, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(dec))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width > 1024 || cfg.Height > 1024 {
		t.Fatalf("preview not resized: %dx%d", cfg.Width, cfg.Height)
	}

	// 拒绝非图片扩展名与越界路径。
	txtPath := filepath.Join(wd, "note.txt")
	_ = os.WriteFile(txtPath, []byte("hi"), 0o644)
	req, _ = json.Marshal(map[string]interface{}{"path": txtPath})
	if _, err := b.previewImage(string(req)); err == nil {
		t.Fatal("expected non-image to be rejected")
	}
	extImg := filepath.Join(outside, "ext.png")
	_ = os.WriteFile(extImg, pngRaw, 0o644)
	req, _ = json.Marshal(map[string]interface{}{"path": extImg})
	if _, err := b.previewImage(string(req)); err == nil {
		t.Fatal("expected outside image to be rejected")
	}

	// 会话消息索引预览（msg_idx=0, part_idx=0）。
	req, _ = json.Marshal(map[string]interface{}{"session_id": rec.ID, "msg_idx": 0, "part_idx": 0, "name": "shot.png"})
	res, err = b.previewImage(string(req))
	if err != nil {
		t.Fatalf("previewImage session part: %v", err)
	}
	du, _ = res["data_url"].(string)
	if !strings.HasPrefix(du, "data:image/png;base64,") || res["can_reveal"] != true {
		t.Fatalf("unexpected session preview result: %+v", res)
	}

	// 直接通过 w7h-img: 引用预览。
	hist := historyViewAt(loaded.Messages, 0)
	if len(hist) != 1 {
		t.Fatalf("hist len = %d", len(hist))
	}
	imgs, _ := hist[0]["images"].([]map[string]interface{})
	if len(imgs) != 1 || imgs[0]["name"] != "shot.png" {
		t.Fatalf("expected shot.png metadata, got %+v", hist[0]["images"])
	}
	rawJSON, _ := json.Marshal(hist)
	if strings.Contains(string(rawJSON), "data:image/") {
		t.Fatalf("historyView must not leak base64 data URL")
	}
}

func TestHistoryViewAttachesToolImagesWithoutBase64(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "截图"},
		{
			Role: "assistant",
			ToolCalls: []llm.ToolCall{
				{ID: "c1", Function: llm.FunctionCall{Name: "desktop_screenshot", Arguments: "{}"}},
			},
		},
		{Role: "tool", ToolCallID: "c1", Content: "已截取桌面"},
		{
			Role: "user",
			Parts: []llm.Part{
				llm.TextPart("工具返回的图片如下："),
				llm.ImagePart("data:image/png;base64,AAAA"),
			},
		},
	}
	items, start, _, userOffset := historyPage(msgs, 0, 10)
	if start != 0 || userOffset != 0 {
		t.Fatalf("start=%d userOffset=%d", start, userOffset)
	}
	if len(items) != 2 {
		t.Fatalf("len(items)=%d, items=%+v", len(items), items)
	}
	tools, ok := items[1]["tools"].([]map[string]interface{})
	if !ok || len(tools) != 1 {
		t.Fatalf("tools=%+v", items[1]["tools"])
	}
	imgs, ok := tools[0]["images"].([]map[string]interface{})
	if !ok || len(imgs) != 1 || imgs[0]["msg_idx"] != 3 || imgs[0]["part_idx"] != 1 {
		t.Fatalf("tool images=%+v", tools[0]["images"])
	}
	rawJSON, _ := json.Marshal(items)
	if strings.Contains(string(rawJSON), "AAAA") || strings.Contains(string(rawJSON), "data:image/") {
		t.Fatalf("historyPage must not contain base64: %s", string(rawJSON))
	}
}

func TestPreviewFileMarkdownCodeBinaryAndLimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	wd := t.TempDir()
	outside := t.TempDir()
	b := &Backend{
		workDir: wd,
		cfg:     &core.Config{LowMemory: true},
		store:   newSessionStore(),
		session: &sessionRecord{ID: "sess-fp"},
	}

	// Markdown 文件。
	mdPath := filepath.Join(wd, "demo-report.md")
	if err := os.WriteFile(mdPath, []byte("# 标题\n\n- 要点 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]string{"path": "demo-report.md"})
	res, err := b.previewFile(string(req))
	if err != nil {
		t.Fatalf("previewFile md: %v", err)
	}
	if res["kind"] != "markdown" || res["can_open"] != true || !strings.Contains(res["content"].(string), "# 标题") {
		t.Fatalf("unexpected md preview: %+v", res)
	}

	// Go 代码文件。
	goPath := filepath.Join(wd, "main.go")
	if err := os.WriteFile(goPath, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ = json.Marshal(map[string]string{"path": goPath})
	res, err = b.previewFile(string(req))
	if err != nil || res["kind"] != "code" || res["lang"] != "go" {
		t.Fatalf("unexpected go preview: %+v err=%v", res, err)
	}

	// 超出 LowMemory 128 KiB 上限的文本文件被截断。
	bigPath := filepath.Join(wd, "big.txt")
	bigData := bytes.Repeat([]byte("a"), (150 << 10))
	if err := os.WriteFile(bigPath, bigData, 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ = json.Marshal(map[string]string{"path": bigPath})
	res, err = b.previewFile(string(req))
	if err != nil {
		t.Fatalf("previewFile big: %v", err)
	}
	if res["truncated"] != true || len(res["content"].(string)) > (128<<10) {
		t.Fatalf("expected truncated <=128KiB, truncated=%v len=%d", res["truncated"], len(res["content"].(string)))
	}

	// 二进制文件。
	binPath := filepath.Join(wd, "blob.bin")
	if err := os.WriteFile(binPath, []byte{0x01, 0x00, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}
	req, _ = json.Marshal(map[string]string{"path": binPath})
	res, err = b.previewFile(string(req))
	if err != nil || res["kind"] != "binary" {
		t.Fatalf("unexpected binary preview: %+v err=%v", res, err)
	}

	// 目录。
	subDir := filepath.Join(wd, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	req, _ = json.Marshal(map[string]string{"path": subDir})
	res, err = b.previewFile(string(req))
	if err != nil || res["kind"] != "dir" {
		t.Fatalf("unexpected dir preview: %+v err=%v", res, err)
	}

	// 越界文件拒绝。
	extFile := filepath.Join(outside, "nope.md")
	_ = os.WriteFile(extFile, []byte("secret"), 0o644)
	req, _ = json.Marshal(map[string]string{"path": extFile})
	if _, err := b.previewFile(string(req)); err == nil {
		t.Fatal("expected outside file to be rejected")
	}
}

func TestOpenFileDefaultAndOpenFileWithSecurity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	wd := t.TempDir()
	outside := t.TempDir()
	b := &Backend{
		workDir: wd,
		cfg:     &core.Config{},
		store:   newSessionStore(),
		session: &sessionRecord{ID: "sess-open"},
	}

	var opened, openedWith []string
	origOpen, origOpenWith := shellOpenFunc, openWithDialogFunc
	shellOpenFunc = func(p string) bool { opened = append(opened, p); return true }
	openWithDialogFunc = func(p string) bool { openedWith = append(openedWith, p); return true }
	defer func() { shellOpenFunc = origOpen; openWithDialogFunc = origOpenWith }()

	mdPath := filepath.Join(wd, "ok.md")
	_ = os.WriteFile(mdPath, []byte("ok"), 0o644)
	if err := b.openFileDefault("ok.md"); err != nil {
		t.Fatalf("openFileDefault md: %v", err)
	}
	if len(opened) != 1 || opened[0] != mdPath {
		t.Fatalf("opened = %v, want [%s]", opened, mdPath)
	}
	if err := b.openFileWith("ok.md"); err != nil {
		t.Fatalf("openFileWith md: %v", err)
	}
	if len(openedWith) != 1 || openedWith[0] != mdPath {
		t.Fatalf("openedWith = %v, want [%s]", openedWith, mdPath)
	}

	// 高危可执行/脚本后缀禁止直接打开或调用打开方式。
	for _, badName := range []string{"run.bat", "run.ps1", "app.exe", "evil.js", "sc.lnk"} {
		p := filepath.Join(wd, badName)
		_ = os.WriteFile(p, []byte("x"), 0o644)
		opened, openedWith = nil, nil
		if err := b.openFileDefault(p); err == nil {
			t.Fatalf("openFileDefault should reject %s", badName)
		}
		if err := b.openFileWith(p); err == nil {
			t.Fatalf("openFileWith should reject %s", badName)
		}
		if len(opened) != 0 || len(openedWith) != 0 {
			t.Fatalf("dangerous file %s must not invoke shell hooks", badName)
		}
	}

	// 越界与缺失拒绝。
	extFile := filepath.Join(outside, "ext.md")
	_ = os.WriteFile(extFile, []byte("no"), 0o644)
	if err := b.openFileDefault(extFile); err == nil {
		t.Fatal("openFileDefault should reject outside path")
	}
	if err := b.openFileWith(filepath.Join(wd, "missing.md")); err == nil {
		t.Fatal("openFileWith should reject missing file")
	}
}
