package core

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadPhaseRankAndRecordValidation(t *testing.T) {
	if !(DownloadPhaseWillBegin.Rank() < DownloadPhaseProgress.Rank() && DownloadPhaseProgress.Rank() < DownloadPhaseCompleted.Rank()) {
		t.Fatal("下载阶段必须严格单调：willBegin < progress < completed")
	}
	if DownloadPhase("unknown").Rank() != -1 {
		t.Fatal("未知下载阶段应返回 -1")
	}
	path := filepath.Join(t.TempDir(), "report.csv")
	sha := strings.Repeat("a", 64)
	rec := DownloadRecord{
		ID:          "guid-1",
		TargetID:    "0123456789abcdef",
		PageID:      "0123456789abcdef",
		FrameID:     "0123456789abcdef",
		URL:         "http://example.test/report.csv",
		FileName:    "report.csv",
		Path:        path,
		Size:        12,
		SHA256:      sha,
		Artifact:    ArtifactRecord{Kind: ArtifactDownload, Path: path, Bytes: 12, SHA256: sha},
		CompletedAt: time.Now(),
	}
	if err := rec.Validate(); err != nil {
		t.Fatalf("合法下载记录不应失败：%v", err)
	}
	bad := rec
	bad.ID = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("缺少下载 ID 应校验失败")
	}
	bad = rec
	bad.FileName = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("缺少文件名应校验失败")
	}
	bad = rec
	bad.Artifact.Bytes = 13
	if err := bad.Validate(); err == nil {
		t.Fatal("记录与统一产物不一致应校验失败")
	}
	bad = rec
	bad.Path = "relative.csv"
	if err := bad.Validate(); err == nil {
		t.Fatal("相对路径应校验失败")
	}
	bad = rec
	bad.SHA256 = "xyz"
	if err := bad.Validate(); err == nil {
		t.Fatal("非法 SHA256 应校验失败")
	}
}

func TestDownloadErrorsAreStructured(t *testing.T) {
	failed := NewDownloadFailed("wait_for_download", "a.bin", "浏览器取消")
	if failed.Code() != CodeDownloadFailed || !IsCode(failed, CodeDownloadFailed) || !strings.Contains(failed.Error(), "a.bin") {
		t.Fatalf("下载失败错误异常：%v", failed)
	}
	validation := NewValidationFailed("download", "a.bin", "字节数不符")
	if validation.Code() != CodeValidationFailed || !IsCode(validation, CodeValidationFailed) {
		t.Fatalf("校验失败错误异常：%v", validation)
	}
	wrapped := errors.Join(validation, context.Canceled)
	if !IsCode(wrapped, CodeValidationFailed) {
		t.Fatalf("包装错误应保留稳定错误码：%v", wrapped)
	}
	var _ DownloadPage
}
