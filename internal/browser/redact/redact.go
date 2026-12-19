// Package redact 是网络脱敏引擎的共享契约（SPEC-050）。
//
// 需求 §6.3 要求 HAR、请求日志、审计事件与 Auth 凭据在**生成时**强制脱敏
// （不是导出时），任何写入或输出前必须经过本包，中间结构不得保留明文。
// 脱敏不可关闭，本包不提供"保留原文"模式。
//
// 统一入口与四类接入点的对应：
//   - HAR 写入（SPEC-051）：URL / Headers / JSON / DOMExcerpt；
//   - 请求日志输出：Text；
//   - 审计事件：Text（凭据参数一律不得进入审计原文）；
//   - Auth 凭据（SPEC-053）：凭据仅内存使用，任何日志/审计回显先过 Text。
//
// 必删字段清单的唯一来源是需求 §6.3：Authorization、Cookie、Set-Cookie、
// X-Auth-Token、任意 *token* / *secret* / *password* 键（header 名与 JSON body
// 键，大小写不敏感）、URL query 中 token/sign/key。新增字段须先改需求文档。
//
// 依赖约束（AC-1，ADR-003 依赖方向）：本包不依赖仓库内其他包，不引入
// net/http；HTML 解析沿用 SPEC-027 复审定稿的解析器方式（golang.org/x/net/html），
// 不回退到正则拼接。
package redact

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// placeholder 是脱敏占位符，沿用 SPEC-027 的既有输出格式（AC-2 行为不变）。
const placeholder = "[REDACTED]"

// §6.3 必删的精确字段名（大小写不敏感）。
var exactSensitiveNames = map[string]bool{
	"authorization": true,
	"cookie":        true,
	"set-cookie":    true,
	"x-auth-token":  true,
}

// §6.3 任意 *token* / *secret* / *password* 键的通配子串。
var sensitiveKeySubstrings = []string{"token", "secret", "password"}

// reSensitiveHead / reBearer / reSensitiveKV / reURLToken / reURLUserinfo
// 自 page/artifacts.go 原样迁移（SPEC-050：只允许实现位置迁移，语义不变）。
var (
	reSensitiveHead = regexp.MustCompile(`(?i)\b(authorization|set-cookie|cookie|x-auth-token)\b\s*[:=]\s*[^\r\n<]+`)
	reBearer        = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	reSensitiveKV   = regexp.MustCompile(`(?i)("?(?:token|secret|password|api[_-]?key)"?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}<&#]+)`)
	reURLToken      = regexp.MustCompile(`(?i)([?&#](?:token|sign|key|secret|password|api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token)=)[^&#\s"']+`)
	// userinfo 限定在 authority 段内，避免把 query 里的 email=user@host 当成账号。
	reURLUserinfo = regexp.MustCompile(`(?i)\b(https?:)?//([^/@?#\s"'<>]+@)`)
	// reQueryWildcard 补齐网络侧：query 里任意 *token*/*secret*/*password* 键
	//（reURLToken 只覆盖固定名），仅用于 URL，不进 Text 以保持 SPEC-027 语义不变。
	reQueryWildcard = regexp.MustCompile(`(?i)([?&#][A-Za-z0-9_.\-]*(?:token|secret|password)[A-Za-z0-9_.\-]*=)[^&#\s"']*`)
)

// Text 对自由文本做保守脱敏（原 page.redactSensitiveText，语义不变）。
//
// 覆盖：URL userinfo、Bearer 令牌、§6.3 敏感 header 的"名: 值"文本形态、
// token/secret/password/api_key 键值对、URL query 固定敏感名。适用于错误消息、
// console 行、审计事件与请求日志等一切自由文本输出。
func Text(s string) string {
	if s == "" {
		return ""
	}
	s = reURLUserinfo.ReplaceAllString(s, "$1//[REDACTED]@")
	s = reBearer.ReplaceAllString(s, "Bearer "+placeholder)
	s = reSensitiveHead.ReplaceAllString(s, "$1: "+placeholder)
	s = reSensitiveKV.ReplaceAllString(s, "$1"+placeholder)
	s = reURLToken.ReplaceAllString(s, "$1"+placeholder)
	return s
}

