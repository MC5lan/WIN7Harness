//go:build windows

package webchat

import (
	"errors"
	"strings"

	"win7harness/internal/core"
)

// settingsForm is the flat form sent by the WebView2 settings page.
// APIKey empty means "keep the existing key"; ClearKey explicitly removes it.
type settingsForm struct {
	ProviderID string `json:"provider_id"`
	BaseURL    string `json:"base_url"`
	Protocol   string `json:"protocol"`
	Model      string `json:"model"`
	WorkDir    string `json:"work_dir"`
	APIKey     string `json:"api_key"`
	ClearKey   bool   `json:"clear_key"`
	NoAuth     bool   `json:"no_auth"`

	Temperature     float64 `json:"temperature"`
	MaxTokens       int     `json:"max_tokens"`
	ContextWindow   int     `json:"context_window"`
	ToolProfile     string  `json:"tool_profile"`
	PromptCache     string  `json:"prompt_cache"`
	ParamMode       string  `json:"param_mode"`
	SystemPrompt    string  `json:"system_prompt"`
	MaxToolRounds   int     `json:"max_tool_rounds"`
	SubAgentTimeout int     `json:"subagent_timeout_sec"`

	Theme           string `json:"theme"`
	FontScale       int    `json:"font_scale"`
	Language        string `json:"language"`
	SendOnEnter     bool   `json:"send_on_enter"`
	ShowThinking    bool   `json:"show_thinking"`
	CostBoard       bool   `json:"cost_board"`
	LowMemory       bool   `json:"low_memory"`
	ReasoningEffort string `json:"reasoning_effort"`
	DiffPreview     string `json:"diff_preview"`
	DisableGPU      bool   `json:"disable_gpu"`
	VMMode          bool   `json:"vm_mode"`

	PermMode    string `json:"perm_mode"`
	AutoApprove bool   `json:"auto_approve"`
	SandboxMode string `json:"sandbox_mode"`
	PermRules   string `json:"perm_rules"`
	PermDirs    string `json:"perm_dirs"`
	TrustedUNC  string `json:"trusted_unc"`

	ProxyMode             string `json:"proxy_mode"`
	ProxyURL              string `json:"proxy_url"`
	TLSExtraCA            string `json:"tls_extra_ca"`
	TLSInsecure           bool   `json:"tls_insecure"`
	TimeoutSec            int    `json:"timeout_sec"`
	OfflineMode           bool   `json:"offline_mode"`
	WebFetchAllowIntranet bool   `json:"web_fetch_allow_intranet"`

	UpdateSource       string `json:"update_source"`
	UpdateRepo         string `json:"update_repo"`
	UpdateURL          string `json:"update_url"`
	CheckUpdateOnStart bool   `json:"check_update_on_start"`
	AutoDownloadUpdate bool   `json:"auto_download_update"`

	RemoteEnabled  bool `json:"remote_enabled"`
	RemotePort     int  `json:"remote_port"`
	RemoteLAN      bool `json:"remote_lan"`
	RemoteHTTPS    bool `json:"remote_https"`
	RemoteApproval bool `json:"remote_approval"`

	MaxCost      float64     `json:"max_cost"`
	BudgetTokens int         `json:"budget_tokens"`
	BudgetWarn   bool        `json:"budget_warn"`
	PriceIn      float64     `json:"price_in"`
	PriceOut     float64     `json:"price_out"`
	VerifyMode   string      `json:"verify_mode"`
	MaxSubTasks  int         `json:"max_sub_tasks"`
	RouterOn     bool        `json:"router_on"`
	FastModel    string      `json:"fast_model"`
	Hooks        []core.Hook `json:"hooks"`
}

func (b *Backend) settings() map[string]interface{} {
	return b.settingsView()
}

