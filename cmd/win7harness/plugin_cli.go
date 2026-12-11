package main

import (
	"os"

	"win7harness/internal/core"
	"win7harness/internal/plugin"
)

// runPluginCLI 是 GUI exe 里的插件管理入口；脚本请用控制台版 cmd/pluginctl。
func runPluginCLI(args []string) int {
	return plugin.RunCLI(args, core.Load(), os.Stdout, os.Stderr)
}
