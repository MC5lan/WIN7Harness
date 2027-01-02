package core

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScreencastOptionsNormalizeAndValidate(t *testing.T) {
	norm, err := (ScreencastOptions{}).Normalize()
	if err != nil {
		t.Fatalf("默认 Screencast 选项应有效：%v", err)
	}
	if norm.Format != "png" || norm.EveryNthFrame != 1 || norm.MaxFrames != DefaultScreencastMaxFrames || norm.MaxBytes != DefaultScreencastMaxBytes {
		t.Fatalf("默认 Screencast 选项不符：%+v", norm)
	}
	custom, err := (ScreencastOptions{Format: "JPEG", Quality: 80, MaxWidth: 640, MaxHeight: 480, EveryNthFrame: 2, MaxFrames: 10, MaxBytes: 1024}).Normalize()
	if err != nil || custom.Format != "jpeg" || custom.Quality != 80 || custom.MaxWidth != 640 || custom.MaxHeight != 480 || custom.EveryNthFrame != 2 || custom.MaxFrames != 10 || custom.MaxBytes != 1024 {
		t.Fatalf("显式 Screencast 选项不应被改写：%+v err=%v", custom, err)
	}
	for _, tc := range []struct {
		name string
		opt  ScreencastOptions
		ok   bool
	}{
		{"bad format", ScreencastOptions{Format: "gif"}, false},
		{"negative quality", ScreencastOptions{Quality: -1}, false},
		{"big quality", ScreencastOptions{Quality: 101}, false},
		{"negative width", ScreencastOptions{MaxWidth: -1}, false},
		{"big width", ScreencastOptions{MaxWidth: 20000}, false},
		{"negative height", ScreencastOptions{MaxHeight: -1}, false},
		{"negative every", ScreencastOptions{EveryNthFrame: -1}, false},
		{"big every", ScreencastOptions{EveryNthFrame: MaxScreencastEveryNthFrame + 1}, false},
		{"negative frames", ScreencastOptions{MaxFrames: -1}, false},
		{"big frames", ScreencastOptions{MaxFrames: MaxScreencastFrames + 1}, false},
		{"negative bytes", ScreencastOptions{MaxBytes: -1}, false},
		{"big bytes", ScreencastOptions{MaxBytes: MaxScreencastBytes + 1}, false},
		{"max limits", ScreencastOptions{MaxFrames: MaxScreencastFrames, MaxBytes: MaxScreencastBytes, MaxWidth: 16384, MaxHeight: 16384, EveryNthFrame: MaxScreencastEveryNthFrame}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.opt.Normalize()
			if tc.ok && err != nil {
				t.Fatalf("应通过：%v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("应被拒绝")
			}
			if verr := tc.opt.Validate(); (verr == nil) != tc.ok {
				t.Fatalf("Validate 结果不一致：%v", verr)
			}
		})
	}
}

func sampleScreencastIndex() ScreencastIndex {
	start := time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)
	end := start.Add(time.Second)
	return ScreencastIndex{
		Version: TraceVersion,
		Creator: TraceCreator{Name: TraceCreatorName, Version: TraceCreatorVersion},
		Summary: ScreencastSummary{
			Format: "png", Frames: 2, Bytes: 300, DroppedFrames: 0,
			DurationMS: 1000, FPS: 2, StartedAt: start, EndedAt: end,
		},
		Frames: []ScreencastFrameEntry{
			{Index: 1, Time: start, OffsetMS: 0, File: "frames/000001.png", MimeType: "image/png", Bytes: 100, Metadata: ScreencastFrameMetadata{DeviceWidth: 320, DeviceHeight: 240, Timestamp: 1}},
			{Index: 2, Time: start.Add(500 * time.Millisecond), OffsetMS: 500, File: "frames/000002.png", MimeType: "image/png", Bytes: 200, Metadata: ScreencastFrameMetadata{DeviceWidth: 320, DeviceHeight: 240, Timestamp: 1.5}},
		},
	}
}

func TestScreencastIndexValidate(t *testing.T) {
	idx := sampleScreencastIndex()
	if err := idx.Validate(); err != nil {
		t.Fatalf("样例 ScreencastIndex 应有效：%v", err)
	}
	badCases := []struct {
		name string
		edit func(*ScreencastIndex)
	}{
		{"version", func(i *ScreencastIndex) { i.Version = "9" }},
		{"creator", func(i *ScreencastIndex) { i.Creator = TraceCreator{} }},
		{"no frames", func(i *ScreencastIndex) { i.Frames = nil; i.Summary.Frames = 0; i.Summary.Bytes = 0 }},
		{"summary frames mismatch", func(i *ScreencastIndex) { i.Summary.Frames = 1 }},
		{"summary bytes mismatch", func(i *ScreencastIndex) { i.Summary.Bytes = 1 }},
		{"index gap", func(i *ScreencastIndex) { i.Frames[1].Index = 3 }},
		{"bad file", func(i *ScreencastIndex) { i.Frames[0].File = "../000001.png" }},
		{"wrong prefix", func(i *ScreencastIndex) { i.Frames[0].File = "steps/000001.png" }},
		{"empty mime", func(i *ScreencastIndex) { i.Frames[0].MimeType = "" }},
		{"negative bytes", func(i *ScreencastIndex) { i.Frames[0].Bytes = 0 }},
		{"negative offset", func(i *ScreencastIndex) { i.Frames[0].OffsetMS = -1 }},
		{"negative duration", func(i *ScreencastIndex) { i.Summary.DurationMS = -1 }},
		{"bad format", func(i *ScreencastIndex) { i.Summary.Format = "gif" }},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			cp := idx
			cp.Frames = append([]ScreencastFrameEntry(nil), idx.Frames...)
			tc.edit(&cp)
			if err := cp.Validate(); err == nil {
				t.Fatalf("非法 ScreencastIndex（%s）应被拒绝", tc.name)
			}
		})
	}
}

