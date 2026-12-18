package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// 长期记忆分两个作用域：
//   - 项目记忆：<工作区>/.harness/memory.md，随项目进版本库；
//   - 用户级记忆：<本机数据目录>/user-memory.md，跨全部会话与工作区共享。
//
// 与 AGENTS.md 的分工：
//   - AGENTS.md 是"规矩"（人写的约定，改得少）；
//   - memory.md 是"事实"（跑任务时踩出来的坑、确认过的外部信息，会一直长）。
//
// 故意用纯文本单行条目：能直接 git diff、能人工编辑，也不需要任何解析依赖。
// 每行形如：- 2026-11-14 [构建] Go 1.20 交叉编译 386 时需要 GO386=sse2

const (
	MemoryScopeProject = "project"
	MemoryScopeUser    = "user"
	MemoryScopeAll     = "all"

	// MemoryMaxEntries 是每个作用域保留的最大条目数，超出时丢弃最旧条目。
	MemoryMaxEntries = 500

	memoryTextRunes = 500
	memoryTagRunes  = 24
)

// memoryEntryLimit 独立成变量，便于单测把上限调小验证裁剪逻辑。
var memoryEntryLimit = MemoryMaxEntries

// ErrMemoryNotFound 表示按 ID 查找的记忆条目不存在或文件已变化。
var ErrMemoryNotFound = errors.New("记忆条目不存在或已变化，请刷新后重试")

// MemEntry 一条长期记忆。
type MemEntry struct {
	ID    string `json:"id,omitempty"`
	Scope string `json:"scope,omitempty"`
	At    string `json:"at,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Text  string `json:"text,omitempty"`
}

// MemoryFile 返回项目记忆文件路径。
func MemoryFile(workDir string) string {
	if strings.TrimSpace(workDir) == "" {
		return ""
	}
	return filepath.Join(workDir, ".harness", "memory.md")
}

// UserMemoryFile 返回用户级记忆文件路径（本机数据目录，不写入项目仓库）。
func UserMemoryFile() string {
	dir := strings.TrimSpace(LocalDataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "user-memory.md")
}

// NormalizeMemoryScope 把作用域别名归一为 project / user / all；未知值返回空串。
func NormalizeMemoryScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", "project", "repo", "workspace", "项目", "项目级":
		return MemoryScopeProject
	case "user", "global", "personal", "用户", "用户级":
		return MemoryScopeUser
	case "all", "全部", "全部记忆":
		return MemoryScopeAll
	default:
		return ""
	}
}

// MemoryScopeLabel 返回作用域的中文短标签。
func MemoryScopeLabel(scope string) string {
	switch NormalizeMemoryScope(scope) {
	case MemoryScopeUser:
		return "用户级"
	case MemoryScopeProject:
		return "项目"
	case MemoryScopeAll:
		return "全部"
	default:
		return strings.TrimSpace(scope)
	}
}

// MemoryScopePath 返回指定作用域的记忆文件路径；项目作用域需要已设置工作区。
func MemoryScopePath(scope, workDir string) (string, error) {
	switch NormalizeMemoryScope(scope) {
	case MemoryScopeProject:
		p := MemoryFile(workDir)
		if p == "" {
			return "", fmt.Errorf("未设置工作区，无法访问项目记忆")
		}
		return p, nil
	case MemoryScopeUser:
		p := UserMemoryFile()
		if p == "" {
			return "", fmt.Errorf("无法确定本机数据目录，无法访问用户级记忆")
		}
		return p, nil
	default:
		return "", fmt.Errorf("未知记忆作用域：%s", scope)
	}
}

func mutableMemoryScope(scope string) (string, error) {
	sc := NormalizeMemoryScope(scope)
	if sc != MemoryScopeProject && sc != MemoryScopeUser {
		return "", fmt.Errorf("记忆作用域只能是 user 或 project")
	}
	return sc, nil
}

func memoryFilePerm(scope string) os.FileMode {
	if NormalizeMemoryScope(scope) == MemoryScopeUser {
		return 0o600
	}
	return 0o644
}

// 疑似密钥/口令的明显形态：长期记忆会跨会话注入提示词，绝不能把凭据带进去。
var memorySecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:sk|rk|pk)-(?:proj-|live-|test-)?[A-Za-z0-9_-]{16,}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{20,}\b`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
	regexp.MustCompile(`(?i)\b(?:api[_-]?key|access[_-]?token|secret(?:[_-]?key)?|password|passwd|pwd|accountkey)\s*[:=：]\s*["']?[^\s"']{6,}`),
	regexp.MustCompile(`(?:密码|密钥|口令|令牌)\s*[:=：]\s*\S{6,}`),
}

