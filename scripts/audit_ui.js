// 零依赖静态审计：确认「后端绑定的接口」与「界面上每个按钮」都真的能用。
// 用法：node scripts/audit_ui.js            （在仓库根目录）
//       node scripts/audit_ui.js --json     （输出 machine readable）
//
// 检查四件事：
//   1. 接口：app.js 调用的每个 window.X() 是否都有 Go 侧 Bind；有没有绑定了却没人调的接口。
//   2. 按钮：index.html + app.js 里所有 data-on* 表达式调用的函数是否都已定义。
//   3. 图标：所有 <use href="#i-*"> / ico('i-*') 引用的符号是否都在 SVG 精灵里。
//   4. 元素：$(id) 取的 id 是否真的存在于 HTML 或由 JS 动态生成。
const fs = require('fs');
const path = require('path');

const root = path.resolve(__dirname, '..');
const webDir = path.join(root, 'internal', 'webchat', 'web');
const read = p => fs.readFileSync(p, 'utf8');

const html = read(path.join(webDir, 'index.html'));
const js = read(path.join(webDir, 'app.js'));
const go = read(path.join(root, 'internal', 'webchat', 'webchat_windows.go'));

const problems = [];
const warns = [];
const info = [];
const ok = [];
const bad = (section, msg) => problems.push({ section, msg });
const warn = (section, msg) => warns.push({ section, msg });
const note = (section, msg) => info.push({ section, msg });
const good = (section, msg) => ok.push({ section, msg });

