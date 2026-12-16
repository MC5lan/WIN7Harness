package agent

import (
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
)

// progressTracker 检测“同一工具 + 同一参数 + 同一输出”的重复调用。
//
// 这和 failureTracker 不同：failureTracker 处理“反复失败”，这里处理
// “调用成功但没有任何新产物”。例如模型连续三次 read_file 同一个文件、
// 输出一模一样，或者反复写同一段内容；继续重复只会烧 token。
type progressTracker struct {
	mu      sync.Mutex
	key     string
	outHash uint64
	n       int
}

// observe 记录一次成功调用的输出，返回需要回灌给模型的警告。
// 同一调用+同一输出连续出现第 2 次开始警告；不阻断执行。
func (p *progressTracker) observe(name, args, out string) string {
	if p == nil || strings.HasPrefix(strings.TrimSpace(out), "错误：") {
		return ""
	}
	key := name + "|" + argFingerprint(args)
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.TrimSpace(out)))
	sum := h.Sum64()

	p.mu.Lock()
	if p.key == key && p.outHash == sum {
		p.n++
	} else {
		p.key, p.outHash, p.n = key, sum, 1
	}
	n := p.n
	p.mu.Unlock()

	if n < 2 {
		return ""
	}
	return fmt.Sprintf("[无进展警告] 第 %d 次以完全相同的参数调用 %s，输出也没有变化。继续重复不会产生新结果；请先检查现状，换参数/工具，或把完成情况告诉用户。", n, name)
}

func (p *progressTracker) reset() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.key, p.outHash, p.n = "", 0, 0
	p.mu.Unlock()
}
