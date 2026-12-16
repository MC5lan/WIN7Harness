package locator

import (
	"strconv"
	"strings"
)

// Node 是离线单测用的 DOM 节点（真实路径由 inject.js 在页面内匹配）。
//
// ShadowRoot 只包含 open shadow root；closed root 在页面脚本里不可见，
// 本包也不模拟（M2 才处理）。
type Node struct {
	Tag        string
	Attrs      map[string]string
	Text       string
	Children   []*Node
	ShadowRoot *Node

	// 以下状态由快照填充；零值按"可见/启用/不可编辑/未勾选"解释。
	Visible  bool
	Enabled  bool
	Editable bool
	Checked  bool
	Value    string
}

// Attr 读取属性（大小写不敏感）。
func (n *Node) Attr(name string) string {
	if n == nil || n.Attrs == nil {
		return ""
	}
	lower := strings.ToLower(name)
	for k, v := range n.Attrs {
		if strings.ToLower(k) == lower {
			return v
		}
	}
	return ""
}

// ID 返回 id 属性。
func (n *Node) ID() string { return n.Attr("id") }

// TestID 返回 data-testid 属性（SPEC-021/026 的稳定选择器首选）。
func (n *Node) TestID() string { return n.Attr("data-testid") }

// Classes 返回 class 列表。
func (n *Node) Classes() []string {
	return strings.Fields(n.Attr("class"))
}

// HasClass 判断是否含指定 class。
func (n *Node) HasClass(c string) bool {
	for _, got := range n.Classes() {
		if got == c {
			return true
		}
	}
	return false
}

// TextContent 返回自身与后代的拼接文本。
func (n *Node) TextContent() string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	n.writeText(&b)
	return b.String()
}

func (n *Node) writeText(b *strings.Builder) {
	if n.Text != "" {
		b.WriteString(n.Text)
		b.WriteByte(' ')
	}
	for _, c := range n.Children {
		c.writeText(b)
	}
}

// Walk 深度优先遍历节点自身与后代（不含 shadow root）。
func (n *Node) Walk(fn func(*Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, c := range n.Children {
		c.Walk(fn)
	}
}

// Match 在 Node 树上按解析后的选择器返回匹配元素（文档顺序）。
//
// 说明：
//   - CSS 走本文件内的最小实现（tag/#id/.class/[attr]/[attr=v]/[attr^=v]/
//     [attr$=v]/[attr*=v]、后代与 > 组合、:nth-of-type(n)），覆盖稳定路径与单测；
//     真实路径由浏览器 querySelectorAll 处理；
//   - XPath 在 Go 匹配器里不支持，返回 nil（真实路径走 document.evaluate）；
//   - open shadow root 递归收集，深度上限 10（SPEC-021 AC-5）。
func MatchNodes(root *Node, sel Selector) []*Node {
	if root == nil {
		return nil
	}
	switch sel.Kind {
	case KindCSS:
		return matchCSS(root, sel.Value)
	case KindXPath:
		return nil
	case KindRole:
		return matchRole(root, sel.Role, sel.Name)
	case KindText:
		return matchText(root, sel.Value)
	case KindLabel:
		return matchAttrOrLabel(root, "aria-label", sel.Value, true)
	case KindPlaceholder:
		return matchAttrContains(root, "placeholder", sel.Value)
	case KindAlt:
		return matchAttrContains(root, "alt", sel.Value)
	case KindTitle:
		return matchAttrContains(root, "title", sel.Value)
	case KindTestID:
		return matchAttr(root, "data-testid", sel.Value)
	default:
		return nil
	}
}

// roots 收集 document + 全部 open shadow root（深度 ≤10）。
func roots(root *Node) []*Node {
	out := []*Node{root}
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		if depth > 10 {
			return
		}
		if n.ShadowRoot != nil {
			out = append(out, n.ShadowRoot)
			walk(n.ShadowRoot, depth+1)
		}
		for _, c := range n.Children {
			walk(c, depth)
		}
	}
	walk(root, 1)
	return out
}

// elements 返回全部元素（含 shadow root 内），文档顺序。
func elements(root *Node) []*Node {
	var out []*Node
	for _, r := range roots(root) {
		r.Walk(func(n *Node) { out = append(out, n) })
	}
	return out
}

