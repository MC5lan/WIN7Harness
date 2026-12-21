package runner

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

func TestRenderReportsEscapingAndStructure(t *testing.T) {
	res := &RunResult{
		StartedAt:  time.Now().UTC(),
		DurationMS: 1234.5,
		Meta:       RunMeta{Workers: 2, Retries: 1, FailFast: true, Tags: []string{"smoke"}, Artifacts: true},
		Summary:    RunSummary{Total: 3, Passed: 1, Failed: 1, Skipped: 1, TotalSteps: 2},
		Scenarios: []ScenarioResult{
			{
				Name: `xss <script>alert(1)</script>`, Tags: []string{"smoke"}, Status: StatusFailed, DurationMS: 100.25,
				ErrorCode:  core.CodeExpectationFailed,
				Errors:     []string{`<img src=x onerror=alert(1)> & "quote"`},
				SoftErrors: []string{`soft <b>bad</b>`},
				Attempts: []AttemptResult{
					{Attempt: 1, Status: StatusFailed, DurationMS: 50, ErrorCode: core.CodeExpectationFailed, Errors: []string{"attempt1 err"}},
					{Attempt: 2, Status: StatusFailed, DurationMS: 50.25, ErrorCode: core.CodeExpectationFailed, Errors: []string{"attempt2 err"}},
				},
				Steps: []StepResult{
					{Index: 0, Name: "step <x>", Phase: "step", Kind: "expect", Action: "expect.text", Locator: "#a<b>", Status: StatusFailed, DurationMS: 10, Error: "bad & <tag>", ErrorCode: core.CodeExpectationFailed},
				},
				Artifacts: &ScenarioArtifacts{
					Screenshot: "artifacts/x/screenshot.png",
					Trace:      "artifacts/x/trace.zip",
					HAR:        "artifacts/x/har.har",
					Video:      "artifacts/x/video.zip",
					Errors:     []string{"export <fail>"},
				},
			},
			{Name: "ok", Status: StatusPassed, DurationMS: 20, Steps: []StepResult{{Index: 0, Name: "goto", Phase: "step", Kind: "goto", Status: StatusPassed}}},
			{Name: "skipped-one", Status: StatusSkipped, SkippedReason: "fail-fast（已有场景失败）"},
		},
	}
	htmlData, err := RenderHTMLReport(res)
	if err != nil {
		t.Fatalf("RenderHTMLReport: %v", err)
	}
	html := string(htmlData)
	for _, bad := range []string{"<script>", "<img src=x onerror=alert(1)>", "<b>bad</b>", "<x>"} {
		if strings.Contains(html, bad) {
			t.Fatalf("HTML 未转义 %q：\n%s", bad, html)
		}
	}
	for _, want := range []string{
		"&lt;script&gt;", "artifacts/x/screenshot.png", "artifacts/x/trace.zip", "artifacts/x/har.har", "artifacts/x/video.zip",
		"失败证据", "软断言聚合", "W7H Browser Runner Report", "fail-fast",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTML 缺少 %q", want)
		}
	}
	for _, ext := range []string{"<script", "<link", `src="http`, `href="http`, "https://", "http://"} {
		if strings.Contains(html, ext) {
			t.Fatalf("HTML 不应含外部资源/脚本 %q", ext)
		}
	}

	xmlData, err := RenderJUnitXML(res)
	if err != nil {
		t.Fatalf("RenderJUnitXML: %v", err)
	}
	var suites struct {
		XMLName xml.Name `xml:"testsuites"`
		Tests   int      `xml:"tests,attr"`
		Fail    int      `xml:"failures,attr"`
		Skipped int      `xml:"skipped,attr"`
		Suites  []struct {
			Name  string `xml:"name,attr"`
			Cases []struct {
				Name    string `xml:"name,attr"`
				Failure *struct {
					Message string `xml:"message,attr"`
					Type    string `xml:"type,attr"`
					Text    string `xml:",chardata"`
				} `xml:"failure"`
				Skipped *struct {
					Message string `xml:"message,attr"`
				} `xml:"skipped"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil {
		t.Fatalf("JUnit XML 无法解析：%v\n%s", err, xmlData)
	}
	if suites.Tests != 3 || suites.Fail != 1 || suites.Skipped != 1 || len(suites.Suites) != 1 || len(suites.Suites[0].Cases) != 3 {
		t.Fatalf("JUnit 汇总异常：%+v", suites)
	}
	c0 := suites.Suites[0].Cases[0]
	if c0.Name != `xss <script>alert(1)</script>` || c0.Failure == nil || c0.Failure.Type != string(core.CodeExpectationFailed) {
		t.Fatalf("JUnit failure 用例异常：%+v", c0)
	}
	if !strings.Contains(c0.Failure.Text, "attempt1 err") || !strings.Contains(c0.Failure.Text, "attempt2 err") || !strings.Contains(c0.Failure.Text, "soft <b>bad</b>") {
		t.Fatalf("JUnit failure 文本缺少尝试/软错误：%q", c0.Failure.Text)
	}
	if suites.Suites[0].Cases[1].Failure != nil {
		t.Fatalf("通过用例不应有 failure：%+v", suites.Suites[0].Cases[1])
	}
	if suites.Suites[0].Cases[2].Skipped == nil || !strings.Contains(suites.Suites[0].Cases[2].Skipped.Message, "fail-fast") {
		t.Fatalf("skipped 用例异常：%+v", suites.Suites[0].Cases[2])
	}

	jsonData, err := RenderJSONReport(res)
	if err != nil || !json.Valid(jsonData) {
		t.Fatalf("JSON 报告无效：%v", err)
	}
	dir := t.TempDir()
	if err := WriteReports(dir, res); err != nil {
		t.Fatalf("WriteReports: %v", err)
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("报告文件 %s 缺失或为空：%v", name, err)
		}
	}
}

func TestReportsFromRunHaveNoSecrets(t *testing.T) {
	reportDir := t.TempDir()
	eng := newStubEngine()
	eng.afterPage = func(p *stubPage) { p.videoFrames = 1 }
	src := `
name: secret-run
vars:
  password: SECRET-PASSWORD-123
steps:
  - expect: value
    locator: "#pw"
    value: "${password}"
    timeout_ms: 20
`
	res, err := Run(context.Background(), eng, []*Scenario{mustParse(t, src)}, Options{ReportDir: reportDir, CaptureVideo: true})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Scenarios[0].Status != StatusFailed {
		t.Fatalf("场景应失败：%+v", res.Scenarios[0])
	}
	if err := WriteReports(reportDir, res); err != nil {
		t.Fatalf("WriteReports: %v", err)
	}
	htmlData, _ := os.ReadFile(filepath.Join(reportDir, "report.html"))
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	jsonData, _ := os.ReadFile(filepath.Join(reportDir, "report.json"))
	for name, data := range map[string][]byte{"report.html": htmlData, "junit.xml": xmlData, "report.json": jsonData} {
		if strings.Contains(string(data), "SECRET-PASSWORD-123") {
			t.Fatalf("%s 泄漏变量密码明文", name)
		}
	}
	html := string(htmlData)
	for _, want := range []string{"secret-run", "screenshot.png", "trace.zip", "har.har", "video.zip"} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTML 缺少 %q（失败证据应被链接）：%s", want, html)
		}
	}
	if !json.Valid(jsonData) {
		t.Fatal("report.json 不是合法 JSON")
	}
}
