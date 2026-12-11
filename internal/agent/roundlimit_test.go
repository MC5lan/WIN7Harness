package agent

import "testing"

func TestRoundLimitDefaults(t *testing.T) {
	e := &Engine{}
	if got := e.roundLimit(); got != DefaultToolRounds {
		t.Fatalf("默认轮数上限 = %d，want %d", got, DefaultToolRounds)
	}
	e.MaxToolRounds = 7
	if got := e.roundLimit(); got != 7 {
		t.Fatalf("用户上限 = %d，want 7", got)
	}
	e.maxRound = 3
	if got := e.roundLimit(); got != 3 {
		t.Fatalf("子代理上限 = %d，want 3", got)
	}
}

func TestRoundLimitUsesTokenBudget(t *testing.T) {
	e := &Engine{BudgetTokens: 100000}
	if got := e.roundLimit(); got != 12 {
		t.Fatalf("10 万 token 预算应约 12 轮，got=%d", got)
	}
	// 已有历史样本时按实际平均每轮消耗计算：40000/4 = 10000 token/轮，
	// 剩余 60000 token -> 6 轮。
	e.tokIn, e.tokOut, e.turns = 40000, 0, 4
	if got := e.roundLimit(); got != 6 {
		t.Fatalf("按历史均值应约 6 轮，got=%d", got)
	}
	e.BudgetTokens = 0
	if got := e.roundLimit(); got != DefaultToolRounds {
		t.Fatalf("无预算时应回落到硬上限，got=%d", got)
	}
}

func TestEnforceRoundLimitStopsWithoutDialog(t *testing.T) {
	e := &Engine{BudgetTokens: 8000}
	e.Confirm = func(title, detail string) bool {
		t.Fatalf("轮次上限不应再弹窗：%s / %s", title, detail)
		return true
	}
	if e.enforceRoundLimit(1) {
		t.Fatal("预算允许 1 轮时，round=1 应停止")
	}
}

func TestDefaultToolRoundsAndMidRunNotice(t *testing.T) {
	if DefaultToolRounds != 40 {
		t.Fatalf("DefaultToolRounds = %d，want 40", DefaultToolRounds)
	}
	var events []Event
	e := &Engine{
		MaxToolRounds: 20,
		Emit: func(ev Event) {
			events = append(events, ev)
		},
	}
	if !e.enforceRoundLimit(10) {
		t.Fatal("round=10 < limit=20 应继续")
	}
	if len(events) != 1 || events[0].Kind != "notice" {
		t.Fatalf("expected 1 mid-run notice at round 10, got %+v", events)
	}
	if e.enforceRoundLimit(20) {
		t.Fatal("round=20 == limit=20 应停止")
	}
}
