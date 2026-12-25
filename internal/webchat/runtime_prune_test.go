//go:build windows

package webchat

import (
	"fmt"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/llm"
)

func TestPruneIdleRuntimesKeepsActiveRunningQueued(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	keepRec := &sessionRecord{ID: "keep", Title: "keep"}
	runningRec := &sessionRecord{ID: "running", Title: "running"}
	queuedRec := &sessionRecord{ID: "queued", Title: "queued"}
	b := &Backend{store: store, session: keepRec, runtimes: map[string]*sessionRuntime{}}
	b.putRuntime(&sessionRuntime{rec: keepRec})

	// 运行中的会话：用挂起的测试服务端让引擎保持 Running。
	srv, _ := newSteerTestServer(t, true)
	eng := agent.New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", t.TempDir())
	eng.Emit = func(agent.Event) {}
	eng.OnRunDone = func() {}
	t.Cleanup(eng.Stop)
	eng.Send("挂起")
	if !eng.Running() {
		t.Fatal("引擎应处于运行中")
	}
	b.putRuntime(&sessionRuntime{eng: eng, rec: runningRec})

	// 含排队消息的会话。
	queuedRT := &sessionRuntime{rec: queuedRec}
	if !queuedRT.enqueueSteer("q1", "later") {
		t.Fatal("入队失败")
	}
	b.putRuntime(queuedRT)

	limit := maxIdleRuntimes()
	base := time.Now().Add(-time.Hour)
	for i := 0; i < limit+3; i++ {
		rec := &sessionRecord{ID: fmt.Sprintf("idle-%d", i), Title: fmt.Sprintf("idle-%d", i)}
		rt := &sessionRuntime{rec: rec}
		b.putRuntime(rt)
		b.runtimesMu.Lock()
		rt.lastUsed = base.Add(time.Duration(i) * time.Second)
		b.runtimesMu.Unlock()
	}

	b.pruneIdleRuntimes("keep")

	b.runtimesMu.Lock()
	got := map[string]bool{}
	for id := range b.runtimes {
		got[id] = true
	}
	b.runtimesMu.Unlock()

	for _, id := range []string{"keep", "running", "queued"} {
		if !got[id] {
			t.Fatalf("受保护会话 %s 不应被淘汰", id)
		}
	}
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("idle-%d", i)
		if got[id] {
			t.Fatalf("最旧的空闲运行时 %s 应被淘汰", id)
		}
		if _, err := store.load(id); err != nil {
			t.Fatalf("被淘汰会话 %s 应先落盘：%v", id, err)
		}
	}
	for i := 3; i < limit+3; i++ {
		id := fmt.Sprintf("idle-%d", i)
		if !got[id] {
			t.Fatalf("较新的空闲运行时 %s 应保留（上限 %d）", id, limit)
		}
	}
}

func TestShutdownAllRuntimesStopsAndSavesAll(t *testing.T) {
	store := &sessionStore{dir: t.TempDir()}
	b := &Backend{store: store, runtimes: map[string]*sessionRuntime{}}

	mkEngine := func() *agent.Engine {
		srv, _ := newSteerTestServer(t, true)
		eng := agent.New(llm.New(srv.URL, "", "test-model", 5*time.Second), "test-model", t.TempDir())
		eng.Emit = func(agent.Event) {}
		eng.OnRunDone = func() {}
		return eng
	}
	eng1, eng2 := mkEngine(), mkEngine()
	t.Cleanup(eng1.Stop)
	t.Cleanup(eng2.Stop)
	rec1 := &sessionRecord{ID: "bg1", Title: "bg1"}
	rec2 := &sessionRecord{ID: "bg2", Title: "bg2"}
	rec3 := &sessionRecord{ID: "idle", Title: "idle"}
	b.putRuntime(&sessionRuntime{eng: eng1, rec: rec1})
	b.putRuntime(&sessionRuntime{eng: eng2, rec: rec2})
	b.putRuntime(&sessionRuntime{rec: rec3})

	eng1.Send("一")
	eng2.Send("二")
	if !eng1.Running() || !eng2.Running() {
		t.Fatal("两个后台引擎都应处于运行中")
	}

	b.shutdownAllRuntimes()

	deadline := time.Now().Add(5 * time.Second)
	for (eng1.Running() || eng2.Running()) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if eng1.Running() || eng2.Running() {
		t.Fatalf("退出后仍有引擎运行：eng1=%v eng2=%v", eng1.Running(), eng2.Running())
	}
	for _, id := range []string{"bg1", "bg2", "idle"} {
		if _, err := store.load(id); err != nil {
			t.Fatalf("会话 %s 未被保存：%v", id, err)
		}
	}
}