// saveSettings 在任务运行中不再拒绝保存：表单先暂存，下一次会话开始时再应用，
// 这样当前回合不会被引擎重建打断（用户要求「下次会话生效」）。
func (b *Backend) saveSettings(f settingsForm) (map[string]interface{}, error) {
	b.settingsMu.Lock()
	if b.eng != nil && b.eng.Running() {
		pending := f
		b.pendingSettings = &pending
		b.settingsMu.Unlock()
		core.Logf("webchat: settings staged while task running, apply on next session")
		st := b.state()
		st["pending_settings"] = true
		st["restarted"] = false
		return st, nil
	}
	b.settingsMu.Unlock()
	return b.applySettingsNow(f)
}

func (b *Backend) hasPendingSettings() bool {
	b.settingsMu.Lock()
	defer b.settingsMu.Unlock()
	return b.pendingSettings != nil
}

// applyPendingSettings 在下一条消息发送前调用；此时没有回合在跑，可以安全重建引擎。
func (b *Backend) applyPendingSettings() error {
	b.settingsMu.Lock()
	pending := b.pendingSettings
	b.pendingSettings = nil
	b.settingsMu.Unlock()
	if pending == nil {
		return nil
	}
	core.Logf("webchat: applying settings staged during previous task")
	_, err := b.applySettingsNow(*pending)
	return err
}

