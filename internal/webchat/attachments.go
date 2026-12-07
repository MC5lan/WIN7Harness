package webchat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"win7harness/internal/core"
	"win7harness/internal/coreutil"
)

const (
	maxAttachmentFiles = 8
	maxAttachmentBytes = 8 << 20
	maxAttachmentTotal = 16 << 20
	maxInlineTextBytes = 256 << 10
)

type attachmentUpload struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Data  string `json:"data"` // base64, 不带 data URL 前缀
}

type attachmentInfo struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Kind  string `json:"kind"` // image / text / binary
	Size  int64  `json:"size"`
}

type attachmentBatch struct {
	Items  []attachmentInfo `json:"items"`
	Errors []string         `json:"errors"`
}

type attachmentRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// attachFiles 接收浏览器 FileReader 读出的 base64 数据，保存到当前会话附件目录。
// 图片会统一转成 PNG 并进入多模态消息；文本文件保留原文；其他文件保留路径。
func (b *Backend) attachFiles(payload string) (attachmentBatch, error) {
	var uploads []attachmentUpload
	if err := json.Unmarshal([]byte(payload), &uploads); err != nil {
		return attachmentBatch{}, fmt.Errorf("附件格式无效: %w", err)
	}
	if len(uploads) == 0 {
		return attachmentBatch{}, nil
	}
	if len(uploads) > maxAttachmentFiles {
		uploads = uploads[:maxAttachmentFiles]
	}
	id := b.currentSessionID()
	if id == "" {
		return attachmentBatch{}, errors.New("当前没有活动会话")
	}
	out := attachmentBatch{Items: make([]attachmentInfo, 0, len(uploads))}
	var total int64
	imageCount := 0
	for _, up := range uploads {
		name := strings.TrimSpace(up.Name)
		if name == "" {
			name = "attachment"
		}
		data := up.Data
		if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i >= 0 {
			data = data[i+1:]
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			out.Errors = append(out.Errors, name+"：不是有效的文件数据")
			continue
		}
		if len(raw) == 0 {
			out.Errors = append(out.Errors, name+"：文件为空")
			continue
		}
		if len(raw) > maxAttachmentBytes {
			out.Errors = append(out.Errors, fmt.Sprintf("%s：超过单文件上限 %s", name, core.HumanSize(maxAttachmentBytes)))
			continue
		}
		total += int64(len(raw))
		if total > maxAttachmentTotal {
			out.Errors = append(out.Errors, fmt.Sprintf("附件总大小超过 %s", core.HumanSize(maxAttachmentTotal)))
			break
		}

		kind := "binary"
		var path string
		if _, imgErr := core.DecodeImageAuto(raw); imgErr == nil {
			kind = "image"
			imageCount++
			if imageCount > core.MaxImagesPerMessage {
				out.Errors = append(out.Errors, fmt.Sprintf("最多一次拖入 %d 张图片", core.MaxImagesPerMessage))
				continue
			}
			path, err = core.SaveAttachment(id, raw)
		} else {
			if isInlineText(raw) {
				kind = "text"
			}
			path, err = core.SaveAttachmentFile(id, name, raw)
		}
		if err != nil {
			out.Errors = append(out.Errors, name+"：保存失败："+err.Error())
			continue
		}
		out.Items = append(out.Items, attachmentInfo{
			Index: up.Index, Name: name, Path: path, Kind: kind, Size: int64(len(raw)),
		})
	}
	return out, nil
}

func (b *Backend) currentSessionID() string {
	b.sessionMu.Lock()
	defer b.sessionMu.Unlock()
	if b.session == nil {
		return ""
	}
	return b.session.ID
}

// attachmentPathAllowed 只允许发送当前会话附件目录里的路径，防止前端伪造任意本地路径。
func (b *Backend) attachmentPathAllowed(p string) bool {
	id := b.currentSessionID()
	if id == "" || strings.TrimSpace(p) == "" {
		return false
	}
	root := core.AttachDir(id)
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	return !core.EscapesWorkDir(root, abs)
}

func isInlineText(raw []byte) bool {
	return len(raw) <= maxInlineTextBytes && utf8.Valid(raw) && !bytes.ContainsRune(raw, 0)
}

