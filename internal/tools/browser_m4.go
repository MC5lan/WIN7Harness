package tools

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser"
	pwcore "win7harness/internal/browser/core"
	core "win7harness/internal/core"
)

func init() {
	register(Tool{
		Name: "browser_har",
		Desc: "录制与查看受控浏览器的网络请求（HAR 1.2）。start 开始录制当前页（默认采集响应体，单条 1 MiB 截断）；stop 结束并返回统计；export 校验后导出到允许的本地路径（含脱敏）；list 分页查询已停止录制的请求日志（limit 默认 100 最大 500，offset 默认 0）。" +
			"场景隔离下用 start→操作页面→stop→export/list；HAR 已在生成时脱敏（Authorization/Cookie/token 等）。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["start","stop","export","list"],"description":"start 开始录制 / stop 停止 / export 导出 / list 查询请求日志"},
    "target":{"type":"string","description":"可选目标标签页（序号或 id，来自 browser_tabs）；省略用当前活动页"},
    "path":{"type":"string","description":"export 时的输出相对路径（必须在允许本地路径白名单内，如 har/oa.har）"},
    "include_bodies":{"type":"boolean","description":"start 时是否采集响应体，默认 true"},
    "max_entries":{"type":"integer","description":"start 时单次录制 entries 上限，默认 5000"},
    "limit":{"type":"integer","description":"list 每页条数，默认 100，最大 500"},
    "offset":{"type":"integer","description":"list 起始偏移，默认 0"}
  },
  "required":["action"]
}`,
		Run: runBrowserHAR,
	})
	register(Tool{
		Name: "browser_network",
		Desc: "控制当前浏览器 Context 的网络行为：" +
			"route_add 注册 Fetch 路由规则（pattern 对完整 URL 匹配，** 跨 /、* 段内，建议写 **/api/** 或完整 URL；route_action=allow/block/fulfill/continue；fulfill 用 response_code/body/headers/content_type/delay_ms，continue 可用 rewrite_url/rewrite_method/rewrite_headers/rewrite_post_data，rewrite_url 支持绝对 URL 或相对路径）；" +
			"route_clear 清空路由规则；mock 快速注册 fulfill 规则（pattern/body/response_code 等）；auth 绑定 HTTP Basic 凭据（仅内存，clear=true 注销）；" +
			"offline 切换离线（默认 true；false 恢复默认网络）；throttle 设置限速（preset=slow-3g/fast-3g/neutral 或自定义 latency_ms/download_bps/upload_bps）；" +
			"sw_bypass 开关 Service Worker bypass（bypass 默认 true）；sw_unregister 注销 Service Worker（scope_url/origin，省略取当前页 origin）。" +
			"只读模式下 fulfill/改写/auth/sw_bypass/sw_unregister/offline/限速会被拒绝（read_only），allow/block 与恢复 neutral 可用。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["route_add","route_clear","mock","auth","offline","throttle","sw_bypass","sw_unregister"],"description":"网络控制动作"},
    "target":{"type":"string","description":"可选目标标签页（序号或 id，来自 browser_tabs）；省略用当前活动页"},
    "pattern":{"type":"string","description":"route_add/mock 的 URL glob（** 跨 /、* 段内；写 **/api/** 或完整 URL）"},
    "method":{"type":"string","description":"route_add 的请求方法过滤（可选）"},
    "resource_type":{"type":"string","description":"route_add 的 CDP resourceType 过滤（可选，如 XHR/Document）"},
    "route_action":{"type":"string","enum":["allow","block","fulfill","continue"],"description":"route_add 命中后的动作"},
    "response_code":{"type":"integer","description":"mock/fulfill 的 HTTP 状态码（默认 200）"},
    "body":{"type":"string","description":"mock/fulfill 的应答体（非空，最大 1 MiB）"},
    "content_type":{"type":"string","description":"fulfill 的 Content-Type（空则按 body 推断）"},
    "headers":{"type":"object","description":"fulfill 的响应头或 continue 改写时的请求头（字符串键值对）"},
    "delay_ms":{"type":"integer","description":"fulfill 前的延迟毫秒数（可选）"},
    "rewrite_url":{"type":"string","description":"continue 改写后的 URL（可选；绝对 URL，或相对路径按原请求 origin 解析）"},
    "rewrite_method":{"type":"string","description":"continue 改写后的 HTTP 方法（可选）"},
    "rewrite_headers":{"type":"object","description":"continue 改写后的请求头（可选）"},
    "rewrite_post_data":{"type":"string","description":"continue 改写后的请求体（可选）"},
    "username":{"type":"string","description":"auth 的用户名"},
    "password":{"type":"string","description":"auth 的密码（仅内存使用，不落盘不进日志）"},
    "clear":{"type":"boolean","description":"auth 时 true 表示注销凭据"},
    "offline":{"type":"boolean","description":"offline 时是否离线，默认 true；false 恢复默认网络"},
    "preset":{"type":"string","description":"throttle 预设：slow-3g | fast-3g | neutral（恢复默认）"},
    "latency_ms":{"type":"number","description":"throttle 自定义额外延迟（毫秒）"},
    "download_bps":{"type":"number","description":"throttle 自定义下行吞吐（字节/秒）"},
    "upload_bps":{"type":"number","description":"throttle 自定义上行吞吐（字节/秒）"},
    "bypass":{"type":"boolean","description":"sw_bypass 是否绕过 Service Worker，默认 true"},
    "scope_url":{"type":"string","description":"sw_unregister 的 scope URL（可传 origin，默认补 /）"},
    "origin":{"type":"string","description":"sw_unregister 的 origin（scope_url 的别名），或 auth 绑定允许自动提交凭据的来源（如 https://oa.corp.local）"}
  },
  "required":["action"]
}`,
		Run: runBrowserNetwork,
	})
}

