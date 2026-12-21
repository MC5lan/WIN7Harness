package page

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

var _ core.NetworkEmulator = (*Context)(nil)

const (
	// networkEmulateTimeout 是单条网络仿真 CDP 命令的超时。
	networkEmulateTimeout = 3 * time.Second
	// neutralThroughput 是恢复 neutral 时下发的吞吐（与 cdp_probe M4 复位口径一致，避免 0 被当作限速 0 字节）。
	neutralThroughput = 10000000.0
)

// networkEmulation 是 Context 级网络仿真状态（SPEC-054）。
type networkEmulation struct {
	mu         sync.Mutex
	conditions core.NetworkConditions
	active     bool // conditions 是否需要下发给未来新建的 session
	bypass     bool // SW bypass 是否需要下发给未来新建的 session
}

func conditionsToParams(c core.NetworkConditions) map[string]interface{} {
	latencyMs := float64(c.Latency) / float64(time.Millisecond)
	if latencyMs < 0 {
		latencyMs = 0
	}
	return map[string]interface{}{
		"offline":            c.Offline,
		"latency":            latencyMs,
		"downloadThroughput": c.DownloadThroughput,
		"uploadThroughput":   c.UploadThroughput,
	}
}

func neutralConditionsParams() map[string]interface{} {
	return map[string]interface{}{
		"offline":            false,
		"latency":            0.0,
		"downloadThroughput": neutralThroughput,
		"uploadThroughput":   neutralThroughput,
	}
}

// networkSessionConns 枚举 Context 内全部存活页面的 root + OOPIF session 连接。
func (c *Context) networkSessionConns() []Conn {
	var conns []Conn
	for _, p := range c.liveRoutePages() {
		conns = append(conns, pageSessionConns(p)...)
	}
	return conns
}

// networkRootConns 枚举全部存活页面的 root session 连接（用于 ServiceWorker 域）。
func (c *Context) networkRootConns() []Conn {
	var conns []Conn
	for _, p := range c.liveRoutePages() {
		if p.frames != nil {
			p.frames.mu.Lock()
			if p.frames.root != nil && p.frames.root.conn != nil {
				conns = append(conns, p.frames.root.conn)
			}
			p.frames.mu.Unlock()
		} else if p.conn != nil {
			conns = append(conns, p.conn)
		}
	}
	return conns
}

func (c *Context) callNetworkConn(ctx context.Context, conn Conn, op, method string, params interface{}) error {
	if conn == nil {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, networkEmulateTimeout)
	err := conn.Call(callCtx, method, params, nil)
	cancel()
	if err != nil {
		logf("browser: %s %s 失败：%s", op, method, redact.Text(err.Error()))
	}
	return err
}

func (c *Context) callNetworkAll(ctx context.Context, op, method string, params interface{}) error {
	conns := c.networkSessionConns()
	var firstErr error
	for _, conn := range conns {
		if err := c.callNetworkConn(ctx, conn, op, method, params); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// applyNetworkEmulationConn 把当前 Context 级状态补发到单个新 session（新建 page / OOPIF）。
func (c *Context) applyNetworkEmulationConn(ctx context.Context, conn Conn) {
	if c == nil || conn == nil {
		return
	}
	c.networkEmu.mu.Lock()
	bypass := c.networkEmu.bypass
	active := c.networkEmu.active
	cond := c.networkEmu.conditions
	c.networkEmu.mu.Unlock()
	if bypass {
		_ = c.callNetworkConn(ctx, conn, "sw_bypass", "Network.setBypassServiceWorker", map[string]interface{}{"bypass": true})
	}
	if active {
		_ = c.callNetworkConn(ctx, conn, "emulate_network_conditions", "Network.emulateNetworkConditions", conditionsToParams(cond))
	}
}

func (c *Context) checkNetworkOpen(op string) (*core.PwError, error) {
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked(op)
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()
	if err := c.engine.requireCapability(op, "Service Worker 控制与离线/限速仿真", core.CapabilityNetworkEmulation); err != nil {
		return nil, err
	}
	return nil, nil
}

// SetNetworkConditions 应用离线/限速条件（core.NetworkEmulator，SPEC-054）。
func (c *Context) SetNetworkConditions(ctx context.Context, cond core.NetworkConditions) error {
	if c == nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "set_network_conditions", Cause: fmt.Errorf("上下文未初始化")}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := cond.Validate(); err != nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "set_network_conditions", Cause: err}
	}
	if _, err := c.checkNetworkOpen("set_network_conditions"); err != nil {
		return err
	}
	if c.engine.localFilesReadOnly() && !cond.IsNeutral() {
		logf("browser.audit network op=emulate_network_conditions result=denied reason=read_only")
		return core.NewReadOnly("set_network_conditions", "离线/限速仿真")
	}
	c.networkEmu.mu.Lock()
	c.networkEmu.conditions = cond
	c.networkEmu.active = !cond.IsNeutral()
	c.networkEmu.mu.Unlock()
	if cond.IsNeutral() {
		return c.ResetNetworkConditions(ctx)
	}
	return c.callNetworkAll(ctx, "emulate_network_conditions", "Network.emulateNetworkConditions", conditionsToParams(cond))
}