func extractOfficeAttachment(name string, raw []byte) string {
	var text string
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		text, err = coreutil.ExtractDOCXText(raw)
	case ".pptx":
		text, err = coreutil.ExtractPPTXText(raw)
	case ".vsdx":
		text, err = coreutil.ExtractVSDXText(raw)
	case ".xlsx":
		tbl, sheets, xerr := coreutil.ParseXLSXBytes(raw, "")
		if xerr == nil && tbl != nil {
			var sb strings.Builder
			if len(sheets) > 1 {
				fmt.Fprintf(&sb, "工作表：%s\n\n", strings.Join(sheets, ", "))
			}
			sb.WriteString(tbl.Markdown(80))
			text = sb.String()
		}
		err = xerr
	default:
		return ""
	}
	if err != nil || strings.TrimSpace(text) == "" {
		return ""
	}
	r := []rune(strings.TrimSpace(text))
	if len(r) > 24000 {
		return string(r[:24000]) + "\n…（Office 附件正文过长已截断，完整表格可用 datatable 读取原文件）"
	}
	return string(r)
}

// sendWithAttachments 是带附件的发送入口：图片进入多模态 Parts，文本内联，
// 二进制只把本地路径交给模型（由 read_file/命令行按权限处理）。
func (b *Backend) buildMessageWithAttachments(text string, refs []attachmentRef) (string, []string, error) {
	var images []string
	var blocks strings.Builder
	for _, ref := range refs {
		if !b.attachmentPathAllowed(ref.Path) {
			return "", nil, errors.New("附件路径不在当前会话目录")
		}
		name := strings.TrimSpace(ref.Name)
		if name == "" {
			name = core.AttachmentDisplayName(ref.Path)
		}
		if ref.Kind == "image" {
			images = append(images, ref.Path)
			if len(images) > core.MaxImagesPerMessage {
				return "", nil, fmt.Errorf("最多一次发送 %d 张图片", core.MaxImagesPerMessage)
			}
			continue
		}
		data, err := os.ReadFile(ref.Path)
		if err != nil {
			return "", nil, fmt.Errorf("读取附件 %s 失败: %w", name, err)
		}
		if isInlineText(data) {
			fmt.Fprintf(&blocks, "\n<attachment name=%q type=\"text\">\n%s\n</attachment>\n", name, string(data))
		} else if extracted := extractOfficeAttachment(name, data); extracted != "" {
			fmt.Fprintf(&blocks, "\n<attachment name=%q type=\"office\" path=%q>\n%s\n</attachment>\n", name, ref.Path, extracted)
		} else {
			fmt.Fprintf(&blocks, "\n- 附件 %s：%s（%s，非 UTF-8/二进制；如需读取请用工具并遵守权限确认）", name, ref.Path, core.HumanSize(int64(len(data))))
		}
	}
	sendText := text
	if sendText == "" {
		sendText = "请查看我拖入的附件。"
	}
	if len(images) > 0 {
		sendText += "\n\n用户拖入了图片附件。"
	}
	if blocks.Len() > 0 {
		sendText += "\n\n以下是用户拖入的附件：" + blocks.String()
	}
	return sendText, images, nil
}

func (b *Backend) sendWithAttachments(text, refsJSON string) (map[string]interface{}, error) {
	text = strings.TrimSpace(text)
	var refs []attachmentRef
	if strings.TrimSpace(refsJSON) != "" && strings.TrimSpace(refsJSON) != "[]" {
		if err := json.Unmarshal([]byte(refsJSON), &refs); err != nil {
			return nil, fmt.Errorf("附件引用无效: %w", err)
		}
	}
	if text == "" && len(refs) == 0 {
		return nil, errors.New("消息不能为空")
	}
	// 上一条任务中暂存的设置在这里落地：引擎还没开始本轮，重建不会打断任务。
	if err := b.applyPendingSettings(); err != nil {
		return nil, err
	}
	if b.eng == nil {
		return nil, errors.New("模型尚未配置")
	}
	// 与调度器共用一道门：避免"用户刚点发送、后台任务同时启动"的竞态。
	b.runGate.Lock()
	defer b.runGate.Unlock()
	// 后台任务使用独立引擎，不再阻塞用户在当前会话发送消息。
	if b.eng.Running() {
		return nil, errors.New("正在生成，请先停止或等待完成")
	}
	sendText, images, err := b.buildMessageWithAttachments(text, refs)
	if err != nil {
		return nil, err
	}

	b.sessionMu.Lock()
	if b.session != nil && (b.session.Title == "" || b.session.Title == "新会话") {
		title := text
		if strings.TrimSpace(title) == "" {
			title = "附件"
		}
		b.session.Title = sessionTitle(title)
	}
	b.sessionMu.Unlock()
	core.Logf("webchat: send prompt with %d attachments (%d chars)", len(refs), len([]rune(text)))
	b.eng.SendWithImages(sendText, images)
	if err := b.saveCurrent(); err == nil {
		b.dispatch("sessionsChanged", b.sessionsView())
	}
	return map[string]interface{}{"ok": true}, nil
}
