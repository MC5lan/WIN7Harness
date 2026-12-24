//go:build windows

package webchat

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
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

//go:embed web/i18n.js
var indexI18NJS string

//go:embed web/test_probe.js
var testProbeJS string

//go:embed web/logo.png
var logoPNG []byte

// renderIndexHTML 把拆分后的 CSS/JS 和一次性 nonce 注入模板，运行时由
// localPageServer 通过 http://127.0.0.1 提供（可信来源，麦克风 API 可用）。
// logo.png 与 build/win7harness.ico 同源（tools/gen_icon.go 画的是同一张图），
// 所以界面里的品牌标记和窗口/任务栏图标完全一致；CSP 只放行 data: 图片，因此内联。
func renderIndexHTML() string {
	logo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(logoPNG)
	return strings.NewReplacer(
		"{{APP_CSS}}", indexCSS,
		"{{APP_JS}}", "'use strict';\nwindow.__w7hPrefs="+initialUIPrefsJSON()+";\n"+indexI18NJS+"\n"+indexJS,
		"{{APP_NONCE}}", pageNonce(),
		"{{APP_LOGO}}", logo,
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
