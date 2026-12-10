package core_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
)

// newEngine 构造一个绑定 Recorder 的 fake 引擎。
func newEngine(t *testing.T, opts core.EngineOptions) (core.Engine, *core.Recorder) {
	t.Helper()
	rec := &core.Recorder{}
	opts.Observer = rec
	return fake.New(opts), rec
}

// newFastEngine 把两类超时都压到 60ms，便于断言失败路径而不用等默认的 5s/8s。
func newFastEngine(t *testing.T) (core.Engine, *core.Recorder) {
	t.Helper()
	return newEngine(t, core.EngineOptions{Timeouts: core.Timeouts{
		Locator: 60 * time.Millisecond,
		Action:  60 * time.Millisecond,
	}})
}

func newPage(t *testing.T, eng core.Engine) core.Page {
	t.Helper()
	ctx, err := eng.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	page, err := ctx.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	return page
}

// AC-4：三类超时有独立默认值，EngineOptions 覆盖后 Page 行为读取新值。
func TestTimeoutDefaultsAndOverrides(t *testing.T) {
	def := core.DefaultTimeouts()
	if def.Locator != 5*time.Second || def.Action != 8*time.Second || def.Navigation != 30*time.Second {
		t.Fatalf("默认超时不符合票据：%+v", def)
	}

	eng, _ := newEngine(t, core.EngineOptions{})
	if got := eng.Timeouts(); got != def {
		t.Fatalf("未覆盖时应等于默认值，实际 %+v", got)
	}

	// 只覆盖 Locator，另外两类必须保持默认。
	eng2, _ := newEngine(t, core.EngineOptions{Timeouts: core.Timeouts{Locator: 40 * time.Millisecond}})
	got := eng2.Timeouts()
	if got.Locator != 40*time.Millisecond {
		t.Fatalf("Locator 覆盖未生效：%+v", got)
	}
	if got.Action != def.Action || got.Navigation != def.Navigation {
		t.Fatalf("未覆盖的项应保持默认：%+v", got)
	}

	// Locator 超时约束"等选择器出现"：不可见元素 wait 应在 40ms 左右超时。
	page := newPage(t, eng2)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#hidden", Visible: false})
	start := time.Now()
	err := page.Locator("#hidden").Wait(context.Background(), core.StateVisible, core.ActionOptions{})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("不可见元素应超时")
	}
	var te *core.TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("应为 TimeoutError，实际 %T: %v", err, err)
	}
	if te.Timeout != 40*time.Millisecond {
		t.Fatalf("超时值应读取覆盖配置，实际 %s", te.Timeout)
	}
	if elapsed < 35*time.Millisecond || elapsed > 500*time.Millisecond {
		t.Fatalf("超时时长异常：%s", elapsed)
	}

	// Action 超时约束 actionability 重试：禁用元素 fill 应在 actionBudget 后
	// 返回具体原因（not_visible），而不是无限等下去。
	eng3, _ := newEngine(t, core.EngineOptions{Timeouts: core.Timeouts{Action: 40 * time.Millisecond}})
	page3 := newPage(t, eng3)
	fp3 := page3.(*fake.Page)
	fp3.AddElement(fake.Element{Selector: "#ro", Visible: true, Enabled: false, Editable: true})
	start = time.Now()
	err = page3.Locator("#ro").Fill(context.Background(), "x", core.ActionOptions{})
	elapsed = time.Since(start)
	if !core.IsCode(err, core.CodeNotVisible) {
		t.Fatalf("禁用元素 fill 应报 not_visible，实际 %v", err)
	}
	if elapsed < 35*time.Millisecond || elapsed > 600*time.Millisecond {
		t.Fatalf("ActionTimeout 未被读取，耗时异常：%s", elapsed)
	}

	// Navigation 超时约束 waitForURL；失败时错误里要带实际等待时长（SPEC-025 AC-7）。
	eng4, _ := newEngine(t, core.EngineOptions{Timeouts: core.Timeouts{Navigation: 40 * time.Millisecond}})
	page4 := newPage(t, eng4)
	err = page4.WaitForURL(context.Background(), "http://127.0.0.1/never", core.WaitOptions{})
	var te4 *core.TimeoutError
	if !errors.As(err, &te4) {
		t.Fatalf("应为 TimeoutError，实际 %T: %v", err, err)
	}
	if te4.Timeout != 40*time.Millisecond || te4.Elapsed <= 0 {
		t.Fatalf("导航超时字段异常：timeout=%s elapsed=%s", te4.Timeout, te4.Elapsed)
	}
}

