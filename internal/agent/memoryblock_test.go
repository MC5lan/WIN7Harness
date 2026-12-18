package agent

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestMemoryBlockIncludesUserAndProjectMemory(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	work := t.TempDir()

	empty := memoryBlock(work)
	if !strings.Contains(empty, "长期记忆") || !strings.Contains(empty, "memory_save") {
		t.Fatalf("empty memory block should still guide memory_save: %q", empty)
	}
	if _, err := core.AppendUserMemory("pref", "用户偏好：回答先给结论"); err != nil {
		t.Fatal(err)
	}
	if _, err := core.AppendMemory(work, "build", "项目构建命令：go build ./..."); err != nil {
		t.Fatal(err)
	}
	block := memoryBlock(work)
	for _, want := range []string{"用户级记忆（跨会话/跨工作区共享）", "回答先给结论", "项目记忆（当前工作区）", "项目构建命令", "scope=user"} {
		if !strings.Contains(block, want) {
			t.Fatalf("memory block missing %q: %s", want, block)
		}
	}
}
