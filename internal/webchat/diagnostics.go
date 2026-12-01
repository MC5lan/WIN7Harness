//go:build windows

package webchat

import (
	"os"
	"path/filepath"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/selftest"
)

// diagnostics runs the same offline 77-case suite as selftest_run. It is
// synchronous because the suite takes a few seconds and the WebView page shows
// a disabled button while waiting.
func (b *Backend) diagnostics() (map[string]interface{}, error) {
	dir := filepath.Join(core.LocalDataDir(), "webui-diagnostics")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	rep := selftest.Run(selftest.Options{
		WorkDir: dir,
		Timeout: 60 * time.Second,
	})
	return map[string]interface{}{
		"ok":    rep.OK(),
		"pass":  rep.Count(selftest.StatusPass),
		"fail":  rep.Count(selftest.StatusFail),
		"skip":  rep.Count(selftest.StatusSkip),
		"total": rep.Total(),
		"text":  rep.Text(),
	}, nil
}
