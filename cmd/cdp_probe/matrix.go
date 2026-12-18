package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"win7harness/internal/core"
)

// Matrix 是 docs/cdp-capability-matrix.json 的根结构。
type Matrix struct {
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	GeneratedAt string `json:"generated_at"`
	Base        string `json:"base"`
	Mode        string `json:"probe_mode"`
	TargetURL   string `json:"url,omitempty"`
	Reachable   bool   `json:"reachable"`
	Reason      string `json:"reason,omitempty"`
	Protocol    string `json:"protocol_version,omitempty"`
	Note        string `json:"note,omitempty"`
	// ProbeCommand 记录生成本矩阵的完整探测命令（SPEC-049 AC-1：矩阵文档含探测命令）。
	ProbeCommand string   `json:"probe_command,omitempty"`
	Domains      []Domain `json:"domains"`
	Probes       []Probe  `json:"probes"`
	Summary      Summary  `json:"summary"`
}

// Domain 是一个 CDP 域的 method 声明与实测结论。
type Domain struct {
	Name      string   `json:"name"`
	Total     int      `json:"total"`
	Supported int      `json:"supported"` // 本轮实测成功的 method 数
	Status    string   `json:"status"`
	Evidence  string   `json:"evidence"`
	Methods   []Method `json:"methods"`
	Events    []Method `json:"events,omitempty"`
}

// Method 是单个 CDP method 的结论。
type Method struct {
	Name      string `json:"name"`
	Supported string `json:"supported"`
	Evidence  string `json:"evidence"`
}

// Probe 是一条真实调用的探测记录。
type Probe struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Summary 是矩阵的汇总计数，便于快速判断与脚本校验。
type Summary struct {
	Domains      int `json:"domains"`
	Methods      int `json:"methods"`
	Supported    int `json:"supported"`
	DeclaredOnly int `json:"declared_only"`
	Unsupported  int `json:"unsupported"`
	NotProbed    int `json:"not_probed"`
	ProbesOK     int `json:"probes_ok"`
	ProbesFailed int `json:"probes_failed"`
}

func newMatrix(engine, base, mode, targetURL string) *Matrix {
	return &Matrix{
		Engine:      engine,
		GeneratedAt: time.Now().Format(time.RFC3339),
		Base:        strings.TrimSpace(base),
		Mode:        mode,
		TargetURL:   strings.TrimSpace(targetURL),
		Domains:     []Domain{},
		Probes:      []Probe{},
	}
}

// setDomain 用静态协议声明初始化域列表。
func (m *Matrix) setDomains(domains []Domain) {
	m.Domains = domains
}

// setMethod 写入（或新增）某个 method 的结论。method 必须是 "Domain.command"。
func (m *Matrix) setMethod(method, status, evidence string) {
	domain, _ := splitMethod(method)
	d := m.domain(domain)
	for i := range d.Methods {
		if d.Methods[i].Name == method {
			d.Methods[i].Supported = status
			d.Methods[i].Evidence = evidence
			return
		}
	}
	// 协议未声明但被点名的 method：显式补一行 unsupported。
	d.Methods = append(d.Methods, Method{Name: method, Supported: status, Evidence: evidence})
	d.Total = len(d.Methods)
}

// setEvent 写入（或新增）某个协议事件的可达性结论。event 必须是 "Domain.eventName"。
// 事件不是命令，不参与域 method 计数与 Summary（SPEC-049：事件可达性单列，declared 不代表实测）。
func (m *Matrix) setEvent(event, status, evidence string) {
	domain, _ := splitMethod(event)
	d := m.domain(domain)
	for i := range d.Events {
		if d.Events[i].Name == event {
			d.Events[i].Supported = status
			d.Events[i].Evidence = evidence
			return
		}
	}
	// 协议未声明但被实测点名的事件：显式补一行，不静默丢弃。
	d.Events = append(d.Events, Method{Name: event, Supported: status, Evidence: evidence})
}

func (m *Matrix) domain(name string) *Domain {
	for i := range m.Domains {
		if m.Domains[i].Name == name {
			return &m.Domains[i]
		}
	}
	m.Domains = append(m.Domains, Domain{Name: name, Methods: []Method{}})
	return &m.Domains[len(m.Domains)-1]
}

// methodStatus 返回某个 method 当前结论（不存在时返回 unsupported）。
func (m *Matrix) methodStatus(method string) (string, string) {
	for _, d := range m.Domains {
		for _, mm := range d.Methods {
			if mm.Name == method {
				return mm.Supported, mm.Evidence
			}
		}
		for _, ev := range d.Events {
			if ev.Name == method {
				return ev.Supported, ev.Evidence
			}
		}
	}
	return statusUnsupported, "协议未声明"
}

