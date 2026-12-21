// Package core 定义浏览器内核的稳定契约：Engine / Context / Page / Frame /
// Locator 五层接口、错误模型、超时配置与结构化观测点。
//
// 设计约束（见 docs/browser-core-decisions.md#ADR-003）：
//   - 本包只依赖标准库，不得 import cdp/chromium/net/http/internal/tools，
//     以便用 fake 实现驱动上层单测，也便于将来换成 Sidecar Playwright。
//   - 接口签名一经冻结，后续里程碑只扩展结构体字段，不改方法签名。
package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Code 是稳定错误码，会出现在工具层 JSON 与日志里，取值不得随意变更。
type Code string

const (
	// CodeTimeout：选择器/动作/导航等待超时。
	CodeTimeout Code = "timeout"
	// CodeStrictMode：选择器命中多个元素且未用 nth/first/last 收窄。
	CodeStrictMode Code = "strict_mode_violation"
	// CodeNotVisible：元素存在但不可见/不可编辑/未稳定。
	CodeNotVisible Code = "not_visible"
	// CodeDetached：元素或页面在执行过程中失效。
	CodeDetached Code = "detached"
	// CodeBlocked：元素被其它元素遮挡，无法接收事件。
	CodeBlocked Code = "element_blocked"
	// CodeInvalidSelector：选择器语法无法解析。
	CodeInvalidSelector Code = "invalid_selector"
	// CodeUnsupported：当前引擎不具备该能力（例如 WebView2 缺少隔离上下文）。
	CodeUnsupported Code = "unsupported_capability"
	// CodeUnknown：兜底，正常路径不应出现。
	CodeUnknown Code = "unknown"
	// CodeCanceled：调用方 context 被取消或自身超时，不是浏览器侧等待超时。
	// 加入原因：SPEC-026 需要把"用户取消"和"等待超时"映射成不同 hint，
	// 若统一报 timeout 会让工具层给出错误建议。
	CodeCanceled Code = "canceled"
	// CodeNavigation：导航失败（DNS、连接重置、协议错误），对应 SPEC-025 AC-5。
	CodeNavigation Code = "navigation_failed"
	// CodePathNotAllowed：本地文件路径不在允许的目录范围内（SPEC-042）。
	CodePathNotAllowed Code = "path_not_allowed"
	// CodeReadOnly：只读模式拒绝本地文件操作（SPEC-042）。
	CodeReadOnly Code = "read_only"
	// CodeInvalidUpload：上传参数、文件列表或触发定位器无效（SPEC-043）。
	CodeInvalidUpload Code = "invalid_upload"
	// CodeUploadFileTooLarge：上传文件超过配置的最大字节数（SPEC-043）。
	CodeUploadFileTooLarge Code = "upload_file_too_large"
	// CodeUploadTypeNotAllowed：上传文件媒体类型不在允许列表（SPEC-043）。
	CodeUploadTypeNotAllowed Code = "upload_type_not_allowed"
	// CodeUploadExtensionNotAllowed：上传文件扩展名不在允许列表（SPEC-043）。
	CodeUploadExtensionNotAllowed Code = "upload_extension_not_allowed"
	// CodeUploadMultipleNotAllowed：非 multiple 文件输入收到多个文件（SPEC-043）。
	CodeUploadMultipleNotAllowed Code = "upload_multiple_not_allowed"
	// CodeUploadNoFileChooser：触发动作后未收到文件选择器事件（SPEC-043）。
	CodeUploadNoFileChooser Code = "upload_no_file_chooser"
	// CodeUploadFailed：文件选择器拦截或设置文件输入失败（SPEC-043）。
	CodeUploadFailed Code = "upload_failed"
	// CodeDownloadFailed：下载被浏览器取消或下载流程失败（SPEC-044）。
	CodeDownloadFailed Code = "download_failed"
	// CodeValidationFailed：已完成下载的最终文件、字节数或稳定性校验失败（SPEC-044）。
	CodeValidationFailed Code = "validation_failed"
	// CodeInvalidPDF：PDF 打印选项、路径或结果契约无效（SPEC-045）。
	CodeInvalidPDF Code = "invalid_pdf"
	// CodePDFFailed：PDF 打印、数据流读取/关闭或发布失败（SPEC-045）。
	CodePDFFailed Code = "pdf_failed"
	// CodeInvalidScreenshot：截图格式、质量、clip 或 scale 参数无效（SPEC-046）。
	CodeInvalidScreenshot Code = "invalid_screenshot"
	// CodeScreenshotFailed：截图协议调用、结果解码或布局指标读取失败（SPEC-046）。
	CodeScreenshotFailed Code = "screenshot_failed"
	// CodeHarFailed：网络采集、HAR 生成、校验或导出失败（SPEC-051，SPEC-049 附录 B）。
	CodeHarFailed Code = "har_failed"
	// CodeRouteFailed：Fetch 路由注册、清除或拦截执行失败（SPEC-052，SPEC-049 附录 B）。
	CodeRouteFailed Code = "route_failed"
	// CodeAuthFailed：HTTP Auth 自动应答失败（含重试上限后放行 401，SPEC-053）。
	CodeAuthFailed Code = "auth_failed"
	// CodeRoutePatternInvalid：路由规则的 pattern 或参数无效（SPEC-052，SPEC-049 附录 B）。
	CodeRoutePatternInvalid Code = "route_pattern_invalid"
	// CodeStorageFailed：Cookie/WebStorage/storageState 读写或 CDP/文件操作失败（SPEC-058）。
	CodeStorageFailed Code = "storage_failed"
	// CodeStorageStateInvalid：storageState/Cookie 文件格式、字段或加密选项无效（SPEC-058）。
	CodeStorageStateInvalid Code = "storage_state_invalid"
	// CodeInvalidEmulation：仿真/权限参数无效（SPEC-058）。
	CodeInvalidEmulation Code = "invalid_emulation"
	// CodeEmulationFailed：仿真 CDP 应用失败（SPEC-058）。
	CodeEmulationFailed Code = "emulation_failed"
	// CodePermissionFailed：权限授予/重置失败或权限名无效（SPEC-058）。
	CodePermissionFailed Code = "permission_failed"
	// CodeTraceFailed：Trace 采集、停止、快照或导出失败（M6，SPEC-065）。
	CodeTraceFailed Code = "trace_failed"
	// CodeInvalidTrace：Trace 选项、路径或文档校验无效（M6，SPEC-065）。
	CodeInvalidTrace Code = "invalid_trace"
	// CodeVideoFailed：Screencast 帧捕获、导出或 WebM 编码失败（M6，SPEC-065）。
	CodeVideoFailed Code = "video_failed"
	// CodeInvalidVideo：Screencast 选项、导出路径或 WebM 参数无效（M6，SPEC-065）。
	CodeInvalidVideo Code = "invalid_video"
	// CodeVisualFailed：视觉回归截图、baseline 读取/写入或像素比较失败（M6，SPEC-065）。
	CodeVisualFailed Code = "visual_failed"
	// CodeInvalidVisual：视觉回归选项、阈值、审批参数或 PNG 校验无效（M6，SPEC-065）。
	CodeInvalidVisual Code = "invalid_visual"
	// CodeInvalidScenario：Runner 场景 YAML/JSON 解析、字段校验或变量展开无效（M7，SPEC-072）。
	CodeInvalidScenario Code = "invalid_scenario"
	// CodeScenarioFailed：Runner 场景执行失败（非断言或聚合失败，M7，SPEC-072）。
	CodeScenarioFailed Code = "scenario_failed"
	// CodeExpectationFailed：断言不匹配（M7，SPEC-072）。
	CodeExpectationFailed Code = "expectation_failed"
	// CodeRunnerFailed：Runner 内部/报告/CLI 装配失败（M7，SPEC-072）。
	CodeRunnerFailed Code = "runner_failed"
)

