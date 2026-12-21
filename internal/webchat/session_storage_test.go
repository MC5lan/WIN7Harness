//go:build windows

package webchat

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestSessionStoreImageExternalizationAndSummaryList(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rawImage := []byte("fake-png-payload")
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(rawImage)
	rec := &sessionRecord{
		ID:    "img-ext",
		Title: "图片外置",
		Messages: []llm.Message{
			{Role: "user", Content: "看看这张图"},
			{Role: "user", Content: "图二", Parts: []llm.Part{llm.ImagePart(dataURL)}},
			{Role: "assistant", Content: "看到了"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}

	disk, err := os.ReadFile(store.path(rec.ID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(disk), "data:image/") {
		t.Fatal("元数据 JSON 仍内联了 base64 图片")
	}
	if strings.Contains(string(disk), `"messages"`) {
		t.Fatalf("元数据 JSON 不应内联消息：%s", string(disk))
	}
	if !strings.Contains(string(disk), `"message_count":3`) {
		t.Fatalf("元数据 JSON 缺少 message_count：%s", string(disk))
	}
	logData, err := os.ReadFile(store.logPath(rec.ID))
	if err != nil {
		t.Fatalf("缺少消息日志：%v", err)
	}
	if strings.Contains(string(logData), "data:image/") {
		t.Fatal("消息日志仍内联了 base64 图片")
	}
	if !strings.Contains(string(logData), sessionImageRefPrefix) {
		t.Fatalf("消息日志缺少图片引用：%s", string(logData))
	}
	if !strings.HasSuffix(string(logData), "\n") || strings.Count(string(logData), "\n") != 3 {
		t.Fatalf("消息日志应为 3 行 JSONL：%q", string(logData))
	}
	if _, err := os.Stat(store.path(rec.ID) + ".meta"); err != nil {
		t.Fatalf("缺少摘要侧车文件：%v", err)
	}
	assets, err := os.ReadDir(store.assetsDir(rec.ID))
	if err != nil || len(assets) != 1 {
		t.Fatalf("图片资源应只有 1 个（内容寻址）：%v %v", assets, err)
	}

	// 列表只返回摘要，不携带消息正文。
	list := store.list()
	if len(list) != 1 || !list[0].MetaOnly || list[0].MessageCount != 3 || len(list[0].Messages) != 0 {
		t.Fatalf("摘要列表异常：%+v", list)
	}
	if err := store.save(&list[0]); err == nil || !strings.Contains(err.Error(), "摘要") {
		t.Fatalf("摘要记录必须拒绝覆盖保存，err=%v", err)
	}

	// 加载时还原出原始 data URL。
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 3 || len(got.Messages[1].Parts) != 1 {
		t.Fatalf("加载后的消息异常：%+v", got.Messages)
	}
	part := got.Messages[1].Parts[0]
	if part.ImageURL == nil || part.ImageURL.URL != dataURL {
		t.Fatalf("图片 data URL 未原样还原：%+v", part.ImageURL)
	}

	// 再保存一条相同图片的消息：内容寻址去重，不新增资源文件。
	rec2 := &sessionRecord{
		ID:    "img-ext-2",
		Title: "去重",
		Messages: []llm.Message{
			{Role: "user", Content: "同一张", Parts: []llm.Part{llm.ImagePart(dataURL)}},
			{Role: "user", Content: "又一张", Parts: []llm.Part{llm.ImagePart(dataURL)}},
		},
	}
	if err := store.save(rec2); err != nil {
		t.Fatal(err)
	}
	if assets, _ := os.ReadDir(store.assetsDir(rec2.ID)); len(assets) != 1 {
		t.Fatalf("同一会话内相同图片应去重，实际 %d 个文件", len(assets))
	}

	// 删除会话会清理正文、摘要、消息日志与图片资源。
	if err := store.delete(rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.path(rec.ID)); !os.IsNotExist(err) {
		t.Fatal("会话正文未删除")
	}
	if _, err := os.Stat(store.path(rec.ID) + ".meta"); !os.IsNotExist(err) {
		t.Fatal("摘要侧车未删除")
	}
	if _, err := os.Stat(store.logPath(rec.ID)); !os.IsNotExist(err) {
		t.Fatal("消息日志未删除")
	}
	if _, err := os.Stat(store.assetsDir(rec.ID)); !os.IsNotExist(err) {
		t.Fatal("图片资源目录未删除")
	}
}

func TestSessionStoreLegacyRawFileStillLists(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	legacy := &sessionRecord{
		Version:  sessionFileVersion,
		ID:       "legacy-1",
		Title:    "旧会话",
		Messages: []llm.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}},
	}
	data, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path(legacy.ID), data, 0o600); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != legacy.ID || list[0].MessageCount != 2 || !list[0].MetaOnly {
		t.Fatalf("旧格式会话摘要异常：%+v", list)
	}
	if _, err := os.Stat(store.path(legacy.ID) + ".meta"); err != nil {
		t.Fatalf("旧格式会话首次列表后应生成摘要侧车：%v", err)
	}
	got, err := store.load(legacy.ID)
	if err != nil || len(got.Messages) != 2 {
		t.Fatalf("旧格式会话加载失败：%+v err=%v", got, err)
	}
}

