package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

var errNoPage = errors.New("没有可用的页面目标")

// DialogInfo 是一次弹窗的只读信息。
type DialogInfo struct {
	Type          string
	Message       string
	DefaultPrompt string
}

// DialogDecision 是 handler 对弹窗的处理决定。
type DialogDecision struct {
	Accept     bool
	PromptText string
}

// URLPolicy 由装配层实现（复用 allowlist.go），避免 page 反向 import 父包。
type URLPolicy interface {
	CheckURL(rawURL string) error
}

// Page 是 core.Page 的真实实现（page 级 CDP 直连）。
type Page struct {
	engine *Engine
	target Target
	conn   Conn
	frames *frameRegistry
	opener string
	owned  bool
	// ownerCtx 是页面所属的 Context；仅 Context.NewPage 路径设置，供 Fetch 拦截扇出（SPEC-052）。
	ownerCtx *Context

	startOnce   sync.Once
	startDone   chan struct{}
	mu          sync.Mutex
	url         string
	title       string
	closed      bool
	reason      string
	onClose     func()
	handlers    map[string][]core.EventHandler
	dialogFn    func(DialogInfo) DialogDecision
	lastStatus  int
	dropped     int64
	consoleTail []string
	queue       chan core.Event
	done        chan struct{}
	closeOnce   sync.Once

	inflightMu sync.Mutex
	inflight   map[string]bool
	quietSince time.Time

	handleMu sync.Mutex
	handles  map[*ElementHandle]struct{}
	loaderID string // 无 frameRegistry 的旧页级直连仍用 loader 判断导航失效

	// uploadMu 串行化页面级文件选择器拦截；chooserWait 仅供一个进行中的上传使用。
	uploadMu              sync.Mutex
	chooserWaitMu         sync.Mutex
	chooserWait           *fileChooserWait
	downloadScope         atomic.Pointer[downloadScope]
	downloadMu            sync.Mutex
	downloadStates        map[string]*downloadState
	deniedDownloads       map[string]struct{}
	downloadOrder         []string
	completedDownloads    []core.DownloadRecord
	downloadSubs          []*downloadSub
	downloadNotify        chan struct{}
	droppedDownloadEvents int64
	har                   *harRecorder
	trace                 *traceRecorder
	screencast            *screencastRecorder
	fallbackRoot          string
	fallbackDir           string
	fallbackGen           uint64

	// lastUsed 是最近一次使用时间（UnixNano），供 Engine 的 LRU 淘汰使用。
	lastUsed int64
}

func newPage(e *Engine, t Target, conn Conn, opener string, owned bool) *Page {
	p := &Page{
		engine:          e,
		target:          t,
		conn:            conn,
		opener:          opener,
		owned:           owned,
		url:             t.URL,
		handlers:        map[string][]core.EventHandler{},
		startDone:       make(chan struct{}),
		queue:           make(chan core.Event, 1024),
		done:            make(chan struct{}),
		inflight:        map[string]bool{},
		handles:         map[*ElementHandle]struct{}{},
		downloadStates:  map[string]*downloadState{},
		deniedDownloads: map[string]struct{}{},
		downloadNotify:  make(chan struct{}, 1),
	}
	p.downloadScope.Store(defaultDownloadScope(e))
	if _, ok := conn.(FrameSessionConn); ok {
		p.frames = newFrameRegistry(t.ID, conn)
	}
	p.har = newHARRecorder(p)
	p.trace = newTraceRecorder(p)
	p.screencast = newScreencastRecorder(p)
	p.touch()
	return p
}

// touch 记录最近使用时间（LRU 淘汰依据）；动作与建连都会刷新。
func (p *Page) touch() { atomic.StoreInt64(&p.lastUsed, time.Now().UnixNano()) }

func (p *Page) lastUsedNano() int64 { return atomic.LoadInt64(&p.lastUsed) }

