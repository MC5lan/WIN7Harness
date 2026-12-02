package tools

import (
	"strings"
	"testing"
)

func TestChildEnvDropsCredentialVariables(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-openai-secret")
	t.Setenv("GITHUB_TOKEN", "ghp_github_secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
	t.Setenv("NPM_CONFIG__AUTH", "npm-auth-secret")
	t.Setenv("AZURE_OPENAI_KEY", "azure-secret")
	t.Setenv("GH_PAT", "gh-pat-secret")
	t.Setenv("HARNESS_SAFE_TEST", "keep-me")

	env := childEnv()
	joined := strings.Join(env, "\n")
	for _, secret := range []string{
		"sk-openai-secret", "ghp_github_secret", "aws-secret", "npm-auth-secret",
		"azure-secret", "gh-pat-secret",
	} {
		if strings.Contains(joined, secret) {
			t.Fatalf("子进程环境泄漏了凭据 %q", secret)
		}
	}
	if !strings.Contains(joined, "HARNESS_SAFE_TEST=keep-me") {
		t.Fatal("普通环境变量不应被过滤")
	}
}

func TestNeedsApprovalUsesEffects(t *testing.T) {
	cases := []struct {
		name string
		args map[string]interface{}
		want bool
	}{
		{"read_file", nil, false},
		{"grep", nil, false},
		{"write_file", nil, true},
		{"run_command", nil, true},
		{"run_tests", nil, true},
		{"diagnostics", nil, true},
		{"quality", nil, true},
		{"toolchain", nil, true},
		{"read_image", nil, false},
		{"read_image", map[string]interface{}{"save_compressed": "out.png"}, true},
	}
	for _, tc := range cases {
		if got := NeedsApproval(tc.name, tc.args); got != tc.want {
			t.Errorf("%s approval = %v, want %v", tc.name, got, tc.want)
		}
	}
	if IsPlanSafe("toolchain") {
		t.Fatal("toolchain 会启动子进程，不应留在计划模式白名单")
	}
	for _, name := range []string{"diagnostics", "quality", "toolchain"} {
		if IsParallelSafe(name) {
			t.Fatalf("%s 会执行子进程，不应与只读工具并行", name)
		}
	}
	if !IsParallelSafe("read_file") {
		t.Fatal("read_file 应保持可并行")
	}
}
