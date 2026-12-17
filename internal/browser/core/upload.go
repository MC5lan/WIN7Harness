package core

import (
	"context"
	"time"
)

// FileChooserMode mirrors Page.fileChooserOpened.mode.
type FileChooserMode string

const (
	// FileChooserSelectSingle 表示目标 input 不接受多文件。
	FileChooserSelectSingle FileChooserMode = "selectSingle"
	// FileChooserSelectMultiple 表示目标 input 带 multiple 属性。
	FileChooserSelectMultiple FileChooserMode = "selectMultiple"
)

// Valid 报告 mode 是否为协议支持的文件选择模式。
func (m FileChooserMode) Valid() bool {
	return m == FileChooserSelectSingle || m == FileChooserSelectMultiple
}

// UploadOptions 控制一次文件选择器拦截与上传。
//
// MaxFileSize 为 0 表示不限制单文件大小；AllowedTypes/AllowedExtensions 为空
// 表示不启用对应限制。Timeout 为 0 时使用引擎的 ActionTimeout。
type UploadOptions struct {
	Timeout           time.Duration
	MaxFileSize       int64
	AllowedTypes      []string
	AllowedExtensions []string
	StepName          string
	Meta              map[string]string
}

// UploadResult 是上传成功后返回的元数据；失败时仍可能携带已检查到的来源快照，
// 但 Artifacts 会清空，便于调用方审计被拒绝的请求。
type UploadResult struct {
	Mode      FileChooserMode  `json:"mode,omitempty"`
	FrameID   string           `json:"frame_id,omitempty"`
	Snapshots []UploadSnapshot `json:"snapshots,omitempty"`
	Artifacts []ArtifactRecord `json:"artifacts,omitempty"`
}

// FileUploader 是 M3 上传能力的可选 Page 扩展接口。
//
// 保持既有 Page 接口签名不变：调用方对 core.Page 做类型断言后使用 Upload。
// trigger 必须属于当前 Page，并按原有 Locator 语义执行严格模式、frame 与
// shadow 作用域解析；files 是调用方请求上传的本地路径。
type FileUploader interface {
	Upload(ctx context.Context, trigger Locator, files []string, opt UploadOptions) (UploadResult, error)
}
