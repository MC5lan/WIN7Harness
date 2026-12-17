//go:build windows

package webchat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
)

// —— 定时任务 / 目录守护调度器 ——
//
// 每次触发都用独立 Engine 跑，不抢当前会话的引擎，也不把后台任务混进用户对话。
// 无人值守时遇到需要确认的高危操作直接拒绝并记录，避免窗口前没人却把权限悄悄放开。

func (b *Backend) startScheduler() {
	b.schedMu.Lock()
	if b.schedStop != nil {
		b.schedMu.Unlock()
		return
	}
	stop := make(chan struct{})
	b.schedStop = stop
	b.schedMu.Unlock()
	core.SafeGo("webchat/scheduler.go:start", func() {
		b.schedulerLoop(stop)
	})
}

func (b *Backend) stopScheduler() {
	b.schedMu.Lock()
	stop := b.schedStop
	b.schedStop = nil
	b.schedMu.Unlock()
	if stop != nil {
		close(stop)
	}
}

func (b *Backend) schedulerLoop(stop chan struct{}) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	// 启动 3 秒后先补一次到点任务；关机期间的任务只补跑一次（DueCatchup 会带漏跑次数）。
	time.AfterFunc(3*time.Second, func() {
		select {
		case <-stop:
			return
		default:
			b.tickScheduler()
		}
	})
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			b.tickScheduler()
		}
	}
}

// 后台任务并发上限复用设置里的「子任务并行上限」，但至少允许 2 个，
// 用户明确要求「可以同时多个任务一起进行」。
func (b *Backend) backgroundLimit() int32 {
	limit := int32(3)
	if b.cfg != nil {
		limit = int32(intClamp(b.cfg.MaxSubTasks, 1, 8, 3))
	}
	if limit < 2 {
		limit = 2
	}
	return limit
}

