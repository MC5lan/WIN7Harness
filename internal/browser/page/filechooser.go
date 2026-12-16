package page

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
)

const (
	uploadOp              = "upload"
	uploadDisableTimeout  = 2 * time.Second
	uploadRollbackTimeout = 2 * time.Second
)

var _ core.FileUploader = (*Page)(nil)

type fileChooserEvent struct {
	FrameID       string
	Mode          string
	BackendNodeID int
	Conn          Conn
	Session       *frameSession
}

type fileChooserTarget struct {
	label   string
	conn    Conn
	session *frameSession
}

// fileChooserWaitKey 把一次 Upload 与它自己的 Click 绑定；只有该 Click
// 解析出目标 frame 后才允许接收 Page.fileChooserOpened。
type fileChooserWaitKey struct{}

func withFileChooserWait(ctx context.Context, w *fileChooserWait) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, fileChooserWaitKey{}, w)
}

func fileChooserWaitFromContext(ctx context.Context) *fileChooserWait {
	if ctx == nil {
		return nil
	}
	w, _ := ctx.Value(fileChooserWaitKey{}).(*fileChooserWait)
	return w
}

type fileChooserWait struct {
	events chan fileChooserEvent
	cancel chan struct{}
	once   sync.Once

	// opMu serializes interception enable/disable for this upload wait.
	opMu    sync.Mutex
	closed  bool
	targets []fileChooserTarget

	// stateMu protects the frame/session armed by the Click about to fire.
	stateMu       sync.Mutex
	armed         bool
	targetFrameID string
	targetSession *frameSession
}

func (w *fileChooserWait) cancelWait() {
	if w == nil {
		return
	}
	w.once.Do(func() { close(w.cancel) })
}

func (w *fileChooserWait) arm(frameID string, session *frameSession) {
	if w == nil {
		return
	}
	w.stateMu.Lock()
	w.armed = true
	w.targetFrameID = frameID
	w.targetSession = session
	w.stateMu.Unlock()
}

func (w *fileChooserWait) armedTarget() (bool, string, *frameSession) {
	if w == nil {
		return false, "", nil
	}
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	return w.armed, w.targetFrameID, w.targetSession
}

func (w *fileChooserWait) accepts(frameID string, session *frameSession) bool {
	armed, targetFrame, targetSession := w.armedTarget()
	if !armed || targetFrame == "" || frameID != targetFrame {
		return false
	}
	return targetSession == session
}

func (p *Page) beginFileChooserWait() *fileChooserWait {
	w := &fileChooserWait{
		events: make(chan fileChooserEvent, 1),
		cancel: make(chan struct{}),
	}
	p.chooserWaitMu.Lock()
	p.chooserWait = w
	p.chooserWaitMu.Unlock()
	return w
}

func (p *Page) endFileChooserWait(w *fileChooserWait) {
	if p == nil || w == nil {
		return
	}
	p.chooserWaitMu.Lock()
	if p.chooserWait == w {
		p.chooserWait = nil
	}
	p.chooserWaitMu.Unlock()
}

func (p *Page) currentFileChooserWait() *fileChooserWait {
	if p == nil {
		return nil
	}
	p.chooserWaitMu.Lock()
	w := p.chooserWait
	p.chooserWaitMu.Unlock()
	return w
}

// cancelFileChooserWait 在页面关闭或显式页面级导航时清除等待中的文件选择器状态。
func (p *Page) cancelFileChooserWait() {
	if w := p.currentFileChooserWait(); w != nil {
		w.cancelWait()
	}
}

// frameIsAncestorLocked 报告 ancestor 是否为 descendant 自身或其祖先；调用方持有 p.frames.mu。
func (p *Page) frameIsAncestorLocked(ancestor, descendant string) bool {
	if ancestor == "" || descendant == "" || p.frames == nil {
		return ancestor != "" && ancestor == descendant
	}
	for id, hops := descendant, 0; id != "" && hops < 256; hops++ {
		if id == ancestor {
			return true
		}
		state := p.frames.frames[id]
		if state == nil || state.ParentID == id {
			return false
		}
		id = state.ParentID
	}
	return false
}

