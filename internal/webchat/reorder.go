//go:build windows

package webchat

import (
	"encoding/json"
	"errors"
	"strings"
)

// sessionReorder 保存用户在侧栏拖拽后的会话顺序。
// payload 是同一分组内、按新顺序排列的会话 ID 数组。
// 只写 session-order.json 一个小文件；不重写会话历史，也不改 Updated。
func (b *Backend) sessionReorder(payload string) (map[string]interface{}, error) {
	var ids []string
	if err := json.Unmarshal([]byte(payload), &ids); err != nil {
		return nil, errors.New("会话顺序格式无效")
	}
	if len(ids) > 2000 {
		ids = ids[:2000]
	}
	orders := loadSessionOrders()
	seen := make(map[string]bool, len(ids))
	order := 1
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		orders[id] = order
		order++
	}
	if err := saveSessionOrders(orders); err != nil {
		return nil, err
	}
	st := b.state()
	b.dispatch("sessionsChanged", st["sessions"])
	return st, nil
}