// PwError 是浏览器内核的统一错误载体。
//
// 字段保持可读，同时通过 Code() 暴露稳定错误码；用 Kind 而不是 Code 做字段名，
// 是为了让 Code() 方法可以占住这个名字。
type PwError struct {
	Kind     Code
	Op       string
	Selector string
	Cause    error
	Hint     string
	Timeout  time.Duration
	Elapsed  time.Duration
}

func (e PwError) Error() string {
	var b strings.Builder
	b.WriteString("browser")
	if e.Op != "" {
		b.WriteString(" " + e.Op)
	}
	kind := e.Kind
	if kind == "" {
		kind = CodeUnknown
	}
	b.WriteString(": " + string(kind))
	if e.Selector != "" {
		b.WriteString(" selector=" + quoteSelector(e.Selector))
	}
	if e.Elapsed > 0 || e.Timeout > 0 {
		fmt.Fprintf(&b, " (elapsed=%s timeout=%s)", e.Elapsed.Round(time.Millisecond), e.Timeout.Round(time.Millisecond))
	}
	if e.Cause != nil {
		msg := e.Cause.Error()
		// Cause 本身也是 PwError 时，它的文案已带"；建议：…"，
		// 直接拼接会出现两条建议（例如 timeout 包着 not_visible）。
		if causePe, ok := AsPwError(e.Cause); ok && causePe.Hint != "" {
			msg = strings.TrimSuffix(msg, "；建议："+causePe.Hint)
		}
		b.WriteString(": " + msg)
	}
	if e.Hint != "" {
		b.WriteString("；建议：" + e.Hint)
	}
	return b.String()
}

