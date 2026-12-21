package page

import (
	"context"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

func routeEmulateCalls(conn *protoConn) []protoCall {
	var out []protoCall
	for _, call := range conn.callsBy("Network.emulateNetworkConditions") {
		out = append(out, call)
	}
	return out
}

func assertEmulateParams(t *testing.T, call protoCall, offline bool, latencyMs, down, up float64) {
	t.Helper()
	if got, _ := call.Params["offline"].(bool); got != offline {
		t.Fatalf("offline=%v，期望 %v：%+v", got, offline, call.Params)
	}
	if got, _ := call.Params["latency"].(float64); got != latencyMs {
		t.Fatalf("latency=%v，期望 %v：%+v", got, latencyMs, call.Params)
	}
	if got, _ := call.Params["downloadThroughput"].(float64); got != down {
		t.Fatalf("downloadThroughput=%v，期望 %v：%+v", got, down, call.Params)
	}
	if got, _ := call.Params["uploadThroughput"].(float64); got != up {
		t.Fatalf("uploadThroughput=%v，期望 %v：%+v", got, up, call.Params)
	}
}

func TestNetworkEmulationSetResetAndNewPage(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn1 := routeNewPage(t, c, tr)

	slow, _ := core.NetworkConditionsForPreset("slow-3g")
	if err := c.SetNetworkConditions(ctx, slow); err != nil {
		t.Fatalf("SetNetworkConditions: %v", err)
	}
	calls := routeEmulateCalls(conn1)
	if len(calls) != 1 {
		t.Fatalf("应下发 1 次 emulate，实际 %d", len(calls))
	}
	assertEmulateParams(t, calls[0], false, 400, 50*1024, 50*1024)

	// 新建页面继承 Context 级限速状态（SPEC-054 作用域 per context）。
	_, conn2 := routeNewPage(t, c, tr)
	calls2 := routeEmulateCalls(conn2)
	if len(calls2) != 1 {
		t.Fatalf("新页面应自动收到 emulate，实际 %d", len(calls2))
	}
	assertEmulateParams(t, calls2[0], false, 400, 50*1024, 50*1024)

	// 自定义数值：latency 以毫秒下发，负值拒绝。
	custom := core.NetworkConditions{Latency: 120 * time.Millisecond, DownloadThroughput: 12345, UploadThroughput: 6789}
	if err := c.SetNetworkConditions(ctx, custom); err != nil {
		t.Fatalf("custom SetNetworkConditions: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		calls := routeEmulateCalls(conn)
		assertEmulateParams(t, calls[len(calls)-1], false, 120, 12345, 6789)
	}
	if err := c.SetNetworkConditions(ctx, core.NetworkConditions{Latency: -1}); err == nil {
		t.Fatal("负 latency 应报错")
	}

	// 恢复 neutral：既有页面收到复位参数；新建页面不再收到 emulate。
	if err := c.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("ResetNetworkConditions: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		calls := routeEmulateCalls(conn)
		assertEmulateParams(t, calls[len(calls)-1], false, 0, neutralThroughput, neutralThroughput)
	}
	_, conn3 := routeNewPage(t, c, tr)
	if got := len(routeEmulateCalls(conn3)); got != 0 {
		t.Fatalf("neutral 后新页面不应收到 emulate，实际 %d", got)
	}
	// neutral 条件走 Reset 路径。
	if err := c.SetNetworkConditions(ctx, core.NetworkConditions{}); err != nil {
		t.Fatalf("neutral SetNetworkConditions: %v", err)
	}
	calls = routeEmulateCalls(conn1)
	assertEmulateParams(t, calls[len(calls)-1], false, 0, neutralThroughput, neutralThroughput)
}

func TestNetworkEmulationReadOnlyPolicy(t *testing.T) {
	logs := captureLogs(t)
	rt := &routeTransport{ctxTransport: *newCtxTransport()}
	eng := newCtxEngine(core.EngineOptions{ReadOnly: true}, rt,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	ctx := context.Background()
	c0, err := eng.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := c0.(*Context)
	_, conn := routeNewPage(t, c, rt)

	// R9/R10：离线/限速 deny + 审计。
	if err := c.SetNetworkConditions(ctx, core.NetworkConditions{Offline: true}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读离线应 read_only，实际 %v", err)
	}
	if err := c.SetNetworkConditions(ctx, core.NetworkConditionsSlow3G); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读限速应 read_only，实际 %v", err)
	}
	// R8：bypass=true deny；restore false 允许。
	if err := c.SetBypassServiceWorker(ctx, true); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读 bypass=true 应 read_only，实际 %v", err)
	}
	if got := len(conn.callsBy("Network.emulateNetworkConditions")); got != 0 {
		t.Fatalf("只读拒绝不应有 emulate 副作用，实际 %d", got)
	}
	if got := len(conn.callsBy("Network.setBypassServiceWorker")); got != 0 {
		t.Fatalf("只读拒绝不应有 bypass 副作用，实际 %d", got)
	}
	// R7：unregister 一律 deny。
	if err := c.UnregisterServiceWorkers(ctx, "http://a.test/"); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读 unregister 应 read_only，实际 %v", err)
	}
	if got := len(conn.callsBy("ServiceWorker.unregister")); got != 0 {
		t.Fatalf("只读拒绝不应有 unregister 副作用，实际 %d", got)
	}
	for _, want := range []string{"emulate_network_conditions", "sw_bypass", "sw_unregister", "read_only"} {
		if !logsContain(logs, want) {
			t.Fatalf("缺少审计日志 %q：%v", want, *logs)
		}
	}
	// R11：恢复 neutral / bypass=false 在只读下允许。
	if err := c.ResetNetworkConditions(ctx); err != nil {
		t.Fatalf("只读 ResetNetworkConditions 应允许：%v", err)
	}
	if err := c.SetNetworkConditions(ctx, core.NetworkConditions{}); err != nil {
		t.Fatalf("只读 neutral SetNetworkConditions 应允许：%v", err)
	}
	if err := c.SetBypassServiceWorker(ctx, false); err != nil {
		t.Fatalf("只读 bypass=false 应允许：%v", err)
	}
	if got := len(conn.callsBy("Network.setBypassServiceWorker")); got != 1 {
		t.Fatalf("bypass=false 应下发 1 次，实际 %d", got)
	}
}

