//go:build windows

package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/browser/cdp"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

// SPEC-040：M2 回归套件（真实 Chromium 109）。
//
// 七组场景全部挂在 TestM2RegressionSuite 下，便于 -run 'TestM2' 在单次
// 浏览器进程内顺序执行；每条 AC 仍有独立子测试与失败定位。

func TestMain(m *testing.M) {
	code := m.Run()
	if m2BrowserSiteExePath != "" {
		_ = os.RemoveAll(filepath.Dir(m2BrowserSiteExePath))
	}
	os.Exit(code)
}

var (
	m2BrowserSiteOnce    sync.Once
	m2BrowserSiteExePath string
	m2BrowserSiteErr     error
)

func m2RepoRoot() string {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return ".." + string(filepath.Separator) + ".."
	}
	return root
}

// m2BrowserSiteExe 只构建一次 cmd/browsersite；-count=20 复用同一可执行文件。
func m2BrowserSiteExe(t *testing.T) string {
	t.Helper()
	m2BrowserSiteOnce.Do(func() {
		dir, err := os.MkdirTemp("", "w7h-m2-browsersite-")
		if err != nil {
			m2BrowserSiteErr = err
			return
		}
		exe := filepath.Join(dir, "browsersite.exe")
		cmd := exec.Command("go", "build", "-o", exe, "./cmd/browsersite")
		cmd.Dir = m2RepoRoot()
		out, err := cmd.CombinedOutput()
		if err != nil {
			_ = os.RemoveAll(dir)
			m2BrowserSiteErr = fmt.Errorf("构建 cmd/browsersite 失败：%v：%s", err, strings.TrimSpace(string(out)))
			return
		}
		m2BrowserSiteExePath = exe
	})
	if m2BrowserSiteErr != nil {
		t.Fatalf("SPEC-040 跨域用例准备失败：%v", m2BrowserSiteErr)
	}
	return m2BrowserSiteExePath
}

type m2LockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *m2LockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *m2LockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

const m2DualSiteHint = "请先启动 browsersite 双监听：go run ./cmd/browsersite -addr 127.0.0.1:18080 -alt 127.0.0.1:18081"

// m2DualSiteReady 是所有跨域用例的前置自检：
// 主监听必须是 127.0.0.1:18080，跨域监听必须是 127.0.0.1:18081，
// oopif.html 的 iframe 必须指向 http://localhost:18081/oopif-child.html。
func m2DualSiteReady() error {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	get := func(raw string) (string, error) {
		resp, err := client.Get(raw)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err != nil {
			return "", err
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("%s 返回 %s", raw, resp.Status)
		}
		return string(body), nil
	}
	mainHTML, err := get("http://127.0.0.1:18080/oopif.html")
	if err != nil {
		return fmt.Errorf("主监听 127.0.0.1:18080 不可用：%w", err)
	}
	if !strings.Contains(mainHTML, `src="http://localhost:18081/oopif-child.html"`) {
		return errors.New("主监听返回的 oopif.html 未指向跨域子站点 http://localhost:18081/oopif-child.html")
	}
	altHTML, err := get("http://127.0.0.1:18081/oopif-child.html")
	if err != nil {
		return fmt.Errorf("跨域监听 127.0.0.1:18081 不可用：%w", err)
	}
	if !strings.Contains(altHTML, `id="child-form"`) {
		return errors.New("跨域监听返回的 oopif-child.html 内容不正确")
	}
	altByHost, err := get("http://localhost:18081/oopif-child.html")
	if err != nil {
		return fmt.Errorf("跨域 origin http://localhost:18081 不可达：%w", err)
	}
	if !strings.Contains(altByHost, `id="child-form"`) {
		return errors.New("跨域 origin 返回的 oopif-child.html 内容不正确")
	}
	return nil
}

// startM2DualListener 启动（或复用）固定的 18080/18081 双监听；自检失败明确报错并给出提示。
func startM2DualListener(t *testing.T) string {
	t.Helper()
	const mainBase = "http://127.0.0.1:18080"
	if err := m2DualSiteReady(); err == nil {
		return mainBase
	} else {
		t.Logf("双监听尚未运行，尝试启动 cmd/browsersite（初始自检：%v）", err)
	}
	exe := m2BrowserSiteExe(t)
	root := filepath.Join(m2RepoRoot(), "testdata", "browsersite")
	cmd := exec.Command(exe, "-addr", "127.0.0.1:18080", "-alt", "127.0.0.1:18081", "-root", root)
	cmd.Dir = m2RepoRoot()
	output := &m2LockedBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("跨域用例需要 browsersite 双监听自检失败：启动失败：%v；%s", err, m2DualSiteHint)
	}
	waited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(waited)
	}()
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-waited:
		case <-time.After(3 * time.Second):
		}
	})

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := m2DualSiteReady(); err == nil {
			return mainBase
		}
		select {
		case <-waited:
			t.Fatalf("跨域用例需要 browsersite 双监听自检失败：进程提前退出（%v）；输出：%s；%s",
				waitErr, output.String(), m2DualSiteHint)
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("跨域用例需要 browsersite 双监听自检失败：等待 127.0.0.1:18080/18081 就绪超时；输出：%s；%s",
		output.String(), m2DualSiteHint)
	return ""
}

