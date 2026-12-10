// Command pluginchat drives one real-model chat turn through the same agent
// loop and MCP tool registry used by the GUI. It is a Win7 validation helper:
// install/enable the example plugin, configure a model endpoint, send a prompt,
// and verify that the model called the plugin tool and received echo:hi.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/llm"
	"win7harness/internal/mcp"
	"win7harness/internal/plugin"
	"win7harness/internal/policy"
	"win7harness/internal/tools"
)

func main() {
	zipPath := flag.String("zip", "", "plugin ZIP to install")
	id := flag.String("id", "example-echo", "plugin id")
	toolName := flag.String("tool", "echo", "plugin MCP tool name")
	text := flag.String("text", "hi", "tool argument text")
	home := flag.String("home", "", "isolated WIN7HARNESS_HOME")
	baseURL := flag.String("base", "https://api.deepseek.com/v1", "OpenAI-compatible base URL")
	model := flag.String("model", "deepseek-chat", "model id")
	keyEnv := flag.String("key-env", "DEEPSEEK_API_KEY", "environment variable holding the API key")
	timeout := flag.Duration("timeout", 180*time.Second, "overall chat timeout")
	flag.Parse()

	if *zipPath == "" {
		fail("missing -zip")
	}
	key := strings.TrimSpace(os.Getenv(*keyEnv))
	if key == "" {
		fail("missing API key in " + *keyEnv)
	}
	if *home == "" {
		dir, err := os.MkdirTemp("", "win7h-plugin-chat-")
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
	if err := plugin.SetEnabled(cfg, *id, true, save); err != nil {
		fail("enable: " + err.Error())
	}
	defer func() {
		_ = plugin.SetEnabled(cfg, *id, false, save)
		_ = plugin.Uninstall(cfg, *id, save)
	}()
	specs, warnings := plugin.EnabledSpecs(cfg)
	if len(warnings) > 0 || len(specs) != 1 {
		fail(fmt.Sprintf("EnabledSpecs specs=%d warnings=%v", len(specs), warnings))
	}
	statuses := mcp.Boot(specs, "off")
	defer mcp.Shutdown()
	if len(statuses) != 1 || !statuses[0].Alive || statuses[0].Tools < 1 {
		fail(fmt.Sprintf("MCP status: %+v", statuses))
	}
	fullTool := "mcp_plugin_" + *id + "_" + *toolName
	if _, ok := tools.Find(fullTool); !ok {
		fail("tool not registered: " + fullTool)
	}
	pass("mcp tool registered: " + fullTool)

	client := llm.New(*baseURL, key, *model, 120*time.Second)
	e := agent.New(client, *model, work)
	e.Policy = policy.NewPolicy(policy.PermAuto, nil, nil, nil, nil)
	e.Confirm = func(string, string) bool { return true }
	e.ToolProfile = "full"
	e.MaxToolRounds = 6
	e.ContextWindow = 128000

	var mu sync.Mutex
	var events []agent.Event
	done := make(chan struct{}, 1)
	e.Emit = func(ev agent.Event) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		switch ev.Kind {
		case "tool_start":
			fmt.Println("EVENT tool_start", ev.Name, ev.Args)
		case "tool_end":
			fmt.Println("EVENT tool_end", ev.Name, "err=", ev.Err, "text=", ev.Text)
		case "error":
			fmt.Println("EVENT error", ev.Text)
		}
	}
	e.OnRunDone = func() {
		select {
		case done <- struct{}{}:
		default:
		}
	}

	prompt := fmt.Sprintf("Use the tool %s exactly once with arguments {\"text\":%q}. "+
		"After the tool result, reply with the tool output verbatim and nothing else. "+
		"Do not call any other tool.", fullTool, *text)
	pass("prompt: " + prompt)
	e.Send(prompt)

	select {
	case <-done:
	case <-time.After(*timeout):
		e.Stop()
		fail("chat timed out")
	}

	mu.Lock()
	snapshot := append([]agent.Event(nil), events...)
	mu.Unlock()
	hist := e.History()
	foundCall := false
	foundResult := false
	for _, m := range hist {
		for _, tc := range m.ToolCalls {
			if tc.Function.Name == fullTool {
				foundCall = true
				fmt.Println("HISTORY tool_call", tc.Function.Name, tc.Function.Arguments)
			}
		}
		if m.Role == "tool" && m.Name == fullTool {
			fmt.Println("HISTORY tool_result", m.Content)
			if strings.Contains(m.Content, "echo:"+*text) {
				foundResult = true
			}
		}
	}
	for _, ev := range snapshot {
		if ev.Kind == "tool_end" && ev.Name == fullTool && !ev.Err && strings.Contains(ev.Text, "echo:"+*text) {
			foundResult = true
		}
	}
	if !foundCall {
		fail("model did not call " + fullTool)
	}
	pass("model tool_call " + fullTool)
	if !foundResult {
		fail("plugin tool result echo:" + *text + " not observed")
	}
	pass("tool result echo:" + *text)
	fmt.Println("PASS real-model plugin chat")
}

func pass(msg string) { fmt.Println("PASS", msg) }

func fail(msg string) {
	fmt.Println("FAIL", msg)
	os.Exit(1)
}
