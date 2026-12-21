package runner

import (
	"strconv"
	"strings"

	"win7harness/internal/browser/core"
)

// Validate 校验场景模型（SPEC-073）。解析后的 Load 会自动调用，直接构造的
// Scenario 在 Run 前也会再校验一遍。
func Validate(sc *Scenario) error {
	if sc == nil {
		return invalid("场景为空")
	}
	if strings.TrimSpace(sc.Name) == "" {
		return invalid("scenario.name 必填")
	}
	if sc.TimeoutMS < 0 || sc.TimeoutMS > 3600000 {
		return invalid("scenario.timeout_ms 超出范围")
	}
	if sc.Retries < 0 || sc.Retries > 10 {
		return invalid("scenario.retries 必须在 0..10 之间")
	}
	for i := range sc.Tags {
		sc.Tags[i] = strings.TrimSpace(sc.Tags[i])
	}
	if err := validateContextSpec(sc.Context); err != nil {
		return err
	}
	for _, group := range []struct {
		name  string
		steps []Step
	}{{"setup", sc.Setup}, {"steps", sc.Steps}, {"teardown", sc.Teardown}} {
		for i := range group.steps {
			if err := validateStep(&group.steps[i], group.name, i); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateContextSpec(cs ContextSpec) error {
	if cs.Viewport != nil {
		if _, err := core.NormalizeViewport(cs.Viewport); err != nil {
			return invalid("context.viewport 无效：%v", err)
		}
	}
	if cs.ColorScheme != "" {
		if _, err := core.NormalizeColorScheme(cs.ColorScheme); err != nil {
			return invalid("context.color_scheme 无效：%v", err)
		}
	}
	if cs.ReducedMotion != "" {
		if _, err := core.NormalizeReducedMotion(cs.ReducedMotion); err != nil {
			return invalid("context.reduced_motion 无效：%v", err)
		}
	}
	if len(cs.Permissions) > 0 {
		perms := make([]core.Permission, 0, len(cs.Permissions))
		for _, p := range cs.Permissions {
			perms = append(perms, core.Permission(p))
		}
		if _, err := core.PermissionCDPNames(perms); err != nil {
			return invalid("context.permissions 无效：%v", err)
		}
	}
	if err := core.ValidateGeolocation(cs.Geolocation); err != nil {
		return invalid("context.geolocation 无效：%v", err)
	}
	if cs.CPUThrottlingSet {
		if err := core.ValidateCPUThrottlingRate(cs.CPUThrottlingRate); err != nil {
			return invalid("context.cpu_throttling_rate 无效：%v", err)
		}
	}
	return nil
}

func stepPath(group string, i int, st *Step) string {
	if st.Name != "" {
		return group + "[" + strconv.Itoa(i) + "](" + st.Name + ")"
	}
	return group + "[" + strconv.Itoa(i) + "]"
}

func validateStep(st *Step, group string, i int) error {
	path := stepPath(group, i, st)
	if st.Timeout < 0 || st.Timeout > 3600000 {
		return invalid("%s.timeout_ms 超出范围", path)
	}
	primaries := 0
	if st.HasGoto {
		primaries++
	}
	if st.HasWait {
		primaries++
	}
	if st.Action != "" {
		primaries++
	}
	if st.Expect != "" {
		primaries++
	}
	if st.Mock != nil {
		primaries++
	}
	if st.MockClear {
		primaries++
	}
	if st.Storage != nil {
		primaries++
	}
	if st.ExpectStorage != nil {
		primaries++
	}
	if primaries != 1 {
		return invalid("%s 必须且只能指定一种步骤类型（goto/action/wait/expect/mock/mock_clear/storage/expect_storage）", path)
	}
	isExpectLike := st.Expect != "" || st.ExpectStorage != nil
	if st.Soft && !isExpectLike {
		return invalid("%s.soft 仅允许用于 expect / expect_storage 断言步骤", path)
	}
	if st.Frame != "" {
		if st.HasGoto || st.HasWait || st.Mock != nil || st.MockClear || st.Storage != nil || st.ExpectStorage != nil || st.Expect == "url" || st.Action == "pdf" {
			return invalid("%s.frame 仅支持 locator 动作/断言步骤", path)
		}
	}
	if st.HasGoto {
		if strings.TrimSpace(st.Goto) == "" {
			return invalid("%s.goto 不能为空", path)
		}
		return nil
	}
	if st.HasWait {
		return nil
	}
	if st.Mock != nil || st.MockClear || st.Storage != nil {
		return nil
	}
	if st.ExpectStorage != nil {
		if len(st.ExpectStorage.Local) == 0 && len(st.ExpectStorage.Session) == 0 &&
			len(st.ExpectStorage.AbsentLocal) == 0 && len(st.ExpectStorage.AbsentSession) == 0 {
			return invalid("%s.expect_storage 至少需要 local/session/absent_local/absent_session 之一", path)
		}
		return nil
	}
	if st.Expect != "" {
		return validateExpectStep(st, path)
	}
	return validateActionStep(st, path)
}

func validateNth(st *Step) error {
	return nil // 任意整数均允许；负数由 Locator.Nth 语义解释
}

func validateExpectStep(st *Step, path string) error {
	kind := strings.ToLower(strings.TrimSpace(st.Expect))
	st.Expect = kind
	mode := strings.ToLower(strings.TrimSpace(st.Match))
	if mode == "" {
		mode = "exact"
	}
	switch mode {
	case "exact", "contains", "regex":
	default:
		return invalid("%s.match 不支持 %q（支持 exact/contains/regex）", path, mode)
	}
	st.Match = mode
	switch kind {
	case "visible", "hidden", "attached", "detached":
		if strings.TrimSpace(st.Locator) == "" {
			return invalid("%s 的 %s 断言需要 locator", path, kind)
		}
		if mode != "exact" {
			return invalid("%s 的 %s 断言不支持 match", path, kind)
		}
		return validateNth(st)
	case "url":
		if strings.TrimSpace(st.Locator) != "" || st.Nth != nil {
			return invalid("%s 的 url 断言不接受 locator/nth", path)
		}
		if !st.HasValue {
			return invalid("%s 的 url 断言需要 value", path)
		}
		return nil
	case "count":
		if strings.TrimSpace(st.Locator) == "" {
			return invalid("%s 的 count 断言需要 locator", path)
		}
		if mode != "exact" {
			return invalid("%s 的 count 断言只支持 match=exact", path)
		}
		if !st.HasCount && st.HasValue {
			n, err := strconv.Atoi(strings.TrimSpace(st.Value))
			if err != nil || n < 0 {
				return invalid("%s 的 count 断言 value 必须是非负整数", path)
			}
			st.Count = n
			st.HasCount = true
			st.HasValue = false
		}
		if !st.HasCount {
			return invalid("%s 的 count 断言需要 count", path)
		}
		return validateNth(st)
	case "text", "value":
		if strings.TrimSpace(st.Locator) == "" {
			return invalid("%s 的 %s 断言需要 locator", path, kind)
		}
		if !st.HasValue {
			return invalid("%s 的 %s 断言需要 value", path, kind)
		}
		if kind == "value" && mode == "regex" {
			// regex 允许；value 模式不限制。
		}
		return validateNth(st)
	case "attribute":
		if strings.TrimSpace(st.Locator) == "" {
			return invalid("%s 的 attribute 断言需要 locator", path)
		}
		if strings.TrimSpace(st.Attribute) == "" {
			return invalid("%s 的 attribute 断言需要 attribute 名称", path)
		}
		if !st.HasValue {
			return invalid("%s 的 attribute 断言需要 value", path)
		}
		return validateNth(st)
	default:
		return invalid("%s 不支持的 expect 类型 %q（支持 visible/hidden/text/url/count/value/attribute）", path, kind)
	}
}

func validateActionStep(st *Step, path string) error {
	act := strings.ToLower(strings.TrimSpace(st.Action))
	st.Action = act
	needLocator := func() error {
		if strings.TrimSpace(st.Locator) == "" {
			return invalid("%s 的 action=%s 需要 locator", path, act)
		}
		return validateNth(st)
	}
	switch act {
	case "click":
		if err := needLocator(); err != nil {
			return err
		}
		if st.Button != "" && st.Button != "left" && st.Button != "right" && st.Button != "middle" {
			return invalid("%s.button 不支持 %q", path, st.Button)
		}
		return nil
	case "fill", "type":
		return needLocator()
	case "press":
		if err := needLocator(); err != nil {
			return err
		}
		if strings.TrimSpace(st.Key) == "" {
			return invalid("%s 的 action=press 需要 key", path)
		}
		return nil
	case "select":
		if err := needLocator(); err != nil {
			return err
		}
		by := strings.ToLower(strings.TrimSpace(st.SelectBy))
		if by == "" {
			by = "value"
		}
		st.SelectBy = by
		switch by {
		case "value", "label":
			if !st.HasOption && !st.HasValue {
				return invalid("%s 的 action=select 需要 option 或 value", path)
			}
			if !st.HasOption {
				st.Option = st.Value
				st.HasOption = true
			}
		case "index":
			if !st.HasOption && !st.HasValue {
				return invalid("%s 的 action=select(select_by=index) 需要 option 或 value 作为索引", path)
			}
			raw := st.Option
			if !st.HasOption {
				raw = st.Value
			}
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || n < 0 {
				return invalid("%s 的 select_by=index 索引必须是非负整数", path)
			}
			st.Option = strconv.Itoa(n)
			st.HasOption = true
		default:
			return invalid("%s.select_by 不支持 %q（支持 value/label/index）", path, by)
		}
		return nil
	case "check", "uncheck", "hover", "focus":
		return needLocator()
	case "scroll":
		if err := needLocator(); err != nil {
			return err
		}
		dir := strings.ToLower(strings.TrimSpace(st.Direction))
		if dir == "" {
			dir = "down"
		}
		switch dir {
		case "down", "up", "top", "bottom":
		default:
			return invalid("%s.direction 不支持 %q（支持 down/up/top/bottom）", path, dir)
		}
		st.Direction = dir
		return nil
	case "wait":
		if err := needLocator(); err != nil {
			return err
		}
		state := strings.ToLower(strings.TrimSpace(st.State))
		if state == "" {
			state = "visible"
		}
		switch state {
		case "visible", "hidden", "attached", "detached":
		default:
			return invalid("%s.state 不支持 %q（支持 visible/hidden/attached/detached）", path, state)
		}
		st.State = state
		return nil
	case "upload":
		if err := needLocator(); err != nil {
			return err
		}
		if len(st.Files) == 0 {
			return invalid("%s 的 action=upload 需要 files（至少一个文件）", path)
		}
		for _, f := range st.Files {
			if strings.TrimSpace(f) == "" {
				return invalid("%s.files 不能包含空路径", path)
			}
		}
		return nil
	case "download":
		return validateNth(st)
	case "pdf":
		if strings.TrimSpace(st.Path) == "" {
			return invalid("%s 的 action=pdf 需要 path", path)
		}
		opt := core.PDFOptions{
			Path: st.Path, FrameID: st.PDF.FrameID,
			PaperWidth: st.PDF.PaperWidth, PaperHeight: st.PDF.PaperHeight,
			MarginTop: st.PDF.MarginTop, MarginBottom: st.PDF.MarginBottom,
			MarginLeft: st.PDF.MarginLeft, MarginRight: st.PDF.MarginRight,
			PrintBackground: st.PDF.PrintBackground, DisplayHeaderFooter: st.PDF.DisplayHeaderFooter,
			HeaderTemplate: st.PDF.HeaderTemplate, FooterTemplate: st.PDF.FooterTemplate,
			PageRanges: st.PDF.PageRanges,
		}
		if _, err := opt.Normalize(); err != nil {
			return invalid("%s PDF 参数无效：%v", path, err)
		}
		return nil
	default:
		return invalid("%s 不支持的 action %q（支持 click/fill/type/press/select/check/uncheck/hover/focus/scroll/wait/upload/download/pdf）", path, st.Action)
	}
}
