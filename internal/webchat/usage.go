//go:build windows

package webchat

import (
	"sort"
	"strings"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
)

func snapshotSessionStats(e *agent.Engine, prev *sessionUsageStats, now time.Time) *sessionUsageStats {
	if e == nil {
		return prev
	}
	snap := e.CostSnapshot()
	timing := e.TimingSnapshot()
	tools := e.ToolStats()
	curTotalTok := snap.TokIn + snap.TokOut + snap.FastTokIn + snap.FastTokOut + snap.SubTokIn + snap.SubTokOut
	curTotalCost := snap.Cost + snap.FastCost + snap.SubCost
	curTotalTurns := snap.Turns + snap.FastTurns + snap.SubTurns
	curCalls := timing.ModelCalls

	// 若引擎尚未产生新用量且已有历史统计，保留旧快照以免被空状态覆盖。
	if prev != nil && curTotalTok == 0 && curTotalTurns == 0 && timing.WallMs == 0 && len(tools) == 0 {
		return prev
	}

	daily := make(map[string]dailyUsageBucket)
	var prevTok, prevTurns, prevCalls int
	var prevCost float64
	if prev != nil {
		for k, v := range prev.Daily {
			daily[k] = v
		}
		prevTok = prev.TokIn + prev.TokOut + prev.FastTokIn + prev.FastTokOut + prev.SubTokIn + prev.SubTokOut
		prevCost = prev.Cost + prev.FastCost + prev.SubCost
		prevTurns = prev.Turns + prev.FastTurns + prev.SubTurns
		prevCalls = prev.Timing.ModelCalls
	}

	dTok := curTotalTok - prevTok
	if dTok < 0 {
		dTok = 0
	}
	dCost := curTotalCost - prevCost
	if dCost < 0 {
		dCost = 0
	}
	dTurns := curTotalTurns - prevTurns
	if dTurns < 0 {
		dTurns = 0
	}
	dCalls := curCalls - prevCalls
	if dCalls < 0 {
		dCalls = 0
	}

	if dTok > 0 || dCost > 0 || dTurns > 0 || dCalls > 0 {
		dayKey := now.Format("2006-01-02")
		b := daily[dayKey]
		b.Tokens += dTok
		b.CostUSD += dCost
		b.Turns += dTurns
		b.Calls += dCalls
		daily[dayKey] = b
	}

	ptools := make([]persistedToolStat, 0, len(tools))
	for _, st := range tools {
		ptools = append(ptools, persistedToolStat{
			Name:    st.Name,
			Calls:   st.Calls,
			Fails:   st.Fails,
			TotalMs: st.Total.Milliseconds(),
			MaxMs:   st.Max.Milliseconds(),
		})
	}

	return &sessionUsageStats{
		Model:         snap.Model,
		Turns:         snap.Turns,
		TokIn:         snap.TokIn,
		TokOut:        snap.TokOut,
		Cached:        snap.Cached,
		CacheW:        snap.CacheW,
		LastHit:       snap.LastHit,
		Cost:          snap.Cost,
		CostPlain:     snap.CostPlain,
		Precise:       snap.Precise,
		FastModel:     snap.FastModel,
		FastTurns:     snap.FastTurns,
		FastTokIn:     snap.FastTokIn,
		FastTokOut:    snap.FastTokOut,
		FastCost:      snap.FastCost,
		SubTurns:      snap.SubTurns,
		SubTokIn:      snap.SubTokIn,
		SubTokOut:     snap.SubTokOut,
		SubCost:       snap.SubCost,
		RouterOn:      snap.RouterOn,
		CompactCount:  e.CompactCount(),
		ContextWindow: e.ContextWindowValue(),
		Timing:        timing,
		ToolStats:     ptools,
		Daily:         daily,
	}
}

