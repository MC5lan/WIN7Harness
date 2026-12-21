package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser"
	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/core"
	"win7harness/internal/runner"
)

// cliNewEngine 可在测试中替换为 fake engine，避免单测启动真实浏览器。
var cliNewEngine = func(ctx context.Context, cfg core.BrowserConfig) (pwcore.Engine, func(), error) {
	m := &browser.Manager{}
	eng, err := m.CoreEngine(ctx, cfg)
	if err != nil {
		m.CloseAll()
		return nil, nil, err
	}
	return eng, func() { m.CloseAll() }, nil
}

const cliUsage = `用法: browser-run <scenario.yaml|json>... [选项]

选项:
  --workers N              并行 worker 数（1..16，默认 1）
  --retries N              失败场景重试次数（0..10，默认 0）
  --timeout DURATION       场景超时（Go duration，如 30s，默认 60s）
  --step-timeout DURATION  步骤默认超时（默认 15s）
  --fail-fast              首个场景失败后不再开始新场景
  --tag TAG                仅运行含指定标签的场景（可重复，OR）
  --exclude-tag TAG        排除含指定标签的场景（可重复）
  --shard I/N              只运行分片 I（1..N，可重复）
  --var KEY=VALUE          覆盖场景变量（可重复）
  --report DIR             输出 report.html / junit.xml / report.json 与失败证据
  --engine NAME            浏览器引擎（默认读取配置）
  --mode NAME              readonly | interactive（默认读取配置）
  --allow-host HOST        追加允许访问的主机（可重复）
  --allow-path DIR         追加允许的本地路径（可重复）
  --artifact-dir DIR       覆盖失败产物目录
  --video                  失败时额外录制视频（需要 Chromium 109 录屏能力）
  --no-artifacts           禁用失败自动证据（screenshot/trace/HAR/video）
  --list                   仅列出场景（不启动浏览器）
  --validate               仅校验场景与参数（不启动浏览器）
  -h, --help               显示帮助

退出码: 0 全部通过；1 存在失败场景；2 参数/加载/配置/报告错误
`

type cliOptions struct {
	workers      int
	retries      int
	timeout      time.Duration
	stepTimeout  time.Duration
	failFast     bool
	tags         []string
	excludeTags  []string
	shardIndex   int
	shardTotal   int
	vars         map[string]string
	report       string
	engine       string
	mode         string
	allowHosts   []string
	allowPaths   []string
	artifactDir  string
	video        bool
	noArtifacts  bool
	list         bool
	validate     bool
	help         bool
	scenarioArgs []string
}

