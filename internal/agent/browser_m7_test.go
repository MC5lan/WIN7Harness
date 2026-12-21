package agent

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestAgentM7CoreProfileAndToolLoading(t *testing.T) {
	old := core.Get()
	t.Cleanup(func() { core.PublishConfig(old) })
	cfg := core.DefaultConfig()
	cfg.Browser.Enabled = true
	core.PublishConfig(cfg)

	names := func(e *Engine) map[string]bool {
		out := map[string]bool{}
		for _, d := range e.toolDefsForTurn() {
			out[d.Function.Name] = true
		}
		return out
	}
	e := &Engine{ContextWindow: 8000, ToolProfile: "auto", WorkDir: t.TempDir()}
	if got := e.EffectiveToolProfile(); got != "core" {
		t.Fatalf("8000 窗口应走 core profile，实际 %s", got)
	}
	got := names(e)
	for _, want := range []string{"browser_open", "browser_observe", "browser_act", "browser_tabs", "browser_close", "browser_find", "browser_expect"} {
		if !got[want] {
			t.Fatalf("core profile 应默认暴露 %s", want)
		}
	}
	for _, absent := range []string{"browser_context", "browser_upload", "browser_download", "browser_pdf", "browser_storage", "browser_emulate", "browser_trace", "browser_run"} {
		if got[absent] {
			t.Fatalf("core profile 不应默认暴露 %s", absent)
		}
	}
	if !e.LoadTool("browser_run") {
		t.Fatal("LoadTool(browser_run) 应成功")
	}
	got = names(e)
	if !got["browser_run"] {
		t.Fatal("tool_load 后下一轮应包含 browser_run")
	}
	// 浏览器未启用时 core profile 不暴露任何 browser_* 工具。
	cfgOff := core.DefaultConfig()
	cfgOff.Browser.Enabled = false
	core.PublishConfig(cfgOff)
	eOff := &Engine{ContextWindow: 8000, ToolProfile: "auto"}
	for n := range names(eOff) {
		if strings.HasPrefix(n, "browser_") {
			t.Fatalf("浏览器未启用时 core profile 不应包含 %s", n)
		}
	}
	// full profile 暴露全部 19 个浏览器工具。
	core.PublishConfig(cfg)
	eFull := &Engine{ContextWindow: 128000, ToolProfile: "full", WorkDir: t.TempDir()}
	count := 0
	for n := range names(eFull) {
		if strings.HasPrefix(n, "browser_") {
			count++
		}
	}
	if count != 19 {
		t.Fatalf("full profile 浏览器工具数量=%d，期望 19", count)
	}
}

func TestAgentM7PermTargetAndDetail(t *testing.T) {
	wd := t.TempDir()
	if got := permTarget("browser_expect", map[string]interface{}{"assertion": "text", "locator": "#a"}, wd); got != "text #a" {
		t.Fatalf("browser_expect permTarget=%q", got)
	}
	if got := permTarget("browser_find", map[string]interface{}{"locator": "#a"}, wd); got != "#a" {
		t.Fatalf("browser_find permTarget=%q", got)
	}
	if got := permTarget("browser_run", map[string]interface{}{"path": "scenarios/a.yaml"}, wd); got != core.ResolvePath(wd, "scenarios/a.yaml") {
		t.Fatalf("browser_run permTarget=%q", got)
	}
	if got := permTarget("browser_pdf", map[string]interface{}{"path": "pdf/a.pdf"}, wd); got != core.ResolvePath(wd, "pdf/a.pdf") {
		t.Fatalf("browser_pdf permTarget=%q", got)
	}
	if got := permTarget("browser_context", map[string]interface{}{"action": "use", "id": "ctx-1"}, wd); got != "use ctx-1" {
		t.Fatalf("browser_context permTarget=%q", got)
	}
	if got := permTarget("browser_trace", map[string]interface{}{"action": "visual_compare", "locator": "#a"}, wd); got != "visual_compare #a" {
		t.Fatalf("browser_trace permTarget=%q", got)
	}
	if got := permTarget("browser_download", map[string]interface{}{"action": "download", "file_name": "a.bin"}, wd); got != "download a.bin" {
		t.Fatalf("browser_download permTarget=%q", got)
	}

	secret := "SUPER-SECRET-PASSWORD-999"
	detail := permDetail("browser_run", map[string]interface{}{
		"action": "run", "scenario": "name: secret-run\nvars:\n  password: " + secret + "\nsteps: []\n",
		"report_dir": "out", "workers": float64(2), "retries": float64(1), "fail_fast": true,
	})
	if strings.Contains(detail, secret) {
		t.Fatalf("browser_run 确认框泄漏内联场景秘密：%s", detail)
	}
	for _, want := range []string{"运行浏览器场景", "内联场景长度", "报告目录：out", "workers=2", "retries=1", "fail_fast=true"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("browser_run permDetail 缺少 %q：%s", want, detail)
		}
	}
	stDetail := permDetail("browser_storage", map[string]interface{}{
		"action": "set_cookies", "value": secret, "name": "sid", "path": "state.json",
	})
	if strings.Contains(stDetail, secret) {
		t.Fatalf("browser_storage 确认框泄漏 Cookie 值：%s", stDetail)
	}
	for _, want := range []string{"存储动作：set_cookies", "name：sid", "path：state.json", "不会显示在确认框"} {
		if !strings.Contains(stDetail, want) {
			t.Fatalf("browser_storage permDetail 缺少 %q：%s", want, stDetail)
		}
	}
	for _, tc := range []struct {
		name string
		args map[string]interface{}
		want string
	}{
		{"browser_context", map[string]interface{}{"action": "create", "storage_state": "state.json"}, "导入 storageState 文件：state.json"},
		{"browser_pdf", map[string]interface{}{"path": "pdf/a.pdf"}, "导出 PDF：pdf/a.pdf"},
		{"browser_emulate", map[string]interface{}{"action": "device", "device": "iphone-13"}, "device：iphone-13"},
		{"browser_trace", map[string]interface{}{"action": "visual_approve", "approver": "alice", "baseline_path": "base.png"}, "approver：alice"},
		{"browser_upload", map[string]interface{}{"locator": "#f", "files": []interface{}{"a.txt", "b.txt"}}, "目标文件数：2"},
	} {
		d := permDetail(tc.name, tc.args)
		if !strings.Contains(d, tc.want) {
			t.Fatalf("%s permDetail=%q 缺少 %q", tc.name, d, tc.want)
		}
	}
}
