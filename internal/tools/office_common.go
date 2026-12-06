package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/session"
)

func prepareOfficeReadPath(ctx *Context, rawPath, action string) (string, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", fmt.Errorf("缺少文件路径")
	}
	p := core.ResolvePath(ctx.WorkDir, rawPath)
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return "", err
	}
	if err := guardRead(ctx, p, action); err != nil {
		return "", err
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("文件不存在: %s", p)
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s 是目录，不能作为文件读取", p)
	}
	return p, nil
}

func prepareOfficeWritePath(ctx *Context, rawPath, defaultExt, label string) (string, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", fmt.Errorf("缺少输出文件路径")
	}
	if defaultExt != "" && filepath.Ext(rawPath) == "" {
		rawPath += defaultExt
	}
	p := core.ResolvePath(ctx.WorkDir, rawPath)
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return "", err
	}
	if err := guardEscapes(ctx, p, label); err != nil {
		return "", err
	}
	if _, err := os.Stat(p); err == nil {
		if !ctx.PreApproved {
			if ctx.Confirm == nil {
				return "", fmt.Errorf("覆盖已有文件需要用户确认：%s", p)
			}
			if !ctx.Confirm("覆盖 Office 文件", fmt.Sprintf("即将覆盖已存在的文件：\n%s\n\n是否继续？（将自动保存修改前快照）", p)) {
				return "", fmt.Errorf("用户取消覆盖 %s", p)
			}
		}
		_ = session.SnapshotFile(p)
	} else if !ctx.PreApproved && ctx.Confirm != nil && core.EscapesWorkDir(ctx.WorkDir, p) {
		if !ctx.Confirm("写入工作区外文件", fmt.Sprintf("即将写入：\n%s\n\n是否继续？", p)) {
			return "", fmt.Errorf("用户取消写入 %s", p)
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", fmt.Errorf("创建输出目录失败: %v", err)
	}
	return p, nil
}
