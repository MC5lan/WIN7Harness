package agent

import (
	"testing"

	"win7harness/internal/llm"
)

func TestSubUsageNotDoubleCounted(t *testing.T) {
	e := New(nil, "main-model", t.TempDir())
	e.absorbSubUsage(llm.Usage{PromptTokens: 100, CompletionTokens: 50}, 0, 0, 2)

	// 主账本只统计主对话；子代理应只进子桶。
	if in, out, turns := e.Usage(); in != 0 || out != 0 || turns != 0 {
		t.Fatalf("子代理混入主账本：in=%d out=%d turns=%d", in, out, turns)
	}
	if in, out, turns := e.SubUsage(); in != 100 || out != 50 || turns != 2 {
		t.Fatalf("子桶统计错误：in=%d out=%d turns=%d", in, out, turns)
	}

	bs := e.Budget()
	if bs.TokIn != 100 || bs.TokOut != 50 || bs.Turns != 2 {
		t.Fatalf("预算汇总重复计入子代理：%+v", bs)
	}
	cs := e.CostSnapshot()
	if cs.TokIn != 0 || cs.TokOut != 0 || cs.SubTokIn != 100 || cs.SubTokOut != 50 || cs.SubTurns != 2 {
		t.Fatalf("成本看板重复计入子代理：%+v", cs)
	}
}
