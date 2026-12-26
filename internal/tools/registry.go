// Package tools 实现 Harness 的本地工具集（读写文件、检索、执行命令等）。
// 工具定义同时用于 LLM function calling 与界面展示。
package tools

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// Context 工具运行上下文。
type Context struct {
	WorkDir string
	// Ctx 是可取消的任务上下文（可空）。设置后，
	// runShell 在外部取消时会终止整棵进程树，而不是让构建/测试在后台空转——
	// "用户点了停止"意味着杀进程，而不是停止等待。
	Ctx context.Context
	// Confirm 在执行高风险操作前询问用户，返回 false 表示拒绝。
	Confirm func(title, detail string) bool
	// ConfirmDiff 是带行号与 hunk 边界的差分确认，返回被接受的 hunk 下标。
	// nil 表示拒绝；空切片表示全部拒绝；长度等于传入 hunk 数表示全部接受。
	// 未注入时所有差分确认退化为 Confirm(title, 纯文本 diff)。
	ConfirmDiff func(title, path string, hunks []core.DiffHunk, allowPartial bool) []int
	// Progress 上报一行进度文本（显示在界面工具卡片里）。
	Progress func(string)
	// Spawn 派发子 Agent，由 agent 包注入；子 Agent 上下文里为 nil。
	Spawn func(prompt, desc string, readOnly bool) (string, error)
	// SpawnNamed 用工作区里定义好的自定义子代理（.harness/agents/*.md）派生任务。
	SpawnNamed func(def *core.AgentDef, prompt, desc string, readOnly bool) (string, error)
	// SpawnBatch 在隔离副本里并行执行多个写子任务并合并结果；
	// 为 nil 时 task 工具对写子任务退化为串行。
	SpawnBatch func(tasks []BatchTask) (string, error)
	// MaxSubTasks 一次批量派发的子任务上限，0 表示用默认值。
	MaxSubTasks int
	// HistoryDir 历史会话目录，history_search 用它做跨会话检索；空则回落到 core.SessionsDir()。
	HistoryDir string
	// SubTaskMaxChars 单个子任务返回结论的字数上限，0 表示用默认值。
	SubTaskMaxChars int
	// PreApproved 为 true 表示上层权限策略已就本次调用获得用户批准，
	// 工具内部的二次确认应跳过，避免同一个操作连弹两个框。
	PreApproved bool
	// Agents 为工作区自定义子代理定义，task 工具用它解析 agent 参数。
	Agents []core.AgentDef
	// SkillLoaded / MarkSkillLoaded 让 skill_use 具备会话级去重：
	// 同一技能第二次调用只回一句“已加载”，不再把正文重复塞进上下文。
	SkillLoaded     func(name string) bool
	MarkSkillLoaded func(name string)
	// LoadTool 由引擎注入：core profile 下按需把扩展工具加入下一轮工具定义。
	// 返回 false 表示当前模式/白名单不允许加载。
	LoadTool func(name string) bool
	// Reads 跟踪本会话读过/写过的文件，写前做 stale 校验；nil 表示不启用。
	// 由 Engine 注入并在会话重置时清空，子代理各自独立。
	Reads *ReadTracker
	// SandboxMode 子进程沙箱：off / restricted / low；空等于 off。
	SandboxMode string
	// SessionID 当前工具调用所属会话；快照按会话隔离，避免多会话并行时串账。
	SessionID string
}

// Result 工具执行结果。
type Result struct {
	Output string
	// Display 为 true 时以卡片形式重点展示（如 todo 列表、文件预览）。
	Display bool
	Title   string
	// Trust 标记结果来源：system / user / project / model-notes / external。
	// 空值由工具元数据补齐；外部内容统一作为不可信资料注入。
	Trust string
	// Detail 是只给界面看的结构化细节（例如 edit_file/apply_patch 的差异），
	// 不进入模型上下文，避免为了展示 diff 再重复喂几 KB。
	Detail string
	// FailureArtifacts 是失败时附带的证据 JSON（如浏览器失败截图路径）。
	// 只有工具返回 error 时才会被 agent 合并进错误文本，成功路径忽略。
	FailureArtifacts string
}

