package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

// 错误文案只应出现一条"建议"（timeout 包 not_visible 时不要重复）。
func TestErrorMessageNoDuplicateHint(t *testing.T) {
	eng, _ := newFastEngine(t)
	defer eng.Close(context.Background())
	page := newPage(t, eng)
	err := page.Locator("#gone").Click(context.Background(), core.ActionOptions{Timeout: 30 * time.Millisecond})
	if err == nil {
		t.Fatal("应超时")
	}
	msg := err.Error()
	if n := strings.Count(msg, "建议："); n != 1 {
		t.Fatalf("建议应只出现一次，实际 %d 次：%s", n, msg)
	}
	if !strings.Contains(msg, "not_visible") {
		t.Fatalf("文案应保留底层原因：%s", msg)
	}
}