func (b *Backend) usage() map[string]interface{} {
	sessionCount := 0
	if b.store != nil {
		sessionCount = len(b.store.list())
	}
	if b.eng == nil {
		return map[string]interface{}{
			"ready":         false,
			"note":          "尚未配置模型或当前会话没有可用引擎。",
			"session_count": sessionCount,
		}
	}
	snap := b.eng.CostSnapshot()
	in, out, turns := b.eng.Usage()
	prefix, total := b.eng.PromptPrefixStats()
	price, precise := b.eng.PriceInfo()
	budget := b.eng.Budget()
	timing := b.eng.TimingSnapshot()
	analytics := b.eng.SessionAnalytics()

	rec := b.activeSession()
	sessID, sessTitle := "", ""
	if rec != nil {
		sessID = rec.ID
		sessTitle = rec.Title
	}

	tps := 0.0
	if timing.ModelOutMs > 0 && timing.ModelOutTokens > 0 {
		tps = float64(timing.ModelOutTokens) * 1000.0 / float64(timing.ModelOutMs)
	} else if timing.ModelMs > 0 && timing.ModelTokens > 0 {
		tps = float64(timing.ModelTokens) * 1000.0 / float64(timing.ModelMs)
	}

	tokenParts := buildSessionTokenParts(snap, analytics)
	curParts := buildCurrentContextParts(analytics)
	curTotal := analytics.SystemTokens + analytics.ToolDefTokens + analytics.Messages.TotalMsgTokens
	occPct := 0.0
	if analytics.ContextWindow > 0 {
		occPct = float64(curTotal) * 100.0 / float64(analytics.ContextWindow)
		if occPct > 100 {
			occPct = 100
		}
	}

	return map[string]interface{}{
		"ready":         true,
		"session_count": sessionCount,
		"session_id":    sessID,
		"session_title": sessTitle,
		"model":         snap.Model,
		"turns":         turns,
		"tok_in":        in,
		"tok_out":       out,
		"cost":          snap.Cost,
		"cost_plain":    snap.CostPlain,
		"precise":       snap.Precise,
		"cached":        snap.Cached,
		"cache_write":   snap.CacheW,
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
		"prefix_breaks": analytics.PrefixBreaks,
		"compact_count": b.eng.CompactCount(),
		"tool_stats":    toolStatsView(b.eng.ToolStats()),
		"break_line":    b.eng.BreakLine(),
		"throughput":    b.eng.Throughput(),
		"pricing": map[string]interface{}{
			"precise": precise,
			"in":      price.In,
			"out":     price.Out,
			"cached":  price.Cached,
		},
		"budget": map[string]interface{}{
			"limit_cost":   budget.LimitCost,
			"limit_tokens": budget.LimitTokens,
			"used_ratio":   budget.UsedRatio,
			"warn":         budget.Warn,
			"exceeded":     budget.Exceeded,
			"cost_usd":     budget.CostUSD,
		},
		"context_stats": map[string]interface{}{
			"user_inputs":   analytics.Messages.UserInputs,
			"steps":         analytics.Messages.Steps,
			"answers":       analytics.Messages.Answers,
			"skill_loads":   len(analytics.LoadedSkills),
			"loaded_skills": analytics.LoadedSkills,
			"file_reads":    analytics.Messages.FileReads,
			"file_writes":   analytics.Messages.FileWrites,
			"file_searches": analytics.Messages.FileSearches,
			"images":        analytics.Messages.Images,
			"tool_calls":    analytics.Messages.TotalToolCalls,
			"top_tools":     agent.SortNameCounts(analytics.Messages.ToolCounts),
			"command_runs":  analytics.Messages.CommandRuns,
			"top_commands":  agent.SortNameCounts(analytics.Messages.CommandCounts),
		},
		"token_parts": tokenParts,
		"current_context": map[string]interface{}{
			"total":           curTotal,
			"window":          analytics.ContextWindow,
			"limit":           analytics.ContextLimit,
			"occupancy_pct":   occPct,
			"parts":           curParts,
			"prompt_sections": analytics.PromptSections,
		},
		"timing": map[string]interface{}{
			"wall_ms":          timing.WallMs,
			"model_ms":         timing.ModelMs,
			"ttft_ms":          timing.TTFTMs,
			"gen_ms":           timing.GenMs,
			"reasoning_ms":     timing.ReasoningMs,
			"text_ms":          timing.TextMs,
			"tool_arg_ms":      timing.ToolArgMs,
			"tool_ms":          timing.ToolMs,
			"model_calls":      timing.ModelCalls,
			"reasoning_blocks": timing.ReasoningBlocks,
			"text_blocks":      timing.TextBlocks,
			"tool_arg_blocks":  timing.ToolArgBlocks,
			"tool_calls":       timing.ToolCalls,
			"model_tokens":     timing.ModelTokens,
			"slowest_model_ms": timing.SlowestModelMs,
			"tps":              tps,
			"spans":            timing.Spans,
		},
	}
}

