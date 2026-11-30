package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// maxTrackedFile 是参与内容指纹的文件上限。read_file 本身限制 8MB，
// 超过这个大小的文件只比较大小与 mtime，避免为一次编辑扫描大文件。
const maxTrackedFile = 8 << 20

// fileStamp 是模型“最后一次读到/写到”某个文件时的状态快照。
type fileStamp struct {
	size int64
	mod  int64 // UnixNano
	hash string
}

// ReadTracker 记录本会话内模型读过/写过的文件，用于写前 stale 校验。
// 只在同一个 Engine 内共享；子代理各自持有独立实例，互不误伤。
type ReadTracker struct {
	mu   sync.Mutex
	seen map[string]fileStamp
}

// NewReadTracker 创建一个空的文件状态跟踪器。
func NewReadTracker() *ReadTracker {
	return &ReadTracker{seen: map[string]fileStamp{}}
}

// Reset 清空跟踪状态（切换/新建会话时调用）。
func (r *ReadTracker) Reset() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.seen = map[string]fileStamp{}
	r.mu.Unlock()
}

// trackKey 统一路径比较口径：Windows 大小写不敏感，且统一 Clean。
func trackKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// noteRead 记录文件当前状态。读取失败/目录/超大文件时不记录，绝不阻塞读操作。
func (r *ReadTracker) noteRead(p string) {
	if r == nil {
		return
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return
	}
	stamp := fileStamp{size: st.Size(), mod: st.ModTime().UnixNano()}
	if st.Size() <= maxTrackedFile {
		if h, err := hashFile(p); err == nil {
			stamp.hash = h
		}
	}
	r.mu.Lock()
	if r.seen == nil {
		r.seen = map[string]fileStamp{}
	}
	r.seen[trackKey(p)] = stamp
	r.mu.Unlock()
}

// forget 删除单个文件的跟踪记录（删除文件后调用）。
func (r *ReadTracker) forget(p string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.seen, trackKey(p))
	r.mu.Unlock()
}

// changed 判断文件相对最后一次记录是否已变化。未跟踪的文件返回 false。
func (r *ReadTracker) changed(p string) (bool, string) {
	if r == nil {
		return false, ""
	}
	r.mu.Lock()
	before, ok := r.seen[trackKey(p)]
	r.mu.Unlock()
	if !ok {
		return false, ""
	}

	st, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return true, "文件已被删除或改名"
		}
		return true, "无法确认当前状态：" + err.Error()
	}
	if st.IsDir() {
		return true, "路径已经变成目录"
	}
	if st.Size() != before.size {
		return true, fmt.Sprintf("大小已变化（%d → %d 字节）", before.size, st.Size())
	}
	// 有内容指纹时以指纹为准：外部编辑器“原样保存”只改 mtime，
	// 内容没变就不该打断模型；真正的内容变化（即使大小/mtime 相同）仍会被抓到。
	if before.hash != "" {
		now, err := hashFile(p)
		if err != nil {
			return true, "无法重新计算内容指纹：" + err.Error()
		}
		if now != before.hash {
			return true, "内容指纹已变化（大小与修改时间未变）"
		}
		return false, ""
	}
	if st.ModTime().UnixNano() != before.mod {
		return true, "修改时间已变化"
	}
	return false, ""
}

// noteRead / forgetRead / guardStale 是给各工具使用的空值安全封装。
func noteRead(ctx *Context, p string) {
	if ctx != nil && ctx.Reads != nil {
		ctx.Reads.noteRead(p)
	}
}

func forgetRead(ctx *Context, p string) {
	if ctx != nil && ctx.Reads != nil {
		ctx.Reads.forget(p)
	}
}

// guardStale 在写盘前检查“模型读完之后文件是否被外部改过”。
//
// 未跟踪的文件保持旧行为（不强制先读），避免破坏 write_file 新建/覆盖工作流；
// 只有读过、且状态已变的文件才拦。没有确认通道时 fail-closed；
// 有确认通道时让用户决定是否覆盖外部修改。
func guardStale(ctx *Context, p, action string) error {
	if ctx == nil || ctx.Reads == nil {
		return nil
	}
	changed, detail := ctx.Reads.changed(p)
	if !changed {
		return nil
	}
	msg := fmt.Sprintf("%s 在读取后已变化：%s。", p, detail)
	if ctx.Confirm == nil {
		return fmt.Errorf("%s当前没有确认通道，已拒绝%s。请先 read_file 重新读取最新内容再重试。", msg, action)
	}
	if !ctx.Confirm("文件已被外部修改", msg+"\n\n继续"+action+"会覆盖或丢弃外部修改。是否继续？") {
		return fmt.Errorf("用户拒绝%s：%s（读取后已变化）", action, p)
	}
	// 用户已明确接受当前内容：把基线刷到“刚确认的版本”。
	// 这样紧接着的写前二次检查不会为同一个变化重复弹窗；
	// 但确认之后又被改动的，仍会被第二次检查拦住。
	ctx.Reads.noteRead(p)
	return nil
}
