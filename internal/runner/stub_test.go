package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
)

// stubEngine 包装 fake.Engine：记录 ContextOptions、实现 M3–M6 可选接口，供
// runner 单测覆盖步骤/断言/失败证据，而无需真实 Chromium。
type stubEngine struct {
	inner *fake.Engine

	mu              sync.Mutex
	seen            []core.ContextOptions
	created         int32
	closed          int32
	newContextErr   error
	newContextDelay time.Duration
	afterPage       func(*stubPage)
	pageSeq         int32
}

func newStubEngine() *stubEngine {
	return &stubEngine{inner: fake.New(core.EngineOptions{
		Capabilities: core.CapabilitiesM2 | core.CapabilitiesM3 | core.CapabilitiesM4 | core.CapabilitiesM5 | core.CapabilitiesM6,
		Timeouts: core.Timeouts{
			Locator:    150 * time.Millisecond,
			Action:     150 * time.Millisecond,
			Navigation: time.Second,
		},
	})}
}

func (e *stubEngine) Name() string                    { return "stub" }
func (e *stubEngine) Timeouts() core.Timeouts         { return e.inner.Timeouts() }
func (e *stubEngine) Contexts() []core.Context        { return nil }
func (e *stubEngine) Close(ctx context.Context) error { return e.inner.Close(ctx) }
func (e *stubEngine) SeenContexts() []core.ContextOptions {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]core.ContextOptions(nil), e.seen...)
}

func (e *stubEngine) NewContext(ctx context.Context, opt core.ContextOptions) (core.Context, error) {
	if e.newContextDelay > 0 {
		t := time.NewTimer(e.newContextDelay)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-t.C:
		}
	}
	if e.newContextErr != nil {
		return nil, e.newContextErr
	}
	e.mu.Lock()
	e.seen = append(e.seen, opt)
	e.mu.Unlock()
	atomic.AddInt32(&e.created, 1)
	c, err := e.inner.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		return nil, err
	}
	return &stubContext{eng: e, inner: c.(*fake.Context), opts: opt}, nil
}

type stubContext struct {
	eng   *stubEngine
	inner *fake.Context
	opts  core.ContextOptions

	mu     sync.Mutex
	pages  []*stubPage
	rules  []core.RouteRule
	closed bool
}

func (c *stubContext) Options() core.ContextOptions { return c.opts }

func (c *stubContext) Pages() []core.Page {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]core.Page, len(c.pages))
	for i, p := range c.pages {
		out[i] = p
	}
	return out
}

func (c *stubContext) NewPage(ctx context.Context, opt core.PageOptions) (core.Page, error) {
	raw, err := c.inner.NewPage(ctx, opt)
	if err != nil {
		return nil, err
	}
	n := atomic.AddInt32(&c.eng.pageSeq, 1)
	p := &stubPage{owner: c, inner: raw.(*fake.Page), seq: n, local: map[string]string{}, session: map[string]string{}, videoFrames: 2}
	c.mu.Lock()
	c.pages = append(c.pages, p)
	c.mu.Unlock()
	if c.eng.afterPage != nil {
		c.eng.afterPage(p)
	}
	return p, nil
}

func (c *stubContext) Close(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	atomic.AddInt32(&c.eng.closed, 1)
	return c.inner.Close(ctx)
}

func (c *stubContext) AddRoute(ctx context.Context, rule core.RouteRule) error {
	norm, err := rule.Normalize()
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.rules = append(c.rules, norm)
	c.mu.Unlock()
	return nil
}

func (c *stubContext) ClearRoutes(ctx context.Context) error {
	c.mu.Lock()
	c.rules = nil
	c.mu.Unlock()
	return nil
}

func (c *stubContext) Routes() []core.RouteRule {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]core.RouteRule(nil), c.rules...)
}

