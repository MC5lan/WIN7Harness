package page

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// SPEC-022 AC-4：共享预算被定位/句柄捕获耗尽、尚未完成任何 actionability
// 采样时，仍应补一次只读归因，把裸 timeout 归类为 not_visible。
func TestProtocolActionabilityClassifiesAfterLocateBudgetExhausted(t *testing.T) {
	p, conn := newProtoPage(t, core.EngineOptions{})

	var delayed int32
	conn.mu.Lock()
	conn.matches[0]["visible"] = false
	conn.onCall = func(method string) {
		// DOM.describeNode 位于句柄捕获阶段：睡过 1s 总预算后捕获仍会完成，
		// 但阶段二开始时预算已过期，只有归因采样能给出 not_visible。
		if method == "DOM.describeNode" && atomic.CompareAndSwapInt32(&delayed, 0, 1) {
			time.Sleep(1100 * time.Millisecond)
		}
	}
	conn.mu.Unlock()

	err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Timeout: time.Second})
	if atomic.LoadInt32(&delayed) == 0 {
		t.Fatal("测试未在句柄捕获阶段耗尽预算")
	}
	if !core.IsCode(err, core.CodeNotVisible) {
		t.Fatalf("预算耗尽后应归因为 not_visible，实际 %v", err)
	}
}
