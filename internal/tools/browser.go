package tools

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"win7harness/internal/browser"
	"win7harness/internal/core"
	"win7harness/internal/llm"
)

func init() {
	register(Tool{
		Name: "browser_open",
		Desc: "用内置受控浏览器打开一个内网网页（支持 JS 渲染与已保存的登录态）。" +
			"只能访问「设置 → 浏览器自动化」白名单内的 http/https 地址；打开后请调用 browser_observe 读取页面正文、表格和可交互元素编号。",
		Schema: `{
  "type":"object",
  "properties":{
    "url":{"type":"string","description":"要打开的完整网页地址（必须 http:// 或 https:// 开头，且在白名单内）"}
  },
  "required":["url"]
}`,
		Run: runBrowserOpen,
	})

	register(Tool{
		Name: "browser_observe",
		Desc: "观察当前浏览器页面：返回页面标题、URL、可读正文、Markdown 结构化表格以及带编号的可交互元素清单 [1]..[N]。" +
			"纯文本模型可直接根据表格与元素编号工作；仅在需要看图表/复杂排版时传 screenshot=true。",
		Schema: `{
  "type":"object",
  "properties":{
    "include_text":{"type":"boolean","description":"是否包含页面正文，默认 true"},
    "include_tables":{"type":"boolean","description":"是否提取页面表格为 Markdown，默认 true"},
    "include_elements":{"type":"boolean","description":"是否列出带编号的可交互控件，默认 true"},
    "screenshot":{"type":"boolean","description":"是否附带带编号角标的页面截图（仅多模态视觉模型需要），默认跟随设置"},
    "max_chars":{"type":"integer","description":"返回文本最大字数，默认 12000（低内存模式 6000）"}
  }
}`,
		Run: runBrowserObserve,
	})

	register(Tool{
		Name: "browser_act",
		Desc: "像人一样操控当前网页：支持 click（点击元素/翻页/筛选）、type（输入文本）、select（选下拉项）、press_key（按键）、scroll（滚动）、wait（等待）、back/forward（前进后退）。" +
			"优先使用 browser_observe 返回的 element 编号；只读模式下会自动拦截提交/删除/审批等修改内网数据的操作。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","description":"动作类型：click | type | select | press_key | scroll | wait | back | forward"},
    "element":{"type":"integer","description":"目标元素编号（来自 browser_observe）"},
    "selector":{"type":"string","description":"可选选择器：CSS、//xpath、text=、role=button[name=\"...\"]、label=、placeholder=、alt=、title=、testid=（与 element 同时给出时以 element 为准）"},
    "x":{"type":"number","description":"可选视口 X 坐标（兜底）"},
    "y":{"type":"number","description":"可选视口 Y 坐标（兜底）"},
    "text":{"type":"string","description":"type 要输入的文本，或 select 要匹配的选项文本/值"},
    "key":{"type":"string","description":"press_key 的按键名，如 Enter / Tab / Escape / PageDown"},
    "direction":{"type":"string","description":"scroll 方向：down（默认）/ up / top / bottom"},
    "ms":{"type":"integer","description":"wait 等待毫秒数（100~10000，默认 1000）"}
  },
  "required":["action"]
}`,
		Run: runBrowserAct,
	})

	register(Tool{
		Name: "browser_tabs",
		Desc: "查看、切换或关闭浏览器标签页（适用于点击链接新开标签页查看详情的场景）。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","description":"list（默认列出标签页）| switch（切换）| close（关闭）"},
    "target":{"type":"string","description":"switch 或 close 时的标签页序号（1 起）或 id"}
  }
}`,
		Run: runBrowserTabs,
	})

	register(Tool{
		Name: "browser_close",
		Desc: "关闭后台自动化浏览器进程以释放内存（不会清除已保存的内网登录态）。",
		Schema: `{
  "type":"object",
  "properties":{}
}`,
		Run: runBrowserClose,
	})

	register(Tool{
		Name: "browser_export_table",
		Desc: "把当前浏览器页面识别到的表格直接导出为工作区内的 CSV 文件（UTF-8 BOM，多页翻页可传 append=true 续写），随后可用 datatable 工具精确统计数量、分组和求和。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"保存路径（工作区内，必须 .csv 结尾，如 reports/oa_bugs.csv）"},
    "table":{"type":"integer","description":"要导出的表格序号（1 起）；0 或省略表示自动选择行数最多的表格"},
    "append":{"type":"boolean","description":"为 true 且目标文件已存在时跳过表头续写数据行（用于翻页累计导出）"}
  },
  "required":["path"]
}`,
		Run: runBrowserExportTable,
	})

	register(Tool{
		Name: "browser_downloads",
		Desc: "查看或复制受控浏览器下载目录中的文件（例如点击 OA 页面“导出 Excel/CSV”触发下载的文件）到工作区。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","description":"list（列出已下载文件，默认）| copy（复制到工作区）"},
    "file":{"type":"string","description":"action=copy 时要复制的下载文件名"},
    "dest":{"type":"string","description":"action=copy 时工作区内的目标相对路径（留空则放到工作区根目录同名文件）"}
  }
}`,
		Run: runBrowserDownloads,
	})
}

