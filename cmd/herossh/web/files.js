'use strict';

// ───────────── files ─────────────

// on this computer these open like folders
const ARCHIVE = /\.(zip|jar|tar|tar\.(gz|bz2|xz|zst)|tgz|tbz2?|txz|tzst|rar|7z|cab)$/i;
const canOpen = (p, e) => e.dir || (p.conn === 'local' && ARCHIVE.test(e.name));

function joinPath(conn, dir, name) {
  if (dir === '@drives') return name;
  const sep = conn === 'local' && /^[A-Za-z]:|^\\\\/.test(dir) ? '\\' : '/';
  return dir.endsWith(sep) ? dir + name : dir + sep + name;
}

async function openFiles(s) {
  if (!await show('files')) return;
  let p = panes[1];
  if (p.id === s.id && p.conn) return;
  if (p.conn) rpc('disconnect', {conn: p.conn}).catch(() => {});
  p = panes[1] = {...newPane('', s.name), id: s.id};
  const stale = () => panes[1] !== p;
  try {
    const r = await handshake(s, (user, pass) => {
      p.busy = 'Connecting to ' + s.host; drawPane(1);
      return rpc('connect', {id: s.id, user, pass});
    }, stale);
    if (r && stale()) { if (r.conn) rpc('disconnect', {conn: r.conn}); return; }
    if (r) {
      Object.assign(p, {conn: r.conn, busy: ''});
      focused = 1;
      await go(1, r.path);
      return;
    }
  } catch (e) { fail(e); }
  if (!stale()) { panes[1] = newPane('', ''); drawPane(1); }
}

async function go(i, path) {
  const p = panes[i];
  const conn = p.conn;
  if (!conn) return;
  const seq = p.seq = (p.seq || 0) + 1;
  try {
    const r = await rpc('list', {conn, path});
    if (seq !== p.seq || p !== panes[i]) return;
    const keep = r.path === p.path ? p.sel : new Set();
    Object.assign(p, {path: r.path, parent: r.parent, readonly: !!r.readonly, entries: r.entries, sel: new Set(r.entries.filter(e => keep.has(e.name)).map(e => e.name)), busy: ''});
  } catch (e) { fail(e); }
  drawPane(i);
}

function sorted(p) {
  const d = p.asc ? 1 : -1;
  const key = {name: e => e.name.toLowerCase(), size: e => e.size, mtime: e => e.mtime}[p.sort];
  return [...p.entries].sort((a, b) => (b.dir - a.dir) || (key(a) > key(b) ? d : key(a) < key(b) ? -d : 0));
}
const chosen = p => p.entries.filter(e => p.sel.has(e.name));

function renderFiles(main) {
  const pick = select([['', 'Choose a server'], ...S.sessions.map(s => [s.id, `${s.name}  (${kind(s)} ${s.host})`])], panes[1].id || '', {id: 'pick', 'aria-label': 'Server'});
  pick.style.maxWidth = '320px';
  pick.addEventListener('change', () => { const s = S.sessions.find(s => s.id === pick.value); if (s) openFiles(s); });
  main.append(h('div', {class: 'top'}, h('h1', {}, 'Files'), pick, btn('Disconnect', disconnect, '', 'unplug', {id: 'disc'}), h('div', {class: 'sp'})),
    h('div', {class: 'panes'}, h('div', {class: 'pane', id: 'pane0'}),
      h('div', {class: 'gutter'},
        btn('', () => copy(0), 'icon', 'right', {id: 'up', title: 'Upload the selection', 'aria-label': 'Upload'}),
        btn('', () => copy(1), 'icon', 'left', {id: 'down', title: 'Download the selection', 'aria-label': 'Download'})),
      h('div', {class: 'pane', id: 'pane1'})),
    h('div', {class: 'tray', id: 'tray', hidden: true}));
  for (const i of [0, 1]) wirePane(i);
  if (!panes[0].path) go(0, ''); else drawPane(0);
  drawPane(1); drawJobs(); poll();
}

