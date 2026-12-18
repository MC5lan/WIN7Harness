//go:build windows

package webchat

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"win7harness/internal/browser"
	"win7harness/internal/core"
	"win7harness/internal/mcp"
	"win7harness/internal/session"
	"win7harness/internal/skills"
	"win7harness/internal/tools"
	"win7harness/internal/win32"
	"win7harness/pkg/plugin"
)

func (b *Backend) mcpTemplates() []map[string]interface{} {
	list := mcp.Catalog()
	out := make([]map[string]interface{}, 0, len(list))
	for _, t := range list {
		params := make([]map[string]interface{}, 0, len(t.Params))
		for _, p := range t.Params {
			params = append(params, map[string]interface{}{
				"key": p.Key, "prompt": p.Prompt, "required": p.Required,
				"env": p.Env, "sensitive": p.Sensitive,
			})
		}
		out = append(out, map[string]interface{}{
			"id": t.ID, "name": t.Name, "desc": t.Desc,
			"needs": t.Needs, "net": t.Net, "params": params,
			"installed": mcp.Installed(b.cfg.MCPServers, t.ID),
		})
	}
	return out
}

func (b *Backend) installMCP(id string, vals map[string]string) (map[string]interface{}, error) {
	tpl, ok := mcp.FindTemplate(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	if mcp.Installed(b.cfg.MCPServers, tpl.ID) {
		return nil, errors.New("该 MCP 模板已经安装")
	}
	spec, err := tpl.Build(vals)
	if err != nil {
		return nil, err
	}
	if err := b.saveCurrent(); err != nil {
		return nil, err
	}
	b.cfg.MCPServers = append(b.cfg.MCPServers, spec)
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	b.bootMCP(true)
	if b.eng != nil {
		if err := b.startEngine(b.activeSession()); err != nil {
			return nil, err
		}
	}
	return b.extensions(), nil
}

func (b *Backend) workspace() map[string]interface{} {
	entries, err := os.ReadDir(b.workDir)
	items := make([]map[string]interface{}, 0, len(entries))
	if err == nil {
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for i, e := range entries {
			if i >= 200 {
				break
			}
			info, _ := e.Info()
			size := int64(0)
			mod := time.Time{}
			if info != nil {
				size = info.Size()
				mod = info.ModTime()
			}
			items = append(items, map[string]interface{}{
				"name": e.Name(), "dir": e.IsDir(), "size": size,
				"mod": mod.Format("01-02 15:04"),
			})
		}
	}
	gitOK := false
	gitText := ""
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", b.workDir, "status", "--short", "--branch")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if out, gerr := cmd.CombinedOutput(); gerr == nil {
		gitOK = true
		gitText = strings.TrimSpace(string(out))
	}
	return map[string]interface{}{
		"workdir":   b.workDir,
		"exists":    err == nil,
		"is_unc":    core.IsUNCPath(b.workDir),
		"entries":   items,
		"git_ok":    gitOK,
		"git":       gitText,
		"config":    core.ConfigPath(),
		"snapshots": b.snapshotsView(30),
	}
}

func (b *Backend) snapshotsView(limit int) []map[string]interface{} {
	list := session.ListSnapshots(limit)
	out := make([]map[string]interface{}, 0, len(list))
	for _, s := range list {
		out = append(out, map[string]interface{}{
			"id":       s.ID,
			"path":     s.Path,
			"existed":  s.Existed,
			"at":       s.At,
			"size":     s.Size,
			"oversize": s.Oversize,
		})
	}
	return out
}

func (b *Backend) undoSnapshot(id string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再回滚快照")
	}
	res, err := session.RestoreSnapshotByID(id)
	if err != nil {
		return nil, err
	}
	w := b.workspace()
	action := "已恢复原文件内容"
	if !res.Existed {
		action = "已删除新建文件"
	}
	w["undo_msg"] = action + "：" + res.Path
	return w, nil
}

