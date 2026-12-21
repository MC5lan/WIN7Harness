//go:build windows

package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/runner"
)

// m7FixturePair 在 m4FixtureHandler（含跨域 alt、/download/big.bin、/api/*、/auth/*）
// 基础上补齐 /m5/echo 与 /upload，覆盖 20 场景全部依赖。
func m7FixtureHandler(t *testing.T, altOrigin string) http.Handler {
	t.Helper()
	base := m4FixtureHandler(t, altOrigin)
	addExtra := func(mux *http.ServeMux) {
		mux.HandleFunc("/m5/echo", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Test, X-M5")
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodPost {
				http.Error(w, "只支持 GET/POST", http.StatusMethodNotAllowed)
				return
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			headers := map[string]string{}
			for name, vals := range r.Header {
				headers[strings.ToLower(name)] = strings.Join(vals, ",")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok": true, "method": r.Method, "url": r.RequestURI, "headers": headers, "body": string(body),
			})
		})
		mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", "POST")
				http.Error(w, "只支持 POST", http.StatusMethodNotAllowed)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
			if err := r.ParseMultipartForm(32 << 20); err != nil {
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
	}
	if mux, ok := base.(*http.ServeMux); ok {
		addExtra(mux)
		return mux
	}
	mux := http.NewServeMux()
	addExtra(mux)
	mux.Handle("/", base)
	return mux
}

func m7FixturePair(t *testing.T) (mainSrv, altSrv *httptest.Server) {
	t.Helper()
	altSrv = httptest.NewServer(m7FixtureHandler(t, ""))
	t.Cleanup(altSrv.Close)
	_, altPort, _ := net.SplitHostPort(strings.TrimPrefix(altSrv.URL, "http://"))
	mainSrv = httptest.NewServer(m7FixtureHandler(t, "http://localhost:"+altPort))
	t.Cleanup(mainSrv.Close)
	return mainSrv, altSrv
}

func m7LoadScenarios(t *testing.T) []*runner.Scenario {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "runner", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 20 {
		t.Fatalf("testdata/runner 场景数=%d，期望 20", len(files))
	}
	out := make([]*runner.Scenario, 0, len(files))
	for _, f := range files {
		sc, err := runner.LoadFile(f)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", filepath.Base(f), err)
		}
		out = append(out, sc)
	}
	return out
}

func m7DumpFailures(t *testing.T, label string, res *runner.RunResult) {
	t.Helper()
	for _, sr := range res.Scenarios {
		if sr.Status == runner.StatusPassed {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "[%s] %s status=%s code=%s errs=%v soft=%v", label, sr.Name, sr.Status, sr.ErrorCode, sr.Errors, sr.SoftErrors)
		for i, att := range sr.Attempts {
			fmt.Fprintf(&b, "\n  attempt %d status=%s code=%s errors=%v", i+1, att.Status, att.ErrorCode, att.Errors)
		}
		for _, st := range sr.Steps {
			if st.Status != runner.StatusPassed {
				fmt.Fprintf(&b, "\n  step #%d %s (%s/%s) locator=%q code=%s error=%s", st.Index, st.Name, st.Phase, st.Action, st.Locator, st.ErrorCode, st.Error)
			}
		}
		t.Errorf("%s", b.String())
	}
}

