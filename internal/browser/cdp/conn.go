package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/internal/cdpwire"
)

const DefaultEventQueueSize = 1024
const DefaultAttachTimeout = 30 * time.Second

type WebSocket interface {
	ReadMessage() ([]byte, error)
	WriteText([]byte) error
	Close() error
}

type Options struct {
	EventQueueSize int
	AttachTimeout  time.Duration
	Logger         func(LogRecord)
	// DialSocket is primarily useful for deterministic transport tests.
	DialSocket func(context.Context, string) (WebSocket, error)
}

type LogRecord struct {
	Level   string            `json:"level"`
	Message string            `json:"message"`
	Session string            `json:"session"`
	Target  string            `json:"target"`
	Page    string            `json:"page"`
	Frame   string            `json:"frame"`
	Fields  map[string]string `json:"fields,omitempty"`
}

type Event struct {
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	SessionID string          `json:"sessionId,omitempty"`
}

type protocolError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	Kind    string          `json:"-"`
}

func (e *protocolError) Error() string {
	if e.Kind == string(core.CodeDetached) {
		return "detached: " + e.Message
	}
	return fmt.Sprintf("CDP error (%d): %s", e.Code, e.Message)
}

func detachedError(reason string) error {
	return &protocolError{Code: -32000, Message: reason, Kind: string(core.CodeDetached)}
}

func ErrorCode(err error) string {
	var pe *protocolError
	if errors.As(err, &pe) && pe.Kind != "" {
		return pe.Kind
	}
	return ""
}

