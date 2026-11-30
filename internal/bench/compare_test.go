package bench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reportWith(pass ...string) Report {
	r := Report{Version: "v1", Model: "m"}
	for _, id := range pass {
		r.Results = append(r.Results, Result{ID: id, Status: "pass"})
		r.Pass++
	}
	return r
}

func TestCompareDetectsRegressionAndMissing(t *testing.T) {
	base := reportWith("a", "b", "c")
	cur := reportWith("a")
	cur.Results = append(cur.Results, Result{ID: "b", Status: "fail"})
	cur.Fail = 1
	cmp := Compare(base, cur)
	if len(cmp.Regressed) != 1 || cmp.Regressed[0] != "b" {
		t.Fatalf("回归任务识别错误: %+v", cmp)
	}
	if len(cmp.Missing) != 1 || cmp.Missing[0] != "c" {
		t.Fatalf("缺失任务识别错误: %+v", cmp)
	}
	if cmp.OK(0) {
		t.Fatal("有回归/缺失时 gate 不应通过")
	}
	if cmp.OK(1) {
		t.Fatal("缺失任务即使 maxDrop=1 也不应通过")
	}
}

func TestCompareMaxDrop(t *testing.T) {
	base := reportWith("a", "b", "c")
	cur := reportWith("a", "b")
	cur.Results = append(cur.Results, Result{ID: "c", Status: "fail"})
	cur.Fail = 1
	cmp := Compare(base, cur)
	if cmp.OK(0) {
		t.Fatal("maxDrop=0 时 2/3 应失败")
	}
	if !cmp.OK(1) {
		t.Fatal("maxDrop=1 时 2/3 应通过")
	}
}

func TestCompareRegressionHiddenByFixStillFails(t *testing.T) {
	base := reportWith("a", "b")
	cur := reportWith("b", "c") // a 回归，c 新通过：通过数持平
	cur.Results = append(cur.Results, Result{ID: "a", Status: "fail"})
	cur.Fail = 1
	cmp := Compare(base, cur)
	if len(cmp.Regressed) != 1 || cmp.Regressed[0] != "a" {
		t.Fatalf("应识别出 a 回归: %+v", cmp)
	}
	if cmp.OK(0) {
		t.Fatal("通过数持平但存在回归时不应通过")
	}
}

func TestLoadReportComputesMissingCounts(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "base.json")
	raw, _ := json.Marshal(map[string]interface{}{
		"results": []map[string]string{
			{"id": "a", "status": "pass"},
			{"id": "b", "status": "fail"},
		},
	})
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadReport(p)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pass != 1 || r.Fail != 1 {
		t.Fatalf("pass/fail 未补算: %+v", r)
	}
}

func TestComparisonMarkdownMentionsDelta(t *testing.T) {
	base := reportWith("a", "b")
	cur := reportWith("a")
	cur.Results = append(cur.Results, Result{ID: "b", Status: "fail"})
	cur.Fail = 1
	md := Compare(base, cur).Markdown()
	for _, want := range []string{"基线", "本次", "回归", "b", "-1"} {
		if !strings.Contains(md, want) {
			t.Fatalf("对比缺少 %q:\n%s", want, md)
		}
	}
}

// 仓库里的公开基线与内置任务集必须对得上；任务改名/新增而基线没更新时，
// gate 会报“缺失任务”，这个测试提前把问题挡在提交前。
func TestPublishedBaselineMatchesTasks(t *testing.T) {
	paths := []string{
		filepath.Join("..", "..", "docs", "bench-baseline-v1.34.0.json"),
		filepath.Join("..", "..", "docs", "bench-baseline-v2.1.0-win7.json"),
	}
	tasks := Tasks()
	for _, path := range paths {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			r, err := LoadReport(path)
			if err != nil {
				t.Fatal(err)
			}
			ids := map[string]bool{}
			for _, x := range r.Results {
				ids[x.ID] = true
			}
			if len(tasks) != len(r.Results) {
				t.Fatalf("任务数 %d 与基线 %d 不一致", len(tasks), len(r.Results))
			}
			for _, task := range tasks {
				if !ids[task.ID] {
					t.Fatalf("基线缺少任务 %s", task.ID)
				}
			}
		})
	}
}
