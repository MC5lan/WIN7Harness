package browser

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"win7harness/internal/core"
)

// SPEC-039 AC-4：browser_downloads 的兼容适配读/复制路径保持原字段与语义。
func TestCoreToolsDownloadsCompat(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", root)
	adapter := NewCoreTools(&Manager{})

	if items, err := adapter.ListDownloads(); err != nil || len(items) != 0 {
		t.Fatalf("空目录应返回空列表：items=%v err=%v", items, err)
	}

	dir := DownloadsDir()
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("download-body")
	src := filepath.Join(dir, "spec039.txt")
	if err := os.WriteFile(src, body, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, temp := range []string{"partial.crdownload", "partial.tmp"} {
		if err := os.WriteFile(filepath.Join(dir, temp), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	if err := os.Chtimes(src, wantTime, wantTime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}

	items, err := adapter.ListDownloads()
	if err != nil {
		t.Fatalf("ListDownloads: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("应只列出 1 个已完成文件，实际 %+v", items)
	}
	it := items[0]
	if it.Name != "spec039.txt" || it.Size != int64(len(body)) || !it.ModTime.Equal(info.ModTime()) {
		t.Fatalf("下载元信息异常：%+v，期望 name/size/modtime=%q/%d/%v", it, "spec039.txt", len(body), info.ModTime())
	}
	legacy, err := (&Manager{}).ListDownloads()
	if err != nil || !reflect.DeepEqual(items, legacy) {
		t.Fatalf("新适配路径与旧 Manager 下载列表不一致：new=%+v old=%+v err=%v", items, legacy, err)
	}

	dest := filepath.Join(t.TempDir(), "nested", "copy.txt")
	n, err := adapter.CopyDownloadTo("spec039.txt", dest)
	if err != nil {
		t.Fatalf("CopyDownloadTo: %v", err)
	}
	if n != int64(len(body)) {
		t.Fatalf("复制字节数=%d，期望 %d", n, len(body))
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(body) {
		t.Fatalf("复制内容异常：%q err=%v", string(got), err)
	}
	if _, err := adapter.CopyDownloadTo("..", dest); err == nil {
		t.Fatal("非法下载文件名应报错")
	}
}

// SPEC-039 AC-3：没有运行中的浏览器时 close 不得为了关闭而启动 CoreEngine，
// 且连续关闭保持幂等成功。
func TestCoreToolsCloseWithoutBrowserIsIdempotent(t *testing.T) {
	m := &Manager{}
	adapter := NewCoreTools(m)
	for i := 0; i < 2; i++ {
		if err := adapter.Close(context.Background()); err != nil {
			t.Fatalf("Close #%d: %v", i+1, err)
		}
	}
	m.coreMu.Lock()
	eng := m.coreEngine
	m.coreMu.Unlock()
	if eng != nil {
		t.Fatal("无浏览器时 Close 不应创建 core Engine")
	}
}

// SPEC-039 C-01：标签页白名单校验保持旧 Tabs 语义（about:blank 放行，其余必须命中白名单）。
func TestValidateTabURL(t *testing.T) {
	cfg := core.BrowserConfig{AllowedHosts: []string{"127.0.0.1"}}
	for _, raw := range []string{"", "about:blank", "http://127.0.0.1:8080/form.html"} {
		if err := validateTabURL(raw, cfg); err != nil {
			t.Fatalf("validateTabURL(%q) 应允许：%v", raw, err)
		}
	}
	for _, raw := range []string{"https://example.com/", "file:///C:/Windows/win.ini", "data:text/html,hi"} {
		if err := validateTabURL(raw, cfg); err == nil {
			t.Fatalf("validateTabURL(%q) 应拒绝", raw)
		}
	}
}
