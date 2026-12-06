package tools

import (
	"fmt"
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
    "selector":{"type":"string","description":"可选 CSS 选择器（无编号时兜底）"},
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
	res, err := browser.Default().Open(baseContext(ctx), currentBrowserCfg(), rawURL)
	if err != nil {
		return Result{}, err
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
	res, err := browser.Default().Observe(baseContext(ctx), bcfg, opt, wantShot)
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
		return Result{}, err
	}
	if mutating {
		desc := fmt.Sprintf("动作=%s", req.Action)
		if el.ID > 0 {
			desc += fmt.Sprintf(" 元素=#%d <%s> %q", el.ID, el.Tag, el.Label)
		} else if req.Key != "" {
			desc += " 按键=" + req.Key
		}
		if bcfg.Mode != "interactive" {
			return Result{}, fmt.Errorf("当前浏览器处于只读抓取模式，已拦截疑似提交/修改操作（%s）。如需提交，请在「设置 → 浏览器自动化」切换为交互模式", desc)
		}
		if ctx == nil || ctx.Confirm == nil {
			return Result{}, fmt.Errorf("无人值守或无确认通道时拒绝网页写操作（%s）", desc)
		}
		if !ctx.Confirm("确认网页写入/提交操作", "即将在内网网页执行可能修改数据的操作：\n"+desc+"\n\n请确认是否继续？") {
			return Result{}, fmt.Errorf("用户拒绝了网页写操作（%s）", desc)
		}
	}

	if ctx != nil && ctx.Progress != nil {
		ctx.Progress("执行网页交互：" + req.Action)
	}
	res, err := browser.Default().ExecuteAct(baseContext(ctx), bcfg, req)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Output: fmt.Sprintf("%s\n当前标题: %s\n当前 URL: %s\n（如需查看变化后的内容，请调用 browser_observe）", res.Message, res.Title, res.URL),
		Title:  "网页交互",
	}, nil
}

func runBrowserTabs(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.TrimSpace(Get(args, "action"))
	if action == "" {
		action = "list"
	}
	target := strings.TrimSpace(Get(args, "target"))
	out, err := browser.Default().Tabs(baseContext(ctx), currentBrowserCfg(), action, target)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: out, Title: "浏览器标签页"}, nil
}

func runBrowserClose(ctx *Context, args map[string]interface{}) (Result, error) {
	browser.Default().CloseAutomation()
	return Result{Output: "已关闭后台自动化浏览器进程（登录态已保留）。", Title: "浏览器已关闭"}, nil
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
