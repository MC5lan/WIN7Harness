//go:build windows

package webchat

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
	"win7harness/internal/session"
)

func lifecycleTestClient(url string) *llm.Client {
	c := llm.New(url, "", "lifecycle-test", 5*time.Second)
	c.SetProxy("direct", "")
	c.MaxRetries = -1
	return c
}

func TestSendWhileRunningPreservesPendingSettings(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	entered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		_, _ = io.Copy(io.Discard, r.Body)
		close(entered)
		<-r.Context().Done()
	}))
	defer srv.Close()
	eng := agent.New(lifecycleTestClient(srv.URL), "lifecycle-test", t.TempDir())
	done := make(chan struct{})
	eng.OnRunDone = func() { close(done) }
	defer func() {
		eng.Stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("running engine did not stop")
		}
	}()
	eng.Send("active turn")
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("active turn did not reach model")
	}

	// A rejected send must not try to save or consume the staged settings.
	// The missing config also makes an incorrect settings application observable.
	pending := &settingsForm{Model: "staged-model"}
	b := &Backend{eng: eng, pendingSettings: pending}
	got, err := b.send("second message")
	if got != nil || err == nil || err.Error() != "正在生成，请先停止或等待完成" {
		t.Errorf("busy send returned %+v, %v", got, err)
	}
	if b.pendingSettings != pending || b.eng != eng || !eng.Running() || len(eng.History()) != 1 {
		t.Error("rejected send consumed settings or changed the running engine")
	}
}

func TestSendPlainToRuntimeReturnsReplacementEngineTurnID(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	priorCfg, priorLowMemory := core.Get(), core.LowMemory()
	t.Cleanup(func() {
		core.PublishConfig(priorCfg)
		core.SetLowMemory(priorLowMemory)
		session.SetCurrentConv("")
	})
	const oldModel = "lifecycle-test"
	const newModel = "replacement-test"
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Model != oldModel && req.Model != newModel) {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if req.Model == newModel {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	workDir := t.TempDir()
	old := agent.New(lifecycleTestClient(srv.URL), oldModel, workDir)
	done := make(chan struct{}, 2)
	old.OnRunDone = func() { done <- struct{}{} }
	// A replacement Engine starts at t1; give the prior instance two turns so the IDs differ.
	for i := 0; i < 2; i++ {
		old.Send("prior prompt")
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			old.Stop()
			t.Fatal("prior turn did not complete")
		}
	}

	cfg := core.DefaultConfig()
	cfg.Model, cfg.WorkDir = oldModel, workDir
	cfg.Providers = []core.Provider{{ID: "lifecycle-provider", BaseURL: srv.URL, Model: oldModel, NoAuth: true}}
	rec := &sessionRecord{ID: "replacement-turn-id", Title: "lifecycle"}
	rt := &sessionRuntime{eng: old, rec: rec, model: oldModel}
	b := &Backend{cfg: cfg, workDir: workDir, eng: old, model: oldModel, session: rec, store: &sessionStore{dir: t.TempDir()}}
	b.putRuntime(rt)
	defer b.stopStreamCoalescer()
	var startID string
	newDone := make(chan struct{}, 1)
	b.dispatchFn = func(fn string, value interface{}) {
		switch fn {
		case "agentEvent":
			ev := value.(map[string]interface{})
			if ev["kind"] == "turn_start" {
				startID, _ = ev["turn_id"].(string)
			}
		case "sessionsChanged":
			rows := value.([]map[string]interface{})
			if len(rows) == 1 && rows[0]["id"] == rec.ID && rows[0]["running"] == false {
				newDone <- struct{}{}
			}
		}
	}
	b.pendingSettings = &settingsForm{ProviderID: cfg.Provider().ID, Model: newModel, WorkDir: workDir,
		NoAuth: true, ProxyMode: "direct", TimeoutSec: 5, VerifyMode: "off"}
	got, err := b.sendPlainToRuntime(rt, rec.ID, "new prompt", "replacement-client-id", true)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-newDone:
	case <-time.After(10 * time.Second):
		b.eng.Stop()
		t.Fatal("replacement turn did not complete")
	}
	if b.eng == old || b.eng.Model != newModel || old.CurrentTurnID() != "t2" || startID != "t1" {
		t.Fatalf("fixture did not replace engine with different turn IDs: model=%q old=%q emitted=%q", b.eng.Model, old.CurrentTurnID(), startID)
	}
	if got != startID {
		t.Errorf("returned turn_id=%q, want replacement turn_start turn_id=%q", got, startID)
	}
}

