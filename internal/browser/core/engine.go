package core

import (
	"context"
	"time"
)

// Timeouts 是三类独立超时。默认值按 SPEC-020 固定：选择器 5s、动作 8s、导航 30s。
type Timeouts struct {
	Locator    time.Duration
	Action     time.Duration
	Navigation time.Duration
}

// DefaultTimeouts 返回票据约定的默认值。
func DefaultTimeouts() Timeouts {
	return Timeouts{
		Locator:    5 * time.Second,
		Action:     8 * time.Second,
		Navigation: 30 * time.Second,
	}
}

// Normalize 把零值补成默认值，避免调用方漏填导致立即超时或无限等待。
func (t Timeouts) Normalize() Timeouts {
	d := DefaultTimeouts()
	if t.Locator <= 0 {
		t.Locator = d.Locator
	}
	if t.Action <= 0 {
		t.Action = d.Action
	}
	if t.Navigation <= 0 {
		t.Navigation = d.Navigation
	}
	return t
}

// Capability 是引擎可选能力的位集。零值表示未声明可选能力（fail closed）。
type Capability uint32

const (
	// CapabilityContextIsolation：隔离 BrowserContext（独立 Cookie/cache/localStorage/权限）。
	CapabilityContextIsolation Capability = 1 << iota
	// CapabilityOOPIF：跨域 iframe / OOPIF 子会话路由。
	CapabilityOOPIF
	// CapabilityClosedShadow：closed shadow root 内元素定位。
	CapabilityClosedShadow
	// CapabilityFileUpload：文件选择器拦截与本地文件上传（M3）。
	CapabilityFileUpload
	// CapabilityPDF：按参数打印 PDF 并通过 CDP 流落盘（M3）。
	CapabilityPDF
	// CapabilityScreenshot：全页、元素 clip 与缩放截图（M3 增强；默认视口截图不受此位限制）。
	CapabilityScreenshot
	// CapabilityHAR：Network 事件采集与 HAR 1.2 生成导出（M4，SPEC-051）。
	CapabilityHAR
	// CapabilityRoute：Fetch 路由、Mock 与请求改写（M4，SPEC-052）。
	CapabilityRoute
	// CapabilityAuth：HTTP Auth 自动应答（M4，SPEC-053）。
	CapabilityAuth
	// CapabilityNetworkEmulation：Service Worker 控制与离线/限速仿真（M4，SPEC-054）。
	CapabilityNetworkEmulation
	// CapabilityStorage：Cookie/WebStorage/storageState 读写与导出（M5，SPEC-058）。
	CapabilityStorage
	// CapabilityEmulation：设备/UA/语言/时区/地理位置/媒体/CPU 仿真与权限授予（M5，SPEC-058）。
	CapabilityEmulation
	// CapabilityTrace：Trace 采集、脱敏、zip 与查看器，以及失败自动归档扩展（M6，SPEC-065）。
	CapabilityTrace
	// CapabilityVideo：Page.startScreencast 帧捕获与可选 WebM 编码（M6，SPEC-065）。
	CapabilityVideo
	// CapabilityVisual：locator clip 截图、baseline/diff/阈值与审批流程（M6，SPEC-065）。
	CapabilityVisual
	// CapabilitiesM2 是 M2 可选能力对应的引擎能力集。
	CapabilitiesM2 = CapabilityContextIsolation | CapabilityOOPIF | CapabilityClosedShadow
	// CapabilitiesM3 是 M3 已声明可选能力集。
	CapabilitiesM3 = CapabilityFileUpload | CapabilityPDF | CapabilityScreenshot
	// CapabilitiesM4 是 M4 已声明可选能力集（HAR、Fetch 路由、HTTP Auth 与网络仿真；后续票按需追加）。
	CapabilitiesM4 = CapabilityHAR | CapabilityRoute | CapabilityAuth | CapabilityNetworkEmulation
	// CapabilitiesM5 是 M5 已声明可选能力集（存储态与仿真；SPEC-058 定义）。
	CapabilitiesM5 = CapabilityStorage | CapabilityEmulation
	// CapabilitiesM6 是 M6 已声明可选能力集（Trace、录屏与视觉回归；SPEC-065 定义）。
	CapabilitiesM6 = CapabilityTrace | CapabilityVideo | CapabilityVisual
)

