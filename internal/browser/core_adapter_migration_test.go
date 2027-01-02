package browser

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
	"win7harness/internal/core"
)

// migrationFakeTransport 只用于确认适配层 Context 生命周期，不启动浏览器。
type migrationFakeTransport struct{}

func (migrationFakeTransport) Targets(context.Context) ([]page.Target, error) { return nil, nil }
func (migrationFakeTransport) Dial(context.Context, string) (page.Conn, error) {
	return nil, errors.New("unused")
}
func (migrationFakeTransport) NewTarget(context.Context, string) (page.Target, error) {
	return page.Target{}, errors.New("unused")
}
func (migrationFakeTransport) CloseTarget(context.Context, string) error { return nil }

type migrationFakeConn struct{}

func (*migrationFakeConn) Call(context.Context, string, interface{}, interface{}) error { return nil }
func (*migrationFakeConn) Eval(context.Context, string, interface{}) error              { return nil }
func (*migrationFakeConn) OnEvent(func(string, json.RawMessage))                        {}
func (*migrationFakeConn) Close() error                                                 { return nil }
func (*migrationFakeConn) Alive() bool                                                  { return true }

type migrationContextTransport struct {
	next int
}

func (t *migrationContextTransport) Targets(context.Context) ([]page.Target, error) {
	return nil, nil
}
func (t *migrationContextTransport) Dial(context.Context, string) (page.Conn, error) {
	return &migrationFakeConn{}, nil
}
func (t *migrationContextTransport) NewTarget(context.Context, string) (page.Target, error) {
	return page.Target{}, errors.New("unused")
}
func (t *migrationContextTransport) CloseTarget(context.Context, string) error { return nil }
func (t *migrationContextTransport) CreateBrowserContext(context.Context) (string, error) {
	return "ctx-iso", nil
}
func (t *migrationContextTransport) BrowserContexts(context.Context) ([]string, error) {
	return []string{"ctx-iso"}, nil
}
func (t *migrationContextTransport) DisposeBrowserContext(context.Context, string) error { return nil }
func (t *migrationContextTransport) NewTargetIn(_ context.Context, rawURL, contextID string) (page.Target, error) {
	t.next++
	return page.Target{
		ID:    fmt.Sprintf("t%d", t.next),
		Type:  "page",
		Title: "fake",
		URL:   rawURL,
		WSUrl: fmt.Sprintf("ws://t%d", t.next),
	}, nil
}

// SPEC-039 AC-3：Context.Close 幂等；关闭后的 Context 不再接受新页面。
func TestCorePagesContextCloseIdempotent(t *testing.T) {
	eng := page.NewEngine(pwcore.EngineOptions{Name: "fake", Capabilities: pwcore.CapabilitiesM2}, migrationFakeTransport{})
	cc := newCorePagesContext(nil, eng, core.BrowserConfig{})
	if got := cc.Options(); !reflect.DeepEqual(got, (pwcore.ContextOptions{})) {
		t.Fatalf("Options()=%+v，期望零值", got)
	}
	if pages := cc.Pages(); len(pages) != 0 {
		t.Fatalf("空引擎 Pages()=%d", len(pages))
	}
	if err := cc.Close(context.Background()); err != nil {
		t.Fatalf("首次 Close: %v", err)
	}
	if err := cc.Close(context.Background()); err != nil {
		t.Fatalf("重复 Close 应幂等，实际 %v", err)
	}
	if _, err := cc.NewPage(context.Background(), pwcore.PageOptions{}); err == nil || !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("关闭后 NewPage 应返回 detached，实际 %v", err)
	}
}

