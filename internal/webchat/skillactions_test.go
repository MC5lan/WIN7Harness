//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyUserSkillBetweenScopes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", home)
	dir := t.TempDir()
	src := filepath.Join(dir, ".harness", "skills", "team-flow.md")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: team-flow\ndescription: 团队流程\n---\n\n步骤一\n"
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &Backend{workDir: dir, store: &sessionStore{dir: t.TempDir()}}
	p, err := b.copySkill("team-flow", "global")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "skills", "team-flow.md")
	if filepath.Clean(p) != filepath.Clean(want) {
		t.Fatalf("unexpected target: %s want %s", p, want)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "步骤一") || !strings.Contains(string(data), "团队流程") {
		t.Fatalf("copied skill has no body: %s", data)
	}
	if _, err := b.copySkill("team-flow", "global"); err == nil {
		t.Fatal("copying twice should not overwrite")
	}
	if _, err := b.copySkill("team-flow", "bogus"); err == nil {
		t.Fatal("invalid scope should fail")
	}
}
