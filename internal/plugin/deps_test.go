package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func testManifestJSON(id, version string, deps []Dependency) []byte {
	m := map[string]interface{}{
		"schema_version": 1, "id": id, "name": id, "version": version,
		"description": "test", "author": "tester", "api_version": 1,
		"min_app_version": "3.7.0", "permissions": []string{"process.exec"},
		"mcp": map[string]interface{}{"command": "node", "args": []string{"server.js"}},
	}
	if deps != nil {
		m["dependencies"] = deps
	}
	b, _ := json.Marshal(m)
	return b
}

func writeTestPluginManifest(t *testing.T, id, version string, deps []Dependency) {
	t.Helper()
	dir := VersionDir(id, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), testManifestJSON(id, version, deps), 0o644); err != nil {
		t.Fatal(err)
	}
}

func installTestPlugin(t *testing.T, cfg *core.Config, id, version string, enabled bool, deps []Dependency) {
	t.Helper()
	writeTestPluginManifest(t, id, version, deps)
	cfg.Plugins = append(cfg.Plugins, core.PluginConfig{
		ID: id, Version: version, Enabled: enabled, Source: "local",
	})
}

func TestCheckDependenciesMissingVersionDisabled(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "b-plugin", "1.0.0", true, nil)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", false, []Dependency{{ID: "b-plugin", Version: "^1.0"}})
	if issues := CheckDependencies(cfg, "a-plugin"); len(issues) != 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}

	// 版本不满足。
	writeTestPluginManifest(t, "a-plugin", "1.0.0", []Dependency{{ID: "b-plugin", Version: "^2.0"}})
	issues := CheckDependencies(cfg, "a-plugin")
	if !strings.Contains(strings.Join(issues, "；"), "不满足") {
		t.Fatalf("version issues=%v", issues)
	}

	// 依赖未启用。
	writeTestPluginManifest(t, "a-plugin", "1.0.0", []Dependency{{ID: "b-plugin", Version: "^1.0"}})
	cfg.Plugins[0].Enabled = false
	issues = CheckDependencies(cfg, "a-plugin")
	if !strings.Contains(strings.Join(issues, "；"), "未启用") {
		t.Fatalf("disabled issues=%v", issues)
	}

	// 依赖缺失。
	cfg.Plugins = cfg.Plugins[1:]
	issues = CheckDependencies(cfg, "a-plugin")
	if !strings.Contains(strings.Join(issues, "；"), "未安装") {
		t.Fatalf("missing issues=%v", issues)
	}
}

func TestCheckManifestDependenciesCrossSource(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "b-plugin", "1.0.0", true, nil)
	cfg.Plugins[0].IndexURL = "https://one.example/index.json"

	m, err := ParseManifest(testManifestJSON("a-plugin", "1.0.0", []Dependency{{ID: "b-plugin", Version: "^1.0"}}))
	if err != nil {
		t.Fatal(err)
	}
	issues := CheckManifestDependenciesFrom(cfg, m, "https://two.example/index.json")
	if !strings.Contains(strings.Join(issues, "；"), "来源索引不同") {
		t.Fatalf("cross-source issues=%v", issues)
	}
	issues = CheckManifestDependenciesFrom(cfg, m, "https://one.example/index.json/")
	if len(issues) != 0 {
		t.Fatalf("same source (trailing slash) should pass: %v", issues)
	}
	// 没有来源记录（本地/旧配置）时不误报。
	cfg.Plugins[0].IndexURL = ""
	if issues := CheckManifestDependenciesFrom(cfg, m, "https://two.example/index.json"); len(issues) != 0 {
		t.Fatalf("unknown dep source should not fail: %v", issues)
	}
}

func TestCheckDependenciesCycle(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", true, []Dependency{{ID: "b-plugin", Version: "^1.0"}})
	installTestPlugin(t, cfg, "b-plugin", "1.0.0", true, []Dependency{{ID: "a-plugin", Version: "^1.0"}})
	issues := CheckDependencies(cfg, "a-plugin")
	joined := strings.Join(issues, "；")
	if !strings.Contains(joined, "依赖循环") || !strings.Contains(joined, "a-plugin") || !strings.Contains(joined, "b-plugin") {
		t.Fatalf("cycle issues=%v", issues)
	}
}