// ResetNetworkConditions 恢复默认网络（core.NetworkEmulator，SPEC-054 R11：只读也允许）。
func (c *Context) ResetNetworkConditions(ctx context.Context) error {
	if c == nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "reset_network_conditions", Cause: fmt.Errorf("上下文未初始化")}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := c.checkNetworkOpen("reset_network_conditions"); err != nil {
		return err
	}
	c.networkEmu.mu.Lock()
	c.networkEmu.conditions = core.NetworkConditions{}
	c.networkEmu.active = false
	c.networkEmu.mu.Unlock()
	return c.callNetworkAll(ctx, "reset_network_conditions", "Network.emulateNetworkConditions", neutralConditionsParams())
}

// SetBypassServiceWorker 设置/恢复 SW bypass（core.NetworkEmulator，SPEC-054）。
func (c *Context) SetBypassServiceWorker(ctx context.Context, bypass bool) error {
	if c == nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "sw_bypass", Cause: fmt.Errorf("上下文未初始化")}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := c.checkNetworkOpen("sw_bypass"); err != nil {
		return err
	}
	if bypass && c.engine.localFilesReadOnly() {
		logf("browser.audit network op=sw_bypass result=denied reason=read_only")
		return core.NewReadOnly("sw_bypass", "Service Worker bypass")
	}
	c.networkEmu.mu.Lock()
	c.networkEmu.bypass = bypass
	c.networkEmu.mu.Unlock()
	return c.callNetworkAll(ctx, "sw_bypass", "Network.setBypassServiceWorker", map[string]interface{}{"bypass": bypass})
}

// resolveServiceWorkerScope 规范化 scopeURL；为空时取首个活动页面的 origin + "/"。
func (c *Context) resolveServiceWorkerScope(scopeURL string) (string, error) {
	scopeURL = strings.TrimSpace(scopeURL)
	if scopeURL == "" {
		for _, p := range c.liveRoutePages() {
			raw := strings.TrimSpace(p.currentURL())
			if raw == "" {
				continue
			}
			u, err := url.Parse(raw)
			if err != nil || u.Scheme == "" || u.Host == "" {
				continue
			}
			return u.Scheme + "://" + u.Host + "/", nil
		}
		return "", fmt.Errorf("缺少 scope_url，且没有可推断 origin 的活动页面")
	}
	u, err := url.Parse(scopeURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("scope_url 无效：%q", scopeURL)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// UnregisterServiceWorkers 注销指定 scope 的 Service Worker（core.NetworkEmulator，SPEC-054 R7）。
func (c *Context) UnregisterServiceWorkers(ctx context.Context, scopeURL string) error {
	if c == nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "sw_unregister", Cause: fmt.Errorf("上下文未初始化")}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := c.checkNetworkOpen("sw_unregister"); err != nil {
		return err
	}
	if c.engine.localFilesReadOnly() {
		logf("browser.audit network op=sw_unregister result=denied reason=read_only")
		return core.NewReadOnly("sw_unregister", "注销 Service Worker")
	}
	scope, err := c.resolveServiceWorkerScope(scopeURL)
	if err != nil {
		return &core.PwError{Kind: core.CodeUnknown, Op: "sw_unregister", Cause: err}
	}
	conns := c.networkRootConns()
	if len(conns) == 0 {
		return &core.PwError{Kind: core.CodeUnknown, Op: "sw_unregister", Cause: fmt.Errorf("没有可用的页面 session")}
	}
	var firstErr error
	for _, conn := range conns {
		// ServiceWorker.enable 让该 session 可管理注册；失败时仍尝试 unregister。
		if err := c.callNetworkConn(ctx, conn, "sw_unregister", "ServiceWorker.enable", nil); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := c.callNetworkConn(ctx, conn, "sw_unregister", "ServiceWorker.unregister", map[string]interface{}{"scopeURL": scope}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	logf("browser.audit network op=sw_unregister result=allowed scope=%s", redact.Text(scope))
	return firstErr
}

// 供后续工具层读取当前状态/诊断（不参与 core 契约）。
func (c *Context) NetworkConditionsSnapshot() core.NetworkConditions {
	c.networkEmu.mu.Lock()
	defer c.networkEmu.mu.Unlock()
	return c.networkEmu.conditions
}
