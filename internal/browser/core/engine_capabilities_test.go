package core

import (
	"fmt"
	"strings"
	"testing"
)

func TestCapabilitiesM2(t *testing.T) {
	if !CapabilitiesM2.Has(CapabilityContextIsolation) ||
		!CapabilitiesM2.Has(CapabilityOOPIF) ||
		!CapabilitiesM2.Has(CapabilityClosedShadow) {
		t.Fatalf("CapabilitiesM2 缺少 M2 能力位：%b", CapabilitiesM2)
	}
	var none Capability
	if none.Has(CapabilityContextIsolation) || none.Has(CapabilityOOPIF) {
		t.Fatal("零值不应声明任何能力")
	}
	onlyOOPIF := CapabilityOOPIF
	if !onlyOOPIF.Has(CapabilityOOPIF) || onlyOOPIF.Has(CapabilityContextIsolation) {
		t.Fatal("能力位集被错误合并")
	}
}

func TestUnsupportedChromium109Message(t *testing.T) {
	err := NewUnsupportedChromium109("new_context", "Context 隔离")
	if !IsCode(err, CodeUnsupported) {
		t.Fatalf("错误码=%s，期望 %s", err.Code(), CodeUnsupported)
	}
	if !strings.Contains(err.Error(), "该能力需要 chromium109") {
		t.Fatalf("错误消息缺少 chromium109 说明：%v", err)
	}
	wrapped := fmt.Errorf("外层包装: %w", err)
	if !IsCode(wrapped, CodeUnsupported) {
		t.Fatal("包装后应保留 unsupported_capability 错误码")
	}
}
