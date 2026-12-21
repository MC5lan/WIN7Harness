package page

import (
	"context"
	"strings"

	"win7harness/internal/browser/core"
)

var _ core.PermissionManager = (*Context)(nil)

func (c *Context) checkPermissionOpen(op string) error {
	if c == nil {
		return core.NewPermissionFailed(op, "上下文未初始化", nil)
	}
	c.touch()
	c.mu.Lock()
	if c.closed {
		err := c.closedErrorLocked(op)
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()
	return c.engine.requireCapability(op, "设备仿真与权限授予", core.CapabilityEmulation)
}

func permissionCallError(op, method string, err error) error {
	if err == nil {
		return nil
	}
	if core.IsCode(err, core.CodeUnsupported) || core.IsCode(err, core.CodeCanceled) || core.IsCode(err, core.CodeDetached) {
		return err
	}
	return core.NewPermissionFailed(op, "CDP "+method+" 失败", err)
}

// GrantPermissions 显式授予当前 Context 权限（origin 为空表示全部 origin，SPEC-062）。
func (c *Context) GrantPermissions(ctx context.Context, permissions []core.Permission, origin string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("grant_permissions", "", err)
	}
	if err := c.checkPermissionOpen("grant_permissions"); err != nil {
		return err
	}
	names, err := core.PermissionCDPNames(permissions)
	if err != nil {
		return core.NewPermissionFailed("grant_permissions", err.Error(), nil)
	}
	normalizedOrigin, err := core.NormalizePermissionOrigin(origin)
	if err != nil {
		return core.NewPermissionFailed("grant_permissions", "origin 无效: "+err.Error(), nil)
	}
	params := map[string]interface{}{"permissions": names}
	if c.browserContextID != "" {
		params["browserContextId"] = c.browserContextID
	}
	if normalizedOrigin != "" {
		params["origin"] = normalizedOrigin
	}
	if err := c.engine.callBrowser(ctx, "Browser.grantPermissions", params, nil); err != nil {
		return permissionCallError("grant_permissions", "Browser.grantPermissions", err)
	}
	return nil
}

// ResetPermissions 重置当前 Context 权限为默认（SPEC-062）。
func (c *Context) ResetPermissions(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return core.NewCanceled("reset_permissions", "", err)
	}
	if err := c.checkPermissionOpen("reset_permissions"); err != nil {
		return err
	}
	params := c.browserContextParams()
	if err := c.engine.callBrowser(ctx, "Browser.resetPermissions", params, nil); err != nil {
		return permissionCallError("reset_permissions", "Browser.resetPermissions", err)
	}
	return nil
}

// initPermissions 在 Context 创建时按 ContextOptions.Permissions 显式授予（默认拒绝零调用）。
func (c *Context) initPermissions(ctx context.Context, permissions []core.Permission) error {
	if len(permissions) == 0 {
		return nil
	}
	return c.GrantPermissions(ctx, permissions, "")
}

func validatePermissionOptions(opt core.ContextOptions) error {
	if len(opt.Permissions) == 0 {
		return nil
	}
	if _, err := core.PermissionCDPNames(opt.Permissions); err != nil {
		return core.NewPermissionFailed("new_context", strings.TrimSpace(err.Error()), nil)
	}
	return nil
}
