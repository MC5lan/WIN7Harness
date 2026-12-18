//go:build windows

package webchat

import (
	"net/url"
	"strings"

	webview2 "github.com/jchv/go-webview2"

	"win7harness/internal/core"
)

// allowMainFrameNavigation 只允许应用自带文档（SetHtml/NavigateToString 的 about:blank）。
// 任何 http(s)/file/javascript/data 等顶层导航都在 COM 层取消。
func allowMainFrameNavigation(uri string) bool {
	u := strings.ToLower(strings.TrimSpace(uri))
	return u == "about:blank" || strings.HasPrefix(u, "about:blank#")
}

// installNavigationGuard 在 WebView2 COM 层硬拦截导航：
//   - NavigationStarting：WebView 只允许停留在本地 about:blank 文档，防止离开主界面；
//   - NewWindowRequested：绑定层始终 Handled=true 不弹新窗口；http(s) 外链交给系统默认浏览器。
func installNavigationGuard(w webview2.WebView, openExternal func(string) error) {
	if w == nil {
		return
	}
	w.SetNavigationGuard(
		func(uri string) bool {
			if allowMainFrameNavigation(uri) {
				return true
			}
			core.Logf("webchat: NavigationStarting 拦截顶层导航：%s", uri)
			return false
		},
		func(uri string) {
			raw := strings.TrimSpace(uri)
			u, err := url.Parse(raw)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				core.Logf("webchat: NewWindowRequested 拦截非 http(s) 新窗口：%s", raw)
				return
			}
			core.Logf("webchat: NewWindowRequested 转系统浏览器：%s", raw)
			if openExternal != nil {
				if err := openExternal(raw); err != nil {
					core.Logf("webchat: 打开外链失败：%v", err)
				}
			}
		},
	)
}
