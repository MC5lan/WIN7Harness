package locator

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"win7harness/internal/browser/core"
)

// Version 是注入脚本的版本号；改动 inject.js 时必须同步递增。
//
// 幂等判定以它为准：页面里已有同版本 __w7h_sel 就跳过注入。
// v4：legacy select 单遍历文本/value/子串兼容；稳定结构路径上限提升到 64 段。
// v3：describeTarget 返回 is_frame/has_shadow（只读守卫识别嵌套点击目标）。
// v2：text= 只保留最深匹配、新增 describeTarget（守卫用）。
// v5：SPEC-036 隔离 world 预注入版本基线。
// v6：SPEC-037 暴露远端句柄校验及按 objectId 执行的元素动作函数。
// v7：SPEC-038 增加 closed shadow root 候选精确过滤（closedCandidate）。
const Version = 7

//go:embed inject.js
var injectionSource string

// Source returns the script registered for new isolated-world documents.
func Source() string { return injectionSource }

// Evaluator 是注入所需的最小 CDP 能力。*browser.CDPConn 直接满足。
type Evaluator interface {
	Eval(ctx context.Context, expr string, out interface{}) error
}

// RemoteObject 是 Runtime.evaluate / Runtime.callFunctionOn 返回的最小远端
// 对象信息。句柄只在此对象所属的 session 与 execution context 内使用。
type RemoteObject struct {
	ObjectID string
	Value    json.RawMessage
}

// ObjectEvaluator 是句柄生命周期所需的最小 CDP 能力。
//
// EvaluateObject 用于解析元素并取得 objectId；CallFunctionOn 直接作用于
// 该 objectId，避免跨 session/world 重新猜测节点。
type ObjectEvaluator interface {
	EvaluateObject(ctx context.Context, expr string, byValue bool) (RemoteObject, error)
	CallFunctionOn(ctx context.Context, objectID, declaration string, args []interface{}, byValue bool) (RemoteObject, error)
}

// InjectResult 是一次注入的结果。
type InjectResult struct {
	Injected bool   `json:"injected"`
	Version  int    `json:"version"`
	Error    string `json:"error,omitempty"`
}

// Ensure 幂等注入选择器引擎（SPEC-021 AC-4）。
//
// 同一 frame 连续调用两次时，第二次返回 Injected=false 且页面内版本不变。
func Ensure(ctx context.Context, ev Evaluator) (InjectResult, error) {
	var res InjectResult
	if err := ev.Eval(ctx, injectionSource, &res); err != nil {
		return InjectResult{}, err
	}
	if res.Version == 0 {
		res.Version = Version
	}
	if res.Version != Version {
		return res, fmt.Errorf("页面注入版本异常：got=%d want=%d", res.Version, Version)
	}
	return res, nil
}

// Spec 是传给 inject.js 的选择器描述。
type Spec struct {
	Kind         Kind             `json:"kind"`
	Value        string           `json:"value,omitempty"`
	Role         string           `json:"role,omitempty"`
	Name         string           `json:"name,omitempty"`
	Frames       []string         `json:"frames,omitempty"`
	Scope        []core.ScopeStep `json:"scope,omitempty"`
	ClosedShadow bool             `json:"closedShadow,omitempty"`
}

// SpecOf 把解析后的选择器转成注入描述。
func SpecOf(sel Selector) Spec {
	return Spec{
		Kind:         sel.Kind,
		Value:        sel.Value,
		Role:         sel.Role,
		Name:         sel.Name,
		Frames:       sel.Frames,
		Scope:        append([]core.ScopeStep(nil), sel.Scope...),
		ClosedShadow: sel.ClosedShadow,
	}
}

// Rect 同时用于匹配结果（见 actionability.go 的定义）。