// ───────── 1. 接口 ─────────
const binds = [...go.matchAll(/\b(?:b\.w\.Bind|bindLocalized)\("([A-Za-z_$][\w$]*)"/g)].map(m => m[1]);
const bindSet = new Set(binds);

// 浏览器内置的 window 成员：不是 WebView 绑定，不能算「接口缺失」
const BROWSER_GLOBALS = new Set(['addEventListener', 'removeEventListener', 'confirm', 'alert', 'prompt', 'open', 'close', 'focus', 'blur', 'setTimeout', 'setInterval', 'clearTimeout', 'clearInterval', 'requestAnimationFrame', 'getComputedStyle', 'matchMedia', 'scrollTo', 'print', 'stop', 'name', 'top', 'self', 'parent', 'length', 'status', 'event', 'onerror', 'onresize', 'onload']);
const jsWinCalls = new Set([...js.matchAll(/\bwindow\.([A-Za-z_$][\w$]*)\s*\(/g)].map(m => m[1]).filter(n => !BROWSER_GLOBALS.has(n)));
// 动态调用：window[name](...)、autoAction(name,...)、remoteAction(name)
const dynamicNames = new Set();
for (const m of js.matchAll(/\bwindow\[['"]([A-Za-z_$][\w$]*)['"]\]\s*\(/g)) dynamicNames.add(m[1]);
for (const m of js.matchAll(/autoAction\(\s*'([A-Za-z_$][\w$]*)'/g)) dynamicNames.add(m[1]);
for (const m of js.matchAll(/remoteAction\(\s*'([A-Za-z_$][\w$]*)'/g)) dynamicNames.add(m[1]);
// 裸调用（顶层函数同名会与绑定冲突，这里只用来发现「疑似绑定名被直接调用」）
const bareCalls = new Set([...js.matchAll(/(?:^|[^.\w$])([A-Za-z_$][\w$]*)\s*\(/g)].map(m => m[1]));

const calledBound = new Set();
for (const n of binds) {
  if (jsWinCalls.has(n) || dynamicNames.has(n)) calledBound.add(n);
  else if (bareCalls.has(n) && new RegExp('(?:await\\s+)?\\b' + n + '\\s*\\(').test(js)) calledBound.add(n);
}
for (const n of jsWinCalls) {
  if (!bindSet.has(n)) bad('接口', `app.js 调用了 window.${n}()，但 Go 侧没有 Bind("${n}")`);
}
for (const n of dynamicNames) {
  if (!bindSet.has(n)) bad('接口', `app.js 动态调用 window[${n}]，但 Go 侧没有绑定`);
}
const unused = binds.filter(n => !calledBound.has(n));
for (const n of unused) warn('接口', `Bind("${n}") 存在但前端从未调用（可能是历史遗留或仅被测试使用）`);
good('接口', `Go 侧绑定 ${binds.length} 个；前端直接调用 ${calledBound.size} 个`);

// 名字冲突：go-webview2 的 Bind 会往 window 上注入同名函数，页面里的顶层函数声明
// 会把它覆盖掉（或反过来），表现为「按钮点了没反应 / 返回 undefined / 无限递归」。
const jsTopFns = new Set([...js.matchAll(/\bfunction\s+([A-Za-z_$][\w$]*)\s*\(/g)].map(m => m[1]));
for (const n of binds) {
  if (jsTopFns.has(n)) bad('接口', `Bind("${n}") 与 app.js 里的顶层函数 ${n}() 同名：谁后加载谁覆盖，调用会串`);
}

// ───────── 2. 按钮 / 事件处理器 ─────────
const definedFns = new Set([...js.matchAll(/\bfunction\s+([A-Za-z_$][\w$]*)\s*\(/g)].map(m => m[1]));
for (const m of js.matchAll(/(?:^|[;{}\s])(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:function|\()/g)) definedFns.add(m[1]);
for (const m of js.matchAll(/\bwindow\.([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:function|\(|)/g)) definedFns.add(m[1]);
for (const n of binds) definedFns.add(n); // 绑定函数本身就是 window 上的函数

const KEYWORDS = new Set(['if', 'for', 'while', 'switch', 'return', 'typeof', 'catch', 'function', 'new', 'await', 'else', 'do', 'in', 'of', 'parseInt', 'parseFloat', 'String', 'Number', 'Boolean', 'Array', 'Object', 'Math', 'JSON', 'Date', 'setTimeout', 'setInterval', 'clearTimeout', 'clearInterval', 'console', 'document', 'window', 'this', 'event', 'true', 'false', 'null', 'undefined']);

const handlerAttrs = ['data-onclick', 'data-ondblclick', 'data-oninput', 'data-onchange', 'data-onkeydown', 'data-onmouseenter'];
const handlerCalls = new Map(); // fn -> 出现次数
let handlerTotal = 0;
const scanHandlers = (src, where) => {
  for (const attr of handlerAttrs) {
    const re = new RegExp(attr + '\\s*=\\s*"([^"]*)"', 'g');
    for (const m of src.matchAll(re)) {
      const code = m[1];
      handlerTotal++;
      for (const c of code.matchAll(/([A-Za-z_$][\w$]*)\s*\(/g)) {
        const fn = c[1];
        if (KEYWORDS.has(fn)) continue;
        handlerCalls.set(fn, (handlerCalls.get(fn) || 0) + 1);
        if (!definedFns.has(fn)) bad('按钮', `${where} 的 ${attr}="${code}" 调用了未定义的函数 ${fn}()`);
      }
    }
  }
};
scanHandlers(html, 'index.html');
scanHandlers(js, 'app.js');
good('按钮', `共扫描 ${handlerTotal} 处 data-on* 处理器，涉及 ${handlerCalls.size} 个函数`);

// onclick= 形式（app.js 里直接赋值）
for (const m of js.matchAll(/\.onclick\s*=\s*(?:async\s*)?(?:function\s*\(|\(?[A-Za-z_$][\w$]*\)?\s*=>|([A-Za-z_$][\w$]*)\s*\()/g)) {
  const fn = m[1];
  if (fn && !definedFns.has(fn)) bad('按钮', `app.js 里 .onclick 绑定了未定义的函数 ${fn}()`);
}

// ───────── 3. 图标 ─────────
const symbols = new Set([...html.matchAll(/<symbol id="(i-[a-z0-9-]+)"/g)].map(m => m[1]));
const usedIcons = new Set();
for (const m of html.matchAll(/<use href="#(i-[a-z0-9-]+)"/g)) usedIcons.add(m[1]);
for (const m of js.matchAll(/ico\(\s*'(i-[a-z0-9-]+)'/g)) usedIcons.add(m[1]);
for (const m of js.matchAll(/return\s+'(i-[a-z0-9-]+)'/g)) usedIcons.add(m[1]);
for (const m of js.matchAll(/icon\s*:\s*'(i-[a-z0-9-]+)'/g)) usedIcons.add(m[1]);
for (const m of js.matchAll(/'(i-[a-z0-9-]+)'\s*:\s*'i-/g)) usedIcons.add(m[1]);
for (const n of usedIcons) {
  if (!symbols.has(n)) bad('图标', `引用了精灵里不存在的图标 #${n}`);
}
const unusedIcons = [...symbols].filter(n => !usedIcons.has(n));
for (const n of unusedIcons) warn('图标', `精灵里的 #${n} 没有任何引用`);
good('图标', `精灵定义 ${symbols.size} 个图标，被引用 ${usedIcons.size} 个`);

// ───────── 4. 元素 id ─────────
const htmlIds = new Set([...html.matchAll(/\bid="([^"]+)"/g)].map(m => m[1]));
const jsIds = new Set([...js.matchAll(/\bid="([^"]+)"/g)].map(m => m[1]));
const jsIds2 = new Set([...js.matchAll(/\.id\s*=\s*'([^']+)'/g)].map(m => m[1]));
// 页面注册表里的 content / extra 分区由 ensureToolSection 动态建节点，不是 id="…" 字面量：
// 把 TOOL_SETTINGS 对象内的字符串都视为合法的动态分区 id。
const toolRegistry = (js.match(/const TOOL_SETTINGS=\{[\s\S]*?\n\};/) || [''])[0];
for (const m of toolRegistry.matchAll(/'([A-Za-z_$][\w$-]*)'/g)) jsIds2.add(m[1]);
for (const m of js.matchAll(/\$\(\s*'([A-Za-z_$][\w$-]*)'\s*\)/g)) {
  const id = m[1];
  if (!htmlIds.has(id) && !jsIds.has(id) && !jsIds2.has(id)) warn('元素', `$('${id}') 在 HTML 与 JS 模板里都找不到（确认代码是否已做空值保护）`);
}
good('元素', `HTML 静态 id ${htmlIds.size} 个，JS 动态 id ${jsIds.size} 个`);

// ───────── 输出 ─────────
if (process.argv.includes('--json')) {
  console.log(JSON.stringify({ binds, unused, problems, warns, info }, null, 2));
  process.exit(problems.length ? 1 : 0);
}
const section = t => console.log('\n' + t);
section('── 接口 ──');
console.log(`  Go 绑定 ${binds.length} 个 · 前端调用 ${calledBound.size} 个`);
section('── 按钮 ──');
console.log(`  data-on* 处理器 ${handlerTotal} 处 · 涉及函数 ${handlerCalls.size} 个`);
section('── 图标 ──');
console.log(`  精灵 ${symbols.size} 个 · 引用 ${usedIcons.size} 个`);

if (problems.length) {
  section('✗ 致命问题（会导致功能不可用）');
  for (const p of problems) console.log(`  [${p.section}] ${p.msg}`);
}
if (warns.length) {
  section('! 需要人工确认');
  for (const w of warns) console.log(`  [${w.section}] ${w.msg}`);
}
section('── 汇总 ──');
console.log(`  致命 ${problems.length} · 待确认 ${warns.length}`);
process.exit(problems.length ? 1 : 0);
