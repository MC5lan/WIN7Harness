package agent

import (
	"strings"
	"testing"
)

func TestProgressTrackerWarnsOnIdenticalOutput(t *testing.T) {
	var p progressTracker
	if got := p.observe("read_file", `{"path":"a.go"}`, "same"); got != "" {
		t.Fatalf("第一次不应警告：%s", got)
	}
	got := p.observe("read_file", `{"path":"a.go"}`, "same")
	if !strings.Contains(got, "无进展警告") {
		t.Fatalf("第二次相同输出应警告：%q", got)
	}
	if got := p.observe("read_file", `{"path":"b.go"}`, "same"); got != "" {
		t.Fatalf("参数变化后应重置：%s", got)
	}
	if got := p.observe("read_file", `{"path":"b.go"}`, "changed"); got != "" {
		t.Fatalf("输出变化后应重置：%s", got)
	}
	if got := p.observe("read_file", `{"path":"b.go"}`, "错误：不存在"); got != "" {
		t.Fatalf("失败调用不应进入无进展检测：%s", got)
	}
}
