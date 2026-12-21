package page

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"

	"win7harness/internal/browser/core"
)

// artifactConn 在 protoConn 之上补齐 SPEC-027 需要的两个 CDP 返回：
// DOM 摘要 Eval 与 Page.captureScreenshot。
type artifactConn struct {
	*protoConn
	html           string
	target         string
	url            string
	title          string
	shot           []byte
	failScreenshot error
	failEval       string
}

func (c *artifactConn) Eval(ctx context.Context, expr string, out interface{}) error {
	if strings.Contains(expr, "__w7h_artifact") {
		b, _ := json.Marshal(map[string]string{
			"url": c.url, "title": c.title, "html": c.html, "target": c.target,
		})
		if out == nil {
			return nil
		}
		return json.Unmarshal(b, out)
	}
	if c.failEval != "" && strings.Contains(expr, c.failEval) {
		return errors.New("eval failed: " + c.failEval)
	}
	return c.protoConn.Eval(ctx, expr, out)
}

func (c *artifactConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if method == "Page.captureScreenshot" {
		if callParams, ok := params.(map[string]interface{}); ok {
			c.protoConn.mu.Lock()
			c.protoConn.calls = append(c.protoConn.calls, protoCall{Method: method, Params: callParams})
			c.protoConn.mu.Unlock()
		}
		if c.failScreenshot != nil {
			return c.failScreenshot
		}
		if out == nil {
			return nil
		}
		b, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(c.shot)})
		return json.Unmarshal(b, out)
	}
	return c.protoConn.Call(ctx, method, params, out)
}

func newArtifactPage(t *testing.T, root string) (*Page, *artifactConn) {
	t.Helper()
	oldDelay := artifactSettleDelay
	artifactSettleDelay = 0
	t.Cleanup(func() { artifactSettleDelay = oldDelay })

	opts := core.EngineOptions{
		ArtifactsDir:           root,
		ArtifactsRetentionDays: 3,
	}.Normalize()
	eng := newProtoEngine(opts)
	conn := &artifactConn{
		protoConn: newProtoConn(),
		url:       "http://example.test/page",
		title:     "示例页面",
		html:      "<html><body>ok</body></html>",
		shot:      []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
	}
	p := newPage(eng, Target{ID: "artifact-page", Type: "page", URL: conn.url}, conn, "", false)
	p.start()
	t.Cleanup(func() { p.markClosed("测试结束") })
	return p, conn
}

func triggerArtifactFailure(t *testing.T, p *Page) (*Artifacts, error) {
	t.Helper()
	err := p.Locator("#missing").Wait(context.Background(), core.StateVisible, core.ActionOptions{
		Timeout: 30 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("不存在的 selector 应超时失败")
	}
	arts, ok := ArtifactsFromError(err)
	if !ok || arts == nil {
		t.Fatalf("错误未携带失败产物：%v", err)
	}
	return arts, err
}

// SPEC-027 AC-1/AC-2：截图文件存在且非空，URL/title/DOM 摘要正确且截断。
func TestFailureArtifactsCaptureAndMetadata(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil
	conn.url = "http://example.test/page?token=url-secret-123"
	conn.title = "失败页面"
	conn.html = "<html><body>" + strings.Repeat("x", 9000) + "</body></html>"
	conn.target = `<div id="missing">` + strings.Repeat("y", 3000) + `</div>`

	arts, err := triggerArtifactFailure(t, p)
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("错误码不是 timeout：%v", err)
	}
	st, serr := os.Stat(arts.ScreenshotPath)
	if serr != nil || st.Size() <= 0 {
		t.Fatalf("截图文件异常：path=%q err=%v", arts.ScreenshotPath, serr)
	}
	if arts.URL != "http://example.test/page?token=[REDACTED]" {
		t.Fatalf("URL 未脱敏：%q", arts.URL)
	}
	if arts.Title != "失败页面" {
		t.Fatalf("Title=%q", arts.Title)
	}
	if len(arts.DOMExcerpt) > domExcerptMax || len(arts.DOMExcerpt) == 0 {
		t.Fatalf("DOMExcerpt 长度=%d，期望 1..%d", len(arts.DOMExcerpt), domExcerptMax)
	}
	if len(arts.TargetHTML) > targetHTMLMax || len(arts.TargetHTML) == 0 {
		t.Fatalf("TargetHTML 长度=%d，期望 1..%d", len(arts.TargetHTML), targetHTMLMax)
	}
	if arts.CapturedAt.IsZero() {
		t.Fatal("CapturedAt 未填写")
	}
	if !strings.HasPrefix(arts.Dir, root) {
		t.Fatalf("产物目录不在配置的 root 下：%q", arts.Dir)
	}
	if day := filepath.Base(filepath.Dir(arts.Dir)); len(day) != 8 {
		t.Fatalf("日期目录应为 yyyyMMdd：%q", arts.Dir)
	}
	if !strings.HasPrefix(filepath.Base(arts.Dir), "artifact-page-") {
		t.Fatalf("目录名应包含 page id：%q", arts.Dir)
	}

	manifest, merr := os.ReadFile(filepath.Join(arts.Dir, "artifacts.json"))
	if merr != nil {
		t.Fatalf("artifacts.json 未写入：%v", merr)
	}
	var decoded Artifacts
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		t.Fatalf("artifacts.json 不是合法 JSON：%v", err)
	}
	if decoded.URL != arts.URL || decoded.Title != arts.Title || decoded.ScreenshotPath != arts.ScreenshotPath {
		t.Fatalf("manifest 与返回结构不一致：%+v", decoded)
	}
}

