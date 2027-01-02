package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser"
	pwcore "win7harness/internal/browser/core"
	core "win7harness/internal/core"
	"win7harness/internal/runner"
)

func init() {
	register(Tool{
		Name: "browser_storage",
		Desc: "读写当前活动 Context/页面的 Cookie、localStorage、sessionStorage 与 storageState（Chromium 109）：" +
			"get_cookies/set_cookies/delete_cookies/clear_cookies；get_local/set_local/remove_local/clear_local；get_session/set_session/remove_session/clear_session；" +
			"export_state/import_state（JSON 对象或字符串）/save_state/load_state（文件路径必须位于本地白名单；Encrypt=true 使用 Windows DPAPI，明文文件会提示风险）。" +
			"写入/导入/文件动作需要交互模式与用户确认；Get/Export 输出可能包含敏感值，不要写入日志或错误。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["get_cookies","set_cookies","delete_cookies","clear_cookies","get_local","set_local","remove_local","clear_local","get_session","set_session","remove_session","clear_session","export_state","import_state","save_state","load_state"],"description":"存储动作"},
    "cookies":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"value":{"type":"string"},"domain":{"type":"string"},"path":{"type":"string"},"expires":{"type":"number"},"http_only":{"type":"boolean"},"secure":{"type":"boolean"},"same_site":{"type":"string"}}},"description":"set_cookies/delete_cookies 的 Cookie 列表"},
    "name":{"type":"string","description":"单个 Cookie/Storage 键名（set_*/remove_* 可用）"},
    "key":{"type":"string","description":"name 的别名（Storage 键名）"},
    "value":{"type":"string","description":"set_local/set_session 的值"},
    "domain":{"type":"string","description":"单个 Cookie 的 domain（delete_cookies 过滤器）"},
    "path":{"type":"string","description":"Cookie path 或 storageState 文件路径"},
    "state":{"description":"import_state 的 storageState（对象或 JSON 字符串）"},
    "format":{"type":"string","enum":["playwright","netscape"],"description":"save_state/load_state 的文件格式"},
    "encrypt":{"type":"boolean","description":"save_state/load_state 是否使用 Windows DPAPI"}
  },
  "required":["action"]
}`,
		Run: runBrowserStorage,
	})
	register(Tool{
		Name: "browser_emulate",
		Desc: "对当前活动 Context 应用运行时仿真/权限（Chromium 109）：viewport、device（iphone-13/pixel-5/win7-small 预设）、user_agent、geolocation（省略/空表示重置）、timezone、locale、media、cpu、permissions（显式授予，默认拒绝）、reset_permissions；list_devices 只读列出内置预设。除 list_devices 外需要交互模式与用户确认；只影响浏览器上下文，不修改系统。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["viewport","device","user_agent","geolocation","timezone","locale","media","cpu","permissions","reset_permissions","list_devices"],"description":"仿真动作"},
    "device":{"type":"string","description":"设备预设名：iphone-13/pixel-5/win7-small"},
    "viewport":{"type":"object","properties":{"width":{"type":"integer"},"height":{"type":"integer"},"device_scale_factor":{"type":"number"},"mobile":{"type":"boolean"},"has_touch":{"type":"boolean"}}},
    "user_agent":{"type":"string"},
    "accept_language":{"type":"string"},
    "platform":{"type":"string"},
    "geolocation":{"type":"object","properties":{"latitude":{"type":"number"},"longitude":{"type":"number"},"accuracy":{"type":"number"}}},
    "timezone":{"type":"string"},
    "locale":{"type":"string"},
    "color_scheme":{"type":"string","enum":["light","dark",""]},
    "reduced_motion":{"type":"string","enum":["reduce","no-preference",""]},
    "cpu_rate":{"type":"number","description":"CPU 降速倍率（>=1；0/1 关闭）"},
    "permissions":{"type":"array","items":{"type":"string"},"description":"geolocation/notifications/clipboard-read/clipboard-write"},
    "origin":{"type":"string","description":"permissions 的可选 origin（省略表示全部 origin）"}
  },
  "required":["action"]
}`,
		Run: runBrowserEmulate,
	})
	register(Tool{
		Name: "browser_trace",
		Desc: "控制当前活动页的 Trace、录屏与视觉回归（Chromium 109，M6 能力）：" +
			"trace_start/trace_stop/trace_export（zip 查看器，默认脱敏）；video_start/video_stop/video_export（PNG 帧序列 zip，可选外部 ffmpeg WebM 需显式 ffmpeg_path）；" +
			"visual_capture/visual_compare（baseline_path + 可选 diff_path/阈值，mismatch 返回 matched=false 而不报错）/visual_approve（需要 approver，显式审批写入 baseline）；status 查看当前页能力。导出/审批/写差分图需要交互模式、用户确认与本地白名单路径；HAR 请用 browser_har。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["trace_start","trace_stop","trace_export","video_start","video_stop","video_export","visual_capture","visual_compare","visual_approve","status"],"description":"动作"},
    "locator":{"type":"string","description":"visual_* 的目标元素选择器"},
    "path":{"type":"string","description":"trace_export/video_export 的导出路径（白名单内）"},
    "webm_path":{"type":"string","description":"video_export 可选 WebM 输出路径（需同时给 ffmpeg_path）"},
    "ffmpeg_path":{"type":"string","description":"可选外部 ffmpeg 可执行文件路径（不内置）"},
    "fps":{"type":"integer","description":"可选 WebM 编码帧率"},
    "baseline_path":{"type":"string","description":"visual_compare/visual_approve 的 baseline PNG 路径（白名单内）"},
    "diff_path":{"type":"string","description":"visual_compare mismatch 时写差分图的路径（白名单内，可选）"},
    "pixel_threshold":{"type":"integer","description":"单像素通道差容忍 0..255（默认 0）"},
    "max_diff_pixels":{"type":"integer","description":"允许的差异像素数上限（默认 0）"},
    "max_diff_ratio":{"type":"number","description":"允许的差异像素比例上限 0..1（默认 0）"},
    "approver":{"type":"string","description":"visual_approve 的审批人（必填）"},
    "note":{"type":"string","description":"visual_approve 的审批备注"},
    "frame_id":{"type":"string","description":"可选审计 frameId"},
    "max_events":{"type":"integer"},"max_steps":{"type":"integer"},"max_network_entries":{"type":"integer"},
    "skip_screenshots":{"type":"boolean"},"skip_dom":{"type":"boolean"},
    "format":{"type":"string","description":"video_start 帧格式 png/jpeg，默认 png"},
    "quality":{"type":"integer","description":"jpeg 质量 0..100"},
    "max_width":{"type":"integer"},"max_height":{"type":"integer"},"every_nth_frame":{"type":"integer"},"max_frames":{"type":"integer"},"max_bytes":{"type":"integer"}
  },
  "required":["action"]
}`,
		Run: runBrowserTrace,
	})
	register(Tool{
		Name: "browser_run",
		Desc: "用内置 Runner 执行浏览器场景（YAML/JSON）：action=run（默认）运行 scenario（内联 YAML/JSON 字符串）或 path（工作区内场景文件），可设 workers/retries/timeout_ms/step_timeout_ms/fail_fast/tags/exclude_tags/vars/report_dir/video；report_dir（工作区内）会生成 report.html/junit.xml/report.json 与失败证据（screenshot/trace/HAR/可选 video）。action=validate/list 只校验/列出场景，不启动浏览器。run 需要交互模式与用户确认；path/report_dir 不允许逃逸工作区。失败场景以 [FAIL] 摘要返回而非工具错误。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["run","validate","list"],"description":"动作，默认 run"},
    "scenario":{"type":"string","description":"内联场景 YAML/JSON 字符串（与 path 二选一）"},
    "path":{"type":"string","description":"工作区内场景文件路径（与 scenario 二选一）"},
    "report_dir":{"type":"string","description":"工作区内报告目录（可选）"},
    "workers":{"type":"integer","description":"并行 worker 数 1..16，默认 1"},
    "retries":{"type":"integer","description":"失败重试次数 0..10，默认 0"},
    "timeout_ms":{"type":"integer","description":"场景超时毫秒（默认 60000）"},
    "step_timeout_ms":{"type":"integer","description":"步骤默认超时毫秒（默认 15000）"},
    "fail_fast":{"type":"boolean","description":"首个场景失败后不再开始新场景"},
    "tags":{"type":"array","items":{"type":"string"},"description":"包含标签（OR）"},
    "exclude_tags":{"type":"array","items":{"type":"string"},"description":"排除标签"},
    "vars":{"type":"object","description":"覆盖场景变量（字符串键值）"},
    "video":{"type":"boolean","description":"失败时额外录制视频"}
  }
}`,
		Run: runBrowserRun,
	})
}

