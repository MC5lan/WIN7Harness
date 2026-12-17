package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	// DefaultPDFPaperWidthInches 是未指定纸张宽度时采用的 Letter 宽度（英寸）。
	DefaultPDFPaperWidthInches = 8.5
	// DefaultPDFPaperHeightInches 是未指定纸张高度时采用的 Letter 高度（英寸）。
	DefaultPDFPaperHeightInches = 11.0
)

// PDFOptions 是一次页面打印并落盘的参数。
//
// 纸张和边距单位均为英寸；PaperWidth/PaperHeight 为 0 时使用默认 Letter
// （8.5×11），边距为 0 表示没有边距。所有字段都会按规范化后的值显式传给
// Page.printToPDF，保证相同输入产生可复现的协议参数。
type PDFOptions struct {
	// Path 是白名单目录内的输出路径；相对路径相对主白名单根解析。
	Path string `json:"path"`
	// FrameID 仅用于审计归因，为空时使用页面主 frame。
	FrameID             string  `json:"frame_id,omitempty"`
	PaperWidth          float64 `json:"paper_width,omitempty"`
	PaperHeight         float64 `json:"paper_height,omitempty"`
	MarginTop           float64 `json:"margin_top,omitempty"`
	MarginBottom        float64 `json:"margin_bottom,omitempty"`
	MarginLeft          float64 `json:"margin_left,omitempty"`
	MarginRight         float64 `json:"margin_right,omitempty"`
	PrintBackground     bool    `json:"print_background,omitempty"`
	DisplayHeaderFooter bool    `json:"display_header_footer,omitempty"`
	HeaderTemplate      string  `json:"header_template,omitempty"`
	FooterTemplate      string  `json:"footer_template,omitempty"`
	PageRanges          string  `json:"page_ranges,omitempty"`
}

// Normalize 补齐纸张默认值并校验数值/输入约束，返回可直接透传的副本。
func (o PDFOptions) Normalize() (PDFOptions, error) {
	if strings.TrimSpace(o.Path) == "" {
		return PDFOptions{}, errors.New("PDF 输出路径不能为空")
	}
	if strings.ContainsRune(o.Path, 0) || strings.ContainsRune(o.PageRanges, 0) ||
		strings.ContainsRune(o.HeaderTemplate, 0) || strings.ContainsRune(o.FooterTemplate, 0) {
		return PDFOptions{}, errors.New("PDF 选项包含非法空字符")
	}
	if o.PaperWidth == 0 {
		o.PaperWidth = DefaultPDFPaperWidthInches
	}
	if o.PaperHeight == 0 {
		o.PaperHeight = DefaultPDFPaperHeightInches
	}
	if err := validatePositivePDFNumber("PaperWidth", o.PaperWidth); err != nil {
		return PDFOptions{}, err
	}
	if err := validatePositivePDFNumber("PaperHeight", o.PaperHeight); err != nil {
		return PDFOptions{}, err
	}
	margins := []struct {
		name  string
		value float64
	}{
		{"MarginTop", o.MarginTop},
		{"MarginBottom", o.MarginBottom},
		{"MarginLeft", o.MarginLeft},
		{"MarginRight", o.MarginRight},
	}
	for _, margin := range margins {
		if err := validateNonNegativePDFNumber(margin.name, margin.value); err != nil {
			return PDFOptions{}, err
		}
	}
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o PDFOptions) Validate() error {
	_, err := o.Normalize()
	return err
}

func validatePositivePDFNumber(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return fmt.Errorf("%s 必须为正的有限数值", name)
	}
	return nil
}

func validateNonNegativePDFNumber(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return fmt.Errorf("%s 必须为非负的有限数值", name)
	}
	return nil
}

// PDFResult 是落盘并校验完成的 PDF 产物记录。
type PDFResult struct {
	Path     string         `json:"path"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256"`
	Artifact ArtifactRecord `json:"artifact"`
}

// Validate 校验 PDF 结果字段与统一产物记录的一致性。
func (r PDFResult) Validate() error {
	if r.Size <= 0 {
		return errors.New("PDF 字节数必须大于 0")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("PDF 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactPDF, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 {
		return errors.New("PDF SHA256 必须是统一的小写十六进制字符串")
	}
	if r.Artifact != artifact {
		return errors.New("PDF 结果与产物记录不一致")
	}
	return nil
}

// PDFPrinter 是 M3 PDF 打印能力的可选 Page 扩展接口。
//
// 保持既有 Page 接口签名不变：调用方对 core.Page 做类型断言后使用。
type PDFPrinter interface {
	PrintToPDF(ctx context.Context, opt PDFOptions) (PDFResult, error)
}
