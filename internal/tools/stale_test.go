package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustTool(t *testing.T, run func(*Context, map[string]interface{}) (Result, error), ctx *Context, args map[string]interface{}) Result {
	t.Helper()
	res, err := run(ctx, args)
	if err != nil {
		t.Fatalf("工具执行失败: %v", err)
	}
	return res
}

func TestReadTrackerDetectsSizeChangeAndReset(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := NewReadTracker()
	tr.noteRead(p)
	if changed, detail := tr.changed(p); changed {
		t.Fatalf("未修改却判定 stale: %s", detail)
	}
	if err := os.WriteFile(p, []byte("one-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, detail := tr.changed(p)
	if !changed || !strings.Contains(detail, "大小") {
		t.Fatalf("大小变化应判定 stale，实际 changed=%v detail=%q", changed, detail)
	}
	tr.Reset()
	if changed, _ := tr.changed(p); changed {
		t.Fatal("Reset 后不应再跟踪旧文件")
	}
}

func TestReadTrackerDetectsContentHashChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	tr := NewReadTracker()
	tr.noteRead(p)

	// 同大小、同 mtime，只有内容变了：必须靠 hash 拦住。
	if err := os.WriteFile(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed, detail := tr.changed(p)
	if !changed {
		t.Fatal("同大小同 mtime 的内容变化应判定 stale")
	}
	if !strings.Contains(detail, "指纹") && !strings.Contains(detail, "时间") {
		t.Fatalf("变化原因应可读，实际: %q", detail)
	}
}

func TestReadTrackerIgnoresTouchWhenContentSame(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := NewReadTracker()
	tr.noteRead(p)
	// 模拟编辑器原样保存：只改 mtime，内容不变。
	now := time.Now().Add(2 * time.Minute)
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
	if changed, detail := tr.changed(p); changed {
		t.Fatalf("内容未变时不应仅因 mtime 判 stale: %s", detail)
	}
}

func TestWriteFileBlocksStaleRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	confirms := 0
	ctx := &Context{
		WorkDir: dir,
		Reads:   NewReadTracker(),
		Confirm: func(string, string) bool {
			confirms++
			return false
		},
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})

	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runWriteFile(ctx, map[string]interface{}{"path": "a.txt", "content": "agent"})
	if err == nil || !strings.Contains(err.Error(), "读取后已变化") {
		t.Fatalf("应拒绝覆盖 stale 文件，实际: %v", err)
	}
	if confirms != 1 {
		t.Fatalf("应恰好询问一次，实际 %d", confirms)
	}
	if got, _ := os.ReadFile(p); string(got) != "external-change" {
		t.Fatalf("用户拒绝后文件不应被改，实际: %q", got)
	}
}

