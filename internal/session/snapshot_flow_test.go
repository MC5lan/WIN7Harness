package session

import (
	"os"
	"path/filepath"
	"testing"

	"win7harness/internal/core"
)

// 写失败时不留快照，避免 /undo 出现“回退了但没区别”的一步。
func TestDiscardLastSnapshot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)

	p := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotFile(p); err != nil {
		t.Fatal(err)
	}
	if n := SnapshotCount(); n != 1 {
		t.Fatalf("快照数应为 1，实际 %d", n)
	}
	DiscardLastSnapshot()
	if n := SnapshotCount(); n != 0 {
		t.Fatalf("丢弃后应为 0，实际 %d", n)
	}
}

// 局部回滚：一次操作写入 3 个文件，第 3 个失败时把前 2 个退回去；
// 且只消耗这 2 个文件自己的快照，不影响其他历史。
func TestRestoreLatestFor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)

	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(a, []byte("a-原始"), 0o644); err != nil {
		t.Fatal(err)
	}
	// b 原本不存在，回滚后应被删除
	if err := SnapshotFile(a); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(a, []byte("a-已改"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotFile(b); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(b, []byte("b-新建"), 0o644); err != nil {
		t.Fatal(err)
	}

	ok, err := RestoreLatestFor(b)
	if err != nil || !ok {
		t.Fatalf("回滚 b 失败: ok=%v err=%v", ok, err)
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatal("b 是本次新建的，回滚后应被删除")
	}

	ok, err = RestoreLatestFor(a)
	if err != nil || !ok {
		t.Fatalf("回滚 a 失败: ok=%v err=%v", ok, err)
	}
	got, _ := os.ReadFile(a)
	if string(got) != "a-原始" {
		t.Fatalf("a 未恢复: %q", got)
	}

	if n := SnapshotCount(); n != 0 {
		t.Fatalf("回滚消耗后快照应为 0，实际 %d", n)
	}
	ok, err = RestoreLatestFor(a)
	if ok || err != nil {
		t.Fatalf("无可用快照时应返回 false, nil；实际 ok=%v err=%v", ok, err)
	}
}

func TestUndoCreatedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)

	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(f, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotFile(f); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := UndoLast()
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(f)
	if string(got) != "v1" || res.Path != f {
		t.Fatalf("回滚失败: %s / %q", res.Path, string(got))
	}

	n := filepath.Join(dir, "b.txt")
	if err := SnapshotFile(n); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(n, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLast(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(n); !os.IsNotExist(err) {
		t.Fatalf("新建文件未被撤销: %v", err)
	}
	if SnapshotCount() != 0 {
		t.Fatalf("快照未清空: %d", SnapshotCount())
	}
}
