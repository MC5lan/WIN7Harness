package page

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/locator"
)

// perform 实现 SPEC-022 的两段等待：
//  1. 等选择器出现（LocatorTimeout）；
//  2. 等 actionability 满足（ActionTimeout），每轮重新解析并检查六条件。
//
// fn 在条件满足后执行具体动作；返回可重试错误（not_visible/blocked）时继续等待。
func (l *Locator) perform(ctx context.Context, op string, act core.ActionOptions, req locator.Requirement, fn func(context.Context, locatorRoute, locator.Spec, int, locator.Match) error) error {
	start := time.Now()
	obs := l.page.engine.opts.Observer
	ev := core.ActionEvent{
		Phase:    core.PhaseActionStart,
		Action:   op,
		StepName: act.StepName,
		Selector: l.raw,
		TargetID: l.page.target.ID,
		PageID:   l.page.target.ID,
		Meta:     act.Meta,
	}
	started := false
	err := l.doPerform(ctx, op, act, req, fn, func(route locatorRoute) {
		ev.TargetID, ev.FrameID = route.targetID, route.frameID
		obs.OnAction(ev)
		started = true
	})
	if !started {
		obs.OnAction(ev)
	}
	ev.Phase = core.PhaseActionEnd
	ev.Duration = time.Since(start)
	if pe, ok := core.AsPwError(err); ok {
		ev.ErrorCode = pe.Code()
	} else if err != nil {
		ev.ErrorCode = core.CodeUnknown
	}
	obs.OnAction(ev)
	if err != nil && !act.SkipFailureArtifacts {
		// 只对最终失败抓一次；select 试探等中间失败必须传 SkipFailureArtifacts。
		err = l.page.withFailureArtifacts(op, l.raw, err)
	}
	return err
}

func (l *Locator) doPerform(ctx context.Context, op string, act core.ActionOptions, req locator.Requirement, fn func(context.Context, locatorRoute, locator.Spec, int, locator.Match) error, onRoute func(locatorRoute)) error {
	if err := l.page.checkOpen(op); err != nil {
		return err
	}
	if err := l.checkScopeSupport(op); err != nil {
		return err
	}
	sel, err := l.parse()
	if err != nil {
		return err
	}
	spec := locator.SpecOf(sel)

	// 显式 Timeout 是本次动作的**总预算**（两阶段共享）；零值才按引擎的
	// LocatorTimeout / ActionTimeout 分阶段计时（保持旧行为）。
	start := time.Now()
	sharedDeadline := time.Time{}
	if act.Timeout > 0 {
		sharedDeadline = start.Add(act.Timeout)
	}
	locateBudget := l.page.engine.opts.Timeouts.Locator
	if act.Timeout > 0 {
		locateBudget = act.Timeout
	}
	actionBudget := l.page.engine.opts.Timeouts.Action
	if act.Timeout > 0 {
		actionBudget = act.Timeout
	}
	// remaining 返回该阶段还剩多少预算（共享 deadline 优先）。
	remaining := func(phaseStart time.Time, budget time.Duration) time.Duration {
		if !sharedDeadline.IsZero() {
			return time.Until(sharedDeadline)
		}
		return budget - time.Since(phaseStart)
	}

	// 阶段一：等元素出现。
	locateStart := start
	route, err := l.resolveRoute(ctx, &spec, locateBudget)
	if err != nil {
		return err
	}
	onRoute(route)
	var lastErr error = core.NewNotVisible(op, l.raw, "未找到匹配元素")
	for {
		if err := ctx.Err(); err != nil {
			return core.NewCanceled(op, l.raw, err)
		}
		res, ferr := locator.FindAll(ctx, route.evaluator, spec)
		if ferr != nil {
			if code := coreErrCode(ferr); code == core.CodeInvalidSelector {
				return ferr
			}
			lastErr = ferr
		} else if len(res.Matches) > 0 {
			if serr := l.strictError(op, res.Matches); serr != nil {
				return serr
			}
			break
		}
		rem := remaining(locateStart, locateBudget)
		if rem <= 0 {
			te := core.NewTimeout(op, l.raw, time.Since(start), locateBudget)
			te.Cause = lastErr
			return te
		}
		if err := sleepCtx(ctx, clampSleep(locator.PollInterval(0), rem)); err != nil {
			return core.NewCanceled(op, l.raw, err)
		}
	}

	// 阶段二：等 actionability（共享同一份总预算）。
	actionStart := time.Now()
	var (
		attempt  int
		lastRect *locator.Rect
		lastFail error
	)
	for {
		if err := ctx.Err(); err != nil {
			return core.NewCanceled(op, l.raw, err)
		}
		res, ferr := locator.FindAll(ctx, route.evaluator, spec)
		if ferr != nil {
			if code := coreErrCode(ferr); code == core.CodeInvalidSelector {
				return ferr
			}
			lastFail = ferr
		} else if len(res.Matches) == 0 {
			return core.NewDetached(op, l.raw, "元素在等待期间被移除")
		} else {
			if serr := l.strictError(op, res.Matches); serr != nil {
				return serr
			}
			m, picked := l.pickMatch(res.Matches)
			if !picked {
				return core.NewDetached(op, l.raw, "收窄后的序号超出匹配范围")
			}
			st := locator.StateFromMatch(m)
			if lastRect != nil && locator.SameRect(*lastRect, m.Rect, 1) {
				st.Stable = true
			}
			r := m.Rect
			lastRect = &r

			ok, reason, detail := locator.Check(st, req)
			if ok {
				// 动作前滚动到视口中心（SPEC-022 AC-5）；读操作跳过滚动。
				if !req.SkipScroll {
					if err := route.scrollOwners(ctx); err != nil {
						return err
					}
					if rect, serr := locator.ScrollIntoView(ctx, route.evaluator, spec, m.Index); serr == nil {
						m.Rect = rect
					}
				}
				if err := fn(ctx, route, spec, m.Index, m); err != nil {
					if retryable(err) {
						lastFail = err
					} else {
						return err
					}
				} else {
					return nil
				}
			} else {
				lastFail = actionabilityError(op, l.raw, reason, detail)
			}
		}
		rem := remaining(actionStart, actionBudget)
		if rem <= 0 {
			if lastFail != nil {
				return lastFail
			}
			return core.NewTimeout(op, l.raw, time.Since(start), actionBudget)
		}
		attempt++
		if err := sleepCtx(ctx, clampSleep(locator.PollInterval(attempt-1), rem)); err != nil {
			return core.NewCanceled(op, l.raw, err)
		}
	}
}

