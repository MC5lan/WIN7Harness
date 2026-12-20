//go:build !windows

package ocr

import (
	"errors"
	"image"
)

// Probe 在非 Windows 平台恒为不可用。
func Probe() Status { return Status{Reason: "OCR 仅支持 Windows"} }

// Recognize 在非 Windows 平台返回错误。
func Recognize(img image.Image) ([]Line, error) {
	return nil, errors.New("OCR 仅支持 Windows")
}
