// Text lines (Look tab): the presets, the placeholders and how a line is filled, for the page's sample. The program
// fills the card's lines with the same rules (internal/core/lines.go); internal/core/testdata/lines.json holds the
// cases both must agree on (the page's test runs them through MPRP_LINES.expand).
const MPRP_LINES = (() => {
  const SEP = ' · ';
  const LINE_MAX = 128; // Discord shows up to this many characters a line
  const LINE_CUT = 125; // a longer line is cut to this many characters, then '...' follows
  const COVER = '{title}[ ({year})]';
  const KEYS = ['episodeDetails', 'episodeState', 'movieDetails', 'movieState', 'movieCover'];
  // episode first and second line, film first and second line, film cover text (Standard is the program's own lines;
  // these are what Custom starts from)
  const PRESETS = {
    standard: ['{episodeTitle}', '{seasonName}' + SEP + '{genres}' + SEP + '{rating}', '{year}' + SEP + '{genres}', '{rating}' + SEP + '{director}', COVER],
    short: ['{code}' + SEP + '{episodeTitle}', '', '{year}', '{director}', COVER],
    detailed: ['{code}' + SEP + '{episodeTitle}', '{genres}' + SEP + '{rating}' + SEP + '[on {player}]', '{year}' + SEP + '{genres}' + SEP + '{length}', '{rating}' + SEP + '{director}' + SEP + '[on {player}]', COVER],
  };
  const SAMPLE = {
    episode: { title: 'Sample Show', year: '', genres: 'Drama, Comedy', rating: '★ 8.3', director: '', player: 'VLC media player', length: '45:00', code: 'S01E02', season: '1', episode: '2', episodeTitle: 'Sample Episode', seasonName: '' },
    movie: { title: 'Sample Movie', year: '2020', genres: 'Drama, Comedy', rating: '★ 7.1', director: 'Dir. Sample Name', player: 'VLC media player', length: '1:52:10' },
  };
  const CHIPS = {
    episode: ['title', 'code', 'season', 'episode', 'episodeTitle', 'seasonName', 'genres', 'rating', 'player', 'length'],
    movie: ['title', 'year', 'genres', 'rating', 'director', 'player', 'length'],
  };
  const has = (v, k) => Object.prototype.hasOwnProperty.call(v, k);
  // each known {name} becomes its value (an unknown one stays as typed); a part in [ ] drops out when a placeholder in
  // it is empty; parts between " · " that end up empty go with their separator; trimmed and cut to 128 characters
  function expand(tpl, v) {
    const fill = (s) => s.replace(/\{(\w+)\}/g, (m, k) => (has(v, k) ? v[k] : m));
    let s = String(tpl || '').replace(/\[([^[\]]*)\]/g, (m, inner) => {
      let empty = false;
      inner.replace(/\{(\w+)\}/g, (x, k) => { if (has(v, k) && v[k] === '') empty = true; return x; });
      return empty ? '' : inner;
    });
    s = fill(s).split(SEP).map((p) => p.trim()).filter(Boolean).join(SEP).trim();
    if (s.length > LINE_MAX) s = s.slice(0, LINE_CUT) + '...';
    return s;
  }
  // the placeholders in tpls that v does not know ("" when there are none)
  function unknown(tpls, v) {
    const out = [];
    tpls.forEach((t) => String(t || '').replace(/\{(\w+)\}/g, (m, k) => { if (!has(v, k) && !out.includes(m)) out.push(m); return m; }));
    return out.length ? 'Unknown: ' + out.join(', ') : '';
  }
  return { SEP, COVER, KEYS, PRESETS, SAMPLE, CHIPS, expand, unknown };
})();

