package runner

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

// ExpectOptions 是一次断言的参数（runner 与 browser_expect 工具共用）。
type ExpectOptions struct {
	Kind      string
	Locator   string
	Frame     string
	Nth       *int
	Value     string
	HasValue  bool
	Attribute string
	Count     int
	HasCount  bool
	Match     string // exact | contains | regex，空等价 exact
	Timeout   time.Duration
}

// DefaultExpectTimeout 是未指定断言超时时的默认轮询上限。
const DefaultExpectTimeout = 5 * time.Second

const expectPollInterval = 50 * time.Millisecond

// EvaluateExpectation 对页面执行一条断言（SPEC-074，FR-7.2/M7-04）。
//
// visible/hidden/attached/detached 走 Locator.Wait；text/url/count/value/attribute
// 在 timeout 内轮询直到匹配。超时或不匹配返回 expectation_failed；非法选择器/
// 严格模式/缺失能力立即返回底层稳定错误码；父 context 取消返回 canceled。
func EvaluateExpectation(ctx context.Context, page core.Page, opt ExpectOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if page == nil {
		return core.NewExpectationFailed("expect", "页面未初始化", nil)
	}
	kind := strings.ToLower(strings.TrimSpace(opt.Kind))
	mode := strings.ToLower(strings.TrimSpace(opt.Match))
	if mode == "" {
		mode = "exact"
	}
	if kind == "" {
		return invalid("expect.kind 不能为空")
	}
	switch mode {
	case "exact", "contains", "regex":
	default:
		return invalid("expect.match 不支持 %q（支持 exact/contains/regex）", mode)
	}
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = DefaultExpectTimeout
	}
	var re *regexp.Regexp
	if mode == "regex" {
		compiled, err := regexp.Compile(opt.Value)
		if err != nil {
			// 不回显正则/期望值原文，避免变量中的敏感值进入错误消息。
			return invalid("expect.match=regex 的期望值不是合法正则")
		}
		re = compiled
	}
	op := "expect." + kind
	ectx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if kind == "visible" || kind == "hidden" || kind == "attached" || kind == "detached" {
		if strings.TrimSpace(opt.Locator) == "" {
			return invalid("%s 需要 locator", op)
		}
		state := core.WaitState(kind)
		loc := locatorFor(page, opt)
		err := loc.Wait(ectx, state, core.ActionOptions{Timeout: timeout, SkipFailureArtifacts: true})
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return core.NewCanceled(op, opt.Locator, ctx.Err())
		}
		if isImmediateExpectErr(err) {
			return err
		}
		return core.NewExpectationFailed(op, fmt.Sprintf("locator=%q 未在 %s 内满足 %s", opt.Locator, timeout, kind), err)
	}

	if kind == "url" {
		deadline := time.Now().Add(timeout)
		var last string
		for {
			last = page.URL()
			if matchExpectation(mode, last, opt.Value, re, false) {
				return nil
			}
			if err := expectWaitTick(ctx, ectx, deadline); err != nil {
				return expectTimeoutError(op, kind, mode, opt, last, true, err)
			}
		}
	}

	loc := locatorFor(page, opt)
	if kind == "value" {
		if _, ok := loc.(core.ValueReader); !ok {
			return core.NewUnsupported(op, "Locator.Value 读取")
		}
	}
	deadline := time.Now().Add(timeout)
	var (
		lastText  string
		lastFound bool
		lastErr   error
	)
	for {
		var (
			actual string
			found  = true
			err    error
		)
		switch kind {
		case "text":
			actual, err = loc.Text(ectx)
			actual = strings.TrimSpace(actual)
		case "value":
			actual, err = loc.(core.ValueReader).Value(ectx)
		case "count":
			var n int
			n, err = loc.Count(ectx)
			actual = strconv.Itoa(n)
		case "attribute":
			actual, found, err = loc.Attribute(ectx, opt.Attribute)
		default:
			return invalid("不支持的 expect 类型 %q", opt.Kind)
		}
		if err == nil {
			lastErr = nil
			lastText = actual
			lastFound = found
			if !found && kind == "attribute" {
				// 属性缺失按不匹配处理，继续轮询直到 deadline。
			} else {
				expect := opt.Value
				if kind == "count" {
					if !opt.HasCount && opt.HasValue {
						n, perr := strconv.Atoi(strings.TrimSpace(opt.Value))
						if perr != nil {
							return invalid("expect.count 的 value 必须是非负整数")
						}
						expect = strconv.Itoa(n)
					} else {
						expect = strconv.Itoa(opt.Count)
					}
				}
				if matchExpectation(mode, actual, expect, re, kind == "text") {
					return nil
				}
			}
		} else {
			lastErr = err
			if ctx.Err() != nil {
				return core.NewCanceled(op, opt.Locator, ctx.Err())
			}
			if isImmediateExpectErr(err) {
				return err
			}
		}
		if err := expectWaitTick(ctx, ectx, deadline); err != nil {
			if lastErr != nil && ectx.Err() == nil {
				return core.NewExpectationFailed(op, fmt.Sprintf("locator=%q 断言 %s 失败", opt.Locator, kind), lastErr)
			}
			return expectTimeoutError(op, kind, mode, opt, lastText, kind == "url", lastErr)
		}
		_ = lastFound
	}
}