func m7ScalarString(raw interface{}) (string, error) {
	switch v := raw.(type) {
	case string:
		return v, nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("必须是字符串/数值/布尔")
	}
}

func runBrowserStorage(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		return Result{}, fmt.Errorf("action 不能为空")
	}
	writeActions := map[string]bool{
		"set_cookies": true, "delete_cookies": true, "clear_cookies": true,
		"set_local": true, "remove_local": true, "clear_local": true,
		"set_session": true, "remove_session": true, "clear_session": true,
		"import_state": true, "save_state": true, "load_state": true,
	}
	readActions := map[string]bool{
		"get_cookies": true, "get_local": true, "get_session": true, "export_state": true,
	}
	if !writeActions[act] && !readActions[act] {
		return Result{}, fmt.Errorf("不支持的 action：%s", act)
	}
	if writeActions[act] {
		if _, err := m7RequireWriteMode(ctx, "浏览器存储写操作："+act); err != nil {
			return Result{}, err
		}
	}
	p, ctxID, _, err := m7ActivePage(ctx)
	if err != nil {
		return Result{}, err
	}
	c, err := m7OwnerContext(p)
	if err != nil {
		return Result{}, err
	}
	base := baseContext(ctx)
	switch act {
	case "get_cookies":
		store, ok := any(c).(pwcore.CookieStore)
		if !ok {
			return Result{}, pwcore.NewUnsupported("get_cookies", "Cookie 存储")
		}
		cookies, err := store.GetCookies(base)
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{
			Output: fmt.Sprintf("%s\nCookie 共 %d 条（内容敏感，勿写入日志）：\n%s", m7PageHeader(ctxID, p), len(cookies), m7OutputJSON(cookies)),
			Title:  "浏览器存储",
		}, nil
	case "set_cookies":
		store, ok := any(c).(pwcore.CookieStore)
		if !ok {
			return Result{}, pwcore.NewUnsupported("set_cookies", "Cookie 存储")
		}
		cookies, err := m7ParseCookiesArg(args)
		if err != nil {
			return Result{}, err
		}
		if err := store.SetCookies(base, cookies); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已写入 %d 条 Cookie", m7PageHeader(ctxID, p), len(cookies)), Title: "浏览器存储"}, nil
	case "delete_cookies":
		store, ok := any(c).(pwcore.CookieStore)
		if !ok {
			return Result{}, pwcore.NewUnsupported("delete_cookies", "Cookie 存储")
		}
		filters, err := m7ParseCookieFilters(args)
		if err != nil {
			return Result{}, err
		}
		if err := store.DeleteCookies(base, filters); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已按 %d 个过滤器删除 Cookie", m7PageHeader(ctxID, p), len(filters)), Title: "浏览器存储"}, nil
	case "clear_cookies":
		store, ok := any(c).(pwcore.CookieStore)
		if !ok {
			return Result{}, pwcore.NewUnsupported("clear_cookies", "Cookie 存储")
		}
		if err := store.ClearCookies(base); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已清空 Cookie", m7PageHeader(ctxID, p)), Title: "浏览器存储"}, nil
	case "get_local", "get_session":
		web, ok := any(p).(pwcore.WebStoragePage)
		if !ok {
			return Result{}, pwcore.NewUnsupported(act, "WebStorage 读写")
		}
		var items []pwcore.KeyValue
		if act == "get_local" {
			items, err = web.LocalStorage(base)
		} else {
			items, err = web.SessionStorage(base)
		}
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{
			Output: fmt.Sprintf("%s\n%sStorage 共 %d 条（内容敏感，勿写入日志）：\n%s", m7PageHeader(ctxID, p), map[bool]string{true: "local", false: "session"}[act == "get_local"], len(items), m7OutputJSON(items)),
			Title:  "浏览器存储",
		}, nil
	case "set_local", "set_session":
		web, ok := any(p).(pwcore.WebStoragePage)
		if !ok {
			return Result{}, pwcore.NewUnsupported(act, "WebStorage 读写")
		}
		key := firstNonEmptyString(Get(args, "key"), Get(args, "name"))
		if key == "" {
			return Result{}, fmt.Errorf("%s 需要 key（或 name）", act)
		}
		rawVal, ok := args["value"]
		if !ok {
			return Result{}, fmt.Errorf("%s 需要 value 参数", act)
		}
		val, err := m7ScalarString(rawVal)
		if err != nil {
			return Result{}, fmt.Errorf("value 无效：%v", err)
		}
		if act == "set_local" {
			err = web.SetLocalStorage(base, key, val)
		} else {
			err = web.SetSessionStorage(base, key, val)
		}
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已设置 %sStorage[%s]", m7PageHeader(ctxID, p), map[bool]string{true: "local", false: "session"}[act == "set_local"], key), Title: "浏览器存储"}, nil
	case "remove_local", "remove_session":
		web, ok := any(p).(pwcore.WebStoragePage)
		if !ok {
			return Result{}, pwcore.NewUnsupported(act, "WebStorage 读写")
		}
		key := firstNonEmptyString(Get(args, "key"), Get(args, "name"))
		if key == "" {
			return Result{}, fmt.Errorf("%s 需要 key（或 name）", act)
		}
		if act == "remove_local" {
			err = web.RemoveLocalStorage(base, key)
		} else {
			err = web.RemoveSessionStorage(base, key)
		}
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已移除 %sStorage[%s]", m7PageHeader(ctxID, p), map[bool]string{true: "local", false: "session"}[act == "remove_local"], key), Title: "浏览器存储"}, nil
	case "clear_local", "clear_session":
		web, ok := any(p).(pwcore.WebStoragePage)
		if !ok {
			return Result{}, pwcore.NewUnsupported(act, "WebStorage 读写")
		}
		if act == "clear_local" {
			err = web.ClearLocalStorage(base)
		} else {
			err = web.ClearSessionStorage(base)
		}
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已清空 %sStorage", m7PageHeader(ctxID, p), map[bool]string{true: "local", false: "session"}[act == "clear_local"]), Title: "浏览器存储"}, nil
	case "export_state":
		sm, ok := any(c).(pwcore.StorageStateManager)
		if !ok {
			return Result{}, pwcore.NewUnsupported("export_state", "Context storageState")
		}
		state, err := sm.ExportStorageState(base)
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{
			Output: fmt.Sprintf("%s\nstorageState：cookies=%d origins=%d（含敏感凭据，勿写入日志）\n%s",
				m7PageHeader(ctxID, p), len(state.Cookies), len(state.Origins), m7OutputJSON(state)),
			Title: "浏览器存储",
		}, nil
	case "import_state":
		sm, ok := any(c).(pwcore.StorageStateManager)
		if !ok {
			return Result{}, pwcore.NewUnsupported("import_state", "Context storageState")
		}
		raw, ok := args["state"]
		if !ok || raw == nil {
			return Result{}, fmt.Errorf("import_state 需要 state（对象或 JSON 字符串）")
		}
		var data []byte
		switch v := raw.(type) {
		case string:
			data = []byte(v)
		default:
			b, jerr := json.Marshal(v)
			if jerr != nil {
				return Result{}, fmt.Errorf("state 无法序列化：%v", jerr)
			}
			data = b
		}
		state, perr := pwcore.ParseStorageState(data, pwcore.StorageStateFormatPlaywright)
		if perr != nil {
			return Result{}, perr
		}
		if err := sm.ImportStorageState(base, state); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已导入 storageState：cookies=%d origins=%d", m7PageHeader(ctxID, p), len(state.Cookies), len(state.Origins)), Title: "浏览器存储"}, nil
	case "save_state":
		pathArg := strings.TrimSpace(Get(args, "path"))
		if pathArg == "" {
			return Result{}, fmt.Errorf("save_state 需要 path（白名单内输出路径）")
		}
		sm, ok := any(c).(pwcore.StorageStateManager)
		if !ok {
			return Result{}, pwcore.NewUnsupported("save_state", "Context storageState")
		}
		res, err := sm.SaveStorageStateFile(base, pathArg, pwcore.StorageStateFileOptions{
			Format: strings.TrimSpace(Get(args, "format")), Encrypt: GetBool(args, "encrypt", false),
		})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		warn := "明文 JSON 文件（含 Cookie/登录态），请妥善保管权限"
		if res.Encrypted {
			warn = "DPAPI 密文文件"
		}
		return Result{Output: fmt.Sprintf("%s\nstorageState 已保存：path=%s bytes=%d sha256=%s format=%s encrypted=%t cookies=%d origins=%d\n提示：%s",
			m7PageHeader(ctxID, p), res.Path, res.Bytes, res.SHA256, res.Format, res.Encrypted, res.Cookies, res.Origins, warn), Title: "浏览器存储", Display: true}, nil
	case "load_state":
		pathArg := strings.TrimSpace(Get(args, "path"))
		if pathArg == "" {
			return Result{}, fmt.Errorf("load_state 需要 path（白名单内输入路径）")
		}
		sm, ok := any(c).(pwcore.StorageStateManager)
		if !ok {
			return Result{}, pwcore.NewUnsupported("load_state", "Context storageState")
		}
		state, err := sm.LoadStorageStateFile(base, pathArg, pwcore.StorageStateFileOptions{
			Format: strings.TrimSpace(Get(args, "format")), Encrypt: GetBool(args, "encrypt", false),
		})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		if err := sm.ImportStorageState(base, state); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n已从文件加载并导入 storageState：cookies=%d origins=%d", m7PageHeader(ctxID, p), len(state.Cookies), len(state.Origins)), Title: "浏览器存储"}, nil
	}
	return Result{}, fmt.Errorf("不支持的 action：%s", act)
}

