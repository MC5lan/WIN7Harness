package locator

import (
	"context"
	"strings"
	"testing"
	"time"
)

// SPEC-021 AC-4：幂等注入的 Go 侧契约（真实页面断言见 page 的 E2E）。
func TestEnsureIdempotent(t *testing.T) {
	ev := &fakeEvaluator{}
	first, err := Ensure(context.Background(), ev)
	if err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if !first.Injected || first.Version != Version {
		t.Fatalf("首次注入结果异常：%+v", first)
	}
	second, err := Ensure(context.Background(), ev)
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if second.Injected {
		t.Fatalf("第二次应跳过注入：%+v", second)
	}
	if first.Version != second.Version {
		t.Fatalf("版本变化：%d -> %d", first.Version, second.Version)
	}
	if ev.injections != 1 {
		t.Fatalf("实际注入次数=%d，期望 1", ev.injections)
	}
}

type fakeEvaluator struct {
	injections int
}

func (f *fakeEvaluator) Eval(_ context.Context, _ string, out interface{}) error {
	res, ok := out.(*InjectResult)
	if !ok {
		return nil
	}
	if f.injections == 0 {
		f.injections++
		res.Injected = true
	}
	res.Version = Version
	return nil
}

// SPEC-022 AC-7：六个条件各有独立判定，失败原因可区分。
func TestActionabilityConditions(t *testing.T) {
	full := State{Exists: true, Visible: true, Stable: true, Enabled: true, Editable: true, ReceivesEvents: true}
	if ok, reason, _ := Check(full, Requirement{}); !ok {
		t.Fatalf("全满足应通过，实际 %s", reason)
	}

	cases := []struct {
		name   string
		mutate func(State) State
		want   Condition
	}{
		{"detached", func(s State) State { s.Exists = false; return s }, CondAttached},
		{"invisible", func(s State) State { s.Visible = false; return s }, CondVisible},
		{"disabled", func(s State) State { s.Enabled = false; return s }, CondEnabled},
		{"unstable", func(s State) State { s.Stable = false; return s }, CondStable},
		{"blocked", func(s State) State { s.ReceivesEvents = false; s.Blocker = "#overlay"; return s }, CondReceivesEvents},
		{"uneditable", func(s State) State { s.Editable = false; return s }, CondEditable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := Requirement{Editable: tc.want == CondEditable}
			ok, reason, detail := Check(tc.mutate(full), req)
			if ok || reason != tc.want {
				t.Fatalf("reason=%s want=%s detail=%s", reason, tc.want, detail)
			}
			if detail == "" {
				t.Fatal("失败原因不能为空")
			}
		})
	}

	// 遮挡详情应包含遮挡物描述（SPEC-022 AC-1）。
	blocked := full
	blocked.ReceivesEvents = false
	blocked.Blocker = `div#overlay "遮罩层"`
	if _, _, detail := Check(blocked, Requirement{}); detail == "" || !contains(detail, "#overlay") {
		t.Fatalf("遮挡详情缺少遮挡物：%q", detail)
	}
}

// Force 跳过 visible/stable/receives-events，但不跳过 attached/enabled。
func TestActionabilityForce(t *testing.T) {
	st := State{Exists: true, Visible: false, Stable: false, Enabled: true, ReceivesEvents: false}
	if ok, reason, _ := Check(st, Requirement{Force: true}); !ok {
		t.Fatalf("Force 应跳过可见/稳定/遮挡：%s", reason)
	}
	st.Enabled = false
	if ok, reason, _ := Check(st, Requirement{Force: true}); ok || reason != CondEnabled {
		t.Fatalf("Force 不应跳过 enabled：ok=%v reason=%s", ok, reason)
	}
}

// SPEC-022：50ms 起、指数退避、500ms 上限。
func TestPollIntervalBackoff(t *testing.T) {
	want := []time.Duration{
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		500 * time.Millisecond,
		500 * time.Millisecond,
	}
	for i, w := range want {
		if got := PollInterval(i); got != w {
			t.Fatalf("PollInterval(%d)=%s，期望 %s", i, got, w)
		}
	}
}

func TestSameRectTolerance(t *testing.T) {
	a := Rect{X: 10, Y: 10, W: 100, H: 20}
	if !SameRect(a, Rect{X: 10.4, Y: 9.6, W: 100.3, H: 19.7}, 0.5) {
		t.Fatal("容差内应视为相同")
	}
	if SameRect(a, Rect{X: 11, Y: 10, W: 100, H: 20}, 0.5) {
		t.Fatal("超出容差应视为不同")
	}
}

// SPEC-026：稳定选择器优先级与路径上限。
func TestStableSelector(t *testing.T) {
	r := root(el("body", nil, "",
		el("div", map[string]string{"id": "app"}, "",
			el("input", map[string]string{"data-testid": "login-btn", "id": "x"}, ""),
		),
		el("input", map[string]string{"id": "email", "name": "email"}, ""),
		el("input", map[string]string{"id": ":r5:", "aria-label": "搜索"}, ""),
	))
	all := elements(r)
	var withTestID, withID, withAria *Node
	for _, n := range all {
		switch {
		case n.Attr("data-testid") != "":
			withTestID = n
		case n.ID() == "email":
			withID = n
		case n.ID() == ":r5:":
			withAria = n
		}
	}
	if got := StableSelector(withTestID); got != `[data-testid="login-btn"]` {
		t.Fatalf("testid 优先失败：%q", got)
	}
	if got := StableSelector(withID); got != "#email" {
		t.Fatalf("id 选择器异常：%q", got)
	}
	if got := StableSelector(withAria); got != `input[aria-label="搜索"]` {
		t.Fatalf("自动 id 应跳过并回落到 aria-label：%q", got)
	}
	nameOnly := el("input", map[string]string{"name": "city"}, "")
	if got := StableSelector(nameOnly); got != `input[name="city"]` {
		t.Fatalf("name 回落异常：%q", got)
	}

	// 结构路径：现实深度可生成；64 段为上限，65 段必须 fail closed。
	makeChain := func(depth int) (*Node, *Node) {
		leaf := el("button", nil, "深层")
		cur := leaf
		for i := 0; i < depth; i++ {
			p := el("div", nil, "")
			p.Children = []*Node{cur}
			cur = p
		}
		r := root(el("body", nil, "", cur))
		RegisterRoot(r)
		return r, leaf
	}
	cases := []struct {
		name     string
		depth    int // body + depth 个 div + button = depth+2 段
		wantSegs int
	}{
		{"5 段", 3, 5},
		{"64 段", 62, 64},
		{"65 段", 63, 0},
	}
	for _, tc := range cases {
		_, leaf := makeChain(tc.depth)
		got := StableSelector(leaf)
		if tc.wantSegs == 0 {
			if got != "" {
				t.Fatalf("%s 应返回空串，实际 %q", tc.name, got)
			}
			continue
		}
		if got == "" {
			t.Fatalf("%s 应生成结构路径", tc.name)
		}
		if n := strings.Count(got, ":nth-of-type("); n != tc.wantSegs {
			t.Fatalf("%s 段数=%d，期望 %d：%q", tc.name, n, tc.wantSegs, got)
		}
		if _, err := Parse(got); err != nil {
			t.Fatalf("%s 选择器不可解析：%v", tc.name, err)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
