package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const (
	downloadMethodBrowser = "browser"
	downloadMethodPage    = "page"
	downloadChannelSize   = 64
)

var (
	downloadSettleInterval  = 35 * time.Millisecond
	downloadFinalizeTimeout = 30 * time.Second
	downloadFinalizePoll    = 15 * time.Millisecond
	downloadScopeSeq        uint64
	downloadDirSeq          uint64

	// errDownloadFinalizeRetry 表示本次落稳窗口内文件尚未完成，可延后重新尝试，
	// 不是可以缓存的最终校验失败。
	errDownloadFinalizeRetry = errors.New("下载最终文件尚未落稳")
)

type downloadScope struct {
	mu               sync.Mutex
	token            string
	browserContextID string
	method           string
	dir              string
}

type downloadSub struct {
	ch       chan core.DownloadEvent
	stop     chan struct{}
	stopOnce sync.Once
}

type downloadState struct {
	id              string
	targetID        string
	pageID          string
	frameID         string
	url             string
	fileName        string
	method          string
	dir             string
	phase           core.DownloadPhase
	state           string
	terminal        string
	received        int64
	total           int64
	filePathHint    string
	startedAt       time.Time
	completedAt     time.Time
	finalizeDone    chan struct{}
	finalizeRunning bool
	finalizeRetry   bool
	finalized       bool
	record          core.DownloadRecord
	finalErr        error
	finalizeAudit   bool
	terminalAudit   bool
	claimed         bool
	consumed        bool
}

type downloadSnapshot struct {
	id           string
	targetID     string
	pageID       string
	frameID      string
	url          string
	fileName     string
	method       string
	dir          string
	received     int64
	total        int64
	filePathHint string
	completedAt  time.Time
}

var _ core.DownloadPage = (*Page)(nil)

func newDownloadScope(e *Engine, browserContextID string) *downloadScope {
	token := ""
	if browserContextID != "" {
		token = "ctx-" + sanitizeArtifactSegment(browserContextID)
	} else {
		seq := atomic.AddUint64(&downloadScopeSeq, 1)
		token = fmt.Sprintf("default-%d-%d", os.Getpid(), seq)
	}
	return &downloadScope{token: token, browserContextID: browserContextID}
}

// defaultDownloadScope 返回持久默认 profile 的共享作用域。
//
// 默认 Context 没有 browserContextId，Browser.setDownloadBehavior 只能作用于
// 整个默认 profile；多个独立包装共享同一实际上下文，因此共享下载配置与目录
// 才能避免后配置覆盖前配置。Isolated Context 每个都有独立作用域。
func defaultDownloadScope(e *Engine) *downloadScope {
	if e == nil {
		return newDownloadScope(nil, "")
	}
	e.downloadDefaultOnce.Do(func() {
		e.downloadDefault = newDownloadScope(e, "")
	})
	return e.downloadDefault
}

func (p *Page) getDownloadScope() *downloadScope {
	if p == nil {
		return nil
	}
	return p.downloadScope.Load()
}

func (p *Page) setDownloadScope(scope *downloadScope) {
	if p == nil || scope == nil {
		return
	}
	p.downloadScope.Store(scope)
}

func (p *Page) downloadBrowserContextID() string {
	if scope := p.getDownloadScope(); scope != nil {
		return scope.browserContextID
	}
	return ""
}

