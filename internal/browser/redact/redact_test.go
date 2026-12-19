package redact

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

// AC-2 前半：Text 自 page/artifacts.go 原样迁移，SPEC-027 语义逐条不变。
func TestRedactTextSPEC027Semantics(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			// 注意：reBearer 先替换为 "Bearer [REDACTED]"，随后 reSensitiveHead
			// 把整个值替换为占位符——这是 SPEC-027 的既有行为，原样迁移。
			name: "Authorization 值替换，字段名保留",
			in:   "Authorization: Bearer header-secret-000",
			want: "Authorization: [REDACTED]",
		},
		{
			name: "大小写不敏感",
			in:   "AUTHORIZATION: bearer abc.def-123",
			want: "AUTHORIZATION: [REDACTED]",
		},
		{
			name: "Cookie 头",
			in:   "cookie: sid=cookie-secret-1",
			want: "cookie: [REDACTED]",
		},
		{
			name: "Set-Cookie 头",
			in:   "Set-Cookie: sid=cookie-secret-2; Path=/",
			want: "Set-Cookie: [REDACTED]",
		},
		{
			name: "X-Auth-Token 头",
			in:   "X-Auth-Token: xauth-secret-3",
			want: "X-Auth-Token: [REDACTED]",
		},
		{
			name: "token 键值对",
			in:   `{"token":"kv-secret-4"}`,
			want: `{"token":[REDACTED]}`,
		},
		{
			name: "password 键值对（等号形态）",
			in:   "password=kv-secret-5",
			want: "password=[REDACTED]",
		},
		{
			name: "api_key 键值对",
			in:   "api_key=kv-secret-6, ok=1",
			want: "api_key=[REDACTED], ok=1",
		},
		{
			name: "URL query 固定敏感名",
			in:   "http://example.test/page?token=url-secret-123",
			want: "http://example.test/page?token=[REDACTED]",
		},
		{
			name: "URL userinfo",
			in:   "http://user:pass@example.test/x",
			want: "http://[REDACTED]@example.test/x",
		},
		{
			name: "URL query 与 fragment 的 api_key/access_token",
			in:   "http://example.test/p?api_key=key-secret&ok=1#access_token=frag-secret",
			want: "http://example.test/p?api_key=[REDACTED]&ok=1#access_token=[REDACTED]",
		},
		{
			name: "非敏感内容不受影响",
			in:   "GET http://example.test/a?ok=1 done",
			want: "GET http://example.test/a?ok=1 done",
		},
		{
			name: "空串",
			in:   "",
			want: "",
		},
	}
	for _, tc := range cases {
		if got := Text(tc.in); got != tc.want {
			t.Errorf("%s:\n in=%q\ngot=%q\nwant=%q", tc.name, tc.in, got, tc.want)
		}
	}
}

// AC-3：IsSensitiveKey 覆盖 §6.3 全部字段名与大小写变体。
func TestRedactIsSensitiveKey(t *testing.T) {
	sensitive := []string{
		"Authorization", "AUTHORIZATION", "authorization",
		"Cookie", "COOKIE",
		"Set-Cookie", "set-cookie",
		"X-Auth-Token", "x-AUTH-token",
		"token", "Token", "ACCESS_TOKEN", "access-token", "sessionToken", "Session-Token",
		"secret", "clientSecret", "CLIENT_SECRET", "client_secret",
		"password", "PASSWORD", "UserPassword", "user-password",
		"Api-Token", "id_token", "refreshToken",
	}
	for _, name := range sensitive {
		if !IsSensitiveKey(name) {
			t.Errorf("IsSensitiveKey(%q) = false，应命中", name)
		}
	}
	// 子串匹配是有意的保守脱敏（票据：误伤不构成缺陷），clean 列表只放
	// 确实不含 token/secret/password 子串的名字。
	clean := []string{
		"Content-Type", "Accept", "Referer", "username", "path",
		"king", "tokyo", "passive", "ok", "max-id",
	}
	for _, name := range clean {
		if IsSensitiveKey(name) {
			t.Errorf("IsSensitiveKey(%q) = true，不应命中", name)
		}
	}
}

