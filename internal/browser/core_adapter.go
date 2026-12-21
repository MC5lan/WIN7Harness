package browser

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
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

// SharedBrowserSession 表明页面通过同一条 browser 级 CDP 连接上的 session 复用。
func (t *managerTransport) SharedBrowserSession() bool { return true }

// CallBrowser 执行 browser 级 CDP 调用（页面级入口不支持的 Context/Storage/Permissions 命令）。
func (t *managerTransport) CallBrowser(ctx context.Context, method string, params interface{}, out interface{}) error {
	conn, err := t.browserConn(ctx)
	if err != nil {
		return err
	}
	return conn.Call(ctx, method, params, out)
}

var _ page.BrowserCaller = (*managerTransport)(nil)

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
	caps := pwcore.Capability(0)
	if cfg.Engine == "chromium109" {
		caps = pwcore.CapabilitiesM2 | pwcore.CapabilitiesM3 | pwcore.CapabilitiesM4 | pwcore.CapabilitiesM5 | pwcore.CapabilitiesM6
	}
	localPaths := make([]string, 0, 1+len(cfg.AllowedLocalPaths))
	localPaths = append(localPaths, DownloadsDir())
	dataDir := core.LocalDataDir()
	for _, raw := range cfg.AllowedLocalPaths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if filepath.IsAbs(p) {
			p = filepath.Clean(p)
		} else {
			p = filepath.Join(dataDir, p)
		}
		localPaths = append(localPaths, p)
	}
	return pwcore.EngineOptions{
		Name:                   cfg.Engine,
		Capabilities:           caps,
		Headless:               true,
		AllowedHosts:           append([]string(nil), cfg.AllowedHosts...),
		AllowedLocalPaths:      localPaths,
		ReadOnly:               cfg.Mode != "interactive",
		BlockPost:              cfg.BlockPostInReadOnly,
		ArtifactsDir:           core.BrowserArtifactsDir(cfg.ArtifactsDir),
		ArtifactsRetentionDays: cfg.ArtifactsRetentionDays,
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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
		m.coreOpts.Name == opts.Name && m.coreOpts.Capabilities == opts.Capabilities &&
		m.coreOpts.ArtifactsDir == opts.ArtifactsDir &&
		m.coreOpts.ArtifactsRetentionDays == opts.ArtifactsRetentionDays &&
		equalStringSlices(m.coreOpts.AllowedLocalPaths, opts.AllowedLocalPaths) {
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
	curURL, _ := corePageLiveURL(ctx, p)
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
	snapURL := strings.TrimSpace(snap.URL)
	if snapURL == "" {
		snapURL = curURL
	}
	if snapURL != "" && snapURL != "about:blank" {
		if _, err := CheckURL(snapURL, cfg.AllowedHosts); err != nil {
			return nil, fmt.Errorf("当前页面不在白名单内（%s）: %w", snapURL, err)
		}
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
	if liveURL, lerr := corePageLiveURL(ctx, p); lerr == nil && liveURL != "" && liveURL != "about:blank" {
		if _, err := CheckURL(liveURL, cfg.AllowedHosts); err != nil {
			return nil, fmt.Errorf("当前页面不在白名单内（%s）: %w", liveURL, err)
		}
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

// ---------------------------------------------------------------------------
// SPEC-039：tabs/close/export_table/downloads 的 core 适配入口。
//
// 旧 Manager 继续冻结为兼容适配（不扩字段/方法）；这些入口以 core.Page /
// core.Context 为数据源，并由本文件把 core 语义转换成旧工具的稳定输出。
// ---------------------------------------------------------------------------

// corePagesContext 是默认持久 profile 的 core.Context 视图片段。
// 它只负责自己的 delegate 上下文：Close 不会销毁整个引擎或其他 Context；
// 浏览器进程级关闭由 CoreClose 明确组合各 Context.Close/Engine.Close/进程回收。
type corePagesContext struct {
	mgr *Manager
	eng *page.Engine
	cfg core.BrowserConfig

	mu       sync.Mutex
	delegate pwcore.Context
	closed   bool
}

var _ pwcore.Context = (*corePagesContext)(nil)

func newCorePagesContext(m *Manager, eng *page.Engine, cfg core.BrowserConfig) *corePagesContext {
	return &corePagesContext{mgr: m, eng: eng, cfg: cfg}
}

func (c *corePagesContext) Options() pwcore.ContextOptions { return pwcore.ContextOptions{} }

func (c *corePagesContext) targetOrder() map[string]int {
	if c == nil || c.mgr == nil {
		return nil
	}
	c.mgr.mu.Lock()
	baseURL := c.mgr.cdpBaseURL
	c.mgr.mu.Unlock()
	if baseURL == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	list, err := DiscoverTargets(ctx, baseURL)
	if err != nil {
		return nil
	}
	out := make(map[string]int)
	for i, ti := range list {
		if ti.Type == "page" {
			out[ti.ID] = i
		}
	}
	return out
}

// Pages 返回默认持久 profile 下的存活 core Page；不混入隔离 Context 的页面。
func (c *corePagesContext) Pages() []pwcore.Page {
	if c == nil || c.eng == nil {
		return nil
	}
	raw := c.eng.Pages()
	if len(raw) == 0 {
		return nil
	}
	isolated := make(map[string]bool)
	for _, ctx := range c.eng.Contexts() {
		if ctx == nil || !ctx.Options().Isolated {
			continue
		}
		for _, p := range ctx.Pages() {
			if p != nil {
				isolated[p.ID()] = true
			}
		}
	}
	order := c.targetOrder()
	out := make([]pwcore.Page, 0, len(raw))
	for _, p := range raw {
		if p == nil || isolated[p.ID()] {
			continue
		}
		if order != nil {
			if _, ok := order[p.ID()]; !ok {
				continue
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		oi, oki := order[out[i].ID()]
		oj, okj := order[out[j].ID()]
		if oki && okj && oi != oj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return out[i].ID() < out[j].ID()
	})
	return out
}

func (c *corePagesContext) NewPage(ctx context.Context, opt pwcore.PageOptions) (pwcore.Page, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for attempt := 0; attempt < 2; attempt++ {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return nil, pwcore.NewClosed("new_page", "上下文")
		}
		base := c.delegate
		if base == nil {
			if c.eng == nil {
				c.mu.Unlock()
				return nil, pwcore.NewClosed("new_page", "引擎")
			}
			created, err := c.eng.NewContext(ctx, pwcore.ContextOptions{})
			if err != nil {
				c.mu.Unlock()
				return nil, err
			}
			c.delegate = created
			base = created
		}
		c.mu.Unlock()

		p, err := base.NewPage(ctx, opt)
		if err == nil {
			return p, nil
		}
		if attempt == 0 && pwcore.IsCode(err, pwcore.CodeDetached) {
			// 默认 Context 可能被引擎空闲回收；丢弃旧 delegate 后重建一次。
			c.mu.Lock()
			if c.delegate == base {
				c.delegate = nil
			}
			c.mu.Unlock()
			continue
		}
		return nil, err
	}
	return nil, pwcore.NewClosed("new_page", "上下文")
}

// Close 只关闭本视图持有的 delegate 上下文；重复调用幂等。
func (c *corePagesContext) Close(ctx context.Context) error {
	if c == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	base := c.delegate
	c.delegate = nil
	c.mu.Unlock()
	if base != nil {
		return base.Close(ctx)
	}
	return nil
}

// CoreContext 返回当前浏览器默认持久 Context 的 core 视图，不启动新浏览器。
func CoreContext(m *Manager, cfg core.BrowserConfig) pwcore.Context {
	if m == nil {
		m = Default()
	}
	m.coreMu.Lock()
	eng := m.coreEngine
	m.coreMu.Unlock()
	return newCorePagesContext(m, eng, cfg)
}

func corePageLiveURL(ctx context.Context, p *page.Page) (string, error) {
	if p == nil {
		return "", errors.New("页面为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var u string
	if err := p.EvalJS(tctx, "location.href", &u); err != nil {
		return "", err
	}
	return strings.TrimSpace(u), nil
}

func pageTargetsFrom(list []TargetInfo) []TargetInfo {
	out := make([]TargetInfo, 0, len(list))
	for _, ti := range list {
		if ti.Type == "page" {
			out = append(out, ti)
		}
	}
	return out
}

func findTabTarget(pageTargets []TargetInfo, targetID string) *TargetInfo {
	raw := strings.TrimSpace(targetID)
	idx, _ := strconv.Atoi(raw)
	for i := range pageTargets {
		if pageTargets[i].ID == raw || (idx > 0 && i+1 == idx) {
			return &pageTargets[i]
		}
	}
	return nil
}

func checkTabURLAllowed(rawURL string, cfg core.BrowserConfig) error {
	if rawURL == "" || rawURL == "about:blank" {
		return nil
	}
	_, err := CheckURL(rawURL, cfg.AllowedHosts)
	return err
}

func firstAllowedFallback(pageTargets []TargetInfo, excludeID string, cfg core.BrowserConfig) *TargetInfo {
	for i := range pageTargets {
		ti := &pageTargets[i]
		if ti.ID == excludeID || ti.WebSocketDebuggerURL == "" {
			continue
		}
		if checkTabURLAllowed(ti.URL, cfg) == nil {
			return ti
		}
	}
	return nil
}

var coreTargetOpMu sync.Mutex

func dialLegacyPageConn(ctx context.Context, m *Manager, ti *TargetInfo) (*CDPConn, error) {
	if ti == nil || ti.WebSocketDebuggerURL == "" {
		return nil, fmt.Errorf("未找到目标标签页 %q", "")
	}
	newConn, err := DialCDP(ctx, ti.WebSocketDebuggerURL)
	if err != nil {
		return nil, err
	}
	_ = newConn.Call(ctx, "Page.enable", nil, nil)
	_ = newConn.Call(ctx, "Runtime.enable", nil, nil)
	configureDownloadBehavior(ctx, newConn)
	_ = newConn.InstallFetchGuard(ctx, m.guardSnapshot(), nil)
	return newConn, nil
}

// activateTabTarget 原子地准备 core Page、建立兼容连接并提交活动目标。
// 任一步失败都不改变 Manager 当前活动目标；调用方负责处理已关闭页的回落。
func activateTabTarget(ctx context.Context, m *Manager, eng *page.Engine, cfg core.BrowserConfig, ti *TargetInfo) error {
	if ti == nil || ti.WebSocketDebuggerURL == "" {
		return fmt.Errorf("未找到目标标签页 %q", "")
	}
	if err := checkTabURLAllowed(ti.URL, cfg); err != nil {
		return fmt.Errorf("目标标签页不在白名单内: %w", err)
	}
	coreTargetOpMu.Lock()
	defer coreTargetOpMu.Unlock()

	if eng != nil {
		m.mu.Lock()
		curID := m.activeTarget
		m.mu.Unlock()
		if curID != "" && curID != ti.ID {
			eng.SetActiveTarget(curID)
		}
		if _, err := eng.AttachPage(ctx, ti.ID); err != nil {
			return err
		}
	}
	newConn, err := dialLegacyPageConn(ctx, m, ti)
	if err != nil {
		return err
	}
	m.mu.Lock()
	old := m.conn
	m.conn = newConn
	m.activeTarget = ti.ID
	m.lastURL = ti.URL
	m.lastUsed = time.Now()
	m.mu.Unlock()
	if eng != nil {
		eng.SetActiveTarget(ti.ID)
	}
	if old != nil && old != newConn {
		_ = old.Close()
	}
	return nil
}

func clearCoreActiveTarget(m *Manager, eng *page.Engine) {
	var old *CDPConn
	m.mu.Lock()
	old = m.conn
	m.conn = nil
	m.activeTarget = ""
	m.lastURL = ""
	m.lastUsed = time.Now()
	m.mu.Unlock()
	if eng != nil {
		eng.SetActiveTarget("")
	}
	if old != nil {
		_ = old.Close()
	}
}

func closeCoreTabTarget(ctx context.Context, m *Manager, baseURL, targetID string) error {
	err := closeTargetHTTP(ctx, baseURL, targetID)
	if err != nil {
		m.mu.Lock()
		conn := m.conn
		m.mu.Unlock()
		if conn == nil || !conn.Alive() {
			return fmt.Errorf("关闭标签页失败：%w", err)
		}
		if cerr := conn.Call(ctx, "Target.closeTarget", map[string]interface{}{"targetId": targetID}, nil); cerr != nil {
			return fmt.Errorf("关闭标签页失败：%w；CDP 回退也失败：%v", err, cerr)
		}
	}
	waitTargetGone(ctx, baseURL, targetID)
	return nil
}

// waitTargetGone 等目标从 /json/list 消失，保证紧接着的 list/switch 看到同一批存活页面。
func waitTargetGone(ctx context.Context, baseURL, targetID string) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		list, err := DiscoverTargets(ctx, baseURL)
		if err == nil {
			found := false
			for _, ti := range list {
				if ti.ID == targetID {
					found = true
					break
				}
			}
			if !found {
				return
			}
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// CoreTabs 是 browser_tabs 的 core 入口（SPEC-039）：
// 枚举使用完整实时目标快照，避免 page.Engine 对非 Context 动态页面的 3 页 LRU 上限导致漏页或驱逐；
// 切换/关闭回落在需要时通过 core Page 附加目标并同步兼容连接。
func CoreTabs(m *Manager, ctx context.Context, cfg core.BrowserConfig, action, targetID string) (string, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return "", errors.New("浏览器自动化尚未启用")
	}
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	baseURL := m.cdpBaseURL
	curID := m.activeTarget
	m.mu.Unlock()
	if baseURL == "" {
		return "", errors.New("CDP base URL 不可用")
	}
	discovered, err := DiscoverTargets(ctx, baseURL)
	if err != nil {
		return "", err
	}
	targets := pageTargetsFrom(discovered)

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "list":
		if len(targets) == 0 {
			return "当前没有打开的页面标签。", nil
		}
		var b strings.Builder
		b.WriteString("当前标签页：\n")
		for i, ti := range targets {
			mark := " "
			if ti.ID == curID {
				mark = "*"
			}
			fmt.Fprintf(&b, "%s [%d] id=%s 标题=%q URL=%s\n", mark, i+1, ti.ID, ti.Title, ti.URL)
		}
		return b.String(), nil
	case "switch":
		chosen := findTabTarget(targets, targetID)
		if chosen == nil || chosen.WebSocketDebuggerURL == "" {
			return "", fmt.Errorf("未找到目标标签页 %q", targetID)
		}
		if err := checkTabURLAllowed(chosen.URL, cfg); err != nil {
			return "", fmt.Errorf("目标标签页不在白名单内: %w", err)
		}
		if err := activateTabTarget(ctx, m, eng, cfg, chosen); err != nil {
			return "", err
		}
		return fmt.Sprintf("已切换到标签页 %q (%s)", chosen.Title, chosen.URL), nil
	case "close":
		if targetID == "" {
			targetID = curID
		}
		chosen := findTabTarget(targets, targetID)
		closeID := strings.TrimSpace(targetID)
		if chosen != nil {
			closeID = chosen.ID
		}
		if closeID == "" {
			return "", errors.New("关闭标签页失败：没有可关闭的页面标签")
		}
		if err := closeCoreTabTarget(ctx, m, baseURL, closeID); err != nil {
			return "", err
		}
		if closeID == curID {
			// 先撤销已关闭目标的活动标记，避免后续 AttachPage 为保护失效页面而无法驱逐它。
			m.mu.Lock()
			if m.activeTarget == closeID {
				m.activeTarget = ""
			}
			m.mu.Unlock()
			if eng != nil {
				eng.SetActiveTarget("")
			}
			fallback := firstAllowedFallback(targets, closeID, cfg)
			if fallback != nil {
				if err := activateTabTarget(ctx, m, eng, cfg, fallback); err != nil {
					clearCoreActiveTarget(m, eng)
					return "", fmt.Errorf("已关闭标签页 %s，但切换回落标签失败: %w", closeID, err)
				}
			} else {
				clearCoreActiveTarget(m, eng)
			}
		}
		return "已关闭标签页 " + closeID, nil
	default:
		return "", fmt.Errorf("不支持的 tabs 动作: %s（支持 list/switch/close）", action)
	}
}

// CoreClose 关闭后台自动化浏览器：先关闭真实 core Context，再关闭引擎与后台进程；幂等。
func CoreClose(m *Manager, ctx context.Context, cfg core.BrowserConfig) error {
	cfg.Normalize()
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.coreMu.Lock()
	eng := m.coreEngine
	m.coreMu.Unlock()
	var firstErr error
	if eng != nil {
		for _, c := range eng.Contexts() {
			if c == nil {
				continue
			}
			if err := c.Close(ctx); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if err := eng.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.CloseAutomation()
	return firstErr
}

// CoreExportTablesCSV 是 browser_export_table 的 core 入口（SPEC-039）：
// 快照来自 core.Page，CSV 输出格式与迁移前逐字段一致。
func CoreExportTablesCSV(m *Manager, ctx context.Context, cfg core.BrowserConfig, outPath string, tableIndex int, appendMode bool) (int, []string, error) {
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	obs, err := m.ObserveCore(ctx, cfg, ObserveOptions{
		IncludeText:   false,
		IncludeTables: true,
	}, false)
	if err != nil {
		return 0, nil, err
	}
	if obs == nil || obs.Snapshot == nil || len(obs.Snapshot.Tables) == 0 {
		return 0, nil, errors.New("当前页面未识别到可导出的表格")
	}
	return writeSnapshotTablesCSV(obs.Snapshot, outPath, tableIndex, appendMode)
}

func writeSnapshotTablesCSV(snap *PageSnapshot, outPath string, tableIndex int, appendMode bool) (int, []string, error) {
	if snap == nil || len(snap.Tables) == 0 {
		return 0, nil, errors.New("当前页面未识别到可导出的表格")
	}
	tables := snap.Tables
	var chosen TableData
	if tableIndex > 0 {
		if tableIndex > len(tables) {
			return 0, nil, fmt.Errorf("表格序号 %d 超出范围（当前页面共 %d 张表）", tableIndex, len(tables))
		}
		chosen = tables[tableIndex-1]
	} else {
		best := 0
		for i := 1; i < len(tables); i++ {
			if len(tables[i].Rows) > len(tables[best].Rows) {
				best = i
			}
		}
		chosen = tables[best]
	}

	cols := len(chosen.Headers)
	for _, r := range chosen.Rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return 0, nil, errors.New("目标表格没有列数据")
	}
	headers := make([]string, cols)
	for i := 0; i < cols; i++ {
		if i < len(chosen.Headers) && strings.TrimSpace(chosen.Headers[i]) != "" {
			headers[i] = strings.TrimSpace(chosen.Headers[i])
		} else {
			headers[i] = fmt.Sprintf("列%d", i+1)
		}
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, nil, err
	}
	fileExists := false
	if st, serr := os.Stat(outPath); serr == nil && st.Size() > 0 {
		fileExists = true
	}

	var f *os.File
	var err error
	if appendMode && fileExists {
		f, err = os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	} else {
		f, err = os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	}
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()

	if !(appendMode && fileExists) {
		if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
			return 0, nil, err
		}
	}
	cw := csv.NewWriter(f)
	if !(appendMode && fileExists) {
		if err := cw.Write(headers); err != nil {
			return 0, nil, err
		}
	}
	written := 0
	for _, r := range chosen.Rows {
		row := make([]string, cols)
		for i := 0; i < cols && i < len(r); i++ {
			row[i] = strings.TrimSpace(r[i])
		}
		if err := cw.Write(row); err != nil {
			return written, headers, err
		}
		written++
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return written, headers, err
	}
	return written, headers, nil
}

// downloadRecordSource 是 core.DownloadPage 的最小只读切片，便于 list 聚合与单测。
type downloadRecordSource interface {
	Downloads() []pwcore.DownloadRecord
}

func downloadPathKey(path string) string {
	p := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// downloadItemsFromPages 聚合 core Page 的已完成下载记录（主数据源）与旧 DownloadsDir
// 顶层文件的兼容扫描（M1–M2 遗留下载/手工放置文件）；按路径去重、按文件名+时间排序。
func downloadItemsFromPages(dir string, pages []downloadRecordSource) ([]DownloadItem, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DownloadsDir()
	}
	dir = filepath.Clean(dir)
	items := make([]DownloadItem, 0)
	seen := make(map[string]bool)
	addExisting := func(name, path string) {
		path = filepath.Clean(path)
		key := downloadPathKey(path)
		if seen[key] {
			return
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		seen[key] = true
		if strings.TrimSpace(name) == "" {
			name = filepath.Base(path)
		}
		items = append(items, DownloadItem{Name: name, Size: info.Size(), ModTime: info.ModTime()})
	}
	for _, src := range pages {
		if src == nil {
			continue
		}
		for _, rec := range src.Downloads() {
			name := strings.TrimSpace(rec.FileName)
			if name == "" {
				name = filepath.Base(rec.Path)
			}
			addExisting(name, rec.Path)
		}
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
	} else {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			low := strings.ToLower(n)
			if strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".tmp") {
				continue
			}
			addExisting(n, filepath.Join(dir, n))
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].ModTime.Before(items[j].ModTime)
	})
	return items, nil
}

// CoreListDownloads 是 browser_downloads 读路径（list）的 core 适配入口（SPEC-039）。
// 数据源优先聚合 Manager 已注册 core Page 的 DownloadPage.Downloads() 完成记录
// （含 Context 隔离/自定义目录下载），并保留旧 DownloadsDir 顶层文件扫描以兼容
// M1/M2 遗留与手工文件；不启动浏览器即可读取旧目录记录。
func CoreListDownloads(m *Manager, ctx context.Context, cfg core.BrowserConfig) ([]DownloadItem, error) {
	var sources []downloadRecordSource
	if m != nil {
		for _, p := range m.CoreEnginePages() {
			if src, ok := any(p).(downloadRecordSource); ok {
				sources = append(sources, src)
			}
		}
	}
	return downloadItemsFromPages(DownloadsDir(), sources)
}
