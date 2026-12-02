package tools

import "context"

// baseContext 返回工具可用的父上下文：未注入时退回 Background。
// 所有网络/子进程类工具都应从这里派生，Stop 才能真正中断。
func baseContext(ctx *Context) context.Context {
	if ctx != nil && ctx.Ctx != nil {
		return ctx.Ctx
	}
	return context.Background()
}
