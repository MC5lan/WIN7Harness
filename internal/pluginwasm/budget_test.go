package pluginwasm

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// callLoopWasm 构造 _start 连续调用同一个内部函数 n 次的模块，用于函数预算回归。
func callLoopWasm(n int) []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	b = append(b, section(1, vec([]byte{0x60, 0, 0}))...)   // type () -> ()
	b = append(b, section(3, vec([]byte{0}, []byte{0}))...) // func 0 = _start, func 1 = helper
	b = append(b, section(7, vec(append(wasmName("_start"), 0, 0)))...)
	body0 := []byte{0} // no locals
	for i := 0; i < n; i++ {
		body0 = append(body0, 0x10, 0x01) // call 1
	}
	body0 = append(body0, 0x0b)
	body1 := []byte{0, 0x0b}
	code := vec(
		append(uleb(uint32(len(body0))), body0...),
		append(uleb(uint32(len(body1))), body1...),
	)
	b = append(b, section(10, code)...)
	return b
}

func TestFunctionCallBudget(t *testing.T) {
	wasm := callLoopWasm(100)
	if _, err := Run(context.Background(), wasm, Options{}); err != nil {
		t.Fatalf("disabled budget: %v", err)
	}
	if _, err := Run(context.Background(), wasm, Options{MaxFunctionCalls: 200}); err != nil {
		t.Fatalf("within budget: %v", err)
	}
	_, err := Run(context.Background(), wasm, Options{MaxFunctionCalls: 10, Timeout: 5 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "函数调用预算") {
		t.Fatalf("exceeded budget err=%v", err)
	}
}

func BenchmarkRunMCPEchoWithFunctionBudget(b *testing.B) {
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
			MaxFunctionCalls: DefaultMaxFunctionCalls,
		}); err != nil {
			b.Fatal(err)
		}
	}
}
