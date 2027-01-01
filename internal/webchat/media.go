//go:build windows

package webchat

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"win7harness/internal/browser"
	"win7harness/internal/core"
	"win7harness/internal/win32"
)

// 测试时替换，避免单测弹出真实资源管理器或打开方式窗口。
var (
	revealInExplorerFunc = win32.RevealInExplorer
	shellOpenFunc        = win32.ShellOpen
	openWithDialogFunc   = win32.OpenWithDialog
)

var (
	hashLineAnchorRe  = regexp.MustCompile(`#L?\d+(?:-L?\d+)?$`)
	colonLineAnchorRe = regexp.MustCompile(`:\d+(?::\d+)?$`)
)

type previewImageRequest struct {
	Path      string `json:"path"`
	SessionID string `json:"session_id"`
	MsgIdx    int    `json:"msg_idx"`
	PartIdx   int    `json:"part_idx"`
	Ref       string `json:"ref"`
	Name      string `json:"name"`
}

// parseLocalTarget 解析本地路径、file:// URI 与相对路径（相对 workDir），
// 同时剥离尾部行号锚点（#L10-L20 / :12 / :12:4）。
func parseLocalTarget(raw, workDir string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("路径无效")
	}
	if strings.ContainsAny(s, "\"\r\n\x00") {
		return "", errors.New("路径无效")
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", errors.New("路径无效")
		}
		unesc, err := url.PathUnescape(u.Path)
		if err != nil {
			return "", errors.New("路径无效")
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			s = `\\` + u.Host + filepath.FromSlash(unesc)
		} else {
			// file:///C:/foo -> /C:/foo
			if len(unesc) >= 3 && unesc[0] == '/' && ((unesc[1] >= 'A' && unesc[1] <= 'Z') || (unesc[1] >= 'a' && unesc[1] <= 'z')) && unesc[2] == ':' {
				unesc = unesc[1:]
			}
			s = filepath.FromSlash(unesc)
		}
		if strings.ContainsAny(s, "\"\r\n\x00") {
			return "", errors.New("路径无效")
		}
	} else {
		s = hashLineAnchorRe.ReplaceAllString(s, "")
		if loc := colonLineAnchorRe.FindStringIndex(s); loc != nil && loc[0] > 2 {
			s = s[:loc[0]]
		}
		s = filepath.FromSlash(s)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("路径无效")
	}
	if !filepath.IsAbs(s) {
		wd := strings.TrimSpace(workDir)
		if wd == "" {
			return "", errors.New("尚未设置工作目录")
		}
		s = filepath.Join(wd, s)
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		return "", errors.New("路径无效")
	}
	return filepath.Clean(abs), nil
}

// isAllowedLocalPath 校验路径是否落在工作区或应用已知受控数据目录内。
// 遍历时跳过空字符串，避免 core.EscapesWorkDir("", abs) 误判放行。
func (b *Backend) isAllowedLocalPath(abs string) bool {
	if strings.TrimSpace(abs) == "" {
		return false
	}
	abs = filepath.Clean(abs)
	roots := []string{
		b.workDir,
		core.ArtifactsDir(),
		browser.DownloadsDir(),
		core.CrashDir(),
	}
	if b.cfg != nil {
		roots = append(roots, core.BrowserArtifactsDir(b.cfg.Browser.ArtifactsDir))
	} else {
		roots = append(roots, core.BrowserArtifactsDir(""))
	}
	if sid := b.currentSessionID(); sid != "" {
		roots = append(roots, core.AttachDir(sid))
		if b.store != nil {
			roots = append(roots, b.store.assetsDir(sid))
		}
	}
	if rec := b.activeSession(); rec != nil && strings.TrimSpace(rec.IsolatedWorkDir) != "" {
		roots = append(roots, rec.IsolatedWorkDir)
	}
	roots = append(roots, b.knowledge().root, b.researchStore().root)

	for _, root := range roots {
		r := strings.TrimSpace(root)
		if r == "" {
			continue
		}
		rAbs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		if !core.EscapesWorkDir(rAbs, abs) {
			return true
		}
	}

	absLower := strings.ToLower(abs)
	for _, exact := range []string{core.ConfigPath(), core.LogPath()} {
		if strings.TrimSpace(exact) == "" {
			continue
		}
		if eAbs, err := filepath.Abs(exact); err == nil && strings.ToLower(filepath.Clean(eAbs)) == absLower {
			return true
		}
	}

	key := attachmentOriginKey(abs)
	if key != "" {
		b.attachOriginMu.Lock()
		for _, orig := range b.attachOrigins {
			if attachmentOriginKey(orig) == key {
				b.attachOriginMu.Unlock()
				return true
			}
		}
		b.attachOriginMu.Unlock()
	}
	return false
}