function disconnect() {
  const p = panes[1];
  if (p.conn) rpc('disconnect', {conn: p.conn}).catch(fail);
  panes[1] = newPane('', '');
  render();
}

function focusPane(i) {
  focused = i;
  for (const k of [0, 1]) document.getElementById('pane' + k)?.classList.toggle('focus', k === i);
}

function wirePane(i) {
  const el = document.getElementById('pane' + i);
  el.addEventListener('mousedown', () => focusPane(i));
  el.addEventListener('dragover', ev => {
    const t = ev.dataTransfer.types;
    if ((t.includes('Files') && i === 1) || t.includes('text/from' + (1 - i))) { ev.preventDefault(); el.classList.add('drop'); }
  });
  el.addEventListener('dragleave', ev => { if (!el.contains(ev.relatedTarget)) el.classList.remove('drop'); });
  el.addEventListener('drop', ev => {
    ev.preventDefault(); el.classList.remove('drop');
    if (ev.dataTransfer.types.includes('text/from' + (1 - i))) copy(1 - i);
    else if (i === 1) upload([...ev.dataTransfer.items].map(it => {
      const file = it.getAsFile(), entry = it.webkitGetAsEntry?.();
      // read smaller files at once: an archive program removes its temporary copy soon
      const data = file && !entry?.isDirectory && file.size <= 32 << 20 ? file.arrayBuffer().catch(() => null) : undefined;
      return {file, entry, data};
    }));
  });
}

function crumbs(i) {
  const p = panes[i], box = h('nav', {class: 'crumbs', 'aria-label': 'Folder'});
  const edit = () => {
    const input = h('input', {type: 'text', value: p.path === '@drives' ? '' : p.path, spellcheck: false, 'aria-label': 'Path',
      onkeydown: ev => { if (ev.key === 'Enter') go(i, input.value); else if (ev.key === 'Escape') drawPane(i); ev.stopPropagation(); },
      onblur: () => setTimeout(() => input.isConnected && drawPane(i), 100)});
    box.replaceChildren(input); input.focus(); input.select();
  };
  const part = (label, path) => h('button', {type: 'button', title: path === '@drives' ? 'This PC' : path, onclick: () => go(i, path)}, label);
  const win = p.conn === 'local' && /^[A-Za-z]:/.test(p.path);
  const parts = [];
  if (p.path === '@drives') parts.push(part('This PC', '@drives'));
  else if (p.path.startsWith('\\\\')) parts.push(part(p.path, p.path));
  else {
    const names = p.path.split(win ? /[\\/]/ : '/').filter(Boolean);
    let at = win ? '' : '/';
    if (!win) parts.push(part('/', '/'));
    else if (S.hasDrives) parts.push(part('This PC', '@drives'));
    names.forEach((n, k) => {
      at = win ? (k ? joinPath('local', at, n) : n + '\\') : (at === '/' ? '/' + n : at + '/' + n);
      parts.push(part(n, at));
    });
  }
  parts.forEach((b, k) => { if (k > 1 || (k && parts[0].textContent !== '/')) box.append(h('i', {}, '/')); box.append(b); });
  box.append(h('span', {class: 'fill', title: 'Type a path', onclick: edit}));
  requestAnimationFrame(() => box.scrollLeft = box.scrollWidth);
  return box;
}

function fileMenu(ev, i, e) {
  const p = panes[i], act = p.path !== '@drives' && !p.readonly, n = chosen(p).length;
  menu(ev, [
    e && canOpen(p, e) && n === 1 && {label: 'Open', icon: 'folder', run: () => go(i, joinPath(p.conn, p.path, e.name))},
    {label: i ? 'Download' : 'Upload', icon: i ? 'left' : 'right', disabled: !n || !panes[1 - i].conn, run: () => copy(i)}, '-',
    {label: 'Rename', icon: 'edit', disabled: !act || n !== 1, run: () => rename(i)},
    {label: 'New folder', icon: 'newfolder', disabled: !act, run: () => mkdir(i)},
    {label: 'Refresh', icon: 'refresh', run: () => go(i, p.path)}, '-',
    {label: 'Delete', icon: 'trash', danger: true, disabled: !act || !n, run: () => remove(i)},
  ].filter(Boolean));
}

