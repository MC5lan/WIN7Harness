package browser

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"win7harness/internal/browser/cdp"
	"win7harness/internal/browser/page"
)

// sessionConn adapts the SPEC-034 router to the Core Page transport.
type sessionConn struct {
	*cdp.Session
	router    *cdp.Conn
	release   func() error
	once      sync.Once
	closeOnce sync.Once
	mu        sync.Mutex
	handlers  []func(string, json.RawMessage)
}

func (s *sessionConn) Eval(ctx context.Context, expr string, out interface{}) error {
	return evalRuntime(ctx, s, expr, out)
}

func (s *sessionConn) Alive() bool { return s.Err() == nil }

func (s *sessionConn) Close() (err error) {
	s.closeOnce.Do(func() {
		if s.release != nil {
			err = s.release()
		}
	})
	return err
}

func (s *sessionConn) OnEvent(fn func(string, json.RawMessage)) {
	s.mu.Lock()
	s.handlers = append(s.handlers, fn)
	s.mu.Unlock()
	s.once.Do(func() { go s.dispatch() })
}

func (s *sessionConn) dispatch() {
	for {
		select {
		case <-s.Done():
			return
		case ev := <-s.Events():
			s.mu.Lock()
			handlers := append([]func(string, json.RawMessage){}, s.handlers...)
			s.mu.Unlock()
			for _, fn := range handlers {
				fn(ev.Method, ev.Params)
			}
		}
	}
}

func (s *sessionConn) ChildSession(id string) page.Conn {
	child := s.router.Session(id)
	if child == nil {
		return nil
	}
	return &sessionConn{Session: child, router: s.router}
}

func (s *sessionConn) InstallGuard(policy func() (string, bool, []string), onBlocked func(string)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return installFetchGuard(ctx, s, policy, onBlocked)
}