// Code 返回稳定错误码。
func (e PwError) Code() Code {
	if e.Kind == "" {
		return CodeUnknown
	}
	return e.Kind
}

func (e PwError) Unwrap() error { return e.Cause }

// 五类具体错误。分开定义是为了让调用方能用 errors.As 精确判别，
// 而不是每次都比较字符串。
type (
	// TimeoutError：等待超时。
	TimeoutError struct{ PwError }
	// StrictModeError：选择器多匹配。
	StrictModeError struct{ PwError }
	// NotVisibleError：元素不可见/不可编辑/不稳定。
	NotVisibleError struct{ PwError }
	// DetachedError：元素或页面已失效。
	DetachedError struct{ PwError }
	// BlockedError：元素被遮挡。
	BlockedError struct{ PwError }
)

// NewTimeout 构造超时错误；elapsed 与 timeout 用于日志与提示。
func NewTimeout(op, selector string, elapsed, timeout time.Duration) *TimeoutError {
	return &TimeoutError{PwError{
		Kind:     CodeTimeout,
		Op:       op,
		Selector: selector,
		Timeout:  timeout,
		Elapsed:  elapsed,
		Hint:     "放宽 timeout、确认页面已加载，或改用更稳的选择器",
	}}
}

// NewStrictMode 构造严格模式错误。
func NewStrictMode(op, selector string, matches int) *StrictModeError {
	return &StrictModeError{PwError{
		Kind:     CodeStrictMode,
		Op:       op,
		Selector: selector,
		Cause:    fmt.Errorf("选择器命中 %d 个元素", matches),
		Hint:     "用 nth/first/last 收窄，或换成更精确的选择器",
	}}
}

// NewNotVisible 构造不可见错误。
func NewNotVisible(op, selector, reason string) *NotVisibleError {
	return &NotVisibleError{PwError{
		Kind:     CodeNotVisible,
		Op:       op,
		Selector: selector,
		Cause:    errors.New(reason),
		Hint:     "等待元素可见/启用，或检查 CSS（display/visibility/opacity）",
	}}
}

// NewDetached 构造失效错误。
func NewDetached(op, selector, reason string) *DetachedError {
	return &DetachedError{PwError{
		Kind:     CodeDetached,
		Op:       op,
		Selector: selector,
		Cause:    errors.New(reason),
		Hint:     "页面已跳转或元素已重建，请重新定位",
	}}
}

// NewBlocked 构造遮挡错误。
func NewBlocked(op, selector, blocker string) *BlockedError {
	return &BlockedError{PwError{
		Kind:     CodeBlocked,
		Op:       op,
		Selector: selector,
		Cause:    fmt.Errorf("被 %s 遮挡", blocker),
		Hint:     "关闭遮罩层，或用 force 跳过遮挡检查",
	}}
}

