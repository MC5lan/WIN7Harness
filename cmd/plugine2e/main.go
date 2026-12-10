// Command plugine2e runs the plugin lifecycle without the GUI/model:
// install → enable → MCP tool call → optional upgrade/rollback → disable → uninstall.
// It is used by the Win7 VM validation checklist.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"win7harness/internal/core"
	"win7harness/internal/mcp"
	"win7harness/internal/plugin"
	"win7harness/internal/tools"
)

func main() {
	zipPath := flag.String("zip", "", "v1 plugin ZIP")
	upgradeZip := flag.String("upgrade-zip", "", "optional v2 plugin ZIP")
	id := flag.String("id", "example-echo", "plugin id")
	toolName := flag.String("tool", "echo", "MCP tool name")
	text := flag.String("text", "hi", "echo text")
	home := flag.String("home", "", "isolated WIN7HARNESS_HOME")
	flag.Parse()
	if *zipPath == "" {
		fail("missing -zip")
	}
	if *home == "" {
		dir, err := os.MkdirTemp("", "win7h-plugin-e2e-")
		if err != nil {
			fail(err.Error())
		}
		*home = dir
	}
	if err := os.Setenv("WIN7HARNESS_HOME", *home); err != nil {
		fail(err.Error())
	}
	work := filepath.Join(*home, "workspace")
	if err := os.MkdirAll(work, 0o755); err != nil {
		fail(err.Error())
	}
	cfg := &core.Config{Version: core.Version, WorkDir: work}
	save := func(c *core.Config) error { return c.Save() }
	if err := cfg.Save(); err != nil {
		fail("save config: " + err.Error())
	}

	if _, err := plugin.InstallLocal(*zipPath, cfg, save); err != nil {
		fail("install: " + err.Error())
	}
	pass("install")
	if err := plugin.SetEnabled(cfg, *id, true, save); err != nil {
		fail("enable: " + err.Error())
	}
	pass("enable")
	callTool(cfg, *id, *toolName, *text, "v1")
	if *upgradeZip != "" {
		if _, err := plugin.UpgradeLocalWithOptions(*upgradeZip, plugin.InstallOptions{
			Source: "local", RequireSignature: true,
		}, cfg, save); err != nil {
			fail("upgrade: " + err.Error())
		}
		pass("upgrade")
		callTool(cfg, *id, *toolName, *text, "v2")
		if _, err := plugin.Rollback(cfg, *id, save); err != nil {
			fail("rollback: " + err.Error())
		}
		pass("rollback")
		callTool(cfg, *id, *toolName, *text, "rolled-back")
	}
	mcp.Shutdown()
	if err := plugin.SetEnabled(cfg, *id, false, save); err != nil {
		fail("disable: " + err.Error())
	}
	pass("disable")
	if err := plugin.Uninstall(cfg, *id, save); err != nil {
		fail("uninstall: " + err.Error())
	}
	if _, err := os.Stat(plugin.PluginDir(*id)); err == nil {
		fail("plugin dir still exists after uninstall")
	}
	pass("uninstall")
	fmt.Println("PASS plugin lifecycle")
}

func callTool(cfg *core.Config, id, toolName, text, label string) {
	specs, warnings := plugin.EnabledSpecs(cfg)
	if len(warnings) > 0 {
		fail(fmt.Sprintf("%s EnabledSpecs warnings: %v", label, warnings))
	}
	if len(specs) != 1 {
		fail(fmt.Sprintf("%s EnabledSpecs count=%d", label, len(specs)))
	}
	mcp.Shutdown()
	statuses := mcp.Boot(specs, "off")
	if len(statuses) != 1 || !statuses[0].Alive || statuses[0].Tools < 1 {
		mcp.Shutdown()
		fail(fmt.Sprintf("%s MCP status: %+v", label, statuses))
	}
	name := "mcp_plugin_" + id + "_" + toolName
	tool, ok := tools.Find(name)
	if !ok {
		mcp.Shutdown()
		fail(fmt.Sprintf("%s tool %s not registered", label, name))
	}
	res, err := tool.Run(nil, map[string]interface{}{"text": text})
	if err != nil {
		mcp.Shutdown()
		fail(fmt.Sprintf("%s tool call: %v", label, err))
	}
	want := "echo:" + text
	if res.Output != want {
		mcp.Shutdown()
		fail(fmt.Sprintf("%s tool output=%q want %q", label, res.Output, want))
	}
	pass(label + " tool " + want)
}

func pass(msg string) { fmt.Println("PASS", msg) }

func fail(msg string) {
	fmt.Println("FAIL", msg)
	os.Exit(1)
}
