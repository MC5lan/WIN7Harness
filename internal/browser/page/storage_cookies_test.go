package page

import (
	"context"
	"errors"
	"testing"

	"win7harness/internal/browser/core"
)

func m5CookiesReply() map[string]interface{} {
	return map[string]interface{}{
		"cookies": []map[string]interface{}{
			{"name": "sid", "value": "abc", "domain": ".example.test", "path": "/", "expires": 1700000000, "httpOnly": true, "secure": true, "sameSite": "Lax"},
			{"name": "theme", "value": "dark", "domain": "example.test", "path": "/app", "expires": -1, "sameSite": "Strict"},
			{"name": "sid", "value": "other", "domain": "example.test", "path": "/", "expires": 0},
		},
	}
}

func withCookieHook(tr *m5Transport) {
	tr.setBrowserHook(func(method string, params map[string]interface{}, out interface{}) (bool, error) {
		switch method {
		case "Storage.getCookies":
			return true, m5JSON(out, m5CookiesReply())
		}
		return false, nil
	})
}

func TestCookieStoreDefaultContextParamsAndSort(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	cRaw, err := e.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	ctx := context.Background()
	store := cRaw.(core.CookieStore)
	withCookieHook(tr)

	cookies, err := store.GetCookies(ctx)
	if err != nil {
		t.Fatalf("GetCookies: %v", err)
	}
	if len(cookies) != 3 {
		t.Fatalf("GetCookies 条数=%d，期望 3", len(cookies))
	}
	// 排序：name → domain → path。
	wantOrder := []string{"sid|.example.test|/", "sid|example.test|/", "theme|example.test|/app"}
	for i, want := range wantOrder {
		got := cookies[i].Name + "|" + cookies[i].Domain + "|" + cookies[i].Path
		if got != want {
			t.Fatalf("排序 #%d=%q，期望 %q（all=%+v）", i, got, want, cookies)
		}
	}
	if !cookies[0].HTTPOnly || !cookies[0].Secure || cookies[0].SameSite != "Lax" {
		t.Fatalf("Cookie 字段映射异常：%+v", cookies[0])
	}
	// 默认持久 Context 不带 browserContextId。
	calls := tr.browserCallsBy("Storage.getCookies")
	if len(calls) != 1 {
		t.Fatalf("应调用 1 次 Storage.getCookies，实际 %d", len(calls))
	}
	if _, has := calls[0].Params["browserContextId"]; has {
		t.Fatalf("默认 Context 不应携带 browserContextId：%+v", calls[0].Params)
	}

	if err := store.SetCookies(ctx, []core.Cookie{{Name: "new", Value: "v", Domain: "example.test", Expires: 123, HTTPOnly: true, SameSite: "none"}}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
	setCalls := tr.browserCallsBy("Storage.setCookies")
	if len(setCalls) != 1 {
		t.Fatalf("应调用 1 次 Storage.setCookies，实际 %d", len(setCalls))
	}
	list, _ := setCalls[0].Params["cookies"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("set cookies 列表异常：%+v", setCalls[0].Params)
	}
	ck, _ := list[0].(map[string]interface{})
	if ck["name"] != "new" || ck["path"] != "/" || ck["sameSite"] != "None" || ck["expires"] != float64(123) || ck["httpOnly"] != true {
		t.Fatalf("set cookie 参数异常：%+v", ck)
	}
	if _, has := setCalls[0].Params["browserContextId"]; has {
		t.Fatalf("默认 Context setCookies 不应携带 browserContextId")
	}

	if err := store.ClearCookies(ctx); err != nil {
		t.Fatalf("ClearCookies: %v", err)
	}
	clearCalls := tr.browserCallsBy("Storage.clearCookies")
	if len(clearCalls) != 1 {
		t.Fatalf("应调用 1 次 Storage.clearCookies，实际 %d", len(clearCalls))
	}
	if _, has := clearCalls[0].Params["browserContextId"]; has {
		t.Fatalf("默认 Context clearCookies 不应携带 browserContextId")
	}
}

func TestCookieStoreDeleteFilterAndIsolatedContextID(t *testing.T) {
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	cRaw, err := e.NewContext(context.Background(), core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext isolated: %v", err)
	}
	store := cRaw.(core.CookieStore)
	withCookieHook(tr)
	ctx := context.Background()

	// 只删 .example.test 的 sid，其他两条保留。
	if err := store.DeleteCookies(ctx, []core.Cookie{{Name: "sid", Domain: "example.test"}}); err != nil {
		t.Fatalf("DeleteCookies: %v", err)
	}
	getCalls := tr.browserCallsBy("Storage.getCookies")
	if len(getCalls) != 1 || getCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("DeleteCookies get 参数异常：%+v", getCalls)
	}
	clearCalls := tr.browserCallsBy("Storage.clearCookies")
	if len(clearCalls) != 1 || clearCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("DeleteCookies clear 参数异常：%+v", clearCalls)
	}
	setCalls := tr.browserCallsBy("Storage.setCookies")
	if len(setCalls) != 1 || setCalls[0].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("DeleteCookies 回写参数异常：%+v", setCalls)
	}
	list, _ := setCalls[0].Params["cookies"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("应保留 2 条 Cookie，实际 %d：%+v", len(list), list)
	}
	for _, item := range list {
		m, _ := item.(map[string]interface{})
		if m["name"] == "sid" && m["domain"] == "example.test" {
			t.Fatalf("被过滤 Cookie 不应回写：%+v", list)
		}
	}

	// 无命中时不 clear/set。
	beforeClear := len(tr.browserCallsBy("Storage.clearCookies"))
	if err := store.DeleteCookies(ctx, []core.Cookie{{Name: "missing"}}); err != nil {
		t.Fatalf("DeleteCookies 无命中: %v", err)
	}
	if got := len(tr.browserCallsBy("Storage.clearCookies")); got != beforeClear {
		t.Fatalf("无命中不应 clearCookies：%d -> %d", beforeClear, got)
	}

	// 删光后只 clear 不回写。
	if err := store.DeleteCookies(ctx, []core.Cookie{{Name: "theme"}, {Name: "sid"}}); err != nil {
		t.Fatalf("DeleteCookies all: %v", err)
	}
	beforeSet := len(tr.browserCallsBy("Storage.setCookies"))
	if err := store.SetCookies(ctx, []core.Cookie{{Name: "x", Value: "y", Domain: "a.test"}}); err != nil {
		t.Fatalf("SetCookies isolated: %v", err)
	}
	setCalls = tr.browserCallsBy("Storage.setCookies")
	if len(setCalls) != beforeSet+1 {
		t.Fatalf("setCookies isolated 未调用：%d -> %d", beforeSet, len(setCalls))
	}
	if setCalls[len(setCalls)-1].Params["browserContextId"] != "ctx-1" {
		t.Fatalf("隔离 Context setCookies 应携带 browserContextId：%+v", setCalls[len(setCalls)-1].Params)
	}
}

