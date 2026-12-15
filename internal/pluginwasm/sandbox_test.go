package pluginwasm

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func uleb(n uint32) []byte {
	var out []byte
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}

func section(id byte, content []byte) []byte {
	out := []byte{id}
	out = append(out, uleb(uint32(len(content)))...)
	return append(out, content...)
}

func vec(items ...[]byte) []byte {
	out := uleb(uint32(len(items)))
	for _, item := range items {
		out = append(out, item...)
	}
	return out
}

func wasmName(s string) []byte {
	return append(uleb(uint32(len(s))), []byte(s)...)
}

// helloWasm 是一个 WASI command：向 fd 1 写 "hello\n"。
func helloWasm() []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	types := vec(
		[]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f}, // fd_write
		[]byte{0x60, 0, 0}, // _start
	)
	b = append(b, section(1, types)...)
	importEntry := append(wasmName("wasi_snapshot_preview1"), wasmName("fd_write")...)
	importEntry = append(importEntry, 0, 0) // func, type 0
	b = append(b, section(2, vec(importEntry))...)
	b = append(b, section(3, vec([]byte{1}))...)    // one function, type 1
	b = append(b, section(5, vec([]byte{0, 1}))...) // memory, min 1 page
	exports := vec(
		append(wasmName("memory"), 2, 0),
		append(wasmName("_start"), 0, 1),
	)
	b = append(b, section(7, exports)...)

	body := []byte{0}                                             // no locals
	body = append(body, 0x41, 0x00, 0x41, 0x08, 0x36, 0x02, 0x00) // iov[0].base=8
	body = append(body, 0x41, 0x04, 0x41, 0x06, 0x36, 0x02, 0x00) // iov[0].len=6
	body = append(body, 0x41, 0x01, 0x41, 0x00, 0x41, 0x01, 0x41, 0x14, 0x10, 0x00, 0x1a, 0x0b)
	code := vec(append(uleb(uint32(len(body))), body...))
	b = append(b, section(10, code)...)

	data := []byte{0x00, 0x41, 0x08, 0x0b, 0x06}
	data = append(data, []byte("hello\n")...)
	b = append(b, section(11, vec(data))...)
	return b
}

// loopWasm 是一个永不返回的 _start，用于验证超时终止。
func loopWasm() []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	b = append(b, section(1, vec([]byte{0x60, 0, 0}))...)
	b = append(b, section(3, vec([]byte{0}))...)
	b = append(b, section(7, vec(append(wasmName("_start"), 0, 0)))...)
	body := []byte{0, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b}
	b = append(b, section(10, vec(append(uleb(uint32(len(body))), body...)))...)
	return b
}

func TestRunWASIHello(t *testing.T) {
	var out, errOut bytes.Buffer
	res, err := Run(context.Background(), helloWasm(), Options{Stdout: &out, Stderr: &errOut})
	if err != nil {
		t.Fatalf("Run: %v stderr=%q", err, errOut.String())
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit=%d", res.ExitCode)
	}
	if got := out.String(); got != "hello\n" {
		t.Fatalf("stdout=%q", got)
	}
}

func TestRunTimeoutStopsLoop(t *testing.T) {
	start := time.Now()
	_, err := Run(context.Background(), loopWasm(), Options{Timeout: 150 * time.Millisecond})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("timeout took too long: %s", elapsed)
	}
}

// importWasm 导入一个宿主未提供的函数，用来验证未知导入被拒绝。
func importWasm(module, name string) []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	b = append(b, section(1, vec([]byte{0x60, 0, 0}))...)
	imp := append(wasmName(module), wasmName(name)...)
	imp = append(imp, 0, 0) // func, type 0
	b = append(b, section(2, vec(imp))...)
	b = append(b, section(3, vec([]byte{0}))...)
	b = append(b, section(7, vec(append(wasmName("_start"), 0, 1)))...)
	body := []byte{0, 0x0b}
	b = append(b, section(10, vec(append(uleb(uint32(len(body))), body...)))...)
	return b
}

// memoryWasm 声明至少 minPages 页线性内存。
func memoryWasm(minPages uint32) []byte {
	var b []byte
	b = append(b, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	b = append(b, section(1, vec([]byte{0x60, 0, 0}))...)
	b = append(b, section(3, vec([]byte{0}))...)
	mem := append([]byte{0}, uleb(minPages)...)
	b = append(b, section(5, vec(mem))...)
	b = append(b, section(7, vec(append(wasmName("_start"), 0, 0)))...)
	body := []byte{0, 0x0b}
	b = append(b, section(10, vec(append(uleb(uint32(len(body))), body...)))...)
	return b
}

func TestRunRejectsDisallowedImport(t *testing.T) {
	if _, err := Run(context.Background(), importWasm("env", "evil"), Options{Timeout: time.Second}); err == nil {
		t.Fatal("未提供的导入应被拒绝")
	}
}

func TestRunEnforcesMemoryLimit(t *testing.T) {
	wasm := memoryWasm(2)
	if _, err := Run(context.Background(), wasm, Options{MemoryLimitPages: 1, Timeout: time.Second}); err == nil {
		t.Fatal("超过内存上限应被拒绝")
	}
	if _, err := Run(context.Background(), wasm, Options{MemoryLimitPages: 2, Timeout: time.Second}); err != nil {
		t.Fatalf("等于上限应允许：%v", err)
	}
}

func TestRunRejectsMalformedModule(t *testing.T) {
	if _, err := Run(context.Background(), []byte{0, 1, 2, 3}, Options{}); err == nil {
		t.Fatal("损坏的模块应返回错误而不是 panic")
	}
}
