package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/cdp"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

func init() {
	page.SetLogf(core.Logf)
}

// managerTransport 复用 Manager 已启动的浏览器进程与 baseURL（SPEC-026）。
type managerTransport struct {
	mgr     *Manager
	baseURL string

	// ctxMu 保护浏览器级连接（Target.createBrowserContext 等只能在 browser 端点调用）。
	// 页面级 m.conn 不能执行这些命令，因此按需懒加载一条独立连接。
	ctxMu        sync.Mutex
	ctxConn      *cdp.Conn
	pageSessions map[*cdp.Session]int
	closed       bool
}

func (t *managerTransport) Targets(ctx context.Context) ([]page.Target, error) {
	list, err := DiscoverTargets(ctx, t.baseURL)
	if err != nil {
		return nil, err
	}
	openers := t.openerMap(ctx)
	out := make([]page.Target, 0, len(list))
	for _, ti := range list {
		out = append(out, page.Target{
			ID:       ti.ID,
			Type:     ti.Type,
			Title:    ti.Title,
			URL:      ti.URL,
			WSUrl:    ti.WebSocketDebuggerURL,
			OpenerID: openers[ti.ID],
		})
	}
	return out, nil
}

// openerMap 通过 Target.getTargets 补 openerId（/json/list 不带该字段）。
func (t *managerTransport) openerMap(ctx context.Context) map[string]string {
	out := map[string]string{}
	t.mgr.mu.Lock()
	conn := t.mgr.conn
	t.mgr.mu.Unlock()
	if conn == nil || !conn.Alive() {
		return out
	}
	var res struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			OpenerID string `json:"openerId"`
		} `json:"targetInfos"`
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := conn.Call(cctx, "Target.getTargets", nil, &res); err != nil {
		return out
	}
	for _, ti := range res.TargetInfos {
		if ti.OpenerID != "" {
			out[ti.TargetID] = ti.OpenerID
		}
	}
	return out
}

func (t *managerTransport) Dial(ctx context.Context, wsURL string) (page.Conn, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	targetID := strings.TrimPrefix(u.Path, "/devtools/page/")
	if targetID == u.Path || targetID == "" {
		return nil, errors.New("CDP page URL omitted targetId")
	}
	t.ctxMu.Lock()
	defer t.ctxMu.Unlock()
	conn, err := t.browserConnLocked(ctx)
	if err != nil {
		return nil, err
	}
	session, err := conn.AttachToTarget(ctx, targetID)
	if err != nil {
		return nil, err
	}
	if t.pageSessions == nil {
		t.pageSessions = make(map[*cdp.Session]int)
	}
	t.pageSessions[session]++
	return &sessionConn{Session: session, router: conn, release: func() error {
		return t.releasePageSession(conn, session)
	}}, nil
}