type stubPage struct {
	owner     *stubContext
	inner     *fake.Page
	seq       int32
	mu        sync.Mutex
	violation error

	uploadCalls   []UploadRecord
	downloadDir   string
	downloadWaits []core.DownloadWaitOptions
	downloads     []core.DownloadRecord
	pdfCalls      []core.PDFOptions

	local, session map[string]string
	storageStarted bool

	traceStarts  int
	traceRec     bool
	traceStopped bool
	harStarts    int
	harRec       bool
	harStopped   bool
	videoStarts  int
	videoRec     bool
	videoFrames  int

	// 测试可注入失败
	uploadErr, downloadErr, pdfErr            error
	traceStartErr, harStartErr, videoStartErr error
	traceFrames                               int
}

type UploadRecord struct {
	Files []string
	Opt   core.UploadOptions
}

func (p *stubPage) ID() string                                { return p.inner.ID() }
func (p *stubPage) URL() string                               { return p.inner.URL() }
func (p *stubPage) Title(ctx context.Context) (string, error) { return p.inner.Title(ctx) }
func (p *stubPage) Goto(ctx context.Context, url string, opt core.GotoOptions) error {
	return p.inner.Goto(ctx, url, opt)
}
func (p *stubPage) Reload(ctx context.Context, opt core.GotoOptions) error {
	return p.inner.Reload(ctx, opt)
}
func (p *stubPage) GoBack(ctx context.Context, opt core.GotoOptions) error {
	return p.inner.GoBack(ctx, opt)
}
func (p *stubPage) GoForward(ctx context.Context, opt core.GotoOptions) error {
	return p.inner.GoForward(ctx, opt)
}
func (p *stubPage) WaitForURL(ctx context.Context, pattern string, opt core.WaitOptions) error {
	return p.inner.WaitForURL(ctx, pattern, opt)
}
func (p *stubPage) Locator(selector string) core.Locator    { return p.inner.Locator(selector) }
func (p *stubPage) Frame(selector string) core.FrameLocator { return p.inner.Frame(selector) }
func (p *stubPage) Screenshot(ctx context.Context, opt core.ScreenshotOptions) ([]byte, error) {
	return p.inner.Screenshot(ctx, opt)
}
func (p *stubPage) On(eventType string, fn core.EventHandler) func() {
	return p.inner.On(eventType, fn)
}
func (p *stubPage) Close(ctx context.Context) error { return p.inner.Close(ctx) }

// ---- FileUploader ----
func (p *stubPage) Upload(ctx context.Context, trigger core.Locator, files []string, opt core.UploadOptions) (core.UploadResult, error) {
	if p.uploadErr != nil {
		return core.UploadResult{}, p.uploadErr
	}
	p.mu.Lock()
	p.uploadCalls = append(p.uploadCalls, UploadRecord{Files: append([]string(nil), files...), Opt: opt})
	p.mu.Unlock()
	res := core.UploadResult{Mode: core.FileChooserSelectSingle}
	for _, f := range files {
		res.Snapshots = append(res.Snapshots, core.UploadSnapshot{SourcePath: f, FileName: filepath.Base(f), Size: 1, Type: "text/plain"})
	}
	return res, nil
}

// ---- DownloadPage ----
func (p *stubPage) ConfigureDownload(ctx context.Context, opt core.DownloadOptions) error {
	if p.downloadErr != nil {
		return p.downloadErr
	}
	p.mu.Lock()
	p.downloadDir = opt.Directory
	p.mu.Unlock()
	return nil
}

func (p *stubPage) WaitForDownload(ctx context.Context, opt core.DownloadWaitOptions) (core.DownloadRecord, error) {
	p.mu.Lock()
	p.downloadWaits = append(p.downloadWaits, opt)
	p.mu.Unlock()
	rec := core.DownloadRecord{
		ID: "dl-1", FileName: "file.bin", Path: filepath.Join("C:/tmp", "file.bin"),
		Size: 16, SHA256: strings.Repeat("a", 64), CompletedAt: time.Now(),
	}
	if opt.FileName != "" {
		rec.FileName = opt.FileName
	}
	if opt.Size > 0 {
		rec.Size = opt.Size
	}
	p.mu.Lock()
	p.downloads = append(p.downloads, rec)
	p.mu.Unlock()
	return rec, nil
}

