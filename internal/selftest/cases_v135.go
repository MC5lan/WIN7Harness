package selftest

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser"
	appcore "win7harness/internal/core"
	"win7harness/internal/runner"
	"win7harness/internal/tools"
)

// v1.35 浏览器核心 M7 冒烟（SPEC-078 AC-1）。
// 有 Chromium 109 时执行 Runner 与高层 Agent 工具冒烟；缺运行时、非 Windows 或 386 返回 skip。

// ST88 浏览器核心 M7 Runner：串/并行场景、HTML/JUnit/JSON 报告与失败证据（screenshot/trace/HAR）。
func caseBrowserM7RunnerSmoke(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M7 Runner 冒烟"
	}
	tmpDir, err := os.MkdirTemp("", "w7h-m7-smoke-runner-*")
	if err != nil {
		return StatusFail, "创建临时目录失败：" + clipStr(err.Error(), 180), "检查临时目录权限"
	}
	defer os.RemoveAll(tmpDir)
	tmpDir, _ = filepath.Abs(tmpDir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>st88-m7</title></head><body>
<h1 id="title">m7-ok</h1>
<input id="name" type="text" value="">
</body></html>`))
	}))
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := m5SmokeConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{tmpDir}
	cfg.ArtifactsDir = filepath.Join(tmpDir, "fail-artifacts")
	cfg.ArtifactsRetentionDays = 3
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	eng, err := m5SmokeCoreEngine(ctx, m, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220), "检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	passYAML := `name: st88-pass-1
tags: [smoke]
steps:
  - goto: "${base_url}/ok"
  - expect: text
    locator: "#title"
    value: "m7-ok"
`
	fillYAML := `name: st88-pass-2
tags: [smoke]
steps:
  - goto: "${base_url}/ok"
  - action: fill
    locator: "#name"
    value: "smoke-user"
  - expect: value
    locator: "#name"
    value: "smoke-user"
`
	failYAML := `name: st88-fail
tags: [smoke]
steps:
  - goto: "${base_url}/ok"
  - expect: visible
    locator: "#missing-st88"
    timeout_ms: 120
`
	var scs []*runner.Scenario
	for i, src := range []string{passYAML, fillYAML, failYAML} {
		sc, lerr := runner.Load([]byte(src), filepath.Join(tmpDir, fmt.Sprintf("st88-%d.yaml", i+1)))
		if lerr != nil {
			return StatusFail, "解析 ST88 场景失败：" + clipStr(lerr.Error(), 200), "检查 scenes 内置 YAML 与 runner 校验"
		}
		scs = append(scs, sc)
	}
	reportDir := filepath.Join(tmpDir, "report")
	res, err := runner.Run(ctx, eng, scs, runner.Options{
		Workers:         2,
		ScenarioTimeout: 20 * time.Second,
		StepTimeout:     8 * time.Second,
		ReportDir:       reportDir,
		Vars:            map[string]string{"base_url": srv.URL},
	})
	if err != nil {
		return StatusFail, "Runner 执行失败：" + clipStr(err.Error(), 220), "检查 Runner 执行器与引擎装配"
	}
	if res.Summary.Total != 3 || res.Summary.Passed != 2 || res.Summary.Failed != 1 {
		return StatusFail, fmt.Sprintf("Runner 摘要异常：%+v（期望 2 通过 / 1 失败）", res.Summary), "检查并行 worker 与断言/失败路径"
	}
	if err := runner.WriteReports(reportDir, res); err != nil {
		return StatusFail, "写 Runner 报告失败：" + clipStr(err.Error(), 200), "检查报告目录权限与模板"
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if st, serr := os.Stat(filepath.Join(reportDir, name)); serr != nil || st.Size() == 0 {
			return StatusFail, fmt.Sprintf("报告文件缺失/为空：%s err=%v", name, serr), "检查 WriteReports"
		}
	}
	htmlData, _ := os.ReadFile(filepath.Join(reportDir, "report.html"))
	if !strings.Contains(string(htmlData), "st88-pass-1") || !strings.Contains(string(htmlData), "st88-fail") {
		return StatusFail, "HTML 报告缺少场景名", "检查 HTML 报告渲染"
	}
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	var suites struct {
		Tests int `xml:"tests,attr"`
		Fail  int `xml:"failures,attr"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 3 || suites.Fail != 1 {
		return StatusFail, fmt.Sprintf("JUnit 报告异常：%+v err=%v", suites, err), "检查 JUnit XML 生成"
	}
	var failArts *runner.ScenarioArtifacts
	for _, sr := range res.Scenarios {
		if sr.Name == "st88-fail" {
			failArts = sr.Artifacts
		}
	}
	if failArts == nil || failArts.Screenshot == "" || failArts.Trace == "" || failArts.HAR == "" {
		return StatusFail, fmt.Sprintf("失败场景证据不全：%+v", failArts), "检查 Runner 失败自动证据（screenshot/trace/HAR）"
	}
	for _, rel := range []string{failArts.Screenshot, failArts.Trace, failArts.HAR} {
		st, serr := os.Stat(filepath.Join(reportDir, filepath.FromSlash(rel)))
		if serr != nil || st.Size() == 0 {
			return StatusFail, fmt.Sprintf("失败证据文件缺失：%s err=%v", rel, serr), "检查报告目录白名单与失败证据导出"
		}
	}
	entries, err := m6SmokeReadZip(filepath.Join(reportDir, filepath.FromSlash(failArts.Trace)))
	if err != nil {
		return StatusFail, "读取失败 trace.zip 失败：" + clipStr(err.Error(), 180), "检查 Trace 导出"
	}
	if _, ok := entries["trace.json"]; !ok {
		return StatusFail, "失败 trace.zip 缺少 trace.json", "检查 Trace zip 打包"
	}
	return StatusPass, fmt.Sprintf("Runner 3 场景（通过 2 / 失败 1，workers=2），HTML/JUnit/JSON 报告与失败证据齐全"), ""
}