func (p *Page) downloadConfiguration() (method, dir string) {
	scope := p.getDownloadScope()
	if scope == nil {
		return "", ""
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	return scope.method, scope.dir
}

// ConfigureDownload 在触发下载前配置当前 Context 的受控目录。
//
// Browser.setDownloadBehavior 优先，失败时回退 Page.setDownloadBehavior；两者都
// 不可用时返回结构化 unsupported_capability，并在能力确认前不写目录。
func (p *Page) ConfigureDownload(ctx context.Context, opt core.DownloadOptions) error {
	start := time.Now()
	if p == nil {
		return core.NewPathNotAllowed(string(core.LocalFileDownload), "浏览器页面未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := p.checkOpen("download"); err != nil {
		p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
		return err
	}
	if err := ctx.Err(); err != nil {
		err = core.NewCanceled("download", opt.FrameID, err)
		p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
		return err
	}
	if p.engine == nil {
		err := core.NewPathNotAllowed(string(core.LocalFileDownload), "浏览器引擎未初始化")
		p.auditDownload(start, opt.FrameID, core.AuditResultDenied, err)
		return err
	}
	e := p.engine
	e.downloadPolicyMu.Lock()
	defer e.downloadPolicyMu.Unlock()
	if e.localFilesReadOnly() {
		return p.readOnlyDownloadErrorLocked(start, opt.FrameID)
	}
	scope := p.getDownloadScope()
	if scope == nil {
		scope = defaultDownloadScope(e)
		p.setDownloadScope(scope)
	}

	policy := e.localPathPolicy()
	roots := policy.Roots()
	rawDir := strings.TrimSpace(opt.Directory)
	if rawDir == "" {
		if len(roots) == 0 {
			err := core.NewPathNotAllowed(string(core.LocalFileDownload), "未配置可用的本地白名单目录")
			p.auditDownload(start, opt.FrameID, core.AuditResultDenied, err)
			return err
		}
		rawDir = filepath.Join(roots[0], "contexts", scope.token)
	}
	dir, err := p.localPathDecision(core.LocalFileDownload, core.LocalFileWrite, rawDir)
	if err != nil {
		p.auditDownload(start, opt.FrameID, core.AuditResultDenied, err)
		return err
	}
	if info, statErr := os.Lstat(dir); statErr == nil && !info.IsDir() {
		err := core.NewPathNotAllowed(string(core.LocalFileDownload), "下载目标路径已存在且不是目录")
		p.auditDownload(start, opt.FrameID, core.AuditResultDenied, err)
		return err
	} else if statErr != nil && !os.IsNotExist(statErr) {
		err := core.NewPathNotAllowed(string(core.LocalFileDownload), "下载目标路径无法访问")
		p.auditDownload(start, opt.FrameID, core.AuditResultDenied, err)
		return err
	}

	browserParams := map[string]interface{}{
		"behavior":      "allowAndName",
		"downloadPath":  dir,
		"eventsEnabled": true,
	}
	if scope.browserContextID != "" {
		browserParams["browserContextId"] = scope.browserContextID
	}
	browserErr := p.conn.Call(ctx, "Browser.setDownloadBehavior", browserParams, nil)
	if e.localFilesReadOnly() {
		return p.readOnlyDownloadErrorLocked(start, opt.FrameID)
	}
	method := downloadMethodBrowser
	targetDir := dir
	var pageErr error
	if browserErr != nil {
		if cerr := ctx.Err(); cerr != nil {
			err = core.NewCanceled("download", opt.FrameID, cerr)
			p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
			return err
		}
		pageDir := ""
		p.downloadMu.Lock()
		if p.fallbackDir != "" && sameLocalPath(p.fallbackRoot, dir) {
			pageDir = p.fallbackDir
		}
		p.downloadMu.Unlock()
		if pageDir == "" {
			pageDir, err = p.nextFallbackDirectory(dir)
			if err != nil {
				p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
				return err
			}
		}
		pageErr = p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
			"behavior":     "allow",
			"downloadPath": pageDir,
		}, nil)
		if e.localFilesReadOnly() {
			return p.readOnlyDownloadErrorLocked(start, opt.FrameID)
		}
		if pageErr != nil {
			if cerr := ctx.Err(); cerr != nil {
				err = core.NewCanceled("download", opt.FrameID, cerr)
				p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
				return err
			}
			pe := core.NewUnsupported("download", "受控下载（Browser.setDownloadBehavior 与 Page.setDownloadBehavior 均不可用）")
			pe.Cause = errors.New("Browser.setDownloadBehavior: " + sanitizeDownloadError(browserErr) + "；Page.setDownloadBehavior: " + sanitizeDownloadError(pageErr))
			p.auditDownload(start, opt.FrameID, core.AuditResultFailed, pe)
			return pe
		}
		method = downloadMethodPage
		targetDir = pageDir
	}

	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		p.rollbackFailedConfigureLocked(method == downloadMethodPage)
		err = fmt.Errorf("创建受控下载目录失败: %w", err)
		p.auditDownload(start, opt.FrameID, core.AuditResultFailed, err)
		return err
	}
	canonical, recheckErr := policy.resolve(string(core.LocalFileDownload), targetDir)
	if recheckErr != nil || !sameLocalPath(canonical, targetDir) ||
		(method == downloadMethodPage && !pathWithinRoot(canonical, dir)) {
		if recheckErr == nil {
			recheckErr = core.NewPathNotAllowed(string(core.LocalFileDownload), "下载目录在配置前后发生变化")
		}
		p.rollbackFailedConfigureLocked(method == downloadMethodPage)
		p.auditDownload(start, opt.FrameID, core.AuditResultFailed, recheckErr)
		return recheckErr
	}
	if e.localFilesReadOnly() {
		return p.readOnlyDownloadErrorLocked(start, opt.FrameID)
	}

	scope.mu.Lock()
	scope.method = method
	scope.dir = dir
	scope.mu.Unlock()

	p.downloadMu.Lock()
	if method == downloadMethodPage {
		p.fallbackRoot = dir
		p.fallbackDir = targetDir
		p.fallbackGen = 0
	} else {
		p.fallbackRoot = ""
		p.fallbackDir = ""
		p.fallbackGen = 0
	}
	p.downloadMu.Unlock()

	if method == downloadMethodPage {
		for _, other := range e.Pages() {
			if other == nil || other == p || other.getDownloadScope() != scope || other.isClosed() {
				continue
			}
			other.downloadMu.Lock()
			already := sameLocalPath(other.fallbackRoot, dir) && other.fallbackDir != ""
			other.downloadMu.Unlock()
			if already {
				continue
			}
			if serr := other.configurePageFallback(ctx, dir); serr != nil {
				logf("browser: page %s 应用 Context 下载回退目录失败: %v", other.ID(), serr)
			}
		}
	}
	if e.localFilesReadOnly() {
		return p.readOnlyDownloadErrorLocked(start, opt.FrameID)
	}

	p.auditDownload(start, opt.FrameID, core.AuditResultAllowed, nil)
	return nil
}

func (p *Page) applyInheritedDownloadConfig() {
	if p == nil || p.engine == nil || p.conn == nil || p.getDownloadScope() == nil {
		return
	}
	e := p.engine
	e.downloadPolicyMu.Lock()
	defer e.downloadPolicyMu.Unlock()
	if e.localFilesReadOnly() {
		return
	}
	method, dir := p.downloadConfiguration()
	if method != downloadMethodPage || dir == "" {
		return
	}
	p.downloadMu.Lock()
	already := sameLocalPath(p.fallbackRoot, dir) && p.fallbackDir != ""
	p.downloadMu.Unlock()
	if already {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.configurePageFallback(ctx, dir); err != nil {
		logf("browser: page %s 继承 Context 下载配置失败: %v", p.ID(), err)
	}
}

// reconcileDownloadScopeAfterStart 补发 discovery 抢注页面被 runner Context
// 接管后应生效的下载配置：p.start 可能已用默认作用域完成初始化。
func (p *Page) reconcileDownloadScopeAfterStart() {
	if p == nil {
		return
	}
	p.applyInheritedDownloadConfig()
	if p.engine != nil && p.engine.localFilesReadOnly() {
		p.enforceReadOnlyDownloadGuard()
	}
}

// nextFallbackDirectory 分配一个新的不存在的回退子目录，避免 Page 旧 API 的
// allow 行为覆盖用户已有同名文件。此时只分配路径，不创建目录；能力确认成功后
// 才 MkdirAll，满足“两项能力都不可用时不写目录”。
func (p *Page) nextFallbackDirectory(rootDir string) (string, error) {
	policy := p.engine.localPathPolicy()
	for i := 0; i < 1024; i++ {
		seq := atomic.AddUint64(&downloadDirSeq, 1)
		name := fmt.Sprintf("%s-%d-%d", sanitizeArtifactSegment(p.target.ID), os.Getpid(), seq)
		candidate := filepath.Join(rootDir, "fallback", name)
		canonical, err := policy.resolve(string(core.LocalFileDownload), candidate)
		if err != nil {
			return "", err
		}
		if !pathWithinRoot(canonical, rootDir) {
			return "", core.NewPathNotAllowed(string(core.LocalFileDownload), "回退下载目录超出 Context 隔离目录")
		}
		if _, err := os.Lstat(canonical); os.IsNotExist(err) {
			return canonical, nil
		}
	}
	return "", fmt.Errorf("无法分配回退下载目录")
}

func (p *Page) validateFallbackDirectory(rootDir, dir string) error {
	rechecked, err := p.engine.localPathPolicy().resolve(string(core.LocalFileDownload), dir)
	if err != nil || !sameLocalPath(rechecked, dir) || !pathWithinRoot(rechecked, rootDir) {
		if err == nil {
			err = core.NewPathNotAllowed(string(core.LocalFileDownload), "回退下载目录在创建前后发生变化")
		}
		return err
	}
	info, err := os.Lstat(rechecked)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return core.NewPathNotAllowed(string(core.LocalFileDownload), "回退下载目录不是受控普通目录")
	}
	return nil
}