function drawPane(i) {
  const el = document.getElementById('pane' + i);
  if (!el) return;
  const p = panes[i], ready = !!panes[1].conn;
  if (i === 1) {
    document.getElementById('disc').disabled = !p.conn;
    document.getElementById('pick').value = p.id || '';
    document.getElementById('up').disabled = !ready;
    document.getElementById('down').disabled = !ready;
  }
  el.classList.toggle('focus', focused === i);
  if (!p.conn) {
    el.replaceChildren(h('div', {class: 'empty'}, icon('server'), h('b', {}, p.busy || 'No server connected'),
      h('p', {}, p.busy ? 'This can take a few seconds.' : 'Choose one in the list above, or use Browse files on a session.')));
    delete el.dataset.path;
    return;
  }
  const scroll = el.querySelector('.flist')?.scrollTop || 0, same = el.dataset.path === p.path;
  el.dataset.path = p.path;
  const act = p.path !== '@drives' && !p.readonly;
  const status = h('div', {class: 'pfoot'});
  const order = sorted(p);
  let rows = [];
  const paint = () => {
    rows.forEach((r, k) => r.classList.toggle('sel', p.sel.has(order[k].name)));
    const sel = chosen(p), bytes = sel.reduce((a, e) => a + (e.dir ? 0 : e.size), 0);
    status.textContent = (sel.length ? `${sel.length} selected${bytes ? ', ' + size(bytes) : ''}` : `${order.length} item${order.length === 1 ? '' : 's'}`)
      + (p.readonly ? '. Inside an archive, read only.' : '');
  };
  rows = order.map((e, n) => {
    const tr = h('tr', {class: e.dir ? 'dir' : 'file', draggable: p.path !== '@drives'},
      h('td', {title: e.name + (e.mode ? '\n' + e.mode : '')}, h('div', {class: 'cell'}, icon(e.dir ? 'folder' : 'file'), h('span', {}, e.name))),
      h('td', {}, e.dir ? '' : size(e.size)), h('td', {}, when(e.mtime)));
    tr.addEventListener('click', ev => {
      if (ev.shiftKey && p.last !== null) {
        const a = order.findIndex(x => x.name === p.last);
        p.sel = new Set(order.slice(Math.max(0, Math.min(a, n)), Math.max(a, n) + 1).map(x => x.name));
      } else {
        if (ev.ctrlKey || ev.metaKey) p.sel.has(e.name) ? p.sel.delete(e.name) : p.sel.add(e.name);
        else p.sel = new Set([e.name]);
        p.last = e.name;
      }
      paint();  // the rows are kept, so a double-click still works
    });
    tr.addEventListener('dblclick', () => { if (canOpen(p, e)) go(i, joinPath(p.conn, p.path, e.name)); else if (panes[1].conn) copy(i, [e]); });
    tr.addEventListener('contextmenu', ev => { ev.stopPropagation(); focusPane(i); if (!p.sel.has(e.name)) { p.sel = new Set([e.name]); paint(); } fileMenu(ev, i, e); });
    tr.addEventListener('dragstart', ev => {
      if (!p.sel.has(e.name)) { p.sel = new Set([e.name]); paint(); }
      ev.dataTransfer.setData('text/from' + i, '1');
    });
    return tr;
  });
  const arrow = k => p.sort === k ? (p.asc ? '  \u2191' : '  \u2193') : '';
  const head = h('tr', {}, [['name', 'Name'], ['size', 'Size'], ['mtime', 'Modified']].map(([k, t]) =>
    h('th', {class: 'sort', onclick: () => { p.asc = p.sort === k ? !p.asc : true; p.sort = k; drawPane(i); }}, t + arrow(k))));
  const list = h('div', {class: 'flist', oncontextmenu: ev => { p.sel.clear(); paint(); fileMenu(ev, i, null); },
    onclick: ev => { if (!ev.target.closest('tr')) { p.sel.clear(); paint(); } }},
    h('table', {}, h('colgroup', {}, h('col'), h('col', {class: 'sz'}), h('col', {class: 'dt'})), h('thead', {}, head), h('tbody', {}, rows)),
    rows.length ? null : h('div', {class: 'empty'}, h('b', {}, 'This folder is empty')));
  el.replaceChildren(
    h('div', {class: 'phead'}, h('b', {}, p.title),
      iconBtn('up', 'Parent folder (Backspace)', () => go(i, p.parent), '', {disabled: !p.parent}),
      iconBtn('refresh', 'Refresh (F5)', () => go(i, p.path)),
      iconBtn('newfolder', 'New folder', () => mkdir(i), '', {disabled: !act}),
      iconBtn('edit', 'Rename (F2)', () => rename(i), '', {disabled: !act}),
      iconBtn('trash', 'Delete (Del)', () => remove(i), '', {disabled: !act})),
    crumbs(i), list, status);
  paint();
  if (same) list.scrollTop = scroll;
}