// ST89 浏览器核心 M7 工具：通过高层工具完成 context/open/find/act/expect/pdf 流程。
func caseBrowserM7ToolsSmoke(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行 M7 工具冒烟"
	}
	tmpDir, err := os.MkdirTemp("", "w7h-m7-smoke-tools-*")
	if err != nil {
		return StatusFail, "创建临时目录失败：" + clipStr(err.Error(), 180), "检查临时目录权限"
	}
	defer os.RemoveAll(tmpDir)
	tmpDir, _ = filepath.Abs(tmpDir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>st89-m7-tools</title></head><body>
<h1 id="form-title">st89 form</h1>
<input id="name" type="text" value="">
<button id="login-btn" type="button">登录</button>
<pre id="status">idle</pre>
<script>document.getElementById('login-btn').addEventListener('click', function(){document.getElementById('status').textContent='clicked';});</script>
</body></html>`))
	}))
	defer srv.Close()

	oldCfg := appcore.Get()
	defer appcore.PublishConfig(oldCfg)
	bcfg := m5SmokeConfig()
	bcfg.Mode = "interactive"
	bcfg.AllowedLocalPaths = []string{tmpDir}
	bcfg.ArtifactsDir = filepath.Join(tmpDir, "fail-artifacts")
	bcfg.ArtifactsRetentionDays = 3
	bcfg.Normalize()
	cfg := appcore.DefaultConfig()
	cfg.Browser = bcfg
	appcore.PublishConfig(cfg)

	browser.Default().CloseAll()
	defer browser.Default().CloseAll()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tctx := &tools.Context{
		WorkDir: tmpDir,
		Ctx:     ctx,
		Confirm: func(string, string) bool { return true },
	}
	call := func(name string, args map[string]interface{}) (tools.Result, error) {
		tool, ok := tools.Find(name)
		if !ok {
			return tools.Result{}, fmt.Errorf("工具 %s 未注册", name)
		}
		return tool.Run(tctx, args)
	}
	fail := func(step string, err error) (Status, string, string) {
		msg := step + " 失败："
		if err != nil {
			msg += clipStr(err.Error(), 220)
		}
		return StatusFail, msg, "检查 browser.Default 装配、M7 工具注册与活动页共享逻辑"
	}
	if res, err := call("browser_context", map[string]interface{}{"action": "create", "id": "smoke"}); err != nil {
		return fail("browser_context create", err)
	} else if !strings.Contains(res.Output, "context_id=smoke") {
		return StatusFail, "browser_context create 输出缺少 context_id=smoke：" + clipStr(res.Output, 160), "检查命名上下文创建"
	}
	if res, err := call("browser_open", map[string]interface{}{"url": srv.URL + "/form"}); err != nil {
		return fail("browser_open", err)
	} else if !strings.Contains(res.Output, "st89-m7-tools") {
		return StatusFail, "browser_open 未在命名上下文活动页打开：" + clipStr(res.Output, 160), "检查旧工具与命名 Context 共享活动页"
	}
	if res, err := call("browser_find", map[string]interface{}{"locator": "#name"}); err != nil {
		return fail("browser_find", err)
	} else if !strings.Contains(res.Output, `ref="#name"`) || !strings.Contains(res.Output, "context_id=smoke") {
		return StatusFail, "browser_find 输出异常：" + clipStr(res.Output, 160), "检查 ElementFinder 与上下文 ID 输出"
	}
	if res, err := call("browser_act", map[string]interface{}{"action": "type", "selector": "#name", "text": "smoke-user"}); err != nil {
		return fail("browser_act type", err)
	} else if !strings.Contains(res.Output, "st89-m7-tools") {
		return StatusFail, "browser_act type 输出异常：" + clipStr(res.Output, 160), "检查旧 browser_act 与活动页共享"
	}
	if res, err := call("browser_expect", map[string]interface{}{"assertion": "value", "locator": "#name", "expected": "smoke-user"}); err != nil {
		return fail("browser_expect value", err)
	} else if !strings.Contains(res.Output, "断言通过") {
		return StatusFail, "browser_expect 输出异常：" + clipStr(res.Output, 160), "检查 EvaluateExpectation 与 ValueReader"
	}
	pdfPath := filepath.Join(tmpDir, "smoke.pdf")
	if res, err := call("browser_pdf", map[string]interface{}{"path": pdfPath, "page_ranges": "1"}); err != nil {
		return fail("browser_pdf", err)
	} else if !strings.Contains(res.Output, "PDF 已导出") {
		return StatusFail, "browser_pdf 输出异常：" + clipStr(res.Output, 160), "检查 PDFPrinter 装配"
	}
	if data, rerr := os.ReadFile(pdfPath); rerr != nil || !strings.HasPrefix(string(data), "%PDF-") {
		return StatusFail, fmt.Sprintf("PDF 输出无效：err=%v len=%d", rerr, len(data)), "检查 PDF 落盘与白名单路径"
	}
	if res, err := call("browser_context", map[string]interface{}{"action": "close", "id": "smoke"}); err != nil {
		return fail("browser_context close", err)
	} else if !strings.Contains(res.Output, "已关闭上下文 smoke") {
		return StatusFail, "browser_context close 输出异常：" + clipStr(res.Output, 160), "检查命名上下文关闭与活动目标清理"
	}
	return StatusPass, "高层工具完成 context create/open/find/act/type/expect value/pdf/close 流程", ""
}
