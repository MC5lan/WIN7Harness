package tools

import (
	"strings"
	"testing"
)

func TestMemoryToolsScopesAndManagementHooks(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	ctx := &Context{WorkDir: t.TempDir()}

	if _, err := runMemorySave(ctx, map[string]interface{}{
		"text":  "项目构建命令：go build ./...",
		"tag":   "build",
		"scope": "project",
	}); err != nil {
		t.Fatal(err)
	}
	out, err := runMemorySave(ctx, map[string]interface{}{
		"text":  "用户偏好：回答先给结论",
		"tag":   "pref",
		"scope": "user",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Output, "用户级长期记忆") || !strings.Contains(out.Output, "user-memory.md") {
		t.Fatalf("user save output = %q", out.Output)
	}

	search, err := runMemorySearch(ctx, map[string]interface{}{"query": "回答 结论"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(search.Output, "用户级") || !strings.Contains(search.Output, "回答先给结论") {
		t.Fatalf("default search should include user memory: %q", search.Output)
	}
	projSearch, err := runMemorySearch(ctx, map[string]interface{}{"query": "build", "scope": "project"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(projSearch.Output, "go build") || strings.Contains(projSearch.Output, "回答先给结论") {
		t.Fatalf("project-scoped search wrong: %q", projSearch.Output)
	}
	userSearch, err := runMemorySearch(ctx, map[string]interface{}{"query": "构建", "scope": "user"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(userSearch.Output, "go build") {
		t.Fatalf("user-scoped search leaked project memory: %q", userSearch.Output)
	}

	list, err := runMemoryList(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list.Output, "用户级") || !strings.Contains(list.Output, "项目") || !strings.Contains(list.Output, "回答先给结论") || !strings.Contains(list.Output, "go build") {
		t.Fatalf("default list should show both scopes: %q", list.Output)
	}
	userList, err := runMemoryList(ctx, map[string]interface{}{"scope": "user"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(userList.Output, "回答先给结论") || strings.Contains(userList.Output, "go build") {
		t.Fatalf("user list wrong: %q", userList.Output)
	}

	dup, err := runMemorySave(ctx, map[string]interface{}{"text": "用户偏好：回答先给结论", "tag": "pref", "scope": "user"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dup.Output, "已有 2 条相同内容") {
		t.Fatalf("duplicate warning missing: %q", dup.Output)
	}

	if _, err := runMemorySave(ctx, map[string]interface{}{"text": "api_key=sk-1234567890abcdef1234", "scope": "user"}); err == nil {
		t.Fatal("secret should be rejected by memory_save")
	}
	if _, err := runMemorySave(ctx, map[string]interface{}{"text": "x", "scope": "all"}); err == nil {
		t.Fatal("scope=all must be rejected on save")
	}
	if _, err := runMemorySearch(ctx, map[string]interface{}{"query": "x", "scope": "bad"}); err == nil {
		t.Fatal("invalid search scope should fail")
	}
}
