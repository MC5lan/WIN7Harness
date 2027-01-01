// 零依赖静态验证：检查改造后的三个文件是否满足设计约束与探针依赖。
// 用法：node verify_ui.js
const fs = require('fs');
const path = require('path');
const dir = __dirname;
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const css = fs.readFileSync(path.join(dir, 'app.css'), 'utf8');
const js = fs.readFileSync(path.join(dir, 'app.js'), 'utf8');
const probe = fs.readFileSync(path.join(dir, 'test_probe.js'), 'utf8');

let pass = 0, fail = 0;
const ok = (name, cond, detail) => {
  if (cond) { pass++; console.log('  ✓ ' + name); }
  else { fail++; console.log('  ✗ ' + name + (detail ? '  → ' + detail : '')); }
};
const section = t => console.log('\n' + t);

// ── 1. CSP 合规 ──
section('CSP 合规（default-src none; style-src nonce）');
const styleAttrs = (html.match(/\sstyle="/g) || []).length;
ok('HTML 无 style="" 属性', styleAttrs === 0, styleAttrs + ' 处');
const extRes = html.match(/(src|href)="https?:\/\//g) || [];
ok('无外链资源', extRes.length === 0, extRes.join(','));
ok('保留模板变量', /\{\{APP_CSS\}\}/.test(html) && /\{\{APP_JS\}\}/.test(html) && /\{\{APP_NONCE\}\}/.test(html));
ok('CSP meta 未被削弱', /default-src 'none'/.test(html) && !/unsafe-inline/.test(html));

// ── 2. 债务清理 ──
section('债务清理');
ok('无 base64 图标', !/base64/.test(css));
const imp = (css.match(/!important/g) || []).length;
ok('!important ≤ 5', imp <= 5, imp + ' 处');
ok('无浅色覆盖式补丁', !/body\[data-theme="light"\]/.test(css));
ok('无 10px 字号', !/font-size:\s*10px/.test(css));
ok('无 11px 字号', !/font-size:\s*11px/.test(css));
const dead = ['sidefoot', 'chipline', 'navmore', 'sidecard-link', 'stoplink', 'side-title', 'toolico', 'brand-icon'];
const deadLeft = dead.filter(c => new RegExp('\\.' + c + '\\b').test(css));
ok('无遗留死类', deadLeft.length === 0, deadLeft.join(','));
ok('使用 @layer 分层', /@layer tokens, base, layout, components, utilities/.test(css));

// ── 3. 无 emoji / Unicode 图标 ──
section('图标系统');
const emojiRe = /[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}\u{2B00}-\u{2BFF}\u{FE0F}]/u;
const jsEmoji = (js.match(new RegExp(emojiRe.source, 'gu')) || []);
ok('app.js 无 emoji', jsEmoji.length === 0, jsEmoji.slice(0, 8).join(' '));
const htmlEmoji = (html.match(new RegExp(emojiRe.source, 'gu')) || []);
ok('index.html 无 emoji', htmlEmoji.length === 0, htmlEmoji.slice(0, 8).join(' '));
const symbols = (html.match(/<symbol id="i-/g) || []).length;
ok('SVG 精灵 ≥ 20 个图标', symbols >= 20, symbols + ' 个');
const uses = (html.match(/<use href="#i-/g) || []).length;
ok('HTML 引用图标', uses >= 10, uses + ' 处');
// JS 里引用的图标必须在精灵中定义
const jsIcons = [...js.matchAll(/ico\('(i-[a-z]+)'/g)].map(m => m[1]);
const jsIcons2 = [...js.matchAll(/return '(i-[a-z]+)'/g)].map(m => m[1]);
const missing = [...new Set([...jsIcons, ...jsIcons2])].filter(n => !html.includes('id="' + n + '"'));
ok('JS 引用的图标都已定义', missing.length === 0, missing.join(','));
ok('SVG 字符串不直接 appendChild', !/appendChild\(ico\(/.test(js));
ok('品牌标记用应用图标本体', /\{\{APP_LOGO\}\}/.test(html) && /class="brand-logo"/.test(html) && /class="hero-logo"/.test(html));
ok('onboarding 仍用精灵 logo', /id="i-logo"/.test(html) && /onboard-mark/.test(html));

// ── 4. 令牌体系 ──
section('设计令牌');
const tokens = ['--surface-page', '--surface-raised', '--surface-sunken', '--text-primary', '--text-secondary', '--text-tertiary', '--accent', '--status-ok', '--status-bad', '--focus-ring', '--fs-scale'];
const missTok = tokens.filter(t => !css.includes(t));
ok('语义令牌齐全', missTok.length === 0, missTok.join(','));
ok('三套主题并列', /body\[data-theme="dark"\]/.test(css) && /body\[data-theme="hc"\]/.test(css));
ok('统一焦点环', /:focus-visible/.test(css));
ok('reduced-motion', /prefers-reduced-motion/.test(css));

// ── 5. 响应式 ──
section('响应式与可访问性');
ok('窄窗侧栏改抽屉（不再 display:none）', /body\.side-open \.side/.test(css) && /translateX\(-100%\)/.test(css));
ok('三档断点', (css.match(/@media \(max-width:/g) || []).length >= 2);
ok('aria-live 状态播报', /aria-live="polite"/.test(html));
ok('模态框 role=dialog', (html.match(/role="dialog"/g) || []).length >= 4);
ok('SVG 精灵 aria-hidden', /<svg class="sprite" aria-hidden="true"/.test(html));

// ── 6. 探针依赖 ──
section('探针依赖的 DOM 契约');
// 静态 ID 在 HTML；s_* 是 JS 模板动态生成的，两者都要查。
const ids = ['input', 'send', 'stop', 'chat', 'chatpane', 'settingspane', 'automationpane', 'extensionspane', 'extensionsViewContent', 'knowledgepane', 'knowledgeViewContent', 'settingsContent', 'settingsMsg',
  'autosaveStatus', 'settingsOpen', 'settingsTitle', 'palette', 'paletteInput', 'paletteList',
  'modal', 'mTitle', 'mDetail', 'mCancel', 'mOk', 'mSessionTool', 'mAlwaysTool', 'sessionMenu',
  'renameModal', 'renameInput', 'renameError', 'deleteModal', 'deleteText', 'pwdModal', 'pwd1', 'pwd2', 'pwdError',
  'onboardModal', 'runtimeChip', 'runtimeMenu', 'runtimeModelList', 'runtimeEffortSeg', 'heroActivity', 'heroGrid', 'heroMini', 'heroSummary',
  'permChip', 'permChipLabel', 'permMenu', 'permMenuList',
  'ctxPill', 'statusbar', 'title', 'status', 'usage', 'sessions'];
const missId = ids.filter(id => !new RegExp('id="' + id + '"').test(html));
ok('静态 ID 齐全', missId.length === 0, missId.join(','));
const dynIds = ['s_model', 's_key', 's_base', 's_modelList', 's_modelFilter', 's_modelCatalog', 's_temp', 's_ctx', 's_maxtok', 's_maxrounds', 's_theme'];
const missDyn = dynIds.filter(id => !new RegExp('id="' + id + '"').test(js));
ok('动态生成的设置控件 ID 齐全', missDyn.length === 0, missDyn.join(','));
ok('.app 仍是 grid', /\.app\s*\{[^}]*display:\s*grid/.test(css));
ok('设置页隐藏侧栏', /body\[data-view="settings"\] \.side \{ display: none; \}/.test(css));
ok('自动化/扩展保留侧栏', !/body\[data-view="automation"\] \.side/.test(css));
ok('.snavitem 共 9 个（含跨会话记忆）', (html.match(/class="snavitem/g) || []).length === 9, (html.match(/class="snavitem/g) || []).length + ' 个');
ok('模式与偏好独立分区', /data-tab="prefs"/.test(html) && /function settingsPrefsHTML/.test(js));
ok('快捷键帮助面板', /id="shortcutModal"/.test(html) && /function openShortcutHelp/.test(js) && /const SHORTCUTS=/.test(js) && /\.shortcut-row kbd/.test(css));
ok('统一状态卡片', /function stateBlock/.test(js) && /\.state-block\.is-error/.test(css));
ok('语法高亮走主题令牌', /--tok-kw:/.test(css) && /\.tok-kw \{ color: var\(--tok-kw\)/.test(css) && !/\.tok-kw \{ color: #/.test(css));
ok('.snav-brand 存在', /class="snav-brand"/.test(html));
ok('设置品牌为静态标识', /<span[^>]+class="snav-logo"/.test(html) && !/snav-logo[^>]*data-onclick/.test(html));
ok('设置页隐藏死侧栏按钮', /body\[data-view="settings"\] button\.side-open-btn/.test(css));
ok('桌面端支持收起侧栏', /body\.side-collapsed \.side \{ display: none; \}/.test(css) && /win7h\.side\.collapsed/.test(js));
ok('Ctrl+B 切换侧栏', /toLowerCase\(\)==='b'/.test(js) && /toggleSideCollapsed/.test(js));
ok('MCP 重连入口', /reloadMCPUI/.test(js) && /window\.reloadMCP/.test(js));
const railGroupBlock = (html.match(/<div class="rail-group"[\s\S]*?<\/div>/) || [''])[0];
ok('.navitem 核心视图（会话 / 设置）', ['chat', 'settings'].every(v => new RegExp('class="[^"]*navitem[^"]*"[^>]*data-view="' + v + '"').test(html)) && !/data-view="assistants"/.test(html.replace(railGroupBlock, '')) && !/data-view="automation"/.test(html.replace(railGroupBlock, '')));
ok('极窄图标轨结构', /class="side-rail"/.test(html) && /class="rail-logo"/.test(html) && /id="railToggleBtn"/.test(html) && /id="railExtraGroup"/.test(html) && /class="rail-bottom"/.test(html) && !/id="railExpandBtn"/.test(html) && /id="side-drawer"|class="side-drawer"/.test(html));
ok('图标轨常用入口', !!railGroupBlock && /data-view="automation"/.test(railGroupBlock) && /data-view="extensions"/.test(railGroupBlock) && /openResearchModal\(\)/.test(railGroupBlock) && /data-view="knowledge"/.test(railGroupBlock) && /openSheet\('knowledge'\)/.test(railGroupBlock) && /i-clock/.test(railGroupBlock) && /i-tool/.test(railGroupBlock) && /i-globe/.test(railGroupBlock) && /i-archive/.test(railGroupBlock) && /id="sheetScrim"/.test(html) && /function openSheet/.test(js) && /function closeSheet/.test(js));
ok('扁平设置导航（无域标题）', !/class="snav-domain"/.test(html));
ok('会话栏底部已精简', !/id="sideConn"/.test(html) && !/id="sideFoot"/.test(html) && !/id="archivedBox"/.test(html) && !/class="archivedbox"/.test(html));
ok('图标轨悬停气泡', /data-label="会话"/.test(html) && /data-label="设置"/.test(html) && /\[data-label\]:hover::after/.test(css));
ok('图标轨展开显示文字', /class="rail-logo"[^>]*data-onclick="toggleRailExpanded\(\)"/.test(html) && /body\.rail-expanded \{ --rail-w: 132px/.test(css) && /body\.rail-expanded \.side-rail \.rail-btn\[data-label\]::after/.test(css) && /function toggleRailExpanded/.test(js) && /win7h\.rail\.expanded/.test(js) && /rail-expanded-labels/.test(probe));
ok('Logo 即开关且位置固定', /id="railToggleBtn"/.test(html) && /\.rail-logo \{[^}]*align-self: flex-start;[^}]*margin-left: 6px/.test(css) && /body\.rail-expanded \.rail-logo \{ background:/.test(css) && /function syncRailToggle/.test(js) && /rail-toggle-anchor/.test(probe));
ok('图标轨无独立箭头按钮', !/railExpandBtn|rail-expand-btn/.test(html) && !/rail-expand-btn/.test(css) && !/railExpandBtn/.test(js));
ok('图标轨底部无分隔线', !/\.rail-bottom\s*\{[^}]*border-top/.test(css));
ok('收起会话只收会话列', /data-onclick="toggleSessionDrawer\(\)"[^>]*title="收起会话"/.test(html) && /body\.drawer-collapsed \.side-drawer \{ display: none; \}/.test(css) && /win7h\.drawer\.collapsed/.test(js) && /id="sessionToggleBtn"/.test(html));
ok('收起/展开按钮位置固定', /button\.session-toggle-btn \{[^}]*position: absolute;[^}]*left: calc\(var\(--rail-w\) \+ var\(--sp-3\)\)/.test(css) && /id="sessionToggleBtn"/.test(html));
ok('收起会话不压垮设置/整栏收起', /body\.drawer-collapsed:not\(\.side-collapsed\):not\(\[data-view="settings"\]\) \.app/.test(css));
ok('主色悬停锁定前景色', /button\.primary:hover \{[^}]*color: var\(--text-on-accent\)/.test(css) && /\.drawer-head \.newchat\.primary:hover/.test(css));
ok('热力图收起用内存态', /let heroActCollapsed=lsGet/.test(js) && /heroActCollapsed=!heroActCollapsed/.test(js));
ok('浏览器内容在自动化 Sheet', !/settingsTab==='browser'/.test(js) && /data-auto-panel="browser"/.test(js));
const heroBlock = (html.match(/<div class="emptyhero"[\s\S]*?<div class="emptychips"/) || [''])[0];
ok('工作台直达统一由 Ctrl+K 置顶', !/class="snav-quick"/.test(html) && !/snav-quick/.test(css) && /group:t\('工作台直达'\)/.test(js) && js.indexOf("group:t('工作台直达')") < js.indexOf("group:t('快捷操作')") && /label:t\('定时任务与自动化'\)/.test(js));
ok('副标题已移除，状态栏无隐私说明与状态点', !!heroBlock && !/只存在这台电脑/.test(heroBlock) && !/<p>读代码、改文件/.test(heroBlock) && !/\.emptyhero p \{/.test(css) && /\.emptychips \{[\s\S]*?margin-top: var\(--sp-3\)/.test(css) && !/id="statusPrivacy"/.test(html) && !/class="statusdot"/.test(html) && !/\.status-privacy/.test(css) && !/\.statusdot\s*\{/.test(css));
ok('每个工具分区都有 sub', (js.match(/sub:'[^']+'/g) || []).length >= 11);
ok('研究/市场/后台任务状态用徽标', /\$\{autoStatusPill\(r\.status\)\}/.test(js) && /\$\{statusPillText\(state\)\}/.test(js) && /\$\{statusPillText\(bgIt\.status\)\}/.test(js));
ok('表格全部包 table-wrap', (js.match(/<table class="usage-table"/g) || []).length === (js.match(/table-wrap[^"]*"><table class="usage-table"/g) || []).length);
ok('主题卡打开即同步选中态', /syncThemeCards\(\);\s*syncCustomPreview\(\);\s*break/.test(js));
ok('主色新建按钮图标用前景色', /\.drawer-head \.newchat\.primary \.ico \{ color: var\(--text-on-accent\); \}/.test(css));
ok('确认框保留换行', /#confirmText \{ white-space: pre-line; \}/.test(css));
ok('顶栏无重复分段页签', !/class="ctab/.test(html) && !/setChatTab/.test(js));
ok('状态栏未被隐藏', !/\.statusbar\s*\{[^}]*display:\s*none/.test(css));
ok('.toolmsg .tool 仍是 details', /document\.createElement\('details'\);\s*card\.className='tool'/.test(js));
ok('.final-label 仍会插入', /className='final-label'/.test(js));
ok('.older-btn 仍存在', /className='older-btn'/.test(js));
ok('tool-emoji 检查已更新为 SVG', !/tool-emoji/.test(probe) && /tool-icon-svg/.test(probe));

// ── 7. 新增能力 ──
section('新增能力');
ok('侧栏会话搜索', /id="sessionSearch"/.test(html) && /sessionSearch/.test(js));
ok('运行时合并胶囊', /id="runtimeChip"/.test(html) && /id="runtimeMenu"/.test(html) && /function toggleRuntimeMenu/.test(js) && /function applyRuntime/.test(js));
ok('工具栏无 @ 按钮（键盘 @ 保留）', !/data-onclick="openAssist\('@'\)"/.test(html) && /function openAssist/.test(js) && /function updateAssist/.test(js));
ok('输入框 @ 和 / 内联高亮', /id="inputWrap"/.test(html) && /id="inputBackdrop"/.test(html) && /\.composer-tok-at/.test(css) && /\.composer-tok-slash/.test(css) && /function syncInputBackdrop/.test(js) && /is-composing/.test(js) && /is-composing/.test(css));
ok('批次1交互与性能保护（原地高亮/草稿隔离/防抖查找/重试）', /function syncAssistSel/.test(js) && /function syncPaletteSel/.test(js) && /function saveSessionDraft/.test(js) && /function restoreSessionDraft/.test(js) && /function scheduleChatFind/.test(js) && /function onChatFindKeydown/.test(js) && /function onSessionSearchKeydown/.test(js) && /function addErrorRetryAction/.test(js) && /\.err-retry-btn/.test(css));
ok('批次2日常体验（用户气泡高亮/历史回填/图片预览/工具复制）', /function renderUserTextInto/.test(js) && /\.user-ctx-badge/.test(css) && /function recordSentPrompt/.test(js) && /id="imgPreviewModal"/.test(html) && /function previewAttachment/.test(js) && /function makeToolCopyBtn/.test(js) && /\.tool-copy-btn/.test(css));
ok('批次3深度体验（浮层互斥收口/代码块自动换行）', /function closeComposerPopups/.test(js) && /\.md-wrap/.test(css) && /\.md-code\.is-wrapped/.test(css));
ok('输入框遥测条与上下文胶囊位置', /id="ctxPill"/.test(html) && /class="composerright"[\s\S]{0,400}id="ctxPill"[\s\S]{0,300}id="runtimeChip"/.test(html) && !/id="statusbar"[\s\S]{0,300}id="ctxPill"/.test(html) && /composerright \.ctxpill \{ display: none/.test(css) && /short\+' · '\+t\(EFFORT_LABELS/.test(js) && !/· 思考'\+t?\(EFFORT_LABELS/.test(js) && /function renderBusyTelemetry/.test(js) && /function refreshIdleTelemetry/.test(js));
ok('空态活跃度热力图', /id="heroActivity"/.test(html) && /id="heroMini"/.test(html) && /id="heroSummary"/.test(html) && html.indexOf('id="emptychips"') < html.indexOf('id="heroActivity"') && /\.heroactivity \{[\s\S]*?margin: var\(--sp-4\) auto 0/.test(css) && !/\.heroactivity \{[^}]*position: absolute/.test(css) && /\.heroactivity \{[\s\S]*?max-width: var\(--read-w\)/.test(css) && /\.heroactivity:not\(\.is-collapsed\) \{[^}]*border: 1px solid/.test(css) && /\.pane\.is-empty \.chatwrap \{[^}]*justify-content: flex-start/.test(css) && /\.emptyhero \{[\s\S]*?top: -24px[\s\S]*?margin-top: auto/.test(css) && /hero-expand-anchored/.test(probe) && !/hero-metric-btn/.test(html) && !/hero-group-filter/.test(html) && /function renderHeroActivity/.test(js) && /usageOverview\('year'/.test(js) && /let heroActCollapsed=lsGet\('win7h.hero.act.collapsed'\)!=='0'/.test(js));
ok('热力图绿色色阶令牌', ['--act-heat-0', '--act-heat-4'].every(t => css.includes(t)));
ok('空态输入框贴底', /\.pane\.is-empty \.chatwrap \{[^}]*flex: 1 1 auto/.test(css) && !/\.pane\.is-empty \{ justify-content: center/.test(css) && /empty-composer-bottom/.test(probe));
ok('分组树结构', /groupblock/.test(js) && /group-items/.test(css) && /win7h\.side\.collapsedgroups/.test(js));
ok('主题切换入口', /label:t\('切换主题'\)/.test(js) && /function cycleTheme/.test(js) && /id="s_theme"/.test(js) && !/id="themeBtn"/.test(html) && !/themebtn/.test(css));
ok('命令/跳转键帽提示', /<kbd>Ctrl\+K<\/kbd>/.test(html) && /<span class="cmdlabel"[^>]*>命令\/跳转<\/span>/.test(html));
ok('空态起手建议', /class="emptychips"/.test(html) && /function fillPrompt/.test(js));
ok('API Key 显示切换', /function toggleKeyVisible/.test(js) && /id="s_keyToggle"/.test(js));
ok('设置脏值指示', /id="dirtyBadge"/.test(html) && /markSettingsDirty/.test(js));
ok('设置自动保存', /function flushSettingsAutoSave/.test(js) && /function saveBrowserCfg/.test(js) && /id="autosaveStatus"/.test(html));
ok('始终允许二次确认', /alwaysArmed/.test(js));
ok('diff 片段计数', /diffCountUpdate/.test(js) && /id="diffCount"/.test(js) || /diffCountUpdate/.test(js));
ok('焦点陷阱', /function trapFocus/.test(js));
ok('运行时计时', /tickElapsed/.test(js));
ok('诊断包一键导出', /exportDiagnosticsUI/.test(js) && /id="diagDump"/.test(js) && /id="noticesMsg"/.test(js));
ok('输入框拖拽/粘贴附件', /bindAttachmentDrop/.test(js) && /addAttachments/.test(js) && /id="attachBar"/.test(html) && /id="attachInput"/.test(html));
ok('审批默认焦点在拒绝', /focusModal\('modal','#mCancel'\)/.test(js));

// ── 8. 关键行为回归 ──
section('关键行为回归');
ok('自动滚动保护保留', /autoScroll=chat\.scrollTop\+chat\.clientHeight>=chat\.scrollHeight-40/.test(js));
ok('流式渲染保留', /renderMarkdownAndFollow/.test(js));
ok('Markdown 代码块/表格', /md-code/.test(js) && /md-table/.test(js) && /md-quote/.test(js));
ok('工具折叠记忆保留', /w7h\.tools\./.test(js));
ok('发送前未配置跳设置', /还没配置模型，先填端点和 API Key/.test(js) && /function focusFirstMissing/.test(js));
ok('slash 命令保留', /window\.slash/.test(js));
ok('Ctrl+K 面板保留', /toLowerCase\(\)==='k'/.test(js));
ok('Ctrl+, 设置快捷键', /e\.key===','/.test(js) && /showView\('settings'\)/.test(js));
ok('Esc 关闭保留', /e\.key==='Escape'/.test(js));
ok('侧栏抽屉开关', /function toggleSide/.test(js) && /body\.side-open \.side/.test(css));
ok('设置脏值清除', /function clearSettingsDirty/.test(js) && /id="dirtyBadge"/.test(html));

// ── 9. 商用级界面重构（SPEC-032）──
section('商用级界面重构');
ok('双主力主题注册表', /const THEME_CATALOG=\[/.test(js) && /id:'light'/.test(js) && /id:'dark'/.test(js));
ok('主题切换入口无顶栏图标', !/theme-ico-moon|theme-ico-sun/.test(html) && !/\.themebtn/.test(css) && /label:t\('切换主题'\)/.test(js) && /function cycleTheme/.test(js));
ok('设置页外观卡与自定义色', /settings-look-split-cards|theme-grid/.test(js) && /theme-card-custom/.test(js) && /function applyCustomAccent/.test(js) && /function applyCustomThemeFields/.test(js) && /s_accent_bg/.test(js) && (js.match(/主题令牌集中在 app\.css/g) || []).length === 1);
ok('分段 Tab / 状态徽标 / 表格容器', /\.seg-tabs \{/.test(css) && /\.status-pill \{/.test(css) && /\.table-wrap \{/.test(css) && /\.settings-advanced \{/.test(css));
ok('扩展 4 段 Tab 保留 DOM', /data-ext-panel="market"/.test(js) && /data-ext-panel="installed"/.test(js) && /data-ext-panel="skills"/.test(js) && /data-ext-panel="mcp"/.test(js));
ok('自动化 3 段 Tab 保留 DOM', /data-auto-panel="sched"/.test(js) && /data-auto-panel="watch"/.test(js) && /data-auto-panel="runs"/.test(js));
ok('扩展页合并助理入口', /startSkillFromButton/.test(js) && /startMCPFromButton/.test(js) && /openAgentModal/.test(js));
ok('无原生 window.confirm', !/window\.confirm\(/.test(js));
ok('空态 Logo 无 drop-shadow 滤镜', !/filter:\s*drop-shadow/.test(css) && /body\.vm-mode \.hero-logo \{ box-shadow: none; \}/.test(css));
ok('热力图可收起', /function toggleHeroActivity/.test(js) && /win7h\.hero\.act\.collapsed/.test(js));
ok('命令面板分组', /\.palette-group/.test(css) && /group:t\('工作台'\)/.test(js) && /group:t\('系统设置'\)/.test(js));
ok('高对比主题兼容保留', /body\[data-theme="hc"\]/.test(css));

console.log('\n' + '─'.repeat(46));
console.log(`通过 ${pass} · 失败 ${fail}`);
process.exit(fail ? 1 : 0);