func TestServiceWorkerBypassAndUnregister(t *testing.T) {
	_, tr, c := routeNewContextForTest(t)
	ctx := context.Background()
	_, conn1 := routeNewPage(t, c, tr)
	_, conn2 := routeNewPage(t, c, tr)

	if err := c.SetBypassServiceWorker(ctx, true); err != nil {
		t.Fatalf("SetBypassServiceWorker(true): %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2} {
		calls := conn.callsBy("Network.setBypassServiceWorker")
		if len(calls) != 1 || calls[0].Params["bypass"] != true {
			t.Fatalf("bypass=true 下发异常：%+v", calls)
		}
	}
	// 新页面继承 bypass 状态。
	_, conn3 := routeNewPage(t, c, tr)
	calls := conn3.callsBy("Network.setBypassServiceWorker")
	if len(calls) != 1 || calls[0].Params["bypass"] != true {
		t.Fatalf("新页面应继承 bypass=true：%+v", calls)
	}
	if err := c.SetBypassServiceWorker(ctx, false); err != nil {
		t.Fatalf("SetBypassServiceWorker(false): %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2, conn3} {
		calls := conn.callsBy("Network.setBypassServiceWorker")
		last := calls[len(calls)-1]
		if last.Params["bypass"] != false {
			t.Fatalf("bypass=false 下发异常：%+v", last)
		}
	}

	// unregister：先 enable 再按 scopeURL 注销。
	if err := c.UnregisterServiceWorkers(ctx, "http://a.test"); err != nil {
		t.Fatalf("UnregisterServiceWorkers: %v", err)
	}
	for _, conn := range []*protoConn{conn1, conn2, conn3} {
		if got := len(conn.callsBy("ServiceWorker.enable")); got != 1 {
			t.Fatalf("每页 root session 应收到 1 次 ServiceWorker.enable，实际 %d", got)
		}
		unreg := conn.callsBy("ServiceWorker.unregister")
		if len(unreg) != 1 || unreg[0].Params["scopeURL"] != "http://a.test/" {
			t.Fatalf("unregister 参数异常：%+v", unreg)
		}
	}
}

func TestNetworkEmulationCapabilityFailClosed(t *testing.T) {
	rt := &routeTransport{ctxTransport: *newCtxTransport()}
	eng := newCtxEngine(core.EngineOptions{}, rt,
		core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilityHAR|core.CapabilityRoute|core.CapabilityAuth)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	ctx := context.Background()
	c0, err := eng.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := c0.(*Context)
	_, conn := routeNewPage(t, c, rt)
	if err := c.SetNetworkConditions(ctx, core.NetworkConditionsSlow3G); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明仿真能力应 unsupported_capability，实际 %v", err)
	}
	if err := c.SetBypassServiceWorker(ctx, true); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明仿真能力 bypass 应 unsupported_capability，实际 %v", err)
	}
	if err := c.UnregisterServiceWorkers(ctx, "http://a.test/"); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("未声明仿真能力 unregister 应 unsupported_capability，实际 %v", err)
	}
	if got := len(conn.callsBy("Network.emulateNetworkConditions")) + len(conn.callsBy("Network.setBypassServiceWorker")) + len(conn.callsBy("ServiceWorker.unregister")); got != 0 {
		t.Fatalf("能力门禁拒绝不应有副作用，实际 %d 次调用", got)
	}
}