// MemoryContainsSecret 判断文本是否疑似包含密钥、口令或访问令牌。
func MemoryContainsSecret(text string) bool {
	for _, re := range memorySecretPatterns {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

type memCacheItem struct {
	mtime time.Time
	size  int64
	text  string
}

var memCache = struct {
	sync.Mutex
	files map[string]memCacheItem
}{files: map[string]memCacheItem{}}

// readMemoryText 带 mtime 缓存地读取文件：每轮都拼系统提示，不能每次真读盘。
func readMemoryText(path string) string {
	if path == "" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		memCache.Lock()
		delete(memCache.files, path)
		memCache.Unlock()
		return ""
	}
	memCache.Lock()
	defer memCache.Unlock()
	if it, ok := memCache.files[path]; ok && it.mtime.Equal(st.ModTime()) && it.size == st.Size() {
		return it.text
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(data)
	memCache.files[path] = memCacheItem{mtime: st.ModTime(), size: st.Size(), text: text}
	return text
}

func invalidateMemoryCache(path string) {
	if path == "" {
		return
	}
	memCache.Lock()
	delete(memCache.files, path)
	memCache.Unlock()
}

func splitMemoryRawLines(raw string) []string {
	if raw == "" {
		return nil
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

type memRecord struct {
	lineIndex int
	entry     MemEntry
}

func memoryRecordID(line string, lineIndex int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", lineIndex, line)))
	return fmt.Sprintf("%x-%d", sum[:6], lineIndex)
}

func memoryRecordsFromText(text, scope string) ([]memRecord, []string) {
	lines := splitMemoryRawLines(text)
	return memoryRecordsFromLines(lines, scope), lines
}

func memoryRecordsFromLines(lines []string, scope string) []memRecord {
	out := make([]memRecord, 0)
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		e := parseMemLine(strings.TrimSpace(line[2:]))
		if e.Text == "" {
			continue
		}
		e.ID = memoryRecordID(line, i)
		e.Scope = scope
		out = append(out, memRecord{lineIndex: i, entry: e})
	}
	return out
}

func loadMemoryFromPath(path, scope string) []MemEntry {
	text := readMemoryText(path)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	recs, _ := memoryRecordsFromText(text, scope)
	out := make([]MemEntry, 0, len(recs))
	for i := len(recs) - 1; i >= 0; i-- {
		out = append(out, recs[i].entry)
	}
	return out
}

// LoadMemory 解析项目全部条目（新的在前）。
func LoadMemory(workDir string) []MemEntry {
	return loadMemoryFromPath(MemoryFile(workDir), MemoryScopeProject)
}

// LoadUserMemory 解析用户级全部条目（新的在前）。
func LoadUserMemory() []MemEntry {
	return loadMemoryFromPath(UserMemoryFile(), MemoryScopeUser)
}

// LoadMemories 按作用域读取记忆；scope=all 时合并并按日期倒序（同日用户级在前）。
func LoadMemories(scope, workDir string) ([]MemEntry, error) {
	switch NormalizeMemoryScope(scope) {
	case MemoryScopeProject:
		return LoadMemory(workDir), nil
	case MemoryScopeUser:
		return LoadUserMemory(), nil
	case MemoryScopeAll:
		user := LoadUserMemory()
		project := LoadMemory(workDir)
		out := make([]MemEntry, 0, len(user)+len(project))
		out = append(out, user...)
		out = append(out, project...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
		return out, nil
	default:
		return nil, fmt.Errorf("未知记忆作用域：%s", scope)
	}
}

func parseMemLine(s string) MemEntry {
	var e MemEntry
	if len(s) > 10 && s[4] == '-' && s[7] == '-' {
		e.At = s[:10]
		s = strings.TrimSpace(s[10:])
	}
	if strings.HasPrefix(s, "[") {
		if i := strings.Index(s, "]"); i > 0 {
			e.Tag = s[1:i]
			s = strings.TrimSpace(s[i+1:])
		}
	}
	e.Text = s
	return e
}

func normalizeMemoryText(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r", " "), "\n", " "))
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("记忆内容为空")
	}
	if MemoryContainsSecret(text) {
		return "", fmt.Errorf("记忆内容疑似包含密钥、口令或访问令牌，已拒绝保存；请移除敏感凭据后重试")
	}
	if r := []rune(text); len(r) > memoryTextRunes {
		text = string(r[:memoryTextRunes])
	}
	return text, nil
}

func normalizeMemoryTag(tag string) (string, error) {
	tag = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "]", " ").Replace(tag))
	if r := []rune(tag); len(r) > memoryTagRunes {
		tag = string(r[:memoryTagRunes])
	}
	if MemoryContainsSecret(tag) {
		return "", fmt.Errorf("记忆标签疑似包含密钥或口令，已拒绝保存")
	}
	return tag, nil
}

func formatMemoryLine(at, tag, text string) string {
	parts := []string{"-"}
	if at != "" {
		parts = append(parts, at)
	}
	if tag != "" {
		parts = append(parts, "["+tag+"]")
	}
	parts = append(parts, text)
	return strings.Join(parts, " ")
}

func readMemoryLines(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return splitMemoryRawLines(string(raw)), nil
}

func writeMemoryLines(path, scope string, lines []string) error {
	if len(lines) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		invalidateMemoryCache(path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := WriteFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), memoryFilePerm(scope)); err != nil {
		return err
	}
	invalidateMemoryCache(path)
	return nil
}

