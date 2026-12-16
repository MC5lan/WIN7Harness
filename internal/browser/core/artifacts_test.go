package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	_ Observer  = (*Recorder)(nil)
	_ AuditSink = (*Recorder)(nil)
	_ Observer  = NopObserver{}
	_ AuditSink = NopObserver{}
)

func TestArtifactKindsAndLocalFilePolicy(t *testing.T) {
	for _, kind := range []ArtifactKind{
		ArtifactUploadSnapshot,
		ArtifactDownload,
		ArtifactPDF,
		ArtifactScreenshot,
	} {
		if !kind.Valid() {
			t.Fatalf("产物种类 %q 应有效", kind)
		}
	}
	for _, kind := range []ArtifactKind{"", "unknown"} {
		if kind.Valid() {
			t.Fatalf("产物种类 %q 应无效", kind)
		}
	}

	for _, action := range []LocalFileAction{
		LocalFileUpload,
		LocalFileDownload,
		LocalFilePDF,
		LocalFileScreenshot,
	} {
		if !action.Valid() {
			t.Fatalf("本地文件动作 %q 应有效", action)
		}
	}
	for _, action := range []LocalFileAction{"", "delete"} {
		if action.Valid() {
			t.Fatalf("本地文件动作 %q 应无效", action)
		}
	}
	if LocalFileRead != "read" || LocalFileWrite != "write" {
		t.Fatalf("本地文件访问方向常量错误：%q/%q", LocalFileRead, LocalFileWrite)
	}
}

func TestUploadSnapshotAndArtifactValidation(t *testing.T) {
	absPath := filepath.Join(t.TempDir(), "source.txt")
	valid := UploadSnapshot{
		SourcePath: absPath,
		FileName:   "source.txt",
		Size:       12,
		Type:       "text/plain",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("有效上传快照被拒绝：%v", err)
	}

	badSnapshots := []struct {
		name string
		edit func(*UploadSnapshot)
	}{
		{"relative source", func(s *UploadSnapshot) { s.SourcePath = filepath.Join("relative", "source.txt") }},
		{"empty source", func(s *UploadSnapshot) { s.SourcePath = "" }},
		{"nul source", func(s *UploadSnapshot) { s.SourcePath = absPath + "\x00.txt" }},
		{"unclean source", func(s *UploadSnapshot) {
			s.SourcePath = filepath.Dir(absPath) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(absPath)
		}},
		{"empty file name", func(s *UploadSnapshot) { s.FileName = "" }},
		{"negative size", func(s *UploadSnapshot) { s.Size = -1 }},
		{"empty type", func(s *UploadSnapshot) { s.Type = "" }},
	}
	for _, tc := range badSnapshots {
		t.Run(tc.name, func(t *testing.T) {
			snap := valid
			tc.edit(&snap)
			if err := snap.Validate(); err == nil {
				t.Fatal("非法上传快照应校验失败")
			}
			if _, err := NewUploadArtifact(snap); err == nil {
				t.Fatal("NewUploadArtifact 应拒绝非法快照")
			}
		})
	}

	record, err := NewUploadArtifact(valid)
	if err != nil {
		t.Fatalf("NewUploadArtifact: %v", err)
	}
	if record.Kind != ArtifactUploadSnapshot || record.Upload == nil {
		t.Fatalf("上传产物记录不完整：%+v", record)
	}
	if *record.Upload != valid {
		t.Fatalf("上传快照内容被改写：got=%+v want=%+v", *record.Upload, valid)
	}
	if record.Path != "" || record.Bytes != 0 || record.SHA256 != "" {
		t.Fatalf("上传快照不应包含文件摘要字段：%+v", record)
	}
	valid.FileName = "mutated.txt"
	if record.Upload.FileName == "mutated.txt" {
		t.Fatal("上传快照应与入参隔离")
	}

	cases := []struct {
		name   string
		record ArtifactRecord
	}{
		{
			name: "upload missing snapshot",
			record: ArtifactRecord{
				Kind: ArtifactUploadSnapshot,
			},
		},
		{
			name: "upload with path",
			record: ArtifactRecord{
				Kind:   ArtifactUploadSnapshot,
				Path:   absPath,
				Upload: &valid,
			},
		},
		{
			name: "upload with bytes",
			record: ArtifactRecord{
				Kind:   ArtifactUploadSnapshot,
				Bytes:  1,
				Upload: &valid,
			},
		},
		{
			name: "upload with sha",
			record: ArtifactRecord{
				Kind:   ArtifactUploadSnapshot,
				SHA256: strings.Repeat("a", 64),
				Upload: &valid,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.record.Validate(); err == nil {
				t.Fatal("非法上传产物记录应校验失败")
			}
		})
	}

	if _, err := NewFileArtifact(ArtifactUploadSnapshot, absPath, 1, strings.Repeat("a", 64)); err == nil {
		t.Fatal("NewFileArtifact 应拒绝 upload_snapshot")
	}
	if _, err := NewFileArtifact(ArtifactKind("other"), absPath, 1, strings.Repeat("a", 64)); err == nil {
		t.Fatal("NewFileArtifact 应拒绝未知种类")
	}
}

