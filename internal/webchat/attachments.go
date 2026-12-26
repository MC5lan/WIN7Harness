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
	maxAttachmentFiles   = 8
	maxAttachmentBytes   = 8 << 20
	maxAttachmentTotal   = 16 << 20
	maxInlineTextBytes   = 256 << 10
	maxAttachmentOrigins = 512
)

type attachmentUpload struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Data  string `json:"data"` // base64, 不带 data URL 前缀
}

type attachmentInfo struct {
	Index        int    `json:"index"`
	Name         string `json:"name"`
	Path         string `json:"path"`
	Kind         string `json:"kind"` // image / text / binary
	Size         int64  `json:"size"`
	Thumb        string `json:"thumb,omitempty"`        // 图片缩略图 data URL，避免前端 blob URL 在 WebView2 里失效
	OriginalPath string `json:"originalPath,omitempty"` // 系统选图时的真实磁盘路径；只读分析用原图，修改仍用工作区副本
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
		var path, thumb string
		if _, imgErr := core.DecodeImageAuto(raw); imgErr == nil {
			kind = "image"
			imageCount++
			if imageCount > core.MaxImagesPerMessage {
				out.Errors = append(out.Errors, fmt.Sprintf("最多一次拖入 %d 张图片", core.MaxImagesPerMessage))
				continue
			}
			path, err = core.SaveAttachment(id, raw)
			if err == nil {
				if t, terr := core.ImageDataURL(path, core.ThumbSide); terr == nil {
					thumb = t
				}
			}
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
			Index: up.Index, Name: name, Path: path, Kind: kind, Size: int64(len(raw)), Thumb: thumb,
		})
	}
	return out, nil
}

// attachLocalPaths 接收系统选图对话框返回的真实磁盘路径：直接从原路径读取图片信息，
// 内容另存到会话附件目录作为工作区副本。只读分析看原图，任何修改都只动副本，
// 避免误写把桌面原图改坏且无法还原。
func (b *Backend) attachLocalPaths(payload string) (attachmentBatch, error) {
	var paths []string
	if err := json.Unmarshal([]byte(payload), &paths); err != nil {
		return attachmentBatch{}, fmt.Errorf("路径格式无效: %w", err)
	}
	out := attachmentBatch{Items: make([]attachmentInfo, 0, len(paths))}
	if len(paths) == 0 {
		return out, nil
	}
	if len(paths) > maxAttachmentFiles {
		paths = paths[:maxAttachmentFiles]
	}
	id := b.currentSessionID()
	if id == "" {
		return out, errors.New("当前没有活动会话")
	}
	var total int64
	imageCount := 0
	for i, rawPath := range paths {
		abs, err := filepath.Abs(strings.TrimSpace(rawPath))
		if err != nil {
			out.Errors = append(out.Errors, rawPath+"：路径无效")
			continue
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			out.Errors = append(out.Errors, abs+"：文件不存在")
			continue
		}
		if st.Size() > maxAttachmentBytes {
			out.Errors = append(out.Errors, abs+"：超过单文件上限 "+core.HumanSize(maxAttachmentBytes))
			continue
		}
		total += st.Size()
		if total > maxAttachmentTotal {
			out.Errors = append(out.Errors, "附件总大小超过 "+core.HumanSize(maxAttachmentTotal))
			break
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			out.Errors = append(out.Errors, abs+"：读取失败："+err.Error())
			continue
		}
		if _, imgErr := core.DecodeImageAuto(raw); imgErr != nil {
			out.Errors = append(out.Errors, abs+"：不是可识别的图片")
			continue
		}
		imageCount++
		if imageCount > core.MaxImagesPerMessage {
			out.Errors = append(out.Errors, fmt.Sprintf("最多一次添加 %d 张图片", core.MaxImagesPerMessage))
			continue
		}
		path, err := core.SaveAttachment(id, raw)
		if err != nil {
			out.Errors = append(out.Errors, abs+"：保存副本失败："+err.Error())
			continue
		}
		b.rememberAttachmentOrigin(path, abs)
		thumb, _ := core.ImageDataURL(path, core.ThumbSide)
		out.Items = append(out.Items, attachmentInfo{
			Index: i, Name: filepath.Base(abs), Path: path, Kind: "image",
			Size: st.Size(), Thumb: thumb, OriginalPath: abs,
		})
	}
	return out, nil
}

// attachmentOriginKey 统一用绝对路径的小写形式做键：前端可能回传不同大小写或分隔符。
func attachmentOriginKey(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return strings.ToLower(filepath.Clean(p))
}