// releasePageSession 释放页面连接。Transport 已关闭时不再发送 detach：
// 此时浏览器连接可能已经断开，DetachFromTarget 只会返回 detached 错误。
// 即使 detach 与 Close 竞态，连接关闭导致的 detached 也按幂等关闭处理。
func (t *managerTransport) releasePageSession(conn *cdp.Conn, session *cdp.Session) error {
	t.ctxMu.Lock()
	defer t.ctxMu.Unlock()
	if t.pageSessions[session] > 1 {
		t.pageSessions[session]--
		return nil
	}
	delete(t.pageSessions, session)
	if t.closed {
		return nil
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := conn.DetachFromTarget(closeCtx, session)
	if cdp.ErrorCode(err) == string(pwcore.CodeDetached) {
		return nil
	}
	return err
}

func (t *managerTransport) NewTarget(ctx context.Context, rawURL string) (page.Target, error) {
	if rawURL == "" {
		rawURL = "about:blank"
	}
	u, err := url.Parse(t.baseURL + "/json/new")
	if err != nil {
		return page.Target{}, err
	}
	q := u.Query()
	u.RawQuery = q.Encode()
	endpoint := strings.TrimSuffix(u.String(), "?") + "?" + url.QueryEscape(rawURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, nil)
	if err != nil {
		return page.Target{}, err
	}
	resp, err := localHTTPClient.Do(req)
	if err != nil {
		return page.Target{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return page.Target{}, fmt.Errorf("CDP /json/new 返回 %s", resp.Status)
	}
	var ti TargetInfo
	if err := json.NewDecoder(resp.Body).Decode(&ti); err != nil {
		return page.Target{}, err
	}
	if ti.WebSocketDebuggerURL == "" {
		// 少数版本不返回 ws 地址：回落到列表查询。
		list, lerr := DiscoverTargets(ctx, t.baseURL)
		if lerr != nil {
			return page.Target{}, lerr
		}
		for _, cand := range list {
			if cand.ID == ti.ID {
				ti = cand
				break
			}
		}
	}
	if ti.ID == "" || ti.WebSocketDebuggerURL == "" {
		return page.Target{}, errors.New("CDP 新目标缺少 id/webSocketDebuggerUrl")
	}
	return page.Target{ID: ti.ID, Type: ti.Type, Title: ti.Title, URL: ti.URL, WSUrl: ti.WebSocketDebuggerURL}, nil
}

// browserConn 返回浏览器级 CDP 连接；页面级连接无法执行 Target 的
// BrowserContext 管理命令。
func (t *managerTransport) browserConn(ctx context.Context) (*cdp.Conn, error) {
	t.ctxMu.Lock()
	defer t.ctxMu.Unlock()
	return t.browserConnLocked(ctx)
}

func (t *managerTransport) browserConnLocked(ctx context.Context) (*cdp.Conn, error) {
	if t.closed {
		return nil, errors.New("CDP transport closed")
	}
	if t.ctxConn != nil {
		select {
		case <-t.ctxConn.Done():
		default:
			return t.ctxConn, nil
		}
	}
	conn, err := cdp.Dial(ctx, t.baseURL, cdp.Options{Logger: func(r cdp.LogRecord) {
		core.Logf("browser cdp: %s session=%s target=%s page=%s frame=%s fields=%v", r.Message, r.Session, r.Target, r.Page, r.Frame, r.Fields)
	}})
	if err != nil {
		return nil, err
	}
	// Browser auto-attach discovers top-level targets. Each managed session
	// also enables it to discover its own direct OOPIFs (and recurse).
	if err := conn.SetAutoAttach(ctx, true, false); err != nil {
		_ = conn.Close()
		return nil, err
	}
	t.ctxConn = conn
	go func() {
		for {
			select {
			case <-conn.Done():
				return
			case event := <-conn.Events():
				if event.Method == "Target.attachedToTarget" {
					var attached struct {
						SessionID string         `json:"sessionId"`
						Target    cdp.TargetInfo `json:"targetInfo"`
					}
					if json.Unmarshal(event.Params, &attached) == nil && attached.Target.Type == "page" {
						// Chromium 109 can hold window.open until the attached
						// page runs, even when waitForDebuggerOnStart is false.
						if s := conn.Session(attached.SessionID); s != nil {
							resumeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
							_ = s.Call(resumeCtx, "Runtime.runIfWaitingForDebugger", nil, nil)
							cancel()
						}
					}
				}
			}
		}
	}()
	return conn, nil
}

func (t *managerTransport) CreateBrowserContext(ctx context.Context) (string, error) {
	conn, err := t.browserConn(ctx)
	if err != nil {
		return "", err
	}
	var result struct {
		BrowserContextID string `json:"browserContextId"`
	}
	if err := conn.Call(ctx, "Target.createBrowserContext", map[string]interface{}{}, &result); err != nil {
		return "", err
	}
	if result.BrowserContextID == "" {
		return "", errors.New("Target.createBrowserContext 未返回 browserContextId")
	}
	return result.BrowserContextID, nil
}

func (t *managerTransport) BrowserContexts(ctx context.Context) ([]string, error) {
	conn, err := t.browserConn(ctx)
	if err != nil {
		return nil, err
	}
	var result struct {
		BrowserContextIDs []string `json:"browserContextIds"`
	}
	if err := conn.Call(ctx, "Target.getBrowserContexts", map[string]interface{}{}, &result); err != nil {
		return nil, err
	}
	return result.BrowserContextIDs, nil
}

func (t *managerTransport) DisposeBrowserContext(ctx context.Context, id string) error {
	conn, err := t.browserConn(ctx)
	if err != nil {
		return err
	}
	return conn.Call(ctx, "Target.disposeBrowserContext", map[string]interface{}{
		"browserContextId": id,
	}, nil)
}

// NewTargetIn 在指定 Context 中创建页面；contextID 为空时走默认持久 Context。
func (t *managerTransport) NewTargetIn(ctx context.Context, rawURL, contextID string) (page.Target, error) {
	if rawURL == "" {
		rawURL = "about:blank"
	}
	if contextID == "" {
		return t.NewTarget(ctx, rawURL)
	}
	conn, err := t.browserConn(ctx)
	if err != nil {
		return page.Target{}, err
	}
	params := map[string]interface{}{
		"url":              rawURL,
		"browserContextId": contextID,
	}
	var result struct {
		TargetID string `json:"targetId"`
	}
	if err := conn.Call(ctx, "Target.createTarget", params, &result); err != nil {
		return page.Target{}, err
	}
	if result.TargetID == "" {
		return page.Target{}, errors.New("Target.createTarget 未返回 targetId")
	}
	return t.waitTarget(ctx, result.TargetID)
}

// waitTarget 轮询 /json/list，等待新目标拿到 webSocketDebuggerUrl。
func (t *managerTransport) waitTarget(ctx context.Context, id string) (page.Target, error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		list, err := DiscoverTargets(ctx, t.baseURL)
		if err == nil {
			for _, ti := range list {
				if ti.ID == id && ti.WebSocketDebuggerURL != "" {
					return page.Target{ID: ti.ID, Type: ti.Type, Title: ti.Title, URL: ti.URL, WSUrl: ti.WebSocketDebuggerURL}, nil
				}
			}
		}
		if time.Now().After(deadline) {
			return page.Target{}, fmt.Errorf("等待新目标 %s 的 webSocketDebuggerUrl 超时", id)
		}
		select {
		case <-ctx.Done():
			return page.Target{}, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// Close 释放浏览器级连接；页面连接归 Engine 管理。
func (t *managerTransport) Close() error {
	t.ctxMu.Lock()
	conn := t.ctxConn
	t.ctxConn = nil
	t.pageSessions = nil
	t.closed = true
	t.ctxMu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

func (t *managerTransport) CloseTarget(ctx context.Context, id string) error {
	// 与 Manager.Tabs close 一致：先走 HTTP，避免关闭当前连接自身 target 时
	// WebSocket 先断开、Call 拿不到响应。
	httpErr := closeTargetHTTP(ctx, t.baseURL, id)
	if httpErr == nil {
		return nil
	}
	t.mgr.mu.Lock()
	conn := t.mgr.conn
	t.mgr.mu.Unlock()
	if conn == nil || !conn.Alive() {
		return httpErr
	}
	if err := conn.Call(ctx, "Target.closeTarget", map[string]interface{}{"targetId": id}, nil); err != nil {
		return fmt.Errorf("关闭 target 失败：HTTP：%v；CDP：%w", httpErr, err)
	}
	return nil
}

// CheckURL 实现 page.URLPolicy：导航与重定向统一走白名单。
func (t *managerTransport) CheckURL(rawURL string) error {
	raw := strings.TrimSpace(rawURL)
	if raw == "" || raw == "about:blank" {
		return nil
	}
	low := strings.ToLower(raw)
	if strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "file:") || strings.HasPrefix(low, "about:") {
		return nil
	}
	t.mgr.mu.Lock()
	allowed := append([]string(nil), t.mgr.cfg.AllowedHosts...)
	t.mgr.mu.Unlock()
	_, err := CheckURL(raw, allowed)
	return err
}

func coreEngineOptions(cfg core.BrowserConfig) pwcore.EngineOptions {
	return pwcore.EngineOptions{
		Name:                   cfg.Engine,
		Headless:               true,
		AllowedHosts:           append([]string(nil), cfg.AllowedHosts...),
		ReadOnly:               cfg.Mode != "interactive",
		BlockPost:              cfg.BlockPostInReadOnly,
		ArtifactsDir:           core.BrowserArtifactsDir(cfg.ArtifactsDir),
		ArtifactsRetentionDays: cfg.ArtifactsRetentionDays,
	}
}

// guardSnapshot 返回 GuardPolicy：读独立锁保护的实时配置，不获取 Manager 主锁。
func (m *Manager) guardSnapshot() page.GuardPolicy {
	return func() (string, bool, []string) {
		m.guardMu.RLock()
		defer m.guardMu.RUnlock()
		return m.guardMode, m.guardBlockPost, append([]string(nil), m.guardHosts...)
	}
}

// updateGuardLocked 用最新配置刷新 guard 状态（AllowedHosts 复制一份，避免共享切片）。
func (m *Manager) updateGuardLocked(cfg core.BrowserConfig) {
	mode := cfg.Mode
	if mode == "" {
		mode = "readonly"
	}
	m.guardMu.Lock()
	m.guardMode = mode
	m.guardBlockPost = cfg.BlockPostInReadOnly
	m.guardHosts = append([]string(nil), cfg.AllowedHosts...)
	m.guardMu.Unlock()
}

// CoreEngine 返回复用的 core 引擎；浏览器进程仍由 Manager 持有。
func (m *Manager) CoreEngine(ctx context.Context, cfg core.BrowserConfig) (*page.Engine, error) {
	cfg.Normalize()
	m.mu.Lock()
	if _, err := m.ensureConnLocked(ctx, cfg); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	baseURL := m.cdpBaseURL
	m.mu.Unlock()

	m.coreMu.Lock()
	defer m.coreMu.Unlock()
	opts := coreEngineOptions(cfg)
	if m.coreEngine != nil && m.coreBaseURL == baseURL &&
		m.coreOpts.ArtifactsDir == opts.ArtifactsDir &&
		m.coreOpts.ArtifactsRetentionDays == opts.ArtifactsRetentionDays {
		// 复用引擎时刷新策略：切换只读/交互或改白名单不需要重启浏览器。
		m.coreEngine.SetGuardPolicy(m.guardSnapshot())
		return m.coreEngine, nil
	}
	if m.coreEngine != nil {
		old := m.coreEngine
		m.coreEngine = nil
		_ = old.Close(ctx)
	}
	tr := &managerTransport{mgr: m, baseURL: baseURL}
	m.coreEngine = page.NewEngineWithGuardPolicy(opts, tr, m.guardSnapshot())
	m.coreBaseURL = baseURL
	m.coreOpts = opts
	return m.coreEngine, nil
}

// CoreEnginePages 返回 core 引擎当前注册的页面（测试/诊断用）。
func (m *Manager) CoreEnginePages() []*page.Page {
	m.coreMu.Lock()
	eng := m.coreEngine
	m.coreMu.Unlock()
	if eng == nil {
		return nil
	}
	return eng.Pages()
}

// CorePage 连接 Manager 当前活动页面（不新开标签）。
func (m *Manager) CorePage(ctx context.Context, cfg core.BrowserConfig) (*page.Page, error) {
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	targetID := m.activeTarget
	m.mu.Unlock()
	cp, err := eng.AttachPage(ctx, targetID)
	if err != nil {
		return nil, err
	}
	p, ok := cp.(*page.Page)
	if !ok {
		return nil, errors.New("内部错误：core 页面类型不匹配")
	}
	// active 页面不参与 LRU 淘汰（tools 每次都重新附加同一个活动标签）。
	eng.SetActiveTarget(p.ID())
	return p, nil
}

// OpenCore 用 core.Page 导航（SPEC-026 迁移后的 browser_open）。
func (m *Manager) OpenCore(ctx context.Context, cfg core.BrowserConfig, rawURL string) (*OpenResult, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	u, err := CheckURL(rawURL, cfg.AllowedHosts)
	if err != nil {
		return nil, err
	}
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := p.Goto(ctx, u.String(), pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		return nil, err
	}
	title, _ := p.Title(ctx)
	cur := p.URL()
	if _, err := CheckURL(cur, cfg.AllowedHosts); err != nil {
		_ = p.Goto(ctx, "about:blank", pwcore.GotoOptions{})
		m.mu.Lock()
		m.lastBlockedHost = extractHost(cur)
		m.lastError = err.Error()
		m.mu.Unlock()
		return nil, fmt.Errorf("页面跳转到了白名单外地址（%s），已中止: %w", cur, err)
	}
	m.mu.Lock()
	m.lastURL = cur
	m.lastBlockedHost = ""
	m.lastUsed = time.Now()
	m.mu.Unlock()
	return &OpenResult{URL: cur, Title: title}, nil
}

// ObserveCore 用 core.Page 提取快照（SPEC-026 迁移后的 browser_observe）。
func (m *Manager) ObserveCore(ctx context.Context, cfg core.BrowserConfig, opt ObserveOptions, wantScreenshot bool) (*ObserveResult, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		return nil, err
	}
	curURL := p.URL()
	if curURL == "" || curURL == "about:blank" {
		return nil, errors.New("当前还没有打开任何网页，请先调用 browser_open 打开白名单内的网址")
	}
	if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
		return nil, fmt.Errorf("当前页面不在白名单内（%s）: %w", curURL, err)
	}
	var snap PageSnapshot
	if _, err := locator.Ensure(ctx, evalAdapter{p: p}); err != nil {
		return nil, fmt.Errorf("选择器引擎注入失败: %w", err)
	}
	if err := p.EvalJS(ctx, snapshotJS, &snap); err != nil {
		return nil, fmt.Errorf("提取页面快照失败: %w", err)
	}
	var shot []byte
	if wantScreenshot {
		_ = p.EvalJS(ctx, setMarksJS(true), nil)
		shot, _ = p.Screenshot(ctx, pwcore.ScreenshotOptions{Format: "png"})
		_ = p.EvalJS(ctx, setMarksJS(false), nil)
	}
	m.mu.Lock()
	m.lastURL = snap.URL
	m.lastUsed = time.Now()
	m.mu.Unlock()
	return &ObserveResult{Snapshot: &snap, Text: FormatSnapshot(&snap, opt), ScreenshotPNG: shot}, nil
}

// normalizeActRequest 固定动作目标的唯一优先级：element > selector > x/y。
//
// 守卫与执行都先调用它，低优先级参数会被清空，避免"两个入口各认一套优先级"。
func normalizeActRequest(req ActRequest) ActRequest {
	switch {
	case req.ElementID > 0:
		req.Selector, req.X, req.Y = "", 0, 0
	case strings.TrimSpace(req.Selector) != "":
		req.ElementID, req.X, req.Y = 0, 0, 0
	}
	return req
}

// clickTargetIsNested 判断 click 的命中元素是否只是宿主（iframe/嵌入对象/shadow host/自定义元素）。
//
// document.elementFromPoint 对 shadow DOM 返回宿主、对 iframe 返回 iframe 本身；
// 在宿主中心按下鼠标时，事件会落入内部真正命中的控件。只读守卫不能只看宿主自身，
// 因此对这类目标的 click 一律按 mutating 处理（readonly 拒绝、interactive 要求确认）。
func clickTargetIsNested(el ElementInfo) bool {
	if el.IsFrame || el.HasShadow {
		return true
	}
	// closed shadow root 拿不到 shadowRoot，但自定义元素（tag 含 "-"）通常就是组件宿主。
	return strings.Contains(el.Tag, "-")
}

// ActCore 用 pwcore.Locator 执行交互（SPEC-026 迁移后的 browser_act）。
func (m *Manager) ActCore(ctx context.Context, cfg core.BrowserConfig, req ActRequest) (*ActResult, error) {
	cfg.Normalize()
	req = normalizeActRequest(req)
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		return nil, err
	}

	act := strings.ToLower(strings.TrimSpace(req.Action))
	var msg string
	beforeDL := snapshotDownloadFiles()

	loc, resolveErr := m.resolveActTarget(ctx, p, req)
	if resolveErr != nil && act != "scroll" && act != "wait" && act != "back" && act != "forward" {
		return nil, resolveErr
	}

	switch act {
	case "wait":
		ms := req.WaitMS
		if ms <= 0 {
			ms = 1000
		}
		if ms > 10000 {
			ms = 10000
		}
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		msg = fmt.Sprintf("等待了 %d ms", ms)
	case "scroll":
		dir := strings.ToLower(strings.TrimSpace(req.Direction))
		if loc != nil {
			if err := loc.Scroll(ctx, pwcore.ScrollOptions{Direction: pwcore.ScrollDirection(dir)}, pwcore.ActionOptions{}); err != nil {
				return nil, err
			}
			msg = "目标元素已向 " + dir + " 滚动"
			break
		}
		if dir == "" {
			dir = "down"
		}
		var expr string
		switch dir {
		case "up":
			expr = "window.scrollBy(0, -Math.round((window.innerHeight||700)*0.75))"
		case "top":
			expr = "window.scrollTo(0, 0)"
		case "bottom":
			expr = "window.scrollTo(0, document.body?document.body.scrollHeight:99999)"
		default:
			dir = "down"
			expr = "window.scrollBy(0, Math.round((window.innerHeight||700)*0.75))"
		}
		if err := p.EvalJS(ctx, expr, nil); err != nil {
			// 无目标 scroll 没有 Locator 层钩子，这里补一次最终失败产物。
			return nil, page.WithArtifacts(err, p.CaptureFailureArtifacts(""))
		}
		msg = "页面已向 " + dir + " 滚动"
	case "back":
		if err := p.GoBack(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			return nil, err
		}
		msg = "已执行后退"
	case "forward":
		if err := p.GoForward(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			return nil, err
		}
		msg = "已执行前进"
	case "click":
		if loc != nil {
			if err := loc.Click(ctx, pwcore.ActionOptions{}); err != nil {
				return nil, err
			}
		} else if req.X > 0 || req.Y > 0 {
			if err := p.ClickPoint(ctx, req.X, req.Y, pwcore.ActionOptions{}); err != nil {
				return nil, err
			}
		} else {
			return nil, errors.New("click 需要提供 element 编号、selector 或 x/y 坐标")
		}
		time.Sleep(400 * time.Millisecond)
		msg = "已完成点击"
		if newFiles := detectNewDownloads(beforeDL); len(newFiles) > 0 {
			msg += fmt.Sprintf("（检测到新下载文件：%s，可用 browser_downloads 复制到工作区并用 datatable 分析）", strings.Join(newFiles, ", "))
		}
	case "type":
		if loc == nil {
			return nil, errors.New("type 需要提供有效的 element 编号或 selector")
		}
		// 旧语义：先清空再输入；Fill 正好是"清空 + 写入"。
		if err := loc.Fill(ctx, req.Text, pwcore.ActionOptions{}); err != nil {
			return nil, err
		}
		time.Sleep(150 * time.Millisecond)
		msg = fmt.Sprintf("已输入 %d 个字符", len([]rune(req.Text)))
	case "select":
		if loc == nil {
			return nil, errors.New("select 需要提供有效的 element 编号或 selector")
		}
		if err := m.selectByLegacyText(ctx, loc, req.Text); err != nil {
			// SelectLegacyText 内部的 perform 已抓过产物；这里只兜底没有产物的前置失败，
			// 避免参数求值阶段又截图一次（SPEC-027 AC-5）。
			if _, ok := page.ArtifactsFromError(err); ok {
				return nil, err
			}
			return nil, page.WithArtifacts(err, p.CaptureFailureArtifacts(req.Selector))
		}
		time.Sleep(300 * time.Millisecond)
		msg = fmt.Sprintf("已选择选项 %q", req.Text)
	case "press_key":
		key := strings.TrimSpace(req.Key)
		if key == "" {
			return nil, errors.New("press_key 缺少 key 参数")
		}
		if loc != nil {
			if err := loc.Press(ctx, key, pwcore.ActionOptions{}); err != nil {
				return nil, err
			}
		} else if err := p.PressKey(ctx, key, nil, 0); err != nil {
			return nil, err
		}
		time.Sleep(300 * time.Millisecond)
		msg = "已按键 " + key
	default:
		return nil, fmt.Errorf("不支持的动作 %q（支持 click/type/select/press_key/scroll/wait/back/forward）", req.Action)
	}

	curURL := p.URL()
	if curURL != "" && curURL != "about:blank" {
		if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
			_ = p.GoBack(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilCommit})
			return nil, fmt.Errorf("交互后跳转到白名单外地址（%s），已自动回退: %w", curURL, err)
		}
	}
	title, _ := p.Title(ctx)
	m.mu.Lock()
	m.lastURL = curURL
	m.lastUsed = time.Now()
	m.mu.Unlock()
	return &ActResult{Message: msg, URL: curURL, Title: title}, nil
}

