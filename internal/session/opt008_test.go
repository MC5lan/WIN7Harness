package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// BenchmarkSessionIndexCacheUpdate 测量长会话目录中反复更新最新会话时的
// 索引路径。缓存只保留 limit*4 个候选；基准故意让最新文件 mtime 每轮变化，
// 以覆盖“摘要失效 + 缓存原子写”而不是单纯的缓存命中。
func BenchmarkSessionIndexCacheUpdate(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 500; i++ {
		id := fmt.Sprintf("%016x", i+1)
		conv := map[string]interface{}{
			"v": 1,
			"conv": map[string]interface{}{
				"id": id, "title": "benchmark",
				"at":   "2026-11-16T10:00:00+08:00",
				"msgs": []map[string]interface{}{{"role": "user", "text": "x", "at": "2026-11-16T10:00:00+08:00"}},
			},
		}
		body, err := json.Marshal(conv)
		if err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), body, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := SessionIndex(dir, 10); err != nil {
		b.Fatal(err)
	}
	latest := filepath.Join(dir, fmt.Sprintf("%016x.json", 500))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// mtime 变化使该条摘要必须重新解析并触发缓存更新。
		t := time.Now().Add(time.Duration(i+1) * time.Nanosecond)
		if err := os.Chtimes(latest, t, t); err != nil {
			b.Fatal(err)
		}
		if _, err := SessionIndex(dir, 10); err != nil {
			b.Fatal(err)
		}
	}
}
