package agent

import (
	"testing"
	"time"

	"win7harness/internal/llm"
)

func TestResetClearsAllComponentState(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.Messages = []llm.Message{{Role: "user", Content: "x"}}
	e.running = true
	e.pendingImgs = []string{"data:image/png;base64,xx"}
	e.wroteThisTurn = true
	e.changedPaths = map[string]bool{"a.go": true}
	e.writeUntracked = true
	e.autoVerifyTrusted = true
	e.compactFailUntil = time.Now().Add(time.Minute)
	e.tokIn, e.tokOut, e.turns = 1, 2, 3
	e.tokCached, e.tokCacheW = 4, 5
	e.fastTokIn, e.fastTokOut, e.fastTurns = 6, 7, 8
	e.subTokIn, e.subTokOut, e.subTurns = 9, 10, 11
	e.subFastTokIn, e.subFastTokOut = 12, 13
	e.tokenBias, e.tokenSamples = 1.2, 3
	e.toolStats = map[string]*ToolStat{"x": {Name: "x"}}
	e.toolTotalMs, e.modelTotalMs, e.modelTokens, e.slowestModelMs = 1, 2, 3, 4
	e.toolsKey, e.toolsCache = "k", []llm.ToolDef{{Type: "function"}}
	e.extraTools = map[string]bool{"x": true}
	e.loadedSkills = map[string]bool{"s": true}
	e.activeSkill, e.activeBody = "s", "body"
	e.promptStats = []PromptSection{{ID: "x"}}
	e.promptTotal, e.prefixChars, e.prefixBreaks = 1, 2, 3
	e.promptPrefixHash, e.lastPrompt = "h", "p"
	e.ctxMsgs, e.ctxChars, e.ctxTokens = 1, 2, 3
	e.ctxAt = time.Now()
	e.turnLog = &TurnLog{}
	e.board = &TaskBoard{}

	e.Reset()

	if len(e.Messages) != 0 || e.running || e.cancel != nil {
		t.Fatalf("session state not cleared: %v", &e.sessionState)
	}
	if len(e.pendingImgs) != 0 {
		t.Fatalf("pending images not cleared: %v", e.pendingImgs)
	}
	if e.wroteThisTurn || e.changedPaths != nil || e.writeUntracked || e.autoVerifyTrusted || !e.compactFailUntil.IsZero() {
		t.Fatalf("turn state not cleared: %v", &e.turnState)
	}
	if e.tokIn+e.tokOut+e.turns+e.tokCached+e.tokCacheW+e.fastTokIn+e.fastTokOut+e.fastTurns+
		e.subTokIn+e.subTokOut+e.subTurns+e.subFastTokIn+e.subFastTokOut != 0 {
		t.Fatalf("usage ledger not cleared: %v", &e.usageLedger)
	}
	if e.tokenBias != 0 || e.tokenSamples != 0 {
		t.Fatalf("token calibration not cleared: %v", &e.usageLedger)
	}
	if e.toolStats != nil || e.toolTotalMs != 0 || e.modelTotalMs != 0 || e.modelTokens != 0 || e.slowestModelMs != 0 {
		t.Fatalf("tool stats not cleared: %v", &e.toolStatsState)
	}
	if e.toolsKey != "" || e.toolsCache != nil || e.extraTools != nil {
		t.Fatalf("tool cache not cleared: %v", &e.toolCacheState)
	}
	if e.loadedSkills != nil || e.activeSkill != "" || e.activeBody != "" {
		t.Fatalf("skill state not cleared: %v", &e.skillState)
	}
	if e.promptStats != nil || e.promptTotal != 0 || e.lastPrompt != "" || e.promptPrefixHash != "" || e.prefixBreaks != 0 {
		t.Fatalf("prompt state not cleared: %v", &e.promptState)
	}
	if !e.ctxAt.IsZero() || e.ctxMsgs != 0 || e.ctxChars != 0 || e.ctxTokens != 0 {
		t.Fatalf("context cache not cleared: %v", &e.contextCacheState)
	}
	if e.turnLog != nil {
		t.Fatal("turn log not cleared")
	}
	if e.board != nil {
		t.Fatal("task board not cleared")
	}
}