func TestCookieStoreValidationGateAndReadOnly(t *testing.T) {
	// 只读模式允许上下文 Cookie 配置。
	tr := newM5Transport()
	e := newCtxEngine(core.EngineOptions{ReadOnly: true}, tr, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	cRaw, err := e.NewContext(context.Background(), core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	store := cRaw.(core.CookieStore)
	withCookieHook(tr)
	ctx := context.Background()

	// 非法 Cookie 零副作用。
	if err := store.SetCookies(ctx, []core.Cookie{{Name: "ok", Domain: "a.test"}, {Name: "", Domain: "a.test"}}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("非法 Cookie 应返回 storage_state_invalid，实际 %v", err)
	}
	if len(tr.browserCallsBy("Storage.setCookies")) != 0 {
		t.Fatal("非法 Cookie 不应调用 Storage.setCookies")
	}
	if err := store.SetCookies(ctx, []core.Cookie{{Name: "ok", Domain: "a.test", SameSite: "wat"}}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("非法 SameSite 应返回 storage_state_invalid，实际 %v", err)
	}
	if err := store.DeleteCookies(ctx, []core.Cookie{{Name: " "}}); !core.IsCode(err, core.CodeStorageStateInvalid) {
		t.Fatalf("空删除过滤器应返回 storage_state_invalid，实际 %v", err)
	}
	// 成功写入（只读允许）。
	if err := store.SetCookies(ctx, []core.Cookie{{Name: "ok", Value: "v", Domain: "a.test"}}); err != nil {
		t.Fatalf("只读模式 SetCookies 应允许：%v", err)
	}
	if err := store.ClearCookies(ctx); err != nil {
		t.Fatalf("只读模式 ClearCookies 应允许：%v", err)
	}

	// 空 SetCookies 不发 CDP。
	before := len(tr.browserSnapshot())
	if err := store.SetCookies(ctx, nil); err != nil {
		t.Fatalf("空 SetCookies: %v", err)
	}
	if got := len(tr.browserSnapshot()); got != before {
		t.Fatalf("空 SetCookies 不应发调用：%d -> %d", before, got)
	}

	// 能力缺失 fail closed。
	tr2 := newM5Transport()
	e2 := newCtxEngine(core.EngineOptions{}, tr2, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4)
	t.Cleanup(func() { _ = e2.Close(context.Background()) })
	c2raw, err := e2.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext2: %v", err)
	}
	store2 := c2raw.(core.CookieStore)
	for _, call := range []func() error{
		func() error { _, err := store2.GetCookies(ctx); return err },
		func() error { return store2.SetCookies(ctx, []core.Cookie{{Name: "a", Domain: "a.test"}}) },
		func() error { return store2.DeleteCookies(ctx, []core.Cookie{{Name: "a"}}) },
		func() error { return store2.ClearCookies(ctx) },
	} {
		if err := call(); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("缺少 CapabilityStorage 应 unsupported_capability，实际 %v", err)
		}
	}
	if len(tr2.browserSnapshot()) != 0 {
		t.Fatalf("能力门禁拒绝不应调用浏览器级 CDP：%+v", tr2.browserSnapshot())
	}

	// CDP 错误包装为 storage_failed；取消返回 canceled；关闭返回 detached。
	tr3 := newM5Transport()
	e3 := newCtxEngine(core.EngineOptions{}, tr3, core.CapabilitiesM2|core.CapabilitiesM3|core.CapabilitiesM4|core.CapabilitiesM5)
	t.Cleanup(func() { _ = e3.Close(context.Background()) })
	c3raw, err := e3.NewContext(ctx, core.ContextOptions{})
	if err != nil {
		t.Fatalf("NewContext3: %v", err)
	}
	store3 := c3raw.(core.CookieStore)
	tr3.setBrowserErr("Storage.clearCookies", errors.New("cdp down"))
	if err := store3.ClearCookies(ctx); !core.IsCode(err, core.CodeStorageFailed) {
		t.Fatalf("CDP 错误应返回 storage_failed，实际 %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store3.GetCookies(cctx); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("已取消场景应返回 canceled，实际 %v", err)
	}
	_ = c3raw.Close(ctx)
	if err := store3.ClearCookies(ctx); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭 Context 应返回 detached，实际 %v", err)
	}
}