func TestFileArtifactValidationAndNormalization(t *testing.T) {
	absPath := filepath.Join(t.TempDir(), "result.bin")
	upperSHA := strings.Repeat("AB", 32)
	wantSHA := strings.ToLower(upperSHA)

	for _, kind := range []ArtifactKind{ArtifactDownload, ArtifactPDF, ArtifactScreenshot} {
		record, err := NewFileArtifact(kind, absPath, 128, upperSHA)
		if err != nil {
			t.Fatalf("NewFileArtifact(%s): %v", kind, err)
		}
		if record.Kind != kind || record.Path != absPath || record.Bytes != 128 {
			t.Fatalf("文件产物字段错误：%+v", record)
		}
		if record.SHA256 != wantSHA {
			t.Fatalf("SHA256 未规范化为小写：got=%q want=%q", record.SHA256, wantSHA)
		}
		if record.Upload != nil {
			t.Fatalf("文件产物不应含 upload：%+v", record)
		}
		if err := record.Validate(); err != nil {
			t.Fatalf("有效文件产物校验失败：%v", err)
		}
		if _, err := NewFileArtifact(kind, absPath, 0, strings.Repeat("0", 64)); err != nil {
			t.Fatalf("0 字节文件产物应有效：%v", err)
		}
	}

	valid := ArtifactRecord{
		Kind:   ArtifactDownload,
		Path:   absPath,
		Bytes:  128,
		SHA256: wantSHA,
	}
	badRecords := []struct {
		name string
		edit func(*ArtifactRecord)
	}{
		{"invalid kind", func(r *ArtifactRecord) { r.Kind = ArtifactKind("other") }},
		{"relative path", func(r *ArtifactRecord) { r.Path = filepath.Join("relative", "result.bin") }},
		{"empty path", func(r *ArtifactRecord) { r.Path = "" }},
		{"nul path", func(r *ArtifactRecord) { r.Path = absPath + "\x00.bin" }},
		{"unclean path", func(r *ArtifactRecord) {
			r.Path = filepath.Dir(absPath) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(absPath)
		}},
		{"negative bytes", func(r *ArtifactRecord) { r.Bytes = -1 }},
		{"empty sha", func(r *ArtifactRecord) { r.SHA256 = "" }},
		{"short sha", func(r *ArtifactRecord) { r.SHA256 = strings.Repeat("a", 63) }},
		{"long sha", func(r *ArtifactRecord) { r.SHA256 = strings.Repeat("a", 65) }},
		{"non-hex sha", func(r *ArtifactRecord) { r.SHA256 = strings.Repeat("g", 64) }},
		{"upload on file artifact", func(r *ArtifactRecord) {
			r.Upload = &UploadSnapshot{SourcePath: absPath, FileName: "a", Type: "text/plain"}
		}},
	}
	for _, tc := range badRecords {
		t.Run(tc.name, func(t *testing.T) {
			record := valid
			tc.edit(&record)
			if err := record.Validate(); err == nil {
				t.Fatal("非法文件产物记录应校验失败")
			}
		})
	}
}

func TestArtifactJSONFields(t *testing.T) {
	absPath := filepath.Join(t.TempDir(), "out.pdf")
	sha := strings.Repeat("a", 64)
	fileRecord, err := NewFileArtifact(ArtifactPDF, absPath, 42, sha)
	if err != nil {
		t.Fatalf("NewFileArtifact: %v", err)
	}
	data, err := json.Marshal(fileRecord)
	if err != nil {
		t.Fatalf("marshal file artifact: %v", err)
	}
	var fileJSON map[string]json.RawMessage
	if err := json.Unmarshal(data, &fileJSON); err != nil {
		t.Fatalf("unmarshal file artifact: %v", err)
	}
	for _, key := range []string{"kind", "path", "bytes", "sha256"} {
		if _, ok := fileJSON[key]; !ok {
			t.Fatalf("文件产物 JSON 缺少键 %q：%s", key, data)
		}
	}
	if _, ok := fileJSON["upload"]; ok {
		t.Fatalf("文件产物 JSON 不应输出 upload：%s", data)
	}

	uploadRecord, err := NewUploadArtifact(UploadSnapshot{
		SourcePath: absPath,
		FileName:   "out.pdf",
		Size:       42,
		Type:       "application/pdf",
	})
	if err != nil {
		t.Fatalf("NewUploadArtifact: %v", err)
	}
	data, err = json.Marshal(uploadRecord)
	if err != nil {
		t.Fatalf("marshal upload artifact: %v", err)
	}
	var uploadJSON map[string]json.RawMessage
	if err := json.Unmarshal(data, &uploadJSON); err != nil {
		t.Fatalf("unmarshal upload artifact: %v", err)
	}
	for _, key := range []string{"kind", "upload"} {
		if _, ok := uploadJSON[key]; !ok {
			t.Fatalf("上传产物 JSON 缺少键 %q：%s", key, data)
		}
	}
	for _, key := range []string{"path", "bytes", "sha256"} {
		if _, ok := uploadJSON[key]; ok {
			t.Fatalf("上传产物 JSON 不应输出 %q：%s", key, data)
		}
	}
	var uploadFields map[string]json.RawMessage
	if err := json.Unmarshal(uploadJSON["upload"], &uploadFields); err != nil {
		t.Fatalf("unmarshal upload snapshot: %v", err)
	}
	for _, key := range []string{"source_path", "file_name", "size", "type"} {
		if _, ok := uploadFields[key]; !ok {
			t.Fatalf("UploadSnapshot JSON 缺少键 %q：%s", key, data)
		}
	}
}