// resolveActTarget 按 element > selector > x/y 的优先级构造 Locator（SPEC-026）。
//
// 入参必须已通过 normalizeActRequest 归一化：守卫（InspectTarget）与执行
// 用同一份优先级，否则同时传 element 与 selector 时会检查一个、点另一个。
func (m *Manager) resolveActTarget(ctx context.Context, p *page.Page, req ActRequest) (pwcore.Locator, error) {
	if sel := strings.TrimSpace(req.Selector); sel != "" {
		// selector 非法时必须直接报错，不能静默回落到 element/x/y。
		if _, err := locator.Parse(sel); err != nil {
			return nil, err
		}
		return p.Locator(sel), nil
	}
	if req.ElementID <= 0 {
		return nil, nil
	}
	ref, err := m.elementRef(ctx, p, req.ElementID)
	if err != nil {
		return nil, err
	}
	if ref == nil {
		pe := pwcore.NewDetached("click", fmt.Sprintf("#%d", req.ElementID), "元素编号已失效")
		pe.Hint = "页面已刷新或元素已重建，请重新 observe 获取编号"
		return nil, pe
	}
	if ref.StableSelector == "" {
		pe := pwcore.NewDetached("click", fmt.Sprintf("#%d", req.ElementID), "元素缺少稳定选择器")
		pe.Hint = "请重新 observe 获取编号"
		return nil, pe
	}
	if hasFrameScope(ref.Scope) {
		// M1 不换算 frame 内坐标；在这里失败，避免拿 frame 坐标点主视口。
		pe := pwcore.NewUnsupported("click", "跨 frame 编号动作")
		pe.Hint = "M1 只支持主 frame 与 open shadow root；跨 frame 点击的坐标换算留 M2"
		return nil, pe
	}
	if err := m.validateElementRef(ctx, p, ref); err != nil {
		return nil, err
	}
	return p.LocatorScoped(ref.StableSelector, ref.Scope), nil
}