// cancelFileChooserWaitForFrame 只在页面根 frame、目标 frame 或其祖先 frame 发生
// 导航/脱离时取消等待，避免无关子 iframe 的刷新中断上传。
func (p *Page) cancelFileChooserWaitForFrame(frameID string, rootEvent bool, session *frameSession) {
	w := p.currentFileChooserWait()
	if w == nil {
		return
	}
	if rootEvent || (frameID != "" && frameID == p.ID()) {
		w.cancelWait()
		return
	}
	armed, targetFrame, targetSession := w.armedTarget()
	if !armed || frameID == "" || targetFrame == "" {
		return
	}
	if frameID == targetFrame {
		w.cancelWait()
		return
	}
	if p.frames == nil {
		return
	}
	// 来自无关 OOPIF 子 session 的事件不能影响其他 session 上的目标 frame。
	if session != nil && targetSession != nil && session != p.frames.root && session != targetSession {
		return
	}
	p.frames.mu.Lock()
	affected := p.frameIsAncestorLocked(frameID, targetFrame)
	p.frames.mu.Unlock()
	if affected {
		w.cancelWait()
	}
}

// cancelFileChooserWaitForDetachedSession 在目标 OOPIF session 被 detach 时取消等待。
func (p *Page) cancelFileChooserWaitForDetachedSession(session *frameSession) {
	if session == nil {
		return
	}
	w := p.currentFileChooserWait()
	if w == nil {
		return
	}
	armed, _, targetSession := w.armedTarget()
	if armed && targetSession != nil && targetSession == session {
		w.cancelWait()
	}
}