(() => {
  const NOTE_CLEAR_MS = 2500; // "Saved" stays this long in the bottom line
  const UNDO_NOTE_MS = 8000; // the line with "Undo" stays this long
  const SAVE_DEBOUNCE_MS = 1000; // a text change is saved this long after the last key
  const SEARCH_DEBOUNCE_MS = 350; // a search starts this long after the last key
  const DIALOG_WAIT_MS = 300; // how often a waiting task looks whether the open dialog has closed
  const ALIVE_RETRY_MS = 1000; // how often the window asks the program whether it is still there
  const LOG_SCROLL_DELAY_MS = 50; // the opened log scrolls to its end after this
  const POLL_MS = 1000; // the status
  const LOG_POLL_MS = 3000; // the log
  const CONNS_POLL_MS = 5000; // the connections
  const SIGNIN_REFRESH_MS = 2000; // a sign-in that waits asks again after this
  const SIGNIN_RETRY_MS = 4000; // and after a failed answer, this
  const HELP_LONG_CHARS = 110; // a setting's help longer than this shows only its first sentence
  // The page gets its token when it is opened with a one-time code. It keeps the token for this window (a reload
  // comes without one) and takes the code, or a token, out of its address.
  let TOKEN = document.querySelector('meta[name="token"]').content;
  try {
    if (TOKEN) { sessionStorage.setItem('token', TOKEN); history.replaceState(null, '', location.pathname); }
    else TOKEN = sessionStorage.getItem('token') || '';
  } catch (_) {}
  const $ = (id) => document.getElementById(id);
  let model = null, queue = Promise.resolve(), queued = 0, clearTimer = null, saving = 0, gone = false, timers = [], running = false;

  async function api(name, body, method) {
    const res = await fetch('/api/' + name, { method: method || (body === undefined ? 'GET' : 'POST'), headers: { 'X-Token': TOKEN, 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) });
    let j = {}; try { j = await res.json(); } catch (_) {}
    if (!res.ok) throw new Error(j.error || ('HTTP ' + res.status));
    return j;
  }
  const el = (tag, props, ...kids) => { const e = Object.assign(document.createElement(tag), props || {}); kids.forEach((k) => e.append(k)); return e; };
  const help = (text) => el('div', { className: 'help', textContent: text });
  // a setting's help: a long one shows its first sentence, the rest behind "More"
  const longHelp = (text) => {
    const m = text.length > HELP_LONG_CHARS && /^(.{20,}?[.:])\s+(\S.*)$/s.exec(text);
    if (!m) return help(text);
    return el('div', { className: 'help' }, document.createTextNode(m[1] + ' '), el('details', {}, el('summary', { textContent: 'More' }), document.createTextNode(m[2])));
  };
  // a switch with its label (and help) on the left
  const switchRow = (label, input, helpText, cls) => el('label', { className: 'line' + (cls ? ' ' + cls : '') }, el('span', { className: 'lbl' }, document.createTextNode(label), ...(helpText ? [cls ? help(helpText) : longHelp(helpText)] : [])), el('span', { className: 'sw' }, input, el('span')));
  // the bottom line: empty at rest, "Saving…" and "Saved" for a moment after a change, errors until the next change
  const note = (text, err) => {
    clearTimeout(clearTimer); $('msg').className = 'msg' + (err ? ' err' : ''); $('msg').textContent = text;
    if (!err) clearTimer = setTimeout(() => { $('msg').textContent = ''; }, NOTE_CLEAR_MS);
  };
  // one change at a time, in order
  const later = (task) => { queued++; const run = async () => { try { await task(); } finally { queued--; } }; queue = queue.then(run, run); };
  // a setting changed while something else is still under way (a sign-in can wait on its server for seconds): say at
  // once that the change was taken, it is saved when its turn comes
  const saveLater = (run) => { if (queued > 0) note('Saving…'); later(run); };
  const readValue = (i) => (i.type === 'checkbox' ? i.checked : i.value);
  const showValue = (i, v) => { if (i.type === 'checkbox') i.checked = !!v; else i.value = v == null ? '' : v; };
  const appValue = (key) => (key === 'autoStart' ? !!model.autoStart : model.app[key]);

  // Texts that differ on macOS and Linux (the page is written for Windows; the program says which system it runs on).
  const OS_TEXT = {
    darwin: {
      players: 'IINA, mpv, VLC, MPC-QT or Kodi', here: 'this Mac', autoStart: 'Start at login', copyKey: 'Cmd+C',
      help: '<b>No player is answering.</b> Open your player and play something. IINA, mpv and VLC need setting up first: the button does it.',
    },
    linux: {
      players: 'VLC, mpv, Celluloid, Haruna, SMPlayer, MPC-QT, Kodi or another video player', here: 'this computer', autoStart: 'Start at login', copyKey: 'Ctrl+C',
      help: '<b>No player is answering.</b> Open VLC, Celluloid, Haruna or another video player and play something; they need no setup. mpv needs a line in mpv.conf: the button adds it.',
    },
  };
  const osText = () => (model && model.os !== 'windows' ? OS_TEXT[model.os === 'darwin' ? 'darwin' : 'linux'] : null);
  const players = () => (osText() ? osText().players : 'MPC-HC, MPC-BE, MPC-QT, mpv, VLC, PotPlayer or Kodi');
  // an in-page dialog (the browser's confirm() and alert() would head the box with this page's address). buttons are
  // [label, class] pairs, the first being the safe choice that has the focus; it resolves to the index of the button
  // pressed, or -1 for Escape or a click outside. body is text or an element. opt.focus is the button that has the
  // focus instead of the first. opt.hold(i) runs when button i is pressed, with the dialog's buttons switched off
  // until it has answered: the dialog closes when it answers true and stays open otherwise.
  let modalCount = 0;
  const modal = (title, body, buttons, wide, opt = {}) => new Promise((resolve) => {
    const prev = document.activeElement;
    let busy = false;
    const pick = async (i) => {
      if (busy) return;
      if (opt.hold) {
        busy = true; btns.forEach((b) => { b.disabled = true; });
        let close = true;
        try { close = await opt.hold(i); } finally { busy = false; btns.forEach((b) => { b.disabled = false; }); }
        if (!close) { btns[opt.focus || 0].focus(); return; }
      }
      done(i);
    };
    const btns = buttons.map(([label, cls], i) => { const b = el('button', { textContent: label, className: cls || '' }); b.onclick = () => pick(i); return b; });
    const content = typeof body === 'string' ? el('p', { textContent: body }) : body;
    const uid = 'dlg' + (++modalCount);
    const box = el('div', { className: 'dlg' + (wide ? ' wide' : '') }, el('h2', { textContent: title, id: uid + '-title' }), content, el('div', { className: 'row' }, ...btns));
    box.setAttribute('role', 'alertdialog'); box.setAttribute('aria-modal', 'true');
    content.id = uid + '-body'; box.setAttribute('aria-labelledby', uid + '-title'); box.setAttribute('aria-describedby', uid + '-body');
    const back = el('div', { className: 'dlg-back' }, box);
    const done = (v) => { document.removeEventListener('keydown', key, true); back.remove(); if (prev && prev.focus) prev.focus(); resolve(v); };
    const key = (e) => {
      if (e.key === 'Escape') { e.preventDefault(); if (!busy) done(-1); }
      else if (e.key === 'Tab') { e.preventDefault(); const i = btns.indexOf(document.activeElement); btns[(i + (e.shiftKey ? btns.length - 1 : 1)) % btns.length].focus(); }
    };
    document.addEventListener('keydown', key, true);
    back.onmousedown = (e) => { if (e.target === back && !busy) done(-1); };
    document.body.append(back);
    btns[opt.focus || 0].focus();
  });
  // resolves once no dialog is open
  const noDialog = async () => { while (document.querySelector('.dlg-back')) await new Promise((r) => setTimeout(r, DIALOG_WAIT_MS)); };
  // a yes/no question (Cancel first); with cancel set to null it is a message with a single button
  const ask = async (title, text, yes, danger, cancel = 'Cancel') => {
    const ok = [yes, danger ? 'danger-fill' : 'primary'];
    if (!cancel) { await modal(title, text, [ok]); return true; }
    return (await modal(title, text, [[cancel], ok])) === 1;
  };

  // the changelog: the newest version's changes, or every version's
  async function showChangelog(all) {
    const log = (model && model.changelog) || [];
    if (!log.length) return;
    const list = all ? log : log.slice(0, 1);
    const box = el('div', { className: 'chg' });
    list.forEach((v) => {
      if (list.length > 1) box.append(el('h3', { textContent: 'Version ' + v.version + ' · ' + v.date }));
      box.append(el('ul', {}, ...v.items.map((t) => el('li', { textContent: t }))));
    });
    const buttons = all || log.length < 2 ? [['Close', 'primary']] : [['Close', 'primary'], ['Earlier versions']];
    if ((await modal(all ? 'Changelog' : "What's new in " + log[0].version, box, buttons, true)) === 1) showChangelog(true);
  }

  // the counts on the Help tab (kept on this computer only)
  const dur = (ms) => { const m = Math.floor(ms / 60000), h = Math.floor(m / 60); return h ? h + ' h ' + (m % 60) + ' min' : m + ' min'; };
  function paintStats(s) {
    if (!s) return;
    const since = new Date(s.since + 'T00:00:00').toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
    const by = Object.entries(s.players || {}).sort((a, b) => b[1] - a[1]).map(([p, n]) => p + ' ' + n).join(', ');
    $('statsText').textContent = s.videos
      ? 'Since ' + since + ': ' + s.videos + (s.videos === 1 ? ' video' : ' videos') + ' shown on Discord, ' + s.matched + ' found in a catalog, ' + dur(s.watchedMs) + ' of playing.' + (by ? ' By player: ' + by + '.' : '')
      : 'Nothing shown on Discord yet (counting since ' + since + ').';
  }
  const autoStartName = () => (osText() ? osText().autoStart : 'Start with Windows');
  function applyOsText() {
    const t = osText();
    if (!t) return;
    $('playerHelpText').innerHTML = t.help;
    $('autoStartLabel').textContent = t.autoStart;
    if (model.tray) { // the macOS app has a menu bar icon
      $('autoStartHelp').textContent = 'Starts in the menu bar, without a window.';
      $('openWindowHelp').textContent = 'Turn off to go straight to the menu bar. Reopen the window from its icon.';
    } else {
      $('autoStartHelp').textContent = 'Starts in the background, without a window.';
      $('openWindowHelp').textContent = 'Turn off to start in the background. Open the app again to show this window.';
    }
  }

  // Every control saves on its own, one at a time and only its own setting: a toggle or a choice as soon as it changes,
  // a text box when it loses focus (or on Enter). A value that is refused goes back to what was saved.
  // "get" reads the control's value and "set" writes a value back into it (used when a value is refused).
  // an object setting (the custom text lines) is the same when its non-empty values are
  const flat = (o) => JSON.stringify(Object.keys(o || {}).sort().filter((k) => o[k] !== '' && o[k] != null).map((k) => [k, o[k]]));
  const isObj = (x) => !!x && typeof x === 'object' && !Array.isArray(x);
  const same = (a, b) => (Array.isArray(a) || Array.isArray(b) ? JSON.stringify([...(a || [])].sort()) === JSON.stringify([...(b || [])].sort())
    : isObj(a) || isObj(b) ? flat(a) === flat(b) : String(a) === String(b == null ? '' : b));
  function saver(scope, key, get, set) {
    return async () => {
      const value = get();
      const saved = scope === 'app' ? appValue(key) : model.values[key];
      if (same(value, saved)) return;
      note('Saving…');
      saving++;
      try {
        const m = await api('save', scope === 'app' ? { app: { [key]: value } } : { settings: { [key]: value } });
        model = m;
        set(scope === 'app' ? appValue(key) : m.values[key]);
        note('Saved');
      } catch (e) {
        set(saved);
        note(e.message, true);
      } finally {
        saving--;
      }
    };
  }
  function autosave(input, scope, key) {
    const run = saver(scope, key, () => readValue(input), (v) => showValue(input, v));
    input.addEventListener('change', () => saveLater(run));
    if (input.tagName === 'INPUT' && input.type !== 'checkbox') input.addEventListener('keydown', (e) => { if (e.key === 'Enter') input.blur(); });
  }

  // One control per setting. sources: a switch per online service (the stored value is the list that is OFF);
  // lines: one entry per line (stored as a list); the rest save through autosave.
  // the visible name of a control: a <label> tied to it by id, and its help text as the description
  const nameOf = (f, input, helpEl) => {
    input.id = 'f-' + f.key;
    if (helpEl) { helpEl.id = 'fh-' + f.key; input.setAttribute('aria-describedby', helpEl.id); }
    return el('label', { className: 'name', htmlFor: input.id, textContent: f.label });
  };
  function fieldFor(f, v) {
    const wrap = el('div', { className: 'field' });
    const helpEl = f.help ? (f.type === 'sources' ? help(f.help) : longHelp(f.help)) : null, h = helpEl ? [helpEl] : [];
    if (f.type === 'sources') {
      const off = new Set(v || []);
      const boxes = f.sources.map((s) => { const cb = el('input', { type: 'checkbox', checked: !off.has(s.id) }); cb.dataset.id = s.id; return cb; });
      const list = el('div', { className: 'sources' }, ...f.sources.map((s, i) => switchRow(s.label, boxes[i], s.used + ' (' + s.host + ')', 'src')));
      const name = el('div', { textContent: f.label, id: 'fl-' + f.key });
      list.setAttribute('role', 'group'); list.setAttribute('aria-labelledby', name.id);
      wrap.append(name, ...h, list);
      const run = saver('settings', f.key, () => boxes.filter((c) => !c.checked).map((c) => c.dataset.id), (ids) => { const o = new Set(ids || []); boxes.forEach((c) => { c.checked = !o.has(c.dataset.id); }); });
      boxes.forEach((c) => c.addEventListener('change', () => saveLater(run)));
      return wrap;
    }
    if (f.type === 'lines') {
      const ta = el('textarea', { value: (v || []).join('\n'), spellcheck: false, placeholder: 'One per line, e.g. Private' });
      ta.dataset.key = f.key;
      wrap.append(nameOf(f, ta, helpEl), el('div', { className: 'ctl' }, ta), ...h);
      const run = saver('settings', f.key, () => ta.value.split(/\r?\n/).map((x) => x.trim()).filter(Boolean), (arr) => { ta.value = (arr || []).join('\n'); });
      ta.addEventListener('change', () => saveLater(run));
      return wrap;
    }
    if (f.type === 'textlines') return customLinesBox(f, v);
    if (f.type === 'fixes') return fixesBox(f);
    let input;
    if (f.type === 'bool') {
      input = el('input', { type: 'checkbox', checked: !!v });
      wrap.append(switchRow(f.label, input, f.help));
    } else if (f.type === 'map') {
      // several lines: the box goes under its name
      input = el('textarea', { value: v || '', spellcheck: false });
      wrap.append(nameOf(f, input, helpEl), el('div', { className: 'ctl' }, input), ...h);
    } else {
      // a choice, a number or a line of text: the name on the left, the control on the right (under it in a narrow row)
      if (f.type === 'choice') { input = el('select'); f.options.forEach(([val, text]) => input.append(new Option(text, val, false, val === v))); }
      else if (f.type === 'int') input = el('input', { type: 'number', value: v, min: f.min, max: f.max });
      else input = el('input', { type: f.type === 'secret' ? 'password' : 'text', value: v || '', spellcheck: false, autocomplete: 'off' });
      wrap.append(el('div', { className: 'line' }, el('div', { className: 'lbl' }, nameOf(f, input, helpEl), ...h), el('div', { className: 'ctl-r' }, input)));
    }
    input.dataset.key = f.key;
    autosave(input, 'settings', f.key);
    return wrap;
  }

  // What the window adds under some group headings (sign-ins, buttons); the settings themselves come from the schema.
  const EXTRAS = {
    'players/Stremio': () => [stremioBox()],
    'players/Jellyfin / Emby': () => [jellyfinBox()],
    'players/On this computer': () => [playerSetupBox()],
    'advanced/Maintenance': () => [maintenanceBox()],
  };

  function renderFields(m) {
    document.querySelectorAll('.panel.dyn').forEach((p) => p.remove());
    for (const sec of m.schema) {
      const d = el('section', { className: 'panel dyn', id: 'p-' + sec.id });
      let group = null;
      const newGroup = (title) => { if (title) d.append(el('h3', { className: 'grp', textContent: title })); group = el('div', { className: 'group' }); d.append(group); };
      // a group that starts closed: reading, not settings
      const newFold = (title) => { group = el('details', { className: 'group fold' }, el('summary', { textContent: title })); d.append(group); };
      for (const f of sec.fields) {
        if (f.type === 'heading') {
          newGroup(f.label);
          const extra = EXTRAS[sec.id + '/' + f.label];
          if (extra) group.append(...extra());
          continue;
        }
        if (!group) newGroup('');
        if (f.key === 'plexAddress') {
          // the sign-in comes first in the Plex group; the address is rarely needed, so it is one click away (open
          // when it has a value)
          group.append(plexBox(), el('div', { className: 'field' }, el('details', { className: 'fold', open: !!m.values[f.key] }, el('summary', { textContent: 'Server address' }), fieldFor(f, m.values[f.key]))));
          continue;
        }
        group.append(fieldFor(f, m.values[f.key]));
      }
      if (sec.id === 'look') textLinesFollow(d);
      if (sec.id === 'privacy') { group.append(coverCacheBox()); dimServices(d); newFold('What else leaves ' + (osText() ? osText().here : 'this PC')); group.append(leavesBox()); newFold('Recent connections'); group.append(connsBox()); }
      d.setAttribute('role', 'tabpanel');
      $('p-help').before(d);
    }
    buildTabs();
  }

  // With "Look up cover art and titles online" off, the list of services below it is dimmed and cannot be changed
  // (it keeps its values).
  function dimServices(panel) {
    const main = panel.querySelector('input[data-key="showArtwork"]'), list = panel.querySelector('.sources');
    if (!main || !list) return;
    const apply = () => {
      list.classList.toggle('off', !main.checked);
      list.querySelectorAll('input').forEach((c) => { c.disabled = !main.checked; });
    };
    apply();
    // queued behind the save of the switch itself, so it also sees a value that was refused and put back
    main.addEventListener('change', () => later(apply));
  }

  // ---- Text lines (Look tab) ----------------------------------------------------------------------------------------
  // Custom's five lines in two groups, each with its placeholders to insert and a sample drawn like the preview. A
  // line saves when it loses focus or after a second's pause in typing, not at each key: each save sends the status.
  let customFields = null; // the custom lines' controls while the Look tab is drawn
  // Custom's two groups: the lines of each, with the placeholder chips and the sample under them
  const CUSTOM_GROUPS = [
    ['episode', 'Episodes', [['episodeDetails', 'First line'], ['episodeState', 'Second line']]],
    ['movie', 'Films', [['movieDetails', 'First line'], ['movieState', 'Second line'], ['movieCover', 'Cover text']]],
  ];
  function customLinesBox(f, v) {
    const L = MPRP_LINES;
    const st = { vals: v || {}, inputs: {}, draws: [], timer: null };
    const wrap = el('div', { className: 'field tl-custom' });
    st.draw = () => st.draws.forEach((d) => d());
    const read = () => { const o = {}; L.KEYS.forEach((k) => { const s = st.inputs[k].value.trim(); if (s) o[k] = s; }); return o; };
    const show = (o) => { L.KEYS.forEach((k) => { st.inputs[k].value = (o && o[k]) || ''; }); st.draw(); };
    const run = saver('settings', f.key, read, show);
    const save = () => { clearTimeout(st.timer); saveLater(run); };
    st.save = save;
    st.soon = () => { st.draw(); clearTimeout(st.timer); st.timer = setTimeout(save, SAVE_DEBOUNCE_MS); };
    for (const [kind, title, lines] of CUSTOM_GROUPS) wrap.append(customGroup(f, st, kind, title, lines));
    wrap.append(help('Parts in [ ] drop out when a value is missing. Discord shows up to 128 characters a line.'));
    customFields = { read, show, save };
    st.draw();
    return wrap;
  }
  // one group's box: its fields, its placeholder chips (they go into the last field used) and its sample
  function customGroup(f, st, kind, title, lines) {
    const L = MPRP_LINES, inputs = st.inputs, vals = st.vals;
    const box = el('div', { className: 'tl-grp' }, el('div', { className: 'tl-h', textContent: title }));
    let target = null; // the field a placeholder goes into: the last one used in this group
    for (const [key, label] of lines) {
      const i = el('input', { type: 'text', value: vals[key] || '', spellcheck: false, autocomplete: 'off' });
      i.id = 'f-' + f.key + '-' + key;
      i.dataset.line = key;
      if (key === 'movieCover') i.placeholder = L.COVER;
      inputs[key] = i;
      if (!target) target = i;
      i.addEventListener('input', st.soon);
      i.addEventListener('change', st.save);
      i.addEventListener('keydown', (e) => { if (e.key === 'Enter') i.blur(); });
      i.addEventListener('focus', () => { target = i; });
      box.append(el('div', { className: 'tl-line' }, el('label', { htmlFor: i.id, textContent: label }), i));
    }
    const chips = el('div', { className: 'tl-chips' });
    chips.setAttribute('role', 'group'); chips.setAttribute('aria-label', title + ': placeholders');
    L.CHIPS[kind].forEach((k) => {
      const b = el('button', { type: 'button', className: 'chip', textContent: '{' + k + '}' });
      b.addEventListener('mousedown', (e) => e.preventDefault()); // the field keeps the focus and the cursor
      b.onclick = () => {
        const t = target, pos = t.selectionStart == null ? t.value.length : t.selectionStart;
        const before = t.value.slice(0, pos), after = t.value.slice(pos);
        const ins = (before.trim() && !before.endsWith(L.SEP) ? L.SEP : '') + '{' + k + '}';
        t.value = before + ins + after;
        t.focus();
        t.selectionStart = t.selectionEnd = (before + ins).length;
        st.soon();
      };
      chips.append(b);
    });
    box.append(chips, ...customSample(st, kind, lines));
    return box;
  }
  // the unknown-placeholder note, the sample drawn like the preview and (films) the cover text; each is drawn again
  // by st.draw at every change
  function customSample(st, kind, lines) {
    const L = MPRP_LINES, inputs = st.inputs;
    const bad = el('div', { className: 'help tl-bad' });
    const l1 = el('div', { className: 'tl-l1' }), l2 = el('div', { className: 'tl-l2' });
    const sample = el('div', { className: 'tl-sample' }, el('div', { className: 'tl-cover' + (kind === 'movie' ? ' film' : '') }),
      el('div', { className: 'pv-text' }, el('div', { className: 'pv-name', textContent: 'Watching ' + L.SAMPLE[kind].title }), l1, l2));
    const coverNote = kind === 'movie' ? el('div', { className: 'help tl-covertext' }) : null;
    st.draws.push(() => {
      const sv = L.SAMPLE[kind], keys = lines.map(([k]) => k);
      l1.textContent = L.expand(inputs[keys[0]].value, sv);
      l2.textContent = L.expand(inputs[keys[1]].value, sv);
      bad.textContent = L.unknown(keys.map((k) => inputs[k].value), sv);
      if (coverNote) coverNote.textContent = 'Shown when you point at the cover: ' + L.expand(inputs.movieCover.value.trim() || L.COVER, sv);
    });
    return [bad, sample, ...(coverNote ? [coverNote] : [])];
  }
  // The Text lines choice: Custom shows its five lines (filled with the lines of the choice that was on before, while
  // they are empty), and "Also show S01E02 in the title line" belongs to Standard only.
  function textLinesFollow(panel) {
    const sel = panel.querySelector('select[data-key="textLines"]'), custom = panel.querySelector('.tl-custom');
    if (!sel || !custom) return;
    const ep = panel.querySelector('input[data-key="episodeInDetails"]'), epField = ep && ep.closest('.field');
    let prev = sel.value === 'custom' ? 'standard' : sel.value;
    const apply = () => {
      custom.classList.toggle('hidden', sel.value !== 'custom');
      if (epField) epField.classList.toggle('hidden', sel.value !== 'standard');
    };
    apply();
    sel.addEventListener('change', () => {
      if (sel.value === 'custom' && customFields && !Object.keys(customFields.read()).length) {
        const p = MPRP_LINES.PRESETS[prev] || MPRP_LINES.PRESETS.standard, o = {};
        MPRP_LINES.KEYS.forEach((k, i) => { if (p[i]) o[k] = p[i]; });
        customFields.show(o);
        customFields.save();
      }
      if (sel.value !== 'custom') prev = sel.value;
      apply();
      later(apply); // after the save: a refused choice is put back
    });
  }