func (b *Backend) applySettingsNow(f settingsForm) (map[string]interface{}, error) {
	_ = b.saveCurrent()
	cfg := b.cfg
	if cfg == nil {
		return nil, errors.New("配置未加载")
	}
	if len(cfg.Providers) == 0 {
		return nil, errors.New("没有可用的模型接入方式")
	}

	// 记录引擎关键字段变化：仅改主题/字号/动画等纯外观选项时不重建会话引擎。
	prevEngineSig := engineConfigSignature(cfg, cfg.Provider())
	mcpChanged := false
	idx := -1
	for i, p := range cfg.Providers {
		if p.ID == strings.TrimSpace(f.ProviderID) {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = cfg.ActiveProvider
	}
	if idx < 0 || idx >= len(cfg.Providers) {
		idx = 0
	}
	cfg.ActiveProvider = idx
	p := cfg.Providers[idx]

	base := strings.TrimSpace(f.BaseURL)
	if base == "" {
		base = p.BaseURL
	}
	base = core.NormalizeBaseURL(base)
	model := core.NormalizeModelID(base, strings.TrimSpace(f.Model))
	if model == "" {
		model = p.Model
	}
	if model == "" && len(p.Models) > 0 {
		model = core.NormalizeModelID(base, p.Models[0])
	}
	p.BaseURL = base
	p.Model = model
	if strings.TrimSpace(f.Protocol) != "" {
		p.Protocol = core.NormalizeProtocol(f.Protocol)
	}
	p.NoAuth = f.NoAuth
	cfg.Model = model
	if f.ClearKey {
		p.APIKey = ""
		p.APIKeyEnc = ""
		p.KeyLoaded = false
	} else if key := strings.TrimSpace(f.APIKey); key != "" {
		p.APIKey = key
		p.APIKeyEnc = ""
		p.KeyLoaded = true
	}
	cfg.Providers[idx] = p

	cfg.Temperature = clampFloat(f.Temperature, 0, 2)
	if f.MaxTokens >= 0 {
		cfg.MaxTokens = f.MaxTokens
	}
	if f.ContextWindow >= 0 {
		cfg.ContextWindow = f.ContextWindow
	}
	cfg.ToolProfile = choose(f.ToolProfile, []string{"auto", "core", "full", "plan"}, "auto")
	cfg.PromptCache = choose(f.PromptCache, []string{"auto", "off", "anthropic"}, "auto")
	cfg.ParamMode = choose(f.ParamMode, []string{"chat", "engineering", "deep", "plan", "custom"}, "")
	cfg.SystemPrompt = clipRunes(strings.TrimSpace(f.SystemPrompt), 4000)
	if f.MaxToolRounds >= 0 {
		cfg.MaxToolRounds = f.MaxToolRounds
	}
	if f.SubAgentTimeout >= 0 {
		cfg.SubAgentTimeoutSec = f.SubAgentTimeout
	}
	if wd := strings.TrimSpace(f.WorkDir); wd != "" {
		if err := core.ValidateWorkDir(wd); err != nil {
			return nil, err
		}
		cfg.WorkDir = wd
		b.workDir = wd
		b.syncCurrentGroupWorkDir(wd)
	}

	if strings.TrimSpace(f.Theme) == "" {
		cfg.Theme = "light"
	} else {
		cfg.Theme = core.NormalizeThemeRef(f.Theme)
	}
	cfg.FontScale = intClamp(f.FontScale, 80, 200, 100)
	// 语言为空表示旧表单未携带该字段，保留原值，避免自动保存把语言冲掉。
	if lang := strings.TrimSpace(f.Language); lang != "" {
		cfg.Language = core.NormalizeLanguage(lang)
	} else if cfg.Language == "" {
		cfg.Language = core.LangAuto
	}
	cfg.SendOnEnter = f.SendOnEnter
	cfg.ShowThinking = f.ShowThinking
	cfg.CostBoard = f.CostBoard
	cfg.LowMemory = f.LowMemory
	cfg.ReasoningEffort = choose(f.ReasoningEffort, []string{"auto", "low", "medium", "high"}, "auto")
	cfg.DiffPreview = choose(f.DiffPreview, []string{"off", "large", "always"}, "large")
	cfg.DisableGPU = f.DisableGPU
	cfg.VMMode = f.VMMode

	cfg.PermMode = choose(f.PermMode, []string{"ask", "auto", "plan"}, "ask")
	cfg.AutoApprove = f.AutoApprove
	cfg.SandboxMode = choose(f.SandboxMode, []string{"off", "restricted", "low"}, "restricted")
	cfg.PermRules = splitLines(f.PermRules)
	cfg.PermDirs = splitLines(f.PermDirs)
	cfg.TrustedUNC = splitLines(f.TrustedUNC)

	cfg.ProxyMode = choose(f.ProxyMode, []string{"system", "direct", "manual"}, "system")
	cfg.ProxyURL = strings.TrimSpace(f.ProxyURL)
	cfg.TLSExtraCA = strings.TrimSpace(f.TLSExtraCA)
	cfg.TLSInsecure = f.TLSInsecure
	if f.TimeoutSec > 0 {
		cfg.TimeoutSec = f.TimeoutSec
	}
	cfg.OfflineMode = f.OfflineMode
	cfg.WebFetchAllowIntranet = f.WebFetchAllowIntranet

	cfg.UpdateSource = choose(f.UpdateSource, []string{core.UpdateSourceGitHub, core.UpdateSourceManifest}, core.UpdateSourceGitHub)
	cfg.UpdateRepo = strings.TrimSpace(f.UpdateRepo)
	cfg.UpdateURL = strings.TrimSpace(f.UpdateURL)
	cfg.CheckUpdateOnStart = f.CheckUpdateOnStart
	cfg.AutoDownloadUpdate = f.AutoDownloadUpdate

	cfg.RemoteEnabled = f.RemoteEnabled
	cfg.RemotePort = intClamp(f.RemotePort, 1, 65535, 8765)
	cfg.RemoteLAN = f.RemoteLAN
	cfg.RemoteHTTPS = f.RemoteHTTPS
	cfg.RemoteApproval = f.RemoteApproval
	if cfg.RemoteEnabled {
		cfg.RemoteApprovalSet = true
	}

	cfg.MaxCost = clampFloat(f.MaxCost, 0, 1e9)
	cfg.BudgetTokens = intClamp(f.BudgetTokens, 0, 1e9, 0)
	cfg.BudgetWarn = f.BudgetWarn
	cfg.PriceIn = clampFloat(f.PriceIn, 0, 1e9)
	cfg.PriceOut = clampFloat(f.PriceOut, 0, 1e9)
	cfg.VerifyMode = choose(f.VerifyMode, []string{"off", "auto"}, "auto")
	cfg.MaxSubTasks = intClamp(f.MaxSubTasks, 1, 8, 3)
	cfg.RouterOn = f.RouterOn
	cfg.FastModel = strings.TrimSpace(f.FastModel)
	if f.Hooks != nil {
		if len(f.Hooks) > 12 {
			f.Hooks = f.Hooks[:12]
		}
		cfg.Hooks = append([]core.Hook(nil), f.Hooks...)
	}

	if cfg.ProxyMode == "manual" && cfg.ProxyURL == "" {
		return nil, errors.New("已选手动代理，请填写代理地址")
	}
	if err := core.EnsureDirs(cfg); err != nil {
		return nil, err
	}
	cfg.Onboarded = true
	if err := cfg.Save(); err != nil {
		return nil, err
	}
	core.SetLowMemory(cfg.LowMemory)
	core.PublishConfig(cfg)
	b.syncRemoteSettings()
	nextEngineSig := engineConfigSignature(cfg, cfg.Provider())
	if prevEngineSig != nextEngineSig || mcpChanged || b.eng == nil {
		b.bootMCP(true)
		core.Logf("webchat: settings saved (rebuilt engine) provider=%s model=%s", cfg.Provider().ID, cfg.Model)
		rec := b.activeSession()
		if rec != nil {
			// 设置已变化：丢掉旧运行时，按新配置重建当前会话引擎。
			b.dropRuntime(rec.ID)
		}
		if err := b.startEngine(rec); err != nil {
			return nil, err
		}
		st := b.state()
		st["restarted"] = true
		return st, nil
	}
	core.Logf("webchat: look/ui settings saved without engine rebuild")
	st := b.state()
	st["restarted"] = false
	return st, nil
}

// 指针字段表示"未传入则不修改"，让主题与语言可以各自独立保存。
type lookPrefsForm struct {
	Theme    *string `json:"theme"`
	Language *string `json:"language"`
}

// saveLookPrefs 仅保存主题、语言等轻量外观偏好，不中断或重建当前引擎。
func (b *Backend) saveLookPrefs(f lookPrefsForm) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	if f.Theme != nil {
		if strings.TrimSpace(*f.Theme) == "" {
			b.cfg.Theme = "light"
		} else {
			b.cfg.Theme = core.NormalizeThemeRef(*f.Theme)
		}
	}
	if f.Language != nil {
		b.cfg.Language = core.NormalizeLanguage(*f.Language)
	}
	if b.cfg.Language == "" {
		b.cfg.Language = core.LangAuto
	}
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	return map[string]interface{}{"ok": true, "theme": b.cfg.Theme, "language": b.cfg.Language}, nil
}