func (p *Page) restorePageDownloadBehavior(prevDir string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if prevDir != "" && (p.engine == nil || !p.engine.localFilesReadOnly()) {
		if err := p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
			"behavior":     "allow",
			"downloadPath": prevDir,
		}, nil); err == nil {
			return
		}
	}
	_ = p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{"behavior": "deny"}, nil)
}

func (p *Page) configurePageFallback(ctx context.Context, rootDir string) error {
	canonical, err := p.nextFallbackDirectory(rootDir)
	if err != nil {
		return err
	}
	p.downloadMu.Lock()
	prevDir := p.fallbackDir
	p.downloadMu.Unlock()
	if err := p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
		"behavior":     "allow",
		"downloadPath": canonical,
	}, nil); err != nil {
		return err
	}
	if err := os.MkdirAll(canonical, 0o700); err != nil {
		p.restorePageDownloadBehavior(prevDir)
		return fmt.Errorf("创建回退下载目录失败: %w", err)
	}
	if err := p.validateFallbackDirectory(rootDir, canonical); err != nil {
		p.restorePageDownloadBehavior(prevDir)
		return err
	}
	p.downloadMu.Lock()
	p.fallbackRoot = rootDir
	p.fallbackDir = canonical
	p.downloadMu.Unlock()
	return nil
}

func (p *Page) rotateFallbackDownloadDir() {
	if p == nil || p.engine == nil || p.conn == nil {
		return
	}
	e := p.engine
	e.downloadPolicyMu.Lock()
	defer e.downloadPolicyMu.Unlock()
	if e.localFilesReadOnly() {
		return
	}
	p.downloadMu.Lock()
	root := p.fallbackRoot
	prevDir := p.fallbackDir
	p.downloadMu.Unlock()
	if root == "" {
		return
	}
	next, err := p.nextFallbackDirectory(root)
	if err != nil {
		logf("browser: page %s 分配下一次下载隔离目录失败: %v", p.ID(), err)
		return
	}
	if err := os.MkdirAll(next, 0o700); err != nil {
		logf("browser: page %s 创建下一次下载隔离目录失败: %v", p.ID(), err)
		return
	}
	if err := p.validateFallbackDirectory(root, next); err != nil {
		_ = os.Remove(next)
		logf("browser: page %s 校验下一次下载隔离目录失败: %v", p.ID(), err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
		"behavior":     "allow",
		"downloadPath": next,
	}, nil); err != nil {
		_ = os.Remove(next)
		logf("browser: page %s 切换下一次下载目录失败: %v", p.ID(), err)
		return
	}
	if e.localFilesReadOnly() {
		e.reconcileDownloadGuardLocked()
		return
	}
	if err := p.validateFallbackDirectory(root, next); err != nil {
		p.restorePageDownloadBehavior(prevDir)
		logf("browser: page %s 提交前复核下载隔离目录失败: %v", p.ID(), err)
		return
	}
	p.downloadMu.Lock()
	if sameLocalPath(p.fallbackRoot, root) {
		p.fallbackDir = next
	}
	p.downloadMu.Unlock()
}

func (p *Page) enforceReadOnlyDownloadGuard() {
	if p == nil || p.conn == nil || p.engine == nil {
		return
	}
	e := p.engine
	e.downloadPolicyMu.Lock()
	defer e.downloadPolicyMu.Unlock()
	if !e.localFilesReadOnly() {
		return
	}
	p.enforceReadOnlyDownloadGuardLocked()
	e.downloadGuardReadOnly = true
}

func (p *Page) enforceReadOnlyDownloadGuardLocked() {
	if p == nil || p.conn == nil || p.engine == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	params := map[string]interface{}{"behavior": "deny"}
	if id := p.downloadBrowserContextID(); id != "" {
		params["browserContextId"] = id
	}
	if err := p.conn.Call(ctx, "Browser.setDownloadBehavior", params, nil); err == nil {
		return
	}
	_ = p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{"behavior": "deny"}, nil)
}

func (p *Page) rollbackFailedConfigureLocked(attemptedPage bool) {
	if attemptedPage {
		prevMethod, _ := p.downloadConfiguration()
		if prevMethod != downloadMethodPage {
			// 本次 Page.setDownloadBehavior(allow) 已覆盖旧状态，先将 Page 域恢复默认，
			// 再按旧 Browser/Page 配置恢复，避免失败的临时目录继续生效。
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{"behavior": "default"}, nil)
			cancel()
		}
	}
	p.restoreDownloadBehaviorFromStateLocked()
}
func (p *Page) restoreDownloadBehaviorFromStateLocked() {
	if p == nil || p.conn == nil || p.engine == nil {
		return
	}
	method, dir := p.downloadConfiguration()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	switch method {
	case downloadMethodBrowser:
		if dir == "" {
			return
		}
		params := map[string]interface{}{
			"behavior":      "allowAndName",
			"downloadPath":  dir,
			"eventsEnabled": true,
		}
		if id := p.downloadBrowserContextID(); id != "" {
			params["browserContextId"] = id
		}
		if err := p.conn.Call(ctx, "Browser.setDownloadBehavior", params, nil); err != nil {
			logf("browser: page %s 恢复 Browser 下载行为失败: %v", p.ID(), err)
		}
	case downloadMethodPage:
		p.downloadMu.Lock()
		fallbackDir := p.fallbackDir
		p.downloadMu.Unlock()
		if fallbackDir == "" && dir != "" {
			if err := p.configurePageFallback(ctx, dir); err != nil {
				logf("browser: page %s 恢复 Page 下载目录失败: %v", p.ID(), err)
			}
			return
		}
		if fallbackDir != "" {
			if err := p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{
				"behavior":     "allow",
				"downloadPath": fallbackDir,
			}, nil); err != nil {
				logf("browser: page %s 恢复 Page 下载行为失败: %v", p.ID(), err)
			}
		}
	default:
		params := map[string]interface{}{"behavior": "default"}
		if id := p.downloadBrowserContextID(); id != "" {
			params["browserContextId"] = id
		}
		if err := p.conn.Call(ctx, "Browser.setDownloadBehavior", params, nil); err != nil {
			_ = p.conn.Call(ctx, "Page.setDownloadBehavior", map[string]interface{}{"behavior": "default"}, nil)
		}
	}
}

