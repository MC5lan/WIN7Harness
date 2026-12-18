package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPageSessionDeliver(t *testing.T) {
	ps := &pageSession{pending: map[int64]chan innerMessage{}}
	ch := make(chan innerMessage, 1)
	ps.pending[7] = ch
	ps.deliver([]byte(`{"id":7,"result":{"executionContextId":3}}`))
	im := <-ch
	if im.ID != 7 || string(im.Result) != `{"executionContextId":3}` {
		t.Fatalf("投递结果错误: %+v", im)
	}

	// 子会话事件（无 id）不应消费 pending；注册观察者后应原样转交。
	var got []string
	ps.setEventHandler(func(method string, params json.RawMessage) {
		got = append(got, method+" "+string(params))
	})
	ps.deliver([]byte(`{"method":"Page.loadEventFired","params":{}}`))
	ps.deliver([]byte(`{"method":"Fetch.requestPaused","params":{"requestId":"r1"}}`))
	if len(got) != 2 || got[0] != "Page.loadEventFired {}" || got[1] != `Fetch.requestPaused {"requestId":"r1"}` {
		t.Fatalf("事件转交错误: %+v", got)
	}

	ch2 := make(chan innerMessage, 1)
	ps.pending[8] = ch2
	ps.deliver([]byte(`{"id":8,"error":{"code":-32000,"message":"nope"}}`))
	im2 := <-ch2
	if im2.Error == nil || im2.Error.Code != -32000 || im2.Error.Error() == "" {
		t.Fatalf("错误消息投递错误: %+v", im2)
	}
}

func TestDomainStatus(t *testing.T) {
	cases := []struct {
		name    string
		methods []Method
		want    string
	}{
		{"空域", nil, statusUnsupported},
		{"仅声明", []Method{{Supported: statusDeclared}}, statusDeclared},
		{"全部成功", []Method{{Supported: statusSupported}, {Supported: statusSupported}}, statusSupported},
		{"部分失败", []Method{{Supported: statusSupported}, {Supported: statusDeclaredOnly}}, statusPartial},
		{"未探测目标", []Method{{Supported: statusNotProbed}}, statusDeclared},
	}
	for _, c := range cases {
		if got := domainStatus(c.methods); got != c.want {
			t.Fatalf("%s: domainStatus = %q，期望 %q", c.name, got, c.want)
		}
	}
}

func TestCollectIframes(t *testing.T) {
	events := []AttachedTarget{
		{SessionID: "s1", Type: "iframe", URL: "http://a"},
		{SessionID: "s1", Type: "iframe", URL: "http://a"},
		{SessionID: "p1", Type: "page", URL: "http://page"},
		{SessionID: "s2", Type: "iframe", URL: "http://b"},
	}
	got := collectIframes(events)
	if len(got) != 2 || got[0].SessionID != "s1" || got[1].SessionID != "s2" {
		t.Fatalf("iframe 去重错误: %+v", got)
	}
}

func TestAllURLsFilled(t *testing.T) {
	if allURLsFilled(nil) {
		t.Fatal("空列表应为 false")
	}
	if allURLsFilled([]targetInfo{{TargetID: "a", URL: ""}}) {
		t.Fatal("URL 为空应为 false")
	}
	if !allURLsFilled([]targetInfo{{TargetID: "a", URL: "http://x"}}) {
		t.Fatal("URL 已补齐应为 true")
	}
}

func TestDescribeDiscovered(t *testing.T) {
	h := &sessionHub{discovered: []DiscoveredTarget{
		{TargetID: "p", Type: "page", URL: "http://page"},
		{TargetID: "f", Type: "iframe", URL: "http://[::1]:18081/oopif-child.html"},
	}}
	p := &prober{hub: h}
	detail := p.describeDiscovered(0)
	for _, want := range []string{"page×1", "iframe×1", "oopif-child.html"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("describeDiscovered 缺少 %q: %s", want, detail)
		}
	}
	if got := p.describeDiscovered(2); !strings.Contains(got, "无 targetCreated") {
		t.Fatalf("空游标应提示无事件: %s", got)
	}
}

func TestIframesFrom(t *testing.T) {
	h := &sessionHub{discovered: []DiscoveredTarget{
		{TargetID: "p", Type: "page"},
		{TargetID: "f1", Type: "iframe", URL: "http://a"},
		{TargetID: "f1", Type: "iframe", URL: "http://a"},
		{TargetID: "f2", Type: "iframe", URL: "http://b"},
	}}
	p := &prober{hub: h}
	got := p.iframesFrom(0)
	if len(got) != 2 {
		t.Fatalf("iframe 去重错误: %+v", got)
	}
	if len(p.iframesFrom(4)) != 0 {
		t.Fatal("从游标 4 之后不应再有 iframe")
	}
}

func TestMDEscape(t *testing.T) {
	if got := mdEscape("a|b\nc", 0); got != `a\|b c` {
		t.Fatalf("mdEscape = %q", got)
	}
	if got := mdEscape("", 0); got != "—" {
		t.Fatalf("空串应输出占位符，得到 %q", got)
	}
	if got := mdEscape(strings.Repeat("字", 10), 4); !strings.HasSuffix(got, "…") {
		t.Fatalf("超长应截断: %q", got)
	}
}