func matchAttr(root *Node, name, want string) []*Node {
	var out []*Node
	for _, el := range elements(root) {
		if v := el.Attr(name); v != "" && equalValue(v, want) {
			out = append(out, el)
		}
	}
	return out
}

func matchAttrContains(root *Node, name, want string) []*Node {
	var out []*Node
	for _, el := range elements(root) {
		if v := el.Attr(name); v != "" && containsValue(v, want) {
			out = append(out, el)
		}
	}
	return out
}

// matchAttrOrLabel 处理 label=：aria-label 或关联 <label>/祖先 <label> 的文本。
func matchAttrOrLabel(root *Node, attr, want string, useLabel bool) []*Node {
	var out []*Node
	for _, el := range elements(root) {
		if v := el.Attr(attr); v != "" && containsValue(v, want) {
			out = append(out, el)
			continue
		}
		if useLabel && labelText(el) != "" && containsValue(labelText(el), want) {
			out = append(out, el)
		}
	}
	return out
}

func matchText(root *Node, want string) []*Node {
	wantCompact := Compact(want)
	var out []*Node
	for _, el := range elements(root) {
		if strings.Contains(Compact(el.TextContent()), wantCompact) {
			out = append(out, el)
		}
	}
	return deepestOnly(out)
}

// deepestOnly 只保留"没有匹配后代"的最深元素（与 inject.js 的 text= 语义一致）。
//
// 否则 html/body/容器都会命中，严格模式的首个匹配会变成根节点。
func deepestOnly(nodes []*Node) []*Node {
	var out []*Node
	for i, cand := range nodes {
		nested := false
		for j, other := range nodes {
			if i == j {
				continue
			}
			if containsNode(cand, other) {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, cand)
		}
	}
	return out
}

func containsNode(n *Node, target *Node) bool {
	for _, c := range n.Children {
		if c == target || containsNode(c, target) {
			return true
		}
	}
	return false
}

func matchRole(root *Node, role, name string) []*Node {
	role = strings.ToLower(strings.TrimSpace(role))
	var out []*Node
	for _, el := range elements(root) {
		if implicitRole(el) != role {
			continue
		}
		if name != "" && !EqualText(accessibleName(el), name) {
			continue
		}
		out = append(out, el)
	}
	return out
}

func equalValue(have, want string) bool {
	return strings.EqualFold(Normalize(have), Normalize(want))
}

func containsValue(have, want string) bool {
	return ContainsText(have, want)
}

// implicitRole 是 ARIA 隐式角色映射的最小集（SPEC-021 技术说明）。
func implicitRole(el *Node) string {
	if el == nil {
		return ""
	}
	if r := strings.ToLower(strings.TrimSpace(el.Attr("role"))); r != "" {
		return r
	}
	tag := strings.ToLower(el.Tag)
	typ := strings.ToLower(el.Attr("type"))
	switch tag {
	case "button":
		return "button"
	case "a":
		if el.Attr("href") != "" {
			return "link"
		}
		return ""
	case "img":
		return "img"
	case "li":
		return "listitem"
	case "table":
		return "table"
	case "select":
		return "combobox"
	case "textarea":
		return "textbox"
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return "heading"
	case "input":
		switch typ {
		case "checkbox":
			return "checkbox"
		case "radio":
			return "radio"
		case "button", "submit", "reset", "image":
			return "button"
		case "search":
			return "searchbox"
		case "range":
			return "slider"
		default:
			return "textbox"
		}
	}
	if strings.EqualFold(el.Attr("contenteditable"), "true") {
		return "textbox"
	}
	return ""
}

// accessibleName 计算可访问名的近似值。
func accessibleName(el *Node) string {
	if el == nil {
		return ""
	}
	if v := el.Attr("aria-label"); v != "" {
		return v
	}
	if id := el.ID(); id != "" {
		if lbl := findByForLabel(el, id); lbl != "" {
			return lbl
		}
	}
	if v := ancestorLabelText(el); v != "" {
		return v
	}
	if v := el.Attr("alt"); v != "" {
		return v
	}
	if v := el.Attr("title"); v != "" {
		return v
	}
	if strings.EqualFold(el.Tag, "input") {
		typ := strings.ToLower(el.Attr("type"))
		if typ == "button" || typ == "submit" || typ == "reset" {
			return el.Attr("value")
		}
	}
	return el.TextContent()
}

