//go:build !windows

package page

import "os"

// publishPDFTemp 用同目录硬链接原子发布且不覆盖已有目标；临时文件由调用方清理。
func publishPDFTemp(tempPath, finalPath string) error {
	return os.Link(tempPath, finalPath)
}
