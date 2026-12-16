package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"win7harness/internal/browser/core"
)

const (
	// consoleTailMax 是 ConsoleTail 的保留条数（SPEC-027 未决问题结论：20）。
	consoleTailMax = 20
	// domExcerptMax 是 DOM 摘要上限（8KB，按 UTF-8 字节截断）。
	domExcerptMax = 8 * 1024
	// targetHTMLMax 是选中元素 outerHTML 上限（2KB）。
	targetHTMLMax = 2 * 1024
)

// artifactSettleDelay 是截图前的静置时间，降低抓到导航中间态的概率。
// 测试可置 0，生产默认 200ms。
var artifactSettleDelay = 200 * time.Millisecond

// artifactSeq 是进程内自增序号；目录创建用 os.Mkdir 的原子性兜底，
// 因此进程重启后重复序号也不会覆盖已有目录。
var artifactSeq uint64

// Artifacts 是一次失败动作的本地证据。
//
// ScreenshotPath 正常时是 screenshot.png 的绝对路径；截图失败时为 "error"，
// 具体原因写在 ScreenshotError（SPEC-027 AC-6）。JSON 键沿用票据里的
// failure_artifacts 语义，因此截图字段直接叫 screenshot。
type Artifacts struct {
	ScreenshotPath  string    `json:"screenshot"`
	ScreenshotError string    `json:"screenshot_error,omitempty"`
	URL             string    `json:"url"`
	Title           string    `json:"title"`
	DOMExcerpt      string    `json:"dom_excerpt"`
	TargetHTML      string    `json:"target_html,omitempty"`
	ConsoleTail     []string  `json:"console_tail,omitempty"`
	CapturedAt      time.Time `json:"captured_at"`
	Dir             string    `json:"dir,omitempty"`
}

// 工具层回灌预算。完整证据始终保留在 Dir 下，这里只裁剪回灌给模型的可变长字段，
// 避免一次失败把 8KB DOM + 20 条 console 原样塞进上下文。
const (
	toolDOMExcerptMax    = 2 * 1024
	toolTargetHTMLMax    = 512
	toolScreenshotErrMax = 512
	toolConsoleTailMax   = 4
	toolConsoleLineMax   = 256
)

// CompactForTool 返回只用于模型回灌的裁剪副本，不修改原 Artifacts。
//
// URL、Title、Screenshot、Dir、CapturedAt 保持原值，确保仍能定位完整证据；
// DOM/console 只保留摘要，完整版本见 Dir/artifacts.json 与 dom.html。
func (a *Artifacts) CompactForTool() *Artifacts {
	if a == nil {
		return nil
	}
	cp := *a
	cp.DOMExcerpt = truncateUTF8(a.DOMExcerpt, toolDOMExcerptMax)
	cp.TargetHTML = truncateUTF8(a.TargetHTML, toolTargetHTMLMax)
	cp.ScreenshotError = truncateUTF8(a.ScreenshotError, toolScreenshotErrMax)
	if len(a.ConsoleTail) > toolConsoleTailMax {
		cp.ConsoleTail = append([]string(nil), a.ConsoleTail[len(a.ConsoleTail)-toolConsoleTailMax:]...)
	} else {
		cp.ConsoleTail = append([]string(nil), a.ConsoleTail...)
	}
	for i := range cp.ConsoleTail {
		cp.ConsoleTail[i] = truncateUTF8(cp.ConsoleTail[i], toolConsoleLineMax)
	}
	return &cp
}

// ActionError 把失败产物附着在原始错误上。
//
// Error/Unwrap 都委托原错误：工具层仍然看到原来的 timeout/not_visible 文本，
// core.AsPwError、core.IsCode、errors.Is/As 的行为完全不变。
type ActionError struct {
	Err       error
	Artifacts *Artifacts
}

func (e *ActionError) Error() string {
	if e == nil || e.Err == nil {
		return "browser action failed"
	}
	return e.Err.Error()
}

