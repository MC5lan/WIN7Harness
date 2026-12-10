package core

import (
	"context"
	"time"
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
