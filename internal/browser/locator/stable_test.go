package locator

import (
	"fmt"
	"regexp"
	"strings"
)

// autoIDRe 匹配框架自动生成的 id（React useId、MUI、Ant Design 等常见形态）。
var autoIDRe = regexp.MustCompile(`^(?::r[0-9a-z]+:?|react-select-[0-9]+|mui-[0-9]+|[0-9]+|ext-[a-z]?[0-9]+|ember[0-9]+|__[A-Za-z0-9_-]+)$`)

// maxStructuralPathDepth 是结构路径的段数上限。现实页面很少超过几十层；
// 超限时返回空串，由调用方 fail closed，绝不返回截断路径。
const maxStructuralPathDepth = 64

// StableSelector 生成"优先稳定属性、其次结构路径"的选择器（SPEC-026 技术说明）。
//
// 规则：data-testid > id（排除自动生成）> name > aria-label > 结构路径
// （tag:nth-of-type 组合，最多 64 段）。无法生成稳定选择器时返回空串，
// 调用方退回"编号 + 结构校验"。
func StableSelector(n *Node) string {
	if n == nil {
		return ""
	}
	if v := n.Attr("data-testid"); v != "" {
		return "[data-testid=" + quoteAttr(v) + "]"
	}
	if v := n.ID(); v != "" && !autoIDRe.MatchString(v) {
		return "#" + escapeCSSIdent(v)
	}
	if v := n.Attr("name"); v != "" {
		return escapeCSSTag(n.Tag) + "[name=" + quoteAttr(v) + "]"
	}
	if v := n.Attr("aria-label"); v != "" {
		return escapeCSSTag(n.Tag) + "[aria-label=" + quoteAttr(v) + "]"
	}
	segs := structuralPath(n, maxStructuralPathDepth)
	if len(segs) == 0 {
		return ""
	}
	return strings.Join(segs, " > ")
}

// structuralPath 从元素向上拼 tag:nth-of-type(n)，超过 max 段返回 nil。
func structuralPath(n *Node, max int) []string {
	var rev []string
	cur := n
	for cur != nil {
		parent := parentOf(cur)
		if parent == nil {
			break
		}
		if len(rev) >= max {
			return nil
		}
		idx := 0
		for _, sib := range parent.Children {
			if strings.EqualFold(sib.Tag, cur.Tag) {
				idx++
				if sib == cur {
					break
				}
			}
		}
		rev = append(rev, fmt.Sprintf("%s:nth-of-type(%d)", escapeCSSTag(cur.Tag), idx))
		cur = parent
	}
	// 反转为从根到叶。
	out := make([]string, len(rev))
	for i := range rev {
		out[len(rev)-1-i] = rev[i]
	}
	return out
}

func quoteAttr(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

func escapeCSSIdent(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			if i == 0 && c >= '0' && c <= '9' {
				b.WriteString(`\3` + string(c) + " ")
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteString(`\` + string(c))
		}
	}
	return b.String()
}

func escapeCSSTag(tag string) string {
	if tag == "" {
		return "*"
	}
	return strings.ToLower(tag)
}
