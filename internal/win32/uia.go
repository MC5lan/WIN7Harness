//go:build windows

package win32

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// UI Automation（UIA）客户端：只读控件树、读取属性/值，并按控件触发常用模式。
// 走 uiautomationcore.dll 的 COM 接口（CLSID_CUIAutomation，Win7 SP1 自带），
// 不依赖第三方库；所有接口槽位按 Windows SDK UIAutomationClient.h 的 vtable 顺序调用。

// GUID：CLSID_CUIAutomation 与用到的接口 IID。
var (
	clsidCUIAutomation = guid{Data1: 0xFF48DBA4, Data2: 0x60EF, Data3: 0x4201, Data4: [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iidIUIAutomation   = guid{Data1: 0x30CBE57D, Data2: 0xD9D0, Data3: 0x452A, Data4: [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}

	iidUIAInvokePattern         = guid{Data1: 0xFB377FBE, Data2: 0x8EA6, Data3: 0x46D5, Data4: [8]byte{0x9C, 0x73, 0x64, 0x99, 0x64, 0x2D, 0x30, 0x59}}
	iidUIAValuePattern          = guid{Data1: 0xA94CD8B1, Data2: 0x0844, Data3: 0x4CD6, Data4: [8]byte{0x9D, 0x2D, 0x64, 0x05, 0x37, 0xAB, 0x39, 0xE9}}
	iidUIAExpandCollapsePattern = guid{Data1: 0x619BE086, Data2: 0x1F4E, Data3: 0x4EE4, Data4: [8]byte{0xBA, 0xFA, 0x21, 0x01, 0x28, 0x73, 0x87, 0x30}}
	iidUIASelectionItemPattern  = guid{Data1: 0xA8EFA66A, Data2: 0x0FDA, Data3: 0x421A, Data4: [8]byte{0x91, 0x94, 0x38, 0x02, 0x1F, 0x35, 0x78, 0xEA}}
	iidUIATogglePattern         = guid{Data1: 0x94CF8058, Data2: 0x9B8D, Data3: 0x4AB9, Data4: [8]byte{0x8B, 0xFD, 0x4C, 0xD0, 0xA3, 0x3C, 0x8C, 0x70}}
	iidUIATextPattern           = guid{Data1: 0x32EBA289, Data2: 0x3583, Data3: 0x42C9, Data4: [8]byte{0x9C, 0x59, 0x3B, 0x6D, 0x9A, 0x1E, 0x9B, 0x6A}}
	iidUIAScrollItemPattern     = guid{Data1: 0xB488300F, Data2: 0xD015, Data3: 0x4F19, Data4: [8]byte{0x9C, 0x29, 0xBB, 0x59, 0x5E, 0x36, 0x45, 0xEF}}
	iidUIARangeValuePattern     = guid{Data1: 0x59213F4F, Data2: 0x7346, Data3: 0x49E5, Data4: [8]byte{0xB1, 0x20, 0x80, 0x55, 0x59, 0x87, 0xA1, 0x48}}
	iidUIAScrollPattern         = guid{Data1: 0x88F4D42A, Data2: 0xE881, Data3: 0x459D, Data4: [8]byte{0xA7, 0x7C, 0x73, 0xBB, 0xBB, 0x7E, 0x02, 0xDC}}
	iidUIASelectionPattern      = guid{Data1: 0x5ED5202E, Data2: 0xB2AC, Data3: 0x47A6, Data4: [8]byte{0xB6, 0x38, 0x4B, 0x0B, 0xF1, 0x40, 0xD7, 0x8E}}
	iidUIAWindowPattern         = guid{Data1: 0x0FAEF453, Data2: 0x9208, Data3: 0x43EF, Data4: [8]byte{0xBB, 0xB2, 0x3B, 0x48, 0x51, 0x77, 0x86, 0x4F}}
)

// UIA 模式 / 属性 ID（Windows SDK UIAutomationClient.h）。
const (
	uiaInvokePatternID         = 10000
	uiaSelectionPatternID      = 10001
	uiaValuePatternID          = 10002
	uiaRangeValuePatternID     = 10003
	uiaScrollPatternID         = 10004
	uiaExpandCollapsePatternID = 10005
	uiaWindowPatternID         = 10009
	uiaSelectionItemPatternID  = 10010
	uiaTextPatternID           = 10014
	uiaTogglePatternID         = 10015
	uiaScrollItemPatternID     = 10017

	uiaValueValuePropertyID = 30045
)

// IUIAutomation / IUIAutomationElement / TreeWalker / Pattern 的 vtable 槽位（0 起）。
// 0=QueryInterface 1=AddRef 2=Release，其余按接口声明顺序递增。
const (
	comSlotQueryInterface = 0

	uiaAutoElementFromHandle  = 6
	uiaAutoGetFocusedElement  = 8
	uiaAutoControlViewWalker  = 14
	uiaElemSetFocus           = 3
	uiaElemGetPropValue       = 10
	uiaElemGetCurrentPattern  = 16
	uiaElemControlType        = 21
	uiaElemName               = 23
	uiaElemHasKeyboardFocus   = 26
	uiaElemIsEnabled          = 28
	uiaElemAutomationID       = 29
	uiaElemClassName          = 30
	uiaElemHelpText           = 31
	uiaElemIsPassword         = 35
	uiaElemIsOffscreen        = 38
	uiaElemBoundingRectangle  = 43
	uiaWalkerFirstChild       = 4
	uiaWalkerNextSibling      = 6
	uiaPatternInvoke          = 3
	uiaPatternValueSet        = 3
	uiaPatternValueGet        = 4
	uiaPatternValueReadOnly   = 5
	uiaPatternToggle          = 3
	uiaPatternToggleState     = 4
	uiaPatternExpand          = 3
	uiaPatternCollapse        = 4
	uiaPatternExpandState     = 5
	uiaPatternSelect          = 3
	uiaPatternSelectionIsSel  = 6
	uiaTextPatternGetDocRange = 7
	uiaTextRangeGetText       = 12
	uiaTextRangeFindText      = 8
	uiaTextRangeSelect        = 16
	uiaTextRangeScrollView    = 19
	uiaScrollItemIntoView     = 3
	uiaPatternRangeValue      = 4
	uiaPatternRangeReadOnly   = 5
	uiaPatternRangeMax        = 6
	uiaPatternRangeMin        = 7
	uiaPatternScroll          = 3
	uiaPatternScrollHPct      = 5
	uiaPatternScrollVPct      = 6
	uiaPatternScrollHS        = 9
	uiaPatternScrollVS        = 10
	uiaPatternSelMulti        = 4
	uiaPatternSelRequired     = 5
	uiaPatternWindowVisual    = 10
	uiaPatternWindowInteract  = 11
	uiaPatternWindowClose     = 3
	uiaPatternWindowSetState  = 5
)

var (
	dOleaut32          = syscall.NewLazyDLL("oleaut32.dll")
	pSysAllocStringLen = dOleaut32.NewProc("SysAllocStringLen")
	pSysFreeString     = dOleaut32.NewProc("SysFreeString")
	pVariantClear      = dOleaut32.NewProc("VariantClear")
)

type uiaPatternDef struct {
	ID   int32
	Name string
	IID  guid
}

var (
	uiaPatternInvokeDef        = uiaPatternDef{uiaInvokePatternID, "invoke", iidUIAInvokePattern}
	uiaPatternValueDef         = uiaPatternDef{uiaValuePatternID, "value", iidUIAValuePattern}
	uiaPatternRangeValueDef    = uiaPatternDef{uiaRangeValuePatternID, "rangevalue", iidUIARangeValuePattern}
	uiaPatternScrollDef        = uiaPatternDef{uiaScrollPatternID, "scroll", iidUIAScrollPattern}
	uiaPatternExpandDef        = uiaPatternDef{uiaExpandCollapsePatternID, "expandcollapse", iidUIAExpandCollapsePattern}
	uiaPatternWindowDef        = uiaPatternDef{uiaWindowPatternID, "window", iidUIAWindowPattern}
	uiaPatternSelectionDef     = uiaPatternDef{uiaSelectionPatternID, "selection", iidUIASelectionPattern}
	uiaPatternSelectionItemDef = uiaPatternDef{uiaSelectionItemPatternID, "selectionitem", iidUIASelectionItemPattern}
	uiaPatternToggleDef        = uiaPatternDef{uiaTogglePatternID, "toggle", iidUIATogglePattern}
	uiaPatternTextDef          = uiaPatternDef{uiaTextPatternID, "text", iidUIATextPattern}
	uiaPatternScrollItemDef    = uiaPatternDef{uiaScrollItemPatternID, "scrollitem", iidUIAScrollItemPattern}
	uiaPatternList             = []uiaPatternDef{uiaPatternInvokeDef, uiaPatternValueDef, uiaPatternRangeValueDef, uiaPatternScrollDef, uiaPatternExpandDef, uiaPatternWindowDef, uiaPatternSelectionDef, uiaPatternSelectionItemDef, uiaPatternToggleDef, uiaPatternTextDef, uiaPatternScrollItemDef}
)

// UIARequest 是一次 UI Automation 调用参数。
type UIARequest struct {
	Hwnd   uintptr
	Action string // tree / get / text / find_text / scroll / scroll_into_view / invoke / set_value / toggle / select / expand / collapse / set_window_state / close_window / focus
	// 目标选择（get 与动作使用）：Path 优先；其次 name/automation_id/control_type；
	// Focused=true 取当前焦点控件；都不填时用窗口根元素。
	Path             string
	Name             string
	AutomationID     string
	ControlType      int32
	Focused          bool
	IncludeOffscreen bool
	Depth            int // tree：最大层数（0 只含根）
	MaxNodes         int // tree：最多节点数
	Text             string
	MaxChars         int    // text：最多返回字符数
	Direction        string // scroll：up / down / left / right
	Amount           string // scroll：small（默认）/ large
	IgnoreCase       bool   // find_text：是否忽略大小写
	Select           bool   // find_text：找到后选中匹配范围
	State            string // set_window_state：normal / maximized / minimized
}

// UIANode 是控件的当前属性快照。
type UIANode struct {
	Path         string
	Depth        int
	ControlType  int32
	Name         string
	AutomationID string
	ClassName    string
	HelpText     string
	Value        string
	HasValue     bool
	IsPassword   bool
	Enabled      bool
	Offscreen    bool
	Focused      bool
	Rect         RECT
}

// UIAResult 是 UIAExecute 的输出。
type UIAResult struct {
	Nodes         []UIANode
	Truncated     bool
	Target        UIANode
	HasTarget     bool
	Patterns      []string
	States        []string
	Message       string
	Text          string
	TextTruncated bool
}

// uiaVariant 对应 Win32 VARIANT：x86 16 字节、x64 24 字节，联合体从偏移 8 开始。
type uiaVariant struct {
	VT    uint16
	R1    uint16
	R2    uint16
	R3    uint16
	Val   uintptr
	Extra uintptr
}

func comCall(p uintptr, slot int, args ...uintptr) (uintptr, uintptr) {
	vtbl := *(*uintptr)(unsafe.Pointer(p))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, len(args)+1)
	callArgs[0] = p
	copy(callArgs[1:], args)
	r1, r2, _ := syscall.SyscallN(fn, callArgs...)
	return r1, r2
}

func hresultErr(op string, hr uintptr) error {
	return fmt.Errorf("%s 失败（HRESULT 0x%08X）", op, uint32(hr))
}

func bstrToString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := *(*uint32)(unsafe.Add(unsafe.Pointer(p), -4))
	if n == 0 || n > 16<<20 {
		return ""
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(p)), int(n/2))
	return syscall.UTF16ToString(units)
}

