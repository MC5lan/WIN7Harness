//go:build windows

package webchat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"time"

	"win7harness/internal/core"
)

// localPageServer 在 127.0.0.1 的随机端口上提供主界面 HTML。
//
// WebView2 的 SetHtml/NavigateToString 页面 origin 为 null（about:blank），
// 不属于安全上下文，Chromium 会隐藏 navigator.mediaDevices/getUserMedia，
// 导致语音输入始终提示“当前环境不支持麦克风”。http://127.0.0.1 被 Chromium
// 视为可信来源，改用本地回环页面后麦克风与 localStorage 才能正常工作。
// 路径带一次性随机 token，其他本地页面无法猜到地址。
type localPageServer struct {
	ln   net.Listener
	srv  *http.Server
	base string
}

func startLocalPageServer(html string) (*localPageServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token := randomPageToken()
	basePath := "/" + token + "/"
	s := &localPageServer{
		ln:   ln,
		base: "http://" + ln.Addr().String() + basePath,
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case basePath, basePath + "index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(html))
			}
		case basePath + "favicon.ico":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	s.srv = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	core.SafeGo("webchat:local-page-server", func() {
		if err := s.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			core.Logf("webchat: 本地页面服务退出：%v", err)
		}
	})
	return s, nil
}

func (s *localPageServer) URL() string {
	if s == nil {
		return ""
	}
	return s.base
}

func (s *localPageServer) Close() {
	if s == nil {
		return
	}
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = s.srv.Shutdown(ctx)
		cancel()
	}
	_ = s.ln.Close()
}

func randomPageToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err == nil {
		return hex.EncodeToString(b)
	}
	return strconv.FormatInt(time.Now().UnixNano(), 16)
}