// Match 是一条匹配结果，字段与 inject.js 的 info() 对齐。
type Match struct {
	Index       int    `json:"index"`
	Tag         string `json:"tag"`
	Text        string `json:"text"`
	ID          string `json:"id"`
	TestID      string `json:"testid"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Placeholder string `json:"placeholder"`
	Role        string `json:"role"`
	A11y        string `json:"a11y"`
	Value       string `json:"value"`
	Checked     bool   `json:"checked"`
	Visible     bool   `json:"visible"`
	Enabled     bool   `json:"enabled"`
	Editable    bool   `json:"editable"`
	Rect        Rect   `json:"rect"`
	Blocker     string `json:"blocker"`
	StableSel   string `json:"stable_sel"`
}

// FindResult 是 findAll 的返回。
type FindResult struct {
	OK      bool    `json:"ok"`
	Error   string  `json:"error"`
	Matches []Match `json:"matches"`
}

// FindAll 在页面内执行选择器并返回全部匹配。
func FindAll(ctx context.Context, ev Evaluator, spec Spec) (FindResult, error) {
	var res FindResult
	if err := call(ctx, ev, "findAll", []interface{}{spec}, &res); err != nil {
		return FindResult{}, err
	}
	if !res.OK {
		switch res.Error {
		case "frame_not_found":
			return res, core.NewNotVisible("locator", specLabel(spec), "找不到目标 iframe")
		default:
			return res, core.NewInvalidSelector("locator", specLabel(spec), "选择器在页面内执行失败: "+res.Error)
		}
	}
	return res, nil
}

// Count 返回匹配数量（应用严格模式前的原始数量）。
func Count(ctx context.Context, ev Evaluator, spec Spec) (int, error) {
	res, err := FindAll(ctx, ev, spec)
	if err != nil {
		return 0, err
	}
	return len(res.Matches), nil
}

// ScrollIntoView 把匹配元素滚动到视口中心，返回滚动后的外框。
func ScrollIntoView(ctx context.Context, ev Evaluator, spec Spec, index int) (Rect, error) {
	var res struct {
		OK   bool `json:"ok"`
		Rect Rect `json:"rect"`
	}
	if err := call(ctx, ev, "scroll", []interface{}{spec, index}, &res); err != nil {
		return Rect{}, err
	}
	if !res.OK {
		return Rect{}, core.NewDetached("scroll", specLabel(spec), "元素已不在页面中")
	}
	return res.Rect, nil
}

// Center 返回元素相对视口的中心点（可加元素内偏移）。
func Center(ctx context.Context, ev Evaluator, spec Spec, index int, offset *core.Position) (x, y float64, rect Rect, err error) {
	var ox, oy interface{}
	if offset != nil {
		ox, oy = offset.X, offset.Y
	}
	var res struct {
		OK   bool    `json:"ok"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
		Rect Rect    `json:"rect"`
	}
	if cerr := call(ctx, ev, "center", []interface{}{spec, index, ox, oy}, &res); cerr != nil {
		return 0, 0, Rect{}, cerr
	}
	if !res.OK {
		return 0, 0, Rect{}, core.NewDetached("click", specLabel(spec), "元素已不在页面中")
	}
	return res.X, res.Y, res.Rect, nil
}

