package agent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/llm"
)

type steerEventLog struct {
	mu     sync.Mutex
	events []Event
}

func (l *steerEventLog) add(ev Event) {
	l.mu.Lock()
	l.events = append(l.events, ev)
	l.mu.Unlock()
}

func (l *steerEventLog) snapshot() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Event, len(l.events))
	copy(out, l.events)
	return out
}

func (l *steerEventLog) waitFor(t *testing.T, timeout time.Duration, pred func([]Event) bool) []Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		evs := l.snapshot()
		if pred(evs) {
			return evs
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待事件超时，已收到：%+v", evs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitDone(t *testing.T, ch <-chan struct{}, timeout time.Duration) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatal("等待引擎收尾超时")
	}
}

// 输出到 30% 左右时插话：旧流必须被取消、截断草稿入历史、新请求带插话指令、事件带新旧 turn_id。
func TestSteerInterruptsStreamAndContinuesWithDraft(t *testing.T) {
	dir := t.TempDir()
	firstCanceled := make(chan struct{})
	var reqMu sync.Mutex
	var bodies []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		reqMu.Lock()
		bodies = append(bodies, string(body))
		n := len(bodies)
		reqMu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		if n == 1 {
			// 先吐出两句草稿，然后一直挂起等客户端取消（模拟很慢的长回答）。
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"草稿一"},"finish_reason":null}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"草稿二"},"finish_reason":null}]}`+"\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
			close(firstCanceled)
			return
		}
		// 第二轮：按插话修正方向后的回答。
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"已按插话修正"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer srv.Close()

	e := New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", dir)
	log := &steerEventLog{}
	e.Emit = log.add
	done := make(chan struct{})
	var doneOnce sync.Once
	e.OnRunDone = func() { doneOnce.Do(func() { close(done) }) }

	e.Send("写一篇文章")
	// 等两句草稿都通过事件流出，再插话（确定性拿到完整的 30% 草稿）。
	evs := log.waitFor(t, 5*time.Second, func(evs []Event) bool {
		got := ""
		for _, ev := range evs {
			if ev.Kind == "content" && ev.TurnID == "t1" {
				got += ev.Text
			}
		}
		return got == "草稿一草稿二"
	})
	if e.CurrentTurnID() != "t1" {
		t.Fatalf("首个 turn_id 应为 t1，实际 %q", e.CurrentTurnID())
	}

	res := e.Steer("改成三条要点", nil)
	if res.Status != SteerAccepted {
		t.Fatalf("插话应被接受，实际 status=%v", res.Status)
	}
	if res.TurnID != "t1" || res.NewTurnID == "" || res.NewTurnID == res.TurnID {
		t.Fatalf("turn_id 不符合预期：%+v", res)
	}
	waitDone(t, done, 5*time.Second)
	select {
	case <-firstCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("旧的上游请求没有被取消")
	}

	// 历史：user → assistant(interrupted 草稿) → user(steer) → assistant(最终回答)
	hist := e.History()
	if len(hist) != 4 {
		t.Fatalf("历史条数应为 4，实际 %d：%+v", len(hist), hist)
	}
	if hist[0].Role != "user" || hist[0].Content != "写一篇文章" {
		t.Fatalf("hist[0] 不对：%+v", hist[0])
	}
	if hist[1].Role != "assistant" || hist[1].Content != "草稿一草稿二" || !hist[1].Interrupted {
		t.Fatalf("截断草稿未按预期入历史：%+v", hist[1])
	}
	if hist[2].Role != "user" || hist[2].Content != "改成三条要点" || !hist[2].Steer {
		t.Fatalf("插话消息未按预期入历史：%+v", hist[2])
	}
	if hist[3].Role != "assistant" || hist[3].Content != "已按插话修正" || hist[3].Interrupted {
		t.Fatalf("最终回答不对：%+v", hist[3])
	}

	// 第二轮请求体：带插话指令与草稿，不带本地标记。
	reqMu.Lock()
	if len(bodies) != 2 {
		reqMu.Unlock()
		t.Fatalf("应有 2 次上游请求，实际 %d", len(bodies))
	}
	second := bodies[1]
	reqMu.Unlock()
	if !strings.Contains(second, llm.SteerInstruction) || !strings.Contains(second, "改成三条要点") {
		t.Fatalf("第二轮请求缺少插话指令/原文：%s", second)
	}
	if !strings.Contains(second, "草稿一草稿二") {
		t.Fatalf("第二轮请求缺少截断草稿：%s", second)
	}
	if strings.Contains(second, "is_steer") || strings.Contains(second, "interrupted") {
		t.Fatalf("发往模型的请求泄漏了本地标记：%s", second)
	}

	// 事件顺序：旧 turn 的中断事件之后，不再有任何旧 turn 的流式帧；turn_end 只发一次。
	evs = log.snapshot()
	interruptAt := -1
	turnEnds := 0
	for i, ev := range evs {
		if ev.Kind == "turn_interrupted" {
			if interruptAt >= 0 {
				t.Fatalf("turn_interrupted 出现多次：%+v", evs)
			}
			interruptAt = i
			if ev.TurnID != "t1" || ev.NewTurnID != res.NewTurnID {
				t.Fatalf("turn_interrupted 的 turn_id 不对：%+v", ev)
			}
			if ev.Partial != "草稿一草稿二" || ev.SteerText != "改成三条要点" || ev.Reason != "steered" {
				t.Fatalf("turn_interrupted 载荷不对：%+v", ev)
			}
		}
		if ev.Kind == "turn_end" {
			turnEnds++
			if ev.TurnID != res.NewTurnID {
				t.Fatalf("turn_end 应属于新 turn：%+v", ev)
			}
		}
	}
	if interruptAt < 0 {
		t.Fatalf("没有收到 turn_interrupted：%+v", evs)
	}
	if turnEnds != 1 {
		t.Fatalf("turn_end 应只发一次，实际 %d：%+v", turnEnds, evs)
	}
	for i := interruptAt + 1; i < len(evs); i++ {
		ev := evs[i]
		if ev.TurnID == "t1" && (ev.Kind == "content" || ev.Kind == "reasoning") {
			t.Fatalf("中断事件之后仍收到旧 turn 的流式帧：%+v", ev)
		}
		if ev.Kind == "status" && strings.Contains(ev.Text, "已停止") {
			t.Fatalf("插话不应发“已停止”状态：%+v", ev)
		}
	}
	hasNewContent := false
	for _, ev := range evs {
		if ev.Kind == "content" && ev.TurnID == res.NewTurnID && ev.Text == "已按插话修正" {
			hasNewContent = true
		}
	}
	if !hasNewContent {
		t.Fatalf("新 turn 的正文事件缺少 turn_id=%s：%+v", res.NewTurnID, evs)
	}

	// 结束后再插话必须返回 NotRunning，交给上层降级为普通新消息。
	if r2 := e.Steer("再来一条", nil); r2.Status != SteerNotRunning {
		t.Fatalf("结束后插话应为 SteerNotRunning，实际 %v", r2.Status)
	}
	// 空内容。
	if r3 := e.Steer("   ", nil); r3.Status != SteerEmpty {
		t.Fatalf("空插话应为 SteerEmpty，实际 %v", r3.Status)
	}
}

// 正常流式完成（不带插话）的行为回归：只发一次 turn_end，历史正常。
func TestNormalStreamCompletesWithoutSteer(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"完整回答"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	e := New(llm.New(srv.URL, "", "m", 5*time.Second), "m", dir)
	log := &steerEventLog{}
	e.Emit = log.add
	done := make(chan struct{})
	var once sync.Once
	e.OnRunDone = func() { once.Do(func() { close(done) }) }
	e.Send("你好")
	waitDone(t, done, 5*time.Second)
	evs := log.snapshot()
	ends := 0
	for _, ev := range evs {
		if ev.Kind == "turn_end" {
			ends++
		}
		if ev.TurnID != "t1" {
			t.Fatalf("事件应统一带 turn_id=t1：%+v", ev)
		}
	}
	if ends != 1 {
		t.Fatalf("turn_end 应只发一次，实际 %d：%+v", ends, evs)
	}
	hist := e.History()
	if len(hist) != 2 || hist[1].Content != "完整回答" || hist[1].Interrupted || hist[1].Steer {
		t.Fatalf("普通完成的历史不对：%+v", hist)
	}
}

// 确定性覆盖竞态分支：旧 turn 在 loop 内已经自然完成（loopEndDone），但插话在
// runAsync 收尾前到达。此时旧回答保持完整、不标截断，插话作为紧随其后的新一轮。
func TestAfterLoopRaceNaturalEndWithPendingSteer(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	var events []Event
	e.Emit = func(ev Event) { events = append(events, ev) }
	e.mu.Lock()
	e.running = true
	e.turnID = "t1"
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{
		text:      "再补一句",
		msg:       llm.Message{Role: "user", Content: "再补一句", Steer: true},
		newTurnID: "t2",
	}
	e.Messages = []llm.Message{
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "完整回答"},
	}
	e.mu.Unlock()

	ctx, ok := e.afterLoop(loopResult{kind: loopEndDone, usage: llm.Usage{TotalTokens: 7}})
	if !ok || ctx == nil {
		t.Fatal("竞态下应继续开启新 turn")
	}

	e.mu.Lock()
	running, turnID, reason := e.running, e.turnID, e.stopReason
	e.mu.Unlock()
	if !running || turnID != "t2" || reason != stopNone {
		t.Fatalf("状态迁移不对：running=%v turnID=%q stopReason=%v", running, turnID, reason)
	}
	hist := e.History()
	if len(hist) != 3 {
		t.Fatalf("历史应为 原问题/完整回答/插话，实际 %+v", hist)
	}
	if hist[1].Content != "完整回答" || hist[1].Interrupted {
		t.Fatalf("自然完成的回答不应标成截断草稿：%+v", hist[1])
	}
	if !hist[2].Steer || hist[2].Content != "再补一句" {
		t.Fatalf("插话消息标记不对：%+v", hist[2])
	}
	// 事件：先 turn_end(t1)，再 turn_start(t2, steer=true)，不能有 turn_interrupted。
	kinds := make([]string, 0, len(events))
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
		if ev.Kind == "turn_interrupted" {
			t.Fatalf("自然完成后的竞态不应发 turn_interrupted：%+v", events)
		}
	}
	if len(events) != 2 || events[0].Kind != "turn_end" || events[0].TurnID != "t1" ||
		events[1].Kind != "turn_start" || events[1].TurnID != "t2" || !events[1].Steer || events[1].SteerText != "再补一句" {
		t.Fatalf("事件顺序不对：%+v", events)
	}
}

// 确定性覆盖中断分支：loop 因插话取消返回 loopEndSteered，afterLoop 写入截断草稿并续跑。
func TestAfterLoopSteeredAppendsDraftAndSteer(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	var events []Event
	e.Emit = func(ev Event) { events = append(events, ev) }
	e.mu.Lock()
	e.running = true
	e.turnID = "t1"
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{
		text:      "换个角度",
		msg:       llm.Message{Role: "user", Content: "换个角度", Steer: true},
		newTurnID: "t2",
	}
	e.Messages = []llm.Message{{Role: "user", Content: "原问题"}}
	e.mu.Unlock()

	ctx, ok := e.afterLoop(loopResult{kind: loopEndSteered, partial: "写到一半"})
	if !ok || ctx == nil {
		t.Fatal("中断后应继续开启新 turn")
	}

	hist := e.History()
	if len(hist) != 3 {
		t.Fatalf("历史应为 原问题/截断草稿/插话，实际 %+v", hist)
	}
	if hist[1].Role != "assistant" || hist[1].Content != "写到一半" || !hist[1].Interrupted {
		t.Fatalf("截断草稿不对：%+v", hist[1])
	}
	if hist[2].Role != "user" || !hist[2].Steer || hist[2].Content != "换个角度" {
		t.Fatalf("插话消息不对：%+v", hist[2])
	}
	if len(events) != 2 || events[0].Kind != "turn_interrupted" || events[0].Partial != "写到一半" ||
		events[0].NewTurnID != "t2" || events[1].Kind != "turn_start" || !events[1].Steer {
		t.Fatalf("事件不对：%+v", events)
	}
}

// 边界竞态压测：插话与自然结束在不同时间点到达，结果只能是「插话接管」或
// 「已结束（由上层降级为普通新消息）」，绝不能重复或丢失。
func TestSteerAtNaturalEndNeverDuplicatesOrLoses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"完成"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	for i := 0; i < 20; i++ {
		e := New(llm.New(srv.URL, "", "m", 5*time.Second), "m", t.TempDir())
		done := make(chan struct{})
		var once sync.Once
		e.OnRunDone = func() { once.Do(func() { close(done) }) }
		e.Send("原问题")
		time.Sleep(time.Duration(i%5) * 2 * time.Millisecond)
		steerText := fmt.Sprintf("插话%02d", i)
		res := e.Steer(steerText, nil)
		waitDone(t, done, 5*time.Second)
		if r2 := e.Steer("结束后的插话", nil); r2.Status != SteerNotRunning {
			t.Fatalf("[%d] 结束后插话应为 SteerNotRunning，实际 %v", i, r2.Status)
		}
		hist := e.History()
		steers, finals, drafts, completes := 0, 0, 0, 0
		for _, m := range hist {
			if m.Role == "user" && m.Steer {
				steers++
				if m.Content != steerText {
					t.Fatalf("[%d] 插话内容不对：%+v", i, m)
				}
				continue
			}
			if m.Role == "assistant" {
				if strings.Contains(m.Content, "完成") {
					completes++
				}
				if m.Interrupted {
					drafts++
				} else {
					finals++
				}
			}
		}
		switch res.Status {
		case SteerAccepted:
			if steers != 1 {
				t.Fatalf("[%d] 接受插话后历史中应恰好有一条插话，实际 %d：%+v", i, steers, hist)
			}
			if finals < 1 || finals > 2 {
				t.Fatalf("[%d] 非截断回答数应为 1（插话打断）或 2（旧轮自然完成+插话新轮），实际 %d：%+v", i, finals, hist)
			}
			if drafts > 1 {
				t.Fatalf("[%d] 截断草稿不应重复写入，实际 %d：%+v", i, drafts, hist)
			}
			if opens := drafts + finals; opens != completes {
				t.Fatalf("[%d] 回答次数对不上：drafts=%d finals=%d completes=%d：%+v", i, drafts, finals, completes, hist)
			}
		case SteerNotRunning:
			if steers != 0 || drafts != 0 || finals != 1 || completes != 1 {
				t.Fatalf("[%d] 已结束时不应改动历史：%+v", i, hist)
			}
		default:
			t.Fatalf("[%d] 非预期插话状态：%v", i, res.Status)
		}
	}
}

// 子代理与父引擎共享同一个 userGate：任何一层在等用户确认时，插话必须转为排队。
func TestUserGateSharedAcrossSubagent(t *testing.T) {
	parent := New(nil, "m", t.TempDir())
	sub := New(nil, "m", t.TempDir())
	sub.userGate = parent.userGate
	if parent.userGateActive() {
		t.Fatal("初始不应处于等待用户操作状态")
	}
	sub.beginUserGate()
	if !parent.userGateActive() {
		t.Fatal("子代理等待确认时父引擎应感知 userGate")
	}
	parent.mu.Lock()
	parent.running = true
	parent.turnID = "t1"
	parent.mu.Unlock()
	res := parent.Steer("插话", nil)
	if res.Status != SteerNeedsUserInput {
		t.Fatalf("等待确认期间插话应为 SteerNeedsUserInput，实际 %v", res.Status)
	}
	sub.endUserGate()
	if parent.userGateActive() {
		t.Fatal("确认结束后 userGate 应归零")
	}
}

// 插话取消自动验证时，不应弹出“用户已停止”这类误导性 notice。
func TestAutoVerifySteerCancelSkipsStoppedNotice(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.VerifyMode = VerifyModeAuto
	e.turnState.markWrite("write_file", "a.txt")
	var events []Event
	e.Emit = func(ev Event) { events = append(events, ev) }
	e.mu.Lock()
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{text: "插话", msg: llm.Message{Role: "user", Content: "插话", Steer: true}, newTurnID: "t2"}
	e.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tries := 0
	report, ran := e.autoVerify(ctx, &tries)
	if ran || report != "" {
		t.Fatalf("取消后不应返回验证报告：ran=%v report=%q", ran, report)
	}
	for _, ev := range events {
		if ev.Kind == "notice" && strings.Contains(ev.Text, "用户已停止") {
			t.Fatalf("插话取消不应发“用户已停止”notice：%+v", events)
		}
	}
}