func TestWriteFileAfterConfirmRefreshesBaseline(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	confirms := 0
	ctx := &Context{
		WorkDir:     dir,
		Reads:       NewReadTracker(),
		PreApproved: true,
		Confirm: func(string, string) bool {
			confirms++
			return true
		},
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustTool(t, runWriteFile, ctx, map[string]interface{}{"path": "a.txt", "content": "agent"})
	if got, _ := os.ReadFile(p); string(got) != "agent" {
		t.Fatalf("确认后应写入，实际: %q", got)
	}
	if confirms != 1 {
		t.Fatalf("应只询问一次，实际 %d", confirms)
	}

	// 写成功后基线应刷新：连续第二次写不再触发 stale 询问。
	mustTool(t, runWriteFile, ctx, map[string]interface{}{"path": "a.txt", "content": "agent-2"})
	if got, _ := os.ReadFile(p); string(got) != "agent-2" {
		t.Fatalf("第二次写应成功，实际: %q", got)
	}
	if confirms != 1 {
		t.Fatalf("写后基线未刷新，又询问了 %d 次", confirms-1)
	}
}

func TestEditFileBlocksStaleRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{
		WorkDir: dir,
		Reads:   NewReadTracker(),
		Confirm: func(string, string) bool { return false },
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("hello\nexternal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runEditFile(ctx, map[string]interface{}{
		"path": "a.txt", "old_string": "hello", "new_string": "hi",
	})
	if err == nil || !strings.Contains(err.Error(), "读取后已变化") {
		t.Fatalf("应拒绝基于旧内容编辑，实际: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "hello\nexternal\n" {
		t.Fatalf("拒绝后文件不应变化，实际: %q", got)
	}
}

func TestApplyPatchBlocksStaleRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one\nkeep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{
		WorkDir: dir,
		Reads:   NewReadTracker(),
		Confirm: func(string, string) bool { return false },
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("one\nkeep\nexternal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "*** Begin Patch\n*** Update File: a.txt\n@@\n-keep\n+KEEP\n*** End Patch\n"
	_, err := runApplyPatch(ctx, map[string]interface{}{"patch": patch})
	if err == nil || !strings.Contains(err.Error(), "读取后已变化") {
		t.Fatalf("应拒绝 stale 补丁，实际: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "one\nkeep\nexternal\n" {
		t.Fatalf("拒绝后文件不应变化，实际: %q", got)
	}
}

func TestApplyPatchAfterConfirmPreservesExternalChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one\nkeep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{
		WorkDir:     dir,
		Reads:       NewReadTracker(),
		PreApproved: true,
		Confirm:     func(string, string) bool { return true },
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("one\nkeep\nexternal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "*** Begin Patch\n*** Update File: a.txt\n@@\n-keep\n+KEEP\n*** End Patch\n"
	mustTool(t, runApplyPatch, ctx, map[string]interface{}{"patch": patch})
	got, _ := os.ReadFile(p)
	if string(got) != "one\nKEEP\nexternal\n" {
		t.Fatalf("补丁应保留外部新增行，实际: %q", got)
	}
}

func TestWriteFileStaleWithoutConfirmFailsClosed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{WorkDir: dir, Reads: NewReadTracker()}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runWriteFile(ctx, map[string]interface{}{"path": "a.txt", "content": "agent"})
	if err == nil || !strings.Contains(err.Error(), "没有确认通道") {
		t.Fatalf("无确认通道时应 fail-closed，实际: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "external-change" {
		t.Fatalf("拒绝后文件不应被改，实际: %q", got)
	}
}

func TestApplyPatchDryRunBaselineCatchesLaterChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one\nkeep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{
		WorkDir: dir,
		Reads:   NewReadTracker(),
		Confirm: func(string, string) bool { return false },
	}
	patch := "*** Begin Patch\n*** Update File: a.txt\n@@\n-keep\n+KEEP\n*** End Patch\n"
	mustTool(t, runApplyPatch, ctx, map[string]interface{}{"patch": patch, "dry_run": true})
	if err := os.WriteFile(p, []byte("one\nkeep\nexternal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runApplyPatch(ctx, map[string]interface{}{"patch": patch})
	if err == nil || !strings.Contains(err.Error(), "读取后已变化") {
		t.Fatalf("dry_run 后外部改动应被正式应用拦住，实际: %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "one\nkeep\nexternal\n" {
		t.Fatalf("拒绝后文件不应变化，实际: %q", got)
	}
}

func TestDeleteWarnsStaleInConfirm(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	var detail string
	ctx := &Context{
		WorkDir: dir,
		Reads:   NewReadTracker(),
		Confirm: func(_ string, d string) bool {
			detail = d
			return false
		},
	}
	mustTool(t, runReadFile, ctx, map[string]interface{}{"path": "a.txt"})
	if err := os.WriteFile(p, []byte("external-change"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runDelete(ctx, map[string]interface{}{"path": "a.txt"})
	if err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("拒绝删除应返回取消，实际: %v", err)
	}
	if !strings.Contains(detail, "读取后已变化") {
		t.Fatalf("删除确认应提示 stale，实际: %q", detail)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("拒绝后文件应仍存在: %v", err)
	}
}

func TestStaleGuardWithoutTrackerIsNoop(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := &Context{WorkDir: dir, PreApproved: true}
	mustTool(t, runWriteFile, ctx, map[string]interface{}{"path": "a.txt", "content": "new"})
	if got, _ := os.ReadFile(p); string(got) != "new" {
		t.Fatalf("无 tracker 时应保持旧行为，实际: %q", got)
	}
}
