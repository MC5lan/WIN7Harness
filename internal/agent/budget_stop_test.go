package agent

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// 预算超限停止时必须同时发 budget 和终止性 status；只发 budget 会让
// 不认识该事件的消费者一直停在“生成中”。
func TestBudgetStopEmitsTerminalStatus(t *testing.T) {
	e := New(nil, "test-model", t.TempDir())
	e.PriceIn = 1
	e.PriceOut = 1
	e.MaxCost = 0.001
	e.tokIn = 1_000_000

	var mu sync.Mutex
	var kinds, texts []string
	e.Emit = func(ev Event) {
		mu.Lock()
		kinds = append(kinds, ev.Kind)
		texts = append(texts, ev.Text)
		mu.Unlock()
	}

	e.Send("触发预算停止")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && e.Running() {
		time.Sleep(10 * time.Millisecond)
	}
	if e.Running() {
		t.Fatal("预算超限后引擎仍在运行")
	}

	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, "budget") {
		t.Fatalf("缺少 budget 事件：%v", kinds)
	}
	if !strings.Contains(joined, "status") {
		t.Fatalf("缺少终止性 status 事件：%v", kinds)
	}
	found := false
	for _, text := range texts {
		if strings.Contains(text, "预算") || strings.Contains(text, "已停止") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("终止事件没有可读原因：%v", texts)
	}
}
