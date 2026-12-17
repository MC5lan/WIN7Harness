package core

import "testing"

func TestScreenshotCapabilitiesFailClosed(t *testing.T) {
	if !CapabilitiesM3.Has(CapabilityScreenshot) {
		t.Fatal("CapabilitiesM3 应包含截图增强能力")
	}
	var none Capability
	if none.Has(CapabilityScreenshot) {
		t.Fatal("零值引擎不应声明截图增强能力")
	}
	if CapabilitiesM2.Has(CapabilityScreenshot) {
		t.Fatal("M2 能力集不应声明 M3 截图增强")
	}
	if (CapabilitiesM2 | CapabilityPDF).Has(CapabilityScreenshot) {
		t.Fatal("仅 PDF 能力不应被误判为支持截图增强")
	}
}

func TestScreenshotErrorsStructured(t *testing.T) {
	invalid := NewInvalidScreenshot("screenshot", "bad scale")
	if invalid.Code() != CodeInvalidScreenshot || !IsCode(invalid, CodeInvalidScreenshot) {
		t.Fatalf("invalid_screenshot 错误码不符：%v", invalid)
	}
	failed := NewScreenshotFailed("screenshot", "capture failed", nil)
	if failed.Code() != CodeScreenshotFailed || !IsCode(failed, CodeScreenshotFailed) {
		t.Fatalf("screenshot_failed 错误码不符：%v", failed)
	}
}