// ---- 参数解析辅助 ----

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func jsonObjectArg(raw interface{}) (map[string]interface{}, bool) {
	switch v := raw.(type) {
	case map[string]interface{}:
		return v, true
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "{") {
			var m map[string]interface{}
			if json.Unmarshal([]byte(s), &m) == nil {
				return m, true
			}
		}
	}
	return nil, false
}

func headersFromArg(raw interface{}) ([]pwcore.HARNameValue, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, nil
		}
		var out []pwcore.HARNameValue
		if strings.HasPrefix(s, "[") {
			if err := json.Unmarshal([]byte(s), &out); err != nil {
				return nil, fmt.Errorf("headers JSON 无效：%v", err)
			}
			return out, nil
		}
		var m map[string]string
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			return nil, fmt.Errorf("headers 应为 JSON 对象或数组：%v", err)
		}
		return headersFromMap(m), nil
	case map[string]interface{}:
		out := make([]pwcore.HARNameValue, 0, len(v))
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, pwcore.HARNameValue{Name: k, Value: fmt.Sprint(v[k])})
		}
		return out, nil
	case map[string]string:
		return headersFromMap(v), nil
	case []interface{}:
		out := make([]pwcore.HARNameValue, 0, len(v))
		for _, it := range v {
			m, ok := it.(map[string]interface{})
			if !ok {
				return nil, fmt.Errorf("headers 数组元素应为 {name,value} 对象")
			}
			name := Get(m, "name")
			if name == "" {
				return nil, fmt.Errorf("headers 数组元素缺少 name")
			}
			out = append(out, pwcore.HARNameValue{Name: name, Value: Get(m, "value")})
		}
		return out, nil
	}
	return nil, fmt.Errorf("headers 参数类型不支持")
}

func headersFromMap(m map[string]string) []pwcore.HARNameValue {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]pwcore.HARNameValue, 0, len(m))
	for _, k := range keys {
		out = append(out, pwcore.HARNameValue{Name: k, Value: m[k]})
	}
	return out
}

func numArg(args map[string]interface{}, keys ...string) (float64, bool) {
	for _, k := range keys {
		v, ok := args[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case float64:
			return n, true
		case int:
			return float64(n), true
		case json.Number:
			if f, err := n.Float64(); err == nil {
				return f, true
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
				return f, true
			}
		}
	}
	return 0, false
}

