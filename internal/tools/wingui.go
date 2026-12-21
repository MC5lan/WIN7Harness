package tools

import (
	"fmt"
	"strings"
)

// Win7 原生 GUI 辅助：window_list 枚举顶层窗口，send_keys 向目标窗口发按键。
// 真正调 Win32 的实现在 wingui_windows.go；这里放工具注册与跨平台可测的按键解析。
func init() {
	register(Tool{
		Name: "window_list",
		Desc: "列出当前桌面的顶层窗口（hwnd、pid、可见性、类名、位置、标题），用于定位安装器、对话框、记事本等原生界面。" +
			"默认只列可见窗口，可按标题子串或进程过滤；拿到 hwnd 后交给 desktop_window（激活/缩放/关闭）、desktop_screenshot（截窗口）、desktop_uia（读控件树）或 send_keys。",
		Schema: `{
  "type":"object",
  "properties":{
    "filter":{"type":"string","description":"标题子串，不区分大小写"},
    "process_id":{"type":"integer","description":"只看某个进程的窗口"},
    "include_hidden":{"type":"boolean","description":"包含不可见窗口，默认 false"},
    "limit":{"type":"integer","description":"最多输出多少行，默认 80，最大 300"}
  }
}`,
		Run: runWindowList,
	})
	register(Tool{
		Name: "send_keys",
		Desc: "向指定窗口发送按键：先把窗口切到前台（失败就报错，绝不把按键打进别的窗口），再发文本或按键。" +
			"text 按字面量发送（支持中文，走 Unicode 输入）；keys 是逗号分隔的按键序列，支持 ctrl/shift/alt/win 修饰，例如 \"enter\"、\"tab, ctrl+a\"。" +
			"鼠标键盘之外可先用 desktop_uia 按控件操作；需要鼠标点击/拖拽/滚轮时用 desktop_mouse，看屏幕用 desktop_screenshot。" +
			"UAC 提权窗口在安全桌面上，普通权限进程无法驱动；需要更底层的控件投递时改用 run_command 里的 PowerShell。",
		Schema: `{
  "type":"object",
  "properties":{
    "window":{"type":"string","description":"目标窗口：hwnd（0x 十六进制或十进制）或标题子串；省略则用当前前台窗口"},
    "text":{"type":"string","description":"要输入的文本（字面量，支持中文）"},
    "keys":{"type":"string","description":"逗号分隔的按键序列，如 \"enter\" 或 \"tab, ctrl+a\"；支持 enter/tab/esc/backspace/delete/space/方向键/home/end/pgup/pgdn/f1-f12/单个字母数字"},
    "delay_ms":{"type":"integer","description":"每个按键序列之间的等待毫秒数，默认 30，最大 2000"},
    "return_screenshot":{"type":"boolean","description":"动作完成后自动附带验证截图（默认 false）"}
  }
}`,
		Run: runSendKeys,
	})
}

// keyEvent 一次按键（按下或抬起）。
type keyEvent struct {
	vk       uint16
	scan     uint16
	up       bool
	extended bool
}

// namedKeys 常用虚拟键。scan 供依赖扫描码的窗口/输入法使用。
var namedKeys = map[string]keyEvent{
	"enter":     {vk: 0x0D, scan: 0x1C},
	"return":    {vk: 0x0D, scan: 0x1C},
	"tab":       {vk: 0x09, scan: 0x0F},
	"esc":       {vk: 0x1B, scan: 0x01},
	"escape":    {vk: 0x1B, scan: 0x01},
	"backspace": {vk: 0x08, scan: 0x0E},
	"back":      {vk: 0x08, scan: 0x0E},
	"space":     {vk: 0x20, scan: 0x39},
	"delete":    {vk: 0x2E, scan: 0x53, extended: true},
	"del":       {vk: 0x2E, scan: 0x53, extended: true},
	"insert":    {vk: 0x2D, scan: 0x52, extended: true},
	"up":        {vk: 0x26, scan: 0x48, extended: true},
	"down":      {vk: 0x28, scan: 0x50, extended: true},
	"left":      {vk: 0x25, scan: 0x4B, extended: true},
	"right":     {vk: 0x27, scan: 0x4D, extended: true},
	"home":      {vk: 0x24, scan: 0x47, extended: true},
	"end":       {vk: 0x23, scan: 0x4F, extended: true},
	"pageup":    {vk: 0x21, scan: 0x49, extended: true},
	"pgup":      {vk: 0x21, scan: 0x49, extended: true},
	"pagedown":  {vk: 0x22, scan: 0x51, extended: true},
	"pgdn":      {vk: 0x22, scan: 0x51, extended: true},
	"f1":        {vk: 0x70, scan: 0x3B},
	"f2":        {vk: 0x71, scan: 0x3C},
	"f3":        {vk: 0x72, scan: 0x3D},
	"f4":        {vk: 0x73, scan: 0x3E},
	"f5":        {vk: 0x74, scan: 0x3F},
	"f6":        {vk: 0x75, scan: 0x40},
	"f7":        {vk: 0x76, scan: 0x41},
	"f8":        {vk: 0x77, scan: 0x42},
	"f9":        {vk: 0x78, scan: 0x43},
	"f10":       {vk: 0x79, scan: 0x44},
	"f11":       {vk: 0x7A, scan: 0x57},
	"f12":       {vk: 0x7B, scan: 0x58},
}

var namedModifiers = map[string]keyEvent{
	"ctrl":    {vk: 0x11, scan: 0x1D},
	"control": {vk: 0x11, scan: 0x1D},
	"shift":   {vk: 0x10, scan: 0x2A},
	"alt":     {vk: 0x12, scan: 0x38},
	"win":     {vk: 0x5B, scan: 0x5B, extended: true},
}

func parseKeyName(name string) (keyEvent, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return keyEvent{}, fmt.Errorf("按键为空")
	}
	if k, ok := namedKeys[name]; ok {
		return k, nil
	}
	if len(name) == 1 {
		c := name[0]
		if c >= 'a' && c <= 'z' {
			return keyEvent{vk: uint16(c - 'a' + 'A')}, nil
		}
		if c >= '0' && c <= '9' {
			return keyEvent{vk: uint16(c)}, nil
		}
	}
	return keyEvent{}, fmt.Errorf("不支持的按键 %q：支持 enter/tab/esc/backspace/delete/space/方向键/home/end/pgup/pgdn/f1-f12 和单个字母数字", name)
}

// parseKeyToken 把 "ctrl+shift+esc" 展开成按下/抬起序列：
// 修饰键按下 → 主键按下/抬起 → 修饰键逆序抬起。
func parseKeyToken(token string) ([]keyEvent, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(token)), "+")
	keyName := parts[len(parts)-1]
	if keyName == "" {
		return nil, fmt.Errorf("按键 %q 不完整", token)
	}
	mods := make([]keyEvent, 0, len(parts)-1)
	for _, m := range parts[:len(parts)-1] {
		mod, ok := namedModifiers[m]
		if !ok {
			return nil, fmt.Errorf("未知修饰键 %q（支持 ctrl/shift/alt/win）", m)
		}
		mods = append(mods, mod)
	}
	key, err := parseKeyName(keyName)
	if err != nil {
		return nil, err
	}
	events := make([]keyEvent, 0, len(mods)*2+2)
	for _, m := range mods {
		events = append(events, m)
	}
	events = append(events, key)
	key.up = true
	events = append(events, key)
	for i := len(mods) - 1; i >= 0; i-- {
		m := mods[i]
		m.up = true
		events = append(events, m)
	}
	return events, nil
}
