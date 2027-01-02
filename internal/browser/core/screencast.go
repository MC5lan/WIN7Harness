package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"
)

// Screencast 相关常量（M6，SPEC-065/067）。
const (
	ScreencastVersion          = "1.0"
	DefaultScreencastMaxFrames = 300
	DefaultScreencastMaxBytes  = 64 << 20
	MaxScreencastFrames        = 2000
	MaxScreencastBytes         = 256 << 20
	MaxScreencastEveryNthFrame = 60
	MaxScreencastDimension     = 16384
	DefaultScreencastFPS       = 25
	MaxScreencastFPS           = 120
)

// ScreencastOptions 是单次录屏参数。零值是合法默认：PNG 帧、最多 300 帧/64MiB。
type ScreencastOptions struct {
	Format        string `json:"format,omitempty"`
	Quality       int    `json:"quality,omitempty"`
	MaxWidth      int    `json:"max_width,omitempty"`
	MaxHeight     int    `json:"max_height,omitempty"`
	EveryNthFrame int    `json:"every_nth_frame,omitempty"`
	MaxFrames     int    `json:"max_frames,omitempty"`
	MaxBytes      int64  `json:"max_bytes,omitempty"`
}

// Normalize 补齐默认值并校验范围。
func (o ScreencastOptions) Normalize() (ScreencastOptions, error) {
	format := strings.ToLower(strings.TrimSpace(o.Format))
	if format == "" {
		format = "png"
	}
	if format != "png" && format != "jpeg" {
		return ScreencastOptions{}, errors.New("Screencast Format 必须是 png 或 jpeg")
	}
	if o.Quality < 0 || o.Quality > 100 {
		return ScreencastOptions{}, errors.New("Screencast Quality 必须在 0..100 之间")
	}
	if o.MaxWidth < 0 || o.MaxWidth > MaxScreencastDimension {
		return ScreencastOptions{}, fmt.Errorf("Screencast MaxWidth 必须在 0..%d 之间", MaxScreencastDimension)
	}
	if o.MaxHeight < 0 || o.MaxHeight > MaxScreencastDimension {
		return ScreencastOptions{}, fmt.Errorf("Screencast MaxHeight 必须在 0..%d 之间", MaxScreencastDimension)
	}
	if o.EveryNthFrame < 0 || o.EveryNthFrame > MaxScreencastEveryNthFrame {
		return ScreencastOptions{}, fmt.Errorf("Screencast EveryNthFrame 必须在 0..%d 之间", MaxScreencastEveryNthFrame)
	}
	if o.EveryNthFrame == 0 {
		o.EveryNthFrame = 1
	}
	if o.MaxFrames < 0 || o.MaxFrames > MaxScreencastFrames {
		return ScreencastOptions{}, fmt.Errorf("Screencast MaxFrames 必须在 0..%d 之间", MaxScreencastFrames)
	}
	if o.MaxFrames == 0 {
		o.MaxFrames = DefaultScreencastMaxFrames
	}
	if o.MaxBytes < 0 || o.MaxBytes > MaxScreencastBytes {
		return ScreencastOptions{}, fmt.Errorf("Screencast MaxBytes 必须在 0..%d 之间", MaxScreencastBytes)
	}
	if o.MaxBytes == 0 {
		o.MaxBytes = DefaultScreencastMaxBytes
	}
	o.Format = format
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o ScreencastOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// ScreencastFrameMetadata 是帧元数据快照（对齐 CDP ScreencastFrameMetadata）。
type ScreencastFrameMetadata struct {
	OffsetTop       float64 `json:"offset_top,omitempty"`
	PageScaleFactor float64 `json:"page_scale_factor,omitempty"`
	DeviceWidth     float64 `json:"device_width,omitempty"`
	DeviceHeight    float64 `json:"device_height,omitempty"`
	ScrollOffsetX   float64 `json:"scroll_offset_x,omitempty"`
	ScrollOffsetY   float64 `json:"scroll_offset_y,omitempty"`
	Timestamp       float64 `json:"timestamp,omitempty"`
}

// ScreencastFrameEntry 是 index.json 中的单帧描述。
type ScreencastFrameEntry struct {
	Index    int                     `json:"index"`
	Time     time.Time               `json:"time"`
	OffsetMS float64                 `json:"offset_ms"`
	File     string                  `json:"file"`
	MimeType string                  `json:"mime_type"`
	Bytes    int64                   `json:"bytes"`
	Metadata ScreencastFrameMetadata `json:"metadata,omitempty"`
}

// ScreencastSummary 是录屏摘要。
type ScreencastSummary struct {
	Format        string    `json:"format"`
	Frames        int       `json:"frames"`
	Bytes         int64     `json:"bytes"`
	DroppedFrames int       `json:"dropped_frames"`
	DurationMS    float64   `json:"duration_ms"`
	FPS           float64   `json:"fps"`
	StartedAt     time.Time `json:"started_at"`
	EndedAt       time.Time `json:"ended_at"`
}

// ScreencastIndex 是帧序列 zip 中 index.json 的根结构。
type ScreencastIndex struct {
	Version string                 `json:"version"`
	Creator TraceCreator           `json:"creator"`
	Summary ScreencastSummary      `json:"summary"`
	Frames  []ScreencastFrameEntry `json:"frames"`
}

func validScreencastFormat(format string) bool {
	return format == "png" || format == "jpeg"
}

// Validate 校验帧索引与摘要一致性。
func (idx ScreencastIndex) Validate() error {
	if idx.Version != ScreencastVersion {
		return fmt.Errorf("Screencast 版本 %q 不受支持", idx.Version)
	}
	if strings.TrimSpace(idx.Creator.Name) == "" || strings.TrimSpace(idx.Creator.Version) == "" {
		return errors.New("Screencast creator 不能为空")
	}
	if !validScreencastFormat(idx.Summary.Format) {
		return errors.New("Screencast Summary.Format 必须是 png 或 jpeg")
	}
	if len(idx.Frames) == 0 {
		return errors.New("Screencast 至少需要 1 帧")
	}
	if idx.Summary.Frames != len(idx.Frames) {
		return fmt.Errorf("Screencast 帧数 %d 与摘要 %d 不一致", len(idx.Frames), idx.Summary.Frames)
	}
	if idx.Summary.Bytes < 0 || idx.Summary.DroppedFrames < 0 || idx.Summary.DurationMS < 0 ||
		math.IsNaN(idx.Summary.FPS) || math.IsInf(idx.Summary.FPS, 0) || idx.Summary.FPS < 0 {
		return errors.New("Screencast 摘要含非法统计")
	}
	var total int64
	for i, f := range idx.Frames {
		if f.Index != i+1 {
			return fmt.Errorf("Screencast 帧索引不连续：第 %d 项为 %d", i+1, f.Index)
		}
		if err := traceZipPathSafe(f.File); err != nil {
			return fmt.Errorf("Screencast 帧 #%d 文件路径无效：%w", f.Index, err)
		}
		if !strings.HasPrefix(f.File, "frames/") {
			return fmt.Errorf("Screencast 帧 #%d 必须位于 frames/ 下", f.Index)
		}
		if !validScreencastFormat(strings.TrimPrefix(f.MimeType, "image/")) || !strings.HasPrefix(f.MimeType, "image/") {
			return fmt.Errorf("Screencast 帧 #%d MimeType 无效：%q", f.Index, f.MimeType)
		}
		if f.Bytes <= 0 || f.OffsetMS < 0 || math.IsNaN(f.OffsetMS) || math.IsInf(f.OffsetMS, 0) {
			return fmt.Errorf("Screencast 帧 #%d 统计非法", f.Index)
		}
		total += f.Bytes
	}
	if total != idx.Summary.Bytes {
		return fmt.Errorf("Screencast 摘要 Bytes=%d 与帧总字节 %d 不一致", idx.Summary.Bytes, total)
	}
	return nil
}

// ScreencastExportOptions 是帧序列/可选 WebM 的导出参数。
type ScreencastExportOptions struct {
	Path       string `json:"path"`
	WebMPath   string `json:"webm_path,omitempty"`
	FFmpegPath string `json:"ffmpeg_path,omitempty"`
	FrameID    string `json:"frame_id,omitempty"`
	FPS        int    `json:"fps,omitempty"`
}

// Normalize 校验并补齐导出参数；WebMPath 非空时要求显式 FFmpegPath。
func (o ScreencastExportOptions) Normalize() (ScreencastExportOptions, error) {
	if strings.TrimSpace(o.Path) == "" {
		return ScreencastExportOptions{}, errors.New("Screencast 导出路径不能为空")
	}
	if strings.ContainsRune(o.Path, 0) {
		return ScreencastExportOptions{}, errors.New("Screencast 导出路径包含非法空字符")
	}
	if strings.ContainsRune(o.WebMPath, 0) {
		return ScreencastExportOptions{}, errors.New("Screencast WebM 路径包含非法空字符")
	}
	for i := 0; i < len(o.FFmpegPath); i++ {
		if o.FFmpegPath[i] < 0x20 {
			return ScreencastExportOptions{}, errors.New("FFmpegPath 包含非法控制字符")
		}
	}
	o.FFmpegPath = strings.TrimSpace(o.FFmpegPath)
	if strings.TrimSpace(o.WebMPath) != "" && o.FFmpegPath == "" {
		return ScreencastExportOptions{}, errors.New("编码 WebM 需要显式提供 FFmpegPath（不内置 ffmpeg）")
	}
	if o.FFmpegPath != "" {
		if err := validateFFmpegPath(o.FFmpegPath); err != nil {
			return ScreencastExportOptions{}, err
		}
	}
	if o.FPS < 0 || o.FPS > MaxScreencastFPS {
		return ScreencastExportOptions{}, fmt.Errorf("Screencast FPS 必须在 0..%d 之间", MaxScreencastFPS)
	}
	if o.FPS == 0 {
		o.FPS = DefaultScreencastFPS
	}
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o ScreencastExportOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// validateFFmpegPath 校验外部 ffmpeg 路径：禁止 UNC/设备路径与控制字符，
// 且可执行文件名必须为 ffmpeg 或 ffmpeg.exe，避免任意可执行文件被调起。
func validateFFmpegPath(raw string) error {
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 {
			return errors.New("FFmpegPath 包含非法控制字符")
		}
	}
	if strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, `//`) || strings.HasPrefix(raw, `\??\`) {
		return errors.New("FFmpegPath 不允许使用 UNC 或设备路径")
	}
	base := path.Base(strings.ReplaceAll(raw, `\`, `/`))
	if !strings.EqualFold(base, "ffmpeg") && !strings.EqualFold(base, "ffmpeg.exe") {
		return fmt.Errorf("FFmpegPath 必须指向 ffmpeg 或 ffmpeg.exe，已拒绝 %q", base)
	}
	return nil
}

// ScreencastWebMResult 是可选 WebM 编码产物记录。
type ScreencastWebMResult struct {
	Path     string         `json:"path"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256"`
	Artifact ArtifactRecord `json:"artifact"`
}

// Validate 校验 WebM 结果字段与产物记录一致。
func (r ScreencastWebMResult) Validate() error {
	if r.Size <= 0 {
		return errors.New("WebM 字节数必须大于 0")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("WebM 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactVideo, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 || r.Artifact != artifact {
		return errors.New("WebM 结果与产物记录不一致")
	}
	return nil
}

// ScreencastResult 是帧序列导出结果。
type ScreencastResult struct {
	Path     string                `json:"path"`
	Size     int64                 `json:"size"`
	SHA256   string                `json:"sha256"`
	Artifact ArtifactRecord        `json:"artifact"`
	Summary  ScreencastSummary     `json:"summary"`
	WebM     *ScreencastWebMResult `json:"webm,omitempty"`
}

// Validate 校验录屏导出结果与产物记录一致。
func (r ScreencastResult) Validate() error {
	if r.Size <= 0 {
		return errors.New("Screencast 字节数必须大于 0")
	}
	if !validScreencastFormat(r.Summary.Format) || r.Summary.Frames < 0 || r.Summary.Bytes < 0 ||
		r.Summary.DroppedFrames < 0 || r.Summary.DurationMS < 0 ||
		math.IsNaN(r.Summary.FPS) || math.IsInf(r.Summary.FPS, 0) || r.Summary.FPS < 0 {
		return errors.New("Screencast 摘要含非法统计")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("Screencast 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactVideo, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 || r.Artifact != artifact {
		return errors.New("Screencast 结果与产物记录不一致")
	}
	if r.WebM != nil {
		if err := r.WebM.Validate(); err != nil {
			return fmt.Errorf("WebM 结果无效: %w", err)
		}
	}
	return nil
}

// ScreencastRecorder 是 M6 录屏采集与导出的可选 Page 扩展接口。
type ScreencastRecorder interface {
	StartScreencast(ctx context.Context, opt ScreencastOptions) error
	StopScreencast(ctx context.Context) (ScreencastSummary, error)
	ExportScreencast(ctx context.Context, opt ScreencastExportOptions) (ScreencastResult, error)
}
