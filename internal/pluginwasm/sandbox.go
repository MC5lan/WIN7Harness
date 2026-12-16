// Package pluginwasm runs WASM plugin modules in a capability-limited sandbox.
//
// The first version deliberately exposes no host functions: modules get
// stdin/stdout/stderr and WASI preview1 without a filesystem, environment or
// network. Capabilities will be added as explicit host functions, never by
// handing the module the OS.
package pluginwasm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"win7harness/internal/core"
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
	// WorkDir 是文件能力的工作区根；为空时 read_file/write_file 一律拒绝。
	WorkDir string
	// AllowRead / AllowWrite 显式开放 harness.read_file / harness.write_file。
	AllowRead  bool
	AllowWrite bool
	// AllowHTTP 开放 harness.http_get；HTTPHosts 是必需的域名白名单。
	AllowHTTP bool
	HTTPHosts []string
	// Settings 是插件清单声明过的设置键值；harness.config 只能读取这里的键。
	Settings map[string]string
	// MaxHostCalls 限制一次运行中能力宿主函数（read_file/write_file/http_get）
	// 的总调用次数；0 使用 DefaultMaxHostCalls。harness.log 不计入，
	// 否则预算耗尽后连错误信息都看不到。
	MaxHostCalls uint64
	// MaxWriteBytes 限制一次运行中 write_file 累计写入的字节数；
	// 0 使用 DefaultMaxWriteBytes。
	MaxWriteBytes uint64
	// BackupDir 非空时，write_file 覆盖已有文件前先把原内容备份到该目录
	// （每进程一个运行目录，含 manifest.txt 记录原路径）。
	BackupDir string
	// MaxBackupBytes 是单次运行备份总量上限；0 使用 DefaultMaxBackupBytes。
	MaxBackupBytes uint64
}

// DefaultMaxHostCalls 是能力宿主函数的默认调用预算。
// 它只限制宿主能力调用，不限制模块自身指令数；纯计算死循环仍由 Timeout 终止
// （wazero v1.6 没有指令级 fuel API）。
const DefaultMaxHostCalls uint64 = 10000

// DefaultMaxWriteBytes 是单次运行累计写入上限（64 MiB），
// 防止插件用很多次小写入把工作区塞满。
const DefaultMaxWriteBytes uint64 = 64 << 20

// DefaultMaxBackupBytes 是单次运行写前备份的总量上限（64 MiB）。
const DefaultMaxBackupBytes uint64 = 64 << 20

// hostBudget 是单次运行的宿主能力调用与写入字节计数器。
type hostBudget struct {
	limit       uint64
	used        uint64
	writeLimit  uint64
	written     uint64
	backupLimit uint64
	backedUp    uint64
}

// take 在预算内返回 true；超出后所有能力调用统一返回 -6。
func (h *hostBudget) take() bool {
	if h == nil {
		return true
	}
	if h.used >= h.limit {
		return false
	}
	h.used++
	return true
}

// takeWrite 在累计写入未超限时记账并返回 true；超出返回 -7。
func (h *hostBudget) takeWrite(n int) bool {
	if h == nil {
		return true
	}
	if n < 0 || h.written+uint64(n) > h.writeLimit {
		return false
	}
	h.written += uint64(n)
	return true
}

