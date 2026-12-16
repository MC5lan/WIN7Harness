//go:build windows

package webchat

import (
	"context"
	"errors"
	"strings"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/core"
)

type browserForm struct {
	Enabled                bool   `json:"enabled"`
	Engine                 string `json:"engine"`
	ExecutablePath         string `json:"executable_path"`
	CDPURL                 string `json:"cdp_url"`
	Mode                   string `json:"mode"`
	BlockPostInReadOnly    bool   `json:"block_post_in_readonly"`
	AllowedHostsText       string `json:"allowed_hosts_text"`
	AllowedLocalPathsText  string `json:"allowed_local_paths_text"`
	IgnoreCertErrors       bool   `json:"ignore_cert_errors"`
	ScreenshotDefault      bool   `json:"screenshot_default"`
	IdleTimeoutSec         int    `json:"idle_timeout_sec"`
	ArtifactsDir           string `json:"artifacts_dir"`
	ArtifactsRetentionDays int    `json:"artifacts_retention_days"`
}

func (b *Backend) browserStatus() browser.Status {
	var cfg core.BrowserConfig
	if b.cfg != nil {
		cfg = b.cfg.Browser
	}
	return browser.Default().Status(cfg)
}

func (b *Backend) browserSave(f browserForm) (browser.Status, error) {
	if b.cfg == nil {
		return browser.Status{}, errors.New("配置未加载")
	}
	if b.eng != nil && b.eng.Running() {
		return b.browserStatus(), errors.New("正在生成回复，请先停止当前任务再保存浏览器设置")
	}

	next := core.BrowserConfig{
		Enabled:                f.Enabled,
		Engine:                 f.Engine,
		ExecutablePath:         f.ExecutablePath,
		CDPURL:                 f.CDPURL,
		Mode:                   f.Mode,
		BlockPostInReadOnly:    f.BlockPostInReadOnly,
		AllowedHosts:           browser.ParseAllowedHosts(f.AllowedHostsText),
		AllowedLocalPaths:      splitLines(f.AllowedLocalPathsText),
		IgnoreCertErrors:       f.IgnoreCertErrors,
		ScreenshotDefault:      f.ScreenshotDefault,
		IdleTimeoutSec:         f.IdleTimeoutSec,
		ArtifactsDir:           f.ArtifactsDir,
		ArtifactsRetentionDays: f.ArtifactsRetentionDays,
	}
	// SPEC-018 AC-1：非法 engine（如 chromium108）直接拒绝并列出合法取值，
	// 而不是静默回落 auto 让用户以为生效了。
	if err := next.ValidateEngine(); err != nil {
		return b.browserStatus(), err
	}
	next.Normalize()

	if next.Engine == "cdp_url" && next.CDPURL != "" {
		if _, err := browser.CheckCDPURL(next.CDPURL); err != nil {
			return b.browserStatus(), err
		}
	}

	b.cfg.Browser = next
	b.cfg.Normalize()
	if err := b.cfg.Save(); err != nil {
		return b.browserStatus(), err
	}
	core.PublishConfig(b.cfg)
	// 模式、引擎或白名单变动时回收后台浏览器，确保下次按新策略启动。
	browser.Default().CloseAutomation()
	return b.browserStatus(), nil
}

func (b *Backend) browserLogin(startURL string) (browser.Status, error) {
	var cfg core.BrowserConfig
	if b.cfg != nil {
		cfg = b.cfg.Browser
	}
	err := browser.Default().OpenLoginWindow(cfg, startURL)
	return b.browserStatus(), err
}

func (b *Backend) browserTest() (string, error) {
	var cfg core.BrowserConfig
	if b.cfg != nil {
		cfg = b.cfg.Browser
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return browser.Default().TestConnection(ctx, cfg)
}

func (b *Backend) browserStop() browser.Status {
	browser.Default().CloseAutomation()
	return b.browserStatus()
}

func (b *Backend) browserClearProfile() (browser.Status, error) {
	var cfg core.BrowserConfig
	if b.cfg != nil {
		cfg = b.cfg.Browser
	}
	err := browser.Default().ClearProfile(cfg)
	return b.browserStatus(), err
}

func (b *Backend) browserPreview(rawURL string) (browser.PreviewResult, error) {
	var cfg core.BrowserConfig
	if b.cfg != nil {
		cfg = b.cfg.Browser
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	res, err := browser.Default().PreviewPage(ctx, cfg, rawURL)
	if err != nil {
		if res != nil && res.BlockedHost != "" {
			return *res, err
		}
		return browser.PreviewResult{}, err
	}
	return *res, nil
}

func (b *Backend) browserAddHost(host string) (browser.Status, error) {
	if b.cfg == nil {
		return browser.Status{}, errors.New("配置未加载")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return b.browserStatus(), errors.New("域名不能为空")
	}
	b.cfg.Browser.AllowedHosts = append(b.cfg.Browser.AllowedHosts, host)
	b.cfg.Browser.Normalize()
	if err := b.cfg.Save(); err != nil {
		return b.browserStatus(), err
	}
	core.PublishConfig(b.cfg)
	return b.browserStatus(), nil
}