func splitMethod(method string) (domain, name string) {
	if i := strings.Index(method, "."); i > 0 {
		return method[:i], method[i+1:]
	}
	return method, method
}

// sortedDomains 返回按名字排序的副本，避免矩阵输出受协议顺序影响。
func (m *Matrix) sortedDomains() []Domain {
	out := append([]Domain(nil), m.Domains...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// finalize 重算域状态与汇总计数。
func (m *Matrix) finalize() {
	for i := range m.Domains {
		supported := 0
		for _, mm := range m.Domains[i].Methods {
			if mm.Supported == statusSupported {
				supported++
			}
		}
		m.Domains[i].Total = len(m.Domains[i].Methods)
		m.Domains[i].Supported = supported
		m.Domains[i].Status = domainStatus(m.Domains[i].Methods)
		if m.Domains[i].Evidence == "" {
			m.Domains[i].Evidence = fmt.Sprintf("协议声明 %d 个 method，实测成功 %d 个", m.Domains[i].Total, supported)
		}
	}

	s := Summary{Domains: len(m.Domains)}
	for _, d := range m.Domains {
		for _, mm := range d.Methods {
			s.Methods++
			switch mm.Supported {
			case statusSupported:
				s.Supported++
			case statusDeclaredOnly:
				s.DeclaredOnly++
			case statusUnsupported:
				s.Unsupported++
			case statusNotProbed:
				s.NotProbed++
			}
		}
	}
	for _, p := range m.Probes {
		if p.OK {
			s.ProbesOK++
		} else {
			s.ProbesFailed++
		}
	}
	m.Summary = s
}

// writeMatrix 写出 JSON 与 Markdown；WebView2 引擎加后缀，避免覆盖主引擎矩阵。
func writeMatrix(dir, engine string, m *Matrix) (string, string, error) {
	m.finalize()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	stem := "cdp-capability-matrix"
	if engine != engineChromium109 {
		stem += "-" + engine
	}
	jsonPath := filepath.Join(dir, stem+".json")
	mdPath := filepath.Join(dir, stem+".md")

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err := core.WriteFileAtomic(jsonPath, append(data, '\n'), 0o644); err != nil {
		return "", "", err
	}
	if err := core.WriteFileAtomic(mdPath, []byte(renderMarkdown(m)), 0o644); err != nil {
		return "", "", err
	}
	return jsonPath, mdPath, nil
}

// renderMarkdown 生成便于人工阅读的矩阵说明。
func renderMarkdown(m *Matrix) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# CDP 能力矩阵 · %s\n\n", m.Engine)
	fmt.Fprintf(&b, "> 本文件由 `go run ./cmd/cdp_probe` 生成，是手工/按需运行的诊断产物，不参与自动化回归。\n\n")
	fmt.Fprintf(&b, "| 字段 | 值 |\n| :--- | :--- |\n")
	fmt.Fprintf(&b, "| 引擎 | `%s` |\n", m.Engine)
	fmt.Fprintf(&b, "| 版本 | `%s` |\n", emptyDash(m.Version))
	fmt.Fprintf(&b, "| 调试地址 | `%s` |\n", emptyDash(m.Base))
	fmt.Fprintf(&b, "| 探测模式 | `%s` |\n", m.Mode)
	if m.TargetURL != "" {
		fmt.Fprintf(&b, "| 目标页 | `%s` |\n", m.TargetURL)
	}
	fmt.Fprintf(&b, "| 协议版本 | `%s` |\n", emptyDash(m.Protocol))
	if m.ProbeCommand != "" {
		fmt.Fprintf(&b, "| 探测命令 | `%s` |\n", m.ProbeCommand)
	}
	fmt.Fprintf(&b, "| 生成时间 | `%s` |\n", m.GeneratedAt)
	if m.Note != "" {
		fmt.Fprintf(&b, "| 说明 | %s |\n", m.Note)
	}
	b.WriteString("\n")

	if !m.Reachable {
		b.WriteString("## 0. 结论：引擎不可达\n\n")
		fmt.Fprintf(&b, "本次探测未能建立 browser 级 CDP 会话：`%s`\n\n", emptyDash(m.Reason))
		b.WriteString(engineHelp(m.Engine))
		writeProbes(&b, m)
		return b.String()
	}

	b.WriteString("## 1. 关键能力结论\n\n")
	b.WriteString("| 方法 | 结论 | 用途 | 证据 |\n| :--- | :--- | :--- | :--- |\n")
	for _, kc := range keyCapabilities {
		st, ev := m.methodStatus(kc.Method)
		fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s |\n", kc.Display, st, kc.Role, mdEscape(ev, 160))
	}
	b.WriteString("\n")

	b.WriteString("## 2. 域 method 计数\n\n")
	b.WriteString("| 域 | 声明 method 数 | 实测成功 | 域结论 | 证据 |\n| :--- | ---: | ---: | :--- | :--- |\n")
	for _, d := range m.sortedDomains() {
		fmt.Fprintf(&b, "| `%s` | %d | %d | `%s` | %s |\n", d.Name, d.Total, d.Supported, d.Status, mdEscape(d.Evidence, 120))
	}
	b.WriteString("\n")
	b.WriteString("AC-2 要求的域：`" + strings.Join(capabilityDomains, "`、`") + "`。事件声明列于各域 JSON `events` 并以关键能力表中的 `declared` 状态展示，未触发不会标成实测支持。\n\n")

	writeProbes(&b, m)

	b.WriteString("## 4. 结论与后续\n\n")
	fmt.Fprintf(&b, "- 实测成功 method：%d / 声明 method：%d；探测成功 %d 条、失败 %d 条（失败也保留在矩阵里，不阻断退出）。\n",
		m.Summary.Supported, m.Summary.Methods, m.Summary.ProbesOK, m.Summary.ProbesFailed)
	if m.Engine == engineWebView2 {
		b.WriteString("- WebView2 侧只作为适配器：缺失能力由 `core.ErrUnsupportedCapability` 表达，M2–M7 新能力不保证可用（ADR-001）。\n")
	}
	b.WriteString("- 子会话命令在本探测器里通过 `Target.sendMessageToTarget`（flatten=false）发送；M2 已由 `internal/browser/cdp` 接管（sessionId 路由）。\n")
	if m.Mode == modeFrames || m.Mode == modeAll {
		b.WriteString("- 跨域 iframe 只有真正跨 site 时才产生 OOPIF；用本机 loopback fixture 复测时给 chrome 加 `--site-per-process`（详见 ADR-001 证据）。\n")
	}
	if m.Engine == engineWebView2 {
		b.WriteString("\n## 5. 获取方式 / 复测\n\n")
		b.WriteString(engineHelp(m.Engine))
	}
	return b.String()
}

func writeProbes(b *strings.Builder, m *Matrix) {
	b.WriteString("## 3. 探测明细\n\n")
	if len(m.Probes) == 0 {
		b.WriteString("（无）\n\n")
		return
	}
	b.WriteString("| 探测 | 结果 | 耗时(ms) | 细节 |\n| :--- | :--- | ---: | :--- |\n")
	for _, p := range m.Probes {
		result := "ok"
		if !p.OK {
			result = "fail"
		}
		detail := p.Detail
		if p.Error != "" {
			if detail != "" {
				detail += "；"
			}
			detail += "错误：" + p.Error
		}
		fmt.Fprintf(b, "| `%s` | %s | %d | %s |\n", p.Name, result, p.MS, mdEscape(detail, 240))
	}
	b.WriteString("\n")
}

// engineHelp 给出对应引擎的启动方式，满足 AC-7“写明获取方式”。
func engineHelp(engine string) string {
	if engine == engineWebView2 {
		return strings.Join([]string{
			"获取方式（任选其一，需 WebView2 Fixed 109 运行时）：",
			"",
			"```powershell",
			"# 1) 宿主模式：暴露 browser 级 webSocketDebuggerUrl",
			"go run ./cmd/win7harness --browser-host -port 9223 -runtime third_party\\webview2\\runtime\\109.0.1518.78\\x64",
			"go run ./cmd/cdp_probe -engine webview2 -base http://127.0.0.1:9223 -out docs",
			"# 2) 探针程序（仅有可用 WebView2 运行时的 Win7/Win10 桌面会话）",
			"go run ./cmd/webview2probe -runtime <dir> -debug -auto-close 5s",
			"```",
			"",
			"运行时通过 `scripts/fetch_webview2.ps1` 获取；未安装时本引擎标记 `unreachable`，原因见上。",
			"若宿主未暴露 browser 级 ws（只有 page 级），记录该结论本身即可——它决定 M2 适配器上限（ADR-001 / FR-0.3）。",
			"",
		}, "\n")
	}
	return strings.Join([]string{
		"获取方式：",
		"",
		"```powershell",
		"powershell -File scripts\\fetch_chromium109.ps1 -Arch x64",
		"powershell -File scripts\\stage_chromium109.ps1 -Dist dist -Arch x64",
		"dist\\chromium109\\x64\\chrome.exe --headless --remote-debugging-port=9222 --user-data-dir=%TEMP%\\w7h109 about:blank",
		"go run ./cmd/cdp_probe -base http://127.0.0.1:9222 -out docs -probe=all -url http://127.0.0.1:18080/oopif.html",
		"```",
		"",
	}, "\n")
}

func mdEscape(s string, limit int) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	r := []rune(s)
	if limit > 0 && len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
