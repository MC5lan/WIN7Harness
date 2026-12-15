package browser

import (
	"testing"
	"time"
)

func TestCloseAutomationStopsIdleWatcher(t *testing.T) {
	m := &Manager{}
	m.mu.Lock()
	m.ensureIdleWatcherLocked()
	stop := m.stopIdle
	if stop == nil || !m.idleStarted {
		m.mu.Unlock()
		t.Fatal("ensureIdleWatcherLocked 未初始化 watcher")
	}
	m.mu.Unlock()

	m.CloseAutomation()
	select {
	case <-stop:
	case <-time.After(time.Second):
		t.Fatal("CloseAutomation 后 idle watcher 未退出")
	}
	m.mu.Lock()
	if m.idleStarted || m.stopIdle != nil {
		m.mu.Unlock()
		t.Fatalf("watcher 状态未清理：started=%v stopIdle=%v", m.idleStarted, m.stopIdle)
	}
	m.ensureIdleWatcherLocked()
	stop2 := m.stopIdle
	m.mu.Unlock()
	if stop2 == nil || stop2 == stop {
		t.Fatal("CloseAutomation 后再次建连应创建新的 watcher")
	}
	m.CloseAll()
	select {
	case <-stop2:
	case <-time.After(time.Second):
		t.Fatal("CloseAll 后新 idle watcher 未退出")
	}
}
