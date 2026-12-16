package selftest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/browser/chromium"
	bwcore "win7harness/internal/browser/core"
	appcore "win7harness/internal/core"
)

// v1.30 浏览器核心冒烟（SPEC-041 AC-3）。
// 原则：真实启动 Chromium 109 并走一次 core 点击；无 Chromium 时返回 skip 而非 fail。

const browserSmokeSkipArch = "386 进程不提供 Chromium 109（ADR-008）"

// browserSmokeSkipReason 是纯判定函数，便于单测断言“缺运行时/平台不匹配时 skip”的语义。
func browserSmokeSkipReason(goos, goarch string, resolve func() (string, error)) string {
	if goos != "windows" {
		return "浏览器核心冒烟仅支持 Windows（当前 " + goos + "）"
	}
	if goarch != "amd64" {
		return browserSmokeSkipArch
	}
	if _, err := resolve(); err != nil {
		return "Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：" + err.Error()
	}
	return ""
}

func browserSmokeExecutable() (string, string) {
	var exe string
	var err error
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		exe, err = chromium.Resolve(chromium.Options{})
	}
	if reason := browserSmokeSkipReason(runtime.GOOS, runtime.GOARCH, func() (string, error) { return exe, err }); reason != "" {
		return "", reason
	}
	return exe, ""
}

// ST78 浏览器核心启动：固定 Chromium 109 可启动、版本正确、可干净关闭。
func caseBrowserCoreLaunch(e *env) (Status, string, string) {
	exe, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行真实启动验证"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	proc, err := chromium.Launch(ctx, chromium.LaunchOptions{
		Executable:   exe,
		Headless:     true,
		StartTimeout: 15 * time.Second,
	})
	if err != nil {
		return StatusFail, "Chromium 109 启动失败：" + clipStr(err.Error(), 240),
			"确认运行时版本为 109 且可执行；可重新运行 scripts\\fetch_chromium109.ps1"
	}
	version := proc.Version()
	closeErr := proc.Close()
	if !strings.Contains(version, "Chrome/"+chromium.VersionPrefix) {
		return StatusFail, fmt.Sprintf("/json/version 返回 %q，期望 Chrome/109.x", version),
			"运行时不是固定的 Chromium 109"
	}
	if closeErr != nil {
		return StatusFail, "Chromium 109 关闭失败：" + clipStr(closeErr.Error(), 240),
			"确认 Chromium 进程可正常退出，且临时 profile 可被清理"
	}
	return StatusPass, fmt.Sprintf("Chromium %s 已启动并关闭（%s）", version, exe), ""
}

// ST79 浏览器核心点击：经 core 引擎打开本地回环页，定位并点击按钮，断言 DOM 结果变化。
func caseBrowserCoreClick(e *env) (Status, string, string) {
	_, skip := browserSmokeExecutable()
	if skip != "" {
		return StatusSkip, skip, "无 Chromium 109 时按 skip 处理；安装运行时后会自动执行真实点击验证"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>browser-smoke</title><button id="click-btn" type="button" onclick="this.textContent='clicked'">点击</button>`))
	}))
	defer srv.Close()

	m := &browser.Manager{}
	defer m.CloseAll()
	cfg := appcore.BrowserConfig{
		Enabled:        true,
		Engine:         "chromium109",
		Mode:           "interactive",
		AllowedHosts:   []string{"127.0.0.1"},
		IdleTimeoutSec: 30,
	}
	cfg.Normalize()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		return StatusFail, "浏览器核心启动失败：" + clipStr(err.Error(), 220),
			"检查 Chromium 109 运行时与本地回环端口是否可用"
	}
	c, err := eng.NewContext(ctx, bwcore.ContextOptions{})
	if err != nil {
		return StatusFail, "创建 Context 失败：" + clipStr(err.Error(), 200),
			"浏览器核心引擎未能创建默认上下文"
	}
	defer func() { _ = c.Close(context.Background()) }()
	cp, err := c.NewPage(ctx, bwcore.PageOptions{URL: srv.URL + "/", WaitUntil: bwcore.WaitUntilLoad})
	if err != nil {
		return StatusFail, "打开本地冒烟页失败：" + clipStr(err.Error(), 200),
			"本地回环 fixture 服务或浏览器导航异常"
	}
	if err := cp.Locator("#click-btn").Click(ctx, bwcore.ActionOptions{Timeout: 8 * time.Second}); err != nil {
		return StatusFail, "点击失败：" + clipStr(err.Error(), 200),
			"检查 Chromium 渲染进程与 actionability 实现"
	}
	text, err := cp.Locator("#click-btn").Text(ctx)
	if err != nil {
		return StatusFail, "读取点击结果失败：" + clipStr(err.Error(), 200),
			"点击后 DOM 查询异常"
	}
	if strings.TrimSpace(text) != "clicked" {
		return StatusFail, fmt.Sprintf("点击未生效：按钮文本=%q", clipStr(text, 80)),
			"按钮 onclick 未更新文本，浏览器核心点击链路异常"
	}
	return StatusPass, "Chromium 109 启动后经 core 引擎完成一次本地点击", ""
}
