package core

import (
	"path/filepath"
	"strings"
	"sync"
)

// 进程内按路径串行化写入。
//
// 多会话并行时两个引擎可能同时写同一个文件：各自先读、再算 diff、再原子替换，
// 后写者会静默覆盖先写者。OpenCode 也在 edit/write 工具上用同样粒度的信号量；
// 这里把锁放进原子写入口，覆盖 write_file / edit_file / apply_patch / Office 等
// 所有走 WriteFileAtomic 的路径。
var pathLocks sync.Map // map[string]*sync.Mutex

func lockPath(path string) func() {
	key, err := filepath.Abs(path)
	if err != nil {
		key = path
	}
	key = strings.ToLower(filepath.Clean(key))
	v, _ := pathLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
