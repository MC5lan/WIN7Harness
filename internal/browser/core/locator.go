package core

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Modifier 是按位组合的修饰键，取值与 CDP 的 modifiers 位掩码一致。
type Modifier int

const (
	ModAlt     Modifier = 1
	ModControl Modifier = 2
	ModMeta    Modifier = 4
	ModShift   Modifier = 8
)

// Position 是相对元素左上角的点击坐标。
type Position struct {
	X float64
	Y float64
}

// Button 是鼠标按键，零值等价 ButtonLeft（SPEC-023 AC-1/AC-4 需要右/中键）。
type Button string

const (
	ButtonLeft   Button = "left"
	ButtonRight  Button = "right"
	ButtonMiddle Button = "middle"
)

// ActionOptions 是所有动作的公共参数。
//
// 新增参数只允许加字段，不改签名（ADR-003）。StepName/Meta 供 M6 trace 使用，
// M1 阶段允许为空。
type ActionOptions struct {
	// Timeout 为零表示按所处阶段取引擎的 LocatorTimeout / ActionTimeout。
	Timeout time.Duration
	// Force 跳过部分 actionability 检查（遮挡与可见性）。
	Force bool
	// Position 为 nil 表示点击元素中心。
	Position *Position
	// Modifiers 是按键修饰符。
	Modifiers []Modifier
	// Button 是鼠标按键，空串等价 ButtonLeft。
	Button Button
	// ClickCount 是连击次数，0 表示 1（2 表示双击，SPEC-023 AC-3）。
	ClickCount int
	// Delay 是 Type 逐字符输入的间隔（SPEC-023）。
	Delay time.Duration
	// StepName 是 trace 里的步骤名。
	StepName string
	// Meta 是附加到 trace 的自定义字段。
	Meta map[string]string
	// SkipFailureArtifacts 让本次动作失败时不抓产物。
	// 仅用于 select 的 Labels/Values/Indexes 试探：中间失败、最终成功时不能落盘（SPEC-027 AC-5）。
	SkipFailureArtifacts bool
}

// SelectOptions 描述 select 的选中目标，三种方式互斥使用。
type SelectOptions struct {
	Values  []string
	Labels  []string
	Indexes []int
}

// ScrollDirection 是滚动方向。
type ScrollDirection string

const (
	ScrollDown   ScrollDirection = "down"
	ScrollUp     ScrollDirection = "up"
	ScrollTop    ScrollDirection = "top"
	ScrollBottom ScrollDirection = "bottom"
)

// ScrollOptions 是滚动参数。
type ScrollOptions struct {
	Direction ScrollDirection
	// Amount 是像素量，仅 up/down 有意义；0 表示一屏。
	Amount int
}

// Locator 是元素的惰性引用：构造不解析，动作时才定位并等待。
//
// 方法集与 SPEC-020 清单一致（12 个动作/查询方法），额外方法是后续票据明确要求的：
//   - First/Last/Nth：FR-1.3 严格模式收窄；
//   - Uncheck：SPEC-023 AC-9（与 Check 成对，避免用 Check 传状态）。
type Locator interface {
	Click(ctx context.Context, opt ActionOptions) error
	Fill(ctx context.Context, value string, opt ActionOptions) error
	Type(ctx context.Context, text string, opt ActionOptions) error
	Press(ctx context.Context, key string, opt ActionOptions) error
	Select(ctx context.Context, sel SelectOptions, opt ActionOptions) error
	Check(ctx context.Context, opt ActionOptions) error
	Uncheck(ctx context.Context, opt ActionOptions) error
	Hover(ctx context.Context, opt ActionOptions) error
	Focus(ctx context.Context, opt ActionOptions) error
	Scroll(ctx context.Context, opt ScrollOptions, act ActionOptions) error
	Wait(ctx context.Context, state WaitState, opt ActionOptions) error
	Count(ctx context.Context) (int, error)
	Text(ctx context.Context) (string, error)
	Attribute(ctx context.Context, name string) (string, bool, error)

	// First/Last/Nth 收窄匹配集合；未收窄时多匹配返回 StrictModeError。
	// 与 Playwright 一致：Nth 接受负索引（-1 是最后一个）。
	First() Locator
	Last() Locator
	Nth(index int) Locator
}

