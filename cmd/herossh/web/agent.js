'use strict';

// The agent: what the assistant asks to do, the permission prompt for it, and doing it.
// check, sendcmd and receive work on a terminal tab here; the file tools are done by the
// program. The program also decides which steps need a yes.

const AGENT_STEPS = 25;
const MODES = [['ask', 'Ask'], ['auto', 'Auto'], ['full', 'Full']];
const MODE_HINTS = {
  ask: 'Every step waits for your yes.',
  auto: 'Looking and harmless commands run by themselves. Changes wait for your yes.',
  full: 'Nothing waits. It can change and delete files on the server.',
};
const STATES = {ask: 'Waiting for you', run: 'Running', done: 'Done', denied: 'Not allowed', failed: 'Failed', stopped: 'Stopped'};
const sleep = ms => new Promise(ok => setTimeout(ok, ms));
const hidden = /[\x00-\x08\x0b-\x1f\x7f-\x9f\u00ad\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/g;
const visible = s => String(s ?? '').replace(hidden, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'));

async function setMode(mode) {
  if (mode === 'full' && !await confirmBox('Give the assistant full access',
    'It will run commands and change or delete files on your servers without asking. Text it reads on a server could mislead it. Use this only where a mistake is easy to repair.',
    'Give full access', true)) return false;
  try { await rpc('agentMode', {mode}); } catch (e) { fail(e); return false; }
  if (chat.cfg) chat.cfg.permission = mode;
  return true;
}

// modePicker is the Ask, Auto, Full switch, in the panel and in Settings.
function modePicker(current) {
  const box = h('div', {class: 'mode'});
  const draw = mode => box.replaceChildren(
    segmented(MODES, mode, async v => { draw(await setMode(v) ? v : mode); }, 'What the assistant may do'),
    h('small', {class: mode === 'full' ? 'bad' : ''}, MODE_HINTS[mode]));
  if (current) draw(current); else rpc('aiGet').then(c => draw(c.permission)).catch(fail);
  return box;
}

// ───────────── the terminal ─────────────

// cursorLine is the text of the line the cursor is on, up to the cursor.
function cursorLine(t) {
  const buf = t.term.buffer.active;
  let y = buf.baseY + buf.cursorY;
  let text = buf.getLine(y)?.translateToString(false, 0, buf.cursorX) || '';
  while (y > 0 && buf.getLine(y)?.isWrapped) text = (buf.getLine(--y)?.translateToString(false) || '') + text;
  return text;
}
const asksPassword = t => /(password|passphrase|passcode|verification code|one-time|\botp\b|\bPIN\b)[^\n]{0,80}[:?]\s*$/i.test(cursorLine(t));
const atShell = t => t.term.buffer.active.type === 'normal' && /[$#%❯]\s?$/.test(cursorLine(t));
const typedSomething = t => t.line !== '' || !t.known;

function linesFrom(t, first, last) {
  const buf = t.term.buffer.active, out = [];
  for (let y = first; y <= last; y++) {
    const line = buf.getLine(y);
    if (!line) continue;
    const text = line.translateToString(true);
    if (line.isWrapped && out.length) out[out.length - 1] += text; else out.push(text);
  }
  return out.join('\n').replace(/\s+$/, '');
}
const screenOf = t => { const b = t.term.buffer.active; return linesFrom(t, b.viewportY, b.viewportY + t.term.rows - 1); };
const markAt = t => t.term.buffer.active.type === 'normal' ? t.term.registerMarker(0) : null;
function textSince(t, mark) {
  const b = t.term.buffer.active;
  if (b.type !== 'normal' || !mark || mark.line < 0) return screenOf(t); // full screen programs
  return linesFrom(t, mark.line, b.baseY + b.cursorY);
}
const clip = s => s.length <= 12000 ? s : s.slice(0, 3000) + '\n[... middle left out ...]\n' + s.slice(-9000);

// waitOutput waits until the command seems to be finished, then says why it stopped waiting.
async function waitOutput(t, seconds, stop) {
  const start = Date.now(), limit = Math.min(120, Math.max(1, Number(seconds) || 20)) * 1000;
  t.lastOut = 0;
  for (;;) {
    await sleep(120);
    const now = Date.now(), quiet = now - (t.lastOut || start), line = cursorLine(t);
    if (stop.signal.aborted) return '[the user stopped waiting]';
    if (!t.lastOut && quiet > 2000 && /[$#%❯]\s?$/.test(line)) return '[nothing new appeared]';
    if (!t.id) return '[the terminal was disconnected]';
    if (asksPassword(t) && quiet > 400) return '[it asks for a password: only the user may type it, in the terminal. Tell them, then use receive]';
    if (t.lastOut && quiet > 800 && /[$#%❯]\s?$/.test(line)) return '';
    if (t.lastOut && quiet > 2500 && /(\[y\/n\]|\(yes\/no[^)]*\)|[?:])\s*$/i.test(line)) return '[it seems to wait for an answer]';
    if (t.lastOut && quiet > 6000) return '[no new output for a while; if it is still running, use receive]';
    if (now - start > limit) return t.lastOut ? '[still running or waiting; use receive to read more]' : '[nothing new appeared; a command may still be running]';
  }
}

async function readOutput(t, mark, seconds, stop) {
  const note = await waitOutput(t, seconds, stop);
  const text = textSince(t, mark);
  t.readMark?.dispose();
  t.readMark = markAt(t);
  mark?.dispose();
  return clip(text) + (note ? '\n' + note : '');
}

// ───────────── permission ─────────────

const waitingForUser = () => chat.messages.some(m => m.state === 'ask');

function update(m) {
  m.dirty = true;
  chat.draw?.();
  document.getElementById('askai')?.classList.toggle('hasnew', waitingForUser());
}

// permission shows the card's buttons and waits for the user.
function permission(m, stop) {
  if (stop.signal.aborted) return Promise.resolve(false);
  return new Promise(resolve => {
    const answer = yes => {
      stop.signal.removeEventListener('abort', no);
      m.answer = null;
      m.state = yes ? 'run' : stop.signal.aborted ? 'stopped' : 'denied';
      update(m);
      resolve(yes);
    };
    const no = () => answer(false);
    stop.signal.addEventListener('abort', no);
    m.answer = answer;
    m.state = 'ask';
    m.since = Date.now();
    const box = aiPanel();
    if (box?.hidden) { box.hidden = false; drawAI(); toast('The assistant is waiting for your permission.'); }
    update(m);
  });
}

// ───────────── the tools ─────────────

const refused = {output: 'The user did not allow this step.', error: true};
const problem = text => ({output: text, error: true});

function findTab(name, home) {
  if (name) return tabs.find(t => t.title === name) || null;
  return tabs.includes(home) ? home : null;
}

// runTool carries out one request of the assistant and returns what to tell it.
async function runTool(call, m, stop, home) {
  const input = call.input || {};
  const t = findTab(input.terminal, home);
  const where = t ? t.title : input.terminal || 'no terminal';
  m.reason = input.reason ? visible(input.reason) : '';
  try {
    switch (call.name) {
    case 'check': return await toolCheck(m, t, stop);
    case 'sendcmd': return await toolSend(m, t, input, where, stop);
    case 'receive': return await toolReceive(m, t, input, where, stop);
    case 'checkfile': case 'editfile': case 'removefile': return await toolFile(call.name, m, t, input, where, stop);
    }
    m.title = 'Unknown request: ' + visible(call.name);
    m.state = 'failed';
    return problem('There is no such tool.');
  } catch (e) {
    m.state = stop.signal.aborted ? 'stopped' : 'failed';
    m.note = e.message;
    return problem(e.message);
  }
}

function noTab(m, name) {
  m.state = 'failed';
  m.note = 'No open terminal.';
  const open = tabs.map(t => t.title).join(', ');
  return problem(open ? `There is no terminal tab "${name || ''}". Open tabs: ${open}.` : 'No terminal is open. Ask the user to double-click a server to open one.');
}

async function allowed(m, stop, step) {
  const gate = await rpc('agentGate', step);
  if (!gate.ask) { m.state = 'run'; update(m); return gate; }
  return await permission(m, stop) ? gate : null;
}

async function toolCheck(m, t, stop) {
  m.title = t ? 'Look at the terminal ' + t.title : 'Look at the terminals';
  if (!await allowed(m, stop, {tool: 'check'})) return refused;
  const list = tabs.map(x => `- ${x.title} (${x.id ? 'connected, ' + x.state.textContent : 'not connected'})`);
  m.state = 'done';
  if (!list.length) return {output: 'No terminal is open. Ask the user to double-click a server to open one.'};
  const out = 'Open terminal tabs:\n' + list.join('\n') + (t ? `\n\nScreen of ${t.title}:\n${clip(screenOf(t))}` : '');
  m.output = out;
  return {output: out};
}

async function toolSend(m, t, input, where, stop) {
  const command = typeof input.command === 'string' ? input.command : '', key = typeof input.key === 'string' ? input.key : '';
  m.title = key ? `Press ${visible(key)} on ${where}` : `Run on ${where}`;
  m.code = command ? visible(command) : '';
  m.risk = RISKY.test(command);
  if (!t) return noTab(m, input.terminal);
  const blocked = () => {
    if (!t.id) return 'The terminal is not connected.';
    if (asksPassword(t)) return 'The terminal is asking for a password. Only the user may type it: ask them to, then use receive.';
    // Enter, y and n would also run whatever is half typed
    if ((command || key === 'enter' || key === 'y' || key === 'n') && typedSomething(t)) return 'The user has typed something on the command line without running it. Ask them to press Enter or Ctrl+C first.';
    return '';
  };
  let why = blocked();
  if (why) { m.state = 'failed'; m.note = why; return problem(why); }
  const gate = await allowed(m, stop, {tool: 'sendcmd', command, key, atShell: atShell(t)});
  if (!gate) return refused;
  why = blocked(); // the screen may have changed while the question was open
  if (why) { m.state = 'failed'; m.note = why; return problem(why); }
  if (m.since) chat.allowed.add(t); // the user said yes, so reading what follows is fine
  const mark = markAt(t);
  sendKeys(t, command ? command + '\r' : gate.keys);
  const out = await readOutput(t, mark, input.wait_seconds, stop);
  m.state = stop.signal.aborted ? 'stopped' : 'done';
  m.output = out;
  return {output: out || '(nothing appeared)'};
}

async function toolReceive(m, t, input, where, stop) {
  m.title = 'Read more output from ' + where;
  if (!t) return noTab(m, input.terminal);
  if (!await allowed(m, stop, {tool: 'receive', followup: chat.allowed.has(t)})) return refused;
  const mark = t.readMark && t.readMark.line >= 0 ? t.term.registerMarker(t.readMark.line - (t.term.buffer.active.baseY + t.term.buffer.active.cursorY)) : markAt(t);
  const quiet = !t.id;
  const out = quiet ? clip(textSince(t, mark)) + '\n[the terminal is not connected]' : await readOutput(t, mark, input.wait_seconds, stop);
  m.state = stop.signal.aborted ? 'stopped' : 'done';
  m.output = out;
  return {output: out || '(nothing appeared)'};
}

async function toolFile(tool, m, t, input, where, stop) {
  const path = String(input.path || '');
  m.title = {checkfile: 'Read on ', editfile: input.old_text ? 'Change a file on ' : 'Write a file on ', removefile: 'Delete on '}[tool] + where;
  m.path = visible(path);
  if (tool === 'editfile') {
    m.before = input.old_text ? visible(input.old_text) : '';
    m.after = visible(input.new_text);
    m.risk = !!input.overwrite;
  }
  if (tool === 'removefile') m.risk = true;
  if (!t) return noTab(m, input.terminal);
  if (!t.id) { m.state = 'failed'; m.note = 'The terminal is not connected.'; return problem(m.note); }
  if (!await allowed(m, stop, {tool, path})) return refused;
  let approved = !!m.since; // the card was shown and answered with yes
  let seenLink = '';
  const args = () => ({term: t.id, tool, path, old_text: String(input.old_text ?? ''), new_text: String(input.new_text ?? ''),
    overwrite: input.overwrite === true, offset: Number(input.offset) || 0, approved, seenLink});
  let r = await rpc('agentFile', args());
  if (r.ask) { // the path is a link: show where it leads
    m.path = `${visible(path)}, which is a link to ${visible(r.ask)}`;
    if (!await permission(m, stop)) return refused;
    approved = true;
    seenLink = r.ask;
    r = await rpc('agentFile', args());
  }
  m.state = 'done';
  m.undo = r.undo || '';
  if (tool === 'checkfile') m.output = r.output; else m.note = r.output;
  return {output: r.output};
}

async function undo(m) {
  try {
    await rpc('agentUndo', {undo: m.undo});
    m.undo = ''; m.note += '. Undone.';
    chat.history.push({role: 'user', content: `(I undid this change of yours: ${m.path})`}, {role: 'assistant', content: 'Understood, it is as it was before.'});
    update(m);
  } catch (e) { fail(e); }
}

// ───────────── the cards ─────────────

function toolCard(m) {
  const state = STATES[m.state] || '';
  const card = h('div', {class: 'tool is-' + m.state},
    h('div', {class: 'thd'}, h('b', {}, m.title || 'Working'), h('span', {class: 'tst'}, state)),
    m.reason ? h('p', {class: 'why'}, m.reason) : null,
    m.code ? h('pre', {}, m.code) : null,
    m.path ? h('pre', {}, m.path) : null,
    m.before ? h('pre', {class: 'old', 'aria-label': 'Text to be replaced'}, m.before) : null,
    m.after != null && m.after !== '' ? h('pre', {class: 'new', 'aria-label': 'New text'}, m.after) : null,
    m.risk && m.state === 'ask' ? h('p', {class: 'risk'}, 'Check this carefully: it can delete data or change the system.') : null,
    m.note ? h('p', {class: 'tnote'}, m.note) : null);
  if (m.state === 'ask' && m.answer) {
    const yes = btn('Allow', () => { if (Date.now() - m.since > 350) m.answer?.(true); }, 'primary allow');
    card.append(h('div', {class: 'row end'}, btn('Deny', () => m.answer?.(false), 'deny'), yes));
  }
  if (m.output) {
    const d = h('details', {open: !!m.open, ontoggle: () => m.open = d.open}, h('summary', {}, 'Output'), h('pre', {}, m.output));
    card.append(d);
  }
  if (m.undo) card.append(h('div', {class: 'row end'}, btn('Undo this change', () => undo(m), '', 'refresh')));
  return card;
}

// ───────────── the conversation ─────────────

// streamTurn asks for the next answer and fills it in as it arrives.
async function streamTurn(history, answer, stop) {
  const res = await fetch('/ai/chat', {method: 'POST', headers: {'X-Herossh-Token': token}, signal: stop.signal, body: JSON.stringify({messages: history})});
  if (!res.ok) throw new Error('This page is out of date. Open HeroSSH again.');
  const reader = res.body.getReader(), dec = new TextDecoder();
  let buf = '', turn = null, timer = 0;
  const paint = () => { if (!timer) timer = setTimeout(() => { timer = 0; if (chat.messages.includes(answer)) update(answer); }, 60); };
  for (;;) {
    const {done, value} = await reader.read();
    if (done) break;
    buf += dec.decode(value, {stream: true});
    let nl;
    while ((nl = buf.indexOf('\n')) >= 0) {
      const line = JSON.parse(buf.slice(0, nl));
      buf = buf.slice(nl + 1);
      if (line.t) answer.content += line.t;
      if (line.turn) turn = line.turn;
      if (line.error) throw new Error(line.error);
    }
    paint();
  }
  if (!turn) throw new Error('The answer did not arrive completely.');
  return turn;
}

async function sendChat(question) {
  if (chat.busy) return;
  const stop = new AbortController();
  // clearing the chat makes new lists; a run that is stopping keeps to its own
  const history = chat.history, messages = chat.messages;
  chat.busy = stop;
  const home = activeTab?.id ? activeTab : tabs.find(t => t.id) || activeTab;
  let content = question;
  const screen = chat.screen ? screenText() : '';
  if (screen) content += `\n\nText on my terminal screen right now:\n<terminal>\n${screen.slice(-12000)}\n</terminal>`;
  const mine = {role: 'user', content};
  history.push(mine);
  messages.push({role: 'user', content: question});
  let answer;
  const drop = x => { const i = messages.indexOf(x); if (i >= 0) messages.splice(i, 1); };
  try {
    for (let step = 0; ; step++) {
      if (step === AGENT_STEPS) {
        messages.push({role: 'assistant', content: `I paused after ${AGENT_STEPS} steps. Say "continue" to go on.`});
        break;
      }
      answer = {role: 'assistant', content: '', pending: true};
      messages.push(answer);
      drawAI();
      const turn = await streamTurn(history, answer, stop);
      answer.pending = false;
      answer.dirty = true;
      history.push({role: 'assistant', content: answer.content, turn});
      if (!answer.content) drop(answer);
      if (!turn.calls?.length) break;
      const results = [];
      history.push({role: 'tool', results});
      for (const call of turn.calls) {
        const card = {role: 'tool', state: 'run', title: 'Working'};
        messages.push(card);
        drawAI();
        let r;
        if (stop.signal.aborted) { card.title = visible(call.name); card.state = 'stopped'; r = problem('The user stopped here.'); }
        else r = await runTool(call, card, stop, home);
        results.push({id: call.id, output: r.output, error: !!r.error});
        update(card);
      }
      if (stop.signal.aborted) break;
    }
  } catch (e) {
    if (answer) {
      answer.pending = false; answer.dirty = true;
      answer.error = stop.signal.aborted ? 'Stopped.' : e.message;
      if (history.at(-1) === mine && !answer.content) history.pop();
      else if (answer.content) history.push({role: 'assistant', content: answer.content});
    }
  }
  if (chat.busy === stop) chat.busy = null;
  drawAI();
  document.getElementById('askai')?.classList.toggle('hasnew', waitingForUser());
}