func TestScreencastExportOptionsAndResult(t *testing.T) {
	norm, err := (ScreencastExportOptions{Path: "out/video.zip"}).Normalize()
	if err != nil || norm.FPS != 25 || norm.WebMPath != "" {
		t.Fatalf("默认导出选项不符：%+v err=%v", norm, err)
	}
	for _, tc := range []struct {
		name string
		opt  ScreencastExportOptions
		ok   bool
	}{
		{"ok", ScreencastExportOptions{Path: "out/video.zip"}, true},
		{"empty path", ScreencastExportOptions{}, false},
		{"space path", ScreencastExportOptions{Path: "  "}, false},
		{"nul path", ScreencastExportOptions{Path: "a\x00.zip"}, false},
		{"webm without ffmpeg", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm"}, false},
		{"webm with ffmpeg", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: "ffmpeg"}, true},
		{"webm with abs ffmpeg exe", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: `C:\tools\ffmpeg.exe`}, true},
		{"webm with posix ffmpeg", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: "/usr/local/bin/ffmpeg"}, true},
		{"webm arbitrary exe rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: `C:\Windows\System32\cmd.exe`}, false},
		{"webm powershell rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: "powershell.exe"}, false},
		{"webm unc ffmpeg rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: `\\attacker\share\ffmpeg.exe`}, false},
		{"webm slash unc rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: "//attacker/share/ffmpeg.exe"}, false},
		{"webm device path rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: `\??\C:\ffmpeg.exe`}, false},
		{"webm ctrl char rejected", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "out/video.webm", FFmpegPath: "ffmpeg\n"}, false},
		{"webm no path", ScreencastExportOptions{Path: "out/video.zip", FFmpegPath: "ffmpeg"}, true},
		{"webm nul", ScreencastExportOptions{Path: "out/video.zip", WebMPath: "a\x00.webm", FFmpegPath: "ffmpeg"}, false},
		{"neg fps", ScreencastExportOptions{Path: "out/video.zip", FPS: -1}, false},
		{"big fps", ScreencastExportOptions{Path: "out/video.zip", FPS: 121}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.opt.Normalize()
			if tc.ok && err != nil {
				t.Fatalf("应通过：%v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("应被拒绝")
			}
			if verr := tc.opt.Validate(); (verr == nil) != tc.ok {
				t.Fatalf("Validate 结果不一致：%v", verr)
			}
		})
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "video.zip")
	rec, err := NewFileArtifact(ArtifactVideo, path, 999, strings.Repeat("CD", 32))
	if err != nil {
		t.Fatal(err)
	}
	res := ScreencastResult{Path: path, Size: 999, SHA256: rec.SHA256, Artifact: rec, Summary: sampleScreencastIndex().Summary}
	if err := res.Validate(); err != nil {
		t.Fatalf("有效 ScreencastResult 应通过：%v", err)
	}
	webmPath := filepath.Join(dir, "video.webm")
	webmRec, _ := NewFileArtifact(ArtifactVideo, webmPath, 500, strings.Repeat("EF", 32))
	res.WebM = &ScreencastWebMResult{Path: webmPath, Size: 500, SHA256: webmRec.SHA256, Artifact: webmRec}
	if err := res.Validate(); err != nil {
		t.Fatalf("带 WebM 的有效 ScreencastResult 应通过：%v", err)
	}
	bad := []ScreencastResult{
		{Path: path, Size: 0, SHA256: rec.SHA256, Artifact: rec, Summary: sampleScreencastIndex().Summary},
		{Path: path, Size: 999, SHA256: strings.ToUpper(rec.SHA256), Artifact: rec, Summary: sampleScreencastIndex().Summary},
		{Path: path, Size: 1000, SHA256: rec.SHA256, Artifact: rec, Summary: sampleScreencastIndex().Summary},
		{Path: path, Size: 999, SHA256: rec.SHA256, Artifact: ArtifactRecord{}, Summary: sampleScreencastIndex().Summary},
		{Path: path, Size: 999, SHA256: rec.SHA256, Artifact: rec, Summary: ScreencastSummary{Format: "png", Frames: -1}},
		{Path: path, Size: 999, SHA256: rec.SHA256, Artifact: rec, Summary: sampleScreencastIndex().Summary, WebM: &ScreencastWebMResult{}},
	}
	for i, r := range bad {
		if err := r.Validate(); err == nil {
			t.Fatalf("非法 ScreencastResult #%d 应被拒绝：%+v", i, r)
		}
	}
}