func (p *Page) restoreInteractiveDownloadGuardLocked() {
	p.restoreDownloadBehaviorFromStateLocked()
}

func (p *Page) readOnlyDownloadErrorLocked(start time.Time, frameID string) error {
	err := core.NewReadOnly(string(core.LocalFileDownload), "download")
	if p.engine != nil {
		p.engine.reconcileDownloadGuardLocked()
	}
	p.auditDownload(start, frameID, core.AuditResultDenied, err)
	return err
}

func (p *Page) cancelDeniedDownload(guid string) {
	if p == nil || p.conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	params := map[string]interface{}{"guid": guid}
	if id := p.downloadBrowserContextID(); id != "" {
		params["browserContextId"] = id
	}
	_ = p.conn.Call(ctx, "Browser.cancelDownload", params, nil)
}
func (p *Page) handleDownloadEvent(method string, raw json.RawMessage) {
	if p == nil {
		return
	}
	if strings.HasSuffix(method, ".downloadWillBegin") {
		var ev struct {
			FrameID           string `json:"frameId"`
			GUID              string `json:"guid"`
			URL               string `json:"url"`
			SuggestedFilename string `json:"suggestedFilename"`
		}
		if json.Unmarshal(raw, &ev) != nil || !isSafeDownloadID(strings.TrimSpace(ev.GUID)) {
			return
		}
		p.onDownloadWillBegin(ev.FrameID, strings.TrimSpace(ev.GUID), ev.URL, ev.SuggestedFilename)
		return
	}
	if strings.HasSuffix(method, ".downloadProgress") {
		var ev struct {
			GUID          string `json:"guid"`
			TotalBytes    int64  `json:"totalBytes"`
			ReceivedBytes int64  `json:"receivedBytes"`
			State         string `json:"state"`
			FilePath      string `json:"filePath"`
		}
		if json.Unmarshal(raw, &ev) != nil || !isSafeDownloadID(strings.TrimSpace(ev.GUID)) {
			return
		}
		p.onDownloadProgress(strings.TrimSpace(ev.GUID), ev.TotalBytes, ev.ReceivedBytes, ev.State, ev.FilePath)
	}
}

func (p *Page) onDownloadWillBegin(frameID, guid, rawURL, suggestedName string) {
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	resolvedFrame = safeAuditID(resolvedFrame)
	if p.engine != nil && p.engine.localFilesReadOnly() {
		p.downloadMu.Lock()
		if p.deniedDownloads == nil {
			p.deniedDownloads = map[string]struct{}{}
		}
		_, seen := p.deniedDownloads[guid]
		if !seen {
			p.deniedDownloads[guid] = struct{}{}
		}
		p.downloadMu.Unlock()
		if !seen {
			err := core.NewReadOnly(string(core.LocalFileDownload), "download")
			p.auditDownload(time.Now(), resolvedFrame, core.AuditResultDenied, err)
			p.cancelDeniedDownload(guid)
		}
		return
	}
	method, scopeDir := p.downloadConfiguration()
	if method == "" {
		return
	}
	dir := scopeDir
	if method == downloadMethodPage {
		p.downloadMu.Lock()
		if p.fallbackDir != "" {
			dir = p.fallbackDir
		}
		p.downloadMu.Unlock()
	}
	fileName := safeDownloadFileName(suggestedName)
	safeURL := sanitizeDownloadURL(rawURL)

	p.downloadMu.Lock()
	if _, exists := p.downloadStates[guid]; exists {
		p.downloadMu.Unlock()
		return
	}
	st := &downloadState{
		id:           guid,
		targetID:     targetID,
		pageID:       pageID,
		frameID:      resolvedFrame,
		url:          safeURL,
		fileName:     fileName,
		method:       method,
		dir:          dir,
		phase:        core.DownloadPhaseWillBegin,
		state:        "inProgress",
		startedAt:    time.Now(),
		finalizeDone: make(chan struct{}),
	}
	p.downloadStates[guid] = st
	p.downloadOrder = append(p.downloadOrder, guid)
	p.emitDownloadLocked(core.DownloadEvent{
		ID:         st.id,
		Phase:      core.DownloadPhaseWillBegin,
		State:      st.state,
		TargetID:   st.targetID,
		PageID:     st.pageID,
		FrameID:    st.frameID,
		URL:        st.url,
		FileName:   st.fileName,
		TotalBytes: 0,
	})
	p.signalDownloadLocked()
	p.downloadMu.Unlock()
	p.touch()

	if method == downloadMethodPage {
		p.rotateFallbackDownloadDir()
	}
}

