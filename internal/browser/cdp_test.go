package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"win7harness/internal/browser/internal/cdpwire"
)

func TestDecideFetchAction(t *testing.T) {
	allowed := []string{"oa.corp.local"}

	if ok, r := DecideFetchAction("readonly", false, allowed, "GET", "http://oa.corp.local/daily", "Document"); !ok {
		t.Fatalf("GET Document on allowed host should pass: %s", r)
	}
	if ok, _ := DecideFetchAction("readonly", false, allowed, "GET", "https://evil.example.com/", "Document"); ok {
		t.Fatal("Document redirect outside allowlist must be blocked")
	}
	if ok, _ := DecideFetchAction("readonly", false, allowed, "DELETE", "http://oa.corp.local/item/1", "XHR"); ok {
		t.Fatal("DELETE must be blocked in readonly mode")
	}
	if ok, _ := DecideFetchAction("readonly", false, allowed, "PUT", "http://oa.corp.local/item/1", "Fetch"); ok {
		t.Fatal("PUT must be blocked in readonly mode")
	}
	if ok, _ := DecideFetchAction("readonly", false, allowed, "POST", "http://oa.corp.local/query", "XHR"); !ok {
		t.Fatal("POST query should pass when blockPost=false")
	}
	if ok, _ := DecideFetchAction("readonly", true, allowed, "POST", "http://oa.corp.local/query", "XHR"); ok {
		t.Fatal("POST should be blocked when blockPost=true")
	}
	if ok, _ := DecideFetchAction("interactive", true, allowed, "DELETE", "http://oa.corp.local/item/1", "XHR"); !ok {
		t.Fatal("interactive mode should allow DELETE when host is allowed")
	}
}

func TestDiscoverTargetsAndCDPRPC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/list" {
			_, _ = w.Write([]byte(`[{"id":"t1","type":"page","title":"OA","url":"http://oa.corp.local","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/t1"}]`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	targets, err := DiscoverTargets(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].ID != "t1" {
		t.Fatalf("unexpected targets: %+v", targets)
	}

	// Mock CDP WebSocket server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		accept := cdpwire.WebSocketAccept(req.Header.Get("Sec-WebSocket-Key"))
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)

		ws := cdpwire.WrapSocket(conn, br)
		raw, err := ws.ReadMessage()
		if err != nil {
			return
		}
		var rpc cdpRequest
		_ = json.Unmarshal(raw, &rpc)
		resp, _ := json.Marshal(map[string]interface{}{
			"id":     rpc.ID,
			"result": map[string]interface{}{"frameId": "f1"},
		})
		frame := append([]byte{0x81, byte(len(resp))}, resp...)
		_, _ = conn.Write(frame)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialCDP(ctx, "ws://"+ln.Addr().String()+"/devtools/page/1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.Navigate(ctx, "http://oa.corp.local/daily"); err != nil {
		t.Fatal(err)
	}
}
