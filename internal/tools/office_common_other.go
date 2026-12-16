//go:build !windows

package tools

import (
	"fmt"
	"time"
)

func runOfficeScript(_ *Context, _ string, _ interface{}, _ time.Duration) (string, error) {
	return "", fmt.Errorf("Word / Visio 本机 COM 自动化仅支持 Windows")
}