// handleFileChooserOpened 处理根 target 或 OOPIF 子 session 的
// Page.fileChooserOpened，并把事件绑定到发起事件的 session/frame。
func (p *Page) handleFileChooserOpened(s *frameSession, raw json.RawMessage) {
	if p == nil {
		return
	}
	var ev struct {
		FrameID       string `json:"frameId"`
		Mode          string `json:"mode"`
		BackendNodeID int    `json:"backendNodeId"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	conn := p.conn
	sessionRoot := p.ID()
	if s != nil {
		conn = s.conn
		sessionRoot = s.root
	}
	if ev.FrameID == "" {
		ev.FrameID = sessionRoot
	}
	if ev.FrameID == "" {
		ev.FrameID = p.ID()
	}
	w := p.currentFileChooserWait()
	if w == nil || !w.accepts(ev.FrameID, s) {
		return
	}
	select {
	case w.events <- fileChooserEvent{
		FrameID:       ev.FrameID,
		Mode:          ev.Mode,
		BackendNodeID: ev.BackendNodeID,
		Conn:          conn,
		Session:       s,
	}:
	default:
	}
}

func (p *Page) fileChooserTargets() []fileChooserTarget {
	root := fileChooserTarget{label: "root", conn: p.conn}
	if p.frames != nil {
		root.session = p.frames.root
	}
	out := []fileChooserTarget{root}
	if p.frames == nil {
		return out
	}
	p.frames.mu.Lock()
	children := make([]fileChooserTarget, 0, len(p.frames.sessions))
	for frameID, s := range p.frames.sessions {
		if s == nil || s == p.frames.root || !s.ready || s.conn == nil {
			continue
		}
		children = append(children, fileChooserTarget{label: frameID, conn: s.conn, session: s})
	}
	p.frames.mu.Unlock()
	sort.Slice(children, func(i, j int) bool { return children[i].label < children[j].label })
	return append(out, children...)
}

// enableInitial 在点击前对当前所有就绪 target 开启拦截；操作期间持有 opMu，
// 新就绪 session 的 noteFrameSessionReady 会在其后去重并补启用。
func (w *fileChooserWait) enableInitial(ctx context.Context, p *Page) error {
	if w == nil || p == nil {
		return errors.New("文件选择器等待未初始化")
	}
	w.opMu.Lock()
	defer w.opMu.Unlock()
	if w.closed {
		return errors.New("文件选择器等待已关闭")
	}
	targets := p.fileChooserTargets()
	if len(targets) == 0 || targets[0].conn == nil || !targets[0].conn.Alive() {
		return errors.New("页面连接不可用")
	}
	for i, t := range targets {
		if t.conn == nil || !t.conn.Alive() {
			if i == 0 {
				return errors.New("页面连接已关闭")
			}
			continue
		}
		if err := t.conn.Call(ctx, "Page.setInterceptFileChooserDialog", map[string]interface{}{"enabled": true}, nil); err != nil {
			if i == 0 {
				p.disableFileChooserTargets([]fileChooserTarget{targets[0]})
				return err
			}
			logf("browser: 子 frame 启用文件选择器拦截失败 frame=%s: %v", t.label, err)
			continue
		}
		w.targets = append(w.targets, t)
	}
	if len(w.targets) == 0 {
		return errors.New("无法启用文件选择器拦截")
	}
	return nil
}

// ensureSession 保证目标 frame 所属 session 已开启拦截（动态 OOPIF 就绪时补启用）。
func (w *fileChooserWait) ensureSession(ctx context.Context, p *Page, s *frameSession) error {
	if w == nil || p == nil {
		return errors.New("文件选择器等待未初始化")
	}
	var conn Conn
	label := "root"
	if s != nil {
		conn = s.conn
		label = s.root
	} else {
		conn = p.conn
	}
	if conn == nil || !conn.Alive() {
		return errors.New("目标 frame 连接不可用")
	}
	w.opMu.Lock()
	defer w.opMu.Unlock()
	if w.closed {
		return errors.New("文件选择器等待已关闭")
	}
	for _, t := range w.targets {
		if t.session == s {
			return nil
		}
	}
	if err := conn.Call(ctx, "Page.setInterceptFileChooserDialog", map[string]interface{}{"enabled": true}, nil); err != nil {
		return err
	}
	w.targets = append(w.targets, fileChooserTarget{label: label, conn: conn, session: s})
	return nil
}

func (p *Page) disableFileChooserTargets(targets []fileChooserTarget) {
	if len(targets) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadDisableTimeout)
	defer cancel()
	for _, t := range targets {
		if t.conn == nil || !t.conn.Alive() {
			continue
		}
		if err := t.conn.Call(ctx, "Page.setInterceptFileChooserDialog", map[string]interface{}{"enabled": false}, nil); err != nil {
			logf("browser: 关闭文件选择器拦截失败 target=%s: %v", t.label, err)
		}
	}
}

// disableAll 关闭本次 Wait 启用的所有拦截，并阻止后续动态 session 再开启。
func (w *fileChooserWait) disableAll(p *Page) {
	if w == nil || p == nil {
		return
	}
	w.opMu.Lock()
	if w.closed {
		w.opMu.Unlock()
		return
	}
	w.closed = true
	targets := append([]fileChooserTarget(nil), w.targets...)
	w.targets = nil
	w.opMu.Unlock()
	p.disableFileChooserTargets(targets)
}

// noteFrameSessionReady 在 OOPIF 子 session 初始化完成时，若该 Page 存在进行中的
// 上传等待，立即补启用文件选择器拦截，避免上传点击时漏拦截。
func (p *Page) noteFrameSessionReady(s *frameSession) {
	if p == nil || s == nil {
		return
	}
	w := p.currentFileChooserWait()
	if w == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadDisableTimeout)
	defer cancel()
	if err := w.ensureSession(ctx, p, s); err != nil {
		logf("browser: 新 frame session 启用文件选择器拦截失败 frame=%s: %v", s.root, err)
	}
}

// prepareFileChooserClick 只对携带本次 Upload Wait 上下文的 Click 生效：
// 在实际点击前确保目标 session 拦截已开启并绑定目标 frame/session。
func (p *Page) prepareFileChooserClick(ctx context.Context, route locatorRoute) error {
	w := fileChooserWaitFromContext(ctx)
	if w == nil {
		return nil
	}
	var session *frameSession
	if p.frames != nil {
		session = route.world.session
		if session == nil {
			session = p.frames.root
		}
	}
	if err := w.ensureSession(ctx, p, session); err != nil {
		return core.NewUploadFailed(uploadOp, "启用目标 frame 的文件选择器拦截失败", err)
	}
	w.arm(route.frameID, session)
	return nil
}

func normalizeUploadTypes(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.ToLower(strings.TrimSpace(item))
		if i := strings.IndexByte(item, ';'); i >= 0 {
			item = strings.TrimSpace(item[:i])
		}
		if item == "" {
			continue
		}
		out = append(out, item)
	}
	return out
}

func normalizeUploadExtensions(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if !strings.HasPrefix(item, ".") {
			item = "." + item
		}
		out = append(out, item)
	}
	return out
}

func uploadMediaTypeAllowed(got string, allowed []string) bool {
	got = strings.ToLower(strings.TrimSpace(got))
	if i := strings.IndexByte(got, ';'); i >= 0 {
		got = strings.TrimSpace(got[:i])
	}
	for _, allow := range allowed {
		if allow == "*/*" || allow == got {
			return true
		}
		if strings.HasSuffix(allow, "/*") && strings.HasPrefix(got, strings.TrimSuffix(allow, "*")) {
			return true
		}
	}
	return false
}

func uploadExtensionAllowed(fileName string, allowed []string) bool {
	lower := strings.ToLower(fileName)
	for _, allow := range allowed {
		if allow != "" && strings.HasSuffix(lower, allow) {
			return true
		}
	}
	return false
}

type preparedUploadFile struct {
	path     string
	snapshot core.UploadSnapshot
}

func (p *Page) prepareUploadFiles(files []string, allowedTypes, allowedExtensions []string, maxSize int64) ([]string, []core.ArtifactRecord, []core.UploadSnapshot, error) {
	snapshots := make([]core.UploadSnapshot, 0, len(files))
	prepared := make([]preparedUploadFile, 0, len(files))
	var firstErr error
	for _, raw := range files {
		snapshot, info, canonical, err := p.inspectUploadSource(raw)
		if err != nil {
			if best, ok := p.bestEffortUploadSnapshot(raw); ok {
				snapshots = append(snapshots, best)
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		snapshots = append(snapshots, snapshot)
		if maxSize > 0 && info.Size() > maxSize {
			if firstErr == nil {
				firstErr = core.NewUploadFileTooLarge(uploadOp, snapshot.FileName, info.Size(), maxSize)
			}
			continue
		}
		if len(allowedTypes) > 0 && !uploadMediaTypeAllowed(snapshot.Type, allowedTypes) {
			if firstErr == nil {
				firstErr = core.NewUploadTypeNotAllowed(uploadOp, snapshot.Type)
			}
			continue
		}
		if len(allowedExtensions) > 0 && !uploadExtensionAllowed(snapshot.FileName, allowedExtensions) {
			if firstErr == nil {
				firstErr = core.NewUploadExtensionNotAllowed(uploadOp, filepath.Ext(snapshot.FileName))
			}
			continue
		}
		prepared = append(prepared, preparedUploadFile{path: canonical, snapshot: snapshot})
	}
	if firstErr != nil {
		return nil, nil, snapshots, firstErr
	}
	paths := make([]string, 0, len(prepared))
	artifacts := make([]core.ArtifactRecord, 0, len(prepared))
	for _, file := range prepared {
		record, err := core.NewUploadArtifact(file.snapshot)
		if err != nil {
			return nil, nil, snapshots, err
		}
		paths = append(paths, file.path)
		artifacts = append(artifacts, record)
	}
	return paths, artifacts, snapshots, nil
}

// bestEffortUploadSnapshot 为被拒绝请求生成不含内容的来源元数据快照。
// 它不改变策略结论，也不写审计；路径是否允许仍由 localPathDecision 判定。
func (p *Page) bestEffortUploadSnapshot(rawPath string) (core.UploadSnapshot, bool) {
	if p == nil || p.engine == nil {
		return core.UploadSnapshot{}, false
	}
	if rawPath == "" || strings.TrimSpace(rawPath) == "" || strings.ContainsRune(rawPath, 0) {
		return core.UploadSnapshot{}, false
	}
	roots := p.engine.localPathPolicy().Roots()
	var candidate string
	switch {
	case filepath.IsAbs(rawPath):
		candidate = filepath.Clean(rawPath)
	case filepath.VolumeName(rawPath) != "":
		return core.UploadSnapshot{}, false
	case len(roots) == 0:
		return core.UploadSnapshot{}, false
	case runtime.GOOS == "windows" && os.IsPathSeparator(rawPath[0]):
		vol := filepath.VolumeName(roots[0])
		if vol == "" {
			return core.UploadSnapshot{}, false
		}
		candidate = filepath.Clean(vol + rawPath)
	default:
		candidate = filepath.Clean(filepath.Join(roots[0], rawPath))
	}
	if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
		candidate = filepath.Clean(resolved)
	}
	name := filepath.Base(candidate)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return core.UploadSnapshot{}, false
	}
	var size int64
	if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
		size = info.Size()
	}
	snapshot := core.UploadSnapshot{
		SourcePath: candidate,
		FileName:   name,
		Size:       size,
		Type:       uploadMediaType(name),
	}
	if _, err := core.NewUploadArtifact(snapshot); err != nil {
		return core.UploadSnapshot{}, false
	}
	return snapshot, true
}

func (p *Page) collectBestEffortUploadSnapshots(files []string) []core.UploadSnapshot {
	if p == nil || p.engine == nil || len(files) == 0 {
		return nil
	}
	out := make([]core.UploadSnapshot, 0, len(files))
	for _, raw := range files {
		if snapshot, ok := p.bestEffortUploadSnapshot(raw); ok {
			out = append(out, snapshot)
		}
	}
	return out
}

func uploadFilesUnchanged(paths []string, snapshots []core.UploadSnapshot, rePaths []string, reSnapshots []core.UploadSnapshot) bool {
	if len(paths) != len(rePaths) || len(snapshots) != len(reSnapshots) {
		return false
	}
	for i := range paths {
		if !sameLocalPath(paths[i], rePaths[i]) {
			return false
		}
	}
	for i := range snapshots {
		a, b := snapshots[i], reSnapshots[i]
		if !sameLocalPath(a.SourcePath, b.SourcePath) || a.FileName != b.FileName || a.Size != b.Size || a.Type != b.Type {
			return false
		}
	}
	return true
}

// clearUploadedInput 在设置文件后出现失败/取消时尽力清空 input，避免返回失败
// 但页面仍能读取已赋值文件。
func clearUploadedInput(ev *fileChooserEvent) {
	if ev == nil || ev.Conn == nil || ev.BackendNodeID <= 0 || !ev.Conn.Alive() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadRollbackTimeout)
	defer cancel()
	if err := ev.Conn.Call(ctx, "DOM.setFileInputFiles", map[string]interface{}{
		"files":         []string{},
		"backendNodeId": ev.BackendNodeID,
	}, nil); err != nil {
		logf("browser: 回滚上传文件输入失败 node=%d: %v", ev.BackendNodeID, err)
	}
}

func (p *Page) fileChooserTargetValid(ev *fileChooserEvent) bool {
	if p == nil || ev == nil || ev.Conn == nil || !ev.Conn.Alive() {
		return false
	}
	if p.frames == nil {
		return true
	}
	p.frames.mu.Lock()
	defer p.frames.mu.Unlock()
	if ev.Session == nil {
		return false
	}
	if ev.Session == p.frames.root {
		if p.frames.root.conn == nil || !p.frames.root.conn.Alive() {
			return false
		}
	} else if !ev.Session.ready || ev.Session.conn == nil || !ev.Session.conn.Alive() {
		return false
	}
	state := p.frames.frames[ev.FrameID]
	return state != nil && state.LoaderID != "" && state.session == ev.Session
}

func cloneUploadMeta(meta map[string]string) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	out := make(map[string]string, len(meta))
	for k, v := range meta {
		out[k] = v
	}
	return out
}

func uploadContextError(parent, op context.Context, selector string, elapsed, timeout time.Duration) error {
	if parent != nil && parent.Err() != nil {
		return core.NewCanceled(uploadOp, selector, parent.Err())
	}
	if op != nil && op.Err() != nil {
		return core.NewTimeout(uploadOp, selector, elapsed, timeout)
	}
	var cause error
	if op != nil {
		cause = op.Err()
	}
	return core.NewUploadFailed(uploadOp, "上传操作被中断", cause)
}

// Upload 在触发元素前开启文件选择器拦截，等待 Page.fileChooserOpened 后先做
// 本地校验，再通过 DOM.setFileInputFiles 设置文件。trigger 按既有 Locator 语义
// 解析，因此严格模式、frame 与 shadow 作用域保持不变；隐藏 input 需由正常页面
// 控件触发（例如 fixture 的 #pick-hidden 按钮），而不是绕过 actionability 点击不可见元素。
func (p *Page) Upload(ctx context.Context, trigger core.Locator, files []string, opt core.UploadOptions) (result core.UploadResult, err error) {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	targetID, pageID, resolvedFrame := p.auditTarget("")
	defer func() {
		if err != nil {
			result.Artifacts = nil
			if len(result.Snapshots) == 0 && len(files) > 0 {
				result.Snapshots = p.collectBestEffortUploadSnapshots(files)
			}
		}
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(core.LocalFileUpload, start, uploadAuditResult(err), err, targetID, pageID, resolvedFrame)
		}
	}()

	if p == nil || p.engine == nil {
		return result, core.NewClosed(uploadOp, "页面")
	}
	if err = p.checkOpen(uploadOp); err != nil {
		return result, err
	}
	if err = p.requireCapability(uploadOp, "文件选择器上传", core.CapabilityFileUpload); err != nil {
		return result, err
	}
	loc, ok := trigger.(*Locator)
	if !ok || loc == nil || loc.page != p {
		return result, core.NewInvalidUpload(uploadOp, "触发定位器必须属于当前页面")
	}
	if len(files) == 0 {
		return result, core.NewInvalidUpload(uploadOp, "至少需要一个上传文件")
	}
	if opt.MaxFileSize < 0 {
		return result, core.NewInvalidUpload(uploadOp, "MaxFileSize 不能为负数（0 表示不限制）")
	}
	if opt.Timeout < 0 {
		return result, core.NewInvalidUpload(uploadOp, "Timeout 不能为负数（0 使用引擎 ActionTimeout）")
	}

	allowedTypes := normalizeUploadTypes(opt.AllowedTypes)
	allowedExtensions := normalizeUploadExtensions(opt.AllowedExtensions)
	paths, artifacts, snapshots, prepErr := p.prepareUploadFiles(files, allowedTypes, allowedExtensions, opt.MaxFileSize)
	result.Snapshots = snapshots
	if prepErr != nil {
		err = prepErr
		return result, err
	}
	result.Artifacts = artifacts

	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = p.engine.opts.Timeouts.Action
	}
	if timeout <= 0 {
		timeout = core.DefaultTimeouts().Action
	}
	opCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	p.uploadMu.Lock()
	defer p.uploadMu.Unlock()

	wait := p.beginFileChooserWait()
	defer p.endFileChooserWait(wait)
	if enableErr := wait.enableInitial(opCtx, p); enableErr != nil {
		if opCtx.Err() != nil {
			err = uploadContextError(ctx, opCtx, loc.raw, time.Since(start), timeout)
		} else {
			err = core.NewUploadFailed(uploadOp, "启用文件选择器拦截失败", enableErr)
		}
		return result, err
	}
	defer wait.disableAll(p)

	clickCh := make(chan error, 1)
	var (
		clickDone bool
		clickErr  error
		clickCtx  = withFileChooserWait(opCtx, wait)
	)
	meta := cloneUploadMeta(opt.Meta)
	go func() {
		clickCh <- loc.Click(clickCtx, core.ActionOptions{
			Timeout:  timeout,
			StepName: opt.StepName,
			Meta:     meta,
		})
	}()
	defer func() {
		if !clickDone {
			cancel()
			select {
			case cerr := <-clickCh:
				clickDone = true
				clickErr = cerr
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()

	var (
		chooser  *fileChooserEvent
		eventCh  = (<-chan fileChooserEvent)(wait.events)
		cancelCh = (<-chan struct{})(wait.cancel)
		doneCh   = (<-chan struct{})(p.done)
	)
	for chooser == nil {
		if clickDone && clickErr != nil {
			err = clickErr
			return result, err
		}
		select {
		case ev := <-eventCh:
			evCopy := ev
			chooser = &evCopy
			eventCh = nil
		case cerr := <-clickCh:
			clickDone = true
			clickErr = cerr
			clickCh = nil
		case <-cancelCh:
			err = core.NewDetached(uploadOp, loc.raw, "等待文件选择器期间页面发生导航或关闭")
			return result, err
		case <-doneCh:
			err = core.NewClosed(uploadOp, "页面")
			return result, err
		case <-opCtx.Done():
			if ctx.Err() != nil {
				err = core.NewCanceled(uploadOp, loc.raw, ctx.Err())
			} else if clickDone && clickErr == nil {
				err = core.NewUploadNoFileChooser(uploadOp, loc.raw, time.Since(start), timeout)
			} else {
				err = core.NewTimeout(uploadOp, loc.raw, time.Since(start), timeout)
			}
			return result, err
		}
	}

	if chooser.BackendNodeID <= 0 {
		err = core.NewInvalidUpload(uploadOp, "文件选择器事件缺少目标节点标识")
		return result, err
	}
	mode := core.FileChooserMode(chooser.Mode)
	if !mode.Valid() {
		err = core.NewInvalidUpload(uploadOp, "文件选择器事件缺少有效选择模式")
		return result, err
	}
	if chooser.FrameID != "" {
		resolvedFrame = chooser.FrameID
	}
	if mode == core.FileChooserSelectSingle && len(files) > 1 {
		err = core.NewUploadMultipleNotAllowed(uploadOp, len(files))
		return result, err
	}
	if !p.fileChooserTargetValid(chooser) {
		err = core.NewDetached(uploadOp, loc.raw, "文件选择器所属 frame/session 已失效")
		return result, err
	}

	// 预校验与真正设置文件之间隔着锁等待、actionability 和选择器事件等待；
	// 在发出 DOM 命令前重做一次路径/大小/类型校验，拒绝被替换或变化的来源。
	rePaths, reArtifacts, reSnapshots, reErr := p.prepareUploadFiles(files, allowedTypes, allowedExtensions, opt.MaxFileSize)
	if reErr != nil {
		result.Snapshots = reSnapshots
		err = reErr
		return result, err
	}
	if !uploadFilesUnchanged(paths, snapshots, rePaths, reSnapshots) {
		result.Snapshots = reSnapshots
		err = core.NewUploadFailed(uploadOp, "上传来源在设置文件前发生变化", nil)
		return result, err
	}
	paths, artifacts, snapshots = rePaths, reArtifacts, reSnapshots
	result.Snapshots = snapshots
	result.Artifacts = artifacts
	result.Mode = mode
	result.FrameID = chooser.FrameID

	// click 可能在等待选择器期间已经失败；先排空结果，避免给失败的动作设置文件。
	if !clickDone {
		select {
		case cerr := <-clickCh:
			clickDone = true
			clickErr = cerr
			clickCh = nil
		default:
		}
	}
	if clickDone && clickErr != nil {
		err = clickErr
		return result, err
	}
	if opCtx.Err() != nil {
		err = uploadContextError(ctx, opCtx, loc.raw, time.Since(start), timeout)
		return result, err
	}

	if callErr := chooser.Conn.Call(opCtx, "DOM.setFileInputFiles", map[string]interface{}{
		"files":         append([]string(nil), paths...),
		"backendNodeId": chooser.BackendNodeID,
	}, nil); callErr != nil {
		if opCtx.Err() != nil {
			clearUploadedInput(chooser)
		}
		if opCtx.Err() != nil {
			err = uploadContextError(ctx, opCtx, loc.raw, time.Since(start), timeout)
		} else {
			err = core.NewUploadFailed(uploadOp, "设置文件输入失败", callErr)
		}
		return result, err
	}

	if !clickDone {
		select {
		case cerr := <-clickCh:
			clickDone = true
			clickErr = cerr
		case <-doneCh:
			err = core.NewClosed(uploadOp, "页面")
			return result, err
		case <-cancelCh:
			err = core.NewDetached(uploadOp, loc.raw, "设置文件期间页面发生导航或关闭")
			return result, err
		case <-opCtx.Done():
			clearUploadedInput(chooser)
			if ctx.Err() != nil {
				err = core.NewCanceled(uploadOp, loc.raw, ctx.Err())
			} else {
				err = core.NewTimeout(uploadOp, loc.raw, time.Since(start), timeout)
			}
			return result, err
		}
	}
	if clickErr != nil {
		clearUploadedInput(chooser)
		err = clickErr
		return result, err
	}
	return result, nil
}