func allocBSTR(s string) (uintptr, error) {
	units, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, errors.New("文本包含非法 NUL 字符")
	}
	n := len(units) - 1
	if n < 0 {
		n = 0
	}
	b, _, _ := pcall(pSysAllocStringLen, uintptr(unsafe.Pointer(&units[0])), uintptr(n))
	runtime.KeepAlive(units)
	if b == 0 {
		return 0, errors.New("分配 BSTR 失败")
	}
	return b, nil
}

func uiaGetString(el uintptr, slot int) string {
	var b uintptr
	hr, _ := comCall(el, slot, uintptr(unsafe.Pointer(&b)))
	if int32(hr) < 0 || b == 0 {
		return ""
	}
	s := bstrToString(b)
	pcall(pSysFreeString, b)
	return s
}

func uiaGetInt32(el uintptr, slot int) int32 {
	var v int32
	hr, _ := comCall(el, slot, uintptr(unsafe.Pointer(&v)))
	if int32(hr) < 0 {
		return 0
	}
	return v
}

func uiaGetBool(el uintptr, slot int) bool { return uiaGetInt32(el, slot) != 0 }

func uiaGetRect(el uintptr) RECT {
	var r RECT
	hr, _ := comCall(el, uiaElemBoundingRectangle, uintptr(unsafe.Pointer(&r)))
	if int32(hr) < 0 {
		return RECT{}
	}
	return r
}

