package remote

import (
	_ "embed"
	"encoding/base64"
)

//go:embed logo.png
var remoteLogoPNG []byte

// remoteLogoDataURL 让单文件页面无需额外请求即可显示应用图标（CSP 已允许 img-src data:）。
var remoteLogoDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(remoteLogoPNG)
