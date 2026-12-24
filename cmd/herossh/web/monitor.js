'use strict';

// ───────────── server monitor ─────────────
// A bar under each terminal with live numbers from the server, and a panel with graphs and
// tables. Everything the server says is shown as text only.

const HIST = 90; // readings kept for the graphs

const rate = n => size(Math.round(n)) + '/s';
const pct = n => Math.round(n) + '%';
const level = n => n >= Math.min(97, S.settings.monitor_warn + 10) ? 'bad' : n >= S.settings.monitor_warn ? 'warn' : '';
const share = (used, total) => total ? 100 * used / total : 0;
function span(seconds) {
  const d = Math.floor(seconds / 86400), hr = Math.floor(seconds % 86400 / 3600), m = Math.floor(seconds % 3600 / 60);
  return d ? `${d}d ${hr}h` : hr ? `${hr}h ${m}m` : `${m}m`;
}
const rootDisk = v => v.disks.find(d => d.mount === '/') || v.disks[0];
function barDisks(v) {
  if (S.settings.monitor_disks === 'all') return v.disks;
  if (S.settings.monitor_disks === 'fullest') return v.disks.slice().sort((a, b) => b.pct - a.pct).slice(0, 1);
  return [rootDisk(v)].filter(Boolean);
}

// svg builds a drawing element; only numbers and fixed names go into it.
function svg(tag, attrs, ...kids) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs || {})) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}
// linePath draws values against a fixed top, newest at the right edge.
function linePath(values, top, width, height) {
  const step = width / (HIST - 1), first = HIST - values.length;
  return values.map((v, i) => `${i ? 'L' : 'M'}${((first + i) * step).toFixed(1)} ${(height - 1 - Math.min(1, v / top) * (height - 2)).toFixed(1)}`).join('');
}
function spark(hist, keys, top) {
  if (S.settings.monitor_no_graphs) return null;
  const last = hist.slice(-30);
  const most = top || Math.max(1024, ...last.flatMap(x => keys.map(k => x[k])));
  const s = svg('svg', {class: 'spark', viewBox: '0 0 30 16', 'aria-hidden': 'true'});
  s.append(svg('path', {d: 'M0 15H30', class: 'base'}));
  keys.forEach((k, i) => {
    const pts = last.map((x, j) => `${j ? 'L' : 'M'}${30 - last.length + j + .5} ${(15 - Math.min(1, x[k] / most) * 14).toFixed(1)}`).join('');
    s.append(svg('path', {d: pts, class: 's' + (i + 1)}));
  });
  return s;
}
function meter(p) {
  const fill = h('i');
  fill.style.width = Math.min(100, Math.max(0, p)) + '%';
  return h('span', {class: 'mmeter ' + level(p)}, fill);
}

const mlabel = text => h('span', {class: 'mk'}, text);
const mvalue = (text, cls = '', width = 0) => {
  const e = h('b', {class: 'mv ' + cls}, text);
  if (width) e.style.minWidth = width + 'ch';
  return e;
};