// AC-3：五类错误都能被 errors.As 命中，Code() 返回稳定常量。
func TestErrorModel(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		code   core.Code
		target func(error) bool
	}{
		{"timeout", core.NewTimeout("click", "#a", time.Second, 2*time.Second), core.CodeTimeout,
			func(err error) bool { var x *core.TimeoutError; return errors.As(err, &x) }},
		{"strict", core.NewStrictMode("click", "#a", 3), core.CodeStrictMode,
			func(err error) bool { var x *core.StrictModeError; return errors.As(err, &x) }},
		{"not_visible", core.NewNotVisible("fill", "#a", "不可见"), core.CodeNotVisible,
			func(err error) bool { var x *core.NotVisibleError; return errors.As(err, &x) }},
		{"detached", core.NewDetached("click", "#a", "已移除"), core.CodeDetached,
			func(err error) bool { var x *core.DetachedError; return errors.As(err, &x) }},
		{"blocked", core.NewBlocked("click", "#a", "#overlay"), core.CodeBlocked,
			func(err error) bool { var x *core.BlockedError; return errors.As(err, &x) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.target(tc.err) {
				t.Fatalf("errors.As 未命中 %T", tc.err)
			}
			// 包装一层后依然可命中（工具层会 fmt.Errorf("%w")）。
			wrapped := fmt.Errorf("tool layer: %w", tc.err)
			if !tc.target(wrapped) {
				t.Fatal("包装后 errors.As 失败")
			}
			pe, ok := core.AsPwError(wrapped)
			if !ok {
				t.Fatal("AsPwError 失败")
			}
			if pe.Code() != tc.code {
				t.Fatalf("Code()=%q，期望 %q", pe.Code(), tc.code)
			}
			if !core.IsCode(wrapped, tc.code) {
				t.Fatal("IsCode 失败")
			}
			if core.IsCode(wrapped, core.CodeUnknown) {
				t.Fatal("IsCode 对无关错误码不应为真")
			}
			if msg := tc.err.Error(); msg == "" || msg == "browser: unknown" {
				t.Fatalf("错误文案缺失：%q", msg)
			}
		})
	}

	// 错误码字面量必须稳定（会出现在工具层 JSON 里）。
	if core.CodeTimeout != "timeout" || core.CodeStrictMode != "strict_mode_violation" ||
		core.CodeNotVisible != "not_visible" || core.CodeDetached != "detached" ||
		core.CodeBlocked != "element_blocked" {
		t.Fatal("错误码字面量被改动，会破坏工具层契约")
	}
	if core.CodeInvalidSelector != "invalid_selector" || core.CodeUnsupported != "unsupported_capability" ||
		core.CodeCanceled != "canceled" || core.CodeNavigation != "navigation_failed" {
		t.Fatal("扩展错误码字面量被改动")
	}

	// 取消必须与超时可区分，且仍能 errors.Is 到 context.Canceled（SPEC-026 的 hint 依赖它）。
	canceled := core.NewCanceled("click", "#a", context.Canceled)
	if !core.IsCode(canceled, core.CodeCanceled) || core.IsCode(canceled, core.CodeTimeout) {
		t.Fatalf("取消被误判：%v", canceled)
	}
	if !errors.Is(canceled, context.Canceled) {
		t.Fatal("取消错误应可通过 errors.Is 命中 context.Canceled")
	}

	// 关闭错误沿用 detached 码（SPEC-024 AC-2），但 hint 要指向"重新打开"。
	closed := core.NewClosed("click", "页面")
	if !core.IsCode(closed, core.CodeDetached) {
		t.Fatalf("关闭应报 detached，实际 %v", closed)
	}
}

