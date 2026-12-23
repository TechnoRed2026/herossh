'use strict';

// ───────────── updates ─────────────

const upd = {check: null, checking: false, run: null, timer: null};

const updateReady = () => upd.check?.state === 'available' && !upd.run?.installed;

async function checkUpdate() {
  if (upd.checking) return;
  upd.checking = true;
  drawUpdate();
  try { upd.check = await rpc('updateCheck'); }
  catch (e) { upd.check = {state: 'error', message: e.message, changes: []}; }
  upd.checking = false;
  drawUpdate(); drawTabs(); drawSide();
}

async function startUpdate() {
  try { await rpc('updateStart'); } catch (e) { return fail(e); }
  upd.run = {running: true, log: ''};
  drawUpdate();
  followUpdate();
}

function followUpdate() {
  clearTimeout(upd.timer);
  upd.timer = setTimeout(async () => {
    try { upd.run = await rpc('updateStatus'); } catch { return followUpdate(); }
    drawUpdate();
    if (upd.run.running) return followUpdate();
    drawTabs(); drawSide();
    if (view !== 'settings' || section !== 'updates') toast(upd.run.failed || 'The update is installed. Restart HeroSSH to use it.', !!upd.run.failed);
  }, 700);
}

async function restartApp() {
  const busy = jobs.some(j => !j.done) ? 'A transfer is still running and will stop.' : tabs.some(t => t.id) ? 'Open terminals will be closed.' : '';
  if (busy && !await confirmBox('Restart HeroSSH', busy, 'Restart', true)) return;
  try { await rpc('restart'); } catch (e) { return fail(e); }
  draft = null;
  dropTabs();
  await rpc('quit').catch(() => {});
  $app.replaceChildren(h('div', {class: 'empty'}, h('b', {}, 'HeroSSH is restarting'), h('p', {}, 'The new version opens by itself. You can close this one.')));
}

// drawUpdate fills the box on the Updates page, if that page is showing.
function drawUpdate() {
  const box = document.getElementById('update');
  if (!box) return;
  const c = upd.check, r = upd.run, running = !!r?.running;
  const out = [];
  const status = (text, on) => h('p', {class: 'status', role: 'status'}, h('i', {class: 'dot' + (on ? ' on' : '')}), text);

  if (running) out.push(status('Updating. This takes a minute or two, and you can keep working.'));
  else if (r?.failed) out.push(status(r.failed));
  else if (r?.done) out.push(status(`Installed herossh ${r.installed}. Restart to use it.`, true));
  else if (upd.checking) out.push(status('Looking for a newer version...'));
  else if (c) out.push(status(c.message, c.state === 'current'));

  if (!running && !r?.done && c?.changes?.length) out.push(h('ul', {class: 'changes'}, c.changes.map(x => h('li', {}, x))));
  if (c?.command) out.push(h('div', {class: 'cmd'}, h('code', {}, c.command), iconBtn('copy', 'Copy the command', () => copyText(c.command))));

  const acts = [];
  if (r?.done && !r.failed) acts.push(btn('Restart HeroSSH', restartApp, 'primary', 'refresh', {id: 'restart'}));
  else if (!running && (c?.state === 'available' || c?.state === 'unknown' || r?.failed))
    acts.push(btn(r?.failed ? 'Try again' : 'Update now', startUpdate, 'primary', 'import', {id: 'updatenow'}));
  if (acts.length) out.push(h('div', {class: 'upacts'}, acts));

  if (r?.log) {
    const log = h('pre', {class: 'uplog'}, r.log);
    out.push(log);
    requestAnimationFrame(() => log.scrollTop = log.scrollHeight);
  }
  box.replaceChildren(...out);
  const again = document.getElementById('checkupdate');
  if (again) again.disabled = upd.checking || running;
}

function updatesPage() {
  const news = h('div', {});
  rpc('releases').then(list => news.replaceChildren(...list.map(x => h('div', {class: 'release'},
    h('b', {}, `${x.version}: ${x.title}`), h('small', {}, x.date), h('ul', {class: 'changes'}, x.notes.map(n => h('li', {}, n))))))).catch(fail);
  if (!upd.check && !upd.run) checkUpdate();
  requestAnimationFrame(drawUpdate);
  return [
    h('h2', {}, 'Updates'),
    opt('HeroSSH ' + S.version, S.build === 'dev' ? 'Built by hand.' : 'Build ' + S.build, btn('Check for updates', checkUpdate, '', 'refresh', {id: 'checkupdate'})),
    h('div', {id: 'update'}),
    h('h2', {}, "What's new"), news,
  ];
}
