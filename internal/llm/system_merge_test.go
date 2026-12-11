package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestMergeSystemMessages(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "稳定段", Cache: true},
		{Role: "user", Content: "hi"},
		{Role: "system", Content: "动态段"},
		{Role: "assistant", Content: "ok"},
	}
	got, changed := mergeSystemMessages(msgs)
	if !changed {
		t.Fatal("多条 system 消息应触发合并")
	}
	if len(got) != 3 {
		t.Fatalf("合并后消息数 = %d，期望 3：%+v", len(got), got)
	}
	if got[0].Role != "system" || got[0].Content != "稳定段\n\n动态段" {
		t.Fatalf("合并后的首条 system 不符：%+v", got[0])
	}
	if !got[0].Cache {
		t.Fatal("合并后应保留缓存标记")
	}
	if got[1].Content != "hi" || got[2].Content != "ok" {
		t.Fatalf("非 system 消息顺序被破坏：%+v", got)
	}
	if msgs[0].Content != "稳定段" || len(msgs) != 4 {
		t.Fatalf("不应修改入参：%+v", msgs)
	}
}

func TestMergeSystemMessagesNoChange(t *testing.T) {
	cases := [][]Message{
		nil,
		{{Role: "user", Content: "hi"}},
		{{Role: "system", Content: "a"}, {Role: "user", Content: "b"}},
	}
	for i, msgs := range cases {
		got, changed := mergeSystemMessages(msgs)
		if changed {
			t.Fatalf("第 %d 组不应变化：%+v", i, got)
		}
		if len(got) != len(msgs) {
			t.Fatalf("第 %d 组长度变了：%d -> %d", i, len(msgs), len(got))
		}
	}
}

func TestMergeSystemMessagesMovesLateSystemToFront(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hi"},
		{Role: "system", Content: "迟到的 system"},
	}
	got, changed := mergeSystemMessages(msgs)
	if !changed {
		t.Fatal("system 不在开头时应重排")
	}
	if len(got) != 2 || got[0].Role != "system" || got[0].Content != "迟到的 system" || got[1].Content != "hi" {
		t.Fatalf("重排结果不符：%+v", got)
	}
}

func TestSystemMessageOrderErr(t *testing.T) {
	yes := []string{
		"system message must be at the beginning",
		"System role must be first",
		"only one system message is allowed",
	}
	for _, msg := range yes {
		if !systemMessageOrderErr(&APIError{Status: 400, Message: msg}) {
			t.Fatalf("应识别为 system 顺序错误：%q", msg)
		}
	}
	no := []string{
		"invalid model",
		"system prompt is too long",
		"tool_calls must be followed by tool messages",
	}
	for _, msg := range no {
		if systemMessageOrderErr(&APIError{Status: 400, Message: msg}) {
			t.Fatalf("不应识别为 system 顺序错误：%q", msg)
		}
	}
	if systemMessageOrderErr(fmt.Errorf("system message must be at the beginning")) {
		t.Fatal("普通 error 不是 APIError，不应触发合并重试")
	}
}

// TestChatMergesSystemMessagesAfter400 模拟只接受单条开头 system 消息的端点：
// 第一条请求被 400 拒绝，合并后重发成功；后续请求直接合并，不再撞 400。
func TestChatMergesSystemMessagesAfter400(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		var body struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		bad := 0
		for i, m := range body.Messages {
			if m.Role == "system" {
				bad++
				if i != 0 {
					bad++ // 位置不对也算不合法
				}
			}
		}
		if bad > 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"system message must be at the beginning"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1", "k", "m", 5*time.Second)
	msgs := []Message{
		{Role: "system", Content: "稳定段"},
		{Role: "system", Content: "动态段"},
		{Role: "user", Content: "hi"},
	}
	if _, err := c.Chat(context.Background(), msgs, nil, 0.3, 64, Handlers{}); err != nil {
		t.Fatalf("合并 system 后应成功：%v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 2 {
		t.Fatalf("请求次数 = %d，期望 2（1 次 400 + 1 次合并重发）", n)
	}
	if !c.systemMerged() {
		t.Fatal("成功后应记住该端点需要合并 system 消息")
	}

	// 第二轮应直接发合并后的请求，只打一次。
	if _, err := c.Chat(context.Background(), msgs, nil, 0.3, 64, Handlers{}); err != nil {
		t.Fatalf("第二轮应成功：%v", err)
	}
	if n := atomic.LoadInt32(&hits); n != 3 {
		t.Fatalf("请求次数 = %d，期望 3（第二轮不再先撞 400）", n)
	}
}