// AC-1：fake 满足接口契约——创建上下文、多页面、点击生效。
func TestEngineContract(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())

	if eng.Name() == "" {
		t.Fatal("Name 不能为空")
	}
	ctx, err := eng.NewContext(context.Background(), core.ContextOptions{Locale: "zh-CN"})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if len(eng.Contexts()) != 1 {
		t.Fatalf("Contexts 数量异常：%d", len(eng.Contexts()))
	}
	if ctx.Options().Locale != "zh-CN" {
		t.Fatal("ContextOptions 未保留")
	}

	page, err := ctx.NewPage(context.Background(), core.PageOptions{URL: "http://127.0.0.1/a"})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if page.URL() != "http://127.0.0.1/a" || page.ID() == "" {
		t.Fatalf("PageOptions.URL 未生效：url=%q id=%q", page.URL(), page.ID())
	}
	if len(ctx.Pages()) != 1 {
		t.Fatal("Pages 数量异常")
	}
	if err := page.WaitForURL(context.Background(), "*/a", core.WaitOptions{Timeout: 50 * time.Millisecond}); err != nil {
		t.Fatalf("WaitForURL: %v", err)
	}

	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#login", Visible: true, Enabled: true, Editable: true, Text: "登录"})
	if err := page.Locator("#login").Click(context.Background(), core.ActionOptions{}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	if fp.Clicks() != 1 {
		t.Fatalf("点击未生效：%d", fp.Clicks())
	}
	text, err := page.Locator("#login").Text(context.Background())
	if err != nil || text != "登录" {
		t.Fatalf("Text: %q %v", text, err)
	}

	// 多页面互不影响。
	page2, err := ctx.NewPage(context.Background(), core.PageOptions{})
	if err != nil {
		t.Fatalf("第二个 NewPage: %v", err)
	}
	if len(ctx.Pages()) != 2 || page2.ID() == page.ID() {
		t.Fatal("多页面隔离失败")
	}

	// 关闭后操作应返回 DetachedError（SPEC-024 AC-2）。
	if err := page2.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	var de *core.DetachedError
	if err := page2.Locator("#x").Click(context.Background(), core.ActionOptions{}); !errors.As(err, &de) {
		t.Fatalf("关闭后应 DetachedError，实际 %v", err)
	}

	if err := eng.Close(context.Background()); err != nil {
		t.Fatalf("Engine.Close: %v", err)
	}
	if len(eng.Contexts()) != 0 {
		t.Fatal("Close 后 Contexts 应为空")
	}
}

// FR-1.3 / AC-1：严格模式与 nth 收窄。
func TestStrictModeAndNarrowing(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	for _, text := range []string{"一", "二", "三"} {
		fp.AddElement(fake.Element{Selector: ".item", Visible: true, Enabled: true, Text: text})
	}

	loc := page.Locator(".item")
	if n, err := loc.Count(context.Background()); err != nil || n != 3 {
		t.Fatalf("Count=%d err=%v", n, err)
	}
	var se *core.StrictModeError
	if err := loc.Click(context.Background(), core.ActionOptions{}); !errors.As(err, &se) {
		t.Fatalf("多匹配应严格模式报错，实际 %v", err)
	}
	for _, tc := range []struct {
		loc  core.Locator
		want string
	}{
		{loc.Nth(1), "二"},
		{loc.First(), "一"},
		{loc.Last(), "三"},
		{loc.Nth(-1), "三"},
		{loc.Nth(-2), "二"},
	} {
		got, err := tc.loc.Text(context.Background())
		if err != nil {
			t.Fatalf("Text: %v", err)
		}
		if got != tc.want {
			t.Fatalf("收窄结果错误：got=%q want=%q", got, tc.want)
		}
	}

	// Count 必须反映收窄结果（否则 SPEC-026 用 Count 判断唯一性会误判）。
	if n, err := loc.First().Count(context.Background()); err != nil || n != 1 {
		t.Fatalf("First().Count()=%d err=%v，期望 1", n, err)
	}
	if n, err := loc.Nth(9).Count(context.Background()); err != nil || n != 0 {
		t.Fatalf("Nth(9).Count()=%d err=%v，期望 0", n, err)
	}

	// 越界索引在动作里表现为等待超时（元素可能稍后出现），而不是静默点第一个。
	fast, _ := newFastEngine(t)
	defer fast.Close(context.Background())
	fp2 := newPage(t, fast).(*fake.Page)
	fp2.AddElement(fake.Element{Selector: ".x", Visible: true, Text: "a"})
	fp2.AddElement(fake.Element{Selector: ".x", Visible: true, Text: "b"})
	err := fp2.Locator(".x").Nth(9).Click(context.Background(), core.ActionOptions{})
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("越界索引应超时，实际 %v", err)
	}
}