// start 启用 CDP 域并启动事件分发。
func (p *Page) installGuard(conn Conn) {
	if gi, ok := conn.(GuardInstaller); ok {
		opts := p.engine.opts
		fallbackMode := "readonly"
		if !opts.ReadOnly {
			fallbackMode = "interactive"
		}
		// 安装稳定包装函数：每次请求暂停时重新读取 engine 的最新 policy。
		// 这样 SetGuardPolicy 对已启动的页面也生效，而不是固化启动时的快照。
		policy := func() (string, bool, []string) {
			if current := p.engine.guardPolicy(); current != nil {
				return current()
			}
			return fallbackMode, opts.BlockPost, opts.AllowedHosts
		}
		_ = gi.InstallGuard(policy, nil)
	}
}

func (p *Page) start() {
	p.startOnce.Do(func() {
		defer close(p.startDone)
		p.runStart()
	})
}

// waitStarted 等待 start 完成 CDP 域启用与帧树就绪。
func (p *Page) waitStarted(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-p.startDone:
		return nil
	case <-ctx.Done():
		return core.NewCanceled("attach_page", "等待页面初始化", ctx.Err())
	}
}

func (p *Page) runStart() {
	p.conn.OnEvent(p.handleEvent)
	p.installGuard(p.conn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if p.frames == nil {
		_ = p.conn.Call(ctx, "Page.enable", nil, nil)
	} else {
		tree, err := initFrameSession(ctx, p.frames.root)
		if err == nil {
			p.frames.mu.Lock()
			p.frames.seedLocked(tree, "", p.frames.root)
			p.frames.root.ready = true
			p.replayFrameEventsLocked()
			p.frames.mu.Unlock()
			if err := enableChildAutoAttach(ctx, p.frames.root); err != nil {
				logf("browser: page %s auto-attach: %v", p.ID(), err)
			}
		} else {
			logf("browser: page %s frame tree: %v", p.ID(), err)
		}
	}
	_ = p.conn.Call(ctx, "Runtime.enable", nil, nil)
	_ = p.conn.Call(ctx, "Page.setLifecycleEventsEnabled", map[string]interface{}{"enabled": true}, nil)
	_ = p.conn.Call(ctx, "Network.enable", nil, nil)
	go p.dispatchLoop()
	p.enforceReadOnlyDownloadGuard()
	p.applyInheritedDownloadConfig()
}

func (p *Page) frameIDForContext(contextID int) string {
	if p.frames == nil {
		return p.target.ID
	}
	return p.frames.frameForContext(p.frames.root, contextID)
}

// handleEvent 把 CDP 事件归约为 core.Event，并维护导航/网络状态。
func (p *Page) handleEvent(method string, raw json.RawMessage) {
	if p.frames != nil {
		p.handleFrameEvent(p.frames.root, method, raw)
		if method == "Page.frameNavigated" {
			return
		}
	} else {
		if strings.HasPrefix(method, "Network.") {
			// 无 frameRegistry 的旧页级直连：Network 事件只从这里经过。
			p.harObserve(nil, method, raw)
			p.traceObserveNetwork(nil, method, raw)
		} else if method == "Fetch.requestPaused" {
			// 无 frameRegistry 的旧页级直连：Fetch 拦截事件走同一分发（SPEC-052）。
			p.routeObservePaused(nil, raw)
		} else if method == "Fetch.authRequired" {
			p.routeObserveAuth(nil, raw)
		}
	}
	switch method {
	case "Page.screencastFrame":
		p.screencastObserveFrame(raw)
	case "Page.loadEventFired":
		p.mu.Lock()
		url := p.url
		p.mu.Unlock()
		p.emit(core.Event{Type: "load", PageID: p.target.ID, URL: url, Data: map[string]string{"frameId": p.frameIDForContext(0)}})
	case "Page.domContentEventFired":
		p.mu.Lock()
		p.mu.Unlock()
		p.emit(core.Event{Type: "domcontentloaded", PageID: p.target.ID, URL: p.currentURL(), Data: map[string]string{"frameId": p.frameIDForContext(0)}})
	case "Page.frameNavigated":
		var ev struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				LoaderID string `json:"loaderId"`
				URL      string `json:"url"`
				URLFrag  string `json:"urlFragment"`
				Name     string `json:"name"`
			} `json:"frame"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.Frame.ParentID == "" {
			p.cancelFileChooserWait()
			p.mu.Lock()
			oldLoader := p.loaderID
			loaderChanged := ev.Frame.LoaderID != "" && oldLoader != "" && ev.Frame.LoaderID != oldLoader
			if ev.Frame.LoaderID != "" {
				p.loaderID = ev.Frame.LoaderID
			}
			p.url = ev.Frame.URL + ev.Frame.URLFrag
			url := p.url
			p.mu.Unlock()
			if loaderChanged {
				p.invalidateHandles("frame_navigated", func(h *ElementHandle) bool {
					return h.FrameID == "" || h.FrameID == p.ID()
				})
			}
			frameID := ev.Frame.ID
			if frameID == "" {
				frameID = p.target.ID
			}
			p.emit(core.Event{Type: "framenavigated", PageID: p.target.ID, URL: url, Data: map[string]string{"targetId": p.target.ID, "frameId": frameID}})
		}
	case "Page.navigatedWithinDocument":
		var ev struct {
			FrameID string `json:"frameId"`
			URL     string `json:"url"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.URL != "" && (ev.FrameID == "" || p.frames == nil || ev.FrameID == p.frames.root.root) {
			p.mu.Lock()
			p.url = ev.URL
			p.mu.Unlock()
		}
	case "Page.fileChooserOpened":
		if p.frames == nil {
			p.handleFileChooserOpened(nil, raw)
		}
	case "Runtime.consoleAPICalled":
		var ev struct {
			Type               string `json:"type"`
			ExecutionContextID int    `json:"executionContextId"`
			Args               []struct {
				Value       interface{} `json:"value"`
				Description string      `json:"description"`
			} `json:"args"`
		}
		if json.Unmarshal(raw, &ev) == nil {
			msg := make([]string, 0, len(ev.Args))
			for _, a := range ev.Args {
				if a.Value != nil {
					msg = append(msg, fmt.Sprint(a.Value))
				} else if a.Description != "" {
					msg = append(msg, a.Description)
				}
			}
			line := strings.Join(msg, " ")
			p.mu.Lock()
			p.consoleTail = appendConsoleTail(p.consoleTail, truncateUTF8("["+ev.Type+"] "+line, 1000))
			p.mu.Unlock()
			p.emit(core.Event{
				Type:    "console",
				PageID:  p.target.ID,
				Message: line,
				Data: map[string]string{
					"level":   ev.Type,
					"frameId": p.frameIDForContext(ev.ExecutionContextID),
				},
			})
		}
	case "Runtime.exceptionThrown":
		var ev struct {
			ExceptionDetails struct {
				Text               string `json:"text"`
				ExecutionContextID int    `json:"executionContextId"`
				Exception          struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(raw, &ev) == nil {
			msg := ev.ExceptionDetails.Text
			if ev.ExceptionDetails.Exception.Description != "" {
				msg = ev.ExceptionDetails.Exception.Description
			}
			p.mu.Lock()
			p.consoleTail = appendConsoleTail(p.consoleTail, truncateUTF8("[pageerror] "+msg, 1000))
			p.mu.Unlock()
			p.emit(core.Event{
				Type:    "pageerror",
				PageID:  p.target.ID,
				Message: msg,
				Data:    map[string]string{"frameId": p.frameIDForContext(ev.ExceptionDetails.ExecutionContextID)},
			})
		}
	case "Browser.downloadWillBegin", "Page.downloadWillBegin",
		"Browser.downloadProgress", "Page.downloadProgress":
		p.handleDownloadEvent(method, raw)
	case "Page.javascriptDialogOpening":
		var ev struct {
			Type          string `json:"type"`
			Message       string `json:"message"`
			DefaultPrompt string `json:"defaultPrompt"`
		}
		_ = json.Unmarshal(raw, &ev)
		go p.handleDialog(DialogInfo{Type: ev.Type, Message: ev.Message, DefaultPrompt: ev.DefaultPrompt})
	case "Network.requestWillBeSent":
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.RequestID != "" {
			p.inflightMu.Lock()
			p.inflight[ev.RequestID] = true
			p.quietSince = time.Time{}
			p.inflightMu.Unlock()
		}
	case "Network.loadingFinished", "Network.loadingFailed":
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(raw, &ev) == nil && ev.RequestID != "" {
			p.inflightMu.Lock()
			delete(p.inflight, ev.RequestID)
			if len(p.inflight) == 0 {
				p.quietSince = time.Now()
			}
			p.inflightMu.Unlock()
		}
	case "Network.responseReceived":
		var ev struct {
			Type     string `json:"type"`
			Response struct {
				Status int `json:"status"`
			} `json:"response"`
		}
		if json.Unmarshal(raw, &ev) == nil && strings.EqualFold(ev.Type, "Document") {
			p.mu.Lock()
			p.lastStatus = ev.Response.Status
			p.mu.Unlock()
		}
	case "Runtime.executionContextDestroyed", "Runtime.executionContextsCleared":
		// frameRegistry 路径在 handleFrameEvent 中按 contextId 精确失效；
		// 旧页级直连没有 isolated world 编号，任何 context 销毁都 fail closed。
		if p.frames == nil {
			p.invalidateHandles(method, nil)
		}
	}
}

// handleDialog 在 200ms 内响应弹窗，默认 dismiss（SPEC-024 AC-4）。
func (p *Page) handleDialog(info DialogInfo) {
	decision := DialogDecision{Accept: false}
	p.mu.Lock()
	fn := p.dialogFn
	p.mu.Unlock()
	if fn != nil {
		ch := make(chan DialogDecision, 1)
		go func() {
			// handler 在独立 goroutine 里跑，panic 等价于"超时未决策"：按 dismiss 处理，
			// 既不挂起页面，也不能让 panic 冒到进程。
			defer func() {
				if r := recover(); r != nil {
					logf("browser: dialog handler panic（按 dismiss 处理）：%v", r)
					ch <- DialogDecision{Accept: false}
				}
			}()
			ch <- fn(info)
		}()
		select {
		case decision = <-ch:
		case <-time.After(180 * time.Millisecond):
			decision = DialogDecision{Accept: false}
		}
	}
	args := map[string]interface{}{"accept": decision.Accept}
	if decision.Accept && decision.PromptText != "" {
		args["promptText"] = decision.PromptText
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.conn.Call(ctx, "Page.handleJavaScriptDialog", args, nil)
	p.emit(core.Event{
		Type:    "dialog",
		PageID:  p.target.ID,
		Message: info.Message,
		Data: map[string]string{
			"dialog_type": info.Type,
			"accepted":    fmt.Sprint(decision.Accept),
			"prompt":      decision.PromptText,
		},
	})
}

// OnDialog 注册 dialog 决策器（page 扩展接口；core.Page.On 只做通知）。
func (p *Page) OnDialog(fn func(DialogInfo) DialogDecision) (unsubscribe func()) {
	p.mu.Lock()
	prev := p.dialogFn
	p.dialogFn = fn
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		if p.dialogFn != nil {
			p.dialogFn = prev
		}
		p.mu.Unlock()
	}
}

func (p *Page) emit(ev core.Event) {
	p.traceObserveEvent(ev)
	select {
	case p.queue <- ev:
	default:
		atomic.AddInt64(&p.dropped, 1)
	}
}

func (p *Page) dispatchLoop() {
	for {
		select {
		case <-p.done:
			return
		case ev := <-p.queue:
			p.mu.Lock()
			handlers := append([]core.EventHandler(nil), p.handlers[ev.Type]...)
			p.mu.Unlock()
			for _, fn := range handlers {
				if fn != nil {
					safeInvoke(fn, ev)
				}
			}
		}
	}
}

// safeInvoke 隔离用户事件回调的 panic。
//
// 一个订阅方写错不能让整个进程崩掉：recover 后继续派发剩余回调与后续事件。
func safeInvoke(fn core.EventHandler, ev core.Event) {
	defer func() {
		if r := recover(); r != nil {
			logf("browser: 事件回调 panic（已忽略）：%v", r)
		}
	}()
	fn(ev)
}

// DroppedEvents 返回因队列满丢弃的通知数量（SPEC-024 技术说明）。
func (p *Page) DroppedEvents() int64 { return atomic.LoadInt64(&p.dropped) }

// ID 返回页面标识。
func (p *Page) ID() string { return p.target.ID }

// Opener 返回打开该页面的目标 ID（popup 用）。
func (p *Page) Opener() string { return p.opener }

// URL 返回缓存的当前 URL。
func (p *Page) URL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.url
}

func (p *Page) currentURL() string {
	var u string
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := p.conn.Eval(ctx, "location.href", &u); err == nil && u != "" {
		return u
	}
	return p.URL()
}

// Title 返回页面标题。
func (p *Page) Title(ctx context.Context) (string, error) {
	if err := p.checkOpen("title"); err != nil {
		return "", err
	}
	var title string
	if err := p.conn.Eval(ctx, "document.title", &title); err != nil {
		return "", err
	}
	return title, nil
}

func (p *Page) checkOpen(op string) error {
	p.touch()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		if p.reason != "" {
			return core.NewClosed(op, "页面（"+p.reason+"）")
		}
		return core.NewClosed(op, "页面")
	}
	return nil
}

