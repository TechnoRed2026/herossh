'use strict';
const token = location.hash.slice(1);
const $app = document.getElementById('app');
let S = null;                                  // state from the program
let view = 'home', query = '', selected = null, section = 'appearance';
let draft = null;                              // edited, not yet saved settings
const newPane = (conn, title) => ({conn, title, id: '', path: '', parent: '', entries: [], sel: new Set(), sort: 'name', asc: true, last: null, busy: ''});
const panes = [newPane('local', 'This computer'), newPane('', '')];
let focused = 0, jobs = [], jobsTimer = null;
const tabs = [];                               // terminal tabs, see term.js
let activeTab = null, history_ = [];
const folded = new Set();                      // groups closed in the sidebar

// ───────────── helpers ─────────────

const ICONS = {
  server: 'M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01',
  folder: 'M3 6h6l2 2h10v11H3z',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  sliders: 'M4 7h10M18 7h2M4 17h2M10 17h10M16 5v4M8 15v4',
  terminal: 'M5 7l5 5-5 5M13 17h6',
  plus: 'M12 5v14M5 12h14',
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM16.5 16.5L21 21',
  edit: 'M4 20h4L19 9l-4-4L4 16zM13.5 6.5l4 4',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13',
  up: 'M12 19V5M6 11l6-6 6 6',
  refresh: 'M20 11a8 8 0 1 0-2.3 6M20 5v6h-6',
  newfolder: 'M3 6h6l2 2h10v11H3zM12 11v5M9.5 13.5h5',
  right: 'M5 12h14M13 6l6 6-6 6',
  left: 'M19 12H5M11 6l-6 6 6 6',
  close: 'M6 6l12 12M18 6L6 18',
  lock: 'M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3',
  power: 'M12 3v8M7.1 6.6a8 8 0 1 0 9.8 0',
  import: 'M12 3v12M7 10l5 5 5-5M4 20h16',
  more: 'M5 12h.01M12 12h.01M19 12h.01',
  unplug: 'M9 7V3M15 7V3M6 7h12v4a6 6 0 0 1-12 0zM12 17v4',
  home: 'M4 11l8-7 8 7M6 10v10h12V10',
  chat: 'M4 5h16v11H9l-5 4zM8 9h8M8 12h5',
  list: 'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',
  window: 'M14 4h6v6M20 4l-8 8M18 14v6H4V6h6',
  chevron: 'M9 6l6 6-6 6',
  send: 'M4 12l16-8-6 16-3-6z',
  stop: 'M7 7h10v10H7z',
};
function icon(name) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('class', 'i'); s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true');
  const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  p.setAttribute('d', ICONS[name]);
  if (name === 'more') p.setAttribute('stroke-width', '2.8');
  s.append(p);
  return s;
}

// h builds an element; text always goes in as text, never as HTML (file names come from servers).
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k === 'style') e.style.cssText = v;
    else if (k in e && k !== 'list') e[k] = v;
    else e.setAttribute(k, v);
  }
  for (const c of kids.flat()) if (c != null && c !== false) e.append(c);
  return e;
}
const btn = (label, onclick, cls = '', ic = null, props = {}) => h('button', {type: 'button', class: 'btn ' + cls, onclick, ...props}, ic && icon(ic), label);
const iconBtn = (ic, label, onclick, cls = '', props = {}) => h('button', {type: 'button', class: 'btn icon quiet ' + cls, title: label, 'aria-label': label, onclick, ...props}, icon(ic));

async function rpc(method, args) {
  const r = await fetch('/rpc', {method: 'POST', headers: {'X-Herossh-Token': token}, body: JSON.stringify({method, args: args || {}})});
  if (!r.ok) throw new Error('This page is out of date. Open HeroSSH again.');
  const j = await r.json();
  if (j.error) {
    if (j.error === 'locked') await refresh();
    throw new Error(j.error);
  }
  return j.ok;
}

let toastTimer;
function toast(text, bad) {
  const t = document.getElementById('toast');
  t.textContent = text; t.className = bad ? 'bad' : ''; t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.hidden = true, bad ? 7000 : 2500);
}
const fail = e => toast(e.message || String(e), true);

