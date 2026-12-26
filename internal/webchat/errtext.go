//go:build windows

package webchat

import (
	"errors"
	"reflect"
	"regexp"
	"strings"

	"win7harness/internal/core"
)

// bind 注册 WebView2 绑定，并在英文界面下把后端返回的 error 文本翻译为英文。
// 内部调用（托盘、引擎等）不经过这里，日志仍保留中文原文，方便排查。
func (b *Backend) bindLocalized(name string, fn interface{}) error {
	return b.w.Bind(name, localizeBinding(fn, func() bool {
		if b.cfg == nil {
			return false
		}
		return core.LanguageIsEnglish(b.cfg.Language)
	}))
}

var bindingErrorType = reflect.TypeOf((*error)(nil)).Elem()

func localizeBinding(fn interface{}, isEn func() bool) interface{} {
	v := reflect.ValueOf(fn)
	if !v.IsValid() || v.Kind() != reflect.Func {
		return fn
	}
	t := v.Type()
	n := t.NumOut()
	if n == 0 || t.Out(n-1) != bindingErrorType {
		return fn
	}
	return reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
		out := v.Call(args)
		last := out[n-1]
		if last.IsNil() || !isEn() {
			return out
		}
		err, ok := last.Interface().(error)
		if !ok {
			return out
		}
		msg := localizeErrorText(err.Error())
		if msg == err.Error() {
			return out
		}
		out[n-1] = reflect.ValueOf(errors.New(msg))
		return out
	}).Interface()
}

type errTranslationRule struct {
	re   *regexp.Regexp
	repl string
}

