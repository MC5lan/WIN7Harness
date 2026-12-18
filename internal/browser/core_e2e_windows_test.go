//go:build windows

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/chromium"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// requireChromium109 要求本机可解析出 Chromium 109 运行时。
//
// 开发机缺运行时自动跳过；CI 设置 W7H_REQUIRE_BROWSER=1 后必须失败，
// 否则 "全绿 + 全 skip" 会把浏览器核心的验收标准完全架空。
func requireChromium109(t *testing.T) {
	t.Helper()
	if _, err := chromium.Resolve(chromium109Options("")); err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatalf("W7H_REQUIRE_BROWSER=1 但 Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
		}
		t.Skipf("Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
	}
}

func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "form.html")); err != nil {
		t.Fatalf("fixture 目录缺失：%v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(root)))
	t.Cleanup(srv.Close)
	return srv
}

func e2eManager(t *testing.T) *Manager {
	t.Helper()
	// 默认产物目录来自 LocalDataDir；测试改到临时 home，避免把失败证据写进用户目录。
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	profileDir := t.TempDir()
	m := &Manager{stopIdle: make(chan struct{}), profileDirOverride: profileDir}
	t.Cleanup(func() {
		m.CloseAll()
		if t.Failed() {
			for _, line := range core.RecentLogs() {
				if strings.Contains(line, "action_deadline") {
					t.Log(line)
				}
			}
		}
		// Chromium 的子进程可能比主进程晚几百毫秒退出，t.TempDir 的清理
		// 会因 Cookies/chrome_debug.log 仍被占用而失败。这里先带重试删掉：
		// 目录删掉后必须再保持一小段时间，否则残留进程会立刻把文件写回来。
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if err := os.RemoveAll(profileDir); err == nil {
				// 进程退出可能要十几秒（满载时），必须确认目录持续不存在，
				// 否则残留进程会在我们返回后把文件写回来。
				time.Sleep(time.Second)
				if _, err := os.Stat(profileDir); os.IsNotExist(err) {
					return
				}
			}
			time.Sleep(250 * time.Millisecond)
		}
	})
	return m
}

func e2eConfig() core.BrowserConfig {
	return core.BrowserConfig{
		Enabled:        true,
		Engine:         "chromium109",
		Mode:           "interactive",
		AllowedHosts:   []string{"127.0.0.1", "localhost"},
		IdleTimeoutSec: 120,
	}
}

func e2ePage(t *testing.T, srv *httptest.Server) (*Manager, *page.Page) {
	t.Helper()
	requireChromium109(t)
	m := e2eManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	p, err := m.CorePage(ctx, e2eConfig())
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	return m, p
}

// SPEC-027 AC-1/AC-2 的真实 Chromium 109 验收：selector 超时产出截图与 DOM 摘要。
func TestFailureArtifactsChromium109E2E(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.ArtifactsDir = t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto: %v", err)
	}

	err = p.Locator("#w7h-no-such-element").Click(ctx, pwcore.ActionOptions{Timeout: 500 * time.Millisecond})
	if err == nil {
		t.Fatal("不存在的 selector 应超时失败")
	}
	if !pwcore.IsCode(err, pwcore.CodeTimeout) {
		t.Fatalf("错误码不是 timeout：%v", err)
	}
	arts, ok := page.ArtifactsFromError(err)
	if !ok || arts == nil {
		t.Fatalf("错误未携带失败产物：%v", err)
	}
	st, serr := os.Stat(arts.ScreenshotPath)
	if serr != nil || st.Size() <= 0 {
		t.Fatalf("截图文件异常：path=%q err=%v", arts.ScreenshotPath, serr)
	}
	if !strings.Contains(arts.URL, "/form.html") || arts.Title == "" {
		t.Fatalf("URL/title 与页面不一致：url=%q title=%q", arts.URL, arts.Title)
	}
	if len(arts.DOMExcerpt) == 0 || len(arts.DOMExcerpt) > 8*1024 {
		t.Fatalf("DOM 摘要长度异常：%d", len(arts.DOMExcerpt))
	}
	if !strings.HasPrefix(arts.Dir, cfg.ArtifactsDir) {
		t.Fatalf("产物目录未落在配置 root：%q", arts.Dir)
	}

	// AC-1 的真实工具前置路径：InspectTarget 的 fail-closed 守卫先报 not_visible。
	if _, _, ierr := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "#w7h-no-such-element"}); ierr == nil {
		t.Fatal("InspectTarget 应对不存在的 selector fail closed")
	}
	guardArts := m.CaptureFailureArtifacts(cfg, "#w7h-no-such-element")
	if guardArts == nil || guardArts.ScreenshotPath == "error" {
		t.Fatalf("InspectTarget 前置失败未产出截图：%+v", guardArts)
	}

	// SPEC-027 重要修复：element 编号失效属于动作失败，必须归为 detached，
	// 工具层才会进入现有补抓分支。
	_, _, ierr := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", ElementID: 999999})
	if !pwcore.IsCode(ierr, pwcore.CodeDetached) {
		t.Fatalf("element 编号失效应为 detached，实际 %v", ierr)
	}
	if !IsBrowserError(ierr) {
		t.Fatalf("element 编号失效应被识别为浏览器动作错误：%v", ierr)
	}
	staleArts := m.CaptureFailureArtifacts(cfg, "")
	if staleArts == nil || staleArts.ScreenshotPath == "error" {
		t.Fatalf("element 编号失效未产出截图：%+v", staleArts)
	}
}

func evalValue[T any](t *testing.T, p *page.Page, expr string) T {
	t.Helper()
	var out T
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.EvalJS(ctx, expr, &out); err != nil {
		t.Fatalf("EvalJS(%s): %v", expr, err)
	}
	return out
}

