package mcp

// WASM 插件的写前备份 → 会话 /undo 快照导入。
// wasm-host 子进程把每次 write_file 的前态写进固定 undo 目录的 manifest：
//   time \t kind(overwrite|new) \t path \t size \t backupName
// 父进程在每次 MCP tools/call 前后按 manifest 偏移取本次新增条目，
// 每个路径取首条作为调用前状态导入 session 快照（覆盖→原内容，新建→撤销时删除）。
// 目前宿主进程与 session 无直接通道，因此由调用包装层做导入。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"win7harness/internal/core"
	"win7harness/internal/session"
	"win7harness/internal/tools"
)

var (
	wasmUndoMu    sync.Mutex
	wasmUndoLocks = map[string]*sync.Mutex{}
)

func lockWasmUndo(server string) func() {
	wasmUndoMu.Lock()
	m := wasmUndoLocks[server]
	if m == nil {
		m = &sync.Mutex{}
		wasmUndoLocks[server] = m
	}
	wasmUndoMu.Unlock()
	m.Lock()
	return m.Unlock
}

// wasmUndoDirFromArgs 从 wasm-host 启动参数里取 --undo-dir；非 WASM 插件返回空。
func wasmUndoDirFromArgs(args []string) string {
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], "--undo-dir="); ok {
			return strings.TrimSpace(v)
		}
		if args[i] == "--undo-dir" && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
	}
	return ""
}

func wasmManifestSize(dir string) int64 {
	st, err := os.Stat(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		return 0
	}
	return st.Size()
}

type wasmUndoEntry struct {
	kind string
	path string
	name string
}

func readWasmUndoEntries(dir string, offset int64) ([]wasmUndoEntry, []string) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		return nil, nil
	}
	if offset < 0 || offset > int64(len(data)) {
		offset = 0
	}
	var entries []wasmUndoEntry
	var files []string
	for _, line := range strings.Split(string(data[offset:]), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		switch len(parts) {
		case 5: // time, kind, path, size, backup
			if parts[1] != "overwrite" && parts[1] != "new" {
				continue
			}
			e := wasmUndoEntry{kind: parts[1], path: parts[2], name: parts[4]}
			entries = append(entries, e)
			if e.kind == "overwrite" && e.name != "" && e.name != "-" {
				files = append(files, e.name)
			}
		case 4: // 兼容旧格式：time, path, size, backup（视为 overwrite）
			e := wasmUndoEntry{kind: "overwrite", path: parts[1], name: parts[3]}
			entries = append(entries, e)
			if e.name != "" && e.name != "-" {
				files = append(files, e.name)
			}
		}
	}
	return entries, files
}

func importWasmUndo(ctx *tools.Context, dir string, offset int64) {
	entries, files := readWasmUndoEntries(dir, offset)
	if len(entries) == 0 {
		return
	}
	conv := ""
	if ctx != nil {
		conv = strings.TrimSpace(ctx.SessionID)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.path == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(e.path))
		if seen[key] {
			continue
		}
		seen[key] = true
		var err error
		if e.kind == "new" {
			err = session.SnapshotNewFileFor(conv, e.path)
		} else {
			if e.name == "" || e.name == "-" {
				continue
			}
			err = session.SnapshotBackupFor(conv, e.path, filepath.Join(dir, e.name))
		}
		if err != nil {
			core.Logf("mcp: WASM 写前备份导入 /undo 失败（%s）：%v", e.path, err)
		}
	}
	for _, name := range files {
		_ = os.Remove(filepath.Join(dir, name))
	}
	if err := os.Truncate(filepath.Join(dir, "manifest.txt"), 0); err != nil && !os.IsNotExist(err) {
		core.Logf("mcp: 清理 WASM undo manifest 失败：%v", err)
	}
}

// callMCPToolWithWasmUndo 串行化同一 WASM 插件的调用，并在调用结束后把本次
// 新增的写前备份导入会话快照。非 WASM 插件直接透传。
func callMCPToolWithWasmUndo(cli *Client, server, mcpName, undoDir string, ctx *tools.Context, tctx context.Context, args map[string]interface{}) (string, error) {
	if undoDir == "" {
		return cli.CallToolContext(tctx, mcpName, args)
	}
	unlock := lockWasmUndo(server)
	defer unlock()
	offset := wasmManifestSize(undoDir)
	out, err := cli.CallToolContext(tctx, mcpName, args)
	importWasmUndo(ctx, undoDir, offset)
	return out, err
}