func currentBrowserCfg() core.BrowserConfig {
	cfg := core.Get()
	if cfg == nil {
		return core.BrowserConfig{Engine: "auto", Mode: "readonly", IdleTimeoutSec: 300}
	}
	b := cfg.Browser
	b.Normalize()
	return b
}

func runBrowserOpen(ctx *Context, args map[string]interface{}) (Result, error) {
	rawURL := strings.TrimSpace(Get(args, "url"))
	if rawURL == "" {
		return Result{}, fmt.Errorf("url 不能为空")
	}
	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("浏览器打开：" + rawURL)
	}
	res, err := browser.Default().OpenCore(baseContext(ctx), currentBrowserCfg(), rawURL)
	if err != nil {
		arts, _ := browser.ArtifactsFromError(err)
		return browserFailureResult(err, arts)
	}
	return Result{
		Output:  fmt.Sprintf("已打开页面：\n标题: %s\nURL: %s\n\n下一步请调用 browser_observe 读取正文、表格和元素编号。", res.Title, res.URL),
		Display: true,
		Title:   "浏览器打开",
	}, nil
}

func runBrowserObserve(ctx *Context, args map[string]interface{}) (Result, error) {
	bcfg := currentBrowserCfg()
	defaultMax := 12000
	if cfg := core.Get(); cfg != nil && cfg.LowMemory {
		defaultMax = 6000
	}
	maxChars := GetInt(args, "max_chars", defaultMax)
	if maxChars <= 0 {
		maxChars = defaultMax
	}
	if maxChars > 40000 {
		maxChars = 40000
	}

	opt := browser.ObserveOptions{
		IncludeText:     GetBool(args, "include_text", true),
		IncludeTables:   GetBool(args, "include_tables", true),
		IncludeElements: GetBool(args, "include_elements", true),
		MaxChars:        maxChars,
	}
	wantShot := GetBool(args, "screenshot", bcfg.ScreenshotDefault)

	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("读取网页内容与结构…")
	}
	res, err := browser.Default().ObserveCore(baseContext(ctx), bcfg, opt, wantShot)
	if err != nil {
		return Result{}, err
	}

	out := res.Text
	if wantShot && len(res.ScreenshotPNG) > 0 {
		outData, outMime := res.ScreenshotPNG, "image/png"
		if shrunk, sm, _, _, _, _, ok, serr := shrinkImage(outData, outMime, shrinkDefaultSide); serr == nil && ok {
			outData, outMime = shrunk, sm
		}
		if dataURL := llm.ImageDataURL(outMime, outData); dataURL != "" {
			out += "\n\n（页面截图已随本次结果发送给模型）\n[[img:" + dataURL + "]]"
		}
	}
	return Result{
		Output: out,
		Title:  "网页观察",
	}, nil
}

