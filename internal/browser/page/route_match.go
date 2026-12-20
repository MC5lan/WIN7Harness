package page

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// compileRoutePattern 把路由 glob pattern（SPEC-052）编译成 URL 匹配函数。
//
// 语义（与 waitForURL 的 compileURLPattern 不同，行为各自独立）：
//   - ** 跨 / 通配，可匹配任意字符（含斜杠与查询串）；
//   - * 段内通配，不跨 /；
//   - 其余字符字面匹配（大小写敏感，正则元字符转义）；
//   - 匹配对象是传入的完整字符串（含 query string），全串锚定。
//
// 空/纯空白 pattern 返回错误：路由不允许"匹配一切"的空 pattern。
func compileRoutePattern(pattern string) (func(string) bool, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, fmt.Errorf("路由 pattern 不能为空")
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			// globstar：** 紧跟 / 时按段边界处理，允许零段（**/x 匹配 x）；
			// 否则退化为匹配任意字符（含 /）。
			atBoundary := i == 0 || pattern[i-1] == '/'
			if atBoundary && i+2 < len(pattern) && pattern[i+2] == '/' {
				b.WriteString("(?:.*/)?")
				i += 3 // 连同后面的 / 一起消费，避免出现两个可选分隔符
			} else {
				b.WriteString(".*")
				i += 2
			}
		case c == '*':
			b.WriteString("[^/]*")
			i++
		default:
			r, size := utf8.DecodeRuneInString(pattern[i:])
			b.WriteString(regexp.QuoteMeta(string(r)))
			i += size
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		// 自建正则只可能因引擎异常失败，按非法 pattern 报告。
		return nil, fmt.Errorf("路由 pattern 无效：%w", err)
	}
	return re.MatchString, nil
}
