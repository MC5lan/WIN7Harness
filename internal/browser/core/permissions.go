package core

import (
	"context"
	"fmt"
	"strings"
)

// PermissionManager 是 Context 级权限授予/重置的可选扩展接口（SPEC-062，M5-11）。
type PermissionManager interface {
	GrantPermissions(ctx context.Context, permissions []Permission, origin string) error
	ResetPermissions(ctx context.Context) error
}

// 常用权限名常量。
const (
	PermissionGeolocation    Permission = "geolocation"
	PermissionNotifications  Permission = "notifications"
	PermissionClipboardRead  Permission = "clipboard-read"
	PermissionClipboardWrite Permission = "clipboard-write"
)

var permissionCDPNames = map[string]string{
	string(PermissionGeolocation):    "geolocation",
	string(PermissionNotifications):  "notifications",
	string(PermissionClipboardRead):  "clipboardReadWrite",
	string(PermissionClipboardWrite): "clipboardSanitizedWrite",
}

// PermissionCDPNames 将核心权限名映射为 Chromium 109 Browser.PermissionType 列表（去重保序）。
func PermissionCDPNames(permissions []Permission) ([]string, error) {
	if len(permissions) == 0 {
		return nil, fmt.Errorf("permissions 不能为空")
	}
	out := make([]string, 0, len(permissions))
	seen := map[string]bool{}
	for _, p := range permissions {
		key := strings.ToLower(strings.TrimSpace(string(p)))
		cdp, ok := permissionCDPNames[key]
		if !ok {
			return nil, fmt.Errorf("不支持的权限名 %q（支持 geolocation/notifications/clipboard-read/clipboard-write）", p)
		}
		if seen[cdp] {
			continue
		}
		seen[cdp] = true
		out = append(out, cdp)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("permissions 不能为空")
	}
	return out, nil
}

// NormalizePermissionOrigin 规范化可选 origin；空串表示作用于 Context 全部 origin。
func NormalizePermissionOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	origin, err := NormalizeOrigin(trimmed)
	if err != nil {
		return "", err
	}
	return origin, nil
}
