package selftest

import "testing"

// M4 收尾时总数 83；M5 新增 ST84/ST85 后本测试改为下限断言，精确总数见 cases_v133_test.go。
func TestM4SmokeCasesRegistered(t *testing.T) {
	cases := allCases()
	if len(cases) < 83 {
		t.Fatalf("自检用例数=%d，少于期望的 83（M4 收尾后总数）", len(cases))
	}
	want := map[string]string{
		"ST82": "浏览器核心 M4 HAR 与 Mock 冒烟",
		"ST83": "浏览器核心 M4 Auth 与离线仿真冒烟",
	}
	for _, tc := range cases {
		if name, ok := want[tc.id]; ok {
			if tc.name != name || tc.run == nil {
				t.Fatalf("M4 冒烟用例注册异常：%+v", tc)
			}
			delete(want, tc.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("缺少 M4 冒烟用例注册：%v", want)
	}
}
