package page

import (
	"context"
	"errors"
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func TestPermissionsGrantResetDefaultAndIsolated(t *testing.T) {
	ctx := context.Background()
	// 默认 Context：不带 browserContextId。
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(ctx) })
	cRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := cRaw.(*Context)
	pm := any(c).(core.PermissionManager)

	if err := pm.GrantPermissions(ctx, []core.Permission{"geolocation", "clipboard-read", "CLIPBOARD-WRITE", "geolocation"}, ""); err != nil {
		t.Fatalf("GrantPermissions: %v", err)
	}
	grantCalls := tr.browserCallsBy("Browser.grantPermissions")
	if len(grantCalls) != 1 {
		t.Fatalf("应调用 1 次 Browser.grantPermissions，实际 %d", len(grantCalls))
	}
	perms, _ := grantCalls[0].Params["permissions"].([]interface{})
	if len(perms) != 3 || perms[0] != "geolocation" || perms[1] != "clipboardReadWrite" || perms[2] != "clipboardSanitizedWrite" {
		t.Fatalf("permissions 映射异常：%+v", grantCalls[0].Params)
	}
	if _, has := grantCalls[0].Params["browserContextId"]; has {
		t.Fatalf("默认 Context 不应携带 browserContextId：%+v", grantCalls[0].Params)
	}
	if _, has := grantCalls[0].Params["origin"]; has {
		t.Fatalf("空 origin 不应传 origin：%+v", grantCalls[0].Params)
	}
	if err := pm.ResetPermissions(ctx); err != nil {
		t.Fatalf("ResetPermissions: %v", err)
	}
	resetCalls := tr.browserCallsBy("Browser.resetPermissions")
	if len(resetCalls) != 1 || len(resetCalls[0].Params) != 0 {
		t.Fatalf("resetPermissions 参数异常：%+v", resetCalls)
	}

	// 隔离 Context + ContextOptions.Permissions：创建时自动授予，带 browserContextId，不传 origin。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e2.Close(ctx) })
	c2Raw, err := e2.NewContext(ctx, core.ContextOptions{Isolated: true, Permissions: []core.Permission{"notifications"}})
	if err != nil {
		t.Fatalf("NewContext isolated with Permissions: %v", err)
	}
	c2 := c2Raw.(*Context)
	initCalls := tr2.browserCallsBy("Browser.grantPermissions")
	if len(initCalls) != 1 {
		t.Fatalf("创建时应调用 1 次 grantPermissions，实际 %d", len(initCalls))
	}
	if initCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("隔离 Context 创建授予缺 browserContextId：%+v", initCalls[0].Params)
	}
	if _, has := initCalls[0].Params["origin"]; has {
		t.Fatalf("ContextOptions.Permissions 不应带 origin：%+v", initCalls[0].Params)
	}
	pm2 := any(c2).(core.PermissionManager)
	if err := pm2.GrantPermissions(ctx, []core.Permission{"geolocation"}, " HTTPS://Example.TEST/ "); err != nil {
		t.Fatalf("GrantPermissions with origin: %v", err)
	}
	grantCalls = tr2.browserCallsBy("Browser.grantPermissions")
	last := grantCalls[len(grantCalls)-1]
	if last.Params["origin"] != "https://example.test" || last.Params["browserContextId"] != "ctx-1" {
		t.Fatalf("运行时 origin/browserContextId 参数异常：%+v", last.Params)
	}
	if err := pm2.ResetPermissions(ctx); err != nil {
		t.Fatalf("ResetPermissions isolated: %v", err)
	}
	resetCalls = tr2.browserCallsBy("Browser.resetPermissions")
	if len(resetCalls) != 1 || resetCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("隔离 reset 参数异常：%+v", resetCalls)
	}

	// 默认持久 Context 的 Permissions 也不带 browserContextId。
	tr3 := newM5Transport()
	e3 := newCtxEngine(core.EngineOptions{}, tr3, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e3.Close(ctx) })
	if _, err := e3.NewContext(ctx, core.ContextOptions{Permissions: []core.Permission{"geolocation"}}); err != nil {
		t.Fatalf("NewContext default Permissions: %v", err)
	}
	calls := tr3.browserCallsBy("Browser.grantPermissions")
	if len(calls) != 1 {
		t.Fatalf("默认 Context 创建应授予 1 次：%d", len(calls))
	}
	if _, has := calls[0].Params["browserContextId"]; has {
		t.Fatalf("默认 Context 创建授予不应带 browserContextId：%+v", calls[0].Params)
	}
}