// NewInvalidSelector 构造选择器语法错误。
func NewInvalidSelector(op, selector, reason string) *PwError {
	return &PwError{
		Kind:     CodeInvalidSelector,
		Op:       op,
		Selector: selector,
		Cause:    errors.New(reason),
		Hint:     "支持 css=/xpath=/text=/role=/label=/placeholder=/alt=/title=/testid=",
	}
}

// NewUnsupported 构造能力缺失错误。
func NewUnsupported(op, capability string) *PwError {
	return &PwError{
		Kind:  CodeUnsupported,
		Op:    op,
		Cause: fmt.Errorf("引擎不支持 %s", capability),
		Hint:  "改用 engine=chromium109，或降级到不依赖该能力的路径",
	}
}

// NewUnsupportedChromium109 构造仅 Chromium 109 主引擎提供的能力缺失错误。
func NewUnsupportedChromium109(op, capability string) *PwError {
	pe := NewUnsupported(op, capability)
	pe.Hint = "该能力需要 chromium109；改用 engine=chromium109，或降级到不依赖该能力的路径"
	return pe
}

// NewCanceled 构造"调用方取消"错误。
//
// Cause 保留 context 的原始错误，因此调用方仍可用 errors.Is(err, context.Canceled)
// 判断；Kind 是 CodeCanceled 而非 CodeTimeout，避免工具层把取消当成超时重试。
func NewCanceled(op, selector string, cause error) *PwError {
	if cause == nil {
		cause = context.Canceled
	}
	return &PwError{
		Kind:     CodeCanceled,
		Op:       op,
		Selector: selector,
		Cause:    cause,
		Hint:     "操作被调用方取消：确认是否需要继续等待，或调大 timeout",
	}
}

// NewNavigation 构造导航失败错误（SPEC-025 AC-5）。
//
// target 放进 Selector 字段，便于日志里直接看出失败的 URL。
func NewNavigation(op, target string, cause error) *PwError {
	return &PwError{
		Kind:     CodeNavigation,
		Op:       op,
		Selector: target,
		Cause:    cause,
		Hint:     "检查 URL、代理与网络连通性；404/500 属于正常响应，不报此错",
	}
}

// NewPathNotAllowed 构造本地路径越界错误（SPEC-042）。
func NewPathNotAllowed(op, reason string) *PwError {
	if reason == "" {
		reason = "本地文件路径不在允许范围内"
	}
	return &PwError{
		Kind:  CodePathNotAllowed,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "仅允许 DownloadsDir() 或配置白名单目录内的本地文件",
	}
}

// NewReadOnly 构造只读模式拒绝本地文件操作的错误（SPEC-042）。
func NewReadOnly(op, action string) *PwError {
	cause := "只读模式拒绝本地文件操作"
	if action != "" {
		cause = fmt.Sprintf("只读模式拒绝本地文件操作：%s", action)
	}
	return &PwError{
		Kind:  CodeReadOnly,
		Op:    op,
		Cause: errors.New(cause),
		Hint:  "改用 interactive 模式，或选择允许的动作",
	}
}

// NewInvalidUpload 构造上传参数错误（SPEC-043）。
func NewInvalidUpload(op, reason string) *PwError {
	if reason == "" {
		reason = "上传参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidUpload,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查上传选项、文件列表与触发定位器",
	}
}

// NewUploadFileTooLarge 构造单文件超限错误（SPEC-043）。
func NewUploadFileTooLarge(op, fileName string, size, max int64) *PwError {
	return &PwError{
		Kind:  CodeUploadFileTooLarge,
		Op:    op,
		Cause: fmt.Errorf("文件 %q 大小为 %d 字节，超过上限 %d 字节", fileName, size, max),
		Hint:  "缩小文件，或调整/关闭 MaxFileSize 限制（0 表示不限制）",
	}
}

// NewUploadTypeNotAllowed 构造媒体类型被拒错误（SPEC-043）。
func NewUploadTypeNotAllowed(op, mediaType string) *PwError {
	return &PwError{
		Kind:  CodeUploadTypeNotAllowed,
		Op:    op,
		Cause: fmt.Errorf("文件类型 %q 不在允许列表中", mediaType),
		Hint:  "调整 AllowedTypes，或改用允许类型的文件",
	}
}

