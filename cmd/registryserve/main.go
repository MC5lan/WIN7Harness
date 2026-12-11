// Command registryserve runs the minimal official plugin registry backend.
// Index signing stays offline: approved packages are published to the download
// directory and recorded in pending.json; run cmd/registryadmin to sign.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"win7harness/internal/registryservice"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8092", "监听地址")
	dataDir := flag.String("data", "registry-data", "数据库、隔离区、审计数据目录")
	publicDir := flag.String("public", "registry", "公开索引与插件目录")
	publicURL := flag.String("public-url", "", "公开下载根地址（写入 pending.json）")
	adminToken := flag.String("admin-token", "", "开发/维护者 Bearer token（生产请用 OAuth）")
	maintainers := flag.String("maintainers", "", "逗号分隔的 GitHub 维护者登录名")
	githubID := flag.String("github-client-id", "", "GitHub OAuth Client ID")
	githubSecret := flag.String("github-client-secret", "", "GitHub OAuth Client Secret")
	baseURL := flag.String("base-url", "http://127.0.0.1:8092", "对外访问根地址（OAuth 回调）")
	rateLimit := flag.Int("rate-limit", 120, "每个 IP 每分钟请求上限；0 关闭")
	flag.Parse()

	var list []string
	for _, m := range strings.Split(*maintainers, ",") {
		if m = strings.TrimSpace(m); m != "" {
			list = append(list, m)
		}
	}
	svc, err := registryservice.New(registryservice.Options{
		DataDir: *dataDir, PublicDir: *publicDir, PublicURL: *publicURL,
		AdminToken: *adminToken, Maintainers: list,
		GitHubID: *githubID, GitHubSecret: *githubSecret, BaseURL: *baseURL,
		RateLimit: *rateLimit,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer svc.Close()
	srv := &http.Server{
		Addr:              *addr,
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
	}
	log.Printf("registry service on http://%s (public=%s data=%s)", *addr, *publicDir, *dataDir)
	log.Fatal(srv.ListenAndServe())
}
