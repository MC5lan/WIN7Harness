// Command pluginctl is the console-subsystem plugin manager.
// Scripts should use this instead of the GUI-subsystem win7harness.exe,
// because shells do not reliably wait for GUI processes.
package main

import (
	"os"

	"win7harness/internal/core"
	"win7harness/internal/plugin"
)

func main() {
	os.Exit(plugin.RunCLI(os.Args[1:], core.Load(), os.Stdout, os.Stderr))
}
