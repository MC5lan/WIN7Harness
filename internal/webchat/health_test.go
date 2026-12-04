//go:build windows

package webchat

import (
	"os"
	"testing"
	"time"

	"win7harness/internal/update"
)

// 替换脚本依赖 update-healthy.txt 判断新版本是否真的启动成功。
// 这个测试保证 WebView 启动后的健康标记写盘路径是通的。
func TestScheduleUpdateHealthWritesMarker(t *testing.T) {
	t.Setenv("WIN7HARNESS_HOME", t.TempDir())
	scheduleUpdateHealth(10 * time.Millisecond)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := os.Stat(update.UpdateHealthPath()); err == nil && st.Size() > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("3 秒内没有写出 update-healthy.txt")
}
