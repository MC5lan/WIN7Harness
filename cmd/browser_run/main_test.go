package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
	appcore "win7harness/internal/core"
)

func writeScenarioFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCLIArgParsingInterspersedAndErrors(t *testing.T) {
	opt, err := parseCLIArgs([]string{
		"a.yaml", "--workers", "2", "--report", "out", "--tag", "smoke", "--tag=ui",
		"--var", "k=v=2", "--shard", "2/3", "--fail-fast", "--timeout", "5s", "--step-timeout=2s",
		"--video", "--no-artifacts", "--exclude-tag", "slow", "--engine", "chromium109",
		"--mode", "interactive", "--allow-host", "127.0.0.1", "--allow-path", "/tmp/x",
		"--artifact-dir", "art", "b.yaml",
	})
	if err != nil {
		t.Fatalf("parseCLIArgs: %v", err)
	}
	if opt.workers != 2 || opt.report != "out" || len(opt.tags) != 2 || opt.tags[1] != "ui" ||
		opt.vars["k"] != "v=2" || opt.shardIndex != 2 || opt.shardTotal != 3 || !opt.failFast ||
		opt.timeout != 5*time.Second || opt.stepTimeout != 2*time.Second || !opt.video || !opt.noArtifacts ||
		len(opt.excludeTags) != 1 || opt.engine != "chromium109" || opt.mode != "interactive" ||
		len(opt.allowHosts) != 1 || len(opt.allowPaths) != 1 || opt.artifactDir != "art" ||
		len(opt.scenarioArgs) != 2 || opt.scenarioArgs[0] != "a.yaml" || opt.scenarioArgs[1] != "b.yaml" {
		t.Fatalf("解析结果异常：%+v", opt)
	}
	bad := [][]string{
		{},
		{"a.yaml", "--workers", "0"},
		{"a.yaml", "--workers", "99"},
		{"a.yaml", "--retries", "-1"},
		{"a.yaml", "--timeout", "nope"},
		{"a.yaml", "--shard", "0/2"},
		{"a.yaml", "--shard", "3/2"},
		{"a.yaml", "--shard", "1"},
		{"a.yaml", "--var", "novalue"},
		{"a.yaml", "--unknown"},
		{"a.yaml", "--report"},
		{"a.yaml", "--list", "--validate"},
		{"a.yaml", "--fail-fast=maybe"},
	}
	for _, args := range bad {
		if _, err := parseCLIArgs(args); err == nil {
			t.Fatalf("args=%v 应报参数错误", args)
		}
	}
	help, err := parseCLIArgs([]string{"--help"})
	if err != nil || !help.help {
		t.Fatalf("--help 解析异常：%+v err=%v", help, err)
	}
}

func TestCLIValidateAndListDoNotStartEngine(t *testing.T) {
	orig := cliNewEngine
	t.Cleanup(func() { cliNewEngine = orig })
	cliNewEngine = func(ctx context.Context, cfg appcore.BrowserConfig) (pwcore.Engine, func(), error) {
		return nil, nil, errors.New("不应启动引擎")
	}
	dir := t.TempDir()
	scPath := writeScenarioFile(t, dir, "ok.yaml", "name: cli-ok\ntags: [smoke, ui]\nsteps:\n  - goto: http://example.test/\n")
	for _, mode := range []string{"--validate", "--list"} {
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{scPath, mode}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s exit=%d stderr=%s", mode, code, errBuf.String())
		}
		if !strings.Contains(out.String(), "cli-ok") {
			t.Fatalf("%s 输出缺少场景名：%q", mode, out.String())
		}
	}
	// 坏 YAML 退出码 2。
	badPath := writeScenarioFile(t, dir, "bad.yaml", "name: bad\nsteps:\n  - action: click\n")
	var out, errBuf bytes.Buffer
	if code := runCLI(context.Background(), []string{badPath, "--validate"}, &out, &errBuf); code != 2 {
		t.Fatalf("坏场景退出码=%d，期望 2；stderr=%s", code, errBuf.String())
	}
	// 未知参数退出码 2。
	if code := runCLI(context.Background(), []string{"--bogus"}, &out, &errBuf); code != 2 {
		t.Fatalf("未知参数退出码=%d，期望 2", code)
	}
}

