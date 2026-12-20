// Package ocr 提供可选的本地屏幕 OCR（PP-OCRv3 det + rec + ONNX Runtime）。
package ocr

// Line 是一条 OCR 识别结果（坐标为输入图像像素坐标，原点左上角）。
type Line struct {
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// Status 描述 OCR 资产探测结果。
type Status struct {
	Available bool
	Dir       string
	Reason    string
}
