//go:build windows

package webchat

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"win7harness/internal/core"
	"win7harness/internal/coreutil"
)

// 资料库：把常用文档复制到本机知识目录，@ 引用时按需读取正文。
// 只收可解码的纯文本（UTF-8 / GBK），PDF/Office 这类二进制先明确拒绝，
// 不做“导入成功但引用不到内容”的假支持。

const (
	knowledgeVersion   = 1
	knowledgeMaxDocs   = 200
	knowledgeMaxBytes  = 4 << 20
	knowledgeMaxImport = 20
	knowledgeContext   = 12000
)

type knowledgeDoc struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	File    string    `json:"file"`
	Size    int64     `json:"size"`
	Chars   int       `json:"chars"`
	Hash    string    `json:"hash"`
	Added   time.Time `json:"added"`
	Preview string    `json:"preview,omitempty"`
}

type knowledgeIndex struct {
	Version int            `json:"version"`
	Seq     int            `json:"seq"`
	Docs    []knowledgeDoc `json:"docs"`
}

type knowledgeStore struct {
	mu        sync.Mutex
	root      string
	indexPath string
	docsDir   string
	idx       knowledgeIndex
}

func newKnowledgeStore() *knowledgeStore {
	root := filepath.Join(core.LocalDataDir(), "knowledge")
	s := &knowledgeStore{
		root:      root,
		indexPath: filepath.Join(root, "index.json"),
		docsDir:   filepath.Join(root, "docs"),
	}
	_ = os.MkdirAll(s.docsDir, 0o755)
	data, err := os.ReadFile(s.indexPath)
	if err == nil {
		if uerr := json.Unmarshal(data, &s.idx); uerr != nil {
			core.Logf("webchat: 资料库索引解析失败，已忽略：%v", uerr)
			s.idx = knowledgeIndex{}
		}
	} else if !os.IsNotExist(err) {
		core.Logf("webchat: 资料库索引读取失败：%v", err)
	}
	s.idx.Version = knowledgeVersion
	return s
}

func (b *Backend) knowledge() *knowledgeStore {
	b.kbOnce.Do(func() { b.kbStore = newKnowledgeStore() })
	return b.kbStore
}

func (s *knowledgeStore) saveLocked() error {
	s.idx.Version = knowledgeVersion
	data, err := json.MarshalIndent(s.idx, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(s.indexPath, data, 0o600)
}

func (s *knowledgeStore) list() []knowledgeDoc {
	s.mu.Lock()
	out := make([]knowledgeDoc, len(s.idx.Docs))
	copy(out, s.idx.Docs)
	s.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added.After(out[j].Added) })
	return out
}

func (s *knowledgeStore) get(ref string) (knowledgeDoc, string, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return knowledgeDoc{}, "", false
	}
	s.mu.Lock()
	var found knowledgeDoc
	ok := false
	for _, d := range s.idx.Docs {
		if strings.EqualFold(d.ID, ref) || strings.EqualFold(d.Name, ref) ||
			strings.EqualFold(strings.TrimSuffix(d.Name, filepath.Ext(d.Name)), ref) {
			found, ok = d, true
			break
		}
	}
	s.mu.Unlock()
	if !ok {
		return knowledgeDoc{}, "", false
	}
	data, err := os.ReadFile(filepath.Join(s.docsDir, found.File))
	if err != nil {
		return knowledgeDoc{}, "", false
	}
	return found, string(data), true
}

