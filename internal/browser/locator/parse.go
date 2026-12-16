package locator

import "win7harness/internal/browser/core"

// 语法解析集中在 core（SPEC-021 要求落在 core/locator.go），本文件只做
// 包内别名，避免上层两套类型。
type (
	Kind     = core.SelectorKind
	Selector = core.Selector
)

const (
	KindCSS         = core.KindCSS
	KindXPath       = core.KindXPath
	KindText        = core.KindText
	KindRole        = core.KindRole
	KindLabel       = core.KindLabel
	KindPlaceholder = core.KindPlaceholder
	KindAlt         = core.KindAlt
	KindTitle       = core.KindTitle
	KindTestID      = core.KindTestID
)

// Parse 是 core.ParseSelector 的包内快捷方式。
func Parse(raw string) (Selector, error) { return core.ParseSelector(raw) }

// Normalize 折叠空白（保留单词间单空格）。
func Normalize(s string) string { return core.NormalizeText(s) }

// Compact 移除全部空白并转小写，用于 text= 匹配。
func Compact(s string) string { return core.CompactText(s) }

// EqualText 归一化后忽略大小写比较。
func EqualText(a, b string) bool { return core.EqualText(a, b) }

// ContainsText 归一化后忽略大小写子串匹配。
func ContainsText(haystack, needle string) bool { return core.ContainsText(haystack, needle) }