// Effect 描述工具对系统的影响面。权限、计划模式、并行与自动验证都从这里推导，
// 不再靠 ReadOnly 一个布尔值猜测。
type Effect uint8

const (
	EffectRead         Effect = 1 << iota // 读取工作区/网络/历史
	EffectWrite                           // 修改工作区文件
	EffectExec                            // 启动子进程/执行项目代码
	EffectNetwork                         // 主动联网
	EffectHarnessState                    // 修改 Harness 自身状态（待办、记忆、基线等）
)

// Tool 一个工具定义。
type Tool struct {
	Name   string
	Desc   string
	Schema string
	Run    func(ctx *Context, args map[string]interface{}) (Result, error)

	// 以下字段由 defaultToolMeta 在注册时补齐；动态工具（MCP）单独赋值。
	Category     string // filesystem / exec / analysis / network / memory / skills / agent ...
	Effects      Effect // 影响面；0 时按 ReadOnly 回退推断
	ReadOnly     bool   // 兼容旧调用：是否只读；新代码优先看 Effects
	ParallelSafe bool   // 是否可与其他只读工具并行
	Trust        string // system / external ...
	MaxOutput    int    // 0 = 用全局预算
	Hidden       bool   // 不进入常规工具清单（保留给内部工具）
	Core         bool   // core profile 是否保留
}

var (
	registry   []Tool
	registryMu sync.RWMutex
	// registryRev 在工具新增/替换/卸载时递增，供上层缓存工具定义。
	registryRev uint64
)