// what the bar can show, in the order of the settings page
const MONITOR_ITEMS = [
  ['host', 'Server name', 'The host name', v => [icon('server'), mvalue(v.host)]],
  ['os', 'System', 'Linux distribution', v => [mvalue(v.os || v.kernel, 'soft')]],
  ['cpu', 'CPU', 'How busy the processors are', (v, hist) => [mlabel('CPU'), spark(hist, ['cpu'], 100), mvalue(pct(v.cpu), level(v.cpu), 4)]],
  ['load', 'Load average', 'Last 1, 5 and 15 minutes', v => [mlabel('Load'), mvalue((v.load || []).map(x => x.toFixed(2)).join('  '), level(share(v.load?.[0] || 0, v.cores)))]],
  ['ram', 'Memory', 'Used and total RAM', (v, hist) => {
    const p = share(v.memUsed, v.memTotal);
    return [mlabel('RAM'), spark(hist, ['mem'], 100), mvalue(`${size(v.memUsed)} of ${size(v.memTotal)}`, level(p), 13)];
  }],
  ['swap', 'Swap', 'Used swap space', v => [mlabel('Swap'), mvalue(v.swapTotal ? `${size(v.swapUsed)} of ${size(v.swapTotal)}` : 'none', v.swapTotal ? level(share(v.swapUsed, v.swapTotal)) : 'soft')]],
  ['disk', 'Disk space', 'How full the disks are', v => barDisks(v).map(d => h('span', {class: 'mdisk', title: `${d.mount}: ${pct(d.pct)} full`},
    h('span', {class: 'mk mname'}, d.mount), meter(d.pct), mvalue(pct(d.pct), level(d.pct), 4)))],
  ['io', 'Disk activity', 'Reading and writing speed', (v, hist) => [mlabel('Disk'), spark(hist, ['read', 'write']),
    mlabel('R'), mvalue(rate(v.read), '', 8), mlabel('W'), mvalue(rate(v.write), '', 8)]],
  ['net', 'Network speed', 'Download and upload speed of the server', (v, hist) => [mlabel('Net'), spark(hist, ['down', 'up']),
    mlabel('↓'), mvalue(rate(v.down), '', 8), mlabel('↑'), mvalue(rate(v.up), '', 8)]],
  ['traffic', 'Network total', 'Received and sent since the server started', v => [mlabel('Total'), mlabel('↓'), mvalue(size(v.rx)), mlabel('↑'), mvalue(size(v.tx))]],
  ['uptime', 'Uptime', 'Time since the server started', v => [mlabel('Up'), mvalue(span(v.uptime))]],
  ['users', 'Signed-in users', 'Logins on the server', v => [mlabel('Users'), mvalue(v.users ? String(v.users.length) : '…')]],
  ['procs', 'Processes', 'How many are running', v => [mlabel('Processes'), mvalue(String(v.procs))]],
  ['tcp', 'TCP connections', 'Established connections', v => [mlabel('TCP'), mvalue(String(v.tcp))]],
  ['temp', 'Temperature', 'Hottest sensor, when the server has one', v => [mlabel('Temp'), mvalue(v.temp ? Math.round(v.temp) + ' °C' : 'no sensor', v.temp ? (v.temp >= 85 ? 'bad' : v.temp >= 75 ? 'warn' : '') : 'soft')]],
  ['gpu', 'GPU', 'NVIDIA cards, when the server has nvidia-smi', v => v.gpus?.length
    ? v.gpus.flatMap((g, i) => [mlabel(v.gpus.length > 1 ? 'GPU ' + i : 'GPU'), mvalue(pct(g.use), level(g.use), 4), mvalue(`${size(g.memUsed)} of ${size(g.memTotal)}`, level(share(g.memUsed, g.memTotal)))])
    : [mlabel('GPU'), mvalue('none', 'soft')]],
  ['docker', 'Containers', 'Running Docker containers', v => [mlabel('Docker'), mvalue(v.docker < 0 ? 'not available' : String(v.docker), v.docker < 0 ? 'soft' : '')]],
  ['top', 'Busiest process', 'The one that used the most CPU since it started', v => v.top?.length
    ? [mlabel('Top'), mvalue(v.top[0].name, 'mtop'), mvalue(`${v.top[0].cpu.toFixed(0)}%`, '', 4)] : [mlabel('Top'), mvalue('…', 'soft')]],
  ['ping', 'Response time', 'Round trip to the server', v => [mlabel('Ping'), mvalue((v.ping < 10 ? v.ping.toFixed(1) : Math.round(v.ping)) + ' ms')]],
];
const monitorItem = id => MONITOR_ITEMS.find(x => x[0] === id);
const chosenItems = list => String(list || '').split(',').map(monitorItem).filter(Boolean);

// barContent is the row of values; the settings page uses it for its preview too.
const barContent = (items, v, hist) => chosenItems(items).map(([id, label, help, draw]) =>
  h('span', {class: 'mitem', 'data-item': id, title: `${label}: ${help}`}, draw(v, hist)));

function makeMonitor(t) {
  const items = h('div', {class: 'mitems', onclick: () => t.mon.fails >= 3 ? monitorReset(t) : togglePanel(t)});
  const more = btn('Details', () => togglePanel(t), 'quiet mbtn', 'chevron', {'aria-expanded': 'false'});
  t.mon = {items, more, hist: [], data: null, at: 0, busy: false, error: '', fails: 0,
    bar: h('div', {class: 'monbar', hidden: true}, items, more,
      iconBtn('sliders', 'Choose what the monitor shows', async () => { section = 'monitor'; await show('settings'); }, 'mbtn')),
    panel: h('div', {class: 'monpanel', hidden: true, role: 'region', 'aria-label': 'Server details'})};
  return [t.mon.panel, t.mon.bar];
}

function togglePanel(t) {
  const m = t.mon;
  m.panel.hidden = !m.panel.hidden;
  m.more.setAttribute('aria-expanded', String(!m.panel.hidden));
  drawMonitor(t);
  if (!m.panel.hidden) { m.at = 0; monitorTick(); } // fetch the lists now
  t.term.focus();
}

