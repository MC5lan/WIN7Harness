package page

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

type frameTestConn struct {
	fakeConn
	child  Conn
	handle func(string, interface{}, interface{}) error
}

func (c *frameTestConn) ChildSession(id string) Conn { return c.child }
func (c *frameTestConn) Call(ctx context.Context, method string, params, out interface{}) error {
	if err := c.fakeConn.Call(ctx, method, params, out); err != nil {
		return err
	}
	if c.handle != nil {
		return c.handle(method, params, out)
	}
	return nil
}

func frameReply(out interface{}, raw string) error { return json.Unmarshal([]byte(raw), out) }

func TestFrameTreeAndLoaderEvents(t *testing.T) {
	conn := &frameTestConn{}
	p := newPage(nil, Target{ID: "root"}, conn, "", false)
	r := p.frames
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "top"}, Children: []frameTree{{Frame: frameInfo{ID: "parent", LoaderID: "p0"}}}}, "", r.root)
	if r.frames["parent"].ParentID != "root" {
		t.Fatal("getFrameTree lost parent")
	}
	emit := func(method, payload string) { p.handleFrameEvent(r.root, "Page."+method, json.RawMessage(payload)) }
	emit("frameAttached", `{"frameId":"child","parentFrameId":"parent"}`)
	emit("lifecycleEvent", `{"frameId":"child","loaderId":"c1","name":"init"}`)
	emit("lifecycleEvent", `{"frameId":"child","loaderId":"c1","name":"load"}`)
	if len(r.pending) != 2 || len(p.queue) != 0 {
		t.Fatal("uncommitted events escaped the buffer")
	}
	emit("frameNavigated", `{"frame":{"id":"child","parentId":"parent","loaderId":"c1","url":"/child"}}`)
	var got []string
	for len(p.queue) > 0 {
		e := <-p.queue
		if e.Data["frameId"] != "child" || e.PageID != "root" {
			t.Fatalf("bad frame identity: %+v", e)
		}
		got = append(got, e.Type+e.Data["name"])
	}
	if want := []string{"framenavigated", "framelifecycleinit", "framelifecycleload"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("replay=%v want %v", got, want)
	}
	r.frames["child"].world = 99
	emit("frameNavigated", `{"frame":{"id":"child","parentId":"parent","loaderId":"c2","url":"/child"}}`)
	emit("lifecycleEvent", `{"frameId":"child","loaderId":"c1","name":"load"}`)
	if len(r.pending) != 0 || len(p.queue) != 1 || r.frames["child"].world != 0 {
		t.Fatal("new loader did not invalidate the old world and events")
	}
	emit("frameDetached", `{"frameId":"parent","reason":"remove"}`)
	if len(r.frames) != 1 {
		t.Fatalf("detach left descendants: %v", r.frames)
	}
	for i := 0; i < maxPendingFrameEvents+2; i++ {
		emit("lifecycleEvent", fmt.Sprintf(`{"frameId":"missing","loaderId":"loader-%d","name":"load"}`, i))
	}
	if len(r.pending) != maxPendingFrameEvents || r.dropped != 2 || r.pending[0].info.LoaderID != "loader-2" {
		t.Fatal("overflow did not drop the oldest two events")
	}
}

func TestFrameWithoutOOPIFSessionFailsClosed(t *testing.T) {
	conn := &frameTestConn{}
	conn.handle = func(method string, params, out interface{}) error {
		switch method {
		case "Runtime.evaluate":
			args := params.(map[string]interface{})
			if args["contextId"] != 1 {
				return fmt.Errorf("missing isolated context: %v", args)
			}
			switch expr := args["expression"].(string); {
			case strings.HasPrefix(expr, "__w7h_sel.frameLocal"):
				return frameReply(out, `{"result":{"value":false}}`)
			case strings.HasPrefix(expr, "__w7h_sel.frameOwner"):
				return frameReply(out, `{"result":{"objectId":"owner"}}`)
			default:
				return fmt.Errorf("unexpected selector evaluation: %s", expr)
			}
		case "DOM.describeNode":
			return frameReply(out, `{"node":{"frameId":"child"}}`)
		case "Runtime.releaseObject":
			return nil
		default:
			return fmt.Errorf("unexpected CDP command: %s", method)
		}
	}
	p := newPage(nil, Target{ID: "root"}, conn, "", false)
	r := p.frames
	r.root.ready = true
	r.frames["root"] = &frameState{frameInfo: frameInfo{ID: "root", LoaderID: "main"}, world: 1, session: r.root}
	r.frames["child"] = &frameState{frameInfo: frameInfo{ID: "child", ParentID: "root", LoaderID: "child"}, session: r.root}
	var root core.FrameLocator = p.Frame("#outer")
	var nested core.FrameLocator = root.Frame("#inner")
	if _, err := nested.Locator("#main-only").Count(context.Background()); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("expected unsupported capability, got %v", err)
	}
}

