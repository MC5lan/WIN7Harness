package page

import (
	"context"
	"sync"
	"time"

	"win7harness/internal/browser/core"
)

var _ core.EmulationController = (*Context)(nil)

const emulationCDPTimeout = 3 * time.Second

type emulationState struct {
	mu             sync.Mutex
	viewport       *core.Viewport
	userAgent      string
	acceptLanguage string
	platform       string
	geolocation    *core.Geolocation
	timezoneID     string
	locale         string
	colorScheme    string
	reducedMotion  string
	cpuRate        float64
}

type emulationSnapshot struct {
	viewport       *core.Viewport
	userAgent      string
	acceptLanguage string
	platform       string
	geolocation    *core.Geolocation
	timezoneID     string
	locale         string
	colorScheme    string
	reducedMotion  string
	cpuRate        float64
}

type emulationCommand struct {
	method string
	params map[string]interface{}
}

func (e *emulationState) initFromOptions(opt core.ContextOptions) {
	vp, _ := core.NormalizeViewport(opt.Viewport)
	geo := opt.Geolocation
	var geoCp *core.Geolocation
	if geo != nil {
		cp := *geo
		geoCp = &cp
	}
	cpu := opt.CPUThrottlingRate
	if cpu == 1 {
		cpu = 0
	}
	cs, _ := core.NormalizeColorScheme(opt.ColorScheme)
	rm, _ := core.NormalizeReducedMotion(opt.ReducedMotion)
	e.mu.Lock()
	e.viewport = vp
	e.userAgent = opt.UserAgent
	e.acceptLanguage = opt.AcceptLanguage
	e.platform = opt.Platform
	e.geolocation = geoCp
	e.timezoneID = opt.TimezoneID
	e.locale = opt.Locale
	e.colorScheme = cs
	e.reducedMotion = rm
	e.cpuRate = cpu
	e.mu.Unlock()
}

func (e *emulationState) snapshot() emulationSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	var vp *core.Viewport
	if e.viewport != nil {
		cp := *e.viewport
		vp = &cp
	}
	var geo *core.Geolocation
	if e.geolocation != nil {
		cp := *e.geolocation
		geo = &cp
	}
	return emulationSnapshot{
		viewport: vp, userAgent: e.userAgent, acceptLanguage: e.acceptLanguage,
		platform: e.platform, geolocation: geo, timezoneID: e.timezoneID,
		locale: e.locale, colorScheme: e.colorScheme, reducedMotion: e.reducedMotion,
		cpuRate: e.cpuRate,
	}
}

func viewportCommands(vp *core.Viewport) []emulationCommand {
	if vp == nil {
		return nil
	}
	dpr := vp.DeviceScaleFactor
	if dpr <= 0 {
		dpr = 1
	}
	metrics := map[string]interface{}{
		"width": vp.Width, "height": vp.Height,
		"deviceScaleFactor": dpr, "mobile": vp.Mobile,
		"screenWidth": vp.Width, "screenHeight": vp.Height,
	}
	touch := map[string]interface{}{"enabled": vp.HasTouch}
	if vp.HasTouch {
		touch["maxTouchPoints"] = 1
	}
	return []emulationCommand{
		{method: "Emulation.setDeviceMetricsOverride", params: metrics},
		{method: "Emulation.setTouchEmulationEnabled", params: touch},
	}
}

func userAgentCommand(ua, acceptLanguage, platform string) emulationCommand {
	params := map[string]interface{}{"userAgent": ua}
	if acceptLanguage != "" {
		params["acceptLanguage"] = acceptLanguage
	}
	if platform != "" {
		params["platform"] = platform
	}
	return emulationCommand{method: "Emulation.setUserAgentOverride", params: params}
}

func geolocationCommand(geo *core.Geolocation) emulationCommand {
	params := map[string]interface{}{"latitude": geo.Latitude, "longitude": geo.Longitude}
	if geo.Accuracy > 0 {
		params["accuracy"] = geo.Accuracy
	}
	return emulationCommand{method: "Emulation.setGeolocationOverride", params: params}
}

