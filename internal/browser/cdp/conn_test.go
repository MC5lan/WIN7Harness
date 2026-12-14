package cdp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDialUsesBrowserWebSocketFromVersion(t *testing.T) {
	ws := newTestSocket()
	var dialed int32
	var gotURL atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/version" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"Browser": "Chrome/109", "webSocketDebuggerUrl": "ws://127.0.0.1:9222/devtools/browser/test"})
	}))
	defer server.Close()
	c, err := Dial(context.Background(), server.URL, Options{DialSocket: func(_ context.Context, url string) (WebSocket, error) {
		atomic.AddInt32(&dialed, 1)
		gotURL.Store(url)
		return ws, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if atomic.LoadInt32(&dialed) != 1 || gotURL.Load() != "ws://127.0.0.1:9222/devtools/browser/test" {
		t.Fatalf("wrong browser socket dial: %d %v", dialed, gotURL.Load())
	}
	// Independent target sessions share this Conn and therefore the one socket.
	result := make(chan error, 1)
	go func() { result <- c.Call(context.Background(), "Browser.getVersion", nil, &map[string]interface{}{}) }()
	request := ws.request(t)
	if request.Method != "Browser.getVersion" {
		t.Fatalf("unexpected request: %+v", request)
	}
	ws.respond(wireMessage{ID: request.ID, Result: json.RawMessage(`{}`)})
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("browser RPC hung")
	}
}

func TestBrowserEventQueueOverflowDropsOldest(t *testing.T) {
	ws := newTestSocket()
	c := NewConn(ws, Options{EventQueueSize: 2})
	defer c.Close()
	for i := 1; i <= 3; i++ {
		ws.respond(wireMessage{Method: "Browser.downloadProgress", Params: json.RawMessage(`{"n":` + string(rune('0'+i)) + `}`)})
	}
	deadline := time.After(time.Second)
	for c.DroppedEvents() == 0 {
		select {
		case <-deadline:
			t.Fatal("browser queue did not overflow")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	a, b := <-c.Events(), <-c.Events()
	if string(a.Params) != `{"n":2}` || string(b.Params) != `{"n":3}` {
		t.Fatalf("wrong browser events: %s %s", a.Params, b.Params)
	}
}