func runBrowserAct(ctx *Context, args map[string]interface{}) (Result, error) {
	bcfg := currentBrowserCfg()
	req := browser.ActRequest{
		Action:    strings.TrimSpace(Get(args, "action")),
		ElementID: GetInt(args, "element", 0),
		Selector:  strings.TrimSpace(Get(args, "selector")),
		X:         getFloatArg(args, "x"),
		Y:         getFloatArg(args, "y"),
		Text:      Get(args, "text"),
		Key:       strings.TrimSpace(Get(args, "key")),
		Direction: strings.TrimSpace(Get(args, "direction")),
		WaitMS:    GetInt(args, "ms", 1000),
	}
	if req.Action == "" {
		return Result{}, fmt.Errorf("action 不能为空")
	}

	el, mutating, err := browser.Default().InspectTarget(baseContext(ctx), bcfg, req)
	if err != nil {
		// AC-1 的“不存在的 selector”会在 InspectTarget 的 fail-closed 守卫处先失败，
		// 此时动作尚未进入 Locator；用同一 page 实现补抓一次产物。
		var arts *browser.FailureArtifacts
		if bcfg.Enabled && browser.IsBrowserError(err) && !browser.IsParameterError(err) {
			arts = browser.Default().CaptureFailureArtifacts(bcfg, req.Selector)
		}
		return browserFailureResult(err, arts)
	}
	if err := confirmBrowserWrite(ctx, bcfg, req, el, mutating); err != nil {
		return Result{}, err
	}

	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("执行网页交互：" + req.Action)
	}
	res, err := browser.Default().ActCore(baseContext(ctx), bcfg, req)
	if err != nil {
		arts, _ := browser.ArtifactsFromError(err)
		if arts == nil && bcfg.Enabled && browser.IsBrowserError(err) && !browser.IsParameterError(err) {
			// 目标解析/守卫前置错误没有进入 Locator，补抓一次。
			arts = browser.Default().CaptureFailureArtifacts(bcfg, req.Selector)
		}
		return browserFailureResult(err, arts)
	}
	return Result{
		Output: fmt.Sprintf("%s\n当前标题: %s\n当前 URL: %s\n（如需查看变化后的内容，请调用 browser_observe）", res.Message, res.Title, res.URL),
		Title:  "网页交互",
	}, nil
}

// toolFailureArtifactBudget 是失败产物回灌给模型的字符预算。
// 完整 DOM/console 仍保留在 artifacts.json，这里只压缩可变长摘要字段。
const toolFailureArtifactBudget = 8 * 1024

func browserFailurePayload(arts *browser.FailureArtifacts) (string, error) {
	view := arts.CompactForTool()
	if view == nil {
		return "", nil
	}
	for {
		b, err := json.Marshal(map[string]interface{}{"failure_artifacts": view})
		if err != nil {
			return "", err
		}
		if len(b) <= toolFailureArtifactBudget {
			return string(b), nil
		}
		// 不截断整段 JSON（会破坏结构），按可丢弃的诊断字段逐级收缩。
		switch {
		case len(view.ConsoleTail) > 0:
			view.ConsoleTail = nil
		case view.TargetHTML != "":
			view.TargetHTML = ""
		case view.DOMExcerpt != "":
			view.DOMExcerpt = ""
		default:
			return string(b), nil
		}
	}
}

// browserFailureResult 把失败产物挂到工具结果上。
//
// 仍然返回原 error（调用方/日志语义不变），agent 会在错误文本后追加
// Result.FailureArtifacts；没有产物时保持旧行为，不伪造结果。
func browserFailureResult(err error, arts *browser.FailureArtifacts) (Result, error) {
	if err == nil || arts == nil {
		return Result{}, err
	}
	payload, merr := browserFailurePayload(arts)
	if merr != nil || payload == "" {
		return Result{}, err
	}
	return Result{FailureArtifacts: payload, Title: "网页交互失败"}, err
}

// confirmBrowserWrite 落实只读拦截与人工确认（SPEC-026 AC-6）。
//
// 行为与迁移前一致：只读模式直接拒绝；交互模式必须有一次用户确认；
// 无人值守/无确认通道时拒绝；用户拒绝则不执行。抽成独立函数便于无浏览器单测。
func confirmBrowserWrite(ctx *Context, bcfg core.BrowserConfig, req browser.ActRequest, el browser.ElementInfo, mutating bool) error {
	if !mutating {
		return nil
	}
	desc := fmt.Sprintf("动作=%s", req.Action)
	if el.ID > 0 {
		desc += fmt.Sprintf(" 元素=#%d <%s> %q", el.ID, el.Tag, el.Label)
	} else if req.Key != "" {
		desc += " 按键=" + req.Key
	}
	if bcfg.Mode != "interactive" {
		return fmt.Errorf("当前浏览器处于只读抓取模式，已拦截疑似提交/修改操作（%s）。如需提交，请在「设置 → 浏览器自动化」切换为交互模式", desc)
	}
	if ctx == nil || ctx.Confirm == nil {
		return fmt.Errorf("无人值守或无确认通道时拒绝网页写操作（%s）", desc)
	}
	if !ctx.Confirm("确认网页写入/提交操作", "即将在内网网页执行可能修改数据的操作：\n"+desc+"\n\n请确认是否继续？") {
		return fmt.Errorf("用户拒绝了网页写操作（%s）", desc)
	}
	return nil
}

