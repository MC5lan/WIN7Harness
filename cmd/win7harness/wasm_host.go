package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/core"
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
	backupRoot := fs.String("backup-dir", filepath.Join(core.LocalDataDir(), "wasm-write-backups"), "写前备份根目录；传空字符串禁用")
	configPath := fs.String("config", "", "插件设置 JSON；只包含清单声明过的键")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "用法：--wasm-host [--timeout 10m] [--memory-pages 4096] [--max-host-calls 10000] [--max-write-mb 64] [--backup-dir <dir>] [--config <json>] <module.wasm>")
		return 2
	}
	settings := map[string]string{}
	if p := strings.TrimSpace(*configPath); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "读取插件设置失败：", err)
			return 1
		}
		if err := json.Unmarshal(data, &settings); err != nil {
			fmt.Fprintln(os.Stderr, "解析插件设置失败：", err)
			return 1
		}
	}
	backupDir := ""
	if root := strings.TrimSpace(*backupRoot); root != "" {
		pruneWASMBackups(root, 7*24*time.Hour)
		backupDir = filepath.Join(root, time.Now().Format("20060102-150405")+"-"+strconv.Itoa(os.Getpid()))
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
		Settings:         settings,
		MaxHostCalls:     *maxHostCalls,
		MaxWriteBytes:    *maxWriteMB << 20,
		BackupDir:        backupDir,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "WASM 运行失败：", err)
		return 1
	}
	return int(res.ExitCode)
}

// pruneWASMBackups 清理超过保留期的写前备份运行目录。
func pruneWASMBackups(root string, maxAge time.Duration) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, e.Name()))
	}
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
