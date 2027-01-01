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

  const pageReady = await waitFor(() => !!document.body && !!$('input') && typeof window.state === 'function', 10000);
  check('page-loaded', pageReady);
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
  check('side-footer-removed', !$('sideConn') && !$('sideFoot') && !$('archivedBox'),
    'connection/archive footer removed');
  // 副标题已移除，建议按钮上移贴近标题；状态栏不再放置隐私说明与状态点。
  const emptyHeroEl = $('emptyHero');
  const statusBar = $('statusbar');
  check('hero-no-subtitle', !!emptyHeroEl && !emptyHeroEl.querySelector('p') && !/读代码、改文件/.test(emptyHeroEl.textContent)
    && !!emptyHeroEl.querySelector('.emptychips') && emptyHeroEl.querySelectorAll('.emptychips button').length === 5,
    emptyHeroEl ? emptyHeroEl.querySelectorAll('.emptychips button').length + ' chips' : 'missing');
  check('statusbar-no-privacy-or-dot', !!statusBar && !$('statusPrivacy') && !statusBar.querySelector('.status-privacy')
    && !statusBar.querySelector('.statusdot') && !/配置只存在这台电脑上/.test(statusBar.textContent),
    statusBar ? statusBar.textContent.trim() : 'missing');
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
  // 输入框 @ 与 / 内联高亮（镜像层 + 纯文本快路径 + IME 保护）
  const inputWrap = $('inputWrap');
  const inputBd = $('inputBackdrop');
  input.value = '请查看 @文件:app.js 并解释';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  const atToks = inputBd ? Array.from(inputBd.querySelectorAll('.composer-tok-at')) : [];
  check('composer-highlight-at',
    !!inputWrap && inputWrap.classList.contains('has-tokens') && !!inputBd && !inputBd.hidden
    && atToks.length === 1 && atToks[0].textContent === '@文件:app.js'
    && inputBd.querySelectorAll('.composer-tok-slash').length === 0,
    atToks.map(n => n.textContent).join(','));
  input.value = '/theme 暗夜风格';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  const slashToks = inputBd ? Array.from(inputBd.querySelectorAll('.composer-tok-slash')) : [];
  check('composer-highlight-slash',
    !!inputWrap && inputWrap.classList.contains('has-tokens') && !!inputBd && !inputBd.hidden
    && slashToks.length === 1 && slashToks[0].textContent === '/theme'
    && inputBd.querySelectorAll('.composer-tok-at').length === 0,
    slashToks.map(n => n.textContent).join(','));
  input.value = '/plan 对比 user@example.com 和 /usr/bin/env 以及 @技能:review';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  const mixSlash = inputBd ? Array.from(inputBd.querySelectorAll('.composer-tok-slash')) : [];
  const mixAt = inputBd ? Array.from(inputBd.querySelectorAll('.composer-tok-at')) : [];
  check('composer-highlight-mixed-and-safe',
    mixSlash.length === 1 && mixSlash[0].textContent === '/plan'
    && mixAt.length === 1 && mixAt[0].textContent === '@技能:review',
    'slash=' + mixSlash.map(n => n.textContent).join(',') + ' at=' + mixAt.map(n => n.textContent).join(','));
  input.value = '普通输入内容';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  check('composer-highlight-plain-fastpath',
    !!inputWrap && !inputWrap.classList.contains('has-tokens') && !!inputBd && inputBd.hidden && !inputBd.firstChild,
    inputBd ? ('hidden=' + inputBd.hidden + ' children=' + inputBd.childNodes.length) : 'missing');
  input.value = '@文件:app.js';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  input.dispatchEvent(new Event('compositionstart', { bubbles: true }));
  const composingOn = !!inputWrap && inputWrap.classList.contains('is-composing');
  input.dispatchEvent(new Event('compositionend', { bubbles: true }));
  const composingOff = !!inputWrap && !inputWrap.classList.contains('is-composing') && inputWrap.classList.contains('has-tokens');
  check('composer-highlight-composing', composingOn && composingOff, 'on=' + composingOn + ' off=' + composingOff);
  input.value = '';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  if (typeof closeAssist === 'function') closeAssist();
  check('composer-attachments', !!$('attachBar') && !!$('attachInput') && !!$('attachMenu') && typeof toggleAttachMenu === 'function' && typeof addAttachments === 'function' && typeof window.attachFiles === 'function' && typeof window.sendWithAttachments === 'function');
  check('steer-ui', !!$('steerMode') && !!$('steerModeLabel') && typeof toggleSteerMode === 'function' && typeof steerMsg === 'function' && typeof window.steer === 'function');
  check('steer-queue-ui', !!$('steerQueueBar') && $('steerQueueBar').hidden
    && typeof window.steerQueueRemove === 'function' && typeof window.steerQueuePromote === 'function'
    && typeof window.steerQueueClear === 'function' && typeof window.steerQueueDrain === 'function'
    && typeof window.steerQueueChanged === 'function');
  check('mcp-reload-binding', typeof window.reloadMCP === 'function' && typeof reloadMCPUI === 'function');
  check('group-bindings', typeof window.sessionGroup === 'function' && typeof window.workGroupAdd === 'function' && typeof window.workGroupRemove === 'function');
  check('context-bindings', typeof window.contextList === 'function' && typeof window.contextResolve === 'function' && typeof window.slashList === 'function');
  check('assist-bindings', typeof window.copySkill === 'function' && typeof window.setPermMode === 'function');
  const ctx = await call('backend.context-list', () => window.contextList());
  check('context-list-shape', !!ctx && Array.isArray(ctx.files) && Array.isArray(ctx.sessions) && Array.isArray(ctx.skills), ctx ? Object.keys(ctx).join(',') : 'missing');
  const slashList = await call('backend.slash-list', () => window.slashList());
  check('slash-list-count', !!slashList && slashList.length >= 15, slashList ? slashList.length : 0);
  check('composer-group-chip', !!$('groupChip') && !!$('groupMenu') && $('groupChip').tagName === 'BUTTON', $('groupChip') ? $('groupChip').tagName : 'missing');
  window.toggleGroupMenu();
  check('group-menu-open', !!$('groupMenu') && !$('groupMenu').hidden);
  check('group-menu-search', !!$('groupSearch'));
  check('group-menu-count', !!$('groupMenuList') && $('groupMenuList').children.length > 0, $('groupMenuList') ? $('groupMenuList').children.length : 0);
  check('group-menu-actions', !!document.querySelector('[data-onclick="newGroupFromMenu()"]') && !!document.querySelector('[data-onclick="pickLocalFolderGroup()"]'));
  window.closeGroupMenu();
  check('group-menu-close', !!$('groupMenu') && $('groupMenu').hidden);
  // 胶囊箭头方向：默认朝下(rotate 90)，展开朝上(rotate -90)
  const gchev = document.querySelector('#groupChip .chev');
  if (gchev) {
    const closedTf = getComputedStyle(gchev).transform;
    window.toggleGroupMenu();
    // Force the first style recalc so the 120ms transition starts even while
    // software rendering is slow, then poll instead of a fixed sleep.
    void getComputedStyle(gchev).transform;
    await waitFor(() => getComputedStyle(gchev).transform !== closedTf, 1500);
    const openTf = getComputedStyle(gchev).transform;
    window.closeGroupMenu();
    check('groupchip-chevron-direction', !!closedTf && closedTf !== 'none' && openTf !== closedTf, closedTf + ' -> ' + openTf);
  } else {
    check('groupchip-chevron-direction', false, 'missing #groupChip .chev');
  }
  check('composer-at-button-removed', !document.querySelector('[data-onclick="openAssist(\'@\')"]'));
  check('notice-bell', !!$('bellBtn') && !!$('bellBadge'));
  const pchip = $('permChip');
  check('perm-chip-selector', !!pchip && pchip.tagName === 'BUTTON'
    && !!pchip.querySelector('#permChipLabel') && !!pchip.querySelector('.chev')
    && !!pchip.querySelector('use[href="#i-shield"]')
    && pchip.getAttribute('aria-haspopup') === 'menu'
    && String(pchip.getAttribute('data-onclick') || '').indexOf('togglePermMenu') >= 0
    && !!$('permMenu'), pchip ? pchip.getAttribute('data-onclick') : 'missing');
  window.togglePermMenu();
  check('perm-menu-open', !!$('permMenu') && !$('permMenu').hidden && !!pchip && pchip.classList.contains('open') && pchip.getAttribute('aria-expanded') === 'true');
  const pitems = document.querySelectorAll('#permMenu [data-mode]');
  const pcur = document.querySelector('#permMenu [data-mode].current');
  check('perm-menu-options', pitems.length === 3 && !!pcur && pcur.getAttribute('aria-checked') === 'true'
    && !!pcur.querySelector('.pcheck') && getComputedStyle(pcur.querySelector('.pcheck')).visibility === 'visible',
    pitems.length + ' items');
  if (pcur) pcur.click();
  await sleep(120);
  check('perm-menu-pick-current', !!$('permMenu') && $('permMenu').hidden && !!pchip && !pchip.classList.contains('open'));
  window.closePermMenu();
  const pchev = document.querySelector('#permChip .chev');
  if (pchev) {
    const closedTf = getComputedStyle(pchev).transform;
    window.togglePermMenu();
    // Force the first style recalc so the 120ms transition starts even while
    // software rendering is slow, then poll instead of a fixed sleep.
    void getComputedStyle(pchev).transform;
    await waitFor(() => getComputedStyle(pchev).transform !== closedTf, 1500);
    const openTf = getComputedStyle(pchev).transform;
    window.closePermMenu();
    check('permchip-chevron-direction', !!closedTf && closedTf !== 'none' && openTf !== closedTf, closedTf + ' -> ' + openTf);
  } else {
    check('permchip-chevron-direction', false, 'missing #permChip .chev');
  }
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
  try {
    const dt = new DataTransfer();
    dt.items.add(new File(['probe picked file'], 'probe-picked.txt', { type: 'text/plain' }));
    const fi = $('attachInput');
    fi.files = dt.files;
    fi.dispatchEvent(new Event('change', { bubbles: true }));
    await sleep(900);
    const chips = Array.from(document.querySelectorAll('#attachBar .attachitem'));
    const picked = chips.find(x => x.textContent.includes('probe-picked.txt'));
    check('composer-attachment-input', !!picked, picked ? picked.textContent.trim() : 'missing chip');
    if (picked) { const rm = picked.querySelector('.attachremove'); if (rm) rm.click(); }
    await sleep(100);
  } catch (e) {
    check('composer-attachment-input', false, String(e));
  }
  input.value = 'probe send';
  $('send').click();
  await sleep(250);
  input.value = '';
  check('composer-send-before-config-opens-settings', $('settingspane') && !$('settingspane').hidden);

  for (const view of ['extensions', 'automation', 'knowledge', 'settings']) {
    if (view === 'settings') {
      const el = document.querySelector('.navitem[data-view="settings"]');
      if (!el) { check('nav-settings', false, 'missing button'); continue; }
      el.click();
    } else {
      // SPEC-032：助理 / 自动化已移出极窄图标轨，统一由 Ctrl+K 全局命令面板置顶的「工作台直达」跳转。
      window.showView(view);
    }
    await sleep(150);
    const pane = view === 'automation' ? $('automationpane') : view === 'extensions' ? $('extensionspane') : view === 'knowledge' ? $('knowledgepane') : $('settingspane');
    check('nav-' + view, !!pane && !pane.hidden);
    if (view === 'automation' || view === 'extensions' || view === 'knowledge') {
      check('nav-' + view + '-keeps-sidebar', getComputedStyle(document.querySelector('.side')).display !== 'none',
        getComputedStyle(document.querySelector('.side')).display);
    }
    if (view === 'settings') {
      check('nav-settings-keeps-sidebar', document.body.classList.contains('sheet-open') && getComputedStyle(document.querySelector('.side')).display !== 'none',
        getComputedStyle(document.querySelector('.side')).display);
    }
  }
  window.showView('knowledge');
  await waitFor(() => {
    const c = $('knowledgeViewContent');
    const t = c ? c.textContent : '';
    return !!c && t.includes('资料库') && !t.includes('正在读取');
  }, 2500);
  const kvText = String(($('knowledgeViewContent') || {}).textContent || '');
  check('knowledge-view-page', kvText.includes('导入文档') && !!$('kbvSearch') && !!$('kbvFileInput'), kvText.slice(0, 80));
  window.showView('chat');
  await sleep(150);
  check('nav-chat', !!$('chatpane') && !$('chatpane').hidden);
  check('nav-chat-single-item', document.querySelectorAll('.navitem[data-view="chat"]').length === 1, document.querySelectorAll('.navitem[data-view="chat"]').length);
  const railGroupBtns = Array.from(document.querySelectorAll('#railExtraGroup button'));
  check('rail-extra-icons', railGroupBtns.length === 6
    && !!document.querySelector('#railExtraGroup button[data-view="automation"]')
    && !!document.querySelector('#railExtraGroup button[data-view="extensions"]')
    && railGroupBtns.some(b => b.getAttribute('data-onclick') === 'openResearchModal()')
    && railGroupBtns.some(b => b.getAttribute('data-onclick') === "openSheet('extensions')")
    && railGroupBtns.some(b => b.getAttribute('data-onclick') === "openSheet('knowledge')")
    && railGroupBtns.some(b => b.getAttribute('data-onclick') === "openToolSheet('usage')")
    && railGroupBtns.some(b => b.getAttribute('data-onclick') === "openToolSheet('workspace')")
    && railGroupBtns.every(b => !!b.querySelector('svg use')),
    railGroupBtns.length + ' icons');
  document.querySelector('#railExtraGroup button[data-view="automation"]').click();
  await sleep(250);
  check('sheet-open-from-rail', document.body.classList.contains('sheet-open') && !!$('automationpane') && !$('automationpane').hidden && $('automationpane').classList.contains('as-sheet') && !$('sheetScrim').hidden && !!$('chatpane') && !$('chatpane').hidden,
    'sheet=' + document.body.classList.contains('sheet-open') + ' chatHidden=' + ($('chatpane') ? $('chatpane').hidden : 'missing'));
  $('sheetScrim').click();
  await sleep(150);
  check('sheet-close-restores', !document.body.classList.contains('sheet-open') && !!$('automationpane') && $('automationpane').hidden && $('sheetScrim').hidden && !!$('chatpane') && !$('chatpane').hidden,
    'sheet=' + document.body.classList.contains('sheet-open') + ' paneHidden=' + ($('automationpane') ? $('automationpane').hidden : 'missing'));
  window.openSheet('extensions');
  await waitFor(() => String((($('extensionsViewContent') || {}).textContent) || '').includes('技能'), 2500);
  check('sheet-extensions-renders', document.body.classList.contains('sheet-open') && String((($('extensionsViewContent') || {}).textContent) || '').includes('技能'),
    String((($('extensionsViewContent') || {}).textContent) || '').slice(0, 60));
  window.closeSheet();
  window.openToolSheet('workspace');
  await waitFor(() => String((($('toolSheetBody') || {}).textContent) || '').includes('工作区'), 2500);
  check('tool-sheet-workspace', document.body.classList.contains('sheet-open') && String((($('toolSheetBody') || {}).textContent) || '').includes('工作区'),
    String((($('toolSheetBody') || {}).textContent) || '').slice(0, 60));
  window.closeSheet();
  window.showView('automation');
  await waitFor(() => document.querySelectorAll('#automationContent .seg-tab[data-auto-tab]').length === 4 && !!$('schedSpec'), 5000);
  await sleep(100);
  check('automation-schedule-form', !!$('schedSpec') && !!$('schedPrompt'));
  check('automation-watch-form', !!$('watchPath') && !!$('watchPrompt') && !!$('watchPatterns'));
  check('automation-runs-card', String($('automationContent').textContent || '').indexOf('最近运行') >= 0);
  check('automation-seg-tabs', document.querySelectorAll('#automationContent .seg-tab[data-auto-tab]').length === 4, document.querySelectorAll('#automationContent .seg-tab[data-auto-tab]').length);
  check('automation-panels-retained', document.querySelectorAll('#automationContent .auto-panel[data-auto-panel]').length === 4);
  check('automation-browser-tab', !!document.querySelector('#automationContent .seg-tab[data-auto-tab="browser"]') && !!$('browserContent'));
  window.setAutoSubTab('browser');
  await sleep(400);
  check('automation-browser-panel', !!document.querySelector('#automationContent .auto-panel[data-auto-panel="browser"]:not([hidden])') && String(($('browserContent') || {}).textContent || '').length > 0,
    String(($('browserContent') || {}).textContent || '').slice(0, 40));
  window.setAutoSubTab('sched');
  await sleep(120);
  check('automation-taskrun-binding', typeof window.taskRun === 'function' && typeof window.runScheduleNow === 'function');
  if ($('schedSpec') && $('schedPrompt')) {
    $('schedSpec').value = '30m';
    $('schedPrompt').value = 'probe schedule';
    await window.addScheduleForm();
    await sleep(250);
    check('automation-schedule-add', String($('automationContent').textContent || '').indexOf('probe schedule') >= 0);
    const auto = await window.automation().catch(() => null);
    const probeSched = auto && (auto.schedules || []).find(s => s.prompt === 'probe schedule');
    if (probeSched) await window.autoAction('removeSchedule', probeSched.id);
  }

  window.showView('extensions');
  await waitFor(() => {
    const c = $('extensionsViewContent');
    const t = c ? c.textContent : '';
    return !!c && t.includes('技能') && !t.includes('正在读取');
  }, 2500);
  const extText = String(($('extensionsViewContent') || {}).textContent || '');
  check('extensions-view-page', extText.includes('技能') && extText.includes('子代理') && extText.includes('MCP'), extText.slice(0, 100));
  check('extensions-view-panels', document.querySelectorAll('#extensionsViewContent .ext-panel[data-ext-panel]').length === 4,
    document.querySelectorAll('#extensionsViewContent .ext-panel[data-ext-panel]').length);
  check('extensions-view-start-actions', !!document.querySelector('#extensionsViewContent [data-onclick="startSkillFromButton()"]')
    && typeof window.startMCPFromButton === 'function', 'start actions');
  check('extensions-view-bindings', typeof window.saveAgent === 'function' && typeof window.openAgentModal === 'function');
  window.openAgentModal();
  check('agent-modal-open', !!$('agentModal') && $('agentModal').classList.contains('on'));
  $('agentName').value = 'probe-agent';
  $('agentDesc').value = 'probe agent';
  $('agentTools').value = 'read_file';
  $('agentBody').value = '你是探针子代理。';
  await window.submitAgent();
  await waitFor(() => String(($('extensionsViewContent') || {}).textContent || '').includes('probe-agent'), 2500);
  check('agent-saved', String(($('extensionsViewContent') || {}).textContent || '').includes('probe-agent'));
  await window.deleteAgentByName('probe-agent');
  await waitFor(() => String(($('extensionsViewContent') || {}).textContent || '').indexOf('probe-agent') < 0, 2500);
  check('agent-deleted', String(($('extensionsViewContent') || {}).textContent || '').indexOf('probe-agent') < 0);
  window.setExtSubTab('skills');
  await sleep(120);
  const skillsPanel = document.querySelector('#extensionsViewContent .ext-panel[data-ext-panel="skills"]');
  check('extensions-view-skills', !!skillsPanel && !skillsPanel.hidden && !!skillsPanel.querySelector('[data-onclick="startSkillFromButton()"]'),
    skillsPanel ? 'rows=' + skillsPanel.querySelectorAll('tbody tr').length : 'missing');
  check('extensions-settings-shared-page', document.querySelectorAll('[data-section="extensionsContent"]').length === 1
    && !!document.querySelector('#extensionsViewContent [data-section="extensionsContent"]'));
  window.showView('extensions');
  await waitFor(() => {
    const c = $('extensionsViewContent');
    return !!c && String(c.textContent || '').includes('技能');
  }, 2500);
  check('extensions-view-reenter', document.querySelectorAll('[data-section="extensionsContent"]').length === 1
    && !!document.querySelector('#extensionsViewContent [data-section="extensionsContent"]'));
  window.setExtSubTab('market');

  window.showView('chat');
  await sleep(100);
  const board = await call('backend.task-board', () => window.taskBoard());
  check('task-board-binding', !!board && Array.isArray(board.todos));
  window.toggleTaskPanel(true);
  check('task-panel-open', !!$('taskPanel') && !$('taskPanel').hidden);
  window.renderTaskBoard({ todos: [{ text: '第一步', status: 'done' }, { text: '第二步', status: 'doing' }], done: 1, total: 2, running: 1, phase: '跑测试', goal_run: '', goal: null });
  check('task-panel-render', String($('taskPanelBody').textContent || '').includes('第二步') && String($('taskPanelBody').textContent || '').includes('跑测试'));
  check('task-badge', !!$('taskBadge') && !$('taskBadge').hidden && $('taskBadge').textContent === '1', $('taskBadge') ? $('taskBadge').textContent : 'missing');
  window.toggleTaskPanel(false);
  check('task-panel-close', !!$('taskPanel') && $('taskPanel').hidden);

  window.showView('settings');
  const sideStyle = getComputedStyle(document.querySelector('.side'));
  const settingsRect = $('settingspane').getBoundingClientRect();
  check('settings-sheet-overlay', document.body.classList.contains('sheet-open') && $('settingspane').classList.contains('as-sheet') && settingsRect.width > 600 && settingsRect.width <= innerWidth && sideStyle.display !== 'none',
    sideStyle.display + '/' + Math.round(settingsRect.width) + '/' + innerWidth);
  check('settings-brand', !!document.querySelector('.snav-brand'), !!document.querySelector('.snav-brand'));
  const tabs = Array.from(document.querySelectorAll('.snavitem'));
  check('settings-tabs-count', tabs.length === 9, tabs.length);
  // 跳转入口统一在 Ctrl+K（置顶「工作台直达」），设置导航只放设置分区。
  check('settings-nav-has-no-jump-block', !document.querySelector('#settingsNav .snav-quick') && !document.querySelector('#settingsNav [data-onclick="showView(\'assistants\')"]'));
  // 合并后 11 个物理页承载 18 个逻辑分区：逐逻辑分区保留原有断言。
  const SETTINGS_PAGE_TAB={model:'model',prefs:'prefs',look:'look',perm:'perm',auto:'perm',browser:'browser',remote:'remote',workspace:'workspace',knowledge:'knowledge',research:'knowledge',sessions:'sessions',compare:'sessions',extensions:'extensions',network:'network',notices:'network',usage:'usage',budget:'usage',diagnostics:'diagnostics',tools:'diagnostics'};
  let shownTab = '';
  for (const name of Object.keys(SETTINGS_PAGE_TAB)) {
    const tab = tabs.find(t => t.dataset.tab === SETTINGS_PAGE_TAB[name]);
    if (!tab) continue;
    if (SETTINGS_PAGE_TAB[name] !== shownTab) {
      tab.click();
      shownTab = SETTINGS_PAGE_TAB[name];
      // 设置页有异步读取；固定 sleep 100ms 在负载高时会误判“没有控件”。
      await waitFor(() => {
        const c = $('settingsContent');
        const t = c ? c.textContent.trim() : '';
        return t.length > 0 && !t.includes('正在读取') && !t.includes('正在运行');
      }, 2500);
    }
    const content = $('settingsContent');
    check('settings-' + name, !!content && content.textContent.trim().length > 0, content ? content.textContent.trim().slice(0, 80) : 'missing');
    const controlCount = content ? content.querySelectorAll('input, select, textarea, button').length : 0;
    const readOnlyPage = name === 'workspace' || name === 'usage';
    check('settings-controls-' + name, controlCount > 0 || readOnlyPage, controlCount);
    const toolPages = ['workspace','knowledge','research','extensions','usage','sessions','diagnostics','notices','compare','remote','browser'];
    if (toolPages.includes(name)) {
      const sub = String((($('settingsSub') || {}).textContent) || '');
      check('settings-sub-' + name, !!sub && !sub.includes('读取当前状态'), sub);
    }
    const usageTables = content ? Array.from(content.querySelectorAll('table.usage-table')) : [];
    check('settings-table-wrap-' + name, usageTables.every(t => !!t.closest('.table-wrap')), usageTables.length);
    if (name === 'notices') {
      const exportBtn = content && content.querySelector('[data-onclick="exportDiagnosticsUI()"]');
      check('settings-notices-diagnostic-export', !!(exportBtn && $('diagDump') && $('noticesMsg')), content ? content.textContent.trim().slice(0, 120) : 'missing');
    }
    if (name === 'extensions') {
      const builtinRows = Array.from(content.querySelectorAll('tbody tr')).filter(tr => tr.children[1] && tr.children[1].textContent.trim() === 'builtin');
      const builtinCopy = builtinRows.some(tr => tr.querySelector('[data-onclick^="copySkillForm"]'));
      check('skill-builtin-no-copy', builtinRows.length > 0 && !builtinCopy, builtinRows.length);
      check('plugin-market-entry', !!content.querySelector('#pluginIndexUrl') && !!content.querySelector('#pluginMarketList') && typeof window.pluginMarketRefresh === 'function');
      const defaultMarketUrl = (($('pluginIndexUrl') || {}).value || '');
      check('plugin-market-default-url', /^https:\/\//.test(defaultMarketUrl), defaultMarketUrl.slice(0, 120));
      check('plugin-market-offline-empty', !!$('pluginMarketList') && String($('pluginMarketList').textContent || '').trim().length > 0);
      check('extensions-seg-tabs', content.querySelectorAll('.seg-tab[data-ext-tab]').length === 4, content.querySelectorAll('.seg-tab[data-ext-tab]').length);
      check('extensions-panels-retained', content.querySelectorAll('.ext-panel[data-ext-panel]').length === 4, content.querySelectorAll('.ext-panel[data-ext-panel]').length);
      const mp = content.querySelector('.ext-panel[data-ext-panel="market"]');
      const sp = content.querySelector('.ext-panel[data-ext-panel="skills"]');
      const activeTab = content.querySelector('.seg-tab.active[data-ext-tab]');
      check('extensions-market-active', !!mp && !!sp && !mp.hidden && sp.hidden,
        'market=' + (mp ? mp.hidden : 'missing') + ' skills=' + (sp ? sp.hidden : 'missing') + ' active=' + (activeTab ? activeTab.getAttribute('data-ext-tab') : 'none'));
    }
    if (name === 'knowledge') {
      check('settings-knowledge-import', !!content.querySelector('[data-onclick="importKnowledgeFiles()"]') && !!$('kbFileInput'));
      check('settings-knowledge-search', !!$('kbSearch'));
    }
    if (name === 'research') {
      check('settings-research-entry', String(content.textContent || '').includes('深度研究') && typeof window.startResearch === 'function');
      check('settings-research-list', String(content.textContent || '').includes('新建研究'));
    }
  }

  window.openSettingsTab('knowledge');
  // 设置中心里的工具分区由 ensureToolSection 生成（只有 data-section，没有 id），用父容器等待渲染完成。
  await waitFor(() => {
    const t = String((($('knowledgeViewContent') || {}).textContent) || '');
    return t.includes('资料库') && !t.includes('正在读取');
  }, 2500);
  const kbData = btoa('probe knowledge searchable');
  const kbRes = await call('backend.knowledge-import', () => window.importKnowledge(JSON.stringify([{ name: 'probe-kb.txt', data: kbData }])));
  check('knowledge-import-count', !!kbRes && (kbRes.docs || []).length === 1, kbRes ? (kbRes.docs || []).length : 'missing');
  const kbHits = await call('backend.knowledge-search', () => window.searchKnowledge('searchable'));
  check('knowledge-search-hit', !!kbHits && kbHits.length === 1, kbHits ? kbHits.length : 'missing');
  const kbCtx = await call('backend.context-list-kb', () => window.contextList());
  check('context-knowledge-list', !!kbCtx && (kbCtx.knowledge || []).length === 1, kbCtx ? (kbCtx.knowledge || []).length : 'missing');
  await window.renderKnowledgeView();
  // 列表渲染是异步的：等到文件名真正出现再断言，避免高负载下 200ms 固定等待误判。
  await waitFor(() => String((($('knowledgeViewContent') || {}).textContent) || '').includes('probe-kb.txt'), 2500);
  check('knowledge-row-render', String((($('knowledgeViewContent') || {}).textContent) || '').includes('probe-kb.txt'));
  // 探针直接调用了后端 importKnowledge（绕过 UI 清缓存），这里显式刷新上下文缓存，避免与上方高亮用例预热的缓存竞争。
  if (typeof ensureContextData === 'function') await ensureContextData(true);
  input.value = '@probe-kb';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && String($('assistPanel').textContent || '').indexOf('probe-kb.txt') >= 0, 2500);
  check('assist-knowledge-panel', !!$('assistPanel') && !$('assistPanel').hidden && String($('assistPanel').textContent || '').indexOf('probe-kb.txt') >= 0,
    $('assistPanel') ? String($('assistPanel').textContent).slice(0, 80) : 'missing');
  if ($('assistPanel') && !$('assistPanel').hidden) {
    window.insertAssist(0);
    check('assist-knowledge-mention', String($('mentionBar').textContent || '').indexOf('probe-kb.txt') >= 0);
    window.clearMentions();
  }
  window.closeAssist();
  input.value = '';
  if (kbRes && (kbRes.docs || [])[0]) {
    await window.viewKb(kbRes.docs[0].id);
    check('knowledge-doc-modal', !!$('kbModal') && $('kbModal').classList.contains('on'));
    window.closeKbDoc();
    await window.deleteKnowledge(kbRes.docs[0].id);
    check('knowledge-deleted', true);
  }

  const rl = await call('backend.research-list', () => window.researchList());
  check('research-list-shape', !!rl && Array.isArray(rl.reports));
  window.openResearchModal();
  check('research-modal-open', !!$('researchModal') && $('researchModal').classList.contains('on'));
  check('research-modal-fields', !!$('researchQuery') && !!$('researchDepth'));
  window.closeResearchModal();
  check('research-modal-close', !!$('researchModal') && !$('researchModal').classList.contains('on'));

  const brandMark = document.querySelector('.snav-logo');
  check('settings-brand-static', !!brandMark && brandMark.tagName !== 'BUTTON' && !brandMark.getAttribute('data-onclick'), brandMark ? brandMark.tagName : 'missing');
  window.openSettingsTab('model');
  const brandActive = document.querySelector('.snavitem.active');
  check('settings-brand-home', !!brandActive && brandActive.dataset.tab === 'model', brandActive ? brandActive.dataset.tab : 'missing');

  const runtimeChip = $('runtimeChip');
  check('composer-model-select', !!runtimeChip && runtimeChip.tagName === 'BUTTON' && !!$('runtimeMenu'), runtimeChip ? runtimeChip.tagName : 'missing');
  window.toggleRuntimeMenu();
  check('runtime-menu-open', !!$('runtimeMenu') && !$('runtimeMenu').hidden);
  check('runtime-menu-filter', !!$('runtimeModelFilter') && !!$('runtimeRefreshBtn'));
  check('runtime-menu-effort-seg', document.querySelectorAll('#runtimeEffortSeg button').length === 4,
    document.querySelectorAll('#runtimeEffortSeg button').length);
  window.toggleRuntimeMenu();
  check('runtime-menu-close', !!$('runtimeMenu') && $('runtimeMenu').hidden);
  // 批次3：输入框 5 浮层互斥收口（runtimeMenu / groupMenu / assistPanel）
  window.toggleRuntimeMenu();
  window.toggleGroupMenu();
  const groupClosedRuntime = !!$('runtimeMenu') && $('runtimeMenu').hidden && !!$('groupMenu') && !$('groupMenu').hidden;
  input.value = '/';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await waitFor(() => $('assistPanel') && !$('assistPanel').hidden, 2500);
  const assistClosedMenus = !!$('groupMenu') && $('groupMenu').hidden && !!$('runtimeMenu') && $('runtimeMenu').hidden;
  check('composer-popups-exclusive', groupClosedRuntime && assistClosedMenus,
    'groupClosedRuntime=' + groupClosedRuntime + ' assistClosedMenus=' + assistClosedMenus);
  window.closeComposerPopups('');
  input.value = '';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  check('runtime-chip-no-native-select', !$('composerModel') && !$('composerEffort'));
  window.showView('settings');
  window.setSettingsTab('model');
  const modelList = $('s_modelList');
  check('settings-model-list', !!modelList && modelList.options.length >= 1, modelList ? modelList.options.length : 0);
  const pickableModel = modelList ? Array.from(modelList.options).find(o => o.value) : null;
  if (pickableModel) {
    modelList.value = pickableModel.value;
    modelList.dispatchEvent(new Event('change', { bubbles: true }));
    check('settings-model-pick', $('s_model').value === modelList.value, $('s_model').value);
  } else {
    check('settings-model-pick', true, 'no models configured yet');
  }
  const catalog = $('s_modelCatalog');
  check('settings-model-catalog', !!catalog && catalog.textContent.trim().length > 0, catalog ? catalog.textContent.trim().slice(0, 80) : 'missing');
  check('settings-model-filter', !!$('s_modelFilter'), $('s_modelFilter') ? $('s_modelFilter').type : 'missing');
  const ddl = id => { const el = $(id); return el && el.tagName === 'SELECT' ? el.options.length : -1; };
  // 生成参数已移到“模式与偏好”页：先记住模型输入，切页后验证控件和自动提示。
  const prevM = $('s_model') ? $('s_model').value : '';
  if ($('s_model')) { $('s_model').value = 'claude-sonnet-4'; $('s_model').dispatchEvent(new Event('input', { bubbles: true })); }
  window.openSettingsTab('prefs');
  await waitFor(() => !!$('s_temp') && !!$('s_ctxHint'), 2500);
  check('settings-temp-select', ddl('s_temp') >= 6, ddl('s_temp'));
  check('settings-context-select', ddl('s_ctx') >= 6, ddl('s_ctx'));
  check('settings-maxtok-select', ddl('s_maxtok') >= 5, ddl('s_maxtok'));
  check('settings-maxround-select', ddl('s_maxrounds') >= 5, ddl('s_maxrounds'));
  if ($('s_ctx') && $('s_maxtok') && $('s_ctxHint') && $('s_maxtokHint') && $('s_toolprofileHint')) {
    check('settings-model-auto-hint', $('s_ctxHint').textContent.indexOf('200K') >= 0, $('s_ctxHint').textContent);
    check('settings-ctx-auto-label', $('s_ctx').options[0].textContent.indexOf('200K') >= 0, $('s_ctx').options[0].textContent);
    check('settings-maxtok-auto-label', $('s_maxtok').options[0].textContent.indexOf('8.2k') >= 0, $('s_maxtok').options[0].textContent);
  }
  window.openSettingsTab('model');
  await waitFor(() => !!$('s_model'), 2500);
  if ($('s_model')) { $('s_model').value = prevM; $('s_model').dispatchEvent(new Event('input', { bubbles: true })); }
  window.openSettingsTab('look');
  check('settings-fontscale-select', ddl('s_fontscale') >= 5, ddl('s_fontscale'));
  check('settings-look-split-cards', document.querySelectorAll('#settingsContent .setgroup').length === 3 && !!$('s_theme') && !!$('s_lowmem') && !!$('s_vmmode') && !!$('s_disablegpu'),
    document.querySelectorAll('#settingsContent .setgroup').length);
  check('settings-theme-grid', document.querySelectorAll('#settingsContent .theme-card[data-theme-id]').length === 3, document.querySelectorAll('#settingsContent .theme-card[data-theme-id]').length);
  const activeThemeCards = document.querySelectorAll('#settingsContent .theme-card.is-active');
  check('settings-theme-active-initial', activeThemeCards.length === 1 && activeThemeCards[0].getAttribute('data-theme-id') === (document.body.dataset.theme === 'dark' ? 'dark' : 'light'),
    activeThemeCards.length + '/' + (activeThemeCards[0] ? activeThemeCards[0].getAttribute('data-theme-id') : 'none'));
  if (document.querySelector('.theme-card[data-theme-id="dark"]')) {
    document.querySelector('.theme-card[data-theme-id="dark"]').click();
    check('settings-theme-card-switch', document.body.dataset.theme === 'dark' && $('s_theme').value === 'dark', document.body.dataset.theme + '/' + $('s_theme').value);
    document.querySelector('.theme-card[data-theme-id="light"]').click();
    check('settings-theme-card-restore', document.body.dataset.theme === 'light' && $('s_theme').value === 'light', document.body.dataset.theme + '/' + $('s_theme').value);
  }
  check('settings-nav-back', !!document.querySelector('#settingsNav .snav-back'));
  window.openSettingsTab('budget');
  check('settings-budget-select', ddl('s_budget') >= 5, ddl('s_budget'));
  check('settings-subto-select', ddl('s_subto') >= 5, ddl('s_subto'));
  window.openSettingsTab('auto');
  check('settings-maxtasks-select', ddl('s_maxtasks') >= 5, ddl('s_maxtasks'));
  window.openSettingsTab('network');
  check('settings-timeout-select', ddl('s_timeout') >= 5, ddl('s_timeout'));
  window.openSettingsTab('model');

  for (const ctab of Array.from(document.querySelectorAll('.ctab'))) {
    check('ctab-removed', false, 'legacy ctab still present');
  }
  check('topbar-no-ctabs', document.querySelectorAll('.ctab').length === 0);
  window.showView('chat');
  check('chat-sidebar-restored', getComputedStyle(document.querySelector('.side')).display !== 'none',
    getComputedStyle(document.querySelector('.side')).display);
  check('side-rail-layout', !!document.querySelector('.side-rail') && !!document.querySelector('.side-drawer') && !!document.querySelector('.rail-logo .brand-logo'));
  check('side-rail-scope', document.querySelectorAll('.side-rail .navitem').length === 5 && ['chat','automation','extensions','knowledge','settings'].every(v => !!document.querySelector('.side-rail .navitem[data-view="' + v + '"]')),
    document.querySelectorAll('.side-rail .navitem').length);
  check('drawer-head-actions', !!document.querySelector('.drawer-head [data-onclick="openWorkspaceManager()"]') && !!document.querySelector('.drawer-head .newchat.primary'));
  const railChatBtn = document.querySelector('.side-rail .navitem[data-view="chat"]');
  const railGearBtn = document.querySelector('.side-rail .navitem[data-view="settings"]');
  check('rail-tooltip-labels', !!railChatBtn && railChatBtn.getAttribute('data-label') === '会话' && !!railGearBtn && railGearBtn.getAttribute('data-label') === '设置',
    (railChatBtn ? railChatBtn.getAttribute('data-label') : 'missing') + '/' + (railGearBtn ? railGearBtn.getAttribute('data-label') : 'missing'));
  check('rail-tooltip-css', !!railChatBtn && String(getComputedStyle(railChatBtn, '::after').content || '').indexOf('会话') >= 0,
    railChatBtn ? String(getComputedStyle(railChatBtn, '::after').content) : 'missing');
  // 图标轨展开态：顶部 Logo 即开关（无独立箭头按钮），位置固定，轨道加宽并常显「会话」「设置」文字
  const railToggleBtn = $('railToggleBtn');
  if (window.setRailExpanded) window.setRailExpanded(false);
  const railWidthBefore = document.querySelector('.side-rail').getBoundingClientRect().width;
  const logoBefore = railToggleBtn ? railToggleBtn.getBoundingClientRect() : null;
  check('rail-expand-control', !!railToggleBtn && railToggleBtn.classList.contains('rail-logo')
    && railToggleBtn.getAttribute('data-onclick') === 'toggleRailExpanded()'
    && railToggleBtn.getAttribute('aria-expanded') === 'false'
    && railToggleBtn === document.querySelector('.side-rail .rail-logo')
    && railToggleBtn.nextElementSibling === document.querySelector('.side-rail .rail-nav')
    && !document.querySelector('.rail-expand-btn')
    && typeof window.toggleRailExpanded === 'function',
    railToggleBtn ? railToggleBtn.getAttribute('aria-expanded') : 'missing');
  if (railToggleBtn) {
    railToggleBtn.click();
    const railAfter = document.querySelector('.side-rail').getBoundingClientRect();
    const logoAfter = railToggleBtn.getBoundingClientRect();
    const chatAfter = getComputedStyle(railChatBtn, '::after');
    const gearAfter = getComputedStyle(railGearBtn, '::after');
    check('rail-toggle-anchor', Math.abs(logoAfter.left - logoBefore.left) < 1 && Math.abs(logoAfter.top - logoBefore.top) < 1
      && Math.abs(logoAfter.width - logoBefore.width) < 1 && Math.abs(logoAfter.height - logoBefore.height) < 1,
      Math.round(logoBefore.left) + ',' + Math.round(logoBefore.top) + ' -> ' + Math.round(logoAfter.left) + ',' + Math.round(logoAfter.top));
    check('rail-expanded-labels', document.body.classList.contains('rail-expanded')
      && railAfter.width > railWidthBefore + 40
      && chatAfter.position === 'static' && chatAfter.visibility === 'visible' && String(chatAfter.content).indexOf('会话') >= 0
      && gearAfter.position === 'static' && gearAfter.visibility === 'visible' && String(gearAfter.content).indexOf('设置') >= 0
      && railToggleBtn.getAttribute('aria-expanded') === 'true'
      && railChatBtn.getBoundingClientRect().width > 40,
      Math.round(railWidthBefore) + ' -> ' + Math.round(railAfter.width) + 'px / btn ' + Math.round(railChatBtn.getBoundingClientRect().width) + 'px');
    railToggleBtn.click();
    const logoRestored = railToggleBtn.getBoundingClientRect();
    check('rail-expand-restore', !document.body.classList.contains('rail-expanded')
      && Math.abs(document.querySelector('.side-rail').getBoundingClientRect().width - railWidthBefore) < 1
      && railToggleBtn.getAttribute('aria-expanded') === 'false'
      && Math.abs(logoRestored.left - logoBefore.left) < 1 && Math.abs(logoRestored.top - logoBefore.top) < 1
      && getComputedStyle(railChatBtn, '::after').position === 'absolute',
      Math.round(document.querySelector('.side-rail').getBoundingClientRect().width) + 'px / logo ' + Math.round(logoRestored.left) + ',' + Math.round(logoRestored.top));
  }
  check('rail-bottom-no-divider', !!document.querySelector('.rail-bottom') && getComputedStyle(document.querySelector('.rail-bottom')).borderTopWidth === '0px',
    document.querySelector('.rail-bottom') ? getComputedStyle(document.querySelector('.rail-bottom')).borderTopWidth : 'missing');
  const newChatBtn = document.querySelector('.drawer-head .newchat.primary');
  const newChatIcon = newChatBtn ? newChatBtn.querySelector('.ico') : null;
  check('newchat-icon-contrast', !!newChatBtn && !!newChatIcon && getComputedStyle(newChatIcon).color === getComputedStyle(newChatBtn).color,
    newChatIcon ? getComputedStyle(newChatIcon).color + '/' + getComputedStyle(newChatBtn).color : 'missing');
  check('confirm-text-preline', getComputedStyle($('confirmText')).whiteSpace === 'pre-line', getComputedStyle($('confirmText')).whiteSpace);
  const sessionToggleBtn = $('sessionToggleBtn');
  const drawerCloseBtn = document.querySelector('.drawer-head .side-close-btn');
  check('session-drawer-toggle', !!sessionToggleBtn && sessionToggleBtn.getAttribute('data-onclick') === 'toggleSessionDrawer()' && sessionToggleBtn.getAttribute('title') === '收起会话' && !!drawerCloseBtn,
    sessionToggleBtn ? sessionToggleBtn.getAttribute('title') : 'missing');
  if (sessionToggleBtn) {
    const anchorBefore = sessionToggleBtn.getBoundingClientRect();
    sessionToggleBtn.click();
    await sleep(150);
    const anchorAfter = sessionToggleBtn.getBoundingClientRect();
    check('session-drawer-collapse',
      getComputedStyle(document.querySelector('.side-drawer')).display === 'none' &&
      getComputedStyle(document.querySelector('.side-rail')).display !== 'none' &&
      getComputedStyle(sessionToggleBtn).display !== 'none',
      'drawer=' + getComputedStyle(document.querySelector('.side-drawer')).display + ' rail=' + getComputedStyle(document.querySelector('.side-rail')).display);
    check('session-toggle-stays-put',
      Math.abs(anchorBefore.left - anchorAfter.left) <= 1 && Math.abs(anchorBefore.top - anchorAfter.top) <= 1,
      anchorBefore.left + ',' + anchorBefore.top + ' -> ' + anchorAfter.left + ',' + anchorAfter.top);
    // P0 回归：会话列收起时进设置页 / 整栏收起，主区域不得被锁进 52px 轨道列。
    window.showView('settings');
    await sleep(150);
    const settingsWhileDrawer = $('settingspane').getBoundingClientRect();
    check('drawer-collapsed-settings-sheet', document.body.classList.contains('sheet-open') && settingsWhileDrawer.width > 600 && settingsWhileDrawer.width <= innerWidth,
      Math.round(settingsWhileDrawer.width) + '/' + innerWidth);
    window.showView('chat');
    await sleep(120);
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', ctrlKey: true, bubbles: true }));
    await sleep(150);
    const chatWhileBoth = $('chatpane').getBoundingClientRect();
    check('drawer-collapsed-side-full', chatWhileBoth.width >= innerWidth - 2,
      chatWhileBoth.width + '/' + innerWidth);
    window.setSideCollapsed(false);
    await sleep(120);
    sessionToggleBtn.click();
    await sleep(150);
    check('session-drawer-expand', getComputedStyle(document.querySelector('.side-drawer')).display !== 'none',
      getComputedStyle(document.querySelector('.side-drawer')).display);
    const anchorRestored = sessionToggleBtn.getBoundingClientRect();
    check('session-toggle-anchor-fixed',
      Math.abs(anchorRestored.left - anchorBefore.left) <= 1 && Math.abs(anchorRestored.top - anchorBefore.top) <= 1,
      anchorRestored.left + ',' + anchorRestored.top);
  }
  check('side-foot-removed', !document.querySelector('button.side-foot') && !document.querySelector('.archivedbox'));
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
  window.openPalette();
  window.renderPalette('');
  check('palette-groups', document.querySelectorAll('#paletteList .palette-group').length >= 3, document.querySelectorAll('#paletteList .palette-group').length);
  // Ctrl+K 是全局命令 / 跳转入口：空搜索时「工作台直达」置顶。
  const firstGroup = document.querySelector('#paletteList .palette-group');
  const firstItems = document.querySelectorAll('#paletteList .pitem > span');
  check('palette-pinned-workbench',
    !!firstGroup && firstGroup.textContent === '工作台直达' && firstItems.length > 1 && firstItems[0].textContent === '扩展与插件' && firstItems[1].textContent === '定时任务与自动化',
    (firstGroup ? firstGroup.textContent : 'missing') + ' / ' + (firstItems.length > 1 ? firstItems[0].textContent + '|' + firstItems[1].textContent : 'items=' + firstItems.length));
  window.runPalette(0);
  check('palette-run', $('palette').hidden);
  check('palette-pinned-jump-run', document.body.classList.contains('sheet-open') && !!$('extensionspane') && !$('extensionspane').hidden,
    'sheet=' + document.body.classList.contains('sheet-open'));
  window.showView('chat');
  await sleep(150);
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

  if (typeof window.showGroup === 'function') {
    window.showGroup({ id: 'probe', title: 'probe', group: '' });
    check('group-modal-open', $('groupModal').classList.contains('on'));
    window.closeGroup();
    check('group-modal-close', !$('groupModal').classList.contains('on'));
  }
  if (typeof window.openWorkspaceManager === 'function') {
    window.openWorkspaceManager();
    check('workspace-manager-open', $('workspaceModal').classList.contains('on'));
    check('workspace-manager-list', !!$('workspaceGroupList') && $('workspaceGroupList').children.length > 0,
      $('workspaceGroupList') ? $('workspaceGroupList').children.length : 0);
    const wd = (appState && appState.workdir) || '';
    if (wd && $('wsGroupName') && $('wsGroupDir')) {
      $('wsGroupName').value = 'probe-workspace';
      $('wsGroupDir').value = wd;
      await window.saveWorkspaceGroup();
      check('workspace-manager-save', String($('workspaceGroupList').textContent || '').indexOf('probe-workspace') >= 0);
      await window.workGroupRemove('probe-workspace');
    } else {
      check('workspace-manager-save', false, 'missing workdir or form');
    }
    window.closeWorkspaceManager();
    check('workspace-manager-close', !$('workspaceModal').classList.contains('on'));
  }
  if (typeof window.toggleNotices === 'function') {
    await window.toggleNotices();
    check('notice-pop-open', $('noticePop') && !$('noticePop').hidden);
    window.closeNotices();
    check('notice-pop-close', $('noticePop') && $('noticePop').hidden);
  }
  if (typeof window.updateAssist === 'function') {
    input.value = '@';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, 2500);
    check('assist-at-panel', $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, $('assistPanel') ? $('assistPanel').children.length : 0);
    if ($('assistPanel') && !$('assistPanel').hidden) {
      window.insertAssist(0);
      check('mention-chip', $('mentionBar') && !$('mentionBar').hidden && $('mentionBar').children.length > 0);
      window.clearMentions();
    }
    window.closeAssist();
    input.value = '';
    // 批次1：联想面板原地切选中项（不重建 DOM）+ Tab 补全 + 点击外部收起
    input.value = '@';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length >= 2, 2500);
    if ($('assistPanel') && $('assistPanel').children.length >= 2) {
      const firstNodeBefore = $('assistPanel').children[0];
      window.assistMove(1);
      const reused = $('assistPanel').children[0] === firstNodeBefore && $('assistPanel').children[1].classList.contains('sel');
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }));
      const tabCompleted = $('assistPanel').hidden && input.value.length > 1;
      window.clearMentions();
      input.value = '@';
      input.dispatchEvent(new Event('input', { bubbles: true }));
      await waitFor(() => $('assistPanel') && !$('assistPanel').hidden, 2500);
      document.body.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      check('assist-no-rebuild-and-tab', reused && tabCompleted && $('assistPanel').hidden,
        'reused=' + reused + ' tab=' + tabCompleted + ' closed=' + $('assistPanel').hidden);
    } else {
      check('assist-no-rebuild-and-tab', false, 'insufficient assist items');
    }
    window.closeAssist();
    input.value = '';
    // 批次1：@ 引用胶囊与输入框文本双向同步
    input.value = '@';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, 2500);
    window.insertAssist(0);
    const syncedAdded = mentions.length === 1;
    input.value = 'deleted';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    const prunedOk = mentions.length === 0 && $('mentionBar').hidden;
    input.value = '@';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, 2500);
    window.insertAssist(0);
    window.removeMention(0);
    const textClearedOk = mentions.length === 0 && input.value.trim() === '';
    check('mention-two-way-sync', syncedAdded && prunedOk && textClearedOk,
      'added=' + syncedAdded + ' pruned=' + prunedOk + ' cleared=' + textClearedOk);
    window.closeAssist();
    input.value = '';
    // 工具栏 @ 按钮已移除，但 openAssist('@') 调用路径（键盘联想同源）必须仍然可用。
    window.openAssist('@');
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, 2500);
    check('composer-at-entry', $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0,
      $('assistPanel') ? $('assistPanel').children.length : 0);
    window.closeAssist();
    input.value = '';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    input.value = '/';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitFor(() => $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, 2500);
    check('assist-slash-panel', $('assistPanel') && !$('assistPanel').hidden && $('assistPanel').children.length > 0, $('assistPanel') ? $('assistPanel').children.length : 0);
    if ($('assistPanel') && !$('assistPanel').hidden) {
      const firstItem = $('assistPanel').querySelector('.aitem');
      const firstLabel = firstItem ? String((firstItem.querySelector('span') || {}).textContent || '').trim() : '';
      check('assist-slash-single-slash', firstLabel.charAt(0) === '/' && firstLabel.slice(0, 2) !== '//', firstLabel);
      window.insertAssist(0);
      check('assist-slash-insert', /^\/[^\s/]+\s?$/.test(input.value) && input.value.slice(0, 2) !== '//', input.value);
    }
    window.closeAssist();
    input.value = '';
  }

  window.openSettingsTab('look');
  const themeCard = id => document.querySelector('#settingsContent .theme-card[data-theme-id="' + id + '"]');
  if (themeCard('dark')) {
    themeCard('dark').click();
    check('theme-dark-preview', document.body.dataset.theme === 'dark', document.body.dataset.theme);
    themeCard('light').click();
    check('theme-light-preview', document.body.dataset.theme === 'light', document.body.dataset.theme);
    themeCard('hc').click();
    check('theme-hc-card-active', document.body.dataset.theme === 'hc' && document.querySelectorAll('#settingsContent .theme-card.is-active').length === 1 && themeCard('hc').classList.contains('is-active'),
      document.body.dataset.theme + '/' + document.querySelectorAll('#settingsContent .theme-card.is-active').length);
    themeCard('light').click();
  } else {
    check('theme-control', false, 'missing theme cards');
  }
  if ($('s_accent') && $('s_accent_bg') && $('s_accent_panel')) {
    $('s_accent_bg').value = '#101820'; $('s_accent_bg').dispatchEvent(new Event('input', { bubbles: true }));
    $('s_accent_panel').value = '#182430'; $('s_accent_panel').dispatchEvent(new Event('input', { bubbles: true }));
    $('s_accent').value = '#22AA66'; $('s_accent').dispatchEvent(new Event('input', { bubbles: true }));
    const cs = getComputedStyle(document.body);
    const bg = cs.getPropertyValue('--surface-page').trim().toLowerCase();
    const panel = cs.getPropertyValue('--surface-raised').trim().toLowerCase();
    const accent = cs.getPropertyValue('--accent').trim().toLowerCase();
    check('theme-custom-accent', bg === '#101820' && panel === '#182430' && accent === '#22aa66' && $('themeCustomCard').classList.contains('is-active'),
      bg + '/' + panel + '/' + accent);
    window.resetCustomAccent();
    check('theme-custom-reset', !$('themeCustomCard').classList.contains('is-active') && getComputedStyle(document.body).getPropertyValue('--accent').trim().toLowerCase() !== '#22aa66',
      getComputedStyle(document.body).getPropertyValue('--accent').trim());
  } else {
    check('theme-custom-accent', false, 'missing color inputs');
    check('theme-custom-reset', false, 'missing color inputs');
  }
  const hasThemeBindings = typeof window.themeList === 'function' && typeof window.themeSave === 'function' && typeof window.themeDelete === 'function';
  check('theme-bindings-ready', hasThemeBindings);
  if (hasThemeBindings) {
    const savedTheme = await window.themeSave({
      id: 'probe-forest',
      name: 'Probe Forest',
      description: 'probe json theme',
      base: 'dark',
      seeds: { bg: '#111A16', panel: '#18241F', accent: '#4ADE80' },
      tokens: { '--status-ok': '#4ADE80' }
    });
    check('user-theme-save', !!(savedTheme && savedTheme.theme && savedTheme.theme.id === 'probe-forest'));
    await refreshUserThemes(true);
    await sleep(80);
    const utCard = document.querySelector('#settingsContent .user-theme-card[data-user-theme-id="probe-forest"]');
    const utSw = utCard && utCard.querySelector('.theme-swatch i:nth-child(3)');
    check('user-theme-card-render', !!utCard && !!utSw && !!utSw.style.background, utSw ? utSw.style.background : 'missing');
    if (utCard) {
      selectUserThemeCard('probe-forest');
      await sleep(80);
      const utAccent = getComputedStyle(document.body).getPropertyValue('--accent').trim().toLowerCase();
      check('user-theme-apply', $('s_theme').value === 'custom:probe-forest' && utAccent === '#4ade80' && document.body.dataset.theme === 'dark',
        $('s_theme').value + '/' + utAccent + '/' + document.body.dataset.theme);
    }
    const delTheme = await window.themeDelete('probe-forest');
    await refreshUserThemes(true);
    selectThemeCard('light');
    check('user-theme-delete', !!(delTheme && delTheme.ok) && !document.querySelector('#settingsContent .user-theme-card[data-user-theme-id="probe-forest"]'));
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
  if (configured) {
    window.applyState(configured);
    await sleep(120);
    check('runtime-ready-after-config', appState.ready === true && String((($('runtimeChipLabel') || {}).textContent) || '').indexOf('probe-model') >= 0,
      String((($('runtimeChipLabel') || {}).textContent) || 'missing'));
  }
  const configuredSettings = await call('backend.settings-configured', () => window.settings());
  check('api-key-persisted', configuredSettings && configuredSettings.has_key === true);
  check('composer-still-editable', !$('input').disabled);
  await window.applyRuntime('', 'probe-model', 'high');
  await sleep(400);
  check('effort-control', appState.reasoning_effort === 'high' && /^probe-model · 高$/.test(String(($('runtimeChipLabel') || {}).textContent || '')),
    appState.reasoning_effort + '/' + (($('runtimeChipLabel') || {}).textContent || ''));

  await call('backend.usage', () => window.usage());
  const ov = await call('backend.usage-overview', () => window.usageOverview('30d', 'all'));
  check('usage-overview-shape', !!ov && !!ov.summary && Array.isArray(ov.sessions) && Array.isArray(ov.days), ov ? Object.keys(ov).join(',') : 'missing');
  window.openToolSheet('usage');
  await waitFor(() => {
    const c = $('toolSheetBody');
    return !!c && !!c.querySelector('.uc-core') && !!c.querySelector('.uc-donut');
  }, 2500);
  check('usage-session-dashboard', !!document.querySelector('#toolSheetBody .uc-core') && !!document.querySelector('#toolSheetBody .uc-donut'));
  window.setUsageMode('overview');
  await waitFor(() => !!document.querySelector('#toolSheetBody .uc-ov-first') && !!document.querySelector('#toolSheetBody .uc-ov-kpis'), 2500);
  check('usage-overview-dashboard', !!document.querySelector('#toolSheetBody .uc-ov-first') && !!document.querySelector('#toolSheetBody .uc-ov-kpis'));
  const r7 = document.querySelector('#toolSheetBody [data-range="7d"]');
  if (r7) {
    r7.click();
    await waitFor(() => !!document.querySelector('#toolSheetBody [data-range="7d"].active'), 2500);
  }
  check('usage-dataset-range-switch', !!document.querySelector('#toolSheetBody [data-range="7d"].active'));
  window.setUsageCurrency('cny');
  await waitFor(() => String((($('toolSheetBody') || {}).textContent) || '').includes('¥'), 2500);
  check('usage-currency-cny', String((($('toolSheetBody') || {}).textContent) || '').includes('¥'));
  window.setUsageCurrency('usd');
  window.setUsageMode('session');
  await waitFor(() => !!document.querySelector('#toolSheetBody .uc-core'), 2500);
  window.closeSheet();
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
    const grouped = await call('backend.session-group', () => window.sessionGroup(id, 'probe-group'));
    const groupedSession = grouped && (grouped.sessions || []).find(s => s.id === id);
    check('session-group-assign', !!groupedSession && groupedSession.group === 'probe-group', groupedSession ? groupedSession.group : 'missing');
    check('workgroup-auto-register', !!grouped && (grouped.workgroups.groups || []).some(g => g.name === 'probe-group'),
      grouped ? grouped.workgroups.groups.length : 0);
    await call('backend.workgroup-remove', () => window.workGroupRemove('probe-group'));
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
  check('statusbar-usage-tokens', String(($('usage') || {}).textContent || '').indexOf('tok') >= 0, ($('usage') || {}).textContent);
  const liveTool = document.querySelector('.toolmsg .tool');
  check('phase-tool-collapsible', !!liveTool && liveTool.tagName === 'DETAILS', liveTool ? liveTool.tagName : 'missing');
  check('phase-tool-collapsed', !!liveTool && !liveTool.open, liveTool ? liveTool.open : false);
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
  // 代码块独立 header 结构：.md-code 为 div，含 head(语言 + 复制) 与内层 pre>code
  const codeWrap = mdProbe.querySelector('.md-code');
  check('code-block-header', !!codeWrap && codeWrap.tagName === 'DIV' && !!codeWrap.querySelector('.md-code-head .md-copy') && (codeWrap.querySelector('.md-lang') || {}).textContent === 'go' && !!codeWrap.querySelector('pre > code'),
    codeWrap ? codeWrap.tagName : 'missing');
  // 批次3：代码块「自动换行」开关
  const wrapBtn = codeWrap && codeWrap.querySelector('.md-code-head .md-wrap');
  if (wrapBtn) {
    wrapBtn.click();
    const wrapOn = codeWrap.classList.contains('is-wrapped') && wrapBtn.getAttribute('aria-pressed') === 'true';
    wrapBtn.click();
    const wrapOff = !codeWrap.classList.contains('is-wrapped') && wrapBtn.getAttribute('aria-pressed') === 'false';
    check('code-block-wrap-toggle', wrapOn && wrapOff, 'on=' + wrapOn + ' off=' + wrapOff);
  } else {
    check('code-block-wrap-toggle', false, 'missing .md-wrap');
  }
  // 长代码折叠：>24 行初始 is-collapsed，pre 被 max-height:360px 裁剪，可展开
  const foldProbe = document.createElement('div');
  formatMarkdownInto(foldProbe, '```js\n' + Array.from({ length: 30 }, (_, i) => 'line' + i).join('\n') + '\n```');
  document.body.appendChild(foldProbe);
  const collapsed = foldProbe.querySelector('.md-code.is-collapsed');
  const collapsedPre = collapsed && collapsed.querySelector('pre');
  check('code-long-collapsed', !!collapsed && !!collapsed.querySelector('.md-fold-btn'), collapsed ? 'ok' : 'missing');
  check('code-collapsed-maxheight', !!collapsedPre && getComputedStyle(collapsedPre).maxHeight === '360px', collapsedPre ? getComputedStyle(collapsedPre).maxHeight : 'missing');
  if (collapsed) {
    collapsed.querySelector('.md-fold-btn').click();
    check('code-expand-toggle', !collapsed.classList.contains('is-collapsed') && getComputedStyle(collapsed.querySelector('pre')).maxHeight !== '360px',
      getComputedStyle(collapsed.querySelector('pre')).maxHeight);
  }
  foldProbe.remove();
  // 流式增量：稳定前缀块冻结复用，只重绘尾块（O(n) 而非 O(n^2)）
  const streamProbe = { text: document.createElement('div'), mdRaw: 'first para line\n\nsecond para grow' };
  renderMarkdownStreaming(streamProbe);
  const frozenOk = !!streamProbe.mdStable && streamProbe.mdStable.textContent.indexOf('first para') >= 0 && streamProbe.mdFrozenLen > 0;
  const tailOk = !!streamProbe.mdTail && streamProbe.mdTail.textContent.indexOf('second para grow') >= 0;
  check('stream-incremental-frozen', frozenOk && tailOk, 'frozen=' + frozenOk + ' tail=' + tailOk + ' frozenLen=' + streamProbe.mdFrozenLen);
  const stableNodeBefore = streamProbe.mdStable;
  streamProbe.mdRaw += 'ing more';
  renderMarkdownStreaming(streamProbe);
  check('stream-frozen-reuse', streamProbe.mdStable === stableNodeBefore && streamProbe.mdTail.textContent.indexOf('ing more') >= 0,
    'reused=' + (streamProbe.mdStable === stableNodeBefore));
  // 收尾全量渲染丢弃流式子容器
  streamProbe.mdRaw = 'final full render';
  renderMarkdownAndFollow(streamProbe);
  check('stream-finalize-clear', !streamProbe.mdStable && !streamProbe.mdTail && streamProbe.text.children.length === 1 && streamProbe.text.children[0].className === 'md-p' && streamProbe.text.textContent.indexOf('final full render') >= 0,
    'children=' + streamProbe.text.children.length);
  // 流式增量：未换行的闭合围栏不提前冻结；嵌套不同围栏或带语言名围栏不误闭合
  check('stream-fence-no-trailing-nl', stablePrefixLen('```go\nx\n```') === 0 && stablePrefixLen('~~~markdown\n```go\ncode\n```\nmore\n') === 0 && stablePrefixLen('```markdown\n```go\ncode\n') === 0,
    stablePrefixLen('```go\nx\n```') + '/' + stablePrefixLen('~~~markdown\n```go\ncode\n```\nmore\n') + '/' + stablePrefixLen('```markdown\n```go\ncode\n'));
  // 工具卡片摘要：summary .tpreview 提取可读关键参数，.tbody .targs 保留原始 JSON
  window.renderHistory([{ role: 'assistant', tools: [{ name: 'run_command', args: '{"cmd":"go test ./..."}' }] }]);
  const toolCardProbe = document.querySelector('.toolmsg .tool');
  const toolPreview = toolCardProbe && toolCardProbe.querySelector('.tpreview');
  const toolRawArgs = toolCardProbe && toolCardProbe.querySelector('.tbody .targs');
  check('tool-args-summary', !!toolPreview && toolPreview.textContent === 'go test ./...' && !!toolRawArgs && toolRawArgs.textContent.indexOf('"cmd"') >= 0,
    toolPreview ? toolPreview.textContent : 'missing');

  // 产出物快速定位 + 会话内轻量图片芯片 + 右侧文件预览侧栏 + 文件右键菜单
  check('media-bindings-present',
    typeof window.revealPath === 'function' &&
    typeof window.previewImage === 'function' &&
    typeof window.previewFile === 'function' &&
    typeof window.openFileDefault === 'function' &&
    typeof window.openFileWith === 'function',
    typeof window.revealPath + '/' + typeof window.previewImage + '/' + typeof window.previewFile + '/' + typeof window.openFileDefault + '/' + typeof window.openFileWith);
  const mediaMdProbe = document.createElement('div');
  formatMarkdownInto(mediaMdProbe, '[报告](docs/report.md) ![截图](docs/a.png) [原图](docs/b.jpg)');
  check('markdown-local-file-and-img-chips',
    mediaMdProbe.querySelectorAll('.chat-file-chip').length === 1 && mediaMdProbe.querySelectorAll('.chat-img-chip').length === 2,
    mediaMdProbe.innerHTML);
  window.renderHistory([
    { role: '你', text: '看图', images: [{ msg_idx: 0, part_idx: 0, name: 'u.png' }] },
    { role: 'assistant', tools: [{ name: 'write_file', args: '{"path":"docs/out.md"}' }] }
  ]);
  check('history-media-and-artifact-chips',
    document.querySelectorAll('.msg.user .chat-img-chip').length === 1 &&
    document.querySelectorAll('.toolmsg .tool-chips .chat-file-chip').length === 1,
    document.querySelectorAll('.msg.user .chat-img-chip').length + '/' + document.querySelectorAll('.toolmsg .tool-chips .chat-file-chip').length);
  const probeFileChip = document.querySelector('.toolmsg .tool-chips .chat-file-chip');
  if (probeFileChip) {
    probeFileChip.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 120, clientY: 120 }));
    const ctxEl = $('textCtxMenu');
    const labels = ctxEl ? Array.from(ctxEl.querySelectorAll('button')).map(b => b.textContent) : [];
    const wantLabels = ['右侧预览', '打开文件', '打开方式…', '复制文件路径', '在资源管理器中打开'];
    check('file-chip-contextmenu',
      !!$('filePreviewPanel') && !!ctxEl && !ctxEl.hidden && wantLabels.every(l => labels.includes(l)),
      labels.join(','));
    hideTextCtxMenu();
  } else {
    check('file-chip-contextmenu', false, 'missing .chat-file-chip');
  }
  window.agentEvent({ kind: 'tool_start', id: 'probe-shot', name: 'desktop_screenshot', args: '{}' });
  window.agentEvent({ kind: 'tool_end', id: 'probe-shot', name: 'desktop_screenshot', err: false, dur_ms: 5, text: '已截取桌面' });
  window.agentEvent({ kind: 'tool_images', msg_idx: 2, count: 1 });
  check('live-tool-image-chip',
    document.querySelectorAll('.toolmsg .tool-chips .chat-img-chip').length === 1,
    document.querySelectorAll('.toolmsg .tool-chips .chat-img-chip').length);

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

  // 历史回放：纯工具轮次（无正文、无思考）不应产生空气泡，工具卡照常渲染
  window.showView('chat');
  window.renderHistory([
    { role: 'user', text: 'q' },
    { role: 'assistant', tools: [{ name: 'grep', args: '{}' }] },
    { role: 'assistant', text: 'answer' }
  ]);
  const nonToolBubbles = Array.from(document.querySelectorAll('#chat .msg:not(.toolmsg)'));
  const emptyBubble = nonToolBubbles.some(b => { const t = b.querySelector('.text'); return !t || !t.textContent.trim(); });
  check('history-skip-empty-tool-bubble',
    !emptyBubble && nonToolBubbles.length === 2 && document.querySelectorAll('#chat .toolmsg .tool').length === 1,
    'nonTool=' + nonToolBubbles.length + ' empty=' + emptyBubble + ' tools=' + document.querySelectorAll('#chat .toolmsg .tool').length);

  // 批次1：对话内查找回车跳转与防抖立即刷新
  window.openChatFind();
  const findInp = $('chatFindInput');
  if (findInp) {
    findInp.value = 'answer';
    findInp.dispatchEvent(new Event('input', { bubbles: true }));
    findInp.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    const c1 = ($('chatFindCount') || {}).textContent || '';
    findInp.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', shiftKey: true, bubbles: true, cancelable: true }));
    const c2 = ($('chatFindCount') || {}).textContent || '';
    check('chat-find-enter-and-cap', c1 === '1/1' && c2 === '1/1' && typeof CHAT_FIND_MAX_HITS === 'number', c1 + ' / ' + c2);
  } else {
    check('chat-find-enter-and-cap', false, 'missing #chatFindInput');
  }
  window.closeChatFind();

  // 批次1：错误气泡带「重试」按钮
  const beforeErrCount = document.querySelectorAll('#chat .msg').length;
  window.agentEvent({ kind: 'error', text: 'probe error' });
  const errMsgs = document.querySelectorAll('#chat .msg');
  const lastErr = errMsgs.length > beforeErrCount ? errMsgs[errMsgs.length - 1] : null;
  check('error-bubble-retry-btn', !!lastErr && !!lastErr.querySelector('.err-retry-btn'), lastErr ? lastErr.textContent.slice(0, 60) : 'missing');
  if (lastErr && lastErr.parentNode) lastErr.remove();

  // 批次2：已发送用户气泡保留上下文徽标与 @ / / 胶囊高亮
  const richUser = addMsg('你', '（含 2 项上下文）\n\n/plan 检查 @文件:app.js 并对比 user@example.com');
  const richBadge = richUser && richUser.root && richUser.root.querySelector('.user-ctx-badge');
  const richAt = richUser && richUser.root ? Array.from(richUser.root.querySelectorAll('.composer-tok-at')) : [];
  const richSlash = richUser && richUser.root ? Array.from(richUser.root.querySelectorAll('.composer-tok-slash')) : [];
  check('user-bubble-inline-tokens',
    !!richBadge && richBadge.textContent === '（含 2 项上下文）'
    && richAt.length === 1 && richAt[0].textContent === '@文件:app.js'
    && richSlash.length === 1 && richSlash[0].textContent === '/plan',
    'badge=' + (richBadge ? richBadge.textContent : 'none') + ' at=' + richAt.length + ' slash=' + richSlash.length);
  if (richUser && richUser.root && richUser.root.parentNode) richUser.root.remove();

  // 批次2：空输入框 ↑/↓ 回填历史提示词与 Esc 取消编辑重发
  recordSentPrompt('probe-hist-1');
  recordSentPrompt('probe-hist-2');
  input.value = '';
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true, cancelable: true }));
  const h1 = input.value;
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true, cancelable: true }));
  const h2 = input.value;
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true }));
  const h3 = input.value;
  input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true }));
  const h4 = input.value;
  startEditResend(0, 'edit-me');
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
  const editCancelled = editingUserIdx === -1 && $('editResendBar').hidden;
  check('composer-history-recall-and-esc',
    h1 === 'probe-hist-2' && h2 === 'probe-hist-1' && h3 === 'probe-hist-2' && h4 === '' && editCancelled,
    [h1, h2, h3, h4, editCancelled].join('|'));
  input.value = '';
  input.dispatchEvent(new Event('input', { bubbles: true }));

  // 批次2：图片附件点击放大预览弹窗（关闭时清空 src）
  const savedAttach = attachments.slice();
  const samplePng = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
  attachments = [{ name: 'probe-1px.png', path: 'probe-1px.png', kind: 'image', size: 68, preview: samplePng }];
  renderAttachments();
  const thumbBtn = document.querySelector('#attachBar .attachthumb.is-previewable');
  if (thumbBtn) thumbBtn.click();
  const prevOpen = $('imgPreviewModal') && $('imgPreviewModal').classList.contains('on') && String(($('imgPreviewImg') || {}).src || '').indexOf('data:image/png') === 0;
  window.closeImgPreview();
  const prevClosed = $('imgPreviewModal') && !$('imgPreviewModal').classList.contains('on') && !$('imgPreviewImg').getAttribute('src');
  check('attachment-image-preview-modal', !!thumbBtn && prevOpen && prevClosed, 'btn=' + !!thumbBtn + ' open=' + prevOpen + ' closed=' + prevClosed);
  attachments = savedAttach;
  renderAttachments();

  // 批次2：工具参数与输出一键复制按钮
  window.agentEvent({ kind: 'tool_start', id: 'probe-copy-tool', name: 'run_command', args: '{"cmd":"echo hi"}' });
  window.agentEvent({ kind: 'tool_end', id: 'probe-copy-tool', name: 'run_command', err: false, dur_ms: 5, text: 'hi\n' });
  const copyToolCard = currentTool['probe-copy-tool'];
  const hasArgsCopy = !!copyToolCard && !!copyToolCard.querySelector('.targs-wrap .tool-copy-btn');
  const hasOutCopy = !!copyToolCard && !!copyToolCard.querySelector('.toutput .tool-copy-btn');
  check('tool-output-copy-btn', hasArgsCopy && hasOutCopy, 'args=' + hasArgsCopy + ' out=' + hasOutCopy);
  if (copyToolCard) {
    const row = copyToolCard.closest('.msg.toolmsg');
    if (row && row.parentNode) row.remove();
    delete currentTool['probe-copy-tool'];
  }

  // 用户消息操作条：最新一条用户消息常驻可见、无 2px 悬停断层、复制不抛错、实时调用不重复挂载。
  const lastUserMsg = document.querySelector('#chat .msg.user.is-last-user');
  const lastUserBar = lastUserMsg && lastUserMsg.querySelector('.msg-actions');
  const lastUserCopy = lastUserBar && lastUserBar.querySelector('.msg-copy-btn');
  const lastUserEdit = lastUserBar && lastUserBar.querySelector('.msg-edit-btn');
  if (lastUserBar) await waitFor(() => getComputedStyle(lastUserBar).opacity === '1', 500);
  const lastUserStyle = lastUserBar ? getComputedStyle(lastUserBar) : null;
  const lastUserGapOk = !!(lastUserMsg && lastUserBar && lastUserBar.getBoundingClientRect().top <= lastUserMsg.getBoundingClientRect().bottom + 1);
  check('user-msg-actions-visible',
    !!lastUserMsg && !!lastUserCopy && !!lastUserEdit && !!lastUserStyle && lastUserStyle.opacity === '1' && lastUserStyle.pointerEvents !== 'none',
    lastUserStyle ? ('opacity=' + lastUserStyle.opacity + ' pe=' + lastUserStyle.pointerEvents) : 'missing');
  check('user-msg-actions-no-gap', lastUserGapOk,
    (lastUserMsg && lastUserBar) ? ('barTop=' + lastUserBar.getBoundingClientRect().top + ' msgBottom=' + lastUserMsg.getBoundingClientRect().bottom) : 'missing');
  if (lastUserCopy) { lastUserCopy.click(); await sleep(100); }
  const liveUser = addMsg('你', 'live-copy-test');
  addUserMsgActions(liveUser, 'live-copy-raw');
  addUserMsgActions(liveUser, 'live-copy-raw');
  check('user-msg-actions-dedup',
    liveUser.root.querySelectorAll('.msg-actions').length === 1 && liveUser.root.classList.contains('is-last-user') && (!lastUserMsg || !lastUserMsg.classList.contains('is-last-user')),
    'bars=' + liveUser.root.querySelectorAll('.msg-actions').length);
  if (liveUser.root && liveUser.root.parentNode) liveUser.root.remove();
  syncLastUserMsg();

  // 极简右键菜单：消息区（用户/助手）与输入框在 WebView2 非 Debug 下也可右键复制/粘贴。
  const textCtxEl = $('textCtxMenu');
  const userTx = lastUserMsg && lastUserMsg.querySelector('.text');
  if (textCtxEl && userTx) {
    userTx.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 120, clientY: 120 }));
    const labels = Array.from(textCtxEl.querySelectorAll('button')).map(b => b.textContent.trim());
    check('text-ctxmenu-user-msg', !textCtxEl.hidden && labels.indexOf('复制整条消息') >= 0, labels.join(','));
    hideTextCtxMenu();
  }
  const astTx = document.querySelector('#chat .msg:not(.toolmsg):not(.user) .text');
  if (textCtxEl && astTx) {
    astTx.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 120, clientY: 140 }));
    const labels = Array.from(textCtxEl.querySelectorAll('button')).map(b => b.textContent.trim());
    check('text-ctxmenu-assistant-msg', !textCtxEl.hidden && labels.indexOf('复制整条消息') >= 0, labels.join(','));
    hideTextCtxMenu();
  }
  const textCompEl = $('input');
  if (textCtxEl && textCompEl) {
    textCompEl.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 160, clientY: 200 }));
    const labels = Array.from(textCtxEl.querySelectorAll('button')).map(b => b.textContent.trim());
    check('text-ctxmenu-input', !textCtxEl.hidden && labels.length === 4 && labels[0] === '剪切' && labels[3] === '全选', labels.join(','));
    hideTextCtxMenu();
  }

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
  if (innerWidth > 760) {
    // 桌面端：toggleSide 语义 = 收起/展开（body.side-collapsed）
    window.toggleSide(false);
    check('sidebar-open', document.body.classList.contains('side-collapsed'));
    window.toggleSide(true);
    check('sidebar-close', !document.body.classList.contains('side-collapsed'));
  } else {
    window.toggleSide(true);
    check('sidebar-open', document.body.classList.contains('side-open'));
    window.toggleSide(false);
    check('sidebar-close', !document.body.classList.contains('side-open'));
  }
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
  const tempSel = $('s_temp');
  if (tempSel) {
    const oldTemp = tempSel.value;
    tempSel.value = oldTemp === '0.5' ? '0.7' : '0.5';
    tempSel.dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => String(($('autosaveStatus') || {}).textContent || '').includes('已自动保存'), 3500);
    check('settings-autosave', String(($('autosaveStatus') || {}).textContent || '').includes('已自动保存') && !!$('dirtyBadge') && $('dirtyBadge').hidden,
      String(($('autosaveStatus') || {}).textContent || ''));
    tempSel.value = oldTemp;
    tempSel.dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => String(($('autosaveStatus') || {}).textContent || '').includes('已自动保存'), 3500);
  }
  window.openSettingsTab('browser');
  await waitFor(() => !!$('b_shot') && String((($('browserContent') || {}).textContent) || '').includes('内网抓取'), 3000);
  check('browser-save-button-removed', !document.querySelector('[data-onclick="saveBrowserCfg()"]'));
  if ($('b_shot')) {
    const oldShot = $('b_shot').checked;
    $('b_shot').checked = !oldShot;
    $('b_shot').dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => String(($('browserAutoMsg') || {}).textContent || '').includes('已自动保存'), 3500);
    check('browser-autosave', String(($('browserAutoMsg') || {}).textContent || '').includes('已自动保存'),
      String(($('browserAutoMsg') || {}).textContent || ''));
    $('b_shot').checked = oldShot;
    $('b_shot').dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => String(($('browserAutoMsg') || {}).textContent || '').includes('已自动保存'), 3500);
  }
  window.openSettingsTab('model');
  window.openSettingsTab('network');
  await waitFor(() => !!$('s_offline'), 2500);
  if ($('s_offline') && !$('s_offline').checked) {
    $('s_offline').checked = true;
    $('s_offline').dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => !!$('confirmModal') && $('confirmModal').classList.contains('on'), 1500);
    check('sensitive-setting-confirm', !!$('confirmModal') && $('confirmModal').classList.contains('on'));
    window.closeConfirmModal(false);
    await sleep(120);
    check('sensitive-setting-revert', !$('s_offline').checked);
  }
  window.openSettingsTab('model');

  // 全屏切换：默认普通窗口启动，F11/命令面板能切进全屏、再切回窗口，且状态可读。
  if (typeof window.toggleWindowFullscreen === 'function' && typeof window.windowFullscreenState === 'function') {
    const before = await window.windowFullscreenState();
    check('fullscreen-start', !!before && typeof before.fullscreen === 'boolean', JSON.stringify(before));
    const r1 = await window.toggleWindowFullscreen();
    await sleep(250);
    const after = await window.windowFullscreenState();
    check('fullscreen-toggle-return', !!before && !!r1 && r1.fullscreen === !before.fullscreen, JSON.stringify(r1));
    check('fullscreen-toggle', !!before && !!after && before.fullscreen !== after.fullscreen, JSON.stringify(after));
    await window.toggleWindowFullscreen();
    await sleep(250);
    const back = await window.windowFullscreenState();
    check('fullscreen-restore', !!back && !!before && back.fullscreen === before.fullscreen, JSON.stringify(back));
    check('fullscreen-entry', !!$('fsBtn') && String(($('fsBtn').getAttribute('data-onclick')||'')).indexOf('toggleFullscreen') >= 0 && typeof window.toggleWindowFullscreen === 'function',
      $('fsBtn') ? $('fsBtn').getAttribute('data-onclick') : 'missing');
  }

  // 回答操作条：复制按钮存在且点击不抛错（剪贴板不可用时走 execCommand 兜底）。
  const copyBtn = document.querySelector('.msg-actions button');
  check('msg-copy-button', !!copyBtn, copyBtn ? copyBtn.textContent : 'missing');
  if (copyBtn) { copyBtn.click(); await sleep(200); }

  // 回归：绑定名与页面顶层函数同名时，按钮会静默失效（调用自己 → 无限递归）。
  // 这三个曾经撞名：openKnown / deleteResearch / exportResearch。
  check('binding-name-collision-free',
    typeof window.openKnownPath === 'function' && typeof window.researchDelete === 'function' && typeof window.researchExport === 'function' &&
    window.openKnown === openKnown && window.deleteResearch === deleteResearch && window.exportResearch === exportResearch,
    'bindings renamed');
  const delProbe = await window.researchDelete('probe-nonexistent').then(() => true, e => !/Maximum call stack/i.test(String(e)));
  check('research-delete-no-recursion', delProbe === true);

  // ── 分组树 / 侧栏收起 / 空态热力图 / 遥测条 ──
  window.showView('chat');
  await sleep(200);
  const gblock = document.querySelector('#sessions .groupblock');
  check('session-group-tree', !!gblock && !!gblock.querySelector('.grouphead .groupchev') && !!gblock.querySelector('.group-items'),
    gblock ? 'ok' : 'missing groupblock');
  if (gblock) {
    const chev = gblock.querySelector('.groupchev');
    chev.click();
    await sleep(100);
    const collapsed = document.querySelector('#sessions .groupblock.is-collapsed');
    check('group-collapse-toggle', !!collapsed && getComputedStyle(collapsed.querySelector('.group-items')).display === 'none',
      collapsed ? getComputedStyle(collapsed.querySelector('.group-items')).display : 'missing');
    const chev2 = document.querySelector('#sessions .groupblock.is-collapsed .groupchev');
    if (chev2) chev2.click();
    await sleep(100);
    check('group-expand-toggle', !document.querySelector('#sessions .groupblock.is-collapsed'));
  }
  const sessMore = document.querySelector('#sessions .session .session-more');
  check('session-more-button', !!sessMore && !!sessMore.querySelector('svg use[href="#i-more"]'), sessMore ? 'ok' : 'missing');
  const sessDrag = document.querySelector('#sessions .session[draggable="true"]');
  check('session-drag-enabled', !!sessDrag && !!sessDrag.dataset.sessionId && typeof window.sessionReorder === 'function',
    sessDrag ? sessDrag.dataset.sessionId : 'missing draggable row');
  if (innerWidth > 760) {
    window.setSideCollapsed(true);
    await sleep(150);
    check('sidebar-desktop-collapse', document.body.classList.contains('side-collapsed') && getComputedStyle(document.querySelector('.side')).display === 'none',
      getComputedStyle(document.querySelector('.side')).display);
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', ctrlKey: true, bubbles: true }));
    await sleep(150);
    check('sidebar-ctrl-b-expand', !document.body.classList.contains('side-collapsed'));
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', ctrlKey: true, bubbles: true }));
    await sleep(150);
    check('sidebar-ctrl-b-collapse', document.body.classList.contains('side-collapsed'));
    window.setSideCollapsed(false);
    await sleep(150);
    check('sidebar-desktop-expand', !document.body.classList.contains('side-collapsed') && getComputedStyle(document.querySelector('.side')).display !== 'none');
  } else {
    check('sidebar-desktop-collapse', true, 'narrow window: drawer mode');
    check('sidebar-ctrl-b-expand', true, 'narrow window: drawer mode');
    check('sidebar-ctrl-b-collapse', true, 'narrow window: drawer mode');
    check('sidebar-desktop-expand', true, 'narrow window: drawer mode');
  }
  window.renderHistory([]);
  await waitFor(() => { const h = $('heroActivity'); return !!h && !h.hidden && h.querySelectorAll('#heroMini .hero-cell').length === 7; }, 5000);
  const hero = $('heroActivity');
  // 热力图并入欢迎组：位于建议按钮下方、随欢迎组居中，不再是绝对定位置顶
  const welcomeEl = $('emptyHero');
  const heroRect = hero ? hero.getBoundingClientRect() : null;
  const welcomeRect = welcomeEl ? welcomeEl.getBoundingClientRect() : null;
  const chipsRect = document.querySelector('#emptyHero .emptychips') ? document.querySelector('#emptyHero .emptychips').getBoundingClientRect() : null;
  check('hero-in-welcome', !!heroRect && !!welcomeRect && !!chipsRect && !!hero && welcomeEl.contains(hero)
    && heroRect.top >= chipsRect.bottom - 1 && heroRect.top >= welcomeRect.top,
    heroRect && chipsRect ? Math.round(heroRect.top) + 'px / chips bottom ' + Math.round(chipsRect.bottom) + 'px' : 'missing');
  check('hero-default-collapsed', !!hero && !hero.hidden && hero.classList.contains('is-collapsed') && hero.querySelectorAll('#heroMini .hero-cell').length === 7 && $('heroGrid').children.length === 0 && /\d+ 个会话 · [\d.]+[kMB]? tokens/.test((hero.querySelector('#heroMini .hero-cell') || {}).title || ''),
    hero ? hero.querySelectorAll('#heroMini .hero-cell').length + ' mini / ' + ($('heroGrid') ? $('heroGrid').children.length : '?') + ' year' : 'missing');
  check('hero-summary-line', !!$('heroSummary') && /本周 \d+ 个会话 · [\d.]+[kMB]? tokens/.test($('heroSummary').textContent),
    $('heroSummary') ? $('heroSummary').textContent : 'missing');
  check('hero-no-metric-switch', !document.querySelector('.hero-metric-btn') && typeof window.setHeroMetric === 'undefined' && typeof window.setHeroGroup === 'undefined');
  check('hero-no-group-filter', !$('heroGroupFilter') && !document.querySelector('.hero-group-filter'));
  if ($('heroActToggle') && $('heroActivity')) {
    const stableEl = $('emptyHero');
    const wasCollapsed = $('heroActivity').classList.contains('is-collapsed');
    const collapsedHeight = $('heroActivity').getBoundingClientRect().height;
    const heroTopBefore = stableEl ? stableEl.getBoundingClientRect().top : null;
    $('heroActToggle').click();
    const heroExpanded = $('heroActivity').getBoundingClientRect();
    const heroTopAfter = stableEl ? stableEl.getBoundingClientRect().top : null;
    check('hero-collapse-toggle', $('heroActivity').classList.contains('is-collapsed') !== wasCollapsed && $('heroGrid').querySelectorAll('.hero-cell').length > 300,
      wasCollapsed + ' -> ' + $('heroActivity').classList.contains('is-collapsed') + ' / ' + $('heroGrid').querySelectorAll('.hero-cell').length + ' cells');
    check('hero-month-axis', !!$('heroMonths') && $('heroMonths').children.length >= 12 && /\d+ 个会话 · [\d.]+[kMB]? tokens/.test(($('heroGrid').querySelector('.hero-cell[title]') || {}).title || ''), $('heroMonths') ? $('heroMonths').children.length : 0);
    check('hero-scroll-wrapper', !!document.querySelector('#heroActivity .hero-scroll #heroGrid') && !!document.querySelector('#heroActivity .hero-scroll #heroMonths'));
    check('hero-grid-click-navigates', String((document.querySelector('#heroActivity .hero-scroll') || {}).getAttribute ? document.querySelector('#heroActivity .hero-scroll').getAttribute('data-onclick') : '').indexOf('openToolSheet') >= 0);
    $('heroActToggle').click();
    const restoredHeight = $('heroActivity').getBoundingClientRect().height;
    check('hero-collapse-restore', $('heroActivity').classList.contains('is-collapsed') === wasCollapsed && $('heroGrid').children.length === 0);
    // 展开时欢迎组锚定原位、只向下生长；收起后高度还原
    check('hero-expand-anchored', heroTopBefore !== null && heroTopAfter !== null && Math.abs(heroTopAfter - heroTopBefore) < 2 && heroExpanded.height > collapsedHeight + 20 && Math.abs(restoredHeight - collapsedHeight) < 2 && !!stableEl && stableEl.contains($('heroActivity')),
      Math.round(collapsedHeight) + 'px -> ' + Math.round(heroExpanded.height) + 'px / top Δ' + Math.round((heroTopAfter || 0) - (heroTopBefore || 0)) + 'px');
    // 迷你格不冒泡触发跳转：必须仍停留在对话视图
    $('heroMini').dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await sleep(150);
    check('hero-mini-no-nav', !!$('chatpane') && !$('chatpane').hidden && !!$('settingspane') && $('settingspane').hidden,
      'chatHidden=' + ($('chatpane') ? $('chatpane').hidden : 'missing'));
  }
  const ctxEl = $('ctxPill');
  check('statusbar-telemetry', !!$('statusbar') && !!$('usage') && !!ctxEl && $('statusbar').getAttribute('role') === 'status' && $('statusbar').getAttribute('aria-live') === 'polite' && !!ctxEl.closest('.composerright') && !ctxEl.closest('#statusbar') && ctxEl.nextElementSibling === $('runtimeChip'),
    ctxEl ? (ctxEl.parentElement ? ctxEl.parentElement.className : '?') : 'missing');
  // 空态输入框贴底：chatwrap 撑开剩余空间，composer 落在主视口下半区且底部贴近 pane 底部
  const paneEl = $('chatpane'), compEl = document.querySelector('.composer'), wrapEl = $('chatWrap');
  const pr = paneEl ? paneEl.getBoundingClientRect() : null;
  const cr = compEl ? compEl.getBoundingClientRect() : null;
  check('empty-composer-bottom', !!paneEl && paneEl.classList.contains('is-empty') && !paneEl.hidden && !!pr && !!cr
    && (pr.bottom - cr.bottom) < 60 && cr.top > pr.top + pr.height * 0.5
    && !!wrapEl && getComputedStyle(wrapEl).flexGrow === '1',
    cr && pr ? Math.round(pr.bottom - cr.bottom) + 'px / grow=' + (wrapEl ? getComputedStyle(wrapEl).flexGrow : '?') : 'missing');

  // 空会话按分组隔离复用：同分组不产生重复空会话，不同分组各自最多保留一个空白会话
  await window.newSession('probe-grp-a');
  const idGrpA = appState.session_id;
  await window.newSession('probe-grp-a');
  check('new-session-reuse-empty', appState.session_id === idGrpA, idGrpA + ' -> ' + appState.session_id);
  await window.newSession('probe-grp-b');
  const idGrpB = appState.session_id;
  await window.newSession('probe-grp-b');
  check('new-session-per-group-isolated', idGrpB !== idGrpA && appState.session_id === idGrpB,
    'A=' + idGrpA + ' B=' + idGrpB + ' cur=' + appState.session_id);
  // 批次1：切换会话时按会话隔离输入草稿
  await window.selectSession(idGrpA);
  input.value = 'draft-for-A';
  await window.selectSession(idGrpB);
  const clearedInB = input.value === '';
  await window.selectSession(idGrpA);
  const restoredInA = input.value === 'draft-for-A';
  check('session-draft-isolation', clearedInB && restoredInA, 'clearedInB=' + clearedInB + ' restoredInA=' + restoredInA);
  input.value = '';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  // 切换工作区分组不得把当前会话搬家到目标分组
  await window.selectSession(idGrpA);
  const switchedSt = await window.workGroupSwitch('probe-grp-b');
  const sessA = (switchedSt && switchedSt.sessions || []).find(s => s.id === idGrpA);
  check('workgroup-switch-keeps-session-group',
    !!sessA && sessA.group === 'probe-grp-a' && switchedSt.session_id === idGrpB,
    'sessA.group=' + (sessA ? sessA.group : 'missing') + ' active=' + (switchedSt && switchedSt.session_id));
  await window.sessionDelete(idGrpA);
  await window.sessionDelete(idGrpB);
  await window.workGroupRemove('probe-grp-a');
  await window.workGroupRemove('probe-grp-b');

  // 可选：留在指定页面供截图/人工验收。view 支持 extensions、
  // settings:<tab>、sheet:<name>、chat、extensions-view。
  // 只在 WIN7H_WEBCHAT_PROBE_STAY 存在时启用，不影响常规探针。
  let stayInfo = null;
  try {
    if (typeof window.probeStay === 'function') {
      stayInfo = await window.probeStay();
      if (stayInfo && stayInfo.view === 'extensions') {
        window.openSettingsTab('extensions');
        if (stayInfo.url) {
          try { await window.pluginIndexSave(stayInfo.url, stayInfo.keys || ''); } catch (_) {}
          try { await window.pluginMarketRefresh(); } catch (_) {}
        }
        await sleep(3500);
        if (stayInfo.url) {
          const marketText = String(($('pluginMarketMsg') || {}).textContent || '') + ' ' +
            String(($('pluginMarketList') || {}).textContent || '');
          check('plugin-market-offline-error',
            /(失败|错误|离线|超时|连接|无法|不可达)/.test(marketText),
            marketText.slice(0, 300));
          // 把错误提示滚到可视区，方便 VM 截图留证。
          const msg = $('pluginMarketMsg');
          if (msg && msg.scrollIntoView) msg.scrollIntoView({ block: 'center' });
          await sleep(600);
        }
      } else if (stayInfo && stayInfo.view) {
        const v = String(stayInfo.view);
        if (v.indexOf('settings:') === 0) {
          window.openSettingsTab(v.slice('settings:'.length));
        } else if (v.indexOf('sheet:') === 0) {
          window.openSheet(v.slice('sheet:'.length));
        } else if (v === 'extensions-view') {
          window.showView('extensions');
        } else if (v === 'chat') {
          window.showView('chat');
        }
        await sleep(1800);
      }
    }
  } catch (e) {
    if (stayInfo && stayInfo.url) check('plugin-market-offline-error', false, String(e));
  }

  // 界面语言：切到英文再切回中文，验证即时生效、持久化与恢复。
  try {
    const navLabels = () => Array.from(document.querySelectorAll('.rail-btn[data-view]')).map(b => b.getAttribute('data-label') || '').join(',');
    await pickLanguage('en');
    await sleep(250);
    const enSnap = {
      lang: document.documentElement.lang,
      bodyLang: document.body.dataset.lang,
      nav: navLabels(),
      cmd: (document.querySelector('.cmdlabel') || {}).textContent || '',
      ph: $('input') ? $('input').getAttribute('placeholder') : '',
      back: (document.querySelector('.snav-back span') || {}).textContent || '',
      perm: (document.querySelector('#permMenu [data-mode="ask"] .gname') || {}).textContent || '',
      chip: (document.querySelector('.emptychips button span') || {}).textContent || '',
      done: typeof t === 'function' ? t('完成') : ''
    };
    const stEn = await window.settings();
    check('i18n-en-applied', enSnap.lang === 'en' && enSnap.bodyLang === 'en' && /Chats/.test(enSnap.nav)
      && /Commands/.test(enSnap.cmd) && /What should I do/.test(enSnap.ph) && /Back to chat/.test(enSnap.back)
      && enSnap.perm === 'Ask every time' && enSnap.chip === 'Map this repo' && enSnap.done === 'Done',
      JSON.stringify(enSnap));
    check('i18n-en-saved', !!(stEn && stEn.language === 'en'), stEn && stEn.language);
    let beErrEn = '';
    try { await window.deleteKnowledge('__probe_missing_doc__'); } catch (e) { beErrEn = String(e); }
    check('i18n-backend-error-en', /Document not found/.test(beErrEn), beErrEn);
    const tabProbe = {};
    for (const tab of ['model', 'prefs', 'look', 'perm', 'network', 'usage', 'diagnostics']) {
      openSettingsTab(tab);
      await sleep(220);
      const c = $('settingsContent');
      tabProbe[tab] = {
        title: ($('settingsTitle') || {}).textContent || '',
        sub: ($('settingsSub') || {}).textContent || '',
        snippet: String((c && c.textContent) || '').replace(/\s+/g, ' ').trim().slice(0, 160),
        full: String((c && c.textContent) || '')
      };
    }
    const stt = tabProbe;
    check('i18n-settings-tabs-en',
      /Model & endpoint/.test(stt.model.title) && /Creativity \(temperature\)/.test(stt.prefs.snippet)
      && /Appearance & interaction/.test(stt.look.title) && /Interface language/.test(stt.look.full)
      && /Permissions & execution/.test(stt.perm.title) && /Approval mode/.test(stt.perm.full)
      && /Network & notifications/.test(stt.network.title) && /Budget & pricing/.test(stt.usage.title)
      && /Diagnostics & about/.test(stt.diagnostics.title), JSON.stringify({model:stt.model.title,prefs:stt.prefs.title,look:stt.look.title,perm:stt.perm.title,network:stt.network.title,usage:stt.usage.title,diagnostics:stt.diagnostics.title,lookHasLang:/Interface language/.test(stt.look.full),permHasApproval:/Approval mode/.test(stt.perm.full),prefsHasTemp:/Creativity \(temperature\)/.test(stt.prefs.full)}));
    const panelProbe = {};
    openSettingsTab('extensions');
    await waitFor(() => /Plugin market/.test(String((document.querySelector('#extensionsViewContent') || $('extensionsContent') || {}).textContent || '')), 2500);
    panelProbe.extensions = String((document.querySelector('#extensionsViewContent') || $('extensionsContent') || {}).textContent || '').slice(0, 4000);
    openSettingsTab('remote');
    await waitFor(() => /Remote console/.test(String(($('remoteContent') || {}).textContent || '')), 1500);
    panelProbe.remote = String(($('remoteContent') || {}).textContent || '');
    openSettingsTab('knowledge');
    await waitFor(() => /Import documents/.test(String((document.querySelector('#knowledgeViewContent') || $('knowledgeContent') || {}).textContent || '')), 2500);
    panelProbe.knowledge = String((document.querySelector('#knowledgeViewContent') || $('knowledgeContent') || {}).textContent || '');
    openSheet('automation');
    await waitFor(() => /Scheduled tasks/.test(String(($('automationContent') || {}).textContent || '')), 2500);
    panelProbe.automation = String(($('automationContent') || {}).textContent || '').slice(0, 4000);
    check('i18n-panels-en',
      /Plugin market/.test(panelProbe.extensions) && /Skills & subagents/.test(panelProbe.extensions) && /MCP & devices/.test(panelProbe.extensions)
      && /Remote console/.test(panelProbe.remote) && /Connection & listening/.test(panelProbe.remote)
      && /Import documents/.test(panelProbe.knowledge)
      && /Scheduled tasks/.test(panelProbe.automation) && /Folder watch/.test(panelProbe.automation) && /Intranet browser/.test(panelProbe.automation),
      JSON.stringify({ext:/Plugin market/.test(panelProbe.extensions)&&/Skills & subagents/.test(panelProbe.extensions),remote:/Connection & listening/.test(panelProbe.remote),kb:/Import documents/.test(panelProbe.knowledge),auto:/Scheduled tasks/.test(panelProbe.automation)&&/Folder watch/.test(panelProbe.automation),autoHead:panelProbe.automation.slice(0,160)}));
    await pickLanguage('zh-CN');
    await sleep(250);
    const zhSnap = {
      lang: document.documentElement.lang,
      bodyLang: document.body.dataset.lang,
      nav: navLabels(),
      ph: $('input') ? $('input').getAttribute('placeholder') : ''
    };
    const stZh = await window.settings();
    check('i18n-zh-restored', zhSnap.lang === 'zh-CN' && zhSnap.bodyLang === 'zh' && /会话/.test(zhSnap.nav)
      && /有什么要我做的/.test(zhSnap.ph), JSON.stringify(zhSnap));
    check('i18n-zh-saved', !!(stZh && stZh.language === 'zh-CN'), stZh && stZh.language);
    let beErrZh = '';
    try { await window.deleteKnowledge('__probe_missing_doc__'); } catch (e) { beErrZh = String(e); }
    check('i18n-backend-error-zh', /未找到该文档/.test(beErrZh), beErrZh);
    let cycleOk = true, cycleDetail = '';
    for (let ci = 0; ci < 6; ci++) {
      const next = ci % 2 === 0 ? 'en' : 'zh-CN';
      await pickLanguage(next);
      await sleep(90);
      const labels = Array.from(document.querySelectorAll('.rail-btn[data-view]')).map(b => b.getAttribute('data-label') || '').join(',');
      const ok = next === 'en'
        ? (document.documentElement.lang === 'en' && /Chats/.test(labels) && typeof t === 'function' && t('完成') === 'Done')
        : (document.documentElement.lang === 'zh-CN' && /会话/.test(labels) && t('完成') === '完成');
      if (!ok) { cycleOk = false; cycleDetail = 'iter ' + ci + ': ' + document.documentElement.lang + '/' + labels; break; }
    }
    await pickLanguage('zh-CN');
    const stCycle = await window.settings();
    check('i18n-toggle-cycle', cycleOk && !!(stCycle && stCycle.language === 'zh-CN'), cycleDetail || (stCycle && stCycle.language));
  } catch (e) {
    check('i18n-switch', false, String(e));
  }

  const voiceCtxProbe = {
    secure: window.isSecureContext === true,
    origin: location.origin,
    protocol: location.protocol,
    mediaDevices: !!(navigator.mediaDevices && typeof navigator.mediaDevices.getUserMedia === 'function'),
    audioContext: typeof (window.AudioContext || window.webkitAudioContext) === 'function',
    supported: typeof voiceSupported === 'function' && voiceSupported(),
    micBtn: !!$('micBtn')
  };
  check('voice-secure-context', voiceCtxProbe.supported && voiceCtxProbe.secure
    && voiceCtxProbe.protocol === 'http:' && /^http:\/\/127\.0\.0\.1:\d+$/.test(voiceCtxProbe.origin)
    && voiceCtxProbe.mediaDevices && voiceCtxProbe.audioContext && voiceCtxProbe.micBtn,
    JSON.stringify(voiceCtxProbe));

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