func engineConfigSignature(cfg *core.Config, p core.Provider) string {
	if cfg == nil {
		return ""
	}
	return strings.Join([]string{
		p.ID, p.BaseURL, p.APIKey, boolStr(p.NoAuth), core.NormalizeProtocol(p.Protocol),
		cfg.Model, cfg.WorkDir, cfg.ToolProfile, cfg.PromptCache,
		cfg.SystemPrompt, cfg.ReasoningEffort,
		boolStr(cfg.LowMemory), cfg.PermMode, boolStr(cfg.AutoApprove),
		cfg.SandboxMode, strings.Join(cfg.PermRules, ";"), strings.Join(cfg.PermDirs, ";"),
		strings.Join(cfg.TrustedUNC, ";"),
		cfg.ProxyMode, cfg.ProxyURL, cfg.TLSExtraCA, boolStr(cfg.TLSInsecure),
		itoa(cfg.TimeoutSec), boolStr(cfg.OfflineMode), boolStr(cfg.WebFetchAllowIntranet),
		cfg.VerifyMode, boolStr(cfg.RouterOn), cfg.FastModel,
		itoa(cfg.MaxTokens), itoa(cfg.ContextWindow), itoa(cfg.MaxToolRounds),
		itoa(cfg.SubAgentTimeoutSec), itoa(cfg.MaxSubTasks),
	}, "|")
}