func parseFulfillArgs(container map[string]interface{}) (*pwcore.FulfillOptions, error) {
	// 支持 container 本身作为 fulfill 参数包：{response_code,status,headers,body,content_type,delay_ms}
	code := GetInt(container, "response_code", 0)
	if code == 0 {
		code = GetInt(container, "status", 0)
	}
	if code == 0 {
		code = 200
	}
	bodyStr := Get(container, "body")
	hdrs, err := headersFromArg(container["headers"])
	if err != nil {
		return nil, err
	}
	delay := GetInt(container, "delay_ms", 0)
	if delay < 0 {
		delay = 0
	}
	opt := &pwcore.FulfillOptions{
		ResponseCode: code,
		Headers:      hdrs,
		Body:         []byte(bodyStr),
		ContentType:  Get(container, "content_type"),
		Delay:        time.Duration(delay) * time.Millisecond,
	}
	if len(opt.Body) == 0 {
		return nil, fmt.Errorf("fulfill 需要非空 body")
	}
	return opt, nil
}

func parseRewriteArgs(container map[string]interface{}) *pwcore.RewriteOptions {
	u := firstNonEmptyString(Get(container, "url"), Get(container, "rewrite_url"))
	m := firstNonEmptyString(Get(container, "method"), Get(container, "rewrite_method"))
	post := firstNonEmptyString(Get(container, "post_data"), Get(container, "rewrite_post_data"))
	rawH := container["headers"]
	if _, has := container["rewrite_headers"]; has {
		rawH = container["rewrite_headers"]
	}
	hdrs, _ := headersFromArg(rawH)
	if u == "" && m == "" && post == "" && len(hdrs) == 0 {
		return nil
	}
	return &pwcore.RewriteOptions{URL: u, Method: m, Headers: hdrs, PostData: post}
}

func parseRouteRuleArgs(args map[string]interface{}) (pwcore.RouteRule, error) {
	if raw, ok := args["rule"]; ok {
		var rule pwcore.RouteRule
		switch v := raw.(type) {
		case string:
			if err := json.Unmarshal([]byte(v), &rule); err != nil {
				return pwcore.RouteRule{}, fmt.Errorf("rule JSON 无效：%v", err)
			}
		default:
			b, err := json.Marshal(v)
			if err != nil || json.Unmarshal(b, &rule) != nil {
				return pwcore.RouteRule{}, fmt.Errorf("rule 参数无效")
			}
		}
		return rule.Normalize()
	}
	pattern := strings.TrimSpace(Get(args, "pattern"))
	if pattern == "" {
		return pwcore.RouteRule{}, fmt.Errorf("缺少 pattern（最小示例：{\"action\":\"route_add\",\"pattern\":\"**/api/**\",\"route_action\":\"block\"}）")
	}
	act := strings.ToLower(firstNonEmptyString(Get(args, "route_action"), Get(args, "rule_action")))
	if act == "" {
		act = "allow"
	}
	rule := pwcore.RouteRule{
		Pattern:      pattern,
		Method:       strings.TrimSpace(Get(args, "method")),
		ResourceType: strings.TrimSpace(Get(args, "resource_type")),
		Action:       pwcore.RouteAction(act),
	}
	switch rule.Action {
	case pwcore.RouteActionFulfill:
		src := args
		if raw, ok := args["fulfill"]; ok {
			if m, ok := jsonObjectArg(raw); ok {
				src = m
				// 顶层 pattern 等仍是规则字段，fulfill 只提供应答参数。
				if _, has := src["body"]; !has {
					if b := Get(args, "body"); b != "" {
						m["body"] = b
					}
				}
			} else {
				return pwcore.RouteRule{}, fmt.Errorf("fulfill 参数无效（最小示例：{\"action\":\"route_add\",\"pattern\":\"**/api/**\",\"route_action\":\"fulfill\",\"response_code\":200,\"body\":\"{\\\"ok\\\":true}\"}）")
			}
		}
		opt, err := parseFulfillArgs(src)
		if err != nil {
			return pwcore.RouteRule{}, fmt.Errorf("%v（最小示例：{\"action\":\"route_add\",\"pattern\":\"**/api/**\",\"route_action\":\"fulfill\",\"response_code\":200,\"body\":\"ok\"}）", err)
		}
		rule.Fulfill = opt
	case pwcore.RouteActionContinue:
		if raw, ok := args["rewrite"]; ok {
			if m, ok := jsonObjectArg(raw); ok {
				rule.Rewrite = parseRewriteArgs(m)
			} else {
				return pwcore.RouteRule{}, fmt.Errorf("rewrite 参数无效")
			}
		} else {
			rule.Rewrite = parseRewriteArgs(args)
		}
	}
	return rule.Normalize()
}

