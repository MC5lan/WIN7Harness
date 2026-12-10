//go:build windows

package webchat

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/mcp"
	"win7harness/internal/plugin"
	"win7harness/internal/tools"
)

const fakeMCPPython = `import json,sys
def send(o):
    sys.stdout.write(json.dumps(o)+"\n"); sys.stdout.flush()
for line in sys.stdin:
    line=line.strip()
    if not line: continue
    m=json.loads(line)
    mid=m.get("id"); method=m.get("method","")
    if method=="initialize":
        send({"jsonrpc":"2.0","id":mid,"result":{"protocolVersion":"2024-11-05","serverInfo":{"name":"fake","version":"1"}}})
    elif method=="notifications/initialized":
        pass
    elif method=="tools/list":
        send({"jsonrpc":"2.0","id":mid,"result":{"tools":[{"name":"echo","description":"echo","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}]}})
    elif method=="tools/call":
        a=m.get("params",{}).get("arguments",{})
        send({"jsonrpc":"2.0","id":mid,"result":{"content":[{"type":"text","text":"echo:"+str(a.get("text",""))}]}})
    else:
        send({"jsonrpc":"2.0","id":mid,"error":{"code":-32601,"message":"unknown"}})
`

func TestPluginMCPEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("python.exe"); err != nil {
		t.Skip("未安装 python.exe，跳过端到端")
	}
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)

	id, version := "e2e-demo", "1.0.0"
	dir := plugin.VersionDir(id, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	server := filepath.Join(dir, "server.py")
	if err := os.WriteFile(server, []byte(fakeMCPPython), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schema_version": 1, "id": "e2e-demo", "name": "E2E", "version": "1.0.0",
  "description": "e2e", "author": "tester", "api_version": 1, "min_app_version": "3.7.0",
  "permissions": ["process.exec"],
  "mcp": {"command": "python.exe", "args": [` + strconvQuote(server) + `]}
}`
	if err := os.WriteFile(filepath.Join(dir, plugin.ManifestFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &core.Config{Plugins: []core.PluginConfig{{ID: id, Version: version, Enabled: true}}}
	b := &Backend{cfg: cfg, workDir: home, runtimes: map[string]*sessionRuntime{}}

	specs, warnings := b.mcpSpecs()
	if len(warnings) != 0 || len(specs) != 1 {
		t.Fatalf("specs=%+v warnings=%v", specs, warnings)
	}
	if specs[0].Name != "plugin_"+id || filepath.Clean(specs[0].Dir) != filepath.Clean(dir) {
		t.Fatalf("unexpected spec: %+v", specs[0])
	}

	mcp.Shutdown()
	statuses := mcp.Boot(specs, "off")
	defer mcp.Shutdown()
	if len(statuses) != 1 || !statuses[0].Alive || statuses[0].Tools < 1 {
		t.Fatalf("MCP 启动失败：%+v", statuses)
	}
	tool, ok := tools.Find("mcp_plugin_e2e-demo_echo")
	if !ok {
		t.Fatalf("工具未注册，现有：%v", namesOfTools())
	}
	if tool.Trust != "external" {
		t.Fatalf("trust=%q want external", tool.Trust)
	}
	res, err := tool.Run(nil, map[string]interface{}{"text": "hi"})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if res.Output != "echo:hi" {
		t.Fatalf("输出=%q", res.Output)
	}

	// 冲突检测：普通 MCP 占用插件服务名时，插件应被跳过且给出警告。
	cfg.MCPServers = []core.MCPServer{{Name: "plugin_" + id, Enabled: true}}
	specs2, warnings2 := b.mcpSpecs()
	if len(specs2) != 1 || len(warnings2) != 1 || !strings.Contains(warnings2[0], "冲突") {
		t.Fatalf("冲突处理异常：specs=%+v warnings=%v", specs2, warnings2)
	}
}

func strconvQuote(s string) string {
	// 只用于测试路径，避免引入额外依赖。
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func namesOfTools() []string {
	all := tools.All()
	out := make([]string, 0, len(all))
	for _, t := range all {
		out = append(out, t.Name)
	}
	return out
}
