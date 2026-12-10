package webchat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestAttachFilesSavesText(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{session: &sessionRecord{ID: "attach-test"}}
	payload, _ := json.Marshal([]attachmentUpload{{
		Index: 3,
		Name:  `..\notes.txt`,
		Data:  base64.StdEncoding.EncodeToString([]byte("hello attachment")),
	}})
	res, err := b.attachFiles(string(payload))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 || len(res.Items) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	item := res.Items[0]
	if item.Index != 3 || item.Kind != "text" || item.Name != `..\notes.txt` {
		t.Fatalf("unexpected item: %+v", item)
	}
	if !strings.HasPrefix(item.Path, core.AttachDir("attach-test")) {
		t.Fatalf("attachment outside session dir: %s", item.Path)
	}
	raw, err := os.ReadFile(item.Path)
	if err != nil || string(raw) != "hello attachment" {
		t.Fatalf("saved content mismatch: %q, %v", raw, err)
	}
	if strings.Contains(strings.ToLower(item.Path), "..") {
		t.Fatalf("path traversal in saved attachment: %s", item.Path)
	}
}

func TestBuildMessageWithAttachments(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{session: &sessionRecord{ID: "attach-build"}}
	p, err := core.SaveAttachmentFile("attach-build", "notes.txt", []byte("attachment body"))
	if err != nil {
		t.Fatal(err)
	}
	text, images, err := b.buildMessageWithAttachments("look", []attachmentRef{{Path: p, Name: "notes.txt", Kind: "text"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 0 || !strings.Contains(text, "look") || !strings.Contains(text, "attachment body") || !strings.Contains(text, "<attachment") {
		t.Fatalf("unexpected message: %q images=%v", text, images)
	}
	if _, _, err := b.buildMessageWithAttachments("x", []attachmentRef{{Path: `C:\Windows\win.ini`, Kind: "text"}}); err == nil {
		t.Fatal("outside attachment path should be rejected")
	}
}

func TestAttachmentOriginReachesMessage(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{session: &sessionRecord{ID: "attach-origin"}}

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(t.TempDir(), "origin.png")
	if err := os.WriteFile(orig, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal([]string{orig})
	res, err := b.attachLocalPaths(string(payload))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 || len(res.Items) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	item := res.Items[0]
	if item.Kind != "image" || item.OriginalPath != orig {
		t.Fatalf("unexpected item: %+v", item)
	}

	text, images, err := b.buildMessageWithAttachments("look", []attachmentRef{{Path: item.Path, Name: item.Name, Kind: item.Kind}})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0] != item.Path {
		t.Fatalf("unexpected images: %v", images)
	}
	if !strings.Contains(text, orig) || !strings.Contains(text, "只读核对用") || !strings.Contains(text, item.Path) {
		t.Fatalf("original path missing from message: %q", text)
	}
}

func TestIsInlineText(t *testing.T) {
	if !isInlineText([]byte("hello\nworld")) {
		t.Fatal("utf8 text should be inline")
	}
	if isInlineText([]byte{0x00, 0x01, 0xff}) {
		t.Fatal("binary should not be inline")
	}
}