func m7ParseCookiesArg(args map[string]interface{}) ([]pwcore.Cookie, error) {
	raw, ok := args["cookies"]
	var list []interface{}
	if ok && raw != nil {
		switch v := raw.(type) {
		case []interface{}:
			list = v
		case map[string]interface{}:
			list = []interface{}{v}
		default:
			return nil, fmt.Errorf("cookies 必须是数组")
		}
	} else {
		if strings.TrimSpace(Get(args, "name")) == "" {
			return nil, fmt.Errorf("set_cookies 需要 cookies 数组，或提供 name/value/domain")
		}
		single := map[string]interface{}{
			"name": Get(args, "name"), "value": Get(args, "value"),
			"domain": Get(args, "domain"), "path": Get(args, "path"),
		}
		if rawSS, ok := args["same_site"]; ok {
			single["same_site"] = rawSS
		}
		if rawHTTP, ok := args["http_only"]; ok {
			single["http_only"] = rawHTTP
		}
		if rawSec, ok := args["secure"]; ok {
			single["secure"] = rawSec
		}
		list = []interface{}{single}
	}
	out := make([]pwcore.Cookie, 0, len(list))
	for i, it := range list {
		m, ok := it.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("cookies[%d] 必须是对象", i)
		}
		ck := pwcore.Cookie{
			Name:     Get(m, "name"),
			Value:    Get(m, "value"),
			Domain:   Get(m, "domain"),
			Path:     Get(m, "path"),
			HTTPOnly: GetBool(m, "http_only", GetBool(m, "httpOnly", false)),
			Secure:   GetBool(m, "secure", false),
			SameSite: firstNonEmptyString(Get(m, "same_site"), Get(m, "sameSite")),
		}
		if v, ok := numArg(m, "expires"); ok {
			ck.Expires = v
		}
		nc, err := ck.Normalize()
		if err != nil {
			return nil, fmt.Errorf("cookies[%d] 无效：%v", i, err)
		}
		out = append(out, nc)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("cookies 不能为空")
	}
	return out, nil
}

