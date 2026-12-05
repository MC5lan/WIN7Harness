//go:build windows

package webchat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

const sessionFileVersion = 1

// sessionRecord is intentionally separate from the GDI app's session schema.
// Sharing the old schema requires decoupling the app store first; keeping a
// dedicated directory avoids corrupting existing desktop sessions while the
// WebView2 controller is being built.
type sessionRecord struct {
	Version  int           `json:"version"`
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Group    string        `json:"group,omitempty"`
	Archived bool          `json:"archived,omitempty"`
	Updated  time.Time     `json:"updated"`
	Messages []llm.Message `json:"messages"`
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
		if strings.TrimSpace(rec.ID) == "" {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

func (s *sessionStore) load(id string) (*sessionRecord, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var rec sessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	rec.ID = id
	if rec.Version == 0 {
		rec.Version = sessionFileVersion
	}
	return &rec, nil
}

func (s *sessionStore) save(rec *sessionRecord) error {
	rec.Version = sessionFileVersion
	rec.Updated = time.Now()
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

func newSessionID() string {
	return "web-" + time.Now().Format("20060102-150405.000")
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
				out = append(out, map[string]interface{}{"role": "你", "text": m.Content})
			}
		case "assistant":
			item := map[string]interface{}{"role": "WIN7 Harness", "text": m.Content}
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
