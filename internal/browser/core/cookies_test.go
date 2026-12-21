package core

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func sampleCookies() []Cookie {
	return []Cookie{
		{Name: "sid", Value: "abc123", Domain: "example.test", Path: "/", Expires: 1700000000, HTTPOnly: true, Secure: true, SameSite: "lax"},
		{Name: "theme", Value: "dark", Domain: ".example.test", Path: "/app", Expires: 0, SameSite: "none"},
	}
}

func TestCookieNormalizeValidation(t *testing.T) {
	c, err := (Cookie{Name: "sid", Value: "v", Domain: " example.test ", SameSite: " STRICT "}).Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if c.Domain != "example.test" || c.Path != "/" || c.SameSite != "Strict" {
		t.Fatalf("归一结果异常：%+v", c)
	}
	bad := []Cookie{
		{Name: "", Domain: "a.test"},
		{Name: "bad name", Domain: "a.test"},
		{Name: "a=b", Domain: "a.test"},
		{Name: "sid", Domain: ""},
		{Name: "sid", Domain: "bad domain"},
		{Name: "sid", Domain: "a.test", Path: "noslash"},
		{Name: "sid", Domain: "a.test", SameSite: "maybe"},
		{Name: "sid", Value: "line1\nline2", Domain: "a.test"},
	}
	for i, c := range bad {
		if _, err := c.Normalize(); err == nil {
			t.Fatalf("非法 Cookie #%d 应报错：%+v", i, c)
		}
	}
	if _, err := NormalizeSameSite("no_restriction"); err != nil {
		t.Fatalf("no_restriction 归一失败：%v", err)
	}
	if got, _ := NormalizeSameSite(""); got != "" {
		t.Fatalf("空 SameSite 应保持空，实际 %q", got)
	}
}

func TestCookieFormatsRoundTrip(t *testing.T) {
	input := sampleCookies()
	formats := []CookieFormat{CookieFormatJSON, CookieFormatNetscape, CookieFormatStorageState}
	for _, format := range formats {
		data, err := FormatCookies(input, format)
		if err != nil {
			t.Fatalf("%s FormatCookies: %v", format, err)
		}
		got, err := ParseCookies(data, format)
		if err != nil {
			t.Fatalf("%s ParseCookies: %v\n%s", format, err, data)
		}
		if len(got) != len(input) {
			t.Fatalf("%s 往返条数=%d，期望 %d", format, len(got), len(input))
		}
		for i := range input {
			want, _ := input[i].Normalize()
			if format == CookieFormatNetscape {
				// Netscape 第 4 列仅 domain flag，不保存 SameSite；往返后为空。
				want.SameSite = ""
			}
			if got[i] != want {
				t.Fatalf("%s 第 %d 条往返不一致：got=%+v want=%+v", format, i, got[i], want)
			}
		}
	}
	// JSON 是数组，storage-state 是 {cookies,origins}。
	jsonData, _ := FormatCookies(input, CookieFormatJSON)
	if !bytes.HasPrefix(bytes.TrimSpace(jsonData), []byte("[")) {
		t.Fatalf("JSON 应输出数组：%s", jsonData)
	}
	ssData, _ := FormatCookies(input, CookieFormatStorageState)
	var ss StorageState
	if err := json.Unmarshal(ssData, &ss); err != nil || len(ss.Cookies) != 2 || ss.Origins == nil {
		t.Fatalf("storage-state 输出异常：%v %s", err, ssData)
	}
	// Netscape 行格式：HttpOnly 前缀、domain flag、secure 标记、7 列。
	nsData, _ := FormatCookies(input, CookieFormatNetscape)
	ns := string(nsData)
	if !strings.HasPrefix(ns, "# Netscape HTTP Cookie File\n") {
		t.Fatalf("Netscape 缺少文件头：%s", ns)
	}
	if !strings.Contains(ns, "#HttpOnly_example.test\tFALSE\t/\tTRUE\t1700000000\tsid\tabc123\n") {
		t.Fatalf("Netscape HttpOnly 行异常：%s", ns)
	}
	if !strings.Contains(ns, ".example.test\tTRUE\t/app\tFALSE\t0\ttheme\tdark\n") {
		t.Fatalf("Netscape domain flag 行异常：%s", ns)
	}
	// 别名与大小写。
	for _, alias := range []CookieFormat{"PLAYWRIGHT", "storage_state", "storage"} {
		if _, err := ParseCookies(ssData, alias); err != nil {
			t.Fatalf("别名 %q 应可解析：%v", alias, err)
		}
	}
	// 空列表可往返。
	for _, format := range formats {
		empty, err := FormatCookies(nil, format)
		if err != nil {
			t.Fatalf("空列表 %s 格式化失败：%v", format, err)
		}
		got, err := ParseCookies(empty, format)
		if err != nil || len(got) != 0 {
			t.Fatalf("空列表 %s 往返异常：got=%v err=%v data=%q", format, got, err, empty)
		}
	}
}