// revealPath 在 Windows 资源管理器中定位并高亮选中文件（目录则直接打开文件夹）。
// 绝不直接执行任何文件。
func (b *Backend) revealPath(raw string) error {
	abs, err := parseLocalTarget(raw, b.workDir)
	if err != nil {
		return err
	}
	if !b.isAllowedLocalPath(abs) {
		return errors.New("路径不在允许访问的目录内")
	}
	st, err := os.Stat(abs)
	if err != nil {
		return errors.New("文件不存在或已移动")
	}
	var ok bool
	if st.IsDir() {
		ok = shellOpenFunc(abs)
	} else {
		ok = revealInExplorerFunc(abs)
	}
	if !ok {
		return errors.New("无法在资源管理器中定位文件")
	}
	return nil
}

var dangerousOpenExts = map[string]bool{
	".exe": true, ".com": true, ".bat": true, ".cmd": true,
	".ps1": true, ".psm1": true, ".psd1": true,
	".vbs": true, ".vbe": true, ".js": true, ".jse": true,
	".wsf": true, ".wsh": true, ".vb": true,
	".msi": true, ".msp": true, ".scr": true, ".pif": true,
	".hta": true, ".cpl": true, ".msc": true,
	".lnk": true, ".url": true, ".reg": true,
	".dll": true, ".sys": true, ".ocx": true,
	".jar": true, ".inf": true, ".scf": true,
	".application": true, ".gadget": true,
}

func isDangerousOpenExt(path string) bool {
	return dangerousOpenExts[strings.ToLower(filepath.Ext(path))]
}

// openFileDefault 用系统默认程序打开白名单内的非高危文件（目录则直接打开文件夹）。
func (b *Backend) openFileDefault(raw string) error {
	abs, err := parseLocalTarget(raw, b.workDir)
	if err != nil {
		return err
	}
	if !b.isAllowedLocalPath(abs) {
		return errors.New("路径不在允许访问的目录内")
	}
	st, err := os.Stat(abs)
	if err != nil {
		return errors.New("文件不存在或已移动")
	}
	if !st.IsDir() && isDangerousOpenExt(abs) {
		return errors.New("出于安全限制，不支持直接打开可执行或脚本文件；请在资源管理器中定位")
	}
	if !shellOpenFunc(abs) {
		return errors.New("无法打开文件")
	}
	return nil
}

// openFileWith 调用 Windows 原生「打开方式」对话框。
func (b *Backend) openFileWith(raw string) error {
	abs, err := parseLocalTarget(raw, b.workDir)
	if err != nil {
		return err
	}
	if !b.isAllowedLocalPath(abs) {
		return errors.New("路径不在允许访问的目录内")
	}
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		return errors.New("文件不存在或已移动")
	}
	if isDangerousOpenExt(abs) {
		return errors.New("出于安全限制，不支持直接打开可执行或脚本文件；请在资源管理器中定位")
	}
	if !openWithDialogFunc(abs) {
		return errors.New("无法打开方式对话框")
	}
	return nil
}

// filePreviewMaxBytes 限制文本文件预览读取字节数，避免大文件撑爆 32 位进程内存。
func (b *Backend) filePreviewMaxBytes() int64 {
	if strconv.IntSize == 32 {
		return 128 << 10
	}
	if b.cfg != nil && (b.cfg.LowMemory || b.cfg.VMMode) {
		return 128 << 10
	}
	return 256 << 10
}

func trimIncompleteUTF8Tail(raw []byte) []byte {
	n := len(raw)
	for i := 1; i <= 3 && i <= n; i++ {
		if utf8.Valid(raw) {
			return raw
		}
		if (raw[n-i] & 0xC0) != 0x80 {
			if !utf8.Valid(raw[n-i:]) {
				return raw[:n-i]
			}
			break
		}
	}
	return raw
}