// uiaTextRangeScrollIntoView 调用 IUIAutomationTextRange::ScrollIntoView(BOOL alignToTop)。
// 该接口必须传 1 个 BOOL 参数（与无参的 IUIAutomationScrollItemPattern::ScrollIntoView 不同）；
// 少传参数在 32 位 stdcall 下会破坏栈。
func uiaTextRangeScrollIntoView(rng uintptr) {
	_, _ = comCall(rng, uiaTextRangeScrollView, 1)
}

const uiaVariantVTBSTR = 8

// uiaVariantString 将 VT_BSTR VARIANT 转成 Go 字符串。
// 这里只处理不涉及 COM 调用的纯 Go 变体转换，便于在 Windows 386 上稳定测试。
func uiaVariantString(v *uiaVariant) (string, bool) {
	if v == nil || v.VT != uiaVariantVTBSTR || v.Val == 0 {
		return "", false
	}
	return bstrToString(v.Val), true
}

// uiaGetPropertyString 通过 GetCurrentPropertyValue 读取字符串属性。
// 返回的 VARIANT 可能持有 BSTR 等引用计数资源，统一由 VariantClear 释放；
// 不要再单独 SysFreeString(v.Val)，否则会与 VariantClear 重复释放同一 BSTR。
func uiaGetPropertyString(el uintptr, propID int32) (string, bool) {
	var v uiaVariant
	hr, _ := comCall(el, uiaElemGetPropValue, uintptr(propID), uintptr(unsafe.Pointer(&v)))
	if int32(hr) < 0 {
		return "", false
	}
	defer pcall(pVariantClear, uintptr(unsafe.Pointer(&v)))
	return uiaVariantString(&v)
}

