package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestSessionAttachConcurrentIsIdempotent(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	const n = 32
	results := make(chan *Session, n)
	errs := make(chan error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s, err := c.AttachToTarget(context.Background(), "target-1")
			results <- s
			errs <- err
		}()
	}
	close(start)
	request := ws.request(t)
	if request.Method != "Target.attachToTarget" || request.SessionID != "" {
		t.Fatalf("unexpected attach request: %+v", request)
	}
	var params map[string]interface{}
	_ = json.Unmarshal(request.Params, &params)
	if params["flatten"] != true {
		t.Fatalf("flatten not enabled: %s", request.Params)
	}
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{"sessionId":"session-1"}`)})
	var first *Session
	for i := 0; i < n; i++ {
		s := <-results
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = s
		} else if first != s {
			t.Fatal("concurrent attach returned different Session objects")
		}
	}
	if first == nil || first.ID() != "session-1" {
		t.Fatalf("bad Session: %#v", first)
	}
}

func TestSessionAttachEventBeforeResponseUsesOneSession(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	result := make(chan *Session, 1)
	errCh := make(chan error, 1)
	go func() { s, e := c.AttachToTarget(context.Background(), "target-1"); result <- s; errCh <- e }()
	request := ws.request(t)
	ws.respond(wireMessage{Method: "Target.attachedToTarget", Params: json.RawMessage(`{"sessionId":"session-1","targetInfo":{"targetId":"target-1","type":"page"}}`)})
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{"sessionId":"session-1"}`)})
	select {
	case s := <-result:
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if s == nil || s.ID() != "session-1" {
			t.Fatalf("wrong session: %#v", s)
		}
		c.mu.Lock()
		count := len(c.byID)
		c.mu.Unlock()
		if count != 1 {
			t.Fatalf("session count=%d", count)
		}
	case <-time.After(time.Second):
		t.Fatal("attach did not complete")
	}
}

func TestSessionAttachFailsWhenTargetDetachesBeforeResponse(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	result := make(chan *Session, 1)
	errCh := make(chan error, 1)
	go func() { s, err := c.AttachToTarget(context.Background(), "target-1"); result <- s; errCh <- err }()
	request := ws.request(t)
	ws.respond(wireMessage{Method: "Target.attachedToTarget", Params: json.RawMessage(`{"sessionId":"session-1","targetInfo":{"targetId":"target-1","type":"page"}}`)})
	ws.respond(wireMessage{Method: "Target.detachedFromTarget", Params: json.RawMessage(`{"sessionId":"session-1","targetId":"target-1"}`)})
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{"sessionId":"session-1"}`)})
	select {
	case session := <-result:
		err := <-errCh
		if session != nil || ErrorCode(err) != "detached" {
			t.Fatalf("attach after detach returned session=%v err=%v", session, err)
		}
	case <-time.After(time.Second):
		t.Fatal("attach hung after target detach")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.byID) != 0 || len(c.byTarget) != 0 {
		t.Fatalf("detached session was re-registered: byID=%d byTarget=%d", len(c.byID), len(c.byTarget))
	}
}

func TestSessionAttachWaiterCancellationDoesNotCancelSharedAttach(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstResult := make(chan error, 1)
	go func() {
		_, err := c.AttachToTarget(firstCtx, "target-1")
		firstResult <- err
	}()
	request := ws.request(t)

	secondResult := make(chan *Session, 1)
	secondErr := make(chan error, 1)
	go func() {
		session, err := c.AttachToTarget(context.Background(), "target-1")
		secondResult <- session
		secondErr <- err
	}()
	c.mu.Lock()
	sharedCall := c.attach["target-1"]
	c.mu.Unlock()
	if sharedCall == nil {
		t.Fatal("shared attach was not registered")
	}
	cancelFirst()
	if err := <-firstResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("first waiter error=%v, want context canceled", err)
	}
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{"sessionId":"session-1"}`)})
	select {
	case session := <-secondResult:
		err := <-secondErr
		if err != nil || session == nil || session.ID() != "session-1" {
			t.Fatalf("second waiter session=%v err=%v", session, err)
		}
	case <-time.After(time.Second):
		t.Fatal("second waiter did not complete")
	}
}

func TestSessionAttachTimeoutAllowsRetry(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{AttachTimeout: 50 * time.Millisecond})
	defer c.Close()

	result := make(chan error, 1)
	go func() {
		_, err := c.AttachToTarget(context.Background(), "target-1")
		result <- err
	}()
	firstRequest := ws.request(t)
	if firstRequest.Method != "Target.attachToTarget" {
		t.Fatalf("first method=%q", firstRequest.Method)
	}
	if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first attach error=%v, want deadline exceeded", err)
	}

	retryResult := make(chan error, 1)
	go func() {
		_, err := c.AttachToTarget(context.Background(), "target-1")
		retryResult <- err
	}()
	retryRequest := ws.request(t)
	if retryRequest.Method != "Target.attachToTarget" || retryRequest.ID == firstRequest.ID {
		t.Fatalf("retry did not issue a new attach request: %+v", retryRequest)
	}
	ws.respond(wireMessage{ID: retryRequest.ID, Result: json.RawMessage(`{"sessionId":"session-2"}`)})
	if err := <-retryResult; err != nil {
		t.Fatalf("retry attach failed: %v", err)
	}
}

func TestSetAutoAttachUsesFlattenAndNoFilter(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()
	result := make(chan error, 1)
	go func() { result <- c.SetAutoAttach(context.Background(), true, false) }()
	request := ws.request(t)
	var params map[string]interface{}
	_ = json.Unmarshal(request.Params, &params)
	if params["flatten"] != true {
		t.Fatalf("flatten missing: %s", request.Params)
	}
	if _, ok := params["filter"]; ok {
		t.Fatalf("filter must remain omitted: %s", request.Params)
	}
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{}`)})
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