// SPEC-021：九类选择器在真实页面上的定位、严格模式与幂等注入。
func TestCoreE2ESelectors(t *testing.T) {
	srv := fixtureServer(t)
	_, p := e2ePage(t, srv)
	ctx := context.Background()

	cases := []struct {
		sel  string
		want int
	}{
		{`role=button[name="登录"]`, 1},
		{"testid=login-btn", 1},
		{"text=登录", 1},
		{"css=#login-btn", 1},
		{"xpath=//button[@id='login-btn']", 1},
		{"label=姓名", 1},
		{"placeholder=请输入姓名", 1},
	}
	for _, tc := range cases {
		loc := p.Locator(tc.sel)
		got, err := loc.Count(ctx)
		if err != nil {
			t.Fatalf("%s Count: %v", tc.sel, err)
		}
		if got != tc.want {
			t.Fatalf("%s Count=%d，期望 %d", tc.sel, got, tc.want)
		}
	}

	// text= 只保留最深匹配：首个匹配不能是 <html>，点击落在按钮上。
	if err := p.Locator("text=登录").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("text=登录 点击失败：%v", err)
	}
	if last := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.target"); last != "login-btn" {
		t.Fatalf("text= 点击目标错误：%q", last)
	}

	// AC-2：role=button[name=登录] 与 css 命中同一元素。
	button := p.Locator(`role=button[name="登录"]`)
	if err := button.Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("role 点击失败：%v", err)
	}
	if last := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.target"); last != "login-btn" {
		t.Fatalf("role 点击目标错误：%q", last)
	}

	// AC-3：多匹配报严格模式，nth/first/last 精确定位。
	items := p.Locator("css=.row > label")
	if _, err := items.Count(ctx); err != nil {
		t.Fatal(err)
	}
	err := items.Click(ctx, pwcore.ActionOptions{})
	if !pwcore.IsCode(err, pwcore.CodeStrictMode) {
		t.Fatalf("多匹配应报 strict_mode_violation，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "命中") {
		t.Fatalf("严格模式错误应含数量：%v", err)
	}

	// AC-4：连续注入两次版本与函数身份不变。
	ev := evalAdapter{p: p}
	first, err := locator.Ensure(ctx, ev)
	if err != nil {
		t.Fatal(err)
	}
	before := evalValue[string](t, p, "String(window.__w7h_sel.findAll)")
	second, err := locator.Ensure(ctx, ev)
	if err != nil {
		t.Fatal(err)
	}
	after := evalValue[string](t, p, "String(window.__w7h_sel.findAll)")
	if second.Injected || first.Version != second.Version || before != after {
		t.Fatalf("注入非幂等：first=%+v second=%+v", first, second)
	}

	// AC-5：testid 命中 open shadow root。
	if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	shadow := p.Locator("testid=shadow-open-btn")
	if n, err := shadow.Count(ctx); err != nil || n != 1 {
		t.Fatalf("shadow testid Count=%d err=%v", n, err)
	}
	if err := shadow.Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("shadow 点击失败：%v", err)
	}
	if got := evalValue[int](t, p, "window.__shadowClicks"); got != 1 {
		t.Fatalf("shadow 点击次数=%d", got)
	}
}

// SPEC-022：遮挡、慢加载、动画稳定、opacity 与自动滚动。
func TestCoreE2EActionability(t *testing.T) {
	srv := fixtureServer(t)
	_, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// AC-1：遮罩时返回 ErrBlocked，移除遮罩后自动通过。
	if err := p.Goto(ctx, srv.URL+"/blocked.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	err := p.Locator("#target").Click(ctx, pwcore.ActionOptions{Timeout: 1500 * time.Millisecond})
	if !pwcore.IsCode(err, pwcore.CodeBlocked) {
		t.Fatalf("应报 element_blocked，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "overlay") && !strings.Contains(err.Error(), "遮罩") {
		t.Fatalf("遮挡错误应包含遮挡物：%v", err)
	}
	if err := p.EvalJS(ctx, "window.__removeOverlay()", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#target").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("移除遮罩后点击失败：%v", err)
	}
	if got := evalValue[bool](t, p, "window.__targetClicked"); !got {
		t.Fatal("target 未被点击")
	}

	// AC-2：1500ms 后出现的按钮在 LocatorTimeout 内命中。
	if err := p.Goto(ctx, srv.URL+"/slow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#late-btn").Click(ctx, pwcore.ActionOptions{Timeout: 4 * time.Second}); err != nil {
		t.Fatalf("慢加载按钮点击失败：%v", err)
	}
	if got := evalValue[bool](t, p, "window.__lateClicked"); !got {
		t.Fatal("迟到按钮未被点击")
	}

	// AC-3：动画期间等待稳定，结束后点击成功（用页面状态断言，不用墙钟）。
	if err := p.Goto(ctx, srv.URL+"/animated.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#mover").Click(ctx, pwcore.ActionOptions{Timeout: 4 * time.Second}); err != nil {
		t.Fatalf("动画元素点击失败：%v", err)
	}
	if done := evalValue[bool](t, p, "window.__animationDone"); !done {
		t.Fatal("点击时动画应已结束")
	}

	// AC-5：视口外元素自动滚动后点击。
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#far-btn").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("视口外按钮点击失败：%v", err)
	}
	if last := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.target"); last != "far-btn" {
		t.Fatalf("视口外点击目标错误：%q", last)
	}

	// AC-4：display/visibility/opacity 判定。
	for _, style := range []string{"opacity:0", "display:none", "visibility:hidden"} {
		if err := p.EvalJS(ctx, "document.getElementById('login-btn').style.cssText='"+style+"'", nil); err != nil {
			t.Fatal(err)
		}
		// 700ms 是两阶段共享的总预算：在 4 核 CI 上光解析元素/捕获句柄就可能耗尽，
		// 第二阶段一次 actionability 采样都来不及做，最终报裸 timeout 而不是 not_visible。
		// 这里放宽到 3s，保证至少采到几次，失败分类仍是 not_visible。
		err := p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Timeout: 3 * time.Second})
		if !pwcore.IsCode(err, pwcore.CodeNotVisible) {
			t.Fatalf("%s 应报 not_visible，实际 %v", style, err)
		}
	}
	if err := p.EvalJS(ctx, "document.getElementById('login-btn').style.cssText=''", nil); err != nil {
		t.Fatal(err)
	}

	// AC-6：等待期间元素被移除 → Detached 而非超时。
	if err := p.EvalJS(ctx, "document.getElementById('login-btn').style.display='none';setTimeout(function(){var el=document.getElementById('login-btn');if(el)el.remove();},250)", nil); err != nil {
		t.Fatal(err)
	}
	err = p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Timeout: 3 * time.Second})
	if !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("移除后应报 detached，实际 %v", err)
	}
}