// SPEC-027 AC-3：password value、普通 input value、textarea 与 Authorization
// 都不能进入 DOM 摘要、console 尾巴、manifest 或截图文件名。
func TestFailureArtifactsRedaction(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil
	conn.url = "http://example.test/page?token=url-secret-123"
	conn.html = `<html><body>` +
		`<input type="password" value="hunter2">` +
		`<input name="q" value="input-secret-456">` +
		`<textarea>textarea-secret-789</textarea>` +
		`<div>Authorization: Bearer header-secret-000</div>` +
		`</body></html>`
	conn.target = conn.html

	p.handleEvent("Runtime.consoleAPICalled", json.RawMessage(`{"type":"log","args":[{"value":"Authorization: Bearer console-secret-111"}]}`))

	arts, _ := triggerArtifactFailure(t, p)
	secrets := []string{
		"hunter2", "input-secret-456", "textarea-secret-789",
		"header-secret-000", "console-secret-111", "url-secret-123",
	}
	for _, secret := range secrets {
		if strings.Contains(arts.DOMExcerpt, secret) {
			t.Fatalf("DOM 摘要泄漏 %q：%s", secret, arts.DOMExcerpt)
		}
		if strings.Contains(arts.TargetHTML, secret) {
			t.Fatalf("TargetHTML 泄漏 %q", secret)
		}
		if strings.Contains(strings.Join(arts.ConsoleTail, "\n"), secret) {
			t.Fatalf("ConsoleTail 泄漏 %q", secret)
		}
		if strings.Contains(filepath.Base(arts.ScreenshotPath), secret) {
			t.Fatalf("截图文件名泄漏 %q", secret)
		}
	}
	if !strings.Contains(arts.DOMExcerpt, `data-redacted="password"`) {
		t.Fatalf("password 元素未替换为脱敏占位：%s", arts.DOMExcerpt)
	}
	manifest, _ := os.ReadFile(filepath.Join(arts.Dir, "artifacts.json"))
	for _, secret := range secrets {
		if strings.Contains(string(manifest), secret) {
			t.Fatalf("manifest 泄漏 %q", secret)
		}
	}
}

// SPEC-027 AC-3：密码值含 > 时也不能被正则截断后残留；普通 input 的 value
// 同样不能进入摘要，但 name 等非敏感属性要保留。
func TestFailureArtifactsRedactionPasswordWithAngle(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil
	conn.html = `<html><body>` +
		`<input type="password" value="a>b-secret">` +
		`<input name="q" value="ok-value">` +
		`<textarea>ta-secret</textarea>` +
		`</body></html>`
	conn.target = `<div><input type="password" value="a>b-target-secret"><input name="q" value="ok-target"></div>`

	arts, _ := triggerArtifactFailure(t, p)
	for _, secret := range []string{"b-secret", "a>b-secret", "ok-value", "ta-secret", "a>b-target-secret", "ok-target"} {
		if strings.Contains(arts.DOMExcerpt, secret) {
			t.Fatalf("DOM 摘要泄漏 %q：%s", secret, arts.DOMExcerpt)
		}
		if strings.Contains(arts.TargetHTML, secret) {
			t.Fatalf("TargetHTML 泄漏 %q：%s", secret, arts.TargetHTML)
		}
	}
	if !strings.Contains(arts.DOMExcerpt, `data-redacted="password"`) {
		t.Fatalf("password 元素未替换为脱敏占位：%s", arts.DOMExcerpt)
	}
	if !strings.Contains(arts.DOMExcerpt, `name="q"`) {
		t.Fatalf("普通 input 的非敏感属性被误删：%s", arts.DOMExcerpt)
	}
	if _, err := html.Parse(strings.NewReader(arts.DOMExcerpt)); err != nil {
		t.Fatalf("脱敏后的 DOM 摘要不是合法 HTML：%v", err)
	}
}

