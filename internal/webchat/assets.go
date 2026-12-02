//go:build windows

package webchat

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// The page is intentionally local-only. It must not navigate to remote URLs
// or execute model-provided scripts; CSP in index.html is the second line of
// defense after WebView bindings.
//
//go:embed web/index.html
var indexHTMLTemplate string

//go:embed web/app.css
var indexCSS string

//go:embed web/app.js
var indexJS string

//go:embed web/test_probe.js
var testProbeJS string

// renderIndexHTML 把拆分后的 CSS/JS 和一次性 nonce 注入模板。这样开发时能分别
// 读文件、运行时仍是单个 SetHtml，不需要为 WebView 起本地 HTTP 服务。
func renderIndexHTML() string {
	return strings.NewReplacer(
		"{{APP_CSS}}", indexCSS,
		"{{APP_JS}}", indexJS,
		"{{APP_NONCE}}", pageNonce(),
	).Replace(indexHTMLTemplate)
}

// pageNonce 每次启动生成一次，用于 CSP 允许内联 app.js 启动脚本。
func pageNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err == nil {
		return hex.EncodeToString(b)
	}
	return strconv.FormatInt(time.Now().UnixNano(), 16)
}