// SPEC-023：点击变体、输入、键盘、select、check。
func TestCoreE2EActions(t *testing.T) {
	srv := fixtureServer(t)
	_, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// AC-2：中键触发 auxclick（button===1）。
	if err := p.Locator("#rightclick").Click(ctx, pwcore.ActionOptions{Button: pwcore.ButtonMiddle}); err != nil {
		t.Fatal(err)
	}
	if typ := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.type"); typ != "auxclick" {
		t.Fatalf("中键事件=%q，期望 auxclick", typ)
	}
	if button := evalValue[int](t, p, "window.__lastEvent && window.__lastEvent.button"); button != 1 {
		t.Fatalf("auxclick button=%d，期望 1", button)
	}

	// AC-1：右键触发 contextmenu。
	if err := p.Locator("#rightclick").Click(ctx, pwcore.ActionOptions{Button: pwcore.ButtonRight}); err != nil {
		t.Fatal(err)
	}
	if typ := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.type"); typ != "contextmenu" {
		t.Fatalf("右键事件=%q，期望 contextmenu", typ)
	}

	// AC-3：双击触发 dblclick，clickCount 序列 1,2。
	if err := p.Locator("#dblclick").Click(ctx, pwcore.ActionOptions{ClickCount: 2}); err != nil {
		t.Fatal(err)
	}
	if typ := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.type"); typ != "dblclick" {
		t.Fatalf("双击事件=%q", typ)
	}
	if detail := evalValue[int](t, p, "window.__lastEvent && window.__lastEvent.detail"); detail != 2 {
		t.Fatalf("dblclick detail=%d，期望 2", detail)
	}

	// AC-5：相对坐标命中左上角附近。
	if err := p.Locator("#rightclick").Click(ctx, pwcore.ActionOptions{Position: &pwcore.Position{X: 5, Y: 5}}); err != nil {
		t.Fatal(err)
	}
	move := evalValue[map[string]float64](t, p, "window.__moveXY")
	if move == nil || move["x"] < 0 || move["x"] > 16 || move["y"] < 0 || move["y"] > 16 {
		t.Fatalf("相对坐标命中异常：%+v", move)
	}

	// AC-6：受控输入框 fill 后框架状态与 DOM 一致。
	if err := p.Locator("#controlled").Fill(ctx, "abc", pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if state := evalValue[string](t, p, "window.__controlledState"); state != "ABC" {
		t.Fatalf("受控状态=%q，期望 ABC", state)
	}
	if val := evalValue[string](t, p, "(document.getElementById('controlled')||{}).value"); val != "ABC" {
		t.Fatalf("受控 DOM 值=%q", val)
	}

	// AC-7：type 逐字符输入 20 字符，keydown 次数正确。
	if err := p.EvalJS(ctx, "window.__events=[];window.__lastEvent=null", nil); err != nil {
		t.Fatal(err)
	}
	text := "abcdefghij0123456789"
	if err := p.Locator("#name").Type(ctx, text, pwcore.ActionOptions{Delay: 5 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	keydowns := evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='keydown'}).length")
	if keydowns != len([]rune(text)) {
		t.Fatalf("keydown 次数=%d，期望 %d", keydowns, len([]rune(text)))
	}
	if val := evalValue[string](t, p, "(document.getElementById('name')||{}).value"); val != text {
		t.Fatalf("type 后值=%q", val)
	}

	// AC-8：select byLabel / byIndex / byValue。
	if err := p.Locator("#city").Select(ctx, pwcore.SelectOptions{Labels: []string{"北京"}}, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if v := evalValue[string](t, p, "(document.getElementById('city')||{}).value"); v != "bj" {
		t.Fatalf("byLabel 结果=%q", v)
	}
	if err := p.Locator("#city").Select(ctx, pwcore.SelectOptions{Indexes: []int{2}}, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if v := evalValue[string](t, p, "(document.getElementById('city')||{}).value"); v != "sh" {
		t.Fatalf("byIndex 结果=%q", v)
	}
	if err := p.Locator("#city").Select(ctx, pwcore.SelectOptions{Values: []string{"gz"}}, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}

	// AC-9：check 幂等，不产生重复 change。
	if err := p.EvalJS(ctx, "window.__events=[]", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#agree").Check(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#agree").Check(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	changes := evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='change'&&e.target==='agree'}).length")
	if changes != 1 {
		t.Fatalf("重复 check 的 change 次数=%d，期望 1", changes)
	}
	if err := p.Locator("#agree").Uncheck(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if checked := evalValue[bool](t, p, "(document.getElementById('agree')||{}).checked"); checked {
		t.Fatal("uncheck 后仍勾选")
	}
}

// SPEC-027 重要修复：legacy select 失败在 ActCore 里只能产生一个产物目录，
// 不能在 perform 已抓取后再抓一次。
func TestCoreE2ELegacySelectFailureArtifactsOnce(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	cfg.ArtifactsDir = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	_, err = m.ActCore(ctx, cfg, ActRequest{Action: "select", Selector: "#city", Text: "不存在的选项"})
	if !pwcore.IsCode(err, pwcore.CodeInvalidSelector) {
		t.Fatalf("select 无匹配应报 invalid_selector，实际 %v", err)
	}
	arts, ok := page.ArtifactsFromError(err)
	if !ok || arts == nil {
		t.Fatalf("select 失败未携带产物：%v", err)
	}
	if got := countArtifactDirs(cfg.ArtifactsDir); got != 1 {
		t.Fatalf("select 失败产物目录数=%d，期望 1（dir=%s）", got, arts.Dir)
	}
}

func countArtifactDirs(root string) int {
	days, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, day := range days {
		if !day.IsDir() {
			continue
		}
		subs, err := os.ReadDir(filepath.Join(root, day.Name()))
		if err != nil {
			continue
		}
		for _, sub := range subs {
			if sub.IsDir() {
				count++
			}
		}
	}
	return count
}

// SPEC-026 兼容：旧 browser_act select 的 label/value/子串单遍历语义。
func TestCoreE2ELegacySelect(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 模拟已注入 v3 的旧页面，并追加一个与“北京”的 value 冲突的 option：
	// 旧实现按文档顺序会选中“北京”（value=bj），不能先做全局 label 精确匹配。
	if err := p.EvalJS(ctx, `(function(){
  window.__w7h_sel={version:3};
  var c=document.getElementById('city');
  var o=document.createElement('option');
  o.value='label-bj'; o.text='bj'; c.appendChild(o);
  window.__events=[];
})()`, nil); err != nil {
		t.Fatal(err)
	}
	if v := evalValue[int](t, p, "(window.__w7h_sel||{}).version"); v != 3 {
		t.Fatalf("旧页面版本模拟失败：%d", v)
	}

	cityValue := func() string {
		return evalValue[string](t, p, "(document.getElementById('city')||{}).value")
	}
	resetEvents := func() {
		if err := p.EvalJS(ctx, "window.__events=[]", nil); err != nil {
			t.Fatal(err)
		}
	}
	eventCount := func(kind string) int {
		return evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='"+kind+"'&&e.target==='city'}).length")
	}
	assertEvents := func(wantChange, wantInput int) {
		t.Helper()
		if got := eventCount("change"); got != wantChange {
			t.Fatalf("legacy select change 次数=%d，期望 %d", got, wantChange)
		}
		if got := eventCount("input"); got != wantInput {
			t.Fatalf("legacy select input 次数=%d，期望 %d", got, wantInput)
		}
	}

	// 子串：海 → 上海。
	resetEvents()
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "select", Selector: "#city", Text: "海"}); err != nil {
		t.Fatalf("子串选择失败：%v", err)
	}
	if v := cityValue(); v != "sh" {
		t.Fatalf("子串选择结果=%q，期望 sh", v)
	}
	assertEvents(1, 0)

	// 文档顺序：bj 同时命中“北京”的 value 和追加 option 的 text，必须选前者。
	resetEvents()
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "select", Selector: "#city", Text: "bj"}); err != nil {
		t.Fatalf("value 精确选择失败：%v", err)
	}
	if v := cityValue(); v != "bj" {
		t.Fatalf("value 冲突选择结果=%q，期望 bj（文档顺序优先）", v)
	}
	assertEvents(1, 0)

	// 精确文本。
	resetEvents()
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "select", Selector: "#city", Text: "北京"}); err != nil {
		t.Fatalf("文本精确选择失败：%v", err)
	}
	if v := cityValue(); v != "bj" {
		t.Fatalf("文本精确选择结果=%q，期望 bj", v)
	}
	assertEvents(1, 0)

	// 精确 value。
	resetEvents()
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "select", Selector: "#city", Text: "gz"}); err != nil {
		t.Fatalf("value 选择失败：%v", err)
	}
	if v := cityValue(); v != "gz" {
		t.Fatalf("value 选择结果=%q，期望 gz", v)
	}
	assertEvents(1, 0)

	// 无匹配：invalid_selector，且不改变选中值/不派发事件。
	resetEvents()
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "select", Selector: "#city", Text: "不存在的选项"}); !pwcore.IsCode(err, pwcore.CodeInvalidSelector) {
		t.Fatalf("无匹配应报 invalid_selector，实际 %v", err)
	}
	if v := cityValue(); v != "gz" {
		t.Fatalf("失败后选中值被改变：%q", v)
	}
	assertEvents(0, 0)

	// 标准 Locator.Select 的 input + change 语义不受 legacy 影响。
	resetEvents()
	if err := p.Locator("#city").Select(ctx, pwcore.SelectOptions{Labels: []string{"北京"}}, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("标准 Select 回归失败：%v", err)
	}
	if v := cityValue(); v != "bj" {
		t.Fatalf("标准 Select 结果=%q，期望 bj", v)
	}
	if got := eventCount("input"); got != 1 {
		t.Fatalf("标准 Select input 次数=%d，期望 1", got)
	}
	if got := eventCount("change"); got != 1 {
		t.Fatalf("标准 Select change 次数=%d，期望 1", got)
	}

	// The page's legacy v3 global must remain isolated from the selector engine.
	if v := evalValue[int](t, p, "(window.__w7h_sel||{}).version"); v != 3 {
		t.Fatalf("selector engine modified the page's legacy global: %d", v)
	}
}

