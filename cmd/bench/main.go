// Command bench 用内置 fixture 跑 agent 端到端修复任务，衡量 harness 的真实能力。
// 这是自迭代的“模型层”尺子：base eval 只测工具链，bench 测模型 + 工具 + 提示词。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"win7harness/internal/policy"

	"win7harness/internal/agent"
	"win7harness/internal/bench"
	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
)

func main() {
	taskFlag := flag.String("task", "", "只跑指定任务 ID（默认全部）")
	timeout := flag.Duration("timeout", 10*time.Minute, "单任务超时")
	outDir := flag.String("out", "bench-out", "报告输出目录")
	modelFlag := flag.String("model", os.Getenv("BENCH_MODEL"), "覆盖模型")
	goBin := flag.String("go", "go", "go 可执行文件")
	baseURLFlag := flag.String("base-url", os.Getenv("BENCH_BASE_URL"), "覆盖模型服务地址（默认读配置）")
	apiKeyFlag := flag.String("api-key", os.Getenv("BENCH_API_KEY"), "覆盖 API Key（默认读配置）")
	baselineFlag := flag.String("baseline", "", "基线报告 JSON；配合 -gate 做回归门禁")
	maxDrop := flag.Int("max-drop", 0, "允许的通过数下降（默认 0）")
	gateFlag := flag.Bool("gate", false, "低于基线时以非零退出码失败")
	writeBaseline := flag.String("write-baseline", "", "把本次报告写成新的基线 JSON")
	dumpTasks := flag.Bool("dump-tasks", false, "只输出任务清单 JSON，不调用模型")
	listTasks := flag.Bool("list-tasks", false, "只输出任务 ID（每行一个），不调用模型")
	checkBaseline := flag.Bool("check-baseline", false, "只检查基线结构与任务集，不调用模型")
	strictBaseline := flag.Bool("strict-baseline", false, "检查基线时把版本过期等 warning 也视为失败")
	flag.Parse()
	if strings.TrimSpace(*goBin) != "" {
		_ = os.Setenv("W7H_GO", *goBin)
	}
	if *listTasks {
		for _, t := range bench.Tasks() {
			fmt.Println(t.ID)
		}
		return
	}
	if *dumpTasks {
		data, _ := json.MarshalIndent(bench.Tasks(), "", "  ")
		fmt.Println(string(data))
		return
	}
	if *checkBaseline {
		if strings.TrimSpace(*baselineFlag) == "" {
			fatal("-check-baseline 需要同时提供 -baseline")
		}
		rep, err := bench.LoadReport(*baselineFlag)
		if err != nil {
			fatal("读取基线失败：%v", err)
		}
		tasks := bench.Tasks()
		warns, errs := bench.CheckBaseline(rep, tasks, core.Version)
		fmt.Printf("基线：%s\n", *baselineFlag)
		fmt.Printf("  版本=%s 模型=%s 通过=%d/%d\n", rep.Version, rep.Model, rep.Pass, len(rep.Results))
		fmt.Printf("  当前版本=%s 任务数=%d\n", core.Version, len(tasks))
		for _, w := range warns {
			fmt.Fprintln(os.Stderr, "WARNING: "+w)
		}
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, "ERROR: "+e)
		}
		if len(errs) > 0 || (*strictBaseline && len(warns) > 0) {
			os.Exit(1)
		}
		fmt.Println("基线结构与任务集校验通过")
		return
	}

	cfg := core.Load()
	model := strings.TrimSpace(*modelFlag)
	p := cfg.Provider()
	if strings.TrimSpace(*baseURLFlag) != "" {
		p.BaseURL = strings.TrimSpace(*baseURLFlag)
	}
	if strings.TrimSpace(*apiKeyFlag) != "" {
		p.APIKey = strings.TrimSpace(*apiKeyFlag)
	}
	if model == "" {
		model = strings.TrimSpace(p.Model)
	}
	if model == "" {
		model = strings.TrimSpace(cfg.Model)
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		fatal("尚未配置模型服务地址，请先在设置里配置提供方")
	}
	if *gateFlag && strings.TrimSpace(*baselineFlag) == "" {
		fatal("-gate 需要同时提供 -baseline")
	}

	agentFn := func(ctx context.Context, dir, prompt string) (string, int, error) {
		eng, _, warn, err := bootstrap.NewEngineFor(cfg, p, model, dir, bootstrap.Options{
			// bench 只测“模型 + 工具 + 提示词”，不测审批交互：全部自动接受。
			Confirm: func(string, string) bool { return true },
			ConfirmDiff: func(_ string, _ string, hunks []core.DiffHunk, _ bool) []int {
				all := make([]int, len(hunks))
				for i := range all {
					all[i] = i
				}
				return all
			},
			Emit: func(ev agent.Event) {
				if ev.Kind == "status" && ev.Text != "" && ev.Text != "思考中…" {
					fmt.Fprintln(os.Stderr, "  · "+ev.Text)
				}
			},
		})
		if err != nil {
			return "", 0, err
		}
		if warn != "" {
			fmt.Fprintln(os.Stderr, "! "+warn)
		}
		eng.Policy = policy.NewPolicy(policy.PermAuto,
			[]string{"run_command:go *", "run_command:gofmt *", "run_command:git *",
				"run_command:dir *", "run_command:type *", "run_command:where *", "run_command:findstr *"},
			[]string{"web_fetch:*", "web_search:*", "task:*"},
			nil, nil)
		eng.VerifyMode = "off"
		eng.MaxToolRounds = 24
		out, err := runSync(ctx, eng, prompt, *timeout)
		tin, tout, _ := eng.Usage()
		return out, tin + tout, err
	}

	tasks := bench.Tasks()
	if id := strings.TrimSpace(*taskFlag); id != "" {
		var one []bench.Task
		for _, t := range tasks {
			if t.ID == id {
				one = append(one, t)
			}
		}
		if len(one) == 0 {
			fatal("找不到任务 %s", id)
		}
		tasks = one
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rep := bench.RunAll(ctx, tasks, agentFn, *timeout)
	rep.Version = core.Version
	rep.Model = model
	fmt.Println(rep.Markdown())
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatal("创建报告目录失败：%v", err)
	}
	base := filepath.Join(*outDir, time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(base, 0o755); err != nil {
		fatal("创建报告目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(base, "report.md"), []byte(rep.Markdown()), 0o644); err != nil {
		fatal("写报告失败：%v", err)
	}
	jsonText := rep.JSON()
	if err := os.WriteFile(filepath.Join(base, "report.json"), []byte(jsonText), 0o644); err != nil {
		fatal("写 JSON 失败：%v", err)
	}
	fmt.Println("报告：", base)

	if *writeBaseline != "" {
		if rep.Fail > 0 {
			fatal("本次有 %d 个失败任务，拒绝覆盖基线；请先修好或确认这是有意的新基线", rep.Fail)
		}
		if dir := filepath.Dir(*writeBaseline); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fatal("创建基线目录失败：%v", err)
			}
		}
		if err := os.WriteFile(*writeBaseline, []byte(jsonText), 0o644); err != nil {
			fatal("写基线失败：%v", err)
		}
		fmt.Println("基线已更新：", *writeBaseline)
	}

	if *baselineFlag != "" {
		baseRep, err := bench.LoadReport(*baselineFlag)
		if err != nil {
			fatal("读取基线失败：%v", err)
		}
		cmp := bench.Compare(baseRep, rep)
		fmt.Println(cmp.Markdown())
		// 只跑单个任务时，基线里其它任务必然“缺失”；此时只展示差异，不做门禁。
		if *gateFlag && strings.TrimSpace(*taskFlag) == "" && !cmp.OK(*maxDrop) {
			os.Exit(1)
		}
	}

	if !*gateFlag && rep.Fail > 0 {
		os.Exit(1)
	}
}

