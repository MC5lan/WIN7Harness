package pluginwasm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupManifestNewAndOverwriteSequence(t *testing.T) {
	dir := t.TempDir()
	work := t.TempDir()
	budget := &hostBudget{limit: 100, backupLimit: 1 << 20}
	path := filepath.Join(work, "note.txt")

	if err := backupBeforeWrite(dir, path, budget); err != nil {
		t.Fatalf("new file manifest: %v", err)
	}
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := backupBeforeWrite(dir, path, budget); err != nil {
		t.Fatalf("overwrite 1: %v", err)
	}
	if err := os.WriteFile(path, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := backupBeforeWrite(dir, path, budget); err != nil {
		t.Fatalf("overwrite 2: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("manifest lines=%d: %s", len(lines), raw)
	}
	wantKinds := []string{"new", "overwrite", "overwrite"}
	wantContent := []string{"", "v1", "v2"}
	var names []string
	for i, line := range lines {
		parts := strings.Split(line, "\t")
		if len(parts) != 5 {
			t.Fatalf("line %d fields=%d: %q", i, len(parts), line)
		}
		if parts[1] != wantKinds[i] || parts[2] != path {
			t.Fatalf("line %d = %q", i, line)
		}
		if parts[1] == "new" {
			continue
		}
		names = append(names, parts[4])
		if got, _ := os.ReadFile(filepath.Join(dir, parts[4])); string(got) != wantContent[i] {
			t.Fatalf("backup %d content=%q want=%q", i, got, wantContent[i])
		}
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Fatalf("backup names should be unique per write: %v", names)
	}
}
