package tools

import "testing"

func TestOfficeToolsHaveMetadata(t *testing.T) {
	for _, name := range []string{"word_doc", "excel_sheet", "ppt_deck", "visio_draw"} {
		tool, ok := Find(name)
		if !ok {
			t.Fatalf("%s 未注册", name)
		}
		if tool.Category != "office" {
			t.Errorf("%s Category=%q, want office", name, tool.Category)
		}
		if tool.Trust != "project" {
			t.Errorf("%s Trust=%q, want project", name, tool.Trust)
		}
		if tool.Effects&EffectWrite == 0 || tool.Effects&EffectExec == 0 {
			t.Errorf("%s Effects=%v, want write+exec", name, tool.Effects)
		}
		if !IsBuiltin(name) {
			t.Errorf("%s 应在 builtinNames 中，避免被动态工具覆盖", name)
		}
	}
}

func TestIsReadOnly(t *testing.T) {
	for _, n := range []string{"read_file", "list_dir", "glob", "grep", "todo_write", "task"} {
		if !IsReadOnly(n) {
			t.Fatalf("%s 应为只读", n)
		}
	}
	for _, n := range []string{"write_file", "edit_file", "run_command", "delete_path"} {
		if IsReadOnly(n) {
			t.Fatalf("%s 不应为只读", n)
		}
	}
}
