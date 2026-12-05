// Package tokenizer 是随仓库分发的 DeepSeek V4.1 BPE tokenizer 的薄封装。
// 底层实现与 tokenizer.json 来自 dsr-go（MIT），见 UPSTREAM_LICENSE / UPSTREAM_NOTICE。
package tokenizer

import (
	_ "embed"
	"sync"
)

//go:embed tokenizer.json
var vocabJSON []byte

var (
	once     sync.Once
	built    *Tokenizer
	buildErr error
)

// New 返回内置 tokenizer；词表只解析一次。
func New() (*Tokenizer, error) {
	once.Do(func() { built, buildErr = LoadBytes(vocabJSON) })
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
