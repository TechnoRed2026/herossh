'use strict';

// ───────────── settings ─────────────

const SECTIONS = [['appearance', 'Appearance'], ['terminal', 'Terminal window'], ['monitor', 'Server monitor'], ['connection', 'Connections'], ['proxy', 'Proxy'], ['security', 'Security'], ['help', 'Suggestions and AI'], ['tui', 'Text interface'], ['ai', 'AI assistants'], ['updates', 'Updates']];
const ACCENTS = {blue: '#4a84f0', teal: '#1fa595', green: '#3fa04a', amber: '#c4860f', rose: '#d9527a', violet: '#8a6ee0'};

function changed() {
  applyLook();
  const bar = document.getElementById('savebar');
  if (bar) bar.hidden = !dirty();
  drawPreview();
}
const set = (key, value) => { draft[key] = value; changed(); };

const opt = (label, help, control, wide) => h('div', {class: 'opt' + (wide ? ' wide' : '')},
  h('div', {class: 'lb'}, label, help ? h('span', {}, help) : null), h('div', {class: 'ct'}, control));
const sw = (key, label, help, invert) => opt(label, help, h('input', {type: 'checkbox', class: 'switch', name: key, 'aria-label': label,
  checked: invert ? !draft[key] : draft[key], onchange: e => set(key, invert ? !e.target.checked : e.target.checked)}));
const txt = (key, label, help, ph) => opt(label, help, h('input', {type: 'text', name: key, 'aria-label': label, value: draft[key] ?? '', placeholder: ph || '', spellcheck: false, oninput: e => set(key, e.target.value)}));
const num = (key, label, help, min, max, step = 1) => opt(label, help, h('input', {type: 'number', name: key, 'aria-label': label, value: draft[key], min, max, step,
  oninput: e => set(key, e.target.value === '' ? '' : Number(e.target.value))}));
const seg = (key, label, help, options) => opt(label, help, segmented(options, draft[key], v => set(key, v), label));
const drop = (key, label, help, options) => opt(label, help, select(options, draft[key], {name: key, 'aria-label': label, onchange: e => set(key, e.target.value)}));

function themePicker(key) {
  const box = h('div', {class: 'themes', role: 'group', 'aria-label': 'Color theme'});
  box.append(...S.themes.map(t => {
    const b = h('button', {type: 'button', class: 'theme', 'aria-pressed': String(draft[key] === t.Name), 'data-theme': t.Name, onclick: () => {
      for (const x of box.children) x.setAttribute('aria-pressed', String(x === b));
      set(key, t.Name);
    }}, h('span', {class: 'nm'}, t.Name), ...[t.A1, t.A2, t.A3, t.Green, t.Yellow, t.Red].map(c => h('i', {style: 'background:' + c})));
    b.style.background = t.BG; b.style.color = t.FG;
    return b;
  }));
  return box;
}

