package core

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ArtifactKind 标识 M3 用户产物记录的种类。
type ArtifactKind string

const (
	ArtifactUploadSnapshot ArtifactKind = "upload_snapshot"
	ArtifactDownload       ArtifactKind = "download"
	ArtifactPDF            ArtifactKind = "pdf"
	ArtifactScreenshot     ArtifactKind = "screenshot"
	// ArtifactHAR 是 HAR 1.2 导出产物（SPEC-051）。
	ArtifactHAR ArtifactKind = "har"
	// ArtifactTrace 是 Trace zip 导出产物（M6，SPEC-065）。
	ArtifactTrace ArtifactKind = "trace"
	// ArtifactVideo 是 Screencast 帧序列 zip 或 WebM 产物（M6，SPEC-065）。
	ArtifactVideo ArtifactKind = "video"
	// ArtifactBaseline 是视觉回归 baseline PNG（M6，SPEC-065）。
	ArtifactBaseline ArtifactKind = "baseline"
	// ArtifactDiff 是视觉回归差分 PNG（M6，SPEC-065）。
	ArtifactDiff ArtifactKind = "diff"
)

// Valid 报告 kind 是否为受支持的产物种类。
func (k ArtifactKind) Valid() bool {
	switch k {
	case ArtifactUploadSnapshot, ArtifactDownload, ArtifactPDF, ArtifactScreenshot, ArtifactHAR,
		ArtifactTrace, ArtifactVideo, ArtifactBaseline, ArtifactDiff:
		return true
	default:
		return false
	}
}

// UploadSnapshot 描述上传来源文件的元数据，不保存也不复制文件内容。
type UploadSnapshot struct {
	SourcePath string `json:"source_path"`
	FileName   string `json:"file_name"`
	Size       int64  `json:"size"`
	Type       string `json:"type"`
}

// Validate 校验上传来源快照。
func (s UploadSnapshot) Validate() error {
	if err := validateArtifactPath(s.SourcePath); err != nil {
		return fmt.Errorf("上传来源路径无效: %w", err)
	}
	if s.FileName == "" {
		return errors.New("上传文件名不能为空")
	}
	if s.Size < 0 {
		return errors.New("上传文件大小不能为负数")
	}
	if s.Type == "" {
		return errors.New("上传文件类型不能为空")
	}
	return nil
}

// ArtifactRecord 是上传、下载、PDF 与截图共用的产物记录。
type ArtifactRecord struct {
	Kind   ArtifactKind    `json:"kind"`
	Path   string          `json:"path,omitempty"`
	Bytes  int64           `json:"bytes,omitempty"`
	SHA256 string          `json:"sha256,omitempty"`
	Upload *UploadSnapshot `json:"upload,omitempty"`
}

// Validate 校验产物记录的字段组合与基本约束。
func (r ArtifactRecord) Validate() error {
	if !r.Kind.Valid() {
		return fmt.Errorf("不支持的产物种类 %q", r.Kind)
	}
	if r.Kind == ArtifactUploadSnapshot {
		if r.Upload == nil {
			return errors.New("上传快照产物缺少 upload")
		}
		if r.Path != "" || r.Bytes != 0 || r.SHA256 != "" {
			return errors.New("上传快照产物不应包含文件路径、字节数或 SHA256")
		}
		return r.Upload.Validate()
	}
	if r.Upload != nil {
		return errors.New("文件类产物不应包含 upload")
	}
	if err := validateArtifactPath(r.Path); err != nil {
		return fmt.Errorf("产物路径无效: %w", err)
	}
	if r.Bytes < 0 {
		return errors.New("产物字节数不能为负数")
	}
	if err := validateSHA256(r.SHA256); err != nil {
		return err
	}
	return nil
}

func validateArtifactPath(path string) error {
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return errors.New("必须是绝对路径且不含空字符")
	}
	if filepath.Clean(path) != path {
		return errors.New("必须是已规范化的绝对路径")
	}
	return nil
}

func validateSHA256(sha string) error {
	if len(sha) != 64 {
		return fmt.Errorf("SHA256 必须是 64 位十六进制字符串，实际长度 %d", len(sha))
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return fmt.Errorf("SHA256 不是有效的十六进制字符串: %w", err)
	}
	return nil
}

// NewFileArtifact 构造文件类产物记录，并将 SHA256 规范化为小写。
func NewFileArtifact(kind ArtifactKind, absPath string, size int64, sha256Hex string) (ArtifactRecord, error) {
	if kind == ArtifactUploadSnapshot {
		return ArtifactRecord{}, errors.New("上传快照产物必须使用 NewUploadArtifact")
	}
	record := ArtifactRecord{
		Kind:   kind,
		Path:   absPath,
		Bytes:  size,
		SHA256: strings.ToLower(sha256Hex),
	}
	if err := record.Validate(); err != nil {
		return ArtifactRecord{}, err
	}
	return record, nil
}

// NewUploadArtifact 构造上传快照记录，仅保存来源元数据副本。
func NewUploadArtifact(snapshot UploadSnapshot) (ArtifactRecord, error) {
	record := ArtifactRecord{
		Kind:   ArtifactUploadSnapshot,
		Upload: &snapshot,
	}
	if err := record.Validate(); err != nil {
		return ArtifactRecord{}, err
	}
	return record, nil
}

// LocalFileAction 标识受本地路径策略约束的文件动作。
type LocalFileAction string

const (
	LocalFileUpload     LocalFileAction = "upload"
	LocalFileDownload   LocalFileAction = "download"
	LocalFilePDF        LocalFileAction = "pdf"
	LocalFileScreenshot LocalFileAction = "screenshot"
	// LocalFileHAR 是 HAR 1.2 导出动作（SPEC-051）。
	LocalFileHAR LocalFileAction = "har"
	// LocalFileStorageState 是 storageState 文件保存/加载动作（SPEC-060；读写均可）。
	LocalFileStorageState LocalFileAction = "storage_state"
	// LocalFileTrace 是 Trace zip 导出动作（M6，SPEC-065；写）。
	LocalFileTrace LocalFileAction = "trace"
	// LocalFileVideo 是录屏帧序列/WebM 导出动作（M6，SPEC-065；写）。
	LocalFileVideo LocalFileAction = "video"
	// LocalFileVisualBaseline 是视觉回归 baseline 读/写动作（M6，SPEC-065）。
	LocalFileVisualBaseline LocalFileAction = "visual_baseline"
	// LocalFileVisualDiff 是视觉回归差分图写入动作（M6，SPEC-065；写）。
	LocalFileVisualDiff LocalFileAction = "visual_diff"
)

// Valid 报告 action 是否为受支持的本地文件动作。
func (a LocalFileAction) Valid() bool {
	switch a {
	case LocalFileUpload, LocalFileDownload, LocalFilePDF, LocalFileScreenshot, LocalFileHAR, LocalFileStorageState,
		LocalFileTrace, LocalFileVideo, LocalFileVisualBaseline, LocalFileVisualDiff:
		return true
	default:
		return false
	}
}

// LocalFileAccess 标识本地文件动作的访问方向。
type LocalFileAccess string

const (
	LocalFileRead  LocalFileAccess = "read"
	LocalFileWrite LocalFileAccess = "write"
)