// dialog shows a box (or a side sheet) and resolves with what onOK returns, or null when closed.
function dialog({title, body, ok, onOK, danger, sheet, locked}) {
  return new Promise(resolve => {
    const err = h('div', {class: 'err', role: 'alert'});
    const opener = document.activeElement;
    const done = v => { veil.remove(); opener?.focus?.(); resolve(v); };
    const okBtn = ok && h('button', {type: 'submit', class: 'btn ' + (danger ? 'danger' : 'primary')}, ok);
    const form = h('form', {class: 'dlg', role: 'dialog', 'aria-label': title, onsubmit: async ev => {
      ev.preventDefault(); if (!okBtn) return;
      okBtn.disabled = true; err.textContent = '';
      try { done(onOK ? await onOK() : true); }
      catch (e) { err.textContent = e.message; okBtn.disabled = false; }
    }},
      h('header', {}, h('h3', {}, title), locked ? null : iconBtn('close', 'Close', () => done(null))),
      h('div', {class: 'body'}, body, err),
      h('footer', {}, locked ? null : btn('Cancel', () => done(null)), okBtn));
    const veil = h('div', {class: 'veil' + (sheet ? ' sheet' : '') + (locked ? ' solid' : ''), onkeydown: ev => {
      if (ev.key === 'Escape' && !locked) done(null);
      ev.stopPropagation();
    }}, form);
    veil.close = () => done(null);
    document.body.append(veil);
    (form.querySelector('[data-focus]') || form.querySelector('.body input, .body select') || okBtn)?.focus();
  });
}
const confirmBox = (title, text, ok, danger) => dialog({title, body: h('p', {}, text), ok, danger});
function ask(title, label, value = '', ok = 'OK') {
  const i = h('input', {type: 'text', value, 'data-focus': '', spellcheck: false});
  return dialog({title, body: h('label', {class: 'fld'}, h('span', {}, label), i), ok, onOK: () => i.value || null});
}

function closeMenu() { document.querySelector('.menu')?.remove(); }
function menu(ev, items) {
  ev.preventDefault(); ev.stopPropagation(); closeMenu();
  const m = h('div', {class: 'menu', role: 'menu', onkeydown: e => { if (e.key === 'Escape') closeMenu(); e.stopPropagation(); }},
    items.map(it => it === '-' ? h('hr') : h('button', {type: 'button', role: 'menuitem', class: it.danger ? 'danger' : '', disabled: !!it.disabled,
      onclick: () => { closeMenu(); it.run(); }}, icon(it.icon), it.label)));
  document.body.append(m);
  const r = ev.currentTarget?.getBoundingClientRect?.();
  const x = ev.clientX || r?.left || 0, y = ev.clientY || r?.bottom || 0;
  m.style.left = Math.max(4, Math.min(x, innerWidth - m.offsetWidth - 4)) + 'px';
  m.style.top = Math.max(4, Math.min(y, innerHeight - m.offsetHeight - 4)) + 'px';
  m.querySelector('button:not(:disabled)')?.focus();
}
document.addEventListener('mousedown', e => { if (!e.target.closest('.menu')) closeMenu(); });