// clampSleep 把轮询间隔夹到剩余预算内，避免"最后一睡"越过总 deadline。
func clampSleep(interval, remaining time.Duration) time.Duration {
	if remaining > 0 && interval > remaining {
		return remaining
	}
	return interval
}

// strictError 在多匹配且未收窄时返回带数量与首个匹配外框的严格模式错误。
func (l *Locator) strictError(op string, matches []locator.Match) error {
	if l.narrowed || len(matches) <= 1 {
		return nil
	}
	pe := core.NewStrictMode(op, l.raw, len(matches))
	first := matches[0]
	pe.Cause = fmt.Errorf("选择器命中 %d 个元素，首个匹配：<%s> %q rect=(%.0f,%.0f,%.0f,%.0f)",
		len(matches), first.Tag, clipText(first.Text, 40), first.Rect.X, first.Rect.Y, first.Rect.W, first.Rect.H)
	return pe
}

func (l *Locator) pickMatch(matches []locator.Match) (locator.Match, bool) {
	if !l.narrowed {
		if len(matches) == 0 {
			return locator.Match{}, false
		}
		return matches[0], true
	}
	idx := l.index
	if idx < 0 {
		idx = len(matches) + idx
	}
	if idx < 0 || idx >= len(matches) {
		return locator.Match{}, false
	}
	return matches[idx], true
}

func (l *Locator) pickIndex(n int) int {
	if !l.narrowed {
		if n == 0 {
			return -1
		}
		return 0
	}
	idx := l.index
	if idx < 0 {
		idx = n + idx
	}
	if idx < 0 || idx >= n {
		return -1
	}
	return idx
}

func actionabilityError(op, selector string, reason locator.Condition, detail string) error {
	switch reason {
	case locator.CondAttached:
		return core.NewDetached(op, selector, detail)
	case locator.CondReceivesEvents:
		return core.NewBlocked(op, selector, strings.TrimPrefix(detail, "被 "))
	default:
		return core.NewNotVisible(op, selector, detail)
	}
}

func retryable(err error) bool {
	if core.IsCode(err, core.CodeNotVisible) || core.IsCode(err, core.CodeBlocked) {
		return true
	}
	var marked interface{ RetryableAction() bool }
	return errors.As(err, &marked) && marked.RetryableAction()
}

