package browser

import (
	"context"
	"errors"
	"strings"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

func (m *Manager) m4Page(ctx context.Context, cfg core.BrowserConfig) (*page.Page, error) {
	cfg.Normalize()
	if !cfg.Enabled {
		return nil, errors.New("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
	}
	if m == nil {
		m = Default()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return m.CorePage(ctx, cfg)
}

func (m *Manager) m4Context(ctx context.Context, cfg core.BrowserConfig) (*page.Context, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c := p.OwnerContext()
	if c == nil {
		return nil, errors.New("当前页面没有所属 Context，无法执行 M4 网络操作")
	}
	return c, nil
}

// M4HARStart 开始录制当前活动页面（SPEC-051/055）。
func (m *Manager) M4HARStart(ctx context.Context, cfg core.BrowserConfig, opt pwcore.HAROptions) error {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return err
	}
	return p.StartHAR(ctx, opt)
}

// M4HARStop 停止录制并返回统计摘要。
func (m *Manager) M4HARStop(ctx context.Context, cfg core.BrowserConfig) (pwcore.HARSummary, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return pwcore.HARSummary{}, err
	}
	return p.StopHAR(ctx)
}

// M4HARExport 校验并导出 HAR 到白名单路径。
func (m *Manager) M4HARExport(ctx context.Context, cfg core.BrowserConfig, opt pwcore.HARExportOptions) (pwcore.HARResult, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return pwcore.HARResult{}, err
	}
	return p.ExportHAR(ctx, opt)
}

// M4HARLog 读取已完成录制的 HAR 文档与摘要。
func (m *Manager) M4HARLog(ctx context.Context, cfg core.BrowserConfig) (pwcore.HAR, pwcore.HARSummary, error) {
	p, err := m.m4Page(ctx, cfg)
	if err != nil {
		return pwcore.HAR{}, pwcore.HARSummary{}, err
	}
	return p.HARLog(ctx)
}

// M4AddRoute 注册一条 Fetch 路由规则。
func (m *Manager) M4AddRoute(ctx context.Context, cfg core.BrowserConfig, rule pwcore.RouteRule) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	r, ok := any(c).(pwcore.Router)
	if !ok {
		return errors.New("当前 Context 不支持路由规则")
	}
	return r.AddRoute(ctx, rule)
}

// M4ClearRoutes 清空 Fetch 路由规则并返回清空前的规则数。
func (m *Manager) M4ClearRoutes(ctx context.Context, cfg core.BrowserConfig) (int, error) {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return 0, err
	}
	r, ok := any(c).(pwcore.Router)
	if !ok {
		return 0, errors.New("当前 Context 不支持路由规则")
	}
	n := len(r.Routes())
	if err := r.ClearRoutes(ctx); err != nil {
		return 0, err
	}
	return n, nil
}

// M4Routes 返回当前 Context 已注册规则（按注册序）。
func (m *Manager) M4Routes(ctx context.Context, cfg core.BrowserConfig) ([]pwcore.RouteRule, error) {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return nil, err
	}
	r, ok := any(c).(pwcore.Router)
	if !ok {
		return nil, errors.New("当前 Context 不支持路由规则")
	}
	return r.Routes(), nil
}

// M4SetHTTPAuth 绑定 HTTP Auth 凭据。
func (m *Manager) M4SetHTTPAuth(ctx context.Context, cfg core.BrowserConfig, cred pwcore.AuthCredential) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	a, ok := any(c).(pwcore.Authenticator)
	if !ok {
		return errors.New("当前 Context 不支持 HTTP Auth 自动应答")
	}
	return a.SetHTTPAuth(ctx, cred)
}

// M4ClearHTTPAuth 注销 HTTP Auth 凭据。
func (m *Manager) M4ClearHTTPAuth(ctx context.Context, cfg core.BrowserConfig) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	a, ok := any(c).(pwcore.Authenticator)
	if !ok {
		return errors.New("当前 Context 不支持 HTTP Auth 自动应答")
	}
	return a.ClearHTTPAuth(ctx)
}

// M4SetNetworkConditions 应用离线/限速条件。
func (m *Manager) M4SetNetworkConditions(ctx context.Context, cfg core.BrowserConfig, cond pwcore.NetworkConditions) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	e, ok := any(c).(pwcore.NetworkEmulator)
	if !ok {
		return errors.New("当前 Context 不支持网络仿真")
	}
	return e.SetNetworkConditions(ctx, cond)
}

// M4ResetNetworkConditions 恢复默认网络。
func (m *Manager) M4ResetNetworkConditions(ctx context.Context, cfg core.BrowserConfig) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	e, ok := any(c).(pwcore.NetworkEmulator)
	if !ok {
		return errors.New("当前 Context 不支持网络仿真")
	}
	return e.ResetNetworkConditions(ctx)
}

// M4SetBypassServiceWorker 设置/恢复 SW bypass。
func (m *Manager) M4SetBypassServiceWorker(ctx context.Context, cfg core.BrowserConfig, bypass bool) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	e, ok := any(c).(pwcore.NetworkEmulator)
	if !ok {
		return errors.New("当前 Context 不支持网络仿真")
	}
	return e.SetBypassServiceWorker(ctx, bypass)
}

// M4UnregisterServiceWorkers 按 scope 注销 Service Worker。
func (m *Manager) M4UnregisterServiceWorkers(ctx context.Context, cfg core.BrowserConfig, scopeURL string) error {
	c, err := m.m4Context(ctx, cfg)
	if err != nil {
		return err
	}
	e, ok := any(c).(pwcore.NetworkEmulator)
	if !ok {
		return errors.New("当前 Context 不支持网络仿真")
	}
	return e.UnregisterServiceWorkers(ctx, scopeURL)
}

// M4TargetSwitch 在指定 target 时切换活动标签页（复用 browser_tabs switch 语义）。
func (m *Manager) M4TargetSwitch(ctx context.Context, cfg core.BrowserConfig, target string) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil
	}
	_, err := CoreTabs(m, ctx, cfg, "switch", target)
	return err
}
