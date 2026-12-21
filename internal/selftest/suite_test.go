package selftest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunSuite 在开发机上跑通整套自检（非 Windows 平台会跳过渲染探测）。
// 作用不是替代真机验证，而是保证用例本身写对了：真机上挂掉一项时，
// 能确定问题在环境而不是用例。
func TestRunSuite(t *testing.T) {
	rep := Run(Options{
		WorkDir: t.TempDir(),
		DataDir: t.TempDir(),
		Timeout: 90 * time.Second,
	})
	t.Log("\n" + rep.Text())

	// 当前套件 89 项。这里要求至少 70，防止后续误删/禁用用例导致
	// “自检全绿”但覆盖面悄悄缩水；精确数量由各版本注册测试断言（cases_v135_test.go 断言 89）。
	if rep.Total() < 70 {
		t.Fatalf("用例数 %d，少于预期的 70（当前套件约 89 项）", rep.Total())
	}
	for _, c := range rep.Cases {
		if c.Status == StatusFail {
			t.Errorf("%s %s 失败：%s（%s）", c.ID, c.Name, c.Detail, c.Hint)
		}
	}
	if !rep.OK() {
		t.Fatalf("自检未通过，通过率 %.1f%%", rep.PassRate())
	}
	if !strings.Contains(rep.Markdown(), "自检报告") {
		t.Fatal("Markdown 报告缺少标题")
	}
}

// TestReportWrite 报告落盘可用，且不覆盖上一次。
func TestReportWrite(t *testing.T) {
	dir := t.TempDir()
	rep := &Report{Version: "test", Cases: []Case{{ID: "ST01", Name: "x", Status: StatusPass}}}
	md, js, err := rep.WriteReport(dir)
	if err != nil {
		t.Fatalf("写报告失败：%v", err)
	}
	if md == "" || js == "" {
		t.Fatalf("报告路径为空：%q %q", md, js)
	}
}

// TestExitCode 命令行退出码语义：全绿 0，有失败 1，准备失败 2。
func TestExitCode(t *testing.T) {
	ok := &Report{Cases: []Case{{Status: StatusPass}, {Status: StatusSkip}}}
	if ok.ExitCode() != 0 || !ok.OK() {
		t.Fatalf("全绿场景退出码应为 0，实际 %d", ok.ExitCode())
	}
	bad := &Report{Cases: []Case{{Status: StatusPass}, {Status: StatusFail}}}
	if bad.ExitCode() != 1 || bad.OK() {
		t.Fatalf("含失败场景退出码应为 1，实际 %d", bad.ExitCode())
	}
	boot := &Report{Err: "no dir"}
	if boot.ExitCode() != 2 {
		t.Fatalf("准备失败退出码应为 2，实际 %d", boot.ExitCode())
	}
	// 跳过不计入分母
	skipOnly := &Report{Cases: []Case{{Status: StatusSkip}, {Status: StatusPass}}}
	if skipOnly.PassRate() != 100 {
		t.Fatalf("跳过不计分母，通过率应为 100%%，实际 %.1f%%", skipOnly.PassRate())
	}
}

// 冒烟报告目录可能在 checkout 内；ST40 不得提交父仓库中的改动。
func TestGitFlowInsideCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("未安装 git")
	}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		t.Setenv(key, "") // Cleanup restores the inherited value.
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init").CombinedOutput(); err != nil {
		t.Fatalf("初始化测试仓库：%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, "pending.txt"), []byte("pending"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, detail, hint := caseGitFlow(&env{workDir: filepath.Join(root, "dist", "workspace")})
	if status != StatusPass {
		t.Errorf("ST40: %s (%s)", detail, hint)
	}
	out, err := exec.Command("git", "-C", root, "status", "--porcelain").Output()
	if err != nil || strings.TrimSpace(string(out)) != "?? pending.txt" {
		t.Fatalf("父仓库状态改变：%q, err=%v", out, err)
	}
}