func parseCLIArgs(args []string) (cliOptions, error) {
	opt := cliOptions{workers: 1, vars: map[string]string{}}
	stopFlags := false
	nextValue := func(name, inline string, hasInline bool, i *int) (string, error) {
		if hasInline {
			return inline, nil
		}
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s 需要参数值", name)
		}
		*i++
		return args[*i], nil
	}
	parseBool := func(name, inline string, hasInline bool) (bool, error) {
		if !hasInline {
			return true, nil
		}
		v, err := strconv.ParseBool(strings.TrimSpace(inline))
		if err != nil {
			return false, fmt.Errorf("%s 布尔值无效：%q", name, inline)
		}
		return v, nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if stopFlags {
			opt.scenarioArgs = append(opt.scenarioArgs, a)
			continue
		}
		if a == "--" {
			stopFlags = true
			continue
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			opt.scenarioArgs = append(opt.scenarioArgs, a)
			continue
		}
		name := a
		inline := ""
		hasInline := false
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			name = a[:eq]
			inline = a[eq+1:]
			hasInline = true
		}
		switch name {
		case "-h", "--help":
			opt.help = true
		case "--workers", "--retries", "--timeout", "--step-timeout", "--tag", "--exclude-tag", "--shard", "--var", "--report", "--engine", "--mode", "--allow-host", "--allow-path", "--artifact-dir":
			val, err := nextValue(name, inline, hasInline, &i)
			if err != nil {
				return opt, err
			}
			switch name {
			case "--workers":
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || n < 1 || n > 16 {
					return opt, fmt.Errorf("--workers 必须是 1..16 的整数")
				}
				opt.workers = n
			case "--retries":
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil || n < 0 || n > 10 {
					return opt, fmt.Errorf("--retries 必须是 0..10 的整数")
				}
				opt.retries = n
			case "--timeout":
				d, err := time.ParseDuration(strings.TrimSpace(val))
				if err != nil || d <= 0 {
					return opt, fmt.Errorf("--timeout 必须是正的时间长度（如 30s）")
				}
				opt.timeout = d
			case "--step-timeout":
				d, err := time.ParseDuration(strings.TrimSpace(val))
				if err != nil || d <= 0 {
					return opt, fmt.Errorf("--step-timeout 必须是正的时间长度（如 10s）")
				}
				opt.stepTimeout = d
			case "--tag":
				if strings.TrimSpace(val) == "" {
					return opt, fmt.Errorf("--tag 不能为空")
				}
				opt.tags = append(opt.tags, strings.TrimSpace(val))
			case "--exclude-tag":
				if strings.TrimSpace(val) == "" {
					return opt, fmt.Errorf("--exclude-tag 不能为空")
				}
				opt.excludeTags = append(opt.excludeTags, strings.TrimSpace(val))
			case "--shard":
				parts := strings.Split(strings.TrimSpace(val), "/")
				if len(parts) != 2 {
					return opt, fmt.Errorf("--shard 格式应为 I/N（如 1/3）")
				}
				idx, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
				total, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
				if err1 != nil || err2 != nil || total < 1 || idx < 1 || idx > total {
					return opt, fmt.Errorf("--shard 参数无效：需要 1 <= I <= N")
				}
				opt.shardIndex, opt.shardTotal = idx, total
			case "--var":
				eq := strings.IndexByte(val, '=')
				if eq <= 0 {
					return opt, fmt.Errorf("--var 格式应为 KEY=VALUE")
				}
				k := strings.TrimSpace(val[:eq])
				if k == "" {
					return opt, fmt.Errorf("--var 变量名不能为空")
				}
				opt.vars[k] = val[eq+1:]
			case "--report":
				opt.report = strings.TrimSpace(val)
			case "--engine":
				opt.engine = strings.TrimSpace(val)
			case "--mode":
				opt.mode = strings.TrimSpace(val)
			case "--allow-host":
				if strings.TrimSpace(val) != "" {
					opt.allowHosts = append(opt.allowHosts, strings.TrimSpace(val))
				}
			case "--allow-path":
				if strings.TrimSpace(val) != "" {
					opt.allowPaths = append(opt.allowPaths, val)
				}
			case "--artifact-dir":
				opt.artifactDir = strings.TrimSpace(val)
			}
		case "--fail-fast":
			v, err := parseBool(name, inline, hasInline)
			if err != nil {
				return opt, err
			}
			opt.failFast = v
		case "--video":
			v, err := parseBool(name, inline, hasInline)
			if err != nil {
				return opt, err
			}
			opt.video = v
		case "--no-artifacts":
			v, err := parseBool(name, inline, hasInline)
			if err != nil {
				return opt, err
			}
			opt.noArtifacts = v
		case "--list":
			v, err := parseBool(name, inline, hasInline)
			if err != nil {
				return opt, err
			}
			opt.list = v
		case "--validate":
			v, err := parseBool(name, inline, hasInline)
			if err != nil {
				return opt, err
			}
			opt.validate = v
		default:
			return opt, fmt.Errorf("未知参数 %s", name)
		}
	}
	if opt.help {
		return opt, nil
	}
	if len(opt.scenarioArgs) == 0 {
		return opt, fmt.Errorf("至少需要提供一个场景文件")
	}
	if opt.list && opt.validate {
		return opt, fmt.Errorf("--list 与 --validate 不能同时使用")
	}
	return opt, nil
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opt, err := parseCLIArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, "参数错误："+err.Error())
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	if opt.help {
		fmt.Fprint(stdout, cliUsage)
		return 0
	}
	scenarios := make([]*runner.Scenario, 0, len(opt.scenarioArgs))
	seen := map[string]bool{}
	for _, path := range opt.scenarioArgs {
		sc, err := runner.LoadFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "加载场景 %s 失败：%v\n", path, err)
			return 2
		}
		if seen[sc.Name] {
			fmt.Fprintf(stderr, "加载场景失败：场景名重复 %q\n", sc.Name)
			return 2
		}
		seen[sc.Name] = true
		scenarios = append(scenarios, sc)
	}
	if opt.validate {
		for _, sc := range scenarios {
			fmt.Fprintf(stdout, "有效场景：%s（%d 步，%d 标签）\n", sc.Name, len(sc.Steps), len(sc.Tags))
		}
		return 0
	}
	if opt.list {
		for _, sc := range scenarios {
			tags := strings.Join(sc.Tags, ",")
			if tags == "" {
				tags = "-"
			}
			fmt.Fprintf(stdout, "%s\ttags=%s\tsteps=%d\n", sc.Name, tags, len(sc.Steps))
		}
		return 0
	}

	cfg := core.Load().Browser
	cfg.Normalize()
	cfg.Enabled = true
	if opt.engine != "" {
		cfg.Engine = opt.engine
	}
	if opt.mode != "" {
		low := strings.ToLower(opt.mode)
		if low != "readonly" && low != "interactive" {
			fmt.Fprintln(stderr, "参数错误：--mode 仅支持 readonly 或 interactive")
			return 2
		}
		cfg.Mode = low
	}
	if len(opt.allowHosts) > 0 {
		cfg.AllowedHosts = append(cfg.AllowedHosts, opt.allowHosts...)
	}
	if len(opt.allowPaths) > 0 {
		cfg.AllowedLocalPaths = append(cfg.AllowedLocalPaths, opt.allowPaths...)
	}
	if opt.artifactDir != "" {
		cfg.ArtifactsDir = opt.artifactDir
	}
	reportDir := opt.report
	if reportDir != "" {
		abs, aerr := filepath.Abs(reportDir)
		if aerr != nil {
			fmt.Fprintln(stderr, "报告目录无效："+aerr.Error())
			return 2
		}
		reportDir = abs
		cfg.AllowedLocalPaths = append(cfg.AllowedLocalPaths, reportDir)
	}
	cfg.Normalize()

	eng, cleanup, err := cliNewEngine(ctx, cfg)
	if err != nil {
		fmt.Fprintln(stderr, "浏览器启动失败："+err.Error())
		return 2
	}
	if cleanup != nil {
		defer cleanup()
	}
	res, err := runner.Run(ctx, eng, scenarios, runner.Options{
		Workers:          opt.workers,
		Retries:          opt.retries,
		ScenarioTimeout:  opt.timeout,
		StepTimeout:      opt.stepTimeout,
		FailFast:         opt.failFast,
		Tags:             opt.tags,
		ExcludeTags:      opt.excludeTags,
		ShardIndex:       opt.shardIndex,
		ShardTotal:       opt.shardTotal,
		Vars:             opt.vars,
		ReportDir:        reportDir,
		CaptureVideo:     opt.video,
		DisableArtifacts: opt.noArtifacts,
	})
	if err != nil {
		fmt.Fprintln(stderr, "运行失败："+err.Error())
		return 2
	}
	if reportDir != "" {
		if err := runner.WriteReports(reportDir, res); err != nil {
			fmt.Fprintln(stderr, "写报告失败："+err.Error())
			return 2
		}
	}
	for _, sr := range res.Scenarios {
		switch sr.Status {
		case runner.StatusPassed:
			fmt.Fprintf(stdout, "[PASS] %s (%.1fms)\n", sr.Name, sr.DurationMS)
		case runner.StatusFailed:
			msg := ""
			if len(sr.Errors) > 0 {
				msg = " - " + sr.Errors[0]
			}
			fmt.Fprintf(stdout, "[FAIL] %s (%.1fms)%s\n", sr.Name, sr.DurationMS, msg)
			if len(sr.SoftErrors) > 0 {
				for _, se := range sr.SoftErrors {
					fmt.Fprintf(stdout, "       soft: %s\n", se)
				}
			}
			if sr.Artifacts != nil {
				var parts []string
				if sr.Artifacts.Screenshot != "" {
					parts = append(parts, "screenshot="+sr.Artifacts.Screenshot)
				}
				if sr.Artifacts.Trace != "" {
					parts = append(parts, "trace="+sr.Artifacts.Trace)
				}
				if sr.Artifacts.HAR != "" {
					parts = append(parts, "har="+sr.Artifacts.HAR)
				}
				if sr.Artifacts.Video != "" {
					parts = append(parts, "video="+sr.Artifacts.Video)
				}
				if len(parts) > 0 {
					fmt.Fprintf(stdout, "       artifacts: %s\n", strings.Join(parts, " "))
				}
			}
		case runner.StatusSkipped:
			fmt.Fprintf(stdout, "[SKIP] %s (%s)\n", sr.Name, sr.SkippedReason)
		}
	}
	fmt.Fprintf(stdout, "汇总：总计 %d，通过 %d，失败 %d，跳过 %d，耗时 %.1fms\n",
		res.Summary.Total, res.Summary.Passed, res.Summary.Failed, res.Summary.Skipped, res.DurationMS)
	if reportDir != "" {
		fmt.Fprintf(stdout, "报告：%s\n", filepath.Join(reportDir, "report.html"))
		fmt.Fprintf(stdout, "JUnit：%s\n", filepath.Join(reportDir, "junit.xml"))
	}
	if res.Summary.Failed > 0 {
		return 1
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	code := runCLI(ctx, os.Args[1:], os.Stdout, os.Stderr)
	os.Exit(code)
}
