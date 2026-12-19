//go:build windows

package webchat

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestMemoryManagementBackend(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{workDir: t.TempDir()}

	view, err := b.memoryList()
	if err != nil {
		t.Fatal(err)
	}
	if items, ok := view["user"].([]core.MemEntry); !ok || len(items) != 0 {
		t.Fatalf("user list should be an empty slice: %#v", view["user"])
	}
	if items, ok := view["project"].([]core.MemEntry); !ok || len(items) != 0 {
		t.Fatalf("project list should be an empty slice: %#v", view["project"])
	}

	next, err := b.memoryAdd("user", "pref", "用户偏好：回答先给结论")
	if err != nil {
		t.Fatal(err)
	}
	userItems, _ := next["user"].([]core.MemEntry)
	if len(userItems) != 1 || userItems[0].Text != "用户偏好：回答先给结论" || userItems[0].ID == "" {
		t.Fatalf("after add user = %+v", next["user"])
	}
	if _, err := b.memoryAdd("user", "pref", "用户偏好：回答先给结论"); err == nil {
		t.Fatal("duplicate memory should be rejected")
	}

	next, err = b.memoryAdd("project", "build", "构建命令：go build ./...")
	if err != nil {
		t.Fatal(err)
	}
	projectItems, _ := next["project"].([]core.MemEntry)
	if len(projectItems) != 1 || projectItems[0].Text != "构建命令：go build ./..." {
		t.Fatalf("after add project = %+v", next["project"])
	}

	id := userItems[0].ID
	next, err = b.memoryUpdate("user", id, "pref", "用户偏好：中文、先给结论")
	if err != nil {
		t.Fatal(err)
	}
	userItems, _ = next["user"].([]core.MemEntry)
	if len(userItems) != 1 || userItems[0].Text != "用户偏好：中文、先给结论" {
		t.Fatalf("after update user = %+v", next["user"])
	}
	if _, err := b.memoryUpdate("user", id, "pref", "过期更新"); err == nil {
		t.Fatal("stale update id should fail")
	}

	if _, err := b.memoryAdd("user", "note", "api_key=sk-1234567890abcdef1234"); err == nil {
		t.Fatal("secret memory should be rejected")
	}
	if _, err := b.memoryAdd("all", "note", "x"); err == nil {
		t.Fatal("scope=all should be rejected on add")
	}
	if _, err := b.memoryAdd("user", "note", strings.Repeat("长", 401)); err == nil {
		t.Fatal("overlong memory should be rejected")
	}

	newID := userItems[0].ID
	next, err = b.memoryDelete("user", newID)
	if err != nil {
		t.Fatal(err)
	}
	userItems, _ = next["user"].([]core.MemEntry)
	if len(userItems) != 0 {
		t.Fatalf("after delete user = %+v", next["user"])
	}
	if _, err := b.memoryDelete("user", newID); err == nil {
		t.Fatal("deleting stale id should fail")
	}

	if _, err := b.memoryClear("project"); err != nil {
		t.Fatal(err)
	}
	next, err = b.memoryList()
	if err != nil {
		t.Fatal(err)
	}
	projectItems, _ = next["project"].([]core.MemEntry)
	if len(projectItems) != 0 {
		t.Fatalf("after clear project = %+v", next["project"])
	}
}

func TestSlashRememberAndMemoryCommand(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	b := &Backend{workDir: t.TempDir()}

	if res := b.slash("/memory"); !res.Handled || res.Action != "settings:memory" {
		t.Fatalf("/memory should open memory tab: %+v", res)
	}
	res := b.slash("/remember 以后回答用中文、先给结论")
	if !res.Handled || !strings.Contains(res.Text, "已写入用户级长期记忆") {
		t.Fatalf("/remember result = %+v", res)
	}
	entries := core.LoadUserMemory()
	if len(entries) != 1 || entries[0].Text != "以后回答用中文、先给结论" {
		t.Fatalf("user memory = %+v", entries)
	}
	dup := b.slash("/remember 以后回答用中文、先给结论")
	if !strings.Contains(dup.Text, "已有相同内容") {
		t.Fatalf("duplicate /remember result = %+v", dup)
	}
	if usage := b.slash("/remember"); !strings.Contains(usage.Text, "用法") {
		t.Fatalf("empty /remember result = %+v", usage)
	}
	bad := b.slash("/remember api_key=sk-1234567890abcdef1234")
	if !strings.Contains(bad.Text, "保存失败") || len(core.LoadUserMemory()) != 1 {
		t.Fatalf("secret /remember result = %+v", bad)
	}

	foundMemory, foundRemember := false, false
	for _, it := range b.slashList() {
		switch it["name"] {
		case "/memory":
			foundMemory = true
		case "/remember":
			foundRemember = true
		}
	}
	if !foundMemory || !foundRemember {
		t.Fatalf("slashList missing memory commands")
	}
}

func TestMemoryAutoSummaryConfig(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	oldCfg := core.Get()
	defer core.PublishConfig(oldCfg)
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	cfg.MemoryAutoSummary = false
	b := &Backend{cfg: cfg, workDir: cfg.WorkDir}

	view, err := b.memoryList()
	if err != nil {
		t.Fatal(err)
	}
	if view["auto_summary"] != false {
		t.Fatalf("default auto_summary = %v", view["auto_summary"])
	}
	next, err := b.memorySetConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	if next["auto_summary"] != true || !cfg.MemoryAutoSummary || !core.Get().MemoryAutoSummary {
		t.Fatalf("auto_summary not enabled: view=%v cfg=%v published=%v", next["auto_summary"], cfg.MemoryAutoSummary, core.Get().MemoryAutoSummary)
	}
	next, err = b.memorySetConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	if next["auto_summary"] != false || cfg.MemoryAutoSummary || core.Get().MemoryAutoSummary {
		t.Fatalf("auto_summary not disabled: view=%v cfg=%v published=%v", next["auto_summary"], cfg.MemoryAutoSummary, core.Get().MemoryAutoSummary)
	}
}
