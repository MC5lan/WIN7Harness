package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"win7harness/internal/policy"

	"win7harness/internal/core"
)

// TestExecToolAdmissionOrder 固定工具准入链的判定顺序：
// plan 模式 → 存在性 → 参数解析 → 子代理白名单 → Policy → 工具内确认 → hooks。
// 每个 case 同时触发多道闸，断言最终命中的是“最早”的那一道。
func TestExecToolAdmissionOrder(t *testing.T) {
	cases := []struct {
		name        string
		tool        string
		args        string
		plan        bool
		allow       []string
		policy      *policy.Policy
		confirm     bool
		want        string
		wantA       string // a.txt 期望内容；空表示不检查
		wantConfirm int
	}{
		{
			name: "plan 模式压过 Policy allow",
			tool: "write_file", args: `{"path":"a.txt","content":"new"}`,
			plan:   true,
			policy: policy.NewPolicy(policy.PermAuto, []string{"write_file:*"}, nil, nil, nil),
			want:   "计划模式", wantA: "old", wantConfirm: 0,
		},
		{
			name: "plan 模式压过工具存在性检查",
			tool: "no_such_tool", args: `{}`,
			plan: true,
			want: "计划模式", wantConfirm: 0,
		},
		{
			name: "不存在的工具先于参数解析",
			tool: "no_such_tool", args: `{"path": }`,
			want: "不存在工具", wantConfirm: 0,
		},
		{
			name: "参数解析先于子代理白名单",
			tool: "read_file", args: `{"path": }`,
			allow:  []string{"grep"},
			policy: policy.NewPolicy(policy.PermAuto, []string{"read_file:*"}, nil, nil, nil),
			want:   "参数不是合法 JSON", wantConfirm: 0,
		},
		{
			name: "子代理白名单压过 Policy allow",
			tool: "write_file", args: `{"path":"a.txt","content":"new"}`,
			allow:  []string{"read_file"},
			policy: policy.NewPolicy(policy.PermAuto, []string{"write_file:*"}, nil, nil, nil),
			want:   "未获授权", wantA: "old", wantConfirm: 0,
		},
		{
			name: "子代理白名单压过 Policy deny",
			tool: "write_file", args: `{"path":"a.txt","content":"new"}`,
			allow:  []string{"read_file"},
			policy: policy.NewPolicy(policy.PermAuto, nil, []string{"write_file:*"}, nil, nil),
			want:   "未获授权", wantA: "old", wantConfirm: 0,
		},
		{
			name: "Policy deny 压过 Policy allow",
			tool: "write_file", args: `{"path":"secret.txt","content":"new"}`,
			policy: policy.NewPolicy(policy.PermAuto,
				[]string{"write_file:*"}, []string{"write_file:*secret*"}, nil, nil),
			want: "权限策略拒绝", wantConfirm: 0,
		},
		{
			name: "Policy ask 被用户拒绝后不执行工具",
			tool: "write_file", args: `{"path":"a.txt","content":"new"}`,
			policy:  policy.NewPolicy(policy.PermAsk, nil, nil, nil, nil),
			confirm: false,
			want:    "用户拒绝了", wantA: "old", wantConfirm: 1,
		},
		{
			name: "高危命令不能被 allow 规则静默放行",
			tool: "run_command", args: `{"command":"del /f /q marker.txt"}`,
			policy:  policy.NewPolicy(policy.PermAuto, []string{"run_command:*"}, nil, nil, nil),
			confirm: false,
			want:    "用户拒绝了", wantConfirm: 1,
		},
		{
			name: "Policy allow 设置 preApproved 并跳过工具内确认",
			tool: "write_file", args: `{"path":"a.txt","content":"new"}`,
			policy:  policy.NewPolicy(policy.PermAuto, []string{"write_file:*"}, nil, nil, nil),
			confirm: false,
			wantA:   "new", wantConfirm: 0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			a := filepath.Join(dir, "a.txt")
			if err := os.WriteFile(a, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dir, "marker.txt")
			if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}

			e := New(nil, "test-model", dir)
			e.PlanMode = c.plan
			if c.allow != nil {
				e.setToolAllow(c.allow)
			}
			e.Policy = c.policy
			confirms := 0
			e.Confirm = func(string, string) bool {
				confirms++
				return c.confirm
			}

			out, _ := e.execToolRaw(c.tool, c.args)
			if !strings.Contains(out, c.want) {
				t.Fatalf("期望命中 %q，实际输出: %s", c.want, out)
			}
			if confirms != c.wantConfirm {
				t.Fatalf("确认次数 = %d，期望 %d", confirms, c.wantConfirm)
			}
			if c.wantA != "" {
				got, err := os.ReadFile(a)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != c.wantA {
					t.Fatalf("a.txt = %q，期望 %q", got, c.wantA)
				}
			}
			if c.tool == "run_command" {
				if got, _ := os.ReadFile(marker); string(got) != "keep" {
					t.Fatalf("高危命令未确认却被执行，marker = %q", got)
				}
			}
		})
	}
}