// takeBackup 在备份总量未超限时记账并返回 true；超出返回 -8。
func (h *hostBudget) takeBackup(n int64) bool {
	if h == nil {
		return true
	}
	if n < 0 || h.backedUp+uint64(n) > h.backupLimit {
		return false
	}
	h.backedUp += uint64(n)
	return true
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

	// 显式能力宿主函数。没有开启的能力返回负错误码，而不是让模块拿到 OS 权限。
	budgetLimit := opts.MaxHostCalls
	if budgetLimit == 0 {
		budgetLimit = DefaultMaxHostCalls
	}
	writeLimit := opts.MaxWriteBytes
	if writeLimit == 0 {
		writeLimit = DefaultMaxWriteBytes
	}
	backupLimit := opts.MaxBackupBytes
	if backupLimit == 0 {
		backupLimit = DefaultMaxBackupBytes
	}
	budget := &hostBudget{limit: budgetLimit, writeLimit: writeLimit, backupLimit: backupLimit}
	harness := r.NewHostModuleBuilder("harness")
	harness.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, m api.Module, stack []uint64) {
		level := api.DecodeU32(stack[0])
		ptr, n := api.DecodeU32(stack[1]), api.DecodeU32(stack[2])
		msg, ok := readGuestString(m, ptr, n)
		if !ok {
			fmt.Fprintln(stderr, "[wasm] 非法字符串指针")
			return
		}
		fmt.Fprintf(stderr, "[wasm:%d] %s\n", level, msg)
	}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, nil).Export("log")
	harness.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, m api.Module, stack []uint64) {
		pathPtr, pathLen := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
		outPtr, outCap := api.DecodeU32(stack[2]), api.DecodeU32(stack[3])
		stack[0] = api.EncodeI32(readFileCapability(m, opts, budget, pathPtr, pathLen, outPtr, outCap))
	}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).Export("read_file")
	harness.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, m api.Module, stack []uint64) {
		pathPtr, pathLen := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
		dataPtr, dataLen := api.DecodeU32(stack[2]), api.DecodeU32(stack[3])
		stack[0] = api.EncodeI32(writeFileCapability(m, opts, budget, pathPtr, pathLen, dataPtr, dataLen))
	}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).Export("write_file")
	harness.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(c context.Context, m api.Module, stack []uint64) {
		urlPtr, urlLen := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
		outPtr, outCap := api.DecodeU32(stack[2]), api.DecodeU32(stack[3])
		stack[0] = api.EncodeI32(httpGetCapability(c, m, opts, budget, urlPtr, urlLen, outPtr, outCap))
	}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).Export("http_get")
	harness.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, m api.Module, stack []uint64) {
		keyPtr, keyLen := api.DecodeU32(stack[0]), api.DecodeU32(stack[1])
		outPtr, outCap := api.DecodeU32(stack[2]), api.DecodeU32(stack[3])
		stack[0] = api.EncodeI32(configCapability(m, opts, budget, keyPtr, keyLen, outPtr, outCap))
	}), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).Export("config")
	if _, err := harness.Instantiate(ctx); err != nil {
		return nil, fmt.Errorf("初始化能力宿主失败：%w", err)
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

func readFileCapability(m api.Module, opts Options, budget *hostBudget, pathPtr, pathLen, outPtr, outCap uint32) int32 {
	if !opts.AllowRead {
		return -1
	}
	if !budget.take() {
		return -6
	}
	path, ok := readGuestString(m, pathPtr, pathLen)
	if !ok {
		return -2
	}
	p, err := sandboxPath(opts.WorkDir, path)
	if err != nil {
		return -3
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return -4
	}
	if uint32(len(data)) > outCap || !m.Memory().Write(outPtr, data) {
		return -5
	}
	return int32(len(data))
}

// configCapability 读取插件声明过的设置项。
// 返回 -1 表示未配置/未知键（不区分，避免泄露其他插件的键）。
func configCapability(m api.Module, opts Options, budget *hostBudget, keyPtr, keyLen, outPtr, outCap uint32) int32 {
	if len(opts.Settings) == 0 {
		return -1
	}
	if !budget.take() {
		return -6
	}
	key, ok := readGuestString(m, keyPtr, keyLen)
	if !ok {
		return -2
	}
	val, ok := opts.Settings[key]
	if !ok {
		return -1
	}
	data := []byte(val)
	if uint32(len(data)) > outCap || !m.Memory().Write(outPtr, data) {
		return -5
	}
	return int32(len(data))
}

func writeFileCapability(m api.Module, opts Options, budget *hostBudget, pathPtr, pathLen, dataPtr, dataLen uint32) int32 {
	if !opts.AllowWrite {
		return -1
	}
	if !budget.take() {
		return -6
	}
	path, ok := readGuestString(m, pathPtr, pathLen)
	if !ok {
		return -2
	}
	data, ok := m.Memory().Read(dataPtr, dataLen)
	if !ok {
		return -2
	}
	p, err := sandboxPath(opts.WorkDir, path)
	if err != nil {
		return -3
	}
	if strings.TrimSpace(opts.BackupDir) != "" {
		if err := backupBeforeWrite(opts.BackupDir, p, budget); err != nil {
			fmt.Fprintf(os.Stderr, "[wasm] 写前备份失败，已拒绝写入：%v\n", err)
			return -8
		}
	}
	if !budget.takeWrite(len(data)) {
		return -7
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return -4
	}
	if err := core.WriteFileAtomic(p, data, 0o644); err != nil {
		return -4
	}
	return 0
}

// backupBeforeWrite 在覆盖已有文件前把原内容复制到 dir，并追加 manifest.txt。
// 同一文件在一次运行中多次写入时只保留最早的原始版本。
func backupBeforeWrite(dir, path string, budget *hostBudget) error {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 新文件没有可备份的旧内容
		}
		return err
	}
	if st.IsDir() {
		return fmt.Errorf("目标是目录：%s", path)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	name := hex.EncodeToString(sum[:4]) + "-" + filepath.Base(path)
	dst := filepath.Join(dir, name)
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if !budget.takeBackup(st.Size()) {
		return fmt.Errorf("备份总量超过上限（%s）", core.HumanSize(int64(budget.backupLimit)))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "manifest.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s\t%s\t%d\t%s\n", time.Now().Format(time.RFC3339), path, len(data), name)
	return err
}