func TestSessionTerminalSidebarRefreshFollowsRunDone(t *testing.T) {
	for _, tc := range []struct {
		kind        string
		wantHistory int
	}{
		{kind: "turn_end", wantHistory: 2},
		{kind: "error", wantHistory: 1},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Setenv("WIN7HARNESS_HOME", t.TempDir())
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.kind == "error" {
					http.Error(w, "scripted error", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"scripted answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			store := &sessionStore{dir: t.TempDir()}
			rec := &sessionRecord{ID: "terminal-sidebar", Title: "lifecycle"}
			if err := store.save(rec); err != nil {
				t.Fatal(err)
			}
			eng := agent.New(lifecycleTestClient(srv.URL), "lifecycle-test", t.TempDir())
			b := &Backend{eng: eng, store: store, session: rec}
			b.putRuntime(&sessionRuntime{eng: eng, rec: rec})
			defer b.stopStreamCoalescer()
			var phase, persistErr string
			var refreshes []string
			var updatedAtTerminal time.Time
			b.dispatchFn = func(fn string, value interface{}) {
				switch fn {
				case "sessionsChanged":
					rows := value.([]map[string]interface{})
					if len(rows) != 1 || rows[0]["id"] != rec.ID || rows[0]["running"] != false {
						refreshes = append(refreshes, "bad sidebar payload")
					}
					refreshes = append(refreshes, phase)
				case "agentEvent":
					if value.(map[string]interface{})["kind"] != tc.kind {
						return
					}
					loaded, err := store.load(rec.ID)
					if err != nil {
						persistErr = err.Error()
					} else if len(loaded.Messages) != tc.wantHistory {
						persistErr = "terminal event dispatched before the history was written"
					} else {
						updatedAtTerminal = loaded.Updated
					}
				}
			}
			eng.Emit = func(ev agent.Event) {
				if ev.Kind == tc.kind {
					phase = "terminal event"
				}
				b.emitFor(rec.ID, ev)
			}
			done := make(chan struct{})
			eng.OnRunDone = func() {
				phase = "run done"
				b.onSessionRunDone(rec.ID)
				close(done)
			}
			eng.Send("fixed prompt")
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				eng.Stop()
				t.Fatal("run did not finish")
			}
			if persistErr != "" || updatedAtTerminal.IsZero() {
				t.Errorf("terminal persistence failed: %q (updated %v)", persistErr, updatedAtTerminal)
			}
			if len(refreshes) != 1 || refreshes[0] != "run done" {
				t.Errorf("sidebar refreshes = %q, want one idle refresh at run done", refreshes)
			}
			if !rec.Updated.Equal(updatedAtTerminal) {
				t.Errorf("terminal history was saved again in run-done: %v != %v", rec.Updated, updatedAtTerminal)
			}
		})
	}
}

func TestSessionErrorOutsideRunRefreshesSidebarImmediately(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	eng := agent.New(nil, "lifecycle-test", t.TempDir())
	rt := &sessionRuntime{eng: eng, rec: &sessionRecord{ID: "no-run-error", Title: "lifecycle"}}
	b := &Backend{eng: eng, store: &sessionStore{dir: t.TempDir()}, session: rt.rec}
	b.putRuntime(rt)
	refreshes := 0
	b.dispatchFn = func(fn string, v interface{}) {
		if fn == "sessionsChanged" {
			refreshes++
		}
	}
	b.emitFor(rt.rec.ID, agent.Event{Kind: "error", Err: true, Text: "queued send failed"})
	if refreshes != 1 {
		t.Errorf("sidebar refreshes = %d, want one immediate refresh", refreshes)
	}
	if rt.consumeEndSaved() {
		t.Error("an error with no active run must not mark a run as saved")
	}
}
