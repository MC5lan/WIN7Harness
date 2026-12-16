package core

// Frame 是一个 frame 的句柄（主 frame 与 iframe 同一抽象）。
type Frame interface {
	// URL 返回 frame 当前 URL。
	URL() string
	// Name 返回 frame 的 name / id。
	Name() string
	// Locator 在 frame 内定位元素。
	Locator(selector string) Locator
	// Frame 进入更深一层的子 frame。
	Frame(selector string) FrameLocator
}

// FrameLocator 用于链式进入 iframe，例如 page.Frame("#outer").Locator("#inner")。
//
// 与 Frame 分开是因为 locator 链需要保留"尚未解析"的语义：
// 解析失败要报 NotVisibleError / DetachedError（见 errors.go，本包不提供 Err* 哨兵变量），
// 而不是在构造期失败。
type FrameLocator interface {
	// Locator 在目标 frame 内定位元素。
	Locator(selector string) Locator
	// Frame 继续下沉一层。
	Frame(selector string) FrameLocator
}
