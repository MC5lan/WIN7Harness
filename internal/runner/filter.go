package runner

import (
	"strings"

	"win7harness/internal/browser/core"
)

func hasAnyTag(sc *Scenario, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, t := range want {
		for _, st := range sc.Tags {
			if strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(st)) {
				return true
			}
		}
	}
	return false
}

func hasExcludedTag(sc *Scenario, exclude []string) bool {
	for _, t := range exclude {
		for _, st := range sc.Tags {
			if strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(st)) {
				return true
			}
		}
	}
	return false
}

// FilterScenarios 按标签与分片筛选场景（SPEC-073，FR-7.1 M7-03）。
//
// 标签：include 为空表示不过滤；多个 include 为 OR；exclude 任一命中即排除。
// 分片：shardTotal<=0 表示不分片（shardIndex 必须为 0 或 1）；分片在标签过滤后的
// 顺序列表上按 `idx % total == shardIndex-1` 选择（1 基、稳定）。
func FilterScenarios(scenarios []*Scenario, tags, excludeTags []string, shardIndex, shardTotal int) ([]*Scenario, error) {
	if shardTotal < 0 || shardTotal > 1000 {
		return nil, core.NewInvalidScenario("filter", "shard total 必须在 0..1000 之间")
	}
	if shardTotal == 0 {
		if shardIndex != 0 && shardIndex != 1 {
			return nil, core.NewInvalidScenario("filter", "未启用分片时 shard index 必须为 0 或 1")
		}
	} else if shardIndex < 1 || shardIndex > shardTotal {
		return nil, core.NewInvalidScenario("filter", "shard index 必须在 1..total 之间")
	}
	filtered := make([]*Scenario, 0, len(scenarios))
	for _, sc := range scenarios {
		if sc == nil {
			continue
		}
		if !hasAnyTag(sc, tags) || hasExcludedTag(sc, excludeTags) {
			continue
		}
		filtered = append(filtered, sc)
	}
	if shardTotal <= 1 {
		return filtered, nil
	}
	out := make([]*Scenario, 0, len(filtered))
	for i, sc := range filtered {
		if i%shardTotal == shardIndex-1 {
			out = append(out, sc)
		}
	}
	return out, nil
}