async function mkdir(i) {
  const p = panes[i];
  if (p.readonly) return;
  const name = await ask('New folder', 'Folder name', '', 'Create folder');
  if (!name) return;
  await rpc('mkdir', {conn: p.conn, path: p.path, name}).catch(fail);
  go(i, p.path);
}

async function rename(i) {
  const p = panes[i], sel = chosen(p);
  if (p.path === '@drives' || p.readonly) return;
  if (sel.length !== 1) return toast('Select one item to rename.');
  const name = await ask('Rename', 'New name for ' + sel[0].name, sel[0].name, 'Rename');
  if (!name || name === sel[0].name) return;
  await rpc('rename', {conn: p.conn, path: p.path, name: sel[0].name, newName: name}).catch(fail);
  go(i, p.path);
}

async function remove(i) {
  const p = panes[i], sel = chosen(p);
  if (!sel.length || p.path === '@drives' || p.readonly) return;
  const what = sel.length === 1 ? `"${sel[0].name}"` : `${sel.length} items`;
  const extra = sel.some(e => e.dir) ? '\nFolders are deleted with everything inside them.' : '';
  if (!await confirmBox('Delete', `Delete ${what} from ${p.title}?\n${p.path}${extra}\n\nThis cannot be undone.`, 'Delete', true)) return;
  try { await rpc('remove', {conn: p.conn, path: p.path, items: sel.map(e => ({name: e.name, dir: e.dir}))}); toast('Deleted.'); }
  catch (e) { fail(e); }
  go(i, p.path);
}

async function copy(from, items) {
  const src = panes[from], dst = panes[1 - from];
  if (!src.conn || !dst.conn) return toast('Connect to a server first.');
  if (src.path === '@drives' || dst.path === '@drives') return toast('Open a folder on both sides first.');
  items = items || chosen(src);
  if (!items.length) return toast('Select something to copy.');
  const args = {from: src.conn, fromPath: src.path, to: dst.conn, toPath: dst.path,
    items: items.map(e => ({name: e.name, dir: e.dir, size: e.size})), overwrite: false};
  try {
    let r = await rpc('copy', args);
    if (r.exists) {
      if (!await replaceBox(r.exists)) return;
      r = await rpc('copy', {...args, overwrite: true});
    }
    poll();
  } catch (e) { fail(e); }
}

const replaceBox = names => confirmBox('Replace existing files?',
  names.slice(0, 8).join('\n') + (names.length > 8 ? `\nand ${names.length - 8} more` : '') + '\n\nFolders are merged, and files inside them are replaced.', 'Replace', true);

