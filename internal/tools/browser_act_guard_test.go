package tools

import (
	"strings"
	"testing"

	"win7harness/internal/browser"
	"win7harness/internal/core"
)

// SPEC-026 AC-6：只读模式下写操作必须被拦截，且不能走到确认通道。
func TestBrowserActReadOnlyBlocksMutation(t *testing.T) {
	confirmed := 0
	ctx := &Context{Confirm: func(string, string) bool { confirmed++; return true }}
	err := confirmBrowserWrite(ctx, core.BrowserConfig{Mode: "readonly"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 3, Tag: "button", Label: "删除记录"}, true)
	if err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatalf("只读模式应拦截写操作，实际 %v", err)
	}
	if confirmed != 0 {
		t.Fatal("只读模式不应弹确认")
	}
}

// 交互模式下写操作必须且只能确认一次。
func TestBrowserActInteractiveRequiresConfirmOnce(t *testing.T) {
	confirmed := 0
	ctx := &Context{Confirm: func(string, string) bool { confirmed++; return true }}
	err := confirmBrowserWrite(ctx, core.BrowserConfig{Mode: "interactive"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 3, Tag: "button", Label: "提交"}, true)
	if err != nil {
		t.Fatalf("确认通过后应放行：%v", err)
	}
	if confirmed != 1 {
		t.Fatalf("确认次数=%d，期望 1", confirmed)
	}
}

// 用户拒绝时不得执行。
func TestBrowserActUserRejects(t *testing.T) {
	ctx := &Context{Confirm: func(string, string) bool { return false }}
	err := confirmBrowserWrite(ctx, core.BrowserConfig{Mode: "interactive"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 3, Tag: "button", Label: "提交"}, true)
	if err == nil || !strings.Contains(err.Error(), "拒绝") {
		t.Fatalf("用户拒绝应返回错误，实际 %v", err)
	}
}

// 无人值守（无 Confirm 通道）必须拒绝写操作。
func TestBrowserActNoConfirmChannelRejects(t *testing.T) {
	if err := confirmBrowserWrite(nil, core.BrowserConfig{Mode: "interactive"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 3, Tag: "button", Label: "提交"}, true); err == nil {
		t.Fatal("无确认通道时应拒绝")
	}
	err := confirmBrowserWrite(&Context{}, core.BrowserConfig{Mode: "interactive"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 3, Tag: "button", Label: "提交"}, true)
	if err == nil || !strings.Contains(err.Error(), "无人值守") {
		t.Fatalf("Confirm 为 nil 时应拒绝，实际 %v", err)
	}
}

// 非写操作不弹确认，错误文案保持不变。
func TestBrowserActNonMutatingSkipsConfirm(t *testing.T) {
	confirmed := 0
	ctx := &Context{Confirm: func(string, string) bool { confirmed++; return true }}
	if err := confirmBrowserWrite(ctx, core.BrowserConfig{Mode: "interactive"},
		browser.ActRequest{Action: "click"}, browser.ElementInfo{ID: 4, Tag: "a", Label: "下一页"}, false); err != nil {
		t.Fatalf("非写操作不应报错：%v", err)
	}
	if confirmed != 0 {
		t.Fatal("非写操作不应弹确认")
	}
}