func TestM7E2E20ScenariosSerialAndParallel(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m7FixturePair(t)
	root := normalizeExistingPathTreeBrowser(t.TempDir())
	upload1 := filepath.Join(root, "upload-one.txt")
	upload2 := filepath.Join(root, "upload-two.txt")
	if err := os.WriteFile(upload1, []byte("m7-upload-one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upload2, []byte("m7-upload-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{root}
	cfg.ArtifactsDir = filepath.Join(root, "fail-artifacts")
	cfg.ArtifactsRetentionDays = 3
	ctx, cancel := context.WithTimeout(context.Background(), 360*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)
	scenarios := m7LoadScenarios(t)
	vars := map[string]string{
		"base_url":     mainSrv.URL,
		"upload_file":  upload1,
		"upload_file2": upload2,
	}
	for _, mode := range []struct {
		name    string
		workers int
	}{{"serial", 1}, {"parallel", 4}} {
		reportDir := filepath.Join(root, "report-"+mode.name)
		start := time.Now()
		res, err := runner.Run(ctx, eng, scenarios, runner.Options{
			Workers:         mode.workers,
			ScenarioTimeout: 45 * time.Second,
			StepTimeout:     10 * time.Second,
			ReportDir:       reportDir,
			Vars:            vars,
		})
		if err != nil {
			t.Fatalf("%s runner.Run: %v", mode.name, err)
		}
		if res.Summary.Total != 20 || res.Summary.Passed != 20 || res.Summary.Failed != 0 || res.Summary.Skipped != 0 {
			m7DumpFailures(t, mode.name, res)
			t.Fatalf("%s 20 场景结果异常：total=%d passed=%d failed=%d skipped=%d（耗时 %v）",
				mode.name, res.Summary.Total, res.Summary.Passed, res.Summary.Failed, res.Summary.Skipped, time.Since(start))
		}
		if err := runner.WriteReports(reportDir, res); err != nil {
			t.Fatalf("%s WriteReports: %v", mode.name, err)
		}
		for _, name := range []string{"report.html", "junit.xml", "report.json"} {
			if info, err := os.Stat(filepath.Join(reportDir, name)); err != nil || info.Size() == 0 {
				t.Fatalf("%s 报告文件 %s 缺失：%v", mode.name, name, err)
			}
		}
		xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
		var suites struct {
			Tests int `xml:"tests,attr"`
			Fail  int `xml:"failures,attr"`
		}
		if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 20 || suites.Fail != 0 {
			t.Fatalf("%s JUnit 汇总异常：%+v err=%v", mode.name, suites, err)
		}
		t.Logf("M7 20 场景 %s 全部通过（workers=%d，耗时 %v）", mode.name, mode.workers, time.Since(start))
	}
	// 上传/下载/PDF 产物确实落在各自报告目录内（串行与并行报告分开）。
	for _, mode := range []string{"serial", "parallel"} {
		reportDir := filepath.Join(root, "report-"+mode)
		if _, err := os.Stat(filepath.Join(reportDir, "pdf", "report.pdf")); err != nil {
			t.Fatalf("%s PDF 未落盘：%v", mode, err)
		}
		dlDir := filepath.Join(reportDir, "downloads")
		entries, err := os.ReadDir(dlDir)
		if err != nil || len(entries) == 0 {
			t.Fatalf("%s 下载目录为空：%v err=%v", mode, entries, err)
		}
	}
}

func TestM7E2EFailureReportArtifacts(t *testing.T) {
	requireChromium109(t)
	mainSrv, _ := m7FixturePair(t)
	root := normalizeExistingPathTreeBrowser(t.TempDir())
	reportDir := filepath.Join(root, "report")
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{root}
	cfg.ArtifactsDir = filepath.Join(root, "fail-artifacts")
	cfg.ArtifactsRetentionDays = 3
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)
	const varSecret = "M7-SECRET-PASSWORD-777"
	src := `
name: m7-failure-evidence
tags: [failure, soft]
vars:
  password: "` + varSecret + `"
steps:
  - goto: "${base_url}/sensitive.html"
  - expect: text
    locator: "#pw"
    value: "${password}"
    timeout_ms: 120
    soft: true
  - expect: value
    locator: "#pw"
    value: "${password}"
    timeout_ms: 120
    soft: true
  - action: fill
    locator: "#q"
    value: "${password}"
  - expect: text
    locator: "#missing-m7"
    value: "nope"
    timeout_ms: 120
`
	sc, err := runner.Load([]byte(src), filepath.Join(root, "failure.yaml"))
	if err != nil {
		t.Fatalf("Load scenario: %v", err)
	}
	res, err := runner.Run(ctx, eng, []*runner.Scenario{sc}, runner.Options{
		Workers:         1,
		ScenarioTimeout: 30 * time.Second,
		StepTimeout:     5 * time.Second,
		ReportDir:       reportDir,
		Vars:            map[string]string{"base_url": mainSrv.URL},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Summary.Total != 1 || res.Summary.Failed != 1 {
		m7DumpFailures(t, "failure", res)
		t.Fatalf("失败场景摘要异常：%+v", res.Summary)
	}
	sr := res.Scenarios[0]
	if sr.Status != runner.StatusFailed || len(sr.SoftErrors) < 2 {
		t.Fatalf("软断言聚合异常：status=%s soft=%+v errors=%+v", sr.Status, sr.SoftErrors, sr.Errors)
	}
	a := sr.Artifacts
	if a == nil || a.Screenshot == "" || a.Trace == "" || a.HAR == "" {
		t.Fatalf("失败证据不全：%+v", a)
	}
	// 1) 截图是真实 PNG。
	shotPath := filepath.Join(reportDir, filepath.FromSlash(a.Screenshot))
	shot, err := os.ReadFile(shotPath)
	if err != nil || !bytes.HasPrefix(shot, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("screenshot.png 非法或缺失：err=%v len=%d", err, len(shot))
	}
	if w, h := m6E2EPNGSize(t, shot); w <= 0 || h <= 0 {
		t.Fatalf("截图尺寸异常：%dx%d", w, h)
	}
	// 2) Trace zip 可打开且脱敏。
	tracePath := filepath.Join(reportDir, filepath.FromSlash(a.Trace))
	entries := m6E2EReadZip(t, tracePath)
	traceJSON, ok := entries["trace.json"]
	if !ok {
		t.Fatalf("trace.zip 缺少 trace.json：%v", entries)
	}
	var doc pwcore.TraceDocument
	if err := json.Unmarshal(traceJSON, &doc); err != nil {
		t.Fatalf("解析 trace.json：%v", err)
	}
	if err := pwcore.ValidateTraceDocument(traceJSON, doc.Summary); err != nil {
		t.Fatalf("trace.json 校验失败：%v", err)
	}
	if viewer := string(entries["viewer.html"]); !strings.Contains(viewer, "W7H Trace Viewer") {
		t.Fatal("trace.zip viewer.html 缺少查看器标识")
	}
	m6E2EAssertNoSecrets(t, "m7 trace.zip", entries, []string{
		varSecret, "DOM-PASSWORD-SECRET-047", "DOM-INPUT-SECRET-047", "DOM-TEXTAREA-SECRET-047", "CONSOLE-SECRET-047",
	})
	// 3) HAR 1.2 可解析且不含场景变量秘密。
	harPath := filepath.Join(reportDir, filepath.FromSlash(a.HAR))
	harData, err := os.ReadFile(harPath)
	if err != nil {
		t.Fatalf("读取 har.har：%v", err)
	}
	var harDoc pwcore.HAR
	if err := json.Unmarshal(harData, &harDoc); err != nil || harDoc.Log.Version != "1.2" || len(harDoc.Log.Entries) == 0 {
		t.Fatalf("har.har 无效：err=%v version=%q entries=%d", err, harDoc.Log.Version, len(harDoc.Log.Entries))
	}
	if strings.Contains(string(harData), varSecret) {
		t.Fatal("har.har 泄漏场景变量密码")
	}
	// 4) 报告落盘：HTML/JUnit/JSON 可用且不含秘密。
	if err := runner.WriteReports(reportDir, res); err != nil {
		t.Fatalf("WriteReports: %v", err)
	}
	htmlData, _ := os.ReadFile(filepath.Join(reportDir, "report.html"))
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	jsonData, _ := os.ReadFile(filepath.Join(reportDir, "report.json"))
	html := string(htmlData)
	for _, want := range []string{"m7-failure-evidence", "screenshot.png", "trace.zip", "har.har", "软断言聚合"} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTML 报告缺少 %q", want)
		}
	}
	for _, ext := range []string{"<script", "<link", `src="http`, `href="http`} {
		if strings.Contains(html, ext) {
			t.Fatalf("HTML 报告不应含外部资源/脚本 %q", ext)
		}
	}
	var suites struct {
		Tests  int `xml:"tests,attr"`
		Fail   int `xml:"failures,attr"`
		Suites []struct {
			Cases []struct {
				Name    string `xml:"name,attr"`
				Failure *struct {
					Text string `xml:",chardata"`
				} `xml:"failure"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 1 || suites.Fail != 1 {
		t.Fatalf("JUnit 解析异常：%+v err=%v", suites, err)
	}
	if len(suites.Suites) != 1 || len(suites.Suites[0].Cases) != 1 || suites.Suites[0].Cases[0].Name != "m7-failure-evidence" ||
		suites.Suites[0].Cases[0].Failure == nil || !strings.Contains(suites.Suites[0].Cases[0].Failure.Text, "soft") && !strings.Contains(suites.Suites[0].Cases[0].Failure.Text, "期望长度") {
		t.Fatalf("JUnit failure 内容异常：%+v", suites)
	}
	var parsed struct {
		Summary runner.RunSummary `json:"summary"`
	}
	if err := json.Unmarshal(jsonData, &parsed); err != nil || parsed.Summary.Failed != 1 {
		t.Fatalf("report.json 无效：err=%v summary=%+v", err, parsed.Summary)
	}
	for name, data := range map[string][]byte{
		"report.html": htmlData, "junit.xml": xmlData, "report.json": jsonData, "har.har": harData,
	} {
		if strings.Contains(string(data), varSecret) {
			t.Fatalf("%s 泄漏场景变量密码", name)
		}
	}
	for _, se := range sr.SoftErrors {
		if strings.Contains(se, varSecret) || strings.Contains(se, "DOM-PASSWORD-SECRET-047") {
			t.Fatalf("软断言错误泄漏敏感值：%s", se)
		}
	}
	// 5) 产物目录内文件集合完整（artifacts/<scenario>-<hash>/...）。
	if info, err := zip.OpenReader(tracePath); err != nil {
		t.Fatalf("zip.OpenReader 失败：%v", err)
	} else {
		_ = info.Close()
	}
}