func (p *stubPage) Downloads() []core.DownloadRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]core.DownloadRecord(nil), p.downloads...)
}

func (p *stubPage) OnDownload(fn core.DownloadEventHandler) func() { return func() {} }

// ---- PDFPrinter ----
func (p *stubPage) PrintToPDF(ctx context.Context, opt core.PDFOptions) (core.PDFResult, error) {
	if p.pdfErr != nil {
		return core.PDFResult{}, p.pdfErr
	}
	p.mu.Lock()
	p.pdfCalls = append(p.pdfCalls, opt)
	p.mu.Unlock()
	data := []byte("%PDF-1.4 stub")
	if err := os.MkdirAll(filepath.Dir(opt.Path), 0o755); err != nil {
		return core.PDFResult{}, err
	}
	if err := os.WriteFile(opt.Path, data, 0o644); err != nil {
		return core.PDFResult{}, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	art, err := core.NewFileArtifact(core.ArtifactPDF, filepath.Clean(opt.Path), int64(len(data)), sha)
	if err != nil {
		return core.PDFResult{}, err
	}
	return core.PDFResult{Path: opt.Path, Size: int64(len(data)), SHA256: sha, Artifact: art}, nil
}

// ---- WebStoragePage ----
func (p *stubPage) storageCtxErr(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}
func (p *stubPage) LocalStorage(ctx context.Context) ([]core.KeyValue, error) {
	if err := p.storageCtxErr(ctx); err != nil {
		return nil, err
	}
	return sortedKV(p.local), nil
}
func (p *stubPage) SetLocalStorage(ctx context.Context, key, value string) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	p.local[key] = value
	return nil
}
func (p *stubPage) RemoveLocalStorage(ctx context.Context, key string) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	delete(p.local, key)
	return nil
}
func (p *stubPage) ClearLocalStorage(ctx context.Context) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	p.local = map[string]string{}
	return nil
}
func (p *stubPage) SessionStorage(ctx context.Context) ([]core.KeyValue, error) {
	if err := p.storageCtxErr(ctx); err != nil {
		return nil, err
	}
	return sortedKV(p.session), nil
}
func (p *stubPage) SetSessionStorage(ctx context.Context, key, value string) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	p.session[key] = value
	return nil
}
func (p *stubPage) RemoveSessionStorage(ctx context.Context, key string) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	delete(p.session, key)
	return nil
}
func (p *stubPage) ClearSessionStorage(ctx context.Context) error {
	if err := p.storageCtxErr(ctx); err != nil {
		return err
	}
	p.session = map[string]string{}
	return nil
}