// SPEC-027 NFR-6：URL userinfo、api_key、fragment token 和截图错误都要脱敏。
func TestFailureArtifactsRedactsURLAndScreenshotError(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil
	conn.url = "http://user:pass@example.test/page?api_key=key-secret&ok=1#access_token=frag-secret"
	conn.html = `<html><body><a href="http://user:pass@example.test/x?api_key=key-secret">link</a></body></html>`
	conn.failScreenshot = errors.New("screenshot failed for http://user:pass@example.test?api_key=key-secret")

	arts, _ := triggerArtifactFailure(t, p)
	for _, secret := range []string{"user:pass", "key-secret", "frag-secret"} {
		if strings.Contains(arts.URL, secret) {
			t.Fatalf("URL 泄漏 %q：%s", secret, arts.URL)
		}
		if strings.Contains(arts.DOMExcerpt, secret) {
			t.Fatalf("DOM 摘要泄漏 %q：%s", secret, arts.DOMExcerpt)
		}
		if strings.Contains(arts.ScreenshotError, secret) {
			t.Fatalf("ScreenshotError 泄漏 %q：%s", secret, arts.ScreenshotError)
		}
	}
	if !strings.Contains(arts.URL, "[REDACTED]") || !strings.Contains(arts.URL, "ok=1") {
		t.Fatalf("URL 脱敏结果异常：%s", arts.URL)
	}
}

// SPEC-027 次要修复：Wait 的注入运行时失败仍要抓产物；参数错误不抓。
func TestFailureArtifactsWaitRuntimeFailure(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.failEval = "/*"

	err := p.Locator("#x").Wait(context.Background(), core.StateVisible, core.ActionOptions{Timeout: 30 * time.Millisecond})
	if err == nil {
		t.Fatal("注入失败时 Wait 应返回错误")
	}
	arts, ok := ArtifactsFromError(err)
	if !ok || arts == nil {
		t.Fatalf("Wait 运行时失败未携带产物：%v", err)
	}
	if arts.ScreenshotPath == "" || arts.ScreenshotPath == "error" {
		t.Fatalf("Wait 产物截图异常：%+v", arts)
	}
	if got := artifactDirCount(t, root); got != 1 {
		t.Fatalf("Wait 失败应只抓一次，目录数=%d", got)
	}

	// 非法 selector 属于参数错误，不能创建产物。
	root2 := t.TempDir()
	p2, _ := newArtifactPage(t, root2)
	err = p2.Locator("role=").Wait(context.Background(), core.StateVisible, core.ActionOptions{Timeout: 30 * time.Millisecond})
	if err == nil {
		t.Fatal("非法 selector 应失败")
	}
	if _, ok := ArtifactsFromError(err); ok {
		t.Fatal("非法 selector 不应携带产物")
	}
	if got := artifactDirCount(t, root2); got != 0 {
		t.Fatalf("参数错误不应创建产物目录，实际 %d", got)
	}
}

