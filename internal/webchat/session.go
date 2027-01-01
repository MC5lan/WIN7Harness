//go:build windows

package webchat

import (
	"bytes"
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
	"sync/atomic"
	"syscall"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

const (
	sessionFileVersion = 1
	// sessionImageRefPrefix 是会话 JSON 里引用外置图片资源的标记；
	// 真正的 base64 图片存到 <store.dir>/.assets/<session>/<sha256>.<ext>，
	// 加载时再还原成 data URL，模型请求与导出逻辑保持不变。
	sessionImageRefPrefix = "w7h-img:"
	// historyPageMessages 是 state()/sessionHistory 每次下发给前端的历史消息条数。
	historyPageMessages = 120
)

type dailyUsageBucket struct {
	Tokens  int     `json:"tokens,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
	Turns   int     `json:"turns,omitempty"`
	Calls   int     `json:"calls,omitempty"`
}

type persistedToolStat struct {
	Name    string `json:"name"`
	Calls   int    `json:"calls"`
	Fails   int    `json:"fails,omitempty"`
	TotalMs int64  `json:"total_ms"`
	MaxMs   int64  `json:"max_ms"`
}

type sessionUsageStats struct {
	Model         string                      `json:"model,omitempty"`
	Turns         int                         `json:"turns,omitempty"`
	TokIn         int                         `json:"tok_in,omitempty"`
	TokOut        int                         `json:"tok_out,omitempty"`
	Cached        int                         `json:"cached,omitempty"`
	CacheW        int                         `json:"cache_w,omitempty"`
	LastHit       float64                     `json:"last_hit,omitempty"`
	Cost          float64                     `json:"cost,omitempty"`
	CostPlain     float64                     `json:"cost_plain,omitempty"`
	Precise       bool                        `json:"precise,omitempty"`
	FastModel     string                      `json:"fast_model,omitempty"`
	FastTurns     int                         `json:"fast_turns,omitempty"`
	FastTokIn     int                         `json:"fast_tok_in,omitempty"`
	FastTokOut    int                         `json:"fast_tok_out,omitempty"`
	FastCost      float64                     `json:"fast_cost,omitempty"`
	SubTurns      int                         `json:"sub_turns,omitempty"`
	SubTokIn      int                         `json:"sub_tok_in,omitempty"`
	SubTokOut     int                         `json:"sub_tok_out,omitempty"`
	SubCost       float64                     `json:"sub_cost,omitempty"`
	RouterOn      bool                        `json:"router_on,omitempty"`
	CompactCount  int                         `json:"compact_count,omitempty"`
	ContextWindow int                         `json:"context_window,omitempty"`
	Timing        agent.TimingSnapshot        `json:"timing,omitempty"`
	ToolStats     []persistedToolStat         `json:"tool_stats,omitempty"`
	Daily         map[string]dailyUsageBucket `json:"daily,omitempty"`
}

// sessionRecord is intentionally separate from the GDI app's session schema.
// Sharing the old schema requires decoupling the app store first; keeping a
// dedicated directory avoids corrupting existing desktop sessions while the
// WebView2 controller is being built.
type sessionRecord struct {
	Version  int    `json:"version"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Group    string `json:"group,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	// IsolatedWorkDir 非空时，本会话的引擎在该目录（通常是 git worktree）运行，
	// 与其它会话的文件改动隔离。IsolatedRepo 是所属主仓库，用于安全移除。
	IsolatedWorkDir string `json:"isolated_workdir,omitempty"`
	IsolatedRepo    string `json:"isolated_repo,omitempty"`
	// Order 是运行时从 session-order.json 注入的组内顺序；0 表示未手动排序。
	// 不写进会话文件，避免拖拽排序时重写整份历史。
	Order    int                `json:"-"`
	Created  time.Time          `json:"created,omitempty"`
	Updated  time.Time          `json:"updated"`
	Messages []llm.Message      `json:"messages,omitempty"`
	Stats    *sessionUsageStats `json:"stats,omitempty"`
	// MessageCount 是消息条数；元数据 JSON（不再内联 messages）与摘要列表都靠它判断空会话。
	// MetaOnly 表示这条记录来自 list() 的摘要，没有加载 Messages；
	// 保存这种记录会把磁盘上的完整历史覆盖成空，必须拒绝。
	MessageCount int  `json:"message_count,omitempty"`
	MetaOnly     bool `json:"-"`

	// persisted* 是当前进程里该记录已落盘消息日志的状态（不序列化）：
	// 下一次保存若前缀一致就只追加 JSONL 增量；旧内联布局/前缀变化/日志损坏时整份重写并迁移。
	persistedID      string
	persistedJSONL   bool
	persistedDamaged bool
	persistedMsgs    []llm.Message
	persistedRefs    map[string]bool
}

// sessionMeta 是会话侧车摘要（<id>.json.meta）：列表只读小文件 + 内存缓存，
// 不再为每次 turn_end/发送/切会话全量解析所有会话的历史 JSON。
type sessionMeta struct {
	Version           int       `json:"version"`
	ID                string    `json:"id"`
	Title             string    `json:"title,omitempty"`
	Group             string    `json:"group,omitempty"`
	Archived          bool      `json:"archived,omitempty"`
	IsolatedWorkDir   string    `json:"isolated_workdir,omitempty"`
	IsolatedRepo      string    `json:"isolated_repo,omitempty"`
	Created           time.Time `json:"created,omitempty"`
	Updated           time.Time `json:"updated"`
	MessageCount      int       `json:"message_count"`
	SourceSize        int64     `json:"source_size,omitempty"`
	SourceModUnixNano int64     `json:"source_mod_unix_nano,omitempty"`
}

func metaFromRecord(rec *sessionRecord, size, modNano int64) sessionMeta {
	return sessionMeta{
		Version:           rec.Version,
		ID:                rec.ID,
		Title:             rec.Title,
		Group:             rec.Group,
		Archived:          rec.Archived,
		IsolatedWorkDir:   rec.IsolatedWorkDir,
		IsolatedRepo:      rec.IsolatedRepo,
		Created:           rec.Created,
		Updated:           rec.Updated,
		MessageCount:      sessionMessageCount(rec),
		SourceSize:        size,
		SourceModUnixNano: modNano,
	}
}

func (m sessionMeta) record() sessionRecord {
	return sessionRecord{
		Version:         m.Version,
		ID:              m.ID,
		Title:           m.Title,
		Group:           m.Group,
		Archived:        m.Archived,
		IsolatedWorkDir: m.IsolatedWorkDir,
		IsolatedRepo:    m.IsolatedRepo,
		Created:         m.Created,
		Updated:         m.Updated,
		MessageCount:    m.MessageCount,
		MetaOnly:        true,
	}
}

type sessionMetaCacheEntry struct {
	size    int64
	modNano int64
	meta    sessionMeta
	valid   bool
}

type sessionStore struct {
	dir string
	// opMu 串行化同一 store 内的消息日志/元数据/资源写入与加载，避免读到半截追加行；
	// metaMu 只保护摘要缓存。
	opMu      sync.Mutex
	metaMu    sync.Mutex
	metaCache map[string]sessionMetaCacheEntry
}

func newSessionStore() *sessionStore {
	dir := filepath.Join(core.LocalDataDir(), "webui-sessions")
	_ = os.MkdirAll(dir, 0o700)
	return &sessionStore{dir: dir}
}

// sessionMessageCount 兼容完整记录与只带摘要的列表记录。
func sessionMessageCount(rec *sessionRecord) int {
	if rec == nil {
		return 0
	}
	if rec.MessageCount > 0 {
		return rec.MessageCount
	}
	return len(rec.Messages)
}

// list 返回会话摘要列表（Messages 为空、MetaOnly=true）。
// 稳态下只做 ReadDir + 内存缓存命中，不读取会话正文 JSON。
// 需要完整消息的调用方用 listFull() 或 load(id)。
func (s *sessionStore) list() []sessionRecord {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	out := make([]sessionRecord, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		meta, ok := s.metaForFile(e.Name(), info)
		if !ok {
			continue
		}
		out = append(out, meta.record())
	}
	orders := loadSessionOrders()
	for i := range out {
		out[i].Order = orders[out[i].ID]
	}
	// 手动排序优先；Order=0 视为未排序，保持“最新在前”，新会话也落在这里。
	sort.SliceStable(out, func(i, j int) bool {
		oi, oj := out[i].Order, out[j].Order
		if oi != oj {
			if oi == 0 {
				return true
			}
			if oj == 0 {
				return false
			}
			return oi < oj
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// listFull 加载全部会话的完整记录，仅供用量跨会话分析、全文搜索等确实需要正文的路径。
func (s *sessionStore) listFull() []sessionRecord {
	metas := s.list()
	out := make([]sessionRecord, 0, len(metas))
	for _, m := range metas {
		rec, err := s.load(m.ID)
		if err != nil {
			core.Logf("webchat: 读取会话 %s 失败，已跳过：%v", m.ID, err)
			continue
		}
		rec.Order = m.Order
		out = append(out, *rec)
	}
	return out
}

func (s *sessionStore) metaForFile(name string, info os.FileInfo) (sessionMeta, bool) {
	jsonPath := filepath.Join(s.dir, name)
	size, mod := info.Size(), info.ModTime().UnixNano()
	s.metaMu.Lock()
	if e, ok := s.metaCache[name]; ok && e.size == size && e.modNano == mod {
		s.metaMu.Unlock()
		return e.meta, e.valid
	}
	s.metaMu.Unlock()

	if meta, ok := readMetaSidecar(jsonPath, size, mod); ok {
		s.cacheMeta(name, size, mod, meta, true)
		return meta, true
	}
	rec, err := readSessionFile(jsonPath)
	if err != nil {
		core.Logf("webchat: 会话 %s 读取失败，已跳过：%v", name, err)
		s.cacheMeta(name, size, mod, sessionMeta{}, false)
		return sessionMeta{}, false
	}
	if strings.TrimSpace(rec.ID) == "" {
		s.cacheMeta(name, size, mod, sessionMeta{}, false)
		return sessionMeta{}, false
	}
	meta := metaFromRecord(rec, size, mod)
	// 旧版本没有侧车摘要：首次扫描时补写一份，之后启动不再解析历史正文。
	if body, err := json.Marshal(meta); err == nil {
		_ = core.WriteFileAtomic(jsonPath+".meta", body, 0o600)
	}
	s.cacheMeta(name, size, mod, meta, true)
	return meta, true
}

func (s *sessionStore) cacheMeta(name string, size, mod int64, meta sessionMeta, valid bool) {
	s.metaMu.Lock()
	if s.metaCache == nil {
		s.metaCache = make(map[string]sessionMetaCacheEntry)
	}
	s.metaCache[name] = sessionMetaCacheEntry{size: size, modNano: mod, meta: meta, valid: valid}
	s.metaMu.Unlock()
}

func readMetaSidecar(jsonPath string, size, modNano int64) (sessionMeta, bool) {
	data, err := os.ReadFile(jsonPath + ".meta")
	if err != nil {
		return sessionMeta{}, false
	}
	var meta sessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return sessionMeta{}, false
	}
	if meta.Version <= 0 || meta.Version > sessionFileVersion || strings.TrimSpace(meta.ID) == "" {
		return sessionMeta{}, false
	}
	// 正文文件被外部工具/旧版本/崩溃恢复改写时摘要失效，退回解析一次正文并刷新摘要。
	if meta.SourceSize != size || meta.SourceModUnixNano != modNano {
		return sessionMeta{}, false
	}
	return meta, true
}

func decodeSessionRecord(data []byte) (*sessionRecord, error) {
	var rec sessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	if rec.Version > sessionFileVersion {
		return nil, fmt.Errorf("会话文件版本 %d 高于当前程序支持的 %d，请升级 WIN7 Harness 后再打开", rec.Version, sessionFileVersion)
	}
	if rec.Version == 0 {
		rec.Version = sessionFileVersion
	}
	// 旧格式把 messages 内联在元数据 JSON 里；新的 JSONL 布局靠 message_count 字段。
	if len(rec.Messages) > 0 {
		rec.MessageCount = len(rec.Messages)
	} else if rec.MessageCount < 0 {
		rec.MessageCount = 0
	}
	return &rec, nil
}

func readSessionFile(path string) (*sessionRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeSessionRecord(data)
}

func (s *sessionStore) load(id string) (*sessionRecord, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	data, err := readFileShared(s.path(id))
	if err != nil {
		return nil, err
	}
	rec, err := decodeSessionRecord(data)
	if err != nil {
		return nil, err
	}
	rec.ID = id
	rec.MetaOnly = false
	assetsDir := s.assetsDir(id)

	// 消息正文优先从追加式 <id>.jsonl 读取；日志存在时它是最新完整消息源。
	logMsgs, logExists, damaged, lerr := s.readMessageLog(id)
	if lerr != nil {
		return nil, lerr
	}
	if logExists {
		rec.persistedRefs = collectImageRefs(logMsgs)
		rec.Messages = hydrateSessionImages(assetsDir, logMsgs)
		rec.MessageCount = len(rec.Messages)
		rec.persistedMsgs = append([]llm.Message(nil), rec.Messages...)
		rec.persistedJSONL = true
		rec.persistedDamaged = damaged
		rec.persistedID = id
		return rec, nil
	}
	// 兼容旧版/上版会话：messages 内联在 <id>.json（可能含 w7h-img: 引用），下次保存迁移为 JSONL。
	if len(rec.Messages) > 0 {
		rec.persistedRefs = collectImageRefs(rec.Messages)
		rec.Messages = hydrateSessionImages(assetsDir, rec.Messages)
		rec.MessageCount = len(rec.Messages)
		rec.persistedMsgs = append([]llm.Message(nil), rec.Messages...)
		rec.persistedJSONL = false
		rec.persistedDamaged = false
		rec.persistedID = id
		return rec, nil
	}
	// 空会话（新元数据无 messages，或旧 messages:[]）：下一次追加/保存直接落 JSONL。
	rec.Messages = nil
	rec.MessageCount = 0
	rec.persistedMsgs = nil
	rec.persistedRefs = map[string]bool{}
	rec.persistedJSONL = true
	rec.persistedDamaged = false
	rec.persistedID = id
	return rec, nil
}

// readFileShared 读取可能正被后台保存原子替换的会话文件：Windows 共享冲突
// （ERROR_SHARING_VIOLATION / ERROR_LOCK_VIOLATION）时短暂重试，而不是直接报错。
func readFileShared(path string) ([]byte, error) {
	var data []byte
	var err error
	for i := 0; i < 12; i++ {
		data, err = os.ReadFile(path)
		if err == nil || !isFileBusy(err) {
			return data, err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return data, err
}

func isFileBusy(err error) bool {
	return errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))
}

func (s *sessionStore) save(rec *sessionRecord) error {
	return s.saveWithUpdated(rec, time.Now())
}

// saveKeepUpdated 写入会话内容但保留 Updated：切换会话只是把内存状态落盘，
// 不应该改变侧栏的“最新在前”排序。
func (s *sessionStore) saveKeepUpdated(rec *sessionRecord) error {
	updated := rec.Updated
	if updated.IsZero() {
		updated = time.Now()
	}
	return s.saveWithUpdated(rec, updated)
}

func (s *sessionStore) saveWithUpdated(rec *sessionRecord, updated time.Time) error {
	if rec == nil {
		return errors.New("会话记录为空")
	}
	if rec.Version > sessionFileVersion {
		return fmt.Errorf("拒绝保存版本 %d 的会话（当前支持 %d），避免降级覆盖", rec.Version, sessionFileVersion)
	}
	if rec.MetaOnly {
		// 防御：list() 返回的摘要记录没有 Messages，直接保存会清空磁盘历史。
		return fmt.Errorf("会话 %s 仅加载了摘要，拒绝覆盖保存", rec.ID)
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	rec.Version = sessionFileVersion
	now := time.Now()
	if rec.Created.IsZero() {
		rec.Created = now
	}
	rec.Updated = updated
	rec.MessageCount = len(rec.Messages)
	if err := s.persistRecordLocked(rec); err != nil {
		return err
	}
	return nil
}

// persistRecordLocked 把会话落盘：消息走追加式 <id>.jsonl，元数据走紧凑 <id>.json + .meta 侧车。
// 仅当消息前缀一致且已是 JSONL 布局时追加增量；前缀变化（截断/重生成/压缩/编辑）或旧布局迁移时
// 整份原子重写消息日志，并回收不再被引用的孤儿图片资源。调用方需持有 opMu。
func (s *sessionStore) persistRecordLocked(rec *sessionRecord) error {
	logPath := s.logPath(rec.ID)
	canAppend := rec.persistedID == rec.ID && rec.persistedJSONL && !rec.persistedDamaged &&
		len(rec.Messages) >= len(rec.persistedMsgs) &&
		messagePrefixEqual(rec.persistedMsgs, rec.Messages)
	rewrote := false
	var usedRefs map[string]bool
	if canAppend {
		delta := rec.Messages[len(rec.persistedMsgs):]
		if len(delta) > 0 {
			diskDelta, deltaRefs := s.prepareMessagesForDisk(rec.ID, delta)
			data, err := encodeMessagesJSONL(diskDelta)
			if err != nil {
				return err
			}
			if err := s.appendMessageLog(logPath, data); err != nil {
				// 可能已写入半截行：标记损坏，下次保存整份重写修复。
				rec.persistedDamaged = true
				return err
			}
			rec.persistedRefs = mergeRefs(rec.persistedRefs, deltaRefs)
		}
		rec.persistedMsgs = append([]llm.Message(nil), rec.Messages...)
	} else {
		diskMsgs, allRefs := s.prepareMessagesForDisk(rec.ID, rec.Messages)
		data, err := encodeMessagesJSONL(diskMsgs)
		if err != nil {
			return err
		}
		if len(data) == 0 {
			if err := os.Remove(logPath); err != nil && !os.IsNotExist(err) {
				return err
			}
		} else if err := core.WriteFileAtomic(logPath, data, 0o600); err != nil {
			return err
		}
		rec.persistedMsgs = append([]llm.Message(nil), rec.Messages...)
		rec.persistedRefs = allRefs
		rec.persistedJSONL = true
		rec.persistedDamaged = false
		rec.persistedID = rec.ID
		usedRefs = allRefs
		rewrote = true
	}

	// 元数据 JSON 不再内联 messages，只留会话元信息/统计与 message_count。
	metaRec := *rec
	metaRec.Messages = nil
	metaRec.MetaOnly = false
	metaData, err := json.Marshal(&metaRec)
	if err != nil {
		return err
	}
	jsonPath := s.path(rec.ID)
	if err := core.WriteFileAtomic(jsonPath, metaData, 0o600); err != nil {
		return err
	}
	size := int64(len(metaData))
	mod := time.Now().UnixNano()
	if st, err := os.Stat(jsonPath); err == nil {
		size, mod = st.Size(), st.ModTime().UnixNano()
	}
	meta := metaFromRecord(rec, size, mod)
	if body, err := json.Marshal(meta); err == nil {
		if err := core.WriteFileAtomic(jsonPath+".meta", body, 0o600); err != nil {
			core.Logf("webchat: 写入会话摘要 %s 失败（不影响正文）：%v", rec.ID, err)
		}
	}
	s.cacheMeta(filepath.Base(jsonPath), size, mod, meta, true)
	if rewrote {
		s.gcAssets(rec.ID, usedRefs)
	}
	return nil
}

func (s *sessionStore) logPath(id string) string {
	return filepath.Join(s.dir, safeSessionID(id)+".jsonl")
}

func encodeMessagesJSONL(msgs []llm.Message) ([]byte, error) {
	var buf bytes.Buffer
	for i := range msgs {
		line, err := json.Marshal(msgs[i])
		if err != nil {
			return nil, err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func (s *sessionStore) appendMessageLog(logPath string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	n, werr := f.Write(data)
	if werr == nil && n != len(data) {
		werr = fmt.Errorf("会话日志只写入 %d/%d 字节", n, len(data))
	}
	if werr == nil {
		werr = f.Sync()
	}
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

// readMessageLog 逐行读取 <id>.jsonl。崩溃留下的半截尾行/损坏行会被跳过并标记 damaged，
// 下次保存整份重写修复；不返回错误，避免单行损坏导致整个会话打不开。
func (s *sessionStore) readMessageLog(id string) (msgs []llm.Message, exists, damaged bool, err error) {
	data, rerr := readFileShared(s.logPath(id))
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return nil, false, false, nil
		}
		return nil, false, false, rerr
	}
	for len(data) > 0 {
		idx := bytes.IndexByte(data, '\n')
		var line []byte
		complete := idx >= 0
		if complete {
			line = data[:idx]
			data = data[idx+1:]
		} else {
			line = data
			data = nil
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m llm.Message
		if uerr := json.Unmarshal(line, &m); uerr != nil {
			damaged = true
			core.Logf("webchat: 会话 %s 消息日志存在损坏行（已跳过，下次保存重写）：%v", id, uerr)
			continue
		}
		if !complete {
			// 完整 JSON 但缺少换行：保留消息并标记，下次保存补齐。
			damaged = true
		}
		msgs = append(msgs, m)
	}
	return msgs, true, damaged, nil
}

func messagePrefixEqual(old, cur []llm.Message) bool {
	if len(cur) < len(old) {
		return false
	}
	for i := range old {
		if !sameLLMMessage(&old[i], &cur[i]) {
			return false
		}
	}
	return true
}

func sameLLMMessage(a, b *llm.Message) bool {
	if a.Role != b.Role || a.Content != b.Content || a.Reasoning != b.Reasoning ||
		a.Name != b.Name || a.ToolCallID != b.ToolCallID || a.Cache != b.Cache || a.Hidden != b.Hidden {
		return false
	}
	if len(a.ToolCalls) != len(b.ToolCalls) {
		return false
	}
	for i := range a.ToolCalls {
		x, y := &a.ToolCalls[i], &b.ToolCalls[i]
		if x.ID != y.ID || x.Type != y.Type || x.Function.Name != y.Function.Name ||
			x.Function.Arguments != y.Function.Arguments || x.ThoughtSignature != y.ThoughtSignature {
			return false
		}
	}
	if len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		x, y := &a.Parts[i], &b.Parts[i]
		if x.Type != y.Type || x.Text != y.Text {
			return false
		}
		if (x.ImageURL == nil) != (y.ImageURL == nil) {
			return false
		}
		if x.ImageURL != nil && (x.ImageURL.URL != y.ImageURL.URL || x.ImageURL.Detail != y.ImageURL.Detail) {
			return false
		}
		if (x.CacheControl == nil) != (y.CacheControl == nil) {
			return false
		}
		if x.CacheControl != nil && y.CacheControl != nil && x.CacheControl.Type != y.CacheControl.Type {
			return false
		}
	}
	return true
}

// prepareMessagesForDisk 返回用于写入 JSONL 的消息副本：内联 base64 图片转存为内容寻址资源文件，
// 日志只保留 w7h-img:<sha256>.<ext> 引用；同时返回本批消息引用的资源集合供 GC 使用。
func (s *sessionStore) prepareMessagesForDisk(id string, msgs []llm.Message) ([]llm.Message, map[string]bool) {
	out := make([]llm.Message, len(msgs))
	copy(out, msgs)
	assetsDir := s.assetsDir(id)
	var refs map[string]bool
	for i := range out {
		collectRefsFromParts(out[i].Parts, &refs)
		if !messageHasInlineImage(&out[i]) {
			continue
		}
		parts := append([]llm.Part(nil), out[i].Parts...)
		changed := false
		for j := range parts {
			p := &parts[j]
			if p.Type != "image_url" || p.ImageURL == nil || !strings.HasPrefix(p.ImageURL.URL, "data:image/") {
				continue
			}
			ref, ok := s.storeInlineImage(assetsDir, p.ImageURL.URL)
			if !ok {
				continue
			}
			img := *p.ImageURL
			img.URL = sessionImageRefPrefix + ref
			p.ImageURL = &img
			changed = true
			addImageRef(&refs, ref)
		}
		if changed {
			out[i].Parts = parts
		}
	}
	return out, refs
}

func addImageRef(refs *map[string]bool, ref string) {
	if ref == "" {
		return
	}
	if *refs == nil {
		*refs = make(map[string]bool)
	}
	(*refs)[ref] = true
}

func collectRefsFromParts(parts []llm.Part, refs *map[string]bool) {
	for _, p := range parts {
		if p.Type == "image_url" && p.ImageURL != nil && strings.HasPrefix(p.ImageURL.URL, sessionImageRefPrefix) {
			addImageRef(refs, strings.TrimPrefix(p.ImageURL.URL, sessionImageRefPrefix))
		}
	}
}

func collectImageRefs(msgs []llm.Message) map[string]bool {
	var refs map[string]bool
	for i := range msgs {
		collectRefsFromParts(msgs[i].Parts, &refs)
	}
	return refs
}

func mergeRefs(dst, src map[string]bool) map[string]bool {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]bool, len(src))
	}
	for k := range src {
		dst[k] = true
	}
	return dst
}

// gcAssets 删除会话资源目录里不再被任何已保存消息引用的孤儿图片。
func (s *sessionStore) gcAssets(id string, refs map[string]bool) {
	dir := s.assetsDir(id)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() || refs[e.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !os.IsNotExist(err) {
			core.Logf("webchat: 清理孤儿会话图片 %s 失败：%v", e.Name(), err)
		}
	}
}

func messageHasInlineImage(m *llm.Message) bool {
	if m == nil {
		return false
	}
	for _, p := range m.Parts {
		if p.Type == "image_url" && p.ImageURL != nil && strings.HasPrefix(p.ImageURL.URL, "data:image/") {
			return true
		}
	}
	return false
}

func (s *sessionStore) assetsDir(id string) string {
	return filepath.Join(s.dir, ".assets", safeSessionID(id))
}

func imageExtForMime(mime string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return ".png", true
	case "image/jpeg", "image/jpg":
		return ".jpg", true
	case "image/gif":
		return ".gif", true
	case "image/webp":
		return ".webp", true
	case "image/bmp":
		return ".bmp", true
	}
	return "", false
}

func imageMimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	}
	return "image/png"
}

// storeInlineImage 把 data URL 解码为内容寻址资源文件，返回相对文件名。
// 格式不支持/解码失败/写盘失败时返回 false，调用方保留原内联 URL（不丢数据）。
func (s *sessionStore) storeInlineImage(assetsDir, dataURL string) (string, bool) {
	const marker = ";base64,"
	idx := strings.Index(dataURL, marker)
	if idx < 0 {
		return "", false
	}
	mime := strings.TrimPrefix(dataURL[:idx], "data:")
	ext, ok := imageExtForMime(mime)
	if !ok {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[idx+len(marker):])
	if err != nil || len(raw) == 0 {
		return "", false
	}
	sum := sha256.Sum256(raw)
	name := fmt.Sprintf("%x%s", sum, ext)
	if err := os.MkdirAll(assetsDir, 0o700); err != nil {
		return "", false
	}
	path := filepath.Join(assetsDir, name)
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(raw)) {
		return name, true
	}
	if err := core.WriteFileAtomic(path, raw, 0o600); err != nil {
		core.Logf("webchat: 保存会话图片失败（保留内联）：%v", err)
		return "", false
	}
	return name, true
}

func validImageRef(ref string) bool {
	dot := strings.LastIndexByte(ref, '.')
	if dot != 64 {
		return false
	}
	for i := 0; i < dot; i++ {
		c := ref[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	switch ref[dot+1:] {
	case "png", "jpg", "jpeg", "gif", "webp", "bmp":
		return true
	}
	return false
}

func readSessionImageRef(assetsDir, ref string) (string, bool) {
	if !validImageRef(ref) {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(assetsDir, ref))
	if err != nil || len(data) == 0 {
		return "", false
	}
	return "data:" + imageMimeForExt(filepath.Ext(ref)) + ";base64," + base64.StdEncoding.EncodeToString(data), true
}

// hydrateSessionImages 把磁盘上的图片引用还原为 data URL；资源缺失时丢弃该图片段，
// 不影响会话正文加载。返回处理后的消息切片。
func hydrateSessionImages(assetsDir string, msgs []llm.Message) []llm.Message {
	for i := range msgs {
		parts := msgs[i].Parts
		if len(parts) == 0 {
			continue
		}
		changed := false
		for j := range parts {
			p := &parts[j]
			if p.Type != "image_url" || p.ImageURL == nil || !strings.HasPrefix(p.ImageURL.URL, sessionImageRefPrefix) {
				continue
			}
			ref := strings.TrimPrefix(p.ImageURL.URL, sessionImageRefPrefix)
			dataURL, ok := readSessionImageRef(assetsDir, ref)
			img := *p.ImageURL
			if ok {
				img.URL = dataURL
			} else {
				core.Logf("webchat: 会话图片资源缺失，已跳过：%s", ref)
				img.URL = ""
			}
			p.ImageURL = &img
			changed = true
		}
		if changed {
			kept := parts[:0]
			for _, p := range parts {
				if p.Type == "image_url" && p.ImageURL != nil && p.ImageURL.URL == "" {
					continue
				}
				kept = append(kept, p)
			}
			msgs[i].Parts = kept
		}
	}
	return msgs
}

func (s *sessionStore) delete(id string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := os.Remove(s.path(id)); err != nil {
		return err
	}
	_ = os.Remove(s.path(id) + ".meta")
	_ = os.Remove(s.logPath(id))
	_ = os.RemoveAll(s.assetsDir(id))
	s.metaMu.Lock()
	delete(s.metaCache, filepath.Base(s.path(id)))
	s.metaMu.Unlock()
	return nil
}

func (s *sessionStore) path(id string) string {
	return filepath.Join(s.dir, safeSessionID(id)+".json")
}

func safeSessionID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "session"
	}
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "session"
	}
	return b.String()
}

var sessionSeq uint64

// newSessionID 用纳秒 + 原子计数保证同一毫秒内并发新建也不会撞 ID。
// 旧格式只有毫秒精度，UI 新会话与托盘新会话竞态时会互相覆盖会话文件。
func newSessionID() string {
	return fmt.Sprintf("web-%d-%d", time.Now().UnixNano(), atomic.AddUint64(&sessionSeq, 1))
}

func sessionTitle(text string) string {
	text = strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if text == "" {
		return "新会话"
	}
	r := []rune(text)
	if len(r) > 42 {
		r = append(r[:42], '…')
	}
	return string(r)
}

func isToolImageSourceName(name string) bool {
	switch name {
	case "read_image", "browser_observe", "desktop_screenshot", "desktop_clipboard",
		"desktop_mouse", "desktop_window", "desktop_uia", "send_keys":
		return true
	}
	return false
}

func extractQuotedImageNames(content string) []string {
	const prefix = "图片「"
	const suffix = "」"
	var names []string
	rest := content
	for {
		i := strings.Index(rest, prefix)
		if i < 0 {
			break
		}
		rest = rest[i+len(prefix):]
		j := strings.Index(rest, suffix)
		if j < 0 {
			break
		}
		name := strings.TrimSpace(rest[:j])
		if name != "" {
			names = append(names, name)
		}
		rest = rest[j+len(suffix):]
	}
	return names
}

// extractMessageImageMeta 只提取轻量的图片定位/引用元数据，绝不把 base64 data URL 放入历史 JSON。
func extractMessageImageMeta(parts []llm.Part, msgIdx int, content string, isToolImg bool) []map[string]interface{} {
	if len(parts) == 0 {
		return nil
	}
	var names []string
	if !isToolImg && content != "" {
		names = extractQuotedImageNames(content)
	}
	var out []map[string]interface{}
	n := 0
	for j, p := range parts {
		if p.Type != "image_url" || p.ImageURL == nil || strings.TrimSpace(p.ImageURL.URL) == "" {
			continue
		}
		n++
		name := ""
		if n-1 < len(names) {
			name = names[n-1]
		} else if isToolImg {
			name = fmt.Sprintf("工具图片 %d", n)
		} else {
			name = fmt.Sprintf("图片 %d", n)
		}
		meta := map[string]interface{}{
			"msg_idx":  msgIdx,
			"part_idx": j,
			"name":     name,
		}
		if strings.HasPrefix(p.ImageURL.URL, sessionImageRefPrefix) {
			meta["ref"] = strings.TrimPrefix(p.ImageURL.URL, sessionImageRefPrefix)
		}
		out = append(out, meta)
	}
	return out
}

func attachToolImages(out []map[string]interface{}, imgMeta []map[string]interface{}) bool {
	for i := len(out) - 1; i >= 0; i-- {
		tools, ok := out[i]["tools"].([]map[string]interface{})
		if !ok || len(tools) == 0 {
			continue
		}
		targetIdx := -1
		for j := len(tools) - 1; j >= 0; j-- {
			name, _ := tools[j]["name"].(string)
			if isToolImageSourceName(name) {
				targetIdx = j
				break
			}
		}
		if targetIdx < 0 {
			targetIdx = len(tools) - 1
		}
		existing, _ := tools[targetIdx]["images"].([]map[string]interface{})
		tools[targetIdx]["images"] = append(existing, imgMeta...)
		out[i]["tools"] = tools
		return true
	}
	return false
}

func historyView(msgs []llm.Message) []map[string]interface{} {
	return historyViewAt(msgs, 0)
}

func historyViewAt(msgs []llm.Message, startOffset int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(msgs))
	for i, m := range msgs {
		absIdx := startOffset + i
		switch m.Role {
		case "user":
			hasText := strings.TrimSpace(m.Content) != ""
			imgMeta := extractMessageImageMeta(m.Parts, absIdx, m.Content, !hasText)
			if hasText {
				item := map[string]interface{}{"role": "你", "text": m.Content}
				if m.Steer {
					item["steer"] = true
				}
				if len(imgMeta) > 0 {
					item["images"] = imgMeta
				}
				out = append(out, item)
			} else if len(imgMeta) > 0 {
				if !attachToolImages(out, imgMeta) {
					out = append(out, map[string]interface{}{"role": "WIN7 Harness", "text": "", "images": imgMeta})
				}
			}
		case "assistant":
			item := map[string]interface{}{"role": "WIN7 Harness", "text": m.Content}
			if m.Interrupted {
				item["interrupted"] = true
			}
			if strings.TrimSpace(m.Reasoning) != "" {
				item["reasoning"] = m.Reasoning
			}
			if len(m.ToolCalls) > 0 {
				tools := make([]map[string]interface{}, 0, len(m.ToolCalls))
				for _, call := range m.ToolCalls {
					tools = append(tools, map[string]interface{}{
						"id": call.ID, "name": call.Function.Name, "args": call.Function.Arguments,
					})
				}
				item["tools"] = tools
			}
			if strings.TrimSpace(m.Content) != "" || strings.TrimSpace(m.Reasoning) != "" || len(m.ToolCalls) > 0 {
				out = append(out, item)
			}
		case "tool":
			// Attach the result to the matching historical tool card.
			matched := false
			for i := len(out) - 1; i >= 0 && !matched; i-- {
				tools, ok := out[i]["tools"].([]map[string]interface{})
				if !ok {
					continue
				}
				for j := len(tools) - 1; j >= 0; j-- {
					if tools[j]["id"] == m.ToolCallID {
						tools[j]["detail"] = m.Content
						out[i]["tools"] = tools
						matched = true
						break
					}
				}
			}
		}
	}
	return out
}

// historyPage 取 msgs 中位于 before 之前（不含 before）的最近一页显示消息。
// before<=0 或超出长度时取末尾一页。返回：显示消息、本页起始原始下标、
// 是否还有更早消息、以及 start 之前的用户消息数（前端编辑/重发索引偏移）。
func historyPage(msgs []llm.Message, before, limit int) (items []map[string]interface{}, start int, hasMore bool, userOffset int) {
	if limit <= 0 {
		limit = historyPageMessages
	}
	if limit > 300 {
		limit = 300
	}
	end := before
	if end <= 0 || end > len(msgs) {
		end = len(msgs)
	}
	start = end - limit
	if start < 0 {
		start = 0
	}
	// 不把 tool 结果和它所属的 assistant(tool_calls) 拆到两页。
	for start > 0 && msgs[start].Role == "tool" {
		start--
	}
	for i := 0; i < start; i++ {
		if msgs[i].Role == "user" && strings.TrimSpace(msgs[i].Content) != "" {
			userOffset++
		}
	}
	return historyViewAt(msgs[start:end], start), start, start > 0, userOffset
}

func isReusableEmptySession(rec *sessionRecord) bool {
	if rec == nil || rec.Archived || sessionMessageCount(rec) > 0 {
		return false
	}
	t := strings.TrimSpace(rec.Title)
	return t == "" || t == "新会话"
}
