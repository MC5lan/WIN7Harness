package core

import (
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func sampleHARDoc() HAR {
	return HAR{Log: HARLog{
		Version: HARVersion,
		Creator: HARCreator{Name: HARCreatorName, Version: HARCreatorVersion},
		Pages: []HARPage{{
			StartedDateTime: "2026-12-19T00:00:00.000Z",
			ID:              "page_1",
			Title:           "example",
			PageTimings:     HARPageTimings{OnContentLoad: -1, OnLoad: -1},
		}},
		Entries: []HAREntry{{
			PageRef:         "page_1",
			StartedDateTime: "2026-12-19T00:00:01.000Z",
			Time:            12.5,
			Request: HARRequest{
				Method:      "GET",
				URL:         "http://example.test/api",
				HTTPVersion: "HTTP/1.1",
				Cookies:     []HARCookie{},
				Headers:     []HARNameValue{{Name: "Accept", Value: "*/*"}},
				QueryString: []HARNameValue{},
				HeadersSize: -1,
				BodySize:    0,
			},
			Response: HARResponse{
				Status:      200,
				StatusText:  "OK",
				HTTPVersion: "HTTP/1.1",
				Cookies:     []HARCookie{},
				Headers:     []HARNameValue{{Name: "Content-Type", Value: "application/json"}},
				Content:     HARContent{Size: 11, MimeType: "application/json", Text: `{"ok":true}`},
				HeadersSize: -1,
				BodySize:    11,
			},
			Timings: HARTimings{Blocked: -1, DNS: -1, Connect: -1, Send: 0.5, Wait: 10, Receive: 2, SSL: -1},
		}},
	}}
}

func TestHAROptionsNormalizeAndValidate(t *testing.T) {
	norm, err := (HAROptions{}).Normalize()
	if err != nil {
		t.Fatalf("默认 HAR 选项应有效：%v", err)
	}
	if norm.MaxEntries != DefaultHARMaxEntries || norm.SkipBodies {
		t.Fatalf("默认值不符：%+v", norm)
	}
	custom, err := (HAROptions{MaxEntries: 7, SkipBodies: true}).Normalize()
	if err != nil || custom.MaxEntries != 7 || !custom.SkipBodies {
		t.Fatalf("显式选项不应被改写：%+v err=%v", custom, err)
	}
	if _, err := (HAROptions{MaxEntries: -1}).Normalize(); err == nil {
		t.Fatal("负 MaxEntries 应被拒绝")
	}
	if err := (HAROptions{MaxEntries: -1}).Validate(); err == nil {
		t.Fatal("Validate 应拒绝负 MaxEntries")
	}
	for _, tc := range []struct {
		name string
		opt  HARExportOptions
		ok   bool
	}{
		{"ok", HARExportOptions{Path: "out/trace.har"}, true},
		{"empty", HARExportOptions{}, false},
		{"space", HARExportOptions{Path: "   "}, false},
		{"nul", HARExportOptions{Path: "a\x00.har"}, false},
	} {
		t.Run("export/"+tc.name, func(t *testing.T) {
			_, err := tc.opt.Normalize()
			if tc.ok && err != nil {
				t.Fatalf("应通过：%v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("应被拒绝")
			}
		})
	}
}

func TestHARResultValidateAndCapability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.har")
	sha := strings.Repeat("AB", 32)
	record, err := NewFileArtifact(ArtifactHAR, path, 321, sha)
	if err != nil {
		t.Fatal(err)
	}
	if record.Kind != ArtifactHAR || record.SHA256 != strings.ToLower(sha) {
		t.Fatalf("HAR 产物记录不符：%+v", record)
	}
	if !LocalFileHAR.Valid() || LocalFileHAR != "har" {
		t.Fatalf("LocalFileHAR 动作无效：%q", LocalFileHAR)
	}
	res := HARResult{Path: path, Size: 321, SHA256: record.SHA256, Artifact: record, Summary: HARSummary{Entries: 1, Pages: 1}}
	if err := res.Validate(); err != nil {
		t.Fatalf("有效 HAR 结果被拒绝：%v", err)
	}
	bad := []HARResult{
		{Path: path, Size: 0, SHA256: record.SHA256, Artifact: record},
		{Path: path, Size: 321, SHA256: strings.ToUpper(record.SHA256), Artifact: record},
		{Path: path, Size: 322, SHA256: record.SHA256, Artifact: record},
		{Path: path, Size: 321, SHA256: record.SHA256, Artifact: ArtifactRecord{}},
		{Path: path, Size: 321, SHA256: record.SHA256, Artifact: record, Summary: HARSummary{Entries: -1}},
		{Path: "relative.har", Size: 321, SHA256: record.SHA256, Artifact: record},
	}
	for i, r := range bad {
		if err := r.Validate(); err == nil {
			t.Fatalf("非法 HAR 结果 #%d 应被拒绝：%+v", i, r)
		}
	}

	if !CapabilitiesM4.Has(CapabilityHAR) {
		t.Fatalf("CapabilitiesM4 缺少 HAR 能力位：%b", CapabilitiesM4)
	}
	var none Capability
	if none.Has(CapabilityHAR) {
		t.Fatal("零值不应声明 HAR 能力")
	}
	if CapabilitiesM3.Has(CapabilityHAR) {
		t.Fatal("M3 能力集不应包含 HAR 位")
	}
	if !(CapabilitiesM2 | CapabilityHAR).Has(CapabilityHAR) || (CapabilitiesM2 | CapabilityHAR).Has(CapabilityPDF) {
		t.Fatal("能力位组合判断错误")
	}
}

func TestHARErrorsStructured(t *testing.T) {
	if CodeHarFailed != "har_failed" {
		t.Fatalf("har_failed 字面量被改动：%q", CodeHarFailed)
	}
	err := NewHarFailed("har", "record not started", nil)
	if err.Code() != CodeHarFailed || !IsCode(err, CodeHarFailed) {
		t.Fatalf("har_failed 错误码不符：%v", err)
	}
	if _, ok := AsPwError(err); !ok {
		t.Fatal("应能取出 PwError")
	}
	cause := NewHarFailed("har", "export failed", err)
	if !IsCode(cause, CodeHarFailed) || !strings.Contains(cause.Error(), "record not started") {
		t.Fatalf("har_failed 应保留原因链：%v", cause)
	}
}

func TestValidateHARAcceptsValidDocument(t *testing.T) {
	doc := sampleHARDoc()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	summary := HARSummary{Entries: 1, Pages: 1}
	if err := ValidateHAR(data, summary); err != nil {
		t.Fatalf("有效 HAR 被拒绝：%v", err)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("有效 HAR 结构被拒绝：%v", err)
	}
}

func TestValidateHARRejectsInvalidDocuments(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*HAR)
	}{
		{"wrong version", func(h *HAR) { h.Log.Version = "1.1" }},
		{"empty creator", func(h *HAR) { h.Log.Creator.Name = " " }},
		{"nil pages", func(h *HAR) { h.Log.Pages = nil }},
		{"nil entries", func(h *HAR) { h.Log.Entries = nil }},
		{"empty page id", func(h *HAR) { h.Log.Pages[0].ID = "" }},
		{"bad page time", func(h *HAR) { h.Log.Pages[0].StartedDateTime = "not-a-time" }},
		{"empty pageref", func(h *HAR) { h.Log.Entries[0].PageRef = "" }},
		{"unknown pageref", func(h *HAR) { h.Log.Entries[0].PageRef = "ghost" }},
		{"bad entry time", func(h *HAR) { h.Log.Entries[0].StartedDateTime = "yesterday" }},
		{"negative time", func(h *HAR) { h.Log.Entries[0].Time = -1 }},
		{"nan time", func(h *HAR) { h.Log.Entries[0].Time = math.NaN() }},
		{"empty method", func(h *HAR) { h.Log.Entries[0].Request.Method = "" }},
		{"empty url", func(h *HAR) { h.Log.Entries[0].Request.URL = "" }},
		{"nil request headers", func(h *HAR) { h.Log.Entries[0].Request.Headers = nil }},
		{"nil query string", func(h *HAR) { h.Log.Entries[0].Request.QueryString = nil }},
		{"bad status", func(h *HAR) { h.Log.Entries[0].Response.Status = 1000 }},
		{"nil response headers", func(h *HAR) { h.Log.Entries[0].Response.Headers = nil }},
		{"negative content size", func(h *HAR) { h.Log.Entries[0].Response.Content.Size = -1 }},
		{"bad encoding", func(h *HAR) { h.Log.Entries[0].Response.Content.Encoding = "gzip" }},
		{"truncated without original size", func(h *HAR) { h.Log.Entries[0].Truncated = true }},
		{"negative timings", func(h *HAR) { h.Log.Entries[0].Timings.Wait = -2 }},
		{"inf timings", func(h *HAR) { h.Log.Entries[0].Timings.Send = math.Inf(1) }},
		{"nan timings", func(h *HAR) { h.Log.Entries[0].Timings.Receive = math.NaN() }},
		{"status as string", func(h *HAR) {
			// 数值类型校验由 JSON 解码完成，这里构造非法类型文档在下面单独测。
		}},
	}
	for _, tc := range cases {
		if tc.name == "status as string" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			doc := sampleHARDoc()
			tc.mutate(&doc)
			if err := doc.Validate(); err == nil {
				t.Fatalf("非法 HAR 应被拒绝：%+v", doc.Log.Entries[0])
			}
		})
	}

	// 数值字段写成字符串：JSON 解码阶段即失败（数值类型校验）。
	doc := sampleHARDoc()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), `"status":200`, `"status":"200"`, 1)
	if broken == string(data) {
		t.Fatal("测试样例替换失败")
	}
	if err := ValidateHAR([]byte(broken), HARSummary{Entries: 1, Pages: 1}); err == nil {
		t.Fatal("数值字段为字符串的 HAR 应被拒绝")
	}
	if err := ValidateHAR(nil, HARSummary{}); err == nil {
		t.Fatal("空 HAR 数据应被拒绝")
	}
	if err := ValidateHAR([]byte("{not json"), HARSummary{}); err == nil {
		t.Fatal("非法 JSON 应被拒绝")
	}
}

func TestValidateHARChecksCountsAgainstSummary(t *testing.T) {
	data, err := json.Marshal(sampleHARDoc())
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateHAR(data, HARSummary{Entries: 2, Pages: 1}); err == nil {
		t.Fatal("条目数与摘要不一致应被拒绝")
	}
	if err := ValidateHAR(data, HARSummary{Entries: 1, Pages: 2}); err == nil {
		t.Fatal("页面数与摘要不一致应被拒绝")
	}
}

func TestValidateHARAllowsEmptyRecording(t *testing.T) {
	doc := HAR{Log: HARLog{
		Version: HARVersion,
		Creator: HARCreator{Name: HARCreatorName, Version: HARCreatorVersion},
		Pages:   []HARPage{{StartedDateTime: "2026-12-19T00:00:00Z", ID: "page_1", PageTimings: HARPageTimings{OnContentLoad: -1, OnLoad: -1}}},
		Entries: []HAREntry{},
	}}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateHAR(data, HARSummary{Entries: 0, Pages: 1}); err != nil {
		t.Fatalf("空录制应通过校验：%v", err)
	}
}
