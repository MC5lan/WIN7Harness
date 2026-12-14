package cdp

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"win7harness/internal/browser/core"
)

// Session is a target attachment on a browser-level flattened CDP connection.
type Session struct {
	conn     *Conn
	id       string
	targetID string
	info     TargetInfo
	err      error
	done     chan struct{}
	events   chan Event
	dropped  uint64
}

func newSession(c *Conn, id string, info TargetInfo) *Session {
	return &Session{conn: c, id: id, targetID: info.TargetID, info: info,
		done: make(chan struct{}), events: make(chan Event, c.queueSize)}
}

func (s *Session) ID() string             { return s.id }
func (s *Session) TargetID() string       { return s.targetID }
func (s *Session) TargetInfo() TargetInfo { return s.info }
func (s *Session) Done() <-chan struct{}  { return s.done }
func (s *Session) Events() <-chan Event   { return s.events }
func (s *Session) DroppedEvents() uint64  { return atomic.LoadUint64(&s.dropped) }

func (s *Session) Err() error {
	s.conn.mu.Lock()
	err := s.err
	s.conn.mu.Unlock()
	return err
}

func (s *Session) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	return s.conn.call(ctx, s, method, params, out)
}

func (s *Session) enqueue(event Event) {
	if s.conn.enqueue(s.events, event, LogRecord{
		Level: "warn", Message: "CDP session event queue overflow", Session: s.id,
		Target: s.targetID, Page: "", Frame: "", Fields: map[string]string{"dropped": "incremented"},
	}) {
		atomic.AddUint64(&s.dropped, 1)
	}
}

func (s *Session) invalidateLocked(err error) {
	select {
	case <-s.done:
		return
	default:
	}
	s.err = err
	close(s.done)
}

func (c *Conn) acceptAttached(raw json.RawMessage) {
	var p struct {
		SessionID string     `json:"sessionId"`
		Target    TargetInfo `json:"targetInfo"`
	}
	if json.Unmarshal(raw, &p) != nil || p.SessionID == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	s := c.byID[p.SessionID]
	if s == nil {
		s = newSession(c, p.SessionID, p.Target)
		c.byID[p.SessionID] = s
		if p.Target.TargetID != "" {
			c.byTarget[p.Target.TargetID] = s
		}
	}
	c.mu.Unlock()
	c.log(LogRecord{Level: "info", Message: "CDP target attached", Session: p.SessionID,
		Target: p.Target.TargetID, Page: "", Frame: "", Fields: map[string]string{"type": p.Target.Type}})
}

func (c *Conn) acceptDetached(raw json.RawMessage) {
	var p struct {
		SessionID string `json:"sessionId"`
		TargetID  string `json:"targetId"`
	}
	if json.Unmarshal(raw, &p) != nil || p.SessionID == "" {
		return
	}
	err := detachedError("target session detached")
	c.mu.Lock()
	s := c.byID[p.SessionID]
	targetID := p.TargetID
	if s != nil {
		if targetID == "" {
			targetID = s.targetID
		}
		s.invalidateLocked(err)
		delete(c.byID, p.SessionID)
		if c.byTarget[s.targetID] == s {
			delete(c.byTarget, s.targetID)
		}
		for id, call := range c.pending {
			if call.session == s {
				delete(c.pending, id)
				call.result <- wireMessage{Error: errToProtocol(err)}
			}
		}
	}
	if call := c.attach[targetID]; call != nil {
		call.detached = true
	}
	c.mu.Unlock()
	c.log(LogRecord{Level: "info", Message: "CDP target detached", Session: p.SessionID,
		Target: targetID, Page: "", Frame: "", Fields: map[string]string{"error_code": string(core.CodeDetached)}})
}

// Session returns the live session registered by a flattened attachment event.
func (c *Conn) Session(id string) *Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byID[id]
}
