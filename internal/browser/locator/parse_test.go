package locator

import (
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func root(children ...*Node) *Node {
	r := &Node{Tag: "html", Attrs: map[string]string{}}
	r.Children = children
	RegisterRoot(r)
	return r
}

func el(tag string, attrs map[string]string, text string, children ...*Node) *Node {
	n := &Node{Tag: tag, Attrs: attrs, Text: text}
	if n.Attrs == nil {
		n.Attrs = map[string]string{}
	}
	n.Children = children
	return n
}

// SPEC-021 AC-1：九类语法各至少 2 个正例、1 个反例。
func TestParseSelectorSyntaxes(t *testing.T) {
	positives := []struct {
		in   string
		kind Kind
		want string
	}{
		{"css=#login", KindCSS, "#login"},
		{"css=button.primary", KindCSS, "button.primary"},
		{"#login", KindCSS, "#login"},
		{".item", KindCSS, ".item"},
		{"xpath=//button", KindXPath, "//button"},
		{"//div[@id='x']", KindXPath, "//div[@id='x']"},
		{"..//span", KindXPath, "..//span"},
		{"text=登录", KindText, "登录"},
		{`text=" 登 录 "`, KindText, " 登 录 "},
		{"label=姓名", KindLabel, "姓名"},
		{"placeholder=请输入姓名", KindPlaceholder, "请输入姓名"},
		{"alt=头像", KindAlt, "头像"},
		{"title=提示", KindTitle, "提示"},
		{"testid=login-btn", KindTestID, "login-btn"},
		{`testid="login-btn"`, KindTestID, "login-btn"},
	}
	for _, tc := range positives {
		got, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.in, err)
		}
		if got.Kind != tc.kind {
			t.Fatalf("Parse(%q).Kind=%q，期望 %q", tc.in, got.Kind, tc.kind)
		}
		if tc.kind != KindXPath && got.Value != tc.want {
			t.Fatalf("Parse(%q).Value=%q，期望 %q", tc.in, got.Value, tc.want)
		}
	}

	roleCases := []struct {
		in   string
		role string
		name string
	}{
		{"role=button", "button", ""},
		{`role=button[name="登录"]`, "button", "登录"},
		{`role=link[name='详情']`, "link", "详情"},
		{`role=menuitem[name=保存]`, "menuitem", "保存"},
		{`role=button[name = "登录"]`, "button", "登录"},
		{`role=button[name= "登录"]`, "button", "登录"},
		{`role=button[name ="登录"]`, "button", "登录"},
	}
	for _, tc := range roleCases {
		got, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.in, err)
		}
		if got.Kind != KindRole || got.Role != tc.role || got.Name != tc.name {
			t.Fatalf("Parse(%q)=%+v", tc.in, got)
		}
	}

	// 反例：每类至少一个（空值/非法 role 过滤）。
	negatives := []string{
		"", "   ",
		"css=", "css=   ",
		"xpath=",
		"text=",
		"label=",
		"placeholder=",
		"alt=",
		"title=",
		"testid=",
		"role=",
		"role=button[name=]",
		"role=button[title=x]",
		"role=button[name=\"未闭合]",
	}
	for _, in := range negatives {
		if _, err := Parse(in); err == nil {
			t.Fatalf("Parse(%q) 应报 invalid_selector", in)
		} else if code := errorCode(err); code != "invalid_selector" {
			t.Fatalf("Parse(%q) 错误码=%q，期望 invalid_selector（%v）", in, code, err)
		}
	}

	// 未知前缀不应被当成语法错误：[data-x=1] 仍是 CSS。
	if got, err := Parse("[data-x=1]"); err != nil || got.Kind != KindCSS {
		t.Fatalf("[data-x=1] 应为 CSS：%+v %v", got, err)
	}
	if got, err := Parse("foo=bar"); err != nil || got.Kind != KindCSS {
		t.Fatalf("foo=bar 应为 CSS：%+v %v", got, err)
	}
}

func TestParseClosedShadowModifier(t *testing.T) {
	got, err := Parse("closed=#closed")
	if err != nil || !got.ClosedShadow || got.Kind != KindCSS || got.Value != "#closed" {
		t.Fatalf("closed=#closed 解析异常：%+v err=%v", got, err)
	}
	got, err = Parse("CLOSED=text=Closed")
	if err != nil || !got.ClosedShadow || got.Kind != KindText || got.Value != "Closed" {
		t.Fatalf("CLOSED=text=Closed 解析异常：%+v err=%v", got, err)
	}
	plain, err := Parse("#closed")
	if err != nil || plain.ClosedShadow {
		t.Fatalf("普通选择器不应带 ClosedShadow：%+v err=%v", plain, err)
	}
	for _, in := range []string{"closed=", "closed=   "} {
		if _, err := Parse(in); err == nil || errorCode(err) != "invalid_selector" {
			t.Fatalf("Parse(%q) 应返回 invalid_selector，实际 %v", in, err)
		}
	}
}

func errorCode(err error) string {
	pe, ok := core.AsPwError(err)
	if !ok {
		return ""
	}
	return string(pe.Kind)
}

// SPEC-021 AC-2：role=button[name="登录"] 命中 aria-label 与文本，不命中 link。
func TestMatchRoleName(t *testing.T) {
	r := root(el("body", nil, "",
		el("button", map[string]string{"aria-label": "登录"}, "x"),
		el("button", nil, "登录"),
		el("a", map[string]string{"href": "/x"}, "登录"),
		el("button", map[string]string{"aria-label": "退出"}, "退出"),
	))
	sel, err := Parse(`role=button[name="登录"]`)
	if err != nil {
		t.Fatal(err)
	}
	got := MatchNodes(r, sel)
	if len(got) != 2 {
		t.Fatalf("命中 %d 个，期望 2：%+v", len(got), got)
	}
	for _, n := range got {
		if strings.EqualFold(n.Tag, "a") {
			t.Fatal("不应命中 role=link")
		}
	}

	// role=link 只命中 a[href]。
	link, _ := Parse("role=link")
	if got := MatchNodes(r, link); len(got) != 1 || !strings.EqualFold(got[0].Tag, "a") {
		t.Fatalf("role=link 命中异常：%+v", got)
	}
}

