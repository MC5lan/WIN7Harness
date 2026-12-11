// Package pluginwasm runs WASM plugin modules in a capability-limited sandbox.
//
// The first version deliberately exposes no host functions: modules get
// stdin/stdout/stderr and WASI preview1 without a filesystem, environment or
// network. Capabilities will be added as explicit host functions, never by
// handing the module the OS.
package pluginwasm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

// Options controls one sandbox run.
type Options struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Args   []string
	Env    []string // KEY=VALUE；为空时不暴露任何环境变量
	// MemoryLimitPages 是模块线性内存上限（64 KiB/页）；0 用 wazero 默认值。
	MemoryLimitPages uint32
	// Timeout 为 0 时不额外限时，仍受 ctx 取消控制。
	Timeout time.Duration
}

// Result 是一次沙箱执行的退出结果。
type Result struct {
	ExitCode uint32
}

// Run 实例化并执行一个 WASI command 模块（入口 `_start`）。
// 不配置文件系统、参数环境或 socket；模块只能通过 Options 显式给出的能力工作。
func Run(ctx context.Context, wasm []byte, opts Options) (*Result, error) {
	if len(wasm) == 0 {
		return nil, fmt.Errorf("wasm 模块为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	rc := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	if opts.MemoryLimitPages > 0 {
		rc = rc.WithMemoryLimitPages(opts.MemoryLimitPages)
	}
	r := wazero.NewRuntimeWithConfig(ctx, rc)
	defer r.Close(context.Background())

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		return nil, fmt.Errorf("初始化 WASI 失败：%w", err)
	}

	stdin := opts.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	mc := wazero.NewModuleConfig().
		WithStdin(stdin).
		WithStdout(stdout).
		WithStderr(stderr).
		WithArgs(opts.Args...)
	for _, kv := range opts.Env {
		k, v, ok := cutEnv(kv)
		if ok {
			mc = mc.WithEnv(k, v)
		}
	}

	_, err := r.InstantiateWithConfig(ctx, wasm, mc)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		var exitErr *sys.ExitError
		if errors.As(err, &exitErr) {
			return &Result{ExitCode: exitErr.ExitCode()}, nil
		}
		return nil, err
	}
	// WithCloseOnContextDone 关闭模块时可能返回 nil；显式把取消/超时暴露给调用方。
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	return &Result{}, nil
}

func cutEnv(kv string) (string, string, bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", "", false
}