func (p *Page) markClosed(reason string) {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.reason = reason
		onClose := p.onClose
		p.mu.Unlock()
		p.cancelFileChooserWait()
		p.invalidateHandles(reason, nil)
		if p.har != nil {
			p.har.stopOnClose()
		}
		if p.trace != nil {
			p.trace.stopOnClose()
		}
		if p.screencast != nil {
			p.screencast.stopOnClose()
		}
		close(p.done)
		_ = p.conn.Close()
		if onClose != nil {
			onClose()
		}
	})
}

// setOnClose 注册关闭回调；若页面已经关闭，立即补调一次。
func (p *Page) setOnClose(fn func()) {
	p.mu.Lock()
	p.onClose = fn
	closed := p.closed
	p.mu.Unlock()
	if closed && fn != nil {
		fn()
	}
}

func (p *Page) detach(ctx context.Context) error {
	p.markClosed("连接已关闭")
	return nil
}

// Close 关闭页面；仅对自己创建的 target 执行 Target.closeTarget。
func (p *Page) Close(ctx context.Context) error {
	p.markClosed("已关闭")
	if p.owned {
		return p.engine.tr.CloseTarget(ctx, p.target.ID)
	}
	return nil
}

// Locator 返回主 frame 的定位器。
func (p *Page) Locator(selector string) core.Locator {
	return &Locator{page: p, raw: selector}
}

