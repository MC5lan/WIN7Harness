package plugin

import (
	"fmt"
	"sort"
	"strings"

	"win7harness/internal/core"
)

// DepIssue 描述一个依赖解析问题。
type DepIssue struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // missing | version | cycle | conflict | source
	Required string `json:"required,omitempty"`
	Have     string `json:"have,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// DepPlan 是依赖解析结果。
type DepPlan struct {
	// Order 是从底层到顶层的安装顺序（不含根插件）。
	Order []string `json:"order"`
	// Install 是本次需要新安装的依赖。
	Install []string `json:"install"`
	// Versions 是每个依赖解析出的版本。
	Versions map[string]string `json:"versions"`
}

// ResolveDependencies 解析插件依赖（SPEC-009）。
//   - index 为 nil 时只校验已安装依赖；
//   - depsOf 用于取已安装插件的依赖（可为 nil）；
//   - 解析结果稳定：同一输入同一顺序（AC-10）。
func ResolveDependencies(m *Manifest, index *Index, installed map[string]string, depsOf func(string) []Dependency) (*DepPlan, error) {
	if m == nil {
		return nil, &Error{Stage: StageDeps, Err: fmt.Errorf("清单为空")}
	}
	plan := &DepPlan{Versions: map[string]string{}}
	if len(m.Dependencies) == 0 {
		return plan, nil // AC-1
	}
	st := &depState{
		index:     index,
		installed: map[string]string{},
		depsOf:    depsOf,
		plan:      plan,
		resolved:  map[string]string{},
		visiting:  map[string]int{},
		appended:  map[string]bool{},
	}
	for k, v := range installed {
		st.installed[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	deps := append([]Dependency(nil), m.Dependencies...)
	sort.Slice(deps, func(i, j int) bool { return deps[i].ID < deps[j].ID })
	st.visiting[m.ID] = 0
	for _, d := range deps {
		if err := st.visit(m.ID, d, []string{m.ID}); err != nil {
			return nil, err
		}
	}
	if len(st.issues) > 0 {
		msgs := make([]string, 0, len(st.issues))
		for _, is := range st.issues {
			msgs = append(msgs, is.message())
		}
		return nil, &Error{Stage: StageDeps, PluginID: m.ID, Version: m.Version,
			Op: "deps", Err: fmt.Errorf("%s", strings.Join(msgs, "；"))}
	}
	return plan, nil
}

type depState struct {
	index     *Index
	installed map[string]string
	depsOf    func(string) []Dependency
	plan      *DepPlan
	resolved  map[string]string
	visiting  map[string]int
	appended  map[string]bool
	issues    []DepIssue
}

func (s *depState) visit(parent string, d Dependency, path []string) error {
	id := strings.TrimSpace(d.ID)
	rng := strings.TrimSpace(d.Version)
	if rng == "" {
		rng = "*"
	}
	if id == parent {
		return s.cycleErr(append(path, id), id+"/"+rng)
	}
	if idx, ok := s.visiting[id]; ok {
		return s.cycleErr(append(append([]string(nil), path[idx:]...), id), id+"/"+rng)
	}

	version, fromIndex, needInstall, err := s.pickVersion(id, rng)
	if err != nil {
		return err
	}
	if version == "" {
		// issue 已记录；继续处理其他依赖，最后统一报错。
		return nil
	}
	if prev, ok := s.resolved[id]; ok {
		if !matchesRange(prev, rng) {
			s.issues = append(s.issues, DepIssue{
				ID: id, Kind: "conflict", Required: rng, Have: prev,
				Detail: fmt.Sprintf("依赖 %s 已被解析为 %s，但 %s 要求 %s", id, prev, parent, rng),
			})
			return nil
		}
		if !needInstall && s.installed[id] == "" {
			s.installed[id] = version
		}
		return nil
	}

	s.resolved[id] = version
	s.plan.Versions[id] = version
	if needInstall {
		s.plan.Install = append(s.plan.Install, id)
	}

	childDeps := []Dependency(nil)
	if fromIndex != nil {
		childDeps = fromIndex.Dependencies
	} else if s.depsOf != nil {
		childDeps = s.depsOf(id)
	}
	if len(childDeps) > 0 {
		s.visiting[id] = len(path)
		child := append([]Dependency(nil), childDeps...)
		sort.Slice(child, func(i, j int) bool { return child[i].ID < child[j].ID })
		for _, cd := range child {
			if err := s.visit(id, cd, append(path, id)); err != nil {
				return err
			}
		}
		delete(s.visiting, id)
	}
	if !s.appended[id] {
		s.appended[id] = true
		s.plan.Order = append(s.plan.Order, id)
	}
	return nil
}

// pickVersion 决定依赖使用哪个版本：已安装且满足优先，否则从索引选最高满足版本。
func (s *depState) pickVersion(id, rng string) (version string, entry *IndexEntry, needInstall bool, err error) {
	if v, ok := s.installed[id]; ok && v != "" {
		if matchesRange(v, rng) {
			return v, nil, false, nil
		}
		s.issues = append(s.issues, DepIssue{
			ID: id, Kind: "version", Required: rng, Have: v,
			Detail: fmt.Sprintf("已安装 %s %s，不满足要求 %s", id, v, rng),
		})
		return "", nil, false, nil
	}
	if s.index != nil {
		if e, ok := SelectEntry(s.index, id, rng); ok {
			return e.Version, e, true, nil
		}
		// 区分“索引里有这个插件但版本不满足”和“索引里根本没有”。
		var versions []string
		for _, e := range s.index.Entries {
			if e.ID == id {
				versions = append(versions, e.Version)
			}
		}
		if len(versions) > 0 {
			sort.Strings(versions)
			s.issues = append(s.issues, DepIssue{
				ID: id, Kind: "version", Required: rng, Have: strings.Join(versions, ", "),
				Detail: fmt.Sprintf("索引中 %s 的版本（%s）不满足 %s", id, strings.Join(versions, ", "), rng),
			})
			return "", nil, false, nil
		}
		s.issues = append(s.issues, DepIssue{
			ID: id, Kind: "missing", Required: rng,
			Detail: fmt.Sprintf("缺少依赖 %s %s（当前索引源没有该插件，可在市场一键安装或检查来源）", id, rng),
		})
		return "", nil, false, nil
	}
	s.issues = append(s.issues, DepIssue{
		ID: id, Kind: "missing", Required: rng,
		Detail: fmt.Sprintf("缺少依赖 %s %s（可在市场一键安装）", id, rng),
	})
	return "", nil, false, nil
}

func (s *depState) cycleErr(path []string, edge string) error {
	return &Error{Stage: StageDeps, Op: "deps",
		Err: fmt.Errorf("循环依赖：%s", strings.Join(path, " → "))}
}

func (is DepIssue) message() string {
	if is.Detail != "" {
		return is.Detail
	}
	switch is.Kind {
	case "version":
		return fmt.Sprintf("依赖 %s 需要 %s，当前 %s", is.ID, is.Required, is.Have)
	default:
		return fmt.Sprintf("缺少依赖 %s %s", is.ID, is.Required)
	}
}

// CheckUninstallGuard 在卸载前检查是否被其他插件依赖（AC-7）。
func CheckUninstallGuard(cfg *core.Config, id string) error {
	if cfg == nil {
		return &Error{Stage: StageDeps, Op: "uninstall", Err: fmt.Errorf("配置未加载")}
	}
	id = strings.TrimSpace(id)
	var dependents []string
	for _, rec := range cfg.Plugins {
		if rec.ID == id {
			continue
		}
		m, err := ManifestFor(rec)
		if err != nil {
			continue
		}
		for _, d := range m.Dependencies {
			if strings.TrimSpace(d.ID) == id {
				dependents = append(dependents, rec.ID)
				break
			}
		}
	}
	if len(dependents) > 0 {
		sort.Strings(dependents)
		return &Error{Stage: StageDeps, PluginID: id, Op: "uninstall",
			Err: fmt.Errorf("插件 %s 被 %s 依赖，请先卸载依赖它的插件",
				id, strings.Join(dependents, "、"))}
	}
	return nil
}

// CheckUpgradeDependents 升级被依赖插件前，确认所有依赖者范围仍满足（AC-8）。
func CheckUpgradeDependents(cfg *core.Config, id, newVersion string) error {
	if cfg == nil {
		return &Error{Stage: StageDeps, Op: "upgrade", Err: fmt.Errorf("配置未加载")}
	}
	id = strings.TrimSpace(id)
	type broken struct{ plugin, required string }
	var bad []broken
	for _, rec := range cfg.Plugins {
		if rec.ID == id {
			continue
		}
		m, err := ManifestFor(rec)
		if err != nil {
			continue
		}
		for _, d := range m.Dependencies {
			if strings.TrimSpace(d.ID) != id {
				continue
			}
			if !matchesRange(newVersion, d.Version) {
				bad = append(bad, broken{plugin: rec.ID, required: d.Version})
			}
		}
	}
	if len(bad) > 0 {
		parts := make([]string, 0, len(bad))
		for _, b := range bad {
			parts = append(parts, fmt.Sprintf("%s 要求 %s", b.plugin, b.required))
		}
		sort.Strings(parts)
		return &Error{Stage: StageDeps, PluginID: id, Version: newVersion, Op: "upgrade",
			Err: fmt.Errorf("升级会破坏依赖：%s", strings.Join(parts, "；"))}
	}
	return nil
}
