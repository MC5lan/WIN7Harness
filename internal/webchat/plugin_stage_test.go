//go:build windows

package webchat

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/plugin"
)

// 最近一次插件错误同时出现在「已安装」和「市场」两个视图里。
func TestPluginErrorAppearsInMarketAndInstalledViews(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{
		cfg: &core.Config{Plugins: []core.PluginConfig{{ID: "demo", Version: "1.0.0"}}},
	}
	b.recordPluginError("demo", &plugin.Error{
		Stage: plugin.StageRuntime, PluginID: "demo", Version: "1.0.0",
		Err: errors.New("缺少运行时 node"),
	})

	// 已安装列表（扩展页）：最近错误 + 时间；无 previous 时不应显示回滚。
	view := b.pluginView()
	items := view["installed"].([]map[string]interface{})
	if len(items) != 1 {
		t.Fatalf("installed=%v", items)
	}
	msg, _ := items[0]["last_error"].(string)
	at, _ := items[0]["last_error_at"].(string)
	if !strings.Contains(msg, "运行时") || at == "" {
		t.Fatalf("应展示最近错误与时间：%+v", items[0])
	}
	if items[0]["previous"] != "" {
		t.Fatalf("无 previous 时不应显示回滚：%+v", items[0])
	}

	// 市场页：同一条错误，且 1.1.0 > 1.0.0 应标记可更新。
	idx := &plugin.Index{SchemaVersion: 1, Plugins: []plugin.IndexPlugin{{
		ID: "demo", Name: "Demo",
		Versions: []plugin.IndexVersion{{
			Version: "1.1.0", MinAppVersion: "0.1.0",
			Download: "https://example.com/demo.zip", SHA256: strings.Repeat("a", 64),
		}},
	}}}
	market := b.pluginMarketView(idx, plugin.IndexStatus{}, nil, "")
	mItems := market["plugins"].([]map[string]interface{})
	if len(mItems) != 1 {
		t.Fatalf("market=%+v", market)
	}
	if _, ok := mItems[0]["last_error"].(string); !ok {
		t.Fatalf("市场视图应带上最近错误：%+v", mItems[0])
	}
	if mItems[0]["update"] != true {
		t.Fatalf("1.1.0 > 1.0.0 应标记可更新：%+v", mItems[0])
	}
}

func TestRecordPluginErrorRedacts(t *testing.T) {
	b := &Backend{}
	b.recordPluginError("demo", &plugin.Error{
		Stage: plugin.StageDownload, PluginID: "demo",
		Err: errors.New(`GET https://example.com/p.zip?token=secret123 failed`),
	})
	rec, ok := b.pluginErrorFor("demo")
	if !ok {
		t.Fatal("应记录失败")
	}
	if strings.Contains(rec.Message, "secret123") {
		t.Fatalf("错误文案应脱敏：%s", rec.Message)
	}
	if rec.Stage != string(plugin.StageDownload) {
		t.Fatalf("阶段=%q，期望 %q", rec.Stage, plugin.StageDownload)
	}
	if _, ok := (&Backend{}).pluginErrorFor("demo"); ok {
		t.Fatal("空后端不应有错误")
	}
}

func writePluginZip(t *testing.T, manifest string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plugin.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range []struct{ name, body string }{
		{plugin.ManifestFile, manifest},
		{"server.js", "console.log(1)"},
	} {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLocalInstallBlocksMissingDependency(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	manifest := `{
  "schema_version": 1, "id": "needs-dep", "name": "Needs Dep", "version": "1.0.0",
  "description": "demo", "author": "tester", "api_version": 1, "min_app_version": "0.1.0",
  "permissions": [], "dependencies": [{"id": "runtime-core", "version": "^1.0.0"}],
  "mcp": {"command": "server.exe"}
}`
	zipPath := writePluginZip(t, manifest)
	b := &Backend{cfg: &core.Config{}}
	if _, err := b.installPluginWithOptions(zipPath, plugin.InstallOptions{Source: "local"}); err == nil {
		t.Fatal("缺少依赖应拒绝本地安装")
	} else if plugin.StageOf(err) != plugin.StageDeps {
		t.Fatalf("阶段应为 deps：%v", err)
	}
	if len(b.cfg.Plugins) != 0 {
		t.Fatalf("失败不应写配置：%+v", b.cfg.Plugins)
	}

	// 装好依赖后同一个包应通过。
	depDir := plugin.VersionDir("runtime-core", "1.0.0")
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}
	depManifest := `{
  "schema_version": 1, "id": "runtime-core", "name": "Runtime Core", "version": "1.0.0",
  "description": "dep", "author": "tester", "api_version": 1, "min_app_version": "0.1.0",
  "permissions": [], "mcp": {"command": "server.exe"}
}`
	if err := os.WriteFile(plugin.ManifestPath(depDir), []byte(depManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	b.cfg.Plugins = []core.PluginConfig{{ID: "runtime-core", Version: "1.0.0", Source: "local", Enabled: true}}
	if _, err := b.installPluginWithOptions(zipPath, plugin.InstallOptions{Source: "local"}); err != nil {
		t.Fatalf("依赖满足时应通过：%v", err)
	}
}
