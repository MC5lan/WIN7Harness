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
		t.Fatal("会话 JSON 仍内联了 base64 图片")
	}
	if !strings.Contains(string(disk), sessionImageRefPrefix) {
		t.Fatalf("会话 JSON 缺少图片引用：%s", string(disk))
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

	// 删除会话会清理正文、摘要与图片资源。
	if err := store.delete(rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.path(rec.ID)); !os.IsNotExist(err) {
		t.Fatal("会话正文未删除")
	}
	if _, err := os.Stat(store.path(rec.ID) + ".meta"); !os.IsNotExist(err) {
		t.Fatal("摘要侧车未删除")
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
