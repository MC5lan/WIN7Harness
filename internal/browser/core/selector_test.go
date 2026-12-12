package core_test

import (
	"context"
	"testing"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
)

// SPEC-021 AC-1/AC-2/AC-6：fake 也要能按 role/text/testid/label 语义匹配，
// 让上层工具与契约测试在无浏览器环境可跑。
func TestFakeSelectorSemantics(t *testing.T) {
	eng, _ := newEngine(t, core.EngineOptions{})
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	fp := page.(*fake.Page)
	fp.AddElement(fake.Element{
		Selector: "#login", Tag: "button", Role: "button", Name: "登录",
		Text: "登录", Visible: true, Enabled: true,
		Attrs: map[string]string{"data-testid": "login-btn"},
	})
	fp.AddElement(fake.Element{
		Selector: "#link", Tag: "a", Role: "link", Name: "登录帮助",
		Text: "登录帮助", Visible: true, Enabled: true,
		Attrs: map[string]string{"href": "/help"},
	})
	fp.AddElement(fake.Element{
		Selector: "#name", Tag: "input", Role: "textbox", Name: "姓名",
		Visible: true, Enabled: true, Editable: true,
		Attrs: map[string]string{"id": "name", "placeholder": "请输入姓名"},
	})
	ctx := context.Background()

	cases := []struct {
		sel  string
		want int
	}{
		{`role=button[name="登录"]`, 1},
		{"testid=login-btn", 1},
		{"text=帮助", 1},
		{"label=姓名", 1},
		{"placeholder=姓名", 1},
		{"css=#login", 1},
		{"css=button[data-testid=login-btn]", 1},
	}
	for _, tc := range cases {
		n, err := page.Locator(tc.sel).Count(ctx)
		if err != nil {
			t.Fatalf("%s: %v", tc.sel, err)
		}
		if n != tc.want {
			t.Fatalf("%s Count=%d，期望 %d", tc.sel, n, tc.want)
		}
	}

	// 多匹配未收窄 → strict；nth 收窄后只作用于目标。
	if err := page.Locator("text=登录").Click(ctx, core.ActionOptions{}); !core.IsCode(err, core.CodeStrictMode) {
		t.Fatalf("多匹配应 strict，实际 %v", err)
	}
	if err := page.Locator("text=登录").First().Click(ctx, core.ActionOptions{}); err != nil {
		t.Fatalf("First 收窄后点击失败：%v", err)
	}

	// AC-7：非法选择器 → invalid_selector。
	err := page.Locator("role=").Click(ctx, core.ActionOptions{})
	if !core.IsCode(err, core.CodeInvalidSelector) {
		t.Fatalf("非法选择器应 invalid_selector，实际 %v", err)
	}
}
