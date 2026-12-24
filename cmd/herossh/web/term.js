'use strict';

// Terminal tabs and command suggestions.

// Common commands offered next to the ones you have run yourself.
const CATALOG = [
  ['ls -lah', 'List files with sizes'], ['cd ..', 'Go up one folder'], ['pwd', 'Show the current folder'],
  ['du -sh * | sort -h', 'Size of each item here'], ['df -h', 'Free disk space'], ['free -h', 'Free memory'],
  ['uptime', 'Load and uptime'], ['top', 'Running processes'], ['htop', 'Running processes, friendlier'],
  ['ps aux --sort=-%mem | head', 'Processes using most memory'], ['ps aux --sort=-%cpu | head', 'Processes using most CPU'],
  ['find . -type f -size +100M', 'Files over 100 MB'], ['find . -name ', 'Find files by name'],
  ['grep -rn "" .', 'Search inside files'], ['tail -f /var/log/syslog', 'Follow the system log'],
  ['tail -n 100 ', 'Last 100 lines of a file'], ['less ', 'Read a file page by page'], ['nano ', 'Edit a file'],
  ['journalctl -xe', 'Recent system errors'], ['journalctl -u  -f', 'Follow one service\'s log'],
  ['systemctl status ', 'State of a service'], ['systemctl restart ', 'Restart a service'],
  ['systemctl --failed', 'Services that failed'], ['sudo apt update && sudo apt upgrade', 'Update Debian or Ubuntu'],
  ['sudo apt install ', 'Install a package'], ['sudo dnf upgrade', 'Update Fedora or RHEL'],
  ['ss -tulpn', 'Open ports and who holds them'], ['ip a', 'Network addresses'], ['ip route', 'Routing table'],
  ['ping -c 4 ', 'Test if a host answers'], ['curl -I ', 'Show a page\'s response headers'], ['curl ifconfig.me', 'Show the public IP'],
  ['dig +short ', 'Look up a DNS name'], ['wget ', 'Download a file'], ['scp ', 'Copy over SSH'], ['rsync -avh --progress ', 'Copy and keep attributes'],
  ['tar -czvf archive.tar.gz ', 'Pack a folder'], ['tar -xzvf ', 'Unpack a .tar.gz'], ['unzip ', 'Unpack a .zip'],
  ['chmod +x ', 'Make a file runnable'], ['chown -R user:user ', 'Change the owner'], ['ln -s ', 'Make a link'],
  ['mkdir -p ', 'Make folders'], ['cp -r ', 'Copy a folder'], ['mv ', 'Move or rename'],
  ['docker ps', 'Running containers'], ['docker ps -a', 'All containers'], ['docker logs -f ', 'Follow a container\'s log'],
  ['docker exec -it  sh', 'Shell inside a container'], ['docker compose up -d', 'Start the compose project'],
  ['docker compose logs -f', 'Follow compose logs'], ['docker system df', 'Space used by Docker'],
  ['git status', 'What changed'], ['git pull', 'Get new commits'], ['git log --oneline -20', 'Last 20 commits'], ['git diff', 'Show changes'],
  ['nginx -t', 'Check the nginx config'], ['crontab -l', 'List scheduled jobs'], ['crontab -e', 'Edit scheduled jobs'],
  ['who', 'Who is logged in'], ['last -n 20', 'Recent logins'], ['history | tail -30', 'Recent shell history'],
  ['uname -a', 'Kernel version'], ['cat /etc/os-release', 'Which Linux this is'], ['lsblk', 'Disks and partitions'],
  ['ufw status verbose', 'Firewall rules'], ['screen -ls', 'List screen sessions'], ['tmux new -s main', 'Start a tmux session'], ['tmux attach', 'Return to tmux'],
];

const mixColor = (a, b, t) => '#' + [1, 3, 5].map(i => Math.round(parseInt(a.slice(i, i + 2), 16) * (1 - t) + parseInt(b.slice(i, i + 2), 16) * t).toString(16).padStart(2, '0')).join('');