func TestSessionStoreMissingImageAssetIsDropped(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("to-be-deleted"))
	rec := &sessionRecord{
		ID:    "img-missing",
		Title: "缺图",
		Messages: []llm.Message{
			{Role: "user", Content: "说了话", Parts: []llm.Part{llm.ImagePart(dataURL)}},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	assets, err := os.ReadDir(store.assetsDir(rec.ID))
	if err != nil || len(assets) != 1 {
		t.Fatalf("assets = %v err=%v", assets, err)
	}
	if err := os.RemoveAll(store.assetsDir(rec.ID)); err != nil {
		t.Fatal(err)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatalf("图片缺失不应导致会话加载失败：%v", err)
	}
	if len(got.Messages) != 1 || got.Messages[0].Content != "说了话" {
		t.Fatalf("正文应保留：%+v", got.Messages)
	}
	if got.Messages[0].HasImages() {
		t.Fatal("缺失资源不应留下空图片段")
	}
}

func TestStateHistoryPaginationAndOlderFetch(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}
	msgs := make([]llm.Message, 0, 200)
	for i := 0; i < 100; i++ {
		msgs = append(msgs, llm.Message{Role: "user", Content: fmt.Sprintf("u%d", i)})
		msgs = append(msgs, llm.Message{Role: "assistant", Content: fmt.Sprintf("a%d", i)})
	}
	rec := &sessionRecord{ID: "page-1", Title: "分页", Messages: msgs}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	other := &sessionRecord{ID: "page-other", Title: "其它", Messages: []llm.Message{
		{Role: "user", Content: "other-q"}, {Role: "assistant", Content: "other-a"},
	}}
	if err := store.save(other); err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: cfg, workDir: dir, store: store, session: rec}

	st := b.state()
	hist, ok := st["history"].([]map[string]interface{})
	if !ok || len(hist) != 120 {
		t.Fatalf("state history len = %d, want 120", len(hist))
	}
	if hist[0]["text"] != "u40" || hist[len(hist)-1]["text"] != "a99" {
		t.Fatalf("state 窗口边界异常：%v .. %v", hist[0]["text"], hist[len(hist)-1]["text"])
	}
	if st["history_start"] != 80 || st["history_has_more"] != true || st["history_user_offset"] != 40 {
		t.Fatalf("分页元信息异常：start=%v more=%v off=%v", st["history_start"], st["history_has_more"], st["history_user_offset"])
	}

	older, err := b.sessionHistory("page-1", 80, 120)
	if err != nil {
		t.Fatal(err)
	}
	olderHist, _ := older["history"].([]map[string]interface{})
	if len(olderHist) != 80 || older["history_start"] != 0 || older["history_has_more"] != false || older["history_user_offset"] != 0 {
		t.Fatalf("更早一页异常：len=%d meta=%+v", len(olderHist), older)
	}
	if olderHist[0]["text"] != "u0" || olderHist[len(olderHist)-1]["text"] != "a39" {
		t.Fatalf("更早一页边界异常：%v .. %v", olderHist[0]["text"], olderHist[len(olderHist)-1]["text"])
	}
	combined := append(olderHist, hist...)
	if len(combined) != 200 || combined[199]["text"] != "a99" {
		t.Fatalf("两页合并后应还原完整历史：len=%d", len(combined))
	}

	// 非当前会话按 ID 从磁盘加载并分页。
	otherPage, err := b.sessionHistory("page-other", 0, 120)
	if err != nil {
		t.Fatal(err)
	}
	otherHist, _ := otherPage["history"].([]map[string]interface{})
	if len(otherHist) != 2 || otherHist[0]["text"] != "other-q" || otherPage["history_has_more"] != false {
		t.Fatalf("其它会话分页异常：%+v", otherPage)
	}
	if _, err := b.sessionHistory("", 0, 120); err == nil {
		t.Fatal("缺少会话 ID 应报错")
	}
}

