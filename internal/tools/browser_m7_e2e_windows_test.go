//go:build windows

package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/core"
)

func m7ToolsNormalizeDir(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("Abs(%s): %v", dir, err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.Clean(abs)
}

func m7ToolsFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/download/big.bin", func(w http.ResponseWriter, r *http.Request) {
		size := 1024
		if raw := r.URL.Query().Get("size"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &size); err != nil || size < 0 || size > 2<<20 {
				http.Error(w, "size 非法", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="small.bin"`)
		_, _ = io.WriteString(w, strings.Repeat("b", size))
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "只支持 POST", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, "解析 multipart 失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
		type fileInfo struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		}
		files := make([]fileInfo, 0, 4)
		for _, headers := range r.MultipartForm.File {
			for _, fh := range headers {
				files = append(files, fileInfo{Name: filepath.Base(fh.Filename), Size: fh.Size})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "files": files})
	})
	mux.HandleFunc("/m5/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "method": r.Method, "body": string(body)})
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "只支持 GET/HEAD", http.StatusMethodNotAllowed)
			return
		}
		name := path.Clean("/" + r.URL.Path)
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(name, "/"))))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func m7ToolsSetup(t *testing.T) (*httptest.Server, *Context, string, core.BrowserConfig) {
	t.Helper()
	srv := m7ToolsFixtureServer(t)
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	workRoot := m7ToolsNormalizeDir(t, t.TempDir())
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = true
	cfg.Browser.Engine = "chromium109"
	cfg.Browser.Mode = "interactive"
	cfg.Browser.AllowedHosts = []string{"127.0.0.1", "localhost"}
	cfg.Browser.AllowedLocalPaths = []string{workRoot}
	cfg.Browser.ArtifactsDir = filepath.Join(workRoot, "fail-artifacts")
	cfg.Browser.ArtifactsRetentionDays = 3
	cfg.Browser.IdleTimeoutSec = 120
	core.PublishConfig(cfg)
	t.Cleanup(func() {
		browser.Default().CloseAll()
		core.PublishConfig(core.DefaultConfig())
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	tctx := &Context{
		WorkDir: workRoot,
		Ctx:     ctx,
		Confirm: func(string, string) bool { return true },
	}
	return srv, tctx, workRoot, cfg.Browser
}

func m7CallTool(t *testing.T, ctx *Context, name string, args map[string]interface{}) (Result, error) {
	t.Helper()
	tool, ok := Find(name)
	if !ok {
		t.Fatalf("工具 %s 未注册", name)
	}
	return tool.Run(ctx, args)
}

func m7MustTool(t *testing.T, ctx *Context, name string, args map[string]interface{}) Result {
	t.Helper()
	res, err := m7CallTool(t, ctx, name, args)
	if err != nil {
		t.Fatalf("%s(%v) 失败：%v", name, args, err)
	}
	return res
}

func TestBrowserM7E2E(t *testing.T) {
	requireChromium109ForTools(t)
	srv, ctx, workRoot, _ := m7ToolsSetup(t)
	mgr := browser.Default()
	base := baseContext(ctx)

	// 1) 创建命名隔离 Context 并确认旧/新工具共享活动页。
	res := m7MustTool(t, ctx, "browser_context", map[string]interface{}{"action": "create", "id": "flow"})
	if !strings.Contains(res.Output, "context_id=flow") || !strings.Contains(res.Output, "page_id=") {
		t.Fatalf("browser_context create 输出异常：%s", res.Output)
	}
	infos, err := mgr.M7ContextList(base, currentBrowserCfg())
	if err != nil || len(infos) != 1 || infos[0].ID != "flow" || !infos[0].Active {
		t.Fatalf("M7ContextList 异常：%+v err=%v", infos, err)
	}
	pageID := infos[0].PageID

	// 2) 旧 browser_open 在命名上下文活动页上导航。
	res = m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/form.html"})
	if !strings.Contains(res.Output, "fixture: form") {
		t.Fatalf("browser_open 未在命名上下文页打开：%s", res.Output)
	}

	// 3) browser_find：稳定 ref/nth、context/page ID；password 输入值脱敏。
	res = m7MustTool(t, ctx, "browser_find", map[string]interface{}{"locator": "#login-btn"})
	for _, want := range []string{"context_id=flow", "page_id=" + pageID, "count=1", `ref="#login-btn"`, "nth=0", `testid="login-btn"`} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("browser_find 输出缺少 %q：%s", want, res.Output)
		}
	}
	res = m7MustTool(t, ctx, "browser_find", map[string]interface{}{"locator": "#pwd"})
	if !strings.Contains(res.Output, "[REDACTED]") || strings.Contains(res.Output, "initial-secret") {
		t.Fatalf("browser_find 未脱敏 password 值：%s", res.Output)
	}

	// 4) 登录/填表：旧 browser_act + 新 browser_expect 协同。
	res = m7MustTool(t, ctx, "browser_act", map[string]interface{}{"action": "type", "selector": "#name", "text": "工具用户"})
	if !strings.Contains(res.Output, "fixture: form") {
		t.Fatalf("browser_act type 输出异常：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "value", "locator": "#name", "expected": "工具用户"})
	if !strings.Contains(res.Output, "断言通过") || !strings.Contains(res.Output, "context_id=flow") {
		t.Fatalf("browser_expect value 输出异常：%s", res.Output)
	}
	m7MustTool(t, ctx, "browser_act", map[string]interface{}{"action": "click", "selector": "#login-btn"})
	res = m7MustTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "text", "locator": "#event-log", "match": "contains", "expected": "login-btn"})
	if !strings.Contains(res.Output, "断言通过") {
		t.Fatalf("browser_expect text 输出异常：%s", res.Output)
	}
	// 断言失败返回稳定错误码 expectation_failed 且带 context/page ID。
	if _, err := m7CallTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "visible", "locator": "#missing-tool-e2e", "timeout_ms": 100}); err == nil {
		t.Fatal("缺失元素应断言失败")
	} else if !strings.Contains(err.Error(), "expectation_failed") || !strings.Contains(err.Error(), "context_id=flow") {
		t.Fatalf("断言失败错误异常：%v", err)
	}

	// 5) 存储：localStorage / Cookie / storageState 文件。
	m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "set_local", "key": "m7_token", "value": "storage-tool-value"})
	res = m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "get_local"})
	if !strings.Contains(res.Output, "m7_token") || !strings.Contains(res.Output, "storage-tool-value") {
		t.Fatalf("get_local 输出异常：%s", res.Output)
	}
	m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "clear_local"})
	m7MustTool(t, ctx, "browser_storage", map[string]interface{}{
		"action": "set_cookies",
		"cookies": []interface{}{map[string]interface{}{
			"name": "m7_sid", "value": "cookie-tool-val", "domain": "127.0.0.1", "path": "/", "expires": float64(1893456000),
		}},
	})
	res = m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "get_cookies"})
	if !strings.Contains(res.Output, `"name": "m7_sid"`) || !strings.Contains(res.Output, "cookie-tool-val") {
		t.Fatalf("get_cookies 输出异常：%s", res.Output)
	}
	statePath := filepath.Join(workRoot, "state.json")
	res = m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "save_state", "path": statePath})
	if !strings.Contains(res.Output, "storageState 已保存") || !strings.Contains(res.Output, "明文") {
		t.Fatalf("save_state 输出异常：%s", res.Output)
	}
	if data, err := os.ReadFile(statePath); err != nil || !strings.Contains(string(data), "m7_sid") {
		t.Fatalf("storageState 文件异常：err=%v", err)
	}
	m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "clear_cookies"})
	res = m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "load_state", "path": statePath})
	if !strings.Contains(res.Output, "已从文件加载并导入 storageState") {
		t.Fatalf("load_state 输出异常：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "get_cookies"})
	if !strings.Contains(res.Output, "m7_sid") {
		t.Fatalf("load_state 后 Cookie 未恢复：%s", res.Output)
	}
	m7MustTool(t, ctx, "browser_storage", map[string]interface{}{"action": "clear_cookies"})

	// 6) 仿真：viewport + 设备预设列表。
	res = m7MustTool(t, ctx, "browser_emulate", map[string]interface{}{
		"action": "viewport", "viewport": map[string]interface{}{"width": float64(390), "height": float64(844), "device_scale_factor": float64(1)},
	})
	if !strings.Contains(res.Output, "viewport=390x844") {
		t.Fatalf("browser_emulate viewport 输出异常：%s", res.Output)
	}
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/emulation.html"})
	res = m7MustTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "text", "locator": "#emu-state", "match": "contains", "expected": `"innerWidth":390`})
	if !strings.Contains(res.Output, "断言通过") {
		t.Fatalf("viewport 仿真未生效：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_emulate", map[string]interface{}{"action": "list_devices"})
	if !strings.Contains(res.Output, "iphone-13") {
		t.Fatalf("list_devices 输出异常：%s", res.Output)
	}

	// 7) 上传：多文件上传 + 页面 fetch 回显。
	up1 := filepath.Join(workRoot, "upload-one.txt")
	up2 := filepath.Join(workRoot, "upload-two.txt")
	if err := os.WriteFile(up1, []byte("tool-upload-one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(up2, []byte("tool-upload-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/multipart.html"})
	res = m7MustTool(t, ctx, "browser_upload", map[string]interface{}{
		"locator": "#many", "files": []interface{}{up1, up2},
	})
	if !strings.Contains(res.Output, "已上传 2 个文件") || !strings.Contains(res.Output, "upload-one.txt") {
		t.Fatalf("browser_upload 输出异常：%s", res.Output)
	}
	m7MustTool(t, ctx, "browser_act", map[string]interface{}{"action": "click", "selector": "#fetch-upload"})
	res = m7MustTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "text", "locator": "#upload-result", "match": "contains", "expected": "upload-two.txt"})
	if !strings.Contains(res.Output, "断言通过") {
		t.Fatalf("上传 fetch 回显断言失败：%s", res.Output)
	}

	// 8) 受控下载：点击触发 + 白名单目录 + WaitForDownload。
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/download.html"})
	dlDir := filepath.Join(workRoot, "dl-out")
	res = m7MustTool(t, ctx, "browser_download", map[string]interface{}{
		"locator": "#dl-small", "file_name": "small.bin", "size": float64(1024), "directory": dlDir,
	})
	if !strings.Contains(res.Output, "下载完成") || !strings.Contains(res.Output, "small.bin") {
		t.Fatalf("browser_download 输出异常：%s", res.Output)
	}
	dlEntries, err := os.ReadDir(dlDir)
	if err != nil || len(dlEntries) == 0 {
		t.Fatalf("下载目录为空：%v err=%v", dlEntries, err)
	}
	foundSize := false
	for _, de := range dlEntries {
		if info, ierr := de.Info(); ierr == nil && info.Size() == 1024 {
			foundSize = true
		}
	}
	if !foundSize {
		t.Fatalf("下载目录未见 1024 字节文件：%v", dlEntries)
	}
	// SPEC-039：旧 browser_downloads(list) 经 core.DownloadPage 记录看到刚下载的文件
	// （文件落在自定义目录 dl-out，不在 DownloadsDir 顶层，证明数据源已切到 core 记录）。
	res = m7MustTool(t, ctx, "browser_downloads", map[string]interface{}{"action": "list"})
	if !strings.Contains(res.Output, "small.bin") {
		t.Fatalf("browser_downloads(list) 未列出 core 下载记录：%s", res.Output)
	}

	// 9) PDF 导出。
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/pdf.html"})
	pdfPath := filepath.Join(workRoot, "out.pdf")
	res = m7MustTool(t, ctx, "browser_pdf", map[string]interface{}{"path": pdfPath, "print_background": true, "page_ranges": "1"})
	if !strings.Contains(res.Output, "PDF 已导出") {
		t.Fatalf("browser_pdf 输出异常：%s", res.Output)
	}
	pdfData, err := os.ReadFile(pdfPath)
	if err != nil || !bytes.HasPrefix(pdfData, []byte("%PDF-")) {
		t.Fatalf("PDF 文件无效：err=%v len=%d", err, len(pdfData))
	}

	// 10) 视觉回归：capture / approve / compare（160x100 稳定元素）。
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/visual.html"})
	m7MustTool(t, ctx, "browser_expect", map[string]interface{}{"assertion": "visible", "locator": "#visual-target"})
	// load 事件可能早于首帧绘制，等浏览器完成一次绘制再捕获 baseline，避免截图抖动。
	m7MustTool(t, ctx, "browser_act", map[string]interface{}{"action": "wait", "ms": float64(200)})
	res = m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "visual_capture", "locator": "#visual-target"})
	if !strings.Contains(res.Output, "width=160") || !strings.Contains(res.Output, "height=100") {
		t.Fatalf("visual_capture 输出异常：%s", res.Output)
	}
	basePath := filepath.Join(workRoot, "visual-base.png")
	res = m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "visual_approve", "locator": "#visual-target", "baseline_path": basePath, "approver": "tools-e2e"})
	if !strings.Contains(res.Output, "baseline 已审批写入") {
		t.Fatalf("visual_approve 输出异常：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "visual_compare", "locator": "#visual-target", "baseline_path": basePath})
	if !strings.Contains(res.Output, "matched=true") {
		t.Fatalf("visual_compare 应匹配：%s", res.Output)
	}

	// 11) Trace 采集/导出：zip 含 trace.json/viewer.html 且不含表单密码值。
	m7MustTool(t, ctx, "browser_open", map[string]interface{}{"url": srv.URL + "/form.html"})
	m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "trace_start"})
	m7MustTool(t, ctx, "browser_act", map[string]interface{}{"action": "click", "selector": "#login-btn"})
	res = m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "trace_stop"})
	if !strings.Contains(res.Output, "Trace 已停止") {
		t.Fatalf("trace_stop 输出异常：%s", res.Output)
	}
	tracePath := filepath.Join(workRoot, "tool-trace.zip")
	res = m7MustTool(t, ctx, "browser_trace", map[string]interface{}{"action": "trace_export", "path": tracePath})
	if !strings.Contains(res.Output, "Trace 已导出") {
		t.Fatalf("trace_export 输出异常：%s", res.Output)
	}
	zipBytes, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatalf("读取 trace.zip：%v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("打开 trace.zip：%v", err)
	}
	seenTraceJSON, seenViewer := false, false
	for _, f := range zr.File {
		if f.Name == "trace.json" {
			seenTraceJSON = true
		}
		if f.Name == "viewer.html" {
			seenViewer = true
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".png") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 zip 条目 %s：%v", f.Name, err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if strings.Contains(string(b), "initial-secret") {
			t.Fatalf("trace.zip 条目 %s 泄漏 password 输入值", f.Name)
		}
	}
	if !seenTraceJSON || !seenViewer {
		t.Fatalf("trace.zip 缺少 trace.json/viewer.html")
	}

	// 12) browser_run：内联场景 + 工作区内报告目录（独立隔离 profile，不干扰活动浏览器）。
	reportDir := filepath.Join(workRoot, "runner-out")
	inline := "name: tool-inline-run\ntags: [e2e]\nsteps:\n  - goto: \"${base_url}/form.html\"\n  - expect: visible\n    locator: \"#form-title\"\n  - expect: text\n    locator: \"#form-title\"\n    value: \"fixture 表单\"\n"
	res = m7MustTool(t, ctx, "browser_run", map[string]interface{}{
		"action": "run", "scenario": inline, "report_dir": "runner-out", "workers": float64(1),
		"vars": map[string]interface{}{"base_url": srv.URL},
	})
	if !strings.Contains(res.Output, "[PASS] tool-inline-run") || !strings.Contains(res.Output, "报告：") {
		t.Fatalf("browser_run 输出异常：%s", res.Output)
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if info, err := os.Stat(filepath.Join(reportDir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("browser_run 报告 %s 缺失：%v", name, err)
		}
	}
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	var suites struct {
		Tests int `xml:"tests,attr"`
		Fail  int `xml:"failures,attr"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 1 || suites.Fail != 0 {
		t.Fatalf("browser_run JUnit 异常：%+v err=%v", suites, err)
	}

	// 13) 上下文 list/use/close。
	res = m7MustTool(t, ctx, "browser_context", map[string]interface{}{"action": "list"})
	if !strings.Contains(res.Output, "id=flow") || !strings.Contains(res.Output, "page_id="+pageID) {
		t.Fatalf("browser_context list 输出异常：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_context", map[string]interface{}{"action": "use", "id": "flow"})
	if !strings.Contains(res.Output, "已切换到上下文 flow") {
		t.Fatalf("browser_context use 输出异常：%s", res.Output)
	}
	res = m7MustTool(t, ctx, "browser_context", map[string]interface{}{"action": "close", "id": "flow"})
	if !strings.Contains(res.Output, "已关闭上下文 flow") {
		t.Fatalf("browser_context close 输出异常：%s", res.Output)
	}
}