// SPEC-026 兼容：无稳定属性且结构路径超过 4 段的元素，仍可用编号动作。
func TestCoreE2EDeepElementRef(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 动态构造三组 DOM：十几段（普通深层）、64 段（边界）、超过上限。
	if err := p.EvalJS(ctx, `(function(){
  window.__deepClicks=0; window.__tooDeepClicks=0; window.__edgeClicks=0;
  function chain(depth,text,counter){
    var host=document.createElement('div');
    var cur=host;
    for(var i=0;i<depth;i++){var d=document.createElement('div');cur.appendChild(d);cur=d;}
    var b=document.createElement('button');
    b.type='button'; b.textContent=text;
    b.addEventListener('click',function(){window[counter]=(window[counter]||0)+1;});
    cur.appendChild(b);
    document.body.insertBefore(host,document.body.firstChild);
  }
  chain(12,'深层目标','__deepClicks');
  chain(61,'边界目标','__edgeClicks');
  chain(70,'超深目标','__tooDeepClicks');
})()`, nil); err != nil {
		t.Fatal(err)
	}

	obs, err := m.ObserveCore(ctx, e2eConfig(), ObserveOptions{IncludeElements: true, MaxChars: 12000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	var deepID, tooDeepID, edgeID int
	var deepStable, tooDeepStable, edgeStable string
	for _, el := range obs.Snapshot.Elements {
		switch el.Label {
		case "深层目标":
			deepID, deepStable = el.ID, el.Stable
		case "边界目标":
			edgeID, edgeStable = el.ID, el.Stable
		case "超深目标":
			tooDeepID, tooDeepStable = el.ID, el.Stable
		}
	}
	if deepID == 0 || tooDeepID == 0 || edgeID == 0 {
		t.Fatalf("观察结果缺少深层元素：deep=%d edge=%d tooDeep=%d", deepID, edgeID, tooDeepID)
	}
	if deepStable == "" || strings.Count(deepStable, ">") < 4 {
		t.Fatalf("深层元素未生成超过 4 段的结构路径：%q", deepStable)
	}
	if edgeStable == "" || strings.Count(edgeStable, ">") != 63 {
		t.Fatalf("64 段边界应生成完整路径，实际 %q", edgeStable)
	}
	if tooDeepStable != "" {
		t.Fatalf("超过 64 段不应生成截断路径，实际 %q", tooDeepStable)
	}

	if res, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", ElementID: deepID}); err != nil {
		t.Fatalf("深层元素编号点击失败：%v", err)
	} else if res.Message == "" {
		t.Fatal("缺少返回消息")
	}
	if clicks := evalValue[int](t, p, "window.__deepClicks||0"); clicks != 1 {
		t.Fatalf("深层元素点击次数=%d，期望 1（稳定选择器=%q）", clicks, deepStable)
	}

	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", ElementID: edgeID}); err != nil {
		t.Fatalf("64 段边界元素点击失败：%v", err)
	}
	if clicks := evalValue[int](t, p, "window.__edgeClicks||0"); clicks != 1 {
		t.Fatalf("64 段边界元素点击次数=%d，期望 1", clicks)
	}

	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", ElementID: tooDeepID}); !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("超深元素应报 detached，实际 %v", err)
	}
	if clicks := evalValue[int](t, p, "window.__tooDeepClicks||0"); clicks != 0 {
		t.Fatalf("超深元素不应被点击，实际 %d 次", clicks)
	}
}

