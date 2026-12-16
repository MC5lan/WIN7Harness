package page

import (
	"fmt"
	"regexp"
	"strings"
)

// compileURLPattern 支持 SPEC-025 的三种写法：/regex/、含 * 的 glob、子串。
//
// 非法正则直接报错，不静默降级成子串匹配（否则 waitForURL 会永远等不到）。
func compileURLPattern(pattern string) (func(string) bool, error) {
	if pattern == "" {
		return func(string) bool { return true }, nil
	}
	if len(pattern) >= 2 && strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		re, err := regexp.Compile(pattern[1 : len(pattern)-1])
		if err != nil {
			return nil, fmt.Errorf("waitForURL 正则无效: %w", err)
		}
		return re.MatchString, nil
	}
	if !strings.Contains(pattern, "*") {
		return func(u string) bool { return strings.Contains(u, pattern) }, nil
	}
	return func(u string) bool { return globMatch(u, pattern) }, nil
}

// globMatch 只把 * 当通配符，其余字符字面匹配。
func globMatch(s, pattern string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return s == pattern
	}
	rest := s
	for i, part := range parts {
		if part == "" {
			if i == 0 {
				continue
			}
			if i == len(parts)-1 {
				return true
			}
			continue
		}
		idx := strings.Index(rest, part)
		if idx < 0 {
			return false
		}
		if i == 0 && idx != 0 {
			return false
		}
		rest = rest[idx+len(part):]
	}
	last := parts[len(parts)-1]
	return last == "" || strings.HasSuffix(s, last)
}