func TestHistoryPageDoesNotSplitToolCallAndResult(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "q1"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "c1", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a"}`}}}},
		{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "contents"},
		{Role: "assistant", Content: "done"},
	}
	items, start, hasMore, userOffset := historyPage(msgs, 3, 1)
	// end=3 起点落在 tool 上，必须回退到 assistant(tool_calls)。
	if start != 1 || !hasMore || userOffset != 1 || len(items) != 1 {
		t.Fatalf("分页边界异常：start=%d more=%v off=%d items=%+v", start, hasMore, userOffset, items)
	}
	tools, ok := items[0]["tools"].([]map[string]interface{})
	if !ok || len(tools) != 1 || tools[0]["detail"] != "contents" {
		t.Fatalf("tool 结果未随 assistant 保留：%+v", items[0])
	}
}

func TestRestoreAllArchivedPreservesMessages(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	rec := &sessionRecord{
		ID: "restore-full", Title: "Archived", Archived: true,
		Messages: []llm.Message{{Role: "user", Content: "保留我"}, {Role: "assistant", Content: "OK"}},
	}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.restoreAllArchived(); err != nil {
		t.Fatal(err)
	}
	loaded, err := b.store.load("restore-full")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Archived || len(loaded.Messages) != 2 || loaded.Messages[0].Content != "保留我" {
		t.Fatalf("恢复归档后消息丢失或被改写：%+v", loaded)
	}
}

func TestArchiveAndDeleteSwitchKeepsNextMessages(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = filepath.Join(dir, "work")
	_ = os.MkdirAll(cfg.WorkDir, 0o755)
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir, store: newSessionStore()}
	first := &sessionRecord{ID: "cur-1", Title: "First", Messages: []llm.Message{{Role: "user", Content: "one"}}}
	second := &sessionRecord{ID: "cur-2", Title: "Second", Messages: []llm.Message{{Role: "user", Content: "two"}}}
	if err := b.store.save(first); err != nil {
		t.Fatal(err)
	}
	if err := b.store.save(second); err != nil {
		t.Fatal(err)
	}
	b.session = first
	if _, err := b.archiveSession("cur-1", true); err != nil {
		t.Fatal(err)
	}
	if b.activeSession() == nil || b.activeSession().ID != "cur-2" || len(b.activeSession().Messages) != 1 || b.activeSession().Messages[0].Content != "two" {
		t.Fatalf("归档切换后下一会话消息丢失：%+v", b.activeSession())
	}
	// 删除当前会话后切回剩余会话，同样必须带完整消息。
	if _, err := b.deleteSession("cur-2"); err != nil {
		t.Fatal(err)
	}
	if b.activeSession() == nil {
		t.Fatal("删除当前会话后应有回退会话")
	}
}

func TestOnSessionRunDoneSkipsDuplicateSaveAfterEndEvent(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{ID: "dedupe-save", Title: "去重保存", Messages: []llm.Message{{Role: "user", Content: "disk"}}}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	eng := agent.New(nil, "m", dir)
	eng.LoadHistory([]llm.Message{{Role: "user", Content: "memory"}})
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	b := &Backend{cfg: cfg, workDir: dir, store: store, session: rec, eng: eng, model: "m"}
	b.putRuntime(rt)

	// error/budget 已即时落盘时，OnRunDone 不应再写一遍。
	rt.markEndSaved()
	b.onSessionRunDone(rec.ID)
	loaded, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 1 || loaded.Messages[0].Content != "disk" {
		t.Fatalf("endSaved 后仍重复保存了：%+v", loaded.Messages)
	}
	// 标记被消费后，下一次正常结束必须落盘。
	b.onSessionRunDone(rec.ID)
	loaded, err = store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Messages) != 1 || loaded.Messages[0].Content != "memory" {
		t.Fatalf("正常 OnRunDone 未保存最新历史：%+v", loaded.Messages)
	}
}

