package selftest

import "testing"

// M6 收尾时总数 87；M7 新增 ST88/ST89 后本测试改为下限断言，精确总数见 cases_v135_test.go。
func TestM7SmokeCasesLowerBound(t *testing.T) {
	cases := allCases()
	if len(cases) < 87 {
		t.Fatalf("自检用例数=%d，少于期望的 87（M6 收尾后总数）", len(cases))
	}
}