// ---- browser_har ----

func formatHARSummary(s pwcore.HARSummary) string {
	return fmt.Sprintf("entries=%d pages=%d dropped_events=%d dropped_entries=%d truncated_bodies=%d body_errors=%d",
		s.Entries, s.Pages, s.DroppedEvents, s.DroppedEntries, s.TruncatedBodies, s.BodyErrors)
}

func runBrowserHAR(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		return Result{}, fmt.Errorf("action 不能为空（支持 start/stop/export/list）")
	}
	bcfg := currentBrowserCfg()
	mgr := browser.Default()
	if err := mgr.M4TargetSwitch(baseContext(ctx), bcfg, Get(args, "target")); err != nil {
		return Result{}, err
	}
	switch act {
	case "start":
		opt := pwcore.HAROptions{
			MaxEntries: GetInt(args, "max_entries", 0),
			SkipBodies: !GetBool(args, "include_bodies", true),
		}
		if err := mgr.M4HARStart(baseContext(ctx), bcfg, opt); err != nil {
			return Result{}, err
		}
		bodyNote := "采集响应体（单条 1 MiB 截断）"
		if opt.SkipBodies {
			bodyNote = "跳过响应体"
		}
		return Result{Output: fmt.Sprintf("HAR 录制已开始：%s。操作页面后调用 browser_har action=stop 结束。", bodyNote), Title: "HAR 录制"}, nil
	case "stop":
		summary, err := mgr.M4HARStop(baseContext(ctx), bcfg)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: fmt.Sprintf("HAR 录制已停止：%s。可用 action=export 导出或 action=list 查询。", formatHARSummary(summary)), Title: "HAR 录制"}, nil
	case "export":
		pathArg := strings.TrimSpace(Get(args, "path"))
		if pathArg == "" {
			return Result{}, fmt.Errorf("export 需要 path 参数（允许目录内的相对路径，如 har/oa.har）")
		}
		res, err := mgr.M4HARExport(baseContext(ctx), bcfg, pwcore.HARExportOptions{Path: pathArg})
		if err != nil {
			return Result{}, err
		}
		return Result{
			Output: fmt.Sprintf("已导出 HAR：%s\n大小：%s；SHA256：%s\n统计：%s\n（已通过 HAR 1.2 校验器与脱敏检查）",
				res.Path, core.HumanSize(res.Size), res.SHA256, formatHARSummary(res.Summary)),
			Display: true,
			Title:   "导出 HAR",
		}, nil
	case "list":
		doc, summary, err := mgr.M4HARLog(baseContext(ctx), bcfg)
		if err != nil {
			return Result{}, err
		}
		limit := GetInt(args, "limit", 100)
		if limit <= 0 {
			limit = 100
		}
		if limit > 500 {
			limit = 500
		}
		offset := GetInt(args, "offset", 0)
		if offset < 0 {
			offset = 0
		}
		entries := doc.Log.Entries
		total := len(entries)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		var b strings.Builder
		fmt.Fprintf(&b, "HAR 请求日志：共 %d 条（offset=%d limit=%d，本页 %d 条）\n统计：%s\n",
			total, offset, limit, end-offset, formatHARSummary(summary))
		for i := offset; i < end; i++ {
			e := entries[i]
			mime := e.Response.Content.MimeType
			if mime == "" {
				mime = "-"
			}
			fmt.Fprintf(&b, "[%d] %s %s -> %d %s %.0fms type=%s size=%d",
				i+1, e.Request.Method, e.Request.URL, e.Response.Status, mime, e.Time, e.ResourceType, e.Response.Content.Size)
			if e.Truncated {
				fmt.Fprintf(&b, " truncated(orig=%d)", e.OriginalSize)
			}
			if e.ErrorText != "" {
				fmt.Fprintf(&b, " error=%s", e.ErrorText)
			}
			b.WriteByte('\n')
		}
		if end < total {
			fmt.Fprintf(&b, "…还有 %d 条，可用 offset=%d 继续查询\n", total-end, end)
		}
		return Result{Output: strings.TrimRight(b.String(), "\n"), Title: "HAR 请求日志"}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 start / stop / export / list）", act)
	}
}

