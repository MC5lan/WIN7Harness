package core

import "context"

// ValueReader 是 Locator 的可选值读取扩展（M7，SPEC-072）。
//
// 冻结的 Locator 接口不新增方法；支持表单值读取的 Locator 实现本接口后，
// Runner 的 value 断言与 browser_expect 可通过类型断言使用。
type ValueReader interface {
	// Value 返回匹配元素当前值（input/select/textarea/contenteditable 等）；
	// 遵循 Locator 严格模式、句柄重试与错误码语义。
	Value(ctx context.Context) (string, error)
}

// ElementMatch 是一次元素查询的结果摘要（M7，SPEC-076）。
//
// 不含敏感凭据值之外的附加属性；Text/Value 可能包含页面数据，调用方需按
// 外部不可信内容处理，不写入日志/错误消息。
type ElementMatch struct {
	Index          int    `json:"index"`
	Tag            string `json:"tag,omitempty"`
	Text           string `json:"text,omitempty"`
	Value          string `json:"value,omitempty"`
	ID             string `json:"id,omitempty"`
	TestID         string `json:"testid,omitempty"`
	Name           string `json:"name,omitempty"`
	Type           string `json:"type,omitempty"`
	Placeholder    string `json:"placeholder,omitempty"`
	Role           string `json:"role,omitempty"`
	StableSelector string `json:"stable_selector,omitempty"`
	Checked        bool   `json:"checked,omitempty"`
	Visible        bool   `json:"visible,omitempty"`
	Enabled        bool   `json:"enabled,omitempty"`
}

// ElementFinder 是 Page 的可选元素查询扩展（M7，SPEC-076）。
//
// FindAll 按既有选择器语法（CSS/xpath/text/role/label/placeholder/alt/title/
// testid/closed=）返回全部匹配的摘要（最多 limit 条，limit<=0 按默认 50）。
type ElementFinder interface {
	FindAll(ctx context.Context, selector string, limit int) ([]ElementMatch, error)
}
