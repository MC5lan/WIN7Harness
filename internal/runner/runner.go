package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Options 是 Runner 的运行选项（SPEC-074/075）。
type Options struct {
	Workers          int
	Retries          int
	ScenarioTimeout  time.Duration
	StepTimeout      time.Duration
	FailFast         bool
	Tags             []string
	ExcludeTags      []string
	ShardIndex       int
	ShardTotal       int
	Vars             map[string]string
	ReportDir        string
	CaptureVideo     bool
	DisableArtifacts bool
}

func (o Options) normalized() Options {
	if o.Workers <= 0 {
		o.Workers = 1
	}
	if o.Workers > 16 {
		o.Workers = 16
	}
	if o.Retries < 0 {
		o.Retries = 0
	}
	if o.Retries > 10 {
		o.Retries = 10
	}
	if o.ScenarioTimeout <= 0 {
		o.ScenarioTimeout = 60 * time.Second
	}
	if o.StepTimeout <= 0 {
		o.StepTimeout = 15 * time.Second
	}
	if strings.TrimSpace(o.ReportDir) != "" {
		if abs, err := filepath.Abs(o.ReportDir); err == nil {
			o.ReportDir = abs
		}
	}
	return o
}

// RunMeta 是可写入报告的非敏感运行配置摘要（不含 Vars 值）。
type RunMeta struct {
	Workers         int      `json:"workers"`
	Retries         int      `json:"retries"`
	ScenarioTimeout int64    `json:"scenario_timeout_ms"`
	StepTimeout     int64    `json:"step_timeout_ms"`
	FailFast        bool     `json:"fail_fast"`
	Tags            []string `json:"tags,omitempty"`
	ExcludeTags     []string `json:"exclude_tags,omitempty"`
	ShardIndex      int      `json:"shard_index,omitempty"`
	ShardTotal      int      `json:"shard_total,omitempty"`
	CaptureVideo    bool     `json:"capture_video,omitempty"`
	Artifacts       bool     `json:"artifacts"`
}

// AttemptResult 是场景单次尝试结果。
type AttemptResult struct {
	Attempt    int                `json:"attempt"`
	Status     string             `json:"status"`
	DurationMS float64            `json:"duration_ms"`
	Error      string             `json:"error,omitempty"`
	ErrorCode  core.Code          `json:"error_code,omitempty"`
	Errors     []string           `json:"errors,omitempty"`
	SoftErrors []string           `json:"soft_errors,omitempty"`
	Steps      []StepResult       `json:"steps,omitempty"`
	Artifacts  *ScenarioArtifacts `json:"artifacts,omitempty"`
}

// ScenarioResult 是场景最终结果（含全部尝试）。
type ScenarioResult struct {
	Name          string             `json:"name"`
	Tags          []string           `json:"tags,omitempty"`
	Status        string             `json:"status"`
	DurationMS    float64            `json:"duration_ms"`
	ErrorCode     core.Code          `json:"error_code,omitempty"`
	Errors        []string           `json:"errors,omitempty"`
	SoftErrors    []string           `json:"soft_errors,omitempty"`
	SkippedReason string             `json:"skipped_reason,omitempty"`
	Attempts      []AttemptResult    `json:"attempts,omitempty"`
	Steps         []StepResult       `json:"steps,omitempty"`
	Artifacts     *ScenarioArtifacts `json:"artifacts,omitempty"`
}

// RunSummary 是运行汇总。
type RunSummary struct {
	Total      int `json:"total"`
	Passed     int `json:"passed"`
	Failed     int `json:"failed"`
	Skipped    int `json:"skipped"`
	TotalSteps int `json:"total_steps,omitempty"`
}

// RunResult 是一次 Runner 运行的完整结果（报告输入）。
type RunResult struct {
	StartedAt  time.Time        `json:"started_at"`
	DurationMS float64          `json:"duration_ms"`
	Meta       RunMeta          `json:"meta"`
	Summary    RunSummary       `json:"summary"`
	Scenarios  []ScenarioResult `json:"scenarios"`
}

func msFloat(d time.Duration) float64 {
	return math.Round(float64(d)/float64(time.Millisecond)*1000) / 1000
}

