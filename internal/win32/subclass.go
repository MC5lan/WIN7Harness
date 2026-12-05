//go:build windows

package win32

// 窗口子类化：接管别人的窗口过程，只拦截我们关心的消息，其余原样转发。
// go-webview2 拥有主窗口的 WndProc，WM_CLOSE 默认直接销毁窗口；想改成「收进托盘」
// 只能子类化，不能改它的源码。

const (
	WM_SYSCOMMAND = 0x0112
	SC_CLOSE      = 0xF060
)

// gwlpWndProc 必须是变量：负常量直接转 uintptr 会在编译期报溢出。
var gwlpWndProc = int32(-4)

var (
	pCallWindowProcW  = dUser32.NewProc("CallWindowProcW")
	pGetWindowLongPtr = longProc("GetWindowLongW", "GetWindowLongPtrW")
	pSetWindowLongPtr = longProc("SetWindowLongW", "SetWindowLongPtrW")
)

// SubclassWindow 用 proc 接管窗口过程，返回原过程指针（转发用）与是否安装成功。
// 32 位系统上 user32 只导出 ...LongW，64 位才有 ...LongPtrW，longProc 负责选对名字。
// SetWindowLongPtr 返回 0 既可能是“原过程就是 0”，也可能是失败，所以装完再读回校验。
func SubclassWindow(h HWND, proc uintptr) (uintptr, bool) {
	if h == 0 || proc == 0 {
		return 0, false
	}
	orig, _, _ := pcall(pGetWindowLongPtr, uintptr(h), uintptr(gwlpWndProc))
	_, _, _ = pcall(pSetWindowLongPtr, uintptr(h), uintptr(gwlpWndProc), proc)
	now, _, _ := pcall(pGetWindowLongPtr, uintptr(h), uintptr(gwlpWndProc))
	if now != proc {
		return 0, false
	}
	return orig, true
}

// CallWindowProc 把消息转发给原窗口过程。
func CallWindowProc(orig uintptr, h HWND, msg uint32, w, l uintptr) uintptr {
	if orig == 0 {
		return DefWindowProc(h, msg, w, l)
	}
	r, _, _ := pcall(pCallWindowProcW, orig, uintptr(h), uintptr(msg), w, l)
	return r
}
