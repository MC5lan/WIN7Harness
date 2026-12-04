package eval

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCasesComplete(t *testing.T) {
	cs := Cases()
	if len(cs) < 30 {
		t.Fatalf("用例数 %d 少于 30", len(cs))
	}
	seen := map[string]bool{}
	for _, c := range cs {
		if c.ID == "" || c.Name == "" || c.Fn == nil {
			t.Fatalf("用例字段缺失：%+v", c)
		}
		if seen[c.ID] {
			t.Fatalf("用例编号重复：%s", c.ID)
		}
		seen[c.ID] = true
	}
}

func TestRunOneAttribution(t *testing.T) {
	c := Case{ID: "X", Name: "attribution", Kind: KindAgent, Fn: func(*Env) error {
		return &evalFailure{Kind: "tool", Err: errors.New("tool broke")}
	}}
	res := runOne(c, t.TempDir())
	if res.Status != StatusFail || res.Attribution != "tool" || !strings.Contains(res.Detail, "tool broke") {
		t.Fatalf("attribution not propagated: %+v", res)
	}
}

func TestRunAllBasePass(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cases")
	rep := Run(root, false)
	if rep.Fail > 0 {
		for _, r := range rep.Results {
			if r.Status == StatusFail {
				t.Errorf("%s 失败：%s", r.ID, r.Detail)
			}
		}
	}
	if rep.Pass == 0 {
		t.Fatal("没有任何用例通过")
	}
	if s := rep.Score(); s < 0.99 {
		t.Fatalf("通过率偏低：%.2f", s)
	}
	if rep.PassAt1 <= 0 || rep.PassAt1 != rep.Score() {
		t.Fatalf("pass@1 未正确写入：field=%.3f score=%.3f", rep.PassAt1, rep.Score())
	}
	if rep.BasePassAt1 <= 0 {
		t.Fatalf("base pass@1 未正确写入：%.3f", rep.BasePassAt1)
	}
	if rep.Markdown() == "" {
		t.Fatal("报告为空")
	}
}