func TestWorkGroupRemovePreservesSessionMessages(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{cfg: cfg, workDir: dir, store: newSessionStore()}
	f := loadWorkGroups()
	f.Groups = append(f.Groups, workGroup{Name: "grp-remove", WorkDir: dir})
	f.Current = "grp-remove"
	if err := saveWorkGroups(f); err != nil {
		t.Fatal(err)
	}
	rec := &sessionRecord{
		ID: "wg-msg", Title: "分组会话", Group: "grp-remove",
		Messages: []llm.Message{{Role: "user", Content: "别清空我"}, {Role: "assistant", Content: "好"}},
	}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.workGroupRemove("grp-remove"); err != nil {
		t.Fatal(err)
	}
	loaded, err := b.store.load("wg-msg")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Group != "" || len(loaded.Messages) != 2 || loaded.Messages[0].Content != "别清空我" {
		t.Fatalf("移除分组后会话消息丢失或归属未清：%+v", loaded)
	}
}

func readLogLinesForTest(t *testing.T, store *sessionStore, id string) []string {
	t.Helper()
	data, err := os.ReadFile(store.logPath(id))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func TestSessionStoreAppendOnlyAndMetadataOnlySave(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID: "append-1", Title: "追加",
		Messages: []llm.Message{
			{Role: "user", Content: "u1"},
			{Role: "assistant", Content: "a1"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	lines0 := readLogLinesForTest(t, store, rec.ID)
	if len(lines0) != 2 {
		t.Fatalf("初始日志行数 = %d", len(lines0))
	}
	logInfo0, err := os.Stat(store.logPath(rec.ID))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)

	// 只改元数据（重命名/归档/统计）时不得触碰消息日志。
	rec.Title = "改过名"
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	logInfo1, err := os.Stat(store.logPath(rec.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !logInfo1.ModTime().Equal(logInfo0.ModTime()) || logInfo1.Size() != logInfo0.Size() {
		t.Fatalf("元数据保存不应重写消息日志：mtime %v -> %v size %d -> %d",
			logInfo0.ModTime(), logInfo1.ModTime(), logInfo0.Size(), logInfo1.Size())
	}
	loaded, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Title != "改过名" || len(loaded.Messages) != 2 || loaded.Messages[1].Content != "a1" {
		t.Fatalf("元数据保存后加载异常：%+v", loaded)
	}

	// 追加新消息只写增量行，前两行字节保持不变。
	rec.Messages = append(rec.Messages, llm.Message{Role: "assistant", Content: "a2"})
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	lines1 := readLogLinesForTest(t, store, rec.ID)
	if len(lines1) != 3 {
		t.Fatalf("追加后日志行数 = %d", len(lines1))
	}
	if lines1[0] != lines0[0] || lines1[1] != lines0[1] {
		t.Fatalf("追加保存改动了历史行：\nold=%q\nnew=%q", lines0, lines1)
	}
	logInfo2, _ := os.Stat(store.logPath(rec.ID))
	if logInfo2.Size() <= logInfo1.Size() {
		t.Fatalf("日志未增长：%d -> %d", logInfo1.Size(), logInfo2.Size())
	}
	loaded, err = store.load(rec.ID)
	if err != nil || len(loaded.Messages) != 3 || loaded.Messages[2].Content != "a2" {
		t.Fatalf("追加后加载异常：%+v err=%v", loaded, err)
	}
}

func TestSessionStoreTruncateRewritesLogAndGCsAssets(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	urlA := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("image-A"))
	urlB := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("image-B"))
	rec := &sessionRecord{
		ID: "gc-1", Title: "GC",
		Messages: []llm.Message{
			{Role: "user", Content: "hi"},
			{Role: "user", Content: "图A", Parts: []llm.Part{llm.ImagePart(urlA)}},
			{Role: "assistant", Content: "ok"},
			{Role: "user", Content: "图B", Parts: []llm.Part{llm.ImagePart(urlB)}},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(store.assetsDir(rec.ID)); len(ents) != 2 {
		t.Fatalf("初始资源数 = %d，期望 2", len(ents))
	}

	// 截断掉图 B（编辑/重生成场景）：日志应重写为剩余消息，孤儿资源 B 被回收。
	rec.Messages = rec.Messages[:3]
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	lines := readLogLinesForTest(t, store, rec.ID)
	if len(lines) != 3 || strings.Contains(strings.Join(lines, "\n"), "图B") {
		t.Fatalf("截断后日志异常：%q", lines)
	}
	ents, _ := os.ReadDir(store.assetsDir(rec.ID))
	if len(ents) != 1 {
		t.Fatalf("截断后应只保留仍被引用的 1 个资源，实际 %d", len(ents))
	}
	loaded, err := store.load(rec.ID)
	if err != nil || len(loaded.Messages) != 3 || !loaded.Messages[1].HasImages() {
		t.Fatalf("截断后加载异常：%+v err=%v", loaded, err)
	}

	// 继续截断掉图 A：所有资源都应回收，资源目录为空。
	rec.Messages = rec.Messages[:1]
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(store.assetsDir(rec.ID)); len(ents) != 0 {
		t.Fatalf("全部截断后仍残留资源：%v", ents)
	}
}

func TestSessionStoreLegacyInlineMigratesToJSONL(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("legacy-png"))
	legacy := &sessionRecord{
		Version: sessionFileVersion, ID: "legacy-migrate", Title: "旧格式",
		Messages: []llm.Message{
			{Role: "user", Content: "看图", Parts: []llm.Part{llm.ImagePart(dataURL)}},
			{Role: "assistant", Content: "好"},
		},
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path(legacy.ID), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// 旧文件没有 JSONL 日志；加载仍可用。
	loaded, err := store.load(legacy.ID)
	if err != nil || len(loaded.Messages) != 2 || !loaded.Messages[0].HasImages() {
		t.Fatalf("旧内联会话加载失败：%+v err=%v", loaded, err)
	}
	if got := loaded.Messages[0].Parts[0].ImageURL.URL; got != dataURL {
		t.Fatalf("旧内联图片未还原：%q", got)
	}
	// 保存（即使只改元数据）也要迁移为元数据 JSON + JSONL + 外置资源。
	loaded.Title = "已迁移"
	if err := store.save(loaded); err != nil {
		t.Fatal(err)
	}
	metaData, _ := os.ReadFile(store.path(legacy.ID))
	if strings.Contains(string(metaData), "data:image/") || strings.Contains(string(metaData), `"messages"`) {
		t.Fatalf("迁移后元数据仍内联消息：%s", string(metaData))
	}
	logData, err := os.ReadFile(store.logPath(legacy.ID))
	if err != nil || strings.Contains(string(logData), "data:image/") || !strings.Contains(string(logData), sessionImageRefPrefix) {
		t.Fatalf("迁移后 JSONL 异常：%q err=%v", string(logData), err)
	}
	ents, _ := os.ReadDir(store.assetsDir(legacy.ID))
	if len(ents) != 1 {
		t.Fatalf("迁移后资源数 = %d", len(ents))
	}
	// 新 store（无内存状态）重新加载仍拿到原始 data URL。
	fresh := &sessionStore{dir: store.dir}
	reloaded, err := fresh.load(legacy.ID)
	if err != nil || len(reloaded.Messages) != 2 || reloaded.Messages[0].Parts[0].ImageURL.URL != dataURL {
		t.Fatalf("迁移后新实例加载失败：%+v err=%v", reloaded, err)
	}
}

func TestSessionStoreHydratesPreviousInlineRefLayout(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("prev-layout-png"))
	base := &sessionRecord{
		ID: "prev-layout", Title: "上一版布局",
		Messages: []llm.Message{
			{Role: "user", Content: "图", Parts: []llm.Part{llm.ImagePart(dataURL)}},
			{Role: "assistant", Content: "ok"},
		},
	}
	if err := store.save(base); err != nil {
		t.Fatal(err)
	}
	// 模拟上一版本：元数据 JSON 内联引用（w7h-img:），没有 .jsonl，资源文件已在。
	refMsg := []llm.Message{
		{Role: "user", Content: "图", Parts: []llm.Part{llm.ImagePart(dataURL)}},
		{Role: "assistant", Content: "ok"},
	}
	legacy := &sessionRecord{
		Version: sessionFileVersion, ID: "prev-layout", Title: "上一版布局",
		Messages: refMsg,
	}
	// 用 store 生成引用形式的消息，再改写成内联 JSON 状态。
	diskMsgs, _ := store.prepareMessagesForDisk("prev-layout", refMsg)
	legacy.Messages = diskMsgs
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(store.path(legacy.ID), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.logPath(legacy.ID)); err != nil {
		t.Fatal(err)
	}
	fresh := &sessionStore{dir: store.dir}
	loaded, err := fresh.load(legacy.ID)
	if err != nil || len(loaded.Messages) != 2 || !loaded.Messages[0].HasImages() {
		t.Fatalf("上一版内联引用布局加载失败：%+v err=%v", loaded, err)
	}
	if got := loaded.Messages[0].Parts[0].ImageURL.URL; got != dataURL {
		t.Fatalf("上一版引用未还原为 data URL：%q", got)
	}
}

func TestSessionStorePartialLogLineRecovery(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID: "torn-log", Title: "半截日志",
		Messages: []llm.Message{{Role: "user", Content: "u1"}, {Role: "assistant", Content: "a1"}},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(store.logPath(rec.ID), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"role":"user","content":"半截`)
	_ = f.Close()

	// 新实例加载应跳过损坏尾行并保留前两条。
	fresh := &sessionStore{dir: store.dir}
	loaded, err := fresh.load(rec.ID)
	if err != nil || len(loaded.Messages) != 2 || loaded.Messages[1].Content != "a1" {
		t.Fatalf("半截日志恢复失败：%+v err=%v", loaded, err)
	}
	// 损坏标记触发下次保存整份重写，追加后再从新实例读取应完整且干净。
	loaded.Messages = append(loaded.Messages, llm.Message{Role: "assistant", Content: "a2"})
	if err := fresh.save(loaded); err != nil {
		t.Fatal(err)
	}
	logData, _ := os.ReadFile(fresh.logPath(rec.ID))
	if strings.Contains(string(logData), "半截") {
		t.Fatalf("损坏尾行未被清理：%q", string(logData))
	}
	lines := readLogLinesForTest(t, fresh, rec.ID)
	if len(lines) != 3 {
		t.Fatalf("修复后日志行数 = %d", len(lines))
	}
	again, err := (&sessionStore{dir: fresh.dir}).load(rec.ID)
	if err != nil || len(again.Messages) != 3 || again.Messages[2].Content != "a2" {
		t.Fatalf("修复后重新加载失败：%+v err=%v", again, err)
	}
}

func TestSessionStoreMetaFallbackReadsMessageCountWithoutLog(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID: "fallback-meta", Title: "无侧车",
		Messages: []llm.Message{
			{Role: "user", Content: "u1"}, {Role: "assistant", Content: "a1"}, {Role: "assistant", Content: "a2"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.path(rec.ID) + ".meta"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.logPath(rec.ID)); err != nil {
		t.Fatal(err)
	}
	fresh := &sessionStore{dir: store.dir}
	list := fresh.list()
	if len(list) != 1 || list[0].ID != "fallback-meta" || list[0].MessageCount != 3 || !list[0].MetaOnly {
		t.Fatalf("无侧车摘要回退应直接读 message_count：%+v", list)
	}
	if _, err := os.Stat(fresh.path(rec.ID) + ".meta"); err != nil {
		t.Fatalf("列表回退后应补写侧车：%v", err)
	}
}

func TestSessionStoreEmptySessionCreatesNoLogUntilAppend(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{ID: "empty-log", Title: "新会话"}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.logPath(rec.ID)); !os.IsNotExist(err) {
		t.Fatalf("空会话不应创建消息日志：%v", err)
	}
	loaded, err := store.load(rec.ID)
	if err != nil || len(loaded.Messages) != 0 {
		t.Fatalf("空会话加载异常：%+v err=%v", loaded, err)
	}
	loaded.Messages = append(loaded.Messages, llm.Message{Role: "user", Content: "first"})
	if err := store.save(loaded); err != nil {
		t.Fatal(err)
	}
	if lines := readLogLinesForTest(t, store, rec.ID); len(lines) != 1 {
		t.Fatalf("首次追加后日志行数 = %d", len(lines))
	}
}