func (e *ActionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ArtifactsFromError 从错误链里取出失败产物。
func ArtifactsFromError(err error) (*Artifacts, bool) {
	var ae *ActionError
	if errors.As(err, &ae) && ae.Artifacts != nil {
		return ae.Artifacts, true
	}
	return nil, false
}

// WithArtifacts 在错误上附着产物；已有产物的错误不重复包装。
func WithArtifacts(err error, arts *Artifacts) error {
	if err == nil || arts == nil {
		return err
	}
	if _, ok := ArtifactsFromError(err); ok {
		return err
	}
	return &ActionError{Err: err, Artifacts: arts}
}

// CaptureFailureArtifacts 抓取一次失败证据（截图 + DOM 摘要 + console 尾巴），
// 返回值用于 InspectTarget 等“动作尚未进入 Locator”的前置失败路径。
//
// 任何捕获错误都只能 best-effort：失败时返回 nil，绝不改变原始错误。
func (p *Page) CaptureFailureArtifacts(selector string) (out *Artifacts) {
	defer func() {
		if r := recover(); r != nil {
			logf("browser: 失败产物捕获 panic（已忽略）：%v", r)
			out = nil
		}
	}()
	if p == nil || p.engine == nil || p.conn == nil {
		return nil
	}
	root := strings.TrimSpace(p.engine.opts.ArtifactsDir)
	if root == "" {
		// 独立 page Engine 未注入目录时保持静默，避免测试写用户目录。
		return nil
	}
	if p.isClosed() {
		return nil
	}

	now := time.Now()
	dir, err := createArtifactDir(root, p.target.ID, now)
	if err != nil {
		logf("browser: 创建失败产物目录失败：%v", err)
		return nil
	}
	arts := &Artifacts{
		URL:        redactSensitiveText(p.URL()),
		CapturedAt: now,
		Dir:        dir,
	}

	if artifactSettleDelay > 0 {
		time.Sleep(artifactSettleDelay)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var dom artifactDOM
	if err := p.conn.Eval(ctx, buildArtifactJS(selector), &dom); err == nil {
		if strings.TrimSpace(dom.URL) != "" {
			arts.URL = redactSensitiveText(dom.URL)
		}
		if strings.TrimSpace(dom.Title) != "" {
			arts.Title = redactSensitiveText(dom.Title)
		}
		arts.DOMExcerpt = truncateUTF8(redactDOMExcerpt(dom.HTML, false), domExcerptMax)
		arts.TargetHTML = truncateUTF8(redactDOMExcerpt(dom.Target, true), targetHTMLMax)
	} else {
		logf("browser: 读取失败 DOM 摘要失败：%s", redactSensitiveText(err.Error()))
	}

	for _, line := range p.consoleSnapshot() {
		arts.ConsoleTail = append(arts.ConsoleTail, truncateUTF8(redactSensitiveText(line), 1000))
	}

	shot, shotErr := p.Screenshot(ctx, core.ScreenshotOptions{Format: "png"})
	if shotErr != nil || len(shot) == 0 {
		arts.ScreenshotPath = "error"
		if shotErr != nil {
			arts.ScreenshotError = redactSensitiveText(shotErr.Error())
		} else {
			arts.ScreenshotError = "截图返回空数据"
		}
	} else {
		shotPath := filepath.Join(dir, "screenshot.png")
		if werr := os.WriteFile(shotPath, shot, 0o600); werr != nil {
			arts.ScreenshotPath = "error"
			arts.ScreenshotError = redactSensitiveText(werr.Error())
		} else {
			arts.ScreenshotPath = shotPath
		}
	}

	// 即使截图失败也要落 manifest，保证失败原因和 DOM 摘要可复查。
	if manifest, merr := json.MarshalIndent(arts, "", "  "); merr == nil {
		if werr := os.WriteFile(filepath.Join(dir, "artifacts.json"), manifest, 0o600); werr != nil {
			logf("browser: 写入失败产物 manifest 失败：%v", werr)
		}
	}
	if arts.DOMExcerpt != "" {
		_ = os.WriteFile(filepath.Join(dir, "dom.html"), []byte(arts.DOMExcerpt), 0o600)
	}

	pruneArtifactDirs(root, p.engine.opts.ArtifactsRetentionDays, now)
	return arts
}

// withFailureArtifacts 是动作失败钩子：已有产物的错误不重复抓。
func (p *Page) withFailureArtifacts(op, selector string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := ArtifactsFromError(err); ok {
		return err
	}
	if p.isClosed() {
		return err
	}
	arts := p.CaptureFailureArtifacts(selector)
	if arts == nil {
		return err
	}
	return WithArtifacts(err, arts)
}

func (p *Page) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *Page) consoleSnapshot() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.consoleTail) == 0 {
		return nil
	}
	out := make([]string, len(p.consoleTail))
	copy(out, p.consoleTail)
	return out
}