func (s *knowledgeStore) add(name string, raw []byte) (knowledgeDoc, bool, error) {
	if len(raw) == 0 {
		return knowledgeDoc{}, false, errors.New("文件为空")
	}
	if len(raw) > knowledgeMaxBytes {
		return knowledgeDoc{}, false, fmt.Errorf("超过单文件 %d MB 上限", knowledgeMaxBytes>>20)
	}
	var text string
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xlsx":
		text, err = decodeKnowledgeXLSX(raw)
	case ".xls":
		var tbl *coreutil.Table
		tbl, _, err = coreutil.ParseXLSBytes(raw, "")
		if err == nil && tbl != nil {
			text = tbl.TSV()
		}
	case ".pdf":
		text, err = coreutil.ExtractPDFText(raw)
	case ".docx":
		text, err = coreutil.ExtractDOCXText(raw)
	case ".doc":
		text, err = coreutil.ExtractDOCText(raw)
	case ".pptx":
		text, err = coreutil.ExtractPPTXText(raw)
	case ".vsdx":
		text, err = coreutil.ExtractVSDXText(raw)
	default:
		text, err = decodeKnowledgeText(raw)
	}
	if err != nil {
		return knowledgeDoc{}, false, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	name = safeKnowledgeName(name)

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.idx.Docs {
		if d.Hash == hash {
			return d, false, nil
		}
	}
	if len(s.idx.Docs) >= knowledgeMaxDocs {
		return knowledgeDoc{}, false, fmt.Errorf("资料库最多保存 %d 个文档，请先删除一些", knowledgeMaxDocs)
	}
	s.idx.Seq++
	doc := knowledgeDoc{
		ID:    fmt.Sprintf("kb-%d", s.idx.Seq),
		Name:  name,
		File:  fmt.Sprintf("kb-%d.txt", s.idx.Seq),
		Size:  int64(len(text)),
		Chars: len([]rune(text)),
		Hash:  hash,
		Added: time.Now(),
	}
	doc.Preview = knowledgePreview(text, 180)
	path := filepath.Join(s.docsDir, doc.File)
	if err := core.WriteFileAtomic(path, []byte(text), 0o600); err != nil {
		return knowledgeDoc{}, false, err
	}
	s.idx.Docs = append(s.idx.Docs, doc)
	if err := s.saveLocked(); err != nil {
		s.idx.Docs = s.idx.Docs[:len(s.idx.Docs)-1]
		_ = os.Remove(path)
		return knowledgeDoc{}, false, err
	}
	return doc, true, nil
}

func (s *knowledgeStore) remove(id string) bool {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.idx.Docs {
		if !strings.EqualFold(d.ID, id) {
			continue
		}
		s.idx.Docs = append(s.idx.Docs[:i], s.idx.Docs[i+1:]...)
		_ = os.Remove(filepath.Join(s.docsDir, d.File))
		_ = s.saveLocked()
		return true
	}
	return false
}

func (b *Backend) knowledgeView() map[string]interface{} {
	return b.knowledge().view()
}

func (s *knowledgeStore) view() map[string]interface{} {
	docs := s.list()
	items := make([]map[string]interface{}, 0, len(docs))
	for _, d := range docs {
		items = append(items, map[string]interface{}{
			"id": d.ID, "name": d.Name, "size": d.Size, "chars": d.Chars,
			"added": d.Added.Format("01-02 15:04"), "preview": d.Preview,
		})
	}
	return map[string]interface{}{"docs": items, "dir": s.root, "max_mb": knowledgeMaxBytes >> 20}
}

func (s *knowledgeStore) items() []map[string]interface{} {
	docs := s.list()
	out := make([]map[string]interface{}, 0, len(docs))
	for _, d := range docs {
		out = append(out, map[string]interface{}{
			"id": d.ID, "name": d.Name, "desc": d.Preview, "chars": d.Chars,
		})
	}
	return out
}

