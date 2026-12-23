'use strict';

// The AI helper panel: Claude, ChatGPT or a provider of your own.

const PROVIDERS = {
  anthropic: {name: 'Claude', keys: 'https://platform.claude.com/settings/keys', hint: 'sk-ant-...'},
  openai: {name: 'ChatGPT', keys: 'https://platform.openai.com/api-keys', hint: 'sk-...'},
  custom: {name: 'Custom', hint: 'Leave empty if it needs none'},
};
const chat = {messages: [], setup: false, cfg: null, busy: null, screen: false};

function resetAI() {
  chat.busy?.abort();
  Object.assign(chat, {messages: [], setup: false, cfg: null, busy: null, screen: false});
}

const aiPanel = () => document.getElementById('ai');

async function openAI(setup) {
  const box = aiPanel();
  if (!box) return;
  box.hidden = false;
  try { chat.cfg = await rpc('aiGet'); } catch (e) { return fail(e); }
  chat.setup = setup || !chat.cfg.providers[chat.cfg.active].ready;
  drawAI();
}
function toggleAI() {
  const box = aiPanel();
  if (box.hidden) return openAI();
  box.hidden = true;
}
async function askAI(question) {
  await openAI();
  if (chat.setup) return toast('Add an API key first, then ask again.');
  sendChat(question);
}

function drawAI() {
  const box = aiPanel();
  if (!box || box.hidden) return;
  const active = chat.cfg.active, p = chat.cfg.providers[active];
  const head = h('header', {},
    h('b', {}, chat.setup ? 'Set up the helper' : 'Ask AI'),
    chat.setup ? null : h('span', {class: 'model', title: p.model}, `${PROVIDERS[active].name}, ${p.model}`),
    h('span', {class: 'sp'}),
    chat.setup || !chat.messages.length ? null : iconBtn('trash', 'Clear the chat', () => { chat.busy?.abort(); chat.messages = []; drawAI(); }),
    chat.setup ? null : iconBtn('sliders', 'Provider and API key', () => { chat.setup = true; drawAI(); }),
    iconBtn('close', 'Close the panel', () => { box.hidden = true; }));
  box.replaceChildren(head, ...(chat.setup ? setupView() : chatView()));
}

function setupView() {
  let provider = chat.cfg.active;
  const form = h('form', {class: 'aiform'});
  const draw = () => {
    const p = chat.cfg.providers[provider], info = PROVIDERS[provider];
    const key = h('input', {type: 'password', name: 'apikey', autocomplete: 'new-password', placeholder: p.hasKey ? 'Saved. Leave empty to keep it' : info.hint});
    const model = h('input', {type: 'text', name: 'model', value: p.model, placeholder: 'Press Load models, or type a name', spellcheck: false, list: 'models'});
    model.setAttribute('list', 'models');
    const models = h('datalist', {id: 'models'});
    const base = h('input', {type: 'text', name: 'base', value: p.base || '', placeholder: 'https://openrouter.ai/api/v1', spellcheck: false});
    const style = segmented([['openai', 'OpenAI style'], ['anthropic', 'Claude style']], p.format || 'openai', null, 'API style');
    const err = h('div', {class: 'err', role: 'alert'});
    const picks = h('div', {class: 'models'});
    const save = () => rpc('aiSave', {provider, key: key.value, model: model.value, base: base.value, format: style.value});
    const load = async ev => {
      const b = ev.currentTarget;
      err.textContent = ''; b.disabled = true;
      try {
        await save();
        key.value = '';
        chat.cfg = await rpc('aiGet');
        key.placeholder = chat.cfg.providers[provider].hasKey ? 'Saved. Leave empty to keep it' : info.hint;
        const list = await rpc('aiModels', {provider});
        if (!list.length) throw new Error('The provider listed no models. Type the model name yourself.');
        const pick = select([['', `Choose from ${list.length} models`], ...list.map(m => [m, m])], list.includes(model.value) ? model.value : '', {'aria-label': 'Models', name: 'modellist'});
        pick.addEventListener('change', () => { if (pick.value) model.value = pick.value; });
        picks.replaceChildren(pick);
      } catch (e) { err.textContent = e.message; }
      b.disabled = false;
    };
    form.onsubmit = async ev => {
      ev.preventDefault();
      err.textContent = '';
      try {
        if (!model.value.trim()) throw new Error('Choose a model first: press Load models.');
        await save();
        chat.cfg = await rpc('aiGet');
        if (!chat.cfg.providers[provider].ready) throw new Error('Add your API key.');
        chat.setup = false;
        drawAI();
      } catch (e) { err.textContent = e.message; }
    };
    form.replaceChildren(
      segmented(Object.entries(PROVIDERS).map(([id, x]) => [id, x.name]), provider, v => { provider = v; draw(); }, 'Provider'),
      provider === 'custom' ? h('div', {},
        fld('Address', base), h('p', {class: 'note'}, 'For example OpenRouter, DeepSeek (https://api.deepseek.com/v1), or Ollama on this computer (http://localhost:11434/v1).'),
        h('div', {class: 'fld'}, style)) : '',
      fld('API key', key),
      info.keys ? h('p', {class: 'note'}, h('button', {type: 'button', class: 'link', onclick: () => rpc('openURL', {url: info.keys}).catch(fail)}, 'Get a key'), ' from your developer account. Use is billed to that account.') : '',
      fld('Model', model), models,
      h('div', {class: 'row'}, btn('Load models', load), p.hasKey ? btn('Forget key', async () => {
        await rpc('aiSave', {provider, forgetKey: true, model: p.model, base: p.base, format: p.format}).catch(fail);
        chat.cfg = await rpc('aiGet'); draw();
      }, 'quiet danger') : null),
      picks, err,
      h('p', {class: 'note'}, `Your key is encrypted on this computer and sent only to ${provider === 'custom' ? 'the address above' : info.name + "'s API"}. What you type here goes to them too. Server passwords and keys never do.`),
      h('div', {class: 'row end'}, chat.cfg.providers[chat.cfg.active].ready ? btn('Back to chat', () => { chat.setup = false; drawAI(); }, 'quiet') : null,
        h('button', {type: 'submit', class: 'btn primary'}, 'Save and chat')));
  };
  draw();
  return [form];
}

