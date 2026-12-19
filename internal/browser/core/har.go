package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// HARVersion 是本项目生成的 HAR 版本（HAR 1.2，SPEC-051）。
	HARVersion = "1.2"
	// DefaultHARMaxEntries 是单次录制的默认 entries 上限（SPEC-051，超限丢最旧并计数告警）。
	DefaultHARMaxEntries = 5000
	// HARBodyLimitBytes 是单条响应体的默认采集上限（1 MiB，超限截断并记 _w7hTruncated）。
	HARBodyLimitBytes = 1 << 20
	// HARCreatorName 写入 log.creator.name。
	HARCreatorName = "win7harness"
	// HARCreatorVersion 写入 log.creator.version。
	HARCreatorVersion = "1.0"
)

// HAROptions 是单次 HAR 录制的参数（SPEC-051）。
//
// 零值是合法默认：entries 上限 5000，默认采集响应体。
type HAROptions struct {
	// MaxEntries 是单次录制保留的 entries 上限；<=0 使用默认 5000。
	MaxEntries int `json:"max_entries,omitempty"`
	// SkipBodies 为 true 时不抓取响应体（默认 false：响应体默认采集）。
	SkipBodies bool `json:"skip_bodies,omitempty"`
}

// Normalize 补齐默认值并校验输入约束，返回可直接使用的副本。
func (o HAROptions) Normalize() (HAROptions, error) {
	if o.MaxEntries < 0 {
		return HAROptions{}, errors.New("HAR MaxEntries 不能为负数")
	}
	if o.MaxEntries == 0 {
		o.MaxEntries = DefaultHARMaxEntries
	}
	return o, nil
}

// Validate 报告选项是否满足规范化约束。
func (o HAROptions) Validate() error {
	_, err := o.Normalize()
	return err
}

// HARExportOptions 是 HAR 导出落盘的参数。
type HARExportOptions struct {
	// Path 是白名单目录内的输出路径；相对路径相对主白名单根解析（SPEC-042 门禁）。
	Path string `json:"path"`
	// FrameID 仅用于审计归因，为空时使用页面主 frame。
	FrameID string `json:"frame_id,omitempty"`
}

// Normalize 校验导出路径输入。
func (o HARExportOptions) Normalize() (HARExportOptions, error) {
	if strings.TrimSpace(o.Path) == "" {
		return HARExportOptions{}, errors.New("HAR 导出路径不能为空")
	}
	if strings.ContainsRune(o.Path, 0) {
		return HARExportOptions{}, errors.New("HAR 导出路径包含非法空字符")
	}
	return o, nil
}

// HARSummary 是一次 HAR 录制的统计摘要。
type HARSummary struct {
	// Entries 是最终写入 HAR 的条目数（与 log.entries 一致）。
	Entries int `json:"entries"`
	// Pages 是写入 HAR 的页面数（与 log.pages 一致）。
	Pages int `json:"pages"`
	// DroppedEvents 是事件队列（有界缓冲）满时丢弃的最旧事件数。
	DroppedEvents int64 `json:"dropped_events"`
	// DroppedEntries 是 entries 达上限后丢弃的最旧条目数。
	DroppedEntries int64 `json:"dropped_entries"`
	// TruncatedBodies 是因超过 1 MiB 上限被截断的响应体条数。
	TruncatedBodies int64 `json:"truncated_bodies"`
	// BodyErrors 是响应体抓取失败（含 No data found）的条数。
	BodyErrors int64 `json:"body_errors"`
}

// HARResult 是落盘并校验完成的 HAR 产物记录。
type HARResult struct {
	Path     string         `json:"path"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256"`
	Artifact ArtifactRecord `json:"artifact"`
	Summary  HARSummary     `json:"summary"`
}

// Validate 校验 HAR 结果字段与统一产物记录的一致性。
func (r HARResult) Validate() error {
	if r.Size <= 0 {
		return errors.New("HAR 字节数必须大于 0")
	}
	if r.Summary.Entries < 0 || r.Summary.Pages < 0 {
		return errors.New("HAR 统计不能为负数")
	}
	if err := r.Artifact.Validate(); err != nil {
		return fmt.Errorf("HAR 产物记录无效: %w", err)
	}
	artifact, err := NewFileArtifact(ArtifactHAR, r.Path, r.Size, r.SHA256)
	if err != nil {
		return err
	}
	if r.SHA256 != artifact.SHA256 {
		return errors.New("HAR SHA256 必须是统一的小写十六进制字符串")
	}
	if r.Artifact != artifact {
		return errors.New("HAR 结果与产物记录不一致")
	}
	return nil
}

