//go:build windows

package webchat

import (
	"net"
	"testing"

	"win7harness/internal/core"
	"win7harness/internal/remote"
)

func TestRemoteConsoleLifecycle(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg := core.DefaultConfig()
	cfg.RemoteLAN = false
	cfg.RemoteHTTPS = false
	cfg.RemotePort = port
	b := &Backend{cfg: cfg, store: &sessionStore{dir: t.TempDir()}, workDir: t.TempDir()}
	state, err := b.startRemote()
	if err != nil {
		t.Fatal(err)
	}
	if state["running"] != true {
		t.Fatalf("remote not running: %+v", state)
	}
	if state["pair"] == "" || state["code"] == "" {
		t.Fatalf("missing pairing info: %+v", state)
	}
	if _, err := b.stopRemote(); err != nil {
		t.Fatal(err)
	}
	if b.remoteState()["running"] != false {
		t.Fatal("remote still running")
	}
}

func TestRemoteCommandTargetsSelectedSession(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	for _, rec := range []*sessionRecord{{ID: "s1", Title: "one"}, {ID: "s2", Title: "two"}} {
		if err := store.save(rec); err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.load("s1")
	if err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: core.DefaultConfig(), store: store, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	b.session = first

	b.handleRemoteCommand(remote.Command{ID: "c1", Text: "hello", SessionID: "s2"})
	if got := b.activeSession(); got == nil || got.ID != "s2" {
		t.Fatalf("带 session_id 的指令应切换到目标会话，当前=%+v", got)
	}

	// 不存在的会话不能把活动会话切走。
	b.handleRemoteCommand(remote.Command{ID: "c2", Text: "hi", SessionID: "missing"})
	if got := b.activeSession(); got == nil || got.ID != "s2" {
		t.Fatalf("未知会话不应切换活动会话，当前=%+v", got)
	}
}
