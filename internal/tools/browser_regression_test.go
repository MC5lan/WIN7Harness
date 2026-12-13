//go:build windows

package tools

import (
	"context"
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
	})

	t.Run("browser_export_table", func(t *testing.T) {
		if _, err := runBrowserOpen(ctx, map[string]interface{}{"url": srv.URL + "/table.html"}); err != nil {
			t.Fatalf("打开表格页: %v", err)
		}
		res, err := runBrowserExportTable(ctx, map[string]interface{}{"path": "bugs.csv"})
		if err != nil {
			t.Fatalf("browser_export_table: %v", err)
		}
		if !strings.Contains(res.Output, "已导出 5 行") {
			t.Fatalf("browser_export_table 输出异常：%s", res.Output)
		}
		data, err := os.ReadFile(filepath.Join(ctx.WorkDir, "bugs.csv"))
		if err != nil {
			t.Fatalf("读取导出文件: %v", err)
		}
		if !strings.Contains(string(data), "BUG-001") {
			t.Fatalf("导出 CSV 缺少首行数据：%s", string(data))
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
		res, err := runBrowserDownloads(ctx, map[string]interface{}{"action": "list"})
		if err != nil {
			t.Fatalf("browser_downloads list: %v", err)
		}
		if !strings.Contains(res.Output, "spec033.txt") {
			t.Fatalf("browser_downloads 未列出文件：%s", res.Output)
		}
		res, err = runBrowserDownloads(ctx, map[string]interface{}{"action": "copy", "file": "spec033.txt", "dest": "copy.txt"})
		if err != nil {
			t.Fatalf("browser_downloads copy: %v", err)
		}
		if !strings.Contains(res.Output, "已复制") {
			t.Fatalf("browser_downloads copy 输出异常：%s", res.Output)
		}
		if data, err := os.ReadFile(filepath.Join(ctx.WorkDir, "copy.txt")); err != nil || string(data) != "download-body" {
			t.Fatalf("复制内容异常：%q err=%v", string(data), err)
		}
	})

	t.Run("browser_close", func(t *testing.T) {
		res, err := runBrowserClose(ctx, map[string]interface{}{})
		if err != nil {
			t.Fatalf("browser_close: %v", err)
		}
		if !strings.Contains(res.Output, "已关闭") {
			t.Fatalf("browser_close 输出异常：%s", res.Output)
		}
		if st := browser.Default().Status(currentBrowserCfg()); st.Running {
			t.Fatal("browser_close 后 Status.Running 仍为 true")
		}
	})
}