// AC-5：Observer 收到 action.start / action.end，含动作、耗时、错误码与 target/page/frame/step。
func TestObserverEvents(t *testing.T) {
	eng, rec := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#ok", Visible: true, Enabled: true, Editable: true})
	fp.AddElement(fake.Element{Selector: "#hidden", Visible: false})

	rec.Reset()
	if err := page.Locator("#ok").Click(context.Background(), core.ActionOptions{StepName: "登录"}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	events := rec.Events()
	if len(events) != 2 {
		t.Fatalf("应产生 start/end 两个事件，实际 %d: %+v", len(events), events)
	}
	if events[0].Phase != core.PhaseActionStart || events[1].Phase != core.PhaseActionEnd {
		t.Fatalf("阶段顺序错误：%+v", events)
	}
	if events[0].Action != "click" || events[1].Action != "click" {
		t.Fatalf("动作名错误：%+v", events)
	}
	if events[0].PageID == "" || events[0].TargetID == "" {
		t.Fatalf("事件缺少 target/page 标识：%+v", events[0])
	}
	if events[0].StepName != "登录" || events[1].StepName != "登录" {
		t.Fatalf("StepName 被丢弃：%+v", events)
	}
	if events[1].Duration < 0 {
		t.Fatalf("耗时异常：%s", events[1].Duration)
	}
	if events[1].ErrorCode != "" {
		t.Fatalf("成功动作不应带错误码：%q", events[1].ErrorCode)
	}

	// 失败动作的 end 事件必须带错误码；这里用短 Action 预算，避免等默认 8s。
	fast, rec2 := newFastEngine(t)
	defer fast.Close(context.Background())
	page2 := newPage(t, fast)
	fp2 := page2.(*fake.Page)
	fp2.AddElement(fake.Element{Selector: "#hidden", Visible: false})
	rec2.Reset()
	if err := page2.Locator("#hidden").Click(context.Background(), core.ActionOptions{}); err == nil {
		t.Fatal("不可见元素应失败")
	}
	events = rec2.Events()
	if len(events) != 2 {
		t.Fatalf("事件数量异常：%d", len(events))
	}
	if events[1].ErrorCode != core.CodeNotVisible {
		t.Fatalf("错误码应为 not_visible，实际 %q", events[1].ErrorCode)
	}
}

// 观测器默认实现必须安全可调用。
func TestNopObserver(t *testing.T) {
	var obs core.Observer = core.NopObserver{}
	obs.OnAction(core.ActionEvent{Phase: core.PhaseActionStart})
}

// Recorder 必须并发安全（Observer 接口约定 + SPEC-024 AC-1 并行 page）。
func TestRecorderConcurrentSafe(t *testing.T) {
	rec := &core.Recorder{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				rec.OnAction(core.ActionEvent{Phase: core.PhaseActionStart})
			}
		}()
	}
	wg.Wait()
	if got := len(rec.Events()); got != 400 {
		t.Fatalf("并发记录丢失事件：%d，期望 400", got)
	}
	rec.Reset()
	if got := len(rec.Events()); got != 0 {
		t.Fatalf("Reset 未清空：%d", got)
	}
}