// SPEC-024：多 Page、popup、dialog、事件与关闭后 Detached。
func TestCoreE2EMultiPage(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// AC-7：console.error 进入 Observer 事件。
	got := make(chan pwcore.Event, 8)
	p.On("console", func(ev pwcore.Event) { got <- ev })
	if err := p.EvalJS(ctx, "console.error('boom-console')", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-got:
		if ev.Data["level"] != "error" {
			t.Fatalf("console level=%q", ev.Data["level"])
		}
	case <-time.After(10 * time.Second):
		t.Fatal("未收到 console 事件")
	}

	// AC-4/5/6：dialog 默认 dismiss、confirm accept、prompt 填值。
	if err := p.Goto(ctx, srv.URL+"/dialog.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.Locator("#btn-alert").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if res := evalValue[map[string]interface{}](t, p, "window.__dialogResult"); res == nil {
		t.Fatal("alert 后页面未继续执行（可能被弹窗挂起）")
	}

	if err := p.Locator("#btn-confirm").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if res := evalValue[bool](t, p, "window.__confirmResult"); res {
		t.Fatal("默认 confirm 应 dismiss（false）")
	}
	// AC-6：未注册 handler 时 prompt 默认 dismiss，页面得到 null。
	if err := p.Locator("#btn-prompt").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if res := evalValue[string](t, p, "String(window.__promptResult)"); res != "null" {
		t.Fatalf("默认 prompt 应返回 null，实际 %q", res)
	}
	p.OnDialog(func(info page.DialogInfo) page.DialogDecision {
		if info.Type == "confirm" {
			return page.DialogDecision{Accept: true}
		}
		return page.DialogDecision{Accept: true, PromptText: "北京"}
	})
	if err := p.Locator("#btn-confirm").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if res := evalValue[bool](t, p, "window.__confirmResult"); !res {
		t.Fatal("handler 后 confirm 应 accept（true）")
	}
	if err := p.Locator("#btn-prompt").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	if res := evalValue[string](t, p, "String(window.__promptResult)"); res != "北京" {
		t.Fatalf("prompt 结果=%q", res)
	}

	// AC-3：popup 自动出现在页面列表，并带 opener。
	if err := p.Goto(ctx, srv.URL+"/popup.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	popupCh := make(chan pwcore.Event, 1)
	p.On("popup", func(ev pwcore.Event) { popupCh <- ev })
	before := len(m.CoreEnginePages())
	if err := p.Locator("#open-popup").Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var popupID string
	for time.Now().Before(deadline) {
		pages := m.CoreEnginePages()
		if len(pages) > before {
			for _, cand := range pages {
				if cand.ID() != p.ID() {
					popupID = cand.ID()
				}
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if popupID == "" {
		t.Fatal("popup 未出现在页面列表")
	}
	select {
	case ev := <-popupCh:
		if ev.Data["opener"] != p.ID() {
			t.Fatalf("popup opener=%q，期望 %q", ev.Data["opener"], p.ID())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("未收到 popup 事件")
	}

	// AC-2：Ctrl+点击同样打开新 page。
	beforeCtrl := len(m.CoreEnginePages())
	if err := p.Locator("#open-popup").Click(ctx, pwcore.ActionOptions{Modifiers: []pwcore.Modifier{pwcore.ModControl}}); err != nil {
		t.Fatal(err)
	}
	ctrlDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(ctrlDeadline) && len(m.CoreEnginePages()) <= beforeCtrl {
		time.Sleep(100 * time.Millisecond)
	}
	if len(m.CoreEnginePages()) <= beforeCtrl {
		t.Fatal("Ctrl+点击未打开新 page")
	}

	// AC-2：关闭 page 后操作返回 Detached。
	if err := p.Close(ctx); err != nil {
		t.Fatal(err)
	}
	err := p.Locator("#name").Click(ctx, pwcore.ActionOptions{})
	if !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("关闭后应 detached，实际 %v", err)
	}
}

// SPEC-025：四档导航、waitForURL、历史与 404。
func TestCoreE2ENavigation(t *testing.T) {
	srv := fixtureServer(t)
	_, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// AC-1：commit 最快，load 最慢（slow.html 有 1500ms 延迟按钮）。
	measure := func(wait pwcore.WaitUntil) time.Duration {
		start := time.Now()
		if err := p.Goto(ctx, srv.URL+"/slow.html", pwcore.GotoOptions{WaitUntil: wait}); err != nil {
			t.Fatalf("Goto(%s): %v", wait, err)
		}
		return time.Since(start)
	}
	commit := measure(pwcore.WaitUntilCommit)
	// commit 只保证响应开始，页面此时可能仍在加载，因此不断言 readyState。
	dcl := measure(pwcore.WaitUntilDOMContentLoaded)
	if state := evalValue[string](t, p, "document.readyState"); state != "interactive" && state != "complete" {
		t.Fatalf("domcontentloaded 后 readyState=%q", state)
	}
	load := measure(pwcore.WaitUntilLoad)
	if state := evalValue[string](t, p, "document.readyState"); state != "complete" {
		t.Fatalf("load 后 readyState=%q", state)
	}
	// 墙钟顺序在共享 runner 上不稳定（commit/dcl 可能都只有几十毫秒），
	// 只记录不做断言；确定性的 "commit 不轮询 readyState" 由 page 协议测试覆盖。
	t.Logf("waitUntil 耗时：commit=%s dcl=%s load=%s", commit, dcl, load)

	// AC-2：networkidle 对长轮询页面返回超时并提示改用 load。
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	err := p.Goto(ctx, srv.URL+"/longpoll.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilNetworkIdle, Timeout: 2000 * time.Millisecond})
	if !pwcore.IsCode(err, pwcore.CodeTimeout) {
		t.Fatalf("长轮询 networkidle 应超时，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "load") {
		t.Fatalf("超时提示应建议改用 load：%v", err)
	}
	if !strings.Contains(err.Error(), "elapsed=") || !strings.Contains(err.Error(), "longpoll.html") {
		t.Fatalf("超时错误应包含耗时与目标 URL：%v", err)
	}

	// AC-3：pushState 后 waitForURL 命中。
	if err := p.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.EvalJS(ctx, "history.pushState({},'', '/home')", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.WaitForURL(ctx, "*/home", pwcore.WaitOptions{Timeout: time.Second}); err != nil {
		t.Fatalf("pushState 后 waitForURL 失败：%v", err)
	}

	// AC-4：GoBack / GoForward。
	if err := p.Goto(ctx, srv.URL+"/form.html?from=nav", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	if err := p.GoBack(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("GoBack: %v", err)
	}
	afterBack := p.URL()
	if afterBack == "" {
		t.Fatal("GoBack 后 URL 为空")
	}
	if err := p.GoForward(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("GoForward: %v", err)
	}
	if afterForward := p.URL(); afterForward == afterBack || !strings.Contains(afterForward, "from=nav") {
		t.Fatalf("GoForward 后 URL=%q，期望回到 from=nav", afterForward)
	}

	// AC-5：404 不报导航错误，DNS 失败报可读错误。
	status, err := http.Get(srv.URL + "/missing-404")
	if err != nil {
		t.Fatal(err)
	}
	status.Body.Close()
	if err := p.Goto(ctx, srv.URL+"/missing-404", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("404 不应报导航失败：%v", err)
	}
	if got := p.LastHTTPStatus(); got != 404 {
		t.Fatalf("LastHTTPStatus=%d，期望 404", got)
	}
	err = p.Goto(ctx, "http://no-such-host.invalid/", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilCommit, Timeout: 3 * time.Second})
	if err == nil {
		t.Fatal("DNS 失败应报错")
	}
	if !pwcore.IsCode(err, pwcore.CodeNavigation) {
		t.Fatalf("DNS 失败错误码=%v", err)
	}

	// AC-6：白名单外地址被拦截。
	err = p.Goto(ctx, "http://example.com/", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilCommit})
	if err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("白名单拦截失败：%v", err)
	}
}

// SPEC-026：编号与 selector 命中同一元素；重排后不误点。
func TestCoreE2EToolsAct(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	obs, err := m.ObserveCore(ctx, e2eConfig(), ObserveOptions{IncludeElements: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	var loginID int
	for _, el := range obs.Snapshot.Elements {
		if el.TestID == "login-btn" {
			loginID = el.ID
		}
	}
	if loginID == 0 {
		t.Fatalf("观察结果缺少 login-btn：%+v", obs.Snapshot.Elements)
	}
	if !strings.Contains(obs.Text, "testid=login-btn") || !strings.Contains(obs.Text, "role=button") {
		t.Fatalf("元素行缺少 role/name/testid：\n%s", obs.Text)
	}

	if err := p.EvalJS(ctx, "window.__events=[]", nil); err != nil {
		t.Fatal(err)
	}
	res, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", ElementID: loginID})
	if err != nil {
		t.Fatalf("按编号点击失败：%v", err)
	}
	if res.Message == "" {
		t.Fatal("缺少返回消息")
	}
	if clicks := evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='click'&&e.target==='login-btn'}).length"); clicks != 1 {
		t.Fatalf("编号点击次数=%d，期望 1", clicks)
	}

	if err := p.EvalJS(ctx, "window.__events=[]", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", Selector: `role=button[name="登录"]`}); err != nil {
		t.Fatalf("按 selector 点击失败：%v", err)
	}
	if clicks := evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='click'&&e.target==='login-btn'}).length"); clicks != 1 {
		t.Fatalf("selector 点击次数=%d，期望 1", clicks)
	}

	// AC-4：页面重排导致编号偏移，旧编号不应静默点错。
	if err := p.EvalJS(ctx, `(function(){var b=document.createElement('button');b.id='injected';b.textContent='新按钮';document.body.insertBefore(b,document.body.firstChild);})()`, nil); err != nil {
		t.Fatal(err)
	}
	_, err = m.ActCore(ctx, e2eConfig(), ActRequest{Action: "click", ElementID: 1})
	if err == nil {
		// 允许稳定选择器仍命中正确元素（编号 1 可能本来就是稳定 id），
		// 但绝不能点击到错误目标。
		if target := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.target"); target == "injected" {
			t.Fatalf("重排后误点了新元素")
		}
	} else if !pwcore.IsCode(err, pwcore.CodeDetached) && !strings.Contains(err.Error(), "重新 observe") {
		t.Fatalf("重排后错误不可读：%v", err)
	}

	// 只读模式：tools 层拦截写操作（AC-6）。
	cfg := e2eConfig()
	cfg.Mode = "readonly"
	el, mutating, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: `#submit-btn`})
	if err != nil {
		t.Fatalf("InspectTarget: %v", err)
	}
	if !mutating {
		t.Fatalf("提交按钮应判定为写操作：%+v", el)
	}
}

