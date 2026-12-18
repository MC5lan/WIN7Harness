package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotBackupAndNewFileUndo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	conv := "conv-wasm"
	SetCurrentConv(conv)
	work := t.TempDir()
	existing := filepath.Join(work, "existing.txt")
	newFile := filepath.Join(work, "created.txt")
	backup := filepath.Join(work, "old.bak")

	if err := os.WriteFile(backup, []byte("old content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("new content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("created"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotBackupFor(conv, existing, backup); err != nil {
		t.Fatalf("SnapshotBackupFor: %v", err)
	}
	if err := SnapshotNewFileFor(conv, newFile); err != nil {
		t.Fatalf("SnapshotNewFileFor: %v", err)
	}

	// 最新一条是新建文件快照：撤销时删除该文件。
	res, err := UndoLast()
	if err != nil {
		t.Fatalf("UndoLast(new): %v", err)
	}
	if res.Path != newFile || res.Existed {
		t.Fatalf("undo new result=%+v", res)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatalf("new file should be removed by undo: %v", err)
	}

	// 再撤销覆盖快照：恢复旧内容。
	res, err = UndoLast()
	if err != nil {
		t.Fatalf("UndoLast(overwrite): %v", err)
	}
	if res.Path != existing || !res.Existed {
		t.Fatalf("undo overwrite result=%+v", res)
	}
	if got, _ := os.ReadFile(existing); string(got) != "old content" {
		t.Fatalf("existing content=%q want old content", got)
	}
	if _, err := UndoLast(); err == nil {
		t.Fatal("no snapshots should remain")
	}
}