// labelText 返回显式/隐式 label 文本。
func labelText(el *Node) string {
	if v := el.Attr("aria-label"); v != "" {
		return v
	}
	if id := el.ID(); id != "" {
		if lbl := findByForLabel(el, id); lbl != "" {
			return lbl
		}
	}
	return ancestorLabelText(el)
}

// findByForLabel 在同一个文档树里查 label[for=id]。
func findByForLabel(el *Node, id string) string {
	root := el.rootRef()
	if root == nil {
		return ""
	}
	var found string
	root.Walk(func(n *Node) {
		if found != "" {
			return
		}
		if strings.EqualFold(n.Tag, "label") && n.Attr("for") == id {
			found = n.TextContent()
		}
	})
	return found
}

// ancestorLabelText 返回最近祖先 <label> 的文本。
//
// Node 不保存 parent，因此从根向下查找包含 el 的 label 子树；
// 单测树很小，线性查找足够。
func ancestorLabelText(el *Node) string {
	root := el.rootRef()
	if root == nil {
		return ""
	}
	var found string
	var visit func(n *Node) bool
	visit = func(n *Node) bool {
		if n == el {
			return true
		}
		for _, c := range n.Children {
			if visit(c) {
				if strings.EqualFold(n.Tag, "label") && found == "" {
					found = n.TextContent()
				}
				return true
			}
		}
		return false
	}
	visit(root)
	return found
}

// rootRef 通过包级注册表反查节点所属根；单测用它替代 parent 指针。
var nodeRoots = map[*Node]*Node{}

// RegisterRoot 注册一个 DOM 根，供 label 关联查询使用（测试夹具调用）。
func RegisterRoot(root *Node) {
	for _, el := range elements(root) {
		nodeRoots[el] = root
	}
}

func (n *Node) rootRef() *Node { return nodeRoots[n] }

// ---- CSS 最小实现 ----

type compound struct {
	tag       string
	id        string
	classes   []string
	attrs     []attrTest
	nthOfType int
}

type attrTest struct {
	name  string
	op    byte // 0=存在, '=', '^', '$', '*'
	value string
}

func matchCSS(root *Node, expr string) []*Node {
	parts := splitTopLevel(expr, ',')
	var out []*Node
	for _, p := range parts {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		out = append(out, matchComplex(root, p)...)
	}
	return out
}

// matchComplex 支持 "a b" 后代与 "a > b" 子代组合。
func matchComplex(root *Node, expr string) []*Node {
	tokens, combs := tokenizeChain(expr)
	if len(tokens) == 0 {
		return nil
	}
	all := elements(root)
	var out []*Node
	for _, el := range all {
		if matchChain(el, tokens, combs) {
			out = append(out, el)
		}
	}
	return out
}

// tokenizeChain 把 "div > button span" 拆成 tokens 与组合符（combs[i] 连接 tokens[i] 与 tokens[i+1]）。
func tokenizeChain(expr string) (tokens []string, combs []string) {
	var cur strings.Builder
	var pending string
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if c == '>' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				tokens = append(tokens, s)
				cur.Reset()
				if len(tokens) > 1 {
					combs = append(combs, anyComb(pending))
				}
				pending = ""
			}
			pending = ">"
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				tokens = append(tokens, s)
				cur.Reset()
				if len(tokens) > 1 {
					combs = append(combs, anyComb(pending))
				}
				pending = ""
			} else if pending == "" {
				pending = " "
			}
			continue
		}
		cur.WriteByte(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		tokens = append(tokens, s)
		if len(tokens) > 1 {
			combs = append(combs, anyComb(pending))
		}
	}
	return tokens, combs
}

func anyComb(s string) string {
	if strings.TrimSpace(s) == ">" {
		return ">"
	}
	return " "
}

// tokenizeChain 的组合符目前在 matchChain 里按"祖先/父"统一处理；
// 为保证行为可预测，这里只区分 ">" 与其它（视为后代）。
func matchChain(el *Node, tokens []string, combs []string) bool {
	last := parseCompound(tokens[len(tokens)-1])
	if !matchCompound(el, last) {
		return false
	}
	node := el
	for i := len(tokens) - 2; i >= 0; i-- {
		want := parseCompound(tokens[i])
		child := combs[i] == ">"
		if child {
			node = parentOf(node)
			if node == nil || !matchCompound(node, want) {
				return false
			}
			continue
		}
		// 后代：向上找第一个匹配。
		node = parentOf(node)
		for node != nil && !matchCompound(node, want) {
			node = parentOf(node)
		}
		if node == nil {
			return false
		}
	}
	return true
}

