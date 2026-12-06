//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/skills"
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

func TestToggleSkill(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	t.Setenv("WIN7H_DISABLE_BUILTIN_SKILLS", "")
	t.Setenv("WIN7H_DISABLED_SKILLS", "")

	cfg := core.DefaultConfig()
	b := &Backend{cfg: cfg, workDir: t.TempDir(), store: &sessionStore{dir: t.TempDir()}}
	core.PublishConfig(cfg)
	t.Cleanup(func() { core.PublishConfig(core.DefaultConfig()) })

	ext, err := b.toggleSkill("release-check", false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(skills.Block(b.workDir), "release-check") {
		t.Fatal("disabled skill should be omitted from skills.Block")
	}
	list := ext["skills"].([]map[string]interface{})
	foundDisabled := false
	for _, it := range list {
		if it["name"] == "release-check" && it["enabled"] == false {
			foundDisabled = true
		}
	}
	if !foundDisabled {
		t.Fatal("extensions should list disabled skill with enabled=false")
	}

	ext2, err := b.toggleSkill("release-check", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(skills.Block(b.workDir), "release-check") {
		t.Fatal("re-enabled skill should return to skills.Block")
	}
	list2 := ext2["skills"].([]map[string]interface{})
	foundEnabled := false
	for _, it := range list2 {
		if it["name"] == "release-check" && it["enabled"] == true {
			foundEnabled = true
		}
	}
	if !foundEnabled {
		t.Fatal("extensions should list re-enabled skill with enabled=true")
	}
}
