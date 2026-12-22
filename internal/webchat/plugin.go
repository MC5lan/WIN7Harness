//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/mcp"
	"win7harness/pkg/plugin"
)

// pluginErrorInfo 是最近一次插件失败，供扩展页/市场页展示。
type pluginErrorInfo struct {
	Stage   string `json:"stage,omitempty"`
	Message string `json:"message"`
	At      string `json:"at"`
}

func (b *Backend) recordPluginError(id string, err error) {
	if b == nil || err == nil {
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	stage := string(plugin.StageOf(err))
	msg := plugin.RedactText(err.Error())
	at := time.Now().Format("01-02 15:04")
	b.pluginErrMu.Lock()
	if b.pluginErrors == nil {
		b.pluginErrors = make(map[string]pluginErrorInfo)
	}
	b.pluginErrors[id] = pluginErrorInfo{Stage: stage, Message: msg, At: at}
	b.pluginErrMu.Unlock()
	core.Logf("webchat: 插件 %s 失败 stage=%s：%s", id, stage, msg)
}

func (b *Backend) pluginErrorFor(id string) (pluginErrorInfo, bool) {
	if b == nil {
		return pluginErrorInfo{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return pluginErrorInfo{}, false
	}
	b.pluginErrMu.Lock()
	defer b.pluginErrMu.Unlock()
	e, ok := b.pluginErrors[id]
	return e, ok
}

// pluginLifecycleAllowed 检查是否可以安全地启停/卸载插件。
// 现有 MCP 重载是全局 Shutdown+Boot，任一任务在跑都会被打断，因此直接拒绝。
func (b *Backend) pluginLifecycleAllowed() (bool, string) {
	if b == nil {
		return false, "插件操作不可用"
	}
	running := b.runningSessionCount()
	busy := b.schedActive.Load() > 0
	if running == 0 && !busy {
		return true, ""
	}
	reason := "有任务正在运行，请稍后再试"
	if running > 0 {
		reason = fmt.Sprintf("有 %d 个会话正在运行，请等任务结束后再操作插件", running)
	}
	if busy {
		reason = "后台任务正在运行，请等任务结束后再操作插件"
	}
	return false, reason
}

// runningSessionCount 统计所有已创建运行时中正在生成的引擎数量。
func (b *Backend) runningSessionCount() int {
	b.runtimesMu.Lock()
	runtimes := make([]*sessionRuntime, 0, len(b.runtimes))
	for _, rt := range b.runtimes {
		runtimes = append(runtimes, rt)
	}
	b.runtimesMu.Unlock()

	count := 0
	seen := map[*sessionRuntime]bool{}
	for _, rt := range runtimes {
		if rt == nil || rt.eng == nil {
			continue
		}
		seen[rt] = true
		if rt.eng.Running() {
			count++
		}
	}
	// 当前显示引擎可能还没放进 runtimes（极短窗口），补查一次避免漏判。
	if b.eng != nil && b.eng.Running() {
		known := false
		for rt := range seen {
			if rt.eng == b.eng {
				known = true
				break
			}
		}
		if !known {
			count++
		}
	}
	return count
}

func (b *Backend) pluginBusyError(op string) error {
	if ok, reason := b.pluginLifecycleAllowed(); !ok {
		core.Logf("webchat: 拒绝插件操作 %s：%s（运行中会话 %d，调度器忙碌=%v）",
			op, reason, b.runningSessionCount(), b.schedActive.Load() > 0)
		return errors.New(reason)
	}
	return nil
}

// pluginPreview 返回安装确认数据；只读，不写文件，用户取消时不会产生副作用。
func (b *Backend) pluginPreview(zipPath string) (*plugin.InstallPreview, error) {
	b.pluginMu.RLock()
	defer b.pluginMu.RUnlock()
	p, err := plugin.PreviewArchiveWithConfig(zipPath, b.cfg)
	if err != nil {
		return nil, plugin.NewError(plugin.StageVerify, "", "", "preview", err)
	}
	return p, nil
}

// pluginEnablePreview 返回启用确认数据。
func (b *Backend) pluginEnablePreview(id string) (*plugin.InstallPreview, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.RLock()
	defer b.pluginMu.RUnlock()
	p, err := plugin.PreviewInstalled(b.cfg, id)
	if err != nil {
		return nil, plugin.NewError(plugin.StageInstall, id, "", "enable", err)
	}
	return p, nil
}

// installPluginLocal 安装本地 ZIP；安装本身不启动进程，因此允许在任务运行中进行。
func (b *Backend) installPluginLocal(zipPath string) (map[string]interface{}, error) {
	return b.installPluginWithOptions(zipPath, plugin.InstallOptions{Source: "local"})
}

// installPluginVerified 安装时使用索引/用户提供的公钥与包哈希。
func (b *Backend) installPluginVerified(zipPath, expectedPubkey, expectedSHA256 string) (map[string]interface{}, error) {
	return b.installPluginWithOptions(zipPath, plugin.InstallOptions{
		Source:           "registry",
		ExpectedPubkey:   expectedPubkey,
		ExpectedSHA256:   expectedSHA256,
		RequireSignature: true,
	})
}

func (b *Backend) installPluginWithOptions(zipPath string, opts plugin.InstallOptions) (out map[string]interface{}, err error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	defer func() {
		if err == nil {
			return
		}
		var pe *plugin.Error
		if errors.As(err, &pe) {
			b.recordPluginError(pe.PluginID, err)
		}
	}()
	b.pluginMu.Lock()
	inst, err := plugin.InstallLocalWithOptions(zipPath, opts, b.cfg, func(c *core.Config) error {
		return c.Save()
	})
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		core.Logf("webchat: 插件安装失败：%s", plugin.RedactText(err.Error()))
		return nil, err
	}
	core.Logf("webchat: 插件已安装 %s %s（默认禁用）", inst.Manifest.ID, inst.Manifest.Version)
	return b.pluginView(), nil
}

// togglePlugin 启用或禁用插件；运行中直接拒绝。
func (b *Backend) togglePlugin(id string, enabled bool) (map[string]interface{}, error) {
	if err := b.pluginBusyError("toggle"); err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.Lock()
	err := plugin.SetEnabled(b.cfg, id, enabled, func(c *core.Config) error {
		return c.Save()
	})
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		b.recordPluginError(id, err)
		return nil, err
	}
	if enabled {
		b.pluginMu.Lock()
		b.autoSelectPluginServicesLocked(id)
		b.pluginMu.Unlock()
		if rec, ok := plugin.Find(b.cfg, id); ok {
			if m, merr := plugin.ManifestFor(rec); merr == nil {
				core.Logf("webchat: 插件启动 %s %s：%s %s（权限：%s）",
					id, rec.Version, m.MCP.Command, strings.Join(m.MCP.Args, " "),
					plugin.PermissionSummary(m.Permissions))
			}
		}
	}
	core.Logf("webchat: 插件 %s 启用=%v", id, enabled)
	b.bootMCP(true)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

// togglePluginCapability 授予或撤销一个已声明的 WASM 能力；改动会影响 MCP 启动参数，
// 因此与启停插件一样要求当前没有运行中的任务，成功后重载 MCP 与引擎。
func (b *Backend) togglePluginCapability(id, code string, granted bool) (map[string]interface{}, error) {
	if err := b.pluginBusyError("capability"); err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.Lock()
	err := plugin.SetCapability(b.cfg, id, code, granted, func(c *core.Config) error {
		return c.Save()
	})
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		b.recordPluginError(id, err)
		return nil, err
	}
	core.Logf("webchat: 插件 %s 能力 %s 授予=%v", id, code, granted)
	b.bootMCP(true)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

// uninstallPlugin 卸载插件；先停 MCP 释放 Windows 文件锁，再移目录、写配置。
func (b *Backend) uninstallPlugin(id string) (map[string]interface{}, error) {
	if err := b.pluginBusyError("uninstall"); err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	mcp.Shutdown()
	b.pluginMu.Lock()
	err := plugin.Uninstall(b.cfg, id, func(c *core.Config) error {
		return c.Save()
	})
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		b.recordPluginError(id, err)
		// 卸载失败时把其余插件重新拉起来，别让一次失败清空工具集。
		b.bootMCP(false)
		return nil, err
	}
	core.Logf("webchat: 插件已卸载 %s", id)
	b.bootMCP(false)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

// rollbackPlugin 把插件切回上一版；运行中拒绝，成功后重载 MCP。
func (b *Backend) rollbackPlugin(id string) (map[string]interface{}, error) {
	if err := b.pluginBusyError("rollback"); err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.Lock()
	inst, err := plugin.Rollback(b.cfg, id, func(c *core.Config) error { return c.Save() })
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		b.recordPluginError(id, err)
		core.Logf("webchat: 插件回滚失败：%s", plugin.RedactText(err.Error()))
		return nil, err
	}
	core.Logf("webchat: 插件已回滚 %s -> %s", id, inst.Manifest.Version)
	b.bootMCP(true)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

// reloadAfterPluginUpgrade 在异步升级完成后回到界面线程重载 MCP/引擎。
func (b *Backend) reloadAfterPluginUpgrade() (map[string]interface{}, error) {
	if err := b.pluginBusyError("reload-upgrade"); err != nil {
		return nil, err
	}
	b.bootMCP(true)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

func (b *Backend) restartActiveEngine() {
	if b.eng == nil {
		return
	}
	_ = b.startEngine(b.activeSession())
}

// pluginView 返回已安装插件及其连接状态，供扩展页展示。
func (b *Backend) pluginView() map[string]interface{} {
	b.pluginMu.RLock()
	defer b.pluginMu.RUnlock()
	status := map[string]mcp.Status{}
	for _, s := range mcp.Statuses() {
		status[s.Name] = s
	}
	items := make([]map[string]interface{}, 0)
	if b.cfg != nil {
		for _, rec := range b.cfg.Plugins {
			item := map[string]interface{}{
				"id": rec.ID, "version": rec.Version, "enabled": rec.Enabled,
				"source": rec.Source, "previous": rec.Previous,
				"previous_verified":  rec.PreviousVerified,
				"previous_pubkey_fp": rec.PreviousPubkeyFingerprint,
				"installed":          true, "connected": false, "tools": 0, "error": "",
			}
			if e, ok := b.pluginErrorFor(rec.ID); ok {
				item["last_error"] = e.Message
				item["last_error_stage"] = e.Stage
				item["last_error_at"] = e.At
			}
			item["verified"] = rec.Verified
			item["pubkey_fp"] = rec.PubkeyFingerprint
			item["sandbox_warning"] = plugin.SandboxWarning
			if m, err := plugin.ManifestFor(rec); err == nil {
				item["name"] = m.Name
				item["desc"] = m.Description
				item["author"] = m.Author
				item["permissions"] = m.Permissions
				item["permission_details"] = plugin.PermissionInfos(m.Permissions)
				item["permission_summary"] = plugin.PermissionSummary(m.Permissions)
				item["dependencies"] = m.Dependencies
				wasm, caps, hosts := plugin.WASMCapabilities(m)
				item["wasm"] = wasm
				item["capabilities"] = caps
				item["http_hosts"] = hosts
				item["grants"] = plugin.CapabilityGrants(rec, m)
				item["provides"] = pluginServiceView(m)
				item["has_settings"] = len(m.Settings) > 0
			}
			if st, ok := status[plugin.MCPServerName(rec.ID)]; ok {
				item["connected"] = st.Alive
				item["tools"] = st.Tools
				item["error"] = st.Err
			}
			items = append(items, item)
		}
	}
	return map[string]interface{}{"installed": items}
}

// pluginZipExists 只做 UI 侧路径存在性检查，避免把明显错误的路径传进安装器。
func pluginZipExists(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
