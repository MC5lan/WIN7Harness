package common

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
)

// OOXML 文档本质是 ZIP 容器，可能来自用户或模型生成的内容：
// 单条目和整份文档都要设上限，避免压缩炸弹把 32 位进程的内存吃光。
const (
	MaxOfficeEntryBytes int64 = 64 << 20  // 单个部件上限 64 MB
	MaxOfficeTotalBytes int64 = 256 << 20 // 整份文档解压总量 256 MB
)

// ZipBudget 在解析一份文档时累计已解压字节数。
type ZipBudget struct{ left int64 }

func NewZipBudget() *ZipBudget { return &ZipBudget{left: MaxOfficeTotalBytes} }

// ReadEntry 读取一个 ZIP 条目；超过单条目或整份文档上限时返回错误。
func (b *ZipBudget) ReadEntry(f *zip.File) ([]byte, error) {
	if f == nil {
		return nil, errors.New("空的 ZIP 条目")
	}
	if f.UncompressedSize64 > uint64(MaxOfficeEntryBytes) {
		return nil, fmt.Errorf("ZIP 条目过大：%s", f.Name)
	}
	limit := int64(f.UncompressedSize64)
	if limit <= 0 || limit > MaxOfficeEntryBytes {
		limit = MaxOfficeEntryBytes
	}
	if limit > b.left {
		limit = b.left
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("文档解压总量超过 %d MB 上限", MaxOfficeTotalBytes>>20)
	}
	b.left -= int64(len(data))
	return data, nil
}