// AC-3：query 专属的 sign/key 及大小写变体。
func TestRedactIsSensitiveQueryKey(t *testing.T) {
	sensitive := []string{
		"token", "sign", "key", "Sign", "KEY",
		"apiKey", "api_key", "accessKey", "signature", "SESSIONTOKEN",
	}
	for _, name := range sensitive {
		if !IsSensitiveQueryKey(name) {
			t.Errorf("IsSensitiveQueryKey(%q) = false，应命中", name)
		}
	}
	// sign/key 为子串匹配，"designer"/"monkey-house" 属于有意误伤，不作为反例。
	for _, name := range []string{"ok", "page", "hint", "sort"} {
		if IsSensitiveQueryKey(name) {
			t.Errorf("IsSensitiveQueryKey(%q) = true，不应命中", name)
		}
	}
}

// AC-3：Headers 覆盖 §6.3 header 名（含大小写变体），不修改原 map。
func TestRedactHeaders(t *testing.T) {
	in := map[string]string{
		"Authorization": "Bearer hdr-secret-1",
		"cookie":        "sid=hdr-secret-2",
		"SET-COOKIE":    "sid=hdr-secret-3; Path=/",
		"X-Auth-Token":  "hdr-secret-4",
		"Session-Token": "hdr-secret-5",
		"Content-Type":  "application/json",
		"Referer":       "http://h.test/a?token=hdr-secret-6",
	}
	want := map[string]string{
		"Authorization": "[REDACTED]",
		"cookie":        "[REDACTED]",
		"SET-COOKIE":    "[REDACTED]",
		"X-Auth-Token":  "[REDACTED]",
		"Session-Token": "[REDACTED]",
		"Content-Type":  "application/json",
		"Referer":       "http://h.test/a?token=[REDACTED]",
	}
	got := Headers(in)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Headers 结果不符：\n got=%v\nwant=%v", got, want)
	}
	// 原 map 不能被修改。
	if in["Authorization"] != "Bearer hdr-secret-1" {
		t.Fatalf("Headers 修改了传入 map：%v", in)
	}
	if Headers(nil) != nil {
		t.Fatal("Headers(nil) 应返回 nil")
	}
}

// AC-3：JSON body 键覆盖 §6.3 通配清单（大小写不敏感、嵌套、数组），
// 值类型保留，非敏感键不受影响。
func TestRedactJSON(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		wantOut string
	}{
		{
			// json.Encoder 按 map 键序输出（大小写不敏感排序），期望值按输出序写。
			name:    "敏感键值整体替换，数字原样保留",
			in:      `{"code":200,"password":"json-secret-1","ok":true}`,
			wantOut: `{"code":200,"ok":true,"password":"[REDACTED]"}`,
		},
		{
			name:    "大小写与通配变体",
			in:      `{"PASSWORD":"a","accessToken":"b","client-secret":"c","Api-Token":"d"}`,
			wantOut: `{"Api-Token":"[REDACTED]","PASSWORD":"[REDACTED]","accessToken":"[REDACTED]","client-secret":"[REDACTED]"}`,
		},
		{
			name:    "嵌套对象与数组内的敏感键",
			in:      `{"data":{"list":[{"refreshToken":"x"}]},"meta":"keep"}`,
			wantOut: `{"data":{"list":[{"refreshToken":"[REDACTED]"}]},"meta":"keep"}`,
		},
		{
			name:    "敏感键下的对象值整体脱敏（保守）",
			in:      `{"token_info":{"expires_in":5,"access_token":"deep-secret"}}`,
			wantOut: `{"token_info":"[REDACTED]"}`,
		},
		{
			name:    "非敏感字符串值里的 URL 令牌仍被 Text 捕获",
			in:      `{"note":"http://x.test/a?token=val-secret&ok=1"}`,
			wantOut: `{"note":"http://x.test/a?token=[REDACTED]&ok=1"}`,
		},
		{
			name:    "Authorization 键（请求头混入 body 的场景）",
			in:      `{"Authorization":"Basic dXNlcjpwYXNz"}`,
			wantOut: `{"Authorization":"[REDACTED]"}`,
		},
	}
	for _, tc := range cases {
		got := string(JSON([]byte(tc.in)))
		if got != tc.wantOut {
			t.Errorf("%s:\n in=%q\ngot=%q\nwant=%q", tc.name, tc.in, got, tc.wantOut)
			continue
		}
		if strings.Contains(got, "secret") && !strings.Contains(tc.wantOut, "secret") {
			t.Errorf("%s: 输出仍含敏感字样：%q", tc.name, got)
		}
	}

	// 解析失败时退化为 Text 全文脱敏，原文绝不直通。
	got := string(JSON([]byte(`{"broken": token=fallback-secret}`)))
	if want := `{"broken": token=[REDACTED]}`; got != want {
		t.Errorf("非法 JSON 回退结果不符：\ngot=%q\nwant=%q", got, want)
	}
	if len(JSON(nil)) != 0 {
		t.Error("空输入应原样返回")
	}
}

