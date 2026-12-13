package tools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"win7harness/internal/browser"
)

// SPEC-027：失败产物只挂在 Result.FailureArtifacts 上，原 error 仍然返回。
func TestBrowserFailureArtifactsResult(t *testing.T) {
	err := errors.New("browser click: timeout selector=\"#missing\"")
	arts := &browser.FailureArtifacts{
		ScreenshotPath: `C:\tmp\browser-artifacts\20261213\page-1\screenshot.png`,
		URL:            "http://example.test/page",
		Title:          "失败页面",
		DOMExcerpt:     "<html></html>",
	}
	res, gotErr := browserFailureResult(err, arts)
	if gotErr != err {
		t.Fatalf("原错误应原样返回：%v", gotErr)
	}
	if !strings.Contains(res.FailureArtifacts, `"failure_artifacts"`) {
		t.Fatalf("缺少 failure_artifacts：%s", res.FailureArtifacts)
	}
	for _, want := range []string{`"screenshot"`, `"url"`, `"title"`, "失败页面"} {
		if !strings.Contains(res.FailureArtifacts, want) {
			t.Fatalf("failure_artifacts 缺少 %s：%s", want, res.FailureArtifacts)
		}
	}
	if res.Title != "网页交互失败" {
		t.Fatalf("Title=%q", res.Title)
	}
}

func TestBrowserFailureArtifactsEmptyKeepsOldBehavior(t *testing.T) {
	err := errors.New("参数错误")
	res, gotErr := browserFailureResult(err, nil)
	if gotErr != err {
		t.Fatalf("无产物时错误应原样返回：%v", gotErr)
	}
	if res.FailureArtifacts != "" {
		t.Fatalf("无产物时不应伪造 JSON：%q", res.FailureArtifacts)
	}
}

// SPEC-027 次要修复：回灌给模型的 failure_artifacts 必须受预算限制，
// 但完整 Artifacts 不能被就地裁剪。
func TestBrowserFailureArtifactsCompactsForTool(t *testing.T) {
	err := errors.New("browser click: timeout")
	console := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		console = append(console, strings.Repeat("console-secret-", 200))
	}
	arts := &browser.FailureArtifacts{
		ScreenshotPath:  `C:\tmp\browser-artifacts\20261213\page-1\screenshot.png`,
		URL:             "http://example.test/page",
		Title:           "失败页面",
		DOMExcerpt:      strings.Repeat("<div>"+strings.Repeat("x", 100)+"</div>", 100),
		TargetHTML:      strings.Repeat("<span>"+strings.Repeat("y", 100)+"</span>", 30),
		ConsoleTail:     console,
		ScreenshotError: strings.Repeat("screenshot error ", 200),
		Dir:             `C:\tmp\browser-artifacts\20261213\page-1`,
	}
	wantDOM := len(arts.DOMExcerpt)
	wantConsole := len(arts.ConsoleTail)

	res, gotErr := browserFailureResult(err, arts)
	if gotErr != err {
		t.Fatalf("原错误应原样返回：%v", gotErr)
	}
	if len(res.FailureArtifacts) > toolFailureArtifactBudget {
		t.Fatalf("failure_artifacts 超过预算：%d > %d", len(res.FailureArtifacts), toolFailureArtifactBudget)
	}
	var payload struct {
		FailureArtifacts browser.FailureArtifacts `json:"failure_artifacts"`
	}
	if uerr := json.Unmarshal([]byte(res.FailureArtifacts), &payload); uerr != nil {
		t.Fatalf("failure_artifacts 不是合法 JSON：%v", uerr)
	}
	if payload.FailureArtifacts.URL != arts.URL || payload.FailureArtifacts.Title != arts.Title ||
		payload.FailureArtifacts.ScreenshotPath != arts.ScreenshotPath || payload.FailureArtifacts.Dir != arts.Dir {
		t.Fatalf("AC-1 元数据被裁剪：%+v", payload.FailureArtifacts)
	}
	if payload.FailureArtifacts.DOMExcerpt == "" || len(payload.FailureArtifacts.DOMExcerpt) > 8*1024 {
		t.Fatalf("dom_excerpt 长度异常：%d", len(payload.FailureArtifacts.DOMExcerpt))
	}
	if len(arts.DOMExcerpt) != wantDOM || len(arts.ConsoleTail) != wantConsole {
		t.Fatal("browserFailureResult 修改了原始 Artifacts")
	}
}
