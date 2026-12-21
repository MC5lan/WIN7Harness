package runner

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

// StepResult 是单步执行结果（报告/JSON 使用）。
type StepResult struct {
	Index      int       `json:"index"`
	Name       string    `json:"name"`
	Phase      string    `json:"phase,omitempty"`
	Kind       string    `json:"kind"`
	Action     string    `json:"action,omitempty"`
	Locator    string    `json:"locator,omitempty"`
	Status     string    `json:"status"`
	DurationMS float64   `json:"duration_ms"`
	Error      string    `json:"error,omitempty"`
	ErrorCode  core.Code `json:"error_code,omitempty"`
	Soft       bool      `json:"soft,omitempty"`
	Output     string    `json:"output,omitempty"`
}

type groupOutcome struct {
	steps    []StepResult
	soft     []string
	hardErr  error
	hardCode core.Code
	hardName string
}

type stepRunner struct {
	sc                 *Scenario
	vars               map[string]string
	pg                 core.Page
	owner              core.Context
	defaultStepTimeout time.Duration
}

func stepKind(st Step) string {
	switch {
	case st.HasGoto:
		return "goto"
	case st.HasWait:
		return "wait_ms"
	case st.Action != "":
		return "action"
	case st.Expect != "":
		return "expect"
	case st.Mock != nil:
		return "mock"
	case st.MockClear:
		return "mock_clear"
	case st.Storage != nil:
		return "storage"
	case st.ExpectStorage != nil:
		return "expect_storage"
	default:
		return "unknown"
	}
}

func stepDisplayName(st Step) string {
	if strings.TrimSpace(st.Name) != "" {
		return st.Name
	}
	switch {
	case st.HasGoto:
		return "goto"
	case st.HasWait:
		return fmt.Sprintf("wait %dms", st.WaitMS)
	case st.Action != "":
		return st.Action
	case st.Expect != "":
		return "expect " + st.Expect
	case st.Mock != nil:
		return "mock"
	case st.MockClear:
		return "mock_clear"
	case st.Storage != nil:
		return "storage"
	case st.ExpectStorage != nil:
		return "expect_storage"
	default:
		return "step"
	}
}

func stepActionLabel(st Step) string {
	switch {
	case st.HasGoto:
		return "goto"
	case st.HasWait:
		return "wait"
	case st.Action != "":
		return st.Action
	case st.Expect != "":
		return "expect." + st.Expect
	case st.Mock != nil:
		return "mock"
	case st.MockClear:
		return "mock_clear"
	case st.Storage != nil:
		return "storage"
	case st.ExpectStorage != nil:
		return "expect_storage"
	default:
		return ""
	}
}

func stepLocatorDisplay(st Step) string {
	if st.HasGoto {
		return truncateRunes(redact.URL(st.Goto), 240)
	}
	return truncateRunes(st.Locator, 240)
}

func safeErrText(err error) string {
	if err == nil {
		return ""
	}
	return truncateRunes(redact.Text(err.Error()), 600)
}

func errorCodeOf(err error, fallback core.Code) core.Code {
	if err == nil {
		return ""
	}
	if pe, ok := core.AsPwError(err); ok {
		if pe.Code() != "" {
			return pe.Code()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.CodeTimeout
	}
	if errors.Is(err, context.Canceled) {
		return core.CodeCanceled
	}
	if fallback == "" {
		return core.CodeUnknown
	}
	return fallback
}

// execute 执行单个步骤（SPEC-074）。
func (r *stepRunner) execute(ctx context.Context, st Step, displayName string) (string, error) {
	vars := r.vars
	pg := r.pg
	if st.HasGoto {
		url, err := ExpandString(st.Goto, vars)
		if err != nil {
			return "", err
		}
		if err := pg.Goto(ctx, url, core.GotoOptions{WaitUntil: core.WaitUntilLoad}); err != nil {
			return "", err
		}
		return "已导航到 " + redact.URL(url), nil
	}
	if st.HasWait {
		ms := st.WaitMS
		if ms == 0 {
			return "等待 0 ms", nil
		}
		t := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer t.Stop()
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", core.NewTimeout("wait", "wait_ms", time.Duration(ms)*time.Millisecond, time.Duration(ms)*time.Millisecond)
			}
			return "", core.NewCanceled("wait", "wait_ms", ctx.Err())
		case <-t.C:
			return fmt.Sprintf("等待 %d ms", ms), nil
		}
	}
	if st.Mock != nil {
		return r.execMock(ctx, st)
	}
	if st.MockClear {
		router, ok := r.owner.(core.Router)
		if !ok {
			return "", core.NewUnsupported("mock_clear", "Fetch 路由")
		}
		if err := router.ClearRoutes(ctx); err != nil {
			return "", err
		}
		return "已清空路由规则", nil
	}
	if st.Storage != nil {
		return r.execStorage(ctx, st)
	}
	if st.ExpectStorage != nil {
		return r.execExpectStorage(ctx, st)
	}
	if st.Expect != "" {
		return r.execExpect(ctx, st)
	}
	return r.execAction(ctx, st, displayName)
}

