package agent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/llm"
	"win7harness/internal/tools"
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

// Stop 绝对优先于插话：即使当前 turn 已被 stopSteer 接管，也必须转为 stopUser、
// 清空 pendingSteer/pendingSoftSteer 并取消当前调用，且不自动开启新一轮。
func TestStopOverridesPendingSteer(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	canceled := false
	e.mu.Lock()
	e.running = true
	e.turnID = "t1"
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{
		text: "插话", msg: llm.Message{Role: "user", Content: "插话", Steer: true}, newTurnID: "t2",
	}
	e.pendingSoftSteer = &steerRequest{
		text: "软转向", msg: llm.Message{Role: "user", Content: "软转向", Steer: true}, newTurnID: "t3",
	}
	e.cancel = func() { canceled = true }
	e.Messages = []llm.Message{{Role: "user", Content: "原问题"}}
	e.mu.Unlock()

	e.Stop()

	e.mu.Lock()
	reason := e.stopReason
	pending := e.pendingSteer
	soft := e.pendingSoftSteer
	e.mu.Unlock()
	if !canceled {
		t.Fatal("Stop 必须调用 cancel()")
	}
	if reason != stopUser {
		t.Fatalf("Stop 应强制转为 stopUser，实际 %v", reason)
	}
	if pending != nil || soft != nil {
		t.Fatalf("Stop 应清空待消费插话：pending=%+v soft=%+v", pending, soft)
	}
	if !e.WasUserStopped() {
		t.Fatal("Stop 后 WasUserStopped 应为 true")
	}
	if e.isSteerStop() {
		t.Fatal("Stop 后不应再被识别为插话取消")
	}

	// afterLoop 已决定不续跑；只有 runAsync 在日志收尾后才能释放占用。
	nextCtx, ok := e.afterLoop(loopResult{kind: loopEndAborted})
	if ok || nextCtx != nil {
		t.Fatalf("用户停止后不应自动续跑：ok=%v ctx=%v", ok, nextCtx != nil)
	}
	if !e.Running() {
		t.Fatal("日志尚未收尾，不能提前释放占用")
	}
	// 此用例手工驱动 afterLoop，没有 runAsync 来执行最终释放。
	e.releaseRun()
	if !e.WasUserStopped() {
		t.Fatal("收尾后 WasUserStopped 应保留到下一次 Send/Retry")
	}

	// 下一次 Retry 开始时清零用户停止标记。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"重试完成"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	e.Client = llm.New(srv.URL, "", "m", 5*time.Second)
	done := make(chan struct{})
	var once sync.Once
	e.OnRunDone = func() { once.Do(func() { close(done) }) }
	if !e.Retry() {
		t.Fatal("空闲时 Retry 应成功")
	}
	if e.WasUserStopped() {
		t.Fatal("Retry 开始新一轮后应清零 WasUserStopped")
	}
	waitDone(t, done, 5*time.Second)
	if e.WasUserStopped() {
		t.Fatal("自然完成后 WasUserStopped 应为 false")
	}
}

