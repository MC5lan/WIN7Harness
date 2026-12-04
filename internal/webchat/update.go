//go:build windows

package webchat

import (
	"errors"
	"os"
	"strings"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/update"
)

// scheduleUpdateHealth 在新进程启动后写入更新健康标记。
// 替换脚本会在启动新版本前删掉旧标记；这里延迟几秒再写，
// 让“窗口已创建、页面已加载、引擎已初始化”成为健康条件。
func scheduleUpdateHealth(delay time.Duration) {
	time.AfterFunc(delay, func() {
		if err := update.MarkUpdateHealthy(); err != nil {
			core.Logf("webchat: 更新健康标记写入失败: %v", err)
		}
	})
}

func (b *Backend) loadUpdate() (*update.UpdateCheck, bool, error) {
	if b.cfg == nil {
		return nil, false, errors.New("配置未加载")
	}
	return update.CheckUpdateAny(core.Version, b.cfg.UpdateSource, b.cfg.UpdateRepo, b.cfg.UpdateURL, update.HTTPFetcher)
}

func (b *Backend) stagedUpdatePath() string {
	b.updateMu.Lock()
	defer b.updateMu.Unlock()
	if strings.TrimSpace(b.stagedUpdate) != "" {
		if _, err := os.Stat(b.stagedUpdate); err == nil {
			return b.stagedUpdate
		}
	}
	if p := update.PendingUpdateExe(update.UpdatesDir()); p != "" {
		if _, err := os.Stat(p); err == nil {
			b.stagedUpdate = p
			return p
		}
	}
	return ""
}

func (b *Backend) checkUpdate() map[string]interface{} {
	uc, newer, err := b.loadUpdate()
	out := map[string]interface{}{
		"newer":                newer,
		"error":                "",
		"version":              "",
		"notes":                "",
		"page_url":             "",
		"staged":               false,
		"install_dir_writable": update.InstallDirWritable(),
	}
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	b.updateMu.Lock()
	b.lastUpdate = uc
	b.updateMu.Unlock()
	if uc != nil {
		out["version"] = uc.Version
		out["notes"] = uc.Notes
		out["page_url"] = uc.PageURL
	}
	out["staged"] = b.stagedUpdatePath() != ""
	return out
}

func (b *Backend) downloadUpdate() (map[string]interface{}, error) {
	uc, newer, err := b.loadUpdate()
	if err != nil {
		return nil, err
	}
	if !newer || uc == nil {
		return nil, errors.New("当前已经是最新版本")
	}
	if !update.InstallDirWritable() {
		return nil, errors.New("当前程序目录不可写（通常是“所有用户”安装或只读介质）；请使用新版安装包升级")
	}
	f := uc.File
	if strings.TrimSpace(f.URL) == "" || strings.TrimSpace(f.SHA256) == "" {
		return nil, errors.New("更新源没有当前架构的安装包或 SHA256")
	}
	dir := update.UpdatesDir()
	if err := update.PrepareUpdate(dir); err != nil {
		return nil, err
	}
	newExe, err := update.DownloadUpdate(f, core.RuntimeArch(), update.HTTPFetcher)
	if err != nil {
		return nil, err
	}
	if want := update.ExeArchOfSelf(); want != "" {
		if err := update.CheckUpdateArch(newExe, want); err != nil {
			return nil, err
		}
	}
	if err := update.StageUpdate(dir, newExe); err != nil {
		return nil, err
	}
	b.updateMu.Lock()
	b.lastUpdate = uc
	b.stagedUpdate = newExe
	b.updateMu.Unlock()
	core.Logf("webchat: update staged version=%s path=%s", uc.Version, newExe)
	return map[string]interface{}{
		"ready":   true,
		"version": uc.Version,
		"path":    newExe,
		"notes":   uc.Notes,
	}, nil
}

func (b *Backend) installUpdate() (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再安装更新")
	}
	if !update.InstallDirWritable() {
		return nil, errors.New("当前程序目录不可写；请使用新版安装包升级")
	}
	newExe := b.stagedUpdatePath()
	if newExe == "" {
		return nil, errors.New("没有已下载的更新包，请先下载更新")
	}
	want := update.ExeArchOfSelf()
	if want == "" {
		want = core.RuntimeArch()
	}
	if err := update.CheckUpdateArch(newExe, want); err != nil {
		return nil, err
	}
	exe, err := update.SelfExePath()
	if err != nil {
		return nil, err
	}
	script, err := update.WriteApplyScript(update.UpdatesDir(), update.ApplyScript(exe, newExe, true))
	if err != nil {
		return nil, err
	}
	if err := update.LaunchApply(script); err != nil {
		return nil, err
	}
	core.Logf("webchat: update installer launched: %s", script)
	// Let the binding return before closing the WebView window. The apply
	// script waits for this process to exit, replaces the exe and relaunches.
	core.SafeGo("webchat:update-quit", func() {
		time.Sleep(700 * time.Millisecond)
		if b.w != nil {
			b.w.Destroy()
		}
	})
	return map[string]interface{}{"installing": true, "script": script}, nil
}