// rememberAttachmentOrigin 记住原生选图的原图路径，供发送时生成只读提示。
// 只信任后端选图入口写入的映射，不采用前端回传的 originalPath，避免伪造任意路径。
func (b *Backend) rememberAttachmentOrigin(copyPath, originalPath string) {
	key := attachmentOriginKey(copyPath)
	originalPath = strings.TrimSpace(originalPath)
	if key == "" || originalPath == "" {
		return
	}
	b.attachOriginMu.Lock()
	defer b.attachOriginMu.Unlock()
	if b.attachOrigins == nil {
		b.attachOrigins = make(map[string]string)
	}
	if len(b.attachOrigins) >= maxAttachmentOrigins {
		for k := range b.attachOrigins {
			delete(b.attachOrigins, k)
			break
		}
	}
	b.attachOrigins[key] = originalPath
}

func (b *Backend) attachmentOrigin(copyPath string) string {
	key := attachmentOriginKey(copyPath)
	if key == "" {
		return ""
	}
	b.attachOriginMu.Lock()
	defer b.attachOriginMu.Unlock()
	return b.attachOrigins[key]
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
	case ".doc":
		text, err = coreutil.ExtractDOCText(raw)
	case ".pptx":
		text, err = coreutil.ExtractPPTXText(raw)
	case ".vsdx":
		text, err = coreutil.ExtractVSDXText(raw)
	case ".xlsx", ".xls":
		var tbl *coreutil.Table
		var sheets []string
		var xerr error
		if strings.EqualFold(filepath.Ext(name), ".xls") {
			tbl, sheets, xerr = coreutil.ParseXLSBytes(raw, "")
		} else {
			tbl, sheets, xerr = coreutil.ParseXLSXBytes(raw, "")
		}
		if xerr == nil && tbl != nil {
			var sb strings.Builder
			if len(sheets) > 1 {
				fmt.Fprintf(&sb, "工作表：%s\n\n", strings.Join(sheets, ", "))
			}
			sb.WriteString(tbl.Markdown(80))
			text = sb.String()
		}
		err = xerr
	case ".pdf":
		text, err = coreutil.ExtractPDFText(raw)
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
			if orig := b.attachmentOrigin(ref.Path); orig != "" {
				if st, statErr := os.Stat(orig); statErr == nil && !st.IsDir() {
					fmt.Fprintf(&blocks, "\n- 图片「%s」：原图「%s」（只读核对用）；工作副本「%s」（修改只写此文件）。", name, orig, ref.Path)
				}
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
		sendText = "请查看我添加的附件。"
	}
	if len(images) > 0 {
		sendText += "\n\n用户添加了图片附件，图片已直接附在本条消息里（多模态内容）；通常直接看图回答即可。若压缩后细节不足，可只读查看原图路径，不要修改原图。"
	}
	if blocks.Len() > 0 {
		sendText += "\n\n以下是用户添加的附件：" + blocks.String()
	}
	return sendText, images, nil
}

func (b *Backend) sendWithAttachments(text, refsJSON string) (map[string]interface{}, error) {
	return b.sendWithAttachmentsEx(text, refsJSON, nil)
}

// sendWithAttachmentsEx 与 sendWithAttachments 相同，但允许在确认引擎空闲后、
// 真正启动 SendWithImages（会同步发出 turn_start）之前执行 beforeStart 回调，
// 供排队的插话在 turn_start 之前保序下发 steer_sent 事件。
func (b *Backend) sendWithAttachmentsEx(text, refsJSON string, beforeStart func()) (map[string]interface{}, error) {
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
	// 与调度器共用一道门：避免"用户刚点发送、后台任务同时启动"的竞态。
	b.runGate.Lock()
	defer b.runGate.Unlock()
	// 后台任务使用独立引擎，不再阻塞用户在当前会话发送消息。
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，请先停止或等待完成")
	}
	// 只有旧引擎空闲时才落地暂存设置；被拒绝的发送不能重建仍在运行的引擎。
	if err := b.applyPendingSettings(); err != nil {
		return nil, err
	}
	if b.eng == nil {
		return nil, errors.New("模型尚未配置")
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
	if rec := b.activeSession(); rec != nil {
		b.runtimeFor(rec.ID).resetLive(true)
	}
	if beforeStart != nil {
		beforeStart()
	}
	b.eng.SendWithImages(sendText, images)
	if err := b.saveCurrent(); err == nil {
		b.dispatch("sessionsChanged", b.sessionsView())
	}
	return map[string]interface{}{"ok": true, "turn_id": b.eng.CurrentTurnID()}, nil
}
