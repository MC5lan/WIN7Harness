//go:build windows

package core

import "syscall"

var procGetUserDefaultUILanguage = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

func systemLanguageIsEnglish() bool {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	if r == 0 {
		return false
	}
	primary := uint16(r) & 0x3ff
	return primary == 0x09 // LANG_ENGLISH
}
