package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchProtocolAndBuildDomains(t *testing.T) {
	const fixture = `{
	  "version": {"major": "1", "minor": "3"},
	  "domains": [
	    {"domain": "Target", "commands": [{"name": "createBrowserContext"}, {"name": "disposeBrowserContext"}]},
	    {"domain": "Page", "commands": [{"name": "printToPDF", "parameters": [{"name": "transferMode"}]}]}
	  ]
	}`
	srv := newFixtureServer(t, "/json/protocol", fixture)
	proto, version, err := fetchProtocol(context.Background(), srv)
	if err != nil {
		t.Fatalf("fetchProtocol: %v", err)
	}
	if version != "1.3" {
		t.Fatalf("协议版本 = %q，期望 1.3", version)
	}
	domains := buildDomains(proto)
	if len(domains) != 2 {
		t.Fatalf("域数量 = %d，期望 2", len(domains))
	}
	// sortedDomains 按名字排序：Page 在前。
	if domains[0].Name != "Page" || domains[1].Name != "Target" {
		t.Fatalf("域排序错误: %s,%s", domains[0].Name, domains[1].Name)
	}
	if domains[0].Total != 1 || domains[0].Methods[0].Name != "Page.printToPDF" {
		t.Fatalf("Page 域解析错误: %+v", domains[0])
	}
	if domains[0].Methods[0].Supported != statusDeclared {
		t.Fatalf("未探测 method 状态 = %q，期望 declared", domains[0].Methods[0].Supported)
	}
	if domains[0].Status != statusDeclared {
		t.Fatalf("未探测域状态 = %q，期望 declared", domains[0].Status)
	}
}

func TestFetchProtocolRejectsNonLoopback(t *testing.T) {
	if _, _, err := fetchProtocol(context.Background(), "http://example.com:9222"); err == nil {
		t.Fatal("非本机 CDP 地址应被拒绝")
	}
}

func TestSetMethodAndFinalize(t *testing.T) {
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeVersion, "")
	m.setDomains([]Domain{
		{Name: "Target", Methods: []Method{
			{Name: "Target.createBrowserContext", Supported: statusDeclared},
			{Name: "Target.disposeBrowserContext", Supported: statusDeclared},
		}},
		{Name: "Page", Methods: []Method{{Name: "Page.printToPDF", Supported: statusDeclared}}},
	})
	m.setMethod("Target.createBrowserContext", statusSupported, "browserContextId=abc")
	m.setMethod("Target.disposeBrowserContext", statusDeclaredOnly, "CDP 错误 (-32601): not found")
	m.setMethod("Target.getTargets", statusSupported, "targetInfos=2")
	m.Probes = []Probe{{Name: "x", OK: true}, {Name: "y", OK: false, Error: "boom"}}
	m.finalize()

	domains := m.sortedDomains()
	if len(domains) != 2 {
		t.Fatalf("域数量 = %d，期望 2（unsupported method 追加到已有的 Target 域）", len(domains))
	}
	if domains[1].Name != "Target" || domains[1].Total != 3 {
		t.Fatalf("Target 域 = %+v，期望 3 个 method", domains[1])
	}
	if domains[1].Status != statusPartial {
		t.Fatalf("含 declared_only 的域应判 partial，得到 %q", domains[1].Status)
	}
	if domains[0].Status != statusDeclared {
		t.Fatalf("未探测的 Page 域应保持 declared，得到 %q", domains[0].Status)
	}
	if m.Summary.Methods != 4 || m.Summary.Supported != 2 || m.Summary.DeclaredOnly != 1 {
		t.Fatalf("汇总错误: %+v", m.Summary)
	}
	if m.Summary.ProbesOK != 1 || m.Summary.ProbesFailed != 1 {
		t.Fatalf("探测汇总错误: %+v", m.Summary)
	}
}

func TestSetMethodCreatesUndeclaredDomain(t *testing.T) {
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeVersion, "")
	m.setMethod("Security.enable", statusUnsupported, "协议未声明")
	if len(m.Domains) != 1 || m.Domains[0].Name != "Security" || m.Domains[0].Methods[0].Name != "Security.enable" {
		t.Fatalf("未声明 method 未补行: %+v", m.Domains)
	}
	st, _ := m.methodStatus("Security.enable")
	if st != statusUnsupported {
		t.Fatalf("状态 = %q，期望 unsupported", st)
	}
}

func TestWriteMatrixRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeAll, "http://127.0.0.1:18080/oopif.html")
	m.Version = "HeadlessChrome/109.0.5414.0"
	m.Reachable = true
	m.Protocol = "1.3"
	m.setDomains(buildDomains(parseProtocol(t, `{"domains":[{"domain":"Target","commands":[{"name":"createBrowserContext"}]}]}`)))
	m.setMethod("Target.createBrowserContext", statusSupported, "browserContextId=1")
	m.Probes = []Probe{{Name: "Target.createBrowserContext", OK: true, MS: 3, Detail: "browserContextId=1"}}

	jsonPath, mdPath, err := writeMatrix(dir, engineChromium109, m)
	if err != nil {
		t.Fatalf("writeMatrix: %v", err)
	}
	if filepath.Base(jsonPath) != "cdp-capability-matrix.json" || filepath.Base(mdPath) != "cdp-capability-matrix.md" {
		t.Fatalf("默认引擎文件名错误: %s %s", jsonPath, mdPath)
	}
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var back Matrix
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("JSON 不能被 json.Unmarshal 解析（AC-1）: %v", err)
	}
	if back.Engine != engineChromium109 || !back.Reachable || back.Version == "" {
		t.Fatalf("回读字段错误: %+v", back)
	}
	if back.Domains[0].Methods[0].Supported != statusSupported {
		t.Fatalf("回读 method 状态错误: %+v", back.Domains[0])
	}

	md, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(md)
	for _, want := range []string{"CDP 能力矩阵", "Target.createBrowserContext", "探测明细", "`supported`", "M2 已由 `internal/browser/cdp` 接管"} {
		if !strings.Contains(text, want) {
			t.Fatalf("Markdown 缺少 %q", want)
		}
	}
}

func TestWriteMatrixWebView2Suffix(t *testing.T) {
	dir := t.TempDir()
	m := newMatrix(engineWebView2, "http://127.0.0.1:9223", modeVersion, "")
	m.Reachable = false
	m.Reason = "connection refused"
	jsonPath, mdPath, err := writeMatrix(dir, engineWebView2, m)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(jsonPath) != "cdp-capability-matrix-webview2.json" {
		t.Fatalf("WebView2 文件应加后缀，得到 %s", jsonPath)
	}
	md, _ := os.ReadFile(mdPath)
	text := string(md)
	for _, want := range []string{"引擎不可达", "获取方式", "webview2probe", "unreachable"} {
		if !strings.Contains(text, want) {
			t.Fatalf("不可达矩阵缺少 %q:\n%s", want, text)
		}
	}
}

func TestUnreachableMatrixJSON(t *testing.T) {
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeVersion, "")
	m.Reachable = false
	m.Reason = "boom"
	dir := t.TempDir()
	jsonPath, _, err := writeMatrix(dir, engineChromium109, m)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(jsonPath)
	var back map[string]interface{}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("不可达矩阵不是合法 JSON: %v", err)
	}
	if back["reachable"] != false {
		t.Fatalf("reachable 字段应为 false: %v", back["reachable"])
	}
}

