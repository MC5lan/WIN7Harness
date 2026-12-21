package browser

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/chromium"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

var ErrUnsupportedPlatform = errors.New("当前平台不支持浏览器托管")

// ErrChromium109NotFound 是 engine=chromium109 未安装（或路径不可用）时的错误。
//
// 与 SPEC-015 的实现约定一致：直接复用 chromium.ErrNotFound，不再新建独立错误码；
// 这里只是导出别名，方便上层用 errors.Is 判断而不必 import chromium 包。
var ErrChromium109NotFound = chromium.ErrNotFound

// Status 描述浏览器自动化当前的配置与运行态。
type Status struct {
	Enabled                bool     `json:"enabled"`
	Running                bool     `json:"running"`
	LoginOpen              bool     `json:"login_open"`
	Engine                 string   `json:"engine"`
	EngineDetected         string   `json:"engine_detected"`
	ExecutablePath         string   `json:"executable_path"`
	CDPURL                 string   `json:"cdp_url"`
	Mode                   string   `json:"mode"`
	BlockPostInReadOnly    bool     `json:"block_post_in_readonly"`
	AllowedHosts           []string `json:"allowed_hosts"`
	AllowedLocalPaths      []string `json:"allowed_local_paths"`
	IgnoreCertErrors       bool     `json:"ignore_cert_errors"`
	ScreenshotDefault      bool     `json:"screenshot_default"`
	IdleTimeoutSec         int      `json:"idle_timeout_sec"`
	ArtifactsDir           string   `json:"artifacts_dir"`
	ArtifactsRetentionDays int      `json:"artifacts_retention_days"`
	ProfileDir             string   `json:"profile_dir"`
	ProfileExists          bool     `json:"profile_exists"`
	LastURL                string   `json:"last_url"`
	LastError              string   `json:"last_error"`
	LastBlockedHost        string   `json:"last_blocked_host,omitempty"`
}

// PreviewResult 是「试抓页面结构」返回给 UI 的轻量结构化摘要（不消耗模型 Token）。
type PreviewResult struct {
	URL             string   `json:"url"`
	Title           string   `json:"title"`
	LoginDetected   bool     `json:"login_detected"`
	LoginReason     string   `json:"login_reason,omitempty"`
	BlockedHost     string   `json:"blocked_host,omitempty"`
	FramesCount     int      `json:"frames_count"`
	TablesCount     int      `json:"tables_count"`
	TotalRows       int      `json:"total_rows"`
	ElementsCount   int      `json:"elements_count"`
	PaginationHints []string `json:"pagination_hints,omitempty"`
	MarkdownPreview string   `json:"markdown_preview"`
	DurationMS      int64    `json:"duration_ms"`
}

// OpenResult 是打开网页的返回结果。
type OpenResult struct {
	URL   string
	Title string
}

// ObserveResult 是观察网页的返回结果。
type ObserveResult struct {
	Snapshot      *PageSnapshot
	Text          string
	ScreenshotPNG []byte
}