func parseCompound(s string) compound {
	s = strings.TrimSpace(s)
	c := compound{tag: "*"}
	var b strings.Builder
	flushTag := func() {
		if b.Len() > 0 {
			c.tag = b.String()
			b.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '#':
			flushTag()
			start := i + 1
			j := start
			for j < len(s) && isIdent(s[j]) {
				j++
			}
			c.id = s[start:j]
			i = j - 1
		case '.':
			flushTag()
			start := i + 1
			j := start
			for j < len(s) && isIdent(s[j]) {
				j++
			}
			c.classes = append(c.classes, s[start:j])
			i = j - 1
		case '[':
			flushTag()
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return c
			}
			c.attrs = append(c.attrs, parseAttr(s[i+1:i+end]))
			i += end
		case ':':
			flushTag()
			if strings.HasPrefix(s[i:], ":nth-of-type(") {
				start := i + len(":nth-of-type(")
				end := strings.IndexByte(s[start:], ')')
				if end < 0 {
					return c
				}
				if n, err := strconv.Atoi(strings.TrimSpace(s[start : start+end])); err == nil {
					c.nthOfType = n
				}
				i = start + end
			}
		default:
			b.WriteByte(s[i])
		}
	}
	flushTag()
	c.tag = strings.ToLower(c.tag)
	return c
}

func parseAttr(s string) attrTest {
	s = strings.TrimSpace(s)
	for _, op := range []string{"^=", "$=", "*=", "="} {
		if idx := strings.Index(s, op); idx > 0 {
			name := strings.TrimSpace(s[:idx])
			val := strings.TrimSpace(s[idx+len(op):])
			val = strings.Trim(val, `"'`)
			return attrTest{name: name, op: op[0], value: val}
		}
	}
	return attrTest{name: strings.Trim(s, `"'`)}
}

func matchCompound(el *Node, c compound) bool {
	if el == nil {
		return false
	}
	if c.tag != "" && c.tag != "*" && !strings.EqualFold(el.Tag, c.tag) {
		return false
	}
	if c.id != "" && el.ID() != c.id {
		return false
	}
	for _, cls := range c.classes {
		if !el.HasClass(cls) {
			return false
		}
	}
	for _, a := range c.attrs {
		have := el.Attr(a.name)
		if a.op == 0 {
			if have == "" && !hasAttr(el, a.name) {
				return false
			}
			continue
		}
		switch a.op {
		case '=':
			if have != a.value {
				return false
			}
		case '^':
			if !strings.HasPrefix(have, a.value) {
				return false
			}
		case '$':
			if !strings.HasSuffix(have, a.value) {
				return false
			}
		case '*':
			if !strings.Contains(have, a.value) {
				return false
			}
		}
	}
	if c.nthOfType > 0 {
		parent := parentOf(el)
		if parent == nil {
			return false
		}
		idx := 0
		for _, sib := range parent.Children {
			if strings.EqualFold(sib.Tag, el.Tag) {
				idx++
				if sib == el {
					break
				}
			}
		}
		if idx != c.nthOfType {
			return false
		}
	}
	return true
}

func hasAttr(el *Node, name string) bool {
	if el.Attrs == nil {
		return false
	}
	for k := range el.Attrs {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

func parentOf(el *Node) *Node {
	root := el.rootRef()
	if root == nil || root == el {
		return nil
	}
	var found *Node
	var visit func(n *Node)
	visit = func(n *Node) {
		if found != nil {
			return
		}
		for _, c := range n.Children {
			if c == el {
				found = n
				return
			}
			visit(c)
		}
		if n.ShadowRoot != nil {
			if n.ShadowRoot == el {
				found = n
				return
			}
			visit(n.ShadowRoot)
		}
	}
	visit(root)
	return found
}

func isIdent(b byte) bool {
	return b == '-' || b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// splitTopLevel 按分隔符切分，忽略方括号/引号内的分隔符。
func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth := 0
	var q byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == q {
				q = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			q = c
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}
