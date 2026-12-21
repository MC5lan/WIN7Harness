package core

import (
	"encoding/json"
	"errors"
	"testing"
)

// SPEC-058 AC-1：M5 能力位独立于 M2–M4。
func TestM5CapabilitiesDistinct(t *testing.T) {
	if !CapabilitiesM5.Has(CapabilityStorage) || !CapabilitiesM5.Has(CapabilityEmulation) {
		t.Fatalf("CapabilitiesM5 缺少存储或仿真位：%b", CapabilitiesM5)
	}
	if CapabilitiesM4.Has(CapabilityStorage) || CapabilitiesM3.Has(CapabilityEmulation) {
		t.Fatal("M5 能力位不得混入 M3/M4 能力集")
	}
	if CapabilitiesM5.Has(CapabilityHAR) || CapabilitiesM5.Has(CapabilityContextIsolation) {
		t.Fatal("CapabilitiesM5 不应包含 M4/M2 能力位")
	}
	if CapabilityStorage == CapabilityEmulation {
		t.Fatal("CapabilityStorage 与 CapabilityEmulation 必须是不同位")
	}
}

// SPEC-058 AC-3：五个稳定错误码与构造器。
func TestM5ErrorCodes(t *testing.T) {
	cause := errors.New("cdp boom")
	cases := []struct {
		name string
		err  *PwError
		code Code
	}{
		{"storage_failed", NewStorageFailed("get_cookies", "读取 Cookie 失败", cause), CodeStorageFailed},
		{"storage_state_invalid", NewStorageStateInvalid("parse_storage_state", "字段缺失"), CodeStorageStateInvalid},
		{"invalid_emulation", NewInvalidEmulation("set_viewport", "宽度必须为正"), CodeInvalidEmulation},
		{"emulation_failed", NewEmulationFailed("set_timezone", "应用失败", cause), CodeEmulationFailed},
		{"permission_failed", NewPermissionFailed("grant_permissions", "未知权限", nil), CodePermissionFailed},
	}
	wantCodes := map[string]string{
		"storage_failed":        "storage_failed",
		"storage_state_invalid": "storage_state_invalid",
		"invalid_emulation":     "invalid_emulation",
		"emulation_failed":      "emulation_failed",
		"permission_failed":     "permission_failed",
	}
	for _, tc := range cases {
		if tc.err.Code() != tc.code {
			t.Fatalf("%s 构造器 Code()=%q，期望 %q", tc.name, tc.err.Code(), tc.code)
		}
		if string(tc.err.Code()) != wantCodes[tc.name] {
			t.Fatalf("%s 稳定码=%q，期望 %q", tc.name, tc.err.Code(), wantCodes[tc.name])
		}
		if !IsCode(tc.err, tc.code) {
			t.Fatalf("%s IsCode 未命中", tc.name)
		}
		if tc.err.Hint == "" || tc.err.Op == "" {
			t.Fatalf("%s 缺少 Op/Hint：%+v", tc.name, tc.err)
		}
		if tc.err.Error() == "" {
			t.Fatalf("%s Error() 为空", tc.name)
		}
	}
	if !errors.Is(NewStorageFailed("op", "r", cause), cause) {
		t.Fatal("NewStorageFailed 应保留 cause 链")
	}
}

// SPEC-058 AC-2：storageState 相关的结构体使用 Playwright 风格 JSON tags。
func TestM5ContextTypesJSONTags(t *testing.T) {
	state := &StorageState{
		Cookies: []Cookie{{Name: "sid", Value: "v", Domain: "example.test", Path: "/", Expires: 123, HTTPOnly: true, Secure: true, SameSite: "Lax"}},
		Origins: []OriginStorage{{Origin: "http://example.test", LocalStorage: []KeyValue{{Name: "k", Value: "v"}}}},
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	cookies, _ := doc["cookies"].([]interface{})
	if len(cookies) != 1 {
		t.Fatalf("cookies 字段异常：%s", raw)
	}
	cookie, _ := cookies[0].(map[string]interface{})
	for _, key := range []string{"name", "value", "domain", "path", "expires", "httpOnly", "secure", "sameSite"} {
		if _, ok := cookie[key]; !ok {
			t.Fatalf("Cookie JSON 缺少 %q：%s", key, raw)
		}
	}
	var round StorageState
	if err := json.Unmarshal(raw, &round); err != nil {
		t.Fatalf("roundtrip: %v", err)
	}
	if len(round.Cookies) != 1 || round.Cookies[0].Name != "sid" || !round.Cookies[0].HTTPOnly ||
		len(round.Origins) != 1 || round.Origins[0].LocalStorage[0].Name != "k" {
		t.Fatalf("StorageState 往返不一致：%+v", round)
	}
	view := Viewport{Width: 400, Height: 300, DeviceScaleFactor: 2, Mobile: true, HasTouch: true}
	if raw, _ := json.Marshal(view); string(raw) != `{"width":400,"height":300,"deviceScaleFactor":2,"mobile":true,"hasTouch":true}` {
		t.Fatalf("Viewport JSON tags 异常：%s", raw)
	}
	geo := Geolocation{Latitude: 31.2, Longitude: 121.4, Accuracy: 10}
	if raw, _ := json.Marshal(geo); string(raw) != `{"latitude":31.2,"longitude":121.4,"accuracy":10}` {
		t.Fatalf("Geolocation JSON tags 异常：%s", raw)
	}
}