// SPEC-027 次要修复：合法 WaitForURL 超时要抓产物，非法 pattern 不抓。
func TestFailureArtifactsWaitForURL(t *testing.T) {
	root := t.TempDir()
	p, _ := newArtifactPage(t, root)
	err := p.WaitForURL(context.Background(), "http://never.test/", core.WaitOptions{Timeout: 30 * time.Millisecond})
	if err == nil || !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("WaitForURL 应超时：%v", err)
	}
	arts, ok := ArtifactsFromError(err)
	if !ok || arts == nil || arts.ScreenshotPath == "" || arts.ScreenshotPath == "error" {
		t.Fatalf("WaitForURL 超时未携带有效产物：%+v", arts)
	}
	if got := artifactDirCount(t, root); got != 1 {
		t.Fatalf("WaitForURL 失败应只抓一次，目录数=%d", got)
	}

	_, ok = ArtifactsFromError(p.WaitForURL(context.Background(), "/[/", core.WaitOptions{Timeout: time.Second}))
	if ok {
		t.Fatal("非法 WaitForURL pattern 不应携带产物")
	}
	if got := artifactDirCount(t, root); got != 1 {
		t.Fatalf("非法 pattern 不应新增产物目录，实际 %d", got)
	}
}

// SPEC-027 重要修复：legacy select 失败只抓一次，不能因兜底参数求值重复截图。
func TestFailureArtifactsLegacySelectCapturesOnce(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil

	err := p.Locator("#missing").(*Locator).SelectLegacyText(context.Background(), "nope", core.ActionOptions{Timeout: 30 * time.Millisecond})
	if err == nil {
		t.Fatal("不存在的 select 选项应失败")
	}
	if _, ok := ArtifactsFromError(err); !ok {
		t.Fatalf("select 失败未携带产物：%v", err)
	}
	if got := artifactDirCount(t, root); got != 1 {
		t.Fatalf("select 失败产物目录数=%d，期望 1", got)
	}
}

// 工具回灌只压缩副本，磁盘/原始 Artifacts 仍保留完整证据。
func TestArtifactsCompactForTool(t *testing.T) {
	console := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		console = append(console, strings.Repeat(fmt.Sprintf("line-%d-", i), 1000))
	}
	a := &Artifacts{
		DOMExcerpt:      strings.Repeat("x", domExcerptMax+10),
		TargetHTML:      strings.Repeat("y", targetHTMLMax+10),
		ConsoleTail:     console,
		ScreenshotError: strings.Repeat("z", 2000),
	}
	cp := a.CompactForTool()
	if len(cp.DOMExcerpt) > toolDOMExcerptMax || len(cp.TargetHTML) > toolTargetHTMLMax {
		t.Fatalf("工具摘要未裁剪：dom=%d target=%d", len(cp.DOMExcerpt), len(cp.TargetHTML))
	}
	if len(cp.ConsoleTail) != toolConsoleTailMax {
		t.Fatalf("ConsoleTail 条数=%d，期望 %d", len(cp.ConsoleTail), toolConsoleTailMax)
	}
	for _, line := range cp.ConsoleTail {
		if len(line) > toolConsoleLineMax {
			t.Fatalf("ConsoleTail 单行过长：%d", len(line))
		}
	}
	if len(cp.ScreenshotError) > toolScreenshotErrMax {
		t.Fatalf("ScreenshotError 未裁剪：%d", len(cp.ScreenshotError))
	}
	if len(a.DOMExcerpt) != domExcerptMax+10 || len(a.ConsoleTail) != 20 {
		t.Fatal("CompactForTool 修改了原始 Artifacts")
	}
}

func artifactDirCount(t *testing.T, root string) int {
	t.Helper()
	days, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, day := range days {
		if !day.IsDir() {
			continue
		}
		subs, err := os.ReadDir(filepath.Join(root, day.Name()))
		if err != nil {
			continue
		}
		for _, sub := range subs {
			if sub.IsDir() {
				count++
			}
		}
	}
	return count
}

// SPEC-027 AC-4：并发失败目录不重名，且都能拿到独立截图。
func TestFailureArtifactsConcurrentDirs(t *testing.T) {
	root := t.TempDir()
	p, _ := newArtifactPage(t, root)

	const n = 4
	arts := make([]*Artifacts, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			arts[i] = p.CaptureFailureArtifacts("#x")
		}(i)
	}
	wg.Wait()

	seen := map[string]bool{}
	for i, a := range arts {
		if a == nil || a.Dir == "" {
			t.Fatalf("第 %d 次捕获未返回产物", i)
		}
		if seen[a.Dir] {
			t.Fatalf("目录重复：%s", a.Dir)
		}
		seen[a.Dir] = true
		if st, err := os.Stat(a.ScreenshotPath); err != nil || st.Size() <= 0 {
			t.Fatalf("第 %d 次截图异常：%v", i, err)
		}
	}
}