// PrepareFill 聚焦并全选内容，供 Input.insertText 覆盖写入。
func PrepareFill(ctx context.Context, ev Evaluator, spec Spec, index int) error {
	var res struct {
		OK  bool   `json:"ok"`
		Tag string `json:"tag"`
	}
	if err := call(ctx, ev, "prepareFill", []interface{}{spec, index}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached("fill", specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// ScrollElement 滚动元素自身（容器），Direction 取 down/up/top/bottom。
func ScrollElement(ctx context.Context, ev Evaluator, spec Spec, index int, direction string, amount int) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := call(ctx, ev, "scrollElement", []interface{}{spec, index, direction, amount}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached("scroll", specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// TextOf 返回匹配元素的归一化文本。
func TextOf(ctx context.Context, ev Evaluator, spec Spec, index int) (string, error) {
	var res struct {
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}
	if err := call(ctx, ev, "text", []interface{}{spec, index}, &res); err != nil {
		return "", err
	}
	if !res.OK {
		return "", core.NewDetached("text", specLabel(spec), "元素已不在页面中")
	}
	return res.Text, nil
}

// AttributeOf 返回属性值；found 表示属性存在（即使值为空串）。
func AttributeOf(ctx context.Context, ev Evaluator, spec Spec, index int, name string) (value string, found bool, err error) {
	var res struct {
		OK    bool   `json:"ok"`
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if cerr := call(ctx, ev, "attribute", []interface{}{spec, index, name}, &res); cerr != nil {
		return "", false, cerr
	}
	if !res.OK {
		return "", false, core.NewDetached("attribute", specLabel(spec), "元素已不在页面中")
	}
	return res.Value, res.Found, nil
}

// CheckedState 返回 checkbox/radio 的勾选状态。
func CheckedState(ctx context.Context, ev Evaluator, spec Spec, index int) (bool, error) {
	var res struct {
		OK      bool `json:"ok"`
		Checked bool `json:"checked"`
	}
	if err := call(ctx, ev, "checkedState", []interface{}{spec, index}, &res); err != nil {
		return false, err
	}
	if !res.OK {
		return false, core.NewDetached("check", specLabel(spec), "元素已不在页面中")
	}
	return res.Checked, nil
}

// SelectBy 按 value/label/index/legacy 选中 option。
//
// legacy 仅供 browser_act 兼容旧 select 语义：单次遍历 options，
// 依次比较 trim(text)、value、原始 text 子串，文档顺序优先。
func SelectBy(ctx context.Context, ev Evaluator, spec Spec, index int, by, want string) (value, label string, err error) {
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Value string `json:"value"`
		Label string `json:"label"`
	}
	if cerr := call(ctx, ev, "selectOption", []interface{}{spec, index, by, want}, &res); cerr != nil {
		return "", "", cerr
	}
	if !res.OK {
		if res.Error == "detached" {
			return "", "", core.NewDetached("select", specLabel(spec), "元素已不在页面中")
		}
		if res.Error == "option_not_found" {
			return "", "", core.NewInvalidSelector("select", specLabel(spec), "未找到匹配的 option")
		}
		return "", "", core.NewInvalidSelector("select", specLabel(spec), "目标不是 select 元素")
	}
	return res.Value, res.Label, nil
}

// Focus 聚焦元素。
func Focus(ctx context.Context, ev Evaluator, spec Spec, index int) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := call(ctx, ev, "focus", []interface{}{spec, index}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached("focus", specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// SetEmpty 清空输入值（受控组件通过原生 setter + input 事件）。
func SetEmpty(ctx context.Context, ev Evaluator, spec Spec, index int) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := call(ctx, ev, "setEmpty", []interface{}{spec, index}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached("fill", specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// Fire 派发冒泡事件（如 change）。
func Fire(ctx context.Context, ev Evaluator, spec Spec, index int, kind string) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := call(ctx, ev, "fire", []interface{}{spec, index, kind}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached(kind, specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// KeyTarget 聚焦元素后返回成功，供 Press 使用。
func KeyTarget(ctx context.Context, ev Evaluator, spec Spec, index int) error {
	var res struct {
		OK bool `json:"ok"`
	}
	if err := call(ctx, ev, "keyTarget", []interface{}{spec, index}, &res); err != nil {
		return err
	}
	if !res.OK {
		return core.NewDetached("press", specLabel(spec), "元素已不在页面中")
	}
	return nil
}

// DescribeTarget 返回守卫判定所需的元素元数据（SELECTOR 语法任意）。
//
// 输出字段与 internal/browser 的 ElementInfo 对齐；元素不存在时返回零值
// （调用方以 Tag=="" 判定"没找到"），不会伪造一个安全目标。
func DescribeTarget(ctx context.Context, ev Evaluator, spec Spec, index int, out interface{}) error {
	return call(ctx, ev, "describeTarget", []interface{}{spec, index}, out)
}

// Ping 返回页面内引擎版本（诊断用）。
func Ping(ctx context.Context, ev Evaluator) (int, error) {
	var res struct {
		Version int `json:"version"`
	}
	if err := call(ctx, ev, "ping", nil, &res); err != nil {
		return 0, err
	}
	return res.Version, nil
}

// ResolveObject 在当前隔离 world 中取得指定匹配元素的远端对象。
func ResolveObject(ctx context.Context, ev ObjectEvaluator, spec Spec, index int) (string, error) {
	payload, err := json.Marshal([]interface{}{spec, index})
	if err != nil {
		return "", err
	}
	expr := "__w7h_sel.resolveElement.apply(__w7h_sel," + string(payload) + ")"
	res, err := ev.EvaluateObject(ctx, expr, false)
	if err != nil {
		if strings.Contains(err.Error(), "__w7h_sel") {
			return "", core.NewDetached("locator", specLabel(spec), "选择器引擎未注入或页面已跳转")
		}
		return "", err
	}
	if res.ObjectID == "" {
		return "", core.NewDetached("locator", specLabel(spec), "元素已不在当前文档")
	}
	return res.ObjectID, nil
}

// ObjectInfo 在对象所属 execution context 内读取元素状态。
func ObjectInfo(ctx context.Context, ev ObjectEvaluator, objectID string) (Match, error) {
	const declaration = "function(){return window.__w7h_sel && window.__w7h_sel.infoElement ? window.__w7h_sel.infoElement(this) : null;}"
	res, err := ev.CallFunctionOn(ctx, objectID, declaration, nil, true)
	if err != nil {
		return Match{}, err
	}
	if len(res.Value) == 0 || string(res.Value) == "null" {
		return Match{}, core.NewDetached("locator", "", "元素句柄已失效或不在当前文档")
	}
	var m Match
	if err := json.Unmarshal(res.Value, &m); err != nil {
		return Match{}, core.NewDetached("locator", "", "元素句柄状态无法读取")
	}
	if m.Tag == "" {
		return Match{}, core.NewDetached("locator", "", "元素句柄已失效或不在当前文档")
	}
	return m, nil
}

func call(ctx context.Context, ev Evaluator, fn string, args []interface{}, out interface{}) error {
	payload := "null"
	if len(args) > 0 {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		payload = string(b)
	}
	expr := "__w7h_sel." + fn + ".apply(__w7h_sel," + payload + ")"
	if err := ev.Eval(ctx, expr, out); err != nil {
		if strings.Contains(err.Error(), "__w7h_sel") {
			return core.NewDetached("locator", "", "选择器引擎未注入或页面已跳转")
		}
		return err
	}
	return nil
}

// StateFromMatch 把一次匹配转成 actionability 判定所需状态。
func StateFromMatch(m Match) State {
	return State{
		Exists:         true,
		Visible:        m.Visible,
		Stable:         false, // 由调用方比较两次 rect 后填写
		Enabled:        m.Enabled,
		Editable:       m.Editable,
		ReceivesEvents: m.Blocker == "",
		Blocker:        m.Blocker,
	}
}

func specLabel(spec Spec) string {
	var label string
	if spec.Kind == KindRole {
		if spec.Name != "" {
			label = string(spec.Kind) + "=" + spec.Role + `[name="` + spec.Name + `"]`
		} else {
			label = string(spec.Kind) + "=" + spec.Role
		}
	} else {
		label = string(spec.Kind) + "=" + spec.Value
	}
	if spec.ClosedShadow {
		return "closed=" + label
	}
	return label
}

// FrameLocal probes access via contentDocument from the frame owner's world.
func FrameLocal(ctx context.Context, ev Evaluator, selector string) (bool, error) {
	var same bool
	err := call(ctx, ev, "frameLocal", []interface{}{selector}, &same)
	return same, err
}

type FrameGeometry struct {
	X, Y, ScaleX, ScaleY float64
	Present              bool
}

func FrameOffset(ctx context.Context, ev Evaluator, selector string) (FrameGeometry, error) {
	var g FrameGeometry
	err := call(ctx, ev, "frameOffset", []interface{}{selector}, &g)
	if err == nil && !g.Present {
		err = core.NewDetached("locator", selector, "目标 iframe 已脱离或不存在")
	}
	return g, err
}

func ScrollFrameOwner(ctx context.Context, ev Evaluator, selector string) error {
	var ok bool
	err := call(ctx, ev, "scrollFrameOwner", []interface{}{selector}, &ok)
	if err == nil && !ok {
		err = core.NewDetached("locator", selector, "目标 iframe 已脱离或不存在")
	}
	return err
}
