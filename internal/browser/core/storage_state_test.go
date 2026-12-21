package core

import (
	"strings"
	"testing"
)

func TestNormalizeOrigin(t *testing.T) {
	good := map[string]string{
		"http://example.test":        "http://example.test",
		"HTTPS://Example.TEST:8443/": "https://example.test:8443",
		" http://127.0.0.1:18080 ":   "http://127.0.0.1:18080",
	}
	for raw, want := range good {
		got, err := NormalizeOrigin(raw)
		if err != nil || got != want {
			t.Fatalf("NormalizeOrigin(%q)=%q,%v，期望 %q", raw, got, err, want)
		}
	}
	bad := []string{"", "example.test", "file:///tmp", "http://a.test/path", "http://a.test?x=1", "http://user@a.test", "http://a.test#f"}
	for _, raw := range bad {
		if _, err := NormalizeOrigin(raw); err == nil {
			t.Fatalf("非法 origin %q 应报错", raw)
		}
	}
}

func TestStorageStateNormalizeParseFormat(t *testing.T) {
	in := &StorageState{
		Cookies: []Cookie{{Name: "sid", Value: "v", Domain: "example.test", SameSite: "lax"}},
		Origins: []OriginStorage{
			{Origin: "http://b.test", LocalStorage: []KeyValue{{Name: "z", Value: "2"}, {Name: "a", Value: "1"}}},
			{Origin: "http://A.test/", LocalStorage: nil},
		},
	}
	norm, err := NormalizeStorageState(in)
	if err != nil {
		t.Fatalf("NormalizeStorageState: %v", err)
	}
	if len(norm.Cookies) != 1 || norm.Cookies[0].Path != "/" || norm.Cookies[0].SameSite != "Lax" {
		t.Fatalf("Cookie 归一异常：%+v", norm.Cookies)
	}
	if len(norm.Origins) != 2 || norm.Origins[0].Origin != "http://a.test" || norm.Origins[1].Origin != "http://b.test" {
		t.Fatalf("origins 排序/规范化异常：%+v", norm.Origins)
	}
	if norm.Origins[0].LocalStorage == nil || len(norm.Origins[1].LocalStorage) != 2 || norm.Origins[1].LocalStorage[0].Name != "a" {
		t.Fatalf("localStorage 归一异常：%+v", norm.Origins)
	}

	// Playwright JSON 往返。
	data, err := FormatStorageState(norm, "")
	if err != nil {
		t.Fatalf("FormatStorageState: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, `"cookies"`) || !strings.Contains(text, `"origins"`) || !strings.Contains(text, `"localStorage"`) || !strings.Contains(text, `"httpOnly"`) {
		t.Fatalf("Playwright JSON 字段异常：%s", text)
	}
	round, err := ParseStorageState(data, StorageStateFormatPlaywright)
	if err != nil {
		t.Fatalf("ParseStorageState: %v", err)
	}
	if len(round.Cookies) != 1 || len(round.Origins) != 2 || round.Origins[1].LocalStorage[1].Value != "2" {
		t.Fatalf("Playwright 往返不一致：%+v", round)
	}

	// Netscape 仅支持 cookies；有 origins 时导出拒绝。
	if _, err := FormatStorageState(norm, StorageStateFormatNetscape); !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("Netscape 带 origins 应拒绝：%v", err)
	}
	cookieOnly, err := FormatStorageState(&StorageState{Cookies: norm.Cookies}, StorageStateFormatNetscape)
	if err != nil {
		t.Fatalf("Netscape 仅 cookies 导出失败：%v", err)
	}
	parsed, err := ParseStorageState(cookieOnly, StorageStateFormatNetscape)
	if err != nil || len(parsed.Cookies) != 1 || parsed.Cookies[0].Name != "sid" || len(parsed.Origins) != 0 {
		t.Fatalf("Netscape 解析异常：%+v err=%v", parsed, err)
	}

	// 非法状态。
	_, err = NormalizeStorageState(nil)
	if !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("nil 应 storage_state_invalid：%v", err)
	}
	dupOrigin := &StorageState{Origins: []OriginStorage{{Origin: "http://a.test"}, {Origin: "http://A.test/"}}}
	if _, err := NormalizeStorageState(dupOrigin); !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("重复 origin 应拒绝：%v", err)
	}
	dupKey := &StorageState{Origins: []OriginStorage{{Origin: "http://a.test", LocalStorage: []KeyValue{{Name: "k"}, {Name: "k"}}}}}
	if _, err := NormalizeStorageState(dupKey); !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("重复 localStorage 键应拒绝：%v", err)
	}
	emptyKey := &StorageState{Origins: []OriginStorage{{Origin: "http://a.test", LocalStorage: []KeyValue{{Name: "", Value: "v"}}}}}
	if _, err := NormalizeStorageState(emptyKey); !IsCode(err, CodeStorageStateInvalid) {
		t.Fatalf("空 localStorage 键应拒绝：%v", err)
	}

	// Parse 非法输入表。
	bad := []struct {
		data   string
		format StorageStateFormat
	}{
		{"", ""},
		{"[]", ""},
		{"null", ""},
		{"{", ""},
		{`{"cookies":[{"name":"","domain":"a.test"}]}`, ""},
		{`{"origins":[{"origin":"file:///x"}]}`, ""},
		{`{"cookies":[]}`, StorageStateFormat("yaml")},
	}
	for i, tc := range bad {
		if _, err := ParseStorageState([]byte(tc.data), tc.format); !IsCode(err, CodeStorageStateInvalid) {
			t.Fatalf("非法输入 #%d 应 storage_state_invalid：%v", i, err)
		}
	}
	if !LocalFileStorageState.Valid() {
		t.Fatal("LocalFileStorageState 应纳入合法本地动作")
	}
}
