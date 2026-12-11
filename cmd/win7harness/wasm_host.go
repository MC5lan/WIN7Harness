package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"win7harness/internal/pluginwasm"
)

// runWasmHost 在 WASI 沙箱里运行一个插件模块，stdin/stdout 直接对接 MCP。
func runWasmHost(args []string) int {
	fs := flag.NewFlagSet("wasm-host", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	timeout := fs.Duration("timeout", 10*time.Minute, "单次运行超时")
	memoryPages := fs.Uint("memory-pages", 4096, "线性内存上限（64 KiB/页）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "用法：--wasm-host [--timeout 10m] [--memory-pages 4096] <module.wasm>")
		return 2
	}
	wasm, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取 WASM 失败：", err)
		return 1
	}
	res, err := pluginwasm.Run(context.Background(), wasm, pluginwasm.Options{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Timeout:          *timeout,
		MemoryLimitPages: uint32(*memoryPages),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "WASM 运行失败：", err)
		return 1
	}
	return int(res.ExitCode)
}