// monitorReset runs when a terminal connects or ends: old numbers belong to the old session.
function monitorReset(t) {
  Object.assign(t.mon, {hist: [], data: null, at: 0, error: '', fails: 0});
  drawMonitor(t);
  if (t.id) monitorTick();
}

function drawMonitor(t) {
  const m = t.mon;
  const on = !S.settings.monitor_off && !!t.id;
  m.bar.hidden = !on;
  if (!on) { m.panel.hidden = true; m.more.setAttribute('aria-expanded', 'false'); return; }
  const said = m.fails >= 3 ? m.error + '. Click to try again.' : m.error;
  if (m.error) m.items.replaceChildren(h('span', {class: 'mitem soft', title: said}, said));
  else if (!m.data) m.items.replaceChildren(h('span', {class: 'mitem soft'}, 'Reading the server…'));
  else m.items.replaceChildren(...barContent(S.settings.monitor_items, m.data, m.hist));
  holdHeight(t);
  if (!m.panel.hidden) drawPanel(t);
}

// holdHeight keeps the bar from getting shorter while the numbers change: a row that came and
// went would resize the terminal every few seconds. A new width or new choices start over.
function holdHeight(t) {
  const m = t.mon, el = m.items;
  if (!el.clientWidth) return;
  const key = el.clientWidth + ' ' + S.settings.monitor_items + ' ' + S.settings.monitor_disks + ' ' + S.settings.monitor_no_graphs;
  if (m.key !== key) { m.key = key; m.tall = 0; el.style.minHeight = ''; }
  m.tall = Math.max(m.tall, el.offsetHeight);
  el.style.minHeight = m.tall + 'px';
}

let monTimer = 0;
// monitorTick reads the terminal in front, then comes back after the chosen time.
async function monitorTick() {
  clearTimeout(monTimer);
  if (!S || S.locked) return;
  const every = S.settings.monitor_every * 1000;
  const t = activeTab;
  if (!t || view !== 'term' || S.settings.monitor_off || !t.id || document.hidden) return;
  const m = t.mon, id = t.id;
  if (m.fails >= 3) return;
  if (!m.busy) {
    const wait = m.at + every - Date.now();
    if (wait > 50) { monTimer = setTimeout(monitorTick, wait); return; }
    m.busy = true;
    try {
      const v = await rpc('monitor', {term: id, detail: !m.panel.hidden});
      if (t.id === id) {
        m.data = v; m.error = ''; m.fails = 0;
        m.hist.push({cpu: v.cpu, mem: share(v.memUsed, v.memTotal), down: v.down, up: v.up, read: v.read, write: v.write});
        if (m.hist.length > HIST) m.hist.shift();
      }
    } catch (e) {
      if (t.id === id) { m.error = e.message.replace(/[\x00-\x1f\x7f]/g, ' '); m.fails++; }
    }
    m.busy = false;
    m.at = Date.now();
    if (t.id === id) drawMonitor(t);
  }
  clearTimeout(monTimer);
  monTimer = setTimeout(monitorTick, m.error ? Math.max(every, 15000) : every);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) monitorTick(); });

// ───────────── details panel ─────────────

