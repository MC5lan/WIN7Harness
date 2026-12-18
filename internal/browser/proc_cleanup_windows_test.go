//go:build windows

package browser

import (
	"os"
	"testing"
	"time"
)

// Kill 之后 profile 目录必须能删掉：Chromium 的浏览器进程仍持有
// Cookies / Local Storage / chrome_debug.log 时，临时目录清理会失败，
// 最终把一个功能测试的失败伪装成“清理失败”。
func TestHeadlessBrowserKillReleasesProfile(t *testing.T) {
	requireChromium109(t)
	profile := t.TempDir()
	port, err := freeLocalPort()
	if err != nil {
		t.Fatal(err)
	}
	proc, err := startHeadlessBrowser(e2eConfig(), profile, port)
	if err != nil {
		t.Fatalf("启动无头浏览器失败：%v", err)
	}
	if proc == nil || !proc.Alive() {
		t.Fatal("浏览器进程未启动")
	}
	proc.Kill()

	deadline := time.Now().Add(15 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		if lastErr = os.RemoveAll(profile); lastErr == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("Kill 后 profile 仍被占用：%v", lastErr)
}