// readTree lists what was dropped: the files, and the folders with everything in them.
async function readTree(dropped) {
  const files = [], folders = [], lost = [];
  let room = 256 << 20; // how much of the dropped folders to hold in memory
  const walk = async (entry, sub) => {
    const path = sub ? sub + '/' + entry.name : entry.name;
    try {
      if (!entry.isDirectory) {
        const file = await new Promise((ok, no) => entry.file(ok, no));
        // as below: read it now, in case it is a temporary copy
        let data;
        if (file.size <= 32 << 20 && file.size <= room) {
          room -= file.size;
          data = file.arrayBuffer().catch(() => null);
          await data;
        }
        files.push({file, sub, data});
        return;
      }
      folders.push(path);
      const reader = entry.createReader();
      for (;;) { // it hands them out a hundred at a time
        const some = await new Promise((ok, no) => reader.readEntries(ok, no));
        if (!some.length) return;
        for (const e of some) await walk(e, path);
      }
    } catch { lost.push(path); }
  };
  for (const d of dropped) {
    if (d.entry?.isDirectory) await walk(d.entry, '');
    else if (d.file) files.push({file: d.file, data: d.data, sub: ''});
    else lost.push(d.entry?.name || 'the dropped item');
  }
  return {files, folders, lost};
}

// upload sends what was dropped from the desktop to the server folder that is open.
async function upload(dropped) {
  const p = panes[1];
  if (!p.conn) return toast('Connect to a server first.');
  const conn = p.conn, dir = p.path;
  let tree;
  try { tree = await readTree(dropped); } catch (e) { return fail(e); }
  const {files, folders, lost} = tree;
  // the names that will appear in the open folder
  const topOf = x => (typeof x === 'string' ? x : x.sub || x.file.name).split('/')[0]; // a folder path, or a file
  let names = [...new Set([...folders, ...files].map(topOf))];
  try {
    if (names.length) {
      const {exists} = await rpc('dropCheck', {conn, path: dir, items: names.map(name => ({name}))});
      if (exists?.length && !await replaceBox(exists)) names = names.filter(n => !exists.includes(n));
    }
    if (names.length) await sendDrop(conn, dir, names,
      folders.filter(x => names.includes(topOf(x))), files.filter(x => names.includes(topOf(x))), lost);
  } catch (e) { fail(e); }
  if (lost.length) await confirmBox('These could not be read', lost.slice(0, 8).join('\n') + (lost.length > 8 ? `\nand ${lost.length - 8} more` : '') +
    '\n\nThis happens when dragging out of a zip or archive window, which only lends a temporary copy. ' +
    'In HeroSSH, double-click the archive on the left side and upload from inside it, or extract it first.', 'OK');
}

async function sendDrop(conn, dir, names, folders, files, lost) {
  const label = names.length > 1 ? `${names[0]} and ${names.length - 1} more` : names[0];
  const {drop} = await rpc('dropBegin', {conn, path: dir, name: label, total: files.reduce((n, x) => n + x.file.size, 0), files: files.length});
  let failed = '';
  poll();
  try {
    for (const sub of folders) await rpc('dropFolder', {id: drop, sub});
    for (const {file: f, data, sub} of files) {
      const full = sub ? sub + '/' + f.name : f.name;
      const content = data && await data;
      if (data && !content) { lost.push(full); continue; }
      const q = new URLSearchParams({drop, sub, name: f.name, size: f.size});
      let r;
      try {
        r = await fetch('/upload?' + q, {method: 'POST', headers: {'X-Herossh-Token': token}, body: content || f});
      } catch {
        if (await f.slice(0, 1).arrayBuffer().then(() => false, () => true)) { lost.push(full); continue; }
        throw new Error('the upload was interrupted');
      }
      const j = await r.json();
      if (j.error) throw new Error(j.error === 'cancelled' ? j.error : full + ': ' + j.error);
    }
    if (lost.length) failed = 'some files could not be read';
  } catch (e) {
    failed = e.message;
    if (failed !== 'cancelled') fail(e);
  }
  await rpc('dropEnd', {id: drop, failed});
  poll();
}

// poll follows the running transfers and reloads the panes when one ends.
async function poll() {
  clearTimeout(jobsTimer);
  const before = new Set(jobs.filter(j => !j.done).map(j => j.id));
  const known = new Set(jobs.map(j => j.id));
  try { jobs = await rpc('jobs'); } catch { return; }
  drawJobs();
  if (jobs.some(j => j.done && (before.has(j.id) || !known.has(j.id)))) { go(0, panes[0].path); go(1, panes[1].path); }
  if (jobs.some(j => !j.done)) jobsTimer = setTimeout(poll, 300);
}

