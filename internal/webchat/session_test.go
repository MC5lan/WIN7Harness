//go:build windows

package webchat

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestSessionStoreRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261201-120000.000",
		Title: "测试会话",
		Messages: []llm.Message{
			{Role: "user", Content: "你好"},
			{Role: "assistant", Content: "OK"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != rec.ID || list[0].Title != rec.Title {
		t.Fatalf("session list = %+v", list)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "你好" {
		t.Fatalf("loaded messages = %+v", got.Messages)
	}
	if got.Updated.IsZero() {
		t.Fatal("Updated not set")
	}
}

func TestSessionStoreMultimodalRoundTrip(t *testing.T) {
	// 带图消息会写成 content 数组。修复前 json.Unmarshal 到 string 失败，
	// list() 会跳过整条会话，用户看到的就是“会话丢了”。
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261205-173201.014",
		Title: "带图会话",
		Messages: []llm.Message{
			{Role: "user", Content: "这张图是什么", Parts: []llm.Part{llm.ImagePart("data:image/png;base64,AAA")}},
			{Role: "assistant", Content: "是一张图"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	list := store.list()
	if len(list) != 1 || list[0].ID != rec.ID {
		t.Fatalf("带图会话未被列出：%+v", list)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatalf("带图会话读取失败：%v", err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "这张图是什么" || !got.Messages[0].HasImages() {
		t.Fatalf("带图消息未完整还原：%+v", got.Messages)
	}
}

// 思考内容要能随会话落盘并读回：UI 重开会话、/export 都依赖它。
func TestSessionStoreReasoningRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "web-20261216-120000.000",
		Title: "思考往返",
		Messages: []llm.Message{
			{Role: "user", Content: "为什么"},
			{Role: "assistant", Content: "因为", Reasoning: "先分析，再回答"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	got, err := store.load(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Messages[1].Reasoning != "先分析，再回答" {
		t.Fatalf("reasoning 未随会话保存：%+v", got.Messages[1])
	}
	if hist := historyView(got.Messages); len(hist) != 2 || hist[1]["reasoning"] != "先分析，再回答" {
		t.Fatalf("historyView 未恢复 reasoning：%+v", hist)
	}
	if md := sessionMarkdown(got); !strings.Contains(md, "先分析，再回答") {
		t.Fatalf("磁盘导出丢了思考过程：%s", md)
	}
}

// 旧程序遇到新版本会话文件必须拒绝，而不是按旧结构解析后再回写覆盖。
func TestSessionStoreRejectsFutureVersion(t *testing.T) {
	dir := t.TempDir()
	store := &sessionStore{dir: dir}
	future := `{"version":999,"id":"future","title":"未来","messages":[{"role":"user","content":"hi"}]}`
	if err := os.WriteFile(filepath.Join(dir, "future.json"), []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	if list := store.list(); len(list) != 0 {
		t.Fatalf("未来版本会话不应出现在列表：%+v", list)
	}
	if _, err := store.load("future"); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("load 应拒绝未来版本，err=%v", err)
	}
	if err := store.save(&sessionRecord{ID: "future", Version: 999}); err == nil {
		t.Fatal("save 应拒绝未来版本，避免降级覆盖")
	}
}

// 截断历史必须“先落盘、后生效”：保存失败要回滚内存，否则重启后消息复活。
func TestTruncateSessionMessagesRollsBackOnSaveError(t *testing.T) {
	b := &Backend{store: &sessionStore{dir: filepath.Join(t.TempDir(), "missing")}}
	rec := &sessionRecord{ID: "s", Messages: []llm.Message{
		{Role: "user", Content: "a"},
		{Role: "assistant", Content: "b"},
	}}
	if err := b.truncateSessionMessages(rec, 1, "重新生成"); err == nil {
		t.Fatal("保存失败应返回错误")
	}
	if len(rec.Messages) != 2 || rec.Messages[1].Content != "b" {
		t.Fatalf("保存失败后未回滚：%+v", rec.Messages)
	}
}

func TestRegenerateAbortsWhenSessionSaveFails(t *testing.T) {
	dir := t.TempDir()
	rec := &sessionRecord{ID: "regen", Messages: []llm.Message{{Role: "user", Content: "hi"}}}
	eng := agent.New(nil, "m", dir)
	eng.LoadHistory(rec.Messages)
	b := &Backend{
		store: &sessionStore{dir: filepath.Join(dir, "missing")},
		eng:   eng,
		model: "m",
	}
	b.sessionMu.Lock()
	b.session = rec
	b.sessionMu.Unlock()

	if _, err := b.regenerate(); err == nil {
		t.Fatal("保存失败时 regenerate 应返回错误")
	}
	if len(rec.Messages) != 1 {
		t.Fatalf("失败后不应截断历史：%+v", rec.Messages)
	}
}

// 持久化失败的提示要节流：磁盘满时每个保存点都弹 toast 会淹没界面。
func TestReportPersistErrorNotifiesOnce(t *testing.T) {
	var got []map[string]interface{}
	b := &Backend{dispatchFn: func(fn string, v interface{}) {
		if fn == "agentEvent" {
			got = append(got, v.(map[string]interface{}))
		}
	}}
	b.reportPersistError("会话", errors.New("disk full"))
	b.reportPersistError("会话", errors.New("disk full"))
	if len(got) != 1 || got[0]["kind"] != "notice" {
		t.Fatalf("应只提示一次，实际 %+v", got)
	}
}

func TestSessionViewAndSafety(t *testing.T) {
	if got := safeSessionID("../a b"); got != "ab" {
		t.Fatalf("safeSessionID = %q", got)
	}
	if got := sessionTitle("  多个   空格  "); got != "多个 空格" {
		t.Fatalf("sessionTitle = %q", got)
	}
	hist := historyView([]llm.Message{
		{Role: "user", Content: "u"},
		{Role: "tool", Content: "tool-result"},
		{Role: "assistant", Content: "a"},
		{Role: "assistant"},
	})
	if len(hist) != 2 || hist[0]["role"] != "你" || hist[1]["text"] != "a" {
		t.Fatalf("historyView = %+v", hist)
	}
}

func TestHistoryViewRestoresToolCallsAndReasoning(t *testing.T) {
	hist := historyView([]llm.Message{
		{
			Role:      "assistant",
			Reasoning: "先检查",
			ToolCalls: []llm.ToolCall{{
				ID:       "call-1",
				Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call-1", Content: "contents"},
	})
	if len(hist) != 1 || hist[0]["reasoning"] != "先检查" {
		t.Fatalf("historyView = %+v", hist)
	}
	tools, ok := hist[0]["tools"].([]map[string]interface{})
	if !ok || len(tools) != 1 || tools[0]["name"] != "read_file" || tools[0]["detail"] != "contents" {
		t.Fatalf("tools = %+v", hist[0]["tools"])
	}
}

func TestNewSessionReusesEmpty(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}

	emptyA := &sessionRecord{ID: "empty-a", Title: "新会话", Group: "projA"}
	if err := store.save(emptyA); err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: cfg, workDir: dir, store: store, session: emptyA}

	// 1. 当前已是空会话且就在 projA 时，newSession() 复用 empty-a 而不新建文件。
	st, err := b.newSession()
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] != "empty-a" || st["reused"] != true || len(store.list()) != 1 {
		t.Fatalf("expected reuse current empty session in projA, got id=%v reused=%v count=%d", st["session_id"], st["reused"], len(store.list()))
	}

	// 2. 当前在 projA 的空会话，但点了 projB 的 +：在 projB 单独建一个空会话，不挪走 empty-a。
	st, err = b.newSessionInGroup("projB")
	if err != nil {
		t.Fatal(err)
	}
	idB, _ := st["session_id"].(string)
	if idB == "" || idB == "empty-a" || st["reused"] == true || len(store.list()) != 2 {
		t.Fatalf("expected separate new empty session in projB, got id=%v reused=%v count=%d", idB, st["reused"], len(store.list()))
	}
	if gotA, err := store.load("empty-a"); err != nil || gotA.Group != "projA" {
		t.Fatalf("empty-a should remain in projA, got %+v err=%v", gotA, err)
	}

	// 3. 再点一次 projB 的 +：复用 projB 自己的空会话（count 仍为 2）。
	st, err = b.newSessionInGroup("projB")
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] != idB || st["reused"] != true || len(store.list()) != 2 {
		t.Fatalf("expected reuse projB empty session, got id=%v reused=%v count=%d", st["session_id"], st["reused"], len(store.list()))
	}

	// 4. 切换到 projA 的有内容会话后点「新会话」，应按当前分组 projA 复用 empty-a（不是 projB 的 idB）。
	nonEmptyA := &sessionRecord{
		ID: "non-empty-a", Title: "已有提问", Group: "projA",
		Messages: []llm.Message{{Role: "user", Content: "hi"}},
	}
	if err := store.save(nonEmptyA); err != nil {
		t.Fatal(err)
	}
	if _, err := b.selectSession("non-empty-a"); err != nil {
		t.Fatal(err)
	}
	st, err = b.newSession()
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] != "empty-a" || st["reused"] != true || len(store.list()) != 3 {
		t.Fatalf("expected reuse empty-a for projA, got id=%v reused=%v count=%d", st["session_id"], st["reused"], len(store.list()))
	}

	// 5. projA 删除默认空会话、仅剩手工改名的空会话时，不应劫持改名空会话，应新建。
	if _, err := b.selectSession("non-empty-a"); err != nil {
		t.Fatal(err)
	}
	if err := store.delete("empty-a"); err != nil {
		t.Fatal(err)
	}
	renamedEmpty := &sessionRecord{ID: "renamed-empty", Title: "保留标题", Group: "projA"}
	if err := store.save(renamedEmpty); err != nil {
		t.Fatal(err)
	}
	st, err = b.newSession()
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] == "renamed-empty" || st["session_id"] == "non-empty-a" || st["session_id"] == idB || st["reused"] == true || len(store.list()) != 4 {
		t.Fatalf("expected new session in projA instead of hijacking renamed empty, got id=%v reused=%v count=%d", st["session_id"], st["reused"], len(store.list()))
	}
}