// 上下文选项预留字段必须可被实现读取（M2/M5 依赖）。
func TestContextOptionsSurface(t *testing.T) {
	state := &core.StorageState{
		Cookies: []core.Cookie{{Name: "sid", Value: "x", Domain: "127.0.0.1"}},
		Origins: []core.OriginStorage{{Origin: "http://127.0.0.1", LocalStorage: []core.KeyValue{{Name: "k", Value: "v"}}}},
	}
	opt := core.ContextOptions{
		StorageState: state,
		Viewport:     &core.Viewport{Width: 1280, Height: 800, DeviceScaleFactor: 1},
		Permissions:  []core.Permission{"geolocation"},
		Locale:       "zh-CN",
		TimezoneID:   "Asia/Shanghai",
	}
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	ctx, err := eng.NewContext(context.Background(), opt)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	got := ctx.Options()
	if got.StorageState == nil || len(got.StorageState.Cookies) != 1 {
		t.Fatal("StorageState 未保留")
	}
	if got.Viewport == nil || got.Viewport.Width != 1280 {
		t.Fatal("Viewport 未保留")
	}
	if len(got.Permissions) != 1 || got.Permissions[0] != "geolocation" {
		t.Fatal("Permissions 未保留")
	}
	if got.TimezoneID != "Asia/Shanghai" {
		t.Fatal("TimezoneID 未保留")
	}
}

// fake 引擎在关闭后必须拒绝新上下文（错误可读，不 panic）。
func TestEngineClosedBehavior(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	if err := eng.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := eng.NewContext(context.Background(), core.ContextOptions{}); err == nil {
		t.Fatal("关闭后 NewContext 应报错")
	} else if !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("错误码应为 detached，实际 %v", err)
	}
}

// Wait 四种状态语义必须与 Playwright 一致（SPEC-025 的 waitFor 基础）。
func TestWaitStates(t *testing.T) {
	eng, _ := newFastEngine(t)
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#on", Visible: true, Text: "a"})
	fp.AddElement(fake.Element{Selector: "#off", Visible: false, Text: "b"})

	ctx := context.Background()
	short := core.ActionOptions{Timeout: 40 * time.Millisecond}

	// 可见元素：visible/attached 成功，hidden/detached 超时。
	if err := page.Locator("#on").Wait(ctx, core.StateVisible, short); err != nil {
		t.Fatalf("visible 应成功：%v", err)
	}
	if err := page.Locator("#on").Wait(ctx, core.StateAttached, short); err != nil {
		t.Fatalf("attached 应成功：%v", err)
	}
	if err := page.Locator("#on").Wait(ctx, core.StateHidden, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("可见元素 hidden 应超时，实际 %v", err)
	}
	if err := page.Locator("#on").Wait(ctx, core.StateDetached, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("可见元素 detached 应超时，实际 %v", err)
	}

	// 不可见但存在的元素：attached/hidden 成功，visible/detached 超时。
	if err := page.Locator("#off").Wait(ctx, core.StateAttached, short); err != nil {
		t.Fatalf("attached 不要求可见，应成功：%v", err)
	}
	if err := page.Locator("#off").Wait(ctx, core.StateHidden, short); err != nil {
		t.Fatalf("不可见元素 hidden 应成功：%v", err)
	}
	if err := page.Locator("#off").Wait(ctx, core.StateVisible, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("不可见元素 visible 应超时，实际 %v", err)
	}
	if err := page.Locator("#off").Wait(ctx, core.StateDetached, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("仍存在的元素 detached 应超时，实际 %v", err)
	}

	// 完全不存在：detached/hidden 成功，visible/attached 超时。
	if err := page.Locator("#gone").Wait(ctx, core.StateDetached, short); err != nil {
		t.Fatalf("元素不存在时 detached 应成功：%v", err)
	}
	if err := page.Locator("#gone").Wait(ctx, core.StateHidden, short); err != nil {
		t.Fatalf("元素不存在时 hidden 应成功：%v", err)
	}
	if err := page.Locator("#gone").Wait(ctx, core.StateAttached, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("元素不存在时 attached 应超时，实际 %v", err)
	}

	// 元素被移除后 detached 立即成功（不是超时）。
	fp.RemoveElement("#off")
	if err := page.Locator("#off").Wait(ctx, core.StateDetached, short); err != nil {
		t.Fatalf("移除后 detached 应成功：%v", err)
	}
}