type wireMessage struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *protocolError  `json:"error,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type pendingCall struct {
	session *Session
	result  chan wireMessage
}

type Conn struct {
	ws       WebSocket
	mu       sync.Mutex
	closed   bool
	closeErr error
	nextID   int64
	pending  map[int64]pendingCall
	byID     map[string]*Session
	byTarget map[string]*Session
	attach   map[string]*attachCall

	done          chan struct{}
	browserQ      chan Event
	queueSize     int
	attachTimeout time.Duration
	logQ          chan LogRecord
	logger        func(LogRecord)
	dropped       uint64
	closeOnce     sync.Once
}

type attachCall struct {
	done     chan struct{}
	session  *Session
	err      error
	detached bool
}

// Dial discovers /json/version and opens exactly one browser-level WebSocket.
func Dial(ctx context.Context, baseURL string, opts Options) (*Conn, error) {
	version, err := cdpwire.DiscoverVersion(ctx, baseURL)
	if err != nil {
		return nil, err
	}
	if version.WebSocketDebuggerURL == "" {
		return nil, errors.New("CDP /json/version omitted webSocketDebuggerUrl")
	}
	if _, err := cdpwire.CheckCDPURL(version.WebSocketDebuggerURL); err != nil {
		return nil, err
	}
	dial := opts.DialSocket
	if dial == nil {
		dial = func(ctx context.Context, rawURL string) (WebSocket, error) {
			return cdpwire.DialSocket(ctx, rawURL)
		}
	}
	ws, err := dial(ctx, version.WebSocketDebuggerURL)
	if err != nil {
		return nil, err
	}
	return NewConn(ws, opts), nil
}

// NewConn creates a routed connection around an already-established socket.
// Dial is preferred for production because it discovers /json/version.
func NewConn(ws WebSocket, opts Options) *Conn {
	queueSize := opts.EventQueueSize
	if queueSize <= 0 {
		queueSize = DefaultEventQueueSize
	}
	attachTimeout := opts.AttachTimeout
	if attachTimeout <= 0 {
		attachTimeout = DefaultAttachTimeout
	}
	logger := opts.Logger
	if logger == nil {
		logger = func(record LogRecord) {
			data, err := json.Marshal(record)
			if err == nil {
				log.Print(string(data))
			}
		}
	}
	c := &Conn{
		ws: ws, pending: make(map[int64]pendingCall), byID: make(map[string]*Session),
		byTarget: make(map[string]*Session), attach: make(map[string]*attachCall),
		done: make(chan struct{}), browserQ: make(chan Event, queueSize), queueSize: queueSize, attachTimeout: attachTimeout,
		logQ: make(chan LogRecord, 64), logger: logger,
	}
	go c.readLoop()
	go c.logLoop()
	return c
}

func (c *Conn) Events() <-chan Event  { return c.browserQ }
func (c *Conn) Done() <-chan struct{} { return c.done }
func (c *Conn) DroppedEvents() uint64 { return atomic.LoadUint64(&c.dropped) }

func (c *Conn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	return c.call(ctx, nil, method, params, out)
}

func (c *Conn) call(ctx context.Context, session *Session, method string, params interface{}, out interface{}) error {
	if session != nil {
		if err := session.Err(); err != nil {
			return err
		}
	}
	id := atomic.AddInt64(&c.nextID, 1)
	call := pendingCall{session: session, result: make(chan wireMessage, 1)}
	c.mu.Lock()
	if c.closed {
		err := c.connectionErrorLocked()
		c.mu.Unlock()
		return err
	}
	if session != nil && session.err != nil {
		err := session.err
		c.mu.Unlock()
		return err
	}
	c.pending[id] = call
	c.mu.Unlock()

	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			c.removePending(id)
			return err
		}
		rawParams = b
	}
	msg := wireMessage{ID: id, Method: method, Params: rawParams}
	if session != nil {
		msg.SessionID = session.id
	}
	data, err := json.Marshal(msg)
	if err != nil {
		c.removePending(id)
		return err
	}
	if err := c.ws.WriteText(data); err != nil {
		c.terminate(fmt.Errorf("CDP write failed: %w", err))
		return c.Err()
	}
	select {
	case response := <-call.result:
		if response.Error != nil {
			if response.Error.Code == -32601 {
				response.Error.Kind = "unsupported_capability"
			}
			return response.Error
		}
		if out != nil && len(response.Result) != 0 {
			return json.Unmarshal(response.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.done:
		return c.Err()
	case <-sessionDone(session):
		return session.Err()
	}
}

func sessionDone(s *Session) <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.done
}

func (c *Conn) removePending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closeErr != nil {
		return c.closeErr
	}
	return detachedError("browser connection closed")
}

func (c *Conn) connectionErrorLocked() error {
	if c.closeErr != nil {
		return c.closeErr
	}
	return detachedError("browser connection closed")
}

func (c *Conn) Close() error {
	c.terminate(detachedError("browser connection closed"))
	return nil
}

func (c *Conn) terminate(err error) {
	c.closeOnce.Do(func() {
		if ErrorCode(err) != string(core.CodeDetached) {
			err = detachedError(err.Error())
		}
		c.mu.Lock()
		c.closed = true
		c.closeErr = err
		close(c.done)
		for id, p := range c.pending {
			delete(c.pending, id)
			p.result <- wireMessage{Error: errToProtocol(err)}
		}
		for _, s := range c.byID {
			s.invalidateLocked(err)
		}
		c.mu.Unlock()
		_ = c.ws.Close()
	})
}

func errToProtocol(err error) *protocolError {
	var pe *protocolError
	if errors.As(err, &pe) {
		return pe
	}
	return &protocolError{Code: -32000, Message: err.Error(), Kind: string(core.CodeDetached)}
}

func (c *Conn) readLoop() {
	for {
		raw, err := c.ws.ReadMessage()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				c.terminate(fmt.Errorf("CDP socket disconnected: %w", err))
			} else {
				c.terminate(detachedError("browser connection disconnected"))
			}
			return
		}
		var msg wireMessage
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			p, ok := c.pending[msg.ID]
			if ok {
				delete(c.pending, msg.ID)
			}
			c.mu.Unlock()
			if ok {
				p.result <- msg
			}
			continue
		}
		if msg.Method == "" {
			continue
		}
		c.routeEvent(msg)
	}
}

func (c *Conn) routeEvent(msg wireMessage) {
	event := Event{Method: msg.Method, Params: msg.Params, SessionID: msg.SessionID}
	if msg.Method == "Target.attachedToTarget" {
		c.acceptAttached(msg.Params)
	}
	if msg.Method == "Target.detachedFromTarget" {
		c.acceptDetached(msg.Params)
	}
	if msg.SessionID != "" {
		c.mu.Lock()
		s := c.byID[msg.SessionID]
		c.mu.Unlock()
		if s != nil {
			s.enqueue(event)
		}
		return
	}
	c.enqueue(c.browserQ, event, LogRecord{Level: "warn", Message: "CDP browser event queue overflow", Fields: map[string]string{"session": "", "target": "", "page": "", "frame": ""}})
}

func (c *Conn) enqueue(q chan Event, event Event, record LogRecord) bool {
	select {
	case q <- event:
		return false
	default:
	}
	dropped := atomic.AddUint64(&c.dropped, 1)
	if record.Fields == nil {
		record.Fields = make(map[string]string)
	}
	record.Fields["dropped"] = fmt.Sprint(dropped)
	select {
	case <-q:
	default:
	}
	select {
	case q <- event:
	default:
	}
	c.log(record)
	return true
}

func (c *Conn) log(record LogRecord) {
	select {
	case c.logQ <- record:
	default:
	}
}

func (c *Conn) logLoop() {
	for {
		select {
		case r := <-c.logQ:
			c.logger(r)
		case <-c.done:
			return
		}
	}
}