// chart is one graph with up to two lines; pointing at it reads out that moment.
function chart(t, key, title, series, top, format) {
  const hist = t.mon.hist, W = 300, H = 76;
  const most = top || niceTop(Math.max(1024, ...hist.flatMap(x => series.map(s => x[s[0]]))));
  const now = i => series.map(([k, name]) => (name ? name + ' ' : '') + format(hist[i]?.[k] ?? 0)).join('   ');
  const read = h('b', {class: 'cread'}, now(hist.length - 1));
  const cross = svg('line', {class: 'cross', y1: 0, y2: H, x1: -5, x2: -5});
  const plot = svg('svg', {viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', role: 'img', 'aria-label': `${title}: ${now(hist.length - 1)}`},
    svg('path', {class: 'grid', d: `M0 1H${W}M0 ${H / 2}H${W}M0 ${H - 1}H${W}`}),
    ...series.map(([k], i) => svg('path', {class: 's' + (i + 1), d: linePath(hist.map(x => x[k]), most, W, H)})), cross);
  plot.addEventListener('mousemove', ev => {
    const r = plot.getBoundingClientRect();
    const i = Math.round((ev.clientX - r.left) / r.width * (HIST - 1)) - (HIST - hist.length);
    const at = Math.max(0, Math.min(hist.length - 1, i));
    const x = (HIST - hist.length + at) * W / (HIST - 1);
    cross.setAttribute('x1', x); cross.setAttribute('x2', x);
    t.mon.hover = {key, at};
    read.textContent = now(at);
  });
  plot.addEventListener('mouseleave', () => { t.mon.hover = null; cross.setAttribute('x1', -5); cross.setAttribute('x2', -5); read.textContent = now(hist.length - 1); });
  // the panel is drawn again with every reading: keep the pointer's place
  if (t.mon.hover?.key === key && hist.length) {
    const at = Math.min(t.mon.hover.at, hist.length - 1), x = (HIST - hist.length + at) * W / (HIST - 1);
    cross.setAttribute('x1', x); cross.setAttribute('x2', x);
    read.textContent = now(at);
  }
  return h('figure', {class: 'mchart'},
    h('figcaption', {}, h('span', {}, title),
      series.length > 1 ? h('span', {class: 'legend'}, series.map(([, name], i) => h('span', {}, h('i', {class: 's' + (i + 1)}), name))) : null),
    read, h('div', {class: 'plot'}, plot, h('small', {}, format(most))));
}
function niceTop(n) {
  const unit = 1024 ** Math.floor(Math.log(n) / Math.log(1024));
  for (const step of [1, 2, 5, 10, 20, 50, 100, 200, 500, 1024]) if (n <= step * unit) return step * unit;
  return n;
}

const mtable = (title, head, rows, empty) => h('section', {class: 'mbox'}, h('h4', {}, title),
  rows.length ? h('table', {class: 'mtable'}, h('thead', {}, h('tr', {}, head.map(x => h('th', {}, x)))),
    h('tbody', {}, rows.map(r => h('tr', {}, r.map(c => h('td', {title: typeof c === 'string' ? c : ''}, c)))))) : h('p', {class: 'soft'}, empty));

function drawPanel(t) {
  const m = t.mon, v = m.data;
  const scroll = m.panel.scrollTop;
  if (!v) { m.panel.replaceChildren(h('p', {class: 'soft'}, m.error || 'Reading the server…')); return; }
  const fact = (k, val) => val ? [h('dt', {}, k), h('dd', {}, val)] : [];
  m.panel.replaceChildren(
    h('div', {class: 'mcharts'},
      chart(t, 'cpu', 'CPU', [['cpu', '']], 100, pct),
      chart(t, 'mem', 'Memory', [['mem', '']], 100, pct),
      chart(t, 'net', 'Network', [['down', 'Download'], ['up', 'Upload']], 0, rate),
      chart(t, 'io', 'Disk activity', [['read', 'Read'], ['write', 'Write']], 0, rate)),
    h('div', {class: 'mgrid'},
      h('section', {class: 'mbox'}, h('h4', {}, `Processors (${v.cores})`),
        h('div', {class: 'cores'}, (v.perCore || []).map((p, i) => h('div', {title: `Core ${i}: ${pct(p)}`}, h('small', {}, String(i)), meter(p), h('small', {}, pct(p)))))),
      h('section', {class: 'mbox'}, h('h4', {}, 'This server'), h('dl', {},
        fact('Name', v.host), fact('System', v.os), fact('Kernel', v.kernel), fact('Uptime', span(v.uptime)),
        fact('Load', (v.load || []).map(x => x.toFixed(2)).join('  ')),
        fact('Memory', `${size(v.memUsed)} of ${size(v.memTotal)}, ${size(v.memCache)} cache`),
        fact('Swap', v.swapTotal ? `${size(v.swapUsed)} of ${size(v.swapTotal)}` : 'none'),
        fact('Processes', String(v.procs)), fact('TCP connections', String(v.tcp)),
        fact('Temperature', v.temp ? Math.round(v.temp) + ' °C' : ''),
        fact('Containers', v.docker >= 0 ? String(v.docker) : ''),
        fact('Response time', v.ping.toFixed(1) + ' ms'))),
      mtable('Disks', ['Folder', 'Used', 'Size', 'Full'], v.disks.map(d => [d.mount, size(d.used), size(d.size), h('span', {class: 'mfull'}, meter(d.pct), h('span', {class: 'mv ' + level(d.pct)}, pct(d.pct)))]), 'No disks found.'),
      mtable('Network interfaces', ['Name', 'Download', 'Upload', 'Received', 'Sent'], v.ifaces.map(i => [i.name, rate(i.down), rate(i.up), size(i.rx), size(i.tx)]), 'No interfaces found.'),
      mtable('Busiest processes', ['Process', 'ID', 'User', 'CPU', 'Memory'], (v.top || []).map(p => [p.name, String(p.pid), p.user, p.cpu.toFixed(1) + '%', p.mem.toFixed(1) + '%']), 'The list is not available on this server.'),
      mtable('Signed-in users', ['Login'], (v.users || []).map(u => [u]), 'Nobody else is signed in.'),
      v.gpus?.length ? mtable('GPU', ['Card', 'Use', 'Memory', 'Temp'], v.gpus.map(g => [g.name, pct(g.use), `${size(g.memUsed)} of ${size(g.memTotal)}`, g.temp + ' °C']), '') : null));
  m.panel.scrollTop = scroll;
}

// ───────────── settings page ─────────────

// numbers for the preview
const SAMPLE = {host: 'web-1', os: 'Ubuntu 24.04 LTS', kernel: 'Linux', cores: 4, cpu: 23, load: [0.42, 0.38, 0.31], memUsed: 3.1 * 2 ** 30, memTotal: 7.7 * 2 ** 30,
  swapUsed: 120 * 2 ** 20, swapTotal: 2 * 2 ** 30, disks: [{mount: '/', pct: 46}, {mount: '/data', pct: 88}], read: 0, write: 340 * 1024, down: 1.4 * 2 ** 20, up: 86 * 1024,
  rx: 48 * 2 ** 30, tx: 9.6 * 2 ** 30, uptime: 1040000, users: ['deploy'], procs: 184, tcp: 27, temp: 52, gpus: [], docker: 3, top: [{name: 'nginx', cpu: 12}], ping: 38};
const SAMPLE_HIST = Array.from({length: 30}, (_, i) => ({cpu: 20 + 14 * Math.sin(i / 3) + i % 4 * 3, mem: 38 + i % 3, down: (1 + Math.sin(i / 2.5)) * 8e5, up: 6e4 + i % 5 * 9e3, read: 0, write: i % 6 * 7e4}));

function monitorPage() {
  const preview = h('div', {class: 'monbar mpreview'});
  const list = h('ul', {class: 'mlist'});
  const chosen = () => chosenItems(draft.monitor_items).map(x => x[0]);
  const paint = () => {
    // the preview follows the choices that are not saved yet
    const saved = S.settings;
    S.settings = draft;
    preview.replaceChildren(h('div', {class: 'mitems'}, barContent(draft.monitor_items, SAMPLE, SAMPLE_HIST)));
    S.settings = saved;
  };
  const store = ids => { set('monitor_items', ids.join(',')); draw(); paint(); };
  const draw = () => {
    const on = chosen();
    const rows = [...on.map(monitorItem), ...MONITOR_ITEMS.filter(x => !on.includes(x[0]))];
    list.replaceChildren(...rows.map(([id, label, help]) => {
      const at = on.indexOf(id);
      const move = by => {
        const ids = chosen();
        [ids[at], ids[at + by]] = [ids[at + by], ids[at]];
        store(ids);
        list.querySelector(`[data-item="${id}"] button:not(:disabled)`)?.focus();
      };
      return h('li', {'data-item': id},
        h('input', {type: 'checkbox', class: 'switch', checked: at >= 0, 'aria-label': 'Show ' + label,
          onchange: e => { store(e.target.checked ? [...chosen(), id] : chosen().filter(x => x !== id)); list.querySelector(`[data-item="${id}"] input`)?.focus(); }}),
        h('div', {}, h('b', {}, label), h('span', {}, help)),
        at >= 0 ? h('span', {class: 'mmove'},
          iconBtn('up', `Move ${label} left`, () => move(-1), '', {disabled: at === 0}),
          iconBtn('up', `Move ${label} right`, () => move(1), 'flip', {disabled: at === on.length - 1})) : null);
    }));
  };
  const again = (control) => { control.addEventListener('change', paint); control.addEventListener('click', paint); control.addEventListener('input', paint); return control; };
  draw();
  paint();
  return [
    h('h2', {}, 'Server monitor'), h('p', {class: 'note'}, 'Live numbers under each terminal, read over the same SSH connection. For Linux servers. Nothing is installed on the server.'),
    again(sw('monitor_off', 'Show the monitor', '', true)),
    again(seg('monitor_every', 'Read every', 'Longer uses less of the connection.', [[1, '1 s'], [3, '3 s'], [5, '5 s'], [10, '10 s'], [30, '30 s']])),
    again(sw('monitor_no_graphs', 'Small graphs in the bar', '', true)),
    again(seg('monitor_disks', 'Disks in the bar', 'The details panel always lists them all.', [['root', 'Main disk'], ['fullest', 'Fullest'], ['all', 'All']])),
    again(num('monitor_warn', 'Mark values from', 'Percent. Higher values turn amber, and red ten points above.', 50, 99)),
    h('h2', {}, 'What the bar shows'), h('div', {class: 'mframe'}, preview), list,
  ];
}
