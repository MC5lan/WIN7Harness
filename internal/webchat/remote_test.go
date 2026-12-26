//go:build windows

package webchat

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
	"win7harness/internal/remote"
)

type remoteEventRecorder struct {
	mu     sync.Mutex
	names  []string
	states []map[string]interface{}
	queues []map[string]interface{}
}

func (r *remoteEventRecorder) fn(name string, v interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names = append(r.names, name)
	m, ok := v.(map[string]interface{})
	if !ok {
		return
	}
	switch name {
	case "sessionState":
		r.states = append(r.states, m)
	case "steerQueueChanged":
		r.queues = append(r.queues, m)
	}
}

func (r *remoteEventRecorder) lastState() map[string]interface{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		return nil
	}
	return r.states[len(r.states)-1]
}

func (r *remoteEventRecorder) lastQueue() map[string]interface{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queues) == 0 {
		return nil
	}
	return r.queues[len(r.queues)-1]
}

func startTestRemote(t *testing.T, b *Backend) *remote.Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if b.cfg == nil {
		b.cfg = core.DefaultConfig()
	}
	b.cfg.RemoteLAN = false
	b.cfg.RemoteHTTPS = false
	b.cfg.RemotePort = port
	if _, err := b.startRemote(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = b.stopRemote() })
	return b.remote
}

