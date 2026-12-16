//go:build windows

package browser

import (
	"context"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

// SPEC-037：真实 Chromium 109 上验证 shadow 作用域句柄在 reload 后失效，
// 重新定位只点击 shadow 内目标一次，不落到主文档同构孪生元素；同时验证
// iframe owner 元素携带子 frameId 时仍可在父 frame 中建立并读取句柄。
func TestCoreE2EDetached(t *testing.T) {
	requireChromium109(t)
	srv := fixtureServer(t)
	m := e2eManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p, err := m.CorePage(ctx, e2eConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatal(err)
	}
	scope := []pwcore.ScopeStep{{Kind: "shadow", Selector: "#open-widget"}}
	addTwin := func() {
		t.Helper()
		err := p.EvalJS(ctx, `(function(){
			var b=document.createElement('button');
			b.id='shadow-open-btn';
			b.setAttribute('data-testid','shadow-open-btn');
			b.textContent='主文档孪生';
			b.addEventListener('click',function(){window.__mainTwinClicks=(window.__mainTwinClicks||0)+1;});
			document.body.appendChild(b);
		})()`, nil)
		if err != nil {
			t.Fatalf("添加主文档孪生元素: %v", err)
		}
	}
	addTwin()
	loc := p.LocatorScoped("testid=shadow-open-btn", scope).(*page.Locator)
	h, err := loc.Resolve(ctx)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !h.Valid() || h.SessionID == "" || h.FrameID == "" || h.LoaderID == "" ||
		h.WorldID == 0 || h.BackendNodeID <= 0 || h.ObjectID == "" || h.Source() != page.HandleSourceSelector {
		t.Fatalf("句柄归属字段不完整：%+v", h)
	}

	if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if err := h.Click(ctx, pwcore.ActionOptions{Timeout: 2 * time.Second}); !pwcore.IsCode(err, pwcore.CodeDetached) {
		t.Fatalf("reload 后旧句柄应返回 detached，实际 %v", err)
	}
	if got := evalValue[int](t, p, "window.__shadowClicks||0"); got != 0 {
		t.Fatalf("旧句柄失败前不应产生点击，实际 %d", got)
	}

	// 重新构造同构孪生后再定位；scope 必须仍锁定 open shadow root。
	addTwin()
	if err := p.LocatorScoped("testid=shadow-open-btn", scope).Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
		t.Fatalf("重新定位并点击: %v", err)
	}
	if got := evalValue[int](t, p, "window.__shadowClicks||0"); got != 1 {
		t.Fatalf("shadow 内按钮点击次数=%d，期望 1", got)
	}
	if got := evalValue[int](t, p, "window.__mainTwinClicks||0"); got != 0 {
		t.Fatalf("误点主文档同构孪生 %d 次", got)
	}

	if err := p.Goto(ctx, srv.URL+"/frame.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto frame.html: %v", err)
	}
	frameOwner, err := p.Locator("#same-frame").(*page.Locator).Resolve(ctx)
	if err != nil {
		t.Fatalf("iframe owner Resolve: %v", err)
	}
	if frameOwner.FrameID == "" || frameOwner.SessionID == "" || frameOwner.WorldID == 0 {
		t.Fatalf("iframe owner 句柄归属不完整：%+v", frameOwner)
	}
	if got, found, err := p.Locator("#same-frame").Attribute(ctx, "id"); err != nil || !found || got != "same-frame" {
		t.Fatalf("iframe owner 句柄动作失败：value=%q found=%v err=%v", got, found, err)
	}
}
