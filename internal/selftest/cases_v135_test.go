package selftest

import "testing"

func TestM7SmokeCasesRegistered(t *testing.T) {
	cases := allCases()
	if len(cases) != 89 {
		t.Fatalf("自检用例数=%d，期望 89（M7 收尾后总数）", len(cases))
	}
	want := map[string]string{
		"ST88": "浏览器核心 M7 Runner 与报告冒烟",
		"ST89": "浏览器核心 M7 高层工具流程冒烟",
	}
	for _, tc := range cases {
		if name, ok := want[tc.id]; ok {
			if tc.name != name || tc.run == nil {
				t.Fatalf("M7 冒烟用例注册异常：%+v", tc)
			}
			delete(want, tc.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("缺少 M7 冒烟用例注册：%v", want)
	}
}