type tokenPartView struct {
	Key   string `json:"key"`
	Value int    `json:"value"`
}

func buildSessionTokenParts(snap agent.CostSnapshot, an agent.SessionAnalytics) []tokenPartView {
	turns := snap.Turns
	if turns <= 0 {
		turns = 1
	}
	estSys := an.SystemTokens * turns
	estSchemas := an.ToolDefTokens * turns
	estUser := an.Messages.UserTokens
	estToolCalls := an.Messages.ToolCallTokens
	estReason := an.Messages.ReasoningTokens
	estAns := an.Messages.AnswerTokens

	if snap.TokIn > 0 {
		estIn := estSys + estSchemas + estUser + estToolCalls
		if estIn > 0 {
			scale := float64(snap.TokIn) / float64(estIn)
			estSys = int(float64(estSys)*scale + 0.5)
			estSchemas = int(float64(estSchemas)*scale + 0.5)
			estUser = int(float64(estUser)*scale + 0.5)
			estToolCalls = snap.TokIn - estSys - estSchemas - estUser
			if estToolCalls < 0 {
				estToolCalls = 0
			}
		} else {
			estSys = snap.TokIn
		}
	}

	if snap.TokOut > 0 {
		estOut := estReason + estAns
		if estOut > 0 {
			scale := float64(snap.TokOut) / float64(estOut)
			estReason = int(float64(estReason)*scale + 0.5)
			estAns = snap.TokOut - estReason
			if estAns < 0 {
				estAns = 0
			}
		} else {
			estAns = snap.TokOut
		}
	}

	return filterNonZeroParts([]tokenPartView{
		{Key: "system", Value: estSys},
		{Key: "tools_schema", Value: estSchemas},
		{Key: "user", Value: estUser},
		{Key: "tool_calls", Value: estToolCalls},
		{Key: "reasoning", Value: estReason},
		{Key: "answers", Value: estAns},
	})
}

func buildCurrentContextParts(an agent.SessionAnalytics) []tokenPartView {
	return filterNonZeroParts([]tokenPartView{
		{Key: "system", Value: an.SystemTokens},
		{Key: "tools_schema", Value: an.ToolDefTokens},
		{Key: "user", Value: an.Messages.UserTokens},
		{Key: "tool_calls", Value: an.Messages.ToolCallTokens},
		{Key: "answers", Value: an.Messages.AnswerTokens},
	})
}

func filterNonZeroParts(in []tokenPartView) []tokenPartView {
	out := make([]tokenPartView, 0, len(in))
	for _, p := range in {
		if p.Value > 0 {
			out = append(out, p)
		}
	}
	return out
}

