package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"win7harness/internal/browser/core"
)

type TargetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	URL      string `json:"url"`
}

type BrowserContext struct {
	ID string `json:"browserContextId"`
}

func (c *Conn) CreateBrowserContext(ctx context.Context) (BrowserContext, error) {
	var result BrowserContext
	err := c.Call(ctx, "Target.createBrowserContext", map[string]interface{}{}, &result)
	return result, err
}

// BrowserContexts 返回当前存活的浏览器上下文 ID（含持久默认上下文）。
func (c *Conn) BrowserContexts(ctx context.Context) ([]string, error) {
	var result struct {
		BrowserContextIDs []string `json:"browserContextIds"`
	}
	if err := c.Call(ctx, "Target.getBrowserContexts", map[string]interface{}{}, &result); err != nil {
		return nil, err
	}
	return result.BrowserContextIDs, nil
}

// DisposeBrowserContext 销毁一个临时浏览器上下文及其下所有目标。
func (c *Conn) DisposeBrowserContext(ctx context.Context, browserContextID string) error {
	return c.Call(ctx, "Target.disposeBrowserContext", map[string]interface{}{
		"browserContextId": browserContextID,
	}, nil)
}

func (c *Conn) CreateTarget(ctx context.Context, url string, browserContextID string) (TargetInfo, error) {
	params := map[string]interface{}{"url": url}
	if browserContextID != "" {
		params["browserContextId"] = browserContextID
	}
	var result TargetInfo
	err := c.Call(ctx, "Target.createTarget", params, &result)
	return result, err
}

func (c *Conn) AttachToTarget(ctx context.Context, targetID string) (*Session, error) {
	if targetID == "" {
		return nil, errors.New("targetId is required")
	}
	c.mu.Lock()
	if c.closed {
		err := c.connectionErrorLocked()
		c.mu.Unlock()
		return nil, err
	}
	if s := c.byTarget[targetID]; s != nil && s.err == nil {
		c.mu.Unlock()
		return s, nil
	}
	call := c.attach[targetID]
	if call == nil {
		call = &attachCall{done: make(chan struct{})}
		c.attach[targetID] = call
		attachCtx, cancel := context.WithTimeout(context.Background(), c.attachTimeout)
		c.mu.Unlock()
		go c.attachOne(attachCtx, cancel, targetID, call)
	} else {
		c.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.Err()
	case <-call.done:
		return call.session, call.err
	}
}

func (c *Conn) attachOne(ctx context.Context, cancel context.CancelFunc, targetID string, call *attachCall) {
	defer cancel()
	var result struct {
		SessionID string `json:"sessionId"`
	}
	err := c.Call(ctx, "Target.attachToTarget", map[string]interface{}{"targetId": targetID, "flatten": true}, &result)
	var session *Session
	c.mu.Lock()
	if err == nil && call.detached {
		err = detachedError("target detached while attaching")
	} else if err == nil {
		if existing := c.byTarget[targetID]; existing != nil {
			session = existing
		} else if existing := c.byID[result.SessionID]; existing != nil {
			session = existing
		} else if result.SessionID == "" {
			err = fmt.Errorf("Target.attachToTarget returned empty sessionId")
		} else {
			info := TargetInfo{TargetID: targetID}
			session = newSession(c, result.SessionID, info)
			c.byID[result.SessionID] = session
			c.byTarget[targetID] = session
		}
	}
	call.session, call.err = session, err
	delete(c.attach, targetID)
	close(call.done)
	c.mu.Unlock()
	if err == nil {
		c.log(LogRecord{Level: "info", Message: "CDP target session ready", Session: session.id, Target: targetID, Page: "", Frame: ""})
	}
}

func (c *Conn) DetachFromTarget(ctx context.Context, session *Session) error {
	if session == nil {
		return errors.New("session is required")
	}
	if err := session.Err(); err != nil {
		return nil
	}
	err := c.Call(ctx, "Target.detachFromTarget", map[string]interface{}{"sessionId": session.id}, nil)
	if err != nil {
		// Close 与 detach 可能竞态：session.Err() 检查通过后连接才断开。
		// 此时目标已经不可用，关闭应保持幂等。
		if ErrorCode(err) == string(core.CodeDetached) {
			return nil
		}
		return err
	}
	c.acceptDetached(mustJSON(map[string]string{"sessionId": session.id, "targetId": session.targetID}))
	return nil
}

func (c *Conn) SetAutoAttach(ctx context.Context, autoAttach, waitForDebuggerOnStart bool) error {
	return c.Call(ctx, "Target.setAutoAttach", map[string]interface{}{
		"autoAttach": autoAttach, "waitForDebuggerOnStart": waitForDebuggerOnStart, "flatten": true,
	}, nil)
}

func mustJSON(v interface{}) json.RawMessage { b, _ := json.Marshal(v); return b }
