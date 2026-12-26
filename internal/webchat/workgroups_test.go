//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func TestWorkGroupRoundTrip(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	f := workGroupFile{Groups: []workGroup{{Name: "win7", WorkDir: dir}}, Current: "win7"}
	if err := saveWorkGroups(f); err != nil {
		t.Fatal(err)
	}
	got := loadWorkGroups()
	if len(got.Groups) != 1 || got.Current != "win7" {
		t.Fatalf("round trip failed: %+v", got)
	}
	if g := got.find("WIN7"); g == nil || g.WorkDir != dir {
		t.Fatalf("case-insensitive find failed: %+v", got.Groups)
	}
}

func TestSessionGroupSwitchesWorkDir(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	dir1 := t.TempDir()
	cfg.WorkDir = dir1
	b := &Backend{cfg: cfg, workDir: dir1, store: &sessionStore{dir: t.TempDir()}}
	rec := &sessionRecord{ID: "s1", Title: "t"}
	if err := b.store.save(rec); err != nil {
		t.Fatal(err)
	}
	b.session = rec
	dir2 := t.TempDir()
	if _, err := b.workGroupAdd("p2", dir2); err != nil {
		t.Fatal(err)
	}
	st, err := b.sessionGroup("s1", "p2")
	if err != nil {
		t.Fatal(err)
	}
	if b.workDir != dir2 || cfg.WorkDir != dir2 || st["workdir"] != dir2 {
		t.Fatalf("workdir not switched: backend=%s cfg=%s state=%v", b.workDir, cfg.WorkDir, st["workdir"])
	}
	loaded, err := b.store.load("s1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Group != "p2" {
		t.Fatalf("session group not saved: %q", loaded.Group)
	}
}

func TestNormalizeSessionGroup(t *testing.T) {
	if got := normalizeSessionGroup("  项目  一  "); got != "项目 一" {
		t.Fatalf("spaces not normalized: %q", got)
	}
	if got := normalizeSessionGroup(strings.Repeat("a", 50)); len([]rune(got)) != 40 {
		t.Fatalf("group name not capped: %d", len([]rune(got)))
	}
}

func TestContextResolveFile(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(p, []byte("hello context"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &Backend{workDir: dir, store: &sessionStore{dir: t.TempDir()}}
	out, err := b.contextResolve(`[{"kind":"file","ref":"note.txt"}]`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hello context") || !strings.Contains(out, "note.txt") {
		t.Fatalf("file context missing: %q", out)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	raw := `[{"kind":"file","ref":"` + strings.ReplaceAll(outside, `\`, `\\`) + `"}]`
	out, err = b.contextResolve(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "已拒绝") || strings.Contains(out, "secret") {
		t.Fatalf("outside workspace not rejected: %q", out)
	}
}

func TestContextFilesBoundedBFSAndSkipDirs(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("a/b/c/app.js")
	mustWrite("a/b/c/d/too_deep.go")
	mustWrite(".harness/skills/demo.md")
	for _, skip := range []string{".git/config", "node_modules/pkg/index.js", "dist/out.exe", "third_party/lib/a.c", "vendor/mod/v.go"} {
		mustWrite(skip)
	}
	b := &Backend{workDir: dir}
	items := b.contextFiles()
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		seen[it["name"].(string)] = true
	}
	if !seen["a/b/c/app.js"] {
		t.Fatalf("expected 4-level file a/b/c/app.js in results")
	}
	if seen["a/b/c/d/too_deep.go"] {
		t.Fatalf("unexpected 5-level file a/b/c/d/too_deep.go in results")
	}
	if !seen[".harness/skills/demo.md"] {
		t.Fatalf("expected .harness/skills/demo.md in results")
	}
	for _, bad := range []string{".git/config", "node_modules/pkg/index.js", "dist/out.exe", "third_party/lib/a.c", "vendor/mod/v.go"} {
		if seen[bad] {
			t.Fatalf("skipped dir file leaked into results: %s", bad)
		}
	}
	// 上限截断测试：超过 contextFileMaxItems 时必须严格截断。
	bigDir := t.TempDir()
	for i := 0; i < contextFileMaxItems+25; i++ {
		name := filepath.Join(bigDir, "f"+string(rune('a'+(i%26)))+strings.Repeat("x", 0)+"_"+itoaTest(i)+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b2 := &Backend{workDir: bigDir}
	if got := len(b2.contextFiles()); got > contextFileMaxItems {
		t.Fatalf("contextFiles exceeded max items: got=%d max=%d", got, contextFileMaxItems)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestWorkGroupSwitchKeepsSessionGroup(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	cfg := core.DefaultConfig()
	dirA := t.TempDir()
	dirB := t.TempDir()
	cfg.WorkDir = dirA
	b := &Backend{cfg: cfg, workDir: dirA, store: &sessionStore{dir: t.TempDir()}}
	if _, err := b.workGroupAdd("grpA", dirA); err != nil {
		t.Fatal(err)
	}
	if _, err := b.workGroupAdd("grpB", dirB); err != nil {
		t.Fatal(err)
	}
	recA := &sessionRecord{
		ID: "sess-a", Title: "A的任务", Group: "grpA",
		Messages: []llm.Message{{Role: "user", Content: "hello A"}},
	}
	if err := b.store.save(recA); err != nil {
		t.Fatal(err)
	}
	if _, err := b.selectSession("sess-a"); err != nil {
		t.Fatal(err)
	}

	// 切换到 grpB：不得把 sess-a 搬进 grpB，应切到 grpB 目录并创建/打开 grpB 自己的会话。
	st, err := b.workGroupSwitch("grpB")
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] == "sess-a" || b.workDir != dirB {
		t.Fatalf("expected new session in grpB with dirB, got id=%v dir=%s", st["session_id"], b.workDir)
	}
	gotA, err := b.store.load("sess-a")
	if err != nil || gotA.Group != "grpA" {
		t.Fatalf("sess-a should stay in grpA, got %+v err=%v", gotA, err)
	}

	// 切回 grpA：应回到 sess-a，且不额外制造空白会话。
	st, err = b.workGroupSwitch("grpA")
	if err != nil {
		t.Fatal(err)
	}
	if st["session_id"] != "sess-a" || b.workDir != dirA || len(b.store.list()) != 2 {
		t.Fatalf("expected switch back to sess-a in grpA with 2 total sessions, got id=%v dir=%s count=%d", st["session_id"], b.workDir, len(b.store.list()))
	}
}
