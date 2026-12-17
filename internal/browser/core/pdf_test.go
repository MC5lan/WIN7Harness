package core

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func TestPDFOptionsNormalizeDefaultsAndValidation(t *testing.T) {
	opt := PDFOptions{Path: filepath.Join(t.TempDir(), "out.pdf")}
	norm, err := opt.Normalize()
	if err != nil {
		t.Fatalf("默认 PDF 选项应有效：%v", err)
	}
	if norm.PaperWidth != DefaultPDFPaperWidthInches || norm.PaperHeight != DefaultPDFPaperHeightInches {
		t.Fatalf("默认纸张=%vx%v，期望 %vx%v", norm.PaperWidth, norm.PaperHeight, DefaultPDFPaperWidthInches, DefaultPDFPaperHeightInches)
	}
	if norm.MarginTop != 0 || norm.MarginBottom != 0 || norm.MarginLeft != 0 || norm.MarginRight != 0 {
		t.Fatalf("默认边距应保持 0：%+v", norm)
	}

	full := PDFOptions{
		Path: "out/doc.pdf", PaperWidth: 5.83, PaperHeight: 8.27,
		MarginTop: 0.1, MarginBottom: 0.2, MarginLeft: 0.3, MarginRight: 0.4,
		PrintBackground: true, DisplayHeaderFooter: true,
		HeaderTemplate: "<span>H</span>", FooterTemplate: "<span>F</span>", PageRanges: "2-3",
	}
	got, err := full.Normalize()
	if err != nil || got != full {
		t.Fatalf("显式选项不应被改写：got=%+v err=%v", got, err)
	}

	bad := []struct {
		name string
		opt  PDFOptions
	}{
		{"empty path", PDFOptions{}},
		{"space path", PDFOptions{Path: "   "}},
		{"nul path", PDFOptions{Path: "out\x00.pdf"}},
		{"negative paper width", PDFOptions{Path: "a.pdf", PaperWidth: -1}},
		{"nan paper height", PDFOptions{Path: "a.pdf", PaperHeight: math.NaN()}},
		{"inf paper width", PDFOptions{Path: "a.pdf", PaperWidth: math.Inf(1)}},
		{"negative margin", PDFOptions{Path: "a.pdf", MarginTop: -0.1}},
		{"nan margin", PDFOptions{Path: "a.pdf", MarginLeft: math.NaN()}},
		{"inf margin", PDFOptions{Path: "a.pdf", MarginRight: math.Inf(1)}},
		{"nul page ranges", PDFOptions{Path: "a.pdf", PageRanges: "1\x00"}},
		{"nul header", PDFOptions{Path: "a.pdf", HeaderTemplate: "\x00"}},
		{"nul footer", PDFOptions{Path: "a.pdf", FooterTemplate: "\x00"}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.opt.Normalize(); err == nil {
				t.Fatal("非法选项应被拒绝")
			}
			if err := tc.opt.Validate(); err == nil {
				t.Fatal("Validate 应拒绝非法选项")
			}
		})
	}
}

func TestPDFResultValidateAndCapability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.pdf")
	sha := strings.Repeat("AB", 32)
	record, err := NewFileArtifact(ArtifactPDF, path, 123, sha)
	if err != nil {
		t.Fatal(err)
	}
	res := PDFResult{Path: path, Size: 123, SHA256: record.SHA256, Artifact: record}
	if err := res.Validate(); err != nil {
		t.Fatalf("有效 PDF 结果被拒绝：%v", err)
	}
	withUpload := record
	withUpload.Upload = &UploadSnapshot{}
	bad := []PDFResult{
		{Path: path, Size: 0, SHA256: record.SHA256, Artifact: record},
		{Path: path, Size: 123, SHA256: strings.ToUpper(record.SHA256), Artifact: record},
		{Path: path, Size: 124, SHA256: record.SHA256, Artifact: record},
		{Path: path, Size: 123, SHA256: record.SHA256, Artifact: ArtifactRecord{}},
		{Path: path, Size: 123, SHA256: record.SHA256, Artifact: withUpload},
		{Path: "relative.pdf", Size: 123, SHA256: record.SHA256, Artifact: record},
	}
	for i, r := range bad {
		if err := r.Validate(); err == nil {
			t.Fatalf("非法 PDF 结果 #%d 应被拒绝：%+v", i, r)
		}
	}

	if !CapabilitiesM3.Has(CapabilityPDF) || !CapabilitiesM3.Has(CapabilityFileUpload) {
		t.Fatalf("CapabilitiesM3 缺少 M3 能力位：%b", CapabilitiesM3)
	}
	var none Capability
	if none.Has(CapabilityPDF) {
		t.Fatal("零值不应声明 PDF 能力")
	}
	if !(CapabilitiesM2 | CapabilityFileUpload).Has(CapabilityFileUpload) ||
		(CapabilitiesM2 | CapabilityFileUpload).Has(CapabilityPDF) {
		t.Fatal("仅声明上传不应被误判为声明 PDF")
	}
}

func TestPDFErrorsStructured(t *testing.T) {
	invalid := NewInvalidPDF("pdf", "bad options")
	if invalid.Code() != CodeInvalidPDF || !IsCode(invalid, CodeInvalidPDF) {
		t.Fatalf("invalid_pdf 错误码不符：%v", invalid)
	}
	failed := NewPDFFailed("pdf", "stream failed", nil)
	if failed.Code() != CodePDFFailed || !IsCode(failed, CodePDFFailed) {
		t.Fatalf("pdf_failed 错误码不符：%v", failed)
	}
}
