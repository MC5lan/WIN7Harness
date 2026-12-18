package selftest

import "testing"

func TestM3SmokeCasesRegistered(t *testing.T) {
	cases := allCases()
	if len(cases) < 81 {
		t.Fatalf("自检用例数=%d，期望至少 81（现有 79 + M3 ST80/ST81）", len(cases))
	}
	want := map[string]string{
		"ST80": "浏览器核心 M3 截图与 PDF 冒烟",
		"ST81": "浏览器核心 M3 上传与下载冒烟",
	}
	for _, tc := range cases {
		if name, ok := want[tc.id]; ok {
			if tc.name != name || tc.run == nil {
				t.Fatalf("M3 冒烟用例注册异常：%+v", tc)
			}
			delete(want, tc.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("缺少 M3 冒烟用例注册：%v", want)
	}
}