// NewUploadExtensionNotAllowed 构造扩展名被拒错误（SPEC-043）。
func NewUploadExtensionNotAllowed(op, ext string) *PwError {
	if ext == "" {
		ext = "(无扩展名)"
	}
	return &PwError{
		Kind:  CodeUploadExtensionNotAllowed,
		Op:    op,
		Cause: fmt.Errorf("文件扩展名 %q 不在允许列表中", ext),
		Hint:  "调整 AllowedExtensions，或改用允许扩展名的文件",
	}
}

// NewUploadMultipleNotAllowed 构造单文件 input 收到多文件的错误（SPEC-043）。
func NewUploadMultipleNotAllowed(op string, count int) *PwError {
	return &PwError{
		Kind:  CodeUploadMultipleNotAllowed,
		Op:    op,
		Cause: fmt.Errorf("目标文件输入不支持 multiple，收到 %d 个文件", count),
		Hint:  "一次只上传一个文件，或改用带 multiple 属性的 input",
	}
}

// NewUploadNoFileChooser 构造等待文件选择器事件失败的错误（SPEC-043）。
func NewUploadNoFileChooser(op, selector string, elapsed, timeout time.Duration) *PwError {
	return &PwError{
		Kind:     CodeUploadNoFileChooser,
		Op:       op,
		Selector: selector,
		Cause:    errors.New("触发操作未打开文件选择器"),
		Hint:     "确认触发元素会打开文件选择器，且页面脚本没有阻止默认行为",
		Elapsed:  elapsed,
		Timeout:  timeout,
	}
}

// NewUploadFailed 构造文件选择器拦截或设置文件输入失败的包装错误（SPEC-043）。
func NewUploadFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "上传操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	}
	return &PwError{
		Kind:  CodeUploadFailed,
		Op:    op,
		Cause: fmt.Errorf("%s: %w", reason, cause),
		Hint:  "确认引擎支持文件选择器上传，并检查浏览器的 CDP 错误信息",
	}
}

// NewDownloadFailed 构造下载失败/取消错误（SPEC-044）。
func NewDownloadFailed(op, target, reason string) *PwError {
	if strings.TrimSpace(reason) == "" {
		reason = "下载未完成或已被浏览器取消"
	}
	return &PwError{
		Kind:     CodeDownloadFailed,
		Op:       op,
		Selector: target,
		Cause:    errors.New(reason),
		Hint:     "检查下载是否被页面/浏览器取消，并确认目标目录可写",
	}
}

// NewValidationFailed 构造下载产物校验失败错误（SPEC-044）。
func NewValidationFailed(op, target, reason string) *PwError {
	if strings.TrimSpace(reason) == "" {
		reason = "下载产物校验失败"
	}
	return &PwError{
		Kind:     CodeValidationFailed,
		Op:       op,
		Selector: target,
		Cause:    errors.New(reason),
		Hint:     "确认下载事件状态、最终文件已落稳且实际字节数符合预期",
	}
}

// NewInvalidPDF 构造 PDF 打印参数错误（SPEC-045）。
func NewInvalidPDF(op, reason string) *PwError {
	if reason == "" {
		reason = "PDF 打印参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidPDF,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 PDF 输出路径、纸张尺寸（英寸）、边距、页码范围与模板输入",
	}
}

// NewPDFFailed 构造 PDF 打印或数据流处理失败错误（SPEC-045）。
func NewPDFFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "PDF 打印失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodePDFFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查页面状态、CDP 流读取与白名单输出目录后重试",
	}
}

// NewInvalidScreenshot 构造截图参数错误（SPEC-046）。
func NewInvalidScreenshot(op, reason string) *PwError {
	if reason == "" {
		reason = "截图参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidScreenshot,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查截图格式、JPEG 质量、clip 区域与 scale（必须为正的有限数值）",
	}
}

// NewScreenshotFailed 构造截图调用或结果处理失败错误（SPEC-046）。
func NewScreenshotFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "截图失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeScreenshotFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查页面状态、布局指标与 CDP 截图返回数据后重试",
	}
}

// NewHarFailed 构造 HAR 采集、生成、校验或导出失败错误（SPEC-051）。
func NewHarFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "HAR 采集或导出失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeHarFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 HAR 录制状态（是否已 start/stop）、CDP 响应体可用性与白名单输出目录后重试",
	}
}