func hasFrameScope(scope []pwcore.ScopeStep) bool {
	for _, step := range scope {
		if step.Kind == "" || step.Kind == "frame" {
			return true
		}
	}
	return false
}

// validateElementRef 做结构校验：稳定选择器命中的元素标签/文本必须与 observe 时一致，
// 避免页面重排后按旧编号静默点错（SPEC-026 AC-4）。
//
// 校验必须在同一作用域链（frame/shadow）里进行：主文档 querySelector 会把
// shadow/iframe 里的元素误判成"查不到"或命中同构元素。
//
// 文本校验不再只针对结构路径：testid/id 被另一个同 tag 元素复用时，只有文本
// 能区分"原目标"和"新目标"。文本用前缀比较，容忍"提交 → 提交中"这类状态后缀。
func (m *Manager) validateElementRef(ctx context.Context, p *page.Page, ref *elementRef) error {
	ev := evalAdapter{p: p}
	sel, err := locator.Parse(ref.StableSelector)
	if err != nil {
		return elementRefMismatch(ref.StableSelector, "稳定选择器无法解析")
	}
	sel.Scope = append([]pwcore.ScopeStep(nil), ref.Scope...)
	if _, err := locator.Ensure(ctx, ev); err != nil {
		return err
	}
	res, err := locator.FindAll(ctx, ev, locator.SpecOf(sel))
	if err != nil {
		return err
	}
	if len(res.Matches) == 0 {
		return elementRefMismatch(ref.StableSelector, "稳定选择器已无法命中元素")
	}
	if len(res.Matches) > 1 {
		return elementRefMismatch(ref.StableSelector, "稳定选择器命中多个元素")
	}
	got := res.Matches[0]
	if ref.Tag != "" && got.Tag != "" && !strings.EqualFold(ref.Tag, got.Tag) {
		return elementRefMismatch(ref.StableSelector, "元素标签已变化")
	}
	if ref.Text != "" && got.Text != "" &&
		!strings.HasPrefix(strings.ToLower(got.Text), strings.ToLower(ref.Text)) {
		return elementRefMismatch(ref.StableSelector, "元素文本摘要已变化")
	}
	return nil
}

