package locator

import (
	"time"
)

// Condition 是 actionability 六条件（SPEC-022）。
type Condition string

const (
	CondAttached       Condition = "attached"
	CondVisible        Condition = "visible"
	CondStable         Condition = "stable"
	CondEnabled        Condition = "enabled"
	CondEditable       Condition = "editable"
	CondReceivesEvents Condition = "receives_events"
)

// State 是一次 actionability 探测的结果快照。
type State struct {
	// Exists 表示元素已在 DOM 中。
	Exists bool
	// Visible 为 display/visibility/opacity 与几何尺寸的综合结果。
	Visible bool
	// Stable 表示连续两帧的 boundingRect 一致且无 running 动画。
	Stable bool
	// Enabled 对应 disabled / aria-disabled。
	Enabled bool
	// Editable 对应 input/textarea/contenteditable 可写。
	Editable bool
	// ReceivesEvents 表示元素中心点命中的是被测元素或其后代。
	ReceivesEvents bool
	// Blocker 是遮挡元素的描述（选择器或文本），用于 ErrBlocked。
	Blocker string
}

// Requirement 描述某类动作需要检查的条件集合。
//
// Editable 为 true 时额外检查 editable（fill/type）；receives-events 与
// stable 在 Force 为 true 时跳过（SPEC-022 未决问题的默认方案）。
type Requirement struct {
	Editable bool
	Force    bool
	// AttachedOnly 只要求元素在 DOM 中（读文本/属性用），跳过其余五条件。
	AttachedOnly bool
	// SkipScroll 让动作前不做 scrollIntoView（读操作不需要滚屏）。
	SkipScroll bool
}

// Check 按顺序检查六条件，返回第一个不满足的条件与原因。
//
// 返回值 ok=true 表示可以执行动作；reason 为空。
func Check(st State, req Requirement) (ok bool, reason Condition, detail string) {
	if !st.Exists {
		return false, CondAttached, "元素不在 DOM 中"
	}
	if req.AttachedOnly {
		return true, "", ""
	}
	if !req.Force && !st.Visible {
		return false, CondVisible, "元素不可见"
	}
	if req.Editable {
		if !st.Editable {
			return false, CondEditable, "元素不可编辑"
		}
	}
	if !st.Enabled {
		return false, CondEnabled, "元素被禁用"
	}
	if !req.Force && !st.Stable {
		return false, CondStable, "元素位置未稳定"
	}
	if !req.Force && !st.ReceivesEvents {
		detail := "元素中心点未命中自身"
		if st.Blocker != "" {
			detail = "被 " + st.Blocker + " 遮挡"
		}
		return false, CondReceivesEvents, detail
	}
	return true, "", ""
}

// PollInterval 返回第 attempt 次重试前应等待的时长。
//
// 50ms 起步、指数退避、上限 500ms（SPEC-022 范围）。
func PollInterval(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	d := 50 * time.Millisecond
	for i := 0; i < attempt && d < 500*time.Millisecond; i++ {
		d *= 2
	}
	if d > 500*time.Millisecond {
		d = 500 * time.Millisecond
	}
	return d
}

// Rect 是可比较的元素外框（逻辑像素）。
type Rect struct {
	X float64
	Y float64
	W float64
	H float64
}

// SameRect 判断两次外框是否在容差内一致（默认 0.5px）。
func SameRect(a, b Rect, tolerance float64) bool {
	if tolerance <= 0 {
		tolerance = 0.5
	}
	return abs(a.X-b.X) <= tolerance &&
		abs(a.Y-b.Y) <= tolerance &&
		abs(a.W-b.W) <= tolerance &&
		abs(a.H-b.H) <= tolerance
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