// SPEC-022 AC-6：等待期间元素被移除要报 Detached，而不是超时。
func TestDetachedWhenRemovedDuringAction(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{Timeouts: core.Timeouts{Locator: time.Second, Action: 2 * time.Second}})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	// 初始不可见，让动作停在 actionability 重试阶段。
	fp.AddElement(fake.Element{Selector: "#tmp", Visible: false})

	done := make(chan error, 1)
	go func() {
		done <- page.Locator("#tmp").Click(context.Background(), core.ActionOptions{})
	}()
	time.Sleep(50 * time.Millisecond)
	if n := fp.RemoveElement("#tmp"); n != 1 {
		t.Fatalf("移除失败：%d", n)
	}

	select {
	case err := <-done:
		var de *core.DetachedError
		if !errors.As(err, &de) {
			t.Fatalf("应报 Detached，实际 %T: %v", err, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("动作未在预期时间内返回")
	}
}

// 取消必须报 CodeCanceled，且不占用超时预算（SPEC-026 的 hint 依赖它）。
func TestCanceledContext(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := page.Locator("#x").Wait(ctx, core.StateVisible, core.ActionOptions{})
	if !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消应报 canceled，实际 %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatal("取消错误应可 errors.Is 命中 context.Canceled")
	}

	err = page.Locator("#x").Click(ctx, core.ActionOptions{})
	if !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("Click 取消应报 canceled，实际 %v", err)
	}
}

// 页面事件退订后继续导航不得 panic（此前 Goto 会调用 nil handler）。
func TestPageEventsUnsubscribe(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)

	var calls int
	var mu sync.Mutex
	unsub := page.On("load", func(core.Event) {
		mu.Lock()
		calls++
		mu.Unlock()
	})
	if err := page.Goto(context.Background(), "http://127.0.0.1/one", core.GotoOptions{}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	unsub()
	if err := page.Goto(context.Background(), "http://127.0.0.1/two", core.GotoOptions{}); err != nil {
		t.Fatalf("退订后 Goto: %v", err)
	}
	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("退订后 handler 仍被调用：%d", got)
	}

	// 事件仍可被重新订阅（Emit 路径）。
	page.On("console", func(ev core.Event) {
		mu.Lock()
		calls++
		mu.Unlock()
	})
	page.(*fake.Page).Emit(core.Event{Type: "console", Message: "hi"})
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("Emit 未触发 handler：%d", calls)
	}
}

// frame 链必须被解析：iframe 不存在时报 NotVisible，存在时动作生效且事件带 FrameID。
func TestFrameScoping(t *testing.T) {
	eng, rec := newFastEngine(t)
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#inner", Visible: true, Text: "内容"})

	// iframe 不存在：等待超时，cause 指向 frame。
	err := page.Frame("#outer").Locator("#inner").Click(context.Background(), core.ActionOptions{})
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("iframe 缺失应超时，实际 %v", err)
	}
	if pe, ok := core.AsPwError(err); ok {
		if cause, ok := core.AsPwError(pe.Cause); !ok || !core.IsCode(cause, core.CodeNotVisible) {
			t.Fatalf("超时 cause 应说明 frame 缺失：%v", pe.Cause)
		}
	}

	// iframe 存在：动作生效，事件带 FrameID，主 frame 事件 FrameID 为空。
	fp.AddElement(fake.Element{Selector: "#outer", Visible: true})
	rec.Reset()
	if err := page.Frame("#outer").Locator("#inner").Click(context.Background(), core.ActionOptions{}); err != nil {
		t.Fatalf("frame 内点击失败：%v", err)
	}
	events := rec.Events()
	if len(events) != 2 || events[0].FrameID == "" {
		t.Fatalf("frame 动作事件缺少 FrameID：%+v", events)
	}
	rec.Reset()
	if err := page.Locator("#inner").Click(context.Background(), core.ActionOptions{}); err != nil {
		t.Fatalf("主 frame 点击失败：%v", err)
	}
	if ev := rec.Events(); len(ev) != 2 || ev[0].FrameID != "" {
		t.Fatalf("主 frame 事件不应带 FrameID：%+v", ev)
	}

	// 嵌套 frame 的标识可区分。
	fp.AddElement(fake.Element{Selector: "#nested", Visible: true})
	rec.Reset()
	if err := page.Frame("#outer").Frame("#nested").Locator("#inner").Click(context.Background(), core.ActionOptions{}); err != nil {
		t.Fatalf("嵌套 frame 点击失败：%v", err)
	}
	if ev := rec.Events(); len(ev) != 2 || ev[0].FrameID == "" || ev[0].FrameID == "frame:#outer" {
		t.Fatalf("嵌套 frame 标识未区分：%+v", ev)
	}
}

