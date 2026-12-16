package core

import "context"

// 本文件是编译期契约：一旦有人删掉接口里的方法或改了签名，这里会先编译失败，
// 而不是等到 M1 的实现或工具层才暴露。

// locatorSurface 是 SPEC-020 要求的 Locator 方法集（FR-1.1）。
type locatorSurface interface {
	Click(ctx context.Context, opt ActionOptions) error
	Fill(ctx context.Context, value string, opt ActionOptions) error
	Type(ctx context.Context, text string, opt ActionOptions) error
	Press(ctx context.Context, key string, opt ActionOptions) error
	Select(ctx context.Context, sel SelectOptions, opt ActionOptions) error
	Check(ctx context.Context, opt ActionOptions) error
	Hover(ctx context.Context, opt ActionOptions) error
	Focus(ctx context.Context, opt ActionOptions) error
	Scroll(ctx context.Context, opt ScrollOptions, act ActionOptions) error
	Wait(ctx context.Context, state WaitState, opt ActionOptions) error
	Count(ctx context.Context) (int, error)
	Text(ctx context.Context) (string, error)
	Attribute(ctx context.Context, name string) (string, bool, error)
}

// 断言：core.Locator 必须覆盖上面全部方法。
var _ locatorSurface = (Locator)(nil)

// locatorExtensions 是票据序列追加的方法（不在 SPEC-020 原始清单内）：
//   - First/Last/Nth：SPEC-021 / FR-1.3 严格模式收窄；
//   - Uncheck：SPEC-023 AC-9。
//
// 单独断言，避免以后有人把"扩展"当"票据要求"删掉，也避免把清单本身写松。
type locatorExtensions interface {
	Uncheck(ctx context.Context, opt ActionOptions) error
	First() Locator
	Last() Locator
	Nth(index int) Locator
}

var _ locatorExtensions = (Locator)(nil)

// engineSurface 断言 Engine 暴露观测所需的超时与生命周期方法。
type engineSurface interface {
	Name() string
	Timeouts() Timeouts
	NewContext(ctx context.Context, opt ContextOptions) (Context, error)
	Contexts() []Context
	Close(ctx context.Context) error
}

var _ engineSurface = (Engine)(nil)

// pageSurface 断言 Page 暴露导航、定位与事件方法。
type pageSurface interface {
	ID() string
	URL() string
	Title(ctx context.Context) (string, error)
	Goto(ctx context.Context, url string, opt GotoOptions) error
	Reload(ctx context.Context, opt GotoOptions) error
	GoBack(ctx context.Context, opt GotoOptions) error
	GoForward(ctx context.Context, opt GotoOptions) error
	WaitForURL(ctx context.Context, pattern string, opt WaitOptions) error
	Locator(selector string) Locator
	Frame(selector string) FrameLocator
	Screenshot(ctx context.Context, opt ScreenshotOptions) ([]byte, error)
	On(eventType string, fn EventHandler) (unsubscribe func())
	Close(ctx context.Context) error
}

var _ pageSurface = (Page)(nil)
