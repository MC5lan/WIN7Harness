package plugin

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"win7harness/internal/core"
)

// Stage 是插件链路中的一个阶段。UI 只依赖阶段与稳定文案，
// 不需要自己拼错误信息（SPEC-012 AC-2）。
type Stage string

const (
	StageDownload Stage = "download"
	StageVerify   Stage = "verify"
	StageExtract  Stage = "extract"
	StageInstall  Stage = "install"
	StageDeps     Stage = "deps"
	StageRuntime  Stage = "runtime"
	StageConfig   Stage = "config"
	StageStart    Stage = "start"
)

// Label 返回阶段的中文稳定文案（SPEC-012 AC-2）。
func (s Stage) Label() string {
	switch s {
	case StageDownload:
		return "下载失败"
	case StageVerify:
		return "校验失败"
	case StageExtract:
		return "解压失败"
	case StageInstall:
		return "安装失败"
	case StageDeps:
		return "依赖不满足"
	case StageRuntime:
		return "运行时缺失"
	case StageConfig:
		return "配置错误"
	case StageStart:
		return "启动失败"
	default:
		return "插件错误"
	}
}

// Error 是插件链路的统一结构化错误（SPEC-012）。
type Error struct {
	Stage    Stage
	PluginID string
	Version  string
	Op       string
	Err      error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Stage.Label()
	if e.PluginID != "" {
		msg += "：" + e.PluginID
	}
	if e.Version != "" {
		msg += " " + e.Version
	}
	if e.Op != "" {
		msg += "（" + e.Op + "）"
	}
	if e.Err != nil {
		msg += "：" + RedactSecrets(e.Err.Error())
	}
	return msg
}

// Unwrap 保留原始错误，供 errors.Is/As 继续向内判定。
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is 让 errors.Is(err, &Error{Stage: StageVerify}) 按阶段匹配（AC-7）。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || t == nil {
		return false
	}
	return e.Stage == t.Stage
}

// Wrap 把错误包成阶段错误；nil 原样返回。
func Wrap(stage Stage, id, version, op string, err error) error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) && pe.Stage == stage {
		return err
	}
	return &Error{Stage: stage, PluginID: id, Version: version, Op: op, Err: err}
}

// RecoverToError 把插件安装/启动路径的 panic 转成阶段错误（AC-8），
// 不让一个坏插件拖垮主程序。
func RecoverToError(stage Stage, id, version, op string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &Error{
				Stage: stage, PluginID: id, Version: version, Op: op,
				Err: fmt.Errorf("内部错误：%v", r),
			}
		}
	}()
	return fn()
}

// LogError 写一条脱敏后的插件日志（AC-3）。
func LogError(err error) {
	if err == nil {
		return
	}
	core.Logf("plugin: %s", RedactSecrets(err.Error()))
}

var (
	bearerRe = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	// 键名含 key/token/secret/password/sig 的 key=value 或 key: value。
	secretRe = regexp.MustCompile(`(?i)("?[A-Za-z0-9_.-]*(?:key|token|secret|password|passwd|signature|sig)[A-Za-z0-9_.-]*"?)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&}\]]+)`)
)

// RedactSecrets 按 SPEC-012 的规则脱敏日志/错误文本：
// 键名包含 KEY/TOKEN/SECRET/PASSWORD/SIG 的值替换为 ***；Bearer 令牌同理。
func RedactSecrets(s string) string {
	if s == "" {
		return s
	}
	s = bearerRe.ReplaceAllString(s, "Bearer ***")
	s = secretRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := secretRe.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		lower := strings.ToLower(strings.Trim(sub[1], `"'`))
		// 只遮看起来像凭据的键；`public_key` 这类展示字段不遮。
		if strings.HasSuffix(lower, "public_key") || strings.HasSuffix(lower, "pubkey") {
			return m
		}
		mask := "***"
		if v := sub[3]; len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
			mask = v[:1] + "***" + v[:1]
		}
		return sub[1] + sub[2] + mask
	})
	return s
}

// RedactURL 去掉 URL 中的 userinfo 与敏感 query 参数（AC-4）。
func RedactURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return RedactSecrets(raw)
	}
	u.User = nil
	q := u.Query()
	changed := false
	for k := range q {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "token") || strings.Contains(lk, "key") ||
			strings.Contains(lk, "sig") || strings.Contains(lk, "secret") ||
			strings.Contains(lk, "password") {
			q.Set(k, "***")
			changed = true
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// TailString 只保留尾部，总量不超过 max 字节，避免把整段 stderr 放进错误。
func TailString(s string, max int) string {
	const ellipsis = "…"
	if max <= len(ellipsis) || len(s) <= max {
		return s
	}
	tail := s[len(s)-(max-len(ellipsis)):]
	// 不把多字节字符切成两半。
	for len(tail) > 0 && !utf8.ValidString(tail) {
		tail = tail[1:]
	}
	return ellipsis + tail
}