// 导航失败要可读且不留孤儿页（SPEC-025 AC-5 + NewPage 回滚）。
func TestNewPageRollsBackOnNavigationError(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	ctx, err := eng.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	page, err := ctx.NewPage(context.Background(), core.PageOptions{URL: "not-a-url"})
	if err == nil {
		t.Fatal("非法 URL 应返回错误")
	}
	if page != nil {
		t.Fatal("失败时不应返回页面")
	}
	if !core.IsCode(err, core.CodeNavigation) {
		t.Fatalf("应为 navigation_failed，实际 %v", err)
	}
	if n := len(ctx.Pages()); n != 0 {
		t.Fatalf("失败的页面应回滚，实际 Pages=%d", n)
	}
}

// 点击变体参数必须可断言（SPEC-023 AC-1/3/4/5）。
func TestClickVariantsRecorded(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#btn", Visible: true, Enabled: true})

	opt := core.ActionOptions{
		Button:     core.ButtonRight,
		ClickCount: 2,
		Modifiers:  []core.Modifier{core.ModControl},
		Position:   &core.Position{X: 5, Y: 5},
	}
	if err := page.Locator("#btn").Click(context.Background(), opt); err != nil {
		t.Fatalf("Click: %v", err)
	}
	log := fp.ClickLog()
	if len(log) != 1 {
		t.Fatalf("点击记录数量异常：%d", len(log))
	}
	got := log[0]
	if got.Button != core.ButtonRight || got.ClickCount != 2 {
		t.Fatalf("按键/连击未记录：%+v", got)
	}
	if len(got.Modifiers) != 1 || got.Modifiers[0] != core.ModControl {
		t.Fatalf("修饰键未记录：%+v", got)
	}
	if got.Position == nil || got.Position.X != 5 || got.Position.Y != 5 {
		t.Fatalf("相对坐标未记录：%+v", got.Position)
	}

	// 默认值应为左键单击。
	if err := page.Locator("#btn").Click(context.Background(), core.ActionOptions{}); err != nil {
		t.Fatalf("Click: %v", err)
	}
	last := fp.ClickLog()[1]
	if last.Button != core.ButtonLeft || last.ClickCount != 1 {
		t.Fatalf("默认点击参数错误：%+v", last)
	}
}

