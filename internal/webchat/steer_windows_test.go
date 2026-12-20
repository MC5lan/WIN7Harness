//go:build windows

package webchat

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

type steerDispatchLog struct {
	mu     sync.Mutex
	events []map[string]interface{}
	queues []map[string]interface{}
}

func (d *steerDispatchLog) fn(name string, v interface{}) {
	m, ok := v.(map[string]interface{})
	if !ok {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch name {
	case "agentEvent":
		d.events = append(d.events, m)
	case "steerQueueChanged":
		d.queues = append(d.queues, m)
	}
}

func (d *steerDispatchLog) snapshotEvents() []map[string]interface{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]map[string]interface{}, len(d.events))
	copy(out, d.events)
	return out
}

func (d *steerDispatchLog) eventsOfKind(kind string) []map[string]interface{} {
	var out []map[string]interface{}
	for _, ev := range d.snapshotEvents() {
		if ev["kind"] == kind {
			out = append(out, ev)
		}
	}
	return out
}

func (d *steerDispatchLog) snapshotQueues() []map[string]interface{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]map[string]interface{}, len(d.queues))
	copy(out, d.queues)
	return out
}

func newSteerTestServer(t *testing.T, firstHangs bool) (*httptest.Server, *int32) {
	t.Helper()
	var count int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&count, 1)
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		if n == 1 && firstHangs {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"草稿"},"finish_reason":null}]}`+"\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"后续回答"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &count
}

func newSteerTestBackend(t *testing.T, srvURL, sid, dir string) (*Backend, *agent.Engine, *sessionRuntime, *steerDispatchLog) {
	t.Helper()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	rec := &sessionRecord{ID: sid, Title: "排队"}
	eng := agent.New(llm.New(srvURL, "", "test-model", 5*time.Second), "test-model", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "test-model"}
	dlog := &steerDispatchLog{}
	b := &Backend{
		cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()},
		session: rec, eng: eng, model: "test-model", dispatchFn: dlog.fn,
	}
	b.putRuntime(rt)
	eng.Emit = func(ev agent.Event) { b.emitFor(sid, ev) }
	t.Cleanup(b.stopStreamCoalescer)
	return b, eng, rt, dlog
}

func waitChan(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

// 排队模式、幂等键、上限拦截与队列管理接口。
func TestBackendSteerQueueAndIdempotency(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	srv, _ := newSteerTestServer(t, true)
	b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, "sess-q", dir)
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }

	// 引擎运行中：mode=queue 正常入队。
	eng.Send("初始问题")
	if !eng.Running() {
		t.Fatal("引擎应处于运行中")
	}
	r, err := b.steer(`{"session_id":"sess-q","turn_id":"t1","mode":"queue","message":"下轮再做","client_msg_id":"k1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if r["status"] != "queued" || r["reason"] != "queue_mode" {
		t.Fatalf("排队响应不对：%+v", r)
	}
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("队列长度应为 1，实际 %d", rt.queuedSteerCount())
	}
	view := rt.steerQueueView()
	if len(view) != 1 || view[0]["id"] != "k1" || view[0]["text"] != "下轮再做" {
		t.Fatalf("队列快照不对：%+v", view)
	}
	queues := dlog.snapshotQueues()
	if len(queues) == 0 || queues[len(queues)-1]["session_id"] != "sess-q" {
		t.Fatalf("入队后应广播 steerQueueChanged：%+v", queues)
	}
	if items, ok := queues[len(queues)-1]["items"].([]map[string]interface{}); !ok || len(items) != 1 {
		t.Fatalf("steerQueueChanged 载荷不对：%+v", queues[len(queues)-1])
	}
	// 同一幂等键重复提交：忽略，不重复入队。
	r2, err := b.steer(`{"session_id":"sess-q","turn_id":"t1","mode":"queue","message":"下轮再做","client_msg_id":"k1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if r2["status"] != "duplicate" {
		t.Fatalf("重复提交应返回 duplicate：%+v", r2)
	}
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("重复提交后队列长度仍应为 1，实际 %d", rt.queuedSteerCount())
	}

	// 队列上限 16：超过后返回 queue_full。
	for i := 2; i <= maxSteerQueue; i++ {
		req := fmt.Sprintf(`{"session_id":"sess-q","mode":"queue","message":"排队 %d","client_msg_id":"k%d"}`, i, i)
		rr, err := b.steer(req)
		if err != nil {
			t.Fatal(err)
		}
		if rr["status"] != "queued" {
			t.Fatalf("第 %d 条应入队，实际 %+v", i, rr)
		}
	}
	if rt.queuedSteerCount() != maxSteerQueue {
		t.Fatalf("队列应达上限 %d，实际 %d", maxSteerQueue, rt.queuedSteerCount())
	}
	rf, err := b.steer(`{"session_id":"sess-q","mode":"queue","message":"溢出消息","client_msg_id":"k-overflow"}`)
	if err != nil {
		t.Fatal(err)
	}
	if rf["status"] != "queue_full" || rf["message"] != "排队消息已达上限" {
		t.Fatalf("超限应返回 queue_full：%+v", rf)
	}
	if rt.queuedSteerCount() != maxSteerQueue {
		t.Fatalf("超限不应入队，实际 %d", rt.queuedSteerCount())
	}

	// 删除单条。
	rm := b.steerQueueRemove("sess-q", "k2")
	if rm["status"] != "ok" || rt.queuedSteerCount() != maxSteerQueue-1 {
		t.Fatalf("删除排队消息失败：%+v count=%d", rm, rt.queuedSteerCount())
	}
	if rm2 := b.steerQueueRemove("sess-q", "nope"); rm2["status"] != "not_found" {
		t.Fatalf("删除不存在的消息应返回 not_found：%+v", rm2)
	}

	// state 保留 steer_queue 兼容字段，并新增 steer_queue_items。
	st := b.state()
	if st["steer_queue"] != maxSteerQueue-1 {
		t.Fatalf("state.steer_queue 不对：%+v", st["steer_queue"])
	}
	if items, ok := st["steer_queue_items"].([]map[string]interface{}); !ok || len(items) != maxSteerQueue-1 {
		t.Fatalf("state.steer_queue_items 不对：%+v", st["steer_queue_items"])
	}

	// 清空。
	cl := b.steerQueueClear("sess-q")
	if cl["status"] != "ok" || cl["removed"] != maxSteerQueue-1 || rt.queuedSteerCount() != 0 {
		t.Fatalf("清空队列失败：%+v count=%d", cl, rt.queuedSteerCount())
	}
	// 清空后应广播空队列。
	queues = dlog.snapshotQueues()
	if items, ok := queues[len(queues)-1]["items"].([]map[string]interface{}); !ok || len(items) != 0 {
		t.Fatalf("清空后 steerQueueChanged 应为空：%+v", queues[len(queues)-1])
	}

	// 空消息 / 不存在的会话。
	r3, _ := b.steer(`{"session_id":"sess-q","mode":"inject_now","message":"   "}`)
	if r3["status"] != "empty" {
		t.Fatalf("空消息应返回 empty：%+v", r3)
	}
	r4, _ := b.steer(`{"session_id":"nope","mode":"inject_now","message":"hi"}`)
	if r4["status"] != "unavailable" {
		t.Fatalf("不存在的会话应返回 unavailable：%+v", r4)
	}

	eng.Stop()
	waitChan(t, done, "引擎未在停止后收尾")
}

// mode=queue 在引擎空闲竞态下必须降级为普通新消息（sent_as_new），绝不能困死在队列里。
func TestBackendSteerQueueIdleRaceFallsBackToSentAsNew(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	srv, _ := newSteerTestServer(t, false)
	b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, "sess-idle", dir)
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }

	r, err := b.steer(`{"session_id":"sess-idle","mode":"queue","message":"空闲时的排队消息","client_msg_id":"k-idle"}`)
	if err != nil {
		t.Fatal(err)
	}
	if r["status"] != "sent_as_new" {
		t.Fatalf("引擎空闲时 queue 应降级 sent_as_new，实际 %+v", r)
	}
	if r["turn_id"] == "" {
		t.Fatalf("sent_as_new 应带 turn_id：%+v", r)
	}
	if rt.queuedSteerCount() != 0 {
		t.Fatalf("不应入队，实际队列 %d", rt.queuedSteerCount())
	}
	waitChan(t, done, "降级后的新消息未被发送")
	hist := eng.History()
	if len(hist) != 2 || hist[0].Role != "user" || hist[0].Content != "空闲时的排队消息" ||
		hist[1].Role != "assistant" || hist[1].Content != "后续回答" {
		t.Fatalf("历史不对：%+v", hist)
	}
	sent := dlog.eventsOfKind("steer_sent")
	if len(sent) != 1 || sent[0]["text"] != "空闲时的排队消息" {
		t.Fatalf("应恰好下发一次 steer_sent：%+v", sent)
	}
}

// b.stop() 后残留队列保持暂停、不自动消费；点击“继续发送”（steerQueueDrain）才消费。
func TestBackendStopPausesQueueAndDoesNotAutoDrain(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	srv, reqCount := newSteerTestServer(t, true)
	b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, "sess-stop", dir)
	doneCh := make(chan struct{}, 8)
	eng.OnRunDone = func() {
		b.onSessionRunDone("sess-stop")
		doneCh <- struct{}{}
	}

	eng.Send("初始问题")
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(reqCount) < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if atomic.LoadInt32(reqCount) < 1 {
		t.Fatal("首个上游请求未到达测试服务器")
	}
	r, err := b.steer(`{"session_id":"sess-stop","mode":"queue","message":"停止后待发排队消息","client_msg_id":"k-stop"}`)
	if err != nil {
		t.Fatal(err)
	}
	if r["status"] != "queued" {
		t.Fatalf("应入队：%+v", r)
	}
	if err := b.stop(); err != nil {
		t.Fatalf("stop 出错：%v", err)
	}
	waitChan(t, doneCh, "停止后引擎未收尾")

	// 停止后：队列保留且暂停，不自动发送第二条请求。
	if rt.queuedSteerCount() != 1 || !rt.isSteerPaused() {
		t.Fatalf("停止后队列应保留并暂停：count=%d paused=%v", rt.queuedSteerCount(), rt.isSteerPaused())
	}
	if got := atomic.LoadInt32(reqCount); got != 1 {
		t.Fatalf("停止后不应自动发起新请求，实际请求数 %d", got)
	}
	hist := eng.History()
	for _, m := range hist {
		if m.Role == "user" && m.Content == "停止后待发排队消息" {
			t.Fatalf("停止后排队消息不应被自动发送：%+v", hist)
		}
	}
	queues := dlog.snapshotQueues()
	if len(queues) == 0 || queues[len(queues)-1]["paused"] != true {
		t.Fatalf("停止后应广播 paused=true 的队列状态：%+v", queues)
	}
	if len(dlog.eventsOfKind("steer_sent")) != 0 {
		t.Fatalf("停止后不应下发 steer_sent：%+v", dlog.eventsOfKind("steer_sent"))
	}

	// 点击“继续发送”：解除暂停并消费队首消息。
	dr := b.steerQueueDrain("sess-stop")
	if dr["status"] != "started" {
		t.Fatalf("继续发送状态不对：%+v", dr)
	}
	waitChan(t, doneCh, "继续发送后的新轮未完成")
	if rt.queuedSteerCount() != 0 {
		t.Fatalf("继续发送后队列应清空，实际 %d", rt.queuedSteerCount())
	}
	hist = eng.History()
	foundUser, foundReply := false, false
	for _, m := range hist {
		if m.Role == "user" && m.Content == "停止后待发排队消息" {
			foundUser = true
		}
		if m.Role == "assistant" && m.Content == "后续回答" {
			foundReply = true
		}
	}
	if !foundUser || !foundReply {
		t.Fatalf("继续发送后历史不对：%+v", hist)
	}
	// steer_sent 必须早于新一轮的 turn_start。
	evs := dlog.snapshotEvents()
	sentAt, startAt := -1, -1
	for i, ev := range evs {
		if ev["kind"] == "steer_sent" && sentAt < 0 {
			sentAt = i
		}
		if ev["kind"] == "turn_start" && i > sentAt && sentAt >= 0 && startAt < 0 {
			startAt = i
		}
	}
	if sentAt < 0 || startAt < 0 || !(sentAt < startAt) {
		t.Fatalf("steer_sent 必须先于 turn_start：sentAt=%d startAt=%d events=%+v", sentAt, startAt, evs)
	}
}

// 引擎空闲时从队列“立即插话”：取出指定条直接发送，并广播队列变化。
func TestBackendSteerQueuePromoteIdle(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	srv, _ := newSteerTestServer(t, false)
	b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, "sess-promote", dir)
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }

	rt.enqueueSteer("p1", "第一条")
	rt.enqueueSteer("p2", "第二条")
	pr := b.steerQueuePromote("sess-promote", "p2")
	if pr["status"] != "sent_as_new" {
		t.Fatalf("空闲时 promote 应直接发送：%+v", pr)
	}
	waitChan(t, done, "promote 后的消息未发送")
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("应只取出一条，剩余 %d", rt.queuedSteerCount())
	}
	if view := rt.steerQueueView(); len(view) != 1 || view[0]["id"] != "p1" {
		t.Fatalf("剩余队列不对：%+v", view)
	}
	hist := eng.History()
	if len(hist) != 2 || hist[0].Content != "第二条" || hist[1].Content != "后续回答" {
		t.Fatalf("发送内容不对：%+v", hist)
	}
	if sent := dlog.eventsOfKind("steer_sent"); len(sent) != 1 || sent[0]["text"] != "第二条" {
		t.Fatalf("应下发一次 steer_sent：%+v", sent)
	}
	if nf := b.steerQueuePromote("sess-promote", "missing"); nf["status"] != "not_found" {
		t.Fatalf("promote 不存在的 id 应返回 not_found：%+v", nf)
	}
}

// 并发调用 drainSteerQueue 时只能发送一次，steer_sent 不重复且早于 turn_start。
func TestDrainSteerQueueConcurrentNoDuplicateSteerSent(t *testing.T) {
	for iter := 0; iter < 3; iter++ {
		t.Setenv("WIN7HARNESS_HOME", t.TempDir())
		dir := t.TempDir()
		srv, _ := newSteerTestServer(t, false)
		b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, fmt.Sprintf("sess-race-%d", iter), dir)
		b.eng = nil // 走后台会话的最小发送路径
		done := make(chan struct{})
		var once sync.Once
		eng.OnRunDone = func() { once.Do(func() { close(done) }) }
		rt.enqueueSteer("k1", "并发消费消息")

		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				b.drainSteerQueue(rt.rec.ID)
			}()
		}
		close(start)
		wg.Wait()
		waitChan(t, done, "并发 drain 后消息未发送")

		sent := dlog.eventsOfKind("steer_sent")
		if len(sent) != 1 {
			t.Fatalf("[%d] steer_sent 应恰好一次，实际 %d：%+v", iter, len(sent), sent)
		}
		starts := dlog.eventsOfKind("turn_start")
		if len(starts) != 1 {
			t.Fatalf("[%d] turn_start 应恰好一次，实际 %d：%+v", iter, len(starts), starts)
		}
		evs := dlog.snapshotEvents()
		firstSent, firstStart := -1, -1
		for i, ev := range evs {
			if ev["kind"] == "steer_sent" && firstSent < 0 {
				firstSent = i
			}
			if ev["kind"] == "turn_start" && firstStart < 0 {
				firstStart = i
			}
		}
		if firstSent < 0 || firstStart < 0 || !(firstSent < firstStart) {
			t.Fatalf("[%d] steer_sent 应先于 turn_start：%+v", iter, evs)
		}
		count := 0
		for _, m := range eng.History() {
			if m.Role == "user" && m.Content == "并发消费消息" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("[%d] 用户消息应恰好一条，实际 %d：%+v", iter, count, eng.History())
		}
	}
}

// drainSteerQueue 被并发发送抢先时：放回队首，不误发 steer_sent。
func TestDrainSteerQueuePreemptedDoesNotEmitBubble(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	srv, _ := newSteerTestServer(t, true)
	b, eng, rt, dlog := newSteerTestBackend(t, srv.URL, "sess-preempt", dir)
	b.eng = nil // 后台路径在 runGate 下检查 Running
	rt.enqueueSteer("k1", "被抢先的排队消息")

	// 先占住 runGate，让 drain 走到发送前检查之前阻塞。
	b.runGate.Lock()
	drained := make(chan struct{})
	go func() {
		b.drainSteerQueue(rt.rec.ID)
		close(drained)
	}()
	time.Sleep(30 * time.Millisecond)
	// 另一条路径抢先启动新一轮（直接 Send 不经过 runGate）。
	eng.Send("抢先发送")
	b.runGate.Unlock()
	waitChan(t, drained, "drain 未返回")

	if rt.queuedSteerCount() != 1 {
		t.Fatalf("被抢先时应放回队首，实际队列 %d", rt.queuedSteerCount())
	}
	if sent := dlog.eventsOfKind("steer_sent"); len(sent) != 0 {
		t.Fatalf("被抢先时不应下发 steer_sent：%+v", sent)
	}
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }
	eng.Stop()
	waitChan(t, done, "抢先发送的引擎未停止")
}

// 插话时：旧 turn 合并缓冲里的残帧必须被丢弃，权威草稿与 turn_id 随事件下发，
// 新 turn 的帧带新 turn_id。
func TestEmitForInterruptionDropsStaleTurnBuffer(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{ID: "sess-int", Title: "插话隔离"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}

	var mu sync.Mutex
	var events []map[string]interface{}
	b := &Backend{
		cfg: cfg, workDir: dir, store: store, session: rec, eng: eng, model: "m",
		dispatchFn: func(fn string, v interface{}) {
			if fn != "agentEvent" {
				return
			}
			if m, ok := v.(map[string]interface{}); ok {
				mu.Lock()
				events = append(events, m)
				mu.Unlock()
			}
		},
	}
	b.putRuntime(rt)
	defer b.stopStreamCoalescer()

	b.emitFor(rec.ID, agent.Event{Kind: "content", TurnID: "t1", Text: "旧草稿"})
	b.emitFor(rec.ID, agent.Event{
		Kind: "turn_interrupted", TurnID: "t1", NewTurnID: "t2",
		Partial: "旧草稿全文", SteerText: "插话内容", Reason: "steered",
	})
	b.emitFor(rec.ID, agent.Event{Kind: "turn_start", TurnID: "t2", Steer: true})
	b.emitFor(rec.ID, agent.Event{Kind: "content", TurnID: "t2", Text: "新内容"})
	b.emitFor(rec.ID, agent.Event{Kind: "turn_end", TurnID: "t2"})

	mu.Lock()
	defer mu.Unlock()
	var kinds []string
	for _, ev := range events {
		kinds = append(kinds, ev["kind"].(string))
		if ev["kind"] == "content" && ev["text"] == "旧草稿" {
			t.Fatalf("旧 turn 的缓冲残帧不应再下发：%+v", events)
		}
	}
	if len(events) < 4 {
		t.Fatalf("事件太少：%v", kinds)
	}
	intr := events[0]
	if intr["kind"] != "turn_interrupted" || intr["turn_id"] != "t1" || intr["new_turn_id"] != "t2" ||
		intr["partial_text"] != "旧草稿全文" || intr["steer_message"] != "插话内容" || intr["reason"] != "steered" {
		t.Fatalf("turn_interrupted 载荷不对：%+v", intr)
	}
	start := events[1]
	if start["kind"] != "turn_start" || start["turn_id"] != "t2" || start["steer"] != true {
		t.Fatalf("turn_start 不对：%+v", start)
	}
	content := events[2]
	if content["kind"] != "content" || content["turn_id"] != "t2" || content["text"] != "新内容" {
		t.Fatalf("新 turn 内容帧不对：%+v", content)
	}
	end := events[3]
	if end["kind"] != "turn_end" || end["turn_id"] != "t2" {
		t.Fatalf("turn_end 不对：%+v", end)
	}
}

// 刷新页面/重启后，插话与截断草稿标记能从会话文件还原并映射到前端可见字段。
func TestHistoryViewSteerFlagsRoundTrip(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	rec := &sessionRecord{
		ID:    "sess-rt",
		Title: "往返",
		Messages: []llm.Message{
			{Role: "user", Content: "原问题"},
			{Role: "assistant", Content: "截断草稿", Interrupted: true},
			{Role: "user", Content: "插话内容", Steer: true},
			{Role: "assistant", Content: "最终回答"},
		},
	}
	if err := store.save(rec); err != nil {
		t.Fatal(err)
	}
	back, err := store.load("sess-rt")
	if err != nil {
		t.Fatal(err)
	}
	view := historyView(back.Messages)
	if len(view) != 4 {
		t.Fatalf("历史视图条数不对：%+v", view)
	}
	if view[1]["interrupted"] != true {
		t.Fatalf("截断草稿标记丢失：%+v", view[1])
	}
	if view[2]["steer"] != true || view[2]["text"] != "插话内容" {
		t.Fatalf("插话标记丢失：%+v", view[2])
	}
	if _, ok := view[3]["interrupted"]; ok {
		t.Fatalf("普通回答不应带 interrupted：%+v", view[3])
	}
}

// 排队消息端到端：drainSteerQueue 在本轮结束后真的把它作为下一条用户消息发出。
func TestDrainSteerQueueSendsNextTurn(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"排队后的回答"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	rec := &sessionRecord{ID: "sess-drain", Title: "排队"}
	eng := agent.New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "test-model"}
	done := make(chan struct{})
	var once sync.Once
	eng.OnRunDone = func() { once.Do(func() { close(done) }) }
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}, session: rec, model: "test-model"}
	b.putRuntime(rt)

	rt.enqueueSteer("k1", "下一轮再做这个")
	b.drainSteerQueue(rec.ID)
	waitChan(t, done, "排队的消息没有被自动发送")
	hist := eng.History()
	if len(hist) != 2 {
		t.Fatalf("历史条数应为 2，实际 %d：%+v", len(hist), hist)
	}
	if hist[0].Role != "user" || hist[0].Content != "下一轮再做这个" {
		t.Fatalf("排队的用户消息不对：%+v", hist[0])
	}
	if hist[1].Role != "assistant" || hist[1].Content != "排队后的回答" {
		t.Fatalf("回答不对：%+v", hist[1])
	}
	if rt.queuedSteerCount() != 0 {
		t.Fatalf("队列应已清空，实际 %d", rt.queuedSteerCount())
	}
}

// emitFor 对工具边界软转向事件透传 new_turn_id / steer_message / reason。
func TestEmitForTurnSoftSteeredPayload(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	rec := &sessionRecord{ID: "sess-soft", Title: "软转向"}
	eng := agent.New(nil, "m", dir)
	rt := &sessionRuntime{eng: eng, rec: rec, model: "m"}
	dlog := &steerDispatchLog{}
	b := &Backend{cfg: cfg, workDir: dir, store: &sessionStore{dir: t.TempDir()}, session: rec, eng: eng, model: "m", dispatchFn: dlog.fn}
	b.putRuntime(rt)
	eng.Emit = func(ev agent.Event) { b.emitFor(rec.ID, ev) }
	defer b.stopStreamCoalescer()

	b.emitFor(rec.ID, agent.Event{
		Kind: "turn_soft_steered", TurnID: "t1", NewTurnID: "t2",
		SteerText: "改成方案 B", Reason: "soft_steered",
	})
	evs := dlog.eventsOfKind("turn_soft_steered")
	if len(evs) != 1 {
		t.Fatalf("turn_soft_steered 未透传：%+v", dlog.snapshotEvents())
	}
	ev := evs[0]
	if ev["new_turn_id"] != "t2" || ev["steer_message"] != "改成方案 B" || ev["reason"] != "soft_steered" {
		t.Fatalf("turn_soft_steered 载荷不对：%+v", ev)
	}
}
