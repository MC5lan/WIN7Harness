//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"testing"
	"win7harness/internal/session"

	"win7harness/internal/agent"
)

// 会话切换必须把快照的 currentSnapConv 一起切过去；否则所有会话都落到
// _none，列表/撤销会跨会话串数据。
func TestAttachSessionSetsSnapshotConversation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	t.Setenv("WIN7HARNESS_PORTABLE", "0")

	work := t.TempDir()
	e := agent.New(nil, "test-model", work)
	rec := &sessionRecord{ID: "conv-attach-test", Title: "快照隔离测试"}
	b := &Backend{}
	b.attachSession(e, rec)
	defer session.SetCurrentConv("")

	p := filepath.Join(work, "a.txt")
	if err := os.WriteFile(p, []byte("hello snapshot"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := session.SnapshotFile(p); err != nil {
		t.Fatal(err)
	}
	if cps := session.ListCheckpointsConv(10, rec.ID); len(cps) == 0 {
		t.Fatal("快照没有归到当前会话；SetCurrentConv 可能未接线")
	}
	if cps := session.ListCheckpointsConv(10, "another-conv"); len(cps) != 0 {
		t.Fatalf("快照串到了另一个会话：%d 条", len(cps))
	}
}
