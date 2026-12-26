package agent

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

const lifecycleFinishSSE = "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

// finishingHookCommand deliberately uses only commands available in cmd.exe.
// The Windows 386 test process can resolve a different system directory via
// WOW64 redirection, so relying on powershell.exe makes this lifecycle test
// fail before the hook has a chance to create its marker file.
func finishingHookCommand() string {
	if runtime.GOOS == "windows" {
		return `echo started > hook.started & ping -n 31 127.0.0.1 >nul`
	}
	return "echo started > hook.started; exec sleep 30"
}

func TestFinishingHookCommandWindowsDoesNotRequirePowerShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows hook command only")
	}
	cmd := finishingHookCommand()
	if strings.Contains(strings.ToLower(cmd), "powershell") {
		t.Fatalf("finishing hook must not depend on PowerShell: %q", cmd)
	}
	if !strings.Contains(strings.ToLower(cmd), "ping -n") {
		t.Fatalf("finishing hook must keep a long-running cmd.exe-compatible wait: %q", cmd)
	}
}

func TestRejectedSendPreservesActiveTurnWrites(t *testing.T) {
	for _, tc := range []struct {
		name   string
		images []string
	}{
		{name: "plain"},
		{name: "with_invalid_attachment", images: []string{filepath.Join(t.TempDir(), "missing.png")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New(nil, "fixture", t.TempDir())
			e.running = true // Stand in for a turn that just wrote and is still active.
			e.MarkWrite("write_file", "active.txt")
			var events []Event
			e.Emit = func(ev Event) { events = append(events, ev) }
			if e.TrySendWithImages("racing message", tc.images) {
				t.Fatal("busy engine accepted another send")
			}
			if !e.turnState.wrote() {
				t.Error("rejected send erased active turn's write flag")
			}
			if paths := e.turnState.changed(); len(paths) != 1 || paths[0] != "active.txt" {
				t.Errorf("rejected send changed active turn's paths: %v", paths)
			}
			if len(events) != 0 || len(e.History()) != 0 {
				t.Errorf("rejected send emitted events or appended history: %+v", events)
			}
		})
	}
}