// SPEC-026：守卫必须支持九类选择器（B1），且 element 与 selector 同时给出时
// 守卫与动作使用同一个目标（B2）。
func TestCoreE2EInspectAndPrecedence(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cfg := e2eConfig()
	// B1：role= 不再抛 "not a valid selector"。
	el, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: `role=button[name="登录"]`})
	if err != nil {
		t.Fatalf("role 选择器在守卫里失败：%v", err)
	}
	if mut {
		t.Fatalf("登录按钮不应判定为写操作：%+v", el)
	}
	if el.Tag != "button" || !strings.Contains(el.Label, "登录") {
		t.Fatalf("守卫命中错误元素：%+v", el)
	}

	// 计算角色后，提交按钮仍应判定为写操作。
	if _, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: `role=button[name="提交"]`}); err != nil || !mut {
		t.Fatalf("提交按钮应判定为写操作：mut=%v err=%v", mut, err)
	}

	// B2：同时传 element 与 selector 时以 element 为准，守卫与动作一致。
	if err := p.EvalJS(ctx, "window.__events=[];window.__lastEvent=null", nil); err != nil {
		t.Fatal(err)
	}
	obs, err := m.ObserveCore(ctx, cfg, ObserveOptions{IncludeElements: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	loginID := 0
	for _, e := range obs.Snapshot.Elements {
		if e.TestID == "login-btn" {
			loginID = e.ID
		}
	}
	if loginID == 0 {
		t.Fatal("观察结果缺少 login-btn")
	}
	if _, err := m.ActCore(ctx, cfg, ActRequest{Action: "click", ElementID: loginID, Selector: "#dblclick"}); err != nil {
		t.Fatalf("ActCore: %v", err)
	}
	if target := evalValue[string](t, p, "window.__lastEvent && window.__lastEvent.target"); target != "login-btn" {
		t.Fatalf("element 与 selector 同时给出时应点 element，实际 %q", target)
	}

	// B1 的 fail-closed 分支：目标不存在时不能返回 mutating=false/nil。
	if _, _, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "testid=not-yet-rendered"}); err == nil {
		t.Fatal("不存在的 selector 必须 fail closed")
	}

	// 守卫路径逐类覆盖 fixture 可用的选择器语法（含 role 的 name 空格写法）。
	guardCases := []struct {
		sel     string
		wantTag string
	}{
		{`role=button[name = "登录"]`, "button"},
		{"testid=login-btn", "button"},
		{"text=登录", "button"},
		{"css=#login-btn", "button"},
		{"xpath=//button[@id='login-btn']", "button"},
		{"label=姓名", "input"},
		{"placeholder=请输入姓名", "input"},
	}
	for _, tc := range guardCases {
		el, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: tc.sel})
		if err != nil {
			t.Fatalf("守卫 %s 失败：%v", tc.sel, err)
		}
		if mut {
			t.Fatalf("守卫 %s 不应判定为写操作：%+v", tc.sel, el)
		}
		if el.Tag != tc.wantTag {
			t.Fatalf("守卫 %s 命中 tag=%q，期望 %q", tc.sel, el.Tag, tc.wantTag)
		}
	}

	// 宿主点击：坐标会落入 iframe/shadow 内部，selector 与 x/y 都必须 fail closed。
	if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	host, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "#open-widget"})
	if err != nil || !mut {
		t.Fatalf("shadow host 的 click 应判定为写操作：mut=%v err=%v", mut, err)
	}
	if _, mut, err = m.InspectTarget(ctx, cfg, ActRequest{Action: "click", X: host.Rect.X + host.Rect.W/2, Y: host.Rect.Y + host.Rect.H/2}); err != nil || !mut {
		t.Fatalf("shadow host 的 x/y click 应判定为写操作：mut=%v err=%v", mut, err)
	}

	if err := p.Goto(ctx, srv.URL+"/frame.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	frameEl, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "#same-frame"})
	if err != nil || !mut {
		t.Fatalf("iframe 的 click 应判定为写操作：mut=%v err=%v", mut, err)
	}
	if _, mut, err = m.InspectTarget(ctx, cfg, ActRequest{Action: "click", X: frameEl.Rect.X + frameEl.Rect.W/2, Y: frameEl.Rect.Y + frameEl.Rect.H/2}); err != nil || !mut {
		t.Fatalf("iframe 的 x/y click 应判定为写操作：mut=%v err=%v", mut, err)
	}

	// closed shadow root 拿不到 shadowRoot，但自定义元素 tag 含 "-" 也要 fail closed。
	if err := p.EvalJS(ctx, `(function(){var w=document.createElement('x-plain-widget');w.id='plain-widget';w.style.cssText='display:block;width:120px;height:40px;background:#eee';w.textContent='自定义';document.body.appendChild(w);})()`, nil); err != nil {
		t.Fatal(err)
	}
	if _, mut, err := m.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "#plain-widget"}); err != nil || !mut {
		t.Fatalf("自定义元素宿主 click 应判定为写操作：mut=%v err=%v", mut, err)
	}
}

