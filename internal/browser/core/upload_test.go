package core

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestUploadCoreContract(t *testing.T) {
	if !FileChooserSelectSingle.Valid() || !FileChooserSelectMultiple.Valid() {
		t.Fatal("协议文件选择模式应有效")
	}
	if FileChooserMode("").Valid() || FileChooserMode("multi").Valid() {
		t.Fatal("未知文件选择模式不应有效")
	}
	if !CapabilitiesM3.Has(CapabilityFileUpload) {
		t.Fatal("CapabilitiesM3 应包含文件上传能力")
	}
	if CapabilitiesM2.Has(CapabilityFileUpload) {
		t.Fatal("M2 能力集不应误含 M3 文件上传能力")
	}
	if CapabilitiesM2.Has(CapabilityContextIsolation) == false || CapabilitiesM2.Has(CapabilityOOPIF) == false ||
		CapabilitiesM2.Has(CapabilityClosedShadow) == false {
		t.Fatal("CapabilitiesM2 回归：缺少已有能力位")
	}

	cases := []struct {
		name string
		err  error
		code Code
	}{
		{"invalid", NewInvalidUpload("upload", "bad"), CodeInvalidUpload},
		{"too large", NewUploadFileTooLarge("upload", "a.bin", 9, 8), CodeUploadFileTooLarge},
		{"type", NewUploadTypeNotAllowed("upload", "application/zip"), CodeUploadTypeNotAllowed},
		{"extension", NewUploadExtensionNotAllowed("upload", ".zip"), CodeUploadExtensionNotAllowed},
		{"multiple", NewUploadMultipleNotAllowed("upload", 2), CodeUploadMultipleNotAllowed},
		{"no chooser", NewUploadNoFileChooser("upload", "#pick", 1, 2), CodeUploadNoFileChooser},
		{"failed", NewUploadFailed("upload", "boom", errors.New("cdp")), CodeUploadFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var pe *PwError
			if !errors.As(tc.err, &pe) || pe.Code() != tc.code {
				t.Fatalf("error=%v code=%q，期望 %q", tc.err, pe, tc.code)
			}
			wrapped := errors.Join(errors.New("outer"), tc.err)
			if !IsCode(wrapped, tc.code) {
				t.Fatalf("包装后应保留错误码 %q：%v", tc.code, wrapped)
			}
		})
	}

	result := UploadResult{
		Mode:    FileChooserSelectMultiple,
		FrameID: "f0000043",
		Snapshots: []UploadSnapshot{{
			SourcePath: "/tmp/a.txt", FileName: "a.txt", Size: 1, Type: "text/plain",
		}},
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"mode", "frame_id", "snapshots", "source_path", "file_name", "size", "type"} {
		if !json.Valid(raw) || !containsJSONKey(raw, key) {
			t.Fatalf("UploadResult JSON 缺少 %q：%s", key, raw)
		}
	}
}

func containsJSONKey(raw []byte, key string) bool {
	var m map[string]interface{}
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	if _, ok := m[key]; ok {
		return true
	}
	if snapshots, ok := m["snapshots"].([]interface{}); ok && len(snapshots) > 0 {
		if first, ok := snapshots[0].(map[string]interface{}); ok {
			_, ok = first[key]
			return ok
		}
	}
	return false
}