func (b *Backend) usageOverview(rangeKey, coverage string) map[string]interface{} {
	rangeKey = strings.ToLower(strings.TrimSpace(rangeKey))
	switch rangeKey {
	case "today", "7d", "30d", "year", "all":
	default:
		rangeKey = "30d"
	}
	coverage = strings.ToLower(strings.TrimSpace(coverage))
	switch coverage {
	case "active", "archived", "all":
	default:
		coverage = "all"
	}

	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var windowStart time.Time
	switch rangeKey {
	case "today":
		windowStart = todayStart
	case "7d":
		windowStart = todayStart.AddDate(0, 0, -6)
	case "30d":
		windowStart = todayStart.AddDate(0, 0, -29)
	case "year":
		windowStart = time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, now.Location())
	}

	var records []sessionRecord
	if b.store != nil {
		records = b.store.listFull()
	}

	activeID := ""
	if rec := b.activeSession(); rec != nil {
		activeID = rec.ID
	}

	dayMap := make(map[string]*struct {
		Sessions int
		Tokens   int
		CostUSD  float64
	})
	addDay := func(dayKey string, tokens int, cost float64, addSess bool) {
		if dayKey == "" {
			return
		}
		d, ok := dayMap[dayKey]
		if !ok {
			d = &struct {
				Sessions int
				Tokens   int
				CostUSD  float64
			}{}
			dayMap[dayKey] = d
		}
		if addSess {
			d.Sessions++
		}
		d.Tokens += tokens
		d.CostUSD += cost
	}

	type groupAgg struct {
		Name     string
		Sessions int
		Tokens   int
		CostUSD  float64
	}
	type dayAgg struct {
		Sessions int
		Tokens   int
	}
	daysByGroup := make(map[string]map[string]*dayAgg)
	addDayGroup := func(grpName, dayKey string, tokens int, addSess bool) {
		if dayKey == "" {
			return
		}
		m, ok := daysByGroup[grpName]
		if !ok {
			m = make(map[string]*dayAgg)
			daysByGroup[grpName] = m
		}
		d, ok := m[dayKey]
		if !ok {
			d = &dayAgg{}
			m[dayKey] = d
		}
		if addSess {
			d.Sessions++
		}
		d.Tokens += tokens
	}
	groupMap := make(map[string]*groupAgg)
	toolAgg := make(map[string]struct {
		Count    int
		Sessions int
	})
	cmdAgg := make(map[string]struct {
		Count    int
		Sessions int
	})
	partTotals := make(map[string]int)

	var (
		sessionsTotal  int
		archivedCount  int
		scopedSessions int
		sumTokens      int
		sumTurns       int
		sumSteps       int
		sumCost        float64
		pricedSessions int
		usageSessions  int
		sumTokIn       int
		sumCached      int
		sumToolCalls   int
		sumToolsMs     int64
		sumWallMs      int64
		sumModelMs     int64
		sumTTFTMs      int64
		sumGenMs       int64
		sumReasonMs    int64
		sumTextMs      int64
		sumToolArgMs   int64
		sumModelCalls  int
		sumReasonBlk   int
		sumTextBlk     int
		sumToolArgBlk  int
		sumModelTok    int
		sumOutTok      int
		sumOutMs       int64
	)

	sessionCards := make([]map[string]interface{}, 0, len(records))
	defaultWin := core.SuggestModelCapabilities("", b.model).ContextWindow
	if defaultWin <= 0 {
		defaultWin = core.DefaultAutoContextWindow
	}

	for i := range records {
		rec := records[i]
		isCurrent := rec.ID == activeID
		if isCurrent && b.eng != nil {
			rec.Messages = b.eng.History()
			rec.Stats = snapshotSessionStats(b.eng, rec.Stats, now)
		}
		if rec.Updated.IsZero() {
			rec.Updated = now
		}
		created := rec.Created
		if created.IsZero() {
			created = rec.Updated
		}

		if coverage == "active" && rec.Archived {
			continue
		}
		if coverage == "archived" && !rec.Archived {
			continue
		}

		sessionsTotal++
		if rec.Archived {
			archivedCount++
		}

		grpName := strings.TrimSpace(rec.Group)
		if grpName == "" {
			grpName = "未分组"
		}

		an := agent.AnalyzeMessages(rec.Messages)
		st := rec.Stats
		var (
			sessTokens  int
			sessTokIn   int
			sessCached  int
			sessTurns   int
			sessCost    float64
			sessHasCost bool
			sessTiming  agent.TimingSnapshot
			sessWin     int
			sessParts   []tokenPartView
		)

		if st != nil && (st.TokIn+st.TokOut > 0 || st.Turns > 0 || st.Timing.WallMs > 0) {
			sessTokIn = st.TokIn + st.FastTokIn + st.SubTokIn
			sessCached = st.Cached
			sessTokens = st.TokIn + st.TokOut + st.FastTokIn + st.FastTokOut + st.SubTokIn + st.SubTokOut
			sessTurns = st.Turns
			sessCost = st.Cost + st.FastCost + st.SubCost
			sessHasCost = sessTokens > 0
			sessTiming = st.Timing
			sessWin = st.ContextWindow
			if sessWin <= 0 {
				sessWin = defaultWin
			}
			sessParts = buildOverviewSessionParts(st.TokIn, st.TokOut, an, st.Turns)
		} else {
			sessTokens = an.TotalMsgTokens
			sessTurns = an.UserInputs
			if sessTokens > 0 {
				inEst := an.UserTokens + an.ToolCallTokens
				outEst := an.AnswerTokens + an.ReasoningTokens
				sessCost = core.Cost(b.model, inEst, 0, outEst)
				sessHasCost = true
			}
			sessWin = defaultWin
			sessParts = filterNonZeroParts([]tokenPartView{
				{Key: "user", Value: an.UserTokens},
				{Key: "tool_calls", Value: an.ToolCallTokens},
				{Key: "reasoning", Value: an.ReasoningTokens},
				{Key: "answers", Value: an.AnswerTokens},
			})
		}

		if st != nil && len(st.Daily) > 0 {
			for dayKey, db := range st.Daily {
				addDay(dayKey, db.Tokens, db.CostUSD, true)
				addDayGroup(grpName, dayKey, db.Tokens, true)
			}
		} else if sessTokens > 0 || len(rec.Messages) > 0 {
			dayKey := rec.Updated.Format("2006-01-02")
			addDay(dayKey, sessTokens, sessCost, true)
			addDayGroup(grpName, dayKey, sessTokens, true)
		}

		if !windowStart.IsZero() && rec.Updated.Before(windowStart) {
			continue
		}

		scopedSessions++
		sumTokens += sessTokens
		sumTurns += sessTurns
		sumSteps += an.Steps
		if sessHasCost {
			sumCost += sessCost
			pricedSessions++
		}
		if sessTokens > 0 {
			usageSessions++
		}
		sumTokIn += sessTokIn
		sumCached += sessCached

		toolCalls := sessTiming.ToolCalls
		if toolCalls == 0 {
			toolCalls = an.TotalToolCalls
		}
		sumToolCalls += toolCalls
		sumToolsMs += sessTiming.ToolMs
		sumWallMs += sessTiming.WallMs
		sumModelMs += sessTiming.ModelMs
		sumTTFTMs += sessTiming.TTFTMs
		sumGenMs += sessTiming.GenMs
		sumReasonMs += sessTiming.ReasoningMs
		sumTextMs += sessTiming.TextMs
		sumToolArgMs += sessTiming.ToolArgMs
		sumModelCalls += sessTiming.ModelCalls
		sumReasonBlk += sessTiming.ReasoningBlocks
		sumTextBlk += sessTiming.TextBlocks
		sumToolArgBlk += sessTiming.ToolArgBlocks
		sumModelTok += sessTiming.ModelTokens
		sumOutTok += sessTiming.ModelOutTokens
		sumOutMs += sessTiming.ModelOutMs

		for _, p := range sessParts {
			partTotals[p.Key] += p.Value
		}

		ga, ok := groupMap[grpName]
		if !ok {
			ga = &groupAgg{Name: grpName}
			groupMap[grpName] = ga
		}
		ga.Sessions++
		ga.Tokens += sessTokens
		ga.CostUSD += sessCost

		for tname, cnt := range an.ToolCounts {
			ta := toolAgg[tname]
			ta.Count += cnt
			ta.Sessions++
			toolAgg[tname] = ta
		}
		for cname, cnt := range an.CommandCounts {
			ca := cmdAgg[cname]
			ca.Count += cnt
			ca.Sessions++
			cmdAgg[cname] = ca
		}

		toolNames := make([]string, 0, len(an.ToolCounts))
		for k := range an.ToolCounts {
			toolNames = append(toolNames, k)
		}
		sort.Strings(toolNames)
		cmdNames := make([]string, 0, len(an.CommandCounts))
		for k := range an.CommandCounts {
			cmdNames = append(cmdNames, k)
		}
		sort.Strings(cmdNames)

		sessionCards = append(sessionCards, map[string]interface{}{
			"id":             rec.ID,
			"title":          rec.Title,
			"group":          grpName,
			"archived":       rec.Archived,
			"current":        isCurrent,
			"updated":        rec.Updated.Format(time.RFC3339),
			"updated_ms":     rec.Updated.UnixMilli(),
			"created_day":    created.Format("2006-01-02"),
			"turns":          sessTurns,
			"steps":          an.Steps,
			"tokens":         sessTokens,
			"cost_usd":       sessCost,
			"context_total":  an.TotalMsgTokens,
			"context_window": sessWin,
			"parts":          sessParts,
			"last_user":      an.LastUser,
			"tools":          toolNames,
			"commands":       cmdNames,
		})
	}

	cacheHit := 0.0
	if sumTokIn > 0 {
		cacheHit = float64(sumCached) * 100.0 / float64(sumTokIn)
		if cacheHit > 100 {
			cacheHit = 100
		}
	}
	tps := 0.0
	// 优先用"实际流出的思考+正文 token / 思考+输出耗时"；服务端 usage 常漏掉 reasoning，
	// 旧口径（completion_tokens/整轮耗时）会把本地模型显示成个位数 tok/s。
	if sumOutMs > 0 && sumOutTok > 0 {
		tps = float64(sumOutTok) * 1000.0 / float64(sumOutMs)
	} else if sumModelMs > 0 && sumModelTok > 0 {
		tps = float64(sumModelTok) * 1000.0 / float64(sumModelMs)
	}

	aggTokenParts := make([]tokenPartView, 0, 6)
	for _, key := range []string{"system", "tools_schema", "user", "tool_calls", "reasoning", "answers"} {
		if v := partTotals[key]; v > 0 {
			aggTokenParts = append(aggTokenParts, tokenPartView{Key: key, Value: v})
		}
	}

	groups := make([]map[string]interface{}, 0, len(groupMap))
	for _, g := range groupMap {
		groups = append(groups, map[string]interface{}{
			"name":     g.Name,
			"sessions": g.Sessions,
			"tokens":   g.Tokens,
			"cost_usd": g.CostUSD,
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		ti, tj := groups[i]["tokens"].(int), groups[j]["tokens"].(int)
		if ti == tj {
			return groups[i]["name"].(string) < groups[j]["name"].(string)
		}
		return ti > tj
	})

	toolsList := sortAggTally(toolAgg)
	cmdsList := sortAggTally(cmdAgg)

	daysList := make([]map[string]interface{}, 0, len(dayMap))
	for k, d := range dayMap {
		daysList = append(daysList, map[string]interface{}{
			"key":      k,
			"sessions": d.Sessions,
			"tokens":   d.Tokens,
			"cost_usd": d.CostUSD,
		})
	}
	sort.Slice(daysList, func(i, j int) bool {
		return daysList[i]["key"].(string) < daysList[j]["key"].(string)
	})

	daysByGroupOut := make(map[string][]map[string]interface{}, len(daysByGroup))
	for g, m := range daysByGroup {
		list := make([]map[string]interface{}, 0, len(m))
		for dayKey, d := range m {
			list = append(list, map[string]interface{}{
				"day":      dayKey,
				"sessions": d.Sessions,
				"tokens":   d.Tokens,
			})
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i]["day"].(string) < list[j]["day"].(string)
		})
		daysByGroupOut[g] = list
	}

	return map[string]interface{}{
		"range":    rangeKey,
		"coverage": coverage,
		"today":    now.Format("2006-01-02"),
		"year":     now.Year(),
		"summary": map[string]interface{}{
			"sessions":        scopedSessions,
			"sessions_total":  sessionsTotal,
			"archived_count":  archivedCount,
			"tokens":          sumTokens,
			"turns":           sumTurns,
			"steps":           sumSteps,
			"cost_usd":        sumCost,
			"priced_sessions": pricedSessions,
			"usage_sessions":  usageSessions,
			"cache_hit":       cacheHit,
			"tool_calls":      sumToolCalls,
			"tools_ms":        sumToolsMs,
			"wall_ms":         sumWallMs,
			"model_calls":     sumModelCalls,
		},
		"token_parts": aggTokenParts,
		"timing": map[string]interface{}{
			"wall_ms":          sumWallMs,
			"model_ms":         sumModelMs,
			"ttft_ms":          sumTTFTMs,
			"gen_ms":           sumGenMs,
			"reasoning_ms":     sumReasonMs,
			"text_ms":          sumTextMs,
			"tool_arg_ms":      sumToolArgMs,
			"tool_ms":          sumToolsMs,
			"model_calls":      sumModelCalls,
			"reasoning_blocks": sumReasonBlk,
			"text_blocks":      sumTextBlk,
			"tool_arg_blocks":  sumToolArgBlk,
			"tool_calls":       sumToolCalls,
			"tps":              tps,
		},
		"groups":        groups,
		"tools":         toolsList,
		"commands":      cmdsList,
		"days":          daysList,
		"days_by_group": daysByGroupOut,
		"sessions":      sessionCards,
	}
}