// SPEC-039：corePagesContext.Pages 不混入隔离 Context 的页面。
func TestCorePagesContextPagesExcludesIsolated(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("386 不提供 Chromium 109；page 包现有 64 位原子字段对齐限制不在本票据范围")
	}
	eng := page.NewEngine(pwcore.EngineOptions{Name: "fake", Capabilities: pwcore.CapabilitiesM2}, &migrationContextTransport{})
	defer eng.Close(context.Background())
	defCtx, err := eng.NewContext(context.Background(), pwcore.ContextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defPage, err := defCtx.NewPage(context.Background(), pwcore.PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	isoCtx, err := eng.NewContext(context.Background(), pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatal(err)
	}
	isoPage, err := isoCtx.NewPage(context.Background(), pwcore.PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cc := newCorePagesContext(nil, eng, core.BrowserConfig{})
	pages := cc.Pages()
	found := map[string]bool{}
	for _, p := range pages {
		found[p.ID()] = true
	}
	if !found[defPage.ID()] || found[isoPage.ID()] {
		t.Fatalf("Pages 应包含默认 Context 页面并排除隔离 Context：def=%s iso=%s got=%v", defPage.ID(), isoPage.ID(), found)
	}
}

// SPEC-039：delegate 被空闲回收后 NewPage 应能重建，而不是永久 detached。
func TestCorePagesContextNewPageRecoversReapedDelegate(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("386 不提供 Chromium 109；page 包现有 64 位原子字段对齐限制不在本票据范围")
	}
	eng := page.NewEngine(pwcore.EngineOptions{Name: "fake", Capabilities: pwcore.CapabilitiesM2}, &migrationContextTransport{})
	defer eng.Close(context.Background())
	cc := newCorePagesContext(nil, eng, core.BrowserConfig{})
	if _, err := cc.NewPage(context.Background(), pwcore.PageOptions{}); err != nil {
		t.Fatalf("首次 NewPage: %v", err)
	}
	cc.mu.Lock()
	delegate := cc.delegate
	cc.mu.Unlock()
	if delegate == nil {
		t.Fatal("delegate 未创建")
	}
	if err := delegate.Close(context.Background()); err != nil {
		t.Fatalf("关闭 delegate: %v", err)
	}
	if _, err := cc.NewPage(context.Background(), pwcore.PageOptions{}); err != nil {
		t.Fatalf("delegate 被回收后 NewPage 应重建：%v", err)
	}
}

// SPEC-039：corePagesContext.Close 只关闭自身 Context，不应销毁整个引擎。
func TestCorePagesContextCloseDoesNotCloseEngine(t *testing.T) {
	eng := page.NewEngine(pwcore.EngineOptions{Name: "fake", Capabilities: pwcore.CapabilitiesM2}, migrationFakeTransport{})
	cc := newCorePagesContext(nil, eng, core.BrowserConfig{})
	if err := cc.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := eng.NewContext(context.Background(), pwcore.ContextOptions{}); err != nil {
		t.Fatalf("Context.Close 不应关闭整个引擎：%v", err)
	}
	_ = eng.Close(context.Background())
}

// SPEC-039：tab 目标解析与回落白名单筛选。
func TestCoreTabTargetSelectionRespectsAllowlist(t *testing.T) {
	targets := []TargetInfo{
		{ID: "bad", Type: "page", URL: "https://evil.example/", WebSocketDebuggerURL: "ws://bad"},
		{ID: "data", Type: "page", URL: "data:text/html,<b>x</b>", WebSocketDebuggerURL: "ws://data"},
		{ID: "ok1", Type: "page", URL: "http://127.0.0.1:8080/a", WebSocketDebuggerURL: "ws://ok1"},
		{ID: "ok2", Type: "page", URL: "http://127.0.0.1:8080/b", WebSocketDebuggerURL: "ws://ok2"},
	}
	cfg := core.BrowserConfig{AllowedHosts: []string{"127.0.0.1"}}
	if got := findTabTarget(targets, "1"); got == nil || got.ID != "bad" {
		t.Fatalf("按序号选择应得到第一项，实际 %+v", got)
	}
	if got := findTabTarget(targets, "ok2"); got == nil || got.ID != "ok2" {
		t.Fatalf("按 id 选择失败：%+v", got)
	}
	fb := firstAllowedFallback(targets, "ok1", cfg)
	if fb == nil || fb.ID != "ok2" {
		t.Fatalf("回落应跳过非白名单目标并选择 ok2，实际 %+v", fb)
	}
	if fb := firstAllowedFallback(targets, "ok2", cfg); fb == nil || fb.ID != "ok1" {
		t.Fatalf("排除 ok2 后应回落 ok1，实际 %+v", fb)
	}
	if err := checkTabURLAllowed("file:///C:/secret.txt", cfg); err == nil {
		t.Fatal("file: 目标不应通过白名单")
	}
	if err := checkTabURLAllowed("about:blank", cfg); err != nil {
		t.Fatalf("about:blank 应允许：%v", err)
	}
}

// SPEC-039 AC-3：浏览器从未启动时 browser_close 也幂等返回 nil。
func TestCoreCloseIdempotentWithoutBrowser(t *testing.T) {
	m := &Manager{}
	for i := 0; i < 2; i++ {
		if err := CoreClose(m, context.Background(), core.BrowserConfig{}); err != nil {
			t.Fatalf("第 %d 次 CoreClose: %v", i+1, err)
		}
	}
}

// SPEC-039 AC-1：禁用时 tabs 保持旧错误文案。
func TestCoreTabsDisabledKeepsLegacyError(t *testing.T) {
	m := &Manager{}
	_, err := CoreTabs(m, context.Background(), core.BrowserConfig{Enabled: false}, "list", "")
	if err == nil || err.Error() != "浏览器自动化尚未启用" {
		t.Fatalf("禁用时错误=%v", err)
	}
}

// SPEC-039 AC-4：迁移后的 list 读路径与旧 ListDownloads 的字段、过滤、排序一致。
func TestCoreListDownloadsMatchesLegacy(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := DownloadsDir()
	if err := os.MkdirAll(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"a-report.csv":       "1234567890",
		"b.bin":              "xyz",
		"partial.crdownload": "half",
		"working.tmp":        "tmp",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldItems, err := (&Manager{}).ListDownloads()
	if err != nil {
		t.Fatalf("旧 ListDownloads: %v", err)
	}
	newItems, err := CoreListDownloads(&Manager{}, context.Background(), core.BrowserConfig{})
	if err != nil {
		t.Fatalf("CoreListDownloads: %v", err)
	}
	if len(oldItems) != 2 || len(newItems) != 2 {
		t.Fatalf("条数不一致：old=%d new=%d（应排除临时文件与目录）", len(oldItems), len(newItems))
	}
	for i := range oldItems {
		if oldItems[i].Name != newItems[i].Name || oldItems[i].Size != newItems[i].Size || !oldItems[i].ModTime.Equal(newItems[i].ModTime) {
			t.Fatalf("第 %d 项不一致：old=%+v new=%+v", i, oldItems[i], newItems[i])
		}
	}
}

type recordedDownloadsPage struct {
	recs []pwcore.DownloadRecord
}

func (p recordedDownloadsPage) Downloads() []pwcore.DownloadRecord {
	return append([]pwcore.DownloadRecord(nil), p.recs...)
}

// SPEC-039：list 以 core.DownloadPage.Downloads() 记录为主数据源，同时保留旧 DownloadsDir
// 顶层文件的兼容扫描，并按路径去重、按旧格式排序。
func TestCoreListDownloadsMergesCoreRecordsAndLegacy(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := DownloadsDir()
	ctxDir := filepath.Join(dir, "contexts", "ctx-1")
	if err := os.MkdirAll(ctxDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dir, "legacy.csv")
	recordedPath := filepath.Join(ctxDir, "report.bin")
	if err := os.WriteFile(legacyPath, []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recordedPath, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingPath := filepath.Join(ctxDir, "gone.bin")
	records := []pwcore.DownloadRecord{
		{ID: "dl-1", FileName: "report.bin", Path: recordedPath, Size: 10, CompletedAt: time.Unix(100, 0)},
		// 记录与旧目录扫描命中同一路径时必须去重。
		{ID: "dl-2", FileName: "legacy.csv", Path: legacyPath, Size: 6, CompletedAt: time.Unix(101, 0)},
		// 文件已被删除的过期记录不应出现在列表里。
		{ID: "dl-3", FileName: "gone.bin", Path: missingPath, Size: 3, CompletedAt: time.Unix(102, 0)},
	}
	items, err := downloadItemsFromPages(dir, []downloadRecordSource{recordedDownloadsPage{recs: records}})
	if err != nil {
		t.Fatalf("downloadItemsFromPages: %v", err)
	}
	if len(items) != 2 || items[0].Name != "legacy.csv" || items[1].Name != "report.bin" {
		t.Fatalf("聚合结果异常：%+v", items)
	}
	for i, path := range []string{legacyPath, recordedPath} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if items[i].Size != info.Size() || !items[i].ModTime.Equal(info.ModTime()) {
			t.Fatalf("第 %d 项元数据与磁盘不一致：item=%+v stat=(%d,%v)", i, items[i], info.Size(), info.ModTime())
		}
	}
	// 无 core 记录/页面时与旧 ListDownloads 完全一致（旧测试兼容）。
	legacyItems, err := (&Manager{}).ListDownloads()
	if err != nil {
		t.Fatal(err)
	}
	mergedLegacy, err := downloadItemsFromPages(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(legacyItems, mergedLegacy) {
		t.Fatalf("无 core 记录时与旧 ListDownloads 不一致：old=%+v new=%+v", legacyItems, mergedLegacy)
	}
	for _, it := range mergedLegacy {
		if strings.HasSuffix(it.Name, ".tmp") {
			t.Fatalf("不应列出临时文件：%+v", it)
		}
	}
}

// SPEC-039 AC-4：CSV 列名兜底、行裁剪补齐、UTF-8 BOM 与 append 续写格式不变。
func TestWriteSnapshotTablesCSVMatchesLegacyFormat(t *testing.T) {
	snap := &PageSnapshot{Tables: []TableData{
		{Headers: []string{"A", "", ""}, Rows: [][]string{{"1", "x"}}},
		{Headers: []string{" 编号 ", "标题 ", "状态 ", "负责人 "}, Rows: [][]string{
			{" BUG-1 ", "登录页错位", "已修复", "张三"},
			{" BUG-2 ", "导出乱码", "处理中", "李四", "extra"},
		}},
	}}
	out := filepath.Join(t.TempDir(), "nested", "table.csv")
	rows, headers, err := writeSnapshotTablesCSV(snap, out, 0, false)
	if err != nil {
		t.Fatalf("首次导出: %v", err)
	}
	if rows != 2 {
		t.Fatalf("rows=%d，期望 2", rows)
	}
	wantHeaders := []string{"编号", "标题", "状态", "负责人", "列5"}
	if !reflect.DeepEqual(headers, wantHeaders) {
		t.Fatalf("headers=%v，期望 %v", headers, wantHeaders)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 3 || !bytes.Equal(raw[:3], []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("缺少 UTF-8 BOM：%x", raw[:minIntTest(len(raw), 3)])
	}
	records := readCSVRecords(t, raw[3:])
	if len(records) != 3 {
		t.Fatalf("CSV 记录数=%d，期望表头+2行", len(records))
	}
	if records[0][4] != "列5" || records[2][4] != "extra" {
		t.Fatalf("列兜底/补齐异常：%v", records)
	}

	appendRows, appendHeaders, err := writeSnapshotTablesCSV(snap, out, 1, true)
	if err != nil {
		t.Fatalf("append 导出: %v", err)
	}
	if appendRows != 1 || !reflect.DeepEqual(appendHeaders, []string{"A", "列2", "列3"}) {
		t.Fatalf("append rows=%d headers=%v", appendRows, appendHeaders)
	}
	raw, err = os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte{0xEF, 0xBB, 0xBF}) != 1 {
		t.Fatalf("append 不应重复写 BOM")
	}
	records = readCSVRecords(t, raw[3:])
	if len(records) != 4 {
		t.Fatalf("append 后记录数=%d，期望表头+3行", len(records))
	}
	if _, _, err := writeSnapshotTablesCSV(snap, out, 99, false); err == nil {
		t.Fatal("表格序号越界应报错")
	}
	if _, _, err := writeSnapshotTablesCSV(&PageSnapshot{}, out, 0, false); err == nil {
		t.Fatal("无表格应报错")
	}
}

func readCSVRecords(t *testing.T, raw []byte) [][]string {
	t.Helper()
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("CSV 解析失败：%v\n%s", err, string(raw))
	}
	return records
}

func minIntTest(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestManagerTransportCheckURLRejectsFileAndData(t *testing.T) {
	tr := &managerTransport{
		mgr: &Manager{
			cfg: core.BrowserConfig{AllowedHosts: []string{"127.0.0.1", "*.corp.local"}},
		},
	}
	for _, okURL := range []string{"", "about:blank", "ABOUT:BLANK", "http://127.0.0.1:8080/a", "https://oa.corp.local/app"} {
		if err := tr.CheckURL(okURL); err != nil {
			t.Fatalf("期望允许 %q，实际拒绝：%v", okURL, err)
		}
	}
	for _, badURL := range []string{
		"file:///C:/Windows/win.ini",
		"file://attacker/share/secret.txt",
		"data:text/html,<script>alert(1)</script>",
		"about:settings",
		"javascript:alert(1)",
		"https://evil.example/phish",
	} {
		if err := tr.CheckURL(badURL); err == nil {
			t.Fatalf("期望拒绝 %q，但被放行", badURL)
		}
	}
}