// NewRouteFailed 构造 Fetch 路由注册、清除或拦截执行失败的包装错误（SPEC-052）。
func NewRouteFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "路由操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeRouteFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查路由规则状态、CDP Fetch 调用与页面 session 后重试",
	}
}

// NewRoutePatternInvalid 构造路由规则 pattern 或参数无效错误（SPEC-052）。
func NewRoutePatternInvalid(op, reason string) *PwError {
	if reason == "" {
		reason = "路由规则无效"
	}
	return &PwError{
		Kind:  CodeRoutePatternInvalid,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查路由 pattern（glob）、action 与 fulfill/rewrite 参数",
	}
}

// NewAuthFailed 构造 HTTP Auth 自动应答失败错误（SPEC-053）。
func NewAuthFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "HTTP Auth 自动应答失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeAuthFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 target 凭据与认证 realm；错误凭据超过重试上限后会放行 401",
	}
}

// NewStorageFailed 构造 Cookie/WebStorage/storageState 操作失败错误（SPEC-058）。
func NewStorageFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "存储操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeStorageFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 Context 状态、Cookie/Storage 数据与页面 origin 后重试",
	}
}

// NewStorageStateInvalid 构造 storageState/Cookie 文件格式或参数无效错误（SPEC-058）。
func NewStorageStateInvalid(op, reason string) *PwError {
	if reason == "" {
		reason = "storageState 无效"
	}
	return &PwError{
		Kind:  CodeStorageStateInvalid,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 storageState/Cookie 文件格式、字段、格式名与加密选项",
	}
}

// NewInvalidEmulation 构造仿真/权限参数无效错误（SPEC-058）。
func NewInvalidEmulation(op, reason string) *PwError {
	if reason == "" {
		reason = "仿真参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidEmulation,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 viewport/设备/UA/语言/时区/地理位置/媒体/CPU 限速参数",
	}
}

// NewEmulationFailed 构造仿真 CDP 应用失败错误（SPEC-058）。
func NewEmulationFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "仿真应用失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeEmulationFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 Context/页面状态与 Chromium 109 Emulation 域后重试",
	}
}

// NewPermissionFailed 构造权限授予/重置失败错误（SPEC-058）。
func NewPermissionFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "权限操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodePermissionFailed,
		Op:    op,
		Cause: cause,
		Hint:  "仅支持 geolocation/notifications/clipboard-read/clipboard-write，并检查 origin 与 Context 状态",
	}
}

// NewTraceFailed 构造 Trace 采集/停止/导出失败错误（M6）。
func NewTraceFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "Trace 操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeTraceFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 Trace 录制状态（start/stop）、页面状态与白名单输出目录后重试",
	}
}

// NewInvalidTrace 构造 Trace 选项/路径/文档校验错误（M6）。
func NewInvalidTrace(op, reason string) *PwError {
	if reason == "" {
		reason = "Trace 参数或文档无效"
	}
	return &PwError{
		Kind:  CodeInvalidTrace,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 TraceOptions、事件/步骤上限与导出路径",
	}
}

// NewVideoFailed 构造 Screencast/WebM 操作失败错误（M6）。
func NewVideoFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "录屏操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeVideoFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查录屏状态、Chromium 109 startScreencast、帧数量与（可选）外部 ffmpeg",
	}
}

// NewInvalidVideo 构造 Screencast/WebM 参数错误（M6）。
func NewInvalidVideo(op, reason string) *PwError {
	if reason == "" {
		reason = "录屏参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidVideo,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查录屏格式/质量/尺寸/帧上限与 WebM 所需 FFmpegPath",
	}
}

// NewVisualFailed 构造视觉回归操作失败错误（M6）。
func NewVisualFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "视觉回归操作失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeVisualFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 locator、baseline 是否存在且为合法 PNG、白名单路径与审批流程",
	}
}

// NewInvalidVisual 构造视觉回归参数/阈值错误（M6）。
func NewInvalidVisual(op, reason string) *PwError {
	if reason == "" {
		reason = "视觉回归参数无效"
	}
	return &PwError{
		Kind:  CodeInvalidVisual,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 selector、baseline/diff 路径、阈值范围与审批人",
	}
}

