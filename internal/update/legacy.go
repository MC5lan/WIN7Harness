package update

import "win7harness/internal/core"

// legacyMajor 是 1.0.0 版本收敛前的旧版本线。
//
// 1.0.0 发布后，GitHub 上可能还挂着迁移用的 3.x 影子 Release（让仍在使用
// 3.x 的老客户端能自动升级到 1.0.0）。1.x 客户端必须忽略 3.x 候选，否则会
// 被“更新”回旧版本线。3.x 迁移窗口结束后可删除此规则。
const legacyMajor = 3

// IsLegacyCandidate 报告 candidate 是否属于已退役的 3.x 版本线。
// 只有当前版本是 1.x 时才启用：仍停在 3.x 的老客户端必须能收到迁移更新。
func IsLegacyCandidate(current, candidate string) bool {
	curMaj, _, _, _, err := core.ParseVersion(current)
	if err != nil || curMaj != 1 {
		return false
	}
	candMaj, _, _, _, err := core.ParseVersion(candidate)
	if err != nil {
		return false
	}
	return candMaj == legacyMajor
}