func newM2FixtureSite(t *testing.T) (*httptest.Server, *int32) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "context.html")); err != nil {
		t.Fatalf("缺少 context.html fixture：%v", err)
	}
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/cache-probe", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = fmt.Fprintf(w, "cache-%d", n)
	})
	mux.Handle("/", http.FileServer(http.Dir(root)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &hits
}

type m2ContextSnapshot struct {
	Cookie       string `json:"cookie"`
	LocalStorage string `json:"localStorage"`
	Permission   string `json:"permission"`
}

func m2WaitLocatorCount(ctx context.Context, p *page.Page, selector string, want int) error {
	deadline := time.Now().Add(5 * time.Second)
	var lastCount int
	var lastErr error
	for {
		n, err := p.Locator(selector).Count(ctx)
		if err == nil && n >= want {
			return nil
		}
		lastCount, lastErr = n, err
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 %s 就绪超时：count=%d（期望 >=%d），err=%v", selector, lastCount, want, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func m2NewPage(t *testing.T, ctx context.Context, c pwcore.Context, rawURL string) *page.Page {
	t.Helper()
	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: rawURL, WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage(%q): %v", rawURL, err)
	}
	p, ok := cp.(*page.Page)
	if !ok {
		t.Fatalf("NewPage 返回 %T，期望 *page.Page", cp)
	}
	if rawURL != "" {
		// Goto(load) 通过 readyState 判定完成；frameNavigated 事件由独立队列派发，
		// 在短窗口内可能尚未落入 frameRegistry，先等首个可定位点就绪再执行业务动作。
		if err := m2WaitLocatorCount(ctx, p, "body", 1); err != nil {
			t.Fatalf("页面 %q 尚未就绪：%v", rawURL, err)
		}
	}
	return p
}

func m2ProbeRefresh(t *testing.T, p *page.Page) m2ContextSnapshot {
	t.Helper()
	var snap m2ContextSnapshot
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.EvalJS(ctx, "window.__contextProbe.refresh()", &snap); err != nil {
		t.Fatalf("Context 探针刷新失败：%v", err)
	}
	return snap
}

func m2ProbeWriteBoth(t *testing.T, p *page.Page, value string) m2ContextSnapshot {
	t.Helper()
	var snap m2ContextSnapshot
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	expr := fmt.Sprintf("window.__contextProbe.writeBoth(%q)", value)
	if err := p.EvalJS(ctx, expr, &snap); err != nil {
		t.Fatalf("写入 Context 探针 %q 失败：%v", value, err)
	}
	return snap
}

func m2FetchCache(t *testing.T, p *page.Page, url string) string {
	t.Helper()
	var text string
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	expr := fmt.Sprintf(`(function(){return fetch(%q,{cache:'force-cache'}).then(function(r){if(!r.ok){throw new Error('HTTP '+r.status);}return r.text();}).then(function(t){window.__m2CacheValue=t;return t;});})()`, url)
	if err := p.EvalJS(ctx, expr, &text); err != nil {
		t.Fatalf("读取 cache-probe 失败：%v", err)
	}
	return text
}

func m2VisibleText(t *testing.T, p *page.Page, selector string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := p.Locator(selector).Text(ctx)
	if err != nil {
		t.Fatalf("读取 %s 文本失败：%v", selector, err)
	}
	return got
}

func m2DiffContextID(before, after []string) string {
	seen := make(map[string]bool, len(before))
	for _, id := range before {
		seen[id] = true
	}
	for _, id := range after {
		if !seen[id] {
			return id
		}
	}
	return ""
}

func m2CleanupContext(t *testing.T, c pwcore.Context) {
	t.Helper()
	t.Cleanup(func() {
		if c == nil {
			return
		}
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.Close(closeCtx); err != nil {
			t.Errorf("关闭 Context 失败：%v", err)
		}
	})
}

func m2CreateIsolatedContext(t *testing.T, ctx context.Context, eng *page.Engine, raw *cdp.Conn) (pwcore.Context, string) {
	t.Helper()
	before, err := raw.BrowserContexts(ctx)
	if err != nil {
		t.Fatalf("列举 BrowserContext 失败：%v", err)
	}
	c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("创建隔离 Context 失败：%v", err)
	}
	m2CleanupContext(t, c)
	after, err := raw.BrowserContexts(ctx)
	if err != nil {
		t.Fatalf("再次列举 BrowserContext 失败：%v", err)
	}
	id := m2DiffContextID(before, after)
	if id == "" {
		t.Fatal("未能识别新建隔离 Context 的 browserContextId")
	}
	return c, id
}

