// Package tokenizer 是随仓库分发的 DeepSeek V4.1 BPE tokenizer 的薄封装。
// 底层实现来自 dsr-go（MIT），词表随包内嵌，见 UPSTREAM_LICENSE / UPSTREAM_NOTICE。
package tokenizer

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"sync"
)

// 词表以 gzip 入库（约 6.1 MiB → 1.8 MiB），避免仓库里放一个 6 MB 的纯文本。
// 需要重新生成时：gzip -9 -c tokenizer.json > tokenizer.json.gz
//
//go:embed tokenizer.json.gz
var vocabGzip []byte

var (
	once     sync.Once
	built    *Tokenizer
	buildErr error
)

// vocabJSON 解压内置词表。
func vocabJSON() ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(vocabGzip))
	if err != nil {
		return nil, fmt.Errorf("tokenizer: open embedded vocabulary: %w", err)
	}
	defer zr.Close()
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("tokenizer: decompress embedded vocabulary: %w", err)
	}
	return data, nil
}

// New 返回内置 tokenizer；词表只解压、解析一次。
func New() (*Tokenizer, error) {
	once.Do(func() {
		data, err := vocabJSON()
		if err != nil {
			buildErr = err
			return
		}
		built, buildErr = LoadBytes(data)
	})
	return built, buildErr
}

// Count 返回文本的 token 数，实现 agent.Tokenizer 接口。
// 编码失败时返回 -1，调用方应回退到估算。
func (t *Tokenizer) Count(s string) int {
	if t == nil {
		return -1
	}
	ids, err := t.EncodeIDs(s)
	if err != nil {
		return -1
	}
	return len(ids)
}

// Count 是 New() 后计数的便捷函数。
func Count(s string) int {
	t, err := New()
	if err != nil || t == nil {
		return -1
	}
	return t.Count(s)
}