// elementRefMismatch 表示旧编号已不可信：宁可报错也不点疑似目标。
func elementRefMismatch(selector, reason string) error {
	pe := pwcore.NewDetached("click", selector, reason)
	pe.Hint = "页面结构已变化，请重新 observe 获取编号"
	return pe
}

type elementRef struct {
	StableSelector string             `json:"stable"`
	Kind           string             `json:"kind"`
	Tag            string             `json:"tag"`
	Text           string             `json:"text"`
	Scope          []pwcore.ScopeStep `json:"scope"`
}

// elementRef 读取 observe 时保存的引用，并生成稳定选择器 / 结构校验信息。
func (m *Manager) elementRef(ctx context.Context, p *page.Page, id int) (*elementRef, error) {
	ev := evalAdapter{p: p}
	if _, err := locator.Ensure(ctx, ev); err != nil {
		return nil, err
	}
	expr := fmt.Sprintf(`(function(){
  var m=(window.__w7h_refs||{})[%d];
  var el=m&&m.el;
  if(!el) return null;
  var stable=__w7h_sel.stableSelector(el);
  var kind='path';
  if(el.getAttribute('data-testid')) kind='testid';
  else if(el.getAttribute('id')) kind='id';
  else if(el.getAttribute('name')) kind='name';
  else if(el.getAttribute('aria-label')) kind='aria';
  return {stable:stable, kind:kind, scope:(m.scope||[]), tag:(el.tagName||'').toLowerCase(), text:(el.innerText||el.textContent||'').replace(/\s+/g,' ').trim().slice(0,60)};
})()`, id)
	var ref *elementRef
	if err := p.EvalJS(ctx, expr, &ref); err != nil {
		return nil, err
	}
	return ref, nil
}