// AC-3：URL 覆盖 query 的 token/sign/key 及 *token* 通配变体，且幂等。
func TestRedactURL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "query 固定敏感名",
			in:   "https://api.test/a?token=u1&sign=u2&key=u3&ok=1",
			want: "https://api.test/a?token=[REDACTED]&sign=[REDACTED]&key=[REDACTED]&ok=1",
		},
		{
			name: "query 通配键（reURLToken 之外）",
			in:   "https://api.test/a?sessionToken=u4&client_secret=u5&ok=2",
			want: "https://api.test/a?sessionToken=[REDACTED]&client_secret=[REDACTED]&ok=2",
		},
		{
			name: "大小写不敏感",
			in:   "http://EXAmple.TEst/a?TOKEN=u6&Sign=u7",
			want: "http://EXAmple.TEst/a?TOKEN=[REDACTED]&Sign=[REDACTED]",
		},
		{
			name: "userinfo 与 query 同时出现",
			in:   "http://user:pass@h.test/x?token=u8",
			want: "http://[REDACTED]@h.test/x?token=[REDACTED]",
		},
		{
			name: "无敏感参数的 URL 原样保留",
			in:   "https://api.test/a?ok=3",
			want: "https://api.test/a?ok=3",
		},
		{
			name: "空串",
			in:   "",
			want: "",
		},
	}
	for _, tc := range cases {
		got := URL(tc.in)
		if got != tc.want {
			t.Errorf("%s:\n in=%q\ngot=%q\nwant=%q", tc.name, tc.in, got, tc.want)
			continue
		}
		// 脱敏必须幂等：重复处理不产生新明文。
		if again := URL(got); again != got {
			t.Errorf("%s: 脱敏不幂等：\nfirst=%q\nagain=%q", tc.name, got, again)
		}
	}
}

// DOMExcerpt 自 page 迁移后的解析器行为（SPEC-027 复审定稿）：
// 密码属性含 > 不漏、textarea 清空、非敏感属性保留、输出仍是合法 HTML。
func TestRedactDOMExcerpt(t *testing.T) {
	raw := `<html><body>` +
		`<input type="password" value="a>b-dom-secret">` +
		`<input name="q" value="dom-secret-2">` +
		`<textarea>ta-secret</textarea>` +
		`<div>Authorization: Bearer dom-secret-3</div>` +
		`</body></html>`
	out := DOMExcerpt(raw, false)
	for _, secret := range []string{"a>b-dom-secret", "dom-secret-2", "ta-secret", "dom-secret-3"} {
		if strings.Contains(out, secret) {
			t.Fatalf("DOM 摘要泄漏 %q：%s", secret, out)
		}
	}
	if !strings.Contains(out, `data-redacted="password"`) {
		t.Fatalf("password 元素未替换为脱敏占位：%s", out)
	}
	if !strings.Contains(out, `name="q"`) {
		t.Fatalf("普通 input 的非敏感属性被误删：%s", out)
	}
	if _, err := html.Parse(strings.NewReader(out)); err != nil {
		t.Fatalf("脱敏后的 DOM 摘要不是合法 HTML：%v", err)
	}

	// fragment=true 不额外包 html/head/body，且 target 片段同样脱敏。
	frag := `<div><input type="password" value="frag-secret"></div>`
	fragOut := DOMExcerpt(frag, true)
	if strings.Contains(fragOut, "frag-secret") {
		t.Fatalf("片段摘要泄漏：%s", fragOut)
	}
	if strings.Contains(fragOut, "<html") || strings.Contains(fragOut, "<body") {
		t.Fatalf("fragment 模式不应包 html/body：%s", fragOut)
	}
	if !strings.Contains(fragOut, `data-redacted="password"`) {
		t.Fatalf("片段 password 未脱敏：%s", fragOut)
	}
	if DOMExcerpt("   ", false) != "" || DOMExcerpt("", true) != "" {
		t.Fatal("空输入应返回空串")
	}
}

