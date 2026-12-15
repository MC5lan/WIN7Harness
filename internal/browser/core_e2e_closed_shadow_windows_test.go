//go:build windows

package browser

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

// SPEC-038 AC-2/AC-3/AC-4/AC-6 的真实 Chromium 109 验收。
func TestCoreE2EClosedShadow(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		srv := fixtureServer(t)
		_, p := e2ePage(t, srv)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatal(err)
		}

		// open shadow 走原引擎；closed 按钮必须走 SPEC-038 的 CDP 旁路。
		if err := p.Locator("#shadow-open-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("open shadow 点击回归：%v", err)
		}
		if got := evalValue[int](t, p, "window.__shadowClicks||0"); got != 1 {
			t.Fatalf("open shadow 点击次数=%d，期望 1", got)
		}
		if got := evalValue[int](t, p, "window.__shadowClosedClicks||0"); got != 0 {
			t.Fatalf("open 点击不应影响 closed 计数器：%d", got)
		}
		if n, err := p.Locator("#shadow-closed-btn").Count(ctx); err != nil || n != 1 {
			t.Fatalf("closed Count=%d err=%v，期望 1", n, err)
		}
		if err := p.Locator("#shadow-closed-btn").Click(ctx, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("closed shadow 点击失败：%v", err)
		}
		if got := evalValue[int](t, p, "window.__shadowClosedClicks||0"); got != 1 {
			t.Fatalf("closed shadow 点击次数=%d，期望 1", got)
		}
		if got := evalValue[string](t, p, "document.getElementById('shadow-status').textContent"); got != "closed root clicked" {
			t.Fatalf("closed shadow 状态文案=%q", got)
		}
		if got, err := p.Locator("#shadow-closed-btn").Text(ctx); err != nil || got != "闭合根按钮" {
			t.Fatalf("closed shadow Text=%q err=%v", got, err)
		}
		if got, found, err := p.Locator("#shadow-closed-btn").Attribute(ctx, "id"); err != nil || !found || got != "shadow-closed-btn" {
			t.Fatalf("closed shadow Attribute=%q found=%t err=%v", got, found, err)
		}

		// 动态构造另一棵 closed root，验证九类选择器都只在 closed root 内
		// 精确过滤；text 用字符码构造，避免脚本源码本身成为主文档文本匹配。
		selectorSetup := `(function(){
  var h=document.createElement('div'); h.id='sel-host';
  var r=h.attachShadow({mode:'closed'});
  r.innerHTML='<div><label for="cl-label">LabelText</label><input id="cl-label"><button id="cl-role" role="button" aria-label="RoleName">RoleText</button><input id="cl-ph" placeholder="PlaceholderText"><img id="cl-alt" alt="AltText"><div id="cl-title" title="TitleText">tt</div><button id="cl-test" data-testid="TestIdValue">test</button><span id="cl-text"></span><a id="cl-xpath" href="#">xp</a><div id="cl-xpath-nested"><span>NestedXPath</span></div></div>';
  r.getElementById('cl-text').textContent=String.fromCharCode(72,105,100,100,101,110,67,108,111,115,101,100);
  document.body.appendChild(h);
})()`
		if err := p.EvalJS(ctx, selectorSetup, nil); err != nil {
			t.Fatal(err)
		}
		for _, sel := range []string{
			"css=#cl-role",
			"text=HiddenClosed",
			"role=button[name='RoleName']",
			"label=LabelText",
			"placeholder=PlaceholderText",
			"alt=AltText",
			"title=TitleText",
			"testid=TestIdValue",
			"xpath=//button[@id='cl-role']",
		} {
			if n, err := p.Locator(sel).Count(ctx); err != nil || n != 1 {
				t.Fatalf("closed 选择器 %s Count=%d err=%v，期望 1", sel, n, err)
			}
		}
		// XPath text() 只取直接文本子节点；祖先 div 不能因后代 span 的文本被误命中。
		if n, err := p.Locator("xpath=//div[contains(text(), 'NestedXPath')]").Count(ctx); err != nil || n != 0 {
			t.Fatalf("closed XPath 祖先误匹配：Count=%d err=%v，期望 0", n, err)
		}

		// fail closed：不存在的 closed 目标不能退化成点击宿主或主文档。
		err := p.Locator("#shadow-closed-missing").Click(ctx, pwcore.ActionOptions{
			Timeout: 300 * time.Millisecond, SkipFailureArtifacts: true,
		})
		if !pwcore.IsCode(err, pwcore.CodeTimeout) && !pwcore.IsCode(err, pwcore.CodeNotVisible) {
			t.Fatalf("不存在的 closed 目标应 fail closed，实际 %v", err)
		}
		if got := evalValue[int](t, p, "window.__shadowClosedClicks||0"); got != 1 {
			t.Fatalf("失败重试不应产生额外 closed 点击：%d", got)
		}
	})

	t.Run("oopif", func(t *testing.T) {
		requireChromium109(t)
		alt := fixtureServer(t)
		altOrigin := strings.Replace(alt.URL, "127.0.0.1", "localhost", 1)
		html, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browsersite", "oopif.html"))
		if err != nil {
			t.Fatal(err)
		}
		parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/oopif.html" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(bytes.ReplaceAll(html, []byte("{{ALT_ORIGIN}}"), []byte(altOrigin)))
				return
			}
			http.ServeFile(w, r, filepath.Join("..", "..", "testdata", "browsersite", "oopif-child.html"))
		}))
		defer parent.Close()

		m := e2eManager(t)
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		p, err := m.CorePage(ctx, e2eConfig())
		if err != nil {
			t.Fatal(err)
		}
		nav := make(chan pwcore.Event, 32)
		p.On("framenavigated", func(ev pwcore.Event) { nav <- ev })
		if err := p.Goto(ctx, parent.URL+"/oopif.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatal(err)
		}
		want := altOrigin + "/oopif-child.html"
		for {
			select {
			case ev := <-nav:
				if ev.URL == want && ev.Data["targetId"] != "" && ev.Data["targetId"] != p.ID() {
					goto ready
				}
			case <-ctx.Done():
				t.Fatalf("等待 OOPIF 导航超时：%v", ctx.Err())
			}
		}
	ready:
		// 主文档放一个同 selector 的 closed 孪生，验证子 frame 路由没有借用主 world。
		twin := `(function(){
  window.__parentClosedClicks=0;
  var h=document.createElement('div'); h.id='parent-closed-host';
  var r=h.attachShadow({mode:'closed'});
  r.innerHTML='<button id="child-closed-btn" type="button">主文档孪生</button>';
  r.getElementById('child-closed-btn').addEventListener('click',function(){window.__parentClosedClicks++});
  document.body.appendChild(h);
})()`
		if err := p.EvalJS(ctx, twin, nil); err != nil {
			t.Fatal(err)
		}
		frame := p.Frame("#cross-frame")
		if err := frame.Locator("#child-closed-btn").Click(ctx, pwcore.ActionOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("OOPIF closed shadow 点击失败：%v", err)
		}
		if got, err := frame.Locator("#child-closed-result").Text(ctx); err != nil || got != "child closed clicked" {
			t.Fatalf("OOPIF closed 结果=%q err=%v", got, err)
		}
		if got := evalValue[int](t, p, "window.__parentClosedClicks||0"); got != 0 {
			t.Fatalf("OOPIF closed 点击借用了主 frame world：parent clicks=%d", got)
		}
		// 同源 iframe 也必须使用自己的 world，不能把选择器落到主文档孪生。
		if err := p.Frame("#same-frame").Locator("#child-closed-btn").Click(ctx, pwcore.ActionOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("同源 iframe closed shadow 点击失败：%v", err)
		}
		if got, err := p.Frame("#same-frame").Locator("#child-closed-result").Text(ctx); err != nil || got != "child closed clicked" {
			t.Fatalf("同源 iframe closed 结果=%q err=%v", got, err)
		}
		if got := evalValue[int](t, p, "window.__parentClosedClicks||0"); got != 0 {
			t.Fatalf("同源 iframe closed 点击借用了主 frame world：parent clicks=%d", got)
		}
	})
}
