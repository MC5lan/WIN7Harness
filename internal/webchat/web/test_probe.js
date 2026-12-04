(async function () {
  'use strict';
  try {
  const checks = [];
  const errors = [];
  const started = Date.now();
  window.addEventListener('error', e => errors.push(String(e.message || e.error || 'window.onerror')));
  window.addEventListener('unhandledrejection', e => errors.push(String(e.reason || 'unhandledrejection')));
  const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
  const $ = id => document.getElementById(id);
  const check = (name, ok, detail) => {
    checks.push({ name: name, ok: !!ok, detail: detail == null ? '' : String(detail) });
  };
  const call = async (name, fn) => {
    try { const value = await fn(); check(name, true, value == null ? '' : JSON.stringify(value).slice(0, 220)); return value; }
    catch (e) { check(name, false, String(e)); return null; }
  };
  const waitFor = async (fn, ms) => {
    const until = Date.now() + ms;
    while (Date.now() < until) { try { if (fn()) return true; } catch (_) {} await sleep(100); }
    return false;
  };

  check('page-loaded', !!document.body && !!$('input') && typeof window.state === 'function');
  const appShell = document.querySelector('.app');
  check('css-applied', !!appShell && getComputedStyle(appShell).display === 'grid',
    appShell ? getComputedStyle(appShell).display : 'missing .app');
  const ready = await waitFor(() => typeof window.state === 'function' && $('input'), 10000);
  check('bindings-ready', ready);
  if (!ready) {
    try { await window.testReport(JSON.stringify({ ok: false, checks: checks, errors: errors, ms: Date.now() - started })); } catch (_) {}
    return;
  }

  const initial = await call('backend.state', () => window.state());
  check('initial-not-ready', initial && initial.ready === false, initial && initial.note);
  if ($('onboardModal') && $('onboardModal').classList.contains('on')) {
    window.closeOnboard(false);
    check('onboarding-close', !$('onboardModal').classList.contains('on'));
  } else {
    check('onboarding-not-blocking', true);
  }

  const input = $('input');
  input.value = 'probe input';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  check('composer-editable', !input.disabled && input.value === 'probe input', input.value);
  check('composer-attachments', !!$('attachBar') && !!$('attachInput') && typeof addAttachments === 'function' && typeof window.attachFiles === 'function' && typeof window.sendWithAttachments === 'function');
  check('mcp-reload-binding', typeof window.reloadMCP === 'function' && typeof reloadMCPUI === 'function');
  try {
    const dt = new DataTransfer();
    dt.items.add(new File(['probe attachment'], 'probe-note.txt', { type: 'text/plain' }));
    $('composerBox').dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: dt }));
    await sleep(900);
    const chip = document.querySelector('#attachBar .attachitem');
    check('composer-attachment-drop', !!chip, chip ? chip.textContent.trim() : 'missing chip');
    if (chip) { const rm = chip.querySelector('.attachremove'); if (rm) rm.click(); }
    await sleep(100);
  } catch (e) {
    check('composer-attachment-drop', false, String(e));
  }
  input.value = 'probe send';
  $('send').click();
  await sleep(250);
  input.value = '';
  check('composer-send-before-config-opens-settings', $('settingspane') && !$('settingspane').hidden);

  for (const view of ['automation', 'chat', 'settings']) {
    const el = document.querySelector('.navitem[data-view="' + view + '"]');
    if (!el) { check('nav-' + view, false, 'missing button'); continue; }
    el.click();
    await sleep(100);
    const pane = view === 'chat' ? $('chatpane') : view === 'automation' ? $('automationpane') : $('settingspane');
    check('nav-' + view, !!pane && !pane.hidden);
  }

  window.showView('settings');
  const sideStyle = getComputedStyle(document.querySelector('.side'));
  const settingsRect = $('settingspane').getBoundingClientRect();
  check('settings-full-window', sideStyle.display === 'none' && settingsRect.width >= innerWidth - 2,
    sideStyle.display + '/' + settingsRect.width + '/' + innerWidth);
  check('settings-brand', !!document.querySelector('.snav-brand'), !!document.querySelector('.snav-brand'));
  const tabs = Array.from(document.querySelectorAll('.snavitem'));
  check('settings-tabs-count', tabs.length >= 10, tabs.length);
  for (const tab of tabs) {
    const name = tab.dataset.tab || 'unknown';
    tab.click();
    // 设置页有异步读取；固定 sleep 100ms 在负载高时会误判“没有控件”。
    await waitFor(() => {
      const c = $('settingsContent');
      const t = c ? c.textContent.trim() : '';
      return t.length > 0 && !t.includes('正在读取') && !t.includes('正在运行');
    }, 2500);
    const content = $('settingsContent');
    check('settings-' + name, !!content && content.textContent.trim().length > 0, content ? content.textContent.trim().slice(0, 80) : 'missing');
    const controlCount = content ? content.querySelectorAll('input, select, textarea, button').length : 0;
    const readOnlyPage = name === 'workspace' || name === 'usage';
    check('settings-controls-' + name, controlCount > 0 || readOnlyPage, controlCount);
    if (name === 'notices') {
      const exportBtn = content && content.querySelector('[data-onclick="exportDiagnosticsUI()"]');
      check('settings-notices-diagnostic-export', !!(exportBtn && $('diagDump') && $('noticesMsg')), content ? content.textContent.trim().slice(0, 120) : 'missing');
    }
  }

  const brandHome = document.querySelector('.snav-logo');
  check('settings-brand-button', !!brandHome && brandHome.tagName === 'BUTTON', brandHome ? brandHome.tagName : 'missing');
  if (brandHome) {
    brandHome.click();
    await sleep(80);
    const active = document.querySelector('.snavitem.active');
    check('settings-brand-home', !!active && active.dataset.tab === 'model', active ? active.dataset.tab : 'missing');
  }

  const composerModel = $('composerModel');
  check('composer-model-select', !!composerModel && composerModel.tagName === 'SELECT', composerModel ? composerModel.tagName : 'missing');
  window.showView('settings');
  window.setSettingsTab('model');
  const modelList = $('s_modelList');
  check('settings-model-list', !!modelList && modelList.options.length > 0, modelList ? modelList.options.length : 0);
  if (modelList && modelList.options.length) {
    modelList.selectedIndex = 0;
    modelList.dispatchEvent(new Event('change', { bubbles: true }));
    check('settings-model-pick', $('s_model').value === modelList.value, $('s_model').value);
  }
  const catalog = $('s_modelCatalog');
  check('settings-model-catalog', !!catalog && catalog.textContent.trim().length > 0, catalog ? catalog.textContent.trim().slice(0, 80) : 'missing');
  check('settings-model-filter', !!$('s_modelFilter'), $('s_modelFilter') ? $('s_modelFilter').type : 'missing');
  const ddl = id => { const el = $(id); return el && el.tagName === 'SELECT' ? el.options.length : -1; };
  check('settings-temp-select', ddl('s_temp') >= 6, ddl('s_temp'));
  check('settings-context-select', ddl('s_ctx') >= 6, ddl('s_ctx'));
  check('settings-maxtok-select', ddl('s_maxtok') >= 5, ddl('s_maxtok'));
  check('settings-maxround-select', ddl('s_maxrounds') >= 5, ddl('s_maxrounds'));
  window.openSettingsTab('look');
  check('settings-fontscale-select', ddl('s_fontscale') >= 5, ddl('s_fontscale'));
  window.openSettingsTab('budget');
  check('settings-budget-select', ddl('s_budget') >= 5, ddl('s_budget'));
  check('settings-subto-select', ddl('s_subto') >= 5, ddl('s_subto'));
  window.openSettingsTab('auto');
  check('settings-maxtasks-select', ddl('s_maxtasks') >= 5, ddl('s_maxtasks'));
  window.openSettingsTab('network');
  check('settings-timeout-select', ddl('s_timeout') >= 5, ddl('s_timeout'));
  window.openSettingsTab('model');

  for (const ctab of Array.from(document.querySelectorAll('.ctab'))) {
    const name = ctab.dataset.ctab || 'unknown';
    ctab.click();
    await sleep(100);
    check('ctab-' + name, true);
  }
  window.showView('chat');
  check('chat-sidebar-restored', getComputedStyle(document.querySelector('.side')).display !== 'none',
    getComputedStyle(document.querySelector('.side')).display);
  window.openPalette();
  check('palette-open', $('palette') && !$('palette').hidden);
  if ($('paletteInput')) {
    $('paletteInput').value = '设置';
    window.renderPalette('设置');
  }
  check('palette-filter', $('paletteList') && $('paletteList').children.length > 0, $('paletteList') ? $('paletteList').children.length : 0);
  window.openPalette();
  window.renderPalette('');
  const paletteCount = window.paletteCommands ? window.paletteCommands().length : 0;
  check('palette-command-count', paletteCount >= 15, paletteCount);
  window.runPalette(0);
  check('palette-run', $('palette').hidden);
  window.closePalette();
  check('palette-close', $('palette').hidden);

  window.showModal('probe', 'tinytrace');
  check('confirm-modal-open', $('modal').classList.contains('on'));
  window.hideModal();
  check('confirm-modal-close', !$('modal').classList.contains('on'));

  if (typeof window.showDiff === 'function') {
    window.showDiff({ title: 'probe', path: 'probe.txt', allow_partial: true, hunks: [{ title: 'hunk', lines: [{ old: 1, new: 1, prefix: '+', text: 'probe' }] }] });
    check('diff-modal-open', $('modal').classList.contains('on'));
    window.hideModal();
    check('diff-modal-close', !$('modal').classList.contains('on'));
  }
  if (typeof window.showSessionMenu === 'function') {
    window.showSessionMenu({ id: 'probe', title: 'probe' }, 20, 20);
    check('session-menu-open', $('sessionMenu') && !$('sessionMenu').hidden);
    window.hideSessionMenu();
    check('session-menu-close', !$('sessionMenu') || $('sessionMenu').hidden);
    window.showRename({ id: 'probe', title: 'probe' });
    check('rename-modal-open', $('renameModal').classList.contains('on'));
    window.closeRename();
    window.showDelete({ id: 'probe', title: 'probe' });
    check('delete-modal-open', $('deleteModal').classList.contains('on'));
    window.closeDelete();
  }
  if (typeof window.portablePrompt === 'function') {
    window.portablePrompt('unlock');
    check('portable-modal-open', $('pwdModal').classList.contains('on'));
    window.hidePortable();
    check('portable-modal-close', !$('pwdModal').classList.contains('on'));
  }

  window.openSettingsTab('look');
  const theme = $('s_theme');
  if (theme) {
    theme.value = 'dark';
    theme.dispatchEvent(new Event('change', { bubbles: true }));
    check('theme-dark-preview', document.body.dataset.theme === 'dark', document.body.dataset.theme);
    theme.value = 'light';
    theme.dispatchEvent(new Event('change', { bubbles: true }));
    check('theme-light-preview', document.body.dataset.theme === 'light', document.body.dataset.theme);
  } else {
    check('theme-control', false, 'missing s_theme');
  }

  window.openSettingsTab('model');
  await sleep(150);
  if ($('s_base')) $('s_base').value = 'http://127.0.0.1:9/v1';
  if ($('s_model')) $('s_model').value = 'probe-model';
  if ($('s_key')) $('s_key').value = 'sk-probe-test';
  await call('backend.saveSettings', () => window.saveSettingsForm());
  let configured = null;
  for (let i = 0; i < 24; i++) {
    configured = await window.state().catch(() => null);
    if (configured && configured.ready) break;
    await sleep(250);
  }
  check('model-configured-ready', configured && configured.ready === true, configured && configured.note);
  const configuredSettings = await call('backend.settings-configured', () => window.settings());
  check('api-key-persisted', configuredSettings && configuredSettings.has_key === true);
  check('composer-still-editable', !$('input').disabled);
  if ($('composerModel')) $('composerModel').value = 'probe-model';
  if ($('composerEffort')) {
    $('composerEffort').value = 'high';
    $('composerEffort').dispatchEvent(new Event('change', { bubbles: true }));
    await sleep(300);
  }
  check('effort-control', $('composerEffort') && $('composerEffort').value === 'high');

  await call('backend.usage', () => window.usage());
  await call('backend.workspace', () => window.workspace());
  await call('backend.extensions', () => window.extensions());
  await call('backend.automation', () => window.automation());
  await call('backend.notices', () => window.notices());
  await call('backend.compare', () => window.compareSessions('', ''));
  await call('backend.remote-state', () => window.remoteState());
  await call('backend.mcp-templates', () => window.mcpTemplates());
  await call('backend.portable-status', () => window.portableStatus());
  await call('backend.diagnostics', () => window.diagnostics());

  const created = await call('backend.session-new', () => window.sessionNew());
  const id = created && created.session_id;
  if (id) {
    await call('backend.session-rename', () => window.sessionRename(id, 'probe session'));
    await call('backend.session-archive', () => window.sessionArchive(id, true));
    await call('backend.session-restore', () => window.sessionArchive(id, false));
    await call('backend.session-delete', () => window.sessionDelete(id));
  } else {
    check('backend.session-new-id', false);
  }

  const beforePhases = document.querySelectorAll('.msg').length;
  window.agentEvent({ kind: 'reasoning', text: 'probe think 1' });
  window.agentEvent({ kind: 'content', text: 'probe draft 1' });
  window.agentEvent({ kind: 'tool_start', id: 'probe-tool', name: 'read_file', args: '{}' });
  window.agentEvent({ kind: 'tool_end', id: 'probe-tool', err: false, dur_ms: 12, text: 'ok' });
  window.agentEvent({ kind: 'reasoning', text: 'probe think 2' });
  window.agentEvent({ kind: 'content', text: 'probe conclusion' });
  window.agentEvent({ kind: 'turn_end', usage: { total_tokens: 1 } });
  const afterPhases = document.querySelectorAll('.msg').length;
  check('phase-rounds', afterPhases >= beforePhases + 3, afterPhases - beforePhases);
  check('phase-final', !!document.querySelector('.msg.final .final-label'), document.querySelectorAll('.msg.final').length);
  const liveTool = document.querySelector('.toolmsg .tool');
  check('phase-tool-collapsible', !!liveTool && liveTool.tagName === 'DETAILS', liveTool ? liveTool.tagName : 'missing');
  check('phase-tool-open', !!liveTool && liveTool.open, liveTool ? liveTool.open : false);
  window.renderHistory([{ role: 'assistant', text: '历史', tools: [{ name: 'grep', args: '{}' }] }]);
  const historyTool = document.querySelector('.toolmsg .tool');
  check('phase-history-tool-collapsed', !!historyTool && historyTool.open === false, historyTool ? historyTool.open : 'missing');
  // 图标已从 emoji 换成 SVG 精灵：Win7 SP1 没有彩色 emoji 字体。
  check('tool-icon-svg', !!historyTool && !!historyTool.querySelector('summary svg use'),
    historyTool ? (historyTool.querySelector('summary .tlabel') || {}).textContent : 'missing');

  window.agentEvent({ kind: 'content', text: '**加粗** 与 `代码`' });
  window.agentEvent({ kind: 'turn_end', usage: { total_tokens: 1 } });
  check('markdown-bold', document.querySelectorAll('.msg:not(.toolmsg) .bubble strong').length > 0,
    document.querySelectorAll('.msg:not(.toolmsg) .bubble strong').length);
  const mdProbe = document.createElement('div');
  formatMarkdownInto(mdProbe, '## 标题\n\n```go\nfmt.Println("x")\n```\n\n| a | b |\n| --- | --- |\n| 1 | 2 |');
  const codeProbe = mdProbe.querySelector('.md-code code');
  check('markdown-blocks', !!mdProbe.querySelector('.md-h') && !!codeProbe && codeProbe.textContent.indexOf('fmt.Println') >= 0 && !!mdProbe.querySelector('.md-table'),
    codeProbe ? codeProbe.textContent : 'missing code');

  window.showView('chat');
  window.renderHistory([{ role: 'WIN7 Harness', text: 'start' }]);
  const longText = Array.from({ length: 100 }, (_, i) => '自动滚动检查行 ' + i).join('\n');
  window.agentEvent({ kind: 'content', text: longText });
  await sleep(250);
  const scrollable = chat.scrollHeight > chat.clientHeight + 20;
  check('stream-auto-scroll', scrollable && chat.scrollTop + chat.clientHeight >= chat.scrollHeight - 8,
    chat.scrollTop + '/' + chat.clientHeight + '/' + chat.scrollHeight);
  chat.scrollTop = 0;
  chat.dispatchEvent(new Event('scroll', { bubbles: true }));
  window.agentEvent({ kind: 'content', text: '\n' + longText });
  await sleep(250);
  check('stream-respect-user-scroll', chat.scrollTop < 50, chat.scrollTop);

  const many = [];
  for (let i = 0; i < 200; i++) many.push({ role: 'user', text: 'm' + i });
  window.renderHistory(many);
  const older = document.querySelector('.older-btn');
  check('history-window', !!older && document.querySelectorAll('.msg').length <= 121, document.querySelectorAll('.msg').length);
  if (older) {
    older.click();
    check('history-expand', document.querySelectorAll('.msg').length >= 200, document.querySelectorAll('.msg').length);
  }

  window.renderHistory([{ role: 'assistant', text: 'x', tools: [{ name: 'grep', args: '{}' }] }]);
  window.setToolOpen(appState.session_id + ':0:0', false);
  window.renderHistory([{ role: 'assistant', text: 'x', tools: [{ name: 'grep', args: '{}' }] }]);
  const remembered = document.querySelector('.toolmsg .tool');
  check('collapse-memory', !!remembered && remembered.open === false, remembered ? remembered.open : 'missing');

  window.confirmRequest({ title: '需要授权：run_command', detail: 'echo ok', tool: 'run_command' });
  check('confirm-options', !document.getElementById('mAlwaysTool').hidden && !document.getElementById('mSessionTool').hidden,
    document.getElementById('mAlwaysTool').hidden);
  document.getElementById('modal').classList.remove('on');
  window.confirmRequest({ title: '预算即将用完', detail: '继续吗' });
  check('confirm-options-hidden', document.getElementById('mAlwaysTool').hidden && document.getElementById('mSessionTool').hidden,
    document.getElementById('mAlwaysTool').hidden);
  document.getElementById('modal').classList.remove('on');

  window.showView('chat');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: ',', ctrlKey: true, bubbles: true }));
  check('shortcut-settings', !!$('settingspane') && !$('settingspane').hidden);
  window.showView('chat');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
  check('shortcut-palette', !!$('palette') && !$('palette').hidden);
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  check('shortcut-escape-palette', !!$('palette') && $('palette').hidden);
  window.toggleSide(true);
  check('sidebar-open', document.body.classList.contains('side-open'));
  window.toggleSide(false);
  check('sidebar-close', !document.body.classList.contains('side-open'));
  window.showView('settings');
  window.setSettingsTab('model');
  const dirtyKey = $('s_key');
  if (dirtyKey) {
    dirtyKey.value = 'probe-dirty-key';
    dirtyKey.dispatchEvent(new Event('input', { bubbles: true }));
  }
  check('settings-dirty-indicator', !!$('dirtyBadge') && !$('dirtyBadge').hidden);
  window.clearSettingsDirty();
  check('settings-dirty-clear', !!$('dirtyBadge') && $('dirtyBadge').hidden);

  const buttons = Array.from(document.querySelectorAll('button')).filter(b => !b.disabled);
  check('button-probe-count', buttons.length > 0, buttons.length);
  check('ui-errors', errors.length === 0, errors.join(' | '));
  const failed = checks.filter(c => !c.ok);
  const report = {
    ok: failed.length === 0,
    started: new Date(started).toISOString(),
    duration_ms: Date.now() - started,
    user_agent: navigator.userAgent,
    checks: checks,
    failures: failed,
    errors: errors,
    buttons: buttons.length
  };
  try { await window.testReport(JSON.stringify(report, null, 2)); } catch (e) { document.title = 'probe-report-error'; }
  } catch (e) {
    const fatal = String(e && e.stack || e);
    try { await window.testReport(JSON.stringify({ ok: false, checks: [], failures: [], errors: [fatal], fatal: fatal }, null, 2)); } catch (_) {}
  }
})();