// withHooks 临时替换全局 hooks 配置；测试结束后恢复，避免污染其它用例。
func withHooks(t *testing.T, hooks []core.Hook) {
	t.Helper()
	old := core.Get().Clone()
	cfg := old.Clone()
	cfg.Hooks = append([]core.Hook(nil), hooks...)
	core.PublishConfig(cfg)
	t.Cleanup(func() { core.PublishConfig(old) })
}

func hookExitFailure() string {
	if runtime.GOOS == "windows" {
		return "exit /b 1"
	}
	return "exit 1"
}

func hookTouch(name string) string {
	if runtime.GOOS == "windows" {
		return "echo ran> " + name
	}
	return "echo ran > " + name
}

// Policy deny 必须在 hooks 之前生效：被策略拒绝的调用不应有机会执行本地钩子。
func TestAdmissionPolicyDenyRunsBeforeHooks(t *testing.T) {
	dir := t.TempDir()
	withHooks(t, []core.Hook{{
		Event: "pre_tool", Match: "write_file",
		Command: hookTouch("hook-ran.txt"), TimeoutSec: 5,
	}})
	e := New(nil, "test-model", dir)
	e.Policy = policy.NewPolicy(policy.PermAuto, nil, []string{"write_file:*"}, nil, nil)
	out, _ := e.execToolRaw("write_file", `{"path":"a.txt","content":"new"}`)
	if !strings.Contains(out, "权限策略拒绝") {
		t.Fatalf("应被策略拒绝，实际: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "hook-ran.txt")); err == nil {
		t.Fatal("策略拒绝后不应执行 pre_tool 钩子")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err == nil {
		t.Fatal("策略拒绝后不应创建目标文件")
	}
}

// pre_tool 钩子必须在工具真正执行之前阻断。
func TestAdmissionHookBlocksBeforeToolRun(t *testing.T) {
	dir := t.TempDir()
	withHooks(t, []core.Hook{{
		Event: "pre_tool", Match: "write_file",
		Command: hookExitFailure(), TimeoutSec: 5,
	}})
	e := New(nil, "test-model", dir)
	out, _ := e.execToolRaw("write_file", `{"path":"a.txt","content":"new"}`)
	if !strings.Contains(out, "pre_tool 钩子阻止") {
		t.Fatalf("应被 pre_tool 钩子阻止，实际: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err == nil {
		t.Fatal("钩子阻止后不应创建目标文件")
	}
}

// plan 模式是最早的闸：连 hooks 都不应有机会执行。
func TestAdmissionPlanModeRunsBeforeHooks(t *testing.T) {
	dir := t.TempDir()
	withHooks(t, []core.Hook{{
		Event: "pre_tool", Match: "write_file",
		Command: hookTouch("hook-ran.txt"), TimeoutSec: 5,
	}})
	e := New(nil, "test-model", dir)
	e.PlanMode = true
	out, _ := e.execToolRaw("write_file", `{"path":"a.txt","content":"new"}`)
	if !strings.Contains(out, "计划模式") {
		t.Fatalf("应被计划模式拒绝，实际: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "hook-ran.txt")); err == nil {
		t.Fatal("计划模式拒绝后不应执行 pre_tool 钩子")
	}
}
