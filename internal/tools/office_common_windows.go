//go:build windows

package tools

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"win7harness/internal/win32"
)

func runOfficeScript(ctx *Context, scriptBody string, payload interface{}, timeout time.Duration) (string, error) {
	if ctx != nil && strings.EqualFold(strings.TrimSpace(ctx.SandboxMode), "low") {
		return "", fmt.Errorf("当前子进程沙箱为 low（Low IL），无法调用本机 Word/Visio COM 自动化；请在「设置 → 权限与安全」切换为 restricted 或 off")
	}
	if sid, ok := win32.CurrentSessionID(); ok && sid == 0 {
		return "", fmt.Errorf("当前进程运行在 Windows Session 0（非交互服务会话），MS Office/WPS COM 无法在 Session 0 安全弹窗或渲染；请在交互式桌面会话运行，或直接使用纯 Go 生成能力")
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	if timeout > 300*time.Second {
		timeout = 300 * time.Second
	}

	tmpDir, err := os.MkdirTemp("", "win7h-office-*")
	if err != nil {
		return "", fmt.Errorf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	xmlPath := filepath.Join(tmpDir, "job.xml")
	psPath := filepath.Join(tmpDir, "run.ps1")
	outPath := filepath.Join(tmpDir, "out.txt")
	pidPath := filepath.Join(tmpDir, "com_pid.txt")

	xmlBytes, err := xml.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化 XML 任务失败: %v", err)
	}
	if err := os.WriteFile(xmlPath, append([]byte(xml.Header), xmlBytes...), 0o600); err != nil {
		return "", fmt.Errorf("写入 XML 失败: %v", err)
	}

	// Win7 PowerShell 2.0 需要 UTF-8 BOM 才能正确解析脚本中的中文常量。
	psBytes := append([]byte{0xEF, 0xBB, 0xBF}, []byte(scriptBody)...)
	if err := os.WriteFile(psPath, psBytes, 0o600); err != nil {
		return "", fmt.Errorf("写入 PowerShell 脚本失败: %v", err)
	}

	parent := context.Background()
	if ctx != nil && ctx.Ctx != nil {
		parent = ctx.Ctx
	}
	runCtx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass",
		"-File", psPath, xmlPath, outPath, pidPath,
	)
	cmd.Env = childEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	var stderrBuf, stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	runErr := cmd.Run()
	outData, _ := os.ReadFile(outPath)
	outText := strings.TrimSpace(strings.TrimPrefix(string(outData), "\xEF\xBB\xBF"))

	if runCtx.Err() != nil {
		if cmd.Process != nil {
			killProcessTree(cmd.Process.Pid)
		}
		killRecordedCOMPids(pidPath)
	}

	if runCtx.Err() == context.DeadlineExceeded {
		detail := outText
		if detail == "" {
			detail = strings.TrimSpace(decodeConsoleText(stderrBuf.String()))
		}
		if detail == "" {
			detail = strings.TrimSpace(decodeConsoleText(stdoutBuf.String()))
		}
		if detail != "" {
			return "", fmt.Errorf("Office COM 执行超时（>%s）：%s", timeout, tailString(detail, 1500))
		}
		return "", fmt.Errorf("Office COM 执行超时（>%s）", timeout)
	}
	if runErr != nil {
		errMsg := outText
		if errMsg == "" {
			errMsg = strings.TrimSpace(decodeConsoleText(stderrBuf.String()))
		}
		if errMsg == "" {
			errMsg = strings.TrimSpace(decodeConsoleText(stdoutBuf.String()))
		}
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		return "", fmt.Errorf("Office COM 执行失败: %s", errMsg)
	}
	return outText, nil
}

// killRecordedCOMPids terminates only the newly spawned Office/WPS COM PIDs
// recorded by the PowerShell helper, never touching unrelated user documents.
func killRecordedCOMPids(pidPath string) {
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	for _, ln := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln = strings.TrimSpace(strings.TrimPrefix(ln, "\xEF\xBB\xBF"))
		if ln == "" {
			continue
		}
		if pid, perr := strconv.Atoi(ln); perr == nil && pid > 0 {
			killProcessTree(pid)
		}
	}
}