func (b *Backend) extensions() map[string]interface{} {
	sk := skills.ScanMetaAll(b.workDir)
	skillItems := make([]map[string]interface{}, 0, len(sk))
	for _, s := range sk {
		skillItems = append(skillItems, map[string]interface{}{
			"name": s.Name, "desc": s.Desc, "scope": s.Scope,
			"category": s.Category, "readonly": s.ReadOnly, "enabled": !s.Disabled,
		})
	}
	agents, agentWarn := core.LoadAgentDefs(b.workDir)
	agentItems := make([]map[string]interface{}, 0, len(agents))
	for _, a := range agents {
		agentItems = append(agentItems, map[string]interface{}{
			"name": a.Name, "desc": a.Description, "tools": strings.Join(a.Tools, ", "), "model": a.Model,
		})
	}
	statuses := mcp.Statuses()
	mcpStatus := make([]map[string]interface{}, 0, len(statuses))
	for _, s := range statuses {
		mcpStatus = append(mcpStatus, map[string]interface{}{
			"name": s.Name, "tools": s.Tools, "alive": s.Alive, "err": s.Err,
		})
	}
	configured := make([]map[string]interface{}, 0, len(b.cfg.MCPServers))
	for _, s := range b.cfg.MCPServers {
		configured = append(configured, map[string]interface{}{
			"name": s.Name, "target": s.Target(), "enabled": s.Enabled, "remote": s.IsRemote(),
		})
	}
	devices := core.LoadDevices(core.DevicesPath()).List()
	deviceItems := make([]map[string]interface{}, 0, len(devices))
	now := time.Now()
	for _, d := range devices {
		deviceItems = append(deviceItems, map[string]interface{}{
			"name": d.Name, "created": d.CreatedAt.Format("01-02 15:04"),
			"last": d.LastSeen.Format("01-02 15:04"), "expired": d.Expired(now),
		})
	}
	userMem := len(core.LoadUserMemory())
	return map[string]interface{}{
		"skills": skillItems, "agents": agentItems, "agent_warn": agentWarn,
		"mcp_status": mcpStatus, "mcp_config": configured, "devices": deviceItems,
		"memory":          len(core.LoadMemory(b.workDir)) + userMem,
		"user_memory":     userMem,
		"plugins":         b.pluginView()["installed"],
		"plugin_warning":  plugin.SandboxWarning,
		"plugin_market":   b.pluginMarketCached(),
		"plugin_services": b.pluginServiceList(),
	}
}

func (b *Backend) automation() map[string]interface{} {
	sched := core.LoadSchedules(core.SchedulesPath())
	schedItems := make([]map[string]interface{}, 0, len(sched.Items))
	for _, s := range sched.Items {
		if s == nil {
			continue
		}
		schedItems = append(schedItems, map[string]interface{}{
			"id": s.ID, "prompt": s.Prompt, "enabled": s.Enabled, "workdir": s.WorkDir,
			"output_dir": s.OutputDir,
			"when":       scheduleWhen(*s), "next": s.NextRun.Format("01-02 15:04"),
			"last": s.LastRun.Format("01-02 15:04"), "runs": s.Runs,
		})
	}
	watch := core.LoadWatches(core.WatchesPath())
	watchItems := make([]map[string]interface{}, 0, len(watch.Items))
	for _, w := range watch.Items {
		if w == nil {
			continue
		}
		watchItems = append(watchItems, map[string]interface{}{
			"id": w.ID, "path": w.Path, "prompt": w.Prompt, "enabled": w.Enabled,
			"fires": w.Fires, "last": w.LastFire.Format("01-02 15:04"),
		})
	}
	bg := tools.BackgroundTasks()
	bgItems := make([]map[string]interface{}, 0, len(bg))
	for _, t := range bg {
		bgItems = append(bgItems, map[string]interface{}{
			"id": t.ID, "cmd": t.Cmdline, "status": t.Status, "done": t.Done,
			"started": t.Started.Format("15:04:05"), "note": t.Note,
		})
	}
	var bcfg core.BrowserConfig
	if b.cfg != nil {
		bcfg = b.cfg.Browser
	}
	bst := browser.Default().Status(bcfg)
	return map[string]interface{}{
		"schedules": schedItems, "watches": watchItems, "background": bgItems,
		"queue":     b.queueItems(),
		"sched_err": sched.LoadErr, "watch_err": watch.LoadErr,
		"runs": b.taskRunView(20), "busy": b.schedActive.Load() > 0,
		"browser": map[string]interface{}{
			"enabled":         bst.Enabled,
			"profile_exists":  bst.ProfileExists,
			"login_open":      bst.LoginOpen,
			"allowed_count":   len(bst.AllowedHosts),
			"engine_detected": bst.EngineDetected,
		},
	}
}

