package agent

import (
	"strings"
	"testing"
)

func TestProjectCompileOutputKeepsLocations(t *testing.T) {
	var b strings.Builder
	b.WriteString("go build ./...\n")
	for i := 0; i < 50; i++ {
		b.WriteString("internal/pkg/file.go:12:3: undefined: Missing\n")
	}
	b.WriteString("exit status 1\n")
	out := projectToolOutput("run_command", b.String())
	if !strings.Contains(out, "编译/命令摘要") || !strings.Contains(out, "file.go:12") {
		t.Fatalf("编译输出未保留定位：%.300s", out)
	}
	if strings.Contains(out, strings.Repeat("internal/pkg/file.go:12:3: undefined: Missing\n", 20)) {
		t.Fatal("重复错误没有被收敛")
	}
}

func TestProjectGrepDedupes(t *testing.T) {
	var b strings.Builder
	b.WriteString("pkg/a.go:3: needle\n")
	b.WriteString("pkg/a.go:3: needle\n")
	b.WriteString("pkg/b.go:7: needle\n")
	for i := 0; i < 200; i++ {
		b.WriteString("pkg/c.go:1: needle\n")
	}
	out := projectToolOutput("grep", b.String())
	if !strings.Contains(out, "grep 摘要") || !strings.Contains(out, "pkg/a.go:3") {
		t.Fatalf("grep 投影异常：%.300s", out)
	}
	if strings.Count(out, "pkg/a.go:3") != 1 {
		t.Fatal("grep 重复行未去重")
	}
}

func TestProjectTestReportKeepsStats(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("noise line\n", 1000))
	b.WriteString("结果: 失败\n统计: 通过 1 / 失败 1 / 跳过 0\n")
	b.WriteString("--- FAIL: TestBroken\n")
	out := projectToolOutput("run_tests", b.String())
	if !strings.Contains(out, "测试报表摘要") || !strings.Contains(out, "TestBroken") || !strings.Contains(out, "统计:") {
		t.Fatalf("测试投影未保留统计/失败用例：%.300s", out)
	}
}
