package tools

import "win7harness/internal/coreutil"

// childEnv 保留 tools 包内的调用点；实现统一放在 coreutil，
// 供 LSP 等不能 import tools 的子进程启动路径复用。
func childEnv() []string { return coreutil.ChildEnv() }