func TestPathPolicyErrors(t *testing.T) {
	pathErr := NewPathNotAllowed("download", "")
	if pathErr.Code() != CodePathNotAllowed || !IsCode(pathErr, CodePathNotAllowed) {
		t.Fatalf("路径错误码不符：%s", pathErr.Code())
	}
	if pathErr.Cause == nil || pathErr.Cause.Error() == "" {
		t.Fatal("空 reason 应补默认 Cause 文案")
	}
	if !strings.Contains(pathErr.Hint, "DownloadsDir()") || !strings.Contains(pathErr.Hint, "白名单") {
		t.Fatalf("路径错误 Hint 未指向允许目录：%q", pathErr.Hint)
	}
	pe, ok := AsPwError(pathErr)
	if !ok || pe != pathErr {
		t.Fatalf("AsPwError 未命中直接 *PwError：%#v %v", pe, ok)
	}
	var direct *PwError
	if !errors.As(fmt.Errorf("包装: %w", pathErr), &direct) || direct.Code() != CodePathNotAllowed {
		t.Fatal("包装后的路径错误无法通过 errors.As 命中")
	}
	if !IsCode(fmt.Errorf("包装: %w", pathErr), CodePathNotAllowed) {
		t.Fatal("包装后的路径错误无法通过 IsCode 命中")
	}

	customReason := "目标目录未加入白名单"
	reasonErr := NewPathNotAllowed("upload", customReason)
	if reasonErr.Cause == nil || reasonErr.Cause.Error() != customReason {
		t.Fatalf("显式 reason 未保留到 Cause：%v", reasonErr.Cause)
	}

	readOnly := NewReadOnly("upload", "upload")
	if readOnly.Code() != CodeReadOnly || !IsCode(readOnly, CodeReadOnly) {
		t.Fatalf("只读错误码不符：%s", readOnly.Code())
	}
	if readOnly.Cause == nil || !strings.Contains(readOnly.Cause.Error(), "只读模式") ||
		!strings.Contains(readOnly.Cause.Error(), "upload") {
		t.Fatalf("只读 Cause 未说明拒绝的动作：%v", readOnly.Cause)
	}
	if !strings.Contains(readOnly.Hint, "interactive") || !strings.Contains(readOnly.Hint, "允许的动作") {
		t.Fatalf("只读 Hint 未提供替代方案：%q", readOnly.Hint)
	}
	pe, ok = AsPwError(fmt.Errorf("包装: %w", readOnly))
	if !ok || pe != readOnly {
		t.Fatal("包装后的只读错误无法通过 AsPwError 命中")
	}
	if !IsCode(fmt.Errorf("包装: %w", readOnly), CodeReadOnly) {
		t.Fatal("包装后的只读错误无法通过 IsCode 命中")
	}
}

