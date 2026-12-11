// Command marketprobe fetches and verifies a plugin index with the same
// client/TLS/cache stack as the app. Used by Win7 validation when public DNS
// is unreliable (e.g. a local HTTP mirror via VirtualBox NAT 10.0.2.2).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/plugin"
)

func main() {
	url := flag.String("url", "", "index.json URL")
	keysFile := flag.String("keys", "", "trusted keys file, one key_id=BASE64 per line")
	home := flag.String("home", "", "isolated WIN7HARNESS_HOME")
	timeout := flag.Duration("timeout", 20*time.Second, "fetch timeout")
	offline := flag.Bool("offline", false, "force offline mode (use verified cache)")
	flag.Parse()
	if *url == "" {
		fmt.Println("FAIL missing -url")
		os.Exit(2)
	}
	if *home != "" {
		if err := os.Setenv("WIN7HARNESS_HOME", *home); err != nil {
			fmt.Println("FAIL", err)
			os.Exit(1)
		}
	}
	keys := map[string]string{}
	if *keysFile != "" {
		raw, err := os.ReadFile(*keysFile)
		if err != nil {
			fmt.Println("FAIL read keys:", err)
			os.Exit(1)
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			id, pub, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(pub) == "" {
				fmt.Println("FAIL bad key line:", line)
				os.Exit(1)
			}
			keys[strings.TrimSpace(id)] = strings.TrimSpace(pub)
		}
	}
	cfg := core.Load()
	if *offline {
		cfg.OfflineMode = true
	}
	opts := plugin.DefaultIndexOptions()
	opts.URL = *url
	opts.Keys = keys
	opts.Timeout = *timeout
	idx, st, err := plugin.FetchIndex(context.Background(), cfg, opts)
	if err != nil {
		fmt.Println("FAIL", err)
		os.Exit(1)
	}
	count := 0
	if idx != nil {
		count = len(idx.Plugins)
	}
	fmt.Printf("OK verified=%v key_id=%s count=%d from_cache=%v offline=%v plugins=%d\n",
		st.Verified, st.KeyID, st.Count, st.FromCache, st.Offline, count)
}
