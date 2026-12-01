//go:build windows

package webchat

import (
	"win7harness/internal/agent"
)

func (b *Backend) usage() map[string]interface{} {
	if b.eng == nil {
		return map[string]interface{}{
			"ready": false,
			"note":  "尚未配置模型或当前会话没有可用引擎。",
		}
	}
	snap := b.eng.CostSnapshot()
	in, out, turns := b.eng.Usage()
	prefix, total := b.eng.PromptPrefixStats()
	return map[string]interface{}{
		"ready":         true,
		"model":         snap.Model,
		"turns":         turns,
		"tok_in":        in,
		"tok_out":       out,
		"cost":          snap.Cost,
		"cost_plain":    snap.CostPlain,
		"cached":        snap.Cached,
		"hit_rate":      snap.HitRate,
		"last_hit":      snap.LastHit,
		"fast_model":    snap.FastModel,
		"fast_turns":    snap.FastTurns,
		"fast_tok_in":   snap.FastTokIn,
		"fast_tok_out":  snap.FastTokOut,
		"fast_cost":     snap.FastCost,
		"sub_turns":     snap.SubTurns,
		"sub_tok_in":    snap.SubTokIn,
		"sub_tok_out":   snap.SubTokOut,
		"sub_cost":      snap.SubCost,
		"router_on":     snap.RouterOn,
		"prefix_chars":  prefix,
		"prefix_total":  total,
		"compact_count": b.eng.CompactCount(),
		"tool_stats":    toolStatsView(b.eng.ToolStats()),
		"break_line":    b.eng.BreakLine(),
		"throughput":    b.eng.Throughput(),
	}
}

func toolStatsView(stats []agent.ToolStat) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(stats))
	for _, st := range stats {
		out = append(out, map[string]interface{}{
			"name":     st.Name,
			"calls":    st.Calls,
			"fails":    st.Fails,
			"avg_ms":   st.Avg().Milliseconds(),
			"max_ms":   st.Max.Milliseconds(),
			"total_ms": st.Total.Milliseconds(),
		})
	}
	return out
}
