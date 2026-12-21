package runner

import (
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func TestYAMLSubsetParsing(t *testing.T) {
	src := `
# 注释
name: yaml-demo
tags: [smoke, "ui"]
vars:
  user: alice
context:
  viewport: {width: 400, height: 300, device_scale_factor: 2, mobile: true}
  locale: zh-CN
  permissions: [geolocation]
setup:
  - goto: "${base}/form.html"
  - name: 填表
    action: fill
    locator: "#name"
    value: "hello: #world"
steps:
  - name: 多行
    action: fill
    locator: '#notes'
    value: |
      line1
      line2
  - name: 折叠
    action: fill
    locator: '#notes2'
    value: >-
      folded
      text
  - expect: count
    locator: button
    count: 2
  - mock:
      pattern: "**/api/**"
      body: '{"ok":true}'
      status: 201
      headers: {X-Test: "1"}
  - mock_clear: true
teardown:
  - wait: 10
`
	sc, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if sc.Name != "yaml-demo" || len(sc.Tags) != 2 || sc.Tags[1] != "ui" {
		t.Fatalf("顶层字段异常：%+v", sc)
	}
	if sc.Vars["user"] != "alice" || sc.Context.Viewport == nil || sc.Context.Viewport.Width != 400 || !sc.Context.Viewport.Mobile {
		t.Fatalf("vars/context 解析异常：%+v %+v", sc.Vars, sc.Context.Viewport)
	}
	if len(sc.Setup) != 2 || !sc.Setup[0].HasGoto || sc.Setup[1].Value != "hello: #world" {
		t.Fatalf("setup 解析异常：%+v", sc.Setup)
	}
	if len(sc.Steps) != 5 {
		t.Fatalf("steps 数量=%d：%+v", len(sc.Steps), sc.Steps)
	}
	if got := sc.Steps[0].Value; got != "line1\nline2\n" {
		t.Fatalf("块标量 literal=%q", got)
	}
	if got := sc.Steps[1].Value; got != "folded text" {
		t.Fatalf("块标量 folded=%q", got)
	}
	if sc.Steps[2].Expect != "count" || sc.Steps[2].Count != 2 {
		t.Fatalf("expect count 解析异常：%+v", sc.Steps[2])
	}
	if sc.Steps[3].Mock == nil || sc.Steps[3].Mock.Rule.Fulfill == nil || sc.Steps[3].Mock.Rule.Fulfill.ResponseCode != 201 {
		t.Fatalf("mock 解析异常：%+v", sc.Steps[3].Mock)
	}
	if !sc.Steps[4].MockClear {
		t.Fatal("mock_clear 解析异常")
	}
	if len(sc.Teardown) != 1 || !sc.Teardown[0].HasWait || sc.Teardown[0].WaitMS != 10 {
		t.Fatalf("teardown 解析异常：%+v", sc.Teardown)
	}
}

func TestJSONScenarioParsing(t *testing.T) {
	src := `{
  "name": "json-demo",
  "tags": ["json"],
  "vars": {"x": "1"},
  "context": {"viewport": {"width": 320, "height": 240}},
  "steps": [
    {"goto": "http://127.0.0.1/x"},
    {"action": "fill", "locator": "#a", "value": "v"},
    {"expect": "visible", "locator": "#a"}
  ]
}`
	sc, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse JSON: %v", err)
	}
	if sc.Name != "json-demo" || len(sc.Steps) != 3 || sc.Steps[1].Action != "fill" {
		t.Fatalf("JSON 场景解析异常：%+v", sc)
	}
}

func TestScenarioValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"tab", "name: x\n\tsteps: []\n", "制表符"},
		{"anchor", "name: x\nvars: &a\n  x: 1\n", "锚点"},
		{"docmarker", "---\nname: x\n", "多文档"},
		{"unknown_top", "name: x\nextra: 1\n", "未知字段"},
		{"unknown_step", "name: x\nsteps:\n  - goto: http://x\n    bogus: 1\n", "未知字段"},
		{"dup_key", "name: x\nname: y\n", "重复键"},
		{"missing_name", "steps: []\n", "name 必填"},
		{"action_needs_locator", "name: x\nsteps:\n  - action: click\n", "locator"},
		{"expect_bad", "name: x\nsteps:\n  - expect: bogus\n    locator: '#a'\n", "不支持"},
		{"soft_non_expect", "name: x\nsteps:\n  - goto: http://x\n    soft: true\n", "soft"},
		{"two_primary", "name: x\nsteps:\n  - goto: http://x\n    action: click\n    locator: '#a'\n", "只能指定一种"},
		{"upload_no_files", "name: x\nsteps:\n  - action: upload\n    locator: '#f'\n", "files"},
		{"pdf_no_path", "name: x\nsteps:\n  - action: pdf\n", "path"},
		{"bad_context", "name: x\ncontext:\n  locale: not_a_locale!\n", "locale"},
		{"bad_shard", "name: x\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.src))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("意外错误：%v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际通过", tc.want)
			}
			if !core.IsCode(err, core.CodeInvalidScenario) {
				t.Fatalf("错误码应为 invalid_scenario：%v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误 %q 不含 %q", err.Error(), tc.want)
			}
		})
	}
}

func TestVarsExpansionAndPrecedence(t *testing.T) {
	sc := &Scenario{
		Name:    "vars",
		BaseDir: `C:\scenarios`,
		Fixture: map[string]string{"base": "fixture", "user": "fix"},
		Vars:    map[string]string{"user": "vars", "greet": "hi ${user}"},
	}
	vars := BuildVars(sc, map[string]string{"user": "override"}, `C:\out`)
	if vars["user"] != "override" || vars["base"] != "fixture" || vars["scenario.name"] != "vars" || vars["report.dir"] == "" {
		t.Fatalf("变量合并异常：%+v", vars)
	}
	got, err := ExpandString("${greet}, ${user} at ${base} $${literal}", vars)
	if err != nil {
		t.Fatalf("ExpandString: %v", err)
	}
	if got != "hi override, override at fixture ${literal}" {
		t.Fatalf("展开结果=%q", got)
	}
	// 未显式覆盖时内建变量可用。
	if v, err := ExpandString("${scenario.dir}/${scenario.name}", vars); err != nil || v != `C:\scenarios/vars` {
		t.Fatalf("内建变量展开异常：%q err=%v", v, err)
	}
	if _, err := ExpandString("${missing}", vars); err == nil || !core.IsCode(err, core.CodeInvalidScenario) {
		t.Fatalf("未定义变量应 invalid_scenario：%v", err)
	}
	cyc := map[string]string{"a": "${b}", "b": "${a}"}
	if _, err := ExpandString("${a}", cyc); err == nil || !strings.Contains(err.Error(), "循环") {
		t.Fatalf("循环引用应报错：%v", err)
	}
}

func TestFilterScenariosTagsAndShard(t *testing.T) {
	scs := []*Scenario{
		{Name: "s1", Tags: []string{"smoke"}},
		{Name: "s2", Tags: []string{"ui"}},
		{Name: "s3", Tags: []string{"smoke", "ui"}},
		{Name: "s4", Tags: []string{"slow"}},
	}
	got, err := FilterScenarios(scs, []string{"smoke", "ui"}, []string{"slow"}, 0, 0)
	if err != nil || len(got) != 3 {
		t.Fatalf("标签过滤异常：%v err=%v", namesOf(got), err)
	}
	got, err = FilterScenarios(scs, nil, nil, 2, 2)
	if err != nil || len(got) != 2 || got[0].Name != "s2" || got[1].Name != "s4" {
		t.Fatalf("分片 2/2 异常：%v err=%v", namesOf(got), err)
	}
	all := []*Scenario{}
	for i := 1; i <= 3; i++ {
		part, err := FilterScenarios(scs, nil, nil, i, 3)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, part...)
	}
	if len(all) != 4 {
		t.Fatalf("3 分片合并应覆盖全部场景：%v", namesOf(all))
	}
	if _, err := FilterScenarios(scs, nil, nil, 0, 2); err == nil {
		t.Fatal("非法分片应报错")
	}
}

func namesOf(scs []*Scenario) []string {
	out := make([]string, len(scs))
	for i, s := range scs {
		out[i] = s.Name
	}
	return out
}