func TestPermissionsErrorsCapabilityAndReadOnly(t *testing.T) {
	ctx := context.Background()
	// 只读模式允许上下文权限配置。
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{ReadOnly: true}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(ctx) })
	cRaw, err := e.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	c := cRaw.(*Context)
	pm := any(c).(core.PermissionManager)

	// 参数非法零副作用。
	before := len(tr.browserSnapshot())
	for _, tc := range []struct {
		perms core.Permission
		orig  string
	}{
		{"", ""}, // 由下面空列表单独覆盖
	} {
		_ = tc
	}
	if err := pm.GrantPermissions(ctx, nil, ""); !core.IsCode(err, core.CodePermissionFailed) {
		t.Fatalf("空权限应 permission_failed：%v", err)
	}
	if err := pm.GrantPermissions(ctx, []core.Permission{"camera"}, ""); !core.IsCode(err, core.CodePermissionFailed) {
		t.Fatalf("未知权限应 permission_failed：%v", err)
	}
	if err := pm.GrantPermissions(ctx, []core.Permission{"geolocation"}, "https://a.test/path"); !core.IsCode(err, core.CodePermissionFailed) {
		t.Fatalf("非法 origin 应 permission_failed：%v", err)
	}
	if got := len(tr.browserSnapshot()); got != before {
		t.Fatalf("非法参数不应调用 browser：%d -> %d", before, got)
	}
	// 只读允许成功。
	if err := pm.GrantPermissions(ctx, []core.Permission{"geolocation"}, ""); err != nil {
		t.Fatalf("只读 GrantPermissions 应允许：%v", err)
	}

	// ContextOptions 非法权限在创建前拒绝且不留 Context。
	cBefore := len(e.Contexts())
	if _, err := e.NewContext(ctx, core.ContextOptions{Isolated: true, Permissions: []core.Permission{"camera"}}); !core.IsCode(err, core.CodePermissionFailed) {
		t.Fatalf("ContextOptions 非法权限应 permission_failed：%v", err)
	}
	if got := len(e.Contexts()); got != cBefore {
		t.Fatalf("校验失败不应留下 Context：%d -> %d", cBefore, got)
	}

	// 创建期授予失败：Context 清理不残留。
	trFail := newM5Transport()
	trFail.setBrowserErr("Browser.grantPermissions", errors.New("cdp denied"))
	eFail := newCtxEngine(core.EngineOptions{}, trFail, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = eFail.Close(ctx) })
	if _, err := eFail.NewContext(ctx, core.ContextOptions{Isolated: true, Permissions: []core.Permission{"geolocation"}}); !core.IsCode(err, core.CodePermissionFailed) {
		t.Fatalf("grant 失败应 permission_failed：%v", err)
	}
	if len(eFail.Contexts()) != 0 {
		t.Fatalf("grant 失败不应留下 Context：%d", len(eFail.Contexts()))
	}

	// 能力缺失 fail closed。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e2.Close(ctx) })
	c2raw, err := e2.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext2: %v", err)
	}
	c2 := c2raw.(*Context)
	pm2 := any(c2).(core.PermissionManager)
	if err := pm2.GrantPermissions(ctx, []core.Permission{"geolocation"}, ""); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityEmulation 授予应 unsupported：%v", err)
	}
	if err := pm2.ResetPermissions(ctx); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺少 CapabilityEmulation 重置应 unsupported：%v", err)
	}
	if len(tr2.browserSnapshot()) != 0 {
		t.Fatalf("能力门禁拒绝不应调用 browser：%+v", tr2.browserSnapshot())
	}

	// CDP 错误包装、取消与关闭。
	tr3 := newM5Transport()
	e3 := newCtxEngine(core.EngineOptions{}, tr3, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e3.Close(ctx) })
	c3raw, err := e3.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext3: %v", err)
	}
	c3 := c3raw.(*Context)
	pm3 := any(c3).(core.PermissionManager)
	tr3.setBrowserErr("Browser.resetPermissions", errors.New("cdp down"))
	err = pm3.ResetPermissions(ctx)
	if !core.IsCode(err, core.CodePermissionFailed) || strings.Contains(err.Error(), "cdp down") == false {
		t.Fatalf("reset 失败应 permission_failed 且保留 cause：%v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := pm3.GrantPermissions(cctx, []core.Permission{"geolocation"}, ""); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消应 canceled：%v", err)
	}
	_ = c3.Close(ctx)
	if err := pm3.GrantPermissions(ctx, []core.Permission{"geolocation"}, ""); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 应 detached：%v", err)
	}
}