var exactErrorEN = map[string]string{
	"配置未加载":                "Config not loaded",
	"缺少会话 ID":              "Missing session ID",
	"当前没有活动会话":             "No active chat",
	"当前不是便携模式":             "Not in portable mode",
	"尚未设置工作目录":             "Workspace folder not set",
	"该作用域已存在相同内容的记忆":       "Identical memory already exists in this scope",
	"该会话正在生成，请稍后重试":        "This chat is generating; try again later",
	"缺少分组名":                "Missing group name",
	"索引中没有该版本":             "Version not found in index",
	"离线模式：不下载插件":           "Offline mode: plugin downloads disabled",
	"正在生成，请先停止当前任务":        "Generating; stop the current task first",
	"引擎未就绪":                "Engine not ready",
	"已有插件正在安装":             "Another plugin install is in progress",
	"音频数据不是合法 base64":      "Audio data is not valid base64",
	"隔离工作区缺少所属仓库记录，无法安全移除": "Isolated workspace has no owning repository record and cannot be removed safely",
	"附件路径不在当前会话目录":         "Attachment path is not inside the current chat folder",
	"还没有配置任何端点":            "No endpoints configured yet",
	"还没有索引缓存，请先检查市场":       "No index cache yet; check the market first",
	"不是 UTF-8/GBK 文本（支持纯文本及 .xlsx/.xls/.docx/.pptx/.vsdx/.pdf 文本提取）": "Not UTF-8/GBK text (supports plain text and .xlsx/.xls/.docx/.pptx/.vsdx/.pdf extraction)",
	"不是 WAV 音频": "Not WAV audio",
	"不是数字":      "Not a number",
	"仅支持 .exe 或 .zip 格式的更新包": "Only .exe or .zip update packages are supported",
	"会话名称不能为空":               "Chat name cannot be empty",
	"会话存储不可用":                "Chat storage unavailable",
	"会话记录为空":                 "Chat record is empty",
	"会话顺序格式无效":               "Invalid chat order format",
	"上下文条目过多":                "Too many context entries",
	"分组名不能为空":                "Group name cannot be empty",
	"只接受 POST":               "POST only",
	"只支持 http/https 链接":      "Only http/https links are supported",
	"后台任务已达并发上限，请稍后再试":       "Background task limit reached; try again later",
	"域名不能为空":                 "Domain cannot be empty",
	"子代理名称不合法":               "Invalid subagent name",
	"子代理名称不能为空":              "Subagent name cannot be empty",
	"密码至少 8 个字符":             "Password must be at least 8 characters",
	"已选手动代理，请填写代理地址":         "Manual proxy selected; enter the proxy URL",
	"当前会话没有可重新生成的提问":         "No prompt to regenerate in this chat",
	"当前已经是最新版本":              "Already on the latest version",
	"当前确认没有可记住的工具":           "This confirmation has no tool to remember",
	"当前程序目录不可写（通常是“所有用户”安装或只读介质）；请使用新版安装包升级": "Program folder is not writable (usually all-users install or read-only media); upgrade with the new installer",
	"当前程序目录不可写；请使用新版安装包升级":                   "Program folder is not writable; upgrade with the new installer",
	"找不到技能：":     "Skill not found: ",
	"技能名称不合法":    "Invalid skill name",
	"技能名称不能为空":   "Skill name cannot be empty",
	"报告 HTML 过大": "Report HTML is too large",
	"报告自动保存目录必须位于当前工作区内": "Report auto-save folder must be inside the current workspace",
	"拒绝删除工作区之外的子代理文件":    "Refusing to delete a subagent file outside the workspace",
	"插件未启用":     "Plugin is not enabled",
	"文件为空":      "File is empty",
	"文件不存在或已移动": "File not found or moved",
	"路径无效":      "Invalid path",
	"路径不在允许访问的目录内": "Path is outside allowed folders",
	"无法在资源管理器中定位文件": "Cannot reveal file in Explorer",
	"出于安全限制，不支持直接打开可执行或脚本文件；请在资源管理器中定位": "Direct opening of executable or script files is blocked for safety; reveal it in Explorer instead",
	"无法打开文件":     "Cannot open file",
	"无法打开方式对话框":  "Cannot open the Open With dialog",
	"读取文件失败":     "Failed to read file",
	"图片不存在或已移动": "Image not found or moved",
	"不支持的图片格式":  "Unsupported image format",
	"未找到该图片":    "Image not found",
	"预览参数无效":    "Invalid preview parameters",
	"无法定位子代理目录": "Cannot locate the subagents folder",
	"无法打开链接":    "Cannot open link",
	"更新源没有当前架构的安装包或 SHA256": "Update source has no package or SHA256 for this architecture",
	"未找到定时任务":               "Scheduled task not found",
	"未找到对应的用户消息":            "Corresponding user message not found",
	"未找到该子代理":               "Subagent not found",
	"未找到该提供方":               "Provider not found",
	"未找到该文档":                "Document not found",
	"未找到该研究报告":              "Research report not found",
	"未知的权限模式":               "Unknown permission mode",
	"未配置插件索引地址":             "Plugin index URL not configured",
	"检测到二进制内容，暂不支持":         "Binary content detected; not supported",
	"模型尚未配置":                "Model not configured",
	"模型未配置":                 "Model not configured",
	"模型配置未加载":               "Model config not loaded",
	"正在检查市场，请稍候":            "Checking the market, please wait",
	"正在生成回复，请先停止当前任务再保存浏览器设置": "Generating a reply; stop the current task before saving browser settings",
	"正在生成，请先停止或等待完成":          "Generating; stop or wait for completion first",
	"正在生成，请先停止当前任务再切换模型":      "Generating; stop the current task before switching models",
	"正在生成，请先停止当前任务再删除提供方":     "Generating; stop the current task before removing a provider",
	"正在生成，请先停止当前任务再刷新模型":      "Generating; stop the current task before refreshing models",
	"正在生成，请先停止当前任务再回滚快照":      "Generating; stop the current task before rolling back snapshots",
	"正在生成，请先停止当前任务再安装更新":      "Generating; stop the current task before installing updates",
	"正在生成，请先停止当前任务再恢复会话":      "Generating; stop the current task before restoring a chat",
	"正在生成，请先停止当前任务再新增提供方":     "Generating; stop the current task before adding a provider",
	"正在生成，请先停止当前任务再重命名":       "Generating; stop the current task before renaming",
	"没有兼容当前 Harness 的版本":      "No version compatible with this Harness",
	"没有可用的模型接入方式":             "No available model provider",
	"没有已下载的更新包，请先下载更新":        "No downloaded update package; download the update first",
	"没有选择文件":                       "No file selected",
	"消息不能为空":                       "Message cannot be empty",
	"缺少运行时 node":                   "Missing node runtime",
	"缺少运行记录 ID":                    "Missing run record ID",
	"缺少子代理名称":                      "Missing subagent name",
	"职责说明不能为空":                     "Instructions cannot be empty",
	"至少保留一个提供方":                    "Keep at least one provider",
	"记忆作用域只能是 user 或 project":      "Memory scope must be user or project",
	"记忆内容不能为空":                     "Memory content cannot be empty",
	"证书编码失败":                       "Certificate encoding failed",
	"该 MCP 模板已经安装":                 "This MCP template is already installed",
	"该任务已在运行":                      "This task is already running",
	"该版本已安装":                       "This version is installed",
	"请先在设置里配置模型端点和 API Key":        "Configure a model endpoint and API key in Settings first",
	"请先填写 Base URL":                "Enter the Base URL first",
	"请填写提供方名称":                     "Enter a provider name",
	"请填写研究问题":                      "Enter a research question",
	"请求体为空":                        "Request body is empty",
	"请输入新的内容":                      "Enter new content",
	"请选择工作目录":                      "Choose a workspace folder",
	"请选择模型":                        "Choose a model",
	"HTTPS 需要证书与私钥":                "HTTPS requires a certificate and private key",
	"XLSX 工作表内容为空":                 "XLSX worksheet is empty",
	"公钥行的 key_id/公钥不能为空":           "Public key line key_id and key cannot be empty",
	"official 为保留 key_id":          "official is a reserved key_id",
	"压缩包中未找到匹配的 WIN7Harness 可执行文件": "No matching WIN7Harness executable found in the archive",
	"在生成中不能修改":                     "Cannot modify while generating",
	"disk full":                    "disk full",
	"missing dep token=SECRET":     "missing dep token=SECRET",
}

