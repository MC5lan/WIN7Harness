package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/session"
	"win7harness/internal/tools"
)

func TestWasmUndoDirFromArgs(t *testing.T) {
	if got := wasmUndoDirFromArgs([]string{"--wasm-host", "--undo-dir=C:/x/y", "mod.wasm"}); got != "C:/x/y" {
		t.Fatalf("got=%q", got)
	}
	if got := wasmUndoDirFromArgs([]string{"--wasm-host", "--undo-dir", "C:/a", "mod.wasm"}); got != "C:/a" {
		t.Fatalf("got=%q", got)
	}
	if got := wasmUndoDirFromArgs([]string{"--wasm-host", "mod.wasm"}); got != "" {
		t.Fatalf("got=%q", got)
	}
}

func TestReadWasmUndoEntriesOffsetAndLegacy(t *testing.T) {
	dir := t.TempDir()
	line1 := "2026-12-18T00:00:00Z\tnew\tC:/w/a.txt\t0\t-\n"
	line2 := "2026-12-18T00:00:01Z\toverwrite\tC:/w/b.txt\t12\tb.bak\n"
	line3 := "2026-12-18T00:00:02Z\tC:/w/c.txt\t5\tc.bak\n" // 旧 4 列格式
	if err := os.WriteFile(filepath.Join(dir, "manifest.txt"), []byte(line1+line2+line3), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, files := readWasmUndoEntries(dir, int64(len(line1)))
	if len(entries) != 2 || entries[0].kind != "overwrite" || entries[0].path != "C:/w/b.txt" || entries[1].kind != "overwrite" || entries[1].name != "c.bak" {
		t.Fatalf("entries=%+v", entries)
	}
	if len(files) != 2 || files[0] != "b.bak" || files[1] != "c.bak" {
		t.Fatalf("files=%v", files)
	}
}

func TestImportWasmUndoToSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	conv := "conv-mcp-wasm"
	session.SetCurrentConv(conv)
	dir := t.TempDir()
	work := t.TempDir()
	existing := filepath.Join(work, "existing.txt")
	created := filepath.Join(work, "new.txt")
	bakName := "abc-1-existing.txt"
	if err := os.WriteFile(filepath.Join(dir, bakName), []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(created, []byte("created"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := strings.Join([]string{
		fmt.Sprintf("2026-12-18T00:00:00Z\toverwrite\t%s\t6\t%s", existing, bakName),
		fmt.Sprintf("2026-12-18T00:00:00Z\toverwrite\t%s\t6\t%s", existing, bakName), // 同调用内重复路径应忽略
		fmt.Sprintf("2026-12-18T00:00:01Z\tnew\t%s\t0\t-", created),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "manifest.txt"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	importWasmUndo(&tools.Context{SessionID: conv}, dir, 0)

	if _, err := os.Stat(filepath.Join(dir, bakName)); !os.IsNotExist(err) {
		t.Fatalf("backup file should be cleaned after import: %v", err)
	}
	if st, err := os.Stat(filepath.Join(dir, "manifest.txt")); err != nil || st.Size() != 0 {
		t.Fatalf("manifest should be truncated: st=%v err=%v", st, err)
	}
	// 每次成功 UndoLast 消耗一条快照：最新是 new（删除文件），再是 overwrite（恢复 before）。
	res, err := session.UndoLast()
	if err != nil || res.Path != created || res.Existed {
		t.Fatalf("undo new: res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatalf("created file should be removed: %v", err)
	}
	res, err = session.UndoLast()
	if err != nil || res.Path != existing || !res.Existed {
		t.Fatalf("undo overwrite: res=%+v err=%v", res, err)
	}
	if got, _ := os.ReadFile(existing); string(got) != "before" {
		t.Fatalf("existing after undo=%q", got)
	}
	if _, err := session.UndoLast(); err == nil {
		t.Fatal("duplicate path in one call should not create extra snapshot")
	}
}
