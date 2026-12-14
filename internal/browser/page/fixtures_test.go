//go:build windows

// Package page_test 实现 M2 开工前的 fixture 回归网（SPEC-033 AC-1）。
//
// 30 个场景全部走真实 Chromium 109 + 本地 fixture 站，串行执行：
// 每个场景自建 page、结束后关闭，避免相互污染，也不并发抢资源。
// 缺 Chromium 时整包 t.Skip（CI 用 W7H_REQUIRE_BROWSER=1 把 skip 变成 fail）。
package page_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/browser/chromium"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// fixtureScenario 是 30 个场景的统一表结构（字段名按 SPEC-033 技术说明固定）。
type fixtureScenario struct {
	name    string
	page    string
	setup   func(context.Context, *fixtureEnv, *page.Page)
	action  func(context.Context, *fixtureEnv, *page.Page)
	expect  func(context.Context, *fixtureEnv, *page.Page)
	timeout time.Duration
}

type fixtureEnv struct {
	t     *testing.T
	mgr   *browser.Manager
	eng   *page.Engine
	cfg   core.BrowserConfig
	base  string
	err   error
	popup *pwcore.Event

	exportRows    int
	exportHeaders []string
	exportPath    string
}

// requireChromium109 复用 SPEC-028 原设计：开发机缺运行时自动跳过；
// CI 设 W7H_REQUIRE_BROWSER=1 后必须失败，避免"全绿 + 全 skip"。
func requireChromium109(t *testing.T) {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		// ADR-008：官方只提供 x64 快照，386 进程不提供独立 Chromium。
		t.Skip("386 进程不提供 Chromium 109（ADR-008）")
	}
	if _, err := chromium.Resolve(chromium.Options{}); err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatalf("W7H_REQUIRE_BROWSER=1 但 Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
		}
		t.Skipf("Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：%v", err)
	}
}

func fixtureSite(t *testing.T) *httptest.Server {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "browsersite"))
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

