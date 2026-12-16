package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"win7harness/internal/browser"
	"win7harness/internal/core"
)

func restoreDefaultBrowserConfig(t *testing.T) {
	t.Helper()
	prev := core.Get()
	t.Cleanup(func() {
		browser.Default().CloseAll()
		if prev != nil {
			core.PublishConfig(prev)
		} else {
			core.PublishConfig(core.DefaultConfig())
		}
	})
	core.PublishConfig(core.DefaultConfig())
}

// SPEC-039 AC-1：四个迁移工具的名称、参数 schema 与旧实现逐字段一致。
func TestBrowserMigratedToolSchemasUnchanged(t *testing.T) {
	want := map[string]struct {
		props    []string
		required []string
	}{
		"browser_tabs":         {props: []string{"action", "target"}},
		"browser_close":        {props: []string{}},
		"browser_export_table": {props: []string{"path", "table", "append"}, required: []string{"path"}},
		"browser_downloads":    {props: []string{"action", "file", "dest"}},
	}
	for name, w := range want {
		tool, ok := Find(name)
		if !ok {
			t.Fatalf("缺少工具 %s", name)
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal([]byte(tool.Schema), &schema); err != nil {
			t.Fatalf("%s schema 非法 JSON：%v", name, err)
		}
		if schema.Type != "object" {
			t.Fatalf("%s schema.type=%q", name, schema.Type)
		}
		if len(schema.Properties) != len(w.props) {
			t.Fatalf("%s 参数集合变化：%v", name, schema.Properties)
		}
		for _, prop := range w.props {
			if _, ok := schema.Properties[prop]; !ok {
				t.Fatalf("%s 缺少参数 %s", name, prop)
			}
		}
		if !reflect.DeepEqual(schema.Required, w.required) {
			t.Fatalf("%s required=%v，期望 %v", name, schema.Required, w.required)
		}
	}
}

// SPEC-039 AC-3：连续 browser_close 都是幂等成功结果，文案/Title 不变。
func TestBrowserCloseIdempotent(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	restoreDefaultBrowserConfig(t)
	browser.Default().CloseAll()

	for i := 0; i < 2; i++ {
		res, err := runBrowserClose(&Context{}, map[string]interface{}{})
		if err != nil {
			t.Fatalf("第 %d 次 browser_close: %v", i+1, err)
		}
		if res.Output != "已关闭后台自动化浏览器进程（登录态已保留）。" || res.Title != "浏览器已关闭" {
			t.Fatalf("第 %d 次输出变化：%+v", i+1, res)
		}
	}
}

// SPEC-039 AC-4：browser_downloads list 的文件元信息与输出字段不变，临时文件被忽略。
func TestBrowserDownloadsListOutputUnchanged(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	restoreDefaultBrowserConfig(t)
	browser.Default().CloseAll()

	dir := browser.DownloadsDir()
	if err := os.MkdirAll(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"a-report.csv":       "1234567890",
		"b.bin":              "xyz",
		"partial.crdownload": "half",
		"working.tmp":        "tmp",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := &Context{WorkDir: t.TempDir()}
	res, err := runBrowserDownloads(ctx, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("browser_downloads list: %v", err)
	}
	if res.Title != "浏览器下载" {
		t.Fatalf("Title=%q", res.Title)
	}
	if !strings.Contains(res.Output, "受控下载目录："+dir) || !strings.Contains(res.Output, "共 2 个文件：") {
		t.Fatalf("下载输出外壳变化：%s", res.Output)
	}
	for name, body := range files {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprintf("- %s (%s, %s)", name, core.HumanSize(int64(len(body))), info.ModTime().Format("01-02 15:04:05"))
		if strings.HasSuffix(name, ".crdownload") || strings.HasSuffix(name, ".tmp") {
			if strings.Contains(res.Output, line) {
				t.Fatalf("不应列出临时文件 %s：%s", name, res.Output)
			}
			continue
		}
		if !strings.Contains(res.Output, line) {
			t.Fatalf("下载条目字段变化，缺少 %q：\n%s", line, res.Output)
		}
	}

	res, err = runBrowserDownloads(ctx, map[string]interface{}{"action": "copy", "file": "a-report.csv", "dest": "copied.csv"})
	if err != nil {
		t.Fatalf("browser_downloads copy: %v", err)
	}
	if !strings.Contains(res.Output, "已复制 a-report.csv (10 B)") {
		t.Fatalf("copy 输出变化：%s", res.Output)
	}
	data, err := os.ReadFile(filepath.Join(ctx.WorkDir, "copied.csv"))
	if err != nil || string(data) != "1234567890" {
		t.Fatalf("复制文件异常：%q err=%v", string(data), err)
	}
}

// SPEC-039 AC-4：空下载目录输出保持原文。
func TestBrowserDownloadsListEmptyOutputUnchanged(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	restoreDefaultBrowserConfig(t)
	browser.Default().CloseAll()

	res, err := runBrowserDownloads(&Context{WorkDir: t.TempDir()}, map[string]interface{}{"action": "list"})
	if err != nil {
		t.Fatalf("browser_downloads list empty: %v", err)
	}
	want := "受控下载目录暂无文件：" + browser.DownloadsDir()
	if res.Output != want || res.Title != "浏览器下载" {
		t.Fatalf("空目录输出=%q Title=%q，期望 %q", res.Output, res.Title, want)
	}
}
