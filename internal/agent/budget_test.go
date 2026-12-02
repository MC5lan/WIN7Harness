package agent

import (
	"math"
	"testing"

	"win7harness/internal/llm"
)

func TestCalcBudgetNoLimit(t *testing.T) {
	bs := calcBudget(1000, 0, 500, 2, 1.0, 2.0, 0, 0, true)
	if bs.Exceeded || bs.Warn {
		t.Fatalf("未设限额时不应告警: %+v", bs)
	}
	if bs.CostUSD <= 0 {
		t.Fatalf("应按单价算出费用，实际 %v", bs.CostUSD)
	}
	if bs.TokIn+bs.TokOut != 1500 || bs.Turns != 2 {
		t.Fatalf("用量统计错误: %+v", bs)
	}
}

func TestCalcBudgetCostExceeded(t *testing.T) {
	// 单价 10 美元/百万 token，用 1M 输入 = 10 美元，上限 5
	bs := calcBudget(1_000_000, 0, 0, 3, 10, 0, 5, 0, true)
	if !bs.Exceeded {
		t.Fatalf("应判定超限: %+v", bs)
	}
	if bs.Reason == "" {
		t.Fatal("超限时应给出原因")
	}
}

func TestCalcBudgetTokenWarnThenExceed(t *testing.T) {
	warn := calcBudget(850, 0, 0, 1, 0, 0, 0, 1000, true)
	if !warn.Warn || warn.Exceeded {
		t.Fatalf("85%% 应为提醒不超限: %+v", warn)
	}
	over := calcBudget(1000, 0, 0, 1, 0, 0, 0, 1000, true)
	if !over.Exceeded {
		t.Fatalf("100%% 应超限: %+v", over)
	}
}

func TestEngineBudgetUsesSnapshot(t *testing.T) {
	e := &Engine{PriceIn: 10, PriceOut: 20}
	e.SetBudgetLimits(5, 1000, true)
	e.addUsage(llm.Usage{PromptTokens: 850, CompletionTokens: 50, TotalTokens: 900})
	bs := e.Budget()
	if bs.LimitCost != 5 || bs.LimitTokens != 1000 || !bs.Warn {
		t.Fatalf("预算快照未生效：%+v", bs)
	}
	e.SetBudgetLimits(0, 0, false)
	if bs = e.Budget(); bs.LimitCost != 0 || bs.LimitTokens != 0 {
		t.Fatalf("预算关闭未生效：%+v", bs)
	}
}

func TestBudgetMatchesCostSnapshotWithCustomPrice(t *testing.T) {
	e := New(nil, "main-model", t.TempDir())
	e.PriceIn = 10
	e.PriceOut = 20
	e.FastModel = "fast-model"
	e.tokIn = 1_000_000
	e.tokCached = 500_000
	e.fastTokIn = 1_000_000
	e.fastTokOut = 1_000_000
	e.fastTurns = 1
	e.subTokIn = 1_000_000
	e.subTurns = 1

	budget := e.Budget()
	cost := e.CostSnapshot()
	want := cost.Cost + cost.FastCost + cost.SubCost
	if math.Abs(budget.CostUSD-want) > 1e-9 {
		t.Fatalf("预算与成本看板不一致：budget=%.6f cost=%.6f (main=%.6f fast=%.6f sub=%.6f)",
			budget.CostUSD, want, cost.Cost, cost.FastCost, cost.SubCost)
	}
}

func TestCalcBudgetWarnDisabled(t *testing.T) {
	bs := calcBudget(1000, 0, 0, 1, 0, 0, 0, 1000, false)
	if bs.Warn {
		t.Fatal("关闭提醒后不应产生 warn")
	}
	if !bs.Exceeded {
		t.Fatal("超限判定不应受提醒开关影响")
	}
}
