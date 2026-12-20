package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessagePersistenceRoundTripSteerFlags(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "写一篇总结"},
		{Role: "assistant", Content: "这是写到一半", Interrupted: true},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var back Message
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back.Role != m.Role || back.Content != m.Content || back.Interrupted != m.Interrupted || back.Steer != m.Steer {
			t.Fatalf("往返丢失字段：want %+v got %+v (json=%s)", m, back, string(b))
		}
	}
	// 普通消息不应带上这两个可选字段，避免旧会话文件被额外改写。
	b, _ := json.Marshal(Message{Role: "assistant", Content: "普通回答"})
	if strings.Contains(string(b), "interrupted") || strings.Contains(string(b), "is_steer") {
		t.Fatalf("普通消息不该输出插话标记：%s", string(b))
	}
}

func TestWireMessagesStripsFlagsAndInjectsSteerInstruction(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "写到一半的草稿", Interrupted: true},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 3 {
		t.Fatalf("消息数不对：%d", len(out))
	}
	if out[1].Interrupted || out[1].Steer || out[2].Interrupted || out[2].Steer {
		t.Fatalf("wireMessages 没清除本地标记：%+v", out)
	}
	if out[1].Content != "写到一半的草稿" {
		t.Fatalf("截断草稿正文被改动：%q", out[1].Content)
	}
	if !strings.Contains(out[2].Content, SteerInstruction) || !strings.HasSuffix(out[2].Content, "改成三条要点") {
		t.Fatalf("插话消息缺少指令或原文：%q", out[2].Content)
	}
	// 不能修改调用方输入。
	if !in[1].Interrupted || !in[2].Steer || in[2].Content != "改成三条要点" {
		t.Fatalf("wireMessages 修改了输入：%+v", in)
	}
	// 序列化发给模型时不能带本地标记。
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "is_steer") || strings.Contains(string(b), "interrupted") {
		t.Fatalf("发给模型的 JSON 泄漏了本地标记：%s", string(b))
	}
}

func TestWireMessagesMergesConsecutiveUserSteer(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "user", Content: "改成三条要点", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 1 {
		t.Fatalf("相邻 user 插话应合并为一条，got %d: %+v", len(out), out)
	}
	if out[0].Role != "user" || !strings.Contains(out[0].Content, "原问题") ||
		!strings.Contains(out[0].Content, SteerInstruction) || !strings.Contains(out[0].Content, "改成三条要点") {
		t.Fatalf("合并结果不对：%+v", out[0])
	}
	if out[0].Steer {
		t.Fatalf("合并后仍带本地标记：%+v", out[0])
	}
}

// 原消息 + 连续两次无草稿插话：三条 user 必须全部保留且按序拼接，
// 不能因为旧实现固定合并到 out[i-1] 而吞掉后续插话。
func TestWireMessagesMergesThreeConsecutiveUserMessages(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "user", Content: "插话一", Steer: true},
		{Role: "user", Content: "插话二", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 1 {
		t.Fatalf("连续三条 user 应合并为一条，got %d: %+v", len(out), out)
	}
	c := out[0].Content
	i0 := strings.Index(c, "原问题")
	i1 := strings.Index(c, "插话一")
	i2 := strings.Index(c, "插话二")
	if i0 < 0 || i1 < 0 || i2 < 0 {
		t.Fatalf("合并后丢失消息：%q", c)
	}
	if !(i0 < i1 && i1 < i2) {
		t.Fatalf("合并顺序不对：%q", c)
	}
	if n := strings.Count(c, SteerInstruction); n != 1 {
		t.Fatalf("只有最新插话应注入完整指令，实际注入 %d 次：%q", n, c)
	}
	if !strings.Contains(c, SteerHistoryTag+"插话一") {
		t.Fatalf("历史插话缺少极简标签：%q", c)
	}
	if !strings.Contains(c, SteerInstruction+"\n\n插话二") {
		t.Fatalf("最新插话缺少完整指令：%q", c)
	}
	if !in[1].Steer || !in[2].Steer || in[0].Content != "原问题" || in[2].Content != "插话二" {
		t.Fatalf("wireMessages 修改了入参：%+v", in)
	}
}