// appendConsoleTail 维护最多 consoleTailMax 条的环形缓冲（最旧先丢）。
func appendConsoleTail(buf []string, line string) []string {
	buf = append(buf, line)
	if len(buf) > consoleTailMax {
		buf = buf[len(buf)-consoleTailMax:]
	}
	return buf
}

type artifactDOM struct {
	URL    string `json:"url"`
	Title  string `json:"title"`
	HTML   string `json:"html"`
	Target string `json:"target"`
}

// artifactJSTemplate 在页面内克隆 DOM 并先做一轮脱敏，减少 8KB 摘要里
// 携带明文 value 的机会。Go 侧还会二次脱敏（see redactDOMExcerpt）。
const artifactJSTemplate = `(function(){
  var __w7h_artifact=1;
  var sel=__SELECTOR__;
  function clean(node){
    if(!node||!node.querySelectorAll)return node;
    var list=node.querySelectorAll('input,textarea');
    for(var i=0;i<list.length;i++){
      var el=list[i];
      var tag=(el.tagName||'').toLowerCase();
      if(tag==='input'){
        var type=(el.getAttribute('type')||'').toLowerCase();
        if(type==='password'){
          while(el.attributes.length)el.removeAttribute(el.attributes[0].name);
          el.setAttribute('data-redacted','password');
          continue;
        }
        el.removeAttribute('value');
        try{el.value='';}catch(e){}
      }else{
        while(el.attributes.length)el.removeAttribute(el.attributes[0].name);
        el.setAttribute('data-redacted','textarea');
        el.textContent='';
      }
    }
    return node;
  }
  var html='',target='',url='',title='';
  try{url=location.href||'';}catch(e){}
  try{title=document.title||'';}catch(e){}
  try{
    if(document.documentElement){
      var clone=clean(document.documentElement.cloneNode(true));
      html=clone.outerHTML||'';
      if(html.length>16384)html=html.substring(0,16384);
    }
  }catch(e){}
  try{
    if(sel){
      var el=document.querySelector(sel);
      if(el){
        var tc=clean(el.cloneNode(true));
        target=tc.outerHTML||'';
        if(target.length>4096)target=target.substring(0,4096);
      }
    }
  }catch(e){}
  return {url:url,title:title,html:html,target:target};
})()`

func buildArtifactJS(selector string) string {
	selector = strings.TrimSpace(selector)
	if strings.HasPrefix(strings.ToLower(selector), "css=") {
		selector = strings.TrimSpace(selector[4:])
	}
	lit := "null"
	if selector != "" {
		if b, err := json.Marshal(selector); err == nil {
			lit = string(b)
		}
	}
	return strings.Replace(artifactJSTemplate, "__SELECTOR__", lit, 1)
}

var (
	reSensitiveHead = regexp.MustCompile(`(?i)\b(authorization|set-cookie|cookie|x-auth-token)\b\s*[:=]\s*[^\r\n<]+`)
	reBearer        = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	reSensitiveKV   = regexp.MustCompile(`(?i)("?(?:token|secret|password|api[_-]?key)"?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}<&#]+)`)
	reURLToken      = regexp.MustCompile(`(?i)([?&#](?:token|sign|key|secret|password|api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token)=)[^&#\s"']+`)
	// userinfo 限定在 authority 段内，避免把 query 里的 email=user@host 当成账号。
	reURLUserinfo = regexp.MustCompile(`(?i)\b(https?:)?//([^/@?#\s"'<>]+@)`)
)

