//go:build !windows

package tools

import "fmt"

func runDesktopScreenshot(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_screenshot 仅支持 Windows")
}

func runDesktopMouse(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_mouse 仅支持 Windows")
}

func runDesktopWindow(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_window 仅支持 Windows")
}

func runDesktopClipboard(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_clipboard 仅支持 Windows")
}

func runDesktopUIA(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_uia 仅支持 Windows")
}

func runDesktopBatch(ctx *Context, args map[string]interface{}) (Result, error) {
	return Result{}, fmt.Errorf("desktop_batch 仅支持 Windows")
}