// AC-4 / NFR-6：构造含 Authorization/Set-Cookie/token/secret/password
// 与 query 参数的样例事件流，经引擎处理后按关键字 grep 零命中。
func TestRedactNFR6SampleEventStreamZeroHits(t *testing.T) {
	type sampleEvent struct {
		URL      string            `json:"url"`
		Method   string            `json:"method"`
		Headers  map[string]string `json:"headers"`
		PostData string            `json:"postData,omitempty"`
		Audit    string            `json:"audit,omitempty"`
		Auth     string            `json:"auth,omitempty"`
	}
	events := []sampleEvent{
		{
			URL:    "https://api.example.test/v1/login?token=stream-token-9&sign=stream-sign-8&key=stream-key-7&ok=1",
			Method: "POST",
			Headers: map[string]string{
				"Authorization": "Bearer stream-bearer-1",
				"Cookie":        "sid=stream-cookie-2",
				"Set-Cookie":    "sid=stream-cookie-3; Path=/",
				"X-Auth-Token":  "stream-xauth-4",
				"Content-Type":  "application/json",
			},
			PostData: `{"username":"u1","password":"stream-pass-5","accessToken":"stream-jwt-6","nested":{"clientSecret":"stream-cs-10"}}`,
			Audit:    "auth attempt password=stream-pass-5 for u1",
			// Auth 凭据按 §6.3 以字段名形态脱敏；凭据本身仅内存使用（M4 决策 ⑤）。
			Auth: "Authorization: Basic dXNlcjpzdHJlYW0tcGFzcy01",
		},
		{
			URL:     "http://user:stream-userpass@example.test/dl?sessionToken=stream-st-11&size=2",
			Method:  "GET",
			Headers: map[string]string{"Referer": "http://h.test/a?token=stream-ref-12"},
			Audit:   "download ok from http://user:stream-userpass@example.test/dl",
		},
	}
	for i := range events {
		events[i].URL = URL(events[i].URL)
		events[i].Headers = Headers(events[i].Headers)
		if events[i].PostData != "" {
			events[i].PostData = string(JSON([]byte(events[i].PostData)))
		}
		events[i].Audit = Text(events[i].Audit)
		if events[i].Auth != "" {
			events[i].Auth = Text(events[i].Auth)
		}
	}
	out, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	rendered := string(out)

	// NFR-6 grep 关键字：全部植入的敏感值零命中。
	keywords := []string{
		"stream-token-9", "stream-sign-8", "stream-key-7", "stream-bearer-1",
		"stream-cookie-2", "stream-cookie-3", "stream-xauth-4", "stream-pass-5",
		"stream-jwt-6", "stream-cs-10", "stream-userpass", "stream-st-11",
		"stream-ref-12", "dXNlcjpzdHJlYW0tcGFzcy01",
	}
	for _, kw := range keywords {
		if strings.Contains(rendered, kw) {
			t.Fatalf("NFR-6 扫描命中 %q：\n%s", kw, rendered)
		}
	}
	// 认证方案后不残留任何令牌形态。
	schemeToken := regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{6,}`)
	if loc := schemeToken.FindString(rendered); loc != "" {
		t.Fatalf("NFR-6 扫描命中方案令牌 %q：\n%s", loc, rendered)
	}
	// 脱敏痕迹必须存在（避免"零命中"因为输出为空而假通过）。
	for _, marker := range []string{"[REDACTED]", "application/json", "size=2", "u1"} {
		if !strings.Contains(rendered, marker) {
			t.Fatalf("输出缺少非敏感保留标记 %q：\n%s", marker, rendered)
		}
	}
}

// AC-3：-race 下并发调用共享正则安全。
func TestRedactConcurrent(t *testing.T) {
	const n = 16
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Text("Authorization: Bearer race-secret")
			URL("https://h.test/a?token=r1&sessionToken=r2")
			Headers(map[string]string{"X-Auth-Token": "r3"})
			JSON([]byte(`{"password":"r4","ok":1}`))
			DOMExcerpt(`<input type="password" value="r5">`, true)
		}()
	}
	wg.Wait()
}

// AC-1：本包依赖闭包不含 net/http 与仓库内 cdp/chromium/tools 包。
func TestRedactPackageDeps(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list 不可用，跳过依赖断言：%v", err)
	}
	forbidden := []string{
		"net/http",
		"win7harness/internal/browser/cdp",
		"win7harness/internal/browser/chromium",
		"win7harness/internal/tools",
	}
	deps := strings.Fields(string(out))
	depSet := make(map[string]bool, len(deps))
	for _, d := range deps {
		depSet[d] = true
	}
	for _, f := range forbidden {
		if depSet[f] {
			t.Fatalf("依赖闭包含违禁包 %q（AC-1）", f)
		}
	}
}