func runBrowserTabs(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.TrimSpace(Get(args, "action"))
	if action == "" {
		action = "list"
	}
	target := strings.TrimSpace(Get(args, "target"))
	out, err := browser.CoreTabs(browser.Default(), baseContext(ctx), currentBrowserCfg(), action, target)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: out, Title: "浏览器标签页"}, nil
}

func runBrowserClose(ctx *Context, args map[string]interface{}) (Result, error) {
	if err := browser.CoreClose(browser.Default(), baseContext(ctx), currentBrowserCfg()); err != nil {
		return Result{}, err
	}
	return Result{Output: "已关闭后台自动化浏览器进程（登录态已保留）。", Title: "浏览器已关闭"}, nil
}

func runBrowserExportTable(ctx *Context, args map[string]interface{}) (Result, error) {
	rawPath := strings.TrimSpace(Get(args, "path"))
	if rawPath == "" {
		return Result{}, fmt.Errorf("path 不能为空")
	}
	if !strings.EqualFold(filepath.Ext(rawPath), ".csv") {
		rawPath += ".csv"
	}
	p := core.ResolvePath(ctx.WorkDir, rawPath)
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	if err := guardEscapes(ctx, p, "写入"); err != nil {
		return Result{}, err
	}
	tableIdx := GetInt(args, "table", 0)
	appendMode := GetBool(args, "append", false)
	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("导出网页表格到 " + filepath.Base(p))
	}
	rows, headers, err := browser.CoreExportTablesCSV(browser.Default(), baseContext(ctx), currentBrowserCfg(), p, tableIdx, appendMode)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Output:  fmt.Sprintf("已导出 %d 行到 %s\n列：%s\n\n提示：若有多页，点击下一页并 browser_observe 后再次调用 browser_export_table(..., append=true) 即可续写；最后用 datatable 工具精确统计。", rows, p, strings.Join(headers, ", ")),
		Display: true,
		Title:   "导出网页表格",
	}, nil
}

func runBrowserDownloads(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		act = "list"
	}
	switch act {
	case "list":
		items, err := browser.CoreListDownloads(browser.Default(), baseContext(ctx), currentBrowserCfg())
		if err != nil {
			return Result{}, err
		}
		if len(items) == 0 {
			return Result{Output: "受控下载目录暂无文件：" + browser.DownloadsDir(), Title: "浏览器下载"}, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "受控下载目录：%s\n共 %d 个文件：\n", browser.DownloadsDir(), len(items))
		for _, it := range items {
			fmt.Fprintf(&b, "- %s (%s, %s)\n", it.Name, core.HumanSize(it.Size), it.ModTime.Format("01-02 15:04:05"))
		}
		return Result{Output: b.String(), Title: "浏览器下载"}, nil
	case "copy":
		file := strings.TrimSpace(Get(args, "file"))
		if file == "" {
			return Result{}, fmt.Errorf("file 不能为空")
		}
		dest := strings.TrimSpace(Get(args, "dest"))
		if dest == "" {
			dest = filepath.Base(file)
		}
		p := core.ResolvePath(ctx.WorkDir, dest)
		if err := core.ValidateWindowsPathSyntax(p); err != nil {
			return Result{}, err
		}
		if err := guardEscapes(ctx, p, "写入"); err != nil {
			return Result{}, err
		}
		n, err := browser.Default().CopyDownloadTo(file, p)
		if err != nil {
			return Result{}, err
		}
		return Result{
			Output:  fmt.Sprintf("已复制 %s (%s) 到 %s，现在可用 datatable 读取统计。", file, core.HumanSize(n), p),
			Display: true,
			Title:   "复制下载文件",
		}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 list / copy）", act)
	}
}

func getFloatArg(args map[string]interface{}, key string) float64 {
	if args == nil {
		return 0
	}
	switch v := args[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}
