//go:build windows

package browser

import (
	"encoding/json"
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
	ignoreCert := fs.Bool("ignore-cert-errors", false, "ignore TLS certificate errors")
	hostsCSV := fs.String("hosts", "", "comma separated quick host links")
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

	var extraArgs []string
	if *port > 0 {
		extraArgs = append(extraArgs, fmt.Sprintf("--remote-debugging-port=%d --remote-debugging-address=127.0.0.1", *port))
	}
	if !*visible {
		// Win7 虚拟机 / RDP 无 3D 硬件加速时禁用 GPU，避免黑屏或高 CPU 占用
		extraArgs = append(extraArgs, "--disable-gpu")
	}
	if *ignoreCert {
		extraArgs = append(extraArgs, "--ignore-certificate-errors")
	}
	if len(extraArgs) > 0 {
		extra := strings.Join(extraArgs, " ")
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

	if *visible {
		w.Init(loginNavInitScript(*hostsCSV))
	}
	targetURL := strings.TrimSpace(*initialURL)
	if targetURL != "" {
		w.Navigate(targetURL)
	} else if *visible {
		w.SetHtml(renderLoginLandingHTML(*hostsCSV))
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

func parseHostBookmarks(csv string) []string {
	var out []string
	for _, h := range strings.Split(csv, ",") {
		h = strings.TrimSpace(h)
		if h == "" || strings.Contains(h, "*") || strings.Contains(h, "/") {
			continue
		}
		if !strings.Contains(h, "://") {
			h = "http://" + h
		}
		out = append(out, h)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func loginNavInitScript(hostsCSV string) string {
	hostsJSON, _ := json.Marshal(parseHostBookmarks(hostsCSV))
	return `(function(){
  if(window!==window.top)return;
  var hosts=` + string(hostsJSON) + `;
  function mount(){
    try{
      if(!document.documentElement||document.getElementById('__w7h_nav'))return;
      var bar=document.createElement('div');
      bar.id='__w7h_nav';
      bar.style.cssText='position:fixed;right:12px;bottom:12px;z-index:2147483647;display:flex;align-items:center;gap:6px;padding:6px 8px;background:rgba(255,255,255,0.96);border:1px solid #cbd5e1;border-radius:8px;box-shadow:0 4px 14px rgba(0,0,0,.15);font:12px/1.4 "Microsoft YaHei UI",sans-serif;color:#1e293b;';
      function mkBtn(txt,fn){var b=document.createElement('button');b.type='button';b.textContent=txt;b.style.cssText='padding:3px 8px;border:1px solid #cbd5e1;border-radius:5px;background:#f8fafc;color:#1e293b;cursor:pointer;font-size:12px;';b.onclick=fn;return b;}
      var inp=document.createElement('input');
      inp.type='text';inp.value=location.href==='about:blank'?'':location.href;
      inp.placeholder='输入内网网址后回车';
      inp.style.cssText='width:220px;padding:3px 7px;border:1px solid #cbd5e1;border-radius:5px;font-size:12px;';
      inp.onkeydown=function(e){if(e.key==='Enter'){var u=inp.value.trim();if(u){if(u.indexOf('://')<0)u='http://'+u;location.href=u;}}};
      bar.appendChild(mkBtn('后退',function(){history.back();}));
      bar.appendChild(mkBtn('刷新',function(){location.reload();}));
      bar.appendChild(inp);
      bar.appendChild(mkBtn('前往',function(){var u=inp.value.trim();if(u){if(u.indexOf('://')<0)u='http://'+u;location.href=u;}}));
      if(hosts&&hosts.length){
        var sel=document.createElement('select');
        sel.style.cssText='max-width:160px;padding:3px 6px;border:1px solid #cbd5e1;border-radius:5px;font-size:12px;';
        var opt0=document.createElement('option');opt0.value='';opt0.textContent='快捷内网站点…';sel.appendChild(opt0);
        for(var i=0;i<hosts.length;i++){var o=document.createElement('option');o.value=hosts[i];o.textContent=hosts[i];sel.appendChild(o);}
        sel.onchange=function(){if(sel.value)location.href=sel.value;};
        bar.appendChild(sel);
      }
      var hideBtn=mkBtn('收起',function(){bar.style.display='none';mini.style.display='block';});
      bar.appendChild(hideBtn);
      var mini=document.createElement('button');
      mini.type='button';mini.textContent='导航栏';
      mini.style.cssText='display:none;position:fixed;right:12px;bottom:12px;z-index:2147483647;padding:5px 10px;border:1px solid #cbd5e1;border-radius:999px;background:rgba(255,255,255,0.92);color:#1e293b;cursor:pointer;font:12px "Microsoft YaHei UI",sans-serif;box-shadow:0 2px 8px rgba(0,0,0,.15);';
      mini.onclick=function(){mini.style.display='none';bar.style.display='flex';};
      document.documentElement.appendChild(bar);
      document.documentElement.appendChild(mini);
    }catch(e){}
  }
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',mount);
  else mount();
})();`
}

func renderLoginLandingHTML(hostsCSV string) string {
	hosts := parseHostBookmarks(hostsCSV)
	var quickHTML strings.Builder
	if len(hosts) > 0 {
		quickHTML.WriteString(`<div class="quick"><div class="qtitle">白名单快捷入口：</div><div class="qlist">`)
		for _, h := range hosts {
			esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(h)
			quickHTML.WriteString(`<a class="qbtn" href="` + esc + `">` + esc + `</a>`)
		}
		quickHTML.WriteString(`</div></div>`)
	}
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>内网登录引导</title>
<style>
  body{font-family:"Microsoft YaHei UI",sans-serif;background:#f5f7fa;color:#1f2937;margin:0;padding:48px 24px;}
  .card{max-width:660px;margin:0 auto;background:#fff;border:1px solid #e5e7eb;border-radius:10px;padding:28px;box-shadow:0 4px 16px rgba(0,0,0,.06);}
  h2{margin:0 0 10px;font-size:20px;}
  p{margin:0 0 18px;color:#4b5563;line-height:1.6;font-size:14px;}
  form{display:flex;gap:10px;}
  input{flex:1;padding:10px 12px;border:1px solid #d1d5db;border-radius:6px;font-size:14px;}
  button{padding:10px 18px;border:none;border-radius:6px;background:#2563eb;color:#fff;font-size:14px;cursor:pointer;}
  button:hover{background:#1d4ed8;}
  .quick{margin-top:18px;padding-top:14px;border-top:1px solid #e5e7eb;}
  .qtitle{font-size:12px;color:#6b7280;margin-bottom:8px;}
  .qlist{display:flex;flex-wrap:wrap;gap:8px;}
  .qbtn{display:inline-block;padding:6px 10px;border:1px solid #d1d5db;border-radius:6px;background:#f9fafb;color:#1f2937;text-decoration:none;font-size:13px;}
  .qbtn:hover{background:#eff6ff;border-color:#93c5fd;color:#1d4ed8;}
</style>
</head>
<body>
  <div class="card">
    <h2>WIN7 Harness 内网登录浏览器</h2>
    <p>请输入你要登录的内网系统网址（例如 <code>http://oa.corp.local</code>）。完成账号密码、SSO 或验证码登录并确认能看到内容后，直接关闭本窗口即可——Cookie 与登录态会自动保存在本机。右下角提供浮动导航栏，可连续切换多个内网站点。</p>
    <form onsubmit="var u=document.getElementById('u').value.trim();if(u){if(u.indexOf('://')<0)u='http://'+u;location.href=u;}return false;">
      <input id="u" type="text" placeholder="http://oa.corp.local" autofocus>
      <button type="submit">打开</button>
    </form>
    ` + quickHTML.String() + `
  </div>
</body>
</html>`
}
