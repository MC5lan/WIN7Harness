package webchat

import (
	"encoding/base64"
	"encoding/json"
	"os"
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

func TestIsInlineText(t *testing.T) {
	if !isInlineText([]byte("hello\nworld")) {
		t.Fatal("utf8 text should be inline")
	}
	if isInlineText([]byte{0x00, 0x01, 0xff}) {
		t.Fatal("binary should not be inline")
	}
}