func countMemoryLines(lines []string) int {
	n := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "- ") && parseMemLine(strings.TrimSpace(line[2:])).Text != "" {
			n++
		}
	}
	return n
}

// trimOldestMemoryLines 在条目超过上限时从文件头删除最旧的记忆行，保留注释与其它行。
func trimOldestMemoryLines(lines []string, limit int) []string {
	if limit <= 0 {
		return lines
	}
	total := countMemoryLines(lines)
	if total <= limit {
		return lines
	}
	drop := total - limit
	out := make([]string, 0, len(lines)-drop)
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if drop > 0 && strings.HasPrefix(line, "- ") && parseMemLine(strings.TrimSpace(line[2:])).Text != "" {
			drop--
			continue
		}
		out = append(out, raw)
	}
	return out
}

var memWriteMu sync.Mutex

// AppendMemory 追加一条项目记忆；文本内的换行会被压成空格，保证一行一条。
func AppendMemory(workDir, tag, text string) (string, error) {
	return appendMemoryScoped(MemoryScopeProject, workDir, tag, text)
}

// AppendUserMemory 追加一条用户级记忆（跨会话/跨工作区共享）。
func AppendUserMemory(tag, text string) (string, error) {
	return appendMemoryScoped(MemoryScopeUser, "", tag, text)
}

// AppendMemoryScoped 按作用域追加一条记忆。
func AppendMemoryScoped(scope, workDir, tag, text string) (string, error) {
	sc, err := mutableMemoryScope(scope)
	if err != nil {
		return "", err
	}
	return appendMemoryScoped(sc, workDir, tag, text)
}

func appendMemoryScoped(scope, workDir, tag, text string) (string, error) {
	path, err := MemoryScopePath(scope, workDir)
	if err != nil {
		return "", err
	}
	text, err = normalizeMemoryText(text)
	if err != nil {
		return "", err
	}
	tag, err = normalizeMemoryTag(tag)
	if err != nil {
		return "", err
	}
	memWriteMu.Lock()
	defer memWriteMu.Unlock()
	lines, err := readMemoryLines(path)
	if err != nil {
		return "", err
	}
	line := formatMemoryLine(time.Now().Format("2006-01-02"), tag, text)
	lines = append(lines, line)
	lines = trimOldestMemoryLines(lines, memoryEntryLimit)
	if err := writeMemoryLines(path, scope, lines); err != nil {
		return "", err
	}
	return line + "\n", nil
}