// NewInvalidScenario 构造场景解析/校验错误（M7）。
func NewInvalidScenario(op, reason string) *PwError {
	if reason == "" {
		reason = "场景定义无效"
	}
	return &PwError{
		Kind:  CodeInvalidScenario,
		Op:    op,
		Cause: errors.New(reason),
		Hint:  "检查 YAML/JSON 语法、字段名、步骤组合、变量引用与分片参数",
	}
}

// NewScenarioFailed 构造场景执行失败错误（M7）。
func NewScenarioFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "场景执行失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeScenarioFailed,
		Op:    op,
		Cause: cause,
		Hint:  "查看步骤错误/断言详情与 HTML 报告中的失败证据（screenshot/trace/HAR）",
	}
}

// NewExpectationFailed 构造断言失败错误（M7）。
func NewExpectationFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "断言未满足"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeExpectationFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查 locator、期望值、match 模式与 timeout_ms；必要时先等待元素状态",
	}
}

// NewRunnerFailed 构造 Runner 内部/报告/CLI 装配错误（M7）。
func NewRunnerFailed(op, reason string, cause error) *PwError {
	if reason == "" {
		reason = "Runner 执行失败"
	}
	if cause == nil {
		cause = errors.New(reason)
	} else {
		cause = fmt.Errorf("%s: %w", reason, cause)
	}
	return &PwError{
		Kind:  CodeRunnerFailed,
		Op:    op,
		Cause: cause,
		Hint:  "检查报告目录权限、引擎配置/白名单与场景输入",
	}
}

// NewClosed 构造"资源已关闭"错误。
//
// 错误码沿用 detached（SPEC-024 AC-2 要求关闭 page 后操作返回 ErrDetached），
// 但 hint 改成"重新打开"，避免把"引擎已关闭"误导成"元素被重建"。
func NewClosed(op, what string) *DetachedError {
	return &DetachedError{PwError{
		Kind:  CodeDetached,
		Op:    op,
		Cause: errors.New(what + "已关闭"),
		Hint:  "重新打开页面/上下文/引擎后再操作",
	}}
}

// AsPwError 取出错误链中的 *PwError（任意具体类型都能命中）。
func AsPwError(err error) (*PwError, bool) {
	var direct *PwError
	if errors.As(err, &direct) {
		return direct, true
	}
	var (
		timeout *TimeoutError
		strict  *StrictModeError
		notVis  *NotVisibleError
		detach  *DetachedError
		blocked *BlockedError
	)
	switch {
	case errors.As(err, &timeout):
		return &timeout.PwError, true
	case errors.As(err, &strict):
		return &strict.PwError, true
	case errors.As(err, &notVis):
		return &notVis.PwError, true
	case errors.As(err, &detach):
		return &detach.PwError, true
	case errors.As(err, &blocked):
		return &blocked.PwError, true
	}
	return nil, false
}

// IsCode 判断错误链中是否含指定错误码。
func IsCode(err error, code Code) bool {
	if err == nil {
		return false
	}
	if e, ok := AsPwError(err); ok {
		if e.Code() == code {
			return true
		}
	}
	var (
		timeout *TimeoutError
		strict  *StrictModeError
		notVis  *NotVisibleError
		detach  *DetachedError
		blocked *BlockedError
	)
	switch code {
	case CodeTimeout:
		return errors.As(err, &timeout)
	case CodeStrictMode:
		return errors.As(err, &strict)
	case CodeNotVisible:
		return errors.As(err, &notVis)
	case CodeDetached:
		return errors.As(err, &detach)
	case CodeBlocked:
		return errors.As(err, &blocked)
	}
	return false
}

// quoteSelector 截断并引用选择器，避免日志被超长选择器刷屏。
//
// 按 rune 截断而不是按字节，避免把中文/emoji 切成半个字符
// （strconv.Quote 虽然会转义，但日志里会出现 \xe4\xbd 这类噪音）。
func quoteSelector(sel string) string {
	const max = 256
	if utf8.RuneCountInString(sel) > max {
		runes := []rune(sel)
		sel = string(runes[:max]) + "…"
	}
	return strconv.Quote(sel)
}
