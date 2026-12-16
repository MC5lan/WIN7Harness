package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

type testSocket struct {
	in      chan []byte
	out     chan []byte
	closed  chan struct{}
	closeMu sync.Once
}

func newTestSocket() *testSocket {
	return &testSocket{in: make(chan []byte, 128), out: make(chan []byte, 128), closed: make(chan struct{})}
}
func (s *testSocket) ReadMessage() ([]byte, error) {
	select {
	case b := <-s.in:
		return b, nil
	case <-s.closed:
		return nil, io.EOF
	}
}
func (s *testSocket) WriteText(b []byte) error {
	select {
	case s.out <- append([]byte(nil), b...):
		return nil
	case <-s.closed:
		return io.ErrClosedPipe
	}
}
func (s *testSocket) Close() error { s.closeMu.Do(func() { close(s.closed) }); return nil }
func (s *testSocket) request(t *testing.T) wireMessage {
	t.Helper()
	select {
	case raw := <-s.out:
		var m wireMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	case <-time.After(time.Second):
		t.Fatal("request not written")
		return wireMessage{}
	}
}
func (s *testSocket) respond(m wireMessage) { b, _ := json.Marshal(m); s.in <- b }

func TestSessionCallInjectsSessionIDAndRoutesResponsesByID(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	s1 := newSession(c, "session-1", TargetInfo{TargetID: "target-1"})
	s2 := newSession(c, "session-2", TargetInfo{TargetID: "target-2"})
	c.mu.Lock()
	c.byID[s1.id] = s1
	c.byID[s2.id] = s2
	c.mu.Unlock()
	results := make(chan string, 2)
	var wg sync.WaitGroup
	for _, s := range []*Session{s1, s2} {
		wg.Add(1)
		go func(s *Session) {
			defer wg.Done()
			var out struct {
				Value string `json:"value"`
			}
			if err := s.Call(context.Background(), "Runtime.evaluate", map[string]string{"expression": "1"}, &out); err != nil {
				results <- err.Error()
				return
			}
			results <- out.Value
		}(s)
	}
	r1, r2 := ws.request(t), ws.request(t)
	if r1.SessionID == r2.SessionID || (r1.SessionID != "session-1" && r1.SessionID != "session-2") {
		t.Fatalf("session routing: %#v %#v", r1, r2)
	}
	ws.respond(wireMessage{ID: r2.ID, Result: json.RawMessage(`{"value":"second"}`)})
	ws.respond(wireMessage{ID: r1.ID, Result: json.RawMessage(`{"value":"first"}`)})
	wg.Wait()
	close(results)
	got := map[string]bool{}
	for result := range results {
		got[result] = true
	}
	if !got["first"] || !got["second"] {
		t.Fatalf("responses misrouted: %v", got)
	}
}