function termTheme() {
  const t = S.themes.find(t => t.Name === S.settings.session_theme) || S.themes[0];
  const out = {background: t.BG, foreground: t.FG, cursor: t.Cursor, selectionBackground: t.Selection};
  const base = {black: mixColor(t.BG, t.FG, .2), red: t.Red, green: t.Green, yellow: t.Yellow, blue: t.A2, magenta: t.A1, cyan: t.A3, white: mixColor(t.FG, t.BG, .15)};
  for (const [k, c] of Object.entries(base)) {
    out[k] = c;
    out['bright' + k[0].toUpperCase() + k.slice(1)] = k === 'black' ? mixColor(t.BG, t.FG, .45) : mixColor(c, '#ffffff', .25);
  }
  return out;
}
const termFont = () => [...String(S.settings.font_family || '').split(',').map(f => f.replace(/["';{}]/g, '').trim()).filter(Boolean).map(f => `'${f}'`),
  "'JetBrainsMono Nerd Font'", "'Cascadia Mono'", 'Consolas', "'DejaVu Sans Mono'", 'monospace'].join(',');

function applyTermLook() {
  for (const t of tabs) {
    const c = S.settings;
    Object.assign(t.term.options, {theme: termTheme(), fontFamily: termFont(), fontSize: c.font_size, lineHeight: c.line_height,
      cursorStyle: c.cursor, cursorBlink: c.cursor_blink, scrollback: c.scrollback});
    t.el.style.setProperty('--termbg', t.term.options.theme.background);
    drawMonitor(t);
    fitTab(t);
  }
  monitorTick();
}

const post = (path, body) => fetch(path, {method: 'POST', headers: {'X-Herossh-Token': token}, body});

async function openTerminal(s) {
  if (view === 'settings' && !await show('home')) return;
  const same = tabs.filter(t => t.sid === s.id).length;
  const t = makeTab(s, same ? `${s.name} (${same + 1})` : s.name);
  tabs.push(t);
  document.getElementById('terms').append(t.el);
  showTab(t);
  t.term.open(t.screen);
  try {
    const gl = new WebglAddon.WebglAddon();
    gl.onContextLoss(() => gl.dispose());
    t.term.loadAddon(gl);
  } catch { /* the plain renderer does the job too */ }
  fitTab(t);
  connectTab(t);
}

function makeTab(s, title) {
  const c = S.settings;
  const term = new Terminal({fontFamily: termFont(), fontSize: c.font_size, lineHeight: c.line_height, cursorStyle: c.cursor,
    cursorBlink: c.cursor_blink, scrollback: c.scrollback, theme: termTheme(), allowProposedApi: true, rightClickSelectsWord: false});
  const fit = new FitAddon.FitAddon(), find = new SearchAddon.SearchAddon();
  term.loadAddon(fit);
  term.loadAddon(find);
  try { term.loadAddon(new Unicode11Addon.Unicode11Addon()); term.unicode.activeVersion = '11'; } catch { /* old widths */ }
  term.loadAddon(new WebLinksAddon.WebLinksAddon((ev, url) => {
    if (ev.ctrlKey || !S.settings.link_ctrl) rpc('openURL', {url}).catch(fail);
  }));

  const t = {sid: s.id, title, term, fit, find, id: '', gen: 0, line: '', known: true, sugg: [], pick: 0, muted: false, out: [], sending: false};
  const state = h('span', {class: 'tstate'}, 'Connecting');
  const dot = h('i', {class: 'dot'}), shell = h('span', {class: 'tshell'});
  const power = btn('Disconnect', async () => {
    if (!t.id) return connectTab(t);
    if (await confirmBox('Disconnect', `The session on ${t.title} will end. The tab stays open.`, 'Disconnect', true)) rpc('termClose', {term: t.id}).catch(fail);
  }, 'quiet', 'unplug');
  const session = () => S.sessions.find(x => x.id === t.sid);
  const findBox = h('input', {type: 'text', placeholder: 'Find in terminal', 'aria-label': 'Find in terminal', spellcheck: false,
    onkeydown: ev => {
      if (ev.key === 'Enter') ev.shiftKey ? find.findPrevious(findBox.value) : find.findNext(findBox.value);
      if (ev.key === 'Escape') closeFind();
      ev.stopPropagation();
    }});
  const closeFind = () => { findBar.hidden = true; find.clearDecorations(); term.focus(); };
  const findBar = h('div', {class: 'findbar', hidden: true}, findBox,
    iconBtn('up', 'Previous match', () => find.findPrevious(findBox.value)), iconBtn('close', 'Close search', closeFind));
  const pop = h('div', {class: 'sugg', hidden: true, role: 'listbox', 'aria-label': 'Command suggestions'});
  const screen = h('div', {class: 'screen'});
  const openFind = () => { findBar.hidden = false; findBox.focus(); findBox.select(); };
  const monitor = makeMonitor(t);
  t.el = h('div', {class: 'term', hidden: true},
    h('header', {class: 'thead'},
      dot,
      h('div', {class: 'ttl'}, h('h2', {}, title), h('div', {}, state, shell)),
      h('div', {class: 'tacts'},
        btn('Commands', () => commandPicker(t), 'quiet', 'list', {title: 'Your commands and common ones (Ctrl+Shift+Space)'}),
        btn('Find', openFind, 'quiet', 'search', {title: 'Find in terminal (Ctrl+Shift+F)'}),
        btn('Files', () => { const x = session(); if (x) openFiles(x); }, 'quiet', 'folder', {title: 'Browse files on this server'}),
        btn('New tab', () => { const x = session(); if (x) openTerminal(x); }, 'quiet', 'plus', {title: 'Another terminal on this server'}),
        power)),
    h('div', {class: 'screenwrap'}, screen, findBar, pop),
    monitor);
  t.el.style.setProperty('--termbg', term.options.theme.background);
  Object.assign(t, {screen, pop, state, dot, shell, power});
  // the shell's own title, often the current folder; it comes from the server, so it is only ever text
  term.onTitleChange(x => { shell.textContent = x.slice(0, 160); shell.title = shell.textContent; });

  term.onData(d => onTyped(t, d));
  term.onBinary(d => sendKeys(t, Uint8Array.from(d, ch => ch.charCodeAt(0) & 255)));
  term.onWriteParsed(() => { t.lastOut = Date.now(); suggestSoon(t); });
  term.onResize(({cols, rows}) => { if (t.id) rpc('termResize', {term: t.id, cols, rows}).catch(() => {}); });
  term.onScroll(() => hideSuggest(t));
  term.attachCustomKeyEventHandler(ev => {
    if (ev.type !== 'keydown') return true;
    const ctrlShift = ev.ctrlKey && ev.shiftKey;
    // keys by their place on the keyboard, so that they work in every language layout
    const ctrl = ev.ctrlKey && !ev.altKey && !ev.metaKey;
    const easy = S.settings.ctrl_cv && !ev.shiftKey;
    if (ctrl && ((ev.code === 'KeyC' && (ev.shiftKey || (easy && term.hasSelection()))) || (ev.code === 'Insert' && !ev.shiftKey))) {
      copySelection(t); ev.preventDefault(); return false;
    }
    // left alone, the browser pastes by itself
    if (ctrl && ev.code === 'KeyV' && (ev.shiftKey || easy)) return false;
    if (ev.shiftKey && !ev.ctrlKey && !ev.altKey && ev.code === 'Insert') return false;
    if (ctrlShift && ev.code === 'KeyF') { openFind(); ev.preventDefault(); return false; }
    if (ctrlShift && ev.code === 'Space') { commandPicker(t); ev.preventDefault(); return false; }
    if (!pop.hidden && !ev.ctrlKey && !ev.altKey && !ev.shiftKey) {
      if (ev.key === 'ArrowRight') { acceptSuggestion(t, t.pick); ev.preventDefault(); return false; }
      if (ev.key === 'Escape') { t.muted = true; hideSuggest(t); ev.preventDefault(); return false; }
    }
    return true;
  });
  wireMouse(t);
  new ResizeObserver(() => fitTab(t)).observe(t.screen);
  return t;
}

function fitTab(t) {
  if (t.el.hidden || view !== 'term' || !t.screen.clientWidth) return;
  try { t.fit.fit(); } catch { /* not open yet */ }
}

function wireMouse(t) {
  const {term, screen} = t;
  // a full-screen program such as Codex or tmux can ask for the mouse; Shift takes it back
  const taken = () => term.modes.mouseTrackingMode !== 'none';
  screen.addEventListener('mousedown', ev => {
    // the right button is ours (copy, paste or the menu): a program that has the mouse must not
    // act on it as well, and seeing it would drop the selection
    if (ev.button === 2) return ev.stopPropagation();
    if (ev.button !== 0) return;
    const forced = taken() && ev.shiftKey, hint = taken() && !ev.shiftKey && !t.hinted;
    const x = ev.clientX, y = ev.clientY;
    const move = e => {
      if (!hint || t.hinted || Math.hypot(e.clientX - x, e.clientY - y) < 24) return;
      t.hinted = true;
      toast('This program is using the mouse. Hold Shift and drag to select and copy.');
    };
    // on the window: a drag often ends outside the terminal
    window.addEventListener('mousemove', move, true);
    window.addEventListener('mouseup', () => {
      window.removeEventListener('mousemove', move, true);
      // taken at once: such a program drops the selection as soon as the mouse moves again
      setTimeout(() => { if ((forced || S.settings.copy_on_select) && term.hasSelection()) copyText(term.getSelection()); });
    }, {capture: true, once: true});
  }, true);
  screen.addEventListener('contextmenu', ev => {
    ev.preventDefault();
    if (S.settings.right_click_paste) return term.hasSelection() ? copySelection(t) : pasteInto(t);
    menu(ev, [{label: 'Copy', icon: 'copy', disabled: !term.hasSelection(), run: () => copySelection(t)},
      {label: 'Paste', icon: 'import', run: () => pasteInto(t)},
      {label: 'Select all', icon: 'list', run: () => term.selectAll()}]);
  });
  // OSC 52: how programs on the server copy. They may never read the clipboard.
  term.parser.registerOscHandler(52, d => {
    const b64 = d.slice(d.indexOf(';') + 1);
    if (d.indexOf(';') < 0 || !b64 || b64 === '?' || b64.length > 2 << 20) return true;
    if (!S.settings.server_copy || t !== activeTab || view !== 'term') return true;
    try {
      copyText(new TextDecoder().decode(Uint8Array.from(atob(b64), c => c.charCodeAt(0))), `${t.title} copied text to your clipboard.`);
    } catch { /* not base64 */ }
    return true;
  });
}

// copyText puts text on the clipboard. On Windows the app does it itself, because the window's
// own way can ask for permission or fail.
async function copyText(text, said = 'Copied.') {
  if (!text) return;
  try {
    const r = await rpc('clipboardSet', {text});
    if (!r.ok) await navigator.clipboard.writeText(text);
    toast(said);
  } catch { toast('Could not copy.', true); }
}

// copySelection copies and lets the selection go, so that the next Ctrl+C stops the program.
function copySelection(t) {
  copyText(t.term.getSelection());
  t.term.clearSelection();
  t.term.focus();
}

async function pasteInto(t) {
  try {
    const r = await rpc('clipboard');
    const text = r.ok ? r.text : await navigator.clipboard.readText();
    if (text) t.term.paste(text);
    t.term.focus();
  } catch { toast('Could not read the clipboard. Use Ctrl+Shift+V.', true); }
}

async function showTab(t) {
  if (view === 'settings' && !await show('home')) return;
  activeTab = t;
  view = 'term';
  for (const x of tabs) x.el.hidden = x !== t;
  drawView(); drawTabs(); drawSide();
  drawMonitor(t);
  monitorTick();
  requestAnimationFrame(() => { fitTab(t); t.term.focus(); });
}

async function closeTab(t) {
  if (t.id && !await confirmBox('Close terminal', `The session on ${t.title} will end.`, 'Close', true)) return;
  const i = tabs.indexOf(t);
  if (i < 0) return;
  dropTab(t);
  if (activeTab === t) {
    const next = tabs[Math.min(i, tabs.length - 1)];
    activeTab = next || null;
    if (view === 'term') {
      if (next) return showTab(next);
      view = 'home';
      drawView();
    }
  }
  drawTabs(); drawSide();
}

function dropTab(t) {
  const i = tabs.indexOf(t);
  if (i >= 0) tabs.splice(i, 1);
  t.gen++;
  if (t.id) rpc('termClose', {term: t.id}).catch(() => {});
  t.id = '';
  t.term.dispose();
  t.el.remove();
}
function dropTabs() {
  for (const t of [...tabs]) dropTab(t);
  activeTab = null;
  if (view === 'term') view = 'home';
}

function setState(t, text) {
  t.state.textContent = text;
  t.dot.classList.toggle('on', !!t.id);
  t.power.replaceChildren(icon('unplug'), t.id ? 'Disconnect' : 'Reconnect');
  t.power.title = t.id ? 'End this session' : 'Connect again';
  t.power.disabled = text === 'Connecting';
  if (!t.id) t.shell.textContent = '';
  drawTabs(); drawSide();
}

async function connectTab(t) {
  const s = S.sessions.find(x => x.id === t.sid);
  if (!s) return;
  const gen = ++t.gen, stale = () => gen !== t.gen;
  setState(t, 'Connecting');
  t.term.write(`\x1b[2mConnecting to ${s.host.replace(/[\x00-\x1f\x7f]/g, '')}...\x1b[0m\r\n`);
  const ended = why => {
    if (stale()) return;
    t.id = ''; t.line = ''; t.out.length = 0; hideSuggest(t);
    t.term.write(`\x1b[0m\x1b[?1049l\x1b[?1000l\x1b[?1006l\x1b[?2004l\x1b[?25h\r\n\x1b[2m${why} Press Enter to connect again.\x1b[0m\r\n`);
    setState(t, 'Not connected');
    monitorReset(t);
  };
  let r;
  try {
    r = await handshake(s, (user, pass) => rpc('termOpen', {id: s.id, user, pass, cols: t.term.cols, rows: t.term.rows}), stale);
  } catch (e) { return ended(e.message.replace(/[\x00-\x1f\x7f]/g, ' ') + '.'); }
  if (stale()) { if (r?.term) rpc('termClose', {term: r.term}).catch(() => {}); return; }
  if (!r) return ended('Cancelled.');
  t.id = r.term; t.line = ''; t.known = true; t.muted = false;
  setState(t, `${s.user || S.settings.default_user || ''}${s.user || S.settings.default_user ? '@' : ''}${address(s)}`);
  if (!t.el.hidden && view === 'term') t.term.focus();
  t.term.write('\x1b[2J\x1b[H');
  monitorReset(t);
  try {
    const res = await post('/term/stream?id=' + t.id);
    if (!res.ok) throw new Error('the terminal is gone');
    const reader = res.body.getReader();
    for (;;) {
      const {done, value} = await reader.read();
      if (done || stale()) break;
      // waiting for the screen to take it slows the server down during floods
      await new Promise(ok => t.term.write(value, ok));
    }
  } catch { /* reported below */ }
  ended('Disconnected.');
}

async function sendKeys(t, data) {
  if (!t.id) return;
  t.out.push(typeof data === 'string' ? new TextEncoder().encode(data) : data);
  if (t.sending) return;
  t.sending = true;
  while (t.out.length && t.id) {
    const all = new Uint8Array(await new Blob(t.out.splice(0)).arrayBuffer());
    try { // in pieces: one request takes 1 MB, and a paste can be longer
      for (let i = 0; i < all.length && t.id; i += 512 << 10) await post('/term/input?id=' + t.id, all.subarray(i, i + (512 << 10)));
    } catch { break; }
  }
  t.sending = false;
}

// ───────────── suggestions ─────────────

// onTyped passes keys to the server and follows what is on the current command line. Keys that
// move around or complete (arrows, Tab) make the line unknown until the next Enter.
function onTyped(t, d) {
  if (!t.id) { if (d === '\r' && t.state.textContent === 'Not connected') connectTab(t); return; }
  if (/^\x1b(\[[\d;?>]*[Rcn]|\[[IO]$|\]|P)/.test(d)) return sendKeys(t, d); // answers from the terminal itself
  if (d === '\r') {
    if (t.known && t.line && atPrompt(t)) remember(t.line);
    t.line = ''; t.known = true; t.muted = false;
  } else if (d === '\x7f') {
    t.line = t.line.slice(0, -1);
  } else if (d === '\x03' || d === '\x15') {
    t.line = ''; t.known = true; t.muted = false;
  } else if (/^[^\x00-\x1f\x7f]+$/.test(d)) {
    t.line += d;
  } else {
    t.known = false; t.line = '';
  }
  hideSuggest(t);
  sendKeys(t, d);
}

// atPrompt: the typed text is visible right after a shell prompt. Passwords are never echoed,
// so they never pass this test and are neither remembered nor matched.
function atPrompt(t) {
  const buf = t.term.buffer.active;
  if (buf.type === 'alternate') return false; // full-screen programs
  let y = buf.baseY + buf.cursorY;
  let text = buf.getLine(y)?.translateToString(false, 0, buf.cursorX) || '';
  while (y > 0 && buf.getLine(y)?.isWrapped) text = (buf.getLine(--y)?.translateToString(false) || '') + text;
  return text.endsWith(t.line) && /[$#%>❯»]\s*$/.test(text.slice(0, -t.line.length));
}

function remember(cmd) {
  if (S.settings.app_no_history || cmd.startsWith(' ') || cmd.trim().length < 2) return;
  rpc('historyAdd', {cmd}).then(loadCommands).catch(() => {});
}
async function loadCommands() { history_ = await rpc('history').catch(() => []); }

function matches(line, limit) {
  const out = [], seen = new Set([line]);
  const add = (cmd, note) => { if (out.length < limit && cmd.startsWith(line) && !seen.has(cmd)) { seen.add(cmd); out.push({cmd, note}); } };
  if (!S.settings.app_no_history) for (const c of history_) add(c, 'You ran this');
  for (const [c, note] of CATALOG) add(c, note);
  return out;
}

const suggestSoon = t => { if (!t.pending) t.pending = requestAnimationFrame(() => { t.pending = 0; suggest(t); }); };
function hideSuggest(t) { t.pop.hidden = true; }

function suggest(t) {
  if (!t.id || S.settings.app_no_suggest || t.muted || !t.known || t.line.trim().length < 2 || !atPrompt(t)) return hideSuggest(t);
  t.sugg = matches(t.line, 5);
  t.pick = 0;
  if (!t.sugg.length) return hideSuggest(t);
  t.pop.replaceChildren(...t.sugg.map((s, i) => h('button', {type: 'button', role: 'option', class: i === 0 ? 'first' : '', tabIndex: -1,
    onmousedown: ev => { ev.preventDefault(); acceptSuggestion(t, i); }}, h('code', {}, h('b', {}, t.line), s.cmd.slice(t.line.length)), h('small', {}, s.note))),
    h('div', {class: 'hint'}, 'Right arrow to take the first one, Esc to hide'));
  t.pop.hidden = false;
  const cells = t.screen.querySelector('.xterm-screen'), wrap = t.pop.parentNode.getBoundingClientRect(), r = cells.getBoundingClientRect();
  const cw = r.width / t.term.cols, ch = r.height / t.term.rows, buf = t.term.buffer.active;
  const x = r.left - wrap.left + Math.max(0, buf.cursorX - t.line.length) * cw;
  let y = r.top - wrap.top + (buf.cursorY + 1) * ch + 4;
  if (y + t.pop.offsetHeight > wrap.height) y = r.top - wrap.top + buf.cursorY * ch - t.pop.offsetHeight - 4;
  t.pop.style.left = Math.max(8, Math.min(x, wrap.width - t.pop.offsetWidth - 8)) + 'px';
  t.pop.style.top = Math.max(4, y) + 'px';
}

function acceptSuggestion(t, i) {
  const s = t.sugg[i];
  if (!s) return;
  const rest = s.cmd.slice(t.line.length);
  t.line = s.cmd;
  hideSuggest(t);
  sendKeys(t, rest); // never Enter: you decide when it runs
  t.term.focus();
}

// insertCommand types a command at the prompt without running it. Control characters are
// removed, so nothing inside it can press Enter.
function insertCommand(cmd) {
  const t = activeTab || tabs[0];
  if (!t || !t.id) return toast('Open a terminal first.');
  const clean = cmd.replace(/[\x00-\x1f\x7f-\x9f\u200b-\u200f\u2028-\u202e\u2066-\u2069]/g, '').trimEnd();
  if (!clean) return;
  showTab(t);
  t.line += clean;
  sendKeys(t, clean);
}

function commandPicker(t) {
  hideSuggest(t);
  const list = h('div', {class: 'picker'});
  const box = h('input', {type: 'text', 'data-focus': '', placeholder: 'Search, or describe what you want to do', 'aria-label': 'Search commands', spellcheck: false});
  const close = () => list.closest('.veil').close();
  const draw = () => {
    const q = box.value.trim().toLowerCase();
    const seen = new Set();
    const all = [...(S.settings.app_no_history ? [] : history_.map(c => [c, 'You ran this'])), ...CATALOG]
      .filter(([c, n]) => !seen.has(c) && seen.add(c) && (!q || c.toLowerCase().includes(q) || (n !== 'You ran this' && n.toLowerCase().includes(q))));
    const rows = all.slice(0, 80).map(([c, n]) => h('button', {type: 'button', class: 'cmdrow', onclick: () => { close(); insertCommand(c); }}, h('code', {}, c), h('small', {}, n)));
    if (q) rows.push(h('button', {type: 'button', class: 'cmdrow ask', onclick: () => { const text = box.value; close(); askAI('Give me the command to: ' + text); }},
      h('code', {}, icon('chat'), ' Ask AI for this'), h('small', {}, box.value)));
    list.replaceChildren(...rows);
  };
  box.addEventListener('input', draw);
  draw();
  dialog({title: 'Commands', body: [h('div', {class: 'fld'}, box), list, h('p', {class: 'note'}, 'A command is typed at the prompt. It runs when you press Enter.')],
    ok: 'Insert first match', onOK: () => { const first = list.querySelector('.cmdrow'); setTimeout(() => first?.click()); return true; }});
}