func TestFrameOOPIFUnsupportedOnNonChromium109(t *testing.T) {
	conn := &frameTestConn{}
	conn.handle = func(method string, params, out interface{}) error {
		switch method {
		case "Runtime.evaluate":
			args := params.(map[string]interface{})
			if args["contextId"] != 1 {
				return fmt.Errorf("missing isolated context: %v", args)
			}
			expr, _ := args["expression"].(string)
			if strings.HasPrefix(expr, "__w7h_sel.frameLocal") {
				return frameReply(out, `{"result":{"value":false}}`)
			}
			if strings.HasPrefix(expr, "__w7h_sel.frameOwner") {
				return frameReply(out, `{"result":{"objectId":"owner"}}`)
			}
			return fmt.Errorf("能力门禁后不应继续执行脚本: %s", expr)
		default:
			return fmt.Errorf("能力门禁后不应继续调用 CDP: %s", method)
		}
	}
	p := newPage(newProtoEngine(core.EngineOptions{}, 0), Target{ID: "root"}, conn, "", false)
	r := p.frames
	r.root.ready = true
	r.frames["root"] = &frameState{frameInfo: frameInfo{ID: "root", LoaderID: "main"}, world: 1, session: r.root}
	r.frames["child"] = &frameState{frameInfo: frameInfo{ID: "child", ParentID: "root", LoaderID: "child"}, session: r.root}

	_, err := p.Frame("#outer").Locator("#inside").Count(context.Background())
	if !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明 OOPIF 能力应返回 unsupported_capability，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("错误消息应说明需要 chromium109：%v", err)
	}
	if got := len(conn.callsOf("DOM.describeNode")); got != 0 {
		t.Fatalf("能力门禁必须在 DOM.describeNode 前生效，实际调用 %d 次", got)
	}
}

func TestFrameMissingOnNonChromium109IsNotOOPIF(t *testing.T) {
	conn := &frameTestConn{}
	conn.handle = func(method string, params, out interface{}) error {
		if method != "Runtime.evaluate" {
			return fmt.Errorf("缺失 iframe 不应触发 CDP: %s", method)
		}
		args := params.(map[string]interface{})
		if args["contextId"] != 1 {
			return fmt.Errorf("missing isolated context: %v", args)
		}
		expr, _ := args["expression"].(string)
		switch {
		case strings.HasPrefix(expr, "__w7h_sel.frameLocal"):
			return frameReply(out, `{"result":{"value":false}}`)
		case strings.HasPrefix(expr, "__w7h_sel.frameOwner"):
			return frameReply(out, `{"result":{"objectId":""}}`)
		default:
			return fmt.Errorf("unexpected script: %s", expr)
		}
	}
	p := newPage(newProtoEngine(core.EngineOptions{}, 0), Target{ID: "root"}, conn, "", false)
	r := p.frames
	r.root.ready = true
	r.frames["root"] = &frameState{frameInfo: frameInfo{ID: "root", LoaderID: "main"}, world: 1, session: r.root}

	_, err := p.Frame("#missing").Locator("#inside").Count(context.Background())
	if core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺失 iframe 不应被误判为跨域 OOPIF：%v", err)
	}
	if !core.IsCode(err, core.CodeNotVisible) {
		t.Fatalf("缺失 iframe 应返回 not_visible，实际 %v", err)
	}
}