// clickError 区分"页面/连接已消失"与"输入通道故障"。
//
// 前者不能再等（直接 detached）；其余错误原样返回，既不伪装成 detached，
// 也不做无差别重试（避免把真实故障拖成超时）。
func clickError(err error, selector string) error {
	if pe, ok := core.AsPwError(err); ok {
		return pe
	}
	msg := err.Error()
	if strings.Contains(msg, "连接已关闭") || strings.Contains(msg, "Target closed") || strings.Contains(msg, "target closed") {
		return core.NewDetached("click", selector, msg)
	}
	return err
}

func coreErrCode(err error) core.Code {
	if pe, ok := core.AsPwError(err); ok {
		return pe.Code()
	}
	return core.CodeUnknown
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Click 执行带变体的点击（SPEC-023）。
func (l *Locator) Click(ctx context.Context, opt core.ActionOptions) error {
	return l.perform(ctx, "click", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		x, y, rect, err := locator.Center(ctx, route.evaluator, spec, idx, opt.Position)
		if err != nil {
			return err
		}
		m.Rect = rect
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return err
		}
		if err := l.page.clickPoint(ctx, x, y, opt); err != nil {
			return clickError(err, l.raw)
		}
		return nil
	})
}

// Fill 清空并写入（focus → 全选 → insertText → change）。
func (l *Locator) Fill(ctx context.Context, value string, opt core.ActionOptions) error {
	return l.perform(ctx, "fill", opt, locator.Requirement{Editable: true, Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if err := locator.PrepareFill(ctx, route.evaluator, spec, idx); err != nil {
			return err
		}
		if value == "" {
			if err := locator.SetEmpty(ctx, route.evaluator, spec, idx); err != nil {
				return err
			}
		} else if err := l.page.conn.Call(ctx, "Input.insertText", map[string]interface{}{"text": value}, nil); err != nil {
			return err
		}
		return locator.Fire(ctx, route.evaluator, spec, idx, "change")
	})
}

// Type 逐字符输入（Input.dispatchKeyEvent，不退化为 insertText）。
func (l *Locator) Type(ctx context.Context, text string, opt core.ActionOptions) error {
	return l.perform(ctx, "type", opt, locator.Requirement{Editable: true, Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if err := locator.KeyTarget(ctx, route.evaluator, spec, idx); err != nil {
			return err
		}
		delay := opt.Delay
		if delay < 0 {
			delay = 0
		}
		for _, r := range text {
			if err := l.page.dispatchKeyChord(ctx, keyChordForChar(r), delay); err != nil {
				return err
			}
		}
		return locator.Fire(ctx, route.evaluator, spec, idx, "change")
	})
}

// Press 发送组合键（Control+A）。
func (l *Locator) Press(ctx context.Context, key string, opt core.ActionOptions) error {
	return l.perform(ctx, "press", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if err := locator.KeyTarget(ctx, route.evaluator, spec, idx); err != nil {
			return err
		}
		chord, err := parseKeyChord(key, opt.Modifiers)
		if err != nil {
			return err
		}
		return l.page.dispatchKeyChord(ctx, chord, opt.Delay)
	})
}

// Select 选中 option（Values/Labels/Indexes 三选一）。
func (l *Locator) Select(ctx context.Context, sel core.SelectOptions, opt core.ActionOptions) error {
	groups := 0
	if len(sel.Values) > 0 {
		groups++
	}
	if len(sel.Labels) > 0 {
		groups++
	}
	if len(sel.Indexes) > 0 {
		groups++
	}
	if groups == 0 {
		return core.NewInvalidSelector("select", l.raw, "未指定选中目标")
	}
	if groups > 1 {
		return core.NewInvalidSelector("select", l.raw, "Values/Labels/Indexes 只能指定一种")
	}
	return l.perform(ctx, "select", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if len(sel.Values) > 0 {
			for _, v := range sel.Values {
				if _, _, err := locator.SelectBy(ctx, route.evaluator, spec, idx, "value", v); err != nil {
					return err
				}
			}
			return nil
		}
		if len(sel.Labels) > 0 {
			for _, v := range sel.Labels {
				if _, _, err := locator.SelectBy(ctx, route.evaluator, spec, idx, "label", v); err != nil {
					return err
				}
			}
			return nil
		}
		for _, i := range sel.Indexes {
			if _, _, err := locator.SelectBy(ctx, route.evaluator, spec, idx, "index", fmt.Sprint(i)); err != nil {
				return err
			}
		}
		return nil
	})
}