// 工具执行阶段的插话默认走 Soft Steer：不杀当前工具、跳过后续未开始工具，
// 当前工具结束后立刻消费插话并在下一次模型调用带上工具成果与插话。
func TestSoftSteerDuringToolPhase(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var currentCanceled int32
	var secondRan int32

	if !tools.RegisterDynamic(tools.Tool{
		Name:   "steer_test_slow_tool",
		Desc:   "slow tool for steer test",
		Schema: `{"type":"object","properties":{}}`,
		Run: func(ctx *tools.Context, args map[string]interface{}) (tools.Result, error) {
			startedOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Ctx.Done():
				atomic.StoreInt32(&currentCanceled, 1)
				return tools.Result{Output: "canceled"}, nil
			}
			if ctx.Ctx != nil && ctx.Ctx.Err() != nil {
				atomic.StoreInt32(&currentCanceled, 1)
			}
			return tools.Result{Output: "slow done"}, nil
		},
	}) {
		t.Fatal("注册测试工具失败")
	}
	defer tools.Unregister("steer_test_slow_tool")
	if !tools.RegisterDynamic(tools.Tool{
		Name:   "steer_test_second_tool",
		Desc:   "second tool should be skipped",
		Schema: `{"type":"object","properties":{}}`,
		Run: func(ctx *tools.Context, args map[string]interface{}) (tools.Result, error) {
			atomic.AddInt32(&secondRan, 1)
			return tools.Result{Output: "second done"}, nil
		},
	}) {
		t.Fatal("注册第二个测试工具失败")
	}
	defer tools.Unregister("steer_test_second_tool")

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
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"steer_test_slow_tool","arguments":"{}"}}]},"finish_reason":null}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"steer_test_second_tool","arguments":"{}"}}]},"finish_reason":null}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			if fl != nil {
				fl.Flush()
			}
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"已按插话调整"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer srv.Close()

	e := New(llm.New(srv.URL, "", "m", 5*time.Second), "m", t.TempDir())
	log := &steerEventLog{}
	e.Emit = log.add
	done := make(chan struct{})
	var doneOnce sync.Once
	e.OnRunDone = func() { doneOnce.Do(func() { close(done) }) }

	e.Send("开始任务")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("慢工具未启动，事件：%+v", log.snapshot())
	}
	res := e.Steer("改用方案 B", nil)
	if res.Status != SteerSoftAccepted {
		t.Fatalf("工具阶段默认应为软转向，实际 status=%v", res.Status)
	}
	if res.NewTurnID == "" || res.NewTurnID == res.TurnID {
		t.Fatalf("软转向 turn_id 不符合预期：%+v", res)
	}
	// 当前工具仍在运行：必须等它正常收尾，而不是被 cancel。
	select {
	case <-done:
		t.Fatal("慢工具未结束前本轮不应提前完成")
	default:
	}
	close(release)
	waitDone(t, done, 5*time.Second)

	if atomic.LoadInt32(&currentCanceled) != 0 {
		t.Fatal("软转向不应取消当前正在执行的工具")
	}
	if atomic.LoadInt32(&secondRan) != 0 {
		t.Fatal("软转向后不应再启动后续未开始的工具")
	}

	hist := e.History()
	var steerIdx, toolSkipIdx, toolOKIdx, assistantIdx = -1, -1, -1, -1
	for i, m := range hist {
		if m.Role == "user" && m.Steer && m.Content == "改用方案 B" {
			steerIdx = i
		}
		if m.Role == "tool" && m.ToolCallID == "call_a" && strings.Contains(m.Content, "slow done") {
			toolOKIdx = i
		}
		if m.Role == "tool" && m.ToolCallID == "call_b" && m.Content == toolSkipBySoftSteer {
			toolSkipIdx = i
		}
		if m.Role == "assistant" && m.Content == "已按插话调整" {
			assistantIdx = i
		}
	}
	if toolOKIdx < 0 || toolSkipIdx < 0 || steerIdx < 0 || assistantIdx < 0 {
		t.Fatalf("历史不符预期：%+v", hist)
	}
	if !(toolOKIdx < toolSkipIdx && toolSkipIdx < steerIdx && steerIdx < assistantIdx) {
		t.Fatalf("软转向历史顺序不对：ok=%d skip=%d steer=%d assistant=%d", toolOKIdx, toolSkipIdx, steerIdx, assistantIdx)
	}

	reqMu.Lock()
	defer reqMu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("应有 2 次模型请求，实际 %d", len(bodies))
	}
	second := bodies[1]
	if !strings.Contains(second, "改用方案 B") || !strings.Contains(second, toolSkipBySoftSteer) || !strings.Contains(second, "slow done") {
		t.Fatalf("第二次请求缺少软转向内容或工具结果：%s", second)
	}
	if strings.Contains(second, "is_steer") || strings.Contains(second, "interrupted") {
		t.Fatalf("请求泄漏本地标记：%s", second)
	}

	evs := log.snapshot()
	softFound := false
	for _, ev := range evs {
		if ev.Kind == "turn_soft_steered" {
			softFound = true
			if ev.NewTurnID != res.NewTurnID || ev.SteerText != "改用方案 B" || ev.Reason != "soft_steered" {
				t.Fatalf("turn_soft_steered 载荷不对：%+v", ev)
			}
		}
		if ev.Kind == "status" && ev.Text == "已停止" {
			t.Fatalf("软转向不应发“已停止”：%+v", evs)
		}
	}
	if !softFound {
		t.Fatalf("缺少 turn_soft_steered 事件：%+v", evs)
	}
}