// decodePreviewText 保留原始缩进解码 UTF-8 / GBK 文本；含 \x00 或无法解码则判为二进制。
func decodePreviewText(raw []byte, truncated bool) (string, bool) {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	for _, c := range raw {
		if c == 0 {
			return "", false
		}
	}
	if truncated {
		raw = trimIncompleteUTF8Tail(raw)
	}
	if utf8.Valid(raw) {
		s := strings.ReplaceAll(string(raw), "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		return s, true
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), raw)
	if err != nil || !utf8.Valid(decoded) {
		return "", false
	}
	s := strings.ReplaceAll(string(decoded), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s, true
}

func previewFileKindAndLang(path string) (string, string) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".markdown":
		return "markdown", "markdown"
	case ".go":
		return "code", "go"
	case ".js", ".mjs", ".cjs", ".jsx":
		return "code", "js"
	case ".ts", ".tsx":
		return "code", "ts"
	case ".py":
		return "code", "py"
	case ".sh", ".bash":
		return "code", "sh"
	case ".json":
		return "code", "json"
	case ".xml", ".html", ".htm", ".vue", ".svg":
		return "code", "xml"
	case ".css":
		return "code", "css"
	case ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".sql",
		".c", ".h", ".cpp", ".hpp", ".java", ".rs", ".ps1", ".bat", ".cmd":
		return "code", ""
	default:
		return "text", ""
	}
}

func isOfficePreviewExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".docx", ".doc", ".xlsx", ".xls", ".pptx", ".vsdx", ".pdf":
		return true
	}
	return false
}

// previewFile 按需读取受白名单与大小限制的文件内容，供右侧文件预览侧栏展示。
func (b *Backend) previewFile(payload string) (map[string]interface{}, error) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return nil, errors.New("预览参数无效")
	}
	abs, err := parseLocalTarget(req.Path, b.workDir)
	if err != nil {
		return nil, err
	}
	if !b.isAllowedLocalPath(abs) {
		return nil, errors.New("路径不在允许访问的目录内")
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, errors.New("文件不存在或已移动")
	}
	out := map[string]interface{}{
		"name":       filepath.Base(abs),
		"path":       abs,
		"size":       st.Size(),
		"mod":        st.ModTime().Format("2006-01-02 15:04:05"),
		"can_open":   !st.IsDir() && !isDangerousOpenExt(abs),
		"can_reveal": true,
	}
	if st.IsDir() {
		out["kind"] = "dir"
		return out, nil
	}
	if core.IsImagePath(abs) {
		du, ierr := core.ImageDataURL(abs, b.previewMaxSide())
		if ierr != nil {
			out["kind"] = "binary"
			out["note"] = ierr.Error()
			return out, nil
		}
		out["kind"] = "image"
		out["data_url"] = du
		return out, nil
	}
	if isOfficePreviewExt(abs) {
		const maxOfficeBytes = 4 << 20
		if st.Size() <= maxOfficeBytes {
			if raw, rerr := os.ReadFile(abs); rerr == nil {
				if extracted := extractOfficeAttachment(filepath.Base(abs), raw); extracted != "" {
					ext := strings.ToLower(filepath.Ext(abs))
					if ext == ".xlsx" || ext == ".xls" {
						out["kind"] = "markdown"
					} else {
						out["kind"] = "text"
					}
					out["content"] = extracted
					return out, nil
				}
			}
		}
		out["kind"] = "binary"
		return out, nil
	}
	maxBytes := b.filePreviewMaxBytes()
	f, err := os.Open(abs)
	if err != nil {
		return nil, errors.New("文件不存在或已移动")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	_ = f.Close()
	if err != nil {
		return nil, errors.New("读取文件失败")
	}
	truncated := int64(len(raw)) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	}
	text, ok := decodePreviewText(raw, truncated)
	if !ok {
		out["kind"] = "binary"
		return out, nil
	}
	kind, lang := previewFileKindAndLang(abs)
	out["kind"] = kind
	if lang != "" {
		out["lang"] = lang
	}
	out["content"] = text
	if truncated {
		out["truncated"] = true
	}
	return out, nil
}

// previewMaxSide 返回预览图限边尺寸：32 位进程或低内存/VM 模式下压到 1024px，防止 WebView2 109 渲染进程 OOM。
func (b *Backend) previewMaxSide() int {
	if strconv.IntSize == 32 {
		return 1024
	}
	if b.cfg != nil && (b.cfg.LowMemory || b.cfg.VMMode) {
		return 1024
	}
	return 1600
}

func encodePreviewDataURL(raw []byte, maxSide int) (string, error) {
	img, err := core.DecodeImageAuto(raw)
	if err != nil {
		return "", err
	}
	if maxSide <= 0 {
		maxSide = 1024
	}
	out, err := core.EncodePNG(core.ResizeMax(img, maxSide))
	if err != nil {
		return "", err
	}
	side := maxSide
	for len(out) > core.MaxImageBytes && side > 512 {
		side = side * 3 / 4
		out, err = core.EncodePNG(core.ResizeMax(img, side))
		if err != nil {
			return "", err
		}
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out), nil
}

