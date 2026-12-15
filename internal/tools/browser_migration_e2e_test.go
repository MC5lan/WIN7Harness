//go:build windows

package tools

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser"
	pwcore "win7harness/internal/browser/core"
)

// SPEC-039：tabs/close/export_table/downloads 的 Chromium 109 端到端回归。
func TestBrowserMigrationE2E(t *testing.T) {
	requireChromium109ForTools(t)
	srv, ctx := browserToolFixtures(t)

	if _, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/form.html"}); err != nil {
		t.Fatalf("browser_open: %v", err)
	}
	cfg := currentBrowserCfg()
	first, err := browser.Default().CorePage(baseContext(ctx), cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	firstID := first.ID()

	eng, err := browser.Default().CoreEngine(baseContext(ctx), cfg)
	if err != nil {
		t.Fatalf("CoreEngine: %v", err)
	}
	c, err := eng.NewContext(baseContext(ctx), pwcore.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	cp, err := c.NewPage(baseContext(ctx), pwcore.PageOptions{URL: srv.URL + "/table.html", WaitUntil: pwcore.WaitUntilLoad})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	secondID := cp.ID()

	// 列出：必须走 core Context.Pages() 同一批 Page。
	listRes, err := runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("browser_tabs list: %v", err)
	}
	cc := browser.CoreContext(browser.Default(), cfg)
	pages := cc.Pages()
	if len(pages) < 2 {
		t.Fatalf("Context.Pages()=%d，期望至少 2", len(pages))
	}
	for _, p := range pages {
		if !strings.Contains(listRes.Output, "id="+p.ID()) {
			t.Fatalf("tabs 列表缺少 Context.Pages() 页面 %s：\n%s", p.ID(), listRes.Output)
		}
	}
	if !strings.Contains(listRes.Output, firstID) || !strings.Contains(listRes.Output, secondID) {
		t.Fatalf("tabs 列表缺少首/次页面：\n%s", listRes.Output)
	}

	// 切换：按 id 切到第二页并确认 observe 看到第二页。
	switchRes, err := runBrowserTabs(ctx, map[string]interface{}{"action": "switch", "target": secondID})
	if err != nil {
		t.Fatalf("browser_tabs switch: %v", err)
	}
	if !strings.Contains(switchRes.Output, "已切换到标签页") {
		t.Fatalf("switch 输出变化：%s", switchRes.Output)
	}
	obs, err := runBrowserObserve(ctx, map[string]interface{}{"include_text": true, "include_tables": true, "include_elements": true})
	if err != nil {
		t.Fatalf("switch 后 browser_observe: %v", err)
	}
	if !strings.Contains(obs.Output, "fixture: table") {
		t.Fatalf("switch 后未观察到目标页：%s", obs.Output)
	}

	// 导出表格：核心快照 + 旧 CSV 外壳；append 续写不重复表头。
	exportRes, err := runBrowserExportTable(ctx, map[string]interface{}{"path": "migration.csv"})
	if err != nil {
		t.Fatalf("browser_export_table: %v", err)
	}
	if !strings.Contains(exportRes.Output, "已导出 5 行") || !strings.Contains(exportRes.Output, "编号, 标题, 状态, 负责人") {
		t.Fatalf("export 输出变化：%s", exportRes.Output)
	}
	appendRes, err := runBrowserExportTable(ctx, map[string]interface{}{"path": "migration.csv", "append": true})
	if err != nil {
		t.Fatalf("browser_export_table append: %v", err)
	}
	if !strings.Contains(appendRes.Output, "已导出 5 行") {
		t.Fatalf("append 输出变化：%s", appendRes.Output)
	}
	data, err := os.ReadFile(filepath.Join(ctx.WorkDir, "migration.csv"))
	if err != nil {
		t.Fatalf("读取导出文件：%v", err)
	}
	if got := strings.Count(string(data), "编号,标题,状态,负责人"); got != 1 {
		t.Fatalf("append 后表头出现 %d 次，期望 1", got)
	}
	if got := strings.Count(string(data), "BUG-00"); got != 10 {
		t.Fatalf("append 后数据行=%d，期望 10", got)
	}

	// 按序号切回第一页，再执行 act，确认旧守卫连接同步到 core 当前页。
	idx := 0
	pages = cc.Pages()
	for i, p := range pages {
		if p.ID() == firstID {
			idx = i + 1
			break
		}
	}
	if idx == 0 {
		t.Fatalf("Context.Pages() 中找不到首页面 %s", firstID)
	}
	if _, err := runBrowserTabs(ctx, map[string]interface{}{"action": "switch", "target": strconv.Itoa(idx)}); err != nil {
		t.Fatalf("按序号切回首页: %v", err)
	}
	obs, err = runBrowserObserve(ctx, map[string]interface{}{"include_text": true})
	if err != nil {
		t.Fatalf("切回首页后 observe: %v", err)
	}
	if !strings.Contains(obs.Output, "fixture: form") {
		t.Fatalf("按序号切回首页失败：%s", obs.Output)
	}
	actRes, err := runBrowserAct(ctx, map[string]interface{}{"action": "type", "selector": "#name", "text": "tab-switch"})
	if err != nil {
		t.Fatalf("切回首页后 browser_act: %v", err)
	}
	if !strings.Contains(actRes.Output, "fixture: form") {
		t.Fatalf("act 输出异常：%s", actRes.Output)
	}
	cur, err := browser.Default().CorePage(baseContext(ctx), cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	var val string
	if err := cur.EvalJS(baseContext(ctx), "document.getElementById('name').value", &val); err != nil || val != "tab-switch" {
		t.Fatalf("act 未落在切换后的首页：value=%q err=%v", val, err)
	}

	// 关闭活动标签：应关闭目标页并把活动页回落到仍存活的页面。
	if _, err := runBrowserTabs(ctx, map[string]interface{}{"action": "switch", "target": secondID}); err != nil {
		t.Fatalf("再次切到第二页: %v", err)
	}
	closeTabRes, err := runBrowserTabs(ctx, map[string]interface{}{"action": "close", "target": secondID})
	if err != nil {
		t.Fatalf("browser_tabs close: %v", err)
	}
	if !strings.Contains(closeTabRes.Output, "已关闭标签页 "+secondID) {
		t.Fatalf("tabs close 输出变化：%s", closeTabRes.Output)
	}
	listRes, err = runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("关闭后 list: %v", err)
	}
	if strings.Contains(listRes.Output, secondID) || !strings.Contains(listRes.Output, firstID) {
		t.Fatalf("关闭后列表异常：\n%s", listRes.Output)
	}

	// browser_close 经 Context.Close；重复调用保持幂等并停止进程。
	for i := 0; i < 2; i++ {
		res, err := runBrowserClose(ctx, map[string]interface{}{})
		if err != nil {
			t.Fatalf("第 %d 次 browser_close: %v", i+1, err)
		}
		if res.Output != "已关闭后台自动化浏览器进程（登录态已保留）。" || res.Title != "浏览器已关闭" {
			t.Fatalf("close 输出变化：%+v", res)
		}
	}
	if st := browser.Default().Status(currentBrowserCfg()); st.Running {
		t.Fatal("browser_close 后 Status.Running 仍为 true")
	}
	// 关闭后仍可重新打开，证明幂等关闭没有破坏管理器状态。
	if _, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/form.html"}); err != nil {
		t.Fatalf("close 后重新 open: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := runBrowserObserve(ctx, map[string]interface{}{"include_text": true}); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("close 后重新 observe 超时：%v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