// SPEC-021 AC-6：text= 子串匹配并移除全部空白，不做正则；只保留最深匹配。
func TestMatchTextIgnoresWhitespace(t *testing.T) {
	r := root(el("div", nil, "", el("span", nil, "登 录"), el("span", nil, "登记录入")))
	sel, _ := Parse(`text=" 登 录 "`)
	got := MatchNodes(r, sel)
	// 只有"登 录"这个 span 命中（"登记录入"不含"登录"）；外层 div 因为
	// "存在匹配后代"必须被过滤掉，否则严格模式的首个匹配会变成容器（真实页面上是 <html>）。
	if len(got) != 1 {
		t.Fatalf("命中 %d 个，期望 1：%+v", len(got), got)
	}
	if !strings.EqualFold(got[0].Tag, "span") {
		t.Fatalf("祖先容器不应命中 text=：%+v", got[0])
	}
	no, _ := Parse("text=注销")
	if got := MatchNodes(r, no); len(got) != 0 {
		t.Fatalf("不应命中：%+v", got)
	}
	// 正则语法不生效：text=/登.录/ 按字面匹配，应无匹配。
	re, _ := Parse("text=/登.录/")
	if got := MatchNodes(r, re); len(got) != 0 {
		t.Fatalf("M1 不实现正则，实际命中：%+v", got)
	}
}

// SPEC-021：多层祖先都包含目标文本时，只返回最深匹配；兄弟匹配全部保留。
func TestMatchTextKeepsOnlyDeepestMatches(t *testing.T) {
	r := root(el("section", nil, "",
		el("div", nil, "", el("b", nil, "登录")),
		el("p", nil, "", el("i", nil, "登录")),
	))
	sel, _ := Parse("text=登录")
	got := MatchNodes(r, sel)
	if len(got) != 2 {
		t.Fatalf("命中 %d 个，期望 2（两个最深节点）：%+v", len(got), got)
	}
	tags := []string{strings.ToLower(got[0].Tag), strings.ToLower(got[1].Tag)}
	if tags[0] != "b" || tags[1] != "i" {
		t.Fatalf("应只保留最深节点，实际 %v", tags)
	}
}

// SPEC-021 AC-5：testid= 能命中 open shadow root 内部元素（深度 ≤10）。
func TestMatchTestIDInOpenShadow(t *testing.T) {
	inner := el("button", map[string]string{"data-testid": "shadow-open-btn"}, "开放根按钮")
	host := el("my-open-widget", map[string]string{"id": "open-widget"}, "")
	host.ShadowRoot = el("#shadow-root", nil, "", el("div", nil, "", inner))
	r := root(el("body", nil, "", host))
	sel, _ := Parse("testid=shadow-open-btn")
	got := MatchNodes(r, sel)
	if len(got) != 1 || got[0] != inner {
		t.Fatalf("shadow root 命中失败：%+v", got)
	}

	// 深度边界：10 层命中，11 层不命中。
	makeNested := func(depth int) (*Node, *Node) {
		leaf := el("button", map[string]string{"data-testid": "deep"}, "深")
		cur := el("div", nil, "", leaf)
		for i := 0; i < depth; i++ {
			h := el("x-host", nil, "")
			h.ShadowRoot = el("#sr", nil, "", cur)
			cur = h
		}
		return root(el("body", nil, "", cur)), leaf
	}
	r10, leaf10 := makeNested(10)
	deepSel, _ := Parse("testid=deep")
	if got := MatchNodes(r10, deepSel); len(got) != 1 || got[0] != leaf10 {
		t.Fatalf("深度 10 应命中：%+v", got)
	}
	// 再深一层（11 层 shadow host）应超出上限。
	r11, _ := makeNested(11)
	if got := MatchNodes(r11, deepSel); len(got) != 0 {
		t.Fatalf("深度 11 不应命中：%+v", got)
	}
}

// 其余语法的最基本正/反例。
func TestMatchOtherSyntaxes(t *testing.T) {
	input := el("input", map[string]string{"placeholder": "请输入姓名", "alt": "头像", "title": "提示"}, "")
	lblTarget := el("label", map[string]string{"for": "name"}, "姓名")
	nameInput := el("input", map[string]string{"id": "name"}, "")
	r := root(el("body", nil, "", input, lblTarget, nameInput))

	for _, tc := range []struct {
		sel  string
		want *Node
	}{
		{"placeholder=姓名", input},
		{"alt=头像", input},
		{"title=提示", input},
		{"label=姓名", nameInput},
		{"css=#name", nameInput},
		{"css=input[placeholder]", input},
	} {
		s, err := Parse(tc.sel)
		if err != nil {
			t.Fatalf("%s: %v", tc.sel, err)
		}
		got := MatchNodes(r, s)
		if len(got) == 0 || got[0] != tc.want {
			t.Fatalf("%s 命中异常：%+v", tc.sel, got)
		}
	}

	// 反例：不存在的值。
	for _, s := range []string{"placeholder=邮箱", "alt=背景", "title=无", "label=邮箱", "testid=nope"} {
		sel, _ := Parse(s)
		if got := MatchNodes(r, sel); len(got) != 0 {
			t.Fatalf("%s 不应命中：%+v", s, got)
		}
	}
}
