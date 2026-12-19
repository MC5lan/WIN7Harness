//go:build windows

package webchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

const sessionFileVersion = 1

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
	Messages []llm.Message      `json:"messages"`
	Stats    *sessionUsageStats `json:"stats,omitempty"`
}

type sessionStore struct {
	dir string
}

func newSessionStore() *sessionStore {
	dir := filepath.Join(core.LocalDataDir(), "webui-sessions")
	_ = os.MkdirAll(dir, 0o700)
	return &sessionStore{dir: dir}
}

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
		var rec sessionRecord
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			core.Logf("webchat: 读取会话 %s 失败，已跳过：%v", e.Name(), err)
			continue
		}
		if err := json.Unmarshal(data, &rec); err != nil {
			// 单个坏文件不能拖垮整个列表，但要留下日志，避免“会话凭空消失”无从排查。
			core.Logf("webchat: 会话 %s 解析失败，已跳过：%v", e.Name(), err)
			continue
		}
		if rec.Version > sessionFileVersion {
			// 不能把未来版本的记录交给旧代码：批量操作会按旧结构回写，
			// 把新字段（甚至消息本身）静默覆盖掉。
			core.Logf("webchat: 会话 %s 版本 %d 高于当前支持的 %d，已跳过", e.Name(), rec.Version, sessionFileVersion)
			continue
		}
		if strings.TrimSpace(rec.ID) == "" {
			continue
		}
		out = append(out, rec)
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

func (s *sessionStore) load(id string) (*sessionRecord, error) {
	data, err := readFileShared(s.path(id))
	if err != nil {
		return nil, err
	}
	var rec sessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	if rec.Version > sessionFileVersion {
		return nil, fmt.Errorf("会话文件版本 %d 高于当前程序支持的 %d，请升级 WIN7 Harness 后再打开", rec.Version, sessionFileVersion)
	}
	rec.ID = id
	if rec.Version == 0 {
		rec.Version = sessionFileVersion
	}
	return &rec, nil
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
	if rec.Version > sessionFileVersion {
		return fmt.Errorf("拒绝保存版本 %d 的会话（当前支持 %d），避免降级覆盖", rec.Version, sessionFileVersion)
	}
	rec.Version = sessionFileVersion
	now := time.Now()
	if rec.Created.IsZero() {
		rec.Created = now
	}
	rec.Updated = updated
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(s.path(rec.ID), data, 0o600)
}

func (s *sessionStore) delete(id string) error {
	return os.Remove(s.path(id))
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

func historyView(msgs []llm.Message) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" {
				item := map[string]interface{}{"role": "你", "text": m.Content}
				if m.Steer {
					item["steer"] = true
				}
				out = append(out, item)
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

func isReusableEmptySession(rec *sessionRecord) bool {
	if rec == nil || rec.Archived || len(rec.Messages) > 0 {
		return false
	}
	t := strings.TrimSpace(rec.Title)
	return t == "" || t == "新会话"
}