function drawJobs() {
  const el = document.getElementById('tray');
  if (!el) return;
  el.hidden = !jobs.length;
  const running = jobs.filter(j => !j.done).length, finished = jobs.filter(j => j.done);
  const rows = jobs.slice().reverse().map(j => {
    const speed = j.seconds > 0.3 ? ', ' + size(Math.round(j.sum / j.seconds)) + '/s' : '';
    const state = j.done ? (j.error || `Done, ${size(j.sum)}`) : `${size(j.sum)}${j.plan ? ' of ' + size(j.plan) : ''}${speed}`;
    const fill = h('i');
    fill.style.width = j.done ? '100%' : j.plan ? Math.min(100, 100 * j.sum / j.plan) + '%' : '';
    const meter = h('div', {class: 'meter' + (j.done && !j.error ? ' done' : '') + (!j.done && !j.plan ? ' unknown' : '')}, j.error ? null : fill);
    return h('li', {}, h('div', {class: 'nm', title: j.file}, j.label + (j.done || !j.file ? '' : ': ' + j.file)), meter,
      h('div', {class: 'st' + (j.error ? ' bad' : ''), title: j.error}, state),
      iconBtn('close', j.done ? 'Remove from list' : 'Cancel', () => rpc('cancel', {job: j.id}).then(poll).catch(fail)));
  });
  el.replaceChildren(h('div', {class: 'th'}, h('b', {}, running ? `Transfers: ${running} running` : 'Transfers'),
    finished.length ? btn('Clear finished', async () => { for (const j of finished) await rpc('cancel', {job: j.id}).catch(fail); poll(); }, 'quiet') : null), h('ul', {}, rows));
}

document.addEventListener('keydown', ev => {
  if (!S || S.locked || document.querySelector('.veil, .menu')) return;
  if (ev.target.closest?.('#ai, #side, #tabs, .term')) return;
  if (view === 'settings') {
    if ((ev.ctrlKey || ev.metaKey) && ev.key === 's') { ev.preventDefault(); saveSettings(); }
    return;
  }
  if (/INPUT|SELECT|TEXTAREA/.test(ev.target.tagName)) return;
  if (ev.key === '/') { ev.preventDefault(); document.getElementById('search')?.focus(); return; }
  if (view !== 'files') return;
  const i = focused, p = panes[i];
  if (!p.conn || (ev.target.tagName === 'BUTTON' && ev.key === 'Enter')) return;
  if (ev.key === 'Delete') remove(i);
  else if (ev.key === 'F2') rename(i);
  else if (ev.key === 'F5') go(i, p.path);
  else if (ev.key === 'Backspace' && p.parent) go(i, p.parent);
  else if (ev.key === 'Enter') { const s = chosen(p); if (s.length === 1 && canOpen(p, s[0])) go(i, joinPath(p.conn, p.path, s[0].name)); else copy(i); }
  else if ((ev.ctrlKey || ev.metaKey) && ev.key === 'a') { p.sel = new Set(p.entries.map(e => e.name)); drawPane(i); }
  else if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
    const order = sorted(p);
    if (!order.length) return;
    const at = order.findIndex(e => e.name === p.last);
    const next = order[Math.max(0, Math.min(order.length - 1, at + (ev.key === 'ArrowDown' ? 1 : -1)))];
    p.sel = new Set([next.name]); p.last = next.name; drawPane(i);
    document.querySelector(`#pane${i} tr.sel`)?.scrollIntoView({block: 'nearest'});
  } else return;
  ev.preventDefault();
});
// a file dropped next to a pane must not replace the page
for (const t of ['dragover', 'drop']) document.addEventListener(t, ev => ev.preventDefault());
addEventListener('beforeunload', ev => { if (S && (dirty() || tabs.some(t => t.id))) ev.preventDefault(); });