func TestCLIRunWithFakeEngineReportsAndExitCodes(t *testing.T) {
	orig := cliNewEngine
	t.Cleanup(func() { cliNewEngine = orig })
	var seenCfg appcore.BrowserConfig
	cliNewEngine = func(ctx context.Context, cfg appcore.BrowserConfig) (pwcore.Engine, func(), error) {
		seenCfg = cfg
		return fake.New(pwcore.EngineOptions{
			Capabilities: pwcore.CapabilitiesM2 | pwcore.CapabilitiesM3 | pwcore.CapabilitiesM4 | pwcore.CapabilitiesM5 | pwcore.CapabilitiesM6,
		}), func() {}, nil
	}
	dir := t.TempDir()
	passPath := writeScenarioFile(t, dir, "pass.yaml", "name: cli-pass\nsteps: []\n")
	failPath := writeScenarioFile(t, dir, "fail.yaml", "name: cli-fail\nsteps:\n  - expect: visible\n    locator: '#missing'\n    timeout_ms: 20\n")
	reportDir := filepath.Join(dir, "out")

	// 通过场景：退出 0，报告落盘。
	var out, errBuf bytes.Buffer
	code := runCLI(context.Background(), []string{passPath, "--workers", "2", "--report", reportDir, "--engine", "chromium109", "--mode", "interactive", "--allow-host", "127.0.0.1"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("通过场景 exit=%d stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), "[PASS] cli-pass") || !strings.Contains(out.String(), "报告：") {
		t.Fatalf("通过输出异常：%s", out.String())
	}
	if !strings.Contains(seenCfg.Engine, "chromium109") || seenCfg.Mode != "interactive" || !seenCfg.Enabled {
		t.Fatalf("CLI 未把 flag 应用为配置：%+v", seenCfg)
	}
	if len(seenCfg.AllowedHosts) == 0 {
		t.Fatalf("--allow-host 未追加：%+v", seenCfg.AllowedHosts)
	}
	for _, name := range []string{"report.html", "junit.xml", "report.json"} {
		if info, err := os.Stat(filepath.Join(reportDir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("报告文件 %s 缺失：%v", name, err)
		}
	}

	// 失败场景：退出 1，报告 + 截图证据落盘，JUnit 可解析。
	out.Reset()
	errBuf.Reset()
	failReport := filepath.Join(dir, "out-fail")
	code = runCLI(context.Background(), []string{failPath, "--report", failReport}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("失败场景 exit=%d，期望 1；stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), "[FAIL] cli-fail") || !strings.Contains(out.String(), "screenshot=") {
		t.Fatalf("失败输出异常：%s", out.String())
	}
	htmlData, err := os.ReadFile(filepath.Join(failReport, "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(htmlData), "cli-fail") || !strings.Contains(string(htmlData), "screenshot.png") {
		t.Fatalf("失败 HTML 报告缺少场景或截图证据：%s", htmlData)
	}
	// 通过 report.json 定位截图相对路径并验证文件存在。
	jsonData, _ := os.ReadFile(filepath.Join(failReport, "report.json"))
	var parsed struct {
		Scenarios []struct {
			Name      string `json:"name"`
			Status    string `json:"status"`
			Artifacts *struct {
				Screenshot string `json:"screenshot"`
			} `json:"artifacts"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(jsonData, &parsed); err != nil {
		t.Fatalf("report.json 解析失败：%v", err)
	}
	if len(parsed.Scenarios) != 1 || parsed.Scenarios[0].Artifacts == nil || parsed.Scenarios[0].Artifacts.Screenshot == "" {
		t.Fatalf("report.json 缺少失败证据：%s", jsonData)
	}
	shotRel := parsed.Scenarios[0].Artifacts.Screenshot
	if data, err := os.ReadFile(filepath.Join(failReport, filepath.FromSlash(shotRel))); err != nil || len(data) == 0 {
		t.Fatalf("截图证据文件缺失 %s：%v", shotRel, err)
	}
	xmlData, _ := os.ReadFile(filepath.Join(failReport, "junit.xml"))
	var suites struct {
		Tests int `xml:"tests,attr"`
		Fail  int `xml:"failures,attr"`
	}
	if err := xml.Unmarshal(xmlData, &suites); err != nil || suites.Tests != 1 || suites.Fail != 1 {
		t.Fatalf("JUnit 解析异常：%+v err=%v\n%s", suites, err, xmlData)
	}

	// --no-artifacts：不写证据文件，报告仍写出。
	out.Reset()
	noArtReport := filepath.Join(dir, "out-noart")
	code = runCLI(context.Background(), []string{failPath, "--report", noArtReport, "--no-artifacts"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("--no-artifacts 失败场景 exit=%d", code)
	}
	if _, err := os.Stat(filepath.Join(noArtReport, "artifacts")); !os.IsNotExist(err) {
		t.Fatalf("--no-artifacts 不应创建 artifacts 目录：%v", err)
	}

	// --shard 2/2 只运行第二个场景。
	out.Reset()
	shardReport := filepath.Join(dir, "out-shard")
	code = runCLI(context.Background(), []string{passPath, passPath, "--shard", "2/2", "--report", shardReport}, &out, &errBuf)
	// 同一场景名重复会在加载阶段退出 2；改测分片筛选需要不同场景。
	if code != 2 {
		t.Fatalf("重复场景名应 exit=2，实际 %d out=%s", code, out.String())
	}
	pass2 := writeScenarioFile(t, dir, "pass2.yaml", "name: cli-pass2\nsteps: []\n")
	out.Reset()
	code = runCLI(context.Background(), []string{passPath, pass2, "--shard", "2/2", "--report", shardReport}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "cli-pass2") || strings.Contains(out.String(), "cli-pass\n") {
		t.Fatalf("分片运行异常：exit=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// 引擎启动失败退出 2。
	cliNewEngine = func(ctx context.Context, cfg appcore.BrowserConfig) (pwcore.Engine, func(), error) {
		return nil, nil, errors.New("engine boom")
	}
	out.Reset()
	errBuf.Reset()
	if code := runCLI(context.Background(), []string{passPath}, &out, &errBuf); code != 2 || !strings.Contains(errBuf.String(), "浏览器启动失败") {
		t.Fatalf("引擎失败 exit=%d stderr=%s", code, errBuf.String())
	}
}