// ---- 选择器语法（SPEC-021）----

// SelectorKind 是选择器语法类别。
type SelectorKind string

const (
	KindCSS         SelectorKind = "css"
	KindXPath       SelectorKind = "xpath"
	KindText        SelectorKind = "text"
	KindRole        SelectorKind = "role"
	KindLabel       SelectorKind = "label"
	KindPlaceholder SelectorKind = "placeholder"
	KindAlt         SelectorKind = "alt"
	KindTitle       SelectorKind = "title"
	KindTestID      SelectorKind = "testid"
)

// ScopeStep 是元素引用到真实 DOM 的有序作用域链：进入 iframe 或 open shadow host。
//
// 与 Frames 并存：Frames 只表达 iframe 链（旧行为），Scope 能表达
// frame→shadow→frame 交替，且带 kind 便于选择 contentDocument 还是 shadowRoot。
type ScopeStep struct {
	Kind     string `json:"kind"` // "frame" | "shadow"
	Selector string `json:"selector"`
}

// Selector 是解析后的选择器。
//
// Role/Name 只在 KindRole 时有意义；Value 对其它类别是匹配值。
// Raw 保留原始串（错误与日志里截断），Frames 是链式进入 iframe 的选择器。
type Selector struct {
	Raw    string
	Kind   SelectorKind
	Value  string
	Role   string
	Name   string
	Frames []string
	// Scope 是编号元素在 observe 时记录的作用域链；为空表示主文档。
	Scope []ScopeStep
	// ClosedShadow 为 true 时显式只查 closed shadow root（closed= 修饰符）。
	ClosedShadow bool
}

// selectorPrefixes 是九类语法的前缀集合。
var selectorPrefixes = map[string]SelectorKind{
	"css":         KindCSS,
	"xpath":       KindXPath,
	"text":        KindText,
	"role":        KindRole,
	"label":       KindLabel,
	"placeholder": KindPlaceholder,
	"alt":         KindAlt,
	"title":       KindTitle,
	"testid":      KindTestID,
}

// ParseSelector 解析选择器字符串。
//
// 规则（SPEC-021）：
//   - 无前缀默认 CSS；
//   - 以 // 或 .. 开头视为 XPath（Playwright 习惯）；
//   - 已知前缀 + "=" 走对应语法，值可用单/双引号包裹；
//   - role=button[name="登录"] 支持 name 过滤；
//   - 可选 closed= 修饰符显式只查 closed shadow root（如 closed=#x、closed=text=提交）；
//   - 其余含 "=" 的串按 CSS 处理（例如 [data-x=1]），不误判为未知前缀。
func ParseSelector(raw string) (Selector, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Selector{}, NewInvalidSelector("locator", raw, "选择器不能为空")
	}
	if len(raw) > 4096 {
		return Selector{}, NewInvalidSelector("locator", raw, "选择器过长（上限 4096 字符）")
	}

	sel := Selector{Raw: raw}
	body := raw
	if strings.HasPrefix(strings.ToLower(body), "closed=") {
		sel.ClosedShadow = true
		body = strings.TrimSpace(body[len("closed="):])
		if body == "" {
			return Selector{}, NewInvalidSelector("locator", raw, "closed= 缺少选择器")
		}
	}
	if strings.HasPrefix(body, "//") || strings.HasPrefix(body, "..") {
		sel.Kind = KindXPath
		sel.Value = body
		return sel, nil
	}

	prefix, rest, ok := splitSelectorPrefix(body)
	if !ok {
		sel.Kind = KindCSS
		sel.Value = body
		return sel, nil
	}
	kind := selectorPrefixes[strings.ToLower(prefix)]
	sel.Kind = kind
	rest = strings.TrimSpace(rest)

	if kind == KindRole {
		role, name, err := parseRoleSelector(rest)
		if err != nil {
			return Selector{}, NewInvalidSelector("locator", raw, err.Error())
		}
		sel.Role = role
		sel.Name = name
		return sel, nil
	}

	val, err := unquoteSelector(rest)
	if err != nil {
		return Selector{}, NewInvalidSelector("locator", raw, err.Error())
	}
	if strings.TrimSpace(val) == "" {
		return Selector{}, NewInvalidSelector("locator", raw, "前缀 "+string(kind)+"= 缺少匹配值")
	}
	sel.Value = val
	return sel, nil
}