const size = n => {
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < 4) { n /= 1024; i++; }
  return (i ? n.toFixed(n < 10 ? 1 : 0) : n) + ' ' + u[i];
};
const when = t => {
  if (t <= 0) return '';
  const d = new Date(t * 1000), z = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${z(d.getMonth() + 1)}-${z(d.getDate())} ${z(d.getHours())}:${z(d.getMinutes())}`;
};
function ago(t) {
  if (!t) return 'Never';
  const s = Date.now() / 1000 - t;
  if (s < 60) return 'Just now';
  if (s < 3600) return Math.floor(s / 60) + ' min ago';
  if (s < 86400) return Math.floor(s / 3600) + ' h ago';
  if (s < 2592000) return Math.floor(s / 86400) + ' days ago';
  return when(t).slice(0, 10);
}

// ───────────── shell ─────────────

const lightQuery = matchMedia('(prefers-color-scheme: light)');
function applyLook() {
  const c = draft || S.settings;
  const mode = c.app_mode === 'system' ? (lightQuery.matches ? 'light' : 'dark') : c.app_mode;
  document.documentElement.dataset.mode = mode;
  document.documentElement.dataset.accent = c.app_accent;
}
lightQuery.addEventListener('change', () => S && applyLook());

async function refresh() {
  S = await rpc('state');
  applyLook();
  render();
  if (!S.locked) applyTermLook();
}

const dirty = () => !!draft && (JSON.stringify(draft) !== JSON.stringify(S.settings));

async function show(next) {
  if (view === 'settings' && next !== 'settings' && dirty()) {
    if (!await confirmBox('Unsaved settings', 'Your changes to Settings have not been saved.', 'Discard changes', true)) return false;
  }
  if (next !== 'settings') draft = null;
  view = next;
  applyLook();
  render();
  return true;
}

function render() {
  closeMenu();
  if (S.locked) return renderLock();
  if (!document.getElementById('side')) buildShell();
  if (selected && !S.sessions.some(s => s.id === selected)) selected = null;
  drawSide();
  drawTabs();
  drawView();
}

function buildShell() {
  const search = h('input', {type: 'search', id: 'search', placeholder: 'Search servers', 'aria-label': 'Search servers', value: query,
    oninput: e => { query = e.target.value; drawSide(); },
    onkeydown: e => {
      if (e.key === 'Enter') { const s = matching()[0]; if (s) connectDefault(s); }
      if (e.key === 'Escape') { query = e.target.value = ''; drawSide(); }
    }});
  $app.replaceChildren(
    h('aside', {id: 'side'},
      h('div', {class: 'brand'}, h('img', {src: '/icon.png', alt: ''}), h('b', {}, 'HeroSSH'), h('span', {class: 'ver'}, S.version)),
      h('div', {class: 'search'}, icon('search'), search),
      h('div', {id: 'hosts', 'aria-label': 'Servers'}),
      h('button', {type: 'button', class: 'btn updnote', id: 'updnote', hidden: true, onclick: async () => {
        section = 'updates';
        if (view !== 'settings') await show('settings'); else render();
      }}, icon('refresh'), 'Update available'),
      h('div', {class: 'sidefoot'},
        btn('New server', () => editSession(null), 'primary', 'plus', {id: 'new'}),
        iconBtn('import', 'Import servers', importDialog),
        S.encrypted ? iconBtn('lock', 'Lock', lock, '', {id: 'lock'}) : null,
        iconBtn('power', 'Quit', quit))),
    h('main', {},
      h('div', {id: 'tabs'}),
      h('div', {id: 'stage'}, h('div', {id: 'view'}), h('div', {id: 'terms', hidden: true}))),
    h('aside', {id: 'ai', 'aria-label': 'AI assistant', hidden: true}));
  for (const t of tabs) document.getElementById('terms').append(t.el);
}

const hay = s => [s.name, s.host, s.user, s.group].join(' ').toLowerCase();
function matching() {
  const q = query.trim().toLowerCase();
  return S.sessions.filter(s => !q || hay(s).includes(q));
}

function drawSide() {
  const box = document.getElementById('hosts');
  if (!box) return;
  document.getElementById('updnote').hidden = !updateReady();
  const scroll = box.scrollTop, had = box.contains(document.activeElement) && document.activeElement.dataset.id;
  const list = matching();
  const groups = new Map();
  for (const s of list) { if (!groups.has(s.group)) groups.set(s.group, []); groups.get(s.group).push(s); }
  const out = [];
  for (const [g, members] of groups) {
    const closed = !query && folded.has(g);
    if (g || groups.size > 1) out.push(h('button', {type: 'button', class: 'grp', 'aria-expanded': String(!closed),
      onclick: () => { closed ? folded.delete(g) : folded.add(g); drawSide(); }}, icon('chevron'), h('span', {}, g || 'No group'), h('em', {}, String(members.length))));
    if (!closed) out.push(...members.map(hostRow));
  }
  if (!list.length) out.push(h('p', {class: 'none'}, S.sessions.length ? 'No server matches.' : 'No servers yet.'));
  box.replaceChildren(...out);
  box.scrollTop = scroll;
  if (had) box.querySelector(`.host[data-id="${had}"]`)?.focus();
}

function hostRow(s) {
  const open = tabs.some(t => t.sid === s.id && t.id) || panes[1].id === s.id && panes[1].conn;
  const act = (ic, label, run) => iconBtn(ic, label, ev => { ev.stopPropagation(); run(s); }, '', {tabIndex: -1, ondblclick: e => e.stopPropagation()});
  const row = h('div', {class: 'host' + (selected === s.id && view === 'home' ? ' sel' : ''), tabIndex: 0, 'data-id': s.id, role: 'button',
    title: `${s.name}\n${kind(s)} ${s.user ? s.user + '@' : ''}${address(s)}\nDouble-click to connect`,
    onclick: () => selectHost(s.id), ondblclick: () => connectDefault(s),
    oncontextmenu: ev => sessionMenu(ev, s),
    onkeydown: ev => {
      if (ev.target !== row) return;
      if (ev.key === 'Enter') connectDefault(s);
      else if (ev.key === ' ') selectHost(s.id);
      else if (ev.key === 'Delete') deleteSession(s);
      else if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
        const all = [...document.querySelectorAll('#hosts .host')];
        all[all.indexOf(row) + (ev.key === 'ArrowDown' ? 1 : -1)]?.focus();
      } else return;
      ev.preventDefault();
    }},
    h('i', {class: open ? 'dot on' : 'dot', title: open ? 'Connected' : ''}),
    h('span', {class: 'who'}, h('b', {}, s.name), h('small', {}, (s.user ? s.user + '@' : '') + address(s))),
    h('span', {class: 'quick'},
      isSSH(s) ? act('terminal', 'Open terminal on ' + s.name, openTerminal) : null,
      act('folder', 'Browse files on ' + s.name, openFiles)));
  return row;
}

async function selectHost(id) {
  if (view !== 'home' && !await show('home')) return;
  selected = id;
  drawSide(); drawTabs(); drawView();
}

function drawTabs() {
  const bar = document.getElementById('tabs');
  if (!bar) return;
  const tab = (label, ic, on, run, props = {}) => h('button', {type: 'button', class: 'tab', 'aria-current': String(on), onclick: run, ...props}, icon(ic), h('span', {}, label));
  bar.replaceChildren(
    tab('Home', 'home', view === 'home', async () => { if (await show('home')) { selected = null; render(); } }, {'data-tab': 'home'}),
    tab('Files', 'folder', view === 'files', () => show('files'), {'data-tab': 'files'}),
    h('div', {class: 'termtabs'}, tabs.map(t => h('div', {class: 'ttab' + (view === 'term' && activeTab === t ? ' on' : ''),
      onauxclick: ev => { if (ev.button === 1) closeTab(t); }},
      h('button', {type: 'button', class: 'tab', 'aria-current': String(view === 'term' && activeTab === t), onclick: () => showTab(t)},
        h('i', {class: 'dot' + (t.id ? ' on' : '')}), h('span', {}, t.title)),
      iconBtn('close', 'Close ' + t.title, () => closeTab(t))))),
    h('button', {type: 'button', class: 'tab' + (updateReady() ? ' hasnew' : ''), 'data-tab': 'settings', 'aria-current': String(view === 'settings'), title: 'Settings', 'aria-label': 'Settings', onclick: () => show('settings')}, icon('sliders')),
    btn('Ask AI', () => toggleAI(), 'askai', 'chat', {id: 'askai'}));
}

function drawView() {
  const main = document.getElementById('view');
  if (!main) return;
  document.getElementById('terms').hidden = view !== 'term';
  main.hidden = view === 'term';
  if (view === 'term') return;
  main.replaceChildren();
  ({home: renderHome, files: renderFiles, settings: renderSettings})[view](main);
}

function renderLock() {
  if (document.querySelector('.veil.solid')) return;
  document.querySelectorAll('.veil').forEach(v => v.close());
  dropTabs();
  resetAI();
  $app.replaceChildren();
  const pw = h('input', {type: 'password', 'data-focus': ''});
  dialog({title: 'Unlock HeroSSH', locked: true, ok: 'Unlock',
    body: [h('p', {}, 'Your servers are encrypted.'), h('label', {class: 'fld'}, h('span', {}, 'Master password'), pw)],
    onOK: async () => { await rpc('unlock', {pass: pw.value}); return true; }}).then(() => refresh().catch(fail));
}

async function lock() {
  if (view === 'settings' && !await show('home')) return;
  if (tabs.some(t => t.id) && !await confirmBox('Lock HeroSSH', 'Open terminals will be closed.', 'Lock', true)) return;
  dropTabs();
  await rpc('lock').catch(fail);
  panes[1] = newPane('', '');
  selected = null; view = 'home'; history_ = [];
  refresh().catch(fail);
}

async function quit() {
  const busy = jobs.some(j => !j.done) ? 'A transfer is still running and will stop.' : tabs.some(t => t.id) ? 'Open terminals will be closed.' : '';
  if (busy && !await confirmBox('Quit HeroSSH', busy, 'Quit', true)) return;
  draft = null;
  dropTabs();
  await rpc('quit').catch(() => {});
  $app.replaceChildren(h('div', {class: 'empty'}, h('b', {}, 'HeroSSH has stopped'), h('p', {}, 'You can close this window.')));
}

// handshake runs a connect call, asking about a new server key or a password when the server
// needs it. It resolves to the call's result, or null when the user gives up.
async function handshake(s, call, stale = () => false) {
  let user = '', pass = '';
  for (;;) {
    const r = await call(user, pass);
    if (stale()) return r;
    if (r.needTrust) {
      const t = r.needTrust;
      const yes = await dialog({title: 'New server key', ok: 'Trust and save', body: [
        h('p', {}, `This computer has not connected to ${t.host} before. Trust it only if this fingerprint matches the one on your server.`),
        h('p', {}, t.keyType), h('div', {class: 'fp'}, t.fingerprint)]});
      if (!yes || stale()) return null;
      await rpc('trust', {host: t.host, fingerprint: t.fingerprint});
      continue;
    }
    if (r.needAuth) {
      const u = h('input', {type: 'text', value: user || s.user, name: 'user'});
      const pw = h('input', {type: 'password', name: 'password', 'data-focus': ''});
      const ok = await dialog({title: 'Sign in to ' + s.name, ok: 'Connect', body: [h('p', {}, r.message), fld('User', u), fld('Password', pw)]});
      if (!ok || stale()) return null;
      user = u.value; pass = pw.value;
      continue;
    }
    return r;
  }
}

// ───────────── sessions ─────────────

const kind = s => s.proto === 'ftp' ? 'FTP' : s.proto.startsWith('ftps') ? 'FTPS' : 'SSH';
const isSSH = s => kind(s) === 'SSH';
const address = s => s.host + (s.port === (isSSH(s) ? 22 : 21) ? '' : ':' + s.port);
const connectDefault = s => isSSH(s) ? openTerminal(s) : openFiles(s);

function sessionMenu(ev, s) {
  menu(ev, [
    isSSH(s) && {label: 'Open terminal', icon: 'terminal', run: () => openTerminal(s)},
    isSSH(s) && {label: 'Open in a separate window', icon: 'window', run: () => terminalWindow(s)},
    {label: 'Browse files', icon: 'folder', run: () => openFiles(s)}, '-',
    {label: 'Edit', icon: 'edit', run: () => editSession(s)},
    {label: 'Duplicate', icon: 'copy', run: () => duplicate(s)}, '-',
    {label: 'Delete', icon: 'trash', danger: true, run: () => deleteSession(s)},
  ].filter(Boolean));
}

async function terminalWindow(s) {
  try { await rpc('terminal', {id: s.id}); toast('Opening a terminal for ' + s.name); await refresh(); }
  catch (e) { fail(e); }
}
async function duplicate(s) { await rpc('cloneSession', {id: s.id}).then(refresh).catch(fail); }
async function deleteSession(s) {
  if (!await confirmBox('Delete server', `Delete "${s.name}" (${address(s)})? This cannot be undone.`, 'Delete', true)) return;
  await rpc('deleteSession', {id: s.id}).then(refresh).catch(fail);
}

// parseTarget reads "user@host:port".
function parseTarget(text) {
  const m = /^(?:([^@\s]+)@)?(\[[^\]]+\]|[^:\s\/]+)(?::(\d{1,5}))?$/.exec(text.trim().replace(/^ssh\s+/, ''));
  return m && {user: m[1] || '', host: m[2].replace(/^\[|\]$/g, ''), port: Number(m[3] || 22)};
}

function renderHome(main) {
  const s = S.sessions.find(x => x.id === selected);
  const page = h('div', {class: 'home'});
  main.append(page);
  if (s) return renderDetails(page, s);

  const quickBox = h('input', {type: 'text', id: 'quick', placeholder: 'user@host or user@host:port', spellcheck: false, 'aria-label': 'Server to connect to'});
  const quick = h('form', {class: 'quickform', onsubmit: async ev => {
    ev.preventDefault();
    const t = parseTarget(quickBox.value);
    if (!t) return toast('Write it like root@10.0.0.5 or deploy@example.com:2222', true);
    try {
      const have = S.sessions.find(x => isSSH(x) && x.host === t.host && x.port === t.port && x.user === t.user);
      const id = have ? have.id : (await rpc('saveSession', {proto: '', name: '', group: '', useAgent: S.settings.agent_default, ...t})).id;
      await refresh();
      const made = S.sessions.find(x => x.id === id);
      if (made) openTerminal(made);
    } catch (e) { fail(e); }
  }}, quickBox, h('button', {type: 'submit', class: 'btn primary'}, icon('terminal'), 'Connect'));

  const recent = [...S.sessions].sort((a, b) => b.lastUsed - a.lastUsed).slice(0, 8);
  page.append(h('div', {class: 'hello'}, h('img', {src: '/icon.png', alt: ''}),
    h('div', {}, h('h1', {}, 'Where to?'), h('p', {}, 'Connect to a new server, or double-click one in the list.'))), quick);
  if (recent.length) {
    page.append(h('h2', {}, recent[0].lastUsed ? 'Recent' : 'Your servers'), h('div', {class: 'recent'}, recent.map(x =>
      h('div', {class: 'rrow', onclick: () => selectHost(x.id), ondblclick: () => connectDefault(x), oncontextmenu: ev => sessionMenu(ev, x)},
        h('span', {class: 'kind'}, kind(x)),
        h('b', {}, x.name), h('span', {class: 'addr'}, (x.user ? x.user + '@' : '') + address(x)), h('span', {class: 'when'}, ago(x.lastUsed)),
        btn('Connect', ev => { ev.stopPropagation(); connectDefault(x); }, '', null, {ondblclick: e => e.stopPropagation()})))));
  } else {
    page.append(h('div', {class: 'starter'},
      btn('Import from PuTTY, MobaXterm or OpenSSH', importDialog, '', 'import'),
      btn('Add a server with a key or password', () => editSession(null), '', 'plus'),
      btn('Set up the AI helper', () => openAI(true), '', 'chat')));
  }
}

function renderDetails(page, s) {
  const c = S.settings;
  let via = null;
  if (s.proxyType === 'system' || (!s.proxyType && c.gproxy_type === 'system')) via = 'System proxy';
  else if (s.proxyType && s.proxyType !== 'none') via = `${s.proxyType.toUpperCase()} ${s.proxyHost}:${s.proxyPort}`;
  else if (!s.proxyType && c.gproxy_type) via = `${c.gproxy_type.toUpperCase()} ${c.gproxy_host}:${c.gproxy_port}`;
  const auth = [s.hasPassword && 'Saved password', s.keyFile && 'Private key', s.useAgent && 'SSH agent'].filter(Boolean).join(', ') || 'Asks when connecting';
  const user = s.user || c.default_user;
  const command = isSSH(s) ? `ssh ${user ? user + '@' : ''}${s.host}${s.port === 22 ? '' : ' -p ' + s.port}` : `${s.proto === 'ftp' ? 'ftp' : 'ftps'}://${user ? user + '@' : ''}${s.host}:${s.port}`;
  const step = (small, big) => h('li', {}, h('small', {}, small), h('b', {}, big));
  page.classList.add('details');
  page.append(
    h('h1', {}, s.name),
    h('p', {class: 'sub'}, (isSSH(s) ? 'SSH and SFTP' : kind(s)) + (s.group ? ' in ' + s.group : '')),
    h('div', {class: 'actions'},
      isSSH(s) ? btn('Open terminal', () => openTerminal(s), 'primary big', 'terminal') : null,
      btn('Browse files', () => openFiles(s), isSSH(s) ? 'big' : 'primary big', 'folder'),
      h('span', {class: 'sp'}),
      btn('Edit', () => editSession(s), '', 'edit'), btn('Duplicate', () => duplicate(s), '', 'copy'), btn('Delete', () => deleteSession(s), 'danger', 'trash')),
    h('ol', {class: 'route', 'aria-label': 'Connection route'}, step('From', 'This computer'), via ? step('Through', via) : null, step('To', `${s.host}:${s.port}`)),
    h('div', {class: 'cmd'}, h('code', {}, command), iconBtn('copy', 'Copy', () => navigator.clipboard.writeText(command).then(() => toast('Copied.'), () => toast('Could not copy.', true)))),
    h('dl', {class: 'facts'}, h('dt', {}, 'Sign in'), h('dd', {}, auth), h('dt', {}, 'User'), h('dd', {}, user || 'Asks when connecting'), h('dt', {}, 'Last used'), h('dd', {}, ago(s.lastUsed))));
}

