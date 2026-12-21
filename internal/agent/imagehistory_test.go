package agent

import (
	"strings"
	"testing"

	"win7harness/internal/llm"
)

func toolImageMsg(url string) llm.Message {
	return llm.Message{Role: "user", Parts: []llm.Part{llm.TextPart(imageCaptionText), llm.ImagePart(url)}}
}

func TestTrimOldToolImagesKeepsOnlyLatest(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "hi"},
		toolImageMsg("data:image/png;base64,OLD"),
		{Role: "assistant", Content: "看到旧图"},
		toolImageMsg("data:image/png;base64,NEW"),
		{Role: "user", Content: "我上传的", Parts: []llm.Part{llm.ImagePart("data:image/png;base64,USER")}},
	}
	out := trimOldToolImages(msgs)
	if len(out) != len(msgs) {
		t.Fatalf("len=%d", len(out))
	}
	if out[1].HasImages() {
		t.Fatal("较早的工具图片应被裁剪")
	}
	if !strings.Contains(partText(out[1]), oldToolImagePlaceholder) {
		t.Fatalf("裁剪后缺少文字占位：%+v", out[1].Parts)
	}
	if !out[3].HasImages() {
		t.Fatal("最近一条工具图片应保留")
	}
	if !out[4].HasImages() {
		t.Fatal("用户上传图片不应被裁剪")
	}
	if !msgs[1].HasImages() {
		t.Fatal("trimOldToolImages 不应修改原始消息")
	}
}

func TestTrimOldToolImagesNoopWhenSingle(t *testing.T) {
	msgs := []llm.Message{{Role: "user", Content: "hi"}, toolImageMsg("data:image/png;base64,ONLY")}
	out := trimOldToolImages(msgs)
	if len(out) != 2 || !out[1].HasImages() {
		t.Fatalf("只有一条工具图片时不应裁剪：%+v", out)
	}
}

func TestBuildContextTrimsOlderToolImages(t *testing.T) {
	e := &Engine{WorkDir: t.TempDir()}
	e.Messages = []llm.Message{
		{Role: "user", Content: "hi"},
		toolImageMsg("data:image/png;base64,OLD"),
		{Role: "assistant", Content: "a"},
		toolImageMsg("data:image/png;base64,NEW"),
	}
	out := e.buildContext()
	foundOld, foundNew := 0, 0
	for _, m := range out {
		for _, p := range m.Parts {
			if p.Type != "image_url" || p.ImageURL == nil {
				continue
			}
			switch p.ImageURL.URL {
			case "data:image/png;base64,OLD":
				foundOld++
			case "data:image/png;base64,NEW":
				foundNew++
			}
		}
	}
	if foundOld != 0 {
		t.Fatalf("buildContext 仍发送了较早的工具图片：%d", foundOld)
	}
	if foundNew != 1 {
		t.Fatalf("buildContext 应保留最近工具图片：%d", foundNew)
	}
	if !e.Messages[1].HasImages() {
		t.Fatal("buildContext 不应修改引擎原始历史")
	}
}

func partText(m llm.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		b.WriteString(p.Text)
	}
	return b.String()
}
