package plugin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// RuntimeTimeout 是单次运行时检测的超时（SPEC-010 AC-5）。
const RuntimeTimeout = 5 * time.Second

// RuntimeStatus 是一项运行时检测结果。
type RuntimeStatus struct {
	Command  string `json:"command"`
	Required string `json:"required_version,omitempty"`
	Found    bool   `json:"found"`
	Version  string `json:"version,omitempty"`
	OK       bool   `json:"ok"`
	Reason   string `json:"reason,omitempty"`
}

var toolVersionRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// RuntimeChecker 检测插件所需外部运行时。
// 检测只读：不改环境变量、不写 PATH、不下载任何文件（AC-8）。
type RuntimeChecker struct {
	// Dir 是插件版本目录；相对 command 必须落在该目录内（AC-6）。
	Dir string
	// Timeout 默认 RuntimeTimeout。
	Timeout time.Duration
	// Lookup / Output 可在测试中替换；生产默认走 exec。
	Lookup func(string) (string, error)
	Output func(ctx context.Context, path string, args []string) ([]byte, error)

	cache map[string]RuntimeStatus
}

// NewRuntimeChecker 返回绑定到某个插件目录的检测器。
func NewRuntimeChecker(dir string) *RuntimeChecker {
	return &RuntimeChecker{Dir: dir, cache: map[string]RuntimeStatus{}}
}

// CheckRuntime 用默认检测器检测一组运行时要求。
func CheckRuntime(dir string, reqs []RuntimeRequirement) ([]RuntimeStatus, error) {
	return NewRuntimeChecker(dir).Check(reqs)
}

// Check 检测全部要求；结果按输入顺序返回，并在本次流程内缓存（AC-7）。
func (c *RuntimeChecker) Check(reqs []RuntimeRequirement) ([]RuntimeStatus, error) {
	if len(reqs) == 0 {
		return nil, nil // AC-1
	}
	if c.cache == nil {
		c.cache = map[string]RuntimeStatus{}
	}
	out := make([]RuntimeStatus, 0, len(reqs))
	var problems []string
	for _, req := range reqs {
		st := c.checkOne(req)
		out = append(out, st)
		if !st.OK {
			problems = append(problems, st.Reason)
		}
	}
	if len(problems) > 0 {
		return out, &Error{Stage: StageRuntime, Op: "runtime", Err: fmt.Errorf("%s", strings.Join(problems, "；"))}
	}
	return out, nil
}

func (c *RuntimeChecker) checkOne(req RuntimeRequirement) RuntimeStatus {
	cmd := strings.TrimSpace(req.Command)
	minV := strings.TrimSpace(req.MinVersion)
	key := cmd + "@" + minV
	if st, ok := c.cache[key]; ok {
		return st
	}
	st := RuntimeStatus{Command: cmd, Required: minV}
	defer func() { c.cache[key] = st }()

	path, err := c.resolve(cmd)
	if err != nil {
		st.Reason = err.Error()
		return st
	}
	st.Found = true

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = RuntimeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	output, err := c.output(ctx, path, []string{"--version"})
	if ctx.Err() == context.DeadlineExceeded {
		st.Reason = fmt.Sprintf("检测运行时 %s 超时（>%s）", cmd, timeout)
		return st
	}
	if err != nil && len(bytes.TrimSpace(output)) == 0 {
		st.Reason = fmt.Sprintf("运行时 %s 无法执行 --version：%v", cmd, err)
		return st
	}
	version := parseToolVersion(string(output))
	if version == "" {
		st.Reason = fmt.Sprintf("无法解析运行时 %s 的版本（输出：%s）", cmd, TailString(strings.TrimSpace(string(output)), 120))
		return st
	}
	st.Version = version
	if minV == "" {
		st.OK = true
		return st
	}
	got, err1 := parseSemver(version)
	want, err2 := parseSemver(minV)
	if err1 != nil || err2 != nil {
		st.Reason = fmt.Sprintf("运行时 %s 版本无法比较：当前 %s，要求 %s", cmd, version, minV)
		return st
	}
	if compareSemver(got, want) < 0 {
		st.Reason = fmt.Sprintf("运行时 %s 版本 %s 低于要求 %s", cmd, version, minV)
		return st
	}
	st.OK = true
	return st
}

func (c *RuntimeChecker) resolve(cmd string) (string, error) {
	if cmd == "" {
		return "", fmt.Errorf("运行时 command 不能为空")
	}
	lookup := c.Lookup
	if lookup == nil {
		lookup = exec.LookPath
	}
	if filepath.IsAbs(cmd) {
		// 未决问题 Q：首版只允许 PATH 命令或插件内相对路径。
		return "", fmt.Errorf("运行时 %s 不支持绝对路径", cmd)
	}
	if strings.ContainsAny(cmd, `/\`) {
		if strings.TrimSpace(c.Dir) == "" {
			return "", fmt.Errorf("运行时 %s 是相对路径，但缺少插件目录", cmd)
		}
		base, err := filepath.Abs(c.Dir)
		if err != nil {
			return "", fmt.Errorf("运行时 %s 路径无效：%w", cmd, err)
		}
		if err := ensureInside(base, cmd); err != nil {
			return "", fmt.Errorf("运行时 %s 逃逸插件目录", cmd)
		}
		p := filepath.Join(base, filepath.FromSlash(cmd))
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			return "", fmt.Errorf("缺少运行时 %s（插件内文件不存在）", cmd)
		}
		return p, nil
	}
	p, err := lookup(cmd)
	if err != nil || strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("缺少运行时 %s（PATH 中未找到）", cmd)
	}
	return p, nil
}

func (c *RuntimeChecker) output(ctx context.Context, path string, args []string) ([]byte, error) {
	if c.Output != nil {
		return c.Output(ctx, path, args)
	}
	return runVersionCommand(ctx, path, args)
}

// runVersionCommand 执行 --version，stdout 与 stderr 合并解析。
// Windows 的 .cmd/.bat 不能直接 CreateProcess，必须经 cmd.exe；参数仍逐个传递。
func runVersionCommand(ctx context.Context, path string, args []string) ([]byte, error) {
	var cmd *exec.Cmd
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		full := append([]string{"/c", path}, args...)
		cmd = exec.CommandContext(ctx, comspec, full...)
	} else {
		cmd = exec.CommandContext(ctx, path, args...)
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.Bytes(), err
}

// parseToolVersion 取输出中第一个 x.y[.z]（AC-4）。
func parseToolVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := toolVersionRe.FindString(line); m != "" {
			return m
		}
	}
	return ""
}