func mediaCommand(colorScheme, reducedMotion string) emulationCommand {
	features := make([]map[string]interface{}, 0, 2)
	if colorScheme != "" {
		features = append(features, map[string]interface{}{"name": "prefers-color-scheme", "value": colorScheme})
	}
	if reducedMotion != "" {
		features = append(features, map[string]interface{}{"name": "prefers-reduced-motion", "value": reducedMotion})
	}
	return emulationCommand{method: "Emulation.setEmulatedMedia", params: map[string]interface{}{"features": features}}
}

func effectiveAcceptLanguage(acceptLanguage, locale string) string {
	if acceptLanguage != "" {
		return acceptLanguage
	}
	return locale
}

func emulationCommandsForSnapshot(snap emulationSnapshot) []emulationCommand {
	cmds := make([]emulationCommand, 0, 10)
	cmds = append(cmds, viewportCommands(snap.viewport)...)
	acceptLanguage := effectiveAcceptLanguage(snap.acceptLanguage, snap.locale)
	if snap.userAgent != "" || acceptLanguage != "" || snap.platform != "" {
		cmds = append(cmds, userAgentCommand(snap.userAgent, acceptLanguage, snap.platform))
	}
	if snap.locale != "" {
		cmds = append(cmds, emulationCommand{method: "Emulation.setLocaleOverride", params: map[string]interface{}{"locale": snap.locale}})
	}
	if snap.timezoneID != "" {
		cmds = append(cmds, emulationCommand{method: "Emulation.setTimezoneOverride", params: map[string]interface{}{"timezoneId": snap.timezoneID}})
	}
	if snap.geolocation != nil {
		cmds = append(cmds, geolocationCommand(snap.geolocation))
	}
	if snap.colorScheme != "" || snap.reducedMotion != "" {
		cmds = append(cmds, mediaCommand(snap.colorScheme, snap.reducedMotion))
	}
	if snap.cpuRate > 1 {
		cmds = append(cmds, emulationCommand{method: "Emulation.setCPUThrottlingRate", params: map[string]interface{}{"rate": snap.cpuRate}})
	}
	return cmds
}

func callEmulationCommand(ctx context.Context, conn Conn, cmd emulationCommand) error {
	if conn == nil {
		return core.NewEmulationFailed("emulation", "页面连接不可用", nil)
	}
	callCtx, cancel := context.WithTimeout(ctx, emulationCDPTimeout)
	defer cancel()
	if err := conn.Call(callCtx, cmd.method, cmd.params, nil); err != nil {
		return core.NewEmulationFailed("emulation", "CDP "+cmd.method+" 失败", err)
	}
	return nil
}

func (c *Context) checkEmulationOpen(op string) error {
	if c == nil {
		return core.NewEmulationFailed(op, "上下文未初始化", nil)
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked(op)
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()
	return c.engine.requireCapability(op, "设备/界面仿真", core.CapabilityEmulation)
}

func (c *Context) applyEmulationCommands(ctx context.Context, op string, cmds []emulationCommand) error {
	if len(cmds) == 0 {
		return nil
	}
	for _, p := range c.liveRoutePages() {
		conn := rootConnForPage(p)
		if conn == nil {
			continue
		}
		for _, cmd := range cmds {
			if err := callEmulationCommand(ctx, conn, cmd); err != nil {
				return core.NewEmulationFailed(op, "CDP "+cmd.method+" 失败", err)
			}
		}
	}
	return nil
}

func (c *Context) applyEmulationToConn(ctx context.Context, conn Conn) error {
	if c == nil || conn == nil {
		return nil
	}
	cmds := emulationCommandsForSnapshot(c.emulation.snapshot())
	for _, cmd := range cmds {
		if err := callEmulationCommand(ctx, conn, cmd); err != nil {
			return err
		}
	}
	return nil
}

func (c *Context) applyEmulationToPage(ctx context.Context, p *Page) error {
	if c == nil || p == nil {
		return nil
	}
	return c.applyEmulationToConn(ctx, rootConnForPage(p))
}

func (c *Context) prepareEmulationOp(ctx context.Context, op string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled(op, "", err)
	}
	return c.checkEmulationOpen(op)
}

