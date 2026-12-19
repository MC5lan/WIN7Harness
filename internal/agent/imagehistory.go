package agent

import (
	"strings"

	"win7harness/internal/llm"
)

const oldToolImagePlaceholder = "（较早的工具图片已省略以节省上下文；如需再看请重新调用对应工具）"

// isToolImageMessage 判断是否为工具结果回灌的合成图片消息（flushPendingImages 生成）。
// 用户自己上传的图片消息带正文 Content，不在此列。
func isToolImageMessage(m *llm.Message) bool {
	if m == nil || m.Role != "user" || strings.TrimSpace(m.Content) != "" || len(m.Parts) == 0 {
		return false
	}
	caption, image := false, false
	for _, p := range m.Parts {
		switch {
		case p.Type == "image_url" && p.ImageURL != nil && p.ImageURL.URL != "":
			image = true
		case (p.Type == "text" || p.Type == "") && strings.TrimSpace(p.Text) == imageCaptionText:
			caption = true
		}
	}
	return caption && image
}

// trimOldToolImages 返回用于模型请求的消息副本：只保留最近一条工具图片消息里的图片，
// 更早的工具截图/读图结果替换成文字占位。这样一轮轮 Computer Use 不会把历史截图
// 每轮重新发给模型（token/带宽与 32 位内存都受不了）；原始 e.Messages 不被修改。
func trimOldToolImages(msgs []llm.Message) []llm.Message {
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if isToolImageMessage(&msgs[i]) {
			last = i
			break
		}
	}
	if last < 0 {
		return msgs
	}
	hasOlder := false
	for i := 0; i < last; i++ {
		if isToolImageMessage(&msgs[i]) {
			hasOlder = true
			break
		}
	}
	if !hasOlder {
		return msgs
	}
	out := make([]llm.Message, len(msgs))
	copy(out, msgs)
	for i := 0; i < last; i++ {
		if !isToolImageMessage(&msgs[i]) {
			continue
		}
		parts := make([]llm.Part, 0, len(msgs[i].Parts)+1)
		for _, p := range msgs[i].Parts {
			if p.Type == "image_url" && p.ImageURL != nil && p.ImageURL.URL != "" {
				continue
			}
			if p.Type == "text" || p.Type == "" {
				parts = append(parts, p)
			}
		}
		parts = append(parts, llm.TextPart(oldToolImagePlaceholder))
		m := msgs[i]
		m.Parts = parts
		out[i] = m
	}
	return out
}