func buildOverviewSessionParts(tokIn, tokOut int, an agent.MessageAnalytics, turns int) []tokenPartView {
	if turns <= 0 {
		turns = 1
	}
	estUser := an.UserTokens
	estToolCalls := an.ToolCallTokens
	estReason := an.ReasoningTokens
	estAns := an.AnswerTokens
	estSys := 0

	if tokIn > 0 {
		msgIn := estUser + estToolCalls
		if msgIn < tokIn {
			estSys = tokIn - msgIn
		} else if msgIn > 0 {
			scale := float64(tokIn) / float64(msgIn)
			estUser = int(float64(estUser)*scale + 0.5)
			estToolCalls = tokIn - estUser
			if estToolCalls < 0 {
				estToolCalls = 0
			}
		} else {
			estSys = tokIn
		}
	}
	if tokOut > 0 {
		msgOut := estReason + estAns
		if msgOut > 0 {
			scale := float64(tokOut) / float64(msgOut)
			estReason = int(float64(estReason)*scale + 0.5)
			estAns = tokOut - estReason
			if estAns < 0 {
				estAns = 0
			}
		} else {
			estAns = tokOut
		}
	}

	return filterNonZeroParts([]tokenPartView{
		{Key: "system", Value: estSys},
		{Key: "user", Value: estUser},
		{Key: "tool_calls", Value: estToolCalls},
		{Key: "reasoning", Value: estReason},
		{Key: "answers", Value: estAns},
	})
}

func sortAggTally(m map[string]struct {
	Count    int
	Sessions int
}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(m))
	for name, v := range m {
		out = append(out, map[string]interface{}{
			"name":     name,
			"count":    v.Count,
			"sessions": v.Sessions,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		ci, cj := out[i]["count"].(int), out[j]["count"].(int)
		if ci == cj {
			return out[i]["name"].(string) < out[j]["name"].(string)
		}
		return ci > cj
	})
	return out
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