var errorPatternRules = buildErrorPatternRules()

func buildErrorPatternRules() []errTranslationRule {
	defs := [][2]string{
		{"找不到技能：%s", "Skill not found: $1"},
		{"读取会话失败：%v", "Failed to read chat: $1"},
		{"保存当前会话失败，已取消编辑重发：%w", "Failed to save current chat; edit-resend cancelled: $1"},
		{"保存当前会话失败，已取消重新生成：%w", "Failed to save current chat; regeneration cancelled: $1"},
		{"保存会话失败，已取消%s：%w", "Failed to save chat; cancelled $1: $2"},
		{"保存权限规则失败: %w", "Failed to save permission rules: $1"},
		{"会话 %s 仅加载了摘要，拒绝覆盖保存", "Chat $1 loaded summary only; refusing to overwrite"},
		{"会话文件版本 %d 高于当前程序支持的 %d，请升级 WIN7 Harness 后再打开", "Chat file version $1 is newer than supported $2; upgrade WIN7 Harness"},
		{"拒绝保存版本 %d 的会话（当前支持 %d），避免降级覆盖", "Refusing to save chat version $1 (supports $2) to avoid downgrade overwrite"},
		{"会话日志只写入 %d/%d 字节", "Chat log wrote only $1/$2 bytes"},
		{"下载失败：%w", "Download failed: $1"},
		{"下载失败：HTTP %d", "Download failed: HTTP $1"},
		{"依赖不满足：%s", "Unsatisfied dependencies: $1"},
		{"依赖无法自动安装：%s", "Cannot auto-install dependencies: $1"},
		{"插件包超过 %d MB 上限", "Plugin package exceeds the $1 MB limit"},
		{"插件 %s 未安装", "Plugin $1 is not installed"},
		{"插件 %s 未声明服务 %s", "Plugin $1 does not declare service $2"},
		{"插件启动失败：%w", "Plugin failed to start: $1"},
		{"插件 %s 启动失败：%w", "Plugin $1 failed to start: $2"},
		{"需要 WIN7 Harness >= %s，当前 %s", "Requires WIN7 Harness >= $1, current $2"},
		{"未知服务：%s", "Unknown service: $1"},
		{"未知插话模式：%s", "Unknown interject mode: $1"},
		{"未知确认选项 %q", "Unknown confirm choice $1"},
		{"版本未提升（当前 %s，新版本 %s）", "Version not increased (current $1, new $2)"},
		{"索引中没有该插件", "Plugin not found in index"},
		{"索引中没有 %s %s", "$1 $2 not found in index"},
		{"索引与插件包不一致：%s %s", "Index and plugin package mismatch: $1 $2"},
		{"索引地址必须是 http(s) URL", "Index URL must be http(s)"},
		{"整包哈希不匹配：期望 %s，实际 %s", "Package hash mismatch: expected $1, got $2"},
		{"公钥 %s 必须是 base64 的 32 字节 Ed25519 公钥", "Public key $1 must be a base64 32-byte Ed25519 key"},
		{"公钥 key_id 重复：%s", "Duplicate public key key_id: $1"},
		{"公钥行格式应为 key_id=BASE64：%s", "Public key line must be key_id=BASE64: $1"},
		{"最多一次发送 %d 张图片", "At most $1 images per message"},
		{"读取附件 %s 失败: %w", "Failed to read attachment $1: $2"},
		{"音频大小不合法（%d 字节）", "Invalid audio size ($1 bytes)"},
		{"单条记忆请控制在 %d 字以内（当前 %d 字）", "Memory entry must be within $1 chars (currently $2)"},
		{"超过单文件 %d MB 上限", "Exceeds the $1 MB per-file limit"},
		{"资料库最多保存 %d 个文档，请先删除一些", "Knowledge base holds at most $1 documents; delete some first"},
		{"附件格式无效: %w", "Invalid attachment format: $1"},
		{"附件引用无效: %w", "Invalid attachment reference: $1"},
		{"路径格式无效: %w", "Invalid path format: $1"},
		{"导入数据无效：%w", "Invalid import data: $1"},
		{"创建隔离工作区失败：%v", "Failed to create isolated workspace: $1"},
		{"移除隔离工作区失败（先提交改动，或选择强制删除）：%v", "Failed to remove isolated workspace (commit changes or force-remove): $1"},
		{"该会话有隔离工作区，先提交/清理改动或手动移除：%v", "This chat has an isolated workspace; commit/clean changes or remove it manually: $1"},
		{"该会话正在生成，先停止再创建隔离工作区", "This chat is generating; stop it before creating an isolated workspace"},
		{"该会话正在生成，先停止再移除隔离工作区", "This chat is generating; stop it before removing the isolated workspace"},
		{"该会话正在生成，先停止它再删除", "This chat is generating; stop it before deleting"},
		{"该会话正在生成，先停止它再归档", "This chat is generating; stop it before archiving"},
		{"该会话正在生成，先停止它再改分组", "This chat is generating; stop it before changing its group"},
		{"正在生成，请先停止当前任务再重命名", "Generating; stop the current task before renaming"},
		{"正在生成，先停止当前任务", "Generating; stop the current task first"},
		{"目标已存在：", "Target already exists: "},
		{"目标范围只能是 project 或 global", "Target scope must be project or global"},
		{"研究深度只能是 quick / standard / deep", "Research depth must be quick / standard / deep"},
		{"未声明的设置键：%s", "Undeclared setting key: $1"},
		{"工作目录不存在或不是目录：%s", "Workspace folder does not exist or is not a folder: $1"},
		{"尚未选择服务插件", "No service plugin selected"},
		{"删除失败：%w", "Delete failed: $1"},
		{"读取附件 %s 失败: %w", "Failed to read attachment $1: $2"},
		{"生成序列号失败：%v", "Failed to generate serial number: $1"},
		{"生成私钥失败：%v", "Failed to generate private key: $1"},
		{"签发证书失败：%v", "Failed to sign certificate: $1"},
		{"证书无效：%v", "Invalid certificate: $1"},
		{"证书生成失败：%v", "Certificate generation failed: $1"},
		{"监听 %s 失败：%v", "Failed to listen on $1: $2"},
		{"查找路径：\\n%s", "Search paths:\n$1"},
		{"WIN7H_WEBVIEW2_RUNTIME 指向的目录没有 msedgewebview2.exe：%s", "WIN7H_WEBVIEW2_RUNTIME folder has no msedgewebview2.exe: $1"},
	}
	rules := make([]errTranslationRule, 0, len(defs))
	for _, d := range defs {
		re := fmtToRegexp(d[0])
		repl := d[1]
		// 把英文模板里的 $1.. 换成 Go regexp 的 ${1}..，避免与后续数字粘连。
		repl = regexp.MustCompile(`\$(\d+)`).ReplaceAllString(repl, `${$1}`)
		rules = append(rules, errTranslationRule{re: re, repl: repl})
	}
	return rules
}

func fmtToRegexp(tpl string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	runes := []rune(tpl)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if c == '%' && i+1 < len(runes) {
			n := runes[i+1]
			if n == '%' {
				b.WriteString("%")
				i++
				continue
			}
			if strings.ContainsRune("sdvwqx", n) {
				b.WriteString("(.+)")
				i++
				continue
			}
		}
		b.WriteString(regexp.QuoteMeta(string(c)))
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func localizeErrorText(msg string) string {
	if msg == "" {
		return msg
	}
	if en, ok := exactErrorEN[msg]; ok {
		return en
	}
	for _, r := range errorPatternRules {
		if r.re.MatchString(msg) {
			return r.re.ReplaceAllString(msg, r.repl)
		}
	}
	return msg
}