func TestFrameWorldUsesSessionAndContext(t *testing.T) {
	root := &frameTestConn{}
	child := &frameTestConn{}
	root.child = child
	installed := make(chan struct{}, 1)
	child.handle = func(method string, params, out interface{}) error {
		switch method {
		case "Page.getFrameTree":
			return frameReply(out, `{"frameTree":{"frame":{"id":"child","loaderId":"loaded","url":"/child"}}}`)
		case "Page.createIsolatedWorld":
			args := params.(map[string]string)
			if args["frameId"] != "child" || args["worldName"] != worldName {
				return fmt.Errorf("bad world: %v", args)
			}
			return frameReply(out, `{"executionContextId":42}`)
		case "Runtime.evaluate":
			if params.(map[string]interface{})["contextId"] != 42 {
				return fmt.Errorf("bad isolated context: %v", params)
			}
			return frameReply(out, `{"result":{"value":{}}}`)
		case "Target.setAutoAttach":
			installed <- struct{}{}
		}
		return nil
	}
	p := newPage(&Engine{}, Target{ID: "root"}, root, "", false)
	r := p.frames
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "main"}, Children: []frameTree{{Frame: frameInfo{ID: "child"}}}}, "", r.root)
	raw := json.RawMessage(`{"sessionId":"remote","targetInfo":{"targetId":"child","type":"iframe"}}`)
	p.handleFrameEvent(r.root, "Target.attachedToTarget", raw)
	p.handleFrameEvent(r.root, "Target.attachedToTarget", raw)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	select {
	case <-installed:
	case <-ctx.Done():
		t.Fatal("child startup did not finish")
	}
	if len(child.callsOf("Page.enable")) != 1 || len(root.callsOf("Page.enable")) != 0 {
		t.Fatal("Page.enable must run once in the child session")
	}
	added := child.callsOf("Page.addScriptToEvaluateOnNewDocument")
	if len(added) != 1 || added[0].params.(map[string]string)["worldName"] != worldName {
		t.Fatal("isolated-world preload missing")
	}
	w, err := r.world(ctx, "child")
	if err != nil || w.contextID != 42 || w.session.conn != child {
		t.Fatalf("wrong world: %+v %v", w, err)
	}
	p.handleFrameEvent(r.root, "Target.detachedFromTarget", json.RawMessage(`{"sessionId":"remote"}`))
	if len(r.sessions) != 0 || r.frames["child"].world != 0 {
		t.Fatal("target detach left stale routing")
	}
}

func TestFrameReplaysLocalCommitAfterRemoteDetach(t *testing.T) {
	conn := &frameTestConn{}
	p := newPage(nil, Target{ID: "root"}, conn, "", false)
	r := p.frames
	child := &frameSession{conn: conn, id: "remote", root: "child", parent: r.root, ready: true}
	r.seedLocked(frameTree{Frame: frameInfo{ID: "root", LoaderID: "main"}}, "", r.root)
	r.sessions["child"] = child
	r.seedLocked(frameTree{Frame: frameInfo{ID: "child", LoaderID: "remote-doc"}}, "root", child)
	r.frames["child"].world = 19
	p.handleFrameEvent(r.root, "Page.frameNavigated", json.RawMessage(`{"frame":{"id":"child","parentId":"root","loaderId":"local-doc"}}`))
	if len(r.pending) != 1 || r.frames["child"].LoaderID != "remote-doc" {
		t.Fatal("out-of-order local commit was not buffered")
	}
	p.handleFrameEvent(r.root, "Target.detachedFromTarget", json.RawMessage(`{"sessionId":"remote"}`))
	p.handleFrameEvent(child, "Page.frameNavigated", json.RawMessage(`{"frame":{"id":"child","loaderId":"late-remote-doc"}}`))
	f := r.frames["child"]
	if len(r.pending) != 0 || f.LoaderID != "local-doc" || f.session != r.root || f.world != 0 {
		t.Fatalf("failed to switch back to the local frame: %+v", f)
	}
}