// TestM2RegressionSuite 覆盖 SPEC-040 的 7 组场景：
// Context 隔离、跨域 iframe、open shadow、closed shadow、句柄重试、能力缺失、并行。
func TestM2RegressionSuite(t *testing.T) {
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	site, cacheHits := newM2FixtureSite(t)
	dualMain := startM2DualListener(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine 启动失败：%v", err)
	}

	t.Run("ContextIsolation", func(t *testing.T) {
		raw, err := cdp.Dial(ctx, m.coreBaseURL, cdp.Options{})
		if err != nil {
			t.Fatalf("连接浏览器级 CDP 失败：%v", err)
		}
		t.Cleanup(func() { _ = raw.Close() })

		c1, id1 := m2CreateIsolatedContext(t, ctx, eng, raw)
		c2, _ := m2CreateIsolatedContext(t, ctx, eng, raw)

		// 仅给 Context A 授予 geolocation 权限，Context B 保持默认（prompt）。
		if err := raw.Call(ctx, "Browser.grantPermissions", map[string]interface{}{
			"permissions":      []string{"geolocation"},
			"browserContextId": id1,
		}, nil); err != nil {
			t.Fatalf("Browser.grantPermissions 失败：%v", err)
		}

		pA := m2NewPage(t, ctx, c1, site.URL+"/context.html?ctx=A")
		pB := m2NewPage(t, ctx, c2, site.URL+"/context.html?ctx=B")

		snapA := m2ProbeRefresh(t, pA)
		if snapA.Cookie != "" || snapA.LocalStorage != "" || snapA.Permission != "granted" {
			t.Fatalf("Context A 初始探针异常：%+v", snapA)
		}
		snapB := m2ProbeRefresh(t, pB)
		if snapB.Cookie != "" || snapB.LocalStorage != "" || snapB.Permission != "prompt" {
			t.Fatalf("Context B 初始探针异常（默认权限应隔离为 prompt）：%+v", snapB)
		}

		if got := m2ProbeWriteBoth(t, pA, "alpha"); got.Cookie != "alpha" || got.LocalStorage != "alpha" {
			t.Fatalf("Context A 写入后回显异常：%+v", got)
		}
		snapA = m2ProbeRefresh(t, pA)
		if snapA.Cookie != "alpha" || snapA.LocalStorage != "alpha" || snapA.Permission != "granted" {
			t.Fatalf("Context A 刷新后探针异常：%+v", snapA)
		}
		if got := m2VisibleText(t, pA, "#ctx-cookie"); got != "alpha" {
			t.Fatalf("Context A Cookie 可见值=%q，期望 alpha", got)
		}
		if got := m2VisibleText(t, pA, "#ctx-local"); got != "alpha" {
			t.Fatalf("Context A localStorage 可见值=%q，期望 alpha", got)
		}
		if got := m2VisibleText(t, pA, "#ctx-permission"); got != "granted" {
			t.Fatalf("Context A 权限可见值=%q，期望 granted", got)
		}

		// 同一 Context 内先写入 HTTP cache，再跨 Context 请求同一 URL。
		cacheURL := fmt.Sprintf("%s/cache-probe?case=%d", site.URL, time.Now().UnixNano())
		valA := m2FetchCache(t, pA, cacheURL)
		if hits := atomic.LoadInt32(cacheHits); hits != 1 {
			t.Fatalf("Context A 首次 cache 请求后服务端命中=%d，期望 1", hits)
		}
		if again := m2FetchCache(t, pA, cacheURL); again != valA {
			t.Fatalf("Context A 同 Context 缓存值变化：%q -> %q", valA, again)
		}
		if hits := atomic.LoadInt32(cacheHits); hits != 1 {
			t.Fatalf("Context A 同 Context 再次读取未命中缓存：服务端命中=%d，期望 1", hits)
		}

		// Context B 写入自己的值；初始不可见 A 的 Cookie/localStorage/cache/权限。
		snapB = m2ProbeRefresh(t, pB)
		if snapB.Cookie != "" || snapB.LocalStorage != "" || snapB.Permission != "prompt" {
			t.Fatalf("Context B 读取到 Context A 的状态：%+v", snapB)
		}
		valB := m2FetchCache(t, pB, cacheURL)
		if hits := atomic.LoadInt32(cacheHits); hits != 2 {
			t.Fatalf("Context B 未隔离缓存：服务端命中=%d，期望 2", hits)
		}
		if valB == valA {
			t.Fatalf("Context B 复用了 Context A 的缓存值 %q", valB)
		}
		if again := m2FetchCache(t, pB, cacheURL); again != valB {
			t.Fatalf("Context B 同 Context 缓存值变化：%q -> %q", valB, again)
		}
		if got := m2ProbeWriteBoth(t, pB, "beta"); got.Cookie != "beta" || got.LocalStorage != "beta" {
			t.Fatalf("Context B 写入后回显异常：%+v", got)
		}
		snapB = m2ProbeRefresh(t, pB)
		if snapB.Cookie != "beta" || snapB.LocalStorage != "beta" || snapB.Permission != "prompt" {
			t.Fatalf("Context B 写入后探针异常：%+v", snapB)
		}
		if got := m2VisibleText(t, pB, "#ctx-cookie"); got != "beta" {
			t.Fatalf("Context B Cookie 可见值=%q，期望 beta", got)
		}
		if got := m2VisibleText(t, pB, "#ctx-local"); got != "beta" {
			t.Fatalf("Context B localStorage 可见值=%q，期望 beta", got)
		}
		if got := m2VisibleText(t, pB, "#ctx-permission"); got != "prompt" {
			t.Fatalf("Context B 权限可见值=%q，期望 prompt", got)
		}

		// 刷新后各 Context 的值都仍在，且不会串到另一 Context。
		if err := pA.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Context A reload：%v", err)
		}
		if err := pB.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Context B reload：%v", err)
		}
		snapA = m2ProbeRefresh(t, pA)
		snapB = m2ProbeRefresh(t, pB)
		if snapA.Cookie != "alpha" || snapA.LocalStorage != "alpha" || snapA.Permission != "granted" {
			t.Fatalf("Context A reload 后状态异常：%+v", snapA)
		}
		if snapB.Cookie != "beta" || snapB.LocalStorage != "beta" || snapB.Permission != "prompt" {
			t.Fatalf("Context B reload 后状态异常：%+v", snapB)
		}
		if got := m2FetchCache(t, pA, cacheURL); got != valA {
			t.Fatalf("Context A reload 后缓存值=%q，期望 %q", got, valA)
		}
		if got := m2FetchCache(t, pB, cacheURL); got != valB {
			t.Fatalf("Context B reload 后缓存值=%q，期望 %q", got, valB)
		}
		if hits := atomic.LoadInt32(cacheHits); hits != 2 {
			t.Fatalf("刷新后缓存未保持隔离/命中：服务端命中=%d，期望 2", hits)
		}
	})

	t.Run("CrossOriginIframe", func(t *testing.T) {
		c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 失败：%v", err)
		}
		m2CleanupContext(t, c)
		p := m2NewPage(t, ctx, c, "")
		nav := make(chan pwcore.Event, 64)
		unsub := p.On("framenavigated", func(ev pwcore.Event) { nav <- ev })
		t.Cleanup(unsub)
		if err := p.Goto(ctx, dualMain+"/oopif.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开双监听 oopif.html 失败：%v", err)
		}

		iframeSrc, ok, err := p.Locator("#cross-frame").Attribute(ctx, "src")
		if err != nil || !ok {
			t.Fatalf("读取 #cross-frame src 失败：value=%q found=%t err=%v", iframeSrc, ok, err)
		}
		wantFrameURL := "http://localhost:18081/oopif-child.html"
		if iframeSrc != wantFrameURL {
			t.Fatalf("#cross-frame src=%q，期望 %q（需双监听 127.0.0.1:18080/18081）", iframeSrc, wantFrameURL)
		}

		// 等待 OOPIF 子目标自己的 frameNavigated；断言 TargetID/PageID/FrameID。
		var remote pwcore.Event
		deadline := time.NewTimer(10 * time.Second)
		defer deadline.Stop()
	waitNav:
		for {
			select {
			case ev := <-nav:
				if ev.PageID != p.ID() {
					t.Fatalf("OOPIF 事件 PageID=%q，期望主页面 %q：%+v", ev.PageID, p.ID(), ev)
				}
				if ev.URL != wantFrameURL {
					continue
				}
				targetID := ev.Data["targetId"]
				frameID := ev.Data["frameId"]
				if targetID == "" || frameID == "" || targetID == p.ID() {
					t.Fatalf("OOPIF 事件归属不完整：%+v", ev)
				}
				if frameID != targetID {
					t.Fatalf("OOPIF FrameID=%q 与 TargetID=%q 不一致：%+v", frameID, targetID, ev)
				}
				remote = ev
				break waitNav
			case <-deadline.C:
				t.Fatalf("等待跨域子 frame 导航事件超时（url=%s）", wantFrameURL)
			case <-ctx.Done():
				t.Fatalf("等待跨域子 frame 事件被取消：%v", ctx.Err())
			}
		}
		if remote.Data["targetId"] == remote.PageID {
			t.Fatalf("OOPIF TargetID 不应等于主页面 PageID：%+v", remote)
		}

		frame := p.Frame("#cross-frame")
		value := fmt.Sprintf("m2-iframe-%d", time.Now().UnixNano()%100000000)
		if n, err := frame.Locator("#child-input").Count(ctx); err != nil || n != 1 {
			t.Fatalf("跨域 #child-input Count=%d err=%v", n, err)
		}
		if err := frame.Locator("#child-input").Fill(ctx, value, pwcore.ActionOptions{}); err != nil {
			t.Fatalf("跨域 #child-input 填表失败：%v", err)
		}
		if err := frame.Locator("#child-btn").Click(ctx, pwcore.ActionOptions{}); err != nil {
			t.Fatalf("跨域 #child-btn 提交失败：%v", err)
		}
		if got, err := frame.Locator("#child-result").Text(ctx); err != nil || got != "submitted:"+value {
			t.Fatalf("跨域提交结果=%q err=%v，期望 submitted:%s", got, err, value)
		}
		var parentSubmitted interface{}
		if err := p.EvalJS(ctx, "typeof window.__childSubmitted", &parentSubmitted); err != nil {
			t.Fatalf("读取主文档状态失败：%v", err)
		}
		if got, _ := parentSubmitted.(string); got != "undefined" {
			t.Fatalf("子 frame 的表单状态出现在主文档：%v", parentSubmitted)
		}
	})

	t.Run("OpenShadow", func(t *testing.T) {
		c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 失败：%v", err)
		}
		m2CleanupContext(t, c)
		p := m2NewPage(t, ctx, c, site.URL+"/shadow.html")
		if err := p.Locator("#shadow-open-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("open shadow 按钮点击失败：%v", err)
		}
		if got := m2VisibleText(t, p, "#shadow-status"); got != "open root clicked" {
			t.Fatalf("open shadow 状态文案=%q，期望 open root clicked", got)
		}
		var clicks int
		if err := p.EvalJS(ctx, "window.__shadowClicks||0", &clicks); err != nil || clicks != 1 {
			t.Fatalf("open shadow 点击计数=%d err=%v，期望 1", clicks, err)
		}
	})

	t.Run("ClosedShadow", func(t *testing.T) {
		c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 失败：%v", err)
		}
		m2CleanupContext(t, c)
		p := m2NewPage(t, ctx, c, site.URL+"/shadow.html")
		if err := p.Locator("#shadow-closed-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("closed shadow 按钮点击失败：%v", err)
		}
		if got := m2VisibleText(t, p, "#shadow-status"); got != "closed root clicked" {
			t.Fatalf("closed shadow 状态文案=%q，期望 closed root clicked", got)
		}
		var clicks int
		if err := p.EvalJS(ctx, "window.__shadowClosedClicks||0", &clicks); err != nil || clicks != 1 {
			t.Fatalf("closed shadow 点击计数=%d err=%v，期望 1", clicks, err)
		}
	})

	t.Run("HandleRetry", func(t *testing.T) {
		c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 失败：%v", err)
		}
		m2CleanupContext(t, c)
		p := m2NewPage(t, ctx, c, site.URL+"/shadow.html")
		scope := []pwcore.ScopeStep{{Kind: "shadow", Selector: "#open-widget"}}
		loc := p.LocatorScoped("testid=shadow-open-btn", scope).(*page.Locator)
		h, err := loc.Resolve(ctx)
		if err != nil {
			t.Fatalf("Resolve 旧句柄失败：%v", err)
		}
		if !h.Valid() || h.SessionID == "" || h.FrameID == "" || h.LoaderID == "" || h.WorldID == 0 || h.ObjectID == "" {
			t.Fatalf("句柄归属字段不完整：%+v", h)
		}
		if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Reload 失败：%v", err)
		}
		invDeadline := time.Now().Add(5 * time.Second)
		for h.Valid() && time.Now().Before(invDeadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if h.Valid() {
			t.Fatal("Reload 后旧句柄未被导航事件置为失效")
		}
		if err := h.Click(ctx, pwcore.ActionOptions{Timeout: 2 * time.Second}); !pwcore.IsCode(err, pwcore.CodeDetached) {
			t.Fatalf("刷新后旧句柄应返回 detached，实际 %v", err)
		}
		var before int
		if err := p.EvalJS(ctx, "window.__shadowClicks||0", &before); err != nil || before != 0 {
			t.Fatalf("旧句柄失败不应产生点击：count=%d err=%v", before, err)
		}
		if err := m2WaitLocatorCount(ctx, p, "#shadow-title", 1); err != nil {
			t.Fatalf("刷新后页面尚未就绪：%v", err)
		}
		if err := p.LocatorScoped("testid=shadow-open-btn", scope).Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("刷新后重新定位并点击失败：%v", err)
		}
		var after int
		if err := p.EvalJS(ctx, "window.__shadowClicks||0", &after); err != nil || after != 1 {
			t.Fatalf("重新定位后点击次数=%d err=%v，期望 1", after, err)
		}
	})

	t.Run("AutoAttachDisabled", func(t *testing.T) {
		// 使用独立引擎 + 包装传输：把 Target.setAutoAttach 强制返回能力缺失，
		// 真实浏览器不会建立 OOPIF child session；页面/路由仍走真实 Chromium。
		var describeCalls int32
		base := &managerTransport{mgr: m, baseURL: m.coreBaseURL}
		tr := &m2NoAutoAttachTransport{managerTransport: base, routeCalls: &describeCalls}
		noAttachEngine := page.NewEngineWithGuardPolicy(coreEngineOptions(cfg), tr, m.guardSnapshot())
		t.Cleanup(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := noAttachEngine.Close(closeCtx); err != nil {
				t.Errorf("关闭 noAttachEngine 失败：%v", err)
			}
		})

		c, err := noAttachEngine.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 失败：%v", err)
		}
		m2CleanupContext(t, c)
		p := m2NewPage(t, ctx, c, dualMain+"/oopif.html")

		// 等跨域 iframe 文档加载进页面（即使未 auto-attach，主页面 load 仍会触发）。
		readyDeadline := time.Now().Add(10 * time.Second)
		for {
			var loaded bool
			if err := p.EvalJS(ctx, "document.getElementById('oopif-status').textContent.indexOf('cross frame loaded')>=0", &loaded); err == nil && loaded {
				break
			}
			if time.Now().After(readyDeadline) {
				t.Fatal("等待跨域 iframe 加载超时")
			}
			time.Sleep(50 * time.Millisecond)
		}

		// 在主文档放同 id 孪生按钮：若回退主文档，就会点到它。
		twin := `(function(){
			window.__m2MainTwinClicks=0;
			var b=document.createElement('button');
			b.id='child-btn'; b.type='button'; b.textContent='主文档孪生';
			b.addEventListener('click',function(){window.__m2MainTwinClicks++;});
			document.body.appendChild(b);
		})()`
		if err := p.EvalJS(ctx, twin, nil); err != nil {
			t.Fatalf("注入主文档孪生元素失败：%v", err)
		}
		atomic.StoreInt32(&describeCalls, 0)

		start := time.Now()
		err = p.Frame("#cross-frame").Locator("#child-btn").Click(ctx, pwcore.ActionOptions{
			Timeout: 5 * time.Second, SkipFailureArtifacts: true,
		})
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("关闭 auto-attach 后跨域 frame 动作应返回 unsupported_capability，实际成功")
		}
		pe, ok := pwcore.AsPwError(err)
		if !ok || pe.Code() != pwcore.CodeUnsupported || !pwcore.IsCode(err, pwcore.CodeUnsupported) {
			t.Fatalf("期望 unsupported_capability，实际 code/err：%v（%v）", pe, err)
		}
		if calls := atomic.LoadInt32(&describeCalls); calls != 1 {
			t.Fatalf("能力缺失不应重试 route：DOM.describeNode 调用=%d，期望 1（耗时 %s）", calls, elapsed)
		}
		var mainTwin int
		if err := p.EvalJS(ctx, "window.__m2MainTwinClicks||0", &mainTwin); err != nil || mainTwin != 0 {
			t.Fatalf("能力缺失不应回退主文档：twin clicks=%d err=%v", mainTwin, err)
		}
	})

	t.Run("Parallel", func(t *testing.T) {
		c1, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 1 失败：%v", err)
		}
		m2CleanupContext(t, c1)
		c2, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
		if err != nil {
			t.Fatalf("创建隔离 Context 2 失败：%v", err)
		}
		m2CleanupContext(t, c2)

		type m2Actor struct {
			tag      string
			p        *page.Page
			mu       sync.Mutex
			navs     []pwcore.Event
			consoles []pwcore.Event
		}
		var actors []*m2Actor
		for ci, c := range []pwcore.Context{c1, c2} {
			for pi := 0; pi < 2; pi++ {
				tag := fmt.Sprintf("ctx%dpage%d", ci, pi)
				p := m2NewPage(t, ctx, c, "")
				a := &m2Actor{tag: tag, p: p}
				p.On("framenavigated", func(ev pwcore.Event) {
					a.mu.Lock()
					a.navs = append(a.navs, ev)
					a.mu.Unlock()
				})
				p.On("console", func(ev pwcore.Event) {
					a.mu.Lock()
					a.consoles = append(a.consoles, ev)
					a.mu.Unlock()
				})
				actors = append(actors, a)
			}
		}

		const rounds = 5
		errCh := make(chan error, len(actors))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, a := range actors {
			wg.Add(1)
			go func(a *m2Actor) {
				defer wg.Done()
				<-start
				pageURL := site.URL + "/form.html?owner=" + a.tag
				if err := a.p.Goto(ctx, pageURL, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
					errCh <- fmt.Errorf("%s Goto: %w", a.tag, err)
					return
				}
				if err := m2WaitLocatorCount(ctx, a.p, "#name", 1); err != nil {
					errCh <- fmt.Errorf("%s 页面尚未就绪: %w", a.tag, err)
					return
				}
				for i := 0; i < rounds; i++ {
					val := fmt.Sprintf("%s-round%d", a.tag, i)
					if err := a.p.Locator("#name").Fill(ctx, val, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
						errCh <- fmt.Errorf("%s round %d Fill: %w", a.tag, i, err)
						return
					}
					if err := a.p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
						errCh <- fmt.Errorf("%s round %d Click: %w", a.tag, i, err)
						return
					}
					var current string
					if err := a.p.EvalJS(ctx, "document.getElementById('name').value", &current); err != nil {
						errCh <- fmt.Errorf("%s round %d 读取输入值: %w", a.tag, i, err)
						return
					}
					if current != val {
						errCh <- fmt.Errorf("%s round %d 动作结果归属错误：输入值=%q，期望 %q", a.tag, i, current, val)
						return
					}
					msg := fmt.Sprintf("m2-event:%s:%d", a.tag, i)
					if err := a.p.EvalJS(ctx, fmt.Sprintf("console.log(%q); true", msg), nil); err != nil {
						errCh <- fmt.Errorf("%s round %d console.log: %w", a.tag, i, err)
						return
					}
				}
				var finalVal string
				var clicks int
				if err := a.p.EvalJS(ctx, "document.getElementById('name').value", &finalVal); err != nil {
					errCh <- fmt.Errorf("%s 读取最终输入值: %w", a.tag, err)
					return
				}
				if finalVal != fmt.Sprintf("%s-round%d", a.tag, rounds-1) {
					errCh <- fmt.Errorf("%s 最终输入值=%q，期望属于本页", a.tag, finalVal)
					return
				}
				if err := a.p.EvalJS(ctx, "(window.__events||[]).filter(function(e){return e.type==='click'&&e.target==='login-btn'}).length", &clicks); err != nil {
					errCh <- fmt.Errorf("%s 读取点击计数: %w", a.tag, err)
					return
				}
				if clicks != rounds {
					errCh <- fmt.Errorf("%s 本页点击计数=%d，期望 %d", a.tag, clicks, rounds)
				}
			}(a)
		}
		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Error(err)
		}
		if t.Failed() {
			t.FailNow()
		}

		expectedConsoles := make(map[string]map[string]int, len(actors))
		for _, a := range actors {
			want := make(map[string]int, rounds)
			for i := 0; i < rounds; i++ {
				want[fmt.Sprintf("m2-event:%s:%d", a.tag, i)] = 1
			}
			expectedConsoles[a.tag] = want
		}
		// 等待每页 5 个不同的 console 事件至少各出现一次；精确计数在下方断言。
		consoleDeadline := time.Now().Add(5 * time.Second)
		for {
			all := true
			for _, a := range actors {
				a.mu.Lock()
				seen := make(map[string]int, len(a.consoles))
				for _, ev := range a.consoles {
					seen[ev.Message]++
				}
				a.mu.Unlock()
				for msg := range expectedConsoles[a.tag] {
					if seen[msg] == 0 {
						all = false
						break
					}
				}
				if !all {
					break
				}
			}
			if all || time.Now().After(consoleDeadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}

		otherTags := make([]string, len(actors))
		for i, a := range actors {
			otherTags[i] = a.tag
		}
		for _, a := range actors {
			a.mu.Lock()
			navs := append([]pwcore.Event(nil), a.navs...)
			consoles := append([]pwcore.Event(nil), a.consoles...)
			a.mu.Unlock()

			sawNav := false
			for _, ev := range navs {
				if ev.PageID != a.p.ID() {
					t.Errorf("%s 收到串号 nav：PageID=%q，本页=%q，URL=%q", a.tag, ev.PageID, a.p.ID(), ev.URL)
					continue
				}
				if strings.Contains(ev.URL, "/form.html?owner="+a.tag) {
					sawNav = true
					if ev.Data["targetId"] != a.p.ID() {
						t.Errorf("%s nav TargetID=%q，期望本页 PageID=%q", a.tag, ev.Data["targetId"], a.p.ID())
					}
					if ev.Data["frameId"] != a.p.ID() {
						t.Errorf("%s nav FrameID=%q，期望本页 %q", a.tag, ev.Data["frameId"], a.p.ID())
					}
				}
				for _, other := range otherTags {
					if other != a.tag && strings.Contains(ev.URL, "/form.html?owner="+other) {
						t.Errorf("%s 收到其他页面的导航事件：URL=%q", a.tag, ev.URL)
					}
				}
			}
			if !sawNav {
				t.Errorf("%s 未收到本页 form 导航事件（收到 %d 条导航）", a.tag, len(navs))
			}

			consoleCounts := make(map[string]int, rounds)
			testConsoles := 0
			for _, ev := range consoles {
				if ev.PageID != a.p.ID() {
					t.Errorf("%s 收到串号 console：PageID=%q，本页=%q，Message=%q", a.tag, ev.PageID, a.p.ID(), ev.Message)
				}
				if ev.Data["frameId"] != a.p.ID() {
					t.Errorf("%s console FrameID=%q，期望本页 %q；Message=%q", a.tag, ev.Data["frameId"], a.p.ID(), ev.Message)
				}
				if strings.HasPrefix(ev.Message, "m2-event:") {
					testConsoles++
					consoleCounts[ev.Message]++
				}
				ownPrefix := "m2-event:" + a.tag + ":"
				if !strings.Contains(ev.Message, ownPrefix) {
					t.Errorf("%s 收到不属于发起方的 console：Message=%q，期望包含 %q", a.tag, ev.Message, ownPrefix)
				}
				for _, other := range otherTags {
					if other != a.tag && strings.Contains(ev.Message, "m2-event:"+other+":") {
						t.Errorf("%s 收到其他页面的 console：Message=%q", a.tag, ev.Message)
					}
				}
			}
			if testConsoles != rounds {
				t.Errorf("%s m2-event console 事件数=%d，期望 %d", a.tag, testConsoles, rounds)
			}
			for msg := range expectedConsoles[a.tag] {
				if consoleCounts[msg] != 1 {
					t.Errorf("%s console 消息 %q 出现 %d 次，期望恰好 1 次", a.tag, msg, consoleCounts[msg])
				}
			}
		}
	})
}

