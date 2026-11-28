//go:build windows

package app

import "testing"

// 启动时的纯 IO 加载器：空目录应返回一个可直接显示的新会话，且已 Loaded。
func TestLoadConvListEmptyCreatesNew(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	list := loadConvList()
	if len(list) != 1 {
		t.Fatalf("空目录应返回 1 个新会话，实际 %d", len(list))
	}
	if list[0].ID == "" || !list[0].Loaded || list[0].Title == "" {
		t.Fatalf("新会话字段不完整：%+v", list[0])
	}
}