func httpGetCapability(ctx context.Context, m api.Module, opts Options, budget *hostBudget, urlPtr, urlLen, outPtr, outCap uint32) int32 {
	if !opts.AllowHTTP {
		return -1
	}
	if !budget.take() {
		return -6
	}
	raw, ok := readGuestString(m, urlPtr, urlLen)
	if !ok {
		return -2
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return -2
	}
	if !hostAllowed(u.Hostname(), opts.HTTPHosts) {
		return -2
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return -2
	}
	resp, err := core.NetworkHTTPClient(10 * time.Second).Do(req)
	if err != nil {
		return -3
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return -4
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(outCap)+1))
	if err != nil {
		return -5
	}
	if uint32(len(data)) > outCap || !m.Memory().Write(outPtr, data) {
		return -5
	}
	return int32(len(data))
}

// hostAllowed 支持精确主机和 *.example.com 通配；空列表一律拒绝。
func hostAllowed(host string, patterns []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if p == host {
			return true
		}
		if strings.HasPrefix(p, "*.") && strings.HasSuffix(host, p[1:]) {
			return true
		}
	}
	return false
}

func readGuestString(m api.Module, ptr, n uint32) (string, bool) {
	if n == 0 {
		return "", true
	}
	if m == nil || m.Memory() == nil {
		return "", false
	}
	buf, ok := m.Memory().Read(ptr, n)
	if !ok {
		return "", false
	}
	return string(buf), true
}

// sandboxPath 把相对路径限制在 root 内，并解析已存在的符号链接/junction。
func sandboxPath(root, rel string) (string, error) {
	root = strings.TrimSpace(root)
	rel = strings.TrimSpace(rel)
	if root == "" {
		return "", fmt.Errorf("未配置工作区")
	}
	if rel == "" || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("必须是工作区内的相对路径")
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径越界")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(rootAbs, clean)
	if !pathWithin(rootAbs, target) {
		return "", fmt.Errorf("路径越界")
	}
	rootResolved := rootAbs
	if rr, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootResolved = rr
	}
	// 找到最近的存在祖先再解析，覆盖“目标不存在但其父目录是 junction”的情况。
	for p := target; ; p = filepath.Dir(p) {
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			if !pathWithin(rootResolved, rp) {
				return "", fmt.Errorf("路径经链接越界")
			}
			return target, nil
		}
		if parent := filepath.Dir(p); parent == p {
			return "", fmt.Errorf("无法解析路径")
		}
	}
}

func pathWithin(root, p string) bool {
	rel, err := filepath.Rel(strings.ToLower(root), strings.ToLower(p))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func cutEnv(kv string) (string, string, bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", "", false
}