// UpdateMemory 修改指定作用域里的一条记忆（按 ID 定位），保留原日期。
func UpdateMemory(scope, workDir, id, tag, text string) error {
	sc, err := mutableMemoryScope(scope)
	if err != nil {
		return err
	}
	path, err := MemoryScopePath(sc, workDir)
	if err != nil {
		return err
	}
	text, err = normalizeMemoryText(text)
	if err != nil {
		return err
	}
	tag, err = normalizeMemoryTag(tag)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrMemoryNotFound
	}
	memWriteMu.Lock()
	defer memWriteMu.Unlock()
	lines, err := readMemoryLines(path)
	if err != nil {
		return err
	}
	recs := memoryRecordsFromLines(lines, sc)
	idx := -1
	for i := range recs {
		if recs[i].entry.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrMemoryNotFound
	}
	rec := recs[idx]
	at := rec.entry.At
	if at == "" {
		at = time.Now().Format("2006-01-02")
	}
	lines[rec.lineIndex] = formatMemoryLine(at, tag, text)
	return writeMemoryLines(path, sc, lines)
}

// DeleteMemory 删除指定作用域里的一条记忆（按 ID 定位）。
func DeleteMemory(scope, workDir, id string) error {
	sc, err := mutableMemoryScope(scope)
	if err != nil {
		return err
	}
	path, err := MemoryScopePath(sc, workDir)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrMemoryNotFound
	}
	memWriteMu.Lock()
	defer memWriteMu.Unlock()
	lines, err := readMemoryLines(path)
	if err != nil {
		return err
	}
	recs := memoryRecordsFromLines(lines, sc)
	lineIndex := -1
	for i := range recs {
		if recs[i].entry.ID == id {
			lineIndex = recs[i].lineIndex
			break
		}
	}
	if lineIndex < 0 {
		return ErrMemoryNotFound
	}
	newLines := append(append([]string(nil), lines[:lineIndex]...), lines[lineIndex+1:]...)
	return writeMemoryLines(path, sc, newLines)
}

// ClearMemories 清空指定作用域的全部记忆（删除记忆文件）。
func ClearMemories(scope, workDir string) error {
	sc, err := mutableMemoryScope(scope)
	if err != nil {
		return err
	}
	path, err := MemoryScopePath(sc, workDir)
	if err != nil {
		return err
	}
	memWriteMu.Lock()
	defer memWriteMu.Unlock()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	invalidateMemoryCache(path)
	return nil
}

func filterMemories(all []MemEntry, keywords []string, limit int) []MemEntry {
	if len(keywords) == 0 {
		if limit > 0 && len(all) > limit {
			return all[:limit]
		}
		return all
	}
	var out []MemEntry
	for _, e := range all {
		low := strings.ToLower(e.Text + " " + e.Tag)
		for _, k := range keywords {
			k = strings.ToLower(strings.TrimSpace(k))
			if k != "" && strings.Contains(low, k) {
				out = append(out, e)
				break
			}
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// SearchMemory 按关键词检索项目记忆（任一关键词命中即算），空关键词返回全部。
func SearchMemory(workDir string, keywords []string, limit int) []MemEntry {
	return filterMemories(LoadMemory(workDir), keywords, limit)
}

// SearchMemories 按作用域检索长期记忆；scope=all 时搜索用户级与项目级。
func SearchMemories(scope, workDir string, keywords []string, limit int) ([]MemEntry, error) {
	all, err := LoadMemories(scope, workDir)
	if err != nil {
		return nil, err
	}
	return filterMemories(all, keywords, limit), nil
}

func memoryDigestOf(all []MemEntry, limit, maxChars int) string {
	if len(all) == 0 {
		return ""
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	var b strings.Builder
	for _, e := range all {
		line := e.Text
		if e.Tag != "" {
			line = "[" + e.Tag + "] " + line
		}
		b.WriteString("- " + line + "\n")
		if maxChars > 0 && b.Len() >= maxChars {
			b.WriteString("- …（更多记忆见「记忆」设置页或 memory_list）\n")
			break
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// MemoryDigest 生成注入系统提示的项目记忆摘要：取最近 limit 条，总长受限。
func MemoryDigest(workDir string, limit, maxChars int) string {
	return memoryDigestOf(LoadMemory(workDir), limit, maxChars)
}

// UserMemoryDigest 生成注入系统提示的用户级记忆摘要：取最近 limit 条，总长受限。
func UserMemoryDigest(limit, maxChars int) string {
	return memoryDigestOf(LoadUserMemory(), limit, maxChars)
}
