//go:build windows

package tools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/browser/chromium"
	"win7harness/internal/core"
)

// requireChromium109ForTools 与浏览器包 E2E 同一口径：
// 开发机缺运行时跳过；CI 设 W7H_REQUIRE_BROWSER=1 后必须失败。
func requireChromium109ForTools(t *testing.T) {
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

func browserToolFixtures(t *testing.T) (*httptest.Server, *Context) {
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

	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = true
	cfg.Browser.Engine = "chromium109"
	cfg.Browser.Mode = "interactive"
	cfg.Browser.AllowedHosts = []string{"127.0.0.1", "localhost"}
	core.PublishConfig(cfg)
	t.Cleanup(func() {
		browser.Default().CloseAll()
		core.PublishConfig(core.DefaultConfig())
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return srv, &Context{
		WorkDir: t.TempDir(),
		Ctx:     ctx,
		Confirm: func(string, string) bool { return true },
	}
}

// TestBrowserToolsRegression 覆盖 SPEC-033 AC-2 的 7 个旧工具：
// browser_open / observe / act / tabs / close / export_table / downloads。
func TestBrowserToolsRegression(t *testing.T) {
	requireChromium109ForTools(t)
	srv, ctx := browserToolFixtures(t)

	t.Run("browser_open", func(t *testing.T) {
		res, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/form.html"})
		if err != nil {
			t.Fatalf("browser_open: %v", err)
		}
		if !strings.Contains(res.Output, "fixture: form") {
			t.Fatalf("browser_open 输出缺少标题：%s", res.Output)
		}
	})

	t.Run("browser_observe", func(t *testing.T) {
		res, err := runBrowserObserve(ctx, map[string]interface{}{
			"include_text":     true,
			"include_tables":   true,
			"include_elements": true,
		})
		if err != nil {
			t.Fatalf("browser_observe: %v", err)
		}
		if !strings.Contains(res.Output, "fixture: form") {
			t.Fatalf("browser_observe 输出缺少标题：%s", res.Output)
		}
		if !strings.Contains(res.Output, "testid=login-btn") {
			t.Fatalf("browser_observe 输出缺少元素 testid：%s", res.Output)
		}
	})

	t.Run("browser_act", func(t *testing.T) {
		res, err := runBrowserAct(ctx, map[string]interface{}{
			"action":   "type",
			"selector": "#name",
			"text":     "工具回归",
		})
		if err != nil {
			t.Fatalf("browser_act: %v", err)
		}
		if !strings.Contains(res.Output, "fixture: form") {
			t.Fatalf("browser_act 输出缺少标题：%s", res.Output)
		}
		p, err := browser.Default().CorePage(baseContext(ctx), currentBrowserCfg())
		if err != nil {
			t.Fatalf("CorePage: %v", err)
		}
		var got string
		if err := p.EvalJS(ctx.Ctx, "document.getElementById('name').value", &got); err != nil {
			t.Fatalf("EvalJS: %v", err)
		}
		if got != "工具回归" {
			t.Fatalf("browser_act 输入值=%q", got)
		}
	})

	t.Run("browser_tabs", func(t *testing.T) {
		res, err := runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
		if err != nil {
			t.Fatalf("browser_tabs: %v", err)
		}
		if !strings.Contains(res.Output, "当前标签页") || !strings.Contains(res.Output, "form.html") {
			t.Fatalf("browser_tabs 输出异常：%s", res.Output)
		}
		if res.Title != "浏览器标签页" {
			t.Fatalf("browser_tabs Title=%q", res.Title)
		}
	})

	t.Run("browser_export_table", func(t *testing.T) {
		if _, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/table.html"}); err != nil {
			t.Fatalf("打开表格页: %v", err)
		}
		csvPath := filepath.Join(ctx.WorkDir, "bugs.csv")
		res, err := runBrowserExportTable(ctx, map[string]interface{}{"path": "bugs.csv"})
		if err != nil {
			t.Fatalf("browser_export_table: %v", err)
		}
		wantOut := fmt.Sprintf("已导出 5 行到 %s\n列：编号, 标题, 状态, 负责人\n\n提示：若有多页，点击下一页并 browser_observe 后再次调用 browser_export_table(..., append=true) 即可续写；最后用 datatable 工具精确统计。", csvPath)
		if res.Output != wantOut || !res.Display || res.Title != "导出网页表格" {
			t.Fatalf("browser_export_table 输出/外壳异常：res=%+v\nwant=%s", res, wantOut)
		}
		data, err := os.ReadFile(csvPath)
		if err != nil {
			t.Fatalf("读取导出文件: %v", err)
		}
		wantCSV := "\xef\xbb\xbf" + "编号,标题,状态,负责人\n" +
			"BUG-001,登录页错位,已修复,张三\n" +
			"BUG-002,导出乱码,处理中,李四\n" +
			"BUG-003,列表分页失效,新建,王五\n" +
			"BUG-004,附件下载慢,处理中,赵六\n" +
			"BUG-005,权限提示误导,新建,钱七\n"
		if string(data) != wantCSV {
			t.Fatalf("导出 CSV 与迁移前不一致：\n%s", string(data))
		}
	})

	t.Run("browser_downloads", func(t *testing.T) {
		dir := browser.DownloadsDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(dir, "spec033.txt")
		if err := os.WriteFile(src, []byte("download-body"), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		info, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		stamp := info.ModTime().Format("01-02 15:04:05")
		res, err := runBrowserDownloads(ctx, map[string]interface{}{"action": "list"})
		if err != nil {
			t.Fatalf("browser_downloads list: %v", err)
		}
		wantList := fmt.Sprintf("受控下载目录：%s\n共 1 个文件：\n- spec033.txt (13 B, %s)\n", dir, stamp)
		if res.Output != wantList || res.Title != "浏览器下载" {
			t.Fatalf("browser_downloads list 输出异常：res=%+v\nwant=%s", res, wantList)
		}
		res, err = runBrowserDownloads(ctx, map[string]interface{}{"action": "copy", "file": "spec033.txt", "dest": "copy.txt"})
		if err != nil {
			t.Fatalf("browser_downloads copy: %v", err)
		}
		dest := filepath.Join(ctx.WorkDir, "copy.txt")
		wantCopy := fmt.Sprintf("已复制 spec033.txt (13 B) 到 %s，现在可用 datatable 读取统计。", dest)
		if res.Output != wantCopy || !res.Display || res.Title != "复制下载文件" {
			t.Fatalf("browser_downloads copy 输出/外壳异常：res=%+v\nwant=%s", res, wantCopy)
		}
		if data, err := os.ReadFile(dest); err != nil || string(data) != "download-body" {
			t.Fatalf("复制内容异常：%q err=%v", string(data), err)
		}
	})

	t.Run("browser_close", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			res, err := runBrowserClose(ctx, map[string]interface{}{})
			if err != nil {
				t.Fatalf("browser_close #%d: %v", i+1, err)
			}
			if res.Output != "已关闭后台自动化浏览器进程（登录态已保留）。" || res.Title != "浏览器已关闭" {
				t.Fatalf("browser_close #%d 输出/外壳异常：%+v", i+1, res)
			}
			if st := browser.Default().Status(currentBrowserCfg()); st.Running {
				t.Fatalf("browser_close #%d 后 Status.Running 仍为 true", i+1)
			}
		}
	})
}

// SPEC-039 AC-2/AC-5：标签页列表/切换走 core Page 列表，切换后旧守卫连接
// 与 core activeTarget 指向同一页，后续 browser_act 不误操作旧页。
func TestBrowserTabsCoreContext(t *testing.T) {
	requireChromium109ForTools(t)
	srv, ctx := browserToolFixtures(t)

	if _, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/popup.html"}); err != nil {
		t.Fatalf("browser_open popup: %v", err)
	}
	if _, err := runBrowserAct(ctx, map[string]interface{}{"action": "click", "selector": "#open-popup"}); err != nil {
		t.Fatalf("打开新标签: %v", err)
	}

	var firstID, secondID string
	deadline := time.Now().Add(10 * time.Second)
	for {
		res, err := runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
		if err != nil {
			t.Fatalf("browser_tabs list: %v", err)
		}
		firstID = tabIDFromOutput(res.Output, "/popup.html")
		secondID = tabIDFromOutput(res.Output, "/form.html?from=popup")
		if (firstID != "" && secondID != "") || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if firstID == "" || secondID == "" {
		t.Fatalf("browser_tabs list 未同时发现两个标签页：first=%q second=%q", firstID, secondID)
	}

	sw, err := runBrowserTabs(ctx, map[string]interface{}{"action": "switch", "target": secondID})
	if err != nil {
		t.Fatalf("browser_tabs switch: %v", err)
	}
	if !strings.Contains(sw.Output, "已切换到标签页") || !strings.Contains(sw.Output, "form.html?from=popup") {
		t.Fatalf("switch 输出异常：%s", sw.Output)
	}
	res, err := runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("browser_tabs list after switch: %v", err)
	}
	marked := false
	for _, line := range strings.Split(res.Output, "\n") {
		if strings.Contains(line, "id="+secondID+" ") && strings.HasPrefix(line, "* ") {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("switch 后列表未标记当前标签 %s：\n%s", secondID, res.Output)
	}

	if _, err := runBrowserAct(ctx, map[string]interface{}{
		"action": "type", "selector": "#name", "text": "切页输入",
	}); err != nil {
		t.Fatalf("switch 后 browser_act: %v", err)
	}
	p, err := browser.Default().CorePage(baseContext(ctx), currentBrowserCfg())
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	var got string
	if err := p.EvalJS(ctx.Ctx, "document.getElementById('name').value", &got); err != nil {
		t.Fatalf("EvalJS: %v", err)
	}
	if got != "切页输入" {
		t.Fatalf("切换后输入落在错误页面：%q", got)
	}

	closed, err := runBrowserTabs(ctx, map[string]interface{}{"action": "close", "target": secondID})
	if err != nil {
		t.Fatalf("browser_tabs close: %v", err)
	}
	if closed.Output != "已关闭标签页 "+secondID {
		t.Fatalf("close 输出异常：%s", closed.Output)
	}
	res, err = runBrowserTabs(ctx, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("browser_tabs list after close: %v", err)
	}
	if strings.Contains(res.Output, "id="+secondID+" ") {
		t.Fatalf("close 后列表仍含 %s：\n%s", secondID, res.Output)
	}
	if !strings.Contains(res.Output, "id="+firstID+" ") || !strings.Contains(res.Output, "/popup.html") {
		t.Fatalf("关闭活动标签页后其余标签页应保留 %s（不能重启浏览器）：\n%s", firstID, res.Output)
	}
	marked = false
	for _, line := range strings.Split(res.Output, "\n") {
		if strings.Contains(line, "id="+firstID+" ") && strings.HasPrefix(line, "* ") {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("关闭活动标签页后应把当前标签切到 %s：\n%s", firstID, res.Output)
	}
	if st := browser.Default().Status(currentBrowserCfg()); !st.Running {
		t.Fatal("关闭活动标签页后浏览器进程不应退出")
	}
	p, err = browser.Default().CorePage(baseContext(ctx), currentBrowserCfg())
	if err != nil {
		t.Fatalf("关闭活动标签页后 CorePage: %v", err)
	}
	if p.ID() != firstID {
		t.Fatalf("关闭活动标签页后当前页=%s，期望剩余页 %s", p.ID(), firstID)
	}
}

func tabIDFromOutput(out, urlPart string) string {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, urlPart) {
			continue
		}
		i := strings.Index(line, "id=")
		if i < 0 {
			continue
		}
		rest := line[i+3:]
		if j := strings.IndexByte(rest, ' '); j >= 0 {
			rest = rest[:j]
		}
		if rest != "" {
			return rest
		}
	}
	return ""
}
