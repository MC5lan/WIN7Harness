package plugin

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestErrorStageIsAndAs(t *testing.T) {
	base := fmt.Errorf("connection refused")
	err := Wrap(StageVerify, "demo", "1.0.0", "sig", base)
	if !errors.Is(err, &Error{Stage: StageVerify}) {
		t.Fatal("应按阶段匹配")
	}
	if errors.Is(err, &Error{Stage: StageDownload}) {
		t.Fatal("不应匹配其他阶段")
	}
	if !errors.Is(err, base) {
		t.Fatal("应保留原始错误链")
	}
	var pe *Error
	if !errors.As(err, &pe) || pe.PluginID != "demo" {
		t.Fatalf("errors.As 失败：%+v", pe)
	}
	if !strings.Contains(err.Error(), "校验失败") || !strings.Contains(err.Error(), "demo") {
		t.Fatalf("错误文案不稳定：%s", err.Error())
	}
	if !strings.Contains(err.Error(), StageVerify.Label()) {
		t.Fatal("文案应包含阶段标签")
	}
}

func TestWrapKeepsSameStageOnce(t *testing.T) {
	inner := &Error{Stage: StageInstall, PluginID: "p", Err: fmt.Errorf("x")}
	outer := Wrap(StageInstall, "p", "1.0.0", "zip", inner)
	if outer != error(inner) {
		t.Fatal("同阶段重复包装应原样返回")
	}
}

func TestRedactSecrets(t *testing.T) {
	cases := []struct{ in, want, not string }{
		{`api_key=sk-abcdef123456`, `api_key=***`, "sk-abcdef123456"},
		{`Authorization: Bearer abc.def.ghi`, `Bearer ***`, "abc.def.ghi"},
		{`password: "hunter2"`, `password: "***"`, "hunter2"},
		{`{"secret":"s3cr3t"}`, `"secret":"***"`, "s3cr3t"},
		{`url?token=abc123&x=1`, `token=***`, "abc123"},
		{`public_key=AAAA`, `public_key=AAAA`, ""},
	}
	for _, c := range cases {
		got := RedactSecrets(c.in)
		if !strings.Contains(got, c.want) {
			t.Fatalf("RedactSecrets(%q)=%q，应包含 %q", c.in, got, c.want)
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Fatalf("RedactSecrets(%q)=%q，不应包含 %q", c.in, got, c.not)
		}
	}
}

func TestRedactURL(t *testing.T) {
	got := RedactURL("https://user:pass@example.com/index.json?token=abc&sig=deadbeef&x=1")
	if strings.Contains(got, "abc") || strings.Contains(got, "deadbeef") || strings.Contains(got, "user:pass") {
		t.Fatalf("URL 脱敏不完整：%s", got)
	}
	if !strings.Contains(got, "x=1") {
		t.Fatalf("非敏感参数应保留：%s", got)
	}
}

func TestTailString(t *testing.T) {
	long := strings.Repeat("a", 5000)
	got := TailString(long, 2048)
	if len(got) > 2049 {
		t.Fatalf("尾部截断失败：len=%d", len(got))
	}
	if !strings.HasSuffix(got, strings.Repeat("a", 100)) {
		t.Fatal("应保留尾部")
	}
	if got := TailString("短", 2048); got != "短" {
		t.Fatal("短文本不应改动")
	}
}

func TestRecoverToError(t *testing.T) {
	err := RecoverToError(StageStart, "demo", "1.0.0", "mcp", func() error {
		panic("boom")
	})
	if err == nil || !strings.Contains(err.Error(), "内部错误") {
		t.Fatalf("panic 应转成阶段错误：%v", err)
	}
	if !errors.Is(err, &Error{Stage: StageStart}) {
		t.Fatal("阶段应为 start")
	}
	if err := RecoverToError(StageStart, "demo", "1.0.0", "mcp", func() error { return nil }); err != nil {
		t.Fatalf("正常路径不应报错：%v", err)
	}
}