// HARRecorder 是 M4 HAR 采集与导出的可选 Page 扩展接口（SPEC-051）。
//
// 保持既有 Page 接口签名不变：调用方对 core.Page 做类型断言后使用。
type HARRecorder interface {
	// StartHAR 显式开始录制当前 page（root session + 全部 OOPIF session）。
	StartHAR(ctx context.Context, opt HAROptions) error
	// StopHAR 结束录制并返回统计摘要；未 start 即 stop 返回结构化错误。
	StopHAR(ctx context.Context) (HARSummary, error)
	// ExportHAR 将最近一次（或进行中的）录制校验后经白名单落盘并写审计。
	ExportHAR(ctx context.Context, opt HARExportOptions) (HARResult, error)
}

// HAR 是 HAR 1.2 文档根。
type HAR struct {
	Log HARLog `json:"log"`
}

// HARLog 是 HAR 1.2 的 log 对象。
type HARLog struct {
	Version string     `json:"version"`
	Creator HARCreator `json:"creator"`
	Pages   []HARPage  `json:"pages"`
	Entries []HAREntry `json:"entries"`
}

// HARCreator 标识生成工具。
type HARCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// HARPage 是一次录制的页面。
type HARPage struct {
	StartedDateTime string         `json:"startedDateTime"`
	ID              string         `json:"id"`
	Title           string         `json:"title"`
	PageTimings     HARPageTimings `json:"pageTimings"`
}

// HARPageTimings 是页面级 timings；未知项按 HAR 惯例记 -1。
type HARPageTimings struct {
	OnContentLoad float64 `json:"onContentLoad"`
	OnLoad        float64 `json:"onLoad"`
}

// HAREntry 是单个请求/响应（或重定向跳）的条目。
type HAREntry struct {
	PageRef         string      `json:"pageref"`
	StartedDateTime string      `json:"startedDateTime"`
	Time            float64     `json:"time"`
	Request         HARRequest  `json:"request"`
	Response        HARResponse `json:"response"`
	Cache           HARCache    `json:"cache"`
	Timings         HARTimings  `json:"timings"`
	ServerIPAddress string      `json:"serverIPAddress,omitempty"`
	ResourceType    string      `json:"_resourceType,omitempty"`
	FrameID         string      `json:"_w7hFrameId,omitempty"`
	RedirectFrom    string      `json:"_w7hRedirectFrom,omitempty"`
	Truncated       bool        `json:"_w7hTruncated,omitempty"`
	OriginalSize    int64       `json:"_w7hOriginalSize,omitempty"`
	BodyError       string      `json:"_w7hBodyError,omitempty"`
	ErrorText       string      `json:"_w7hError,omitempty"`
}

// HARRequest 是条目的请求部分。
type HARRequest struct {
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	HTTPVersion string         `json:"httpVersion"`
	Cookies     []HARCookie    `json:"cookies"`
	Headers     []HARNameValue `json:"headers"`
	QueryString []HARNameValue `json:"queryString"`
	PostData    *HARPostData   `json:"postData,omitempty"`
	HeadersSize int64          `json:"headersSize"`
	BodySize    int64          `json:"bodySize"`
}

// HARNameValue 是 header/query 键值对。
type HARNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// HARCookie 是 cookie 条目。
type HARCookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Path     string `json:"path,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Expires  string `json:"expires,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
}

// HARPostData 是请求体。
type HARPostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

// HARResponse 是条目的响应部分。
type HARResponse struct {
	Status      int            `json:"status"`
	StatusText  string         `json:"statusText"`
	HTTPVersion string         `json:"httpVersion"`
	Cookies     []HARCookie    `json:"cookies"`
	Headers     []HARNameValue `json:"headers"`
	Content     HARContent     `json:"content"`
	RedirectURL string         `json:"redirectURL"`
	HeadersSize int64          `json:"headersSize"`
	BodySize    int64          `json:"bodySize"`
}