// drawPreview shows the terminal window as the current choices would make it look.
function drawPreview() {
  const el = document.getElementById('preview');
  if (!el) return;
  const t = S.themes.find(t => t.Name === draft.session_theme) || S.themes[0];
  const span = (text, color) => h('span', {style: 'color:' + color}, text);
  const prompt = () => [span('deploy@web-1', t.Green), ':', span('~/app', t.A2), '$ '];
  const cur = h('span', {class: 'cur ' + draft.cursor});
  cur.style.background = t.Cursor;
  const pre = h('pre', {}, ...prompt(), 'ls\n', span('config', t.A2), '  ', span('logs', t.A2), '  ', span('start.sh', t.Green), '  README.md\n',
    ...prompt(), 'systemctl is-active web\n', span('active', t.Green), '\n', ...prompt(), cur);
  pre.style.background = t.BG;
  pre.style.color = t.FG;
  pre.style.fontSize = Math.max(8, Math.min(28, Number(draft.font_size) || 15)) + 'px';
  pre.style.lineHeight = String(1.35 * (Number(draft.line_height) || 1));
  pre.style.padding = (Math.max(0, Math.min(40, Number(draft.win_padding) || 0)) + 8) + 'px';
  const font = String(draft.font_family || '').replace(/["';{}]/g, '');
  if (font) pre.style.fontFamily = `'${font}', monospace`;
  el.replaceChildren(pre);
}

const browseButton = key => btn('Browse', async ev => {
  const input = ev.currentTarget.previousSibling;
  const p = await browse('Choose a private key');
  if (p) { input.value = p; set(key, p); }
});

const PAGES = {
  updates: () => updatesPage(),
  monitor: () => monitorPage(),
  appearance: () => [
    h('h2', {}, 'This window'),
    seg('app_mode', 'Mode', 'Light, dark, or whatever your computer uses.', [['system', 'System'], ['dark', 'Dark'], ['light', 'Light']]),
    opt('Accent color', 'Used for main buttons, selection and folders.', h('div', {class: 'swatches', role: 'group', 'aria-label': 'Accent color'},
      Object.entries(ACCENTS).map(([name, color]) => h('button', {type: 'button', class: 'swatch', title: name, 'aria-label': name, style: 'background:' + color,
        'aria-pressed': String(draft.app_accent === name), onclick: ev => {
          for (const b of ev.currentTarget.parentNode.children) b.setAttribute('aria-pressed', String(b === ev.currentTarget));
          set('app_accent', name);
        }})))),
  ],
  terminal: () => [
    h('h2', {}, 'Preview'), h('div', {class: 'preview', id: 'preview'}),
    opt('Color theme', 'For the SSH windows.', themePicker('session_theme'), true),
    h('h2', {}, 'Text'),
    txt('font_family', 'Font', 'Any font installed on this computer.', 'JetBrainsMono Nerd Font'),
    num('font_size', 'Font size', '', 6, 72),
    num('line_height', 'Line height', 'From 1 to 2.', 1, 2, 0.05),
    seg('cursor', 'Cursor', '', [['block', 'Block'], ['bar', 'Bar'], ['underline', 'Underline']]),
    sw('cursor_blink', 'Blinking cursor'),
    h('h2', {}, 'Copy and paste'),
    sw('ctrl_cv', 'Ctrl+C copies and Ctrl+V pastes', 'Ctrl+C still stops a program when no text is selected.'),
    sw('right_click_paste', 'Right click copies or pastes', 'Copies the selected text, or pastes when nothing is selected. Off shows a menu.'),
    sw('copy_on_select', 'Copy when you select text'),
    sw('server_copy', 'Let programs on the server copy', 'Codex, tmux, vim and others can then put text on your clipboard.'),
    h('p', {class: 'note'}, 'Some programs, such as Codex or tmux, take the mouse for themselves. Hold Shift and drag to select there; the text is copied when you let go.'),
    h('h2', {}, 'Window'),
    drop('win_layout', 'Layout', 'Which bars the window shows.', [['clean', 'Terminal only'], ['statusbar', 'Status bar'], ['header', 'Title header'], ['full', 'Header and status bar'], ['framed', 'Framed']]),
    num('win_padding', 'Padding', 'Space around the text, in pixels.', 0, 40),
    num('scrollback', 'Scrollback', 'Lines you can scroll back to.', 100, 1000000, 100),
    sw('link_ctrl', 'Open links only with Ctrl held'),
    txt('term_type', 'Terminal type', 'Sent to the server as TERM.', 'xterm-256color'),
  ],
  connection: () => [
    h('h2', {}, 'Defaults'),
    txt('default_user', 'User name', 'For sessions that have none.', 'None'),
    num('default_port', 'Port', '', 1, 65535),
    opt('Private key', 'Tried when a session has no key.', h('div', {class: 'with-btn'},
      h('input', {type: 'text', name: 'default_key', 'aria-label': 'Private key', value: draft.default_key, placeholder: 'None', spellcheck: false, oninput: e => set('default_key', e.target.value)}),
      browseButton('default_key'))),
    sw('agent_default', 'Always use the SSH agent'),
    h('h2', {}, 'Timing'),
    num('connect_timeout', 'Connect timeout', 'Seconds, at least 3.', 3, 600),
    num('keepalive', 'Keep alive', 'Seconds between pings. 0 turns it off.', 0, 3600),
    num('idle_timeout', 'Disconnect when idle', 'Minutes. 0 never disconnects.', 0, 100000),
    h('h2', {}, 'Server identity'),
    seg('host_key_policy', 'A server you have not seen', 'A changed key is always refused.', [['ask', 'Ask me'], ['accept-new', 'Accept'], ['strict', 'Refuse']]),
  ],
  proxy: () => {
    const fields = h('div', {});
    const draw = () => {
      const t = draft.gproxy_type;
      if (t === '' || t === 'system') return fields.replaceChildren();
      fields.replaceChildren(
        txt('gproxy_host', 'Host', '', '127.0.0.1'), num('gproxy_port', 'Port', '', 1, 65535), txt('gproxy_user', 'User name', 'Leave empty if the proxy has none.'),
        opt('Password', '', h('input', {type: 'password', name: 'gproxy_password', 'aria-label': 'Password', value: draft.gproxy_password || '', autocomplete: 'new-password',
          placeholder: S.hasProxyPass ? 'Saved. Leave empty to keep it' : '', oninput: e => { if (e.target.value) draft.gproxy_password = e.target.value; else delete draft.gproxy_password; changed(); }})));
    };
    const type = segmented([['', 'Off'], ['socks5', 'SOCKS5'], ['socks4', 'SOCKS4'], ['http', 'HTTP'], ['system', 'System']], draft.gproxy_type, v => { set('gproxy_type', v); draw(); }, 'Proxy type');
    draw();
    return [h('h2', {}, 'Proxy for all sessions'), h('p', {class: 'note'}, 'A session can use its own proxy, or none, instead of this one.'), opt('Type', '', type), fields];
  },
  security: () => [
    h('h2', {}, 'Master password'),
    opt(S.encrypted ? 'The session list is encrypted' : 'The session list is not encrypted',
      S.encrypted ? 'You type the password when HeroSSH starts.' : 'Set a password to encrypt it. A forgotten password cannot be recovered.',
      [btn(S.encrypted ? 'Change password' : 'Set password', () => masterDialog(false), S.encrypted ? '' : 'primary'),
        S.encrypted ? btn('Remove', () => masterDialog(true), 'quiet danger') : null]),
  ],
  help: () => [
    h('h2', {}, 'Command suggestions'),
    sw('app_no_suggest', 'Suggest while you type', 'In terminal tabs. The right arrow takes the top suggestion.', true),
    sw('app_no_history', 'Remember commands I run', 'Kept encrypted on this computer. Lines that look like they hold a password or key are skipped.', true),
    opt('Remembered commands', '', btn('Clear', async () => {
      if (!await confirmBox('Clear remembered commands', 'Suggestions start empty again.', 'Clear', true)) return;
      await rpc('historyClear').then(() => { history_ = []; toast('Cleared.'); }).catch(fail);
    })),
    h('h2', {}, 'AI assistant'),
    opt('What the assistant may do', 'It can type in your open terminal and read, change and delete files there.', modePicker(), true),
    opt('Claude, ChatGPT or your own provider', 'Add an API key and pick a model.', btn('Open setup', () => openAI(true), 'primary', 'chat')),
  ],
  tui: () => [
    h('h2', {}, 'Text interface'), h('p', {class: 'note'}, 'These change the screen you get from the herossh command, not this window.'),
    opt('Color theme', '', themePicker('theme'), true),
    seg('mgr_layout', 'Layout', '', [['full', 'Full'], ['compact', 'Compact'], ['minimal', 'Minimal']]),
    sw('no_icons', 'Icons', 'Needs a Nerd Font.', true),
    sw('no_anim', 'Animations', '', true),
  ],
  ai: () => [
    h('h2', {}, 'AI assistants (MCP)'), h('p', {class: 'note'}, 'Lets an assistant that runs herossh --mcp use your sessions.'),
    sw('mcp_enabled', 'Allow access', 'The assistant can list your sessions.'),
    sw('mcp_allow_exec', 'Allow commands', 'The assistant can run commands on your servers. Leave this off unless you trust it with them.'),
    num('mcp_timeout', 'Command timeout', 'Seconds.', 1, 3600),
  ],
};

function renderSettings(main) {
  if (!draft) draft = {...S.settings};
  const page = h('div', {class: 'spage'}, h('div', {class: 'wrap'}));
  const tabs = SECTIONS.map(([id, label]) => h('button', {type: 'button', class: 'nav', 'data-section': id, onclick: () => { section = id; draw(); }}, h('span', {}, label)));
  const draw = () => {
    for (const t of tabs) t.setAttribute('aria-current', String(t.dataset.section === section));
    page.firstChild.replaceChildren(...PAGES[section]().filter(Boolean));
    page.scrollTop = 0;
    drawPreview();
  };
  const bar = h('div', {class: 'savebar', id: 'savebar', hidden: !dirty()}, h('span', {}, 'You have unsaved changes.'),
    btn('Discard', () => { draft = null; applyLook(); render(); }), btn('Save changes', saveSettings, 'primary'));
  main.append(h('div', {class: 'top'}, h('h1', {}, 'Settings')), h('div', {class: 'settings'}, h('nav', {class: 'snav'}, tabs), page), bar);
  draw();
}

async function saveSettings() {
  if (!dirty()) return;
  try {
    const args = {};
    for (const [k, v] of Object.entries(draft)) {
      if (v === S.settings[k]) continue;
      if (v === '' && typeof S.settings[k] === 'number') throw new Error('A number field is empty.');
      args[k] = v;
    }
    await rpc('saveSettings', args);
    draft = null;
    await refresh();
    toast('Settings saved.');
  } catch (e) { fail(e); }
}

function masterDialog(removing) {
  const pw = name => h('input', {type: 'password', name, autocomplete: 'new-password'});
  const cur = S.encrypted ? pw('current') : null, next = removing ? null : pw('next'), again = removing ? null : pw('again');
  dialog({title: removing ? 'Remove encryption' : 'Master password', ok: removing ? 'Remove' : 'Save password', danger: removing,
    body: [cur && fld('Current password', cur), next && fld('New password', next), again && fld('Type it again', again)],
    onOK: async () => {
      if (!removing && !next.value) throw new Error('Type a password.');
      if (!removing && next.value !== again.value) throw new Error('The two passwords are not the same.');
      await rpc('setMaster', {current: cur ? cur.value : '', next: removing ? '' : next.value});
      return true;
    }}).then(async ok => {
      if (!ok) return;
      toast(removing ? 'Encryption removed.' : 'Password saved.');
      S = await rpc('state');
      render();
    }).catch(fail);
}

