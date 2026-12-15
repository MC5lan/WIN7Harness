package page_test

import (
	"errors"
	"testing"
)

// chromiumRequirement 根据架构与运行时解析结果给出 skip/fail 原因。
//
// 抽取为纯函数：即使 Linux CI 没有 Chromium，也能断言“缺运行时跳过而不是失败”
// 的判定逻辑（SPEC-028 AC-7）。
func chromiumRequirement(goarch string, resolveErr error, require bool) (skipReason, failReason string) {
	if goarch != "amd64" {
		return "386 进程不提供 Chromium 109（ADR-008）", ""
	}
	if resolveErr != nil {
		if require {
			return "", "W7H_REQUIRE_BROWSER=1 但 Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：" + resolveErr.Error()
		}
		return "Chromium 109 运行时不可用（先运行 scripts\\fetch_chromium109.ps1）：" + resolveErr.Error(), ""
	}
	return "", ""
}

func TestChromiumRequirementSkipDecision(t *testing.T) {
	missing := errors.New("runtime missing")

	if skip, fail := chromiumRequirement("amd64", nil, false); skip != "" || fail != "" {
		t.Fatalf("amd64 有运行时应直接执行：skip=%q fail=%q", skip, fail)
	}
	if skip, fail := chromiumRequirement("amd64", nil, true); skip != "" || fail != "" {
		t.Fatalf("amd64 有运行时且强制要求时应直接执行：skip=%q fail=%q", skip, fail)
	}
	if skip, fail := chromiumRequirement("amd64", missing, false); skip == "" || fail != "" {
		t.Fatalf("amd64 缺运行时默认应 skip：skip=%q fail=%q", skip, fail)
	}
	if skip, fail := chromiumRequirement("amd64", missing, true); skip != "" || fail == "" {
		t.Fatalf("amd64 缺运行时且强制要求应 fail：skip=%q fail=%q", skip, fail)
	}
	if skip, fail := chromiumRequirement("386", nil, false); skip == "" || fail != "" {
		t.Fatalf("386 应 skip 而非 fail（ADR-008）：skip=%q fail=%q", skip, fail)
	}
}