// rich turns an answer into elements: code blocks with buttons, `code` and **bold**. Everything is
// added as text, never as HTML.
function rich(text) {
  const out = [];
  const parts = text.split(/^[ \t]*```([\w-]*)[^\n]*\n?/m);
  // [prose, lang, code, lang, prose, ...]: blocks alternate open and close
  let inCode = false;
  for (let i = 0; i < parts.length; i += 2) {
    const body = parts[i], lang = i ? parts[i - 1] : '';
    if (inCode) out.push(codeBlock(body.replace(/\n$/, ''), lang));
    else if (body.trim()) out.push(h('div', {class: 'prose'}, ...body.trim().split(/(`[^`\n]+`|\*\*[^*\n]+\*\*)/).map(s =>
      /^`.+`$/.test(s) ? h('code', {}, s.slice(1, -1)) : /^\*\*.+\*\*$/.test(s) ? h('b', {}, s.slice(2, -2)) : s)));
    inCode = !inCode;
  }
  return out;
}

const RISKY = /\brm\s+(-\w*\s+)*-\w*[rf]|\brm\s+--(recursive|force)|\bmkfs|\bdd\s+[^\n]*\bof=|>\s*\/dev\/(sd|nvme|vd)|\b(shutdown|reboot|poweroff|halt)\b|\bchmod\s+-R|\bchown\s+-R|(curl|wget)\b[^\n|]*\|\s*(sudo\s+)?(ba)?sh\b|\biptables\s+-F|\bufw\s+(enable|reset)|\bsystemctl\s+(stop|disable|mask)\b|:\(\)\s*\{|\btruncate\b|\bfind\b[^\n]*-delete/;

function codeBlock(code, lang) {
  if (lang === 'herossh-session') {
    try {
      const v = JSON.parse(code);
      const s = {name: String(v.name || ''), host: String(v.host || ''), port: Number(v.port) || 0, user: String(v.user || ''), group: String(v.group || '')};
      if (s.host) return h('div', {class: 'code add'}, h('div', {}, h('b', {}, s.name || s.host), h('small', {}, `${s.user ? s.user + '@' : ''}${s.host}${s.port ? ':' + s.port : ''}`)),
        btn('Review and add', () => editSession(s), 'primary', 'plus'));
    } catch { /* show it as plain code */ }
  }
  const one = !code.includes('\n'), shell = ['', 'sh', 'bash', 'shell', 'zsh', 'console'].includes(lang);
  return h('div', {class: 'code'},
    h('pre', {}, code),
    RISKY.test(code) ? h('p', {class: 'risk'}, 'Check this before running: it can delete data or change the system.') : null,
    h('div', {class: 'row end'},
      btn('Copy', () => navigator.clipboard.writeText(code).then(() => toast('Copied.'), () => toast('Could not copy.', true)), 'quiet', 'copy'),
      shell && one ? btn('Insert into terminal', () => insertCommand(code), '', 'terminal') : null));
}

function chatView() {
  const log = h('div', {class: 'log', 'aria-live': 'polite'});
  const bubble = m => h('div', {class: 'msg ' + m.role + (m.error ? ' bad' : '')}, ...(m.role === 'user' ? [m.content] : m.content ? rich(m.content) : [h('span', {class: 'typing'}, 'Thinking')]),
    m.error ? h('div', {class: 'err'}, m.error) : null);
  if (chat.messages.length) log.append(...chat.messages.map(bubble));
  else log.append(h('div', {class: 'starters'}, h('p', {}, 'Ask about SSH, Linux or this app.'),
    ...['How do I sign in with a key instead of a password?', 'The disk is almost full. How do I find what uses it?', 'How do I add my server here?'].map(q => btn(q, () => sendChat(q), 'starter'))));
  chat.draw = () => {
    const at = log.scrollHeight - log.scrollTop - log.clientHeight < 60;
    if (log.querySelector('.starters')) log.replaceChildren();
    while (log.children.length > chat.messages.length) log.lastChild.remove();
    chat.messages.forEach((m, i) => { if (i >= log.children.length) log.append(bubble(m)); else if (i === chat.messages.length - 1) log.children[i].replaceWith(bubble(m)); });
    if (at) log.scrollTop = log.scrollHeight;
  };
  const input = h('textarea', {rows: 3, placeholder: 'Ask a question', 'aria-label': 'Question', value: chat.draft || '',
    oninput: () => chat.draft = input.value,
    onkeydown: ev => { if (ev.key === 'Enter' && !ev.shiftKey && !ev.isComposing) { ev.preventDefault(); submit(); } }});
  const submit = () => {
    if (chat.busy || !input.value.trim()) return;
    const q = input.value.trim();
    input.value = chat.draft = '';
    sendChat(q);
  };
  const share = h('input', {type: 'checkbox', checked: chat.screen, onchange: e => chat.screen = e.target.checked});
  const sendButton = chat.busy ? btn('Stop', () => chat.busy?.abort(), '', 'stop', {id: 'stop'}) : btn('Send', submit, 'primary', 'send', {id: 'send'});
  chat.setBusy = () => drawAI();
  requestAnimationFrame(() => { log.scrollTop = log.scrollHeight; if (!document.querySelector('.veil')) input.focus(); });
  return [log, h('div', {class: 'ask'}, input, h('div', {class: 'row'},
    tabs.length ? h('label', {class: 'check', title: 'Sends the visible terminal text with your question'}, share, 'Include terminal screen') : null,
    h('span', {class: 'sp'}), sendButton))];
}

// screenText is what the active terminal shows right now.
function screenText() {
  const t = activeTab || tabs[0];
  if (!t) return '';
  const buf = t.term.buffer.active, lines = [];
  for (let y = buf.viewportY; y < buf.viewportY + t.term.rows; y++) lines.push(buf.getLine(y)?.translateToString(true) || '');
  return lines.join('\n').trim();
}

async function sendChat(question) {
  if (chat.busy) return;
  const answer = {role: 'assistant', content: ''};
  const history = chat.messages.filter(m => !m.error && m.content).map(m => ({role: m.role, content: m.content}));
  history.push({role: 'user', content: question});
  chat.messages.push({role: 'user', content: question}, answer);
  const stop = new AbortController();
  chat.busy = stop;
  const screen = chat.screen ? screenText() : '';
  drawAI();
  let timer = 0;
  const paint = () => { if (!timer) timer = setTimeout(() => { timer = 0; if (chat.messages.includes(answer)) chat.draw(); }, 60); };
  try {
    const res = await fetch('/ai/chat', {method: 'POST', headers: {'X-Herossh-Token': token}, signal: stop.signal, body: JSON.stringify({messages: history, screen})});
    if (!res.ok) throw new Error('This page is out of date. Open HeroSSH again.');
    const reader = res.body.getReader(), dec = new TextDecoder();
    let buf = '';
    for (;;) {
      const {done, value} = await reader.read();
      if (done) break;
      buf += dec.decode(value, {stream: true});
      let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = JSON.parse(buf.slice(0, nl));
        buf = buf.slice(nl + 1);
        if (line.t) answer.content += line.t;
        if (line.error) answer.error = line.error;
      }
      paint();
    }
  } catch (e) {
    answer.error = stop.signal.aborted ? 'Stopped.' : e.message;
  }
  clearTimeout(timer);
  if (chat.busy === stop) chat.busy = null;
  drawAI();
}

// every script is loaded: start
refresh().then(() => { if (!S.locked) loadCommands(); }).catch(fail);
// look once for a newer version, after the window has had time to appear
setTimeout(() => { if (S && !upd.check) checkUpdate(); }, 2500);