func (p *Page) onDownloadProgress(guid string, total, received int64, state, filePath string) {
	p.downloadMu.Lock()
	st := p.downloadStates[guid]
	if st == nil || st.phase == core.DownloadPhaseCompleted {
		p.downloadMu.Unlock()
		return
	}
	if total < 0 {
		total = 0
	}
	if received < 0 {
		received = 0
	}
	if received < st.received {
		received = st.received
	}
	if total > 0 {
		st.total = total
	}
	if filePath != "" {
		st.filePathHint = filePath
	}
	rawState := strings.ToLower(strings.TrimSpace(state))
	if rawState == "" {
		rawState = "inprogress"
	}

	switch rawState {
	case "completed", "canceled":
		state = rawState
		st.phase = core.DownloadPhaseCompleted
		st.terminal = state
		st.state = state
		st.received = received
		st.completedAt = time.Now()
		if state == "completed" {
			st.finalizeRunning = true
		}
		ev := core.DownloadEvent{
			ID:            st.id,
			Phase:         core.DownloadPhaseCompleted,
			State:         state,
			TargetID:      st.targetID,
			PageID:        st.pageID,
			FrameID:       st.frameID,
			URL:           st.url,
			FileName:      st.fileName,
			ReceivedBytes: st.received,
			TotalBytes:    st.total,
		}
		if state == "canceled" {
			ev.ErrorCode = core.CodeDownloadFailed
		}
		p.emitDownloadLocked(ev)
		p.signalDownloadLocked()
		p.downloadMu.Unlock()
		if state == "canceled" {
			err := core.NewDownloadFailed("download", st.fileName, "浏览器取消了下载")
			p.auditDownload(st.startedAt, st.frameID, core.AuditResultFailed, err)
			p.downloadMu.Lock()
			st.terminalAudit = true
			close(st.finalizeDone)
			p.signalDownloadLocked()
			p.downloadMu.Unlock()
		} else if state == "completed" {
			go p.finalizeDownload(st, downloadFinalizeTimeout)
		}
		p.touch()
		return
	case "inprogress":
		state = "inProgress"
	default:
		// 未知状态不推进阶段，避免把浏览器新增的中间态误判为完成。
		p.downloadMu.Unlock()
		return
	}

	if st.phase == core.DownloadPhaseProgress && received == st.received && total == st.total && state == st.state {
		p.downloadMu.Unlock()
		return
	}
	if total == 0 {
		total = st.total
	}
	if st.phase.Rank() > core.DownloadPhaseProgress.Rank() {
		p.downloadMu.Unlock()
		return
	}
	st.phase = core.DownloadPhaseProgress
	st.state = state
	st.received = received
	if total > 0 {
		st.total = total
	}
	ev := core.DownloadEvent{
		ID:            st.id,
		Phase:         core.DownloadPhaseProgress,
		State:         st.state,
		TargetID:      st.targetID,
		PageID:        st.pageID,
		FrameID:       st.frameID,
		URL:           st.url,
		FileName:      st.fileName,
		ReceivedBytes: st.received,
		TotalBytes:    st.total,
	}
	p.emitDownloadLocked(ev)
	p.signalDownloadLocked()
	p.downloadMu.Unlock()
	p.touch()
}

func (p *Page) emitDownloadLocked(ev core.DownloadEvent) {
	for _, sub := range p.downloadSubs {
		select {
		case sub.ch <- ev:
		default:
			atomic.AddInt64(&p.droppedDownloadEvents, 1)
		}
	}
}

func (p *Page) signalDownloadLocked() {
	if p.downloadNotify == nil {
		p.downloadNotify = make(chan struct{})
		return
	}
	// 关闭旧通道广播给全部等待者，再换新通道；调用方必须持有 downloadMu。
	close(p.downloadNotify)
	p.downloadNotify = make(chan struct{})
}

// OnDownload 订阅下载阶段事件。回调在独立 goroutine 中按事件顺序执行，慢消费者
// 只会丢自己的事件，不会阻塞 CDP 事件处理与下载状态机。
func (p *Page) OnDownload(fn core.DownloadEventHandler) (unsubscribe func()) {
	if p == nil || fn == nil {
		return func() {}
	}
	sub := &downloadSub{ch: make(chan core.DownloadEvent, downloadChannelSize), stop: make(chan struct{})}
	p.downloadMu.Lock()
	p.downloadSubs = append(p.downloadSubs, sub)
	p.downloadMu.Unlock()
	go func() {
		for {
			select {
			case <-p.done:
				return
			case <-sub.stop:
				return
			case ev := <-sub.ch:
				select {
				case <-p.done:
					return
				case <-sub.stop:
					return
				default:
				}
				safeInvokeDownload(fn, ev)
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			sub.stopOnce.Do(func() { close(sub.stop) })
			p.downloadMu.Lock()
			for i, cur := range p.downloadSubs {
				if cur == sub {
					p.downloadSubs = append(p.downloadSubs[:i], p.downloadSubs[i+1:]...)
					break
				}
			}
			p.downloadMu.Unlock()
		})
	}
}

func safeInvokeDownload(fn core.DownloadEventHandler, ev core.DownloadEvent) {
	defer func() {
		if r := recover(); r != nil {
			logf("browser: 下载事件回调 panic（已忽略）：%v", r)
		}
	}()
	fn(ev)
}

// DroppedDownloadEvents 返回慢消费者队列溢出的下载事件数量。
func (p *Page) DroppedDownloadEvents() int64 {
	return atomic.LoadInt64(&p.droppedDownloadEvents)
}

// Downloads 返回当前页面已完成且通过校验的下载记录副本。
func (p *Page) Downloads() []core.DownloadRecord {
	if p == nil {
		return nil
	}
	p.downloadMu.Lock()
	defer p.downloadMu.Unlock()
	out := make([]core.DownloadRecord, len(p.completedDownloads))
	copy(out, p.completedDownloads)
	return out
}