// ---- browser_network ----

func runBrowserNetwork(ctx *Context, args map[string]interface{}) (Result, error) {
	act := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	if act == "" {
		return Result{}, fmt.Errorf("action 不能为空（支持 route_add/route_clear/mock/auth/offline/throttle/sw_bypass/sw_unregister）")
	}
	bcfg := currentBrowserCfg()
	mgr := browser.Default()
	if err := mgr.M4TargetSwitch(baseContext(ctx), bcfg, Get(args, "target")); err != nil {
		return Result{}, err
	}
	switch act {
	case "route_add":
		rule, err := parseRouteRuleArgs(args)
		if err != nil {
			return Result{}, err
		}
		if err := mgr.M4AddRoute(baseContext(ctx), bcfg, rule); err != nil {
			return Result{}, err
		}
		rules, _ := mgr.M4Routes(baseContext(ctx), bcfg)
		return Result{Output: fmt.Sprintf("已注册路由规则 #%d：pattern=%s action=%s（当前共 %d 条，按注册序首条命中生效）",
			len(rules), rule.Pattern, rule.Action, len(rules)), Title: "路由规则"}, nil
	case "route_clear":
		n, err := mgr.M4ClearRoutes(baseContext(ctx), bcfg)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: fmt.Sprintf("已清空路由规则（原 %d 条）。", n), Title: "路由规则"}, nil
	case "mock":
		pattern := strings.TrimSpace(Get(args, "pattern"))
		if pattern == "" {
			return Result{}, fmt.Errorf("mock 需要 pattern（最小示例：{\"action\":\"mock\",\"pattern\":\"**/api/**\",\"response_code\":200,\"body\":\"{\\\"ok\\\":true}\"}）")
		}
		src := args
		if raw, ok := args["fulfill"]; ok {
			m, ok := jsonObjectArg(raw)
			if !ok {
				return Result{}, fmt.Errorf("fulfill 参数无效")
			}
			src = m
		}
		opt, err := parseFulfillArgs(src)
		if err != nil {
			return Result{}, fmt.Errorf("%v（最小示例：{\"action\":\"mock\",\"pattern\":\"**/api/**\",\"response_code\":200,\"body\":\"ok\"}）", err)
		}
		rule, err := pwcore.RouteRule{
			Pattern:      pattern,
			Method:       strings.TrimSpace(Get(args, "method")),
			ResourceType: strings.TrimSpace(Get(args, "resource_type")),
			Action:       pwcore.RouteActionFulfill,
			Fulfill:      opt,
		}.Normalize()
		if err != nil {
			return Result{}, err
		}
		if err := mgr.M4AddRoute(baseContext(ctx), bcfg, rule); err != nil {
			return Result{}, err
		}
		rules, _ := mgr.M4Routes(baseContext(ctx), bcfg)
		return Result{Output: fmt.Sprintf("已注册 Mock 路由 #%d：pattern=%s -> %d（%d 字节）", len(rules), rule.Pattern, opt.ResponseCode, len(opt.Body)), Title: "Mock 路由"}, nil
	case "auth":
		if GetBool(args, "clear", false) {
			if err := mgr.M4ClearHTTPAuth(baseContext(ctx), bcfg); err != nil {
				return Result{}, err
			}
			return Result{Output: "已注销 HTTP Auth 凭据。", Title: "HTTP Auth"}, nil
		}
		user := firstNonEmptyString(Get(args, "username"), Get(args, "user"))
		if user == "" {
			return Result{}, fmt.Errorf("auth 需要 username/password（仅内存使用），或传 clear=true 注销凭据")
		}
		cred := pwcore.AuthCredential{
			Username: user,
			Password: Get(args, "password"),
			Origin:   strings.TrimSpace(Get(args, "origin")),
		}
		if err := mgr.M4SetHTTPAuth(baseContext(ctx), bcfg, cred); err != nil {
			return Result{}, err
		}
		return Result{Output: "已绑定 HTTP Auth 凭据（仅内存持有，不落盘；同一 realm 最多自动应答 3 次，超限后放行 401）。", Title: "HTTP Auth"}, nil
	case "offline":
		enable := GetBool(args, "offline", true)
		if !enable {
			if err := mgr.M4ResetNetworkConditions(baseContext(ctx), bcfg); err != nil {
				return Result{}, err
			}
			return Result{Output: "已恢复默认网络（neutral）。", Title: "网络仿真"}, nil
		}
		if err := mgr.M4SetNetworkConditions(baseContext(ctx), bcfg, pwcore.NetworkConditionsOffline); err != nil {
			return Result{}, err
		}
		return Result{Output: "已切换为离线模式（offline=true）。用 offline=false 或 throttle preset=neutral 恢复。", Title: "网络仿真"}, nil
	case "throttle":
		preset := strings.ToLower(strings.TrimSpace(Get(args, "preset")))
		if preset == "neutral" || preset == "none" || preset == "reset" {
			if err := mgr.M4ResetNetworkConditions(baseContext(ctx), bcfg); err != nil {
				return Result{}, err
			}
			return Result{Output: "已恢复默认网络（neutral）。", Title: "网络仿真"}, nil
		}
		var cond pwcore.NetworkConditions
		if preset != "" {
			c, err := pwcore.NetworkConditionsForPreset(preset)
			if err != nil {
				return Result{}, err
			}
			cond = c
		} else {
			lat, hasLat := numArg(args, "latency_ms", "latency")
			down, hasDown := numArg(args, "download_bps", "download_throughput", "download")
			up, hasUp := numArg(args, "upload_bps", "upload_throughput", "upload")
			if !hasLat && !hasDown && !hasUp {
				return Result{}, fmt.Errorf("throttle 需要 preset（slow-3g/fast-3g/neutral）或 latency_ms/download_bps/upload_bps 自定义数值")
			}
			cond = pwcore.NetworkConditions{
				Latency:            time.Duration(lat * float64(time.Millisecond)),
				DownloadThroughput: down,
				UploadThroughput:   up,
			}
		}
		if err := mgr.M4SetNetworkConditions(baseContext(ctx), bcfg, cond); err != nil {
			return Result{}, err
		}
		return Result{Output: fmt.Sprintf("已应用限速：latency=%.0fms download=%.0f B/s upload=%.0f B/s（preset=%s）。用 throttle preset=neutral 恢复。",
			float64(cond.Latency)/float64(time.Millisecond), cond.DownloadThroughput, cond.UploadThroughput, preset), Title: "网络仿真"}, nil
	case "sw_bypass":
		bypass := GetBool(args, "bypass", true)
		if _, has := args["bypass"]; !has {
			if _, hasEn := args["enabled"]; hasEn {
				bypass = GetBool(args, "enabled", true)
			}
		}
		if err := mgr.M4SetBypassServiceWorker(baseContext(ctx), bcfg, bypass); err != nil {
			return Result{}, err
		}
		if bypass {
			return Result{Output: "已开启 Service Worker bypass（请求绕过 SW）。", Title: "Service Worker"}, nil
		}
		return Result{Output: "已关闭 Service Worker bypass（恢复默认）。", Title: "Service Worker"}, nil
	case "sw_unregister":
		scope := firstNonEmptyString(Get(args, "scope_url"), Get(args, "scope"), Get(args, "origin"))
		if err := mgr.M4UnregisterServiceWorkers(baseContext(ctx), bcfg, scope); err != nil {
			return Result{}, err
		}
		if scope == "" {
			scope = "当前页 origin"
		}
		return Result{Output: "已注销 Service Worker（scope=" + scope + "）。", Title: "Service Worker"}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 action：%s（支持 route_add/route_clear/mock/auth/offline/throttle/sw_bypass/sw_unregister）", act)
	}
}