// SelectLegacyText 仅供 browser_act 兼容旧 select 语义。
//
// 与 Locator.Select 的 Playwright 精确匹配契约不同：它按 option 文档顺序
// 单次遍历，依次比较 trim(text)、value、text 子串，首个匹配即选中。
func (l *Locator) SelectLegacyText(ctx context.Context, text string, opt core.ActionOptions) error {
	return l.perform(ctx, "select", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		_, _, err := locator.SelectBy(ctx, route.evaluator, spec, idx, "legacy", text)
		return err
	})
}

// Check 幂等勾选：已勾选时不产生 change 事件（SPEC-023 AC-9）。
func (l *Locator) Check(ctx context.Context, opt core.ActionOptions) error {
	return l.setChecked(ctx, true, opt)
}

// Uncheck 幂等取消勾选。
func (l *Locator) Uncheck(ctx context.Context, opt core.ActionOptions) error {
	return l.setChecked(ctx, false, opt)
}

func (l *Locator) setChecked(ctx context.Context, want bool, opt core.ActionOptions) error {
	op := "check"
	if !want {
		op = "uncheck"
	}
	return l.perform(ctx, op, opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		cur, err := locator.CheckedState(ctx, route.evaluator, spec, idx)
		if err != nil {
			return err
		}
		if cur == want {
			return nil
		}
		x, y, _, err := locator.Center(ctx, route.evaluator, spec, idx, nil)
		if err != nil {
			return err
		}
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return err
		}
		return l.page.clickPoint(ctx, x, y, core.ActionOptions{})
	})
}

// Hover 把鼠标移动到元素中心。
func (l *Locator) Hover(ctx context.Context, opt core.ActionOptions) error {
	return l.perform(ctx, "hover", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		x, y, _, err := locator.Center(ctx, route.evaluator, spec, idx, opt.Position)
		if err != nil {
			return err
		}
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return err
		}
		return l.page.conn.Call(ctx, "Input.dispatchMouseEvent", map[string]interface{}{
			"type": "mouseMoved", "x": x, "y": y, "button": "none", "clickCount": 0,
			"modifiers": modifierMask(opt.Modifiers),
		}, nil)
	})
}

// Focus 聚焦元素。
func (l *Locator) Focus(ctx context.Context, opt core.ActionOptions) error {
	return l.perform(ctx, "focus", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		return locator.Focus(ctx, route.evaluator, spec, idx)
	})
}

// Scroll 滚动目标元素自身（容器/可滚动区域）。
//
// 只要求 attached：禁用控件、隐藏容器同样可以滚动，且不需要走遮挡检查。
func (l *Locator) Scroll(ctx context.Context, opt core.ScrollOptions, act core.ActionOptions) error {
	switch opt.Direction {
	case "", core.ScrollDown, core.ScrollUp, core.ScrollTop, core.ScrollBottom:
	default:
		return core.NewInvalidSelector("scroll", l.raw, "未知滚动方向 "+string(opt.Direction))
	}
	dir := string(opt.Direction)
	if dir == "" {
		dir = string(core.ScrollDown)
	}
	return l.perform(ctx, "scroll", act, locator.Requirement{AttachedOnly: true}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		amount := opt.Amount
		if amount <= 0 {
			amount = 600
		}
		return locator.ScrollElement(ctx, route.evaluator, spec, idx, dir, amount)
	})
}

// Wait 等待元素进入指定状态。
func (l *Locator) Wait(ctx context.Context, state core.WaitState, opt core.ActionOptions) (err error) {
	defer func() {
		// 参数/能力错误没有可复现的页面状态，不落产物；运行时失败才抓。
		if err != nil && !opt.SkipFailureArtifacts && waitArtifactEligible(err) {
			err = l.page.withFailureArtifacts("wait", l.raw, err)
		}
	}()
	if err := l.page.checkOpen("wait"); err != nil {
		return err
	}
	if err := l.checkScopeSupport("wait"); err != nil {
		return err
	}
	sel, err := l.parse()
	if err != nil {
		return err
	}
	spec := locator.SpecOf(sel)
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = l.page.engine.opts.Timeouts.Locator
	}
	start := time.Now()
	route, err := l.resolveRoute(ctx, &spec, timeout)
	if err != nil {
		return err
	}
	obs := l.page.engine.opts.Observer
	obs.OnAction(core.ActionEvent{Phase: core.PhaseActionStart, Action: "wait", StepName: opt.StepName, Selector: l.raw, TargetID: route.targetID, PageID: l.page.target.ID, FrameID: route.frameID, Meta: opt.Meta})

	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			lastErr = core.NewCanceled("wait", l.raw, err)
			break
		}
		res, ferr := locator.FindAll(ctx, route.evaluator, spec)
		if ferr != nil {
			if coreErrCode(ferr) == core.CodeInvalidSelector {
				lastErr = ferr
				break
			}
			lastErr = ferr
		} else if met, merr := l.waitMet(state, res.Matches); merr != nil {
			lastErr = merr
			break
		} else if met {
			lastErr = nil
			break
		} else {
			lastErr = core.NewNotVisible("wait", l.raw, waitReason(state))
		}
		if time.Since(start) >= timeout {
			te := core.NewTimeout("wait", l.raw, time.Since(start), timeout)
			te.Cause = lastErr
			lastErr = te
			break
		}
		if err := sleepCtx(ctx, locator.PollInterval(0)); err != nil {
			lastErr = core.NewCanceled("wait", l.raw, err)
			break
		}
	}
	code := core.Code("")
	if pe, ok := core.AsPwError(lastErr); ok {
		code = pe.Code()
	}
	obs.OnAction(core.ActionEvent{Phase: core.PhaseActionEnd, Action: "wait", StepName: opt.StepName, Selector: l.raw, TargetID: route.targetID, PageID: l.page.target.ID, FrameID: route.frameID, Duration: time.Since(start), ErrorCode: code, Meta: opt.Meta})
	return lastErr
}

