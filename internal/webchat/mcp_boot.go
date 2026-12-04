package webchat

import (
	"fmt"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/mcp"
)

// bootMCP 连接配置里的 MCP 服务，并把动态工具并入工具集。
// WebView2-only 迁移时这个入口一度丢失，导致 config.json 里配了 MCP
// 却永远不会连接；这里恢复启动、保存设置和安装模板后的三条路径。
func (b *Backend) bootMCP(reload bool) {
	if b.cfg == nil {
		return
	}
	enabled := 0
	for _, s := range b.cfg.MCPServers {
		if s.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		if reload {
			mcp.Shutdown()
			b.dispatch("notice", map[string]interface{}{"text": "没有启用的 MCP 服务"})
		}
		return
	}
	if reload {
		mcp.Shutdown()
	}
	statuses := mcp.Boot(b.cfg.MCPServers, b.cfg.SandboxMode)
	var okParts, failParts []string
	for _, st := range statuses {
		if st.Err != "" {
			failParts = append(failParts, fmt.Sprintf("%s：%s", st.Name, st.Err))
			core.Logf("webchat: MCP %s 连接失败: %s", st.Name, st.Err)
			continue
		}
		okParts = append(okParts, fmt.Sprintf("%s（%d 个工具）", st.Name, st.Tools))
		core.Logf("webchat: MCP %s 已连接，工具 %d 个", st.Name, st.Tools)
	}
	var parts []string
	if len(okParts) > 0 {
		parts = append(parts, "MCP 已连接："+strings.Join(okParts, "、"))
	}
	if len(failParts) > 0 {
		parts = append(parts, "MCP 连接失败："+strings.Join(failParts, "、"))
	}
	if len(parts) > 0 {
		b.dispatch("notice", map[string]interface{}{"text": strings.Join(parts, "\n")})
	}
}

// reloadMCP 供设置页“重连 MCP”按钮调用。
func (b *Backend) reloadMCP() ([]mcp.Status, error) {
	b.bootMCP(true)
	return mcp.Statuses(), nil
}
