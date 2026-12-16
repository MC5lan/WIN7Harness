//go:build windows

package page

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// existingComponentName 用 Win32 文件系统结果返回已存在组件的真实长名称。
func existingComponentName(path string) string {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	var data syscall.Win32finddata
	h, err := syscall.FindFirstFile(ptr, &data)
	if err != nil {
		return ""
	}
	syscall.FindClose(h)
	return syscall.UTF16ToString(data.FileName[:])
}

// normalizeExistingPath 把已存在组件的 8.3 短名和大小写归一为真实长名；
// 调用方已通过 Lstat 排除最终组件为符号链接/目录联接的情况。
func normalizeExistingPath(path string) string {
	clean := filepath.Clean(path)
	name := existingComponentName(clean)
	if name == "" {
		return clean
	}
	return filepath.Join(filepath.Dir(clean), name)
}

// normalizeExistingPathTree 逐段归一已存在路径的长名称与大小写。某一级因 ACL
// 暂时不可查询时保留该级原文并继续归一后续组件，用于受限环境下的根路径兜底。
func normalizeExistingPathTree(path string) string {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return clean
	}
	vol := filepath.VolumeName(clean)
	anchor := vol + string(os.PathSeparator)
	if len(vol) == 2 && vol[1] == ':' {
		anchor = strings.ToUpper(vol[:1]) + vol[1:] + string(os.PathSeparator)
	}
	cur := anchor
	for _, part := range splitPathParts(clean[len(vol):]) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		if name := existingComponentName(cur); name != "" {
			cur = filepath.Join(filepath.Dir(cur), name)
		}
	}
	return filepath.Clean(cur)
}
