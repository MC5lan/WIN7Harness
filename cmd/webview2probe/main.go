//go:build windows

// Command webview2probe validates the Fixed Version WebView2 109 runtime and
// the pure-Go WebView2 host before the production UI is migrated.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

func main() {
	runtimeDir := flag.String("runtime", "", "WebView2 Fixed Version runtime directory (contains msedgewebview2.exe)")
	debug := flag.Bool("debug", false, "enable WebView2 developer tools")
	autoClose := flag.Duration("auto-close", 0, "close automatically after this duration (for smoke tests)")
	flag.Parse()

	if *runtimeDir == "" {
		*runtimeDir = defaultRuntimeDir()
	}
	if st, err := os.Stat(filepath.Join(*runtimeDir, "msedgewebview2.exe")); err != nil || st.IsDir() {
		fmt.Fprintf(os.Stderr, "WebView2 runtime not found at %q\n", *runtimeDir)
		fmt.Fprintln(os.Stderr, "Pass -runtime <dir> or set WIN7H_WEBVIEW2_RUNTIME.")
		os.Exit(2)
	}
	abs, err := filepath.Abs(*runtimeDir)
	if err != nil {
		log.Fatal(err)
	}

	dataPath := filepath.Join(os.Getenv("LOCALAPPDATA"), "WIN7Harness", "webview2-probe")
	_ = os.MkdirAll(dataPath, 0o755)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:                   *debug,
		AutoFocus:               true,
		DataPath:                dataPath,
		BrowserExecutableFolder: abs,
		WindowOptions: webview2.WindowOptions{
			Title:  "WIN7 Harness · WebView2 probe",
			Width:  1180,
			Height: 780,
			Center: true,
		},
	})
	if w == nil {
		fmt.Fprintln(os.Stderr, "WebView2 host failed to start")
		os.Exit(1)
	}
	defer w.Destroy()

	_ = w.Bind("probe", func(text string) (map[string]string, error) {
		fmt.Fprintln(os.Stderr, "webview2 probe binding:", text)
		return map[string]string{
			"echo":  text,
			"go":    runtime.GOOS + "/" + runtime.GOARCH,
			"reply": "Go 已收到消息；下一步接真实会话/命令层。",
		}, nil
	})

	w.SetHtml(probeHTML)
	if *autoClose > 0 {
		time.AfterFunc(*autoClose, w.Destroy)
	}
	w.Run()
}

func defaultRuntimeDir() string {
	if v := os.Getenv("WIN7H_WEBVIEW2_RUNTIME"); v != "" {
		return v
	}
	arch := "x64"
	if runtime.GOARCH == "386" {
		arch = "x86"
	}
	exeDir := "."
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	// Development cache and packaged layout; the packaged build puts the
	// runtime next to the exe under WebView2/109.0.1518.78/<arch>.
	candidates := []string{
		filepath.Join("third_party", "webview2", "runtime", "109.0.1518.78", arch),
		filepath.Join("..", "..", "third_party", "webview2", "runtime", "109.0.1518.78", arch),
		filepath.Join(exeDir, "WebView2", "109.0.1518.78", arch),
		filepath.Join(exeDir, "..", "third_party", "webview2", "runtime", "109.0.1518.78", arch),
		filepath.Join("D:\\win7harness", "webview2-cache", "109.0.1518.78", arch, "contentFiles", "any", "any", "WebView2"),
	}
	for _, p := range candidates {
		if st, err := os.Stat(filepath.Join(p, "msedgewebview2.exe")); err == nil && !st.IsDir() {
			return p
		}
	}
	return candidates[0]
}

const probeHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>WIN7 Harness</title>
<style>
:root{color-scheme:dark;--bg:#0b0d12;--panel:#121722;--line:#253044;--text:#e8edf7;--muted:#8e9bb3;--accent:#e0663b;--accent2:#f2a65a}
*{box-sizing:border-box}html,body{height:100%}body{margin:0;background:radial-gradient(900px 500px at 15% -10%,#1b2434 0,transparent 60%),var(--bg);color:var(--text);font:14px/1.55 "Segoe UI","Microsoft YaHei",sans-serif;overflow:hidden}
.app{display:grid;grid-template-columns:260px 1fr;grid-template-rows:56px 1fr;height:100%}
.side{grid-row:1/3;background:#0d1119cc;border-right:1px solid var(--line);padding:18px 14px}
.brand{display:flex;align-items:center;gap:10px;font-weight:700;letter-spacing:.4px;margin:4px 4px 22px}
.mark{width:30px;height:30px;border-radius:9px;background:linear-gradient(135deg,var(--accent),var(--accent2));box-shadow:0 6px 18px #e0663b44}
.side h4{margin:18px 8px 8px;color:var(--muted);font-size:11px;text-transform:uppercase;letter-spacing:.12em}
.session{padding:9px 10px;border-radius:9px;color:#b9c4d8;cursor:pointer;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.session:hover{background:#182131}.session.active{background:#1d2737;color:#fff;border:1px solid #2c3c55}
.top{grid-column:2;display:flex;align-items:center;justify-content:space-between;padding:0 22px;border-bottom:1px solid var(--line);background:#0d1119aa}
.top b{font-size:14px}.tag{font-size:11px;color:#f2a65a;border:1px solid #5a3a24;background:#2a1b12;padding:4px 8px;border-radius:99px}
.main{grid-column:2;display:flex;flex-direction:column;min-width:0;min-height:0}
.chat{flex:1;overflow:auto;padding:28px clamp(24px,6vw,90px)}
.msg{display:flex;gap:12px;max-width:900px;margin:0 auto 22px}.avatar{width:30px;height:30px;border-radius:9px;background:#1d2737;border:1px solid #2c3c55;flex:none;display:grid;place-items:center;font-size:12px;color:#f2a65a}
.bubble{min-width:0}.who{font-size:12px;color:var(--muted);margin:3px 0 7px}.text{color:#dbe4f3;white-space:pre-wrap}.text code{background:#182131;border:1px solid #2a3850;border-radius:5px;padding:1px 5px;color:#f2c28a}
.card{border:1px solid var(--line);background:linear-gradient(180deg,#141b28,#111722);border-radius:12px;padding:14px 16px;margin-top:10px}.card small{color:var(--muted)}
.actions{display:flex;gap:8px;margin-top:12px;flex-wrap:wrap}
button{border:1px solid #33445e;background:#182131;color:#dbe4f3;border-radius:8px;padding:7px 11px;cursor:pointer}button:hover{border-color:#e0663b;color:#fff}button.primary{background:linear-gradient(135deg,var(--accent),#c94f2a);border:0;color:#fff;font-weight:600}
.composer{border-top:1px solid var(--line);padding:14px clamp(24px,6vw,90px) 18px;background:#0d1119cc}
.box{max-width:900px;margin:0 auto;background:#121925;border:1px solid #2b3a52;border-radius:14px;padding:12px 12px 9px;box-shadow:0 14px 40px #0006}
textarea{width:100%;resize:none;border:0;outline:0;background:transparent;color:var(--text);font:inherit;min-height:52px;max-height:160px}
.row{display:flex;align-items:center;justify-content:space-between;gap:10px;margin-top:6px}.hint{font-size:11px;color:#66748b}.send{min-width:78px}
.status{max-width:900px;margin:8px auto 0;color:#78859a;font-size:11px;display:flex;justify-content:space-between}
@media(max-width:760px){.app{grid-template-columns:1fr}.side{display:none}.top,.main{grid-column:1}.chat{padding:20px 16px}.composer{padding:12px 16px 16px}}
</style>
</head>
<body>
<div class="app">
  <aside class="side">
    <div class="brand"><div class="mark"></div><span>WIN7 Harness</span></div>
    <h4>今天</h4>
    <div class="session active">WebView2 UI 验证</div>
    <div class="session">修复 Win7 更新检查</div>
    <div class="session">整理 bench 报告</div>
    <h4>项目</h4>
    <div class="session">D:\win7harness\win7harnes</div>
    <div class="session">文档与发布</div>
  </aside>
  <header class="top"><b>WebView2 UI 验证</b><span class="tag">Fixed 109 · 本地资源</span></header>
  <main class="main">
    <div class="chat" id="chat">
      <div class="msg"><div class="avatar">你</div><div class="bubble"><div class="who">你</div><div class="text">这个界面先不接真实 Agent，确认 WebView2 Fixed 109 能在 Win7 上跑，并且 Go ↔ JS 消息通。</div></div></div>
      <div class="msg"><div class="avatar">W</div><div class="bubble"><div class="who">WIN7 Harness · 本地界面</div><div class="text">渲染引擎已启动。这个页面完全来自本地嵌入资源，不访问外网。</div><div class="card"><b>验证项</b><div class="text" style="margin-top:8px">• Fixed Version 109 runtime<br>• Go 后端绑定 / Promise 调用<br>• 现代布局与输入区</div><small>下一步：接入会话、流式事件、工具卡和命令面板。</small></div><div class="actions"><button onclick="doProbe()">测试 Go 绑定</button><button onclick="document.getElementById('input').focus()">聚焦输入框</button></div></div></div>
    </div>
    <div class="composer"><div class="box"><textarea id="input" placeholder="输入消息，测试 WebView2 输入与 IME…"></textarea><div class="row"><span class="hint">Enter 发送 · Shift+Enter 换行 · 当前是 PoC</span><button class="primary send" onclick="send()">发送</button></div></div><div class="status"><span id="status">ready</span><span>WebView2 Fixed 109</span></div></div>
  </main>
</div>
<script>
const input=document.getElementById('input'),chat=document.getElementById('chat'),status=document.getElementById('status');
function add(role,text){const d=document.createElement('div');d.className='msg';d.innerHTML='<div class="avatar">'+(role==='你'?'你':'W')+'</div><div class="bubble"><div class="who">'+role+'</div><div class="text"></div></div>';d.querySelector('.text').textContent=text;chat.appendChild(d);chat.scrollTop=chat.scrollHeight;return d}
async function doProbe(){status.textContent='调用 Go…';try{const r=await window.probe('hello from webview2 · '+navigator.userAgent);add('WIN7 Harness',JSON.stringify(r,null,2));status.textContent='Go 绑定正常 · '+r.go}catch(e){status.textContent='绑定失败：'+e;}}
async function send(){const t=input.value.trim();if(!t)return;add('你',t);input.value='';status.textContent='调用 Go…';try{const r=await window.probe(t);add('WIN7 Harness',r.reply+'\n\n'+JSON.stringify(r,null,2));status.textContent='Go 绑定正常 · '+r.go}catch(e){add('WIN7 Harness','调用失败：'+e);status.textContent='调用失败'}}
input.addEventListener('keydown',e=>{if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();send()}});
setTimeout(()=>doProbe(), 400);
</script>
</body>
</html>`
