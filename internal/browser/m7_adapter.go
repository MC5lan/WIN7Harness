package browser

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// M7ContextInfo 是命名隔离 Context/Page 的稳定摘要（SPEC-072/076）。
type M7ContextInfo struct {
	ID       string `json:"id"`
	PageID   string `json:"page_id"`
	URL      string `json:"url,omitempty"`
	Title    string `json:"title,omitempty"`
	Isolated bool   `json:"isolated"`
	Active   bool   `json:"active"`
}

type m7ContextEntry struct {
	id       string
	ctx      pwcore.Context
	page     pwcore.Page
	isolated bool
}

var m7ContextIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func (m *Manager) ensureM7Locked() {
	if m.m7Contexts == nil {
		m.m7Contexts = map[string]*m7ContextEntry{}
	}
}

func m7PageAlive(p pwcore.Page) bool {
	if p == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := p.Title(ctx)
	return err == nil
}

func m7PageTitle(p pwcore.Page) string {
	if p == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	t, err := p.Title(ctx)
	if err != nil {
		return ""
	}
	return t
}

func (m *Manager) m7ActiveTargetID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeTarget
}

func (m *Manager) m7SetActivePage(eng *page.Engine, p pwcore.Page) {
	if p == nil {
		return
	}
	id := p.ID()
	m.mu.Lock()
	m.activeTarget = id
	m.lastUsed = time.Now()
	m.mu.Unlock()
	if eng != nil {
		eng.SetActiveTarget(id)
	}
}

func (m *Manager) m7ClearActiveTarget(eng *page.Engine) {
	m.mu.Lock()
	m.activeTarget = ""
	m.mu.Unlock()
	if eng != nil {
		eng.SetActiveTarget("")
	}
}

func (m *Manager) m7InfoLocked(e *m7ContextEntry, activeID string) M7ContextInfo {
	info := M7ContextInfo{
		ID:       e.id,
		PageID:   e.page.ID(),
		URL:      e.page.URL(),
		Title:    m7PageTitle(e.page),
		Isolated: e.isolated,
		Active:   activeID != "" && e.page.ID() == activeID,
	}
	return info
}

func (m *Manager) m7ContextIDForPage(pageID string) string {
	if m == nil || pageID == "" {
		return "default"
	}
	m.m7Mu.Lock()
	defer m.m7Mu.Unlock()
	for id, e := range m.m7Contexts {
		if e != nil && e.page != nil && e.page.ID() == pageID {
			return id
		}
	}
	return "default"
}

// M7ActiveContextInfo 返回当前活动页所属命名 Context 的信息（默认 profile 返回 default）。
func (m *Manager) M7ActiveContextInfo(ctx context.Context, cfg core.BrowserConfig) (M7ContextInfo, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return M7ContextInfo{}, err
	}
	ctxID := m.m7ContextIDForPage(p.ID())
	info := M7ContextInfo{
		ID:       ctxID,
		PageID:   p.ID(),
		URL:      p.URL(),
		Title:    m7PageTitle(p),
		Isolated: ctxID != "default",
		Active:   true,
	}
	return info, nil
}

// M7ContextCreate 创建命名隔离 Context 与页面，并切换为当前活动页（SPEC-072）。
func (m *Manager) M7ContextCreate(ctx context.Context, cfg core.BrowserConfig, id string, opt pwcore.ContextOptions) (M7ContextInfo, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return M7ContextInfo{}, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return M7ContextInfo{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		m.m7Mu.Lock()
		m.ensureM7Locked()
		for {
			m.m7Seq++
			cand := fmt.Sprintf("ctx-%d", m.m7Seq)
			if _, exists := m.m7Contexts[cand]; !exists {
				id = cand
				break
			}
		}
		m.m7Mu.Unlock()
	} else if !m7ContextIDPattern.MatchString(id) {
		return M7ContextInfo{}, fmt.Errorf("context id 非法（仅允许字母/数字/_/-，1..32 字符）")
	}
	m.m7Mu.Lock()
	m.ensureM7Locked()
	if _, exists := m.m7Contexts[id]; exists {
		m.m7Mu.Unlock()
		return M7ContextInfo{}, fmt.Errorf("上下文 ID %q 已存在，请先关闭或换一个 ID", id)
	}
	m.m7Mu.Unlock()

	cRaw, err := eng.NewContext(ctx, opt)
	if err != nil {
		return M7ContextInfo{}, err
	}
	cp, err := cRaw.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		_ = cRaw.Close(context.Background())
		return M7ContextInfo{}, err
	}
	entry := &m7ContextEntry{id: id, ctx: cRaw, page: cp, isolated: opt.Isolated}
	m.m7Mu.Lock()
	m.ensureM7Locked()
	if _, exists := m.m7Contexts[id]; exists {
		m.m7Mu.Unlock()
		_ = cRaw.Close(context.Background())
		return M7ContextInfo{}, fmt.Errorf("上下文 ID %q 已存在，请先关闭或换一个 ID", id)
	}
	m.m7Contexts[id] = entry
	m.m7Mu.Unlock()

	m.m7SetActivePage(eng, cp)
	return m.m7InfoLocked(entry, cp.ID()), nil
}

