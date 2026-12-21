package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
)

func mustParse(t *testing.T, src string) *Scenario {
	t.Helper()
	sc, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return sc
}

func addVisible(p *stubPage, selector, text string) {
	p.inner.AddElement(fake.Element{Selector: selector, Tag: "div", Text: text, Visible: true, Enabled: true})
}

func TestRunnerRichStepsAndAssertions(t *testing.T) {
	reportDir := t.TempDir()
	eng := newStubEngine()
	var pg *stubPage
	eng.afterPage = func(p *stubPage) {
		pg = p
		p.inner.AddElement(fake.Element{Selector: "#name", Tag: "input", Visible: true, Enabled: true, Editable: true})
		p.inner.AddElement(fake.Element{Selector: "#btn", Tag: "button", Visible: true, Enabled: true})
		addVisible(p, "#status", "已提交")
		p.inner.AddElement(fake.Element{Selector: "#link", Tag: "a", Attrs: map[string]string{"href": "/done"}, Visible: true, Enabled: true})
		addVisible(p, "#row1", "r1")
		// 同一选择器两个匹配：fake 按 Selector 精确匹配。
		p.inner.AddElement(fake.Element{Selector: ".row", Tag: "div", Text: "r1", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: ".row", Tag: "div", Text: "r2", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#hidden", Tag: "div", Text: "秘密", Visible: false, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#file", Tag: "input", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#dl", Tag: "a", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#city", Tag: "select", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#agree", Tag: "input", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#far", Tag: "button", Visible: true, Enabled: true})
	}
	src := `
name: steps-rich
tags: [smoke]
vars:
  tok: abc
  user: yamluser
fixture:
  user: fixture
setup:
  - name: mock
    mock:
      pattern: "**/api/**"
      body: '{"ok":true}'
      headers: {X-Mock: "yes"}
  - name: store
    storage:
      local_set: {token: "${tok}"}
steps:
  - goto: "http://example.test/form.html"
  - action: fill
    locator: "#name"
    value: "${user}"
  - expect: value
    locator: "#name"
    value: "${user}"
  - action: click
    locator: "#btn"
  - expect: text
    locator: "#status"
    value: "已提交"
  - expect: attribute
    locator: "#link"
    attribute: href
    value: "/done"
  - expect: count
    locator: ".row"
    count: 2
  - expect: visible
    locator: "#status"
  - expect: hidden
    locator: "#hidden"
  - expect: attached
    locator: "#hidden"
  - expect: detached
    locator: "#missing"
  - expect: url
    match: contains
    value: "form.html"
  - expect_storage:
      local: {token: "abc"}
  - action: upload
    locator: "#file"
    files: ["${up1}", "${up2}"]
  - action: download
    locator: "#dl"
    file_name: "report.bin"
    size: 16
    directory: "${report.dir}/dl"
  - action: pdf
    path: "${report.dir}/out.pdf"
    print_background: true
  - mock_clear: true
  - storage:
      local_remove: [token]
  - expect_storage:
      absent_local: [token]
  - action: select
    locator: "#city"
    option: sh
  - action: check
    locator: "#agree"
  - action: scroll
    locator: "#far"
    direction: bottom
  - wait: 5
teardown:
  - wait: 5
`
	sc := mustParse(t, src)
	res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{
		Workers: 1, ReportDir: reportDir,
		Vars: map[string]string{"user": "override", "up1": "a.txt", "up2": "b.txt"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Summary.Total != 1 || res.Summary.Passed != 1 || res.Summary.Failed != 0 {
		t.Fatalf("摘要异常：%+v errors=%+v", res.Summary, res.Scenarios[0].Errors)
	}
	sr := res.Scenarios[0]
	if sr.Attempts[0].Status != StatusPassed || len(sr.Steps) != 26 {
		t.Fatalf("步骤结果异常：attempt=%s steps=%d %+v", sr.Attempts[0].Status, len(sr.Steps), sr.Steps)
	}
	if pg == nil {
		t.Fatal("未创建 stub 页面")
	}
	if len(pg.uploadCalls) != 1 || len(pg.uploadCalls[0].Files) != 2 || pg.uploadCalls[0].Files[1] != "b.txt" {
		t.Fatalf("upload 调用异常：%+v", pg.uploadCalls)
	}
	if len(pg.downloadWaits) != 1 || pg.downloadWaits[0].FileName != "report.bin" || pg.downloadWaits[0].Size != 16 {
		t.Fatalf("download 调用异常：%+v", pg.downloadWaits)
	}
	if !strings.HasSuffix(filepath.ToSlash(pg.downloadDir), "/dl") || !filepath.IsAbs(pg.downloadDir) {
		t.Fatalf("download directory=%q", pg.downloadDir)
	}
	if len(pg.pdfCalls) != 1 || !pg.pdfCalls[0].PrintBackground || filepath.Clean(pg.pdfCalls[0].Path) != filepath.Join(reportDir, "out.pdf") {
		t.Fatalf("pdf 调用异常：%+v", pg.pdfCalls)
	}
	if _, err := os.Stat(filepath.Join(reportDir, "out.pdf")); err != nil {
		t.Fatalf("PDF 未落盘：%v", err)
	}
	if len(pg.owner.Routes()) != 0 {
		t.Fatalf("mock_clear 后仍有规则：%+v", pg.owner.Routes())
	}
	if _, ok := pg.local["token"]; ok {
		t.Fatal("local_remove 后 token 仍存在")
	}
	if pg.traceStarts != 1 || pg.harStarts != 1 {
		t.Fatalf("失败证据采集未启动：trace=%d har=%d", pg.traceStarts, pg.harStarts)
	}
	if !pg.harStopped || !pg.traceStopped {
		t.Fatal("成功场景后应停止采集器")
	}
	// 校验 setup/teardown 与 step 阶段都进入步骤结果。
	phases := map[string]int{}
	for _, st := range sr.Steps {
		phases[st.Phase]++
		if st.Status != StatusPassed {
			t.Fatalf("步骤失败：%+v", st)
		}
	}
	if phases["setup"] != 2 || phases["step"] != 23 || phases["teardown"] != 1 {
		t.Fatalf("阶段步骤数异常：%+v", phases)
	}
}

func TestRunnerParallelOrderingAndContextsClosed(t *testing.T) {
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) { addVisible(p, "#ok", "ok") }
	mk := func(name string, waitMS int) *Scenario {
		return mustParse(t, "name: "+name+"\nsteps:\n  - goto: http://example.test/\n  - wait: "+itoa(waitMS)+"\n  - expect: visible\n    locator: '#ok'\n")
	}
	scs := []*Scenario{mk("s1", 25), mk("s2", 0), mk("s3", 15), mk("s4", 1)}
	res, err := Run(context.Background(), eng, scs, Options{Workers: 4, StepTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Summary.Passed != 4 || res.Summary.Total != 4 {
		t.Fatalf("并行摘要异常：%+v", res.Summary)
	}
	for i, want := range []string{"s1", "s2", "s3", "s4"} {
		if res.Scenarios[i].Name != want || res.Scenarios[i].Status != StatusPassed {
			t.Fatalf("结果未按输入保序：%d=%+v", i, res.Scenarios[i])
		}
	}
	if got := eng.created; got != 4 {
		t.Fatalf("created=%d，期望 4", got)
	}
	if got := eng.closed; got != 4 {
		t.Fatalf("closed=%d，期望 4（每个场景 Context 必须关闭）", got)
	}
	for _, opt := range eng.SeenContexts() {
		if !opt.Isolated {
			t.Fatalf("场景 Context 必须 Isolated：%+v", opt)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestRunnerRetryAttempts(t *testing.T) {
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) {
		if p.seq > 1 {
			addVisible(p, "#ok", "ready")
		}
	}
	sc := mustParse(t, "name: retry\nsteps:\n  - expect: visible\n    locator: '#ok'\n    timeout_ms: 40\n")
	res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{Retries: 1, StepTimeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	sr := res.Scenarios[0]
	if sr.Status != StatusPassed || len(sr.Attempts) != 2 {
		t.Fatalf("重试结果异常：status=%s attempts=%d errors=%+v", sr.Status, len(sr.Attempts), sr.Errors)
	}
	if sr.Attempts[0].Status != StatusFailed || sr.Attempts[0].ErrorCode != core.CodeExpectationFailed {
		t.Fatalf("首次尝试应失败：%+v", sr.Attempts[0])
	}
	if sr.Attempts[1].Status != StatusPassed {
		t.Fatalf("第二次尝试应通过：%+v", sr.Attempts[1])
	}
	if eng.created != 2 || eng.closed != 2 {
		t.Fatalf("attempt Context 生命周期异常：created=%d closed=%d", eng.created, eng.closed)
	}
	// 场景级 retries: 0 覆盖 Options.Retries。
	eng2 := newStubEngine()
	sc2 := mustParse(t, "name: retry-override\nretries: 0\nsteps:\n  - expect: visible\n    locator: '#ok'\n    timeout_ms: 30\n")
	res2, err := Run(context.Background(), eng2, []*Scenario{sc2}, Options{Retries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Scenarios[0].Attempts) != 1 || res2.Scenarios[0].Status != StatusFailed {
		t.Fatalf("场景级 retries=0 应只跑 1 次：%+v", res2.Scenarios[0].Attempts)
	}
}

func TestRunnerTimeoutsAndFailFast(t *testing.T) {
	t.Run("scenario timeout", func(t *testing.T) {
		eng := newStubEngine()
		sc := mustParse(t, "name: timeout-scenario\ntimeout_ms: 40\nsteps:\n  - wait: 500\n")
		start := time.Now()
		res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		sr := res.Scenarios[0]
		if sr.Status != StatusFailed || sr.ErrorCode != core.CodeTimeout {
			t.Fatalf("场景超时应为 timeout：status=%s code=%s errors=%+v", sr.Status, sr.ErrorCode, sr.Errors)
		}
		if time.Since(start) > 400*time.Millisecond {
			t.Fatalf("场景超时未及时中止：%v", time.Since(start))
		}
	})
	t.Run("step timeout", func(t *testing.T) {
		eng := newStubEngine()
		sc := mustParse(t, "name: timeout-step\nsteps:\n  - action: click\n    locator: '#missing'\n    timeout_ms: 40\n")
		res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{StepTimeout: 2 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		sr := res.Scenarios[0]
		if sr.Status != StatusFailed || sr.ErrorCode != core.CodeTimeout {
			t.Fatalf("步骤超时应为 timeout：status=%s code=%s errors=%+v", sr.Status, sr.ErrorCode, sr.Errors)
		}
	})
	t.Run("fail fast", func(t *testing.T) {
		eng := newStubEngine()
		eng.afterPage = func(p *stubPage) { addVisible(p, "#ok", "ok") }
		bad := mustParse(t, "name: bad\nsteps:\n  - expect: visible\n    locator: '#missing'\n    timeout_ms: 30\n")
		good := mustParse(t, "name: good\nsteps:\n  - wait: 80\n  - expect: visible\n    locator: '#ok'\n")
		res, err := Run(context.Background(), eng, []*Scenario{bad, good}, Options{Workers: 1, FailFast: true})
		if err != nil {
			t.Fatal(err)
		}
		if res.Summary.Total != 2 || res.Summary.Failed != 1 || res.Summary.Skipped != 1 {
			t.Fatalf("fail-fast 摘要异常：%+v", res.Summary)
		}
		if res.Scenarios[1].Status != StatusSkipped || !strings.Contains(res.Scenarios[1].SkippedReason, "fail-fast") {
			t.Fatalf("第二场景应 skipped：%+v", res.Scenarios[1])
		}
	})
}

func TestRunnerSoftAssertionsAggregate(t *testing.T) {
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) {
		addVisible(p, "#ok", "hello")
		addVisible(p, "#btn", "点击")
	}
	src := `
name: soft
steps:
  - expect: visible
    locator: "#missing"
    timeout_ms: 30
    soft: true
  - expect: text
    locator: "#ok"
    value: "wrong"
    timeout_ms: 30
    soft: true
  - expect: text
    locator: "#ok"
    value: "hello"
  - action: click
    locator: "#btn"
`
	res, err := Run(context.Background(), eng, []*Scenario{mustParse(t, src)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	sr := res.Scenarios[0]
	if sr.Status != StatusFailed || sr.ErrorCode != core.CodeExpectationFailed {
		t.Fatalf("软断言最终应失败且错误码 expectation_failed：%+v", sr)
	}
	if len(sr.SoftErrors) != 2 {
		t.Fatalf("软错误数量=%d：%+v", len(sr.SoftErrors), sr.SoftErrors)
	}
	if len(sr.Steps) != 4 {
		t.Fatalf("软断言后应继续执行后续步骤：steps=%d", len(sr.Steps))
	}
	if sr.Steps[2].Status != StatusPassed || sr.Steps[3].Status != StatusPassed {
		t.Fatalf("后续步骤应通过：%+v", sr.Steps)
	}
	if sr.Steps[0].Soft != true || sr.Steps[0].ErrorCode != core.CodeExpectationFailed {
		t.Fatalf("软断言步骤结果异常：%+v", sr.Steps[0])
	}
}

func TestRunnerFailureArtifacts(t *testing.T) {
	reportDir := t.TempDir()
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) { p.videoFrames = 2 }
	sc := mustParse(t, "name: 失败/证据\nsteps:\n  - goto: http://example.test/\n  - expect: visible\n    locator: '#missing'\n    timeout_ms: 30\n")
	res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{ReportDir: reportDir, CaptureVideo: true})
	if err != nil {
		t.Fatal(err)
	}
	sr := res.Scenarios[0]
	if sr.Status != StatusFailed {
		t.Fatalf("场景应失败：%+v", sr)
	}
	a := sr.Artifacts
	if a == nil || a.Screenshot == "" || a.Trace == "" || a.HAR == "" || a.Video == "" {
		t.Fatalf("失败证据不全：%+v", a)
	}
	checks := map[string]string{
		a.Screenshot: "fake-png",
		a.Trace:      "TRACE-STUB",
		a.HAR:        "HAR-STUB",
		a.Video:      "VIDEO-STUB",
	}
	for rel, want := range checks {
		if strings.Contains(rel, "\\") || filepath.IsAbs(rel) {
			t.Fatalf("报告内产物路径应为相对正斜杠路径：%q", rel)
		}
		data, err := os.ReadFile(filepath.Join(reportDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读取证据 %s 失败：%v", rel, err)
		}
		if !strings.Contains(string(data), want) {
			t.Fatalf("证据 %s 内容=%q，期望包含 %q", rel, string(data), want)
		}
	}
	// 禁用时不应产生产物。
	reportDir2 := t.TempDir()
	eng2 := newStubEngine()
	res2, err := Run(context.Background(), eng2, []*Scenario{mustParse(t, "name: noart\nsteps:\n  - expect: visible\n    locator: '#missing'\n    timeout_ms: 30\n")}, Options{ReportDir: reportDir2, DisableArtifacts: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Scenarios[0].Artifacts != nil {
		t.Fatalf("DisableArtifacts 时不应产出证据：%+v", res2.Scenarios[0].Artifacts)
	}
	if entries, _ := os.ReadDir(reportDir2); len(entries) != 0 {
		t.Fatalf("DisableArtifacts 时报告目录不应写文件：%v", entries)
	}
}

func TestRunnerContextOptionsAndStorageState(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	state := map[string]interface{}{
		"cookies": []map[string]interface{}{{"name": "sid", "value": "v", "domain": "example.test", "path": "/", "expires": 1893456000}},
		"origins": []map[string]interface{}{{"origin": "http://example.test", "localStorage": []map[string]string{{"name": "k", "value": "v"}}}},
	}
	data, _ := json.Marshal(state)
	if err := os.WriteFile(statePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	src := `
name: ctx-opts
vars:
  loc: zh-CN
context:
  viewport: {width: 400, height: 300, device_scale_factor: 2, mobile: true, has_touch: true}
  locale: "${loc}"
  timezone: Asia/Shanghai
  user_agent: "UA-Test"
  accept_language: "zh-CN"
  platform: TestPlatform
  color_scheme: dark
  reduced_motion: reduce
  permissions: [geolocation]
  geolocation: {latitude: 31.2, longitude: 121.4, accuracy: 5}
  cpu_throttling_rate: 2
  storage_state: state.json
steps: []
`
	sc, err := Load([]byte(src), filepath.Join(dir, "scenario.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	eng := newStubEngine()
	res, err := Run(context.Background(), eng, []*Scenario{sc}, Options{})
	if err != nil || res.Summary.Passed != 1 {
		t.Fatalf("Run: %v res=%+v", err, res)
	}
	seen := eng.SeenContexts()
	if len(seen) != 1 {
		t.Fatalf("seen=%d", len(seen))
	}
	o := seen[0]
	if !o.Isolated || o.Viewport == nil || o.Viewport.Width != 400 || o.Viewport.Height != 300 || o.Viewport.DeviceScaleFactor != 2 || !o.Viewport.Mobile || !o.Viewport.HasTouch {
		t.Fatalf("viewport/isolated 异常：%+v %+v", o.Isolated, o.Viewport)
	}
	if o.Locale != "zh-CN" || o.TimezoneID != "Asia/Shanghai" || o.UserAgent != "UA-Test" || o.Platform != "TestPlatform" ||
		o.ColorScheme != "dark" || o.ReducedMotion != "reduce" || o.CPUThrottlingRate != 2 || len(o.Permissions) != 1 || o.Permissions[0] != "geolocation" ||
		o.Geolocation == nil || o.Geolocation.Latitude != 31.2 || o.Geolocation.Accuracy != 5 {
		t.Fatalf("ContextOptions 字段异常：%+v", o)
	}
	if o.StorageState == nil || len(o.StorageState.Cookies) != 1 || o.StorageState.Cookies[0].Name != "sid" ||
		len(o.StorageState.Origins) != 1 || o.StorageState.Origins[0].LocalStorage[0].Value != "v" {
		t.Fatalf("storageState 解析异常：%+v", o.StorageState)
	}

	// 缺失 storage_state 文件返回 invalid_scenario。
	sc2 := mustParse(t, "name: missing-state\ncontext:\n  storage_state: nope.json\nsteps: []\n")
	res2, err := Run(context.Background(), newStubEngine(), []*Scenario{sc2}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Scenarios[0].Status != StatusFailed || res2.Scenarios[0].ErrorCode != core.CodeInvalidScenario {
		t.Fatalf("缺失 storage_state 应 invalid_scenario：%+v", res2.Scenarios[0])
	}
}

func TestRunnerRunErrorsAndFiltering(t *testing.T) {
	if _, err := Run(context.Background(), nil, nil, Options{}); err == nil || !core.IsCode(err, core.CodeRunnerFailed) {
		t.Fatalf("nil engine 应 runner_failed：%v", err)
	}
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) { addVisible(p, "#ok", "ok") }
	dup := []*Scenario{mustParse(t, "name: dup\nsteps: []\n"), mustParse(t, "name: dup\nsteps: []\n")}
	if _, err := Run(context.Background(), eng, dup, Options{}); err == nil || !core.IsCode(err, core.CodeInvalidScenario) {
		t.Fatalf("重复场景名应 invalid_scenario：%v", err)
	}
	scs := []*Scenario{
		mustParse(t, "name: a\ntags: [smoke]\nsteps: []\n"),
		mustParse(t, "name: b\ntags: [ui]\nsteps: []\n"),
		mustParse(t, "name: c\ntags: [smoke]\nsteps: []\n"),
	}
	res, err := Run(context.Background(), eng, scs, Options{Tags: []string{"smoke"}, ShardIndex: 2, ShardTotal: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Total != 1 || res.Scenarios[0].Name != "c" {
		t.Fatalf("过滤/分片结果异常：%+v", res.Scenarios)
	}
}

func TestEvaluateExpectationAllKinds(t *testing.T) {
	eng := newStubEngine()
	var pg *stubPage
	eng.afterPage = func(p *stubPage) {
		pg = p
		addVisible(p, "#txt", "hello world")
		p.inner.AddElement(fake.Element{Selector: "#hid", Tag: "div", Text: "x", Visible: false, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#inp", Tag: "input", Value: "super-secret-password", Visible: true, Enabled: true, Editable: true})
		p.inner.AddElement(fake.Element{Selector: ".item", Tag: "div", Text: "1", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: ".item", Tag: "div", Text: "2", Visible: true, Enabled: true})
		p.inner.AddElement(fake.Element{Selector: "#link", Tag: "a", Attrs: map[string]string{"href": "/a"}, Visible: true, Enabled: true})
	}
	ctx := context.Background()
	cRaw, err := eng.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	p, err := cRaw.NewPage(ctx, core.PageOptions{URL: "http://example.test/x"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		opt  ExpectOptions
		ok   bool
		code core.Code
	}{
		{"text exact", ExpectOptions{Kind: "text", Locator: "#txt", Value: "hello world"}, true, ""},
		{"text trim", ExpectOptions{Kind: "text", Locator: "#txt", Value: "  hello world  "}, true, ""},
		{"text contains", ExpectOptions{Kind: "text", Locator: "#txt", Match: "contains", Value: "world"}, true, ""},
		{"text regex", ExpectOptions{Kind: "text", Locator: "#txt", Match: "regex", Value: "^hello"}, true, ""},
		{"text wrong", ExpectOptions{Kind: "text", Locator: "#txt", Value: "nope", Timeout: 40 * time.Millisecond}, false, core.CodeExpectationFailed},
		{"value ok", ExpectOptions{Kind: "value", Locator: "#inp", Value: "super-secret-password"}, true, ""},
		{"value wrong", ExpectOptions{Kind: "value", Locator: "#inp", Value: "other-secret", Timeout: 40 * time.Millisecond}, false, core.CodeExpectationFailed},
		{"count ok", ExpectOptions{Kind: "count", Locator: ".item", Count: 2, HasCount: true}, true, ""},
		{"count wrong", ExpectOptions{Kind: "count", Locator: ".item", Count: 1, HasCount: true, Timeout: 40 * time.Millisecond}, false, core.CodeExpectationFailed},
		{"attr ok", ExpectOptions{Kind: "attribute", Locator: "#link", Attribute: "href", Value: "/a"}, true, ""},
		{"attr missing", ExpectOptions{Kind: "attribute", Locator: "#link", Attribute: "title", Value: "", Timeout: 40 * time.Millisecond}, false, core.CodeExpectationFailed},
		{"visible", ExpectOptions{Kind: "visible", Locator: "#txt"}, true, ""},
		{"hidden", ExpectOptions{Kind: "hidden", Locator: "#hid"}, true, ""},
		{"attached hidden", ExpectOptions{Kind: "attached", Locator: "#hid"}, true, ""},
		{"detached", ExpectOptions{Kind: "detached", Locator: "#missing"}, true, ""},
		{"url exact", ExpectOptions{Kind: "url", Value: "http://example.test/x"}, true, ""},
		{"url contains", ExpectOptions{Kind: "url", Match: "contains", Value: "example.test"}, true, ""},
		{"url wrong", ExpectOptions{Kind: "url", Value: "nope", Timeout: 40 * time.Millisecond}, false, core.CodeExpectationFailed},
		{"invalid selector", ExpectOptions{Kind: "text", Locator: "role=[bad", Value: "x", Timeout: 100 * time.Millisecond}, false, core.CodeInvalidSelector},
		{"invalid regex", ExpectOptions{Kind: "text", Locator: "#txt", Match: "regex", Value: "["}, false, core.CodeInvalidScenario},
	}
	if pg == nil {
		t.Fatal("stub page 未创建")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := EvaluateExpectation(ctx, p, tc.opt)
			if tc.ok {
				if err != nil {
					t.Fatalf("期望通过，实际 %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("期望失败，实际通过")
			}
			if !core.IsCode(err, tc.code) {
				t.Fatalf("错误码=%v，期望 %s：%v", err, tc.code, err)
			}
			if tc.name == "value wrong" {
				if strings.Contains(err.Error(), "super-secret-password") || strings.Contains(err.Error(), "other-secret") {
					t.Fatalf("value 断言错误泄漏明文：%v", err)
				}
			}
		})
	}
}
