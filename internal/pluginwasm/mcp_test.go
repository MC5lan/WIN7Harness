package pluginwasm

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMCPServerOverWASM 用真正的 Rust WASI MCP 模块验证 JSON-RPC 往返。
func TestMCPServerOverWASM(t *testing.T) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "mcp-echo", "mcp-echo.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	res, err := Run(context.Background(), wasm, Options{
		Stdin:   strings.NewReader(input),
		Stdout:  &out,
		Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit=%d", res.ExitCode)
	}
	text := out.String()
	for _, want := range []string{
		`"id":1`, `"protocolVersion":"2024-11-05"`,
		`"id":2`, `"name":"echo"`,
		`"id":3`, `"text":"echo:hi"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("输出缺少 %s：\n%s", want, text)
		}
	}
}

// BenchmarkRunMCPEcho 记录 MCP echo 模块一次完整启动/往返的基线。
// 这是开发机基线，不是 Win7 真机数字。
func BenchmarkRunMCPEcho(b *testing.B) {
	wasm, err := os.ReadFile(filepath.Join("testdata", "mcp-echo", "mcp-echo.wasm"))
	if err != nil {
		b.Fatal(err)
	}
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`,
	}, "\n") + "\n"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Run(context.Background(), wasm, Options{
			Stdin: strings.NewReader(input), Stdout: io.Discard, Timeout: 10 * time.Second,
		}); err != nil {
			b.Fatal(err)
		}
	}
}
