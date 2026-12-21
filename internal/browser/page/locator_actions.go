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

// actionabilityGraceTimeout 是共享预算耗尽、尚未完成任何 actionability
// 采样时补做一次归因采样的上限；它只读页面状态，不会执行动作。
// 250ms 在满载 CI 上不够一次 CDP 采样，会把“不可见”误报成裸 timeout。
const actionabilityGraceTimeout = time.Second

// perform 实现 SPEC-022 的两段等待与 SPEC-037 的句柄生命周期：
//  1. 等选择器出现（LocatorTimeout）；
//  2. 捕获固定归属句柄，等 actionability 满足（ActionTimeout），并在副作用
//     前校验句柄；失效时按总预算最多重解析 3 次。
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
	var traceToken *traceActionToken
	emitStart := func(hasRoute bool, route locatorRoute) {
		if hasRoute {
			ev.TargetID, ev.FrameID = route.targetID, route.frameID
		}
		obs.OnAction(ev)
		traceToken = l.page.traceActionStart(ev)
	}
	err := l.doPerform(ctx, op, act, req, fn, func(route locatorRoute) {
		emitStart(true, route)
		started = true
	})
	if !started {
		emitStart(false, locatorRoute{})
	}
	ev.Phase = core.PhaseActionEnd
	ev.Duration = time.Since(start)
	if pe, ok := core.AsPwError(err); ok {
		ev.ErrorCode = pe.Code()
	} else if err != nil {
		ev.ErrorCode = core.CodeUnknown
	}
	obs.OnAction(ev)
	l.page.traceActionEnd(traceToken, ev)
	if err != nil && !act.SkipFailureArtifacts {
		// 只对最终失败抓一次；select 试探等中间失败必须传 SkipFailureArtifacts。
		err = l.page.withFailureArtifacts(op, l.raw, err)
	}
	return err
}