func metaOf(opt Options) RunMeta {
	return RunMeta{
		Workers:         opt.Workers,
		Retries:         opt.Retries,
		ScenarioTimeout: opt.ScenarioTimeout.Milliseconds(),
		StepTimeout:     opt.StepTimeout.Milliseconds(),
		FailFast:        opt.FailFast,
		Tags:            append([]string(nil), opt.Tags...),
		ExcludeTags:     append([]string(nil), opt.ExcludeTags...),
		ShardIndex:      opt.ShardIndex,
		ShardTotal:      opt.ShardTotal,
		CaptureVideo:    opt.CaptureVideo,
		Artifacts:       !opt.DisableArtifacts && opt.ReportDir != "",
	}
}

// Run 执行一批场景（SPEC-074）。
//
// 结果按输入顺序返回；每个场景每次尝试使用独立隔离 Context/Page；失败按
// Options.Retries 重试整个场景；FailFast 时未开始的场景标 skipped。
func Run(ctx context.Context, engine core.Engine, scenarios []*Scenario, opt Options) (*RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if engine == nil {
		return nil, core.NewRunnerFailed("run", "浏览器引擎为空", nil)
	}
	opt = opt.normalized()
	seen := map[string]bool{}
	for i, sc := range scenarios {
		if sc == nil {
			return nil, invalid("第 %d 个场景为空", i+1)
		}
		if err := Validate(sc); err != nil {
			return nil, err
		}
		if seen[sc.Name] {
			return nil, invalid("场景名重复 %q（报告与产物目录要求唯一）", sc.Name)
		}
		seen[sc.Name] = true
	}
	selected, err := FilterScenarios(scenarios, opt.Tags, opt.ExcludeTags, opt.ShardIndex, opt.ShardTotal)
	if err != nil {
		return nil, err
	}
	res := &RunResult{StartedAt: time.Now().UTC(), Meta: metaOf(opt)}
	start := time.Now()
	if len(selected) == 0 {
		res.DurationMS = msFloat(time.Since(start))
		return res, nil
	}
	workers := opt.Workers
	if workers > len(selected) {
		workers = len(selected)
	}
	results := make([]ScenarioResult, len(selected))
	jobs := make(chan int, len(selected))
	for i := range selected {
		jobs <- i
	}
	close(jobs)
	var ff int32
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				sc := selected[idx]
				if ctx.Err() != nil {
					results[idx] = skippedScenario(sc, "context canceled")
					continue
				}
				if opt.FailFast && atomic.LoadInt32(&ff) == 1 {
					results[idx] = skippedScenario(sc, "fail-fast（已有场景失败）")
					continue
				}
				r := runScenario(ctx, engine, sc, opt)
				results[idx] = r
				if opt.FailFast && r.Status == StatusFailed {
					atomic.StoreInt32(&ff, 1)
				}
			}
		}()
	}
	wg.Wait()
	res.Scenarios = results
	for i := range results {
		switch results[i].Status {
		case StatusPassed:
			res.Summary.Passed++
		case StatusFailed:
			res.Summary.Failed++
		case StatusSkipped:
			res.Summary.Skipped++
		}
		res.Summary.TotalSteps += len(results[i].Steps)
	}
	res.Summary.Total = len(results)
	res.DurationMS = msFloat(time.Since(start))
	return res, nil
}

func skippedScenario(sc *Scenario, reason string) ScenarioResult {
	return ScenarioResult{
		Name: sc.Name, Tags: append([]string(nil), sc.Tags...),
		Status: StatusSkipped, SkippedReason: reason,
	}
}