func (s *knowledgeStore) search(query string, limit int) []map[string]interface{} {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	lowerQ := strings.ToLower(query)
	out := make([]map[string]interface{}, 0, limit)
	scanned := 0
	for _, d := range s.list() {
		if scanned > 64<<20 {
			break
		}
		data, err := os.ReadFile(filepath.Join(s.docsDir, d.File))
		if err != nil {
			continue
		}
		scanned += len(data)
		text := string(data)
		idx := strings.Index(strings.ToLower(text), lowerQ)
		if idx < 0 {
			continue
		}
		out = append(out, map[string]interface{}{
			"id": d.ID, "name": d.Name,
			"snippet": knowledgeSnippet(text, idx, 160),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (s *knowledgeStore) contextBlock(ref string) string {
	doc, text, ok := s.get(ref)
	if !ok {
		return "【上下文·资料库 " + ctxOneLine(ref) + "】\n（未找到该文档）"
	}
	if r := []rune(text); len(r) > knowledgeContext {
		text = string(r[:knowledgeContext]) + "\n…（资料库文档已截断）"
	}
	return "【上下文·资料库 " + ctxOneLine(doc.Name) + "】\n" + strings.TrimSpace(text)
}

func safeKnowledgeName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "document.txt"
	}
	r := []rune(name)
	if len(r) > 120 {
		name = string(r[:120])
	}
	return name
}

func decodeKnowledgeText(raw []byte) (string, error) {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	text := string(raw)
	if !utf8.Valid(raw) {
		// Win7 上大量旧文本是 GBK；解不出来再拒绝，避免把乱码存进资料库。
		decoded, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), raw)
		if err != nil || !utf8.Valid(decoded) {
			return "", errors.New("不是 UTF-8/GBK 文本（支持纯文本及 .xlsx/.xls/.docx/.pptx/.vsdx/.pdf 文本提取）")
		}
		text = string(decoded)
	}
	if strings.IndexByte(text, 0) >= 0 {
		return "", errors.New("检测到二进制内容，暂不支持")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.TrimSpace(text), nil
}

func decodeKnowledgeXLSX(raw []byte) (string, error) {
	first, sheets, err := coreutil.ParseXLSXBytes(raw, "")
	if err != nil {
		return "", err
	}
	const maxSheets = 5
	var b strings.Builder
	for i, sName := range sheets {
		if i >= maxSheets {
			fmt.Fprintf(&b, "\n…（共 %d 个工作表，仅展示前 %d 个）\n", len(sheets), maxSheets)
			break
		}
		tbl := first
		if i > 0 {
			tbl, _, err = coreutil.ParseXLSXBytes(raw, sName)
			if err != nil {
				continue
			}
		}
		fmt.Fprintf(&b, "## 工作表：%s（%d 行 × %d 列）\n\n", sName, len(tbl.Rows), len(tbl.Columns))
		b.WriteString(tbl.Markdown(200))
		b.WriteByte('\n')
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", errors.New("XLSX 工作表内容为空")
	}
	return out, nil
}

func knowledgePreview(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}

func knowledgeSnippet(text string, byteIdx, limit int) string {
	runes := []rune(text)
	start := len([]rune(text[:byteIdx]))
	from := start - limit/3
	if from < 0 {
		from = 0
	}
	to := from + limit
	if to > len(runes) {
		to = len(runes)
	}
	out := strings.Join(strings.Fields(string(runes[from:to])), " ")
	if from > 0 {
		out = "…" + out
	}
	if to < len(runes) {
		out += "…"
	}
	return out
}

// importKnowledge 接收前端读好的 base64 文件列表，逐个入库并返回最新视图。
func (b *Backend) importKnowledge(payloadJSON string) (map[string]interface{}, error) {
	type upload struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	var list []upload
	if err := json.Unmarshal([]byte(payloadJSON), &list); err != nil {
		return nil, fmt.Errorf("导入数据无效：%w", err)
	}
	if len(list) == 0 {
		return nil, errors.New("没有选择文件")
	}
	if len(list) > knowledgeMaxImport {
		list = list[:knowledgeMaxImport]
	}
	store := b.knowledge()
	added := 0
	errorsOut := make([]string, 0)
	for _, up := range list {
		raw, err := base64.StdEncoding.DecodeString(up.Data)
		if err != nil {
			errorsOut = append(errorsOut, up.Name+"：base64 解码失败")
			continue
		}
		if _, ok, err := store.add(up.Name, raw); err != nil {
			errorsOut = append(errorsOut, up.Name+"："+err.Error())
		} else if ok {
			added++
		} else {
			errorsOut = append(errorsOut, up.Name+"：内容已在资料库中")
		}
	}
	view := store.view()
	view["added"] = added
	view["errors"] = errorsOut
	return view, nil
}

func (b *Backend) deleteKnowledge(id string) (map[string]interface{}, error) {
	if !b.knowledge().remove(id) {
		return nil, errors.New("未找到该文档")
	}
	return b.knowledge().view(), nil
}

func (b *Backend) knowledgeDoc(id string) (map[string]interface{}, error) {
	doc, text, ok := b.knowledge().get(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	return map[string]interface{}{
		"id": doc.ID, "name": doc.Name, "chars": doc.Chars,
		"added": doc.Added.Format("2006-01-02 15:04"), "text": text,
	}, nil
}

func (b *Backend) searchKnowledge(query string) []map[string]interface{} {
	return b.knowledge().search(query, 20)
}