func m7ParseCookieFilters(args map[string]interface{}) ([]pwcore.Cookie, error) {
	raw, ok := args["cookies"]
	if !ok || raw == nil {
		name := strings.TrimSpace(Get(args, "name"))
		if name == "" {
			return nil, fmt.Errorf("delete_cookies 需要 cookies 过滤器数组，或提供 name")
		}
		return []pwcore.Cookie{{Name: name, Domain: strings.TrimSpace(Get(args, "domain")), Path: strings.TrimSpace(Get(args, "path"))}}, nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("cookies 必须是过滤器数组")
	}
	out := make([]pwcore.Cookie, 0, len(list))
	for i, it := range list {
		m, ok := it.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("cookies[%d] 必须是对象", i)
		}
		f := pwcore.Cookie{Name: strings.TrimSpace(Get(m, "name")), Domain: strings.TrimSpace(Get(m, "domain")), Path: strings.TrimSpace(Get(m, "path"))}
		if f.Name == "" {
			return nil, fmt.Errorf("cookies[%d] 缺少 name", i)
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("cookies 过滤器不能为空")
	}
	return out, nil
}

func runBrowserEmulate(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		return Result{}, fmt.Errorf("action 不能为空")
	}
	if act == "list_devices" {
		return Result{Output: m7OutputJSON(pwcore.DevicePresets()), Title: "设备预设"}, nil
	}
	valid := map[string]bool{
		"viewport": true, "device": true, "user_agent": true, "geolocation": true,
		"timezone": true, "locale": true, "media": true, "cpu": true,
		"permissions": true, "reset_permissions": true,
	}
	if !valid[act] {
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 %s）", act, "viewport/device/user_agent/geolocation/timezone/locale/media/cpu/permissions/reset_permissions/list_devices")
	}
	if _, err := m7RequireWriteMode(ctx, "浏览器仿真/权限修改："+act); err != nil {
		return Result{}, err
	}
	p, ctxID, _, err := m7ActivePage(ctx)
	if err != nil {
		return Result{}, err
	}
	c, err := m7OwnerContext(p)
	if err != nil {
		return Result{}, err
	}
	base := baseContext(ctx)
	emu, _ := any(c).(pwcore.EmulationController)
	perm, _ := any(c).(pwcore.PermissionManager)
	needEmu := func() error {
		if emu == nil {
			return pwcore.NewUnsupported("emulate."+act, "EmulationController")
		}
		return nil
	}
	var summary string
	switch act {
	case "viewport":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		raw, ok := args["viewport"]
		if !ok || raw == nil {
			return Result{}, fmt.Errorf("viewport 需要对象 {width,height,device_scale_factor,mobile,has_touch}")
		}
		vm, ok := jsonObjectArg(raw)
		if !ok {
			return Result{}, fmt.Errorf("viewport 必须是对象")
		}
		opts, err := m7ContextOptionsFromArgs(map[string]interface{}{"viewport": vm})
		if err != nil {
			return Result{}, err
		}
		if err := emu.SetViewport(base, opts.Viewport); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("viewport=%dx%d dpr=%v mobile=%t", opts.Viewport.Width, opts.Viewport.Height, opts.Viewport.DeviceScaleFactor, opts.Viewport.Mobile)
	case "device":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		name := strings.TrimSpace(Get(args, "device"))
		if name == "" {
			return Result{}, fmt.Errorf("device 需要预设名（iphone-13/pixel-5/win7-small）")
		}
		preset, ok := pwcore.LookupDevicePreset(name)
		if !ok {
			return Result{}, fmt.Errorf("未知设备预设 %q（支持 iphone-13/pixel-5/win7-small）", name)
		}
		vp := preset.Viewport
		if err := emu.SetViewport(base, &vp); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		if err := emu.SetUserAgent(base, preset.UserAgent, preset.AcceptLanguage, preset.Platform); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("device=%s viewport=%dx%d dpr=%v", preset.Name, vp.Width, vp.Height, vp.DeviceScaleFactor)
	case "user_agent":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		if _, ok := args["user_agent"]; !ok {
			return Result{}, fmt.Errorf("user_agent 动作需要 user_agent 参数（空字符串表示重置）")
		}
		ua := Get(args, "user_agent")
		accept := Get(args, "accept_language")
		platform := Get(args, "platform")
		if err := emu.SetUserAgent(base, ua, accept, platform); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("user_agent 已设置（length=%d）", len([]rune(ua)))
	case "geolocation":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		raw, ok := args["geolocation"]
		if !ok || raw == nil {
			if err := emu.SetGeolocation(base, nil); err != nil {
				return Result{}, m7WrapErr(ctxID, p, err)
			}
			summary = "geolocation 已重置"
			break
		}
		gm, ok := jsonObjectArg(raw)
		if !ok {
			return Result{}, fmt.Errorf("geolocation 必须是对象 {latitude,longitude,accuracy}")
		}
		lat, hasLat := numArg(gm, "latitude")
		lon, hasLon := numArg(gm, "longitude")
		if !hasLat || !hasLon {
			return Result{}, fmt.Errorf("geolocation 需要 latitude 与 longitude")
		}
		geo := &pwcore.Geolocation{Latitude: lat, Longitude: lon}
		if acc, ok := numArg(gm, "accuracy"); ok {
			geo.Accuracy = acc
		}
		if err := pwcore.ValidateGeolocation(geo); err != nil {
			return Result{}, err
		}
		if err := emu.SetGeolocation(base, geo); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("geolocation=(%.4f,%.4f,acc=%.1f)", geo.Latitude, geo.Longitude, geo.Accuracy)
	case "timezone":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		if _, ok := args["timezone"]; !ok {
			return Result{}, fmt.Errorf("timezone 动作需要 timezone 参数（空字符串尝试重置）")
		}
		tz := strings.TrimSpace(Get(args, "timezone"))
		if err := emu.SetTimezone(base, tz); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = "timezone=" + tz
	case "locale":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		if _, ok := args["locale"]; !ok {
			return Result{}, fmt.Errorf("locale 动作需要 locale 参数")
		}
		loc := strings.TrimSpace(Get(args, "locale"))
		if err := emu.SetLocale(base, loc); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = "locale=" + loc
	case "media":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		cs, err := pwcore.NormalizeColorScheme(Get(args, "color_scheme"))
		if err != nil {
			return Result{}, err
		}
		rm, err := pwcore.NormalizeReducedMotion(Get(args, "reduced_motion"))
		if err != nil {
			return Result{}, err
		}
		if err := emu.SetEmulatedMedia(base, cs, rm); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("color_scheme=%q reduced_motion=%q", cs, rm)
	case "cpu":
		if err := needEmu(); err != nil {
			return Result{}, err
		}
		rate, ok := numArg(args, "cpu_rate", "cpu_throttling_rate")
		if !ok {
			return Result{}, fmt.Errorf("cpu 动作需要 cpu_rate 参数")
		}
		if err := pwcore.ValidateCPUThrottlingRate(rate); err != nil {
			return Result{}, err
		}
		if err := emu.SetCPUThrottlingRate(base, rate); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("cpu_rate=%.2f", rate)
	case "permissions":
		if perm == nil {
			return Result{}, pwcore.NewUnsupported("emulate.permissions", "PermissionManager")
		}
		list, err := m7StringListArg(args["permissions"])
		if err != nil {
			return Result{}, fmt.Errorf("permissions 无效：%v", err)
		}
		if len(list) == 0 {
			return Result{}, fmt.Errorf("permissions 动作需要非空 permissions 数组")
		}
		perms := make([]pwcore.Permission, 0, len(list))
		for _, s := range list {
			perms = append(perms, pwcore.Permission(strings.TrimSpace(s)))
		}
		origin := strings.TrimSpace(Get(args, "origin"))
		if err := perm.GrantPermissions(base, perms, origin); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = fmt.Sprintf("permissions=%s origin=%q", strings.Join(list, ","), origin)
	case "reset_permissions":
		if perm == nil {
			return Result{}, pwcore.NewUnsupported("emulate.reset_permissions", "PermissionManager")
		}
		if err := perm.ResetPermissions(base); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		summary = "permissions 已重置为默认拒绝"
	}
	return Result{Output: fmt.Sprintf("%s\n仿真已应用：action=%s %s", m7PageHeader(ctxID, p), act, summary), Title: "浏览器仿真"}, nil
}

