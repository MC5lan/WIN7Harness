package core

import (
	"os"
	"strings"
)

// 界面语言偏好。auto 表示跟随系统语言（由前端按 navigator.language 解析）。
const (
	LangAuto = "auto"
	LangZhCN = "zh-CN"
	LangEn   = "en"
)

// NormalizeLanguage 把配置/界面里的语言别名归一为规范值；未知值回退 auto。
func NormalizeLanguage(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "", s == "auto", s == "system":
		return LangAuto
	case s == "zh", s == "cn", s == "chinese" || strings.HasPrefix(s, "zh-") || strings.HasPrefix(s, "zh_"):
		return LangZhCN
	case s == "en", s == "english" || strings.HasPrefix(s, "en-") || strings.HasPrefix(s, "en_"):
		return LangEn
	default:
		return LangAuto
	}
}

// LanguageIsEnglish 解析语言偏好；auto 时按当前系统/进程语言判断。
func LanguageIsEnglish(pref string) bool {
	switch NormalizeLanguage(pref) {
	case LangEn:
		return true
	case LangZhCN:
		return false
	default:
		if v := strings.ToLower(strings.TrimSpace(os.Getenv("WIN7H_LANG"))); v != "" {
			return NormalizeLanguage(v) == LangEn
		}
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if v := strings.ToLower(strings.TrimSpace(os.Getenv(key))); v != "" {
				return strings.HasPrefix(v, "en")
			}
		}
		return systemLanguageIsEnglish()
	}
}