func TestSetEnabledRejectsUnsatisfiedDependency(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", false, []Dependency{{ID: "missing-plugin", Version: "*"}})
	saves := 0
	err := SetEnabled(cfg, "a-plugin", true, func(*core.Config) error { saves++; return nil })
	if err == nil || !strings.Contains(err.Error(), "依赖不满足") {
		t.Fatalf("err=%v", err)
	}
	if saves != 0 || cfg.Plugins[0].Enabled {
		t.Fatalf("不应保存/启用：saves=%d cfg=%+v", saves, cfg.Plugins)
	}
}

func TestUninstallRejectsDependent(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "b-plugin", "1.0.0", true, nil)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", false, []Dependency{{ID: "b-plugin", Version: "^1.0"}})
	saves := 0
	err := Uninstall(cfg, "b-plugin", func(*core.Config) error { saves++; return nil })
	if err == nil || !strings.Contains(err.Error(), "a-plugin") {
		t.Fatalf("err=%v", err)
	}
	if saves != 0 || len(cfg.Plugins) != 2 {
		t.Fatalf("uninstall should be rejected: saves=%d cfg=%+v", saves, cfg.Plugins)
	}
	if _, err := os.Stat(PluginDir("b-plugin")); err != nil {
		t.Fatalf("b-plugin dir should remain: %v", err)
	}
	if deps := Dependents(cfg, "b-plugin"); len(deps) != 1 || deps[0] != "a-plugin" {
		t.Fatalf("dependents=%v", deps)
	}
}

func TestInstallRejectsMissingDependency(t *testing.T) {
	cfg := newTestConfig(t)
	zipPath := writeTestZip(t, []zipEntry{{
		name: ManifestFile,
		body: string(testManifestJSON("a-plugin", "1.0.0", []Dependency{{ID: "missing-plugin", Version: "*"}})),
	}})
	_, err := InstallLocal(zipPath, cfg, func(*core.Config) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "依赖不满足") {
		t.Fatalf("err=%v", err)
	}
	if len(cfg.Plugins) != 0 {
		t.Fatalf("cfg=%+v", cfg.Plugins)
	}
	if _, err := os.Stat(VersionDir("a-plugin", "1.0.0")); err == nil {
		t.Fatal("失败安装不应留下版本目录")
	}
}

func TestPreviewInstalledDependencyIssues(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", false, []Dependency{{ID: "missing-plugin", Version: "*"}})
	pv, err := PreviewInstalled(cfg, "a-plugin")
	if err != nil {
		t.Fatalf("PreviewInstalled: %v", err)
	}
	if len(pv.DependencyIssues) == 0 {
		t.Fatal("预览应包含依赖问题")
	}
}

func TestPreviewArchiveWithConfigDependencyIssues(t *testing.T) {
	cfg := newTestConfig(t)
	zipPath := writeTestZip(t, []zipEntry{{
		name: ManifestFile,
		body: string(testManifestJSON("a-plugin", "1.0.0", []Dependency{{ID: "missing-plugin", Version: "*"}})),
	}})
	pv, err := PreviewArchiveWithConfig(zipPath, cfg)
	if err != nil {
		t.Fatalf("PreviewArchiveWithConfig: %v", err)
	}
	if len(pv.DependencyIssues) == 0 {
		t.Fatal("预览应包含依赖问题")
	}
}

func TestEnabledSpecsSkipsUnsatisfiedDependency(t *testing.T) {
	cfg := newTestConfig(t)
	installTestPlugin(t, cfg, "a-plugin", "1.0.0", true, []Dependency{{ID: "missing-plugin", Version: "*"}})
	specs, warnings := EnabledSpecs(cfg)
	if len(specs) != 0 || len(warnings) == 0 || !strings.Contains(strings.Join(warnings, "；"), "依赖不满足") {
		t.Fatalf("specs=%v warnings=%v", specs, warnings)
	}
}

func TestManifestRejectsSelfDependency(t *testing.T) {
	raw := strings.Replace(validManifestJSON(), `"tags": ["demo"]`,
		`"tags": ["demo"], "dependencies": [{"id": "demo-plugin", "version": "*"}]`, 1)
	if _, err := ParseManifest([]byte(raw)); err == nil || !strings.Contains(err.Error(), "自身") {
		t.Fatalf("err=%v", err)
	}
}