// Frame 进入子 frame。
func (p *Page) Frame(selector string) core.FrameLocator {
	return &frameLocator{page: p, frames: []string{selector}}
}

// On 订阅页面事件。
func (p *Page) On(eventType string, fn core.EventHandler) (unsubscribe func()) {
	p.mu.Lock()
	p.handlers[eventType] = append(p.handlers[eventType], fn)
	idx := len(p.handlers[eventType]) - 1
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		list := p.handlers[eventType]
		if idx < len(list) {
			list[idx] = nil
		}
	}
}

// EvalJS 在页面主世界执行脚本（工具层的快照/选择器扩展用）。
func (p *Page) EvalJS(ctx context.Context, expr string, out interface{}) error {
	if err := p.checkOpen("eval"); err != nil {
		return err
	}
	return p.conn.Eval(ctx, expr, out)
}

// LastHTTPStatus 返回最近一次主文档响应的 HTTP 状态（SPEC-025 AC-5）。
func (p *Page) LastHTTPStatus() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastStatus
}

// Goto 导航到目标地址。
func (p *Page) Goto(ctx context.Context, url string, opt core.GotoOptions) (err error) {
	defer func() {
		if err != nil {
			err = p.withFailureArtifacts("goto", url, err)
		}
	}()
	if err := p.checkOpen("goto"); err != nil {
		return err
	}
	p.cancelFileChooserWait()
	if err := p.engine.checkURL(url); err != nil {
		return core.NewNavigation("goto", url, err)
	}
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Navigation
	}
	start := time.Now()

	p.mu.Lock()
	p.url = url
	p.mu.Unlock()
	p.inflightMu.Lock()
	p.inflight = map[string]bool{}
	p.quietSince = time.Time{}
	p.inflightMu.Unlock()

	var res struct {
		FrameID   string `json:"frameId"`
		ErrorText string `json:"errorText"`
	}
	if err := p.conn.Call(ctx, "Page.navigate", map[string]interface{}{"url": url}, &res); err != nil {
		return core.NewNavigation("goto", url, err)
	}
	if res.ErrorText != "" {
		return core.NewNavigation("goto", url, errors.New(res.ErrorText))
	}

	if err := p.waitUntil(ctx, url, opt.WaitUntil, timeout, start); err != nil {
		return err
	}
	if err := p.engine.checkURL(p.currentURL()); err != nil {
		return core.NewNavigation("goto", p.currentURL(), err)
	}
	return nil
}

