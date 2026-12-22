//go:build !windows

package core

func systemLanguageIsEnglish() bool {
	return false
}