// Has 报告当前位集是否包含 want 中的全部能力。
func (c Capability) Has(want Capability) bool { return c&want == want }

// EngineOptions 是打开一个引擎实例的参数。
//
// 字段来源：票据要求的超时覆盖、观测点，以及 BrowserConfig 里已有的执行路径、
// headless 与白名单信息（供实现层复用，不在此处解释）。
type EngineOptions struct {
	Name string
	// Capabilities 由装配层按实际选中的引擎声明；page 层只按声明放行能力。
	Capabilities   Capability
	Timeouts       Timeouts
	Observer       Observer
	Headless       bool
	ExecutablePath string
	UserDataDir    string
	AllowedHosts   []string
	// AllowedLocalPaths 是装配层注入的本地白名单根绝对路径，第一项作为相对路径基准；
	// 空表示 page 层全部拒绝。
	AllowedLocalPaths []string
	ReadOnly          bool
	// BlockPost 在只读模式下额外拦截 POST（与 BrowserConfig.BlockPostInReadOnly 对齐）。
	BlockPost bool
	// ArtifactsDir 是失败产物根目录；空表示不启用落盘（独立 page 测试默认静默）。
	// 生产路径由装配层注入绝对路径，page 包不依赖 internal/core。
	ArtifactsDir string
	// ArtifactsRetentionDays 是失败产物保留天数；0 等价默认 3 天，负数表示不自动清理。
	ArtifactsRetentionDays int
	// MaxContexts 是同时存活的 Context 上限；0 等价默认 4。
	MaxContexts int
	// MaxPagesPerContext 是单个 Context 的页面上限；0 等价默认 8。
	MaxPagesPerContext int
	// ContextIdleTimeout 是空 Context 的空闲回收时长；0 等价默认 10 分钟。
	ContextIdleTimeout time.Duration
}

// Context 资源上限默认值（SPEC-035）。
const (
	DefaultMaxContexts        = 4
	DefaultMaxPagesPerContext = 8
	DefaultContextIdleTimeout = 10 * time.Minute
)

// Normalize 补齐默认值。
func (o EngineOptions) Normalize() EngineOptions {
	o.Timeouts = o.Timeouts.Normalize()
	if o.Observer == nil {
		o.Observer = NopObserver{}
	}
	if o.ArtifactsRetentionDays == 0 {
		o.ArtifactsRetentionDays = 3
	}
	if o.MaxContexts <= 0 {
		o.MaxContexts = DefaultMaxContexts
	}
	if o.MaxPagesPerContext <= 0 {
		o.MaxPagesPerContext = DefaultMaxPagesPerContext
	}
	if o.ContextIdleTimeout <= 0 {
		o.ContextIdleTimeout = DefaultContextIdleTimeout
	}
	return o
}

// Engine 是一个浏览器进程（或等价后端）的句柄。
//
// 实现方可以是 chromium109、WebView2 适配器或未来的 Sidecar Playwright；
// 调用方只依赖本接口。
type Engine interface {
	// Name 返回引擎标识，例如 "chromium109"、"webview2"、"fake"。
	Name() string
	// Timeouts 返回生效中的超时配置（含 normalize 后的默认值）。
	Timeouts() Timeouts
	// NewContext 创建隔离上下文；opt 为零值时使用引擎默认。
	NewContext(ctx context.Context, opt ContextOptions) (Context, error)
	// Contexts 返回当前存活的上下文。
	Contexts() []Context
	// Close 关闭引擎及其所有上下文。
	Close(ctx context.Context) error
}