// ───────────── editor ─────────────

function segmented(options, value, onchange, label) {
  const box = h('div', {class: 'seg', role: 'group', 'aria-label': label || ''});
  box.value = value;
  box.append(...options.map(([v, t]) => h('button', {type: 'button', 'aria-pressed': String(v === value), onclick: ev => {
    box.value = v;
    for (const b of box.children) b.setAttribute('aria-pressed', String(b === ev.currentTarget));
    onchange?.(v);
  }}, t)));
  return box;
}
function select(options, value, props = {}) {
  const s = h('select', props, options.map(([v, t]) => h('option', {value: v}, t)));
  s.value = value;
  return s;
}
const fld = (label, control) => h('label', {class: 'fld'}, h('span', {}, label), control);
const toggleRow = (label, checked) => { const c = h('input', {type: 'checkbox', class: 'switch', checked}); return [h('label', {class: 'check'}, c, label), c]; };

// browse lets the user pick a file (or a folder) on this computer.
async function browse(title) {
  let picked = null, path = '';
  const where = h('p', {}), box = h('div', {class: 'picker'});
  const load = async dir => {
    const r = await rpc('list', {conn: 'local', path: dir});
    path = r.path; picked = null; where.textContent = path === '@drives' ? 'This PC' : path;
    const item = (name, ic, run) => h('button', {type: 'button', onclick: run}, icon(ic), name);
    box.replaceChildren(...[r.parent ? item('Parent folder', 'up', () => load(r.parent).catch(fail)) : null].filter(Boolean),
      ...r.entries.map(e => item(e.name, e.dir ? 'folder' : 'file', () => {
        const full = joinPath('local', path, e.name);
        if (e.dir) load(full).catch(fail);
        else { picked = full; box.closest('.veil').querySelector('form').requestSubmit(); }
      })));
    box.scrollTop = 0;
  };
  try { await load(''); } catch (e) { fail(e); return null; }
  return dialog({title, body: [where, box], ok: 'Use this folder', onOK: () => picked || path});
}