func runScenario(ctx context.Context, engine core.Engine, sc *Scenario, opt Options) ScenarioResult {
	retries := opt.Retries
	if sc.RetriesSet {
		retries = sc.Retries
	}
	timeout := opt.ScenarioTimeout
	if sc.TimeoutMS > 0 {
		timeout = time.Duration(sc.TimeoutMS) * time.Millisecond
	}
	start := time.Now()
	res := ScenarioResult{
		Name: sc.Name, Tags: append([]string(nil), sc.Tags...),
	}
	var last AttemptResult
	for i := 0; i <= retries; i++ {
		att := runAttempt(ctx, engine, sc, opt, timeout, i+1)
		res.Attempts = append(res.Attempts, att)
		last = att
		if att.Status == StatusPassed {
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	res.DurationMS = msFloat(time.Since(start))
	res.Steps = last.Steps
	res.Artifacts = last.Artifacts
	res.SoftErrors = append([]string(nil), last.SoftErrors...)
	if last.Status == StatusPassed {
		res.Status = StatusPassed
		return res
	}
	res.Status = StatusFailed
	res.ErrorCode = last.ErrorCode
	if res.ErrorCode == "" {
		if len(last.SoftErrors) > 0 {
			res.ErrorCode = core.CodeExpectationFailed
		} else {
			res.ErrorCode = core.CodeScenarioFailed
		}
	}
	res.Errors = append([]string(nil), last.Errors...)
	return res
}

func runAttempt(parent context.Context, engine core.Engine, sc *Scenario, opt Options, timeout time.Duration, attemptNo int) AttemptResult {
	start := time.Now()
	att := AttemptResult{Attempt: attemptNo, Status: StatusFailed}
	fail := func(err error, code core.Code) AttemptResult {
		msg := safeErrText(err)
		if msg == "" {
			msg = "场景执行失败"
		}
		att.Errors = []string{msg}
		att.Error = msg
		att.ErrorCode = code
		att.DurationMS = msFloat(time.Since(start))
		return att
	}

	actx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	vars := BuildVars(sc, opt.Vars, opt.ReportDir)
	copts, err := buildContextOptions(sc, vars)
	if err != nil {
		return fail(err, errorCodeOf(err, core.CodeScenarioFailed))
	}
	cRaw, err := engine.NewContext(actx, copts)
	if err != nil {
		return fail(err, errorCodeOf(err, core.CodeScenarioFailed))
	}
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer ccancel()
		_ = cRaw.Close(cctx)
	}()
	pg, err := cRaw.NewPage(actx, core.PageOptions{})
	if err != nil {
		return fail(err, errorCodeOf(err, core.CodeScenarioFailed))
	}
	ev := newEvidenceRecorder(actx, pg, sc, opt)
	sr := &stepRunner{sc: sc, vars: vars, pg: pg, owner: cRaw, defaultStepTimeout: opt.StepTimeout}
	var allSteps []StepResult
	var softErrors []string
	var firstHard error
	var firstHardCode core.Code
	var firstHardName string
	nextIdx := 0

	// 可选场景初始 URL（先启动证据采集再导航，保证 trace/HAR 捕获首屏）。
	if strings.TrimSpace(sc.URL) != "" {
		url, uerr := ExpandString(sc.URL, vars)
		var stepErr error
		stepStart := time.Now()
		sctx, scancel := context.WithTimeout(actx, opt.StepTimeout)
		if uerr != nil {
			stepErr = uerr
		} else {
			stepErr = pg.Goto(sctx, url, core.GotoOptions{WaitUntil: core.WaitUntilLoad})
		}
		ctxErr := sctx.Err()
		scancel()
		stepErr = normalizeStepError(parent, actx, ctxErr, stepErr, "initial url", opt.StepTimeout)
		res := StepResult{
			Index: nextIdx, Name: "initial url", Phase: "initial", Kind: "goto", Action: "goto",
			Locator: truncateRunes(redact.URL(url), 240), Status: StatusPassed,
			DurationMS: msFloat(time.Since(stepStart)),
		}
		if uerr == nil && stepErr == nil {
			res.Output = "已导航到 " + redact.URL(url)
		}
		if stepErr != nil {
			res.Status = StatusFailed
			res.Error = safeErrText(stepErr)
			res.ErrorCode = errorCodeOf(stepErr, core.CodeScenarioFailed)
			firstHard = stepErr
			firstHardCode = res.ErrorCode
			firstHardName = res.Name
		}
		allSteps = append(allSteps, res)
		nextIdx++
	}

	// skipOnHard=true 用于 setup/main：已有硬失败时跳过整组。
	// teardown 用 skipOnHard=false：无论前面是否失败都尽量执行清理步骤。
	runPhase := func(phase string, steps []Step, ctxForPhase context.Context, skipOnHard bool) {
		if len(steps) == 0 {
			return
		}
		if skipOnHard && firstHard != nil {
			return
		}
		for _, st := range steps {
			name := stepDisplayName(st)
			stepTimeout := opt.StepTimeout
			if st.Timeout > 0 {
				stepTimeout = time.Duration(st.Timeout) * time.Millisecond
				// expect 的 timeout_ms 交给 EvaluateExpectation 作为断言轮询上限，
				// 步骤硬超时多留 200ms 余量，确保超时稳定归类为 expectation_failed。
				if st.Expect != "" {
					stepTimeout += 200 * time.Millisecond
				}
			}
			sctx, scancel := context.WithTimeout(ctxForPhase, stepTimeout)
			stepStart := time.Now()
			out, err := sr.execute(sctx, st, name)
			ctxErr := sctx.Err()
			scancel()
			err = normalizeStepError(parent, ctxForPhase, ctxErr, err, name, stepTimeout)
			res := StepResult{
				Index: nextIdx, Name: name, Phase: phase, Kind: stepKind(st),
				Action: stepActionLabel(st), Locator: stepLocatorDisplay(st),
				Status: StatusPassed, DurationMS: msFloat(time.Since(stepStart)), Output: out, Soft: st.Soft,
			}
			if err != nil {
				res.Status = StatusFailed
				res.Error = safeErrText(err)
				res.ErrorCode = errorCodeOf(err, core.CodeScenarioFailed)
				res.Output = ""
				if st.Soft {
					softErrors = append(softErrors, fmt.Sprintf("%s 步骤 #%d (%s): %s", phase, nextIdx+1, name, res.Error))
				} else if firstHard == nil {
					firstHard = err
					firstHardCode = res.ErrorCode
					firstHardName = name
				} else if phase == "teardown" {
					// 主步骤已失败时 teardown 自身失败也要保留在错误列表。
					softErrors = append(softErrors, fmt.Sprintf("%s 步骤 #%d (%s): %s", phase, nextIdx+1, name, res.Error))
				}
			}
			allSteps = append(allSteps, res)
			nextIdx++
			if err != nil && !st.Soft && skipOnHard {
				break
			}
		}
	}

	// setup
	runPhase("setup", sc.Setup, actx, true)
	// main steps（setup/初始导航硬失败时跳过）
	runPhase("step", sc.Steps, actx, true)
	// teardown 始终尝试；场景超时/取消后给短独立清理窗口。
	if len(sc.Teardown) > 0 {
		tctx := actx
		tcancel := func() {}
		if actx.Err() != nil {
			tctx, tcancel = context.WithTimeout(context.Background(), 5*time.Second)
		}
		runPhase("teardown", sc.Teardown, tctx, false)
		tcancel()
	}

	failed := firstHard != nil || len(softErrors) > 0
	att.Steps = allSteps
	att.SoftErrors = softErrors
	if !failed {
		ev.discard()
		att.Status = StatusPassed
		att.DurationMS = msFloat(time.Since(start))
		return att
	}
	att.Artifacts = ev.captureFailure()
	att.Status = StatusFailed
	if firstHard != nil {
		msg := safeErrText(firstHard)
		if msg == "" {
			msg = "步骤 " + firstHardName + " 失败"
		}
		att.Errors = append(att.Errors, msg)
		att.ErrorCode = firstHardCode
		if att.ErrorCode == "" {
			att.ErrorCode = errorCodeOf(firstHard, core.CodeScenarioFailed)
		}
	}
	att.Errors = append(att.Errors, softErrors...)
	att.Error = att.Errors[0]
	if att.ErrorCode == "" {
		if len(softErrors) > 0 {
			att.ErrorCode = core.CodeExpectationFailed
		} else {
			att.ErrorCode = core.CodeScenarioFailed
		}
	}
	att.DurationMS = msFloat(time.Since(start))
	return att
}

// normalizeStepError 把步骤超时/取消映射为稳定错误码（SPEC-074）。
func normalizeStepError(parent, phaseCtx context.Context, stepCtxErr error, err error, name string, timeout time.Duration) error {
	if err == nil {
		return nil
	}
	if parent != nil && parent.Err() != nil {
		if errors.Is(parent.Err(), context.Canceled) {
			return core.NewCanceled("step", name, parent.Err())
		}
		if errors.Is(parent.Err(), context.DeadlineExceeded) {
			return core.NewTimeout("step", name, timeout, timeout)
		}
	}
	if stepCtxErr == nil && phaseCtx != nil {
		stepCtxErr = phaseCtx.Err()
	}
	if stepCtxErr == context.DeadlineExceeded && (core.IsCode(err, core.CodeCanceled) || errors.Is(err, context.DeadlineExceeded)) {
		if core.IsCode(err, core.CodeExpectationFailed) {
			return err
		}
		return core.NewTimeout("step", name, timeout, timeout)
	}
	if stepCtxErr == context.Canceled && (core.IsCode(err, core.CodeCanceled) || errors.Is(err, context.Canceled)) {
		if core.IsCode(err, core.CodeExpectationFailed) {
			return err
		}
		return core.NewCanceled("step", name, context.Canceled)
	}
	return err
}

func buildContextOptions(sc *Scenario, vars map[string]string) (core.ContextOptions, error) {
	cs := sc.Context
	opt := core.ContextOptions{Isolated: true}
	if cs.Viewport != nil {
		vp := *cs.Viewport
		opt.Viewport = &vp
	}
	expand := func(s string) (string, error) {
		if s == "" {
			return "", nil
		}
		return ExpandString(s, vars)
	}
	var err error
	if opt.Locale, err = expand(cs.Locale); err != nil {
		return opt, err
	}
	if opt.TimezoneID, err = expand(cs.TimezoneID); err != nil {
		return opt, err
	}
	if opt.UserAgent, err = expand(cs.UserAgent); err != nil {
		return opt, err
	}
	if opt.AcceptLanguage, err = expand(cs.AcceptLanguage); err != nil {
		return opt, err
	}
	if opt.Platform, err = expand(cs.Platform); err != nil {
		return opt, err
	}
	if opt.ColorScheme, err = expand(cs.ColorScheme); err != nil {
		return opt, err
	}
	if opt.ReducedMotion, err = expand(cs.ReducedMotion); err != nil {
		return opt, err
	}
	if opt.Locale != "" {
		if verr := core.ValidateLocale(opt.Locale); verr != nil {
			return opt, invalid("context.locale 无效：%v", verr)
		}
	}
	if opt.TimezoneID != "" {
		if verr := core.ValidateTimezoneID(opt.TimezoneID); verr != nil {
			return opt, invalid("context.timezone 无效：%v", verr)
		}
	}
	for _, kv := range []struct{ name, val string }{
		{"user_agent", opt.UserAgent}, {"accept_language", opt.AcceptLanguage}, {"platform", opt.Platform},
	} {
		if kv.val != "" {
			if verr := core.ValidateEmulationText(kv.name, kv.val); verr != nil {
				return opt, invalid("context.%s 无效：%v", kv.name, verr)
			}
		}
	}
	if opt.ColorScheme, err = core.NormalizeColorScheme(opt.ColorScheme); err != nil {
		return opt, invalid("context.color_scheme 无效：%v", err)
	}
	if opt.ReducedMotion, err = core.NormalizeReducedMotion(opt.ReducedMotion); err != nil {
		return opt, invalid("context.reduced_motion 无效：%v", err)
	}
	if cs.Geolocation != nil {
		geo := *cs.Geolocation
		opt.Geolocation = &geo
	}
	if cs.CPUThrottlingSet {
		opt.CPUThrottlingRate = cs.CPUThrottlingRate
	}
	if len(cs.Permissions) > 0 {
		perms := make([]core.Permission, 0, len(cs.Permissions))
		for _, p := range cs.Permissions {
			ep, err := ExpandString(p, vars)
			if err != nil {
				return opt, err
			}
			perms = append(perms, core.Permission(ep))
		}
		if _, verr := core.PermissionCDPNames(perms); verr != nil {
			return opt, invalid("context.permissions 无效：%v", verr)
		}
		opt.Permissions = perms
	}
	if cs.StorageState != nil {
		opt.StorageState = cs.StorageState
	}
	if strings.TrimSpace(cs.StorageStatePath) != "" {
		raw, err := ExpandString(cs.StorageStatePath, vars)
		if err != nil {
			return opt, err
		}
		path := raw
		if !filepath.IsAbs(path) && strings.TrimSpace(sc.BaseDir) != "" {
			path = filepath.Join(sc.BaseDir, path)
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			return opt, invalid("context.storage_state 文件不可读：%v", statErr)
		}
		if info.Size() > 4<<20 {
			return opt, invalid("context.storage_state 文件超过 4 MiB 上限")
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return opt, invalid("context.storage_state 读取失败：%v", rerr)
		}
		state, perr := core.ParseStorageState(data, core.StorageStateFormatPlaywright)
		if perr != nil {
			return opt, perr
		}
		opt.StorageState = state
	}
	return opt, nil
}

// MarshalJSONReport 是 report.json 的渲染入口（SPEC-075）。
func (r *RunResult) MarshalJSONReport() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}
