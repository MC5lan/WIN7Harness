//go:build windows

package webchat

import (
	"errors"
	"strings"
	"testing"
)

func TestLocalizeErrorText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"配置未加载", "Config not loaded"},
		{"缺少会话 ID", "Missing session ID"},
		{"读取会话失败：open x: no such file", "Failed to read chat: open x: no such file"},
		{"超过单文件 8 MB 上限", "Exceeds the 8 MB per-file limit"},
		{"需要 WIN7 Harness >= 1.2.0，当前 1.1.0", "Requires WIN7 Harness >= 1.2.0, current 1.1.0"},
		{"some english error", "some english error"},
		{"", ""},
	}
	for _, c := range cases {
		if got := localizeErrorText(c.in); got != c.want {
			t.Errorf("localizeErrorText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLocalizeBindingTranslatesErrors(t *testing.T) {
	type result struct{ Value string }
	fn := func(ok bool) (result, error) {
		if ok {
			return result{Value: "ok"}, nil
		}
		return result{}, errors.New("配置未加载")
	}
	wrapped := localizeBinding(fn, func() bool { return true }).(func(bool) (result, error))
	if _, err := wrapped(true); err != nil {
		t.Fatalf("nil error must stay nil: %v", err)
	}
	if _, err := wrapped(false); err == nil || err.Error() != "Config not loaded" {
		t.Fatalf("error not translated: %v", err)
	}
	zhOnly := localizeBinding(fn, func() bool { return false }).(func(bool) (result, error))
	if _, err := zhOnly(false); err == nil || !strings.Contains(err.Error(), "配置未加载") {
		t.Fatalf("Chinese error must stay unchanged: %v", err)
	}

	// 无 error 返回值的绑定必须原样透传。
	plain := func(x int) int { return x + 1 }
	if got := localizeBinding(plain, func() bool { return true }).(func(int) int)(2); got != 3 {
		t.Fatalf("plain function wrapped incorrectly: %d", got)
	}
}