// ActRequest 描述一次页面交互请求。
type ActRequest struct {
	Action    string  `json:"action"`
	ElementID int     `json:"element"`
	Selector  string  `json:"selector"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Text      string  `json:"text"`
	Key       string  `json:"key"`
	Direction string  `json:"direction"`
	WaitMS    int     `json:"ms"`
}

// ActResult 是页面交互后的结果。
type ActResult struct {
	Message string
	URL     string
	Title   string
}

type procHandle interface {
	Alive() bool
	Kill()
}

// Manager 管理后台自动化浏览器会话、登录窗口与空闲回收。
type Manager struct {
	mu              sync.Mutex
	cfg             core.BrowserConfig
	conn            *CDPConn
	cdpBaseURL      string
	activeTarget    string
	proc            procHandle
	loginProc       procHandle
	lastUsed        time.Time
	lastURL         string
	lastError       string
	lastBlockedHost string
	idleStarted     bool
	stopIdle        chan struct{}

	// profileDirOverride 非空时覆盖 core.BrowserProfileDir()。
	// 仅测试使用：让 E2E 跑在临时目录里，不碰真实登录态、也不与运行中的主程序抢 profile 锁。
	profileDirOverride string

	// core 引擎与它对应的 baseURL（SPEC-026：复用同一浏览器进程）。
	coreMu      sync.Mutex
	coreEngine  *page.Engine
	coreBaseURL string
	// coreOpts 是创建 coreEngine 时的选项；产物目录/保留天数/本地路径白名单变化时必须重建。
	coreOpts pwcore.EngineOptions

	// guard* 是只读/白名单守卫的实时配置，独立锁保护。
	// guard 回调在页面加载/发请求时被调用，不能去抢 m.mu（管理器锁）。
	guardMu        sync.RWMutex
	guardMode      string
	guardBlockPost bool
	guardHosts     []string

	// M7 命名隔离 Context/Page（SPEC-072/076）。m7Mu 独立于 m.mu，避免与浏览器操作互锁。
	m7Mu       sync.Mutex
	m7Contexts map[string]*m7ContextEntry
	m7Seq      int
}

var (
	defaultMgrOnce sync.Once
	defaultMgr     *Manager
)

// NewIsolatedManager 创建使用独立 user-data-dir 的 Manager（M7 browser_run 使用），
// 避免与当前活动自动化浏览器争抢同一 profile 锁；调用方负责 CloseAll 与清理 profileDir。
func NewIsolatedManager(profileDir string) *Manager {
	return &Manager{stopIdle: make(chan struct{}), profileDirOverride: profileDir}
}

// Default 返回全局浏览器管理器单例。
func Default() *Manager {
	defaultMgrOnce.Do(func() {
		defaultMgr = &Manager{
			stopIdle: make(chan struct{}),
		}
	})
	return defaultMgr
}

// profileDir 返回自动化使用的 profile 目录（测试注入隔离目录时优先用它）。
func (m *Manager) profileDir() string {
	if m.profileDirOverride != "" {
		return m.profileDirOverride
	}
	return core.BrowserProfileDir()
}

// Shutdown 在主程序退出时关闭所有托管浏览器进程。
func Shutdown() {
	if defaultMgr != nil {
		defaultMgr.CloseAll()
	}
}

func (m *Manager) ensureIdleWatcherLocked() {
	if m.idleStarted {
		return
	}
	stop := make(chan struct{})
	m.stopIdle = stop
	m.idleStarted = true
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				m.checkIdle()
			}
		}
	}()
}

// stopIdleWatcherLocked 结束当前空闲监控协程；下次建立连接时会按需重启。
func (m *Manager) stopIdleWatcherLocked() {
	if m.stopIdle != nil {
		select {
		case <-m.stopIdle:
		default:
			close(m.stopIdle)
		}
	}
	m.stopIdle = nil
	m.idleStarted = false
}

func (m *Manager) checkIdle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil && m.proc == nil {
		return
	}
	timeout := m.cfg.IdleTimeoutSec
	if timeout <= 0 {
		timeout = 300
	}
	if !m.lastUsed.IsZero() && time.Since(m.lastUsed) > time.Duration(timeout)*time.Second {
		m.closeAutomationLocked()
	}
}

func (m *Manager) closeAutomationLocked() {
	m.stopIdleWatcherLocked()
	if m.conn != nil {
		_ = m.conn.Close()
		m.conn = nil
	}
	if m.proc != nil {
		m.proc.Kill()
		m.proc = nil
	}
	m.cdpBaseURL = ""
	m.activeTarget = ""

	m.coreMu.Lock()
	if m.coreEngine != nil {
		_ = m.coreEngine.Close(context.Background())
		m.coreEngine = nil
	}
	m.coreBaseURL = ""
	m.coreMu.Unlock()

	m.m7Mu.Lock()
	m.m7Contexts = nil
	m.m7Seq = 0
	m.m7Mu.Unlock()
}

// CloseAutomation 关闭后台自动化浏览器进程（不影响手动登录窗口）。
func (m *Manager) CloseAutomation() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeAutomationLocked()
}

// CloseAll 关闭后台浏览器及手动登录窗口。
func (m *Manager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeAutomationLocked()
	if m.loginProc != nil {
		m.loginProc.Kill()
		m.loginProc = nil
	}
}

// Status 返回当前浏览器状态摘要。
func (m *Manager) Status(cfg core.BrowserConfig) Status {
	cfg.Normalize()
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.proc != nil && !m.proc.Alive() {
		m.closeAutomationLocked()
	}
	if m.loginProc != nil && !m.loginProc.Alive() {
		m.loginProc = nil
	}

	profileDir := m.profileDir()
	profileExists := false
	if entries, err := os.ReadDir(profileDir); err == nil && len(entries) > 0 {
		profileExists = true
	}

	return Status{
		Enabled:                cfg.Enabled,
		Running:                m.conn != nil && m.conn.Alive(),
		LoginOpen:              m.loginProc != nil && m.loginProc.Alive(),
		Engine:                 cfg.Engine,
		EngineDetected:         detectEngineLabel(cfg),
		ExecutablePath:         cfg.ExecutablePath,
		CDPURL:                 cfg.CDPURL,
		Mode:                   cfg.Mode,
		BlockPostInReadOnly:    cfg.BlockPostInReadOnly,
		AllowedHosts:           append([]string(nil), cfg.AllowedHosts...),
		AllowedLocalPaths:      append([]string(nil), cfg.AllowedLocalPaths...),
		IgnoreCertErrors:       cfg.IgnoreCertErrors,
		ScreenshotDefault:      cfg.ScreenshotDefault,
		IdleTimeoutSec:         cfg.IdleTimeoutSec,
		ArtifactsDir:           cfg.ArtifactsDir,
		ArtifactsRetentionDays: cfg.ArtifactsRetentionDays,
		ProfileDir:             profileDir,
		ProfileExists:          profileExists,
		LastURL:                m.lastURL,
		LastError:              m.lastError,
		LastBlockedHost:        m.lastBlockedHost,
	}
}

// DownloadsDir 返回浏览器自动化受控下载目录。
func DownloadsDir() string {
	return filepath.Join(core.LocalDataDir(), "browser-downloads")
}

func configureDownloadBehavior(ctx context.Context, conn *CDPConn) {
	dir := DownloadsDir()
	_ = os.MkdirAll(dir, 0o755)
	_ = conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
		"behavior":     "allow",
		"downloadPath": dir,
	}, nil)
}

// ClearProfile 关闭运行中的浏览器并清空本地保存的登录态目录。
func (m *Manager) ClearProfile(cfg core.BrowserConfig) error {
	m.CloseAll()
	time.Sleep(300 * time.Millisecond)
	dir := m.profileDir()
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("清除登录态失败（请确认没有其他浏览器进程占用）: %w", err)
	}
	m.mu.Lock()
	m.lastURL = ""
	m.lastError = ""
	m.mu.Unlock()
	return nil
}

// OpenLoginWindow 启动可见浏览器窗口供用户手动登录内网。
func (m *Manager) OpenLoginWindow(cfg core.BrowserConfig, startURL string) error {
	cfg.Normalize()
	if startURL = strings.TrimSpace(startURL); startURL != "" {
		if !strings.Contains(startURL, "://") {
			startURL = "http://" + startURL
		}
		if _, err := CheckURL(startURL, cfg.AllowedHosts); err != nil && len(cfg.AllowedHosts) > 0 {
			return err
		}
	} else if len(cfg.AllowedHosts) > 0 {
		first := strings.TrimSpace(cfg.AllowedHosts[0])
		if first != "" && !strings.Contains(first, "*") && !strings.Contains(first, "/") {
			if strings.Contains(first, "://") {
				startURL = first
			} else {
				startURL = "http://" + first
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loginProc != nil && m.loginProc.Alive() {
		return errors.New("内网登录窗口已经打开，请在弹出的窗口中完成登录")
	}
	// 先停掉后台自动化进程，避免共用 browser-profile 文件锁冲突。
	m.closeAutomationLocked()
	time.Sleep(250 * time.Millisecond)

	p, err := startVisibleLoginBrowser(cfg, m.profileDir(), startURL)
	if err != nil {
		m.lastError = err.Error()
		return err
	}
	m.loginProc = p
	m.lastError = ""
	return nil
}

// TestConnection 验证所选浏览器引擎能否正常建立本机 CDP 会话。
func (m *Manager) TestConnection(ctx context.Context, cfg core.BrowserConfig) (string, error) {
	cfg.Normalize()
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.loginProc != nil && m.loginProc.Alive() {
		return "", errors.New("当前正在打开“内网登录窗口”，请先完成登录并关闭该窗口后再测试")
	}
	conn, err := m.ensureConnLocked(ctx, cfg)
	if err != nil {
		m.lastError = err.Error()
		return "", err
	}
	var title string
	if err := conn.Eval(ctx, "document.title", &title); err != nil {
		m.lastError = err.Error()
		return "", fmt.Errorf("CDP 已连接但页面求值失败: %w", err)
	}
	m.lastError = ""
	return fmt.Sprintf("连接正常（引擎：%s，CDP：%s）", detectEngineLabel(cfg), m.cdpBaseURL), nil
}

func (m *Manager) ensureConnLocked(ctx context.Context, cfg core.BrowserConfig) (*CDPConn, error) {
	// 每次拿到配置都刷新守卫状态：guard 回调读的是这份实时值，而不是启动快照。
	m.updateGuardLocked(cfg)
	if m.loginProc != nil && m.loginProc.Alive() {
		return nil, errors.New("内网登录窗口正在打开，请先完成登录并关闭窗口后再执行自动化抓取")
	}
	// 若引擎或证书策略变化，先重置旧连接
	if m.conn != nil && m.conn.Alive() && m.cfg.Engine == cfg.Engine && m.cfg.CDPURL == cfg.CDPURL && m.cfg.ExecutablePath == cfg.ExecutablePath && m.cfg.IgnoreCertErrors == cfg.IgnoreCertErrors {
		m.cfg = cfg
		m.lastUsed = time.Now()
		m.ensureIdleWatcherLocked()
		return m.conn, nil
	}
	m.closeAutomationLocked()
	m.cfg = cfg

	var baseURL string
	var proc procHandle
	var err error

	if cfg.Engine == "cdp_url" {
		u, uerr := CheckCDPURL(cfg.CDPURL)
		if uerr != nil {
			return nil, uerr
		}
		u.Path = ""
		baseURL = strings.TrimRight(u.String(), "/")
	} else {
		port, perr := freeLocalPort()
		if perr != nil {
			return nil, perr
		}
		proc, err = startHeadlessBrowser(cfg, m.profileDir(), port)
		if err != nil {
			return nil, err
		}
		baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	}

	wsURL, targetID, err := waitForPageTarget(ctx, baseURL, proc)
	if err != nil {
		if proc != nil {
			proc.Kill()
		}
		return nil, err
	}

	conn, err := DialCDP(ctx, wsURL)
	if err != nil {
		if proc != nil {
			proc.Kill()
		}
		return nil, fmt.Errorf("连接浏览器 CDP WebSocket 失败: %w", err)
	}

	_ = conn.Call(ctx, "Page.enable", nil, nil)
	_ = conn.Call(ctx, "Runtime.enable", nil, nil)
	configureDownloadBehavior(ctx, conn)
	if err := conn.InstallFetchGuard(ctx, m.guardSnapshot(), func(reason string) {
		m.mu.Lock()
		m.lastError = reason
		m.mu.Unlock()
		core.Logf("browser: 拦截请求: %s", reason)
	}); err != nil {
		core.Logf("browser: Fetch.enable 失败（继续运行）: %v", err)
	}

	m.conn = conn
	m.proc = proc
	m.cdpBaseURL = baseURL
	m.activeTarget = targetID
	m.lastUsed = time.Now()
	m.lastError = ""
	m.ensureIdleWatcherLocked()
	return conn, nil
}

func waitForPageTarget(ctx context.Context, baseURL string, proc procHandle) (wsURL, targetID string, err error) {
	deadline := time.Now().Add(15 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if proc != nil && !proc.Alive() {
			return "", "", errors.New("浏览器进程已提前退出（请确认 WebView2 或浏览器路径可用）")
		}
		targets, derr := DiscoverTargets(ctx, baseURL)
		if derr == nil {
			for _, t := range targets {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					return t.WebSocketDebuggerURL, t.ID, nil
				}
			}
		} else {
			lastErr = derr
		}
		time.Sleep(250 * time.Millisecond)
	}
	if lastErr != nil {
		return "", "", fmt.Errorf("等待浏览器 CDP 就绪超时: %w", lastErr)
	}
	return "", "", errors.New("等待浏览器 CDP 页面目标超时")
}

func freeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// Open 打开指定白名单内的网址并等待页面稳定。
func (m *Manager) Open(ctx context.Context, cfg core.BrowserConfig, rawURL string) (*OpenResult, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	u, err := CheckURL(rawURL, cfg.AllowedHosts)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	conn, err := m.ensureConnLocked(ctx, cfg)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	if err := conn.Navigate(ctx, u.String()); err != nil {
		return nil, err
	}
	waitPageStable(ctx, conn, 12*time.Second)

	curURL, title := readPageMeta(ctx, conn)
	if curURL != "" && curURL != "about:blank" {
		if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
			_ = conn.Navigate(ctx, "about:blank")
			blocked := extractHost(curURL)
			m.mu.Lock()
			m.lastBlockedHost = blocked
			m.lastError = err.Error()
			m.mu.Unlock()
			return nil, fmt.Errorf("页面跳转到了白名单外地址（%s），已中止: %w", curURL, err)
		}
	}

	m.mu.Lock()
	m.lastURL = curURL
	m.lastBlockedHost = ""
	m.lastUsed = time.Now()
	m.mu.Unlock()
	return &OpenResult{URL: curURL, Title: title}, nil
}

// Observe 提取当前页面的结构化文本、Markdown 表格、带编号交互元素和可选截图。
func (m *Manager) Observe(ctx context.Context, cfg core.BrowserConfig, opt ObserveOptions, wantScreenshot bool) (*ObserveResult, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}

	m.mu.Lock()
	conn, err := m.ensureConnLocked(ctx, cfg)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	curURL, _ := readPageMeta(ctx, conn)
	if curURL == "" || curURL == "about:blank" {
		return nil, errors.New("当前还没有打开任何网页，请先调用 browser_open 打开白名单内的网址")
	}
	if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
		return nil, fmt.Errorf("当前页面不在白名单内（%s）: %w", curURL, err)
	}

	var snap PageSnapshot
	if err := conn.Eval(ctx, snapshotJS, &snap); err != nil {
		return nil, fmt.Errorf("提取页面快照失败: %w", err)
	}

	var shot []byte
	if wantScreenshot {
		_ = conn.Eval(ctx, setMarksJS(true), nil)
		shot, _ = conn.Screenshot(ctx)
		_ = conn.Eval(ctx, setMarksJS(false), nil)
	}

	m.mu.Lock()
	m.lastURL = snap.URL
	m.lastUsed = time.Now()
	m.mu.Unlock()

	return &ObserveResult{
		Snapshot:      &snap,
		Text:          FormatSnapshot(&snap, opt),
		ScreenshotPNG: shot,
	}, nil
}

// InspectTarget 在执行交互前检查目标控件是否为写入/提交操作。
func (m *Manager) InspectTarget(ctx context.Context, cfg core.BrowserConfig, req ActRequest) (ElementInfo, bool, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return ElementInfo{}, false, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	m.mu.Lock()
	_, err := m.ensureConnLocked(ctx, cfg)
	m.mu.Unlock()
	if err != nil {
		return ElementInfo{}, false, err
	}
	// 守卫与执行共用 Manager 活动 core.Page：M7 命名隔离 Context/Page 切换后，
	// 旧 legacy m.conn 可能仍指向其它目标，不能用于读取当前页面。
	cp, err := m.CorePage(ctx, cfg)
	if err != nil {
		return ElementInfo{}, false, err
	}
	ev := evalAdapter{p: cp}
	var curURL string
	if err := ev.Eval(ctx, "location.href", &curURL); err == nil {
		curURL = strings.TrimSpace(curURL)
		if curURL != "" && curURL != "about:blank" {
			if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
				return ElementInfo{}, false, fmt.Errorf("当前页面不在白名单内（%s）: %w", curURL, err)
			}
		}
	}

	act := strings.ToLower(strings.TrimSpace(req.Action))
	switch act {
	case "scroll", "wait", "back", "forward":
		return ElementInfo{}, false, nil
	}

	// 守卫与执行必须用同一份目标归一化结果（B2），否则同时传 element 与
	// selector 时会出现"检查安全元素、动作点提交按钮"。
	req = normalizeActRequest(req)
	if req.ElementID <= 0 && strings.TrimSpace(req.Selector) != "" {
		return m.inspectSelector(ctx, ev, req)
	}

	var targetExpr string
	var refExpr string
	switch {
	case req.ElementID > 0:
		targetExpr = fmt.Sprintf("(window.__w7h_els||{})[%d]", req.ElementID)
		refExpr = fmt.Sprintf("(window.__w7h_refs||{})[%d]", req.ElementID)
	case req.X > 0 || req.Y > 0:
		targetExpr = fmt.Sprintf("document.elementFromPoint(%v,%v)", req.X, req.Y)
		refExpr = "null"
	}

	if targetExpr != "" {
		js := fmt.Sprintf(`(function(){
  var meta=%s;
  var el=(meta&&meta.el)||%s;
  if(!el)return null;
  var r=el.getBoundingClientRect();
  var ox=(meta&&meta.offX)||0, oy=(meta&&meta.offY)||0;
  var tag=(el.tagName||'').toLowerCase();
  var f=el.closest?el.closest('form'):null;
  var inSearch=false;
  if(f){
    var m=(f.getAttribute('method')||'get').toLowerCase();
    var act=(f.getAttribute('action')||'').toLowerCase();
    var cls=((f.className||'')+' '+(f.id||'')).toLowerCase();
    inSearch=(m==='get'&&act.indexOf('delete')<0&&act.indexOf('save')<0&&act.indexOf('submit')<0)||/search|query|filter/.test(cls);
  }
  var inModal=!!(el.closest&&el.closest('dialog,[role="dialog"],.modal,.el-dialog,.ant-modal,.ivu-modal,.layui-layer,.el-picker-panel,.ant-picker-dropdown,.datepicker'));
  return {
    id:%d,
    tag:tag,
    type:(tag==='input'||tag==='button')?(el.type||''):'',
    role:el.getAttribute('role')||'',
    label:(el.getAttribute('aria-label')||el.innerText||el.value||el.getAttribute('placeholder')||'').trim().slice(0,80),
    frame_path:(meta&&meta.framePath)||'',
    in_search_form:inSearch,
    in_modal:inModal,
    disabled:!!el.disabled,
    is_frame:(tag==='iframe'||tag==='frame'||tag==='object'||tag==='embed'),
    has_shadow:!!el.shadowRoot,
    rect:{x:r.left+ox,y:r.top+oy,w:r.width,h:r.height}
  };
})()`, refExpr, targetExpr, req.ElementID)
		var el ElementInfo
		if err := ev.Eval(ctx, js, &el); err != nil {
			return ElementInfo{}, false, err
		}
		if el.Tag == "" {
			if req.ElementID > 0 {
				pe := pwcore.NewDetached("inspect", fmt.Sprintf("#%d", req.ElementID), "未找到元素编号（页面可能已刷新，请先调用 browser_observe 重新获取元素列表）")
				pe.Hint = "先 browser_observe 重新获取元素列表，或改用 selector"
				return ElementInfo{}, false, pe
			}
			return ElementInfo{}, false, nil
		}
		if act == "click" && clickTargetIsNested(el) {
			return el, true, nil
		}
		if act == "press_key" && strings.EqualFold(req.Key, "Enter") && !el.InSearchForm {
			return el, true, nil
		}
		return el, IsMutatingElement(el), nil
	}

	if act == "press_key" && strings.EqualFold(req.Key, "Enter") {
		return ElementInfo{Tag: "key", Label: "Enter"}, true, nil
	}
	return ElementInfo{}, false, nil
}

// inspectSelector 用选择器引擎定位守卫目标（SPEC-021 九类语法），不再只认 CSS。
//
// 取舍：
//   - 多匹配：与动作一致，直接报严格模式（动作本身也会失败，不会静默点第一个）；
//   - 没有匹配：fail closed，不伪造"非写操作"。否则元素稍后出现时，
//     动作会在没有确认的情况下点到写操作按钮。
func (m *Manager) inspectSelector(ctx context.Context, ev locator.Evaluator, req ActRequest) (ElementInfo, bool, error) {
	sel, err := locator.Parse(req.Selector)
	if err != nil {
		return ElementInfo{}, false, err
	}
	if _, err := locator.Ensure(ctx, ev); err != nil {
		return ElementInfo{}, false, err
	}
	spec := locator.SpecOf(sel)
	res, err := locator.FindAll(ctx, ev, spec)
	if err != nil {
		return ElementInfo{}, false, err
	}
	if len(res.Matches) == 0 {
		return ElementInfo{}, false, selectorNotReady(req.Selector)
	}
	if len(res.Matches) > 1 {
		return ElementInfo{}, false, pwcore.NewStrictMode("inspect", req.Selector, len(res.Matches))
	}
	var el ElementInfo
	if err := locator.DescribeTarget(ctx, ev, spec, 0, &el); err != nil {
		return ElementInfo{}, false, err
	}
	if el.Tag == "" {
		return ElementInfo{}, false, selectorNotReady(req.Selector)
	}
	if strings.EqualFold(req.Action, "click") && clickTargetIsNested(el) {
		return el, true, nil
	}
	if strings.EqualFold(req.Action, "press_key") && strings.EqualFold(req.Key, "Enter") && !el.InSearchForm {
		return el, true, nil
	}
	return el, IsMutatingElement(el), nil
}

func selectorNotReady(selector string) error {
	pe := pwcore.NewNotVisible("inspect", selector, "目标元素尚未出现，无法确认是否为写操作")
	pe.Hint = "先 browser_observe 确认元素存在，或改用 element 编号"
	return pe
}

// ExecuteAct 执行网页交互动作并等待页面稳定。
func (m *Manager) ExecuteAct(ctx context.Context, cfg core.BrowserConfig, req ActRequest) (*ActResult, error) {
	cfg.Normalize()
	m.mu.Lock()
	conn, err := m.ensureConnLocked(ctx, cfg)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	act := strings.ToLower(strings.TrimSpace(req.Action))
	var msg string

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
		var js string
		switch dir {
		case "up":
			js = "window.scrollBy(0, -Math.round((window.innerHeight||700)*0.75))"
		case "top":
			js = "window.scrollTo(0, 0)"
		case "bottom":
			js = "window.scrollTo(0, document.body?document.body.scrollHeight:99999)"
		default:
			dir = "down"
			js = "window.scrollBy(0, Math.round((window.innerHeight||700)*0.75))"
		}
		if err := conn.Eval(ctx, js, nil); err != nil {
			return nil, err
		}
		msg = "页面已向 " + dir + " 滚动"
	case "back":
		if err := conn.Eval(ctx, "history.back()", nil); err != nil {
			return nil, err
		}
		time.Sleep(500 * time.Millisecond)
		msg = "已执行后退"
	case "forward":
		if err := conn.Eval(ctx, "history.forward()", nil); err != nil {
			return nil, err
		}
		time.Sleep(500 * time.Millisecond)
		msg = "已执行前进"
	case "click":
		beforeDL := snapshotDownloadFiles()
		x, y, ok, err := resolveElementCenter(ctx, conn, req)
		if err != nil {
			return nil, err
		}
		if ok {
			if err := conn.ClickPoint(ctx, x, y); err != nil {
				return nil, err
			}
		} else if req.X > 0 || req.Y > 0 {
			if err := conn.ClickPoint(ctx, req.X, req.Y); err != nil {
				return nil, err
			}
		} else {
			return nil, errors.New("click 需要提供 element 编号、selector 或 x/y 坐标")
		}
		time.Sleep(600 * time.Millisecond)
		waitPageStable(ctx, conn, 6*time.Second)
		msg = "已完成点击"
		if newFiles := detectNewDownloads(beforeDL); len(newFiles) > 0 {
			msg += fmt.Sprintf("（检测到新下载文件：%s，可用 browser_downloads 复制到工作区并用 datatable 分析）", strings.Join(newFiles, ", "))
		}
	case "type":
		x, y, ok, err := resolveElementCenter(ctx, conn, req)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("type 需要提供有效的 element 编号或 selector")
		}
		if err := conn.ClickPoint(ctx, x, y); err != nil {
			return nil, err
		}
		// 清空原有内容后再写入
		_ = conn.Eval(ctx, focusAndClearJS(req), nil)
		if req.Text != "" {
			if err := conn.InsertText(ctx, req.Text); err != nil {
				return nil, err
			}
		}
		time.Sleep(250 * time.Millisecond)
		msg = fmt.Sprintf("已输入 %d 个字符", len([]rune(req.Text)))
	case "select":
		valJSON, _ := json.Marshal(req.Text)
		js := fmt.Sprintf(`(function(){
  var el = %s;
  if(!el || (el.tagName||'').toLowerCase()!=='select') return false;
  var target = %s;
  for(var i=0;i<el.options.length;i++){
    var o=el.options[i];
    if((o.text||'').trim()===target || o.value===target || (o.text||'').indexOf(target)>=0){
      el.selectedIndex=i;
      el.dispatchEvent(new Event('change',{bubbles:true}));
      return true;
    }
  }
  return false;
})()`, elementLookupJS(req), string(valJSON))
		var matched bool
		if err := conn.Eval(ctx, js, &matched); err != nil {
			return nil, err
		}
		if !matched {
			return nil, fmt.Errorf("未在下拉框中找到选项 %q", req.Text)
		}
		time.Sleep(400 * time.Millisecond)
		msg = fmt.Sprintf("已选择选项 %q", req.Text)
	case "press_key":
		key := strings.TrimSpace(req.Key)
		if key == "" {
			return nil, errors.New("press_key 缺少 key 参数")
		}
		if req.ElementID > 0 || req.Selector != "" {
			if x, y, ok, err := resolveElementCenter(ctx, conn, req); err == nil && ok {
				_ = conn.ClickPoint(ctx, x, y)
			}
		}
		if err := conn.PressKey(ctx, key); err != nil {
			return nil, err
		}
		time.Sleep(500 * time.Millisecond)
		waitPageStable(ctx, conn, 6*time.Second)
		msg = "已按键 " + key
	default:
		return nil, fmt.Errorf("不支持的动作 %q（支持 click/type/select/press_key/scroll/wait/back/forward）", req.Action)
	}

	curURL, title := readPageMeta(ctx, conn)
	if curURL != "" && curURL != "about:blank" {
		if _, err := CheckURL(curURL, cfg.AllowedHosts); err != nil {
			_ = conn.Eval(ctx, "history.back()", nil)
			return nil, fmt.Errorf("交互后跳转到白名单外地址（%s），已自动回退: %w", curURL, err)
		}
	}

	m.mu.Lock()
	m.lastURL = curURL
	m.lastUsed = time.Now()
	m.mu.Unlock()
	return &ActResult{Message: msg, URL: curURL, Title: title}, nil
}

// Tabs 列出、切换或关闭标签页。
func (m *Manager) Tabs(ctx context.Context, cfg core.BrowserConfig, action, targetID string) (string, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return "", errors.New("浏览器自动化尚未启用")
	}
	m.mu.Lock()
	conn, err := m.ensureConnLocked(ctx, cfg)
	baseURL := m.cdpBaseURL
	curID := m.activeTarget
	m.mu.Unlock()
	if err != nil {
		return "", err
	}

	targets, err := DiscoverTargets(ctx, baseURL)
	if err != nil {
		return "", err
	}
	var pages []TargetInfo
	for _, t := range targets {
		if t.Type == "page" {
			pages = append(pages, t)
		}
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "list":
		if len(pages) == 0 {
			return "当前没有打开的页面标签。", nil
		}
		var b strings.Builder
		b.WriteString("当前标签页：\n")
		for i, p := range pages {
			mark := " "
			if p.ID == curID {
				mark = "*"
			}
			fmt.Fprintf(&b, "%s [%d] id=%s 标题=%q URL=%s\n", mark, i+1, p.ID, p.Title, p.URL)
		}
		return b.String(), nil
	case "switch":
		idx, _ := strconv.Atoi(strings.TrimSpace(targetID))
		var chosen *TargetInfo
		for i := range pages {
			if pages[i].ID == targetID || (idx > 0 && i+1 == idx) {
				chosen = &pages[i]
				break
			}
		}
		if chosen == nil || chosen.WebSocketDebuggerURL == "" {
			return "", fmt.Errorf("未找到目标标签页 %q", targetID)
		}
		if chosen.URL != "" && chosen.URL != "about:blank" {
			if _, err := CheckURL(chosen.URL, cfg.AllowedHosts); err != nil {
				return "", fmt.Errorf("目标标签页不在白名单内: %w", err)
			}
		}
		newConn, err := DialCDP(ctx, chosen.WebSocketDebuggerURL)
		if err != nil {
			return "", err
		}
		_ = newConn.Call(ctx, "Page.enable", nil, nil)
		_ = newConn.Call(ctx, "Runtime.enable", nil, nil)
		configureDownloadBehavior(ctx, newConn)
		// 与 ensureConnLocked 一样读实时快照，guard 回调不能抢 Manager 主锁。
		_ = newConn.InstallFetchGuard(ctx, m.guardSnapshot(), nil)

		m.mu.Lock()
		old := m.conn
		m.conn = newConn
		m.activeTarget = chosen.ID
		m.lastURL = chosen.URL
		m.lastUsed = time.Now()
		m.mu.Unlock()
		if old != nil && old != newConn {
			_ = old.Close()
		}
		return fmt.Sprintf("已切换到标签页 %q (%s)", chosen.Title, chosen.URL), nil
	case "close":
		if targetID == "" {
			targetID = curID
		}
		// 关闭自身 target 时 WebSocket 会先断开，Call 拿不到响应；
		// 统一走 HTTP /json/close，避免误报"CDP 连接已关闭"。
		if err := closeTargetHTTP(ctx, baseURL, targetID); err != nil {
			if cerr := conn.Call(ctx, "Target.closeTarget", map[string]interface{}{"targetId": targetID}, nil); cerr != nil {
				return "", fmt.Errorf("关闭标签页失败：%w；CDP 回退也失败：%v", err, cerr)
			}
		}
		return "已关闭标签页 " + targetID, nil
	default:
		return "", fmt.Errorf("不支持的 tabs 动作: %s（支持 list/switch/close）", action)
	}
}

// closeTargetHTTP 通过 /json/close 关闭 target，绕开"关闭自身连接导致 Call 无响应"。
func closeTargetHTTP(ctx context.Context, baseURL, targetID string) error {
	u := strings.TrimRight(baseURL, "/") + "/json/close/" + url.PathEscape(targetID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := localHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("CDP /json/close 返回 %s：%s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func elementRefJS(req ActRequest) string {
	if req.ElementID > 0 {
		return fmt.Sprintf("(window.__w7h_refs||{})[%d]", req.ElementID)
	}
	return "null"
}

func elementLookupJS(req ActRequest) string {
	if req.ElementID > 0 {
		return fmt.Sprintf("(window.__w7h_els||{})[%d]", req.ElementID)
	}
	if strings.TrimSpace(req.Selector) != "" {
		sel, _ := json.Marshal(req.Selector)
		return fmt.Sprintf("document.querySelector(%s)", string(sel))
	}
	return "null"
}

func focusAndClearJS(req ActRequest) string {
	return fmt.Sprintf(`(function(){
  var el=%s;
  if(!el)return;
  el.focus();
  if('value' in el){el.value='';el.dispatchEvent(new Event('input',{bubbles:true}));}
})()`, elementLookupJS(req))
}

func resolveElementCenter(ctx context.Context, conn *CDPConn, req ActRequest) (x, y float64, ok bool, err error) {
	if req.ElementID <= 0 && strings.TrimSpace(req.Selector) == "" {
		return 0, 0, false, nil
	}
	js := fmt.Sprintf(`(function(){
  var meta=%s;
  var el=(meta&&meta.el)||%s;
  if(!el)return {found:false};
  if(el.scrollIntoView)el.scrollIntoView({block:'center',inline:'center'});
  var r=el.getBoundingClientRect();
  var ox=(meta&&meta.offX)||0, oy=(meta&&meta.offY)||0;
  return {found:true,x:r.left+ox+r.width/2,y:r.top+oy+r.height/2};
})()`, elementRefJS(req), elementLookupJS(req))
	var res struct {
		Found bool    `json:"found"`
		X     float64 `json:"x"`
		Y     float64 `json:"y"`
	}
	if err := conn.Eval(ctx, js, &res); err != nil {
		return 0, 0, false, err
	}
	if !res.Found {
		return 0, 0, false, fmt.Errorf("页面上找不到指定控件（请先调用 browser_observe 刷新编号）")
	}
	return res.X, res.Y, true, nil
}

func waitPageStable(ctx context.Context, conn *CDPConn, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		var state string
		if err := conn.Eval(ctx, "document.readyState", &state); err == nil && state == "complete" {
			time.Sleep(350 * time.Millisecond)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func readPageMeta(ctx context.Context, conn *CDPConn) (curURL, title string) {
	var res struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if err := conn.Eval(ctx, "({url:location.href,title:document.title||''})", &res); err == nil {
		return res.URL, res.Title
	}
	return "", ""
}

func detectEngineLabel(cfg core.BrowserConfig) string {
	switch cfg.Engine {
	case "cdp_url":
		return "外部 CDP (" + cfg.CDPURL + ")"
	case "webview2":
		if _, err := ResolveWebView2Runtime(); err == nil {
			return "随包 WebView2 109"
		}
		return "WebView2 109（未找到运行时）"
	case "chrome":
		if p := resolveChromePath(cfg.ExecutablePath); p != "" {
			return "Chrome (" + filepath.Base(p) + ")"
		}
		return "Chrome（未找到）"
	case "edge":
		if p := resolveEdgePath(cfg.ExecutablePath); p != "" {
			return "Edge (" + filepath.Base(p) + ")"
		}
		return "Edge（未找到）"
	case "chromium109":
		// 显示解析到的绝对路径，方便 Win7 现场排查（SPEC-018）。
		if p, err := resolveChromium109Path(cfg.ExecutablePath); err == nil {
			return "Chromium 109 (" + p + ")"
		} else if errors.Is(err, ErrUnsupportedPlatform) {
			return "Chromium 109（仅 Windows 支持）"
		} else if errors.Is(err, chromium.ErrUnsupportedArch) {
			// ADR-008：386 进程不提供独立 Chromium，别让 UI 提示成"未安装"。
			return "Chromium 109（32 位不提供，请用随包 WebView2）"
		}
		return "Chromium 109（未找到，先运行 scripts\\fetch_chromium109.ps1）"
	default:
		if _, err := ResolveWebView2Runtime(); err == nil {
			return "自动 → 随包 WebView2 109"
		}
		if p := resolveChromePath(cfg.ExecutablePath); p != "" {
			return "自动 → Chrome"
		}
		if p := resolveEdgePath(cfg.ExecutablePath); p != "" {
			return "自动 → Edge"
		}
		return "未检测到可用浏览器引擎"
	}
}

// PreviewPage 打开白名单内网网页并做结构试抓（不消耗模型 Token），用于确认登录态与表格识别效果。
func (m *Manager) PreviewPage(ctx context.Context, cfg core.BrowserConfig, rawURL string) (*PreviewResult, error) {
	started := time.Now()
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先勾选“启用浏览器自动化”并保存配置")
	}
	if _, err := m.Open(ctx, cfg, rawURL); err != nil {
		m.mu.Lock()
		bh := m.lastBlockedHost
		m.mu.Unlock()
		if bh != "" {
			return &PreviewResult{URL: rawURL, BlockedHost: bh, DurationMS: time.Since(started).Milliseconds()}, err
		}
		return nil, err
	}
	obs, err := m.Observe(ctx, cfg, ObserveOptions{
		IncludeText:     false,
		IncludeTables:   true,
		IncludeElements: true,
		MaxChars:        8000,
	}, false)
	if err != nil {
		return nil, err
	}
	snap := obs.Snapshot
	if snap == nil {
		return nil, errors.New("未提取到页面快照")
	}
	totalRows := 0
	for _, tbl := range snap.Tables {
		totalRows += len(tbl.Rows)
	}
	var pagHints []string
	seenHint := map[string]bool{}
	for _, el := range snap.Elements {
		if el.IsPagination && el.Label != "" && !seenHint[el.Label] {
			seenHint[el.Label] = true
			pagHints = append(pagHints, el.Label)
			if len(pagHints) >= 8 {
				break
			}
		}
	}
	var md strings.Builder
	for idx, tbl := range snap.Tables {
		if idx >= 3 {
			fmt.Fprintf(&md, "\n…（共识别 %d 张表格，仅预览前 3 张）\n", len(snap.Tables))
			break
		}
		fmt.Fprintf(&md, "#### 表格 %d", idx+1)
		if tbl.Caption != "" {
			fmt.Fprintf(&md, "：%s", tbl.Caption)
		}
		if tbl.FramePath != "" {
			fmt.Fprintf(&md, " [iframe:%s]", tbl.FramePath)
		}
		md.WriteByte('\n')
		previewTbl := tbl
		if len(previewTbl.Rows) > 15 {
			previewTbl.Rows = previewTbl.Rows[:15]
		}
		md.WriteString(formatMarkdownTable(previewTbl))
		if len(tbl.Rows) > 15 {
			fmt.Fprintf(&md, "…（本表共 %d 行，仅预览前 15 行）\n", len(tbl.Rows))
		}
		md.WriteByte('\n')
	}
	return &PreviewResult{
		URL:             snap.URL,
		Title:           snap.Title,
		LoginDetected:   snap.LoginDetected,
		LoginReason:     snap.LoginReason,
		FramesCount:     snap.FramesCount,
		TablesCount:     len(snap.Tables),
		TotalRows:       totalRows,
		ElementsCount:   snap.TotalElements,
		PaginationHints: pagHints,
		MarkdownPreview: strings.TrimSpace(md.String()),
		DurationMS:      time.Since(started).Milliseconds(),
	}, nil
}

// ExportTablesCSV 将当前页面提取的表格导出为 UTF-8 BOM CSV（appendMode=true 时续写不重复表头）。
func (m *Manager) ExportTablesCSV(ctx context.Context, cfg core.BrowserConfig, outPath string, tableIndex int, appendMode bool) (int, []string, error) {
	obs, err := m.Observe(ctx, cfg, ObserveOptions{
		IncludeText:     false,
		IncludeTables:   true,
		IncludeElements: false,
		MaxChars:        1000,
	}, false)
	if err != nil {
		return 0, nil, err
	}
	if obs.Snapshot == nil || len(obs.Snapshot.Tables) == 0 {
		return 0, nil, errors.New("当前页面未识别到可导出的表格")
	}
	tables := obs.Snapshot.Tables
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

// DownloadItem 描述浏览器受控下载目录中的文件。
type DownloadItem struct {
	Name    string
	Size    int64
	ModTime time.Time
}

// ListDownloads 列出受控下载目录中的已完成文件（排除临时未完成文件）。
func (m *Manager) ListDownloads() ([]DownloadItem, error) {
	dir := DownloadsDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []DownloadItem
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		low := strings.ToLower(n)
		if strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".tmp") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		out = append(out, DownloadItem{Name: n, Size: info.Size(), ModTime: info.ModTime()})
	}
	return out, nil
}

// CopyDownloadTo 把受控下载目录中的指定文件复制到工作区目标路径。
func (m *Manager) CopyDownloadTo(fileName, destPath string) (int64, error) {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "" || base == "." || base == ".." {
		return 0, errors.New("下载文件名无效")
	}
	src := filepath.Join(DownloadsDir(), base)
	in, err := os.Open(src)
	if err != nil {
		return 0, fmt.Errorf("打开下载文件失败: %w", err)
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, cerr := io.Copy(out, in)
	if closeErr := out.Close(); closeErr != nil && cerr == nil {
		cerr = closeErr
	}
	return n, cerr
}

func extractHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func snapshotDownloadFiles() map[string]int64 {
	dir := DownloadsDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	m := make(map[string]int64, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			m[e.Name()] = info.Size()
		}
	}
	return m
}

func detectNewDownloads(before map[string]int64) []string {
	dir := DownloadsDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		low := strings.ToLower(n)
		if strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".tmp") {
			continue
		}
		if _, existed := before[n]; !existed {
			out = append(out, n)
		}
	}
	return out
}