func (r *stepRunner) locator(selector string, nth *int, frame string) (core.Locator, error) {
	s, err := ExpandString(selector, r.vars)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(s) == "" {
		return nil, invalid("步骤缺少 locator")
	}
	var loc core.Locator
	if strings.TrimSpace(frame) != "" {
		fs, ferr := ExpandString(frame, r.vars)
		if ferr != nil {
			return nil, ferr
		}
		loc = r.pg.Frame(fs).Locator(s)
	} else {
		loc = r.pg.Locator(s)
	}
	if nth != nil {
		loc = loc.Nth(*nth)
	}
	return loc, nil
}

func remainingStepTimeout(ctx context.Context, fallback time.Duration) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		rem := time.Until(dl)
		if rem <= 0 {
			return time.Millisecond
		}
		return rem
	}
	return fallback
}

func (r *stepRunner) execAction(ctx context.Context, st Step, displayName string) (string, error) {
	act := strings.ToLower(strings.TrimSpace(st.Action))
	switch act {
	case "upload":
		loc, err := r.locator(st.Locator, st.Nth, st.Frame)
		if err != nil {
			return "", err
		}
		files, err := ExpandAll(st.Files, r.vars)
		if err != nil {
			return "", err
		}
		up, ok := any(r.pg).(core.FileUploader)
		if !ok {
			return "", core.NewUnsupported("upload", "文件上传")
		}
		res, err := up.Upload(ctx, loc, files, core.UploadOptions{
			Timeout:           remainingStepTimeout(ctx, r.defaultStepTimeout),
			MaxFileSize:       st.MaxFileSize,
			AllowedTypes:      st.AllowedTypes,
			AllowedExtensions: st.AllowedExtensions,
			StepName:          displayName,
		})
		if err != nil {
			return "", err
		}
		names := make([]string, 0, len(res.Snapshots))
		for _, snap := range res.Snapshots {
			names = append(names, snap.FileName)
		}
		return fmt.Sprintf("已上传 %d 个文件（%s）", len(names), strings.Join(names, ", ")), nil
	case "download":
		dp, ok := any(r.pg).(core.DownloadPage)
		if !ok {
			return "", core.NewUnsupported("download", "受控下载")
		}
		dir := ""
		if st.Directory != "" {
			var err error
			dir, err = ExpandString(st.Directory, r.vars)
			if err != nil {
				return "", err
			}
		}
		if err := dp.ConfigureDownload(ctx, core.DownloadOptions{Directory: dir}); err != nil {
			return "", err
		}
		if strings.TrimSpace(st.Locator) != "" {
			loc, err := r.locator(st.Locator, st.Nth, st.Frame)
			if err != nil {
				return "", err
			}
			if err := loc.Click(ctx, core.ActionOptions{Timeout: remainingStepTimeout(ctx, r.defaultStepTimeout), StepName: displayName}); err != nil {
				return "", err
			}
		}
		fileName := ""
		if st.FileName != "" {
			var err error
			fileName, err = ExpandString(st.FileName, r.vars)
			if err != nil {
				return "", err
			}
		}
		rec, err := dp.WaitForDownload(ctx, core.DownloadWaitOptions{
			FileName: fileName, Size: st.Size, Timeout: remainingStepTimeout(ctx, r.defaultStepTimeout),
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("下载完成：%s（%d 字节，sha256=%s）", rec.FileName, rec.Size, rec.SHA256), nil
	case "pdf":
		printer, ok := any(r.pg).(core.PDFPrinter)
		if !ok {
			return "", core.NewUnsupported("pdf", "PDF 打印")
		}
		path, err := ExpandString(st.Path, r.vars)
		if err != nil {
			return "", err
		}
		expanded := func(raw string) (string, error) {
			if raw == "" {
				return "", nil
			}
			return ExpandString(raw, r.vars)
		}
		header, err := expanded(st.PDF.HeaderTemplate)
		if err != nil {
			return "", err
		}
		footer, err := expanded(st.PDF.FooterTemplate)
		if err != nil {
			return "", err
		}
		ranges, err := expanded(st.PDF.PageRanges)
		if err != nil {
			return "", err
		}
		frameID, err := expanded(st.PDF.FrameID)
		if err != nil {
			return "", err
		}
		res, err := printer.PrintToPDF(ctx, core.PDFOptions{
			Path: path, FrameID: frameID,
			PaperWidth: st.PDF.PaperWidth, PaperHeight: st.PDF.PaperHeight,
			MarginTop: st.PDF.MarginTop, MarginBottom: st.PDF.MarginBottom,
			MarginLeft: st.PDF.MarginLeft, MarginRight: st.PDF.MarginRight,
			PrintBackground: st.PDF.PrintBackground, DisplayHeaderFooter: st.PDF.DisplayHeaderFooter,
			HeaderTemplate: header, FooterTemplate: footer, PageRanges: ranges,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("PDF 已导出：%s（%d 字节，sha256=%s）", res.Path, res.Size, res.SHA256), nil
	}

	loc, err := r.locator(st.Locator, st.Nth, st.Frame)
	if err != nil {
		return "", err
	}
	opt := core.ActionOptions{
		Timeout:    remainingStepTimeout(ctx, r.defaultStepTimeout),
		Force:      st.Force,
		StepName:   displayName,
		Button:     core.Button(st.Button),
		ClickCount: st.ClickCnt,
	}
	switch act {
	case "click":
		if err := loc.Click(ctx, opt); err != nil {
			return "", err
		}
		return "已点击", nil
	case "fill":
		val, err := ExpandString(st.Value, r.vars)
		if err != nil {
			return "", err
		}
		if err := loc.Fill(ctx, val, opt); err != nil {
			return "", err
		}
		return "已填充", nil
	case "type":
		val, err := ExpandString(st.Value, r.vars)
		if err != nil {
			return "", err
		}
		if err := loc.Type(ctx, val, opt); err != nil {
			return "", err
		}
		return "已输入", nil
	case "press":
		key, err := ExpandString(st.Key, r.vars)
		if err != nil {
			return "", err
		}
		if err := loc.Press(ctx, key, opt); err != nil {
			return "", err
		}
		return "已按键 " + key, nil
	case "select":
		raw := st.Option
		if raw == "" && !st.HasOption {
			raw = st.Value
		}
		val, err := ExpandString(raw, r.vars)
		if err != nil {
			return "", err
		}
		sel := core.SelectOptions{}
		switch st.SelectBy {
		case "label":
			sel.Labels = []string{val}
		case "index":
			n, perr := strconv.Atoi(strings.TrimSpace(val))
			if perr != nil || n < 0 {
				return "", invalid("select_by=index 索引必须是整数")
			}
			sel.Indexes = []int{n}
		default:
			sel.Values = []string{val}
		}
		if err := loc.Select(ctx, sel, opt); err != nil {
			return "", err
		}
		return "已选择选项", nil
	case "check":
		if err := loc.Check(ctx, opt); err != nil {
			return "", err
		}
		return "已勾选", nil
	case "uncheck":
		if err := loc.Uncheck(ctx, opt); err != nil {
			return "", err
		}
		return "已取消勾选", nil
	case "hover":
		if err := loc.Hover(ctx, opt); err != nil {
			return "", err
		}
		return "已悬停", nil
	case "focus":
		if err := loc.Focus(ctx, opt); err != nil {
			return "", err
		}
		return "已聚焦", nil
	case "scroll":
		if err := loc.Scroll(ctx, core.ScrollOptions{Direction: core.ScrollDirection(st.Direction), Amount: st.Amount}, opt); err != nil {
			return "", err
		}
		return "已滚动 " + st.Direction, nil
	case "wait":
		if err := loc.Wait(ctx, core.WaitState(st.State), opt); err != nil {
			return "", err
		}
		return "等待条件已满足：" + st.State, nil
	default:
		return "", invalid("不支持的动作 %q", st.Action)
	}
}

func (r *stepRunner) execExpect(ctx context.Context, st Step) (string, error) {
	locator := st.Locator
	if st.Expect != "url" && strings.TrimSpace(locator) != "" {
		var err error
		locator, err = ExpandString(locator, r.vars)
		if err != nil {
			return "", err
		}
	}
	value, err := ExpandString(st.Value, r.vars)
	if err != nil {
		return "", err
	}
	attr, err := ExpandString(st.Attribute, r.vars)
	if err != nil {
		return "", err
	}
	opt := ExpectOptions{
		Kind:      st.Expect,
		Locator:   locator,
		Frame:     st.Frame,
		Nth:       st.Nth,
		Value:     value,
		HasValue:  st.HasValue,
		Attribute: attr,
		Count:     st.Count,
		HasCount:  st.HasCount,
		Match:     st.Match,
		// 未指定 timeout_ms 时由 EvaluateExpectation 使用默认 5s；
		// 不占用整个步骤剩余预算，避免步骤 deadline 与断言 deadline 竞争。
		Timeout: 0,
	}
	if st.Timeout > 0 {
		opt.Timeout = time.Duration(st.Timeout) * time.Millisecond
	}
	if err := EvaluateExpectation(ctx, r.pg, opt); err != nil {
		return "", err
	}
	return "断言通过：" + st.Expect, nil
}

func expandRule(rule core.RouteRule, vars map[string]string) (core.RouteRule, error) {
	out := rule
	var err error
	if out.Pattern, err = ExpandString(rule.Pattern, vars); err != nil {
		return out, err
	}
	if out.Method, err = ExpandString(rule.Method, vars); err != nil {
		return out, err
	}
	if out.ResourceType, err = ExpandString(rule.ResourceType, vars); err != nil {
		return out, err
	}
	if rule.Fulfill != nil {
		f := *rule.Fulfill
		body, err := ExpandString(string(f.Body), vars)
		if err != nil {
			return out, err
		}
		f.Body = []byte(body)
		if f.ContentType, err = ExpandString(f.ContentType, vars); err != nil {
			return out, err
		}
		hdrs := make([]core.HARNameValue, len(f.Headers))
		for i, h := range f.Headers {
			name, err := ExpandString(h.Name, vars)
			if err != nil {
				return out, err
			}
			val, err := ExpandString(h.Value, vars)
			if err != nil {
				return out, err
			}
			hdrs[i] = core.HARNameValue{Name: name, Value: val}
		}
		f.Headers = hdrs
		out.Fulfill = &f
	}
	if rule.Rewrite != nil {
		rw := *rule.Rewrite
		if rw.URL, err = ExpandString(rw.URL, vars); err != nil {
			return out, err
		}
		if rw.Method, err = ExpandString(rw.Method, vars); err != nil {
			return out, err
		}
		if rw.PostData, err = ExpandString(rw.PostData, vars); err != nil {
			return out, err
		}
		hdrs := make([]core.HARNameValue, len(rw.Headers))
		for i, h := range rw.Headers {
			name, err := ExpandString(h.Name, vars)
			if err != nil {
				return out, err
			}
			val, err := ExpandString(h.Value, vars)
			if err != nil {
				return out, err
			}
			hdrs[i] = core.HARNameValue{Name: name, Value: val}
		}
		rw.Headers = hdrs
		out.Rewrite = &rw
	}
	norm, err := out.Normalize()
	if err != nil {
		return out, err
	}
	return norm, nil
}

func (r *stepRunner) execMock(ctx context.Context, st Step) (string, error) {
	router, ok := r.owner.(core.Router)
	if !ok {
		return "", core.NewUnsupported("mock", "Fetch 路由")
	}
	rule, err := expandRule(st.Mock.Rule, r.vars)
	if err != nil {
		return "", err
	}
	if err := router.AddRoute(ctx, rule); err != nil {
		return "", err
	}
	return fmt.Sprintf("已注册 mock 规则：%s -> %s", truncateRunes(redact.URL(rule.Pattern), 200), rule.Action), nil
}

func (r *stepRunner) execStorage(ctx context.Context, st Step) (string, error) {
	web, ok := any(r.pg).(core.WebStoragePage)
	if !ok {
		return "", core.NewUnsupported("storage", "WebStorage 读写")
	}
	ss := st.Storage
	if ss.ClearLocal {
		if err := web.ClearLocalStorage(ctx); err != nil {
			return "", err
		}
	}
	if ss.ClearSession {
		if err := web.ClearSessionStorage(ctx); err != nil {
			return "", err
		}
	}
	localRemove, err := ExpandAll(ss.LocalRemove, r.vars)
	if err != nil {
		return "", err
	}
	for _, k := range localRemove {
		if err := web.RemoveLocalStorage(ctx, k); err != nil {
			return "", err
		}
	}
	sessionRemove, err := ExpandAll(ss.SessionRemove, r.vars)
	if err != nil {
		return "", err
	}
	for _, k := range sessionRemove {
		if err := web.RemoveSessionStorage(ctx, k); err != nil {
			return "", err
		}
	}
	localSet, err := ExpandMap(ss.LocalSet, r.vars)
	if err != nil {
		return "", err
	}
	for k, v := range localSet {
		if err := web.SetLocalStorage(ctx, k, v); err != nil {
			return "", err
		}
	}
	sessionSet, err := ExpandMap(ss.SessionSet, r.vars)
	if err != nil {
		return "", err
	}
	for k, v := range sessionSet {
		if err := web.SetSessionStorage(ctx, k, v); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("存储操作完成：local+%d/session+%d", len(localSet), len(sessionSet)), nil
}

func storageMap(items []core.KeyValue) map[string]string {
	out := make(map[string]string, len(items))
	for _, it := range items {
		out[it.Name] = it.Value
	}
	return out
}

func (r *stepRunner) execExpectStorage(ctx context.Context, st Step) (string, error) {
	web, ok := any(r.pg).(core.WebStoragePage)
	if !ok {
		return "", core.NewUnsupported("expect_storage", "WebStorage 读写")
	}
	es := st.ExpectStorage
	var failures []string
	checkKind := func(kind string, want map[string]string, absent []string, get func(context.Context) ([]core.KeyValue, error)) error {
		expWant, err := ExpandMap(want, r.vars)
		if err != nil {
			return err
		}
		expAbsent, err := ExpandAll(absent, r.vars)
		if err != nil {
			return err
		}
		if len(expWant) == 0 && len(expAbsent) == 0 {
			return nil
		}
		items, err := get(ctx)
		if err != nil {
			return err
		}
		got := storageMap(items)
		for k, wantV := range expWant {
			gotV, ok := got[k]
			if !ok || gotV != wantV {
				// 不输出实际/期望值，避免凭据进入报告。
				failures = append(failures, fmt.Sprintf("%sStorage 键 %q 不匹配或缺失", kind, k))
			}
		}
		for _, k := range expAbsent {
			if _, ok := got[k]; ok {
				failures = append(failures, fmt.Sprintf("%sStorage 键 %q 仍存在", kind, k))
			}
		}
		return nil
	}
	if err := checkKind("local", es.Local, es.AbsentLocal, web.LocalStorage); err != nil {
		return "", err
	}
	if err := checkKind("session", es.Session, es.AbsentSession, web.SessionStorage); err != nil {
		return "", err
	}
	if len(failures) > 0 {
		return "", core.NewExpectationFailed("expect_storage", strings.Join(failures, "；"), nil)
	}
	return "存储断言通过", nil
}