func pairTestRemote(t *testing.T, srv *remote.Server) string {
	t.Helper()
	body := `{"code":"` + srv.PairCode() + `","name":"test-phone"}`
	resp, err := http.Post(srv.BaseURL()+"api/pair", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Token == "" {
		t.Fatalf("配对未返回 token：status=%d", resp.StatusCode)
	}
	return out.Token
}

func authedRequest(t *testing.T, method, url, token, body string) *http.Response {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestRemoteConsoleLifecycle(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg := core.DefaultConfig()
	cfg.RemoteLAN = false
	cfg.RemoteHTTPS = false
	cfg.RemotePort = port
	b := &Backend{cfg: cfg, store: &sessionStore{dir: t.TempDir()}, workDir: t.TempDir()}
	state, err := b.startRemote()
	if err != nil {
		t.Fatal(err)
	}
	if state["running"] != true {
		t.Fatalf("remote not running: %+v", state)
	}
	if state["pair"] == "" || state["code"] == "" {
		t.Fatalf("missing pairing info: %+v", state)
	}
	if _, err := b.stopRemote(); err != nil {
		t.Fatal(err)
	}
	if b.remoteState()["running"] != false {
		t.Fatal("remote still running")
	}
}

func TestRemoteCommandTargetsSelectedSession(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	for _, rec := range []*sessionRecord{{ID: "s1", Title: "one"}, {ID: "s2", Title: "two"}} {
		if err := store.save(rec); err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.load("s1")
	if err != nil {
		t.Fatal(err)
	}
	b := &Backend{cfg: core.DefaultConfig(), store: store, workDir: t.TempDir(), runtimes: map[string]*sessionRuntime{}}
	b.session = first
	rec := &remoteEventRecorder{}
	b.dispatchFn = rec.fn

	b.handleRemoteCommand(remote.Command{ID: "c1", Text: "hello", SessionID: "s2"})
	if got := b.activeSession(); got == nil || got.ID != "s2" {
		t.Fatalf("带 session_id 的指令应切换到目标会话，当前=%+v", got)
	}
	if st := rec.lastState(); st == nil || st["session_id"] != "s2" {
		t.Fatalf("远程切换会话应派发 sessionState，实际=%+v", rec.states)
	}

	// 不存在的会话不能把活动会话切走。
	b.handleRemoteCommand(remote.Command{ID: "c2", Text: "hi", SessionID: "missing"})
	if got := b.activeSession(); got == nil || got.ID != "s2" {
		t.Fatalf("未知会话不应切换活动会话，当前=%+v", got)
	}
}

// 远程切换会话成功后必须向电脑端 WebView 派发 sessionState 刷新页面。
func TestRemoteSessionSwitchDispatchesSessionState(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	store := &sessionStore{dir: t.TempDir()}
	for _, rec := range []*sessionRecord{{ID: "s1", Title: "one"}, {ID: "s2", Title: "two"}} {
		if err := store.save(rec); err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.load("s1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	rec := &remoteEventRecorder{}
	b := &Backend{cfg: cfg, store: store, workDir: cfg.WorkDir, runtimes: map[string]*sessionRuntime{}, session: first, dispatchFn: rec.fn}
	srv := startTestRemote(t, b)
	tok := pairTestRemote(t, srv)

	resp := authedRequest(t, http.MethodPost, srv.BaseURL()+"api/session/switch", tok, `{"id":"s2"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("switch status=%d", resp.StatusCode)
	}
	if got := b.activeSession(); got == nil || got.ID != "s2" {
		t.Fatalf("活动会话未切换：%+v", got)
	}
	if st := rec.lastState(); st == nil || st["session_id"] != "s2" {
		t.Fatalf("远程切换会话应派发 sessionState(s2)，实际=%+v", rec.states)
	}
}

// 远程停止必须走 b.stop()：除停引擎外还要暂停残留队列、广播队列变化并落盘。
func TestRemoteStopPausesSteerQueue(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srvURL, _ := newSteerTestServer(t, true)
	dir := t.TempDir()
	eng := agent.New(llm.New(srvURL.URL, "", "test-model", 5*time.Second), "test-model", dir)
	eng.Emit = func(agent.Event) {}
	eng.OnRunDone = func() {}
	t.Cleanup(eng.Stop)
	rec := &sessionRecord{ID: "stop-sess", Title: "stop"}
	rt := &sessionRuntime{eng: eng, rec: rec, model: "test-model"}
	dlog := &remoteEventRecorder{}
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{
		cfg: cfg, store: &sessionStore{dir: t.TempDir()}, workDir: dir,
		session: rec, eng: eng, model: "test-model", dispatchFn: dlog.fn,
	}
	b.putRuntime(rt)
	eng.Send("挂起")
	if !eng.Running() {
		t.Fatal("引擎应处于运行中")
	}
	if !rt.enqueueSteer("q1", "稍后处理") {
		t.Fatal("入队失败")
	}

	srv := startTestRemote(t, b)
	tok := pairTestRemote(t, srv)
	resp := authedRequest(t, http.MethodPost, srv.BaseURL()+"api/stop", tok, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stop status=%d", resp.StatusCode)
	}
	var out struct {
		Stopped bool `json:"stopped"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.Stopped {
		t.Fatal("停止接口应返回 stopped=true")
	}
	if !rt.isSteerPaused() {
		t.Fatal("远程停止后残留队列应被暂停")
	}
	if q := dlog.lastQueue(); q == nil || q["paused"] != true {
		t.Fatalf("应广播 steerQueueChanged(paused=true)，实际=%+v", dlog.queues)
	}
	deadline := time.Now().Add(5 * time.Second)
	for eng.Running() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if eng.Running() {
		t.Fatal("远程停止后引擎仍在运行")
	}
}

// 已配对设备列表要标记当前请求所用设备（Current=true），手机端才能高亮自己。
func TestRemoteDevicesMarksCurrent(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	devices := core.LoadDevices(core.DevicesPath())
	if _, err := devices.Add("phone-a", "tok-a", time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Add("phone-b", "tok-b", time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := devices.Save(); err != nil {
		t.Fatal(err)
	}
	cfg := core.DefaultConfig()
	cfg.WorkDir = t.TempDir()
	b := &Backend{cfg: cfg, store: &sessionStore{dir: t.TempDir()}, workDir: cfg.WorkDir, runtimes: map[string]*sessionRuntime{}}
	srv := startTestRemote(t, b)

	resp := authedRequest(t, http.MethodGet, srv.BaseURL()+"api/devices", "tok-a", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("devices status=%d", resp.StatusCode)
	}
	var out struct {
		Devices []remote.DeviceView `json:"devices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Devices) != 2 {
		t.Fatalf("设备数量=%d，期望 2", len(out.Devices))
	}
	currentCount := 0
	for _, d := range out.Devices {
		isA := strings.HasPrefix(d.Name, "phone-a")
		if isA != d.Current {
			t.Fatalf("设备 %q Current=%v，期望=%v", d.Name, d.Current, isA)
		}
		if d.Current {
			currentCount++
		}
	}
	if currentCount != 1 {
		t.Fatalf("Current 设备数量=%d，期望 1", currentCount)
	}
}

// 目标会话运行中时，远程指令不再被丢弃，而是按 mode 走 steer 插话/排队并回告手机。
func TestRemoteCommandSteersRunningSession(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	srvURL, _ := newSteerTestServer(t, true)
	dir := t.TempDir()
	eng := agent.New(llm.New(srvURL.URL, "", "test-model", 5*time.Second), "test-model", dir)
	eng.Emit = func(agent.Event) {}
	eng.OnRunDone = func() {}
	t.Cleanup(eng.Stop)
	rec := &sessionRecord{ID: "steer-sess", Title: "steer"}
	rt := &sessionRuntime{eng: eng, rec: rec, model: "test-model"}
	dlog := &remoteEventRecorder{}
	cfg := core.DefaultConfig()
	cfg.WorkDir = dir
	b := &Backend{
		cfg: cfg, store: &sessionStore{dir: t.TempDir()}, workDir: dir,
		session: rec, eng: eng, model: "test-model", dispatchFn: dlog.fn,
	}
	b.putRuntime(rt)
	eng.Send("挂起")
	if !eng.Running() {
		t.Fatal("引擎应处于运行中")
	}
	srv := startTestRemote(t, b)
	tok := pairTestRemote(t, srv)

	b.handleRemoteCommand(remote.Command{ID: "c-queue-1", Text: "稍后顺便跑测试", Mode: "queue"})
	if rt.queuedSteerCount() != 1 {
		t.Fatalf("运行中会话的 queue 指令应入队，实际队列 %d", rt.queuedSteerCount())
	}

	resp := authedRequest(t, http.MethodGet, srv.BaseURL()+"api/poll?after=0&wait=1", tok, "")
	defer resp.Body.Close()
	var out struct {
		Events []remote.Event `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range out.Events {
		if ev.Kind == "notice" && strings.Contains(ev.Text, "已排入下一轮") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("应向手机回告“已排入下一轮”，实际事件=%+v", out.Events)
	}
}
