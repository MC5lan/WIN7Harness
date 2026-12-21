package runner

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

// reportHTMLTemplate 是离线自包含 HTML 报告；不加载任何外部 CSS/JS/字体/URL。
var reportHTMLTemplate = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>W7H Browser Runner Report</title>
<style>
  body { margin: 0; padding: 20px; font: 14px/1.5 -apple-system, "Segoe UI", "Microsoft YaHei", sans-serif; background: #f5f7fa; color: #1f2933; }
  h1 { margin: 0 0 4px; font-size: 22px; }
  h2 { margin: 0 0 8px; font-size: 17px; }
  h3 { margin: 10px 0 6px; font-size: 14px; }
  .muted { color: #616e7c; font-size: 12px; }
  .summary { background: #fff; border: 1px solid #d9e2ec; border-radius: 6px; padding: 12px; margin: 10px 0 16px; }
  .summary .big { font-size: 16px; font-weight: 600; margin-bottom: 6px; }
  .scenario { background: #fff; border: 1px solid #d9e2ec; border-left: 4px solid #9fb3c8; border-radius: 6px; padding: 12px 14px; margin: 12px 0; }
  .scenario.passed { border-left-color: #2f9e44; }
  .scenario.failed { border-left-color: #c92a2a; }
  .scenario.skipped { border-left-color: #f08c00; }
  .badge { display: inline-block; padding: 1px 7px; border-radius: 3px; font-size: 12px; font-weight: 600; vertical-align: middle; }
  .badge.passed { background: #e3f8e9; color: #0b6b2f; }
  .badge.failed { background: #fde8e8; color: #9b1c1c; }
  .badge.skipped { background: #fff4e6; color: #8a4b08; }
  .tag { display: inline-block; background: #f0f4f8; border-radius: 3px; padding: 0 6px; margin: 0 4px 2px 0; font-size: 12px; }
  .errors { background: #fff5f5; border: 1px solid #ffc9c9; border-radius: 4px; padding: 8px 10px; margin: 8px 0; }
  .soft { background: #fff9db; border: 1px solid #ffe066; border-radius: 4px; padding: 8px 10px; margin: 8px 0; }
  .errors ul, .soft ul { margin: 4px 0; padding-left: 20px; }
  .artifacts { margin: 8px 0; padding: 8px 10px; background: #f8fafc; border: 1px solid #d9e2ec; border-radius: 4px; }
  .artifacts a { margin-right: 12px; }
  .shot { display: block; max-width: 480px; max-height: 320px; border: 1px solid #d9e2ec; margin-top: 6px; background: #fff; }
  table { width: 100%; border-collapse: collapse; font-size: 12px; margin-top: 6px; }
  th, td { border: 1px solid #d9e2ec; padding: 4px 6px; text-align: left; vertical-align: top; word-break: break-word; }
  th { background: #f0f4f8; }
  tr.failed td { background: #fff5f5; }
  td.num { text-align: right; white-space: nowrap; }
  code { background: #f0f4f8; padding: 0 3px; border-radius: 2px; }
  footer { margin-top: 18px; color: #616e7c; font-size: 12px; }
</style>
</head>
<body>
<h1>W7H Browser Runner Report</h1>
<div class="summary">
  <div class="big">总计 {{.Summary.Total}} · 通过 {{.Summary.Passed}} · 失败 {{.Summary.Failed}} · 跳过 {{.Summary.Skipped}}</div>
  <div class="muted">生成时间 {{.GeneratedAt}} · 运行耗时 {{printf "%.1f" .DurationMS}} ms · 步骤 {{.Summary.TotalSteps}} · workers={{.Meta.Workers}} · retries={{.Meta.Retries}} · fail_fast={{.Meta.FailFast}}{{if .Meta.ShardTotal}} · shard={{.Meta.ShardIndex}}/{{.Meta.ShardTotal}}{{end}}{{if .Meta.CaptureVideo}} · video=true{{end}}</div>
  {{if .Meta.Tags}}<div class="muted">包含标签：{{range .Meta.Tags}}<span class="tag">{{.}}</span>{{end}}</div>{{end}}
  {{if .Meta.ExcludeTags}}<div class="muted">排除标签：{{range .Meta.ExcludeTags}}<span class="tag">{{.}}</span>{{end}}</div>{{end}}
</div>
{{range .Scenarios}}
<section class="scenario {{.Status}}">
  <h2>{{.Name}} <span class="badge {{.Status}}">{{.Status}}</span> <span class="muted">耗时 {{printf "%.1f" .DurationMS}} ms{{if .ErrorCode}} · 错误码 <code>{{.ErrorCode}}</code>{{end}}</span></h2>
  {{if .Tags}}<div>{{range .Tags}}<span class="tag">{{.}}</span>{{end}}</div>{{end}}
  {{if .SkippedReason}}<p class="muted">跳过原因：{{.SkippedReason}}</p>{{end}}
  {{if .Errors}}<div class="errors"><h3>错误</h3><ul>{{range .Errors}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
  {{if .SoftErrors}}<div class="soft"><h3>软断言聚合（{{len .SoftErrors}}）</h3><ul>{{range .SoftErrors}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
  {{if .Artifacts}}<div class="artifacts">
    <h3>失败证据</h3>
    {{if .Artifacts.Screenshot}}<a href="{{.Artifacts.Screenshot}}">screenshot</a>{{end}}
    {{if .Artifacts.Trace}}<a href="{{.Artifacts.Trace}}">trace</a>{{end}}
    {{if .Artifacts.HAR}}<a href="{{.Artifacts.HAR}}">HAR</a>{{end}}
    {{if .Artifacts.Video}}<a href="{{.Artifacts.Video}}">video</a>{{end}}
    {{if .Artifacts.Screenshot}}<a href="{{.Artifacts.Screenshot}}"><img class="shot" src="{{.Artifacts.Screenshot}}" alt="失败截图"></a>{{end}}
    {{if .Artifacts.Errors}}<ul>{{range .Artifacts.Errors}}<li class="muted">证据导出错误：{{.}}</li>{{end}}</ul>{{end}}
  </div>{{end}}
  {{if .Attempts}}<table>
    <thead><tr><th>尝试</th><th>状态</th><th>耗时(ms)</th><th>错误码</th><th>错误</th></tr></thead>
    <tbody>{{range .Attempts}}<tr class="{{.Status}}"><td class="num">{{.Attempt}}</td><td>{{.Status}}</td><td class="num">{{printf "%.1f" .DurationMS}}</td><td>{{if .ErrorCode}}<code>{{.ErrorCode}}</code>{{end}}</td><td>{{range .Errors}}<div>{{.}}</div>{{end}}</td></tr>{{end}}</tbody>
  </table>{{end}}
  {{if .Steps}}<h3>步骤</h3>
  <table>
    <thead><tr><th>#</th><th>阶段</th><th>步骤</th><th>动作</th><th>Locator</th><th>状态</th><th>耗时(ms)</th><th>错误码</th><th>错误</th><th>输出</th></tr></thead>
    <tbody>{{range .Steps}}<tr class="{{.Status}}">
      <td class="num">{{.Index}}</td><td>{{.Phase}}</td><td>{{.Name}}{{if .Soft}} <span class="tag">soft</span>{{end}}</td><td>{{.Action}}</td><td>{{.Locator}}</td>
      <td>{{.Status}}</td><td class="num">{{printf "%.1f" .DurationMS}}</td><td>{{if .ErrorCode}}<code>{{.ErrorCode}}</code>{{end}}</td><td>{{.Error}}</td><td>{{.Output}}</td>
    </tr>{{end}}</tbody>
  </table>{{end}}
</section>
{{end}}
<footer>W7H Browser Runner · 离线静态报告（无外部资源）</footer>
</body>
</html>
`))

type reportHTMLView struct {
	GeneratedAt string
	DurationMS  float64
	Meta        RunMeta
	Summary     RunSummary
	Scenarios   []ScenarioResult
}

// RenderHTMLReport 渲染离线自包含 HTML 报告（SPEC-075）。
func RenderHTMLReport(res *RunResult) ([]byte, error) {
	if res == nil {
		return nil, core.NewRunnerFailed("report.html", "RunResult 为空", nil)
	}
	view := reportHTMLView{
		GeneratedAt: time.Now().Format("2006-01-02 15:04:05"),
		DurationMS:  res.DurationMS,
		Meta:        res.Meta,
		Summary:     res.Summary,
		Scenarios:   res.Scenarios,
	}
	var buf bytes.Buffer
	if err := reportHTMLTemplate.Execute(&buf, view); err != nil {
		return nil, core.NewRunnerFailed("report.html", "HTML 模板渲染失败", err)
	}
	return buf.Bytes(), nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func formatScenarioFailureText(sr ScenarioResult) string {
	var lines []string
	for _, e := range sr.Errors {
		lines = append(lines, e)
	}
	for _, e := range sr.SoftErrors {
		if !containsString(lines, e) {
			lines = append(lines, e)
		}
	}
	for i, att := range sr.Attempts {
		if att.Status == StatusPassed {
			continue
		}
		lines = append(lines, fmt.Sprintf("attempt %d: status=%s code=%s duration_ms=%.1f", att.Attempt, att.Status, att.ErrorCode, att.DurationMS))
		for _, e := range att.Errors {
			lines = append(lines, "  "+e)
		}
		_ = i
	}
	if len(lines) == 0 {
		lines = append(lines, "场景失败")
	}
	return strings.Join(lines, "\n")
}

func containsString(list []string, s string) bool {
	for _, it := range list {
		if it == s {
			return true
		}
	}
	return false
}

// RenderJUnitXML 生成 JUnit XML（SPEC-075，M7-07）。
func RenderJUnitXML(res *RunResult) ([]byte, error) {
	if res == nil {
		return nil, core.NewRunnerFailed("junit.xml", "RunResult 为空", nil)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	totalTime := fmt.Sprintf("%.3f", res.DurationMS/1000)
	fmt.Fprintf(&b, `<testsuites name="w7h-browser-run" tests="%d" failures="%d" errors="0" skipped="%d" time="%s">`+"\n",
		res.Summary.Total, res.Summary.Failed, res.Summary.Skipped, totalTime)
	fmt.Fprintf(&b, `  <testsuite name="w7h-browser-run" tests="%d" failures="%d" errors="0" skipped="%d" time="%s">`+"\n",
		res.Summary.Total, res.Summary.Failed, res.Summary.Skipped, totalTime)
	for _, sr := range res.Scenarios {
		timeStr := fmt.Sprintf("%.3f", sr.DurationMS/1000)
		classname := "browser-run"
		if len(sr.Tags) > 0 {
			classname += "." + sr.Tags[0]
		}
		fmt.Fprintf(&b, `    <testcase classname="%s" name="%s" time="%s">`+"\n",
			xmlEscape(classname), xmlEscape(sr.Name), timeStr)
		switch sr.Status {
		case StatusFailed:
			text := formatScenarioFailureText(sr)
			msg := text
			if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
				msg = msg[:idx]
			}
			fmt.Fprintf(&b, `      <failure message="%s" type="%s">%s</failure>`+"\n",
				xmlEscape(msg), xmlEscape(string(sr.ErrorCode)), xmlEscape(text))
		case StatusSkipped:
			fmt.Fprintf(&b, `      <skipped message="%s"/>`+"\n", xmlEscape(sr.SkippedReason))
		}
		b.WriteString("    </testcase>\n")
	}
	b.WriteString("  </testsuite>\n</testsuites>\n")
	return []byte(b.String()), nil
}

// RenderJSONReport 生成结构化 JSON 报告（不含 Vars/凭据）。
func RenderJSONReport(res *RunResult) ([]byte, error) {
	if res == nil {
		return nil, core.NewRunnerFailed("report.json", "RunResult 为空", nil)
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, core.NewRunnerFailed("report.json", "JSON 序列化失败", err)
	}
	return append(data, '\n'), nil
}

// WriteReports 把 report.html / junit.xml / report.json 写入 dir（SPEC-075）。
func WriteReports(dir string, res *RunResult) error {
	if res == nil {
		return core.NewRunnerFailed("report", "RunResult 为空", nil)
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return core.NewRunnerFailed("report", "报告目录不能为空", nil)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return core.NewRunnerFailed("report", "解析报告目录失败", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return core.NewRunnerFailed("report", "创建报告目录失败", err)
	}
	htmlData, err := RenderHTMLReport(res)
	if err != nil {
		return err
	}
	junitData, err := RenderJUnitXML(res)
	if err != nil {
		return err
	}
	jsonData, err := RenderJSONReport(res)
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{
		"report.html": htmlData,
		"junit.xml":   junitData,
		"report.json": jsonData,
	} {
		if err := os.WriteFile(filepath.Join(abs, name), data, 0o644); err != nil {
			return core.NewRunnerFailed("report", "写入报告文件 "+name+" 失败", err)
		}
	}
	return nil
}