func TestAuditEventFixedJSONFields(t *testing.T) {
	cases := []struct {
		name      string
		result    AuditResult
		errorCode Code
	}{
		{"allowed", AuditResultAllowed, ""},
		{"denied", AuditResultDenied, CodePathNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := AuditEvent{
				Timestamp: time.Unix(1700000000, 123000000).UTC(),
				Action:    "download",
				Duration:  12 * time.Millisecond,
				Result:    tc.result,
				ErrorCode: tc.errorCode,
				TargetID:  "target-1",
				PageID:    "page-2",
				FrameID:   "frame-3",
			}
			data, err := json.Marshal(event)
			if err != nil {
				t.Fatalf("marshal audit event: %v", err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatalf("unmarshal audit event: %v", err)
			}
			wantKeys := []string{"timestamp", "action", "duration", "result", "error_code", "target", "page", "frame"}
			if len(fields) != len(wantKeys) {
				t.Fatalf("审计事件字段数量=%d，期望 %d：%s", len(fields), len(wantKeys), data)
			}
			for _, key := range wantKeys {
				if _, ok := fields[key]; !ok {
					t.Fatalf("审计事件 JSON 缺少固定键 %q：%s", key, data)
				}
			}
			var code string
			if err := json.Unmarshal(fields["error_code"], &code); err != nil {
				t.Fatalf("error_code 不是字符串：%v", err)
			}
			if code != string(tc.errorCode) {
				t.Fatalf("error_code=%q，期望 %q", code, tc.errorCode)
			}
			var result string
			if err := json.Unmarshal(fields["result"], &result); err != nil {
				t.Fatalf("result 不是字符串：%v", err)
			}
			if result != string(tc.result) {
				t.Fatalf("result=%q，期望 %q", result, tc.result)
			}
		})
	}

	for _, want := range []AuditResult{AuditResultAllowed, AuditResultDenied, AuditResultSuccess, AuditResultFailed} {
		if want == "" {
			t.Fatal("审计结果常量不应为空")
		}
	}
}

func TestRecorderAuditsConcurrentCopyAndReset(t *testing.T) {
	var rec Recorder
	const workers = 12
	const perWorker = 40
	const total = workers * perWorker

	stopReaders := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-stopReaders:
				return
			default:
				_ = rec.Events()
				_ = rec.Audits()
			}
		}
	}()

	var writers sync.WaitGroup
	writers.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func(worker int) {
			defer writers.Done()
			target := fmt.Sprintf("target-%d", worker)
			for i := 0; i < perWorker; i++ {
				rec.OnAction(ActionEvent{Action: "download", TargetID: target})
				rec.OnAudit(AuditEvent{
					Action:   "download",
					Result:   AuditResultSuccess,
					TargetID: target,
					PageID:   "page",
					FrameID:  "frame",
				})
			}
		}(worker)
	}
	writers.Wait()
	close(stopReaders)
	readers.Wait()

	events := rec.Events()
	audits := rec.Audits()
	if len(events) != total || len(audits) != total {
		t.Fatalf("并发记录数量错误：events=%d audits=%d，期望 %d", len(events), len(audits), total)
	}
	counts := make(map[string]int, workers)
	for _, ev := range audits {
		counts[ev.TargetID]++
	}
	for worker := 0; worker < workers; worker++ {
		if got := counts[fmt.Sprintf("target-%d", worker)]; got != perWorker {
			t.Fatalf("target-%d 的审计记录=%d，期望 %d", worker, got, perWorker)
		}
	}

	audits[0].TargetID = "mutated"
	if got := rec.Audits()[0].TargetID; got == "mutated" {
		t.Fatal("Audits 返回值未与内部存储隔离")
	}
	events[0].Action = "mutated"
	if got := rec.Events()[0].Action; got == "mutated" {
		t.Fatal("Events 返回值未与内部存储隔离")
	}

	rec.Reset()
	if len(rec.Events()) != 0 || len(rec.Audits()) != 0 {
		t.Fatalf("Reset 应同时清空动作和审计记录：events=%d audits=%d", len(rec.Events()), len(rec.Audits()))
	}
	rec.OnAudit(AuditEvent{Action: "screenshot", Result: AuditResultSuccess})
	if got := rec.Audits(); len(got) != 1 || got[0].Action != "screenshot" {
		t.Fatalf("Reset 后无法继续记录审计：%+v", got)
	}

	var nop NopObserver
	nop.OnAction(ActionEvent{})
	nop.OnAudit(AuditEvent{})
}

func TestEngineOptionsAllowedLocalPathsPreserved(t *testing.T) {
	paths := []string{filepath.Join(t.TempDir(), "downloads"), filepath.Join(t.TempDir(), "extra")}
	opts := EngineOptions{AllowedLocalPaths: paths}.Normalize()
	if len(opts.AllowedLocalPaths) != len(paths) {
		t.Fatalf("Normalize 改变了 AllowedLocalPaths：%+v", opts.AllowedLocalPaths)
	}
	for i := range paths {
		if opts.AllowedLocalPaths[i] != paths[i] {
			t.Fatalf("AllowedLocalPaths[%d]=%q，期望 %q", i, opts.AllowedLocalPaths[i], paths[i])
		}
	}
	if got := (EngineOptions{}).Normalize().AllowedLocalPaths; len(got) != 0 {
		t.Fatalf("未配置本地白名单时 Normalize 不应补默认值：%+v", got)
	}
}
