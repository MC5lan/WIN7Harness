// Command cdp_probe 探测 Chromium/WebView2 的 CDP 能力，产出能力矩阵（SPEC-016）。
//
// 用法：
//
//	go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs
//	go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html
//	go run ./cmd/cdp_probe -engine webview2 -base http://127.0.0.1:9223 -out docs
//
// 输出 docs/cdp-capability-matrix.{json,md}（engine=webview2 时加 -webview2 后缀）。
// 矩阵是手工/按需运行的诊断工具，不进入自动化回归：
// 连接失败、context 创建失败都会写进矩阵，退出码仍为 0（文件已生成）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	engineChromium109 = "chromium109"
	engineWebView2    = "webview2"

	modeVersion = "version"
	modeContext = "context"
	modeFrames  = "frames"
	modeM4      = "m4"
	modeAll     = "all"
)

type options struct {
	base    string
	out     string
	probe   string
	url     string
	engine  string
	timeout time.Duration
}

func main() {
	fs := flag.NewFlagSet("cdp_probe", flag.ExitOnError)
	base := fs.String("base", "http://127.0.0.1:9222", "CDP 调试地址（仅本机回环）")
	out := fs.String("out", "docs", "矩阵输出目录")
	probe := fs.String("probe", modeVersion, "探测模式：version|context|frames|m4|all")
	target := fs.String("url", "", "frames/m4 探测的页面地址（fixture 站，如 http://127.0.0.1:18080/api.html）")
	engine := fs.String("engine", engineChromium109, "引擎标识：chromium109|webview2")
	timeout := fs.Duration("timeout", 90*time.Second, "整体超时")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	opt := options{base: *base, out: *out, probe: *probe, url: *target, engine: *engine, timeout: *timeout}

	code, err := run(opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cdp_probe:", err)
	}
	os.Exit(code)
}

func run(opt options) (int, error) {
	switch opt.probe {
	case modeVersion, modeContext, modeFrames, modeM4, modeAll:
	default:
		return 2, fmt.Errorf("-probe 只能是 version|context|frames|m4|all，收到 %q", opt.probe)
	}
	switch opt.engine {
	case engineChromium109, engineWebView2:
	default:
		return 2, fmt.Errorf("-engine 只能是 chromium109|webview2，收到 %q", opt.engine)
	}
	if (opt.probe == modeFrames || opt.probe == modeM4) && strings.TrimSpace(opt.url) == "" {
		return 2, fmt.Errorf("-probe=%s 需要 -url <fixture 页面>", opt.probe)
	}
	if strings.TrimSpace(opt.out) == "" {
		return 2, fmt.Errorf("-out 不能为空")
	}

	ctx, cancel := context.WithTimeout(context.Background(), opt.timeout)
	defer cancel()

	m := newMatrix(opt.engine, opt.base, opt.probe, opt.url)
	m.ProbeCommand = probeCommand(opt)
	code := runProbes(ctx, opt, m)
	jsonPath, mdPath, err := writeMatrix(opt.out, opt.engine, m)
	if err != nil {
		return 1, fmt.Errorf("写矩阵失败: %w", err)
	}
	fmt.Printf("engine=%s version=%s reachable=%t probes=%d/%d\n", m.Engine, m.Version, m.Reachable, m.Summary.ProbesOK, m.Summary.ProbesOK+m.Summary.ProbesFailed)
	fmt.Printf("已写入 %s\n已写入 %s\n", jsonPath, mdPath)
	return code, nil
}

// probeCommand 还原生成本次矩阵的完整命令，写入矩阵头部（SPEC-049 AC-1）。
func probeCommand(opt options) string {
	var b strings.Builder
	fmt.Fprintf(&b, "go run ./cmd/cdp_probe -base=%s -out=%s -probe=%s", opt.base, opt.out, opt.probe)
	if opt.engine == engineWebView2 {
		b.WriteString(" -engine=webview2")
	}
	if strings.TrimSpace(opt.url) != "" {
		b.WriteString(" -url=" + opt.url)
	}
	return b.String()
}
