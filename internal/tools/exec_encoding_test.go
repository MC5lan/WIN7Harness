//go:build windows && (amd64 || 386)

package tools

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestDecodeConsoleTextGBK(t *testing.T) {
	// “中文”的 GBK 编码，模拟中文 Win7 上 dir/where 的管道输出。
	raw := string([]byte{0xD6, 0xD0, 0xCE, 0xC4})
	if got := decodeConsoleText(raw); got != "中文" {
		t.Fatalf("GBK 解码失败: %q", got)
	}
	if got := decodeConsoleText("C:\\Users\\foo"); got != "C:\\Users\\foo" {
		t.Fatalf("ASCII 不应被改动: %q", got)
	}
	if got := decodeConsoleText("中文 UTF-8"); got != "中文 UTF-8" {
		t.Fatalf("合法 UTF-8 不应二次转码: %q", got)
	}
}

func utf16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

// wmic / cmd /u / 被重定向的 PowerShell 输出是 UTF-16LE。纯 ASCII 时它同时
// 也是“合法 UTF-8”，必须在 utf8.ValidString 之前识别，否则 NUL 会原样进上下文。
func TestDecodeConsoleTextUTF16(t *testing.T) {
	plain := "C:\\Users\\foo"
	if got := decodeConsoleText(string(utf16LE(plain))); got != plain {
		t.Fatalf("无 BOM 的 UTF-16LE 解码失败: %q", got)
	}
	withBOM := append([]byte{0xFF, 0xFE}, utf16LE("dir C:\\Users\\中文")...)
	if got := decodeConsoleText(string(withBOM)); got != "dir C:\\Users\\中文" {
		t.Fatalf("带 BOM 的 UTF-16LE 解码失败: %q", got)
	}
}

// 真实走一遍 cmd.exe：中文 Win7 的 echo 输出是 GBK，工具层必须能读回来。
func TestRunShellDecodesChinese(t *testing.T) {
	requireChineseOEM(t)
	out, code, err := runShell(`echo 中文路径`, "", 10*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if !strings.Contains(out, "中文路径") {
		t.Fatalf("中文输出未正确解码: %q", out)
	}
}