func newFixtureEnv(t *testing.T, base string) *fixtureEnv {
	t.Helper()
	// 产物目录来自 LocalDataDir；测试改到临时 home，不写用户目录。
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	m := &browser.Manager{}
	t.Cleanup(m.CloseAll)
	cfg := core.BrowserConfig{
		Enabled:        true,
		Engine:         "chromium109",
		Mode:           "interactive",
		AllowedHosts:   []string{"127.0.0.1", "localhost"},
		IdleTimeoutSec: 120,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	return &fixtureEnv{t: t, mgr: m, eng: eng, cfg: cfg, base: base}
}

func evalJS[T any](t *testing.T, ctx context.Context, p *page.Page, expr string) T {
	t.Helper()
	var out T
	if err := p.EvalJS(ctx, expr, &out); err != nil {
		t.Fatalf("EvalJS(%s): %v", expr, err)
	}
	return out
}

// waitEval 轮询页面状态直到等于 want，避免用墙钟猜动画/弹窗/导航完成时间。
func waitEval[T comparable](t *testing.T, ctx context.Context, p *page.Page, expr string, want T) {
	t.Helper()
	var last T
	for {
		var out T
		err := p.EvalJS(ctx, expr, &out)
		if err == nil && out == want {
			return
		}
		last = out
		if ctx.Err() != nil {
			t.Fatalf("等待 %s 超时（期望 %v，最近 %v）", expr, want, last)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// waitFixturePageReaped 等待本场景创建的 page 被 Engine 回收。
//
// 场景 21 的 popup 由引擎纳管但不是本测试创建的 target（owned=false），
// 关闭 WS 后 target 仍存活，会长期占 1 个槽位；这类非 owned 页面可以被
// LRU 淘汰，所以只需等本场景 owned 的 page 从 Engine 注册表消失。
func waitFixturePageReaped(t *testing.T, env *fixtureEnv, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := env.eng.PageByID(id); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 page %s 回收超时（Engine 仍在纳管）", id)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// TestFixtures 是 SPEC-033 AC-1 的唯一入口：30/30 通过。
func TestFixtures(t *testing.T) {
	requireChromium109(t)
	srv := fixtureSite(t)
	env := newFixtureEnv(t, srv.URL)
	scenarios := fixtureScenarios()
	if len(scenarios) != 30 {
		t.Fatalf("场景数量=%d，期望 30", len(scenarios))
	}

	for _, sc := range scenarios {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			env.t = t
			env.err = nil
			env.popup = nil
			timeout := sc.timeout
			if timeout <= 0 {
				timeout = 30 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()

			c, err := env.eng.NewContext(ctx, pwcore.ContextOptions{})
			if err != nil {
				t.Fatalf("NewContext: %v", err)
			}
			var p *page.Page
			defer func() {
				_ = c.Close(context.Background())
				if p != nil {
					// Engine 同时最多纳管 3 条 page 连接，关闭后的连接由
					// 250ms 的 discovery 循环异步回收。不等回收直接开下一页时，
					// 28 号场景需要两页并行，会随机撞上上限（attach_page
					// unsupported_capability）；这里等本场景的 page 真正被回收。
					waitFixturePageReaped(t, env, p.ID())
				}
			}()

			if sc.page != "" {
				cp, err := c.NewPage(ctx, pwcore.PageOptions{
					URL:       env.base + sc.page,
					WaitUntil: pwcore.WaitUntilLoad,
				})
				if err != nil {
					t.Fatalf("NewPage(%s): %v", sc.page, err)
				}
				var ok bool
				p, ok = cp.(*page.Page)
				if !ok {
					t.Fatalf("页面实现类型异常：%T", cp)
				}
			}
			if sc.setup != nil {
				sc.setup(ctx, env, p)
			}
			if sc.action != nil {
				sc.action(ctx, env, p)
			}
			if sc.expect != nil {
				sc.expect(ctx, env, p)
			}
		})
	}
}

// fixtureScenarios 的 30 行清单来自 docs/browser-core-implementation-path.md §4 WP5。
func fixtureScenarios() []fixtureScenario {
	return []fixtureScenario{
		{
			name: "01_single_input_fill",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#name").Fill(ctx, "张三", pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('name').value", "张三")
			},
		},
		{
			name: "02_controlled_input_fill",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#controlled").Fill(ctx, "abc", pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__controlledState", "ABC")
				waitEval(env.t, ctx, p, "document.getElementById('controlled').value", "ABC")
			},
		},
		{
			name: "03_type_per_character",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#name").Type(ctx, "abc123", pwcore.ActionOptions{Delay: 10 * time.Millisecond, Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('name').value", "abc123")
				waitEval(env.t, ctx, p, "(window.__events||[]).filter(function(e){return e.type==='keydown'}).length", 6)
			},
		},
		{
			name: "04_press_enter_submits_form",
			page: "/oopif-child.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#child-input").Fill(ctx, "enter-ok", pwcore.ActionOptions{Timeout: 5 * time.Second}))
				mustDo(env.t, p.Locator("#child-input").Press(ctx, "Enter", pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__childSubmitted", "enter-ok")
			},
		},
		{
			name: "05_select_by_value",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#city").Select(ctx, pwcore.SelectOptions{Values: []string{"sh"}}, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('city').value", "sh")
			},
		},
		{
			name: "06_select_by_label",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#city").Select(ctx, pwcore.SelectOptions{Labels: []string{"广州"}}, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('city').value", "gz")
			},
		},
		{
			name: "07_checkbox_check_uncheck",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#agree").Check(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
				mustDo(env.t, p.Locator("#agree").Uncheck(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('agree').checked", false)
				waitEval(env.t, ctx, p, "(window.__events||[]).filter(function(e){return e.type==='change'&&e.target==='agree'}).length", 2)
			},
		},
		{
			name: "08_radio_group_selection",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#color-green").Check(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
				waitEval(env.t, ctx, p, "window.__formState().color", "green")
				mustDo(env.t, p.Locator("#color-blue").Check(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__formState().color", "blue")
				waitEval(env.t, ctx, p, "document.getElementById('color-green').checked", false)
			},
		},
		{
			name: "09_hover_shows_submenu",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#hover-target").Hover(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "getComputedStyle(document.getElementById('hover-menu')).display !== 'none'", true)
			},
		},
		{
			name: "10_focus_then_keyboard",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#name").Focus(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
				mustDo(env.t, p.PressKey(ctx, "a", nil, 10*time.Millisecond))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.activeElement && document.activeElement.id", "name")
				waitEval(env.t, ctx, p, "document.getElementById('name').value", "a")
			},
		},
		{
			name: "11_offscreen_auto_scroll",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#far-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.target", "far-btn")
				waitEval(env.t, ctx, p, "window.scrollY > 0", true)
			},
		},
		{
			name: "12_double_click",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#dblclick").Click(ctx, pwcore.ActionOptions{ClickCount: 2, Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.type", "dblclick")
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.detail", 2)
			},
		},
		{
			name: "13_right_click_contextmenu",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#rightclick").Click(ctx, pwcore.ActionOptions{Button: pwcore.ButtonRight, Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.type", "contextmenu")
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.button", 2)
			},
		},
		{
			name: "14_text_selector_fuzzy",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("text=登录").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.target", "login-btn")
			},
		},
		{
			name: "15_role_name_selector",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator(`role=button[name="登录"]`).Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lastEvent && window.__lastEvent.target", "login-btn")
			},
		},
		{
			name: "16_strict_mode_multi_match",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				env.err = p.Locator("button").Click(ctx, pwcore.ActionOptions{Timeout: 3 * time.Second, SkipFailureArtifacts: true})
			},
			expect: func(_ context.Context, env *fixtureEnv, _ *page.Page) {
				if !pwcore.IsCode(env.err, pwcore.CodeStrictMode) {
					env.t.Fatalf("多匹配应报 strict_mode_violation，实际 %v", env.err)
				}
			},
		},
		{
			name: "17_blocked_auto_wait",
			page: "/blocked.html",
			setup: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.EvalJS(ctx, "setTimeout(function(){window.__removeOverlay()}, 600)", nil))
			},
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#target").Click(ctx, pwcore.ActionOptions{Timeout: 6 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__overlayRemoved", true)
				waitEval(env.t, ctx, p, "window.__targetClicked", true)
			},
		},
		{
			name: "18_animated_stability_wait",
			page: "/animated.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#mover").Click(ctx, pwcore.ActionOptions{Timeout: 6 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__animationDone", true)
				// 只等 animationend 不够：即使点击发生在动画中途，800ms 后
				// 这个标志也会变 true。必须断言点击确实发生在动画结束之后。
				waitEval(env.t, ctx, p, "window.__moverClicks", 1)
				waitEval(env.t, ctx, p, "window.__moverClickAt >= window.__animationEndedAt", true)
			},
		},
		{
			name: "19_slow_element_then_success",
			page: "/slow.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#late-btn").Click(ctx, pwcore.ActionOptions{Timeout: 6 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__lateButtonReady", true)
				waitEval(env.t, ctx, p, "window.__lateClicked", true)
			},
		},
		{
			name: "20_detached_element_retry",
			page: "/form.html",
			setup: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				// 先把旧按钮隐藏，再在 600ms 后原子替换成同 id 的新节点：
				// 定位器会按选择器重新解析并重试，最终点到新元素。
				mustDo(env.t, p.EvalJS(ctx, `(function(){
					var old = document.getElementById('login-btn');
					if (!old) return;
					var host = old.parentNode;
					old.style.display = 'none';
					setTimeout(function(){
						old.remove();
						var b = document.createElement('button');
						b.id = 'login-btn';
						b.type = 'button';
						b.textContent = '登录';
						b.setAttribute('data-testid', 'login-btn');
						b.addEventListener('click', function(){ window.__replacedClicked = true; });
						host.appendChild(b);
					}, 600);
				})()`, nil))
			},
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#login-btn").Click(ctx, pwcore.ActionOptions{Timeout: 6 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__replacedClicked", true)
			},
		},
		{
			name: "21_click_opens_popup",
			page: "/popup.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				ch := make(chan pwcore.Event, 1)
				unsub := p.On("popup", func(ev pwcore.Event) { ch <- ev })
				defer unsub()
				mustDo(env.t, p.Locator("#open-popup").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
				select {
				case ev := <-ch:
					env.popup = &ev
				case <-ctx.Done():
					env.t.Fatal("等待 popup 事件超时")
				}
			},
			expect: func(ctx context.Context, env *fixtureEnv, _ *page.Page) {
				if env.popup == nil {
					env.t.Fatal("未收到 popup 事件")
				}
				pp, ok := env.eng.PageByID(env.popup.PageID)
				if !ok {
					env.t.Fatalf("popup 页面未注册：%s", env.popup.PageID)
				}
				defer pp.Close(context.Background())
				if err := pp.WaitForURL(ctx, "*/form.html*", pwcore.WaitOptions{Timeout: 5 * time.Second}); err != nil {
					env.t.Fatalf("等待 popup 导航失败（事件 URL=%q）：%v", env.popup.URL, err)
				}
			},
		},
		{
			name: "22_alert_default_dismiss",
			page: "/dialog.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#btn-alert").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__dialogResult && window.__dialogResult.kind", "alert")
			},
		},
		{
			name: "23_confirm_accept",
			page: "/dialog.html",
			setup: func(_ context.Context, env *fixtureEnv, p *page.Page) {
				p.OnDialog(func(info page.DialogInfo) page.DialogDecision {
					return page.DialogDecision{Accept: info.Type == "confirm"}
				})
			},
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#btn-confirm").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__confirmResult", true)
			},
		},
		{
			name: "24_prompt_fill_value",
			page: "/dialog.html",
			setup: func(_ context.Context, env *fixtureEnv, p *page.Page) {
				p.OnDialog(func(info page.DialogInfo) page.DialogDecision {
					if info.Type == "prompt" {
						return page.DialogDecision{Accept: true, PromptText: "北京"}
					}
					return page.DialogDecision{Accept: false}
				})
			},
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#btn-prompt").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__promptResult", "北京")
			},
		},
		{
			name: "25_reload_resets_state",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("#name").Fill(ctx, "reload-me", pwcore.ActionOptions{Timeout: 5 * time.Second}))
				mustDo(env.t, p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.getElementById('name').value", "")
			},
		},
		{
			name: "26_back_forward_history",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Goto(ctx, env.base+"/table.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}))
				mustDo(env.t, p.GoBack(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}))
				mustDo(env.t, p.GoForward(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "document.title", "fixture: table")
				waitEval(env.t, ctx, p, "location.pathname", "/table.html")
			},
		},
		{
			name: "27_wait_for_url_hit",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.EvalJS(ctx, "location.href='/table.html?from=wait'", nil))
				mustDo(env.t, p.WaitForURL(ctx, "*/table.html*", pwcore.WaitOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "location.search", "?from=wait")
			},
		},
		{
			name: "28_multi_page_parallel",
			page: "/form.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				c2, err := env.eng.NewContext(ctx, pwcore.ContextOptions{})
				if err != nil {
					env.t.Fatalf("NewContext: %v", err)
				}
				defer func() { _ = c2.Close(context.Background()) }()
				cp2, err := c2.NewPage(ctx, pwcore.PageOptions{URL: env.base + "/form.html", WaitUntil: pwcore.WaitUntilLoad})
				if err != nil {
					env.t.Fatalf("NewPage: %v", err)
				}
				p2 := cp2.(*page.Page)
				if p2.ID() == p.ID() {
					env.t.Fatalf("两个 page 的 ID 相同：%s", p.ID())
				}
				var wg sync.WaitGroup
				errs := make(chan error, 2)
				wg.Add(2)
				go func() {
					defer wg.Done()
					errs <- p.Locator("#name").Fill(ctx, "page-A", pwcore.ActionOptions{Timeout: 5 * time.Second})
				}()
				go func() {
					defer wg.Done()
					errs <- p2.Locator("#name").Fill(ctx, "page-B", pwcore.ActionOptions{Timeout: 5 * time.Second})
				}()
				wg.Wait()
				close(errs)
				for err := range errs {
					mustDo(env.t, err)
				}
				waitEval(env.t, ctx, p, "document.getElementById('name').value", "page-A")
				waitEval(env.t, ctx, p2, "document.getElementById('name').value", "page-B")
			},
		},
		{
			name: "29_shadow_open_root_click",
			page: "/shadow.html",
			action: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				mustDo(env.t, p.Locator("testid=shadow-open-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}))
			},
			expect: func(ctx context.Context, env *fixtureEnv, p *page.Page) {
				waitEval(env.t, ctx, p, "window.__shadowClicks", 1)
			},
		},
		{
			name: "30_table_export_regression",
			page: "/table.html",
			action: func(ctx context.Context, env *fixtureEnv, _ *page.Page) {
				if _, err := env.mgr.OpenCore(ctx, env.cfg, env.base+"/table.html"); err != nil {
					env.t.Fatalf("OpenCore: %v", err)
				}
				env.exportPath = filepath.Join(env.t.TempDir(), "table.csv")
				rows, headers, err := env.mgr.ExportTablesCSV(ctx, env.cfg, env.exportPath, 0, false)
				if err != nil {
					env.t.Fatalf("ExportTablesCSV: %v", err)
				}
				env.exportRows = rows
				env.exportHeaders = headers
			},
			expect: func(_ context.Context, env *fixtureEnv, _ *page.Page) {
				if env.exportRows != 5 {
					env.t.Fatalf("导出行数=%d，期望 5", env.exportRows)
				}
				want := []string{"编号", "标题", "状态", "负责人"}
				if fmt.Sprint(env.exportHeaders) != fmt.Sprint(want) {
					env.t.Fatalf("导出表头=%v，期望 %v", env.exportHeaders, want)
				}
				if st, err := os.Stat(env.exportPath); err != nil || st.Size() == 0 {
					env.t.Fatalf("导出文件异常：path=%q err=%v", env.exportPath, err)
				}
			},
		},
	}
}
