package selftest

import "testing"

// M5 收尾时总数 85；M6 新增 ST86/ST87 后本测试改为下限断言，精确总数见 cases_v134_test.go。
func TestM5SmokeCasesRegistered(t *testing.T) {
	cases := allCases()
	if len(cases) < 85 {
		t.Fatalf("自检用例数=%d，少于期望的 85（M5 收尾后总数）", len(cases))
	}
	want := map[string]string{
		"ST84": "浏览器核心 M5 存储态复用冒烟",
		"ST85": "浏览器核心 M5 仿真与权限冒烟",
	}
	for _, tc := range cases {
		if name, ok := want[tc.id]; ok {
			if tc.name != name || tc.run == nil {
				t.Fatalf("M5 冒烟用例注册异常：%+v", tc)
			}
			delete(want, tc.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("缺少 M5 冒烟用例注册：%v", want)
	}
}