func (l *Locator) doPerform(ctx context.Context, op string, act core.ActionOptions, req locator.Requirement, fn func(context.Context, locatorRoute, locator.Spec, int, locator.Match) error, onRoute func(locatorRoute)) (retErr error) {
	if err := l.page.checkOpen(op); err != nil {
		return err
	}
	state := &actionHandleState{
		op: op, source: HandleSourceSelector,
		route: defaultHandleLogOwner(l.page, locatorRoute{page: l.page}),
	}
	bound := l.bound
	defer func() {
		if retErr != nil && (core.IsCode(retErr, core.CodeDetached) || core.IsCode(retErr, core.CodeUnsupported)) {
			logHandleFailure(op, state.source, defaultHandleLogOwner(l.page, state.route), retErr, state.retries)
		}
	}()
	if err := l.checkScopeSupport(op); err != nil {
		return err
	}

	var original locator.Spec
	if l.bound != nil {
		if l.bound.page != l.page {
			return core.NewDetached(op, l.raw, "句柄不属于当前页面")
		}
		state.source = l.bound.source
		if err := l.bound.ensureLive(op); err != nil {
			return err
		}
		if l.bound.specOK {
			original = cloneSpec(l.bound.spec)
		}
	} else {
		sel, err := l.parse()
		if err != nil {
			return err
		}
		original = locator.SpecOf(sel)
	}

	// 显式 Timeout 是本次动作的**总预算**（两阶段、重试与 CDP 调用共享）；
	// 零值保持 LocatorTimeout / ActionTimeout 两段行为，但仍受两段之和约束。
	start := time.Now()
	sharedDeadline := time.Time{}
	locateBudget := l.page.engine.opts.Timeouts.Locator
	actionBudget := l.page.engine.opts.Timeouts.Action
	overallBudget := locateBudget + actionBudget
	if act.Timeout > 0 {
		sharedDeadline = start.Add(act.Timeout)
		locateBudget = act.Timeout
		actionBudget = act.Timeout
		overallBudget = act.Timeout
	}
	workCtx, cancel := context.WithTimeout(ctx, overallBudget)
	defer cancel()
	defer func() {
		if state.handle != nil && state.handle != bound {
			l.page.disposeHandle(workCtx, state.handle)
		}
	}()
	remaining := func(phaseStart time.Time, budget time.Duration) time.Duration {
		if !sharedDeadline.IsZero() {
			return time.Until(sharedDeadline)
		}
		return budget - time.Since(phaseStart)
	}
	budgetError := func() error {
		if ctx.Err() != nil {
			return core.NewCanceled(op, l.raw, ctx.Err())
		}
		if !sharedDeadline.IsZero() && !time.Now().Before(sharedDeadline) {
			return core.NewTimeout(op, l.raw, time.Since(start), act.Timeout)
		}
		if workCtx.Err() != nil {
			return core.NewTimeout(op, l.raw, time.Since(start), overallBudget)
		}
		return nil
	}
	actionFailure := func(err error) error {
		if be := budgetError(); be != nil {
			return be
		}
		return normalizeHandleError(op, l.raw, err)
	}

	state.route = defaultHandleLogOwner(l.page, state.route)
	var route locatorRoute
	var err error
	spec := cloneSpec(original)
	locateStart := start

	// 句柄失效后的统一重解析：首次之后最多重试 maxHandleRetries 次，
	// 每次都与旧句柄语义身份比对；能力缺失立即终止，不进入重试循环。
	retryHandle := func(cause error, phaseStart time.Time, phaseBudget time.Duration) (locatorRoute, *ElementHandle, error) {
		if core.IsCode(cause, core.CodeUnsupported) {
			return route, state.handle, cause
		}
		old := state.handle
		for {
			if be := budgetError(); be != nil {
				return route, state.handle, be
			}
			rem := remaining(phaseStart, phaseBudget)
			if rem <= 0 {
				return route, state.handle, core.NewTimeout(op, l.raw, time.Since(start), actionBudget)
			}
			if state.retries >= maxHandleRetries {
				return route, state.handle, core.NewDetached(op, l.raw,
					fmt.Sprintf("句柄失效且最多 %d 次重试后仍未恢复：%s", maxHandleRetries, causeText(cause)))
			}
			if state.source == HandleSourceBackendNodeID {
				return route, state.handle, core.NewDetached(op, l.raw,
					"backendNodeId 句柄不能跨 world/session 重解析，需通过 CDP 重新获取句柄")
			}
			newRoute, newHandle, attemptErr := l.resolveHandleAttempt(workCtx, original, old)
			if attemptErr != nil {
				attemptErr = normalizeHandleError(op, l.raw, attemptErr)
			}
			if core.IsCode(attemptErr, core.CodeUnsupported) {
				// 能力缺失不消耗重试预算：立即终止，且不记录一次重试。
				if newRoute.page != nil {
					state.route = newRoute
				}
				return newRoute, state.handle, attemptErr
			}
			if newRoute.page != nil && newRoute.world.session != nil {
				state.route = newRoute
			}
			state.retries++
			logHandleRetry(op, state, state.retries, cause)
			if attemptErr == nil {
				if old != nil && old != bound {
					l.page.disposeHandle(workCtx, old)
				}
				state.route, state.handle = newRoute, newHandle
				newRoute.handle = newHandle
				return newRoute, newHandle, nil
			}
			if be := budgetError(); be != nil {
				return newRoute, state.handle, be
			}
			if !core.IsCode(attemptErr, core.CodeDetached) && !core.IsCode(attemptErr, core.CodeNotVisible) {
				return newRoute, state.handle, attemptErr
			}
			cause = attemptErr
			if state.retries >= maxHandleRetries {
				return newRoute, state.handle, core.NewDetached(op, l.raw,
					fmt.Sprintf("句柄失效且最多 %d 次重试后仍未恢复：%s", maxHandleRetries, causeText(cause)))
			}
			sleep := clampSleep(locator.PollInterval(state.retries-1), remaining(phaseStart, phaseBudget))
			if serr := sleepCtx(workCtx, sleep); serr != nil {
				if be := budgetError(); be != nil {
					return newRoute, state.handle, be
				}
				return newRoute, state.handle, core.NewCanceled(op, l.raw, serr)
			}
		}
	}

	haveHandle := false
	if l.bound != nil {
		if l.bound.specOK {
			route, err = l.route(workCtx, &spec)
			if err != nil {
				if route.page != nil {
					state.route = route
				}
				return actionFailure(err)
			}
			if !routeMatchesHandle(route, l.bound) {
				return core.NewDetached(op, l.raw, "句柄归属与当前解析路由不一致")
			}
		} else {
			route = l.bound.ownerRoute()
			if !routeMatchesHandle(route, l.bound) {
				return core.NewDetached(op, l.raw, "backendNodeId 句柄归属已变化")
			}
		}
		state.route = route
		state.handle = l.bound
		route.handle = l.bound
		onRoute(route)
		haveHandle = true
	} else {
		route, err = l.resolveRoute(workCtx, &spec, locateBudget)
		if err != nil {
			if route.page != nil {
				state.route = route
			}
			if be := budgetError(); be != nil {
				return be
			}
			err = normalizeHandleError(op, l.raw, err)
			if !core.IsCode(err, core.CodeDetached) {
				return err
			}
			route, state.handle, err = retryHandle(err, locateStart, locateBudget)
			if err != nil {
				return err
			}
			if state.handle == nil {
				return core.NewDetached(op, l.raw, "元素句柄解析失败")
			}
			state.route = route
			onRoute(route)
			haveHandle = true
		} else {
			state.route = route
			onRoute(route)
		}
	}

	// 阶段一：等元素出现并捕获首个句柄。等待缺失元素仍沿用 LocatorTimeout；
	// 一旦捕获了句柄，后续失效由重试预算控制。
	var lastErr error = core.NewNotVisible(op, l.raw, "未找到匹配元素")
	var lastMatch locator.Match
	haveMatch := false
	if !haveHandle {
		for {
			if be := budgetError(); be != nil {
				return be
			}
			regular, closed, ferr := l.findMatches(workCtx, route, spec)
			if ferr != nil {
				ferr = normalizeHandleError(op, l.raw, ferr)
				if core.IsCode(ferr, core.CodeInvalidSelector) || core.IsCode(ferr, core.CodeUnsupported) {
					return ferr
				}
				if core.IsCode(ferr, core.CodeDetached) {
					route, state.handle, ferr = retryHandle(ferr, locateStart, locateBudget)
					if ferr != nil {
						return ferr
					}
					if state.handle == nil {
						continue
					}
					break
				}
				lastErr = ferr
			} else if len(regular) > 0 {
				if serr := l.strictError(op, regular); serr != nil {
					return serr
				}
				m, picked := l.pickMatch(regular)
				if !picked {
					return core.NewDetached(op, l.raw, "收窄后的序号超出匹配范围")
				}
				lastMatch, haveMatch = m, true
				h, cerr := captureSelectorHandle(workCtx, l.page, route, original, spec, l.raw, m, l.narrowed, l.index)
				if cerr != nil {
					cerr = normalizeHandleError(op, l.raw, cerr)
					if core.IsCode(cerr, core.CodeUnsupported) {
						return cerr
					}
					route, state.handle, cerr = retryHandle(cerr, locateStart, locateBudget)
					if cerr != nil {
						return cerr
					}
					break
				}
				state.handle = h
				state.route = route
				break
			} else if len(closed) > 0 {
				if serr := l.strictClosedError(op, closed); serr != nil {
					return serr
				}
				cm, picked := l.pickClosedMatch(closed)
				if !picked {
					return core.NewDetached(op, l.raw, "closed shadow 收窄后的序号超出匹配范围")
				}
				h, cerr := captureClosedHandle(workCtx, l.page, route, original, l.raw, cm, l.narrowed, l.index)
				if cerr != nil {
					cerr = normalizeHandleError(op, l.raw, cerr)
					if core.IsCode(cerr, core.CodeUnsupported) {
						return cerr
					}
					// closed 句柄不能像 selector 句柄那样按选择器重解析；
					// 候选在捕获期间消失时继续等待下一轮 CDP 查找。
					lastErr = cerr
				} else {
					state.handle = h
					state.source = h.source
					state.route = route
					break
				}
			}
			rem := remaining(locateStart, locateBudget)
			if rem <= 0 {
				// 预算被定位/句柄捕获耗尽时，用已经拿到的匹配做一次归因，
				// 避免把“不可见/被遮挡”误报成裸 timeout（不再发 CDP 请求）。
				logf("browser: action_deadline phase=locate op=%s haveMatch=%v elapsed=%s", op, haveMatch, time.Since(start))
				if haveMatch {
					logf("browser: action_deadline_match visible=%v blocker=%q", lastMatch.Visible, lastMatch.Blocker)
					if classified := l.classifyMatch(lastMatch, req, op); classified != nil {
						return classified
					}
				}
				te := core.NewTimeout(op, l.raw, time.Since(start), locateBudget)
				te.Cause = lastErr
				return te
			}
			if serr := sleepCtx(workCtx, clampSleep(locator.PollInterval(0), rem)); serr != nil {
				if be := budgetError(); be != nil {
					return be
				}
				return core.NewCanceled(op, l.raw, serr)
			}
		}
	}
	if state.handle == nil {
		return core.NewDetached(op, l.raw, "元素句柄解析失败")
	}
	route.handle = state.handle

	// 阶段二：只通过已捕获句柄读取 actionability，并在副作用前校验归属。
	actionStart := time.Now()
	var (
		attempt   int
		lastRect  *locator.Rect
		rectSince time.Time
		lastFail  error
	)
	for {
		if be := budgetError(); be != nil {
			return l.budgetExhaustedError(ctx, route.handle, req, op, lastFail, be)
		}
		m, ferr := route.handle.inspect(workCtx, op)
		if ferr != nil {
			if be := budgetError(); be != nil {
				return l.budgetExhaustedError(ctx, route.handle, req, op, lastFail, be)
			}
			ferr = normalizeHandleError(op, l.raw, ferr)
			if core.IsCode(ferr, core.CodeUnsupported) {
				return ferr
			}
			if core.IsCode(ferr, core.CodeDetached) || isStaleHandle(ferr) {
				route, state.handle, ferr = retryHandle(ferr, actionStart, actionBudget)
				if ferr != nil {
					return ferr
				}
				route.handle = state.handle
				lastRect, rectSince, lastFail = nil, time.Time{}, nil
				attempt = 0
				continue
			}
			lastFail = ferr
		} else {
			st := locator.StateFromMatch(m)
			// 稳定判定至少覆盖一次短采样；正常轮询间隔为 50ms 起。
			if lastRect != nil && locator.SameRect(*lastRect, m.Rect, 1) &&
				time.Since(rectSince) >= 20*time.Millisecond {
				st.Stable = true
			}
			if lastRect == nil || !locator.SameRect(*lastRect, m.Rect, 1) {
				r := m.Rect
				lastRect = &r
				rectSince = time.Now()
			}

			ok, reason, detail := locator.Check(st, req)
			if ok {
				if !routeMatchesHandle(route, route.handle) {
					cause := core.NewDetached(op, l.raw, "动作前句柄归属已变化")
					route, state.handle, ferr = retryHandle(cause, actionStart, actionBudget)
					if ferr != nil {
						return ferr
					}
					route.handle = state.handle
					lastRect, rectSince, lastFail = nil, time.Time{}, nil
					attempt = 0
					continue
				}
				// 动作前滚动到视口中心（SPEC-022 AC-5）；读操作跳过滚动。
				if !req.SkipScroll {
					if err := route.scrollOwners(workCtx); err != nil {
						if core.IsCode(err, core.CodeDetached) {
							route, state.handle, ferr = retryHandle(normalizeHandleError(op, l.raw, err), actionStart, actionBudget)
							if ferr != nil {
								return ferr
							}
							route.handle = state.handle
							lastRect, rectSince, lastFail = nil, time.Time{}, nil
							attempt = 0
							continue
						}
						return actionFailure(err)
					}
					if rect, serr := route.scrollTarget(workCtx, op, spec, m.Index); serr != nil {
						if core.IsCode(serr, core.CodeDetached) {
							route, state.handle, ferr = retryHandle(normalizeHandleError(op, l.raw, serr), actionStart, actionBudget)
							if ferr != nil {
								return ferr
							}
							route.handle = state.handle
							lastRect, rectSince, lastFail = nil, time.Time{}, nil
							attempt = 0
							continue
						}
						return actionFailure(serr)
					} else {
						m.Rect = rect
					}
					// 滚动可能触发 DOM 重建；副作用前再以 objectId 读取一次。
					if refreshed, ierr := state.handle.inspect(workCtx, op); ierr != nil {
						if be := budgetError(); be != nil {
							if ctx.Err() == nil && lastFail != nil &&
								!errors.Is(ierr, context.DeadlineExceeded) && !errors.Is(ierr, context.Canceled) {
								return lastFail
							}
							return be
						}
						if core.IsCode(ierr, core.CodeUnsupported) {
							return normalizeHandleError(op, l.raw, ierr)
						}
						if core.IsCode(ierr, core.CodeDetached) {
							route, state.handle, ferr = retryHandle(normalizeHandleError(op, l.raw, ierr), actionStart, actionBudget)
							if ferr != nil {
								return ferr
							}
							route.handle = state.handle
							lastRect, rectSince, lastFail = nil, time.Time{}, nil
							attempt = 0
							continue
						}
						return actionFailure(ierr)
					} else {
						m = refreshed
					}
				}
				if err := fn(workCtx, route, spec, m.Index, m); err != nil {
					if core.IsCode(err, core.CodeUnsupported) {
						return normalizeHandleError(op, l.raw, err)
					}
					if isStaleHandle(err) {
						route, state.handle, ferr = retryHandle(normalizeHandleError(op, l.raw, err), actionStart, actionBudget)
						if ferr != nil {
							return ferr
						}
						route.handle = state.handle
						lastRect, rectSince, lastFail = nil, time.Time{}, nil
						attempt = 0
						continue
					}
					if retryable(err) {
						lastFail = err
					} else {
						return actionFailure(err)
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
			logf("browser: action_deadline phase=action op=%s hasLastFail=%v elapsed=%s", op, lastFail != nil, time.Since(start))
			return l.budgetExhaustedError(ctx, route.handle, req, op, lastFail,
				core.NewTimeout(op, l.raw, time.Since(start), actionBudget))
		}
		attempt++
		poll := locator.PollInterval(attempt - 1)
		// 临近总 deadline 时缩短最后一轮等待，保留一次采样机会，
		// 同时仍不越过调用方给的动作总预算。
		if half := rem / 2; half > 0 && poll > half {
			poll = half
		}
		if err := sleepCtx(workCtx, clampSleep(poll, rem)); err != nil {
			if be := budgetError(); be != nil {
				return l.budgetExhaustedError(ctx, route.handle, req, op, lastFail, be)
			}
			return core.NewCanceled(op, l.raw, err)
		}
	}
}

// deadlineLike 判断错误是否只是“时间到了”，而不是具体的 actionability 归因。
func deadlineLike(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	return core.IsCode(err, core.CodeTimeout) || core.IsCode(err, core.CodeCanceled)
}

// budgetExhaustedError 在共享预算耗尽时优先返回有意义的归因：
// 真实的 not_visible/blocked 直接返回；只有 timeout/canceled 时补一次只读采样，
// 避免满载机器上把“不可见/被遮挡”误报成裸 timeout。
func (l *Locator) budgetExhaustedError(ctx context.Context, h *ElementHandle, req locator.Requirement, op string, lastFail, budgetErr error) error {
	if ctx.Err() != nil {
		return budgetErr
	}
	if lastFail != nil && !deadlineLike(lastFail) {
		return lastFail
	}
	if classified := l.classifyActionabilityOnce(ctx, h, req, op); classified != nil {
		return classified
	}
	return budgetErr
}

// classifyActionabilityOnce 在共享预算耗尽时补做一次 actionability 采样，
// 仅用于把裸 timeout 归因为具体条件失败（如 not_visible）。
//
// 单次采样无法证明“不稳定”，因此 stable 条件不参与归因；任何错误都返回 nil，
// 由调用方继续返回原 timeout。
func (l *Locator) classifyActionabilityOnce(ctx context.Context, h *ElementHandle, req locator.Requirement, op string) error {
	if l == nil || h == nil {
		return nil
	}
	graceCtx, cancel := context.WithTimeout(ctx, actionabilityGraceTimeout)
	defer cancel()
	m, err := h.inspect(graceCtx, op)
	if err != nil {
		return nil
	}
	return l.classifyMatch(m, req, op)
}

// classifyMatch 用一次已取得的匹配做 actionability 归因。
// 单次采样无法证明 stable，因此跳过该条件（Stable 置 true）；
// 可见性/禁用/遮挡仍可定性，足以区分 not_visible 与 blocked。
func (l *Locator) classifyMatch(m locator.Match, req locator.Requirement, op string) error {
	st := locator.StateFromMatch(m)
	st.Stable = true
	ok, reason, detail := locator.Check(st, req)
	if ok {
		return nil
	}
	return actionabilityError(op, l.raw, reason, detail)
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

func staleIfDetached(err error) error {
	if core.IsCode(err, core.CodeDetached) {
		return markStaleHandle(err)
	}
	return err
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
		x, y, rect, err := route.centerTarget(ctx, "click", spec, idx, opt.Position)
		if err != nil {
			return staleIfDetached(err)
		}
		m.Rect = rect
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return staleIfDetached(err)
		}
		if err := l.page.prepareFileChooserClick(ctx, route); err != nil {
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
		if err := route.prepareFillTarget(ctx, "fill", spec, idx); err != nil {
			return staleIfDetached(err)
		}
		if value == "" {
			if err := route.setEmptyTarget(ctx, "fill", spec, idx); err != nil {
				return staleIfDetached(err)
			}
		} else if err := l.page.conn.Call(ctx, "Input.insertText", map[string]interface{}{"text": value}, nil); err != nil {
			return err
		}
		return route.fireTarget(ctx, "fill", spec, idx, "change")
	})
}

// Type 逐字符输入（Input.dispatchKeyEvent，不退化为 insertText）。
func (l *Locator) Type(ctx context.Context, text string, opt core.ActionOptions) error {
	return l.perform(ctx, "type", opt, locator.Requirement{Editable: true, Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if err := route.keyTarget(ctx, "type", spec, idx); err != nil {
			return staleIfDetached(err)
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
		return route.fireTarget(ctx, "type", spec, idx, "change")
	})
}

// Press 发送组合键（Control+A）。
func (l *Locator) Press(ctx context.Context, key string, opt core.ActionOptions) error {
	return l.perform(ctx, "press", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		if err := route.keyTarget(ctx, "press", spec, idx); err != nil {
			return staleIfDetached(err)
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
				if _, _, err := route.selectTarget(ctx, "select", spec, idx, "value", v); err != nil {
					return staleIfDetached(err)
				}
			}
			return nil
		}
		if len(sel.Labels) > 0 {
			for _, v := range sel.Labels {
				if _, _, err := route.selectTarget(ctx, "select", spec, idx, "label", v); err != nil {
					return staleIfDetached(err)
				}
			}
			return nil
		}
		for _, i := range sel.Indexes {
			if _, _, err := route.selectTarget(ctx, "select", spec, idx, "index", fmt.Sprint(i)); err != nil {
				return staleIfDetached(err)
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
		_, _, err := route.selectTarget(ctx, "select", spec, idx, "legacy", text)
		return staleIfDetached(err)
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
		cur, err := route.checkedTarget(ctx, op, spec, idx)
		if err != nil {
			return staleIfDetached(err)
		}
		if cur == want {
			return nil
		}
		x, y, _, err := route.centerTarget(ctx, op, spec, idx, nil)
		if err != nil {
			return staleIfDetached(err)
		}
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return staleIfDetached(err)
		}
		return l.page.clickPoint(ctx, x, y, core.ActionOptions{})
	})
}

// Hover 把鼠标移动到元素中心。
func (l *Locator) Hover(ctx context.Context, opt core.ActionOptions) error {
	return l.perform(ctx, "hover", opt, locator.Requirement{Force: opt.Force}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		x, y, _, err := route.centerTarget(ctx, "hover", spec, idx, opt.Position)
		if err != nil {
			return staleIfDetached(err)
		}
		x, y, err = route.point(ctx, x, y)
		if err != nil {
			return staleIfDetached(err)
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
		return staleIfDetached(route.focusTarget(ctx, "focus", spec, idx))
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
		return staleIfDetached(route.scrollContainerTarget(ctx, "scroll", spec, idx, dir, amount))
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
	startEv := core.ActionEvent{Phase: core.PhaseActionStart, Action: "wait", StepName: opt.StepName, Selector: l.raw, TargetID: route.targetID, PageID: l.page.target.ID, FrameID: route.frameID, Meta: opt.Meta}
	obs.OnAction(startEv)
	traceToken := l.page.traceActionStart(startEv)

	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			lastErr = core.NewCanceled("wait", l.raw, err)
			break
		}
		regular, closed, ferr := l.findMatches(ctx, route, spec)
		matches := regular
		if len(closed) > 0 {
			matches = closedMatchList(closed)
		}
		if ferr != nil {
			if coreErrCode(ferr) == core.CodeInvalidSelector || coreErrCode(ferr) == core.CodeUnsupported {
				lastErr = ferr
				break
			}
			lastErr = ferr
		} else if met, merr := l.waitMet(state, matches); merr != nil {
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
	endEv := core.ActionEvent{Phase: core.PhaseActionEnd, Action: "wait", StepName: opt.StepName, Selector: l.raw, TargetID: route.targetID, PageID: l.page.target.ID, FrameID: route.frameID, Duration: time.Since(start), ErrorCode: code, Meta: opt.Meta}
	l.page.traceActionEnd(traceToken, endEv)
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
	regular, closed, err := l.findMatches(ctx, route, spec)
	if err != nil {
		return 0, err
	}
	matches := regular
	if len(closed) > 0 {
		matches = closedMatchList(closed)
	}
	if l.narrowed {
		if l.pickIndex(len(matches)) < 0 {
			return 0, nil
		}
		return 1, nil
	}
	return len(matches), nil
}

// Text 返回元素文本（只要求 attached，隐藏元素也能读）。
func (l *Locator) Text(ctx context.Context) (string, error) {
	var text string
	err := l.perform(ctx, "text", core.ActionOptions{}, locator.Requirement{AttachedOnly: true, SkipScroll: true}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		got, err := route.textTarget(ctx, "text", spec, idx)
		if err != nil {
			return staleIfDetached(err)
		}
		text = got
		return nil
	})
	return text, err
}

// Value 返回匹配元素的当前值（M7，SPEC-072）。只要求 attached。
func (l *Locator) Value(ctx context.Context) (string, error) {
	var value string
	err := l.perform(ctx, "value", core.ActionOptions{}, locator.Requirement{AttachedOnly: true, SkipScroll: true}, func(_ context.Context, _ locatorRoute, _ locator.Spec, _ int, m locator.Match) error {
		value = m.Value
		return nil
	})
	return value, err
}

// FindAll 按选择器返回全部匹配摘要（M7，SPEC-076，供 browser_find 使用）。
func (p *Page) FindAll(ctx context.Context, selector string, limit int) ([]core.ElementMatch, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.NewCanceled("find", selector, err)
	}
	if p == nil {
		return nil, core.NewClosed("find", "页面")
	}
	if err := p.checkOpen("find"); err != nil {
		return nil, err
	}
	l := &Locator{page: p, raw: selector}
	if err := l.checkScopeSupport("find"); err != nil {
		return nil, err
	}
	sel, err := l.parse()
	if err != nil {
		return nil, err
	}
	spec := locator.SpecOf(sel)
	route, err := l.route(ctx, &spec)
	if err != nil {
		return nil, err
	}
	regular, closed, err := l.findMatches(ctx, route, spec)
	if err != nil {
		return nil, err
	}
	matches := regular
	if len(closed) > 0 {
		matches = closedMatchList(closed)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]core.ElementMatch, 0, len(matches))
	for i, m := range matches {
		out = append(out, core.ElementMatch{
			Index:          i,
			Tag:            m.Tag,
			Text:           m.Text,
			Value:          m.Value,
			ID:             m.ID,
			TestID:         m.TestID,
			Name:           m.Name,
			Type:           m.Type,
			Placeholder:    m.Placeholder,
			Role:           m.Role,
			StableSelector: m.StableSel,
			Checked:        m.Checked,
			Visible:        m.Visible,
			Enabled:        m.Enabled,
		})
	}
	return out, nil
}

// Attribute 返回属性值（只要求 attached）。
func (l *Locator) Attribute(ctx context.Context, name string) (string, bool, error) {
	var (
		value string
		found bool
	)
	err := l.perform(ctx, "attribute", core.ActionOptions{}, locator.Requirement{AttachedOnly: true, SkipScroll: true}, func(ctx context.Context, route locatorRoute, spec locator.Spec, idx int, m locator.Match) error {
		v, ok, err := route.attributeTarget(ctx, "attribute", name, spec, idx)
		if err != nil {
			return staleIfDetached(err)
		}
		value, found = v, ok
		return nil
	})
	return value, found, err
}