// HARContent 是响应体内容。
type HARContent struct {
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

// HARCache 是缓存信息（本实现不采集，保留空对象满足 HAR 1.2 结构）。
type HARCache struct{}

// HARTimings 是条目 timings（毫秒）；未知项按 HAR 惯例记 -1。
type HARTimings struct {
	Blocked float64 `json:"blocked"`
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
	SSL     float64 `json:"ssl"`
}

// Validate 校验 HAR 文档结构：必填字段、数值类型与取值范围。
func (h HAR) Validate() error {
	if h.Log.Version != HARVersion {
		return fmt.Errorf("HAR 版本必须为 %s，实际 %q", HARVersion, h.Log.Version)
	}
	if strings.TrimSpace(h.Log.Creator.Name) == "" {
		return errors.New("HAR log.creator.name 不能为空")
	}
	if h.Log.Pages == nil {
		return errors.New("HAR log.pages 不能为 null")
	}
	if h.Log.Entries == nil {
		return errors.New("HAR log.entries 不能为 null")
	}
	if len(h.Log.Pages) == 0 && len(h.Log.Entries) > 0 {
		return errors.New("HAR 有条目时 log.pages 不能为空")
	}
	pageIDs := make(map[string]bool, len(h.Log.Pages))
	for i, p := range h.Log.Pages {
		if strings.TrimSpace(p.ID) == "" {
			return fmt.Errorf("HAR log.pages[%d].id 不能为空", i)
		}
		if pageIDs[p.ID] {
			return fmt.Errorf("HAR log.pages[%d].id 重复: %s", i, p.ID)
		}
		pageIDs[p.ID] = true
		if _, err := time.Parse(time.RFC3339Nano, p.StartedDateTime); err != nil {
			return fmt.Errorf("HAR log.pages[%d].startedDateTime 不是合法时间: %w", i, err)
		}
		if !finiteHARNumber(p.PageTimings.OnContentLoad) || !finiteHARNumber(p.PageTimings.OnLoad) {
			return fmt.Errorf("HAR log.pages[%d].pageTimings 含非法数值", i)
		}
	}
	for i, e := range h.Log.Entries {
		if err := validateHAREntry(e, pageIDs); err != nil {
			return fmt.Errorf("HAR log.entries[%d]: %w", i, err)
		}
	}
	return nil
}

func validateHAREntry(e HAREntry, pageIDs map[string]bool) error {
	if strings.TrimSpace(e.PageRef) == "" {
		return errors.New("pageref 不能为空")
	}
	if len(pageIDs) > 0 && !pageIDs[e.PageRef] {
		return fmt.Errorf("pageref %q 未出现在 log.pages", e.PageRef)
	}
	if _, err := time.Parse(time.RFC3339Nano, e.StartedDateTime); err != nil {
		return fmt.Errorf("startedDateTime 不是合法时间: %w", err)
	}
	if !finiteHARNumber(e.Time) || e.Time < 0 {
		return errors.New("time 必须为非负有限数值")
	}
	if strings.TrimSpace(e.Request.Method) == "" {
		return errors.New("request.method 不能为空")
	}
	if strings.TrimSpace(e.Request.URL) == "" {
		return errors.New("request.url 不能为空")
	}
	if e.Request.Headers == nil || e.Request.QueryString == nil || e.Request.Cookies == nil {
		return errors.New("request 的 headers/queryString/cookies 不能为 null")
	}
	if e.Request.HeadersSize < -1 || e.Request.BodySize < -1 {
		return errors.New("request headersSize/bodySize 不能小于 -1")
	}
	if e.Response.Headers == nil || e.Response.Cookies == nil {
		return errors.New("response 的 headers/cookies 不能为 null")
	}
	if e.Response.Status < 0 || e.Response.Status > 999 {
		return fmt.Errorf("response.status 超出范围: %d", e.Response.Status)
	}
	if e.Response.HeadersSize < -1 || e.Response.BodySize < -1 {
		return errors.New("response headersSize/bodySize 不能小于 -1")
	}
	if e.Response.Content.Size < 0 {
		return errors.New("response.content.size 不能为负")
	}
	if e.Response.Content.Encoding != "" && e.Response.Content.Encoding != "base64" {
		return fmt.Errorf("response.content.encoding 只支持 base64，实际 %q", e.Response.Content.Encoding)
	}
	if e.Truncated && e.OriginalSize <= 0 {
		return errors.New("_w7hTruncated 条目必须带正的 _w7hOriginalSize")
	}
	for name, v := range map[string]float64{
		"blocked": e.Timings.Blocked,
		"dns":     e.Timings.DNS,
		"connect": e.Timings.Connect,
		"send":    e.Timings.Send,
		"wait":    e.Timings.Wait,
		"receive": e.Timings.Receive,
		"ssl":     e.Timings.SSL,
	} {
		if !finiteHARNumber(v) || v < -1 {
			return fmt.Errorf("timings.%s 必须为 >=-1 的有限数值", name)
		}
	}
	if e.Timings.Send < 0 || e.Timings.Wait < 0 || e.Timings.Receive < 0 {
		return errors.New("timings.send/wait/receive 不能为负")
	}
	return nil
}

func finiteHARNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// ValidateHAR 校验序列化后的 HAR JSON（必填字段、数值类型）并与录制摘要核对条目数。
func ValidateHAR(data []byte, summary HARSummary) error {
	if len(data) == 0 {
		return errors.New("HAR 数据为空")
	}
	var doc HAR
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("HAR JSON 解析失败: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return err
	}
	if len(doc.Log.Entries) != summary.Entries {
		return fmt.Errorf("HAR 条目数 %d 与采集记录 %d 不一致", len(doc.Log.Entries), summary.Entries)
	}
	if len(doc.Log.Pages) != summary.Pages {
		return fmt.Errorf("HAR 页面数 %d 与采集记录 %d 不一致", len(doc.Log.Pages), summary.Pages)
	}
	return nil
}