func TestM3ProtocolEventsAndKeyCapabilities(t *testing.T) {
	const fixture = `{
	  "version": {"major": "1", "minor": "3"},
	  "domains": [
	    {"domain": "Page", "commands": [{"name": "captureScreenshot"}, {"name": "getLayoutMetrics"}, {"name": "setInterceptFileChooserDialog"}], "events": [{"name": "fileChooserOpened"}]},
	    {"domain": "DOM", "commands": [{"name": "setFileInputFiles"}]},
	    {"domain": "Browser", "commands": [{"name": "setDownloadBehavior"}], "events": [{"name": "downloadWillBegin"}, {"name": "downloadProgress"}]}
	  ]
	}`
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeAll, "")
	m.setDomains(buildDomains(parseProtocol(t, fixture)))

	for _, event := range []string{"Page.fileChooserOpened", "Browser.downloadWillBegin", "Browser.downloadProgress"} {
		st, evidence := m.methodStatus(event)
		if st != statusDeclared || !strings.Contains(evidence, "事件") {
			t.Fatalf("事件 %s 应保留协议声明证据（declared），实际 status=%q evidence=%q", event, st, evidence)
		}
	}
	required := map[string]bool{
		"Page.setInterceptFileChooserDialog": false,
		"DOM.setFileInputFiles":              false,
		"Page.fileChooserOpened":             false,
		"Browser.setDownloadBehavior":        false,
		"Page.setDownloadBehavior":           false,
		"Browser.downloadWillBegin":          false,
		"Browser.downloadProgress":           false,
		"Page.printToPDF":                    false,
		"Page.getLayoutMetrics":              false,
		"Page.captureScreenshot":             false,
	}
	for _, kc := range keyCapabilities {
		if _, ok := required[kc.Method]; ok {
			required[kc.Method] = true
		}
	}
	for method, found := range required {
		if !found {
			t.Fatalf("keyCapabilities 缺少 M3 关键方法/事件 %s", method)
		}
	}
	m.Reachable = true
	md := renderMarkdown(m)
	for _, want := range []string{"Page.captureScreenshot", "Page.setInterceptFileChooserDialog", "Browser.downloadWillBegin(event)", "Page.fileChooserOpened(event)", "事件声明"} {
		if !strings.Contains(md, want) {
			t.Fatalf("Markdown 缺少 M3 能力/事件说明 %q", want)
		}
	}
}

func TestSetEventAndProbeCommandRender(t *testing.T) {
	m := newMatrix(engineChromium109, "http://127.0.0.1:9222", modeAll, "http://127.0.0.1:18080/api.html")
	m.ProbeCommand = probeCommand(options{
		base: "http://127.0.0.1:9222", out: "docs", probe: modeAll, url: "http://127.0.0.1:18080/api.html", engine: engineChromium109,
	})
	m.setDomains([]Domain{{
		Name:    "Fetch",
		Methods: []Method{{Name: "Fetch.enable", Supported: statusSupported}},
		Events:  []Method{{Name: "Fetch.requestPaused", Supported: statusDeclared, Evidence: "协议声明存在（事件，未触发）"}},
	}})
	m.setEvent("Fetch.requestPaused", statusSupported, "事件可达（url=/sw.js）")
	m.setEvent("Fetch.authRequired", statusSupported, "401 挑战可达")
	m.Reachable = true
	md := renderMarkdown(m)

	for _, want := range []string{
		"探测命令",
		`go run ./cmd/cdp_probe -base=http://127.0.0.1:9222 -out=docs -probe=all -url=http://127.0.0.1:18080/api.html`,
		"Fetch.requestPaused(event)",
		"Fetch.authRequired(event)",
		"事件可达（url=/sw.js）",
		"401 挑战可达",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("Markdown 缺少 %q:\n%s", want, md)
		}
	}
	st, evidence := m.methodStatus("Fetch.requestPaused")
	if st != statusSupported || !strings.Contains(evidence, "事件可达") {
		t.Fatalf("事件结论回读错误: %q %q", st, evidence)
	}
	// 未声明事件应显式补行，且不混入 method 列表。
	d := m.domain("Fetch")
	if len(d.Methods) != 1 {
		t.Fatalf("事件不应混入域 method 列表（len=%d），events=%+v", len(d.Methods), d.Events)
	}
	if len(d.Events) != 2 || d.Events[1].Name != "Fetch.authRequired" || d.Events[1].Supported != statusSupported {
		t.Fatalf("未声明事件未补行: %+v", d.Events)
	}
}

func newFixtureServer(t *testing.T, path, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	// fetchProtocol 只允许 loopback；httptest 的 URL 就是 127.0.0.1。
	return srv.URL
}

func parseProtocol(t *testing.T, body string) *protocolDescription {
	t.Helper()
	var p protocolDescription
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("解析协议 fixture: %v", err)
	}
	return &p
}
