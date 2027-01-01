package session

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 会话索引流式解析：摘要与 SessionLines 窗口语义必须与旧实现一致。

func msg(role, text string, at string, tools ...string) map[string]interface{} {
	m := map[string]interface{}{
		"role": role,
		"text": text,
		"at":   at,
	}
	if len(tools) > 0 {
		tl := make([]map[string]interface{}, 0, len(tools))
		for _, t := range tools {
			tl = append(tl, map[string]interface{}{"name": t})
		}
		m["tools"] = tl
	}
	return m
}

func writeSessionFixture(t *testing.T, dir, id, title, convAt string, msgs []map[string]interface{}) string {
	t.Helper()
	conv := map[string]interface{}{
		"v": 1,
		"conv": map[string]interface{}{
			"id":    id,
			"title": title,
			"at":    convAt,
			"msgs":  msgs,
		},
	}
	data, err := json.Marshal(conv)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSessionIndexListsAndPreviews(t *testing.T) {
	dir := t.TempDir()
	writeSessionFixture(t, dir, "aaaa000000000001", "旧会话", "2026-11-14T10:03:30+08:00", []map[string]interface{}{
		msg("user", "第一条", "2026-11-14T10:00:00+08:00"),
	})
	writeSessionFixture(t, dir, "bbbb000000000002", "新会话\n带换行的标题", "2026-11-17T09:00:00+08:00", []map[string]interface{}{
		msg("user", "问题一", "2026-11-16T09:00:00+08:00"),
		msg("assistant", "回答一", "2026-11-16T09:01:00+08:00"),
		msg("assistant", "最后一行\n第二行", "2026-11-16T09:02:00+08:00"),
	})
	list, err := SessionIndex(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 个会话，实际 %d", len(list))
	}
	// 按 At 倒序 → 新会话在前
	if list[0].ID != "bbbb000000000002" {
		t.Fatalf("排序错误：%+v", list)
	}
	if list[0].Msgs != 3 {
		t.Fatalf("消息数应为 3，实际 %d", list[0].Msgs)
	}
	if list[0].Preview == "" || strings.Contains(list[0].Preview, "\n") {
		t.Fatalf("preview 应为单行，实际 %q", list[0].Preview)
	}
	if !strings.Contains(list[0].Preview, "第二行") {
		t.Fatalf("preview 应取最后一条非空消息，实际 %q", list[0].Preview)
	}
	if list[0].Size <= 0 {
		t.Fatalf("size 应为文件字节数，实际 %d", list[0].Size)
	}
	// 标题换行应原样返回（UI 截断），这里只验证没丢数据
	if list[0].Title == "" {
		t.Fatal("标题不应为空")
	}
}

func TestSessionLinesWindowAndTools(t *testing.T) {
	dir := t.TempDir()
	id := "cccc000000000003"
	writeSessionFixture(t, dir, id, "窗口测试", "2026-11-16T10:03:30+08:00", []map[string]interface{}{
		msg("user", "m0", "2026-11-16T10:00:00+08:00"),
		msg("assistant", "", "2026-11-16T10:00:01+08:00", "read_file", "grep"), // 只有工具 → 工具行
		msg("", "", "2026-11-16T10:00:02+08:00"),                               // 完全空 → 跳过
		msg("user", "m3", "2026-11-16T10:00:03+08:00"),
		msg("assistant", "m4", "2026-11-16T10:00:04+08:00"),
	})
	lines, total, err := SessionLines(dir, id, 0, 60)
	if err != nil {
		t.Fatal(err)
	}
	if total != 5 {
		t.Fatalf("total 应为 5，实际 %d", total)
	}
	// 空消息被跳过：m0, 工具行, m3, m4
	if len(lines) != 4 {
		t.Fatalf("应有 4 行（空消息跳过），实际 %d", len(lines))
	}
	if lines[1].Tool != "read_file,grep" {
		t.Fatalf("工具名提取错误：%q", lines[1].Tool)
	}
	// 窗口：from=2, max=2 → 保留 m3, m4（第 3、4 条）
	lines, total, err = SessionLines(dir, id, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if total != 5 {
		t.Fatalf("from 不影响 total，应为 5，实际 %d", total)
	}
	if len(lines) != 2 || lines[0].Text != "m3" || lines[1].Text != "m4" {
		t.Fatalf("窗口取值错误：%+v", lines)
	}
	// from 超过 total → 空行 + 真实 total
	lines, total, err = SessionLines(dir, id, 99, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 5 || len(lines) != 0 {
		t.Fatalf("from>total 应返回空行+真实 total，实际 total=%d len=%d", total, len(lines))
	}
}

func TestSessionIndexCorruptSkipped(t *testing.T) {
	dir := t.TempDir()
	p := writeSessionFixture(t, dir, "dddd000000000004", "好", "2026-11-16T10:03:30+08:00", []map[string]interface{}{
		msg("user", "你好", "2026-11-16T10:00:00+08:00"),
	})
	_ = p
	if err := os.WriteFile(filepath.Join(dir, "eeee000000000005.json"), []byte("{损坏的"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := SessionIndex(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "dddd000000000004" {
		t.Fatalf("损坏会话应被跳过，实际 %+v", list)
	}
	if _, _, err := SessionLines(dir, "eeee000000000005", 0, 10); err == nil {
		t.Fatal("损坏会话的 SessionLines 应报错")
	}
}

func TestSessionIndexGzipFixture(t *testing.T) {
	dir := t.TempDir()
	id := "ffff000000000006"
	conv := map[string]interface{}{
		"v": 1,
		"conv": map[string]interface{}{
			"id":    id,
			"title": "压缩会话",
			"at":    "2026-11-17T08:00:00+08:00",
			"msgs":  []map[string]interface{}{msg("user", "压缩内容测试", "2026-11-17T08:00:01+08:00")},
		},
	}
	data, _ := json.Marshal(conv)
	f, err := os.Create(filepath.Join(dir, id+".json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	list, err := SessionIndex(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id || list[0].Msgs != 1 {
		t.Fatalf("gzip 会话解析失败：%+v", list)
	}
	lines, total, err := SessionLines(dir, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(lines) != 1 || lines[0].Text != "压缩内容测试" {
		t.Fatalf("gzip SessionLines 错误：total=%d lines=%+v", total, lines)
	}
	// gzip 路径也必须同时关闭 gzip reader 与底层文件句柄；否则 Windows
	// 下后续会话归档/替换会收到 sharing violation。
	gp := filepath.Join(dir, id+".json.gz")
	replacement := gp + ".replacement"
	if err := os.WriteFile(replacement, []byte("replacement"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, gp); err != nil {
		t.Fatalf("gzip 会话读取后文件句柄仍被占用，无法替换：%v", err)
	}
}

func TestSessionIndexListsBakOnlySession(t *testing.T) {
	dir := t.TempDir()
	p := writeSessionFixture(t, dir, "cccc000000000003", "只剩备份", "2026-11-18T09:00:00+08:00", []map[string]interface{}{
		msg("user", "备份里的消息", "2026-11-18T09:00:00+08:00"),
	})
	if err := os.Rename(p, p+".bak"); err != nil {
		t.Fatal(err)
	}
	briefs, err := SessionIndex(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(briefs) != 1 {
		t.Fatalf("只剩 .json.bak 的会话应列出且只列一次，实际 %d 条", len(briefs))
	}
	if briefs[0].ID != "cccc000000000003" || briefs[0].Title != "只剩备份" {
		t.Fatalf("备份会话摘要异常：%+v", briefs[0])
	}
}

func TestSessionIndexDeduplicatesCopies(t *testing.T) {
	dir := t.TempDir()
	p := writeSessionFixture(t, dir, "dddd000000000004", "主文件", "2026-11-19T09:00:00+08:00", []map[string]interface{}{
		msg("user", "主文件消息", "2026-11-19T09:00:00+08:00"),
	})
	if err := os.WriteFile(p+".bak", []byte("backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	briefs, err := SessionIndex(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(briefs) != 1 {
		ents, _ := os.ReadDir(dir)
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf(".json 与 .json.bak 同时存在时应去重，实际 %d 条：%+v files=%v", len(briefs), briefs, names)
	}
}

// 索引缓存只应保留本次预选候选，而不是把整个历史会话库复制到
// .sessions-index.json。否则每次最新会话更新都要 marshal 全量缓存，长会话
// 库连续保存会出现 O(N²) 的写放大。
func TestSessionIndexCacheBoundedToCandidates(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("%016x", i+1)
		writeSessionFixture(t, dir, id, "会话", fmt.Sprintf("2026-11-%02dT10:00:00+08:00", i%28+1), []map[string]interface{}{
			msg("user", fmt.Sprintf("消息 %d", i), "2026-11-16T10:00:00+08:00"),
		})
	}
	// 先用较大窗口建立一个包含整个库的缓存，再缩小到手机端常用的
	// limit=1；缩小后旧实现仍会保留历史条目，后续每次写都要 marshal 它们。
	if _, err := SessionIndex(dir, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := SessionIndex(dir, 1); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(sessionIndexCachePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var cf sessionIndexCacheFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		t.Fatal(err)
	}
	// limit=1 的预选兜底是 4 条；去重后缓存不得超过这 4 条。
	if len(cf.Entries) > 4 {
		t.Fatalf("索引缓存不应保留未入选的历史会话：entries=%d", len(cf.Entries))
	}
}

// 流式扫描结束后必须释放底层文件句柄；Windows 下句柄未关闭会使后续
// 删除/替换会话文件失败。这里在读取后立即替换同一文件作为回归门禁。
func TestSessionLinesReleasesFileHandle(t *testing.T) {
	dir := t.TempDir()
	id := "abcd000000000001"
	p := writeSessionFixture(t, dir, id, "句柄释放", "2026-11-16T10:03:30+08:00", []map[string]interface{}{
		msg("user", "可替换", "2026-11-16T10:00:00+08:00"),
	})
	if _, _, err := SessionLines(dir, id, 0, 10); err != nil {
		t.Fatal(err)
	}
	replacement := p + ".replacement"
	if err := os.WriteFile(replacement, []byte("replacement"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, p); err != nil {
		t.Fatalf("读取后会话文件仍被占用，无法替换：%v", err)
	}
}