// previewImage 按需返回单张受限边压缩后的图片 data URL，供前端点击轻量图片芯片时预览。
func (b *Backend) previewImage(payload string) (map[string]interface{}, error) {
	req := previewImageRequest{MsgIdx: -1, PartIdx: -1}
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return nil, errors.New("预览参数无效")
	}
	maxSide := b.previewMaxSide()

	if strings.TrimSpace(req.Path) != "" {
		abs, err := parseLocalTarget(req.Path, b.workDir)
		if err != nil {
			return nil, err
		}
		if !b.isAllowedLocalPath(abs) {
			return nil, errors.New("路径不在允许访问的目录内")
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return nil, errors.New("图片不存在或已移动")
		}
		if !core.IsImagePath(abs) {
			return nil, errors.New("不支持的图片格式")
		}
		dataURL, err := core.ImageDataURL(abs, maxSide)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = filepath.Base(abs)
		}
		return map[string]interface{}{
			"data_url":   dataURL,
			"name":       name,
			"path":       abs,
			"size":       st.Size(),
			"can_reveal": true,
		}, nil
	}

	sid := strings.TrimSpace(req.SessionID)
	if sid == "" {
		sid = b.currentSessionID()
	}
	if sid == "" {
		return nil, errors.New("当前没有活动会话")
	}

	previewRef := func(ref string) (map[string]interface{}, error) {
		ref = strings.TrimPrefix(strings.TrimSpace(ref), sessionImageRefPrefix)
		if !validImageRef(ref) || b.store == nil {
			return nil, errors.New("未找到该图片")
		}
		diskPath := filepath.Join(b.store.assetsDir(sid), ref)
		st, err := os.Stat(diskPath)
		if err != nil || st.IsDir() {
			return nil, errors.New("图片不存在或已移动")
		}
		dataURL, err := core.ImageDataURL(diskPath, maxSide)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = ref
		}
		return map[string]interface{}{
			"data_url":   dataURL,
			"name":       name,
			"path":       diskPath,
			"size":       st.Size(),
			"can_reveal": true,
		}, nil
	}

	if strings.TrimSpace(req.Ref) != "" {
		return previewRef(req.Ref)
	}
	if req.MsgIdx < 0 || req.PartIdx < 0 {
		return nil, errors.New("未找到该图片")
	}
	msgs, err := b.historyMessages(sid)
	if err != nil {
		return nil, err
	}
	if req.MsgIdx >= len(msgs) || req.PartIdx >= len(msgs[req.MsgIdx].Parts) {
		return nil, errors.New("未找到该图片")
	}
	part := msgs[req.MsgIdx].Parts[req.PartIdx]
	if part.Type != "image_url" || part.ImageURL == nil || strings.TrimSpace(part.ImageURL.URL) == "" {
		return nil, errors.New("未找到该图片")
	}
	rawURL := strings.TrimSpace(part.ImageURL.URL)
	if strings.HasPrefix(rawURL, sessionImageRefPrefix) {
		return previewRef(rawURL)
	}
	const marker = ";base64,"
	idx := strings.Index(rawURL, marker)
	if !strings.HasPrefix(rawURL, "data:image/") || idx < 0 {
		return nil, errors.New("不支持的图片格式")
	}
	mime := strings.TrimPrefix(rawURL[:idx], "data:")
	rawBytes, err := base64.StdEncoding.DecodeString(rawURL[idx+len(marker):])
	if err != nil || len(rawBytes) == 0 {
		return nil, errors.New("未找到该图片")
	}
	dataURL, err := encodePreviewDataURL(rawBytes, maxSide)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "图片"
	}
	out := map[string]interface{}{
		"data_url":   dataURL,
		"name":       name,
		"size":       int64(len(rawBytes)),
		"can_reveal": false,
	}
	if ext, ok := imageExtForMime(mime); ok && b.store != nil {
		sum := sha256.Sum256(rawBytes)
		candidate := filepath.Join(b.store.assetsDir(sid), fmt.Sprintf("%x%s", sum, ext))
		if st, serr := os.Stat(candidate); serr == nil && !st.IsDir() {
			out["path"] = candidate
			out["can_reveal"] = true
		}
	}
	return out, nil
}