// SPEC-026：编号元素消失后必须报 detached，而不是跳过校验后空等超时。
func TestCoreE2EElementRefMissingTestIDFailsDetached(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := e2eConfig()

	obs, err := m.ObserveCore(ctx, cfg, ObserveOptions{IncludeElements: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	loginID := 0
	for _, e := range obs.Snapshot.Elements {
		if e.TestID == "login-btn" {
			loginID = e.ID
		}
	}
	if loginID == 0 {
		t.Fatal("观察结果缺少 login-btn")
	}
	if err := p.EvalJS(ctx, "document.getElementById('login-btn').remove()", nil); err != nil {
		t.Fatal(err)
	}
	_, err = m.ActCore(ctx, cfg, ActRequest{Action: "click", ElementID: loginID})
	if !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("编号元素已消失应报 detached，实际 %v", err)
	}
}

// SPEC-026 复核：同 testid 被另一个不同文本的元素复用时，旧编号必须 detached，
// 不能只看 tag 就点上去。
func TestCoreE2EElementRefReusedTestIDFailsDetached(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := e2eConfig()

	obs, err := m.ObserveCore(ctx, cfg, ObserveOptions{IncludeElements: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	loginID := 0
	for _, e := range obs.Snapshot.Elements {
		if e.TestID == "login-btn" {
			loginID = e.ID
		}
	}
	if loginID == 0 {
		t.Fatal("观察结果缺少 login-btn")
	}

	// 删掉原按钮，用一个同 testid、不同文本的按钮顶替；新按钮计数用于证明没有误点。
	replace := `(function(){
  var old=document.getElementById('login-btn');
  if(old) old.parentNode.removeChild(old);
  var b=document.createElement('button');
  b.setAttribute('data-testid','login-btn');
  b.textContent='删除记录';
  window.__reusedClicks=0;
  b.addEventListener('click',function(){window.__reusedClicks++});
  document.body.appendChild(b);
})()`
	if err := p.EvalJS(ctx, replace, nil); err != nil {
		t.Fatal(err)
	}
	_, err = m.ActCore(ctx, cfg, ActRequest{Action: "click", ElementID: loginID})
	if !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("testid 被复用时应报 detached，实际 %v", err)
	}
	if got := evalValue[int](t, p, "window.__reusedClicks||0"); got != 0 {
		t.Fatalf("报错后仍点击了复用元素：%d 次", got)
	}
}

// SPEC-026：iframe 内编号元素必须 fail closed，绝不能按主文档同构元素点击。
func TestCoreE2EFrameElementRefFailsClosed(t *testing.T) {
	srv := fixtureServer(t)
	m, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := e2eConfig()
	if err := p.Goto(ctx, srv.URL+"/frame.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	obs, err := m.ObserveCore(ctx, cfg, ObserveOptions{IncludeElements: true, MaxChars: 8000}, false)
	if err != nil {
		t.Fatalf("ObserveCore: %v", err)
	}
	frameID := 0
	for _, e := range obs.Snapshot.Elements {
		if e.FramePath != "" {
			frameID = e.ID
			break
		}
	}
	if frameID == 0 {
		t.Fatalf("observe 结果里没有 iframe 内元素：%+v", obs.Snapshot.Elements)
	}
	_, err = m.ActCore(ctx, cfg, ActRequest{Action: "click", ElementID: frameID})
	if !pwcore.IsCode(err, pwcore.CodeUnsupported) {
		t.Fatalf("iframe 内编号动作应 fail closed（unsupported），实际 %v", err)
	}
	if got := evalValue[int](t, p, "window.__mainClicked||0"); got != 0 {
		t.Fatal("不应点到主文档里的同构孪生元素")
	}
}

// SPEC-026：scope 让 shadow 内元素只在作用域内解析，主文档同构元素不受影响。
func TestCoreE2EShadowScopeLocator(t *testing.T) {
	srv := fixtureServer(t)
	_, p := e2ePage(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	// 主文档里造一个同 testid 的孪生按钮。
	twin := `(function(){var b=document.createElement('button');b.id='main-twin';` +
		`b.setAttribute('data-testid','shadow-open-btn');b.textContent='主文档孪生';` +
		`window.__mainTwinClicks=0;b.addEventListener('click',function(){window.__mainTwinClicks++});` +
		`document.body.appendChild(b);})()`
	if err := p.EvalJS(ctx, twin, nil); err != nil {
		t.Fatal(err)
	}
	// 不带 scope：主文档孪生与 shadow 内按钮同时命中 → 严格模式。
	err := p.Locator("testid=shadow-open-btn").Click(ctx, pwcore.ActionOptions{Timeout: time.Second})
	if !pwcore.IsCode(err, pwcore.CodeStrictMode) {
		t.Fatalf("同 testid 的主文档与 shadow 元素应报严格模式，实际 %v", err)
	}
	// 带 shadow scope：只命中 shadow 内的按钮。
	loc := p.LocatorScoped("testid=shadow-open-btn", []pwcore.ScopeStep{{Kind: "shadow", Selector: "#open-widget"}})
	if err := loc.Click(ctx, pwcore.ActionOptions{}); err != nil {
		t.Fatalf("scoped 点击失败：%v", err)
	}
	if got := evalValue[int](t, p, "window.__shadowClicks||0"); got != 1 {
		t.Fatalf("shadow 内按钮点击次数=%d，期望 1", got)
	}
	if got := evalValue[int](t, p, "window.__mainTwinClicks||0"); got != 0 {
		t.Fatalf("不应点到主文档孪生元素（%d 次）", got)
	}
}

// SPEC-024 AC-1：两页并行点击互不串事件。
func TestCoreE2EParallelPages(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	c, err := eng.NewContext(ctx, pwcore.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)

	var pages []*page.Page
	for i := 0; i < 2; i++ {
		cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/form.html", WaitUntil: pwcore.WaitUntilLoad})
		if err != nil {
			t.Fatalf("NewPage %d: %v", i, err)
		}
		pages = append(pages, cp.(*page.Page))
	}

	const clicks = 50
	var wg sync.WaitGroup
	errs := make(chan error, len(pages))
	for _, p := range pages {
		wg.Add(1)
		go func(p *page.Page) {
			defer wg.Done()
			for i := 0; i < clicks; i++ {
				if err := p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Force: true, Timeout: 5 * time.Second}); err != nil {
					errs <- err
					return
				}
			}
		}(p)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并行点击失败：%v", err)
	}
	for i, p := range pages {
		got := evalValue[int](t, p, "(window.__events||[]).filter(function(e){return e.type==='click'&&e.target==='login-btn'}).length")
		if got != clicks {
			t.Fatalf("page%d 点击次数=%d，期望 %d", i, got, clicks)
		}
	}
}

// SPEC-024 AC-8：browser_tabs 的 list/switch/close 回归。
func TestCoreE2ETabs(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := m.CorePage(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	c, err := eng.NewContext(ctx, pwcore.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	cp, err := c.NewPage(ctx, pwcore.PageOptions{URL: srv.URL + "/form.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatal(err)
	}
	second := cp.(*page.Page)

	out, err := m.Tabs(ctx, cfg, "list", "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, second.ID()) {
		t.Fatalf("list 未包含第二个页面 %s：\n%s", second.ID(), out)
	}
	if _, err := m.Tabs(ctx, cfg, "switch", second.ID()); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if _, err := m.Tabs(ctx, cfg, "close", second.ID()); err != nil {
		t.Fatalf("close: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := eng.PageByID(second.ID()); !ok {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("close 后页面仍在注册表")
}
