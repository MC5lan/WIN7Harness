package page

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"win7harness/internal/browser/core"
)

// keyChord 是一个按键（可带修饰键）的 CDP 参数。
type keyChord struct {
	Key       string
	Code      string
	VK        int
	Text      string
	Modifiers []core.Modifier
}

// modifierMask 把 core.Modifier 列表转成 CDP 位掩码。
func modifierMask(mods []core.Modifier) int {
	var m int
	for _, one := range mods {
		m |= int(one)
	}
	return m
}

// clickParams 返回按键与连击次数（SPEC-023 AC-1/3/4）。
func clickParams(opt core.ActionOptions) (button string, clicks int) {
	switch opt.Button {
	case core.ButtonRight:
		button = "right"
	case core.ButtonMiddle:
		button = "middle"
	default:
		button = "left"
	}
	if opt.ClickCount >= 2 {
		clicks = 2
	} else {
		clicks = 1
	}
	return button, clicks
}

var modifierNames = map[string]core.Modifier{
	"alt": core.ModAlt, "option": core.ModAlt,
	"control": core.ModControl, "ctrl": core.ModControl,
	"meta": core.ModMeta, "cmd": core.ModMeta, "command": core.ModMeta, "win": core.ModMeta,
	"shift": core.ModShift,
}

// parseKeyChord 解析 "Control+A" / "Shift+Enter" / "F12"。
func parseKeyChord(spec string, extra []core.Modifier) (keyChord, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return keyChord{}, core.NewInvalidSelector("press", spec, "按键不能为空")
	}
	parts := strings.Split(spec, "+")
	mods := append([]core.Modifier(nil), extra...)
	for _, p := range parts[:len(parts)-1] {
		name := strings.ToLower(strings.TrimSpace(p))
		mod, ok := modifierNames[name]
		if !ok {
			return keyChord{}, core.NewInvalidSelector("press", spec, "未知修饰键 "+p)
		}
		mods = append(mods, mod)
	}
	key := strings.TrimSpace(parts[len(parts)-1])
	if key == "" {
		return keyChord{}, core.NewInvalidSelector("press", spec, "缺少主键")
	}
	kc, err := keyStrokeFor(key, mods)
	if err != nil {
		return keyChord{}, err
	}
	// Ctrl/Meta 组合按 Playwright 语义：主键小写且不携带 text，避免额外输入字符。
	if hasMod(mods, core.ModControl) || hasMod(mods, core.ModMeta) {
		kc.Key = strings.ToLower(kc.Key)
		kc.Text = ""
	}
	return kc, nil
}

func hasMod(mods []core.Modifier, want core.Modifier) bool {
	for _, m := range mods {
		if m == want {
			return true
		}
	}
	return false
}

// keyStrokeFor 把单个键名映射成 CDP 参数（补全 F1–F12，复用旧 resolveKey 的约定）。
func keyStrokeFor(key string, mods []core.Modifier) (keyChord, error) {
	kc := keyChord{Key: key, Modifiers: mods}
	low := strings.ToLower(key)
	switch low {
	case "enter", "return":
		kc.Key, kc.Code, kc.VK, kc.Text = "Enter", "Enter", 13, "\r"
	case "tab":
		kc.Key, kc.Code, kc.VK = "Tab", "Tab", 9
	case "escape", "esc":
		kc.Key, kc.Code, kc.VK = "Escape", "Escape", 27
	case "backspace":
		kc.Key, kc.Code, kc.VK = "Backspace", "Backspace", 8
	case "delete", "del":
		kc.Key, kc.Code, kc.VK = "Delete", "Delete", 46
	case "space", " ":
		kc.Key, kc.Code, kc.VK, kc.Text = " ", "Space", 32, " "
	case "arrowdown", "down":
		kc.Key, kc.Code, kc.VK = "ArrowDown", "ArrowDown", 40
	case "arrowup", "up":
		kc.Key, kc.Code, kc.VK = "ArrowUp", "ArrowUp", 38
	case "arrowleft", "left":
		kc.Key, kc.Code, kc.VK = "ArrowLeft", "ArrowLeft", 37
	case "arrowright", "right":
		kc.Key, kc.Code, kc.VK = "ArrowRight", "ArrowRight", 39
	case "home":
		kc.Key, kc.Code, kc.VK = "Home", "Home", 36
	case "end":
		kc.Key, kc.Code, kc.VK = "End", "End", 35
	case "pageup":
		kc.Key, kc.Code, kc.VK = "PageUp", "PageUp", 33
	case "pagedown":
		kc.Key, kc.Code, kc.VK = "PageDown", "PageDown", 34
	case "insert":
		kc.Key, kc.Code, kc.VK = "Insert", "Insert", 45
	case "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
		"n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9":
		up := strings.ToUpper(key)
		kc.Key, kc.Code, kc.VK = key, "Key"+up, int(up[0])
		if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
			kc.Code = "Digit" + key
			kc.VK = int(key[0])
		}
		kc.Text = key
	default:
		if strings.HasPrefix(low, "f") && len(low) <= 3 {
			var n int
			if _, err := fmt.Sscanf(low, "f%d", &n); err == nil && n >= 1 && n <= 12 {
				kc.Key, kc.Code, kc.VK = "F"+fmt.Sprint(n), "F"+fmt.Sprint(n), 111+n
				return kc, nil
			}
		}
		if len([]rune(key)) == 1 {
			kc.Code = key
			kc.Text = key
			return kc, nil
		}
		return keyChord{}, core.NewInvalidSelector("press", key, "不支持按键 "+key)
	}
	return kc, nil
}

// dispatchKeyChord 发送 keyDown/keyUp（text 非空时携带字符）。
func (p *Page) dispatchKeyChord(ctx context.Context, kc keyChord, delay time.Duration) error {
	down := map[string]interface{}{
		"type":                  "keyDown",
		"key":                   kc.Key,
		"code":                  kc.Code,
		"windowsVirtualKeyCode": kc.VK,
		"nativeVirtualKeyCode":  kc.VK,
		"modifiers":             modifierMask(kc.Modifiers),
	}
	if kc.Text != "" {
		down["text"] = kc.Text
		down["unmodifiedText"] = kc.Text
	}
	up := map[string]interface{}{
		"type":                  "keyUp",
		"key":                   kc.Key,
		"code":                  kc.Code,
		"windowsVirtualKeyCode": kc.VK,
		"nativeVirtualKeyCode":  kc.VK,
		"modifiers":             modifierMask(kc.Modifiers),
	}
	if err := p.conn.Call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	if delay > 0 {
		if err := sleepCtx(ctx, delay); err != nil {
			return core.NewCanceled("type", "", err)
		}
	}
	return p.conn.Call(ctx, "Input.dispatchKeyEvent", up, nil)
}

// keyChordForChar 给大写/符号字符补 Shift，保证事件序列接近真实键盘。
func keyChordForChar(r rune) keyChord {
	kc := keyChord{Key: string(r), Code: string(r), Text: string(r)}
	if unicode.IsUpper(r) {
		kc.Modifiers = []core.Modifier{core.ModShift}
		kc.Key = strings.ToLower(string(r))
		kc.Code = "Key" + strings.ToUpper(string(r))
	}
	return kc
}