func TestSessionEventsRouteToOwnerAndBrowserEventsUseDefaultQueue(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{EventQueueSize: 4})
	defer c.Close()
	s1 := newSession(c, "session-1", TargetInfo{TargetID: "target-1"})
	s2 := newSession(c, "session-2", TargetInfo{TargetID: "target-2"})
	c.mu.Lock()
	c.byID[s1.id], c.byID[s2.id] = s1, s2
	c.mu.Unlock()
	ws.respond(wireMessage{Method: "Runtime.consoleAPICalled", SessionID: "session-2", Params: json.RawMessage(`{"owner":2}`)})
	ws.respond(wireMessage{Method: "Browser.downloadProgress", Params: json.RawMessage(`{"browser":true}`)})
	select {
	case event := <-s2.Events():
		if event.SessionID != s2.ID() || string(event.Params) != `{"owner":2}` {
			t.Fatalf("session event routed incorrectly: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("session event not delivered")
	}
	if len(s1.Events()) != 0 {
		t.Fatal("session event leaked to another session")
	}
	select {
	case event := <-c.Events():
		if event.Method != "Browser.downloadProgress" {
			t.Fatalf("browser event routed incorrectly: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("browser event not delivered to default channel")
	}
}

func TestSessionDetachFailsPendingAndInvalidates(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	s := newSession(c, "s1", TargetInfo{TargetID: "t1"})
	c.mu.Lock()
	c.byID[s.id] = s
	c.byTarget[s.targetID] = s
	c.mu.Unlock()
	result := make(chan error, 1)
	go func() { result <- s.Call(context.Background(), "Runtime.evaluate", nil, nil) }()
	_ = ws.request(t)
	ws.respond(wireMessage{Method: "Target.detachedFromTarget", Params: json.RawMessage(`{"sessionId":"s1","targetId":"t1"}`)})
	select {
	case err := <-result:
		if ErrorCode(err) != "detached" {
			t.Fatalf("want detached, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pending call hung after detach")
	}
	if err := s.Call(context.Background(), "Runtime.evaluate", nil, nil); ErrorCode(err) != "detached" {
		t.Fatalf("subsequent call should fail detached: %v", err)
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("Session.Done still open")
	}
}

func TestSessionEventQueueDropsOldestAndDoesNotBlockReader(t *testing.T) {
	ws := newTestSocket()
	loggerRelease := make(chan struct{})
	defer close(loggerRelease)
	c := NewConn(ws, Options{EventQueueSize: 2, Logger: func(LogRecord) { <-loggerRelease }})
	defer c.Close()
	s := newSession(c, "s1", TargetInfo{TargetID: "t1"})
	c.mu.Lock()
	c.byID[s.id] = s
	c.mu.Unlock()
	for _, value := range []string{"1", "2", "3"} {
		ws.respond(wireMessage{Method: "Runtime.consoleAPICalled", SessionID: "s1", Params: json.RawMessage(`{"n":` + value + `}`)})
	}
	deadline := time.After(time.Second)
	for s.DroppedEvents() == 0 {
		select {
		case <-deadline:
			t.Fatal("event queue did not overflow")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	first := <-s.Events()
	second := <-s.Events()
	if string(first.Params) != `{"n":2}` || string(second.Params) != `{"n":3}` {
		t.Fatalf("oldest event was not dropped: %s %s", first.Params, second.Params)
	}
	if s.DroppedEvents() != 1 {
		t.Fatalf("dropped=%d want 1", s.DroppedEvents())
	}
	go func() { ws.respond(wireMessage{ID: 99, Result: json.RawMessage(`{}`)}) }()
	// The reader stays responsive to a subsequent browser event even with a full queue.
	ws.respond(wireMessage{Method: "Runtime.consoleAPICalled", Params: json.RawMessage(`{}`)})
	select {
	case <-c.Events():
	case <-time.After(time.Second):
		t.Fatal("reader blocked by full event queue or logger")
	}
}

func TestSessionSocketDisconnectFailsAllPendingAndFutureCalls(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	s := newSession(c, "s1", TargetInfo{TargetID: "t1"})
	c.mu.Lock()
	c.byID[s.id] = s
	c.mu.Unlock()
	result := make(chan error, 1)
	go func() { result <- s.Call(context.Background(), "Runtime.evaluate", nil, nil) }()
	_ = ws.request(t)
	_ = ws.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected disconnect error")
		}
	case <-time.After(time.Second):
		t.Fatal("pending call hung after disconnect")
	}
	if err := s.Call(context.Background(), "Runtime.evaluate", nil, nil); err == nil {
		t.Fatal("future session call should fail")
	}
	if err := c.Call(context.Background(), "Browser.getVersion", nil, nil); err == nil {
		t.Fatal("future browser call should fail")
	}
}

func TestSessionLogsContainStableFields(t *testing.T) {
	ws := newTestSocket()
	records := make(chan LogRecord, 4)
	c := NewConn(ws, Options{Logger: func(r LogRecord) { records <- r }})
	defer c.Close()
	c.acceptAttached(json.RawMessage(`{"sessionId":"s1","targetInfo":{"targetId":"t1","type":"page"}}`))
	select {
	case record := <-records:
		if record.Session != "s1" || record.Target != "t1" || record.Page != "" || record.Frame != "" {
			t.Fatalf("missing structured fields: %+v", record)
		}
	case <-time.After(time.Second):
		t.Fatal("attach log missing")
	}
}

func TestSessionErrorCodeAndContextCancellation(t *testing.T) {
	if ErrorCode(detachedError("detached")) != "detached" {
		t.Fatal("detached error code missing")
	}
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	s := newSession(c, "s1", TargetInfo{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := s.Call(ctx, "Runtime.evaluate", nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context cancellation not preserved: %v", err)
	}
}
