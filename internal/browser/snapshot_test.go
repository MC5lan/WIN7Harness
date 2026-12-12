package browser

import (
	"strings"
	"testing"
)

func TestIsMutatingElement(t *testing.T) {
	cases := []struct {
		name string
		el   ElementInfo
		want bool
	}{
		{"search button", ElementInfo{Tag: "button", Type: "submit", Label: "查询", InSearchForm: true}, false},
		{"next page", ElementInfo{Tag: "a", Label: "下一页"}, false},
		{"modal close", ElementInfo{Tag: "button", Label: "关闭", InModal: true}, false},
		{"modal confirm", ElementInfo{Tag: "button", Label: "确定", InModal: true}, false},
		{"filter input", ElementInfo{Tag: "input", Type: "text", Label: "开始日期"}, false},
		{"select status", ElementInfo{Tag: "select", Label: "状态"}, false},
		{"submit report", ElementInfo{Tag: "button", Type: "submit", Label: "提交周报"}, true},
		{"close bug", ElementInfo{Tag: "button", Label: "关闭 Bug"}, true},
		{"delete row", ElementInfo{Tag: "button", Label: "删除"}, true},
		{"approve link", ElementInfo{Tag: "a", Role: "button", Label: "审批通过"}, true},
		{"file upload", ElementInfo{Tag: "input", Type: "file", Label: "上传附件"}, true},
		{"image submit", ElementInfo{Tag: "input", Type: "image"}, true},
		{"image submit in search", ElementInfo{Tag: "input", Type: "image", InSearchForm: true}, false},
		{"shadow host", ElementInfo{Tag: "x-widget", HasShadow: true}, false},
		{"frame element", ElementInfo{Tag: "iframe", IsFrame: true}, false},
	}
	for _, tc := range cases {
		if got := IsMutatingElement(tc.el); got != tc.want {
			t.Errorf("%s: IsMutatingElement=%v, want %v", tc.name, got, tc.want)
		}
	}
}

// SPEC-026 AC-1/AC-3：元素行追加 role/name/testid，且只在有值时输出；
// 章节顺序（元素 → 表格 → 正文）保持不变。
func TestFormatSnapshotSelectors(t *testing.T) {
	snap := &PageSnapshot{
		URL:   "http://oa.corp.local/form",
		Title: "表单",
		Elements: []ElementInfo{
			{ID: 1, Tag: "button", Role: "button", Name: "登录", TestID: "login-btn", Label: "登录"},
			{ID: 2, Tag: "input", Type: "text", Label: "姓名"},
		},
		Tables:        []TableData{{Headers: []string{"列"}, Rows: [][]string{{"值"}}}},
		Text:          "正文",
		TotalElements: 2,
	}
	out := FormatSnapshot(snap, ObserveOptions{IncludeText: true, IncludeTables: true, IncludeElements: true, MaxChars: 8000})
	if !strings.Contains(out, "role=button name=登录 testid=login-btn") {
		t.Fatalf("缺少 role/name/testid 属性段：\n%s", out)
	}
	// 无值不输出空字段。
	second := out[strings.Index(out, "[2]"):]
	if strings.Contains(strings.SplitN(second, "\n", 2)[0], "role=") {
		t.Fatalf("无 role 的元素不应输出 role=：%s", second)
	}
	// 章节顺序固定：元素段 → 表格段 → 正文段。
	ei := strings.Index(out, "### 可交互元素")
	ti := strings.Index(out, "### 页面表格")
	xi := strings.Index(out, "### 页面正文")
	if !(ei >= 0 && ti > ei && xi > ti) {
		t.Fatalf("章节顺序被改变：elements=%d tables=%d text=%d\n%s", ei, ti, xi, out)
	}
}

func TestFormatSnapshot(t *testing.T) {
	snap := &PageSnapshot{
		URL:           "http://oa.corp.local/bugs",
		Title:         "Bug 统计",
		ScrollY:       0,
		ScrollHeight:  1000,
		ViewportH:     500,
		FramesCount:   1,
		LoginDetected: true,
		LoginReason:   "页面包含密码输入框",
		Text:          "本周共 2 条 Bug。",
		Tables: []TableData{
			{
				Caption:   "我的 Bug",
				FramePath: "mainFrame",
				Headers:   []string{"单号", "标题", "状态"},
				Rows: [][]string{
					{"BUG-101", "登录超时", "待修复"},
					{"BUG-102", "导出乱码", "已关闭"},
				},
			},
		},
		Elements: []ElementInfo{
			{ID: 1, Tag: "input", Type: "text", Label: "关键词", Value: ""},
			{ID: 2, Tag: "button", Type: "submit", Label: "查询", InSearchForm: true},
			{ID: 3, Tag: "button", Label: "关闭 Bug", FramePath: "mainFrame"},
		},
		TotalElements: 3,
	}

	out := FormatSnapshot(snap, ObserveOptions{
		IncludeText:     true,
		IncludeTables:   true,
		IncludeElements: true,
		MaxChars:        8000,
	})
	for _, want := range []string{
		"标题: Bug 统计",
		"URL: http://oa.corp.local/bugs",
		"同源 iframe: 1 个",
		"【登录态提醒】",
		"[iframe:mainFrame]",
		"[1] <input:text> \"关键词\"",
		"[2] <button:submit> \"查询\"",
		"[3] <button> \"关闭 Bug\"",
		"[写/提交类]",
		"| 单号 | 标题 | 状态 |",
		"| BUG-101 | 登录超时 | 待修复 |",
		"本周共 2 条 Bug。",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}
