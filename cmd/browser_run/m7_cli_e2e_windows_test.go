//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/chromium"
)

func requireChromium109ForCLI(t *testing.T) {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		t.Skip("386 进程不提供 Chromium 109（ADR-008）")
	}
	if _, err := chromium.Resolve(chromium.Options{}); err != nil {
		if os.Getenv("W7H_REQUIRE_BROWSER") == "1" {
			t.Fatalf("W7H_REQUIRE_BROWSER=1 但 Chromium 109 运行时不可用：%v", err)
		}
		t.Skipf("Chromium 109 运行时不可用：%v", err)
	}
}

func removeDirEventually(dir string) {
	deadline := time.Now().Add(25 * time.Second)
	for {
		_ = os.RemoveAll(dir)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func m7CLIFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "browsersite"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(root)))
	t.Cleanup(srv.Close)
	return srv
}

func m7CLITempDir(t *testing.T, prefix string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		abs = resolved
	}
	abs = filepath.Clean(abs)
	t.Cleanup(func() { removeDirEventually(abs) })
	return abs
}

func TestM7CLIEndToEnd(t *testing.T) {
	requireChromium109ForCLI(t)
	home := m7CLITempDir(t, "w7h-m7cli-home-*")
	t.Setenv("WIN7HARNESS_HOME", home)
	work := m7CLITempDir(t, "w7h-m7cli-work-*")
	srv := m7CLIFixtureServer(t)

	sc1 := writeScenarioFile(t, work, "form1.yaml", `name: cli-e2e-form
tags: [cli]
steps:
  - goto: "${base_url}/form.html"
  - expect: visible
    locator: "#form-title"
  - expect: text
    locator: "#form-title"
    value: "fixture 表单"
`)
	sc2 := writeScenarioFile(t, work, "form2.yaml", `name: cli-e2e-fill
tags: [cli]
steps:
  - goto: "${base_url}/form.html"
  - action: fill
    locator: "#name"
    value: "cli-user"
  - expect: value
    locator: "#name"
    value: "cli-user"
`)
	reportDir := filepath.Join(work, "out")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out, errBuf bytes.Buffer
	code := runCLI(ctx, []string{
		sc1, sc2, "--workers", "2", "--report", reportDir,
		"--engine", "chromium109", "--mode", "interactive",
		"--allow-host", "127.0.0.1", "--var", "base_url=" + srv.URL,
		"--timeout", "30s", "--step-timeout", "10s",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("CLI exit=%d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
	}
	stdout := out.String()
	for _, want := range []string{"[PASS] cli-e2e-form", "[PASS] cli-e2e-fill", "汇总：总计 2，通过 2，失败 0"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("CLI 输出缺少 %q：\n%s", want, stdout)
		}
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if info, err := os.Stat(filepath.Join(reportDir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("CLI 报告 %s 缺失：%v", name, err)
		}
	}
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	var suites struct {
		Tests   int `xml:"tests,attr"`
		Fail    int `xml:"failures,attr"`
		Skipped int `xml:"skipped,attr"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 2 || suites.Fail != 0 || suites.Skipped != 0 {
		t.Fatalf("CLI JUnit 异常：%+v err=%v", suites, err)
	}
	htmlData, _ := os.ReadFile(filepath.Join(reportDir, "report.html"))
	if !strings.Contains(string(htmlData), "cli-e2e-form") || !strings.Contains(string(htmlData), "cli-e2e-fill") {
		t.Fatal("CLI HTML 报告缺少场景名")
	}
	jsonData, _ := os.ReadFile(filepath.Join(reportDir, "report.json"))
	var parsed struct {
		Summary struct {
			Total  int `json:"total"`
			Passed int `json:"passed"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(jsonData, &parsed); err != nil || parsed.Summary.Total != 2 || parsed.Summary.Passed != 2 {
		t.Fatalf("CLI report.json 异常：%+v err=%v", parsed.Summary, err)
	}
}

func TestM7CLIFailureArtifacts(t *testing.T) {
	requireChromium109ForCLI(t)
	home := m7CLITempDir(t, "w7h-m7cli-home-*")
	t.Setenv("WIN7HARNESS_HOME", home)
	work := m7CLITempDir(t, "w7h-m7cli-work-*")
	srv := m7CLIFixtureServer(t)
	sc := writeScenarioFile(t, work, "fail.yaml", `name: cli-e2e-fail
steps:
  - goto: "${base_url}/form.html"
  - expect: visible
    locator: "#missing-cli"
    timeout_ms: 120
`)
	reportDir := filepath.Join(work, "out-fail")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out, errBuf bytes.Buffer
	code := runCLI(ctx, []string{
		sc, "--report", reportDir, "--engine", "chromium109", "--mode", "interactive",
		"--allow-host", "127.0.0.1", "--var", "base_url=" + srv.URL,
	}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("失败场景 CLI exit=%d，期望 1\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
	}
	stdout := out.String()
	if !strings.Contains(stdout, "[FAIL] cli-e2e-fail") || !strings.Contains(stdout, "artifacts:") {
		t.Fatalf("失败 CLI 输出异常：\n%s", stdout)
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if info, err := os.Stat(filepath.Join(reportDir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("失败 CLI 报告 %s 缺失：%v", name, err)
		}
	}
	artifactsRoot := filepath.Join(reportDir, "artifacts")
	entries, err := os.ReadDir(artifactsRoot)
	if err != nil || len(entries) == 0 {
		t.Fatalf("失败证据目录为空：%v err=%v", entries, err)
	}
	sceneDir := filepath.Join(artifactsRoot, entries[0].Name())
	for _, name := range []string{"screenshot.png", "trace.zip", "har.har"} {
		if info, err := os.Stat(filepath.Join(sceneDir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("失败证据 %s 缺失：%v", name, err)
		}
	}
	shot, _ := os.ReadFile(filepath.Join(sceneDir, "screenshot.png"))
	if !bytes.HasPrefix(shot, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("CLI 失败截图不是 PNG")
	}
	harData, _ := os.ReadFile(filepath.Join(sceneDir, "har.har"))
	var harDoc struct {
		Log struct {
			Version string     `json:"version"`
			Entries []struct{} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(harData, &harDoc); err != nil || harDoc.Log.Version != "1.2" {
		t.Fatalf("CLI HAR 无效：err=%v version=%q", err, harDoc.Log.Version)
	}
	xmlData, _ := os.ReadFile(filepath.Join(reportDir, "junit.xml"))
	var suites struct {
		Tests int `xml:"tests,attr"`
		Fail  int `xml:"failures,attr"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 1 || suites.Fail != 1 {
		t.Fatalf("失败 CLI JUnit 异常：%+v err=%v", suites, err)
	}
}
