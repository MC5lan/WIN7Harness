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
	"sync"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
	"win7harness/internal/win32"
)

// 深度研究：独立引擎后台跑，只读网络/文件，最后把 Markdown 报告落到本机。
// 研究过程不碰当前会话，也不允许写文件；需要落盘时由后端统一写报告目录。

type researchRun struct {
	ID         string    `json:"id"`
	Query      string    `json:"query"`
	Depth      string    `json:"depth"`
	Status     string    `json:"status"` // running / ok / failed / timeout / no-model / error
	Started    time.Time `json:"started"`
	DurationMS int64     `json:"duration_ms"`
	Tokens     int       `json:"tokens"`
	File       string    `json:"file"`
	Summary    string    `json:"summary,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type researchStore struct {
	mu    sync.Mutex
	root  string
	index string
	dir   string
	items []researchRun
}

type researchDepth struct {
	Key      string
	Label    string
	Searches int
	Rounds   int
	Timeout  time.Duration
}

func newResearchStore() *researchStore {
	root := filepath.Join(core.LocalDataDir(), "research")
	s := &researchStore{
		root:  root,
		index: filepath.Join(root, "research.json"),
		dir:   filepath.Join(root, "reports"),
	}
	_ = os.MkdirAll(s.dir, 0o755)
	if data, err := os.ReadFile(s.index); err == nil {
		if uerr := json.Unmarshal(data, &s.items); uerr != nil {
			core.Logf("webchat: 研究报告索引解析失败，已忽略：%v", uerr)
			s.items = nil
		}
	}
	return s
}

func (b *Backend) researchStore() *researchStore {
	b.researchOnce.Do(func() { b.researchDB = newResearchStore() })
	return b.researchDB
}

func (s *researchStore) saveLocked() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(s.index, data, 0o600)
}

func (s *researchStore) add(r researchRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append([]researchRun{r}, s.items...)
	if len(s.items) > 80 {
		s.items = s.items[:80]
	}
	_ = s.saveLocked()
}

func (s *researchStore) update(id string, fn func(*researchRun)) (researchRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID != id {
			continue
		}
		fn(&s.items[i])
		_ = s.saveLocked()
		return s.items[i], true
	}
	return researchRun{}, false
}

func (s *researchStore) list() []researchRun {
	s.mu.Lock()
	out := make([]researchRun, len(s.items))
	copy(out, s.items)
	s.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

func (s *researchStore) get(id string) (researchRun, string, bool) {
	s.mu.Lock()
	var found researchRun
	ok := false
	for _, r := range s.items {
		if r.ID == id {
			found, ok = r, true
			break
		}
	}
	s.mu.Unlock()
	if !ok {
		return researchRun{}, "", false
	}
	data, err := os.ReadFile(filepath.Join(s.dir, found.File))
	if err != nil {
		return researchRun{}, "", false
	}
	return found, string(data), true
}

func (s *researchStore) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.items {
		if r.ID != id {
			continue
		}
		s.items = append(s.items[:i], s.items[i+1:]...)
		_ = os.Remove(filepath.Join(s.dir, r.File))
		_ = os.Remove(filepath.Join(s.dir, strings.TrimSuffix(r.File, ".md")+".html"))
		_ = s.saveLocked()
		return true
	}
	return false
}

func researchDepthFor(raw string) (researchDepth, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard", "标准", "normal":
		return researchDepth{Key: "standard", Label: "标准", Searches: 6, Rounds: 24, Timeout: 15 * time.Minute}, nil
	case "quick", "fast", "快速":
		return researchDepth{Key: "quick", Label: "快速", Searches: 3, Rounds: 12, Timeout: 8 * time.Minute}, nil
	case "deep", "深入", "深度":
		return researchDepth{Key: "deep", Label: "深入", Searches: 10, Rounds: 40, Timeout: 25 * time.Minute}, nil
	default:
		return researchDepth{}, errors.New("研究深度只能是 quick / standard / deep")
	}
}

func newResearchID() string {
	return "res-" + time.Now().Format("20060102-150405.000")
}

func (b *Backend) researchView() map[string]interface{} {
	s := b.researchStore()
	runs := s.list()
	items := make([]map[string]interface{}, 0, len(runs))
	for _, r := range runs {
		items = append(items, map[string]interface{}{
			"id": r.ID, "query": r.Query, "depth": r.Depth, "status": r.Status,
			"started": r.Started.Format("01-02 15:04"), "duration_ms": r.DurationMS,
			"tokens": r.Tokens, "summary": r.Summary, "error": r.Error,
			"has_report": r.File != "",
		})
	}
	return map[string]interface{}{"reports": items, "dir": s.root, "busy": b.researchBusy.Load()}
}

func (b *Backend) startResearch(query, depth string) (map[string]interface{}, error) {
	return b.startResearchWithSource(query, depth, "auto")
}

func (b *Backend) startResearchWithSource(query, depth, source string) (map[string]interface{}, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("请填写研究问题")
	}
	if r := []rune(query); len(r) > 4000 {
		query = string(r[:4000])
	}
	d, err := researchDepthFor(depth)
	if err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	p := b.cfg.Provider()
	if strings.TrimSpace(p.BaseURL) == "" || (strings.TrimSpace(p.APIKey) == "" && !p.NoAuth) {
		return nil, errors.New("请先在设置里配置模型端点和 API Key")
	}
	if !b.researchBusy.CompareAndSwap(false, true) {
		return nil, errors.New("已有研究报告在生成，请稍候")
	}
	src := normalizeResearchSource(source, b.cfg.OfflineMode)
	run := researchRun{
		ID: newResearchID(), Query: query, Depth: d.Label,
		Status: "running", Started: time.Now(),
	}
	run.File = run.ID + ".md"
	b.researchStore().add(run)
	b.dispatch("researchChanged", b.researchView())
	core.SafeGo("webchat/research.go:run", func() {
		b.runResearch(run, d, src)
	})
	return b.researchView(), nil
}

func normalizeResearchSource(source string, offline bool) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "web", "公网":
		if offline {
			return "local"
		}
		return "web"
	case "intranet", "内网":
		return "intranet"
	case "local", "本地":
		return "local"
	default:
		if offline {
			return "local"
		}
		return "auto"
	}
}

func (b *Backend) runResearch(run researchRun, d researchDepth, source string) {
	defer b.researchBusy.Store(false)
	finish := func(status, errText, summary string, tokens int) {
		dur := time.Since(run.Started).Milliseconds()
		run, _ = b.researchStore().update(run.ID, func(r *researchRun) {
			r.Status = status
			r.DurationMS = dur
			r.Tokens = tokens
			r.Summary = summary
			r.Error = errText
		})
		text := "深度研究完成：" + clipRunes(run.Query, 48)
		if status != "ok" {
			text = "深度研究失败：" + clipRunes(run.Query, 48) + " · " + clipRunes(errText, 100)
		}
		b.dispatch("agentEvent", map[string]interface{}{"kind": "notice", "text": text})
		b.dispatch("researchChanged", b.researchView())
	}

	p := b.cfg.Provider()
	model := strings.TrimSpace(b.cfg.Model)
	if model == "" {
		model = p.Model
	}
	model = core.NormalizeModelID(p.BaseURL, model)

	var mu sync.Mutex
	var content strings.Builder
	var lastErr string
	var tokens int
	done := make(chan struct{}, 1)
	lastProgress := time.Now()
	eng, _, warn, err := bootstrap.NewEngineFor(b.cfg, p, model, b.workDir, bootstrap.Options{
		Emit: func(ev agent.Event) {
			switch ev.Kind {
			case "content":
				mu.Lock()
				content.WriteString(ev.Text)
				mu.Unlock()
			case "tool_start":
				if time.Since(lastProgress) > 1200*time.Millisecond {
					lastProgress = time.Now()
					b.dispatch("researchProgress", map[string]interface{}{
						"id": run.ID, "text": "正在使用 " + ev.Name,
					})
				}
			case "tool_end":
				if ev.Err {
					mu.Lock()
					lastErr = ev.Name + ": " + ev.Text
					mu.Unlock()
				}
			case "error":
				mu.Lock()
				lastErr = ev.Text
				mu.Unlock()
			case "turn_end":
				mu.Lock()
				if ev.Usage.TotalTokens > 0 {
					tokens = ev.Usage.TotalTokens
				}
				mu.Unlock()
				select {
				case done <- struct{}{}:
				default:
				}
			}
		},
		Confirm: func(title, detail string) bool {
			core.Logf("webchat: 深度研究拒绝确认操作：%s", title)
			return false
		},
		ConfirmDiff: func(title, path string, _ []core.DiffHunk, _ bool) []int {
			core.Logf("webchat: 深度研究拒绝差异确认：%s %s", title, path)
			return nil
		},
	})
	if err != nil {
		finish("error", err.Error(), "", 0)
		return
	}
	if warn != "" {
		core.Logf("webchat: 深度研究引擎提示：%s", warn)
	}
	eng.TurnLogDir = ""
	eng.MaxToolRounds = d.Rounds
	eng.VerifyMode = "off"
	eng.Send(researchPrompt(run.Query, d, source))
	status := "ok"
	select {
	case <-done:
	case <-time.After(d.Timeout):
		eng.Stop()
		status = "timeout"
	}
	for i := 0; i < 300 && eng.Running(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	report := strings.TrimSpace(content.String())
	errText := lastErr
	mu.Unlock()
	if status == "timeout" {
		if errText == "" {
			errText = "研究超时，已停止"
		}
		finish("timeout", errText, "", tokens)
		return
	}
	if report == "" {
		if errText == "" {
			errText = "模型没有返回报告"
		}
		finish("failed", errText, "", tokens)
		return
	}
	path := filepath.Join(b.researchStore().dir, run.File)
	if err := core.WriteFileAtomic(path, []byte(report), 0o600); err != nil {
		finish("error", "报告写入失败："+err.Error(), "", tokens)
		return
	}
	summary := researchSummary(report, 180)
	if errText != "" {
		finish("partial", errText, summary, tokens)
		return
	}
	finish("ok", "", summary, tokens)
}

func researchPrompt(query string, d researchDepth, source string) string {
	sourceGuide := "1. 先检查工具；如果 web_search / web_fetch 还不可用，用 tool_search 加载它们。\n" +
		"2. 至少进行 " + fmt.Sprintf("%d", d.Searches) + " 次不同关键词/角度的搜索，抓取关键来源正文，不能只看搜索摘要。\n"
	switch source {
	case "intranet":
		sourceGuide = "1. 本次研究限定为【内网来源】：请使用 web_fetch（仅限白名单内网域名）、browser_* 或 read_file / grep_search 等本地工具收集信息，不要调用公网 web_search。\n" +
			"2. 至少从 " + fmt.Sprintf("%d", d.Searches) + " 个不同页面、接口或本地文档角度交叉采集正文内容。\n"
	case "local":
		sourceGuide = "1. 本次研究限定为【纯本地工作区/知识库来源】：请使用 read_file、grep_search、glob_files、list_dir 等本地工具检索当前工作区与本地文档，禁止联网调用 web_search / web_fetch。\n" +
			"2. 至少从 " + fmt.Sprintf("%d", d.Searches) + " 个不同文件或检索关键词角度交叉核查细节。\n"
	case "web":
		sourceGuide = "1. 本次研究优先使用【公网搜索】：如果 web_search / web_fetch 还不可用，用 tool_search 加载它们。\n" +
			"2. 至少进行 " + fmt.Sprintf("%d", d.Searches) + " 次不同关键词/角度的搜索，抓取关键来源正文，不能只看搜索摘要。\n"
	}
	return "你是 WIN7 Harness 的深度研究助理。请对下面的问题做一次可核查的研究，最终只输出 Markdown 报告。\n\n" +
		"研究问题：" + query + "\n" +
		"研究深度：" + d.Label + "（至少 " + fmt.Sprintf("%d", d.Searches) + " 次不同角度的检索）\n\n" +
		"要求：\n" +
		sourceGuide +
		"3. 优先交叉核对：同一事实至少两个独立来源；区分“已证实 / 存在分歧 / 不确定”。\n" +
		"4. 不要编造链接，不要引用打不开的页面；无法核实的写进“不确定”。\n" +
		"5. 报告结构：标题、摘要、关键发现（每条附来源链接或文件路径）、证据与细节、分歧与不确定性、结论、参考来源。\n" +
		"6. 引用格式：正文内 [标题](URL或路径)，文末集中列出全部来源。\n" +
		"7. 不要写文件，不要把报告包进代码块；直接把 Markdown 作为最终回答。"
}

func researchSummary(report string, limit int) string {
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimSpace(line)
		reset := "---"
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") || strings.HasPrefix(line, reset) {
			continue
		}
		return clipRunes(strings.Join(strings.Fields(line), " "), limit)
	}
	return ""
}

func (b *Backend) researchList() map[string]interface{} {
	return b.researchView()
}

func (b *Backend) researchReport(id string) (map[string]interface{}, error) {
	r, text, ok := b.researchStore().get(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	return map[string]interface{}{
		"id": r.ID, "query": r.Query, "depth": r.Depth, "status": r.Status,
		"started": r.Started.Format("2006-01-02 15:04"), "duration_ms": r.DurationMS,
		"tokens": r.Tokens, "summary": r.Summary, "error": r.Error, "markdown": text,
	}, nil
}

func (b *Backend) deleteResearch(id string) (map[string]interface{}, error) {
	if !b.researchStore().remove(id) {
		return nil, errors.New("未找到该研究报告")
	}
	return b.researchView(), nil
}

func (b *Backend) exportResearch(id, html string) (string, error) {
	r, _, ok := b.researchStore().get(id)
	if !ok {
		return "", os.ErrNotExist
	}
	if len(html) > 4<<20 {
		return "", errors.New("报告 HTML 过大")
	}
	title := r.Query
	if title == "" {
		title = "研究报告"
	}
	page := "<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\">" +
		"<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">" +
		"<title>" + htmlEscape(title) + "</title><style>" +
		"body{margin:0;background:#f6f3ee;color:#2c2925;font:15px/1.75 'Segoe UI','Microsoft YaHei',sans-serif}" +
		"article{max-width:820px;margin:0 auto;padding:40px 28px 80px}" +
		"h1,h2,h3{line-height:1.35;color:#1f1c18}h1{font-size:30px}h2{margin-top:32px;border-bottom:1px solid #ddd6cb;padding-bottom:6px}" +
		"a{color:#c05a39}code{background:#ece7df;padding:1px 4px;border-radius:3px;font-family:Consolas,monospace}" +
		"pre{background:#2c2925;color:#f6f3ee;padding:14px;border-radius:8px;overflow:auto;line-height:1.5}" +
		"blockquote{margin:16px 0;padding:8px 16px;border-left:3px solid #c05a39;background:#efeae2;color:#5c554c}" +
		"table{border-collapse:collapse;width:100%}th,td{border:1px solid #d8d0c4;padding:6px 10px;text-align:left}" +
		"img{max-width:100%}footer{margin-top:40px;color:#8a8176;font-size:12px}" +
		"</style></head><body><article>" + html +
		"<footer>由 WIN7 Harness 深度研究生成 · " + time.Now().Format("2006-01-02 15:04") + "</footer></article></body></html>"
	path := filepath.Join(b.researchStore().dir, strings.TrimSuffix(r.File, ".md")+".html")
	if err := core.WriteFileAtomic(path, []byte(page), 0o600); err != nil {
		return "", err
	}
	_ = win32.ShellOpen(filepath.Dir(path))
	return path, nil
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