func TestEngineFinishesJournalBeforeAdmittingNextTurn(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	logDir := t.TempDir()
	workDir := filepath.Join(t.TempDir(), "scope", "fixture", "project", "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const wait = 5 * time.Second
	firstEnd, releaseFirst := make(chan struct{}), make(chan struct{})
	secondRequest, secondCanceled := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		switch requests.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, lifecycleFinishSSE)
		case 2:
			close(secondRequest)
			<-r.Context().Done()
			close(secondCanceled)
		default:
			http.Error(w, "unexpected model request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(srv.CloseClientConnections)
	t.Setenv("HTTP_PROXY", srv.URL)
	client := llm.New(srv.URL+"/v1", "", "fixture", 2*wait)
	client.SetProxy("direct", "")
	client.MaxRetries = -1
	e := New(client, "fixture", workDir)
	e.TurnLogDir = logDir
	const sessionID = "a002"
	e.SetSessionID(sessionID)
	logPath := NewTurnLog(e.TurnLogDir, sessionID).Path
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
	defer release()
	defer e.Stop()
	var allowSuccessor atomic.Bool
	e.Emit = func(ev Event) {
		if ev.Kind == "turn_end" && ev.TurnID == "t1" {
			close(firstEnd)
			<-releaseFirst
		}
	}
	type doneState struct {
		running, admitted bool
		logErr            error
	}
	done := make(chan doneState, 3)
	var callbacks atomic.Int32
	e.OnRunDone = func() {
		state := doneState{running: e.Running()}
		_, state.logErr = os.Stat(logPath)
		if callbacks.Add(1) == 1 && allowSuccessor.Load() {
			state.admitted = e.TrySendWithImages("next user", nil)
		}
		done <- state
	}
	e.Send("first user")
	waitDone(t, firstEnd, wait)
	if e.TrySendWithImages("premature user", nil) {
		t.Fatal("turn_end callback is still running, but a competing send took ownership")
	}
	if !e.Running() || e.Retry() {
		t.Fatal("engine must still own the finishing turn and reject Retry")
	}
	if got := e.Steer("late steer", nil).Status; got != SteerNotRunning {
		t.Fatalf("finishing turn accepted a steer it cannot consume: %v", got)
	}
	e.Stop()
	if e.WasUserStopped() {
		t.Fatal("late Stop reclassified an already completed turn")
	}
	allowSuccessor.Store(true)
	release()
	select {
	case state := <-done:
		if state.running || !errors.Is(state.logErr, os.ErrNotExist) || !state.admitted {
			t.Fatalf("OnRunDone before cleanup or unable to admit successor: %+v", state)
		}
	case <-time.After(wait):
		t.Fatal("missing first OnRunDone")
	}
	waitDone(t, secondRequest, wait)
	data, err := LoadTurnLog(e.TurnLogDir, sessionID)
	if err != nil || len(data.Events) == 0 || data.Events[0].Message == nil || data.Events[0].Message.Content != "next user" {
		t.Fatalf("successor's live journal was lost or contains the wrong start: %+v, %v", data, err)
	}
	e.Stop()
	waitDone(t, secondCanceled, wait)
	select {
	case state := <-done:
		if state.running || !errors.Is(state.logErr, os.ErrNotExist) || !e.WasUserStopped() {
			t.Fatalf("stopped successor did not clean up: %+v, userStopped=%v", state, e.WasUserStopped())
		}
	case <-time.After(wait):
		t.Fatal("missing successor OnRunDone")
	}
	if requests.Load() != 2 || callbacks.Load() != 2 {
		t.Fatalf("want exactly two requests and run completions, got %d / %d", requests.Load(), callbacks.Load())
	}
}

func TestEnginePanicCompletionKeepsRecoveryJournal(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	workDir := filepath.Join(t.TempDir(), "scope", "fixture", "project", "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, lifecycleFinishSSE)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("HTTP_PROXY", srv.URL)
	client := llm.New(srv.URL+"/v1", "", "fixture", 5*time.Second)
	client.SetProxy("direct", "")
	client.MaxRetries = -1
	e := New(client, "fixture", workDir)
	e.TurnLogDir = logDir
	const sessionID = "a003"
	e.SetSessionID(sessionID)
	var panicSteer SteerStatus
	var gotError, runningOnDone bool
	e.Emit = func(ev Event) {
		switch ev.Kind {
		case "content":
			panic("fixture panic")
		case "error":
			gotError = ev.Err
			panicSteer = e.Steer("late steer", nil).Status
		}
	}
	done := make(chan struct{})
	e.OnRunDone = func() {
		runningOnDone = e.Running()
		close(done)
	}
	e.Send("recover this turn")
	waitDone(t, done, 5*time.Second)
	if !gotError || panicSteer != SteerNotRunning || runningOnDone {
		t.Fatalf("incorrect panic cleanup: error=%v steer=%v running=%v", gotError, panicSteer, runningOnDone)
	}
	data, err := LoadTurnLog(logDir, sessionID)
	if err != nil || data.Complete || len(data.Events) == 0 || data.Events[0].Kind != turnEventStart {
		t.Fatalf("panic did not leave an incomplete recoverable journal: %+v, %v", data, err)
	}
}

func TestStopCancelsFinishingHookWithoutReclassifyingTurn(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	workDir := filepath.Join(t.TempDir(), "scope", "fixture", "project", "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	cmd := finishingHookCommand()
	oldCfg := core.Get()
	cfg := core.DefaultConfig()
	cfg.Hooks = []core.Hook{{Event: "turn_end", Command: cmd, TimeoutSec: 12}}
	core.PublishConfig(cfg)
	t.Cleanup(func() { core.PublishConfig(oldCfg) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, lifecycleFinishSSE)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("HTTP_PROXY", srv.URL)
	client := llm.New(srv.URL+"/v1", "", "fixture", 5*time.Second)
	client.SetProxy("direct", "")
	client.MaxRetries = -1
	e := New(client, "fixture", workDir)
	e.TurnLogDir = logDir
	const sessionID = "a004"
	e.SetSessionID(sessionID)
	end, done := make(chan struct{}), make(chan struct{})
	e.Emit = func(ev Event) {
		if ev.Kind == "turn_end" {
			close(end)
		}
	}
	e.OnRunDone = func() { close(done) }
	e.Send("finish before hooks")
	defer func() {
		e.Stop()
		waitDone(t, done, 15*time.Second) // Let cleanup finish even after an assertion failure.
	}()
	waitDone(t, end, 5*time.Second)
	marker := filepath.Join(workDir, "hook.started")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hook process never reached its sleep")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(NewTurnLog(logDir, sessionID).Path); err != nil || !e.Running() {
		t.Fatalf("active final hook lost journal or ownership: %v", err)
	}
	e.Stop()
	waitDone(t, done, 5*time.Second) // Well before the hook's 12-second timeout.
	if e.Running() || e.WasUserStopped() {
		t.Fatal("hook cancellation kept ownership or reclassified the completed response")
	}
	if _, err := os.Stat(NewTurnLog(logDir, sessionID).Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed journal not removed after stopping hook: %v", err)
	}
}
