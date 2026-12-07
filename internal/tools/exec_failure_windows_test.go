//go:build windows

package tools

import (
	"strings"
	"testing"
)

func TestRunCommandNonZeroExitReportsReason(t *testing.T) {
	ctx := &Context{WorkDir: t.TempDir(), SandboxMode: "off"}
	res, err := runCommand(ctx, map[string]interface{}{
		"command": "exit 7",
		"timeout": 15,
	})
	if err != nil {
		t.Fatalf("runCommand 不应返回 Go error（失败原因应走输出给模型）：%v", err)
	}
	if !strings.HasPrefix(res.Output, "错误：命令退出码 7") {
		t.Fatalf("失败输出没有以可识别的错误前缀开头：%q", res.Output)
	}
	if !strings.Contains(res.Detail, "退出码 7") {
		t.Fatalf("Detail 没有带失败原因：%q", res.Detail)
	}
}
