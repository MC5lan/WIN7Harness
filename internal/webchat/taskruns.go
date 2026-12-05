//go:build windows

package webchat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"win7harness/internal/core"
)

// taskRun 是一次后台任务（定时/守护/手动立即运行）的执行记录。
// 只保留最近 60 条，正文截断，避免历史文件无限增长。
type taskRun struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"` // schedule / watch / manual
	Title      string    `json:"title"`
	Started    time.Time `json:"started"`
	DurationMS int64     `json:"duration_ms"`
	Status     string    `json:"status"` // ok / partial / failed / denied / timeout / no-model / error
	Output     string    `json:"output,omitempty"`
	Error      string    `json:"error,omitempty"`
	Tokens     int       `json:"tokens,omitempty"`
}

type taskRunStore struct {
	mu    sync.Mutex
	path  string
	items []taskRun
}

func taskRunsPath() string {
	return filepath.Join(core.LocalDataDir(), "task-runs.json")
}

func newTaskRunStore() *taskRunStore {
	s := &taskRunStore{path: taskRunsPath()}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return s
	}
	var items []taskRun
	if err := json.Unmarshal(data, &items); err != nil {
		core.Logf("webchat: 后台任务记录解析失败，已忽略：%v", err)
		return s
	}
	s.items = items
	return s
}

func (s *taskRunStore) add(r taskRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append([]taskRun{r}, s.items...)
	if len(s.items) > 60 {
		s.items = s.items[:60]
	}
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		core.Logf("webchat: 后台任务记录序列化失败：%v", err)
		return
	}
	if err := core.WriteFileAtomic(s.path, data, 0o600); err != nil {
		core.Logf("webchat: 后台任务记录写盘失败：%v", err)
	}
}

func (s *taskRunStore) list(limit int) []taskRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > len(s.items) {
		limit = len(s.items)
	}
	out := make([]taskRun, limit)
	copy(out, s.items[:limit])
	return out
}

func (s *taskRunStore) get(id string) (taskRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.items {
		if r.ID == id {
			return r, true
		}
	}
	return taskRun{}, false
}

func (s *taskRunStore) view(limit int) []map[string]interface{} {
	runs := s.list(limit)
	out := make([]map[string]interface{}, 0, len(runs))
	for _, r := range runs {
		summary := strings.TrimSpace(r.Output)
		if summary == "" {
			summary = strings.TrimSpace(r.Error)
		}
		if i := strings.IndexByte(summary, '\n'); i >= 0 {
			summary = summary[:i]
		}
		out = append(out, map[string]interface{}{
			"id": r.ID, "source": r.Source, "title": r.Title,
			"started":     r.Started.Format("01-02 15:04:05"),
			"duration_ms": r.DurationMS, "status": r.Status,
			"summary": clipRunes(summary, 120), "tokens": r.Tokens,
			"error": clipRunes(r.Error, 200),
		})
	}
	return out
}

func (s *taskRunStore) failed(limit int) []map[string]interface{} {
	runs := s.list(60)
	out := make([]map[string]interface{}, 0, limit)
	for _, r := range runs {
		if r.Status == "ok" {
			continue
		}
		out = append(out, map[string]interface{}{
			"id": r.ID, "title": r.Title, "status": r.Status,
			"started": r.Started.Format("01-02 15:04"), "error": clipRunes(r.Error, 160),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (b *Backend) taskRuns() *taskRunStore {
	b.runOnce.Do(func() { b.runStore = newTaskRunStore() })
	return b.runStore
}

func (b *Backend) appendTaskRun(r taskRun) {
	b.taskRuns().add(r)
}

func (b *Backend) taskRunView(limit int) []map[string]interface{} {
	return b.taskRuns().view(limit)
}

func (b *Backend) taskRunDetail(id string) (map[string]interface{}, error) {
	r, ok := b.taskRuns().get(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	return map[string]interface{}{
		"id": r.ID, "source": r.Source, "title": r.Title,
		"started":     r.Started.Format("2006-01-02 15:04:05"),
		"duration_ms": r.DurationMS, "status": r.Status,
		"output": r.Output, "error": r.Error, "tokens": r.Tokens,
	}, nil
}

func newTaskRunID() string {
	return "run-" + time.Now().Format("20060102-150405.000")
}
