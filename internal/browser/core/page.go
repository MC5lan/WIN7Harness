package core

import (
	"context"
	"time"
)

// PageOptions 是打开页面的参数。
type PageOptions struct {
	// URL 非空时创建后立即导航。
	URL string
	// WaitUntil 是导航完成的判定点，零值等价于 WaitUntilLoad。
	WaitUntil WaitUntil
}

// WaitUntil 是导航完成的判定点，对应 FR-1.16 的四档语义。
type WaitUntil string

const (
	WaitUntilCommit           WaitUntil = "commit"
	WaitUntilDOMContentLoaded WaitUntil = "domcontentloaded"
	WaitUntilLoad             WaitUntil = "load"
	WaitUntilNetworkIdle      WaitUntil = "networkidle"
)

// GotoOptions 是导航参数。
type GotoOptions struct {
	WaitUntil WaitUntil
	Timeout   time.Duration
	Referer   string
}

// WaitOptions 是 waitForURL / Wait 的通用参数。
type WaitOptions struct {
	Timeout time.Duration
	State   WaitState
}

// WaitState 是元素等待状态。
type WaitState string

const (
	StateAttached WaitState = "attached"
	StateVisible  WaitState = "visible"
	StateHidden   WaitState = "hidden"
	StateDetached WaitState = "detached"
)

// ScreenshotOptions 是截图参数。
//
// Format 为空时沿用 PNG；FullPage、Clip 与非 1 的缩放属于 M3 增强能力。
// Scale 仅用于全页截图（0 或 1 表示默认 1）；非全页且未设置 Clip 时传入其他
// Scale 值会返回 invalid_screenshot。Clip 非空时由 Clip.Scale 控制裁剪缩放
// （0 默认 1），此时忽略顶层 Scale。
type ScreenshotOptions struct {
	FullPage bool
	Format   string // "png" | "jpeg"；空值等价 "png"
	Quality  int    // JPEG 质量 0..100；0 表示使用浏览器默认质量
	Clip     *Clip
	Scale    float64 // 全页缩放，0 或 1 等价默认 1
}

// Clip 是截图裁剪区域。
//
// X/Y/Width/Height 是页面文档坐标下的 CSS 像素（与 CDP clip 一致）；若从
// getBoundingClientRect() 等视口坐标构造，需要加上 window.scrollX/window.scrollY。
// Scale 是裁剪区域缩放，0 默认 1。
type Clip struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
	Scale  float64
}

// Event 是页面级事件（load / console / pageerror / popup / dialog）。
type Event struct {
	Type    string
	PageID  string
	URL     string
	Message string
	// Data 留给具体实现携带结构化负载（例如 dialog 类型）。
	Data map[string]string
}

// EventHandler 处理页面事件；返回后不再调用。
type EventHandler func(Event)

// Page 是一个标签页。
type Page interface {
	// ID 是稳定的页面标识（生命周期内不变）。
	ID() string
	// URL 返回当前 URL（可能滞后于真实导航，仅作展示）。
	URL() string
	// Title 返回页面标题。
	Title(ctx context.Context) (string, error)
	// Goto 导航到指定地址。
	Goto(ctx context.Context, url string, opt GotoOptions) error
	// Reload 重新加载当前页。
	Reload(ctx context.Context, opt GotoOptions) error
	// GoBack / GoForward 走历史记录。
	GoBack(ctx context.Context, opt GotoOptions) error
	GoForward(ctx context.Context, opt GotoOptions) error
	// WaitForURL 等待 URL 命中 glob（含 *）或子串。
	WaitForURL(ctx context.Context, pattern string, opt WaitOptions) error
	// Locator 按选择器定位元素（语法见 SPEC-021）。
	Locator(selector string) Locator
	// Frame 进入子 frame。
	Frame(selector string) FrameLocator
	// Screenshot 截图（M3 完整实现）。
	Screenshot(ctx context.Context, opt ScreenshotOptions) ([]byte, error)
	// On 订阅页面事件，返回取消订阅函数。
	On(eventType string, fn EventHandler) (unsubscribe func())
	// Close 关闭页面。
	Close(ctx context.Context) error
}
