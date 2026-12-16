package tools

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadImageRejectsOversizedDimensionsBeforeDecode(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "huge.png")
	// 最小 PNG 头：签名 + IHDR 宽高；CRC/后续数据故意不完整。
	// 只要 width*height 超限，必须在解码前拒绝。
	b := make([]byte, 33)
	copy(b, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	binary.BigEndian.PutUint32(b[16:20], 100000)
	binary.BigEndian.PutUint32(b[20:24], 100000)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runReadImage(&Context{WorkDir: dir}, map[string]interface{}{"path": "huge.png"})
	if err == nil || !strings.Contains(err.Error(), "尺寸过大") {
		t.Fatalf("超大尺寸图片应在解码前拒绝，实际：%v", err)
	}
}