function editSession(s) {
  const o = s?.id ? s : {id: '', proto: '', name: s?.name || '', group: s?.group || '', host: s?.host || '', port: s?.port || 0, user: s?.user || '', keyFile: '', useAgent: S.settings.agent_default, proxyType: '', proxyHost: '', proxyPort: 0, proxyUser: ''};
  const text = (value, ph, name) => h('input', {type: 'text', value: value || '', placeholder: ph || '', name, spellcheck: false, autocomplete: 'off'});
  const secret = (has, name) => h('input', {type: 'password', name, placeholder: has ? 'Saved. Leave empty to keep it' : '', autocomplete: 'new-password'});
  const protoValue = o.proto === 'sftp' || o.proto === 'ssh' ? '' : o.proto;
  const defaultPort = v => v === '' ? 22 : v === 'ftps-implicit' ? 990 : 21;
  const port = text(o.port && o.port !== defaultPort(protoValue) ? o.port : '', String(defaultPort(protoValue)), 'port');
  const proto = segmented([['', 'SSH'], ['ftp', 'FTP'], ['ftps', 'FTPS'], ['ftps-implicit', 'FTPS implicit']], protoValue, v => {
    port.placeholder = String(defaultPort(v));
    keys.hidden = v !== '';
  }, 'Protocol');
  const name = text(o.name, 'Same as the host if empty', 'name');
  const groups = h('datalist', {id: 'groups'}, [...new Set(S.sessions.map(x => x.group).filter(Boolean))].map(g => h('option', {value: g})));
  const grp = text(o.group, 'None', 'group'); grp.setAttribute('list', 'groups');
  const host = text(o.host, 'example.com or 10.0.0.5', 'host'); host.dataset.focus = '';
  const user = text(o.user, S.settings.default_user || 'Ask when connecting', 'user');
  const password = secret(o.hasPassword, 'password');
  const keyFile = text(o.keyFile, 'None', 'keyFile');
  const keyPass = secret(o.hasKeyPass, 'keyPass');
  const [agentRow, useAgent] = toggleRow('Use the SSH agent', o.useAgent);
  const keys = h('div', {hidden: protoValue !== ''},
    fld('Private key file', h('div', {class: 'with-btn'}, keyFile, btn('Browse', async () => { const p = await browse('Choose a private key'); if (p) keyFile.value = p; }))),
    fld('Key passphrase', keyPass), agentRow);
  const proxyHost = text(o.proxyHost, '127.0.0.1', 'proxyHost'), proxyPort = text(o.proxyPort || '', '1080', 'proxyPort');
  const proxyUser = text(o.proxyUser, 'Optional', 'proxyUser'), proxyPass = secret(o.hasProxyPass, 'proxyPass');
  const manual = v => ['socks5', 'socks4', 'http'].includes(v);
  const proxyFields = h('div', {hidden: !manual(o.proxyType)},
    h('div', {class: 'duo'}, fld('Proxy host', proxyHost), fld('Port', proxyPort)),
    h('div', {class: 'duo even'}, fld('Proxy user', proxyUser), fld('Proxy password', proxyPass)));
  const proxyType = select([['', 'Same as in Settings'], ['none', 'No proxy'], ['socks5', 'SOCKS5'], ['socks4', 'SOCKS4'], ['http', 'HTTP'], ['system', 'System proxy']], o.proxyType, {name: 'proxyType'});
  proxyType.addEventListener('change', () => proxyFields.hidden = !manual(proxyType.value));
  const saved = o.hasPassword || o.hasKeyPass || o.hasProxyPass;
  const [forgetRow, forget] = toggleRow('Remove the saved passwords', false);
  const num = v => { const n = Number(String(v).trim() || 0); if (!Number.isInteger(n) || n < 0 || n > 65535) throw new Error('A port is a number from 1 to 65535.'); return n; };
  const fieldset = (title, ...kids) => h('fieldset', {class: 'fs'}, h('legend', {}, title), ...kids);
  dialog({title: o.id ? 'Edit ' + o.name : 'New server', sheet: true, ok: o.id ? 'Save changes' : 'Add server',
    body: [
      fieldset('Server', h('div', {class: 'fld'}, proto), h('div', {class: 'duo'}, fld('Host', host), fld('Port', port)),
        h('div', {class: 'duo even'}, fld('Name', name), fld('Group', grp)), groups),
      fieldset('Sign in', h('div', {class: 'duo even'}, fld('User', user), fld('Password', password)), keys, saved ? forgetRow : null),
      fieldset('Proxy', fld('Connect through', proxyType), proxyFields),
    ],
    onOK: async () => {
      const r = await rpc('saveSession', {
        id: o.id, proto: proto.value, name: name.value, group: grp.value, host: host.value, port: num(port.value) || defaultPort(proto.value), user: user.value,
        password: password.value, keyFile: keyFile.value, keyPass: keyPass.value, useAgent: useAgent.checked,
        proxyType: proxyType.value, proxyHost: proxyHost.value, proxyPort: num(proxyPort.value), proxyUser: proxyUser.value, proxyPass: proxyPass.value,
        forget: forget.checked,
      });
      selected = r.id;
      return true;
    }}).then(ok => ok && refresh().catch(fail));
}

function importDialog() {
  const src = select(S.importSources.map((s, i) => [String(i), s.Name]), '0', {name: 'source'});
  const hint = h('p', {});
  const path = h('input', {type: 'text', name: 'path', placeholder: 'Leave empty for the usual place', spellcheck: false});
  const describe = () => hint.textContent = S.importSources[+src.value].Desc;
  src.addEventListener('change', describe); describe();
  dialog({title: 'Import sessions', ok: 'Import',
    body: [fld('From', src), hint, fld('File or folder', h('div', {class: 'with-btn'}, path, btn('Browse', async () => { const p = await browse('Choose a file or folder'); if (p) path.value = p; })))],
    onOK: () => rpc('import', {index: +src.value, path: path.value})})
    .then(r => { if (r) { toast(`Found ${r.found}, added ${r.added} new.`); refresh().catch(fail); } });
}

