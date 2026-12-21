package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/core/fake"
)

func TestM7ErrorCodes(t *testing.T) {
	cause := errors.New("boom")
	cases := []struct {
		name string
		err  *core.PwError
		code core.Code
		lit  string
	}{
		{"invalid_scenario", core.NewInvalidScenario("runner.parse", "bad yaml"), core.CodeInvalidScenario, "invalid_scenario"},
		{"scenario_failed", core.NewScenarioFailed("runner.run", "failed", cause), core.CodeScenarioFailed, "scenario_failed"},
		{"expectation_failed", core.NewExpectationFailed("expect.text", "expected", cause), core.CodeExpectationFailed, "expectation_failed"},
		{"runner_failed", core.NewRunnerFailed("runner.run", "internal", cause), core.CodeRunnerFailed, "runner_failed"},
	}
	for _, tc := range cases {
		if tc.err.Code() != tc.code || string(tc.err.Code()) != tc.lit {
			t.Fatalf("%s Code=%q 期望 %q", tc.name, tc.err.Code(), tc.lit)
		}
		if !core.IsCode(tc.err, tc.code) {
			t.Fatalf("%s IsCode 未命中", tc.name)
		}
		if tc.err.Error() == "" || tc.err.Hint == "" || tc.err.Op == "" {
			t.Fatalf("%s 缺少 Op/Hint/Error：%+v", tc.name, tc.err)
		}
	}
	if !errors.Is(core.NewScenarioFailed("op", "r", cause), cause) {
		t.Fatal("NewScenarioFailed 应保留 cause 链")
	}
	if !errors.Is(core.NewExpectationFailed("op", "r", cause), cause) {
		t.Fatal("NewExpectationFailed 应保留 cause 链")
	}
	if !errors.Is(core.NewRunnerFailed("op", "r", cause), cause) {
		t.Fatal("NewRunnerFailed 应保留 cause 链")
	}
}

func TestM7ValueReaderOnFakeLocator(t *testing.T) {
	eng := fake.New(core.EngineOptions{Capabilities: core.CapabilitiesM2 | core.CapabilitiesM5 | core.CapabilitiesM6})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cRaw, err := eng.NewContext(ctx, core.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	p, err := cRaw.NewPage(ctx, core.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	fp := p.(*fake.Page)
	fp.AddElement(fake.Element{Selector: "#name", Tag: "input", Value: "初始", Visible: true, Enabled: true, Editable: true})

	vr, ok := p.Locator("#name").(core.ValueReader)
	if !ok {
		t.Fatal("fake Locator 未实现 ValueReader")
	}
	if got, err := vr.Value(ctx); err != nil || got != "初始" {
		t.Fatalf("Value=%q err=%v，期望 初始", got, err)
	}
	if err := p.Locator("#name").Fill(ctx, "新值", core.ActionOptions{}); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if got, err := vr.Value(ctx); err != nil || got != "新值" {
		t.Fatalf("Fill 后 Value=%q err=%v，期望 新值", got, err)
	}
	// 不存在元素：短超时应返回 timeout。
	short := core.ActionOptions{Timeout: 40 * time.Millisecond}
	if err := p.Locator("#missing").Click(ctx, short); !core.IsCode(err, core.CodeTimeout) {
		t.Fatalf("missing 期望 timeout，实际 %v", err)
	}
}

func TestM7ValueReaderValueMethodsCompile(t *testing.T) {
	// 编译期确认核心接口形状保持稳定。
	var _ core.ValueReader = (interface {
		Value(context.Context) (string, error)
	})(nil)
	var _ core.ElementFinder = (interface {
		FindAll(context.Context, string, int) ([]core.ElementMatch, error)
	})(nil)
}