// runSync 与 cmd/evolve 的同步包装同构：等 turn_end，或引擎停止/超时。
func runSync(ctx context.Context, eng *agent.Engine, prompt string, timeout time.Duration) (string, error) {
	done := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var content strings.Builder
	var lastErr string
	eng.Emit = func(ev agent.Event) {
		switch ev.Kind {
		case "content":
			mu.Lock()
			content.WriteString(ev.Text)
			mu.Unlock()
		case "error":
			mu.Lock()
			lastErr = ev.Text
			mu.Unlock()
		case "status":
			if ev.Text != "" && ev.Text != "思考中…" {
				fmt.Fprintln(os.Stderr, "  · "+ev.Text)
			}
		case "tool_start":
			fmt.Fprintln(os.Stderr, "  · 工具 "+ev.Name)
		case "tool_end":
			if ev.Err || ev.Name == "apply_patch" || ev.Name == "edit_file" {
				fmt.Fprintln(os.Stderr, "  · 结果 "+ev.Name+"："+clipText(ev.Text, 300))
			}
		case "turn_end":
			once.Do(func() { close(done) })
		}
	}
	eng.Send(prompt)
	go func() {
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if !eng.Running() {
					once.Do(func() { close(done) })
					return
				}
			}
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
		eng.Stop()
		return "", ctx.Err()
	case <-time.After(timeout):
		eng.Stop()
		return "", fmt.Errorf("任务超时（%s）", timeout)
	}
	mu.Lock()
	errText := lastErr
	fallback := content.String()
	mu.Unlock()
	if errText != "" {
		return "", fmt.Errorf("%s", errText)
	}
	// content 事件包含工具调用前的中间话术；最终摘要取最后一条 assistant 正文。
	hist := eng.History()
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i].Role == "assistant" && strings.TrimSpace(hist[i].Content) != "" {
			return hist[i].Content, nil
		}
	}
	return fallback, nil
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func fatal(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}
