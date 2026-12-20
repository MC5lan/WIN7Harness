package page

import "testing"

func TestCompileRoutePattern(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		url     string
		match   bool
	}{
		// ** 跨 /：匹配任意字符（含斜杠与查询串）。
		{"globstar 跨多段含查询串", "/api/**", "https://t.test/api/a/b?x=1", false},
		{"globstar 跨多段路径", "/api/**", "/api/a/b?x=1", true},
		{"globstar 结尾零段", "/api/**", "/api/", true},
		{"globstar 不前缀粘连", "/api/**", "/api2/x", false},
		{"globstar 不匹配去掉斜杠", "/api/**", "/api", false},
		{"globstar 结尾任意深度", "**/app.js", "https://cdn.test/a/b/app.js", true},
		{"globstar 结尾深度 0", "**/app.js", "app.js", true},
		{"globstar 结尾不放宽后缀", "**/app.js", "app.jsx", false},
		{"globstar 中缀零段", "/api/**/data", "/api/data", true},
		{"globstar 中缀多段", "/api/**/data", "/api/x/y/data", true},
		{"globstar 中缀不误配后缀", "/api/**/data", "/api/x/y/data2", false},
		// * 段内通配：不跨 /。
		{"单星段内", "/api/*/data", "/api/x/data", true},
		{"单星不跨段", "/api/*/data", "/api/x/y/data", false},
		{"单星匹配查询串", "/items/*", "/items/5?a=b", true},
		{"单星不匹配查询串外字符", "/items/5", "/items/5?a=b", false},
		// 字面与转义：. 与 ? 必须字面匹配。
		{"点号字面", "https://*.example.com/v", "https://a.example.com/v", true},
		{"点号不误当通配", "https://*.example.com/v", "https://a-example.com/v", false},
		{"问号字面", "https://*.example.com/v?", "https://a.example.com/v?", true},
		{"问号不误当通配", "https://*.example.com/v?", "https://a.example.com/vx", false},
		{"大小写敏感", "/API/*", "/api/x", false},
		{"全星匹配一切", "**", "https://t.test/a/b?x=1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			match, err := compileRoutePattern(tc.pattern)
			if err != nil {
				t.Fatalf("编译 pattern %q 失败：%v", tc.pattern, err)
			}
			if got := match(tc.url); got != tc.match {
				t.Fatalf("pattern %q 对 %q 期望 %v，实际 %v", tc.pattern, tc.url, tc.match, got)
			}
		})
	}
}

func TestCompileRoutePatternInvalid(t *testing.T) {
	for _, pattern := range []string{"", "   ", "\t\n "} {
		if _, err := compileRoutePattern(pattern); err == nil {
			t.Fatalf("非法 pattern %q 应返回错误", pattern)
		}
	}
	match, err := compileRoutePattern("/api/**")
	if err != nil {
		t.Fatalf("合法 pattern 不应报错：%v", err)
	}
	if match == nil {
		t.Fatal("合法 pattern 应返回非 nil 匹配函数")
	}
}
