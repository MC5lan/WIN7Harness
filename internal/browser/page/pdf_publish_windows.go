//go:build windows

package page

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// publishPDFTemp 使用 MoveFileW（不带替换标志）在同一目录内原子发布临时文件；
// 目标已存在时失败，不覆盖用户已有文件。
func publishPDFTemp(tempPath, finalPath string) error {
	from, err := syscall.UTF16PtrFromString(windowsExtendedPath(tempPath))
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(windowsExtendedPath(finalPath))
	if err != nil {
		return err
	}
	if err := syscall.MoveFile(from, to); err != nil {
		if errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ERROR_ALREADY_EXISTS) ||
			errors.Is(err, syscall.ERROR_FILE_EXISTS) {
			return os.ErrExist
		}
		return err
	}
	return nil
}

// windowsExtendedPath 把已规范化的绝对路径转为 Win32 扩展长度形式。
// Windows 7 不会自动处理超长路径；os 包内部会补 \\?\ 前缀，直接调用 syscall
// 时必须复用同样的规则，否则可在 os 中创建的长路径会在 MoveFileW 阶段失败。
func windowsExtendedPath(path string) string {
	if path == "" || strings.HasPrefix(path, `\\?\`) ||
		strings.HasPrefix(path, `\??\`) || strings.HasPrefix(path, `\\.\`) {
		return path
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return path
	}
	if strings.HasPrefix(clean, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(clean, `\\`)
	}
	return `\\?\` + clean
}