// 工具元数据：集中一处维护只读/并行/分类，避免 agent/batch.go 与 registry.go
// 各有一份白名单，改一处漏一处。
var defaultToolMeta = map[string]Tool{
	"read_file":            {Category: "filesystem", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"write_file":           {Category: "filesystem", Effects: EffectWrite, Trust: "system", Core: true},
	"edit_file":            {Category: "filesystem", Effects: EffectWrite, Trust: "system", Core: true},
	"delete_path":          {Category: "filesystem", Effects: EffectWrite, Trust: "system", Core: true},
	"apply_patch":          {Category: "filesystem", Effects: EffectWrite, Trust: "system", Core: true},
	"list_dir":             {Category: "filesystem", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"glob":                 {Category: "filesystem", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"grep":                 {Category: "filesystem", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"todo_write":           {Category: "plan", Effects: EffectHarnessState, ReadOnly: true, Trust: "system", Core: true},
	"run_command":          {Category: "exec", Effects: EffectWrite | EffectExec, Trust: "system", Core: true},
	"run_tests":            {Category: "exec", Effects: EffectWrite | EffectExec, Trust: "system", Core: true},
	"window_list":          {Category: "exec", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "system"},
	"send_keys":            {Category: "exec", Effects: EffectWrite | EffectExec, Trust: "system"},
	"desktop_screenshot":   {Category: "desktop", Effects: EffectRead, ReadOnly: true, Trust: "system"},
	"desktop_mouse":        {Category: "desktop", Effects: EffectExec, Trust: "system"},
	"desktop_window":       {Category: "desktop", Effects: EffectExec, Trust: "system"},
	"desktop_clipboard":    {Category: "desktop", Effects: EffectRead, Trust: "external"},
	"desktop_uia":          {Category: "desktop", Effects: EffectRead | EffectExec, Trust: "external"},
	"desktop_batch":        {Category: "desktop", Effects: EffectExec, Trust: "external"},
	"diagnostics":          {Category: "analysis", Effects: EffectRead | EffectExec, Trust: "project"},
	"lsp":                  {Category: "analysis", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project"},
	"code_search":          {Category: "analysis", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"calls":                {Category: "analysis", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project"},
	"repo_map":             {Category: "analysis", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project", Core: true},
	"toolchain":            {Category: "analysis", Effects: EffectRead | EffectExec, Trust: "system"},
	"datatable":            {Category: "analysis", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project"},
	"word_doc":             {Category: "office", Effects: EffectRead | EffectWrite | EffectExec, Trust: "project"},
	"excel_sheet":          {Category: "office", Effects: EffectRead | EffectWrite | EffectExec, Trust: "project"},
	"ppt_deck":             {Category: "office", Effects: EffectRead | EffectWrite | EffectExec, Trust: "project"},
	"visio_draw":           {Category: "office", Effects: EffectRead | EffectWrite | EffectExec, Trust: "project"},
	"quality":              {Category: "analysis", Effects: EffectRead | EffectWrite | EffectExec | EffectHarnessState, Trust: "project"},
	"read_image":           {Category: "multimodal", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "project"},
	"read_artifact":        {Category: "filesystem", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "external", Core: true},
	"web_fetch":            {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, ParallelSafe: true, Trust: "external"},
	"web_search":           {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, ParallelSafe: true, Trust: "external"},
	"browser_open":         {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_observe":      {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_act":          {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_tabs":         {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_close":        {Category: "network", Effects: EffectRead, ReadOnly: true, Trust: "system"},
	"browser_export_table": {Category: "network", Effects: EffectRead | EffectWrite, ReadOnly: false, Trust: "project"},
	"browser_downloads":    {Category: "network", Effects: EffectRead | EffectWrite, ReadOnly: false, Trust: "project"},
	"browser_har":          {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_network":      {Category: "network", Effects: EffectRead | EffectNetwork | EffectExec, ReadOnly: false, Trust: "external"},
	"browser_context":      {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_find":         {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_expect":       {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: true, Trust: "external"},
	"browser_upload":       {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_download":     {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: false, Trust: "project"},
	"browser_pdf":          {Category: "network", Effects: EffectRead | EffectWrite | EffectNetwork, ReadOnly: false, Trust: "project"},
	"browser_storage":      {Category: "network", Effects: EffectRead | EffectWrite | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_emulate":      {Category: "network", Effects: EffectRead | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_trace":        {Category: "network", Effects: EffectRead | EffectWrite | EffectNetwork, ReadOnly: false, Trust: "external"},
	"browser_run":          {Category: "network", Effects: EffectRead | EffectWrite | EffectExec | EffectNetwork, ReadOnly: false, Trust: "project"},
	"history_search":       {Category: "history", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "external"},
	"memory_list":          {Category: "memory", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "model-notes"},
	"memory_search":        {Category: "memory", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "model-notes"},
	"memory_save":          {Category: "memory", Effects: EffectHarnessState, Trust: "model-notes"},
	"theme_list":           {Category: "ui", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "user"},
	"theme_save":           {Category: "ui", Effects: EffectHarnessState, Trust: "user"},
	"theme_delete":         {Category: "ui", Effects: EffectHarnessState, Trust: "user"},
	"skill_list":           {Category: "skills", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "user", Core: true},
	"skill_use":            {Category: "skills", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "user", Core: true},
	"tool_search":          {Category: "skills", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "system", Core: true},
	"tool_load":            {Category: "skills", Effects: EffectRead, ReadOnly: true, Trust: "system", Core: true},
	"task":                 {Category: "agent", Effects: EffectRead, ReadOnly: true, Trust: "system", Core: true},
	"task_list":            {Category: "agent", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "system"},
	"task_output":          {Category: "agent", Effects: EffectRead, ReadOnly: true, ParallelSafe: true, Trust: "system"},
	"task_kill":            {Category: "agent", Effects: EffectWrite | EffectExec, Trust: "system"},
}

// planSafeTools 是计划模式真正允许的工具集合。它比 ReadOnly 更窄：
// 网页/搜索/历史检索虽然不改本地状态，但会联网或扩大输入面，计划模式先不放。
// 这里刻意沿用旧版计划模式白名单，避免“升级后计划模式突然能联网”的隐性行为变化。
var planSafeTools = map[string]bool{
	"read_file":     true,
	"read_artifact": true,
	"list_dir":      true,
	"glob":          true,
	"grep":          true,
	"repo_map":      true,
	"lsp":           true,
	"code_search":   true,
	"calls":         true,
	"skill_list":    true,
	"skill_use":     true,
	"tool_search":   true,
	"tool_load":     true,
	"todo_write":    true,
	"memory_list":   true,
	"memory_search": true,
	"theme_list":    true,
	"task":          true,
}

var builtinNames = func() map[string]bool {
	m := make(map[string]bool, len(defaultToolMeta))
	for n := range defaultToolMeta {
		m[n] = true
	}
	return m
}()

func register(t Tool) {
	if m, ok := defaultToolMeta[t.Name]; ok {
		mergeMeta(&t, m)
	}
	registryMu.Lock()
	registry = append(registry, t)
	registryRev++
	registryMu.Unlock()
}

func mergeMeta(t *Tool, m Tool) {
	if t.Category == "" {
		t.Category = m.Category
	}
	if t.Effects == 0 {
		t.Effects = m.Effects
	}
	if !t.ReadOnly {
		t.ReadOnly = m.ReadOnly
	}
	if !t.ParallelSafe {
		t.ParallelSafe = m.ParallelSafe
	}
	if t.Trust == "" {
		t.Trust = m.Trust
	}
	if t.MaxOutput == 0 {
		t.MaxOutput = m.MaxOutput
	}
	if !t.Hidden {
		t.Hidden = m.Hidden
	}
	if !t.Core {
		t.Core = m.Core
	}
}

// RegisterDynamic 注册运行时工具（MCP 等）。内建工具不可被覆盖：
// 顶掉 run_command 等于把安全确认体系架空，必须拒绝而不是只写日志。
func RegisterDynamic(t Tool) bool {
	if builtinNames[t.Name] {
		core.Logf("tools: 拒绝运行时工具 %q 覆盖内建工具", t.Name)
		return false
	}
	if t.Trust == "" {
		t.Trust = "external"
	}
	if t.Category == "" {
		t.Category = "mcp"
	}
	if t.Effects == 0 {
		// MCP 是外部进程/远程服务，无法静态判断具体能力，按最宽影响面处理。
		t.Effects = EffectRead | EffectWrite | EffectExec | EffectNetwork | EffectHarnessState
	}
	registryMu.Lock()
	for i := range registry {
		if registry[i].Name == t.Name {
			registry[i] = t
			registryRev++
			registryMu.Unlock()
			core.Logf("tools: 运行时工具 %q 已替换同名动态工具", t.Name)
			return true
		}
	}
	registry = append(registry, t)
	registryRev++
	registryMu.Unlock()
	return true
}

// Unregister 移除运行时注册的工具，返回是否移除了内容。
func Unregister(name string) bool {
	if builtinNames[name] {
		return false
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	for i := range registry {
		if registry[i].Name == name {
			registry = append(registry[:i], registry[i+1:]...)
			registryRev++
			return true
		}
	}
	return false
}

// All 返回全部工具（副本，避免调用方持有内部切片）。
func All() []Tool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]Tool, len(registry))
	copy(out, registry)
	return out
}

// Count 返回当前工具数量（含动态 MCP）。
func Count() int {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return len(registry)
}

// Revision 返回工具注册表版本，供上层缓存工具定义。
func Revision() uint64 {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return registryRev
}

// Find 按名称查找工具。
func Find(name string) (Tool, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, t := range registry {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// 工具 profile。
const (
	ProfileFull   = "full"
	ProfileCore   = "core"
	ProfilePlan   = "plan"
	ProfileSub    = "subagent"
	ProfileCustom = "custom"
)

// Defs 返回全部工具定义（兼容旧调用；新代码用 DefsFor 裁剪）。
func Defs() []llm.ToolDef {
	return DefsFor(ProfileFull, nil)
}

// DefsFor 按 profile 与白名单返回工具定义，并按名称稳定排序。
// allow 为 nil 表示不按名称过滤；空 map 表示一个都不允许（不要传空 map 表示“不过滤”）。
func DefsFor(profile string, allow map[string]bool) []llm.ToolDef {
	all := All()
	sort.SliceStable(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	out := make([]llm.ToolDef, 0, len(all))
	for _, t := range all {
		if t.Hidden || !profileAllows(profile, t) {
			continue
		}
		if allow != nil && !allow[t.Name] {
			continue
		}
		out = append(out, llm.ToolDef{
			Type: "function",
			Function: llm.ToolFuncDef{
				Name:        t.Name,
				Description: t.Desc,
				Parameters:  json.RawMessage(t.Schema),
			},
		})
	}
	return out
}

func profileAllows(profile string, t Tool) bool {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case ProfilePlan:
		return planSafeTools[t.Name]
	case ProfileCore:
		return t.Core
	case ProfileSub:
		return t.ReadOnly
	default:
		return true
	}
}

// Get 读取字符串参数。
func Get(args map[string]interface{}, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// GetInt 读取整型参数。
func GetInt(args map[string]interface{}, key string, def int) int {
	if v, ok := args[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		case string:
			var f float64
			if json.Unmarshal([]byte(n), &f) == nil {
				return int(f)
			}
		}
	}
	return def
}

// GetBool 读取布尔参数。
func GetBool(args map[string]interface{}, key string, def bool) bool {
	if v, ok := args[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

// EffectsOf 返回工具的影响面。未显式声明时按 ReadOnly 保守回退：
// 只读工具视为 EffectRead，其余视为可能写盘。
func EffectsOf(name string) Effect {
	if t, ok := Find(name); ok {
		if t.Effects != 0 {
			return t.Effects
		}
		if t.ReadOnly {
			return EffectRead
		}
		return EffectWrite
	}
	return EffectWrite
}

// HasEffect 判断工具是否带有指定影响面。
func HasEffect(name string, mask Effect) bool { return EffectsOf(name)&mask != 0 }

// NeedsApproval 判断一次具体调用是否需要走权限审批。
// 大多数工具看静态 Effects；read_image 只有显式 save_compressed 时才写盘。
// 桌面工具按 action 区分读写：截图/读控件树/读剪贴板只读，鼠标、窗口、控件动作与写剪贴板需要授权。
func NeedsApproval(name string, args map[string]interface{}) bool {
	if name == "read_image" && strings.TrimSpace(Get(args, "save_compressed")) != "" {
		return true
	}
	// 记忆文件写在 .harness 下，不属于工作区源码，但也应经过审批；
	// 不标 EffectWrite 是为了避免 memory_save 触发一次无意义的构建/测试验证。
	if name == "memory_save" || name == "theme_save" || name == "theme_delete" {
		return true
	}
	// browser_act 会提交/修改网页状态，虽然影响面不标 Write/Exec，仍按写类处理。
	if name == "browser_act" {
		return true
	}
	// browser_har 录制/查询为被动观察，导出写文件按写类审批。
	if name == "browser_har" {
		return strings.EqualFold(strings.TrimSpace(Get(args, "action")), "export")
	}
	// browser_network 会改变上下文网络行为（路由/Mock/凭据/限速/SW），按写类审批。
	if name == "browser_network" {
		return true
	}
	// M7 高层工具按 action 细分审批（SPEC-076）。
	switch name {
	case "browser_context":
		return strings.EqualFold(strings.TrimSpace(Get(args, "action")), "create") &&
			strings.TrimSpace(Get(args, "storage_state")) != ""
	case "browser_upload", "browser_pdf":
		return true
	case "browser_download":
		return !strings.EqualFold(strings.TrimSpace(Get(args, "action")), "list")
	case "browser_storage":
		return browserStorageNeedsApproval(strings.ToLower(strings.TrimSpace(Get(args, "action"))))
	case "browser_emulate":
		return !strings.EqualFold(strings.TrimSpace(Get(args, "action")), "list_devices")
	case "browser_trace":
		a := strings.ToLower(strings.TrimSpace(Get(args, "action")))
		switch a {
		case "trace_export", "video_export", "visual_approve":
			return true
		case "visual_compare":
			return strings.TrimSpace(Get(args, "diff_path")) != ""
		}
		return false
	case "browser_run":
		a := strings.ToLower(strings.TrimSpace(Get(args, "action")))
		return a == "" || a == "run"
	}
	if name == "desktop_clipboard" {
		a := strings.ToLower(strings.TrimSpace(Get(args, "action")))
		return a != "" && a != "get" && a != "get_image" && a != "get_files"
	}
	if name == "desktop_uia" {
		a := strings.ToLower(strings.TrimSpace(Get(args, "action")))
		return a != "" && a != "tree" && a != "get" && a != "text"
	}
	if name == "desktop_batch" {
		return desktopBatchNeedsApproval(args)
	}
	return HasEffect(name, EffectWrite|EffectExec)
}

func browserStorageNeedsApproval(action string) bool {
	switch action {
	case "get_cookies", "get_local", "get_session", "export_state":
		return false
	default:
		return true
	}
}

// desktopBatchNeedsApproval 汇总批量桌面动作的审批需求：任一步需要审批（或参数无法解析）即要求审批。
func desktopBatchNeedsApproval(args map[string]interface{}) bool {
	raw, ok := args["actions"]
	if !ok || raw == nil {
		return true
	}
	var steps []struct {
		Tool string                 `json:"tool"`
		Args map[string]interface{} `json:"args"`
	}
	switch v := raw.(type) {
	case string:
		if json.Unmarshal([]byte(v), &steps) != nil {
			return true
		}
	default:
		data, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(data, &steps) != nil {
			return true
		}
	}
	if len(steps) == 0 || len(steps) > 20 {
		return true
	}
	for _, st := range steps {
		switch st.Tool {
		case "desktop_mouse", "desktop_window", "desktop_uia", "send_keys":
		default:
			return true
		}
		if NeedsApproval(st.Tool, st.Args) {
			return true
		}
	}
	return false
}

// IsReadOnly 判断工具是否为只读（不会改变工作区状态）。
func IsReadOnly(name string) bool {
	if t, ok := Find(name); ok {
		return t.ReadOnly
	}
	return false
}

// IsPlanSafe 判断计划模式是否允许该工具（比只读更窄，不含联网/外部检索）。
func IsPlanSafe(name string) bool { return planSafeTools[name] }

// IsParallelSafe 判断工具能否与其它只读工具并行。
// 执行/写盘类工具即使标了 ParallelSafe 也不能并行：它们会与读竞争工作区状态。
func IsParallelSafe(name string) bool {
	if t, ok := Find(name); ok {
		return t.ParallelSafe && !HasEffect(name, EffectWrite|EffectExec|EffectHarnessState)
	}
	return false
}

// IsBuiltin 判断是否为内建工具名。
func IsBuiltin(name string) bool { return builtinNames[name] }

// TrustOf 返回工具结果的默认信任级别。
func TrustOf(name string) string {
	if t, ok := Find(name); ok && t.Trust != "" {
		return t.Trust
	}
	return "external"
}

// CoreTools 返回 core profile 的工具名，供文档/自检使用。
func CoreTools() []string {
	var out []string
	for n, m := range defaultToolMeta {
		if m.Core {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
