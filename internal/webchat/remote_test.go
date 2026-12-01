//go:build windows

package webchat

import (
	"net"
	"testing"

	"win7harness/internal/core"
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