// m2NoAutoAttachTransport 只用于 SPEC-040 AC-6：保留真实 Chromium 的页面、
// 表单和 CDP 通信，但屏蔽 Target.setAutoAttach，模拟能力关闭/缺失。
type m2NoAutoAttachTransport struct {
	*managerTransport
	routeCalls *int32
}

func (t *m2NoAutoAttachTransport) Dial(ctx context.Context, wsURL string) (page.Conn, error) {
	conn, err := t.managerTransport.Dial(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	return &m2NoAutoAttachConn{Conn: conn, routeCalls: t.routeCalls}, nil
}

type m2NoAutoAttachConn struct {
	page.Conn
	routeCalls *int32
}

func (c *m2NoAutoAttachConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	switch method {
	case "Target.setAutoAttach":
		return pwcore.NewUnsupported("auto_attach", "SPEC-040 强制关闭 auto-attach")
	case "DOM.describeNode":
		atomic.AddInt32(c.routeCalls, 1)
	}
	return c.Conn.Call(ctx, method, params, out)
}

func (c *m2NoAutoAttachConn) ChildSession(id string) page.Conn {
	if fs, ok := c.Conn.(page.FrameSessionConn); ok {
		if child := fs.ChildSession(id); child != nil {
			return &m2NoAutoAttachConn{Conn: child, routeCalls: c.routeCalls}
		}
	}
	return nil
}

func (c *m2NoAutoAttachConn) InstallGuard(policy page.GuardPolicy, onBlocked func(string)) error {
	if gi, ok := c.Conn.(page.GuardInstaller); ok {
		return gi.InstallGuard(policy, onBlocked)
	}
	return nil
}