func locatorFor(page core.Page, opt ExpectOptions) core.Locator {
	var loc core.Locator
	if strings.TrimSpace(opt.Frame) != "" {
		loc = page.Frame(opt.Frame).Locator(opt.Locator)
	} else {
		loc = page.Locator(opt.Locator)
	}
	if opt.Nth != nil {
		loc = loc.Nth(*opt.Nth)
	}
	return loc
}

func isImmediateExpectErr(err error) bool {
	if err == nil {
		return false
	}
	for _, code := range []core.Code{core.CodeInvalidSelector, core.CodeStrictMode, core.CodeUnsupported} {
		if core.IsCode(err, code) {
			return true
		}
	}
	return false
}

func expectWaitTick(parent, timed context.Context, deadline time.Time) error {
	if parent.Err() != nil {
		return parent.Err()
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return context.DeadlineExceeded
	}
	if remaining > expectPollInterval {
		remaining = expectPollInterval
	}
	t := time.NewTimer(remaining)
	defer t.Stop()
	select {
	case <-parent.Done():
		return parent.Err()
	case <-timed.Done():
		return timed.Err()
	case <-t.C:
		return nil
	}
}

func expectTimeoutError(op, kind, mode string, opt ExpectOptions, actual string, isURL bool, cause error) error {
	var reason string
	switch kind {
	case "value":
		// 敏感值不进入错误消息/日志：仅给出选择器与长度。
		expLen := utf8.RuneCountInString(opt.Value)
		actLen := utf8.RuneCountInString(actual)
		reason = fmt.Sprintf("value 断言超时未匹配（locator=%q；期望长度=%d，实际长度=%d，match=%s）", opt.Locator, expLen, actLen, mode)
	case "text":
		// 文本断言可能涉及密码/凭据，不回显实际/期望值。
		reason = fmt.Sprintf("text 断言超时未匹配（locator=%q；match=%s；期望长度=%d，实际长度=%d）",
			opt.Locator, mode, utf8.RuneCountInString(opt.Value), utf8.RuneCountInString(actual))
	case "count":
		exp := opt.Value
		if opt.HasCount {
			exp = strconv.Itoa(opt.Count)
		} else if opt.HasValue {
			exp = opt.Value
		}
		reason = fmt.Sprintf("count 断言超时未匹配（locator=%q；期望=%s，实际=%s）", opt.Locator, exp, actual)
	case "url":
		reason = fmt.Sprintf("url 断言超时未匹配（match=%s；期望=%q，实际=%q）", mode, clipRedact(opt.Value, false), clipRedact(actual, true))
	case "attribute":
		// 属性值也可能敏感，仅给出属性名/选择器与长度。
		reason = fmt.Sprintf("attribute[%s] 断言超时未匹配（locator=%q；match=%s；期望长度=%d，实际长度=%d）",
			opt.Attribute, opt.Locator, mode, utf8.RuneCountInString(opt.Value), utf8.RuneCountInString(actual))
	default:
		reason = fmt.Sprintf("%s 断言超时未匹配（locator=%q；match=%s）", kind, opt.Locator, mode)
	}
	_ = isURL
	if cause == nil {
		cause = context.DeadlineExceeded
	}
	return core.NewExpectationFailed(op, reason, cause)
}

func clipRedact(s string, isURL bool) string {
	if isURL {
		s = redact.URL(s)
	} else {
		s = redact.Text(s)
	}
	const max = 120
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

func matchExpectation(mode, actual, expected string, re *regexp.Regexp, trim bool) bool {
	if trim {
		actual = strings.TrimSpace(actual)
		expected = strings.TrimSpace(expected)
	}
	switch mode {
	case "contains":
		return strings.Contains(actual, expected)
	case "regex":
		if re != nil {
			return re.MatchString(actual)
		}
		compiled, err := regexp.Compile(expected)
		return err == nil && compiled.MatchString(actual)
	default:
		return actual == expected
	}
}
