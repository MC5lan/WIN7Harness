package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NetworkPreset 是离线/限速预设档位名（SPEC-054）。
type NetworkPreset string

const (
	// NetworkPresetOffline：完全离线。
	NetworkPresetOffline NetworkPreset = "offline"
	// NetworkPresetSlow3G：慢速 3G（高延迟 + 低速）。
	NetworkPresetSlow3G NetworkPreset = "slow-3g"
	// NetworkPresetFast3G：快速 3G（较低延迟 + 中速）。
	NetworkPresetFast3G NetworkPreset = "fast-3g"
)

// 预设档位数值表（SPEC-054 附录；与 Chromium/Lighthouse 常用口径对齐）：
// latency 毫秒；download/upload 为字节/秒。
var (
	// NetworkConditionsSlow3G：400ms 延迟，400 Kbps 上下行（50 KiB/s）。
	NetworkConditionsSlow3G = NetworkConditions{Latency: 400 * time.Millisecond, DownloadThroughput: 50 * 1024, UploadThroughput: 50 * 1024}
	// NetworkConditionsFast3G：150ms 延迟，1.6 Mbps 下行（200 KiB/s）/ 约 786 Kbps 上行（96 KiB/s）。
	NetworkConditionsFast3G = NetworkConditions{Latency: 150 * time.Millisecond, DownloadThroughput: 200 * 1024, UploadThroughput: 96 * 1024}
	// NetworkConditionsOffline：offline=true，吞吐 0。
	NetworkConditionsOffline = NetworkConditions{Offline: true}
)

// NetworkConditions 是一次离线/限速仿真参数（SPEC-054）。
type NetworkConditions struct {
	// Offline 为 true 时断开网络。
	Offline bool `json:"offline"`
	// Latency 是附加网络延迟；0 表示无额外延迟。
	Latency time.Duration `json:"latency,omitempty"`
	// DownloadThroughput 是下行吞吐上限（字节/秒）；0 表示不限制。
	DownloadThroughput float64 `json:"download_throughput,omitempty"`
	// UploadThroughput 是上行吞吐上限（字节/秒）；0 表示不限制。
	UploadThroughput float64 `json:"upload_throughput,omitempty"`
}

// IsNeutral 报告条件是否等价于恢复默认网络（不离线、无延迟、无吞吐限制）。
func (c NetworkConditions) IsNeutral() bool {
	return !c.Offline && c.Latency <= 0 && c.DownloadThroughput <= 0 && c.UploadThroughput <= 0
}

// Validate 校验延迟与吞吐数值。offline 时不强制吞吐为 0。
func (c NetworkConditions) Validate() error {
	if c.Latency < 0 {
		return errors.New("latency 不能为负数")
	}
	if c.DownloadThroughput < 0 || c.UploadThroughput < 0 {
		return errors.New("download/upload 吞吐不能为负数")
	}
	return nil
}

// NetworkConditionsForPreset 按固定档位名返回预设参数（大小写不敏感）。
func NetworkConditionsForPreset(preset string) (NetworkConditions, error) {
	switch NetworkPreset(strings.ToLower(strings.TrimSpace(preset))) {
	case NetworkPresetOffline:
		return NetworkConditionsOffline, nil
	case NetworkPresetSlow3G:
		return NetworkConditionsSlow3G, nil
	case NetworkPresetFast3G:
		return NetworkConditionsFast3G, nil
	default:
		return NetworkConditions{}, fmt.Errorf("未知限速档位 %q（支持 offline/slow-3g/fast-3g）", preset)
	}
}

// NetworkEmulator 是 M4 SW 控制与离线/限速仿真的可选 Context 扩展接口（SPEC-054）。
//
// 作用域为 BrowserContext（对其下全部现有及后续 session 生效）；只读归属按
// SPEC-049 附录 A：bypass/offline/throttle 与 unregister 拒绝，恢复 neutral 允许。
type NetworkEmulator interface {
	// SetNetworkConditions 应用离线/限速条件（neutral 等价于 ResetNetworkConditions）。
	SetNetworkConditions(ctx context.Context, cond NetworkConditions) error
	// ResetNetworkConditions 恢复默认网络（offline=false、无延迟、无吞吐限制）。
	ResetNetworkConditions(ctx context.Context) error
	// SetBypassServiceWorker 设置 SW bypass（true 绕过 SW；false 恢复默认）。
	SetBypassServiceWorker(ctx context.Context, bypass bool) error
	// UnregisterServiceWorkers 注销指定 scope URL（为空时取当前活动页面 origin 根作用域）。
	UnregisterServiceWorkers(ctx context.Context, scopeURL string) error
}
