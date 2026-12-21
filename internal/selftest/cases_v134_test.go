package selftest

import "testing"

func TestM6SmokeCasesRegistered(t *testing.T) {
	cases := allCases()
	if len(cases) != 87 {
		t.Fatalf("自检用例数=%d，期望 87（M6 收尾后总数）", len(cases))
	}
	want := map[string]string{
		"ST86": "浏览器核心 M6 Trace 与视觉回归冒烟",
		"ST87": "浏览器核心 M6 录屏与失败自动归档冒烟",
	}
	for _, tc := range cases {
		if name, ok := want[tc.id]; ok {
			if tc.name != name || tc.run == nil {
				t.Fatalf("M6 冒烟用例注册异常：%+v", tc)
			}
			delete(want, tc.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("缺少 M6 冒烟用例注册：%v", want)
	}
}