// redactDOMExcerpt 在 Go 侧兜底脱敏，确保 JS 克隆失败或未来 inject 脚本变化时
// 也不会把 input value / password 属性写进磁盘（SPEC-027 AC-3）。
//
// 这里用 HTML 解析而不是正则：属性值里可能含 `>`（例如密码 a>b），
// 正则的 [^>]* 会截断标签并把剩余密码值漏进摘要。fragment=true 时按元素片段
// 解析，避免给 target_html 额外包 html/head/body。
func redactDOMExcerpt(raw string, fragment bool) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var nodes []*html.Node
	if fragment {
		ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
		ns, err := html.ParseFragment(strings.NewReader(raw), ctx)
		if err != nil {
			logf("browser: 解析失败产物 DOM 片段失败：%s", redactSensitiveText(err.Error()))
			return ""
		}
		nodes = ns
	} else {
		doc, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			logf("browser: 解析失败产物 DOM 失败：%s", redactSensitiveText(err.Error()))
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
			logf("browser: 序列化失败产物 DOM 失败：%s", redactSensitiveText(err.Error()))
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
			n.Attr[i].Val = redactSensitiveText(n.Attr[i].Val)
		}
	case html.TextNode, html.CommentNode:
		n.Data = redactSensitiveText(n.Data)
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

func redactSensitiveText(s string) string {
	if s == "" {
		return ""
	}
	s = reURLUserinfo.ReplaceAllString(s, "$1//[REDACTED]@")
	s = reBearer.ReplaceAllString(s, "Bearer [REDACTED]")
	s = reSensitiveHead.ReplaceAllString(s, "$1: [REDACTED]")
	s = reSensitiveKV.ReplaceAllString(s, "$1[REDACTED]")
	s = reURLToken.ReplaceAllString(s, "$1[REDACTED]")
	return s
}

// truncateUTF8 按字节上限截断，但不会切出半个 UTF-8 字符。
func truncateUTF8(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	b := []byte(s[:max])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

// createArtifactDir 生成 <root>/<yyyyMMdd>/<safe-page-id>-<seq>/。
//
// 先 MkdirAll 日期目录，再用 os.Mkdir 抢最终目录：同名（并发或进程重启）
// 时递增 seq 重试，绝不覆盖已有证据（SPEC-027 AC-4）。
func createArtifactDir(root, pageID string, now time.Time) (string, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	day := filepath.Join(root, now.Format("20060102"))
	if err := os.MkdirAll(day, 0o755); err != nil {
		return "", err
	}
	base := sanitizeArtifactSegment(pageID)
	for i := 0; i < 10000; i++ {
		n := atomic.AddUint64(&artifactSeq, 1)
		dir := filepath.Join(day, fmt.Sprintf("%s-%d", base, n))
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
	return "", errors.New("失败产物目录序号耗尽")
}

func sanitizeArtifactSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		out = "page"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	// Windows 保留名（CON/NUL/COM1…）不能直接作为目录名。
	switch strings.ToUpper(out) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		out = "_" + out
	}
	return out
}

// pruneArtifactDirs 只清理 root 下严格匹配 yyyyMMdd 的日期目录。
// days<=0 表示不自动清理；保留含今天在内最近 days 个自然日。
func pruneArtifactDirs(root string, days int, now time.Time) {
	if days <= 0 {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -(days - 1))
	cutoff = time.Date(cutoff.Year(), cutoff.Month(), cutoff.Day(), 0, 0, 0, 0, cutoff.Location())
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		day, err := time.ParseInLocation("20060102", e.Name(), now.Location())
		if err != nil {
			continue
		}
		if day.Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}