func uiaDescribe(el uintptr, path string, depth int) UIANode {
	n := UIANode{Path: path, Depth: depth}
	n.ControlType = uiaGetInt32(el, uiaElemControlType)
	n.IsPassword = uiaGetBool(el, uiaElemIsPassword)
	n.Name = uiaGetString(el, uiaElemName)
	n.AutomationID = uiaGetString(el, uiaElemAutomationID)
	n.ClassName = uiaGetString(el, uiaElemClassName)
	n.HelpText = uiaGetString(el, uiaElemHelpText)
	n.Enabled = uiaGetBool(el, uiaElemIsEnabled)
	n.Offscreen = uiaGetBool(el, uiaElemIsOffscreen)
	n.Focused = uiaGetBool(el, uiaElemHasKeyboardFocus)
	n.Rect = uiaGetRect(el)
	if !n.IsPassword {
		if v, ok := uiaGetPropertyString(el, uiaValueValuePropertyID); ok {
			n.Value = v
			n.HasValue = true
		}
	}
	return n
}

func uiaGetPattern(el uintptr, pd uiaPatternDef) (uintptr, bool) {
	var unk uintptr
	hr, _ := comCall(el, uiaElemGetCurrentPattern, uintptr(pd.ID), uintptr(unsafe.Pointer(&unk)))
	if int32(hr) < 0 || unk == 0 {
		return 0, false
	}
	var p uintptr
	hr, _ = comCall(unk, comSlotQueryInterface, uintptr(unsafe.Pointer(&pd.IID)), uintptr(unsafe.Pointer(&p)))
	comRelease(unk)
	if int32(hr) < 0 || p == 0 {
		return 0, false
	}
	return p, true
}

func uiaPatternNames(el uintptr) []string {
	var names []string
	for _, pd := range uiaPatternList {
		if p, ok := uiaGetPattern(el, pd); ok {
			names = append(names, pd.Name)
			comRelease(p)
		}
	}
	return names
}

func uiaRequirePattern(el uintptr, pd uiaPatternDef) (uintptr, error) {
	if p, ok := uiaGetPattern(el, pd); ok {
		return p, nil
	}
	avail := uiaPatternNames(el)
	if len(avail) == 0 {
		avail = []string{"none"}
	}
	return 0, fmt.Errorf("控件不支持 %s 模式（当前可用：%s）；可改用 desktop_mouse / send_keys 操作", pd.Name, strings.Join(avail, ","))
}