func (b *Backend) tryBackgroundSlot() bool {
	for {
		n := b.schedActive.Load()
		if n >= b.backgroundLimit() {
			return false
		}
		if b.schedActive.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (b *Backend) releaseBackgroundSlot() {
	if b.schedActive.Add(-1) < 0 {
		b.schedActive.Store(0)
	}
}

func (b *Backend) backgroundRunning(key string) bool {
	b.schedRunMu.Lock()
	defer b.schedRunMu.Unlock()
	return b.schedRunning[key]
}

func (b *Backend) markBackgroundRunning(key string) {
	b.schedRunMu.Lock()
	defer b.schedRunMu.Unlock()
	if b.schedRunning == nil {
		b.schedRunning = map[string]bool{}
	}
	b.schedRunning[key] = true
}

func (b *Backend) clearBackgroundRunning(key string) {
	b.schedRunMu.Lock()
	defer b.schedRunMu.Unlock()
	delete(b.schedRunning, key)
}

func (b *Backend) tickScheduler() {
	if b.cfg == nil {
		return
	}
	if !b.tryBackgroundSlot() {
		return
	}
	started := false
	defer func() {
		if !started {
			b.releaseBackgroundSlot()
		}
	}()

	now := time.Now()
	schedules := core.LoadSchedules(core.SchedulesPath())
	for _, due := range schedules.DueCatchup(now) {
		if due.Schedule == nil {
			continue
		}
		key := "schedule:" + due.Schedule.ID
		if b.backgroundRunning(key) {
			continue
		}
		due := due
		b.markBackgroundRunning(key)
		started = true
		core.SafeGo("webchat/scheduler.go:due", func() {
			defer b.releaseBackgroundSlot()
			defer b.clearBackgroundRunning(key)
			b.runDueSchedule(schedules, due)
		})
		return
	}

	watches := core.LoadWatches(core.WatchesPath())
	for _, rule := range watches.Rules() {
		if rule == nil || !rule.Enabled {
			continue
		}
		key := "watch:" + rule.ID
		if b.backgroundRunning(key) {
			continue
		}
		fired, diff := watches.Poll(rule, now)
		if !fired {
			continue
		}
		rule := rule
		b.markBackgroundRunning(key)
		started = true
		core.SafeGo("webchat/scheduler.go:watch", func() {
			defer b.releaseBackgroundSlot()
			defer b.clearBackgroundRunning(key)
			b.runWatch(watches, rule, diff)
		})
		return
	}
}

func (b *Backend) runDueSchedule(st *core.ScheduleStore, due core.DueItem) {
	s := due.Schedule
	if s == nil {
		return
	}
	prompt := strings.TrimSpace(s.Prompt)
	if due.Missed > 1 {
		prompt += fmt.Sprintf("\n\n【补跑说明】这是补跑，原定触发点之后已错过约 %d 次；只按当前状态做一次，不要重复执行同一批操作。", due.Missed)
	}
	workDir := strings.TrimSpace(s.WorkDir)
	if workDir == "" {
		workDir = b.workDir
	}
	title := "定时任务 · " + clipRunes(s.Prompt, 40)
	run := b.executeTaskWithOutput("schedule", title, prompt, workDir, s.OutputDir)
	st.MarkRun(s.ID, time.Now())
	b.finishTaskRun(run)
}

func (b *Backend) runWatch(ws *core.WatchStore, rule *core.WatchRule, diff core.DiffResult) {
	if rule == nil {
		return
	}
	prompt := strings.TrimSpace(rule.Prompt)
	if extra := formatWatchDiff(diff); extra != "" {
		prompt += "\n\n" + extra
	}
	run := b.executeTask("watch", "目录守护 · "+rule.Path, prompt, rule.Path)
	if err := ws.Save(); err != nil {
		core.Logf("webchat: 保存目录守护状态失败：%v", err)
	}
	b.finishTaskRun(run)
}

func (b *Backend) addSchedule(spec, prompt, outputDir string) (map[string]interface{}, error) {
	outDir := strings.TrimSpace(outputDir)
	if outDir != "" {
		if err := validateScheduleOutputDir(b.workDir, outDir); err != nil {
			return nil, err
		}
	}
	st := core.LoadSchedules(core.SchedulesPath())
	s, err := st.AddWithOutput(spec, prompt, b.workDir, outDir, time.Now())
	if err != nil {
		return nil, err
	}
	core.Logf("webchat: schedule added id=%s when=%s out=%q", s.ID, s.Describe(), s.OutputDir)
	return b.automation(), nil
}

func validateScheduleOutputDir(workDir, outDir string) error {
	resolved := core.ResolvePath(workDir, outDir)
	if core.IsUNCPath(resolved) || core.EscapesWorkDir(workDir, resolved) {
		return errors.New("报告自动保存目录必须位于当前工作区内")
	}
	return core.ValidateWindowsPathSyntax(resolved)
}

func (b *Backend) addWatch(path, prompt, patterns string) (map[string]interface{}, error) {
	ws := core.LoadWatches(core.WatchesPath())
	w, err := ws.Add(path, prompt, splitWatchPatterns(patterns), nil, time.Now())
	if err != nil {
		return nil, err
	}
	core.Logf("webchat: watch added id=%s path=%s", w.ID, w.Path)
	return b.automation(), nil
}

func splitWatchPatterns(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\t' || r == ' '
	}) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// runScheduleNow 用户点"立即运行"：后台跑一次，但不改变原排期。
func (b *Backend) runScheduleNow(id string) (map[string]interface{}, error) {
	st := core.LoadSchedules(core.SchedulesPath())
	s, ok := st.Find(id)
	if !ok {
		return nil, errors.New("未找到定时任务")
	}
	key := "schedule:" + s.ID
	if b.backgroundRunning(key) {
		return nil, errors.New("该任务已在运行")
	}
	if !b.tryBackgroundSlot() {
		return nil, errors.New("后台任务已达并发上限，请稍后再试")
	}
	b.markBackgroundRunning(key)
	workDir := strings.TrimSpace(s.WorkDir)
	if workDir == "" {
		workDir = b.workDir
	}
	core.SafeGo("webchat/scheduler.go:runNow", func() {
		defer b.releaseBackgroundSlot()
		defer b.clearBackgroundRunning(key)
		run := b.executeTaskWithOutput("manual", "立即运行 · "+clipRunes(s.Prompt, 40), s.Prompt, workDir, s.OutputDir)
		b.finishTaskRun(run)
	})
	return b.automation(), nil
}

func (b *Backend) taskRun(id string) (map[string]interface{}, error) {
	return b.taskRunDetail(id)
}

func (b *Backend) finishTaskRun(run taskRun) {
	b.appendTaskRun(run)
	text := taskRunNotice(run)
	core.Logf("webchat: task run %s status=%s dur=%dms", run.Source, run.Status, run.DurationMS)
	b.dispatch("agentEvent", map[string]interface{}{"kind": "notice", "text": text})
	b.dispatch("automationChanged", b.automation())
}

func taskRunNotice(run taskRun) string {
	label := "后台任务完成"
	switch run.Status {
	case "ok":
	case "partial":
		label = "后台任务部分完成"
	case "timeout":
		label = "后台任务超时"
	case "denied":
		label = "后台任务被权限拒绝"
	case "no-model":
		label = "后台任务未执行：模型未配置"
	default:
		label = "后台任务失败"
	}
	title := clipRunes(run.Title, 48)
	msg := label + "：" + title + " · " + fmt.Sprintf("%.1fs", float64(run.DurationMS)/1000)
	if strings.Contains(run.Output, "登录态提醒") || strings.Contains(run.Output, "登录态可能已过期") || strings.Contains(run.Error, "登录态") {
		msg += "（检测到内网登录态可能已过期，请到「设置 → 浏览器自动化」重新登录）"
	} else if run.Error != "" {
		msg += " · " + clipRunes(run.Error, 120)
	}
	return msg
}

func formatWatchDiff(d core.DiffResult) string {
	if d.Total() == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("【目录变化】共 %d 个文件", d.Total()))
	write := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		n := len(items)
		if n > 20 {
			items = items[:20]
		}
		sb.WriteString("\n" + label + "（" + fmt.Sprintf("%d", n) + "）：" + strings.Join(items, "、"))
		if n > 20 {
			sb.WriteString(" …")
		}
	}
	write("新增", d.Added)
	write("修改", d.Changed)
	write("删除", d.Removed)
	return sb.String()
}