// 压缩期间被插话取消：不得发出“上下文压缩失败”的误导 notice。
func TestCompactSteerCancelNoFailureNotice(t *testing.T) {
	e := New(llm.New("http://127.0.0.1:1", "", "m", 200*time.Millisecond), "m", t.TempDir())
	msgs := make([]llm.Message, 0, 12)
	for i := 0; i < 12; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, llm.Message{Role: role, Content: fmt.Sprintf("消息 %d", i)})
	}
	var events []Event
	e.Emit = func(ev Event) { events = append(events, ev) }
	e.mu.Lock()
	e.Messages = msgs
	e.running = true
	e.turnID = "t1"
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{text: "插话", msg: llm.Message{Role: "user", Content: "插话", Steer: true}, newTurnID: "t2"}
	e.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Compact(ctx); err == nil {
		t.Fatal("取消时应返回错误")
	}
	for _, ev := range events {
		if ev.Kind == "notice" && strings.Contains(ev.Text, "上下文压缩失败") {
			t.Fatalf("插话取消不应发压缩失败 notice：%+v", events)
		}
	}
}

// executeToolRound 在进入批次前已取消：不发 tool_start、不发“已停止”，
// 但必须为每个 tool_call 补齐 tool 消息（插话与用户停止文案不同）。
func TestExecuteToolRoundCanceledNoStoppedStatus(t *testing.T) {
	calls := []pendingCall{
		{id: "c1", name: "read_file", args: "{}"},
		{id: "c2", name: "grep", args: "{}"},
	}
	newCanceled := func() (context.Context, *Engine, *[]Event) {
		e := New(nil, "m", t.TempDir())
		events := []Event{}
		e.Emit = func(ev Event) { events = append(events, ev) }
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx, e, &events
	}

	ctx, e, events := newCanceled()
	e.mu.Lock()
	e.running = true
	e.turnID = "t1"
	e.stopReason = stopSteer
	e.pendingSteer = &steerRequest{text: "插话", msg: llm.Message{Role: "user", Content: "插话", Steer: true}, newTurnID: "t2"}
	e.mu.Unlock()
	e.executeToolRound(ctx, calls)
	for _, ev := range *events {
		if ev.Kind == "status" && ev.Text == "已停止" {
			t.Fatalf("插话取消不应发“已停止”：%+v", *events)
		}
		if ev.Kind == "tool_start" || ev.Kind == "tool_end" {
			t.Fatalf("批次开始前已取消不应发工具事件：%+v", *events)
		}
	}
	hist := e.History()
	if len(hist) != 2 {
		t.Fatalf("应为两个 tool_call 补齐 tool 消息，实际 %d：%+v", len(hist), hist)
	}
	for i, m := range hist {
		if m.Role != "tool" || m.ToolCallID != calls[i].id || m.Name != calls[i].name || m.Content != toolSkipBySteer {
			t.Fatalf("tool 消息 %d 不对：%+v", i, m)
		}
	}

	ctx2, e2, events2 := newCanceled()
	e2.mu.Lock()
	e2.running = true
	e2.turnID = "t1"
	e2.stopReason = stopUser
	e2.mu.Unlock()
	e2.executeToolRound(ctx2, calls)
	hist2 := e2.History()
	if len(hist2) != 2 || hist2[0].Content != toolSkipByStop || hist2[1].Content != toolSkipByStop {
		t.Fatalf("用户停止时的跳过文案不对：%+v", hist2)
	}
	for _, ev := range *events2 {
		if ev.Kind == "tool_start" {
			t.Fatalf("批次开始前已取消不应发 tool_start：%+v", *events2)
		}
	}
}