func clipUIA(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func uiaDetails(el uintptr, password bool) (patterns, states []string) {
	for _, pd := range uiaPatternList {
		p, ok := uiaGetPattern(el, pd)
		if !ok {
			continue
		}
		patterns = append(patterns, pd.Name)
		switch pd.Name {
		case "value":
			if password {
				states = append(states, "value=<password hidden>")
			} else {
				var b uintptr
				if hr, _ := comCall(p, uiaPatternValueGet, uintptr(unsafe.Pointer(&b))); int32(hr) >= 0 && b != 0 {
					v := bstrToString(b)
					pcall(pSysFreeString, b)
					states = append(states, "value="+strconv.Quote(clipUIA(v, 160)))
				}
			}
			var ro int32
			if hr, _ := comCall(p, uiaPatternValueReadOnly, uintptr(unsafe.Pointer(&ro))); int32(hr) >= 0 && ro != 0 {
				states = append(states, "readonly=1")
			}
		case "toggle":
			var st int32
			if hr, _ := comCall(p, uiaPatternToggleState, uintptr(unsafe.Pointer(&st))); int32(hr) >= 0 {
				names := []string{"off", "on", "indeterminate"}
				if int(st) >= 0 && int(st) < len(names) {
					states = append(states, "toggle="+names[st])
				} else {
					states = append(states, fmt.Sprintf("toggle=%d", st))
				}
			}
		case "selectionitem":
			var sel int32
			if hr, _ := comCall(p, uiaPatternSelectionIsSel, uintptr(unsafe.Pointer(&sel))); int32(hr) >= 0 {
				states = append(states, fmt.Sprintf("selected=%d", boolInt(sel != 0)))
			}
		case "expandcollapse":
			var st int32
			if hr, _ := comCall(p, uiaPatternExpandState, uintptr(unsafe.Pointer(&st))); int32(hr) >= 0 {
				names := []string{"collapsed", "expanded", "partially", "leaf"}
				if int(st) >= 0 && int(st) < len(names) {
					states = append(states, "expand="+names[st])
				} else {
					states = append(states, fmt.Sprintf("expand=%d", st))
				}
			}
		case "rangevalue":
			var val, minV, maxV float64
			var ro int32
			okVal := false
			if hr, _ := comCall(p, uiaPatternRangeValue, uintptr(unsafe.Pointer(&val))); int32(hr) >= 0 {
				okVal = true
			}
			if hr, _ := comCall(p, uiaPatternRangeMin, uintptr(unsafe.Pointer(&minV))); int32(hr) < 0 {
				minV = 0
			}
			if hr, _ := comCall(p, uiaPatternRangeMax, uintptr(unsafe.Pointer(&maxV))); int32(hr) < 0 {
				maxV = 0
			}
			if hr, _ := comCall(p, uiaPatternRangeReadOnly, uintptr(unsafe.Pointer(&ro))); int32(hr) >= 0 && ro != 0 {
				states = append(states, "readonly=1")
			}
			if okVal {
				states = append(states, fmt.Sprintf("range=%.4g [%.4g..%.4g]", val, minV, maxV))
			}
		case "scroll":
			var hp, vp float64
			var hs, vs int32
			hrH, _ := comCall(p, uiaPatternScrollHPct, uintptr(unsafe.Pointer(&hp)))
			hrV, _ := comCall(p, uiaPatternScrollVPct, uintptr(unsafe.Pointer(&vp)))
			hrHS, _ := comCall(p, uiaPatternScrollHS, uintptr(unsafe.Pointer(&hs)))
			hrVS, _ := comCall(p, uiaPatternScrollVS, uintptr(unsafe.Pointer(&vs)))
			if int32(hrH) >= 0 && int32(hrV) >= 0 {
				states = append(states, fmt.Sprintf("scroll=%.1f%%,%.1f%%", hp, vp))
			}
			if int32(hrHS) >= 0 && int32(hrVS) >= 0 {
				states = append(states, fmt.Sprintf("scrollable=h=%d,v=%d", boolInt(hs != 0), boolInt(vs != 0)))
			}
		case "selection":
			var multi, req int32
			if hr, _ := comCall(p, uiaPatternSelMulti, uintptr(unsafe.Pointer(&multi))); int32(hr) >= 0 {
				states = append(states, fmt.Sprintf("can_select_multiple=%d", boolInt(multi != 0)))
			}
			if hr, _ := comCall(p, uiaPatternSelRequired, uintptr(unsafe.Pointer(&req))); int32(hr) >= 0 {
				states = append(states, fmt.Sprintf("selection_required=%d", boolInt(req != 0)))
			}
		case "window":
			var vis, inter int32
			if hr, _ := comCall(p, uiaPatternWindowVisual, uintptr(unsafe.Pointer(&vis))); int32(hr) >= 0 {
				names := []string{"normal", "maximized", "minimized"}
				if int(vis) >= 0 && int(vis) < len(names) {
					states = append(states, "window_visual="+names[vis])
				} else {
					states = append(states, fmt.Sprintf("window_visual=%d", vis))
				}
			}
			if hr, _ := comCall(p, uiaPatternWindowInteract, uintptr(unsafe.Pointer(&inter))); int32(hr) >= 0 {
				names := []string{"running", "closing", "ready", "blocked_by_modal", "not_responding"}
				if int(inter) >= 0 && int(inter) < len(names) {
					states = append(states, "window_interaction="+names[inter])
				} else {
					states = append(states, fmt.Sprintf("window_interaction=%d", inter))
				}
			}
		}
		comRelease(p)
	}
	return patterns, states
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func uiaFirstChild(walker, el uintptr) uintptr {
	var child uintptr
	hr, _ := comCall(walker, uiaWalkerFirstChild, el, uintptr(unsafe.Pointer(&child)))
	if int32(hr) < 0 {
		return 0
	}
	return child
}

func uiaNextSibling(walker, el uintptr) uintptr {
	var next uintptr
	hr, _ := comCall(walker, uiaWalkerNextSibling, el, uintptr(unsafe.Pointer(&next)))
	if int32(hr) < 0 {
		return 0
	}
	return next
}

func childUIAPath(parent string, idx int) string {
	if parent == "" {
		return strconv.Itoa(idx)
	}
	return parent + "." + strconv.Itoa(idx)
}

func normalizeUIAPath(p string) string {
	parts := strings.Split(p, ".")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, ".")
}

func uiaElementMatches(el uintptr, req UIARequest) bool {
	if req.ControlType != 0 && uiaGetInt32(el, uiaElemControlType) != req.ControlType {
		return false
	}
	if req.Name != "" && uiaGetString(el, uiaElemName) != req.Name {
		return false
	}
	if req.AutomationID != "" && uiaGetString(el, uiaElemAutomationID) != req.AutomationID {
		return false
	}
	return true
}

// uiaNavigate 按控制视图的子节点下标路径前进，返回新拥有的 COM 引用。
func uiaNavigate(walker, root uintptr, path string) (uintptr, int, error) {
	segs := strings.Split(path, ".")
	cur := root
	owned := false
	for depth, seg := range segs {
		idx, err := strconv.Atoi(strings.TrimSpace(seg))
		if err != nil || idx < 0 {
			if owned {
				comRelease(cur)
			}
			return 0, 0, fmt.Errorf("path %q 不合法：应为点分下标（如 0.1.2）或 root", path)
		}
		var child uintptr
		i := 0
		for c := uiaFirstChild(walker, cur); c != 0; {
			if i == idx {
				child = c
				break
			}
			next := uiaNextSibling(walker, c)
			comRelease(c)
			c = next
			i++
		}
		if owned {
			comRelease(cur)
		}
		if child == 0 {
			return 0, 0, fmt.Errorf("path %q 在第 %d 层找不到子控件 %d（窗口结构可能已变化，请重新 action=tree）", path, depth+1, idx)
		}
		cur = child
		owned = true
	}
	return cur, len(segs), nil
}

// uiaFindElement 从根做广度优先搜索，返回首个匹配控件（调用方拥有其引用）；不释放 root。
func uiaFindElement(walker, root uintptr, req UIARequest) (uintptr, string, int, error) {
	if uiaElementMatches(root, req) {
		return root, "", 0, nil
	}
	type item struct {
		el    uintptr
		path  string
		depth int
	}
	var queue []item
	enqueueChildren := func(parent uintptr, parentPath string, parentDepth int) {
		idx := 0
		for child := uiaFirstChild(walker, parent); child != 0; {
			next := uiaNextSibling(walker, child)
			queue = append(queue, item{el: child, path: childUIAPath(parentPath, idx), depth: parentDepth + 1})
			child = next
			idx++
		}
	}
	releaseAll := func() {
		for i := range queue {
			if queue[i].el != 0 {
				comRelease(queue[i].el)
				queue[i].el = 0
			}
		}
		queue = nil
	}
	enqueueChildren(root, "", 0)
	visited := 0
	for head := 0; head < len(queue); head++ {
		it := queue[head]
		visited++
		if visited > 4000 {
			releaseAll()
			return 0, "", 0, errors.New("搜索超过 4000 个控件仍未匹配；请先用 action=tree 查看控件树再用 path 精确定位")
		}
		if !req.IncludeOffscreen && it.depth > 0 && uiaGetBool(it.el, uiaElemIsOffscreen) {
			comRelease(it.el)
			queue[head].el = 0
			continue
		}
		if uiaElementMatches(it.el, req) {
			for i := range queue {
				if i != head && queue[i].el != 0 {
					comRelease(queue[i].el)
					queue[i].el = 0
				}
			}
			matched := it.el
			queue = nil
			return matched, it.path, it.depth, nil
		}
		if it.depth < 12 {
			enqueueChildren(it.el, it.path, it.depth)
		}
		comRelease(it.el)
		queue[head].el = 0
	}
	releaseAll()
	return 0, "", 0, fmt.Errorf("未找到匹配的控件（name=%q automation_id=%q）；请先用 action=tree 查看控件树", req.Name, req.AutomationID)
}

func uiaCollectTree(root, walker uintptr, maxDepth, maxNodes int, includeOffscreen bool) ([]UIANode, bool) {
	nodes := make([]UIANode, 0, 32)
	truncated := false
	var visit func(el uintptr, path string, depth int)
	visit = func(el uintptr, path string, depth int) {
		if len(nodes) >= maxNodes {
			truncated = true
			return
		}
		node := uiaDescribe(el, path, depth)
		if depth > 0 && !includeOffscreen && node.Offscreen {
			return
		}
		nodes = append(nodes, node)
		if depth >= maxDepth {
			return
		}
		idx := 0
		for child := uiaFirstChild(walker, el); child != 0; {
			next := uiaNextSibling(walker, child)
			if len(nodes) >= maxNodes {
				truncated = true
				comRelease(child)
				for next != 0 {
					nn := uiaNextSibling(walker, next)
					comRelease(next)
					next = nn
				}
				break
			}
			visit(child, childUIAPath(path, idx), depth+1)
			comRelease(child)
			child = next
			idx++
		}
	}
	visit(root, "", 0)
	return nodes, truncated
}

// UIAExecute 在锁定的 STA 线程上完成一次 UIA 查询或动作。
func UIAExecute(req UIARequest) (UIAResult, error) {
	var res UIAResult
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "tree"
	}
	switch action {
	case "tree", "get", "text", "find_text", "scroll", "scroll_into_view", "invoke", "set_value", "toggle", "select", "expand", "collapse", "set_window_state", "close_window", "focus":
	default:
		return res, fmt.Errorf("不支持的 UI Automation 动作：%s", req.Action)
	}

	// COM 套间按线程绑定：必须锁住当前 OS 线程，结束后成对反初始化。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pcall(pCoInitializeEx, 0, 2) // COINIT_APARTMENTTHREADED
	if int32(hr) < 0 {
		return res, fmt.Errorf("COM 初始化失败（HRESULT 0x%08X）；当前线程可能已处于多线程套间", uint32(hr))
	}
	defer pcall(pCoUninitialize)

	var auto uintptr
	hr, _, _ = pcall(pCoCreate,
		uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&auto)))
	if int32(hr) < 0 || auto == 0 {
		return res, fmt.Errorf("创建 UI Automation 客户端失败（HRESULT 0x%08X）；系统可能缺少 uiautomationcore", uint32(hr))
	}
	defer comRelease(auto)

	var walker uintptr
	hr, _ = comCall(auto, uiaAutoControlViewWalker, uintptr(unsafe.Pointer(&walker)))
	if int32(hr) < 0 || walker == 0 {
		return res, errors.New("无法获取 UI Automation 控件树遍历器")
	}
	defer comRelease(walker)

	var root uintptr
	defer func() {
		if root != 0 {
			comRelease(root)
		}
	}()

	if action == "tree" {
		if req.Hwnd == 0 {
			return res, errors.New("tree 需要目标窗口句柄")
		}
		hr, _ = comCall(auto, uiaAutoElementFromHandle, req.Hwnd, uintptr(unsafe.Pointer(&root)))
		if int32(hr) < 0 || root == 0 {
			return res, fmt.Errorf("无法取得窗口 0x%08X 的 UI Automation 元素（窗口可能已关闭、最小化或权限级别更高）", req.Hwnd)
		}
		depth := req.Depth
		if depth < 0 {
			depth = 0
		}
		if depth > 10 {
			depth = 10
		}
		maxNodes := req.MaxNodes
		if maxNodes <= 0 {
			maxNodes = 100
		}
		if maxNodes > 500 {
			maxNodes = 500
		}
		res.Nodes, res.Truncated = uiaCollectTree(root, walker, depth, maxNodes, req.IncludeOffscreen)
		return res, nil
	}

	var target uintptr
	var targetPath string
	var targetDepth int
	if req.Focused {
		var el uintptr
		hr, _ = comCall(auto, uiaAutoGetFocusedElement, uintptr(unsafe.Pointer(&el)))
		if int32(hr) < 0 || el == 0 {
			return res, errors.New("当前没有可用的焦点控件")
		}
		target = el
		targetPath = "(focused)"
	} else {
		if req.Hwnd == 0 {
			return res, errors.New("需要目标窗口；焦点操作请传 focused=true")
		}
		hr, _ = comCall(auto, uiaAutoElementFromHandle, req.Hwnd, uintptr(unsafe.Pointer(&root)))
		if int32(hr) < 0 || root == 0 {
			return res, fmt.Errorf("无法取得窗口 0x%08X 的 UI Automation 元素（窗口可能已关闭、最小化或权限级别更高）", req.Hwnd)
		}
		switch {
		case strings.TrimSpace(req.Path) != "":
			p := strings.TrimSpace(req.Path)
			if p == "root" || p == "(root)" {
				target = root
			} else {
				el, depth, err := uiaNavigate(walker, root, p)
				if err != nil {
					return res, err
				}
				target = el
				targetPath = normalizeUIAPath(p)
				targetDepth = depth
			}
		case req.Name != "" || req.AutomationID != "" || req.ControlType != 0:
			el, path, depth, err := uiaFindElement(walker, root, req)
			if err != nil {
				return res, err
			}
			target = el
			targetPath = path
			targetDepth = depth
		default:
			target = root
		}
	}
	if target != root && target != 0 {
		defer comRelease(target)
	}

	node := uiaDescribe(target, targetPath, targetDepth)
	res.Target = node
	res.HasTarget = true

	switch action {
	case "get":
		res.Patterns, res.States = uiaDetails(target, node.IsPassword)
	case "text":
		if node.IsPassword {
			return res, errors.New("密码控件不读取正文")
		}
		maxChars := req.MaxChars
		if maxChars <= 0 {
			maxChars = 10000
		}
		if maxChars > 50000 {
			maxChars = 50000
		}
		var text string
		p, perr := uiaRequirePattern(target, uiaPatternTextDef)
		if perr != nil {
			// 很多 Edit 控件（WinForms/Win32 单行或多行文本框）只暴露 ValuePattern，
			// 没有 TextPattern；此时用 Value 作为正文回退，而不是让模型只能逐节点 get。
			if !node.HasValue {
				return res, perr
			}
			text = node.Value
			res.Message = "text 已读取（ValuePattern 回退）"
		} else {
			defer comRelease(p)
			var rng uintptr
			hr, _ = comCall(p, uiaTextPatternGetDocRange, uintptr(unsafe.Pointer(&rng)))
			if int32(hr) < 0 || rng == 0 {
				return res, hresultErr("GetDocumentRange", hr)
			}
			defer comRelease(rng)
			var b uintptr
			hr, _ = comCall(rng, uiaTextRangeGetText, uintptr(maxChars+1), uintptr(unsafe.Pointer(&b)))
			if int32(hr) < 0 {
				if b != 0 {
					pcall(pSysFreeString, b)
				}
				return res, hresultErr("GetText", hr)
			}
			text = bstrToString(b)
			if b != 0 {
				pcall(pSysFreeString, b)
			}
			res.Message = "text 已读取"
		}
		if runes := []rune(text); len(runes) > maxChars {
			text = string(runes[:maxChars])
			res.TextTruncated = true
		}
		res.Text = text
	case "find_text":
		needle := req.Text
		if needle == "" {
			return res, errors.New("find_text 需要非空 text 参数")
		}
		p, err := uiaRequirePattern(target, uiaPatternTextDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		var rng uintptr
		hr, _ = comCall(p, uiaTextPatternGetDocRange, uintptr(unsafe.Pointer(&rng)))
		if int32(hr) < 0 || rng == 0 {
			return res, hresultErr("GetDocumentRange", hr)
		}
		defer comRelease(rng)
		bstr, err := allocBSTR(needle)
		if err != nil {
			return res, err
		}
		defer pcall(pSysFreeString, bstr)
		var ignoreCase uintptr
		if req.IgnoreCase {
			ignoreCase = 1
		}
		var found uintptr
		// FindText(text, backward, ignoreCase, &found)
		hr, _ = comCall(rng, uiaTextRangeFindText, bstr, 0, ignoreCase, uintptr(unsafe.Pointer(&found)))
		if int32(hr) < 0 {
			return res, hresultErr("FindText", hr)
		}
		if found == 0 {
			res.Message = "未找到文本"
			return res, nil
		}
		defer comRelease(found)
		if req.Select {
			hr, _ = comCall(found, uiaTextRangeSelect)
			if int32(hr) < 0 {
				return res, hresultErr("Select", hr)
			}
		}
		uiaTextRangeScrollIntoView(found)
		var mb uintptr
		if hr, _ := comCall(found, uiaTextRangeGetText, 64, uintptr(unsafe.Pointer(&mb))); int32(hr) >= 0 && mb != 0 {
			res.Text = bstrToString(mb)
			pcall(pSysFreeString, mb)
		}
		res.Message = "find_text 已找到"
		if req.Select {
			res.Message += "并选中"
		}
	case "scroll":
		dir := strings.ToLower(strings.TrimSpace(req.Direction))
		var horiz, vert int32 = 2, 2   // NoAmount
		inc, dec := int32(4), int32(1) // SmallIncrement / SmallDecrement
		if strings.EqualFold(strings.TrimSpace(req.Amount), "large") {
			inc, dec = 3, 0 // LargeIncrement / LargeDecrement
		}
		switch dir {
		case "up":
			vert = dec
		case "down":
			vert = inc
		case "left":
			horiz = dec
		case "right":
			horiz = inc
		default:
			return res, errors.New("scroll 需要 direction=up/down/left/right")
		}
		p, err := uiaRequirePattern(target, uiaPatternScrollDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternScroll, uintptr(horiz), uintptr(vert))
		if int32(hr) < 0 {
			return res, hresultErr("Scroll", hr)
		}
		amount := "small"
		if strings.EqualFold(strings.TrimSpace(req.Amount), "large") {
			amount = "large"
		}
		res.Message = fmt.Sprintf("scroll %s（%s）已执行", dir, amount)
	case "scroll_into_view":
		p, err := uiaRequirePattern(target, uiaPatternScrollItemDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaScrollItemIntoView)
		if int32(hr) < 0 {
			return res, hresultErr("ScrollIntoView", hr)
		}
		res.Message = "scroll_into_view 已执行"
	case "invoke":
		p, err := uiaRequirePattern(target, uiaPatternInvokeDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternInvoke)
		if int32(hr) < 0 {
			return res, hresultErr("Invoke", hr)
		}
		res.Message = "invoke 已执行"
	case "set_value":
		p, err := uiaRequirePattern(target, uiaPatternValueDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		var ro int32
		if hr, _ := comCall(p, uiaPatternValueReadOnly, uintptr(unsafe.Pointer(&ro))); int32(hr) >= 0 && ro != 0 {
			return res, errors.New("控件为只读，不能 set_value")
		}
		bstr, err := allocBSTR(req.Text)
		if err != nil {
			return res, err
		}
		defer pcall(pSysFreeString, bstr)
		hr, _ = comCall(p, uiaPatternValueSet, bstr)
		if int32(hr) < 0 {
			return res, hresultErr("SetValue", hr)
		}
		res.Message = "set_value 已执行"
	case "toggle":
		p, err := uiaRequirePattern(target, uiaPatternToggleDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternToggle)
		if int32(hr) < 0 {
			return res, hresultErr("Toggle", hr)
		}
		res.Message = "toggle 已执行"
	case "select":
		p, err := uiaRequirePattern(target, uiaPatternSelectionItemDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternSelect)
		if int32(hr) < 0 {
			return res, hresultErr("Select", hr)
		}
		res.Message = "select 已执行"
	case "expand", "collapse":
		p, err := uiaRequirePattern(target, uiaPatternExpandDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		slot := uiaPatternExpand
		op := "Expand"
		if action == "collapse" {
			slot = uiaPatternCollapse
			op = "Collapse"
		}
		hr, _ = comCall(p, slot)
		if int32(hr) < 0 {
			return res, hresultErr(op, hr)
		}
		res.Message = action + " 已执行"
	case "set_window_state":
		stateName := strings.ToLower(strings.TrimSpace(req.State))
		var st int32
		switch stateName {
		case "normal":
			st = 0
		case "maximized":
			st = 1
		case "minimized":
			st = 2
		default:
			return res, errors.New("set_window_state 需要 state=normal/maximized/minimized")
		}
		p, err := uiaRequirePattern(target, uiaPatternWindowDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternWindowSetState, uintptr(st))
		if int32(hr) < 0 {
			return res, hresultErr("SetWindowVisualState", hr)
		}
		res.Message = "set_window_state 已执行：" + stateName
	case "close_window":
		p, err := uiaRequirePattern(target, uiaPatternWindowDef)
		if err != nil {
			return res, err
		}
		defer comRelease(p)
		hr, _ = comCall(p, uiaPatternWindowClose)
		if int32(hr) < 0 {
			return res, hresultErr("Window.Close", hr)
		}
		res.Message = "close_window 已执行"
	case "focus":
		hr, _ = comCall(target, uiaElemSetFocus)
		if int32(hr) < 0 {
			return res, hresultErr("SetFocus", hr)
		}
		res.Message = "focus 已执行"
	}
	return res, nil
}