// waitArtifactEligible 排除参数/能力错误，避免非法 selector、未知 WaitState
// 或跨 frame 不支持也生成无意义的失败产物。
func waitArtifactEligible(err error) bool {
	if err == nil {
		return false
	}
	return !core.IsCode(err, core.CodeInvalidSelector) && !core.IsCode(err, core.CodeUnsupported)
}

func (l *Locator) waitMet(state core.WaitState, matches []locator.Match) (bool, error) {
	switch state {
	case core.StateAttached:
		return len(matches) > 0, nil
	case core.StateDetached:
		return len(matches) == 0, nil
	case core.StateHidden:
		if len(matches) == 0 {
			return true, nil
		}
		if !l.narrowed {
			if len(matches) > 1 {
				return false, core.NewStrictMode("wait", l.raw, len(matches))
			}
			return !matches[0].Visible, nil
		}
		m, ok := l.pickMatch(matches)
		return !ok || !m.Visible, nil
	case core.StateVisible, "":
		if len(matches) == 0 {
			return false, nil
		}
		if err := l.strictError("wait", matches); err != nil {
			return false, err
		}
		m, ok := l.pickMatch(matches)
		return ok && m.Visible, nil
	default:
		return false, core.NewInvalidSelector("wait", l.raw, "未知等待状态 "+string(state))
	}
}

func waitReason(state core.WaitState) string {
	switch state {
	case core.StateAttached:
		return "元素尚未出现"
	case core.StateDetached:
		return "元素仍存在"
	case core.StateHidden:
		return "元素仍可见"
	default:
		return "元素不可见"
	}
}

// Count 返回匹配数量（收窄后为 0/1）。
func (l *Locator) Count(ctx context.Context) (int, error) {
	if err := l.page.checkOpen("count"); err != nil {
		return 0, err
	}
	if err := l.checkScopeSupport("count"); err != nil {
		return 0, err
	}
	sel, err := l.parse()
	if err != nil {
		return 0, err
	}
	spec := locator.SpecOf(sel)
	route, err := l.route(ctx, &spec)
	if err != nil {
		return 0, err
	}
	res, err := locator.FindAll(ctx, route.evaluator, spec)
	if err != nil {
		return 0, err
	}
	if l.narrowed {
		if l.pickIndex(len(res.Matches)) < 0 {
			return 0, nil
		}
		return 1, nil
	}
	return len(res.Matches), nil
}

// Text 返回元素文本（只要求 attached，隐藏元素也能读）。
func (l *Locator) Text(ctx context.Context) (string, error) {
	var text string
	err := l.perform(ctx, "text", core.ActionOptions{}, locator.Requirement{AttachedOnly: true, SkipScroll: true}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		got, err := locator.TextOf(ctx, route.evaluator, spec, idx)
		if err != nil {
			return err
		}
		text = got
		return nil
	})
	return text, err
}

// Attribute 返回属性值（只要求 attached）。
func (l *Locator) Attribute(ctx context.Context, name string) (string, bool, error) {
	var (
		value string
		found bool
	)
	err := l.perform(ctx, "attribute", core.ActionOptions{}, locator.Requirement{AttachedOnly: true, SkipScroll: true}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		v, ok, err := locator.AttributeOf(ctx, route.evaluator, spec, idx, name)
		if err != nil {
			return err
		}
		value, found = v, ok
		return nil
	})
	return value, found, err
}
