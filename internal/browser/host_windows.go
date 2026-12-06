//go:build windows

package browser

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	webview2 "github.com/jchv/go-webview2"

	"win7harness/internal/win32"
)

const webview2RuntimeVersion = "109.0.1518.78"

// RunHostCLI 运行独立的 WebView2 浏览器宿主子进程（--browser-host）。
// 用于隔离主 UI 与自动化/登录会话，避免主界面加载外部网页。
func RunHostCLI(args []string) int {
	fs := flag.NewFlagSet("browser-host", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := fs.Int("port", 0, "CDP port")
	profile := fs.String("profile", "", "user data dir")
	runtimeDir := fs.String("runtime", "", "webview2 runtime dir")
	initialURL := fs.String("url", "", "initial url")
	visible := fs.Bool("visible", false, "show visible login window")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(os.Stderr, "browser-host 参数错误: %v\n", err)
		return 2
	}

	rt := strings.TrimSpace(*runtimeDir)
	if rt == "" {
		var err error
		rt, err = ResolveWebView2Runtime()
		if err != nil {
			fmt.Fprintf(os.Stderr, "找不到 WebView2 运行时: %v\n", err)
			return 1
		}
	}

	dataPath := strings.TrimSpace(*profile)
	if dataPath == "" {
		dataPath = filepath.Join(os.TempDir(), "win7harness-browser-profile")
	}
	_ = os.MkdirAll(dataPath, 0o755)

	if *port > 0 {
		extra := fmt.Sprintf("--remote-debugging-port=%d --remote-debugging-address=127.0.0.1", *port)
		if prev := strings.TrimSpace(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")); prev != "" {
			extra = prev + " " + extra
		}
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", extra)
	}

	win32.CoInit()
	defer win32.CoUninit()

	title := "WIN7 Harness 后台浏览器"
	var wWidth, wHeight uint = 1280, 860
	center := false
	if *visible {
		title = "WIN7 Harness 内网登录浏览器（登录完成后关闭窗口即可）"
		wWidth, wHeight = 1200, 820
		center = true
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:                   *visible,
		AutoFocus:               *visible,
		DataPath:                dataPath,
		BrowserExecutableFolder: rt,
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  wWidth,
			Height: wHeight,
			Center: center,
		},
	})
	if w == nil {
		fmt.Fprintln(os.Stderr, "WebView2 浏览器宿主创建失败")
		return 1
	}
	defer w.Destroy()

	if !*visible {
		if h := win32.HWND(uintptr(w.Window())); h != 0 {
			win32.ShowWindowAsync(h, 0) // SW_HIDE
		}
	}

	// 父进程关闭 stdin 管道或意外退出时，自动关闭宿主窗口释放资源。
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		w.Dispatch(func() { w.Terminate() })
	}()

	targetURL := strings.TrimSpace(*initialURL)
	if targetURL != "" {
		w.Navigate(targetURL)
	} else if *visible {
		w.SetHtml(loginLandingHTML)
	} else {
		w.Navigate("about:blank")
	}

	w.Run()
	return 0
}

// ResolveWebView2Runtime 查找随包 WebView2 Fixed 109 运行时目录。
func ResolveWebView2Runtime() (string, error) {
	if v := strings.TrimSpace(os.Getenv("WIN7H_WEBVIEW2_RUNTIME")); v != "" {
		if abs, err := filepath.Abs(v); err == nil && hasWebView2Exe(abs) {
			return abs, nil
		}
		return "", fmt.Errorf("WIN7H_WEBVIEW2_RUNTIME 无效: %s", v)
	}
	arch := "x64"
	if runtime.GOARCH == "386" {
		arch = "x86"
	}
	exeDir := "."
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	candidates := []string{
		filepath.Join(exeDir, "WebView2", webview2RuntimeVersion, arch),
		filepath.Join("third_party", "webview2", "runtime", webview2RuntimeVersion, arch),
		filepath.Join(exeDir, "..", "third_party", "webview2", "runtime", webview2RuntimeVersion, arch),
	}
	for _, p := range candidates {
		if abs, err := filepath.Abs(p); err == nil && hasWebView2Exe(abs) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("未找到 WebView2 %s (%s)", webview2RuntimeVersion, arch)
}

func hasWebView2Exe(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "msedgewebview2.exe"))
	return err == nil && !st.IsDir()
}

const loginLandingHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>内网登录引导</title>
<style>
  body{font-family:"Microsoft YaHei UI",sans-serif;background:#f5f7fa;color:#1f2937;margin:0;padding:48px 24px;}
  .card{max-width:640px;margin:0 auto;background:#fff;border:1px solid #e5e7eb;border-radius:10px;padding:28px;box-shadow:0 4px 16px rgba(0,0,0,.06);}
  h2{margin:0 0 10px;font-size:20px;}
  p{margin:0 0 18px;color:#4b5563;line-height:1.6;font-size:14px;}
  form{display:flex;gap:10px;}
  input{flex:1;padding:10px 12px;border:1px solid #d1d5db;border-radius:6px;font-size:14px;}
  button{padding:10px 18px;border:none;border-radius:6px;background:#2563eb;color:#fff;font-size:14px;cursor:pointer;}
  button:hover{background:#1d4ed8;}
</style>
</head>
<body>
  <div class="card">
    <h2>WIN7 Harness 内网登录浏览器</h2>
    <p>请输入你要登录的内网系统网址（例如 <code>http://oa.corp.local</code>）。完成账号密码、SSO 或验证码登录并确认能看到内容后，直接关闭本窗口即可——Cookie 与登录态会自动保存在本机。</p>
    <form onsubmit="var u=document.getElementById('u').value.trim();if(u){if(u.indexOf('://')<0)u='http://'+u;location.href=u;}return false;">
      <input id="u" type="text" placeholder="http://oa.corp.local" autofocus>
      <button type="submit">打开</button>
    </form>
  </div>
</body>
</html>`
