//go:build windows

package tools

import (
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32    = syscall.NewLazyDLL("user32.dll")
	kernel32W = syscall.NewLazyDLL("kernel32.dll")

	procGetTopWindow             = user32.NewProc("GetTopWindow")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procSendInput                = user32.NewProc("SendInput")
	procGetCurrentThreadID       = kernel32W.NewProc("GetCurrentThreadId")
)

const (
	gwHwndNext        = 2
	swRestore         = 9
	inputKeyboard     = 1
	keyEventfKeyUp    = 0x0002
	keyEventfUnicode  = 0x0004
	keyEventfExtended = 0x0001
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keybdInput struct {
	Vk    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
}

// winInput 对应 Win32 INPUT：union 用最大的 MOUSEINPUT 占位，
// KEYBDINPUT 通过 unsafe 写进同一块内存，保证 cbSize 在 32/64 位都正确
// （x86 是 28 字节，x64 是 40 字节，直接声明 KEYBDINPUT 会少算 union 的 padding）。
type winInput struct {
	Type uint32
	Mi   mouseInput
}

func newKeyInput(vk, scan uint16, flags uint32) winInput {
	in := winInput{Type: inputKeyboard}
	ki := (*keybdInput)(unsafe.Pointer(&in.Mi))
	ki.Vk = vk
	ki.Scan = scan
	ki.Flags = flags
	return in
}

func sendInputs(ins []winInput) error {
	if len(ins) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(
		uintptr(len(ins)),
		uintptr(unsafe.Pointer(&ins[0])),
		unsafe.Sizeof(ins[0]))
	if int(n) != len(ins) {
		return fmt.Errorf("SendInput 只接受了 %d/%d 个事件：%v", int(n), len(ins), err)
	}
	return nil
}

type guiWindow struct {
	Hwnd    uintptr
	Pid     uint32
	Title   string
	Class   string
	Visible bool
	Rect    string
}

func windowText(h uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(h)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func windowClass(h uintptr) string {
	buf := make([]uint16, 256)
	procGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

// listWindows 按 Z 序枚举顶层窗口（GetTopWindow + GW_HWNDNEXT）。
func listWindows() []guiWindow {
	var out []guiWindow
	h, _, _ := procGetTopWindow.Call(0)
	for h != 0 {
		var w guiWindow
		w.Hwnd = h
		w.Title = windowText(h)
		w.Class = windowClass(h)
		if vis, _, _ := procIsWindowVisible.Call(h); vis != 0 {
			w.Visible = true
		}
		var pid uint32
		procGetWindowThreadProcessID.Call(h, uintptr(unsafe.Pointer(&pid)))
		w.Pid = pid
		var r winRect
		procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
		w.Rect = fmt.Sprintf("%d,%d,%d,%d", r.Left, r.Top, r.Right, r.Bottom)
		out = append(out, w)
		h, _, _ = procGetWindow.Call(h, gwHwndNext)
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func runWindowList(ctx *Context, args map[string]interface{}) (Result, error) {
	filter := strings.ToLower(strings.TrimSpace(Get(args, "filter")))
	processID := GetInt(args, "process_id", 0)
	includeHidden := GetBool(args, "include_hidden", false)
	limit := GetInt(args, "limit", 80)
	if limit <= 0 || limit > 300 {
		limit = 80
	}

	matched, shown := 0, 0
	var b strings.Builder
	for _, w := range listWindows() {
		if !includeHidden && !w.Visible {
			continue
		}
		if processID != 0 && int(w.Pid) != processID {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(w.Title), filter) {
			continue
		}
		matched++
		if shown >= limit {
			continue
		}
		shown++
		fmt.Fprintf(&b, "hwnd=0x%08X pid=%d visible=%d class=%s rect=%s title=%s\n",
			w.Hwnd, w.Pid, boolInt(w.Visible), w.Class, w.Rect, w.Title)
	}
	if matched > shown {
		fmt.Fprintf(&b, "…（共 %d 个匹配，只显示前 %d 个；可加 filter 或调大 limit）\n", matched, shown)
	}
	if matched == 0 {
		return Result{Output: "没有匹配的窗口。", Title: "窗口列表"}, nil
	}
	return Result{Output: b.String(), Title: "窗口列表"}, nil
}

// resolveGuiWindow 把 hwnd / 标题子串解析成窗口句柄；空串用前台窗口。
func resolveGuiWindow(spec string) (uintptr, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		h, _, _ := procGetForegroundWindow.Call()
		if h == 0 {
			return 0, fmt.Errorf("没有前台窗口，也没有指定 window")
		}
		return h, nil
	}
	lower := strings.ToLower(spec)
	if strings.HasPrefix(lower, "0x") || isAllDigits(spec) {
		var v uint64
		var err error
		if strings.HasPrefix(lower, "0x") {
			v, err = strconv.ParseUint(spec[2:], 16, 64)
		} else {
			v, err = strconv.ParseUint(spec, 10, 64)
		}
		if err != nil || v > uint64(^uintptr(0)) {
			return 0, fmt.Errorf("hwnd 不合法：%s", spec)
		}
		h := uintptr(v)
		if ok, _, _ := procIsWindow.Call(h); ok == 0 {
			return 0, fmt.Errorf("窗口句柄不存在：%s", spec)
		}
		return h, nil
	}
	var matches []guiWindow
	for _, w := range listWindows() {
		if strings.Contains(strings.ToLower(w.Title), lower) {
			matches = append(matches, w)
		}
	}
	if len(matches) == 1 {
		return matches[0].Hwnd, nil
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("没有标题包含 %q 的窗口", spec)
	}
	lines := make([]string, 0, len(matches))
	for _, w := range matches {
		lines = append(lines, fmt.Sprintf("  hwnd=0x%08X pid=%d title=%s", w.Hwnd, w.Pid, w.Title))
	}
	return 0, fmt.Errorf("匹配到 %d 个窗口，请用 hwnd 精确指定：\n%s", len(matches), strings.Join(lines, "\n"))
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// focusWindow 切前台并校验结果：失败时调用方必须放弃发送按键。
func focusWindow(h uintptr) error {
	if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
		procShowWindow.Call(h, swRestore)
	}
	fg, _, _ := procGetForegroundWindow.Call()
	var pid uint32
	fgThread, _, _ := procGetWindowThreadProcessID.Call(fg, uintptr(unsafe.Pointer(&pid)))
	myThread, _, _ := procGetCurrentThreadID.Call()
	attached := false
	if fgThread != 0 && fgThread != myThread {
		if ok, _, _ := procAttachThreadInput.Call(fgThread, myThread, 1); ok != 0 {
			attached = true
		}
	}
	procSetForegroundWindow.Call(h)
	if attached {
		procAttachThreadInput.Call(fgThread, myThread, 0)
	}
	time.Sleep(100 * time.Millisecond)
	now, _, _ := procGetForegroundWindow.Call()
	if now != h {
		return fmt.Errorf("前台切换失败：目标 0x%08X，当前前台 0x%08X；已放弃发送按键，避免打进别的窗口。先把目标点到前台，或与目标以相同权限级别运行", h, now)
	}
	return nil
}

func typeText(text string) error {
	units := utf16.Encode([]rune(text))
	ins := make([]winInput, 0, len(units)*2)
	for _, u := range units {
		ins = append(ins, newKeyInput(0, u, keyEventfUnicode))
		ins = append(ins, newKeyInput(0, u, keyEventfUnicode|keyEventfKeyUp))
	}
	return sendInputs(ins)
}

func sendKeyEvents(events []keyEvent) error {
	ins := make([]winInput, 0, len(events))
	for _, e := range events {
		var flags uint32
		if e.up {
			flags |= keyEventfKeyUp
		}
		if e.extended {
			flags |= keyEventfExtended
		}
		ins = append(ins, newKeyInput(e.vk, e.scan, flags))
	}
	return sendInputs(ins)
}

func runSendKeys(ctx *Context, args map[string]interface{}) (Result, error) {
	text := Get(args, "text")
	keys := strings.TrimSpace(Get(args, "keys"))
	if text == "" && keys == "" {
		return Result{}, fmt.Errorf("text 和 keys 至少给一个")
	}
	delay := GetInt(args, "delay_ms", 30)
	if delay < 0 {
		delay = 0
	}
	if delay > 2000 {
		delay = 2000
	}

	h, err := resolveGuiWindow(Get(args, "window"))
	if err != nil {
		return Result{}, err
	}
	if err := focusWindow(h); err != nil {
		return Result{}, err
	}

	var b strings.Builder
	if text != "" {
		if err := typeText(text); err != nil {
			return Result{}, err
		}
		fmt.Fprintf(&b, "typed_chars=%d\n", len([]rune(text)))
	}
	if keys != "" {
		sent := 0
		for _, tok := range strings.Split(keys, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			events, err := parseKeyToken(tok)
			if err != nil {
				return Result{}, err
			}
			if err := sendKeyEvents(events); err != nil {
				return Result{}, err
			}
			sent++
			if delay > 0 {
				time.Sleep(time.Duration(delay) * time.Millisecond)
			}
		}
		fmt.Fprintf(&b, "sent_keys=%d\n", sent)
	}
	fmt.Fprintf(&b, "target=0x%08X\n", h)
	return attachVerificationShot(Result{Output: b.String(), Title: "按键发送"}, args, h), nil
}
