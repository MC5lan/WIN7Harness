//go:build windows

package webchat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

// 手动会话排序单独存一个小文件，避免拖拽时重写整份会话历史。
// 结构：sessionID -> 组内序号（从 1 开始；0/缺失表示未手动排序）。
type sessionOrderFile struct {
	Version int            `json:"version"`
	Orders  map[string]int `json:"orders,omitempty"`
}

const sessionOrderVersion = 1

func sessionOrderPath() string {
	return filepath.Join(core.LocalDataDir(), "session-order.json")
}

func loadSessionOrders() map[string]int {
	f := sessionOrderFile{Version: sessionOrderVersion}
	data, err := os.ReadFile(sessionOrderPath())
	if err == nil {
		if json.Unmarshal(data, &f) != nil {
			core.Logf("webchat: 会话排序文件解析失败，已忽略")
			return map[string]int{}
		}
	}
	out := make(map[string]int, len(f.Orders))
	for id, order := range f.Orders {
		id = strings.TrimSpace(id)
		if id != "" && order > 0 {
			out[id] = order
		}
	}
	return out
}

func saveSessionOrders(orders map[string]int) error {
	if orders == nil {
		orders = map[string]int{}
	}
	f := sessionOrderFile{Version: sessionOrderVersion, Orders: orders}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(sessionOrderPath(), data, 0o600)
}

// removeSessionOrder 在会话删除/换分组时清掉旧序号，避免新分组里位置错乱。
func removeSessionOrder(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	orders := loadSessionOrders()
	if _, ok := orders[id]; !ok {
		return
	}
	delete(orders, id)
	if err := saveSessionOrders(orders); err != nil {
		core.Logf("webchat: 清理会话排序失败 id=%s：%v", id, err)
	}
}