func sortedKV(m map[string]string) []core.KeyValue {
	out := make([]core.KeyValue, 0, len(m))
	for k, v := range m {
		out = append(out, core.KeyValue{Name: k, Value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ---- TraceRecorder ----
func (p *stubPage) StartTrace(ctx context.Context, opt core.TraceOptions) error {
	if p.traceStartErr != nil {
		return p.traceStartErr
	}
	p.mu.Lock()
	p.traceStarts++
	p.traceRec = true
	p.traceStopped = false
	p.mu.Unlock()
	return nil
}
func (p *stubPage) StopTrace(ctx context.Context) (core.TraceSummary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.traceRec && !p.traceStopped {
		return core.TraceSummary{}, core.NewTraceFailed("trace", "未开始录制", nil)
	}
	p.traceRec = false
	p.traceStopped = true
	return core.TraceSummary{Steps: 1, Events: 1}, nil
}
func (p *stubPage) ExportTrace(ctx context.Context, opt core.TraceExportOptions) (core.TraceResult, error) {
	p.mu.Lock()
	stopped := p.traceStopped
	p.mu.Unlock()
	if !stopped {
		return core.TraceResult{}, core.NewTraceFailed("trace", "Trace 未停止", nil)
	}
	data := []byte("TRACE-STUB")
	if err := writeStubFile(opt.Path, data); err != nil {
		return core.TraceResult{}, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	art, err := core.NewFileArtifact(core.ArtifactTrace, filepath.Clean(opt.Path), int64(len(data)), sha)
	if err != nil {
		return core.TraceResult{}, err
	}
	return core.TraceResult{Path: opt.Path, Size: int64(len(data)), SHA256: sha, Artifact: art, Summary: core.TraceSummary{Steps: 1, Events: 1}}, nil
}

// ---- HARRecorder ----
func (p *stubPage) StartHAR(ctx context.Context, opt core.HAROptions) error {
	if p.harStartErr != nil {
		return p.harStartErr
	}
	p.mu.Lock()
	p.harStarts++
	p.harRec = true
	p.harStopped = false
	p.mu.Unlock()
	return nil
}
func (p *stubPage) StopHAR(ctx context.Context) (core.HARSummary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.harRec && !p.harStopped {
		return core.HARSummary{}, core.NewHarFailed("har", "未开始录制", nil)
	}
	p.harRec = false
	p.harStopped = true
	return core.HARSummary{Entries: 1, Pages: 1}, nil
}
func (p *stubPage) ExportHAR(ctx context.Context, opt core.HARExportOptions) (core.HARResult, error) {
	p.mu.Lock()
	stopped := p.harStopped
	p.mu.Unlock()
	if !stopped {
		return core.HARResult{}, core.NewHarFailed("har", "HAR 未停止", nil)
	}
	data := []byte("HAR-STUB")
	if err := writeStubFile(opt.Path, data); err != nil {
		return core.HARResult{}, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	art, err := core.NewFileArtifact(core.ArtifactHAR, filepath.Clean(opt.Path), int64(len(data)), sha)
	if err != nil {
		return core.HARResult{}, err
	}
	return core.HARResult{Path: opt.Path, Size: int64(len(data)), SHA256: sha, Artifact: art, Summary: core.HARSummary{Entries: 1, Pages: 1}}, nil
}

// ---- ScreencastRecorder ----
func (p *stubPage) StartScreencast(ctx context.Context, opt core.ScreencastOptions) error {
	if p.videoStartErr != nil {
		return p.videoStartErr
	}
	p.mu.Lock()
	p.videoStarts++
	p.videoRec = true
	p.mu.Unlock()
	return nil
}
func (p *stubPage) StopScreencast(ctx context.Context) (core.ScreencastSummary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.videoRec = false
	return core.ScreencastSummary{Format: "png", Frames: p.videoFrames, Bytes: 100, DurationMS: 10}, nil
}
func (p *stubPage) ExportScreencast(ctx context.Context, opt core.ScreencastExportOptions) (core.ScreencastResult, error) {
	data := []byte("VIDEO-STUB")
	if err := writeStubFile(opt.Path, data); err != nil {
		return core.ScreencastResult{}, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	return core.ScreencastResult{Path: opt.Path, Size: int64(len(data)), SHA256: sha, Summary: core.ScreencastSummary{Format: "png", Frames: p.videoFrames}}, nil
}

func writeStubFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

var _ core.Engine = (*stubEngine)(nil)
var _ core.Context = (*stubContext)(nil)
var _ core.Page = (*stubPage)(nil)
var _ core.FileUploader = (*stubPage)(nil)
var _ core.DownloadPage = (*stubPage)(nil)
var _ core.PDFPrinter = (*stubPage)(nil)
var _ core.WebStoragePage = (*stubPage)(nil)
var _ core.TraceRecorder = (*stubPage)(nil)
var _ core.HARRecorder = (*stubPage)(nil)
var _ core.ScreencastRecorder = (*stubPage)(nil)
var _ core.Router = (*stubContext)(nil)

var _ = errors.New