// 其余动作的最小契约：Fill/Type/Press/Select/Check/Uncheck/Hover/Focus/Scroll/Attribute。
func TestRemainingActions(t *testing.T) {
	eng, _ := newFastEngine(t)
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{
		Selector: "#f", Visible: true, Enabled: true, Editable: true,
		Attrs: map[string]string{"type": "text", "placeholder": "姓名"},
	})
	ctx := context.Background()

	if err := page.Locator("#f").Fill(ctx, "张三", core.ActionOptions{}); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := page.Locator("#f").Type(ctx, "-李四", core.ActionOptions{}); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if err := page.Locator("#f").Press(ctx, "Enter", core.ActionOptions{}); err != nil {
		t.Fatalf("Press: %v", err)
	}
	if err := page.Locator("#f").Hover(ctx, core.ActionOptions{}); err != nil {
		t.Fatalf("Hover: %v", err)
	}
	if err := page.Locator("#f").Focus(ctx, core.ActionOptions{}); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	if err := page.Locator("#f").Check(ctx, core.ActionOptions{}); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if err := page.Locator("#f").Uncheck(ctx, core.ActionOptions{}); err != nil {
		t.Fatalf("Uncheck: %v", err)
	}
	if err := page.Locator("#f").Scroll(ctx, core.ScrollOptions{Direction: core.ScrollDown}, core.ActionOptions{}); err != nil {
		t.Fatalf("Scroll: %v", err)
	}
	if got := fp.Scrolls(); len(got) != 1 || got[0].Direction != core.ScrollDown {
		t.Fatalf("滚动未记录：%+v", got)
	}
	if err := page.Locator("#f").Scroll(ctx, core.ScrollOptions{Direction: "斜着"}, core.ActionOptions{}); !core.IsCode(err, core.CodeInvalidSelector) {
		t.Fatalf("非法方向应报 invalid_selector，实际 %v", err)
	}

	val, ok, err := page.Locator("#f").Attribute(ctx, "type")
	if err != nil || !ok || val != "text" {
		t.Fatalf("Attribute: %q %v %v", val, ok, err)
	}
	if _, ok, err := page.Locator("#f").Attribute(ctx, "nope"); err != nil || ok {
		t.Fatalf("缺失属性应返回 ok=false：%v %v", ok, err)
	}

	fp.AddElement(fake.Element{Selector: "#sel", Visible: true, Enabled: true})
	if err := page.Locator("#sel").Select(ctx, core.SelectOptions{Labels: []string{"北京"}}, core.ActionOptions{}); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if err := page.Locator("#sel").Select(ctx, core.SelectOptions{Values: []string{"a"}, Labels: []string{"b"}}, core.ActionOptions{}); !core.IsCode(err, core.CodeInvalidSelector) {
		t.Fatalf("多目标应报 invalid_selector，实际 %v", err)
	}
	if err := page.Locator("#sel").Select(ctx, core.SelectOptions{}, core.ActionOptions{}); !core.IsCode(err, core.CodeInvalidSelector) {
		t.Fatalf("空目标应报 invalid_selector，实际 %v", err)
	}
}

// WaitForURL 要支持正则写法（SPEC-025 范围）。
func TestWaitForURLRegex(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	if err := page.Goto(context.Background(), "http://127.0.0.1/home", core.GotoOptions{}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	if err := page.WaitForURL(context.Background(), `/^http://127\.0\.0\.1/home$/`, core.WaitOptions{Timeout: 50 * time.Millisecond}); err != nil {
		t.Fatalf("正则未命中：%v", err)
	}
	if err := page.WaitForURL(context.Background(), `/\/login$/`, core.WaitOptions{Timeout: 20 * time.Millisecond}); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("不应命中，实际 %v", err)
	}
}

// 历史记录前进后退（SPEC-025 AC-4 的 fake 对应物）。
func TestHistoryNavigation(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	ctx := context.Background()
	for _, u := range []string{"http://127.0.0.1/a", "http://127.0.0.1/b", "http://127.0.0.1/c"} {
		if err := page.Goto(ctx, u, core.GotoOptions{}); err != nil {
			t.Fatalf("Goto %s: %v", u, err)
		}
	}
	page.(*fake.Page).SetTitle("C")

	if err := page.GoBack(ctx, core.GotoOptions{}); err != nil {
		t.Fatalf("GoBack: %v", err)
	}
	if got := page.URL(); got != "http://127.0.0.1/b" {
		t.Fatalf("GoBack 后 URL=%q", got)
	}
	if err := page.GoForward(ctx, core.GotoOptions{}); err != nil {
		t.Fatalf("GoForward: %v", err)
	}
	if got := page.URL(); got != "http://127.0.0.1/c" {
		t.Fatalf("GoForward 后 URL=%q", got)
	}
	// 从中间位置新导航要截断前向历史。
	if err := page.GoBack(ctx, core.GotoOptions{}); err != nil {
		t.Fatalf("GoBack: %v", err)
	}
	if err := page.Goto(ctx, "http://127.0.0.1/d", core.GotoOptions{}); err != nil {
		t.Fatalf("Goto: %v", err)
	}
	if err := page.GoForward(ctx, core.GotoOptions{}); !core.IsCode(err, core.CodeNotVisible) {
		t.Fatalf("截断后不应能前进，实际 %v", err)
	}
}
