package core

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTraceOptionsNormalizeAndValidate(t *testing.T) {
	norm, err := (TraceOptions{}).Normalize()
	if err != nil {
		t.Fatalf("默认 Trace 选项应有效：%v", err)
	}
	if norm.MaxEvents != DefaultTraceMaxEvents || norm.MaxSteps != DefaultTraceMaxSteps ||
		norm.MaxNetworkEntries != DefaultTraceMaxNetworkEntries || norm.SkipScreenshots || norm.SkipDOM {
		t.Fatalf("默认 Trace 选项不符：%+v", norm)
	}
	custom, err := (TraceOptions{MaxEvents: 7, MaxSteps: 5, MaxNetworkEntries: 9, SkipScreenshots: true, SkipDOM: true}).Normalize()
	if err != nil || custom.MaxEvents != 7 || custom.MaxSteps != 5 || custom.MaxNetworkEntries != 9 || !custom.SkipScreenshots || !custom.SkipDOM {
		t.Fatalf("显式 Trace 选项不应被改写：%+v err=%v", custom, err)
	}
	for _, tc := range []struct {
		name string
		opt  TraceOptions
		ok   bool
	}{
		{"neg events", TraceOptions{MaxEvents: -1}, false},
		{"neg steps", TraceOptions{MaxSteps: -1}, false},
		{"neg network", TraceOptions{MaxNetworkEntries: -1}, false},
		{"over events", TraceOptions{MaxEvents: MaxTraceEvents + 1}, false},
		{"over steps", TraceOptions{MaxSteps: MaxTraceSteps + 1}, false},
		{"over network", TraceOptions{MaxNetworkEntries: MaxTraceNetwork + 1}, false},
		{"max events", TraceOptions{MaxEvents: MaxTraceEvents}, true},
		{"max steps", TraceOptions{MaxSteps: MaxTraceSteps}, true},
		{"max network", TraceOptions{MaxNetworkEntries: MaxTraceNetwork}, true},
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

func sampleTraceDocument() TraceDocument {
	start := time.Date(2026, 12, 21, 1, 2, 3, 0, time.UTC)
	end := start.Add(2 * time.Second)
	opts, _ := (TraceOptions{}).Normalize()
	doc := TraceDocument{
		Version:   TraceVersion,
		Creator:   TraceCreator{Name: TraceCreatorName, Version: TraceCreatorVersion},
		StartedAt: start,
		EndedAt:   end,
		PageID:    "page-1",
		TargetID:  "target-1",
		URL:       "http://example.test/trace",
		Title:     "trace",
		Options:   opts,
		Steps: []TraceStep{{
			Index: 1, Action: "click", StepName: "触发", Selector: "#go",
			TargetID: "target-1", PageID: "page-1", FrameID: "frame-1", URL: "http://example.test/trace",
			StartedAt: start, DurationMS: 12.5, Success: true, ErrorCode: "",
			Screenshot: "steps/001-click.png", DOMFile: "steps/001-click.html", DOMExcerpt: "<html></html>",
			ConsoleCount: 1, ConsoleTail: []string{"[log] hi"},
			NetworkCount: 1, NetworkBrief: []string{"GET http://example.test/api -> 200"},
		}},
		Events: []TraceEvent{
			{Seq: 1, Time: start, Type: TraceEventActionStart, Action: "click", Step: 1, StepName: "触发", Selector: "#go", PageID: "page-1"},
			{Seq: 2, Time: start.Add(10 * time.Millisecond), Type: TraceEventConsole, Message: "[log] hi", PageID: "page-1", FrameID: "frame-1"},
			{Seq: 3, Time: start.Add(12 * time.Millisecond), Type: TraceEventNavigation, URL: "http://example.test/trace", PageID: "page-1"},
			{Seq: 4, Time: start.Add(12 * time.Millisecond), Type: TraceEventActionEnd, Action: "click", Step: 1, DurationMS: 12.5, PageID: "page-1"},
		},
		Network: []TraceNetworkEntry{{
			RequestID: "r1", Method: "GET", URL: "http://example.test/api?token=[REDACTED]",
			ResourceType: "Fetch", Status: 200, MIMEType: "application/json",
			StartedAt: start.Add(2 * time.Millisecond), DurationMS: 4.5, EncodedDataLength: 12,
		}},
	}
	doc.Summary = doc.SummaryOf()
	return doc
}

func TestTraceDocumentValidateAndSummary(t *testing.T) {
	doc := sampleTraceDocument()
	if err := doc.Validate(); err != nil {
		t.Fatalf("样例 Trace 文档应有效：%v", err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateTraceDocument(data, doc.Summary); err != nil {
		t.Fatalf("ValidateTraceDocument 应通过：%v", err)
	}
	// 摘要不一致
	badSummary := doc.Summary
	badSummary.Steps++
	if err := ValidateTraceDocument(data, badSummary); err == nil {
		t.Fatal("摘要步骤数不一致应被拒绝")
	}
	if err := ValidateTraceDocument([]byte(`{bad`), doc.Summary); err == nil {
		t.Fatal("非法 JSON 应被拒绝")
	}

	badCases := []struct {
		name string
		edit func(*TraceDocument)
	}{
		{"wrong version", func(d *TraceDocument) { d.Version = "9.9" }},
		{"missing creator", func(d *TraceDocument) { d.Creator = TraceCreator{} }},
		{"events seq gap", func(d *TraceDocument) { d.Events[1].Seq = 99 }},
		{"events wrong count", func(d *TraceDocument) { d.Summary.Events++ }},
		{"unknown event type", func(d *TraceDocument) { d.Events[0].Type = "weird" }},
		{"steps index gap", func(d *TraceDocument) { d.Steps[0].Index = 2 }},
		{"summary step mismatch", func(d *TraceDocument) { d.Summary.Steps = 0 }},
		{"bad screenshot path", func(d *TraceDocument) { d.Steps[0].Screenshot = "../escape.png" }},
		{"abs dom path", func(d *TraceDocument) { d.Steps[0].DOMFile = "/abs/dom.html" }},
		{"backslash dom path", func(d *TraceDocument) { d.Steps[0].DOMFile = `steps\dom.html` }},
		{"network wrong count", func(d *TraceDocument) { d.Summary.Network = 0 }},
		{"negative network duration", func(d *TraceDocument) { d.Network[0].DurationMS = -1 }},
		{"summary negative dropped", func(d *TraceDocument) { d.Summary.DroppedEvents = -1 }},
		{"negative step duration", func(d *TraceDocument) { d.Steps[0].DurationMS = -1 }},
		{"negative console count", func(d *TraceDocument) { d.Steps[0].ConsoleCount = -1 }},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			cp := doc
			cp.Steps = append([]TraceStep(nil), doc.Steps...)
			cp.Events = append([]TraceEvent(nil), doc.Events...)
			cp.Network = append([]TraceNetworkEntry(nil), doc.Network...)
			cp.Summary = doc.Summary
			tc.edit(&cp)
			if err := cp.Validate(); err == nil {
				t.Fatalf("非法 Trace 文档（%s）应校验失败：%+v", tc.name, cp.Summary)
			}
		})
	}
}

func TestTraceExportOptionsAndResultValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		opt  TraceExportOptions
		ok   bool
	}{
		{"ok", TraceExportOptions{Path: "out/trace.zip"}, true},
		{"empty", TraceExportOptions{}, false},
		{"space", TraceExportOptions{Path: "   "}, false},
		{"nul", TraceExportOptions{Path: "a\x00.zip"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.opt.Normalize()
			if tc.ok && err != nil {
				t.Fatalf("应通过：%v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("应被拒绝")
			}
			if err := tc.opt.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate 结果不一致：%v", err)
			}
		})
	}

	path := filepath.Join(t.TempDir(), "trace.zip")
	rec, err := NewFileArtifact(ArtifactTrace, path, 456, strings.Repeat("AB", 32))
	if err != nil {
		t.Fatal(err)
	}
	summary := sampleTraceDocument().Summary
	res := TraceResult{Path: path, Size: 456, SHA256: rec.SHA256, Artifact: rec, Summary: summary}
	if err := res.Validate(); err != nil {
		t.Fatalf("有效 TraceResult 应通过：%v", err)
	}
	bad := []TraceResult{
		{Path: path, Size: 0, SHA256: rec.SHA256, Artifact: rec, Summary: summary},
		{Path: path, Size: 456, SHA256: strings.ToUpper(rec.SHA256), Artifact: rec, Summary: summary},
		{Path: path, Size: 457, SHA256: rec.SHA256, Artifact: rec, Summary: summary},
		{Path: path, Size: 456, SHA256: rec.SHA256, Artifact: ArtifactRecord{}, Summary: summary},
		{Path: "relative.zip", Size: 456, SHA256: rec.SHA256, Artifact: rec, Summary: summary},
		{Path: path, Size: 456, SHA256: rec.SHA256, Artifact: rec, Summary: TraceSummary{Events: -1}},
	}
	for i, r := range bad {
		if err := r.Validate(); err == nil {
			t.Fatalf("非法 TraceResult #%d 应被拒绝：%+v", i, r)
		}
	}
}
