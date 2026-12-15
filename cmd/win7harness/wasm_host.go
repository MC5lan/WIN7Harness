package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"win7harness/internal/pluginwasm"
)

// runWasmHost 在 WASI 沙箱里运行一个插件模块，stdin/stdout 直接对接 MCP。
func runWasmHost(args []string) int {
	fs := flag.NewFlagSet("wasm-host", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	timeout := fs.Duration("timeout", 10*time.Minute, "单次运行超时")
	memoryPages := fs.Uint("memory-pages", 4096, "线性内存上限（64 KiB/页）")
	workDir := fs.String("workdir", "", "文件能力工作区根")
	allowRead := fs.Bool("allow-read", false, "允许 harness.read_file")
	allowWrite := fs.Bool("allow-write", false, "允许 harness.write_file")
	allowHTTP := fs.Bool("allow-http", false, "允许 harness.http_get")
	httpHosts := fs.String("http-hosts", "", "逗号分隔的 HTTP 域名白名单")
	maxHostCalls := fs.Uint64("max-host-calls", pluginwasm.DefaultMaxHostCalls, "能力宿主函数调用预算")
	maxWriteMB := fs.Uint64("max-write-mb", pluginwasm.DefaultMaxWriteBytes>>20, "单次运行累计写入上限（MiB）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "用法：--wasm-host [--timeout 10m] [--memory-pages 4096] [--max-host-calls 10000] [--max-write-mb 64] <module.wasm>")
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
		WorkDir:          *workDir,
		AllowRead:        *allowRead,
		AllowWrite:       *allowWrite,
		AllowHTTP:        *allowHTTP,
		HTTPHosts:        splitComma(*httpHosts),
		MaxHostCalls:     *maxHostCalls,
		MaxWriteBytes:    *maxWriteMB << 20,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "WASM 运行失败：", err)
		return 1
	}
	return int(res.ExitCode)
}

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