// Reload 重新加载当前页。
func (p *Page) Reload(ctx context.Context, opt core.GotoOptions) (err error) {
	defer func() {
		if err != nil {
			err = p.withFailureArtifacts("reload", p.URL(), err)
		}
	}()
	if err := p.checkOpen("reload"); err != nil {
		return err
	}
	p.cancelFileChooserWait()
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Navigation
	}
	start := time.Now()

	if err := p.conn.Call(ctx, "Page.reload", map[string]interface{}{}, nil); err != nil {
		return core.NewNavigation("reload", p.URL(), err)
	}
	want := opt.WaitUntil
	if want == "" {
		want = core.WaitUntilLoad
	}
	return p.waitUntil(ctx, p.URL(), want, timeout, start)
}

// GoBack 回退一页（Page.getNavigationHistory + navigateToHistoryEntry）。
func (p *Page) GoBack(ctx context.Context, opt core.GotoOptions) error {
	return p.history(ctx, -1, "go_back", opt)
}

// GoForward 前进一页。
func (p *Page) GoForward(ctx context.Context, opt core.GotoOptions) error {
	return p.history(ctx, +1, "go_forward", opt)
}

func (p *Page) history(ctx context.Context, delta int, op string, opt core.GotoOptions) (err error) {
	defer func() {
		if err != nil {
			err = p.withFailureArtifacts(op, p.URL(), err)
		}
	}()
	if err := p.checkOpen(op); err != nil {
		return err
	}
	p.cancelFileChooserWait()
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID    int    `json:"id"`
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"entries"`
	}
	if err := p.conn.Call(ctx, "Page.getNavigationHistory", nil, &hist); err != nil {
		return err
	}
	next := hist.CurrentIndex + delta
	if next < 0 || next >= len(hist.Entries) {
		if delta < 0 {
			return core.NewNavigation(op, p.URL(), errors.New("没有更早的历史记录"))
		}
		return core.NewNavigation(op, p.URL(), errors.New("没有更晚的历史记录"))
	}
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Navigation
	}
	start := time.Now()

	if err := p.conn.Call(ctx, "Page.navigateToHistoryEntry", map[string]interface{}{"entryId": hist.Entries[next].ID}, nil); err != nil {
		return err
	}
	want := opt.WaitUntil
	if want == "" {
		want = core.WaitUntilLoad
	}
	return p.waitUntil(ctx, hist.Entries[next].URL, want, timeout, start)
}

// WaitForURL 等待 URL 命中 glob（含 *）、/正则/ 或子串。
func (p *Page) WaitForURL(ctx context.Context, pattern string, opt core.WaitOptions) (err error) {
	matcher, err := compileURLPattern(pattern)
	if err != nil {
		// 参数错误直接返回，不抓产物。
		return core.NewInvalidSelector("wait_for_url", pattern, err.Error())
	}
	defer func() {
		// pattern 不是 DOM selector；只抓页面本身，避免把 URL 当 CSS 查询。
		if err != nil {
			err = p.withFailureArtifacts("wait_for_url", "", err)
		}
	}()
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Navigation
	}
	start := time.Now()
	for {
		if matcher(p.currentURL()) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return core.NewCanceled("wait_for_url", pattern, err)
		}
		if time.Since(start) >= timeout {
			return core.NewTimeout("wait_for_url", pattern, time.Since(start), timeout)
		}
		if err := sleepCtx(ctx, 50*time.Millisecond); err != nil {
			return core.NewCanceled("wait_for_url", pattern, err)
		}
	}
}

// waitUntil 实现四档等待（SPEC-025 范围）。
func (p *Page) waitUntil(ctx context.Context, url string, want core.WaitUntil, timeout time.Duration, start time.Time) error {
	switch want {
	case "", core.WaitUntilCommit:
		return nil
	case core.WaitUntilDOMContentLoaded, core.WaitUntilLoad:
		threshold := "interactive"
		if want == core.WaitUntilLoad {
			threshold = "complete"
		}
		for {
			state, _ := p.readyState(ctx)
			if readyAtLeast(state, threshold) {
				return nil
			}
			if err := p.checkNavBudget(ctx, url, start, timeout); err != nil {
				return err
			}
			if err := sleepCtx(ctx, 30*time.Millisecond); err != nil {
				return core.NewCanceled("goto", url, err)
			}
		}
	case core.WaitUntilNetworkIdle:
		const quiet = 500 * time.Millisecond
		for {
			state, _ := p.readyState(ctx)
			if state == "complete" {
				p.inflightMu.Lock()
				idle := len(p.inflight) == 0
				since := p.quietSince
				p.inflightMu.Unlock()
				if idle {
					if since.IsZero() {
						p.inflightMu.Lock()
						p.quietSince = time.Now()
						p.inflightMu.Unlock()
					} else if time.Since(since) >= quiet {
						return nil
					}
				}
			}
			if err := p.checkNavBudget(ctx, url, start, timeout); err != nil {
				if te, ok := core.AsPwError(err); ok && te.Code() == core.CodeTimeout {
					te.Hint = "长轮询/SSE 页面不会进入 networkidle，请改用 waitUntil=load 并显式 waitForSelector"
				}
				return err
			}
			if err := sleepCtx(ctx, 50*time.Millisecond); err != nil {
				return core.NewCanceled("goto", url, err)
			}
		}
	default:
		return core.NewInvalidSelector("goto", url, "未知 waitUntil "+string(want))
	}
}

func (p *Page) checkNavBudget(ctx context.Context, url string, start time.Time, timeout time.Duration) error {
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("goto", url, err)
	}
	if time.Since(start) >= timeout {
		return core.NewTimeout("goto", url, time.Since(start), timeout)
	}
	return nil
}

func (p *Page) readyState(ctx context.Context) (string, error) {
	var state string
	err := p.conn.Eval(ctx, "document.readyState", &state)
	return state, err
}

func readyAtLeast(state, threshold string) bool {
	rank := map[string]int{"loading": 0, "interactive": 1, "complete": 2}
	s, ok := rank[state]
	if !ok {
		return false
	}
	return s >= rank[threshold]
}

// ClickPoint 按视口坐标点击（x/y 兜底路径，SPEC-026 保留旧参数）。
//
// Locator 内部改走 clickPoint（不抓产物），由 perform 在最终失败时统一抓一次；
// 这个公开入口只服务 browser_act 的 x/y 兜底路径。
func (p *Page) ClickPoint(ctx context.Context, x, y float64, opt core.ActionOptions) (err error) {
	defer func() {
		if err != nil {
			err = p.withFailureArtifacts("click", "", err)
		}
	}()
	return p.clickPoint(ctx, x, y, opt)
}

func (p *Page) clickPoint(ctx context.Context, x, y float64, opt core.ActionOptions) error {
	if err := p.checkOpen("click"); err != nil {
		return err
	}
	mods := modifierMask(opt.Modifiers)
	button, clicks := clickParams(opt)
	// Windows 上中键按下会启动自动滚动，吞掉 auxclick（SPEC-023 AC-4）。
	// 临时在捕获阶段 preventDefault，只禁用自动滚动，不改变页面其它行为。
	if button == "middle" {
		if err := p.EvalJS(ctx, `(function(){window.__w7h_midGuard=function(e){if(e.button===1)e.preventDefault()};document.addEventListener("mousedown",window.__w7h_midGuard,true);})()`, nil); err != nil {
			return err
		}
		defer p.EvalJS(ctx, `(function(){if(window.__w7h_midGuard){document.removeEventListener("mousedown",window.__w7h_midGuard,true);delete window.__w7h_midGuard;}})()`, nil)
	}
	buttons := 0
	switch button {
	case "right":
		buttons = 2
	case "middle":
		buttons = 4
	default:
		buttons = 1
	}
	for i := 0; i < clicks; i++ {
		cc := 1
		if i > 0 {
			cc = 2
		}
		if err := p.conn.Call(ctx, "Input.dispatchMouseEvent", map[string]interface{}{
			"type": "mouseMoved", "x": x, "y": y, "button": "none", "clickCount": 0, "modifiers": mods, "buttons": 0, "pointerType": "mouse",
		}, nil); err != nil {
			return err
		}
		if err := p.conn.Call(ctx, "Input.dispatchMouseEvent", map[string]interface{}{
			"type": "mousePressed", "x": x, "y": y, "button": button, "clickCount": cc, "modifiers": mods, "buttons": buttons, "pointerType": "mouse",
		}, nil); err != nil {
			return err
		}
		if err := p.conn.Call(ctx, "Input.dispatchMouseEvent", map[string]interface{}{
			"type": "mouseReleased", "x": x, "y": y, "button": button, "clickCount": cc, "modifiers": mods, "buttons": 0, "pointerType": "mouse",
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

// PressKey 向当前焦点发送按键（无目标 press_key 兜底）。
func (p *Page) PressKey(ctx context.Context, key string, modifiers []core.Modifier, delay time.Duration) (err error) {
	defer func() {
		if err != nil {
			err = p.withFailureArtifacts("press", key, err)
		}
	}()
	if err := p.checkOpen("press"); err != nil {
		return err
	}
	seq, err := parseKeyChord(key, modifiers)
	if err != nil {
		return err
	}
	return p.dispatchKeyChord(ctx, seq, delay)
}

func (e *Engine) checkURL(raw string) error {
	pol, ok := e.tr.(URLPolicy)
	if !ok {
		return nil
	}
	return pol.CheckURL(raw)
}

// FrameLocator 是 core.FrameLocator 的实现。
type frameLocator struct {
	page   *Page
	frames []string
}

// Locator 在一个可选的作用域（frame/shadow 链）内定位。
func (f *frameLocator) Locator(selector string) core.Locator {
	return &Locator{
		page:    f.page,
		raw:     selector,
		frames:  append([]string(nil), f.frames...),
		noFrame: true,
	}
}

// Frame 继续下沉一层。
func (f *frameLocator) Frame(selector string) core.FrameLocator {
	next := append([]string(nil), f.frames...)
	next = append(next, selector)
	return &frameLocator{page: f.page, frames: next}
}

// Frame 同时满足 core.Frame（URL/Name）的最小实现。
func (f *frameLocator) URL() string  { return f.page.URL() }
func (f *frameLocator) Name() string { return strings.Join(f.frames, ">>") }

// Locator 是 core.Locator 的真实实现。
type Locator struct {
	page     *Page
	raw      string
	frames   []string
	scope    []core.ScopeStep
	noFrame  bool
	narrowed bool
	index    int
	bound    *ElementHandle
}

func (l *Locator) parse() (locator.Selector, error) {
	sel, err := locator.Parse(l.raw)
	if err != nil {
		return sel, err
	}
	sel.Frames = append([]string(nil), l.frames...)
	sel.Scope = append([]core.ScopeStep(nil), l.scope...)
	return sel, nil
}

// LocatorScoped 返回带作用域链（iframe / open shadow）的定位器。
//
// 编号元素在 observe 时记录了 scope；只按主文档重新解析会在同构元素上误命中。
func (p *Page) LocatorScoped(selector string, scope []core.ScopeStep) core.Locator {
	return &Locator{page: p, raw: selector, scope: append([]core.ScopeStep(nil), scope...)}
}

// checkScopeSupport rejects frame operations on transports without frame routing.
func (l *Locator) checkScopeSupport(op string) error {
	if p := l.page; p.frames != nil || (!l.noFrame && len(l.frames) == 0) {
		return nil
	}
	pe := core.NewUnsupported(op, "跨 frame 动作")
	pe.Hint = "M1 只支持主 frame 与 open shadow root；跨 frame 点击的坐标换算留 M2"
	return pe
}

func (l *Locator) First() core.Locator { return l.withIndex(0) }
func (l *Locator) Last() core.Locator  { return l.withIndex(-1) }
func (l *Locator) Nth(i int) core.Locator {
	return l.withIndex(i)
}
func (l *Locator) withIndex(i int) core.Locator {
	cpy := *l
	cpy.narrowed = true
	cpy.index = i
	return &cpy
}