func runBrowserTrace(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		return Result{}, fmt.Errorf("action 不能为空")
	}
	writeAction := act == "trace_export" || act == "video_export" || act == "visual_approve" ||
		(act == "visual_compare" && strings.TrimSpace(Get(args, "diff_path")) != "")
	var bcfg core.BrowserConfig
	var err error
	if writeAction {
		desc := "Trace/录屏/视觉动作：" + act
		if act == "video_export" {
			if ff := strings.TrimSpace(Get(args, "ffmpeg_path")); ff != "" {
				desc += "（外部 ffmpeg：" + ff + "）"
			}
		}
		bcfg, err = m7RequireWriteMode(ctx, desc)
		if err != nil {
			return Result{}, err
		}
	} else {
		bcfg = currentBrowserCfg()
		if !bcfg.Enabled {
			return Result{}, fmt.Errorf("浏览器自动化尚未启用，请先到「设置 → 浏览器自动化」开启")
		}
	}
	_ = bcfg
	p, ctxID, _, err := m7ActivePage(ctx)
	if err != nil {
		return Result{}, err
	}
	base := baseContext(ctx)
	switch act {
	case "status":
		_, hasTrace := any(p).(pwcore.TraceRecorder)
		_, hasVideo := any(p).(pwcore.ScreencastRecorder)
		_, hasVisual := any(p).(pwcore.VisualRegression)
		return Result{Output: fmt.Sprintf("%s\ntrace=%t video=%t visual=%t", m7PageHeader(ctxID, p), hasTrace, hasVideo, hasVisual), Title: "Trace/录屏/视觉"}, nil
	case "trace_start":
		tr, ok := any(p).(pwcore.TraceRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("trace_start", "Trace 采集")
		}
		opt := pwcore.TraceOptions{
			MaxEvents:         GetInt(args, "max_events", 0),
			MaxSteps:          GetInt(args, "max_steps", 0),
			MaxNetworkEntries: GetInt(args, "max_network_entries", 0),
			SkipScreenshots:   GetBool(args, "skip_screenshots", false),
			SkipDOM:           GetBool(args, "skip_dom", false),
		}
		if err := tr.StartTrace(base, opt); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\nTrace 录制已开始（默认脱敏；操作页面后调用 action=trace_stop，再 action=trace_export 导出到白名单路径）。", m7PageHeader(ctxID, p)), Title: "Trace"}, nil
	case "trace_stop":
		tr, ok := any(p).(pwcore.TraceRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("trace_stop", "Trace 采集")
		}
		sum, err := tr.StopTrace(base)
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\nTrace 已停止：%s", m7PageHeader(ctxID, p), m7OutputJSON(sum)), Title: "Trace"}, nil
	case "trace_export":
		pathArg := strings.TrimSpace(Get(args, "path"))
		if pathArg == "" {
			return Result{}, fmt.Errorf("trace_export 需要 path（白名单内输出路径）")
		}
		tr, ok := any(p).(pwcore.TraceRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("trace_export", "Trace 采集")
		}
		res, err := tr.ExportTrace(base, pwcore.TraceExportOptions{Path: pathArg, FrameID: strings.TrimSpace(Get(args, "frame_id"))})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\nTrace 已导出：path=%s size=%d sha256=%s\n摘要：%s", m7PageHeader(ctxID, p), res.Path, res.Size, res.SHA256, m7OutputJSON(res.Summary)), Title: "Trace", Display: true}, nil
	case "video_start":
		sr, ok := any(p).(pwcore.ScreencastRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("video_start", "录屏")
		}
		opt := pwcore.ScreencastOptions{
			Format:        strings.TrimSpace(Get(args, "format")),
			Quality:       GetInt(args, "quality", 0),
			MaxWidth:      GetInt(args, "max_width", 0),
			MaxHeight:     GetInt(args, "max_height", 0),
			EveryNthFrame: GetInt(args, "every_nth_frame", 0),
			MaxFrames:     GetInt(args, "max_frames", 0),
			MaxBytes:      int64(GetInt(args, "max_bytes", 0)),
		}
		if err := sr.StartScreencast(base, opt); err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n录屏帧捕获已开始（PNG 帧序列；操作页面后 action=video_stop，再 action=video_export）。", m7PageHeader(ctxID, p)), Title: "录屏"}, nil
	case "video_stop":
		sr, ok := any(p).(pwcore.ScreencastRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("video_stop", "录屏")
		}
		sum, err := sr.StopScreencast(base)
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n录屏已停止：%s", m7PageHeader(ctxID, p), m7OutputJSON(sum)), Title: "录屏"}, nil
	case "video_export":
		pathArg := strings.TrimSpace(Get(args, "path"))
		if pathArg == "" {
			return Result{}, fmt.Errorf("video_export 需要 path（帧序列 zip 输出路径）")
		}
		sr, ok := any(p).(pwcore.ScreencastRecorder)
		if !ok {
			return Result{}, pwcore.NewUnsupported("video_export", "录屏")
		}
		res, err := sr.ExportScreencast(base, pwcore.ScreencastExportOptions{
			Path: pathArg, WebMPath: strings.TrimSpace(Get(args, "webm_path")),
			FFmpegPath: strings.TrimSpace(Get(args, "ffmpeg_path")), FrameID: strings.TrimSpace(Get(args, "frame_id")),
			FPS: GetInt(args, "fps", 0),
		})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		out := fmt.Sprintf("%s\n录屏已导出：path=%s size=%d sha256=%s\n摘要：%s", m7PageHeader(ctxID, p), res.Path, res.Size, res.SHA256, m7OutputJSON(res.Summary))
		if res.WebM != nil {
			out += fmt.Sprintf("\nWebM：path=%s size=%d sha256=%s", res.WebM.Path, res.WebM.Size, res.WebM.SHA256)
		}
		return Result{Output: out, Title: "录屏", Display: true}, nil
	case "visual_capture":
		locator := m7LocatorArg(args)
		if locator == "" {
			return Result{}, fmt.Errorf("visual_capture 需要 locator")
		}
		if _, err := m7NthArg(args); err != nil {
			return Result{}, err
		}
		if nth, _ := m7NthArg(args); nth != nil {
			return Result{}, fmt.Errorf("visual_* 暂不支持 nth，请使用唯一选择器")
		}
		vr, ok := any(p).(pwcore.VisualRegression)
		if !ok {
			return Result{}, pwcore.NewUnsupported("visual_capture", "视觉回归")
		}
		cap, err := vr.CaptureLocator(base, locator)
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\n视觉截图成功：selector=%q width=%d height=%d bytes=%d sha256=%s clip=(%.1f,%.1f,%.1f,%.1f)",
			m7PageHeader(ctxID, p), cap.Selector, cap.Width, cap.Height, cap.Bytes, cap.SHA256, cap.Clip.X, cap.Clip.Y, cap.Clip.Width, cap.Clip.Height), Title: "视觉回归"}, nil
	case "visual_compare":
		locator := m7LocatorArg(args)
		if locator == "" {
			return Result{}, fmt.Errorf("visual_compare 需要 locator")
		}
		baseline := strings.TrimSpace(Get(args, "baseline_path"))
		if baseline == "" {
			return Result{}, fmt.Errorf("visual_compare 需要 baseline_path")
		}
		if nth, _ := m7NthArg(args); nth != nil {
			return Result{}, fmt.Errorf("visual_* 暂不支持 nth，请使用唯一选择器")
		}
		th := pwcore.VisualThreshold{
			PixelThreshold: GetInt(args, "pixel_threshold", 0),
			MaxDiffPixels:  GetInt(args, "max_diff_pixels", 0),
		}
		if r, ok := numArg(args, "max_diff_ratio"); ok {
			th.MaxDiffRatio = r
		}
		if err := th.Validate(); err != nil {
			return Result{}, pwcore.NewInvalidVisual("visual_compare", err.Error())
		}
		vr, ok := any(p).(pwcore.VisualRegression)
		if !ok {
			return Result{}, pwcore.NewUnsupported("visual_compare", "视觉回归")
		}
		res, err := vr.CompareVisual(base, pwcore.VisualCompareOptions{
			Selector: locator, BaselinePath: baseline, DiffPath: strings.TrimSpace(Get(args, "diff_path")),
			Threshold: th, FrameID: strings.TrimSpace(Get(args, "frame_id")),
		})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		out := fmt.Sprintf("%s\nmatched=%t dimension_mismatch=%t diff_pixels=%d/%d diff_ratio=%.6f max_channel_diff=%d\nbaseline=%s (sha256=%s)\nactual_sha256=%s",
			m7PageHeader(ctxID, p), res.Matched, res.DimensionMismatch, res.DiffPixels, res.TotalPixels, res.DiffRatio, res.MaxChannelDiff,
			res.BaselinePath, res.BaselineSHA256, res.ActualSHA256)
		if res.DiffWritten {
			out += fmt.Sprintf("\ndiff_path=%s", res.DiffPath)
		}
		return Result{Output: out, Title: "视觉回归"}, nil
	case "visual_approve":
		locator := m7LocatorArg(args)
		if locator == "" {
			return Result{}, fmt.Errorf("visual_approve 需要 locator")
		}
		baseline := strings.TrimSpace(Get(args, "baseline_path"))
		if baseline == "" {
			return Result{}, fmt.Errorf("visual_approve 需要 baseline_path")
		}
		approver := strings.TrimSpace(Get(args, "approver"))
		if approver == "" {
			return Result{}, fmt.Errorf("visual_approve 需要 approver（baseline 更新必须显式审批）")
		}
		if nth, _ := m7NthArg(args); nth != nil {
			return Result{}, fmt.Errorf("visual_* 暂不支持 nth，请使用唯一选择器")
		}
		vr, ok := any(p).(pwcore.VisualRegression)
		if !ok {
			return Result{}, pwcore.NewUnsupported("visual_approve", "视觉回归")
		}
		res, err := vr.ApproveBaseline(base, pwcore.VisualApproveOptions{
			Selector: locator, BaselinePath: baseline, Approver: approver, Note: Get(args, "note"),
			FrameID: strings.TrimSpace(Get(args, "frame_id")),
		})
		if err != nil {
			return Result{}, m7WrapErr(ctxID, p, err)
		}
		return Result{Output: fmt.Sprintf("%s\nbaseline 已审批写入：path=%s size=%d sha256=%s replaced=%t previous_sha256=%s",
			m7PageHeader(ctxID, p), res.Path, res.Size, res.SHA256, res.Replaced, res.PreviousSHA256), Title: "视觉回归", Display: true}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 trace_start/trace_stop/trace_export/video_start/video_stop/video_export/visual_capture/visual_compare/visual_approve/status）", act)
	}
}

