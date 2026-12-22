package core

import "testing"

func TestNormalizeLanguage(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", LangAuto},
		{"auto", LangAuto},
		{"system", LangAuto},
		{"zh", LangZhCN},
		{"zh-CN", LangZhCN},
		{"ZH-cn", LangZhCN},
		{"zh-Hans", LangZhCN},
		{"cn", LangZhCN},
		{"en", LangEn},
		{"en-US", LangEn},
		{"EN-gb", LangEn},
		{"english", LangEn},
		{"fr", LangAuto},
	}
	for _, c := range cases {
		if got := NormalizeLanguage(c.in); got != c.want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestConfigNormalizeLanguageDefault(t *testing.T) {
	c := DefaultConfig()
	if c.Language != LangAuto {
		t.Fatalf("default language = %q, want auto", c.Language)
	}
	c.Language = "zh-CN"
	c.Normalize()
	if c.Language != LangZhCN {
		t.Fatalf("language after normalize = %q, want zh-CN", c.Language)
	}
	c.Language = "klingon"
	c.Normalize()
	if c.Language != LangAuto {
		t.Fatalf("unknown language should fall back to auto, got %q", c.Language)
	}
}
