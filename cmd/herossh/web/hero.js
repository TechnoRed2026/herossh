// HeroSSH window runtime. Config comes from window.HS (injected by Go).
(function () {
  const C = window.HS;
  let size = C.fontSize;
  const term = new Terminal({
    fontFamily: C.font, fontSize: size, cursorBlink: C.blink, cursorStyle: C.cursor,
    scrollback: C.scrollback, lineHeight: C.lineHeight, allowProposedApi: true,
    smoothScrollDuration: 0, macOptionIsMeta: true, drawBoldTextInBrightColors: true,
    rightClickSelectsWord: false, customGlyphs: true, theme: C.theme
  });
  window.term = term;
  const fit = new FitAddon.FitAddon();
  term.loadAddon(fit);
  term.open(document.getElementById('t'));

  // GPU renderer (falls back to DOM if WebGL is unavailable or the context is lost)
  window.hsRenderer = 'dom';
  try {
    if (C.noWebgl) throw 'disabled (HEROSSH_NO_WEBGL)';
    const gl = new WebglAddon.WebglAddon();
    gl.onContextLoss(() => { gl.dispose(); window.hsRenderer = 'dom (context lost)'; });
    term.loadAddon(gl);
    window.hsRenderer = 'webgl';
  } catch (e) { window.hsRenderer = 'dom (' + e + ')'; }
  try { term.loadAddon(new Unicode11Addon.Unicode11Addon()); term.unicode.activeVersion = '11'; } catch (e) {}
  try { term.loadAddon(new WebLinksAddon.WebLinksAddon((ev, url) => { if (ev.ctrlKey || !C.linkCtrl) goOpen(url); })); } catch (e) {}
  const search = new SearchAddon.SearchAddon();
  term.loadAddon(search);

  // output: Go sends one chunk at a time and waits for the ack below, so a flood (cat, build logs)
  // is paced by how fast xterm.js can really parse it instead of piling up in the webview.
  const fromB64 = Uint8Array.fromBase64
    ? b => Uint8Array.fromBase64(b)
    : b => { const s = atob(b), u = new Uint8Array(s.length); for (let i = 0; i < s.length; i++) u[i] = s.charCodeAt(i); return u; };
  window.hsWrite = (seq, b64) => { term.write(fromB64(b64), () => goAck(seq)); };

  // input: first keystroke goes out at once; a burst (mouse motion, fast typing, paste) is merged into
  // one call per ~8 ms. Every call into Go costs a round trip, so this keeps the pipe quiet.
  let inBuf = '', inT = 0;
  function sendIn() {
    inT = 0;
    if (!inBuf) return;
    const d = inBuf; inBuf = '';
    goIn(d);
    inT = setTimeout(sendIn, 8);
  }
  function onIn(d) {
    if (inT) { inBuf += d; return; }
    goIn(d);
    inT = setTimeout(sendIn, 8);
  }
  term.onData(onIn);
  term.onBinary(onIn);
  // OSC 52: apps on the server (opencode, tmux, vim ...) set the local clipboard
  function setClip(t) {
    if (window.goClipSet) { goClipSet(t).then(ok => { if (!ok) navClip(t); }, () => navClip(t)); return; }
    navClip(t);
  }
  function navClip(t) {
    try { navigator.clipboard.writeText(t).catch(() => legacyCopy(t)); } catch (e) { legacyCopy(t); }
  }
  function legacyCopy(t) {
    const a = document.createElement('textarea'); a.value = t; a.style.cssText = 'position:fixed;opacity:0';
    document.body.appendChild(a); a.select(); try { document.execCommand('copy'); } catch (e) {}
    a.remove(); term.focus();
  }
  term.parser.registerOscHandler(52, d => {
    const i = d.indexOf(';'), b64 = d.slice(i + 1);
    if (i < 0 || !b64 || b64 === '?') return true; // clipboard read requests are ignored (privacy)
    try {
      const bin = atob(b64), u = new Uint8Array(bin.length);
      for (let k = 0; k < bin.length; k++) u[k] = bin.charCodeAt(k);
      setClip(new TextDecoder().decode(u));
    } catch (e) {}
    return true;
  });
  term.onTitleChange(s => { document.title = s; goTitle(s); const e = document.getElementById('ttl'); if (e) e.textContent = s; });

  // sizing
  let last = '', rt = 0;
  function doFit() {
    fit.fit();
    const k = term.cols + 'x' + term.rows;
    const d = document.getElementById('dim'); if (d) d.textContent = k;
    if (k !== last) {
      last = k;
      goResize(term.cols, term.rows);
    }
  }
  new ResizeObserver(() => { cancelAnimationFrame(rt); rt = requestAnimationFrame(doFit); }).observe(document.getElementById('t'));

  function setSize(n) {
    size = Math.max(6, Math.min(72, n));
    term.options.fontSize = size; doFit();
    const e = document.getElementById('fsz'); if (e) e.textContent = size + 'px';
  }

  // clipboard + shortcuts
  // The Win32 clipboard (via Go) always works; navigator.clipboard can prompt or fail in WebView2.
  const copy = () => { if (term.hasSelection()) { setClip(term.getSelection()); return true; } return false; };
  const paste = () => {
    const nav = () => navigator.clipboard.readText().then(x => x && term.paste(x)).catch(() => {});
    if (!window.goClipGet) return nav();
    return goClipGet().then(x => { if (x) term.paste(x); }, nav);
  };
  const sbar = document.getElementById('sbar'), sin = document.getElementById('sin');
  function openSearch(v) { sbar.style.display = 'flex'; sin.focus(); sin.select(); }
  function closeSearch() { sbar.style.display = 'none'; search.clearDecorations(); term.focus(); }
  sin.addEventListener('input', () => search.findNext(sin.value, { incremental: true }));
  sin.addEventListener('keydown', e => {
    if (e.key === 'Escape') closeSearch();
    else if (e.key === 'Enter') { e.shiftKey ? search.findPrevious(sin.value) : search.findNext(sin.value); }
  });
  document.getElementById('sprev').onclick = () => search.findPrevious(sin.value);
  document.getElementById('snext').onclick = () => search.findNext(sin.value);
  document.getElementById('sclose').onclick = closeSearch;

  term.attachCustomKeyEventHandler(e => {
    if (e.type !== 'keydown') return true;
    const k = e.key.toLowerCase();
    if (e.ctrlKey && e.shiftKey && k === 'c') { copy(); return false; }
    if (e.ctrlKey && e.shiftKey && k === 'v') { paste(); return false; }
    if (e.ctrlKey && !e.shiftKey && k === 'c' && term.hasSelection()) { copy(); term.clearSelection(); return false; }
    if (e.ctrlKey && e.shiftKey && k === 'f') { openSearch(); return false; }
    if (e.ctrlKey && (k === '=' || k === '+')) { setSize(size + 1); return false; }
    if (e.ctrlKey && k === '-') { setSize(size - 1); return false; }
    if (e.ctrlKey && k === '0') { setSize(C.fontSize); return false; }
    if (e.shiftKey && k === 'insert') { paste(); return false; }
    return true;
  });
  window.addEventListener('wheel', e => { if (e.ctrlKey) { e.preventDefault(); setSize(size + (e.deltaY < 0 ? 1 : -1)); } }, { passive: false });
  if (C.copyOnSelect) {
    let selT = 0; // wait until the drag settles instead of copying on every selection change
    term.onSelectionChange(() => { clearTimeout(selT); selT = setTimeout(() => { if (term.hasSelection()) copy(); }, 200); });
  }
  window.addEventListener('focus', () => term.focus());
  document.addEventListener('contextmenu', e => {
    e.preventDefault();
    if (C.rightClickPaste) { if (term.hasSelection()) { copy(); term.clearSelection(); } else paste(); }
  });

  // Files dropped on the window: without this WebView2 would navigate away from the terminal and
  // show the file. Uploading lives in the manager's file view; say so instead of doing nothing.
  const toast = document.getElementById('toast');
  let toastT = 0;
  function say(msg) {
    if (!toast) return;
    toast.textContent = msg; toast.classList.add('on');
    clearTimeout(toastT); toastT = setTimeout(() => toast.classList.remove('on'), 3200);
  }
  ['dragenter', 'dragover'].forEach(n => window.addEventListener(n, e => {
    e.preventDefault(); if (e.dataTransfer) e.dataTransfer.dropEffect = 'none';
    document.body.classList.add('dropping');
  }));
  ['dragleave', 'dragend'].forEach(n => window.addEventListener(n, e => {
    if (n === 'dragend' || !e.relatedTarget) document.body.classList.remove('dropping');
  }));
  window.addEventListener('drop', e => {
    e.preventDefault(); document.body.classList.remove('dropping');
    if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length)
      say('To upload files: open the manager, press f on this session and drop them there');
  });

  // status clock
  const clk = document.getElementById('clk');
  if (clk) { const t = () => { const d = new Date(); clk.textContent = d.toTimeString().slice(0, 5); }; t(); setInterval(t, 10000); }
  const fs = document.getElementById('fsz'); if (fs) fs.textContent = size + 'px';

  fit.fit(); last = term.cols + 'x' + term.rows;
  const d = document.getElementById('dim'); if (d) d.textContent = last;
  goReady(term.cols, term.rows); term.focus();
  try { goTitle(document.title); } catch (e) {}
  const rd = document.getElementById('rend'); if (rd) rd.textContent = window.hsRenderer;
  if (document.fonts) document.fonts.ready.then(doFit);
})();