// SPEC-027 AC-5：成功动作不创建目录；显式跳过产物的中间试探也不落盘。
func TestFailureArtifactsSuccessDoesNotWrite(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)

	if err := p.Locator("#a").Click(context.Background(), core.ActionOptions{Force: true}); err != nil {
		t.Fatalf("成功 click 不应失败：%v", err)
	}
	assertDirEmpty(t, root)

	// select 的 Labels/Values 试探使用 SkipFailureArtifacts：中间失败不能落盘。
	conn.matches = nil
	err := p.Locator("#missing").Click(context.Background(), core.ActionOptions{
		Timeout:              30 * time.Millisecond,
		SkipFailureArtifacts: true,
	})
	if err == nil {
		t.Fatal("不存在的 selector 应失败")
	}
	if _, ok := ArtifactsFromError(err); ok {
		t.Fatal("SkipFailureArtifacts 失败仍携带了产物")
	}
	assertDirEmpty(t, root)
}

func assertDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取产物目录失败：%v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("成功/跳过产物时目录不应增长：%v", entries)
	}
}

// SPEC-027 AC-6：截图失败时保留原始错误码，manifest 仍写入，不 panic。
func TestFailureArtifactsScreenshotFailureKeepsCode(t *testing.T) {
	root := t.TempDir()
	p, conn := newArtifactPage(t, root)
	conn.matches = nil
	conn.failScreenshot = errors.New("page crashed")

	arts, err := triggerArtifactFailure(t, p)
	if !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("截图失败不应覆盖原始错误码：%v", err)
	}
	if arts.ScreenshotPath != "error" {
		t.Fatalf("截图失败应标记 error，实际 %q", arts.ScreenshotPath)
	}
	if !strings.Contains(arts.ScreenshotError, "page crashed") {
		t.Fatalf("ScreenshotError=%q", arts.ScreenshotError)
	}
	if _, err := os.Stat(filepath.Join(arts.Dir, "artifacts.json")); err != nil {
		t.Fatalf("截图失败时 manifest 仍应写入：%v", err)
	}
	if _, err := os.Stat(filepath.Join(arts.Dir, "screenshot.png")); !os.IsNotExist(err) {
		t.Fatalf("截图失败不应留下空的 screenshot.png：%v", err)
	}
}

// SPEC-027 未决问题：ConsoleTail 只保留最新 20 条（console + pageerror）。
func TestFailureArtifactsConsoleTailLimit(t *testing.T) {
	root := t.TempDir()
	p, _ := newArtifactPage(t, root)

	for i := 0; i < 25; i++ {
		payload := fmt.Sprintf(`{"type":"log","args":[{"value":"line-%d"}]}`, i)
		p.handleEvent("Runtime.consoleAPICalled", json.RawMessage(payload))
	}
	p.handleEvent("Runtime.exceptionThrown", json.RawMessage(`{"exceptionDetails":{"text":"boom","exception":{"description":"pageerror-line"}}}`))

	arts := p.CaptureFailureArtifacts("#x")
	if arts == nil {
		t.Fatal("未返回产物")
	}
	if len(arts.ConsoleTail) != consoleTailMax {
		t.Fatalf("ConsoleTail 条数=%d，期望 %d", len(arts.ConsoleTail), consoleTailMax)
	}
	if !strings.Contains(arts.ConsoleTail[0], "line-6") {
		t.Fatalf("最旧条目应为 line-6：%q", arts.ConsoleTail[0])
	}
	if !strings.Contains(arts.ConsoleTail[len(arts.ConsoleTail)-1], "pageerror-line") {
		t.Fatalf("最新条目应为 pageerror：%q", arts.ConsoleTail[len(arts.ConsoleTail)-1])
	}
}

func TestPruneArtifactDirs(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	oldDay := now.AddDate(0, 0, -5).Format("20060102")
	keepDay := now.AddDate(0, 0, -2).Format("20060102")
	today := now.Format("20060102")
	for _, name := range []string{oldDay, keepDay, today, "not-a-date"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	pruneArtifactDirs(root, 3, now)

	if _, err := os.Stat(filepath.Join(root, oldDay)); !os.IsNotExist(err) {
		t.Fatalf("超过保留期的日期目录未清理：%s", oldDay)
	}
	for _, name := range []string{keepDay, today, "not-a-date"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("不应清理 %s：%v", name, err)
		}
	}
}
