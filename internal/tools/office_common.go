package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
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
	if ctx != nil && strings.EqualFold(strings.TrimSpace(ctx.SandboxMode), "low") {
		// Low IL 下连纯 Go 落盘也不应绕过沙箱承诺（原来的 guard 只在 COM 前检查）。
		return "", fmt.Errorf("当前子进程沙箱为 low（Low IL），无法写入 Office 文件；请在「设置 → 权限与安全」切换为 restricted 或 off")
	}
	if defaultExt != "" {
		ext := filepath.Ext(rawPath)
		if ext == "" {
			rawPath += defaultExt
		} else if !strings.EqualFold(ext, defaultExt) && defaultExt != ".png" && defaultExt != ".svg" {
			// 把 .docx 字节写进 .txt 会得到「创建成功但打不开」的假成功。
			// 图片导出是例外：defaultExt=.png 时允许用户改 .svg/.pdf。
			return "", fmt.Errorf("%s 需要 %s 文件，当前扩展名是 %s；请改用 %s 路径", label, defaultExt, ext, defaultExt)
		}
	}
	p := core.ResolvePath(ctx.WorkDir, rawPath)
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return "", err
	}
	if core.IsForbiddenPath(p) {
		return "", fmt.Errorf("%s 的目标属于系统保护目录，已拒绝：%s", label, p)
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
		_ = snapshotFile(ctx, p)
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