func boolStr(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func (b *Backend) settingsView() map[string]interface{} {
	cfg := b.cfg
	p := cfg.Provider()
	providers := make([]map[string]interface{}, 0, len(cfg.Providers))
	for _, x := range cfg.Providers {
		providers = append(providers, map[string]interface{}{
			"id":         x.ID,
			"name":       x.Name,
			"base_url":   x.BaseURL,
			"protocol":   core.NormalizeProtocol(x.Protocol),
			"model":      x.Model,
			"models":     append([]string(nil), x.Models...),
			"model_caps": x.ModelCaps,
			"has_key":    strings.TrimSpace(x.APIKey) != "",
			"no_auth":    x.NoAuth,
			"builtin":    isBuiltinProviderID(x.ID),
		})
	}
	userThemes, _ := core.ListUIThemes()
	if userThemes == nil {
		userThemes = []core.UITheme{}
	}
	return map[string]interface{}{
		"provider_id":  p.ID,
		"providers":    providers,
		"base_url":     p.BaseURL,
		"protocol":     core.NormalizeProtocol(p.Protocol),
		"model":        cfg.Model,
		"work_dir":     cfg.WorkDir,
		"has_key":      strings.TrimSpace(p.APIKey) != "",
		"no_auth":      p.NoAuth,
		"api_key_hint": "留空保持现有 Key；填写则覆盖。",

		"temperature":          cfg.Temperature,
		"max_tokens":           cfg.MaxTokens,
		"context_window":       cfg.ContextWindow,
		"tool_profile":         cfg.ToolProfile,
		"prompt_cache":         cfg.PromptCache,
		"param_mode":           cfg.ParamMode,
		"system_prompt":        cfg.SystemPrompt,
		"max_tool_rounds":      cfg.MaxToolRounds,
		"subagent_timeout_sec": cfg.SubAgentTimeoutSec,

		"theme":            cfg.Theme,
		"user_themes":      userThemes,
		"font_scale":       cfg.FontScale,
		"language":         core.NormalizeLanguage(cfg.Language),
		"send_on_enter":    cfg.SendOnEnter,
		"show_thinking":    cfg.ShowThinking,
		"cost_board":       cfg.CostBoard,
		"low_memory":       cfg.LowMemory,
		"reasoning_effort": cfg.ReasoningEffort,
		"diff_preview":     cfg.DiffPreview,
		"disable_gpu":      cfg.DisableGPU,
		"vm_mode":          cfg.VMMode,

		"perm_mode":    cfg.PermMode,
		"auto_approve": cfg.AutoApprove,
		"sandbox_mode": cfg.SandboxMode,
		"perm_rules":   strings.Join(cfg.PermRules, "\n"),
		"perm_dirs":    strings.Join(cfg.PermDirs, "\n"),
		"trusted_unc":  strings.Join(cfg.TrustedUNC, "\n"),

		"proxy_mode":               cfg.ProxyMode,
		"proxy_url":                cfg.ProxyURL,
		"tls_extra_ca":             cfg.TLSExtraCA,
		"tls_insecure":             cfg.TLSInsecure,
		"timeout_sec":              cfg.TimeoutSec,
		"offline_mode":             cfg.OfflineMode,
		"web_fetch_allow_intranet": cfg.WebFetchAllowIntranet,

		"update_source":         cfg.UpdateSource,
		"update_repo":           cfg.UpdateRepo,
		"update_url":            cfg.UpdateURL,
		"check_update_on_start": cfg.CheckUpdateOnStart,
		"auto_download_update":  cfg.AutoDownloadUpdate,
		"remote_enabled":        cfg.RemoteEnabled,
		"remote_port":           cfg.RemotePort,
		"remote_lan":            cfg.RemoteLAN,
		"remote_https":          cfg.RemoteHTTPS,
		"remote_approval":       cfg.RemoteApproval,

		"max_cost":      cfg.MaxCost,
		"budget_tokens": cfg.BudgetTokens,
		"budget_warn":   cfg.BudgetWarn,
		"price_in":      cfg.PriceIn,
		"price_out":     cfg.PriceOut,
		"verify_mode":   cfg.VerifyMode,
		"max_sub_tasks": cfg.MaxSubTasks,
		"router_on":     cfg.RouterOn,
		"fast_model":    cfg.FastModel,
		"hooks":         cfg.Hooks,

		"version":     core.Version,
		"config_path": core.ConfigPath(),
		"runtime":     b.runtimeDir,
		"portable":    b.portableStatus(),
		"onboarded":   cfg.Onboarded,
	}
}

func isBuiltinProviderID(id string) bool {
	switch id {
	case "opencode-go", "custom", "local":
		return true
	}
	return false
}

func (b *Backend) addProvider(name, baseURL string, noAuth bool, apiKey, model, protocol string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再新增提供方")
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	name = clipRunes(strings.TrimSpace(name), 48)
	if name == "" {
		return nil, errors.New("请填写提供方名称")
	}
	base := core.NormalizeBaseURL(strings.TrimSpace(baseURL))
	if base != "" && !strings.HasPrefix(base, "http") {
		base = "http://" + base
	}
	id := "custom-" + strings.ToLower(strings.ReplaceAll(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, name), "--", "-"))
	id = strings.Trim(id, "-")
	if id == "" || id == "custom" {
		id = "custom-1"
	}
	seen := map[string]bool{}
	for _, p := range b.cfg.Providers {
		seen[p.ID] = true
	}
	baseID := id
	for n := 2; seen[id]; n++ {
		id = baseID + "-" + itoa(n)
	}
	b.cfg.Providers = append(b.cfg.Providers, core.Provider{
		ID:       id,
		Name:     name,
		BaseURL:  base,
		Protocol: core.NormalizeProtocol(protocol),
		NoAuth:   noAuth,
		APIKey:   strings.TrimSpace(apiKey),
	})
	b.cfg.ActiveProvider = len(b.cfg.Providers) - 1
	b.cfg.Model = ""
	if m := core.NormalizeModelID(base, strings.TrimSpace(model)); m != "" {
		b.cfg.Providers[b.cfg.ActiveProvider].Model = m
		b.cfg.Providers[b.cfg.ActiveProvider].Models = []string{m}
		b.cfg.Model = m
	}
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	return b.settingsView(), nil
}

