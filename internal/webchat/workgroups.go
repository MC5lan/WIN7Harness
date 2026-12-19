//go:build windows

package webchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

// workGroup 是一条"分组"：名字 + 绑定的工作目录。
// 截图里 WorkBuddy 的分组是按项目/目录分任务，这里把同样的概念落到本机工作区。
type workGroup struct {
	Name    string `json:"name"`
	WorkDir string `json:"workdir"`
}

type workGroupFile struct {
	Version int         `json:"version"`
	Groups  []workGroup `json:"groups"`
	Current string      `json:"current,omitempty"`
	// 用户显式删光分组后不要再自动重建默认分组，否则看起来「怎么删都删不掉」。
	DefaultDismissed bool `json:"default_dismissed,omitempty"`
}

const workGroupVersion = 1

func workGroupsPath() string {
	return filepath.Join(core.LocalDataDir(), "workgroups.json")
}

func loadWorkGroups() workGroupFile {
	f := workGroupFile{Version: workGroupVersion}
	data, err := os.ReadFile(workGroupsPath())
	if err != nil {
		return f
	}
	if err := json.Unmarshal(data, &f); err != nil {
		core.Logf("webchat: 分组文件解析失败，已忽略：%v", err)
		return workGroupFile{Version: workGroupVersion}
	}
	out := workGroupFile{Version: workGroupVersion, Current: strings.TrimSpace(f.Current), DefaultDismissed: f.DefaultDismissed}
	for _, g := range f.Groups {
		name := strings.TrimSpace(g.Name)
		dir := strings.TrimSpace(g.WorkDir)
		if name == "" || dir == "" {
			continue
		}
		out.Groups = append(out.Groups, workGroup{Name: name, WorkDir: dir})
	}
	if out.find(out.Current) == nil {
		out.Current = ""
	}
	return out
}

func saveWorkGroups(f workGroupFile) error {
	f.Version = workGroupVersion
	clean := make([]workGroup, 0, len(f.Groups))
	for _, g := range f.Groups {
		if strings.TrimSpace(g.Name) != "" && strings.TrimSpace(g.WorkDir) != "" {
			clean = append(clean, g)
		}
	}
	f.Groups = clean
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(workGroupsPath(), data, 0o600)
}

func (f workGroupFile) find(name string) *workGroup {
	name = strings.TrimSpace(name)
	for i := range f.Groups {
		if strings.EqualFold(f.Groups[i].Name, name) {
			return &f.Groups[i]
		}
	}
	return nil
}

// workGroupsView 首次使用时把当前工作目录登记为默认分组，
// 这样老用户升级后也能立刻看到"分组"入口，而不用手动建第一个。
func (b *Backend) workGroupsView() map[string]interface{} {
	f := loadWorkGroups()
	if len(f.Groups) == 0 && !f.DefaultDismissed && strings.TrimSpace(b.workDir) != "" {
		name := filepath.Base(filepath.Clean(b.workDir))
		if name == "." || name == string(filepath.Separator) || name == "" {
			name = "默认"
		}
		f.Groups = []workGroup{{Name: name, WorkDir: b.workDir}}
		f.Current = name
		_ = saveWorkGroups(f)
	}
	groups := make([]map[string]interface{}, 0, len(f.Groups))
	for _, g := range f.Groups {
		groups = append(groups, map[string]interface{}{
			"name": g.Name, "workdir": g.WorkDir, "current": g.Name == f.Current,
		})
	}
	return map[string]interface{}{
		"groups": groups, "current": f.Current, "workdir": b.workDir,
	}
}

func (b *Backend) workGroupAdd(name, dir string) (map[string]interface{}, error) {
	name = normalizeSessionGroup(name)
	if name == "" {
		return nil, errors.New("分组名不能为空")
	}
	abs, err := cleanGroupDir(dir)
	if err != nil {
		return nil, err
	}
	f := loadWorkGroups()
	found := false
	for i := range f.Groups {
		if strings.EqualFold(f.Groups[i].Name, name) {
			f.Groups[i].WorkDir = abs
			found = true
			break
		}
	}
	if !found {
		f.Groups = append(f.Groups, workGroup{Name: name, WorkDir: abs})
	}
	if err := saveWorkGroups(f); err != nil {
		return nil, err
	}
	core.Logf("webchat: work group added name=%s dir=%s", name, abs)
	return b.state(), nil
}

