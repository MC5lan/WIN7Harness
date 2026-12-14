package cdpwire

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMaxMessage = 16 << 20 // 16MB：足够容纳截图 base64，同时防止 32 位进程 OOM
)

// Socket 是纯标准库实现的轻量 RFC 6455 客户端，专用于本机 CDP WebSocket 通信。
type Socket struct {
	conn    net.Conn
	r       *bufio.Reader
	writeMu sync.Mutex
	closeMu sync.Mutex
	closed  bool
}

func DialSocket(ctx context.Context, rawURL string) (*Socket, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("不支持的 WebSocket 协议: %s", u.Scheme)
	}
	host := u.Host
	if u.Port() == "" {
		if scheme == "wss" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var nc net.Conn
	if scheme == "wss" {
		nc, err = (&tls.Dialer{NetDialer: dialer}).DialContext(ctx, "tcp", host)
	} else {
		nc, err = dialer.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = nc.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)
	reqPath := u.RequestURI()
	if reqPath == "" {
		reqPath = "/"
	}

	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		reqPath, u.Host, wsKey)
	if deadline, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(deadline)
	} else {
		_ = nc.SetDeadline(time.Now().Add(8 * time.Second))
	}
	if _, err := io.WriteString(nc, req); err != nil {
		_ = nc.Close()
		return nil, err
	}

	br := bufio.NewReaderSize(nc, 64*1024)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = nc.Close()
		return nil, fmt.Errorf("WebSocket 握手失败: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = nc.Close()
		return nil, fmt.Errorf("WebSocket 握手状态异常: %s", resp.Status)
	}
	wantAccept := WebSocketAccept(wsKey)
	if strings.TrimSpace(resp.Header.Get("Sec-WebSocket-Accept")) != wantAccept {
		_ = nc.Close()
		return nil, errors.New("WebSocket Sec-WebSocket-Accept 校验失败")
	}
	_ = nc.SetDeadline(time.Time{})
	return WrapSocket(nc, br), nil
}

func WebSocketAccept(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

func (c *Socket) WriteText(data []byte) error {
	return c.writeFrame(0x1, data)
}

func (c *Socket) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()
	_ = c.writeFrame(0x8, nil)
	return c.conn.Close()
}

func (c *Socket) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	var hdr [14]byte
	hdr[0] = 0x80 | (opcode & 0x0F)
	n := len(payload)
	hdrLen := 2
	switch {
	case n <= 125:
		hdr[1] = 0x80 | byte(n)
	case n <= 65535:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hdrLen = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hdrLen = 10
	}

	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	copy(hdr[hdrLen:hdrLen+4], mask[:])
	hdrLen += 4

	buf := make([]byte, hdrLen+n)
	copy(buf[:hdrLen], hdr[:hdrLen])
	for i := 0; i < n; i++ {
		buf[hdrLen+i] = payload[i] ^ mask[i&3]
	}

	_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	_, err := c.conn.Write(buf)
	_ = c.conn.SetWriteDeadline(time.Time{})
	return err
}

func (c *Socket) ReadMessage() ([]byte, error) {
	var msgBuf []byte
	var msgOp byte
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case 0x8: // Close
			_ = c.Close()
			return nil, io.EOF
		case 0x9: // Ping
			_ = c.writeFrame(0xA, payload)
			continue
		case 0xA: // Pong
			continue
		case 0x1, 0x2: // Text / Binary
			if msgOp != 0 {
				return nil, errors.New("收到意外的新数据帧（前一条分片未结束）")
			}
			msgOp = op
			if len(payload) > wsMaxMessage {
				return nil, errors.New("WebSocket 消息超过大小上限")
			}
			if fin {
				return payload, nil
			}
			msgBuf = append(msgBuf, payload...)
		case 0x0: // Continuation
			if msgOp == 0 {
				return nil, errors.New("收到孤立的 WebSocket Continuation 帧")
			}
			if len(msgBuf)+len(payload) > wsMaxMessage {
				return nil, errors.New("WebSocket 分片消息超过大小上限")
			}
			msgBuf = append(msgBuf, payload...)
			if fin {
				return msgBuf, nil
			}
		default:
			return nil, fmt.Errorf("不支持的 WebSocket opcode: 0x%x", op)
		}
	}
}

func (c *Socket) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(c.r, h[:]); err != nil {
		return false, 0, nil, err
	}
	fin = (h[0] & 0x80) != 0
	opcode = h[0] & 0x0F
	masked := (h[1] & 0x80) != 0
	plen := uint64(h[1] & 0x7F)

	switch plen {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(c.r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(c.r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		plen = binary.BigEndian.Uint64(ext[:])
	}
	if plen > wsMaxMessage {
		return false, 0, nil, fmt.Errorf("WebSocket 帧过大: %d 字节", plen)
	}

	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(c.r, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, int(plen))
	if plen > 0 {
		if _, err = io.ReadFull(c.r, payload); err != nil {
			return false, 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i&3]
			}
		}
	}
	return fin, opcode, payload, nil
}

// WrapSocket wraps an upgraded WebSocket and its buffered reader.
func WrapSocket(conn net.Conn, reader *bufio.Reader) *Socket {
	return &Socket{conn: conn, r: reader}
}