func (b *Backend) removeProvider(id string) (map[string]interface{}, error) {
	if b.eng != nil && b.eng.Running() {
		return nil, errors.New("正在生成，先停止当前任务再删除提供方")
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	if len(b.cfg.Providers) <= 1 {
		return nil, errors.New("至少保留一个提供方")
	}
	id = strings.TrimSpace(id)
	idx := -1
	for i, p := range b.cfg.Providers {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, errors.New("未找到该提供方")
	}
	b.cfg.Providers = append(b.cfg.Providers[:idx], b.cfg.Providers[idx+1:]...)
	// 删除当前项之前的一项时，活动索引要跟着前移，否则会切到别的端点。
	if idx < b.cfg.ActiveProvider {
		b.cfg.ActiveProvider--
	}
	if b.cfg.ActiveProvider >= len(b.cfg.Providers) {
		b.cfg.ActiveProvider = len(b.cfg.Providers) - 1
	}
	if b.cfg.ActiveProvider < 0 {
		b.cfg.ActiveProvider = 0
	}
	b.cfg.Model = b.cfg.Providers[b.cfg.ActiveProvider].Model
	if err := b.cfg.Save(); err != nil {
		return nil, err
	}
	core.PublishConfig(b.cfg)
	_ = b.startEngine(b.activeSession())
	return b.settingsView(), nil
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func choose(v string, allowed []string, fallback string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return fallback
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func intClamp(v, lo, hi, fallback int) int {
	if v < lo {
		if fallback >= lo && fallback <= hi {
			return fallback
		}
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
