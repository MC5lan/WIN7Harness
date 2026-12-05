package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// LoadReport 读取历史报告 JSON。旧报告没有 version/model 字段也能用。
func LoadReport(path string) (Report, error) {
	var r Report
	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	// 兼容只有 results 的手写基线：缺 pass/fail 时现算。
	if len(r.Results) > 0 && r.Pass+r.Fail == 0 {
		for _, x := range r.Results {
			if x.Status == "pass" {
				r.Pass++
			} else {
				r.Fail++
			}
		}
	}
	return r, nil
}

// CheckBaseline 检查已发布基线能否继续使用，不调用模型。
//
// errors 表示基线不可用（缺任务、重复任务、未知任务、状态非法）；
// warnings 表示仍可用但已过期（版本不一致、未标注模型、计数字段不一致）。
// 版本不一致不直接失败，因为公开 CI 通常没有跑真实模型的凭据；发布前应
// 用 -strict-baseline 把 warning 也当成失败，强制刷新基线。
func CheckBaseline(base Report, tasks []Task, currentVersion string) (warnings, errs []string) {
	if len(base.Results) == 0 {
		return nil, []string{"基线没有 results"}
	}
	known := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		known[t.ID] = true
	}
	seen := make(map[string]int, len(base.Results))
	pass, fail := 0, 0
	for _, r := range base.Results {
		seen[r.ID]++
		switch r.Status {
		case "pass":
			pass++
		case "fail":
			fail++
		default:
			errs = append(errs, fmt.Sprintf("任务 %s 的状态 %q 非法", r.ID, r.Status))
		}
	}
	for _, t := range tasks {
		switch seen[t.ID] {
		case 0:
			errs = append(errs, "基线缺少任务 "+t.ID)
		case 1:
			// ok
		default:
			errs = append(errs, fmt.Sprintf("基线重复任务 %s（%d 次）", t.ID, seen[t.ID]))
		}
	}
	for id := range seen {
		if !known[id] {
			errs = append(errs, "基线包含未知任务 "+id)
		}
	}
	if base.Pass != pass || base.Fail != fail {
		warnings = append(warnings, fmt.Sprintf("基线 pass/fail=%d/%d 与 results 统计=%d/%d 不一致", base.Pass, base.Fail, pass, fail))
	}
	if strings.TrimSpace(base.Version) == "" {
		warnings = append(warnings, "基线未标注版本")
	} else if strings.TrimSpace(currentVersion) != "" && base.Version != currentVersion {
		warnings = append(warnings, fmt.Sprintf("基线版本 %s 与当前 %s 不一致，发布前应重跑模型并更新", base.Version, currentVersion))
	}
	if strings.TrimSpace(base.Model) == "" {
		warnings = append(warnings, "基线未标注模型")
	}
	sort.Strings(warnings)
	sort.Strings(errs)
	return warnings, errs
}

// Comparison 是当前报告与基线的逐任务差异。
type Comparison struct {
	BasePass    int      `json:"base_pass"`
	CurPass     int      `json:"cur_pass"`
	BaseTotal   int      `json:"base_total"`
	CurTotal    int      `json:"cur_total"`
	BaseVersion string   `json:"base_version,omitempty"`
	CurVersion  string   `json:"cur_version,omitempty"`
	Regressed   []string `json:"regressed,omitempty"` // 基线 pass，本次 fail
	Fixed       []string `json:"fixed,omitempty"`     // 基线 fail，本次 pass
	Missing     []string `json:"missing,omitempty"`   // 本次没跑到的基线任务
	Extra       []string `json:"extra,omitempty"`     // 基线没有的新任务
}

// Compare 按任务 ID 对齐两份报告。任务集合变化本身也是信息，不静默吞掉。
func Compare(base, cur Report) Comparison {
	c := Comparison{
		BasePass: base.Pass, CurPass: cur.Pass,
		BaseTotal: len(base.Results), CurTotal: len(cur.Results),
		BaseVersion: base.Version, CurVersion: cur.Version,
	}
	baseByID := make(map[string]Result, len(base.Results))
	curByID := make(map[string]Result, len(cur.Results))
	for _, x := range base.Results {
		baseByID[x.ID] = x
	}
	for _, x := range cur.Results {
		curByID[x.ID] = x
	}
	for id, b := range baseByID {
		cx, ok := curByID[id]
		if !ok {
			c.Missing = append(c.Missing, id)
			continue
		}
		if b.Status == "pass" && cx.Status != "pass" {
			c.Regressed = append(c.Regressed, id)
		}
		if b.Status != "pass" && cx.Status == "pass" {
			c.Fixed = append(c.Fixed, id)
		}
	}
	for id := range curByID {
		if _, ok := baseByID[id]; !ok {
			c.Extra = append(c.Extra, id)
		}
	}
	sort.Strings(c.Regressed)
	sort.Strings(c.Fixed)
	sort.Strings(c.Missing)
	sort.Strings(c.Extra)
	return c
}

// OK 判断是否达到基线。maxDrop 允许的通过数下降；缺失任务永远不算通过，
// 因为只跑一半任务再报“全绿”会掩盖回归。
func (c Comparison) OK(maxDrop int) bool {
	if maxDrop < 0 {
		maxDrop = 0
	}
	if len(c.Missing) > 0 {
		return false
	}
	// 通过数持平但“一个回归换一个修复”同样不算达标；maxDrop 才能显式放宽。
	if len(c.Regressed) > maxDrop {
		return false
	}
	return c.CurPass >= c.BasePass-maxDrop
}

// Markdown 生成一眼能看懂的对比。
func (c Comparison) Markdown() string {
	var b strings.Builder
	b.WriteString("## Bench 基线对比\n\n")
	fmt.Fprintf(&b, "- 基线：%s %d/%d\n", versionLabel(c.BaseVersion), c.BasePass, c.BaseTotal)
	fmt.Fprintf(&b, "- 本次：%s %d/%d\n", versionLabel(c.CurVersion), c.CurPass, c.CurTotal)
	delta := c.CurPass - c.BasePass
	fmt.Fprintf(&b, "- 通过数变化：%+d\n", delta)
	if len(c.Regressed) > 0 {
		fmt.Fprintf(&b, "- **回归**：%s\n", strings.Join(c.Regressed, ", "))
	}
	if len(c.Fixed) > 0 {
		fmt.Fprintf(&b, "- 修复：%s\n", strings.Join(c.Fixed, ", "))
	}
	if len(c.Missing) > 0 {
		fmt.Fprintf(&b, "- **未跑到的基线任务**：%s\n", strings.Join(c.Missing, ", "))
	}
	if len(c.Extra) > 0 {
		fmt.Fprintf(&b, "- 新增任务：%s\n", strings.Join(c.Extra, ", "))
	}
	return b.String()
}

func versionLabel(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(未标注版本)"
	}
	return v
}
