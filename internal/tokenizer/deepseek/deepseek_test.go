package tokenizer

import "testing"

func TestBundledTokenizer(t *testing.T) {
	tk, err := New()
	if err != nil {
		t.Fatalf("加载内置 tokenizer.json 失败：%v", err)
	}
	if got := tk.VocabSize(); got != 129280 {
		t.Fatalf("词表大小 = %d，期望 129280", got)
	}
	cases := map[string]int{
		"你好世界":        2,
		"hello world": 2,
	}
	for s, want := range cases {
		if got := Count(s); got != want {
			t.Fatalf("Count(%q) = %d，期望 %d", s, got, want)
		}
	}
	if Count("") != 0 {
		t.Fatal("空串应为 0 token")
	}
}
