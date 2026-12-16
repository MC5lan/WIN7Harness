package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DownloadPhase 是规范化后的下载阶段。
//
// 顺序固定为 willBegin → progress → completed；浏览器取消下载时仍以 completed
// 终止，但 State 为 canceled，调用方不能仅凭阶段判断成功。
type DownloadPhase string

const (
	DownloadPhaseWillBegin DownloadPhase = "willBegin"
	DownloadPhaseProgress  DownloadPhase = "progress"
	DownloadPhaseCompleted DownloadPhase = "completed"
)

// Rank 返回阶段的单调序号；未知阶段返回 -1。
func (p DownloadPhase) Rank() int {
	switch p {
	case DownloadPhaseWillBegin:
		return 0
	case DownloadPhaseProgress:
		return 1
	case DownloadPhaseCompleted:
		return 2
	default:
		return -1
	}
}

// DownloadEvent 是页面下载事件的结构化视图。
//
// URL 在进入事件前必须已脱敏；敏感 URL 的查询参数或 userinfo 不得出现在
// 事件、日志或下载记录中。
type DownloadEvent struct {
	ID            string        `json:"id"`
	Phase         DownloadPhase `json:"phase"`
	State         string        `json:"state,omitempty"`
	TargetID      string        `json:"target_id"`
	PageID        string        `json:"page_id"`
	FrameID       string        `json:"frame_id"`
	URL           string        `json:"url,omitempty"`
	FileName      string        `json:"file_name,omitempty"`
	ReceivedBytes int64         `json:"received_bytes"`
	TotalBytes    int64         `json:"total_bytes,omitempty"`
	ErrorCode     Code          `json:"error_code,omitempty"`
}

// DownloadEventHandler 接收单调阶段事件；实现应自行处理并发与慢消费场景。
type DownloadEventHandler func(DownloadEvent)

// DownloadOptions 配置一次页面下载行为。
//
// Directory 为空时在引擎白名单主根下创建按 Context 隔离的目录；显式传入时
// 必须位于白名单目录内，且不能指向失败产物保留目录。
type DownloadOptions struct {
	Directory string
	FrameID   string
}

// DownloadWaitOptions 描述等待目标。
//
// FileName 为空表示匹配任意文件名，比较时不区分大小写；Size > 0 时要求最终
// 文件的实际字节数严格等于该值，0 表示不限制。Timeout <= 0 使用引擎默认超时。
type DownloadWaitOptions struct {
	FileName string
	Size     int64
	Timeout  time.Duration
}

// DownloadRecord 是已完成且通过真实文件校验的下载记录。
//
// Artifact 与 Path/Size/SHA256 指向同一最终文件，便于调用方直接使用统一产物
// 契约或按下载字段查询。Failed（未完成/临时文件/校验失败）的下载不会进入记录。
type DownloadRecord struct {
	ID          string         `json:"id"`
	TargetID    string         `json:"target_id"`
	PageID      string         `json:"page_id"`
	FrameID     string         `json:"frame_id"`
	URL         string         `json:"url,omitempty"`
	FileName    string         `json:"file_name"`
	Path        string         `json:"path"`
	Size        int64          `json:"size"`
	SHA256      string         `json:"sha256"`
	Artifact    ArtifactRecord `json:"artifact"`
	CompletedAt time.Time      `json:"completed_at"`
}

// Validate 校验下载记录的字段完整性与统一产物一致性。
func (r DownloadRecord) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("下载记录缺少 id")
	}
	if strings.TrimSpace(r.FileName) == "" {
		return errors.New("下载记录缺少文件名")
	}
	if r.Size < 0 {
		return errors.New("下载字节数不能为负数")
	}
	artifact, err := NewFileArtifact(ArtifactDownload, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.Artifact.Kind != artifact.Kind || r.Artifact.Path != artifact.Path ||
		r.Artifact.Bytes != artifact.Bytes || r.Artifact.SHA256 != artifact.SHA256 {
		return fmt.Errorf("下载记录与产物记录不一致")
	}
	return nil
}

// DownloadPage 是 Page 的可选下载能力扩展；未实现该接口的引擎可保持既有接口不变。
type DownloadPage interface {
	// ConfigureDownload 在触发下载前配置当前 Context 的受控下载目录与行为。
	ConfigureDownload(ctx context.Context, opt DownloadOptions) error
	// WaitForDownload 等待符合文件名/大小约束的下载完成、落稳并完成 SHA256 校验。
	WaitForDownload(ctx context.Context, opt DownloadWaitOptions) (DownloadRecord, error)
	// Downloads 返回当前页面已校验完成的下载记录副本。
	Downloads() []DownloadRecord
	// OnDownload 订阅单调下载事件，返回取消订阅函数。
	OnDownload(fn DownloadEventHandler) (unsubscribe func())
}