// WaitForDownload 等待匹配的下载完成、最终文件落稳并完成真实文件校验。
func (p *Page) WaitForDownload(ctx context.Context, opt core.DownloadWaitOptions) (core.DownloadRecord, error) {
	start := time.Now()
	if p == nil {
		return core.DownloadRecord{}, core.NewClosed("wait_for_download", "页面")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		err = core.NewCanceled("wait_for_download", opt.FileName, err)
		p.auditDownload(start, "", core.AuditResultFailed, err)
		return core.DownloadRecord{}, err
	}
	if err := p.checkOpen("wait_for_download"); err != nil {
		p.auditDownload(start, "", core.AuditResultFailed, err)
		return core.DownloadRecord{}, err
	}
	if opt.Size < 0 {
		err := core.NewValidationFailed("wait_for_download", opt.FileName, "期望字节数不能为负数")
		p.auditDownload(start, "", core.AuditResultFailed, err)
		return core.DownloadRecord{}, err
	}
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Navigation
	}
	if timeout <= 0 {
		timeout = core.DefaultTimeouts().Navigation
	}
	deadline := start.Add(timeout)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	wantName := ""
	if strings.TrimSpace(opt.FileName) != "" {
		wantName = safeDownloadFileName(opt.FileName)
	}

	for {
		var candidate *downloadState
		var candidateFrame string
		var mismatched *downloadState
		var mismatchFrame string
		pending := false

		p.downloadMu.Lock()
		notify := p.downloadNotify
		if notify == nil {
			notify = make(chan struct{})
			p.downloadNotify = notify
		}
		for _, id := range p.downloadOrder {
			st := p.downloadStates[id]
			if st == nil || st.consumed {
				continue
			}
			if wantName != "" && !strings.EqualFold(st.fileName, wantName) {
				continue
			}
			if st.claimed {
				pending = true
				continue
			}
			if st.phase != core.DownloadPhaseCompleted {
				pending = true
				continue
			}
			if st.terminal == "completed" && st.finalized && opt.Size > 0 && st.record.Size != opt.Size {
				if mismatched == nil {
					mismatched = st
					mismatchFrame = st.frameID
				}
				continue
			}
			st.claimed = true
			candidate = st
			candidateFrame = st.frameID
			break
		}
		if candidate == nil && mismatched != nil && !pending {
			recSize := mismatched.record.Size
			name := mismatched.fileName
			p.downloadMu.Unlock()
			err := core.NewValidationFailed("wait_for_download", name,
				fmt.Sprintf("期望字节数 %d，实际 %d", opt.Size, recSize))
			p.auditDownload(start, mismatchFrame, core.AuditResultFailed, err)
			return core.DownloadRecord{}, err
		}
		p.downloadMu.Unlock()

		if candidate == nil {
			select {
			case <-notify:
				continue
			case <-ctx.Done():
				_, _, frame := p.auditTarget("")
				err := core.NewCanceled("wait_for_download", wantName, ctx.Err())
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-timer.C:
				_, _, frame := p.auditTarget("")
				err := core.NewTimeout("wait_for_download", wantName, time.Since(start), timeout)
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-p.done:
				_, _, frame := p.auditTarget("")
				err := core.NewClosed("wait_for_download", "页面")
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			}
		}

		if candidate.terminal == "canceled" {
			select {
			case <-candidate.finalizeDone:
			case <-ctx.Done():
				p.releaseDownloadClaim(candidate)
				err := core.NewCanceled("wait_for_download", candidate.fileName, ctx.Err())
				p.auditDownload(start, candidateFrame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-timer.C:
				p.releaseDownloadClaim(candidate)
				_, _, frame := p.auditTarget(candidateFrame)
				err := core.NewTimeout("wait_for_download", candidate.fileName, time.Since(start), timeout)
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-p.done:
				p.releaseDownloadClaim(candidate)
				_, _, frame := p.auditTarget(candidateFrame)
				err := core.NewClosed("wait_for_download", "页面")
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			}
			err := core.NewDownloadFailed("wait_for_download", candidate.fileName, "浏览器取消了下载")
			p.downloadMu.Lock()
			audited := candidate.terminalAudit
			candidate.consumed = true
			p.downloadMu.Unlock()
			if !audited {
				p.auditDownload(start, candidateFrame, core.AuditResultFailed, err)
			}
			p.releaseDownloadClaim(candidate)
			return core.DownloadRecord{}, err
		}

		var rec core.DownloadRecord
		for {
			if err := ctx.Err(); err != nil {
				p.releaseDownloadClaim(candidate)
				err = core.NewCanceled("wait_for_download", candidate.fileName, err)
				p.auditDownload(start, candidateFrame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			}
			if time.Since(start) >= timeout {
				p.releaseDownloadClaim(candidate)
				_, _, frame := p.auditTarget(candidateFrame)
				err := core.NewTimeout("wait_for_download", candidate.fileName, time.Since(start), timeout)
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			}

			p.downloadMu.Lock()
			if candidate.finalized {
				rec = candidate.record
				p.downloadMu.Unlock()
				break
			}
			if candidate.finalErr != nil {
				finalErr := candidate.finalErr
				audited := candidate.finalizeAudit
				candidate.consumed = true
				p.downloadMu.Unlock()
				if !audited && !core.IsCode(finalErr, core.CodeDetached) {
					p.auditDownload(start, candidateFrame, core.AuditResultFailed, finalErr)
				}
				p.releaseDownloadClaim(candidate)
				return core.DownloadRecord{}, finalErr
			}
			if !candidate.finalizeRunning {
				remaining := time.Until(deadline)
				if remaining <= 0 {
					p.downloadMu.Unlock()
					p.releaseDownloadClaim(candidate)
					_, _, frame := p.auditTarget(candidateFrame)
					err := core.NewTimeout("wait_for_download", candidate.fileName, time.Since(start), timeout)
					p.auditDownload(start, frame, core.AuditResultFailed, err)
					return core.DownloadRecord{}, err
				}
				candidate.finalizeRetry = false
				candidate.finalizeDone = make(chan struct{})
				candidate.finalizeRunning = true
				attemptTimeout := downloadFinalizeTimeout
				if remaining < attemptTimeout {
					attemptTimeout = remaining
				}
				go p.finalizeDownload(candidate, attemptTimeout)
			}
			done := candidate.finalizeDone
			p.downloadMu.Unlock()

			select {
			case <-done:
				continue
			case <-ctx.Done():
				p.releaseDownloadClaim(candidate)
				err := core.NewCanceled("wait_for_download", candidate.fileName, ctx.Err())
				p.auditDownload(start, candidateFrame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-timer.C:
				p.releaseDownloadClaim(candidate)
				_, _, frame := p.auditTarget(candidateFrame)
				err := core.NewTimeout("wait_for_download", candidate.fileName, time.Since(start), timeout)
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			case <-p.done:
				p.releaseDownloadClaim(candidate)
				_, _, frame := p.auditTarget(candidateFrame)
				err := core.NewClosed("wait_for_download", "页面")
				p.auditDownload(start, frame, core.AuditResultFailed, err)
				return core.DownloadRecord{}, err
			}
		}

		if opt.Size > 0 && rec.Size != opt.Size {
			p.downloadMu.Lock()
			hasOther := false
			for _, id := range p.downloadOrder {
				other := p.downloadStates[id]
				if other == nil || other == candidate || other.consumed {
					continue
				}
				if wantName != "" && !strings.EqualFold(other.fileName, wantName) {
					continue
				}
				if other.claimed || other.phase != core.DownloadPhaseCompleted {
					hasOther = true
					continue
				}
				if other.terminal == "canceled" {
					hasOther = true
					continue
				}
				if other.terminal == "completed" && other.finalErr == nil &&
					(!other.finalized || other.record.Size == opt.Size) {
					hasOther = true
				}
			}
			p.downloadMu.Unlock()
			p.releaseDownloadClaim(candidate)
			if hasOther {
				continue
			}
			err := core.NewValidationFailed("wait_for_download", candidate.fileName,
				fmt.Sprintf("期望字节数 %d，实际 %d", opt.Size, rec.Size))
			p.auditDownload(start, candidateFrame, core.AuditResultFailed, err)
			return core.DownloadRecord{}, err
		}

		p.downloadMu.Lock()
		candidate.consumed = true
		p.downloadMu.Unlock()
		p.releaseDownloadClaim(candidate)
		return rec, nil
	}
}

func (p *Page) releaseDownloadClaim(st *downloadState) {
	if p == nil || st == nil {
		return
	}
	p.downloadMu.Lock()
	st.claimed = false
	p.signalDownloadLocked()
	p.downloadMu.Unlock()
}

func (p *Page) finalizeDownload(st *downloadState, timeout time.Duration) {
	start := time.Now()
	if timeout <= 0 {
		timeout = downloadFinalizeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	snap := p.snapshotDownloadState(st)
	rec, err := p.verifyDownload(ctx, snap)
	retry := errors.Is(err, errDownloadFinalizeRetry)
	audited := false
	if err != nil && !retry && !core.IsCode(err, core.CodeDetached) {
		p.auditDownload(start, snap.frameID, core.AuditResultFailed, err)
		audited = true
	}
	p.downloadMu.Lock()
	st.finalizeRunning = false
	st.finalizeAudit = audited
	if retry {
		st.finalizeRetry = true
		st.finalErr = nil
	} else {
		st.finalizeRetry = false
		st.finalErr = err
		if err == nil {
			st.record = rec
			st.finalized = true
			p.completedDownloads = append(p.completedDownloads, rec)
		}
	}
	close(st.finalizeDone)
	p.signalDownloadLocked()
	p.downloadMu.Unlock()
}
func (p *Page) snapshotDownloadState(st *downloadState) downloadSnapshot {
	p.downloadMu.Lock()
	defer p.downloadMu.Unlock()
	return downloadSnapshot{
		id:           st.id,
		targetID:     st.targetID,
		pageID:       st.pageID,
		frameID:      st.frameID,
		url:          st.url,
		fileName:     st.fileName,
		method:       st.method,
		dir:          st.dir,
		received:     st.received,
		total:        st.total,
		filePathHint: st.filePathHint,
		completedAt:  st.completedAt,
	}
}

func (p *Page) verifyDownload(ctx context.Context, snap downloadSnapshot) (core.DownloadRecord, error) {
	if p.engine == nil {
		return core.DownloadRecord{}, core.NewValidationFailed("download", snap.fileName, "浏览器引擎未初始化")
	}
	policy := p.engine.localPathPolicy()
	for {
		select {
		case <-p.done:
			return core.DownloadRecord{}, core.NewClosed("wait_for_download", "页面")
		default:
		}
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return core.DownloadRecord{}, errDownloadFinalizeRetry
			}
			return core.DownloadRecord{}, core.NewClosed("wait_for_download", "页面")
		}
		candidate, settledTemp := p.findDownloadFile(snap, policy)
		if candidate == "" {
			if err := sleepDownload(ctx, p.done, downloadFinalizePoll); err != nil {
				continue
			}
			continue
		}
		info1, err := os.Stat(candidate)
		if err != nil || !info1.Mode().IsRegular() {
			_ = sleepDownload(ctx, p.done, downloadFinalizePoll)
			continue
		}
		if err := sleepDownload(ctx, p.done, downloadSettleInterval); err != nil {
			continue
		}
		if settledTemp || hasDownloadTemp(snap) {
			continue
		}
		info2, err := os.Stat(candidate)
		if err != nil || !info2.Mode().IsRegular() || info2.Size() != info1.Size() || !info2.ModTime().Equal(info1.ModTime()) {
			continue
		}
		if err := validateDownloadEventSize(snap, info2.Size()); err != nil {
			return core.DownloadRecord{}, err
		}
		digest, err := fileSHA256(candidate)
		if err != nil {
			continue
		}
		info3, err := os.Stat(candidate)
		if err != nil || !info3.Mode().IsRegular() || info3.Size() != info2.Size() || !info3.ModTime().Equal(info2.ModTime()) {
			continue
		}
		if hasDownloadTemp(snap) {
			continue
		}
		canonical, err := policy.resolve(string(core.LocalFileDownload), candidate)
		if err != nil || !sameLocalPath(canonical, candidate) || !pathWithinRoot(canonical, snap.dir) {
			return core.DownloadRecord{}, core.NewValidationFailed("download", snap.fileName, "最终文件不在受控下载目录白名单内")
		}
		record, err := buildDownloadRecord(snap, canonical, info3.Size(), digest)
		if err != nil {
			return core.DownloadRecord{}, core.NewValidationFailed("download", snap.fileName, err.Error())
		}
		return record, nil
	}
}

func validateDownloadEventSize(snap downloadSnapshot, actual int64) error {
	if snap.total > 0 && snap.received > 0 && snap.received == snap.total && actual != snap.received {
		return core.NewValidationFailed("download", snap.fileName,
			fmt.Sprintf("浏览器完成事件字节数 %d 与最终文件 %d 不一致", snap.received, actual))
	}
	return nil
}

func buildDownloadRecord(snap downloadSnapshot, absPath string, size int64, digest string) (core.DownloadRecord, error) {
	artifact, err := core.NewFileArtifact(core.ArtifactDownload, absPath, size, digest)
	if err != nil {
		return core.DownloadRecord{}, err
	}
	completed := snap.completedAt
	if completed.IsZero() {
		completed = time.Now()
	}
	record := core.DownloadRecord{
		ID:          snap.id,
		TargetID:    snap.targetID,
		PageID:      snap.pageID,
		FrameID:     snap.frameID,
		URL:         snap.url,
		FileName:    snap.fileName,
		Path:        absPath,
		Size:        size,
		SHA256:      strings.ToLower(digest),
		Artifact:    artifact,
		CompletedAt: completed,
	}
	if err := record.Validate(); err != nil {
		return core.DownloadRecord{}, err
	}
	return record, nil
}

func (p *Page) findDownloadFile(snap downloadSnapshot, policy *LocalPathPolicy) (string, bool) {
	if policy == nil {
		return "", false
	}
	browserNamed := snap.method == downloadMethodBrowser
	matchesNamed := func(name string) bool {
		if browserNamed {
			// allowAndName 只由 GUID 命名；目录里同名的 suggestedFilename 是用户旧文件。
			return matchesDownloadFileName(name, snap.id, snap.id)
		}
		return matchesDownloadFileName(name, snap.id, snap.fileName)
	}
	var candidates []string
	if snap.filePathHint != "" && filepath.IsAbs(snap.filePathHint) && !isTempDownloadName(snap.filePathHint) {
		if !browserNamed || matchesNamed(filepath.Base(snap.filePathHint)) {
			candidates = append(candidates, snap.filePathHint)
		}
	}
	if isSafeDownloadID(snap.id) {
		candidates = append(candidates, filepath.Join(snap.dir, snap.id))
	}
	if !browserNamed && snap.fileName != "" {
		candidates = append(candidates, filepath.Join(snap.dir, snap.fileName))
	}
	seen := map[string]bool{}
	for _, raw := range candidates {
		key := raw
		if os.PathSeparator == '\\' {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if candidate, ok := p.acceptDownloadCandidate(raw, snap, policy); ok {
			return candidate, hasDownloadTemp(snap)
		}
	}
	// 目录扫描只作为兼容辅助：必须先收到浏览器 completed 事件。Browser 模式只接受
	// GUID 名称；Page 回退模式才匹配 suggestedFilename 及其冲突后缀。
	entries, err := os.ReadDir(snap.dir)
	if err != nil {
		return "", hasDownloadTemp(snap)
	}
	var auxiliary []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if isTempDownloadName(name) || !matchesNamed(name) {
			continue
		}
		raw := filepath.Join(snap.dir, name)
		key := raw
		if os.PathSeparator == '\\' {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		if candidate, ok := p.acceptDownloadCandidate(raw, snap, policy); ok {
			auxiliary = append(auxiliary, candidate)
		}
	}
	if len(auxiliary) > 0 {
		return auxiliary[0], hasDownloadTemp(snap)
	}
	return "", hasDownloadTemp(snap)
}

func (p *Page) acceptDownloadCandidate(raw string, snap downloadSnapshot, policy *LocalPathPolicy) (string, bool) {
	info, err := os.Lstat(raw)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	canonical, err := policy.resolve(string(core.LocalFileDownload), raw)
	if err != nil || !sameLocalPath(canonical, raw) || !pathWithinRoot(canonical, snap.dir) {
		return "", false
	}
	return canonical, true
}

func matchesDownloadFileName(name, id, fileName string) bool {
	if strings.EqualFold(name, id) || strings.EqualFold(name, fileName) {
		return true
	}
	if fileName == "" {
		return false
	}
	ext := filepath.Ext(fileName)
	candidateExt := filepath.Ext(name)
	if !strings.EqualFold(candidateExt, ext) {
		return false
	}
	stem := strings.TrimSuffix(name, candidateExt)
	fileStem := strings.TrimSuffix(fileName, ext)
	lowStem := strings.ToLower(stem)
	prefix := strings.ToLower(fileStem + " (")
	if !strings.HasPrefix(lowStem, prefix) || !strings.HasSuffix(lowStem, ")") {
		return false
	}
	inside := lowStem[len(prefix) : len(lowStem)-1]
	if inside == "" {
		return false
	}
	for _, r := range inside {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func hasDownloadTemp(snap downloadSnapshot) bool {
	entries, err := os.ReadDir(snap.dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := entry.Name()
		if !isTempDownloadName(name) {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if strings.EqualFold(base, snap.id) {
			return true
		}
		if snap.method == downloadMethodBrowser {
			if matchesDownloadFileName(base, snap.id, snap.id) {
				return true
			}
			continue
		}
		if matchesDownloadFileName(base, snap.id, snap.fileName) {
			return true
		}
	}
	return false
}

func isTempDownloadName(name string) bool {
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".crdownload") || strings.HasSuffix(low, ".tmp") || strings.HasSuffix(low, ".download")
}

func isSafeDownloadID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func safeDownloadFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(strings.ReplaceAll(name, "\x00", ""))
	if name == "" || name == "." || name == ".." {
		return "download"
	}
	if len(name) > 255 {
		name = truncateUTF8(name, 255)
	}
	return name
}

func sanitizeDownloadURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "[redacted-url]"
	}
	u.User = nil
	u.Fragment = ""
	q := u.Query()
	for key := range q {
		if sensitiveDownloadKey(key) {
			q.Set(key, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return truncateUTF8(redact.Text(u.String()), 2048)
}

func sensitiveDownloadKey(key string) bool {
	low := strings.ToLower(key)
	for _, token := range []string{"token", "secret", "password", "passwd", "pwd", "key", "sign", "sig", "auth", "credential", "session", "cookie"} {
		if strings.Contains(low, token) {
			return true
		}
	}
	return false
}

func sanitizeDownloadError(err error) string {
	if err == nil {
		return ""
	}
	return truncateUTF8(redact.Text(err.Error()), 400)
}

func sleepDownload(ctx context.Context, done <-chan struct{}, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return context.Canceled
	case <-timer.C:
		return nil
	}
}

func (p *Page) auditDownload(start time.Time, frameID string, result core.AuditResult, err error) {
	if p == nil || p.engine == nil {
		return
	}
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	p.engine.auditLocalFile(core.LocalFileDownload, start, result, err, targetID, pageID, resolvedFrame)
}
