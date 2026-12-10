package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func depManifest(id, version string, deps ...Dependency) *Manifest {
	return &Manifest{
		SchemaVersion: SchemaVersion, ID: id, Name: id, Version: version,
		Description: "demo", Author: "tester", APIVersion: APIVersion,
		MinAppVersion: "3.7.0", Dependencies: deps,
		MCP: MCPDef{Command: "node"},
	}
}

func indexOf(entries ...IndexEntry) *Index { return &Index{Entries: entries} }

func TestResolveDepsEmpty(t *testing.T) {
	plan, err := ResolveDependencies(depManifest("app", "1.0.0"), nil, nil, nil)
	if err != nil || len(plan.Order) != 0 || len(plan.Install) != 0 {
		t.Fatalf("空依赖应成功：%+v %v", plan, err)
	}
}

func TestResolveDepsSatisfiedByInstalled(t *testing.T) {
	m := depManifest("app", "1.0.0", Dependency{ID: "runtime", Version: "^1.0.0"})
	plan, err := ResolveDependencies(m, nil, map[string]string{"runtime": "1.4.0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Install) != 0 || len(plan.Order) != 1 || plan.Order[0] != "runtime" {
		t.Fatalf("已安装依赖不应重装：%+v", plan)
	}
}

func TestResolveDepsCrossSourceRejected(t *testing.T) {
	m := depManifest("app", "1.0.0", Dependency{ID: "runtime", Version: "^1.0.0"})
	_, err := ResolveDependencies(m, indexOf(IndexEntry{ID: "other", Version: "1.0.0"}), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "缺少依赖 runtime") {
		t.Fatalf("跨源依赖应作为缺失拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "一键安装") {
		t.Fatalf("应提示可一键安装：%v", err)
	}
}

func TestInstallRejectsMissingDependency(t *testing.T) {
	cfg := newTestConfig(t)
	body := strings.Replace(validManifestJSON(), `"tags": ["demo"]`,
		`"dependencies":[{"id":"runtime","version":"^1.0.0"}],"tags":["demo"]`, 1)
	zipPath := writeTestZip(t, []zipEntry{
		{name: ManifestFile, body: body},
		{name: "server.js", body: "x"},
	})
	_, err := InstallLocal(zipPath, cfg, func(*core.Config) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "缺少依赖") {
		t.Fatalf("安装应拒绝缺失依赖：%v", err)
	}
	if len(cfg.Plugins) != 0 {
		t.Fatal("失败安装不应写配置")
	}
}

func TestInstallRejectsMissingRuntime(t *testing.T) {
	cfg := newTestConfig(t)
	body := strings.Replace(validManifestJSON(), `"tags": ["demo"]`,
		`"runtime":[{"command":"definitely-missing-xyz"}],"tags":["demo"]`, 1)
	zipPath := writeTestZip(t, []zipEntry{
		{name: ManifestFile, body: body},
		{name: "server.js", body: "x"},
	})
	_, err := InstallLocal(zipPath, cfg, func(*core.Config) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "缺少运行时") {
		t.Fatalf("安装应拒绝缺失运行时：%v", err)
	}
}

func TestResolveDepsMissing(t *testing.T) {
	m := depManifest("app", "1.0.0", Dependency{ID: "runtime", Version: "^1.0.0"})
	_, err := ResolveDependencies(m, indexOf(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "缺少依赖 runtime") {
		t.Fatalf("缺依赖应报错：%v", err)
	}
	if !strings.Contains(err.Error(), "一键安装") {
		t.Fatalf("应提示可一键安装：%v", err)
	}
	if !errors.Is(err, &Error{Stage: StageDeps}) {
		t.Fatalf("应为依赖阶段错误：%v", err)
	}
}

func TestResolveDepsVersionMismatch(t *testing.T) {
	m := depManifest("app", "1.0.0", Dependency{ID: "runtime", Version: "^1.0.0"})
	_, err := ResolveDependencies(m, nil, map[string]string{"runtime": "2.0.0"}, nil)
	if err == nil || !strings.Contains(err.Error(), "2.0.0") || !strings.Contains(err.Error(), "^1.0.0") {
		t.Fatalf("版本不满足应报错：%v", err)
	}
}

func TestResolveDepsFromIndexOrdersDependenciesFirst(t *testing.T) {
	idx := indexOf(
		IndexEntry{ID: "a", Version: "1.0.0", Dependencies: []Dependency{{ID: "b", Version: "^1.0.0"}}},
		IndexEntry{ID: "b", Version: "1.2.0"},
	)
	m := depManifest("app", "1.0.0", Dependency{ID: "a", Version: "^1.0.0"})
	plan, err := ResolveDependencies(m, idx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Order, ",") != "b,a" {
		t.Fatalf("应按依赖层级排序：%v", plan.Order)
	}
	if strings.Join(plan.Install, ",") != "a,b" {
		t.Fatalf("安装集应包含 a、b：%v", plan.Install)
	}
}

func TestResolveDepsCycle(t *testing.T) {
	idx := indexOf(
		IndexEntry{ID: "a", Version: "1.0.0", Dependencies: []Dependency{{ID: "b", Version: "^1.0.0"}}},
		IndexEntry{ID: "b", Version: "1.0.0", Dependencies: []Dependency{{ID: "a", Version: "^1.0.0"}}},
	)
	m := depManifest("app", "1.0.0", Dependency{ID: "a", Version: "^1.0.0"})
	_, err := ResolveDependencies(m, idx, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "循环依赖") {
		t.Fatalf("应检测循环依赖：%v", err)
	}
	if !strings.Contains(err.Error(), "→") {
		t.Fatalf("应列出环路径：%v", err)
	}
}

func TestResolveDepsConflictingRanges(t *testing.T) {
	m := depManifest("app", "1.0.0",
		Dependency{ID: "x", Version: "^1.0.0"},
		Dependency{ID: "x", Version: "^2.0.0"},
	)
	idx := indexOf(
		IndexEntry{ID: "x", Version: "1.5.0"},
		IndexEntry{ID: "x", Version: "2.1.0"},
	)
	_, err := ResolveDependencies(m, idx, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "1.5.0") {
		t.Fatalf("应拒绝同 ID 多版本冲突：%v", err)
	}
}

func TestResolveDepsStableOrder(t *testing.T) {
	idx := indexOf(
		IndexEntry{ID: "z", Version: "1.0.0"},
		IndexEntry{ID: "a", Version: "1.0.0"},
	)
	m := depManifest("app", "1.0.0",
		Dependency{ID: "z", Version: "^1.0.0"},
		Dependency{ID: "a", Version: "^1.0.0"},
	)
	first, err := ResolveDependencies(m, idx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		next, err := ResolveDependencies(m, idx, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(next.Order, ",") != strings.Join(first.Order, ",") {
			t.Fatalf("顺序不稳定：%v vs %v", first.Order, next.Order)
		}
	}
}

func writeInstalledPlugin(t *testing.T, id, version string, deps []Dependency) {
	t.Helper()
	dir := VersionDir(id, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var depJSON []string
	for _, d := range deps {
		depJSON = append(depJSON, `{"id":"`+d.ID+`","version":"`+d.Version+`"}`)
	}
	body := `{"schema_version":1,"id":"` + id + `","name":"` + id + `","version":"` + version +
		`","description":"demo","author":"tester","api_version":1,"min_app_version":"3.7.0",` +
		`"permissions":["process.exec"],"mcp":{"command":"node"},` +
		`"dependencies":[` + strings.Join(depJSON, ",") + `]}`
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckUninstallGuard(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := &core.Config{Version: core.Version}
	cfg.Plugins = []core.PluginConfig{
		{ID: "runtime", Version: "1.0.0"},
		{ID: "app", Version: "1.0.0"},
	}
	writeInstalledPlugin(t, "runtime", "1.0.0", nil)
	writeInstalledPlugin(t, "app", "1.0.0", nil)
	// 重写 app 清单，声明依赖 runtime。
	writeInstalledPlugin(t, "app", "1.0.0", []Dependency{{ID: "runtime", Version: "^1.0.0"}})

	if err := CheckUninstallGuard(cfg, "runtime"); err == nil || !strings.Contains(err.Error(), "app") {
		t.Fatalf("被依赖插件应拒绝卸载：%v", err)
	}
	if err := CheckUninstallGuard(cfg, "app"); err != nil {
		t.Fatalf("无依赖者应允许卸载：%v", err)
	}
}

func TestCheckUpgradeDependents(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := &core.Config{Version: core.Version}
	cfg.Plugins = []core.PluginConfig{
		{ID: "runtime", Version: "1.0.0"},
		{ID: "app", Version: "1.0.0"},
	}
	writeInstalledPlugin(t, "app", "1.0.0", []Dependency{{ID: "runtime", Version: "^1.0.0"}})
	writeInstalledPlugin(t, "runtime", "1.0.0", nil)

	if err := CheckUpgradeDependents(cfg, "runtime", "2.0.0"); err == nil || !strings.Contains(err.Error(), "app") {
		t.Fatalf("破坏依赖的升级应拒绝：%v", err)
	}
	if err := CheckUpgradeDependents(cfg, "runtime", "1.4.0"); err != nil {
		t.Fatalf("满足范围的升级应允许：%v", err)
	}
}
