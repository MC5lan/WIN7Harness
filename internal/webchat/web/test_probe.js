(async function () {
  'use strict';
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
  const tabs = Array.from(document.querySelectorAll('.snavitem'));
  check('settings-tabs-count', tabs.length >= 10, tabs.length);
  for (const tab of tabs) {
    const name = tab.dataset.tab || 'unknown';
    tab.click();
    await sleep(100);
    const content = $('settingsContent');
    check('settings-' + name, !!content && content.textContent.trim().length > 0, content ? content.textContent.trim().slice(0, 80) : 'missing');
    const controlCount = content ? content.querySelectorAll('input, select, textarea, button').length : 0;
    const readOnlyPage = name === 'workspace' || name === 'usage';
    check('settings-controls-' + name, controlCount > 0 || readOnlyPage, controlCount);
  }

  for (const ctab of Array.from(document.querySelectorAll('.ctab'))) {
    const name = ctab.dataset.ctab || 'unknown';
    ctab.click();
    await sleep(100);
    check('ctab-' + name, true);
  }
  window.showView('chat');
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
})();
