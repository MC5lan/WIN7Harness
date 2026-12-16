package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"win7harness/internal/browser/cdp"
	"win7harness/internal/core"
)

// SPEC-026：guard 必须读到实时配置，否则切换只读/交互或修改白名单要重启浏览器才生效。
func TestManagerGuardSnapshotFollowsConfig(t *testing.T) {
	m := &Manager{}
	hosts := []string{"a.corp.local"}
	m.updateGuardLocked(core.BrowserConfig{Mode: "interactive", AllowedHosts: hosts})

	mode, blockPost, got := m.guardSnapshot()()
	if mode != "interactive" || blockPost {
		t.Fatalf("mode=%q blockPost=%v", mode, blockPost)
	}
	if len(got) != 1 || got[0] != "a.corp.local" {
		t.Fatalf("白名单=%v", got)
	}

	// 调用方改动自己的 slice 不能污染 guard 状态。
	hosts[0] = "tampered"
	if _, _, again := m.guardSnapshot()(); again[0] != "a.corp.local" {
		t.Fatalf("guard 应持有副本，实际 %v", again)
	}
	// 调用方拿到副本后再改，也不能影响下一次读取。
	got[0] = "tampered-2"
	if _, _, again := m.guardSnapshot()(); again[0] != "a.corp.local" {
		t.Fatalf("Snapshot 应返回副本，实际 %v", again)
	}

	m.updateGuardLocked(core.BrowserConfig{Mode: "readonly", BlockPostInReadOnly: true, AllowedHosts: []string{"b.corp.local"}})
	mode, blockPost, got = m.guardSnapshot()()
	if mode != "readonly" || !blockPost || len(got) != 1 || got[0] != "b.corp.local" {
		t.Fatalf("更新后未生效：mode=%q blockPost=%v hosts=%v", mode, blockPost, got)
	}
}

// 空 Mode 回落只读（与 BrowserConfig.Normalize 的默认一致）。
func TestManagerGuardDefaultsToReadOnly(t *testing.T) {
	m := &Manager{}
	m.updateGuardLocked(core.BrowserConfig{})
	if mode, _, _ := m.guardSnapshot()(); mode != "readonly" {
		t.Fatalf("空 Mode 应为 readonly，实际 %q", mode)
	}
}

// 并发 Update/Snapshot 不能死锁，也不能抢 Manager 主锁。
func TestManagerGuardSnapshotConcurrentNoDeadlock(t *testing.T) {
	m := &Manager{}
	// 预置一份非空状态：reader 可能在 writer 第一次 update 前就开始读，
	// 不能把"尚未初始化"误判成死锁/空值（Manager 实际使用前一定会 update）。
	m.updateGuardLocked(core.BrowserConfig{Mode: "readonly", AllowedHosts: []string{"h"}})
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			m.updateGuardLocked(core.BrowserConfig{Mode: "interactive", AllowedHosts: []string{"h"}})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			mode, _, hosts := m.guardSnapshot()()
			if mode == "" || hosts == nil {
				t.Errorf("guard 返回空值")
				return
			}
		}
	}()
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("并发读取 guard 状态超时（可能死锁）")
	}
}

// SPEC-026 复核：iframe / 嵌入对象 / shadow host / 自定义元素的 click 需要 fail closed。
func TestClickTargetIsNested(t *testing.T) {
	cases := []struct {
		name string
		el   ElementInfo
		want bool
	}{
		{"iframe", ElementInfo{Tag: "iframe", IsFrame: true}, true},
		{"frame", ElementInfo{Tag: "frame", IsFrame: true}, true},
		{"object", ElementInfo{Tag: "object", IsFrame: true}, true},
		{"open shadow host", ElementInfo{Tag: "div", HasShadow: true}, true},
		{"custom element", ElementInfo{Tag: "x-widget"}, true},
		{"normal button", ElementInfo{Tag: "button"}, false},
		{"normal div", ElementInfo{Tag: "div"}, false},
	}
	for _, tc := range cases {
		if got := clickTargetIsNested(tc.el); got != tc.want {
			t.Errorf("%s: clickTargetIsNested=%v，期望 %v", tc.name, got, tc.want)
		}
	}
}

// SPEC-026 复核：CloseTarget 统一 HTTP 优先，非 2xx 时必须保留状态码与正文。
func TestManagerTransportCloseTargetUsesHTTP(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/json/close/t-1" {
			t.Errorf("请求路径=%q，期望 /json/close/t-1", r.URL.Path)
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream boom"))
	}))
	defer srv.Close()

	tr := &managerTransport{mgr: &Manager{}, baseURL: srv.URL}
	err := tr.CloseTarget(context.Background(), "t-1")
	if err == nil {
		t.Fatal("非 2xx 应返回错误")
	}
	if !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "upstream boom") {
		t.Fatalf("错误应保留状态码与正文，实际 %v", err)
	}
	if hits != 1 {
		t.Fatalf("应只请求一次 HTTP：%d", hits)
	}
}

// HTTP 关闭成功时不应再走 CDP。
func TestManagerTransportCloseTargetHTTPSuccess(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	tr := &managerTransport{mgr: &Manager{}, baseURL: srv.URL}
	if err := tr.CloseTarget(context.Background(), "t-2"); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	if hits != 1 {
		t.Fatalf("成功路径应只请求一次：%d", hits)
	}
}

// Transport 已关闭时，页面关闭不能再对已断开的 CDP 连接发 detach。
func TestManagerTransportCloseMakesPageReleaseIdempotent(t *testing.T) {
	session := &cdp.Session{}
	tr := &managerTransport{pageSessions: map[*cdp.Session]int{session: 1}}
	if err := tr.Close(); err != nil {
		t.Fatalf("关闭 transport 失败：%v", err)
	}
	if tr.pageSessions != nil {
		t.Fatalf("关闭后仍保留页面 session：%v", tr.pageSessions)
	}
	if err := tr.releasePageSession(nil, session); err != nil {
		t.Fatalf("关闭后的页面 release 应幂等，实际 %v", err)
	}
}
