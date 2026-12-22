//go:build windows

package webchat

import (
	"os"
	"testing"

	"win7harness/internal/core"
	"win7harness/pkg/plugin"
)

func TestPluginSettingsAndServices(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	const id, ver = "asr-cloud", "0.1.0"
	dir := plugin.VersionDir(id, ver)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema_version":1,"id":"asr-cloud","name":"ASR Cloud","version":"0.1.0",
	  "description":"d","author":"a","api_version":1,"min_app_version":"1.0.0","permissions":[],
	  "mcp":{"command":"server.exe"},"provides":["audio.transcribe"],
	  "settings":[{"key":"api_key","label":"API Key","type":"secret","required":true},
	              {"key":"base_url","label":"地址","type":"string","default":"https://api.example.com/v1"}]}`
	if err := os.WriteFile(plugin.ManifestPath(dir), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Plugins = []core.PluginConfig{{ID: id, Version: ver, Enabled: false}}
	b := &Backend{cfg: cfg, workDir: t.TempDir()}

	d, err := b.pluginSettingsGet(id)
	if err != nil {
		t.Fatal(err)
	}
	fields, _ := d["settings"].([]map[string]interface{})
	if len(fields) != 2 {
		t.Fatalf("settings=%+v", d["settings"])
	}
	if fields[0]["type"] != "secret" {
		t.Fatalf("first field=%+v", fields[0])
	}
	if _, ok := fields[0]["value"]; ok {
		t.Fatal("secret 不应返回明文")
	}

	if _, err := b.pluginSettingsSave(id, map[string]string{"api_key": "sk-x", "base_url": "https://x/v1"}); err != nil {
		t.Fatal(err)
	}
	if v, ok := core.PluginSetting(cfg.Plugins[0], "api_key"); !ok || v != "sk-x" {
		t.Fatalf("api_key=%q ok=%v", v, ok)
	}
	if _, err := b.pluginSettingsSave(id, map[string]string{"nope": "x"}); err == nil {
		t.Fatal("未声明的设置键应被拒绝")
	}

	list := b.pluginServiceList()
	if len(list) != 1 || list[0]["service"] != plugin.AudioTranscribe.Name {
		t.Fatalf("services=%+v", list)
	}
	if _, err := b.pluginServiceSet(plugin.AudioTranscribe.Name, id); err != nil {
		t.Fatal(err)
	}
	if cfg.PluginServices[plugin.AudioTranscribe.Name] != id {
		t.Fatalf("plugin_services=%v", cfg.PluginServices)
	}
	if _, err := b.pluginServiceSet(plugin.AudioTranscribe.Name, "ghost"); err == nil {
		t.Fatal("未安装的插件应被拒绝")
	}

	// 启用插件时若服务尚未绑定或绑定已失效，应自动选中该插件。
	cfg.PluginServices = map[string]string{}
	cfg.Plugins[0].Enabled = true
	b.pluginMu.Lock()
	b.autoSelectPluginServicesLocked(id)
	b.pluginMu.Unlock()
	if cfg.PluginServices[plugin.AudioTranscribe.Name] != id {
		t.Fatalf("auto selected=%v", cfg.PluginServices)
	}
	cfg.PluginServices[plugin.AudioTranscribe.Name] = "disabled-other"
	b.pluginMu.Lock()
	b.autoSelectPluginServicesLocked(id)
	b.pluginMu.Unlock()
	if cfg.PluginServices[plugin.AudioTranscribe.Name] != id {
		t.Fatalf("stale binding should be replaced: %v", cfg.PluginServices)
	}
	cfg.PluginServices = nil
	b.autoSelectPluginServices()
	if cfg.PluginServices[plugin.AudioTranscribe.Name] != id {
		t.Fatalf("startup auto bind=%v", cfg.PluginServices)
	}
}
