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

	// UserAgent 为可选的自定义 UA；空串表示引擎默认。
	UserAgent string
	// AcceptLanguage 为可选的自定义 Accept-Language 头；空串表示引擎默认。
	AcceptLanguage string
	// Platform 为可选的 navigator.platform 覆盖；空串表示引擎默认。
	Platform string
	// Geolocation 为可选的地理位置覆盖；nil 表示不覆盖。
	Geolocation *Geolocation
	// ColorScheme 为可选的颜色方案覆盖（"light" | "dark"）；空串表示不覆盖。
	ColorScheme string
	// ReducedMotion 为可选的减少动画覆盖（"reduce" | "no-preference"）；空串表示不覆盖。
	ReducedMotion string
	// CPUThrottlingRate 为可选的 CPU 降速倍率（0 表示不设置，1 为关闭，>=1 生效）。
	CPUThrottlingRate float64
}

// Geolocation 是地理位置仿真参数（SPEC-061）。
type Geolocation struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Accuracy  float64 `json:"accuracy,omitempty"`
}

// Viewport 是设备仿真参数（M5 实现）。
type Viewport struct {
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	DeviceScaleFactor float64 `json:"deviceScaleFactor"`
	Mobile            bool    `json:"mobile"`
	HasTouch          bool    `json:"hasTouch"`
}

// Permission 是浏览器权限名，例如 "geolocation"、"clipboard-read"。
type Permission string

// Cookie 是 storageState 中的一条 Cookie（M5 实现）。
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite,omitempty"`
}

// KeyValue 是 localStorage 的一条键值。
type KeyValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// OriginStorage 是一个 origin 的本地存储快照。
type OriginStorage struct {
	Origin       string     `json:"origin"`
	LocalStorage []KeyValue `json:"localStorage"`
}

// StorageState 是 Cookie + localStorage 的可序列化快照。
type StorageState struct {
	Cookies []Cookie        `json:"cookies"`
	Origins []OriginStorage `json:"origins"`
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
