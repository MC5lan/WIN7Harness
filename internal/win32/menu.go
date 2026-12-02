//go:build windows

package win32

import (
	"syscall"
	"unsafe"
)

// Menu flags used by the tray context menu. Keeping these in one place makes
// the Win32 ABI details explicit and testable on 386/amd64.
const (
	MF_STRING    = 0x00000000
	MF_SEPARATOR = 0x00000800
	MF_GRAYED    = 0x00000001
	MF_DISABLED  = 0x00000002
	MF_POPUP     = 0x00000010

	TPM_RIGHTBUTTON = 0x0002
	TPM_RETURNCMD   = 0x0100
)

// CreatePopupMenu creates an empty popup menu. A zero handle means failure.
func CreatePopupMenu() HMENU {
	r, _, _ := pcall(pCreatePopupMenu)
	return HMENU(r)
}

// AppendMenu appends a normal item. id is returned by TrackPopupMenu.
func AppendMenu(h HMENU, flags uint, id uintptr, text string) bool {
	var p *uint16
	if text != "" {
		p, _ = syscall.UTF16PtrFromString(text)
	}
	r, _, _ := pcall(pAppendMenuW, uintptr(h), uintptr(flags), id, uintptr(unsafe.Pointer(p)))
	return r != 0
}

// AppendSubMenu appends a popup submenu. The parent owns the submenu handle;
// callers must not destroy it separately.
func AppendSubMenu(h, sub HMENU, text string) bool {
	p, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := pcall(pAppendMenuW, uintptr(h), uintptr(MF_POPUP), uintptr(sub), uintptr(unsafe.Pointer(p)))
	return r != 0
}

// TrackPopupMenu displays the menu at screen coordinates. With TPM_RETURNCMD
// the selected command id is returned directly.
func TrackPopupMenu(h HMENU, flags uint, x, y int32, owner HWND) int {
	r, _, _ := pcall(pTrackPopupMenu, uintptr(h), uintptr(flags), uintptr(x), uintptr(y), 0, uintptr(owner), 0)
	return int(r)
}

func DestroyMenu(h HMENU) {
	if h != 0 {
		_, _, _ = pcall(pDestroyMenu, uintptr(h))
	}
}

// GetCursorPos returns the current cursor position in screen coordinates.
func GetCursorPos() (POINT, bool) {
	var pt POINT
	r, _, _ := pcall(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	return pt, r != 0
}
