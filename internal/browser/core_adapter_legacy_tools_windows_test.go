//go:build windows

package browser

import (
	"context"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

// SPEC-039 AC-2/AC-3：真实 Chromium 下验证工具适配器的 tabs→Context.Pages、
// 切换→core activeTarget、关闭→Context.Close 与重复关闭幂等。
func TestCoreE2ELegacyToolsAdapter(t *testing.T) {
	srv := fixtureServer(t)
	requireChromium109(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	adapter := NewCoreTools(m)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	first, err := m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	if err := first.Goto(ctx, srv.URL+"/form.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto form: %v", err)
	}

	eng, c, err := adapter.ensureContext(ctx, cfg)
	if err != nil {
		t.Fatalf("ensureContext: %v", err)
	}
	if got := c.Pages(); len(got) != 1 || got[0].ID() != first.ID() {
		t.Fatalf("初始 Context.Pages() 异常：%v", got)
	}

	second, err := c.NewPage(ctx, pwcore.PageOptions{
		URL:       srv.URL + "/table.html",
		WaitUntil: pwcore.WaitUntilLoad,
	})
	if err != nil {
		t.Fatalf("Context.NewPage: %v", err)
	}

	out, err := adapter.Tabs(ctx, cfg, "list", "")
	if err != nil {
		t.Fatalf("tabs list: %v", err)
	}
	pages := c.Pages()
	if len(pages) != 2 {
		t.Fatalf("Context.Pages() 应有 2 页，实际 %d", len(pages))
	}
	for _, p := range pages {
		if !strings.Contains(out, "id="+p.ID()) {
			t.Fatalf("tabs list 未包含 Context.Pages() 页面 %s：\n%s", p.ID(), out)
		}
	}

	if _, err := adapter.Tabs(ctx, cfg, "switch", second.ID()); err != nil {
		t.Fatalf("tabs switch: %v", err)
	}
	m.mu.Lock()
	active := m.activeTarget
	m.mu.Unlock()
	if active != second.ID() {
		t.Fatalf("切换后 activeTarget=%q，期望 %q", active, second.ID())
	}
	cur, err := m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("切换后 CorePage: %v", err)
	}
	if cur.ID() != second.ID() {
		t.Fatalf("切换后 current Page=%s，期望 %s", cur.ID(), second.ID())
	}

	// 序号切换必须与 Context.Pages() 的顺序一致。
	firstID := pages[0].ID()
	if _, err := adapter.Tabs(ctx, cfg, "switch", "1"); err != nil {
		t.Fatalf("tabs switch by index: %v", err)
	}
	cur, err = m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("序号切换后 CorePage: %v", err)
	}
	if cur.ID() != firstID {
		t.Fatalf("序号切换后 current Page=%s，期望 Context.Pages()[0]=%s", cur.ID(), firstID)
	}
	if _, err := adapter.Tabs(ctx, cfg, "switch", second.ID()); err != nil {
		t.Fatalf("切回第二页: %v", err)
	}

	if _, err := adapter.Tabs(ctx, cfg, "close", second.ID()); err != nil {
		t.Fatalf("tabs close: %v", err)
	}
	if got := c.Pages(); len(got) != 1 || got[0].ID() != first.ID() {
		t.Fatalf("关闭后 Context.Pages() 异常：%v", got)
	}
	// 关闭的是当前活动标签页：适配器必须把活动页与旧守卫连接切到剩余页，
	// 不能留下指向已关闭 target 的 activeTarget。
	out, err = adapter.Tabs(ctx, cfg, "list", "")
	if err != nil {
		t.Fatalf("tabs list after active close: %v", err)
	}
	if !strings.Contains(out, "id="+first.ID()+" ") || !strings.Contains(out, "* [") {
		t.Fatalf("关闭活动标签后列表/当前标记异常：\n%s", out)
	}
	cur, err = m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("关闭活动标签后 CorePage: %v", err)
	}
	if cur.ID() != first.ID() {
		t.Fatalf("关闭活动标签后当前页=%s，期望剩余页 %s", cur.ID(), first.ID())
	}

	// browser_close 经过 Context.Close，重复调用必须幂等成功。
	if err := adapter.Close(ctx); err != nil {
		t.Fatalf("首次 Close: %v", err)
	}
	if err := adapter.Close(ctx); err != nil {
		t.Fatalf("重复 Close 应幂等：%v", err)
	}
	if st := m.Status(cfg); st.Running {
		t.Fatal("Close 后浏览器仍为 Running")
	}
	if got := len(eng.Contexts()); got != 0 {
		t.Fatalf("Close 后 Engine.Contexts()=%d，期望 0", got)
	}
}
