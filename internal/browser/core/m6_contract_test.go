package core

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestM6CapabilitiesDistinct(t *testing.T) {
	if !CapabilitiesM6.Has(CapabilityTrace) || !CapabilitiesM6.Has(CapabilityVideo) || !CapabilitiesM6.Has(CapabilityVisual) {
		t.Fatalf("CapabilitiesM6 缺少 Trace/Video/Visual 能力位：%b", CapabilitiesM6)
	}
	if CapabilitiesM5.Has(CapabilityTrace) || CapabilitiesM4.Has(CapabilityVideo) || CapabilitiesM3.Has(CapabilityVisual) {
		t.Fatal("M6 能力位不得混入 M3/M4/M5 能力集")
	}
	if CapabilitiesM6.Has(CapabilityStorage) || CapabilitiesM6.Has(CapabilityHAR) || CapabilitiesM6.Has(CapabilityContextIsolation) {
		t.Fatal("CapabilitiesM6 不应包含 M5/M4/M2 能力位")
	}
	if CapabilityTrace == CapabilityVideo || CapabilityVideo == CapabilityVisual || CapabilityTrace == CapabilityVisual {
		t.Fatal("M6 三个能力位必须互不相同")
	}
}

func TestM6ErrorCodes(t *testing.T) {
	cause := errors.New("cdp boom")
	cases := []struct {
		name string
		err  *PwError
		code Code
	}{
		{"trace_failed", NewTraceFailed("trace", "采集失败", cause), CodeTraceFailed},
		{"invalid_trace", NewInvalidTrace("trace", "选项无效"), CodeInvalidTrace},
		{"video_failed", NewVideoFailed("screencast", "编码失败", cause), CodeVideoFailed},
		{"invalid_video", NewInvalidVideo("screencast", "参数无效"), CodeInvalidVideo},
		{"visual_failed", NewVisualFailed("visual", "baseline 缺失", cause), CodeVisualFailed},
		{"invalid_visual", NewInvalidVisual("visual", "阈值无效"), CodeInvalidVisual},
	}
	wantLiteral := map[string]string{
		"trace_failed":   "trace_failed",
		"invalid_trace":  "invalid_trace",
		"video_failed":   "video_failed",
		"invalid_video":  "invalid_video",
		"visual_failed":  "visual_failed",
		"invalid_visual": "invalid_visual",
	}
	for _, tc := range cases {
		if tc.err.Code() != tc.code {
			t.Fatalf("%s 构造器 Code()=%q，期望 %q", tc.name, tc.err.Code(), tc.code)
		}
		if string(tc.err.Code()) != wantLiteral[tc.name] {
			t.Fatalf("%s 稳定码=%q，期望 %q", tc.name, tc.err.Code(), wantLiteral[tc.name])
		}
		if !IsCode(tc.err, tc.code) {
			t.Fatalf("%s IsCode 未命中", tc.name)
		}
		if tc.err.Hint == "" || tc.err.Op == "" || tc.err.Error() == "" {
			t.Fatalf("%s 缺少 Op/Hint/Error：%+v", tc.name, tc.err)
		}
	}
	if !errors.Is(NewTraceFailed("op", "r", cause), cause) {
		t.Fatal("NewTraceFailed 应保留 cause 链")
	}
	if !errors.Is(NewVideoFailed("op", "r", cause), cause) {
		t.Fatal("NewVideoFailed 应保留 cause 链")
	}
	if !errors.Is(NewVisualFailed("op", "r", cause), cause) {
		t.Fatal("NewVisualFailed 应保留 cause 链")
	}
}

func TestM6ArtifactKindsAndLocalFileActions(t *testing.T) {
	for _, kind := range []ArtifactKind{ArtifactTrace, ArtifactVideo, ArtifactBaseline, ArtifactDiff} {
		if !kind.Valid() {
			t.Fatalf("M6 产物种类 %q 应有效", kind)
		}
	}
	// 旧种类仍有效
	for _, kind := range []ArtifactKind{ArtifactUploadSnapshot, ArtifactDownload, ArtifactPDF, ArtifactScreenshot, ArtifactHAR} {
		if !kind.Valid() {
			t.Fatalf("旧产物种类 %q 不应失效", kind)
		}
	}
	for _, action := range []LocalFileAction{LocalFileTrace, LocalFileVideo, LocalFileVisualBaseline, LocalFileVisualDiff} {
		if !action.Valid() {
			t.Fatalf("M6 本地文件动作 %q 应有效", action)
		}
	}
	if LocalFileTrace != "trace" || LocalFileVideo != "video" || LocalFileVisualBaseline != "visual_baseline" || LocalFileVisualDiff != "visual_diff" {
		t.Fatalf("M6 本地文件动作字面量错误：%q %q %q %q", LocalFileTrace, LocalFileVideo, LocalFileVisualBaseline, LocalFileVisualDiff)
	}
	abs := filepath.Join(t.TempDir(), "m6.bin")
	for _, kind := range []ArtifactKind{ArtifactTrace, ArtifactVideo, ArtifactBaseline, ArtifactDiff} {
		rec, err := NewFileArtifact(kind, abs, 10, strings.Repeat("A", 64))
		if err != nil {
			t.Fatalf("NewFileArtifact(%s): %v", kind, err)
		}
		if rec.SHA256 != strings.Repeat("a", 64) || rec.Validate() != nil {
			t.Fatalf("M6 产物记录校验异常：%+v", rec)
		}
	}
}
