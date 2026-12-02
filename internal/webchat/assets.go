//go:build windows

package webchat

import _ "embed"

// indexHTML is intentionally local-only. The page must not navigate to remote
// URLs or execute model-provided scripts.
//
//go:embed web/index.html
var indexHTML string

//go:embed web/test_probe.js
var testProbeJS string