type evalAdapter struct{ p *page.Page }

func (e evalAdapter) Eval(ctx context.Context, expr string, out interface{}) error {
	return e.p.EvalJS(ctx, expr, out)
}

// selectByLegacyText 保留旧 select 的 "label/value/子串" 匹配语义。
//
// 必须由具体 Locator 实现完成单次遍历；分成 label、value 两轮 Select 会
// 改变匹配优先级（例如 option A 的 value 与 option B 的 label 同时命中）。
func (m *Manager) selectByLegacyText(ctx context.Context, loc pwcore.Locator, text string) error {
	legacy, ok := loc.(interface {
		SelectLegacyText(context.Context, string, pwcore.ActionOptions) error
	})
	if !ok {
		return pwcore.NewUnsupported("select", "当前 Locator 不支持旧文本选择")
	}
	return legacy.SelectLegacyText(ctx, text, pwcore.ActionOptions{})
}

// FailureArtifacts 是 page.Artifacts 的别名，工具层不需要直接 import page。
type FailureArtifacts = page.Artifacts

// ArtifactsFromError 从错误链里取失败产物。
func ArtifactsFromError(err error) (*FailureArtifacts, bool) {
	return page.ArtifactsFromError(err)
}

// IsBrowserError 判断错误是否来自浏览器内核的稳定错误模型。
// 工具层用它区分“动作失败”和参数/配置错误，避免给后者也抓产物。
func IsBrowserError(err error) bool {
	_, ok := pwcore.AsPwError(err)
	return ok
}

// IsParameterError 判断是否为调用参数错误（例如 selector 语法非法）。
// 这类错误在动作开始前就能确定，不应生成失败产物。
func IsParameterError(err error) bool {
	return pwcore.IsCode(err, pwcore.CodeInvalidSelector)
}

// CaptureFailureArtifacts 供 InspectTarget 等“动作尚未进入 Locator”的前置失败路径抓证据。
// 没有活动页面或浏览器未启用时返回 nil，原错误保持不变。
func (m *Manager) CaptureFailureArtifacts(cfg core.BrowserConfig, selector string) *FailureArtifacts {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil
	}
	// 前置失败时调用方 ctx 可能已超时/取消；产物捕获用独立短超时。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		return nil
	}
	return p.CaptureFailureArtifacts(selector)
}
