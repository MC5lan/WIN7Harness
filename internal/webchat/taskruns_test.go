//go:build windows

package webchat

import (
	"strings"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestTaskRunStoreRoundTrip(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	s := newTaskRunStore()
	s.add(taskRun{
		ID: "run-1", Source: "schedule", Title: "定时任务",
		Started: time.Now(), DurationMS: 1200, Status: "ok",
		Output: "first line\nsecond line", Tokens: 42,
	})
	s.add(taskRun{ID: "run-2", Source: "watch", Title: "守护", Status: "failed", Error: "boom"})
	reloaded := newTaskRunStore()
	if len(reloaded.list(10)) != 2 {
		t.Fatalf("runs not persisted: %d", len(reloaded.list(10)))
	}
	view := reloaded.view(10)
	if len(view) != 2 || view[0]["id"] != "run-2" {
		t.Fatalf("newest run should be first: %+v", view)
	}
	if view[1]["summary"] != "first line" {
		t.Fatalf("summary should use first line: %q", view[1]["summary"])
	}
	if _, ok := reloaded.get("run-1"); !ok {
		t.Fatal("get by id failed")
	}
	if failed := reloaded.failed(5); len(failed) != 1 || failed[0]["id"] != "run-2" {
		t.Fatalf("failed list wrong: %+v", failed)
	}
}

func TestSplitWatchPatterns(t *testing.T) {
	got := splitWatchPatterns("*.go, src/**；README.md\n*.md")
	want := []string{"*.go", "src/**", "README.md", "*.md"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestFormatWatchDiff(t *testing.T) {
	out := formatWatchDiff(core.DiffResult{Added: []string{"a.go"}, Changed: []string{"b.go"}})
	if !strings.Contains(out, "共 2 个文件") || !strings.Contains(out, "a.go") || !strings.Contains(out, "b.go") {
		t.Fatalf("diff summary wrong: %q", out)
	}
}
