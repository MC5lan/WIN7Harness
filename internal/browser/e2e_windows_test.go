//go:build windows

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/core"
)

func TestRealWebView2IntranetE2E(t *testing.T) {
	hostExe := strings.TrimSpace(os.Getenv("WIN7H_BROWSER_HOST_EXE"))
	if hostExe == "" {
		t.Skip("set WIN7H_BROWSER_HOST_EXE to run real WebView2 intranet E2E test")
	}
	if _, err := ResolveWebView2Runtime(); err != nil {
		t.Skipf("WebView2 runtime not available: %v", err)
	}

	var deleteCalled atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/delete":
			if r.Method == http.MethodDelete {
				deleteCalled.Add(1)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		case "/page2":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>日报第2页</title></head><body>
<h1>研发日报 - 第2页</h1>
<table><thead><tr><th>单号</th><th>事项</th><th>状态</th></tr></thead>
<tbody><tr><td>TASK-201</td><td>修复Win7连接池</td><td>已完成</td></tr></tbody></table>
</body></html>`))
			return
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>内网日报</title></head><body>
<h1>本周研发日报</h1>
<table><thead><tr><th>单号</th><th>事项</th><th>状态</th></tr></thead>
<tbody><tr><td>BUG-101</td><td>登录超时</td><td>待处理</td></tr></tbody></table>
<a id="nextBtn" href="/page2">下一页</a>
<button id="delBtn" type="button" onclick="fetch('/api/delete',{method:'DELETE'})">删除记录</button>
</body></html>`))
		}
	}))
	defer srv.Close()

	cfg := core.BrowserConfig{
		Enabled:        true,
		Engine:         "webview2",
		Mode:           "readonly",
		AllowedHosts:   []string{"127.0.0.1"},
		IdleTimeoutSec: 120,
	}

	mgr := Default()
	defer mgr.CloseAutomation()

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	// 1. 非白名单地址必须被拒绝
	if _, err := mgr.Open(ctx, cfg, "https://www.example.com"); err == nil {
		t.Fatal("expected non-allowlisted URL to be rejected")
	}

	// 2. 打开模拟内网页面并观察表格和编号元素
	openRes, err := mgr.Open(ctx, cfg, srv.URL+"/")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if !strings.Contains(openRes.Title, "内网日报") {
		t.Fatalf("unexpected title: %q", openRes.Title)
	}

	obs, err := mgr.Observe(ctx, cfg, ObserveOptions{
		IncludeText: true, IncludeTables: true, IncludeElements: true, MaxChars: 12000,
	}, false)
	if err != nil {
		t.Fatalf("Observe failed: %v", err)
	}
	if !strings.Contains(obs.Text, "| BUG-101 | 登录超时 | 待处理 |") {
		t.Fatalf("missing markdown table in observe output:\n%s", obs.Text)
	}

	var nextID, delID int
	for _, el := range obs.Snapshot.Elements {
		if strings.Contains(el.Label, "下一页") {
			nextID = el.ID
		}
		if strings.Contains(el.Label, "删除记录") {
			delID = el.ID
		}
	}
	if nextID == 0 || delID == 0 {
		t.Fatalf("expected nextID and delID, got next=%d del=%d, elements=%+v", nextID, delID, obs.Snapshot.Elements)
	}

	// 3. readonly 模式下点击“删除记录”必须在 InspectTarget 被拦截
	if _, mut, err := mgr.InspectTarget(ctx, cfg, ActRequest{Action: "click", ElementID: delID}); err != nil || !mut {
		t.Fatalf("expected delete button to be flagged mutating, mut=%v err=%v", mut, err)
	}
	if _, mut, err := mgr.InspectTarget(ctx, cfg, ActRequest{Action: "click", Selector: "#delBtn"}); err != nil || !mut {
		t.Fatalf("expected selector #delBtn to be flagged mutating, mut=%v err=%v", mut, err)
	}

	// 4. 即使直接触发 DELETE 网络请求，CDP Fetch 拦截器也必须阻断
	mConn := mgr.conn
	if mConn != nil {
		var status int
		_ = mConn.Eval(ctx, "fetch('/api/delete',{method:'DELETE'}).then(function(r){return r.status;}).catch(function(){return -1;})", &status)
		if deleteCalled.Load() != 0 {
			t.Fatalf("DELETE request reached server despite readonly Fetch guard!")
		}
	}

	// 5. 点击“下一页”正常翻页并提取第 2 页表格
	if _, mut, err := mgr.InspectTarget(ctx, cfg, ActRequest{Action: "click", ElementID: nextID}); err != nil || mut {
		t.Fatalf("next button should not be mutating, mut=%v err=%v", mut, err)
	}
	if _, err := mgr.ExecuteAct(ctx, cfg, ActRequest{Action: "click", ElementID: nextID}); err != nil {
		t.Fatalf("click next failed: %v", err)
	}
	obs2, err := mgr.Observe(ctx, cfg, ObserveOptions{
		IncludeText: true, IncludeTables: true, IncludeElements: true, MaxChars: 12000,
	}, false)
	if err != nil {
		t.Fatalf("Observe page 2 failed: %v", err)
	}
	if !strings.Contains(obs2.Text, "| TASK-201 | 修复Win7连接池 | 已完成 |") {
		t.Fatalf("missing page 2 table:\n%s", obs2.Text)
	}
}