// 带图片 Parts 的连续 user 合并：图片段全部保留且入参底层数组不被污染。
func TestWireMessagesMergesPartsWithoutMutatingInput(t *testing.T) {
	p1 := make([]Part, 1, 4)
	p1[0] = ImagePart("data:image/png;base64,AAA")
	p2 := make([]Part, 1, 4)
	p2[0] = ImagePart("data:image/png;base64,BBB")
	in := []Message{
		{Role: "user", Content: "看这张图", Parts: p1},
		{Role: "user", Content: "再看这张", Steer: true, Parts: p2},
	}
	out := wireMessages(in)
	if len(out) != 1 {
		t.Fatalf("带图连续 user 应合并为一条，got %d", len(out))
	}
	if len(out[0].Parts) != 2 {
		t.Fatalf("合并后图片段数量不对：%d", len(out[0].Parts))
	}
	if out[0].Parts[0].ImageURL == nil || out[0].Parts[0].ImageURL.URL != "data:image/png;base64,AAA" ||
		out[0].Parts[1].ImageURL == nil || out[0].Parts[1].ImageURL.URL != "data:image/png;base64,BBB" {
		t.Fatalf("合并后图片段内容不对：%+v", out[0].Parts)
	}
	// 入参与其 Parts 底层数组必须保持原样。
	if len(in[0].Parts) != 1 || len(in[1].Parts) != 1 || in[1].Steer != true || in[1].Content != "再看这张" {
		t.Fatalf("wireMessages 修改了入参：%+v", in)
	}
	if p1[:cap(p1)][1].Type != "" || p1[0].ImageURL.URL != "data:image/png;base64,AAA" {
		t.Fatalf("合并污染了入参 Parts 底层数组：%+v", p1[:cap(p1)])
	}
	if p2[:cap(p2)][1].Type != "" {
		t.Fatalf("合并污染了入参 Parts 底层数组：%+v", p2[:cap(p2)])
	}
}

// 已被后续完整回复消费的旧插话只保留极简标签，不重复注入长段指令；
// 最新且尚未消费的插话才带完整 SteerInstruction。
func TestWireMessagesOldSteerDoesNotRepeatLongInstruction(t *testing.T) {
	in := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "草稿一", Interrupted: true},
		{Role: "user", Content: "旧插话", Steer: true},
		{Role: "assistant", Content: "旧插话后的完整回答"},
		{Role: "user", Content: "继续"},
		{Role: "assistant", Content: "草稿二", Interrupted: true},
		{Role: "user", Content: "新插话", Steer: true},
	}
	out := wireMessages(in)
	if len(out) != 7 {
		t.Fatalf("消息数不对：%d", len(out))
	}
	if strings.Contains(out[2].Content, SteerInstruction) {
		t.Fatalf("历史插话不应重复注入长指令：%q", out[2].Content)
	}
	if !strings.Contains(out[2].Content, SteerHistoryTag+"旧插话") {
		t.Fatalf("历史插话应保留极简标签与原话：%q", out[2].Content)
	}
	if !strings.Contains(out[6].Content, SteerInstruction) || !strings.HasSuffix(out[6].Content, "新插话") {
		t.Fatalf("最新插话应注入完整指令：%q", out[6].Content)
	}
	if n := strings.Count(strings.Join([]string{out[2].Content, out[6].Content}, "\n"), SteerInstruction); n != 1 {
		t.Fatalf("整段上下文应只出现一次完整指令，实际 %d", n)
	}

	// 唯一一条插话若已被后续完整回复消费，也不再注入完整指令。
	consumed := []Message{
		{Role: "user", Content: "原问题"},
		{Role: "assistant", Content: "草稿", Interrupted: true},
		{Role: "user", Content: "插话", Steer: true},
		{Role: "assistant", Content: "完整回答"},
		{Role: "user", Content: "下一个问题"},
	}
	out2 := wireMessages(consumed)
	if strings.Contains(out2[2].Content, SteerInstruction) {
		t.Fatalf("已消费的插话不应再注入长指令：%q", out2[2].Content)
	}
	if !strings.Contains(out2[2].Content, SteerHistoryTag+"插话") {
		t.Fatalf("已消费插话应保留极简标签：%q", out2[2].Content)
	}
}
