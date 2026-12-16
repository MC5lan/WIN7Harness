package cdpwire

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWSClientRoundTripAndFragmentation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srvErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		defer conn.Close()

		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			srvErr <- err
			return
		}
		key := req.Header.Get("Sec-WebSocket-Key")
		accept := WebSocketAccept(key)
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)

		// 读取客户端发来的 masked 文本帧
		ws := &Socket{conn: conn, r: br}
		msg, err := ws.ReadMessage()
		if err != nil {
			srvErr <- err
			return
		}

		// 先发一个 Ping，再发一个两片分片响应
		writeServerFrame := func(fin bool, op byte, p []byte) {
			var b [4]byte
			b[0] = op
			if fin {
				b[0] |= 0x80
			}
			if len(p) <= 125 {
				b[1] = byte(len(p))
				_, _ = conn.Write(b[:2])
			} else {
				b[1] = 126
				binary.BigEndian.PutUint16(b[2:4], uint16(len(p)))
				_, _ = conn.Write(b[:4])
			}
			_, _ = conn.Write(p)
		}
		writeServerFrame(true, 0x9, []byte("hi"))
		reply := "echo:" + string(msg)
		mid := len(reply) / 2
		writeServerFrame(false, 0x1, []byte(reply[:mid]))
		writeServerFrame(true, 0x0, []byte(reply[mid:]))

		// 读出客户端自动回复的 Pong
		_, op, pong, err := ws.readFrame()
		if err != nil || op != 0xA || string(pong) != "hi" {
			srvErr <- fmt.Errorf("expected pong, got op=%d payload=%q err=%v", op, string(pong), err)
			return
		}
		srvErr <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialSocket(ctx, "ws://"+ln.Addr().String()+"/devtools/page/1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	want := strings.Repeat("hello-cdp-", 20)
	if err := c.WriteText([]byte(want)); err != nil {
		t.Fatal(err)
	}
	got, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "echo:"+want {
		t.Fatalf("got %q, want %q", string(got), "echo:"+want)
	}

	if err := <-srvErr; err != nil && err != io.EOF {
		t.Fatal(err)
	}
}
