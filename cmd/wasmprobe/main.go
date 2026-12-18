// Command wasmprobe runs a WASM module through internal/pluginwasm for
// validation on a target machine (including Win7). It is a test helper, not
// part of the normal user flow.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"win7harness/internal/pluginwasm"
)

func main() {
	wasmPath := flag.String("wasm", "", "WASM module path")
	stdinPath := flag.String("stdin", "", "optional stdin file")
	workDir := flag.String("workdir", "", "capability workspace root")
	allowRead := flag.Bool("allow-read", false, "allow harness.read_file")
	allowWrite := flag.Bool("allow-write", false, "allow harness.write_file")
	allowHTTP := flag.Bool("allow-http", false, "allow harness.http_get")
	httpHosts := flag.String("http-hosts", "", "comma-separated HTTP host allowlist")
	timeout := flag.Duration("timeout", 30*time.Second, "run timeout")
	memPages := flag.Uint("memory-pages", 4096, "memory limit pages")
	maxHostCalls := flag.Uint64("max-host-calls", pluginwasm.DefaultMaxHostCalls, "host capability call budget")
	maxWasmCalls := flag.Uint64("max-wasm-calls", pluginwasm.DefaultMaxFunctionCalls, "WASM function call budget (0 disables listener)")
	flag.Parse()
	if *wasmPath == "" {
		fmt.Fprintln(os.Stderr, "missing -wasm")
		os.Exit(2)
	}
	wasm, err := os.ReadFile(*wasmPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var stdin io.Reader = os.Stdin
	if *stdinPath != "" {
		f, err := os.Open(*stdinPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		stdin = f
	}
	res, err := pluginwasm.Run(context.Background(), wasm, pluginwasm.Options{
		Stdin: stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Args: flag.Args(), WorkDir: *workDir,
		AllowRead: *allowRead, AllowWrite: *allowWrite,
		AllowHTTP: *allowHTTP, HTTPHosts: splitList(*httpHosts),
		Timeout: *timeout, MemoryLimitPages: uint32(*memPages),
		MaxHostCalls: *maxHostCalls, MaxFunctionCalls: *maxWasmCalls,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "WASM 运行失败：", err)
		os.Exit(1)
	}
	os.Exit(int(res.ExitCode))
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
