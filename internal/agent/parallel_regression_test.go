package agent

import (
	"os"
	"path/filepath"
	"testing"
	"win7harness/internal/session"
)

func TestMergePreservesUserAddDeleteAndConflictCopies(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	root, worker := t.TempDir(), t.TempDir()
	write := func(d, n, v string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(n string) string {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(root, n))
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	write(root, "deleted", "base")
	before := snapshot(root)
	if err := os.Remove(filepath.Join(root, "deleted")); err != nil {
		t.Fatal(err)
	}
	write(root, "new", "user")
	write(root, "new.conflict-job", "previous")
	write(worker, "new", "worker")
	write(worker, "deleted", "worker")
	r := mergeWritesFor("A", root, []*isolatedRun{{Desc: "job", Dir: worker, Changed: []string{"deleted", "new"}}}, before)
	if len(r.Conflicts) != 2 || len(r.Merged) != 0 {
		t.Fatal(r)
	}
	if _, e := os.Stat(filepath.Join(root, "deleted")); !os.IsNotExist(e) {
		t.Fatal("recreated user-deleted file")
	}
	if read("new") != "user" || read("new.conflict-job") != "previous" || read("new.conflict-job.1") != "worker" || read("deleted.conflict-job") != "worker" {
		t.Fatal("conflict content lost")
	}
}
func TestMergeUndoOwnedByOriginatingSession(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	root, worker := t.TempDir(), t.TempDir()
	session.SetCurrentConv("B")
	defer session.SetCurrentConv("")
	path := filepath.Join(root, "same")
	if e := os.WriteFile(path, []byte("old"), 0600); e != nil {
		t.Fatal(e)
	}
	before := snapshot(root)
	for _, p := range []string{"same", "new"} {
		if e := os.WriteFile(filepath.Join(worker, p), []byte("edit"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	r := mergeWritesFor("A", root, []*isolatedRun{{Dir: worker, Changed: []string{"same", "new"}}}, before)
	if len(r.Merged) != 2 || len(r.Notes) != 0 {
		t.Fatal(r)
	}
	if got := session.ListSnapshots(10); len(got) != 0 {
		t.Fatalf("wrong owner B: %v", got)
	}
	session.SetCurrentConv("A")
	items := session.ListSnapshots(10)
	if len(items) != 2 {
		t.Fatalf("A snapshots: %v", items)
	}
	for _, item := range items {
		if _, e := session.RestoreSnapshotByID(item.ID); e != nil {
			t.Fatal(e)
		}
	}
	v, e := os.ReadFile(path)
	if e != nil || string(v) != "old" {
		t.Fatalf("restore %q %v", v, e)
	}
	if _, e := os.Stat(filepath.Join(root, "new")); !os.IsNotExist(e) {
		t.Fatal("new file not undone")
	}
}