func splitSelectorPrefix(raw string) (prefix, rest string, ok bool) {
	i := strings.IndexByte(raw, '=')
	if i <= 0 {
		return "", "", false
	}
	head := raw[:i]
	for _, r := range head {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return "", "", false
		}
	}
	if _, known := selectorPrefixes[strings.ToLower(head)]; !known {
		return "", "", false
	}
	return head, raw[i+1:], true
}

func parseRoleSelector(rest string) (role, name string, err error) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", fmt.Errorf("role= 缺少角色名")
	}
	i := 0
	for i < len(rest) {
		c := rest[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9') || (i > 0 && c == '-') {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return "", "", fmt.Errorf("role= 缺少合法角色名")
	}
	role = rest[:i]
	rest = strings.TrimSpace(rest[i:])
	if rest == "" {
		return role, "", nil
	}
	if !strings.HasPrefix(rest, "[") || !strings.HasSuffix(rest, "]") {
		return "", "", fmt.Errorf("role= 的 name 过滤应形如 [name=\"登录\"]")
	}
	inner := strings.TrimSpace(rest[1 : len(rest)-1])
	// 按第一个 "=" 分离 key/value，允许 [name = "x"] 这类带空格写法；
	// 仍然只接受 name 这一个过滤键。
	eq := strings.IndexByte(inner, '=')
	if eq < 0 || !strings.EqualFold(strings.TrimSpace(inner[:eq]), "name") {
		return "", "", fmt.Errorf("role= 只支持 [name=...] 过滤，收到 %q", inner)
	}
	val, uerr := unquoteSelector(strings.TrimSpace(inner[eq+1:]))
	if uerr != nil {
		return "", "", uerr
	}
	if strings.TrimSpace(val) == "" {
		return "", "", fmt.Errorf("role= 的 name 过滤不能为空")
	}
	return role, val, nil
}

func unquoteSelector(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			q := s[0]
			body := s[1 : len(s)-1]
			var b strings.Builder
			for i := 0; i < len(body); i++ {
				if body[i] == '\\' && i+1 < len(body) {
					i++
					b.WriteByte(body[i])
					continue
				}
				if body[i] == q {
					return "", fmt.Errorf("字符串中出现未转义的 %q", string(q))
				}
				b.WriteByte(body[i])
			}
			return b.String(), nil
		}
	}
	if strings.HasPrefix(s, `"`) || strings.HasPrefix(s, `'`) {
		return "", fmt.Errorf("引号未闭合")
	}
	return s, nil
}

// NormalizeText 把空白折叠成单空格并去首尾空白。
func NormalizeText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// CompactText 移除全部空白并转小写，用于 text= 的子串匹配（SPEC-021 AC-6）。
func CompactText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case ' ', '\t', '\r', '\n', '\u00a0', '\u3000':
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// EqualText 判断两段文本在归一化后是否相等（忽略大小写）。
func EqualText(a, b string) bool {
	return strings.EqualFold(NormalizeText(a), NormalizeText(b))
}

// ContainsText 判断文本是否包含子串（归一化、忽略大小写）。
func ContainsText(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(NormalizeText(haystack)), strings.ToLower(NormalizeText(needle)))
}
