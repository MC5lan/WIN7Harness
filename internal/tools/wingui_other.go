//go:build !windows

package tools

import "fmt"

func runWindowList(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("window_list 仅支持 Windows")
}

func runSendKeys(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("send_keys 仅支持 Windows")
}
