package browser

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/cdp"
	"win7harness/internal/browser/page"
)

// sessionConn adapts the SPEC-034 router to the Core Page transport.
//
// 同时实现 page.GuardInstaller 与 page.RouteClaimSetter：guard 让位仲裁见
// InstallGuard 的 deferToRoutes 注释。
var _ page.RouteClaimSetter = (*sessionConn)(nil)

type sessionConn struct {
	*cdp.Session
	router    *cdp.Conn
	release   func() error
	once      sync.Once
	closeOnce sync.Once
	mu        sync.Mutex
	handlers  []func(string, json.RawMessage)
	// routeClaim 是路由管线的接管声明（SPEC-052 单所有者仲裁）：
	// 未设置或返回 false 时 guard 继续处置 requestPaused。
	routeClaim atomic.Value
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

// SetRouteClaim 安装路由管线的接管声明（page.RouteClaimSetter，SPEC-052）。
func (s *sessionConn) SetRouteClaim(claim func() bool) {
	s.routeClaim.Store(claim)
}

// currentRouteClaim 读取路由接管声明；未设置时视为 guard 继续处置。
func (s *sessionConn) currentRouteClaim() bool {
	if fn, ok := s.routeClaim.Load().(func() bool); ok && fn != nil {
		return fn()
	}
	return false
}

func (s *sessionConn) InstallGuard(policy func() (string, bool, []string), onBlocked func(string)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// deferToRoutes：路由管线活跃时 guard 让位（SPEC-052 单所有者仲裁）。
	return installFetchGuard(ctx, s, policy, onBlocked, s.currentRouteClaim)
}