// M7ContextUse 切换当前活动页到指定命名 Context（SPEC-072）。
func (m *Manager) M7ContextUse(ctx context.Context, cfg core.BrowserConfig, id string) (M7ContextInfo, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return M7ContextInfo{}, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	m.m7Mu.Lock()
	entry, ok := m.m7Contexts[id]
	m.m7Mu.Unlock()
	if !ok || entry == nil {
		return M7ContextInfo{}, fmt.Errorf("未找到上下文 %q（先用 browser_context action=list 查看）", id)
	}
	if !m7PageAlive(entry.page) {
		m.m7Mu.Lock()
		delete(m.m7Contexts, id)
		m.m7Mu.Unlock()
		_ = entry.ctx.Close(context.Background())
		return M7ContextInfo{}, fmt.Errorf("上下文 %q 的页面已关闭，请重新创建", id)
	}
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return M7ContextInfo{}, err
	}
	m.m7SetActivePage(eng, entry.page)
	return m.m7InfoLocked(entry, entry.page.ID()), nil
}

// M7ContextClose 关闭指定命名 Context 并清理活动目标（SPEC-072）。
func (m *Manager) M7ContextClose(ctx context.Context, cfg core.BrowserConfig, id string) (M7ContextInfo, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return M7ContextInfo{}, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	m.m7Mu.Lock()
	entry, ok := m.m7Contexts[id]
	if ok {
		delete(m.m7Contexts, id)
	}
	remaining := make([]*m7ContextEntry, 0, len(m.m7Contexts))
	for _, e := range m.m7Contexts {
		if e != nil {
			remaining = append(remaining, e)
		}
	}
	m.m7Mu.Unlock()
	if !ok || entry == nil {
		return M7ContextInfo{}, fmt.Errorf("未找到上下文 %q", id)
	}
	info := m.m7InfoLocked(entry, m.m7ActiveTargetID())
	_ = entry.ctx.Close(ctx)

	activeID := m.m7ActiveTargetID()
	if activeID == entry.page.ID() {
		eng, _ := m.CoreEngine(ctx, cfg)
		var fallback *m7ContextEntry
		for i := len(remaining) - 1; i >= 0; i-- {
			if m7PageAlive(remaining[i].page) {
				fallback = remaining[i]
				break
			}
		}
		if fallback != nil {
			m.m7SetActivePage(eng, fallback.page)
		} else {
			m.m7ClearActiveTarget(eng)
		}
	}
	return info, nil
}

// M7ContextList 列出命名 Context（跳过已关闭页面并清理失效条目）。
func (m *Manager) M7ContextList(ctx context.Context, cfg core.BrowserConfig) ([]M7ContextInfo, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if m == nil {
		m = Default()
	}
	m.m7Mu.Lock()
	entries := make([]*m7ContextEntry, 0, len(m.m7Contexts))
	for _, e := range m.m7Contexts {
		if e != nil {
			entries = append(entries, e)
		}
	}
	m.m7Mu.Unlock()
	activeID := m.m7ActiveTargetID()
	out := make([]M7ContextInfo, 0, len(entries))
	for _, e := range entries {
		if !m7PageAlive(e.page) {
			m.m7Mu.Lock()
			delete(m.m7Contexts, e.id)
			m.m7Mu.Unlock()
			_ = e.ctx.Close(context.Background())
			continue
		}
		out = append(out, m.m7InfoLocked(e, activeID))
	}
	return out, nil
}

// M7ContextEntry 返回当前活动命名 Context 的底层 Context/Page（工具层调用可选接口）。
// 默认持久 profile 下返回 (nil, nil, "default", nil)，由调用方走 CorePage。
func (m *Manager) M7ContextEntry(pageID string) (pwcore.Context, pwcore.Page, string) {
	if m == nil || pageID == "" {
		return nil, nil, "default"
	}
	m.m7Mu.Lock()
	defer m.m7Mu.Unlock()
	for id, e := range m.m7Contexts {
		if e != nil && e.page != nil && e.page.ID() == pageID {
			return e.ctx, e.page, id
		}
	}
	return nil, nil, "default"
}

// M7FindResult 是 browser_find 的结构化结果。
type M7FindResult struct {
	ContextID string                `json:"context_id"`
	PageID    string                `json:"page_id"`
	URL       string                `json:"url,omitempty"`
	Title     string                `json:"title,omitempty"`
	Selector  string                `json:"selector"`
	Count     int                   `json:"count"`
	Matches   []pwcore.ElementMatch `json:"matches"`
}

// M7Find 在当前活动页执行元素查询（SPEC-076）。
func (m *Manager) M7Find(ctx context.Context, cfg core.BrowserConfig, selector string, limit int) (M7FindResult, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return M7FindResult{}, err
	}
	finder, ok := any(p).(pwcore.ElementFinder)
	if !ok {
		return M7FindResult{}, pwcore.NewUnsupported("find", "元素查询")
	}
	matches, err := finder.FindAll(ctx, selector, limit)
	if err != nil {
		return M7FindResult{}, err
	}
	res := M7FindResult{
		ContextID: m.m7ContextIDForPage(p.ID()),
		PageID:    p.ID(),
		URL:       p.URL(),
		Title:     m7PageTitle(p),
		Selector:  selector,
		Count:     len(matches),
		Matches:   matches,
	}
	return res, nil
}

// M7ActivePage 返回当前活动 *page.Page 与 context_id（工具层可选接口调用入口）。
func (m *Manager) M7ActivePage(ctx context.Context, cfg core.BrowserConfig) (*page.Page, string, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return nil, "", err
	}
	return p, m.m7ContextIDForPage(p.ID()), nil
}
