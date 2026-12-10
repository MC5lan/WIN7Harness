//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/agent"
	"win7harness/internal/core"
)

func newGuardBackend() *Backend {
	return &Backend{cfg: &core.Config{}, runtimes: map[string]*sessionRuntime{}}
}

func TestPluginLifecycleAllowedWhenIdle(t *testing.T) {
	b := newGuardBackend()
	if ok, reason := b.pluginLifecycleAllowed(); !ok {
		t.Fatalf("空闲时应允许：%s", reason)
	}
	if n := b.runningSessionCount(); n != 0 {
		t.Fatalf("running=%d", n)
	}
}

func TestPluginLifecycleBlockedByScheduler(t *testing.T) {
	b := newGuardBackend()
	b.schedActive.Store(1)
	if ok, reason := b.pluginLifecycleAllowed(); ok || reason == "" {
		t.Fatal("后台任务运行时应拒绝")
	}
}

func TestPluginLifecycleBlockedByOneSession(t *testing.T) {
	b := newGuardBackend()
	eng := agent.NewTestEngine(t.TempDir())
	eng.SetRunningForTest(true)
	b.runtimes["s1"] = &sessionRuntime{eng: eng}
	if n := b.runningSessionCount(); n != 1 {
		t.Fatalf("running=%d want 1", n)
	}
	if ok, _ := b.pluginLifecycleAllowed(); ok {
		t.Fatal("会话运行时应拒绝")
	}
}

func TestPluginLifecycleBlockedByManySessions(t *testing.T) {
	b := newGuardBackend()
	for _, id := range []string{"s1", "s2", "s3"} {
		eng := agent.NewTestEngine(t.TempDir())
		eng.SetRunningForTest(true)
		b.runtimes[id] = &sessionRuntime{eng: eng}
	}
	if n := b.runningSessionCount(); n != 3 {
		t.Fatalf("running=%d want 3", n)
	}
}

func TestRunningCountIncludesCurrentEngineOutsideMap(t *testing.T) {
	b := newGuardBackend()
	eng := agent.NewTestEngine(t.TempDir())
	eng.SetRunningForTest(true)
	b.eng = eng
	if n := b.runningSessionCount(); n != 1 {
		t.Fatalf("running=%d want 1", n)
	}
}

func TestToggleRejectedWhileRunning(t *testing.T) {
	b := newGuardBackend()
	eng := agent.NewTestEngine(t.TempDir())
	eng.SetRunningForTest(true)
	b.runtimes["s1"] = &sessionRuntime{eng: eng}
	if _, err := b.togglePlugin("demo", true); err == nil {
		t.Fatal("运行中启用插件应被拒绝")
	}
	if _, err := b.uninstallPlugin("demo"); err == nil {
		t.Fatal("运行中卸载插件应被拒绝")
	}
}