func (b *Backend) queueItems() []map[string]interface{} {
	kv, err := core.OpenKV(core.KVPath())
	if err != nil {
		return nil
	}
	defer kv.Close()
	q := core.NewTaskQueue(64, kv)
	items := q.List()
	out := make([]map[string]interface{}, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]interface{}{
			"id": it.ID, "source": it.Source, "prompt": it.Prompt,
			"note": it.Note, "at": it.At.Format("01-02 15:04:05"),
		})
	}
	return out
}

func (b *Backend) removeQueue(id string) (map[string]interface{}, error) {
	kv, err := core.OpenKV(core.KVPath())
	if err != nil {
		return nil, err
	}
	defer kv.Close()
	q := core.NewTaskQueue(64, kv)
	if !q.Remove(id) {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}

func (b *Backend) clearQueue() (map[string]interface{}, error) {
	kv, err := core.OpenKV(core.KVPath())
	if err != nil {
		return nil, err
	}
	defer kv.Close()
	q := core.NewTaskQueue(64, kv)
	q.Clear()
	return b.automation(), nil
}

func scheduleWhen(s core.Schedule) string {
	return core.FormatScheduleWhen(s)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (b *Backend) notices() map[string]interface{} {
	crashes := core.ListCrashReports(10)
	items := make([]map[string]interface{}, 0, len(crashes))
	for _, p := range crashes {
		size := int64(0)
		mod := time.Time{}
		if st, err := os.Stat(p); err == nil {
			size = st.Size()
			mod = st.ModTime()
		}
		items = append(items, map[string]interface{}{
			"name": filepath.Base(p), "path": p, "size": size,
			"mod": mod.Format("01-02 15:04:05"),
		})
	}
	return map[string]interface{}{
		"startup":       core.StartupWarning(),
		"crashes":       items,
		"config_error":  core.ConfigLoadError(),
		"task_failures": b.taskRuns().failed(5),
	}
}

// exportDiagnostics 生成一键诊断包；includeDump=false 时只带文本报告，
// 避免默认把可能含内存片段的 minidump 发给支持方。
func (b *Backend) exportDiagnostics(includeDump bool) (string, error) {
	opt := core.DefaultDiagOptions()
	opt.IncludeCrash = true
	opt.IncludeCrashDump = includeDump
	p, err := core.ExportDiag("", opt)
	if err != nil {
		return "", err
	}
	// 打开所在目录，用户可以直接拖进 Issue/聊天窗口；打开失败不影响导出结果。
	_ = win32.ShellOpen(filepath.Dir(p))
	return p, nil
}

func (b *Backend) openKnown(kind string) error {
	var path string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "workdir":
		path = b.workDir
	case "config":
		path = core.ConfigPath()
	case "crash":
		path = core.CrashDir()
	case "logs":
		path = core.LogPath()
	case "knowledge":
		path = b.knowledge().root
	case "research":
		path = b.researchStore().root
	default:
		return os.ErrInvalid
	}
	if !win32.ShellOpen(path) {
		return os.ErrNotExist
	}
	return nil
}

// openPath 打开任意已修改文件所在的目录。只允许工作区及已知数据目录内的路径，
// 避免网页侧借这个绑定探测/打开无关目录。
func (b *Backend) openPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return os.ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	allowed := false
	within := func(root string) bool {
		r, err := filepath.Abs(strings.TrimSpace(root))
		if err != nil || strings.TrimSpace(root) == "" {
			return false
		}
		r = filepath.Clean(r)
		return abs == r || strings.HasPrefix(strings.ToLower(abs), strings.ToLower(r)+string(os.PathSeparator))
	}
	if within(b.workDir) {
		allowed = true
	}
	if !allowed {
		for _, p := range []string{core.ConfigPath(), core.LogPath(), core.CrashDir(), b.knowledge().root, b.researchStore().root} {
			if within(p) {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		return os.ErrPermission
	}
	if !win32.ShellOpen(filepath.Dir(abs)) {
		return os.ErrNotExist
	}
	return nil
}

// openExternalURL 用系统默认浏览器打开 http(s) 链接；不接受本地路径或其它协议。
func (b *Backend) openExternalURL(raw string) error {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("只支持 http/https 链接")
	}
	if !win32.ShellOpen(raw) {
		return errors.New("无法打开链接")
	}
	return nil
}

func (b *Backend) browseWorkDir() (string, error) {
	path, ok := win32.BrowseForFolder(0, "选择工作目录", b.workDir)
	if !ok {
		return "", nil
	}
	return path, nil
}

func (b *Backend) browseCA() (string, error) {
	return win32.OpenCertDialog(0, "选择补充根证书"), nil
}

// pickImageFiles 走系统原生选图对话框，拿到图片的真实绝对路径。
// 浏览器拖放拿不到原路径，只能用工作区副本；这里让用户显式选图时可读原图信息。
func (b *Backend) pickImageFiles() ([]string, error) {
	var hwnd win32.HWND
	if b.w != nil {
		hwnd = win32.HWND(uintptr(b.w.Window()))
	}
	return win32.OpenImageDialog(hwnd, "选择本地图片（读取原路径）"), nil
}

func (b *Backend) compare(leftID, rightID string) map[string]interface{} {
	records := b.store.list()
	list := make([]map[string]interface{}, 0, len(records))
	for _, r := range records {
		list = append(list, map[string]interface{}{"id": r.ID, "title": r.Title, "updated": r.Updated.Format("01-02 15:04")})
	}
	active := ""
	if rec := b.activeSession(); rec != nil {
		active = rec.ID
	}
	if leftID == "" {
		leftID = active
	}
	if rightID == "" {
		for _, r := range records {
			if r.ID != leftID {
				rightID = r.ID
				break
			}
		}
	}
	load := func(id string) map[string]interface{} {
		if id == "" {
			return nil
		}
		rec, err := b.store.load(id)
		if err != nil {
			return nil
		}
		return map[string]interface{}{"id": rec.ID, "title": rec.Title, "messages": historyView(rec.Messages)}
	}
	return map[string]interface{}{"sessions": list, "active": active, "left": load(leftID), "right": load(rightID)}
}

func (b *Backend) toggleSchedule(id string, on bool) (map[string]interface{}, error) {
	st := core.LoadSchedules(core.SchedulesPath())
	if _, ok := st.SetEnabled(id, on, time.Now()); !ok {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}

func (b *Backend) removeSchedule(id string) (map[string]interface{}, error) {
	st := core.LoadSchedules(core.SchedulesPath())
	if !st.Remove(id) {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}

func (b *Backend) toggleWatch(id string, on bool) (map[string]interface{}, error) {
	st := core.LoadWatches(core.WatchesPath())
	if _, ok := st.SetEnabled(id, on, time.Now()); !ok {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}

func (b *Backend) removeWatch(id string) (map[string]interface{}, error) {
	st := core.LoadWatches(core.WatchesPath())
	if !st.Remove(id) {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}

func (b *Backend) killBackground(id string) (map[string]interface{}, error) {
	if !tools.KillBackground(id) {
		return nil, os.ErrNotExist
	}
	return b.automation(), nil
}
