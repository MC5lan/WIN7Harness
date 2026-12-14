package core

import "context"

// ContextOptions 描述一个隔离上下文的初始状态。
//
// 本票据只定义结构（M5 才实现 storageState 导入、设备仿真与权限授予）；
// 字段先占位，避免届时修改接口签名。
type ContextOptions struct {
	// StorageState 为 nil 表示空上下文（不继承任何登录态）。
	StorageState *StorageState
	// Viewport 为 nil 表示使用引擎默认视口。
	Viewport *Viewport
	// Permissions 是显式授予的权限，默认全部拒绝。
	Permissions []Permission
	// Locale 形如 "zh-CN"；空串表示引擎默认。
	Locale string
	// TimezoneID 形如 "Asia/Shanghai"；空串表示引擎默认。
	TimezoneID string
	// Isolated 为 true 时创建临时隔离 Context（Target.createBrowserContext）。
	// 零值表示默认持久 Context，复用引擎的 user-data-dir（登录窗口场景）。
	Isolated bool
}

// Viewport 是设备仿真参数（M5 实现）。
type Viewport struct {
	Width             int
	Height            int
	DeviceScaleFactor float64
	Mobile            bool
	HasTouch          bool
}

// Permission 是浏览器权限名，例如 "geolocation"、"clipboard-read"。
type Permission string

// Cookie 是 storageState 中的一条 Cookie（M5 实现）。
type Cookie struct {
	Name     string
	Value    string
	Domain   string
	Path     string
	Expires  float64
	HTTPOnly bool
	Secure   bool
	SameSite string
}

// KeyValue 是 localStorage 的一条键值。
type KeyValue struct {
	Name  string
	Value string
}

// OriginStorage 是一个 origin 的本地存储快照。
type OriginStorage struct {
	Origin       string
	LocalStorage []KeyValue
}

// StorageState 是 Cookie + localStorage 的可序列化快照。
type StorageState struct {
	Cookies []Cookie
	Origins []OriginStorage
}

// Context 是一个隔离的浏览上下文：Cookie、缓存、localStorage、权限互不影响。
type Context interface {
	// NewPage 在上下文中打开新页面。
	NewPage(ctx context.Context, opt PageOptions) (Page, error)
	// Pages 返回当前页面列表。
	Pages() []Page
	// Options 返回创建时的选项。
	Options() ContextOptions
	// Close 关闭上下文及其页面。
	Close(ctx context.Context) error
}