// IsSensitiveKey 判断 header 名或 JSON body 键是否命中 §6.3 必删清单：
// Authorization/Cookie/Set-Cookie/X-Auth-Token 精确匹配（大小写不敏感），
// 或包含 token/secret/password 子串。误伤按保守脱敏执行，不构成缺陷。
func IsSensitiveKey(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if exactSensitiveNames[n] {
		return true
	}
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

// IsSensitiveQueryKey 判断 URL query 参数名是否必删：在 IsSensitiveKey 之上
// 追加 §6.3 query 专属的 sign/key 子串（覆盖 token/sign/key 及其变体）。
func IsSensitiveQueryKey(name string) bool {
	if IsSensitiveKey(name) {
		return true
	}
	n := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(n, "sign") || strings.Contains(n, "key")
}

// URL 脱敏 URL 字符串：先过 Text（userinfo、Bearer、固定敏感名），
// 再补齐 query 中任意 *token*/*secret*/*password* 键的值。脱敏幂等。
func URL(s string) string {
	if s == "" {
		return ""
	}
	return reQueryWildcard.ReplaceAllString(Text(s), "$1"+placeholder)
}

// Header 返回单个 header 的脱敏值：敏感名整个值替换为占位符，
// 非敏感名的值仍过 Text（Referer 等 URL 型 header 可能携带令牌）。
func Header(name, value string) string {
	if IsSensitiveKey(name) {
		return placeholder
	}
	return Text(value)
}

// Headers 返回脱敏后的 header 副本，不修改传入 map。
func Headers(h map[string]string) map[string]string {
	if h == nil {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = Header(k, v)
	}
	return out
}

// JSON 脱敏 JSON body（或任意 JSON 文本）：
//   - 键命中 §6.3 清单（大小写不敏感）时，整个值替换为占位符；
//   - 其余字符串值仍过 Text，捕获嵌在值里的 Bearer/URL 令牌；
//   - 数字用 json.Number 原样保留，不做浮点重写；
//   - 解析失败时退化为 Text 全文脱敏，绝不让原文直通。
func JSON(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return []byte(Text(string(data)))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// 不做 HTML 转义：HAR/日志里的 URL 与文本应保持可读的 & 字符。
	enc.SetEscapeHTML(false)
	if err := enc.Encode(redactValue(v)); err != nil {
		return []byte(Text(string(data)))
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func redactValue(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, val := range t {
			if IsSensitiveKey(k) {
				out[k] = placeholder
			} else {
				out[k] = redactValue(val)
			}
		}
		return out
	case []interface{}:
		for i := range t {
			t[i] = redactValue(t[i])
		}
		return t
	case string:
		return Text(t)
	default:
		return t
	}
}

// DOMExcerpt 在 Go 侧兜底脱敏 HTML，确保 JS 克隆失败或未来 inject 脚本变化时
// 也不会把 input value / password 属性写进产物（SPEC-027 AC-3）。
//
// 这里用 HTML 解析而不是正则：属性值里可能含 `>`（例如密码 a>b），
// 正则的 [^>]* 会截断标签并把剩余密码值漏进摘要。fragment=true 时按元素片段
// 解析，避免给 target_html 额外包 html/head/body。
func DOMExcerpt(raw string, fragment bool) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var nodes []*html.Node
	if fragment {
		ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
		ns, err := html.ParseFragment(strings.NewReader(raw), ctx)
		if err != nil {
			return ""
		}
		nodes = ns
	} else {
		doc, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			return ""
		}
		nodes = []*html.Node{doc}
	}
	for _, n := range nodes {
		redactDOMNode(n)
	}
	var b strings.Builder
	for _, n := range nodes {
		if err := html.Render(&b, n); err != nil {
			return ""
		}
	}
	return b.String()
}

func redactDOMNode(n *html.Node) {
	if n == nil {
		return
	}
	switch n.Type {
	case html.ElementNode:
		switch strings.ToLower(n.Data) {
		case "input":
			if strings.EqualFold(htmlAttr(n.Attr, "type"), "password") {
				// password 元素只留脱敏占位，属性值（name/id/value 等）全部移除。
				n.Attr = []html.Attribute{{Key: "data-redacted", Val: "password"}}
			} else {
				n.Attr = removeHTMLAttr(n.Attr, "value")
			}
		case "textarea":
			n.Attr = []html.Attribute{{Key: "data-redacted", Val: "textarea"}}
			for c := n.FirstChild; c != nil; {
				next := c.NextSibling
				n.RemoveChild(c)
				c = next
			}
		}
		// 只改属性值，不碰引号/标签边界，避免生成非法 HTML。
		for i := range n.Attr {
			n.Attr[i].Val = Text(n.Attr[i].Val)
		}
	case html.TextNode, html.CommentNode:
		n.Data = Text(n.Data)
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		redactDOMNode(c)
		c = next
	}
}

func htmlAttr(attrs []html.Attribute, key string) string {
	for _, a := range attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func removeHTMLAttr(attrs []html.Attribute, key string) []html.Attribute {
	out := attrs[:0]
	for _, a := range attrs {
		if !strings.EqualFold(a.Key, key) {
			out = append(out, a)
		}
	}
	return out
}