func TestCookieParseErrors(t *testing.T) {
	cases := []struct {
		name   string
		data   string
		format CookieFormat
	}{
		{"空数据", "  \n ", CookieFormatJSON},
		{"坏 JSON", "[{", CookieFormatJSON},
		{"null JSON", "null", CookieFormatJSON},
		{"JSON 缺 name", `[{"value":"v","domain":"a.test"}]`, CookieFormatJSON},
		{"JSON 缺 domain", `[{"name":"n","value":"v"}]`, CookieFormatJSON},
		{"JSON 坏 SameSite", `[{"name":"n","domain":"a.test","sameSite":"wat"}]`, CookieFormatJSON},
		{"未知格式", `[]`, CookieFormat("yaml")},
		{"storage-state 缺 cookies", `{"origins":[]}`, CookieFormatStorageState},
		{"storage-state 坏 JSON", `{`, CookieFormatStorageState},
		{"Netscape 字段不足", "a.test\tFALSE\t/\tFALSE\t0\tname\n", CookieFormatNetscape},
		{"Netscape 坏 domain flag", "a.test\tYES\t/\tFALSE\t0\tname\tvalue\n", CookieFormatNetscape},
		{"Netscape 坏 secure", "a.test\tFALSE\t/\tYES\t0\tname\tvalue\n", CookieFormatNetscape},
		{"Netscape 坏 expires", "a.test\tFALSE\t/\tFALSE\tabc\tname\tvalue\n", CookieFormatNetscape},
		{"Netscape 空 name", "a.test\tFALSE\t/\tFALSE\t0\t\tvalue\n", CookieFormatNetscape},
		{"Netscape 空 domain", "\tFALSE\t/\tFALSE\t0\tname\tvalue\n", CookieFormatNetscape},
	}
	for _, tc := range cases {
		if _, err := ParseCookies([]byte(tc.data), tc.format); !IsCode(err, CodeStorageStateInvalid) {
			t.Fatalf("%s 应返回 storage_state_invalid，实际 %v", tc.name, err)
		}
	}
	// Netscape 注释/空行可跳过，\r\n 可解析。
	data := "# comment\r\n\r\nexample.test\tFALSE\t/\tFALSE\t0\tsid\tvalue\r\n"
	got, err := ParseCookies([]byte(data), CookieFormatNetscape)
	if err != nil || len(got) != 1 || got[0].Name != "sid" {
		t.Fatalf("Netscape 注释/CRLF 解析异常：%+v err=%v", got, err)
	}
	// Format 侧控制字符也拒绝。
	if _, err := FormatCookies([]Cookie{{Name: "n", Value: "a\tb", Domain: "a.test"}}, CookieFormatNetscape); !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("Netscape 含 tab 应拒绝：%v", err)
	}
	// CookieStore 接口契约可被编译期检查（具体实现由 page 包断言）。
	var _ CookieStore = (CookieStore)(nil)
}