func m7WorkDir(ctx *Context) (string, error) {
	wd := "."
	if ctx != nil && strings.TrimSpace(ctx.WorkDir) != "" {
		wd = ctx.WorkDir
	}
	abs, err := filepath.Abs(wd)
	if err != nil {
		return "", fmt.Errorf("工作区目录无效：%v", err)
	}
	return abs, nil
}

func m7ResolveWorkPath(ctx *Context, raw string) (string, error) {
	wd, err := m7WorkDir(ctx)
	if err != nil {
		return "", err
	}
	resolved := core.ResolvePath(wd, raw)
	if core.EscapesWorkDir(wd, resolved) {
		return "", fmt.Errorf("路径不在工作区内：%s", raw)
	}
	return resolved, nil
}

func runBrowserRun(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		act = "run"
	}
	inline := Get(args, "scenario")
	pathArg := strings.TrimSpace(Get(args, "path"))
	if inline != "" && pathArg != "" {
		return Result{}, fmt.Errorf("scenario（内联）与 path 只能二选一")
	}
	if inline == "" && pathArg == "" {
		return Result{}, fmt.Errorf("需要 scenario（内联 YAML/JSON）或 path（工作区内场景文件）")
	}
	loadScenario := func(useInline bool) (*runner.Scenario, error) {
		if useInline {
			wd, err := m7WorkDir(ctx)
			if err != nil {
				return nil, err
			}
			return runner.Load([]byte(inline), filepath.Join(wd, "browser-run-inline.yaml"))
		}
		p, err := m7ResolveWorkPath(ctx, pathArg)
		if err != nil {
			return nil, err
		}
		return runner.LoadFile(p)
	}
	switch act {
	case "validate", "list":
		sc, err := loadScenario(inline != "")
		if err != nil {
			return Result{}, err
		}
		if act == "validate" {
			return Result{Output: fmt.Sprintf("场景有效：%s（%d 步，%d 标签）", sc.Name, len(sc.Steps), len(sc.Tags)), Title: "运行场景"}, nil
		}
		tags := strings.Join(sc.Tags, ",")
		if tags == "" {
			tags = "-"
		}
		return Result{Output: fmt.Sprintf("%s\ttags=%s\tsteps=%d", sc.Name, tags, len(sc.Steps)), Title: "运行场景"}, nil
	case "run":
	default:
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 run/validate/list）", act)
	}
	bcfg, err := m7RequireWriteMode(ctx, "运行浏览器自动化场景（可能执行任意页面动作/本地文件读写）")
	if err != nil {
		return Result{}, err
	}
	sc, err := loadScenario(inline != "")
	if err != nil {
		return Result{}, err
	}
	reportDir := ""
	if rd := strings.TrimSpace(Get(args, "report_dir")); rd != "" {
		reportDir, err = m7ResolveWorkPath(ctx, rd)
		if err != nil {
			return Result{}, fmt.Errorf("report_dir 无效：%v", err)
		}
	}
	workers := GetInt(args, "workers", 1)
	if workers <= 0 {
		workers = 1
	}
	retries := GetInt(args, "retries", 0)
	if retries < 0 {
		retries = 0
	}
	vars, err := m7StringMapArg(args["vars"])
	if err != nil {
		return Result{}, fmt.Errorf("vars 无效：%v", err)
	}
	tags, err := m7StringListArg(args["tags"])
	if err != nil {
		return Result{}, err
	}
	excludeTags, err := m7StringListArg(args["exclude_tags"])
	if err != nil {
		return Result{}, err
	}
	runCfg := bcfg
	runCfg.AllowedLocalPaths = append([]string(nil), bcfg.AllowedLocalPaths...)
	if reportDir != "" {
		runCfg.AllowedLocalPaths = append(runCfg.AllowedLocalPaths, reportDir)
	}
	profileDir, err := os.MkdirTemp("", "w7h-browser-run-*")
	if err != nil {
		return Result{}, pwcore.NewRunnerFailed("browser_run", "创建独立浏览器 profile 目录失败", err)
	}
	mgr := browser.NewIsolatedManager(profileDir)
	defer func() {
		mgr.CloseAll()
		// 等 Chromium 子进程释放 profile 文件后再清理，避免留下临时目录。
		deadline := time.Now().Add(10 * time.Second)
		for {
			if err := os.RemoveAll(profileDir); err == nil {
				if _, statErr := os.Stat(profileDir); os.IsNotExist(statErr) {
					return
				}
			}
			if time.Now().After(deadline) {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
	}()
	base := baseContext(ctx)
	eng, err := mgr.CoreEngine(base, runCfg)
	if err != nil {
		return Result{}, pwcore.NewRunnerFailed("browser_run", "浏览器引擎启动失败", err)
	}
	opt := runner.Options{
		Workers:         workers,
		Retries:         retries,
		FailFast:        GetBool(args, "fail_fast", false),
		Tags:            tags,
		ExcludeTags:     excludeTags,
		Vars:            vars,
		ReportDir:       reportDir,
		CaptureVideo:    GetBool(args, "video", false),
		ScenarioTimeout: time.Duration(GetInt(args, "timeout_ms", 0)) * time.Millisecond,
		StepTimeout:     time.Duration(GetInt(args, "step_timeout_ms", 0)) * time.Millisecond,
	}
	res, err := runner.Run(base, eng, []*runner.Scenario{sc}, opt)
	if err != nil {
		return Result{}, err
	}
	if reportDir != "" {
		if err := runner.WriteReports(reportDir, res); err != nil {
			return Result{}, err
		}
	}
	var b strings.Builder
	for _, sr := range res.Scenarios {
		switch sr.Status {
		case runner.StatusPassed:
			fmt.Fprintf(&b, "[PASS] %s (%.1fms)\n", sr.Name, sr.DurationMS)
		case runner.StatusFailed:
			msg := ""
			if len(sr.Errors) > 0 {
				msg = " - " + sr.Errors[0]
			}
			fmt.Fprintf(&b, "[FAIL] %s (%.1fms)%s\n", sr.Name, sr.DurationMS, msg)
			for _, se := range sr.SoftErrors {
				fmt.Fprintf(&b, "       soft: %s\n", se)
			}
			if sr.Artifacts != nil {
				for _, kv := range []struct{ k, v string }{
					{"screenshot", sr.Artifacts.Screenshot}, {"trace", sr.Artifacts.Trace},
					{"har", sr.Artifacts.HAR}, {"video", sr.Artifacts.Video},
				} {
					if kv.v != "" {
						fmt.Fprintf(&b, "       %s=%s\n", kv.k, kv.v)
					}
				}
			}
		case runner.StatusSkipped:
			fmt.Fprintf(&b, "[SKIP] %s (%s)\n", sr.Name, sr.SkippedReason)
		}
	}
	fmt.Fprintf(&b, "汇总：总计 %d，通过 %d，失败 %d，跳过 %d，耗时 %.1fms", res.Summary.Total, res.Summary.Passed, res.Summary.Failed, res.Summary.Skipped, res.DurationMS)
	if reportDir != "" {
		fmt.Fprintf(&b, "\n报告：%s", filepath.Join(reportDir, "report.html"))
		fmt.Fprintf(&b, "\nJUnit：%s", filepath.Join(reportDir, "junit.xml"))
	}
	return Result{Output: b.String(), Title: "运行场景", Display: true}, nil
}

// 编译期确保 page 包在仅使用 *page.Page 接口断言时仍被引用（避免 build tag 变化误删）。