func (b *Backend) workGroupRemove(name string) (map[string]interface{}, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("缺少分组名")
	}
	f := loadWorkGroups()
	kept := make([]workGroup, 0, len(f.Groups))
	removed := false
	for _, g := range f.Groups {
		if strings.EqualFold(g.Name, name) {
			removed = true
			continue
		}
		kept = append(kept, g)
	}
	if !removed {
		return b.state(), nil
	}
	f.Groups = kept
	f.DefaultDismissed = true
	if strings.EqualFold(f.Current, name) {
		f.Current = ""
	}
	if err := saveWorkGroups(f); err != nil {
		return nil, err
	}
	// 会话的归属也一并清掉，否则 UI 会从 sessions 里把「幽灵分组」重新渲染出来。
	// list() 只有摘要，必须按 ID 加载完整记录再改字段保存，避免清空历史。
	for _, meta := range b.store.list() {
		if !strings.EqualFold(meta.Group, name) {
			continue
		}
		rec, err := b.store.load(meta.ID)
		if err != nil {
			return nil, err
		}
		rec.Group = ""
		if err := b.store.save(rec); err != nil {
			return nil, err
		}
	}
	b.sessionMu.Lock()
	if b.session != nil && strings.EqualFold(b.session.Group, name) {
		b.session.Group = ""
	}
	b.sessionMu.Unlock()
	b.dispatch("sessionsChanged", b.sessionsView())
	core.Logf("webchat: work group removed name=%s", name)
	return b.state(), nil
}

// workGroupSwitch 切换到指定工作区分组及其最近一条会话（无会话则在该分组新建空白会话），
// 绝不修改原会话的归属分组；移动会话需通过右键菜单的 sessionGroup 显式完成。
func (b *Backend) workGroupSwitch(name string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务")
	}
	_ = b.saveCurrent()
	name = normalizeSessionGroup(name)
	if name == "" || name == "未分组" {
		return nil, errors.New("缺少分组名")
	}
	f := loadWorkGroups()
	canonical := name
	if g := f.find(name); g != nil {
		canonical = g.Name
		f.Current = canonical
		if err := saveWorkGroups(f); err != nil {
			return nil, err
		}
		if err := b.switchWorkDir(g.WorkDir); err != nil {
			return nil, err
		}
	}
	if cur := b.activeSession(); cur != nil && !cur.Archived && strings.EqualFold(strings.TrimSpace(cur.Group), canonical) {
		return b.state(), nil
	}
	for _, c := range b.store.list() {
		if !c.Archived && strings.EqualFold(strings.TrimSpace(c.Group), canonical) {
			return b.selectSession(c.ID)
		}
	}
	return b.createOrReuseSession(canonical)
}

// syncCurrentGroupWorkDir 让设置页改的工作目录同步到当前分组，
// 避免"设置里改了目录，切一次分组又被旧路径拉回去"。
func (b *Backend) syncCurrentGroupWorkDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	f := loadWorkGroups()
	if len(f.Groups) == 0 {
		name := filepath.Base(filepath.Clean(dir))
		if name == "." || name == string(filepath.Separator) || name == "" {
			name = "默认"
		}
		f.Groups = []workGroup{{Name: name, WorkDir: dir}}
		f.Current = name
		_ = saveWorkGroups(f)
		return
	}
	name := strings.TrimSpace(f.Current)
	if name == "" {
		name = f.Groups[0].Name
		f.Current = name
	}
	for i := range f.Groups {
		if strings.EqualFold(f.Groups[i].Name, name) {
			f.Groups[i].WorkDir = dir
			break
		}
	}
	_ = saveWorkGroups(f)
}

func cleanGroupDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("请选择工作目录")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("工作目录不存在或不是目录：%s", abs)
	}
	if err := core.ValidateWorkDir(abs); err != nil {
		return "", err
	}
	return abs, nil
}

// switchWorkDir 切换后端当前工作区并重建引擎；调用方负责保证当前没有生成任务。
// 同名同目录时不重复重建，避免白白打断会话。
func (b *Backend) switchWorkDir(dir string) error {
	abs, err := cleanGroupDir(dir)
	if err != nil {
		return err
	}
	if strings.EqualFold(filepath.Clean(abs), filepath.Clean(b.workDir)) {
		return nil
	}
	_ = b.saveCurrent()
	b.cfg.WorkDir = abs
	b.workDir = abs
	if err := b.cfg.Save(); err != nil {
		return err
	}
	core.PublishConfig(b.cfg)
	return b.startEngine(b.activeSession())
}