// SetViewport 运行时更新设备视口（nil 清零并 clearDeviceMetricsOverride）。
func (c *Context) SetViewport(ctx context.Context, viewport *core.Viewport) error {
	if err := c.prepareEmulationOp(ctx, "set_viewport"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	vp, err := core.NormalizeViewport(viewport)
	if err != nil {
		return core.NewInvalidEmulation("set_viewport", err.Error())
	}
	c.emulation.mu.Lock()
	prev := c.emulation.viewport
	c.emulation.viewport = vp
	c.emulation.mu.Unlock()
	var cmds []emulationCommand
	if vp == nil {
		cmds = append(cmds, emulationCommand{method: "Emulation.clearDeviceMetricsOverride", params: map[string]interface{}{}})
		if prev != nil && prev.HasTouch {
			cmds = append(cmds, emulationCommand{method: "Emulation.setTouchEmulationEnabled", params: map[string]interface{}{"enabled": false}})
		}
	} else {
		cmds = viewportCommands(vp)
	}
	return c.applyEmulationCommands(ctx, "set_viewport", cmds)
}

// SetUserAgent 运行时更新 UA / Accept-Language / platform。
func (c *Context) SetUserAgent(ctx context.Context, userAgent, acceptLanguage, platform string) error {
	if err := c.prepareEmulationOp(ctx, "set_user_agent"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, kv := range [][2]string{{"userAgent", userAgent}, {"acceptLanguage", acceptLanguage}, {"platform", platform}} {
		if err := core.ValidateEmulationText(kv[0], kv[1]); err != nil {
			return core.NewInvalidEmulation("set_user_agent", err.Error())
		}
	}
	c.emulation.mu.Lock()
	c.emulation.userAgent = userAgent
	c.emulation.acceptLanguage = acceptLanguage
	c.emulation.platform = platform
	locale := c.emulation.locale
	c.emulation.mu.Unlock()
	return c.applyEmulationCommands(ctx, "set_user_agent", []emulationCommand{userAgentCommand(userAgent, effectiveAcceptLanguage(acceptLanguage, locale), platform)})
}

// SetGeolocation 运行时更新地理位置（nil 清除 override）。
func (c *Context) SetGeolocation(ctx context.Context, geo *core.Geolocation) error {
	if err := c.prepareEmulationOp(ctx, "set_geolocation"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := core.ValidateGeolocation(geo); err != nil {
		return core.NewInvalidEmulation("set_geolocation", err.Error())
	}
	var cp *core.Geolocation
	if geo != nil {
		v := *geo
		cp = &v
	}
	c.emulation.mu.Lock()
	c.emulation.geolocation = cp
	c.emulation.mu.Unlock()
	var cmd emulationCommand
	if cp == nil {
		cmd = emulationCommand{method: "Emulation.clearGeolocationOverride", params: map[string]interface{}{}}
	} else {
		cmd = geolocationCommand(cp)
	}
	return c.applyEmulationCommands(ctx, "set_geolocation", []emulationCommand{cmd})
}

// SetTimezone 运行时更新时区（空串恢复默认）。
func (c *Context) SetTimezone(ctx context.Context, timezoneID string) error {
	if err := c.prepareEmulationOp(ctx, "set_timezone"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := core.ValidateTimezoneID(timezoneID); err != nil {
		return core.NewInvalidEmulation("set_timezone", err.Error())
	}
	c.emulation.mu.Lock()
	c.emulation.timezoneID = timezoneID
	c.emulation.mu.Unlock()
	cmd := emulationCommand{method: "Emulation.setTimezoneOverride", params: map[string]interface{}{"timezoneId": timezoneID}}
	return c.applyEmulationCommands(ctx, "set_timezone", []emulationCommand{cmd})
}

// SetLocale 运行时更新语言（空串恢复默认）。
func (c *Context) SetLocale(ctx context.Context, locale string) error {
	if err := c.prepareEmulationOp(ctx, "set_locale"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := core.ValidateLocale(locale); err != nil {
		return core.NewInvalidEmulation("set_locale", err.Error())
	}
	c.emulation.mu.Lock()
	c.emulation.locale = locale
	c.emulation.mu.Unlock()
	snap := c.emulation.snapshot()
	// Chromium 的 setLocaleOverride 只影响 ICU/Intl；navigator.language 与 Accept-Language
	// 依赖 setUserAgentOverride 的 acceptLanguage（现有文档需重新加载才刷新 navigator.language）。
	cmds := []emulationCommand{
		userAgentCommand(snap.userAgent, effectiveAcceptLanguage(snap.acceptLanguage, snap.locale), snap.platform),
		{method: "Emulation.setLocaleOverride", params: map[string]interface{}{"locale": locale}},
	}
	return c.applyEmulationCommands(ctx, "set_locale", cmds)
}

// SetEmulatedMedia 运行时更新颜色方案/减少动画覆盖；两者为空发送空 features 复位。
func (c *Context) SetEmulatedMedia(ctx context.Context, colorScheme, reducedMotion string) error {
	if err := c.prepareEmulationOp(ctx, "set_emulated_media"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cs, err := core.NormalizeColorScheme(colorScheme)
	if err != nil {
		return core.NewInvalidEmulation("set_emulated_media", err.Error())
	}
	rm, err := core.NormalizeReducedMotion(reducedMotion)
	if err != nil {
		return core.NewInvalidEmulation("set_emulated_media", err.Error())
	}
	c.emulation.mu.Lock()
	c.emulation.colorScheme = cs
	c.emulation.reducedMotion = rm
	c.emulation.mu.Unlock()
	return c.applyEmulationCommands(ctx, "set_emulated_media", []emulationCommand{mediaCommand(cs, rm)})
}

// SetCPUThrottlingRate 运行时更新 CPU 降速倍率；0 或 1 恢复默认（发送 rate=1）。
func (c *Context) SetCPUThrottlingRate(ctx context.Context, rate float64) error {
	if err := c.prepareEmulationOp(ctx, "set_cpu_throttling_rate"); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := core.ValidateCPUThrottlingRate(rate); err != nil {
		return core.NewInvalidEmulation("set_cpu_throttling_rate", err.Error())
	}
	effective := rate
	if effective == 0 {
		effective = 1
	}
	c.emulation.mu.Lock()
	if effective == 1 {
		c.emulation.cpuRate = 0
	} else {
		c.emulation.cpuRate = effective
	}
	c.emulation.mu.Unlock()
	cmd := emulationCommand{method: "Emulation.setCPUThrottlingRate", params: map[string]interface{}{"rate": effective}}
	return c.applyEmulationCommands(ctx, "set_cpu_throttling_rate", []emulationCommand{cmd})
}

// validateEmulationOptions 校验 ContextOptions 中全部仿真参数（SPEC-061）。
func validateEmulationOptions(opt core.ContextOptions) error {
	if opt.Viewport != nil {
		if _, err := core.NormalizeViewport(opt.Viewport); err != nil {
			return core.NewInvalidEmulation("new_context", "Viewport: "+err.Error())
		}
	}
	if err := core.ValidateLocale(opt.Locale); err != nil {
		return core.NewInvalidEmulation("new_context", "Locale: "+err.Error())
	}
	if err := core.ValidateTimezoneID(opt.TimezoneID); err != nil {
		return core.NewInvalidEmulation("new_context", "TimezoneID: "+err.Error())
	}
	if err := core.ValidateGeolocation(opt.Geolocation); err != nil {
		return core.NewInvalidEmulation("new_context", "Geolocation: "+err.Error())
	}
	if _, err := core.NormalizeColorScheme(opt.ColorScheme); err != nil {
		return core.NewInvalidEmulation("new_context", "ColorScheme: "+err.Error())
	}
	if _, err := core.NormalizeReducedMotion(opt.ReducedMotion); err != nil {
		return core.NewInvalidEmulation("new_context", "ReducedMotion: "+err.Error())
	}
	if err := core.ValidateCPUThrottlingRate(opt.CPUThrottlingRate); err != nil {
		return core.NewInvalidEmulation("new_context", "CPUThrottlingRate: "+err.Error())
	}
	for _, kv := range [][2]string{{"UserAgent", opt.UserAgent}, {"AcceptLanguage", opt.AcceptLanguage}, {"Platform", opt.Platform}} {
		if err := core.ValidateEmulationText(kv[0], kv[1]); err != nil {
			return core.NewInvalidEmulation("new_context", kv[0]+": "+err.Error())
		}
	}
	return nil
}
