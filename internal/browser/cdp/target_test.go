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

// SPEC-035 AC-1：隔离 Context 的创建命令与返回解析。
func TestTargetCreateBrowserContextRequest(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()

	type result struct {
		bc  BrowserContext
		err error
	}
	done := make(chan result, 1)
	go func() {
		bc, err := c.CreateBrowserContext(context.Background())
		done <- result{bc: bc, err: err}
	}()
	req := ws.request(t)
	if req.Method != "Target.createBrowserContext" {
		t.Fatalf("method=%q", req.Method)
	}
	var params map[string]interface{}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if len(params) != 0 {
		t.Fatalf("createBrowserContext 不应带参数：%s", req.Params)
	}
	ws.respond(wireMessage{ID: req.ID, Result: json.RawMessage(`{"browserContextId":"ctx-1"}`)})
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.bc.ID != "ctx-1" {
		t.Fatalf("browserContextId=%q", got.bc.ID)
	}
}

// SPEC-035 AC-1：列举存活 Context 时解析 browserContextIds。
func TestTargetBrowserContextsParsesIDs(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()

	type result struct {
		ids []string
		err error
	}
	done := make(chan result, 1)
	go func() {
		ids, err := c.BrowserContexts(context.Background())
		done <- result{ids: ids, err: err}
	}()
	req := ws.request(t)
	if req.Method != "Target.getBrowserContexts" {
		t.Fatalf("method=%q", req.Method)
	}
	ws.respond(wireMessage{ID: req.ID, Result: json.RawMessage(`{"browserContextIds":["ctx-1","ctx-2"]}`)})
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if len(got.ids) != 2 || got.ids[0] != "ctx-1" || got.ids[1] != "ctx-2" {
		t.Fatalf("ids=%v", got.ids)
	}
}

// SPEC-035 AC-1：销毁 Context 时携带 browserContextId。
func TestTargetDisposeBrowserContextSendsID(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()

	done := make(chan error, 1)
	go func() { done <- c.DisposeBrowserContext(context.Background(), "ctx-9") }()
	req := ws.request(t)
	if req.Method != "Target.disposeBrowserContext" {
		t.Fatalf("method=%q", req.Method)
	}
	var params map[string]interface{}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["browserContextId"] != "ctx-9" {
		t.Fatalf("browserContextId 未传递：%s", req.Params)
	}
	ws.respond(wireMessage{ID: req.ID, Result: json.RawMessage(`{}`)})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// SPEC-035 AC-4：createTarget 携带正确的 browserContextId；默认上下文不携带该字段。
func TestTargetCreateTargetCarriesBrowserContextID(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{})
	defer c.Close()

	type result struct {
		info TargetInfo
		err  error
	}
	done := make(chan result, 1)
	go func() {
		info, err := c.CreateTarget(context.Background(), "about:blank", "ctx-7")
		done <- result{info: info, err: err}
	}()
	req := ws.request(t)
	if req.Method != "Target.createTarget" {
		t.Fatalf("method=%q", req.Method)
	}
	var params map[string]interface{}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["url"] != "about:blank" || params["browserContextId"] != "ctx-7" {
		t.Fatalf("createTarget 参数异常：%s", req.Params)
	}
	if len(params) != 2 {
		t.Fatalf("createTarget 不应多发参数：%s", req.Params)
	}
	ws.respond(wireMessage{ID: req.ID, Result: json.RawMessage(`{"targetId":"target-7"}`)})
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.info.TargetID != "target-7" {
		t.Fatalf("targetId=%q", got.info.TargetID)
	}

	// 空 ContextId 表示默认持久 Context：请求体里不能出现 browserContextId。
	done2 := make(chan error, 1)
	go func() {
		_, err := c.CreateTarget(context.Background(), "about:blank", "")
		done2 <- err
	}()
	req2 := ws.request(t)
	var params2 map[string]interface{}
	if err := json.Unmarshal(req2.Params, &params2); err != nil {
		t.Fatal(err)
	}
	if _, ok := params2["browserContextId"]; ok {
		t.Fatalf("默认 Context 不应携带 browserContextId：%s", req2.Params)
	}
	ws.respond(wireMessage{ID: req2.ID, Result: json.RawMessage(`{"targetId":"target-8"}`)})
	if err := <-done2; err != nil {
		t.Fatal(err)
	}
}

// 连接在 session.Err() 检查之后关闭时，detach 应保持幂等。
func TestDetachFromTargetIgnoresConnectionClosed(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(failingWriteSocket{testSocket: ws}, Options{})
	defer c.Close()
	session := newSession(c, "session-1", TargetInfo{TargetID: "target-1"})
	c.mu.Lock()
	c.byID[session.id] = session
	c.mu.Unlock()

	if err := c.DetachFromTarget(context.Background(), session); err != nil {
		t.Fatalf("关闭后的 detach 应幂等，实际 %v", err)
	}
}

type failingWriteSocket struct{ *testSocket }

func (s failingWriteSocket) WriteText([]byte) error { return errors.New("socket write failed") }