// executeTask 用独立 Engine 执行一次后台任务，返回可落盘的运行记录。
func (b *Backend) executeTask(source, title, prompt, workDir string) taskRun {
	return b.executeTaskWithOutput(source, title, prompt, workDir, "")
}

func (b *Backend) executeTaskWithOutput(source, title, prompt, workDir, outputDir string) taskRun {
	run := taskRun{
		ID: newTaskRunID(), Source: source, Title: title,
		Started: time.Now(), Status: "failed",
	}
	if b.cfg == nil {
		run.Error = "配置未加载"
		run.DurationMS = time.Since(run.Started).Milliseconds()
		return run
	}
	p := b.cfg.Provider()
	model := strings.TrimSpace(b.cfg.Model)
	if model == "" {
		model = p.Model
	}
	model = core.NormalizeModelID(p.BaseURL, model)
	if strings.TrimSpace(p.BaseURL) == "" || (strings.TrimSpace(p.APIKey) == "" && !p.NoAuth) {
		run.Status = "no-model"
		run.Error = "尚未配置模型端点或 API Key"
		run.DurationMS = time.Since(run.Started).Milliseconds()
		return run
	}
	if strings.TrimSpace(workDir) == "" {
		workDir = b.workDir
	}

	taskCfg := b.cfg.Clone()
	if outDir := strings.TrimSpace(outputDir); outDir != "" {
		if err := validateScheduleOutputDir(workDir, outDir); err == nil {
			absOut := core.ResolvePath(workDir, outDir)
			if mkErr := os.MkdirAll(absOut, 0o755); mkErr == nil {
				taskCfg.PermRules = append(taskCfg.PermRules,
					"allow:write_file:"+filepath.Join(absOut, "*.md"),
					"allow:write_file:"+filepath.Join(absOut, "*.csv"),
					"allow:write_file:"+filepath.Join(absOut, "*.txt"),
					"allow:browser_export_table:"+filepath.Join(absOut, "*.csv"),
				)
				prompt += fmt.Sprintf("\n\n【报告输出目录授权】已授权自动保存报告到目录：%s（仅限 .md / .csv / .txt 文件）。", absOut)
			}
		}
	}

	var mu sync.Mutex
	var content strings.Builder
	var lastErr string
	var tokens int
	var denied atomic.Bool
	done := make(chan struct{}, 1)

	eng, _, warn, err := bootstrap.NewEngineFor(taskCfg, p, model, workDir, bootstrap.Options{
		Emit: func(ev agent.Event) {
			switch ev.Kind {
			case "content":
				mu.Lock()
				content.WriteString(ev.Text)
				mu.Unlock()
			case "tool_end":
				if ev.Err {
					mu.Lock()
					lastErr = ev.Name + ": " + ev.Text
					mu.Unlock()
				}
			case "error":
				mu.Lock()
				lastErr = ev.Text
				mu.Unlock()
			case "turn_end":
				mu.Lock()
				if ev.Usage.TotalTokens > 0 {
					tokens = ev.Usage.TotalTokens
				}
				mu.Unlock()
				select {
				case done <- struct{}{}:
				default:
				}
			}
		},
		Confirm: func(title, detail string) bool {
			denied.Store(true)
			core.Logf("webchat: 后台任务拒绝确认操作：%s", title)
			return false
		},
		ConfirmDiff: func(title, path string, _ []core.DiffHunk, _ bool) []int {
			denied.Store(true)
			core.Logf("webchat: 后台任务拒绝差异确认：%s %s", title, path)
			return nil
		},
	})
	if err != nil {
		run.Status = "error"
		run.Error = err.Error()
		run.DurationMS = time.Since(run.Started).Milliseconds()
		return run
	}
	if warn != "" {
		core.Logf("webchat: 后台任务引擎提示：%s", warn)
	}
	eng.TurnLogDir = ""

	timeout := 20 * time.Minute
	if b.cfg.SubAgentTimeoutSec > 0 {
		timeout = time.Duration(b.cfg.SubAgentTimeoutSec) * time.Second
	}
	eng.Send(prompt)
	status := "ok"
	select {
	case <-done:
	case <-time.After(timeout):
		eng.Stop()
		status = "timeout"
	}
	// turn_end 在 running=false 之前发出，稍等一下让 goroutine 收尾。
	for i := 0; i < 200 && eng.Running(); i++ {
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	out := strings.TrimSpace(content.String())
	errText := lastErr
	mu.Unlock()

	run.Output = clipRunes(out, 20000)
	run.Error = clipRunes(errText, 2000)
	run.Tokens = tokens
	run.DurationMS = time.Since(run.Started).Milliseconds()
	switch {
	case status == "timeout":
		run.Status = "timeout"
		if run.Error == "" {
			run.Error = "执行超时，已停止"
		}
	case denied.Load() && run.Output == "":
		run.Status = "denied"
		if run.Error == "" {
			run.Error = "需要人工确认的操作已拒绝；无人值守时可把权限模式切到自动执行"
		}
	case run.Error != "" && run.Output == "":
		run.Status = "failed"
	case run.Error != "":
		run.Status = "partial"
	case run.Output == "":
		run.Status = "failed"
		run.Error = "模型没有返回内容"
	default:
		run.Status = "ok"
	}
	return run
}
