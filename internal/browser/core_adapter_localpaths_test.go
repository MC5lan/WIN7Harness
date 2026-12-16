package browser

import (
	"path/filepath"
	"reflect"
	"testing"

	"win7harness/internal/core"
)

func TestCoreEngineOptionsAllowedLocalPathsDefaultRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", root)

	opts := coreEngineOptions(core.BrowserConfig{})
	want := []string{DownloadsDir()}
	if !reflect.DeepEqual(opts.AllowedLocalPaths, want) {
		t.Fatalf("AllowedLocalPaths=%v，期望 %v", opts.AllowedLocalPaths, want)
	}
	if opts.AllowedLocalPaths[0] != filepath.Join(root, "browser-downloads") {
		t.Fatalf("默认白名单根=%q，期望 %q", opts.AllowedLocalPaths[0], filepath.Join(root, "browser-downloads"))
	}
}

func TestCoreEngineOptionsAllowedLocalPathsAppendOrder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", root)
	abs := t.TempDir()
	dirtyAbs := abs + string(filepath.Separator) + "nested" + string(filepath.Separator) + ".."

	cfg := core.BrowserConfig{AllowedLocalPaths: []string{
		"  ./first/../relative-one  ",
		dirtyAbs,
		"relative-two",
	}}
	cfg.Normalize()
	opts := coreEngineOptions(cfg)

	want := []string{
		DownloadsDir(),
		filepath.Join(core.LocalDataDir(), "relative-one"),
		filepath.Clean(abs),
		filepath.Join(core.LocalDataDir(), "relative-two"),
	}
	if !reflect.DeepEqual(opts.AllowedLocalPaths, want) {
		t.Fatalf("AllowedLocalPaths=%v，期望 %v", opts.AllowedLocalPaths, want)
	}
}

func TestAllowedLocalPathsChangeDetection(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())

	base := coreEngineOptions(core.BrowserConfig{}).AllowedLocalPaths
	same := coreEngineOptions(core.BrowserConfig{}).AllowedLocalPaths
	if !equalStringSlices(base, same) {
		t.Fatalf("相同配置应判定为相等：%v / %v", base, same)
	}

	changed := coreEngineOptions(core.BrowserConfig{AllowedLocalPaths: []string{"extra"}}).AllowedLocalPaths
	if equalStringSlices(base, changed) {
		t.Fatalf("追加路径后应检测到变化：%v / %v", base, changed)
	}

	oneTwo := coreEngineOptions(core.BrowserConfig{AllowedLocalPaths: []string{"one", "two"}}).AllowedLocalPaths
	twoOne := coreEngineOptions(core.BrowserConfig{AllowedLocalPaths: []string{"two", "one"}}).AllowedLocalPaths
	if equalStringSlices(oneTwo, twoOne) {
		t.Fatalf("路径顺序变化应检测为不等：%v / %v", oneTwo, twoOne)
	}
}

func TestManagerStatusAllowedLocalPathsIsCopy(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.BrowserConfig{AllowedLocalPaths: []string{"first", "second"}}

	st := (&Manager{}).Status(cfg)
	if !reflect.DeepEqual(st.AllowedLocalPaths, []string{"first", "second"}) {
		t.Fatalf("Status.AllowedLocalPaths=%v", st.AllowedLocalPaths)
	}
	st.AllowedLocalPaths[0] = "mutated"
	if cfg.AllowedLocalPaths[0] != "first" {
		t.Fatalf("Status 与配置共享底层数组：cfg=%v", cfg.AllowedLocalPaths)
	}

	// 长度为 0 但容量非 0 时，Normalize 不会替换底层数组；Status 仍须复制。
	backing := make([]string, 1)
	emptyCfg := core.BrowserConfig{AllowedLocalPaths: backing[:0]}
	emptyStatus := (&Manager{}).Status(emptyCfg)
	emptyStatus.AllowedLocalPaths = append(emptyStatus.AllowedLocalPaths, "mutated")
	if backing[0] != "" {
		t.Fatalf("Status 空切片与配置共享底层数组：backing=%v", backing)
	}
}
