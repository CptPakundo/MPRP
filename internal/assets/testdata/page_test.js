'use strict';
// Behaviour tests for the settings page's script (ui.js), run by TestPageBehaviour (assets_test.go) with Node.js:
//   node page_test.js <ui.html> <ui.js> <state.json> <lines.json> [first-run|update]
// With the last argument only the start is checked: the What's new box and the version saved (see below).
// ui.js runs in a small fake DOM built from ui.html, with a stubbed fetch that plays the program's local API. It
// prints one line per check and exits 1 when one fails.
const fs = require('fs');
const vm = require('vm');

const [htmlPath, jsPath, statePath, linesPath, startup] = process.argv.slice(2);

// ---- a small DOM: enough of it for ui.js ------------------------------------------------------------------------
const camel = (s) => s.replace(/-([a-z])/g, (m, c) => c.toUpperCase());
class TextNode {
  constructor(t) { this.nodeType = 3; this.data = String(t); this.parentNode = null; }
  get textContent() { return this.data; }
  set textContent(v) { this.data = String(v); }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
}
class ClassList {
  constructor(el) { this.el = el; }
  get list() { return this.el.className.split(/\s+/).filter(Boolean); }
  contains(c) { return this.list.includes(c); }
  add(...cs) { const l = this.list; cs.forEach((c) => { if (!l.includes(c)) l.push(c); }); this.el.className = l.join(' '); }
  remove(...cs) { this.el.className = this.list.filter((c) => !cs.includes(c)).join(' '); }
  toggle(c, on) { const has = this.contains(c); const want = on === undefined ? !has : !!on; if (want && !has) this.add(c); if (!want && has) this.remove(c); return want; }
}
let doc = null;
class Element {
  constructor(tag) {
    this.nodeType = 1; this.tagName = tag.toUpperCase(); this.childNodes = []; this.parentNode = null;
    this.attrs = {}; this.dataset = {}; this.listeners = {}; this.style = {}; this.className = ''; this.id = '';
    this.classList = new ClassList(this); this.disabled = false; this.checked = false; this.selectionStart = null; this.selectionEnd = null;
    this._value = '';
  }
  get children() { return this.childNodes.filter((n) => n.nodeType === 1); }
  get firstChild() { return this.childNodes[0] || null; }
  get lastChild() { return this.childNodes[this.childNodes.length - 1] || null; }
  get textContent() { return this.childNodes.map((n) => n.textContent).join(''); }
  set textContent(v) { this.childNodes.forEach((n) => { n.parentNode = null; }); this.childNodes = []; if (v !== '' && v != null) this.append(String(v)); }
  set innerHTML(v) { this.textContent = ''; this._html = v; }
  get innerHTML() { return this._html || ''; }
  get value() {
    if (this.tagName === 'SELECT') { const o = this.options.find((x) => x.selected) || this.options[0]; return o ? o.value : ''; }
    return this._value;
  }
  set value(v) {
    if (this.tagName === 'SELECT') { this.options.forEach((o) => { o.selected = o.value === String(v); }); return; }
    this._value = v == null ? '' : String(v);
  }
  get options() { return this.children.filter((c) => c.tagName === 'OPTION'); }
  get isConnected() { let n = this; while (n.parentNode) n = n.parentNode; return n === doc.documentElement; }
  append(...nodes) { nodes.forEach((n) => this.appendChild(typeof n === 'string' ? new TextNode(n) : n)); }
  prepend(...nodes) { nodes.reverse().forEach((n) => { const x = typeof n === 'string' ? new TextNode(n) : n; if (x.parentNode) x.parentNode.removeChild(x); x.parentNode = this; this.childNodes.unshift(x); }); }
  appendChild(n) { if (n.parentNode) n.parentNode.removeChild(n); n.parentNode = this; this.childNodes.push(n); return n; }
  removeChild(n) { const i = this.childNodes.indexOf(n); if (i >= 0) this.childNodes.splice(i, 1); n.parentNode = null; return n; }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
  before(n) { const p = this.parentNode; if (n.parentNode) n.parentNode.removeChild(n); p.childNodes.splice(p.childNodes.indexOf(this), 0, n); n.parentNode = p; }
  replaceWith(n) { const p = this.parentNode; if (!p) return; p.childNodes[p.childNodes.indexOf(this)] = n; n.parentNode = p; this.parentNode = null; }
  replaceChildren(...nodes) { this.textContent = ''; this.append(...nodes); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = String(v); if (k === 'class') this.className = String(v); }
  getAttribute(k) { if (k === 'id') return this.id || null; if (k === 'class') return this.className; return k in this.attrs ? this.attrs[k] : null; }
  hasAttribute(k) { return this.getAttribute(k) !== null; }
  removeAttribute(k) { delete this.attrs[k]; }
  addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); }
  removeEventListener(t, f) { this.listeners[t] = (this.listeners[t] || []).filter((x) => x !== f); }
  dispatch(type, extra) {
    const ev = Object.assign({ type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {} }, extra || {});
    (this.listeners[type] || []).slice().forEach((f) => f.call(this, ev));
    if (typeof this['on' + type] === 'function') this['on' + type](ev);
    return ev;
  }
  click() { if (this.disabled) return; this.dispatch('mousedown'); this.dispatch('click'); }
  focus() { doc.activeElement = this; this.dispatch('focus'); }
  blur() { if (doc.activeElement === this) doc.activeElement = doc.body; this.dispatch('blur'); }
  select() {}
  scrollIntoView() {}
  getClientRects() { return [{}]; }
  closest(sel) { let n = this; while (n && n.nodeType === 1) { if (matches(n, sel)) return n; n = n.parentNode; } return null; }
  matches(sel) { return matches(this, sel); }
  querySelectorAll(sel) { const out = []; walk(this, (n) => { if (n !== this && matches(n, sel, this)) out.push(n); }); return out; }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
}
function walk(n, f) { n.childNodes.forEach((c) => { if (c.nodeType === 1) { f(c); walk(c, f); } }); }
// selectors: groups of compounds (tag, #id, .class, [attr] or [attr="v"]) joined by spaces (descendant)
function parseCompound(s) {
  const c = { tag: null, id: null, cls: [], attrs: [] };
  const re = /([a-zA-Z][\w-]*)|#([\w-]+)|\.([\w-]+)|\[([\w-]+)(?:="([^"]*)")?\]/y;
  for (let i = 0; i < s.length;) {
    re.lastIndex = i;
    const m = re.exec(s);
    if (!m) throw new Error('selector not understood: ' + s);
    if (m[1]) c.tag = m[1].toUpperCase(); else if (m[2]) c.id = m[2]; else if (m[3]) c.cls.push(m[3]); else c.attrs.push([m[4], m[5]]);
    i = re.lastIndex;
  }
  return c;
}
function attrOf(n, k) {
  if (k.startsWith('data-')) return n.dataset[camel(k.slice(5))];
  if (k === 'tabindex') return n.tabIndex == null ? undefined : String(n.tabIndex);
  if (k in n.attrs) return n.attrs[k];
  const p = n[k];
  return p == null || p === '' ? undefined : String(p);
}
function one(n, c) {
  if (c.tag && n.tagName !== c.tag) return false;
  if (c.id && n.id !== c.id) return false;
  if (!c.cls.every((x) => n.classList.contains(x))) return false;
  return c.attrs.every(([k, v]) => { const a = attrOf(n, k); return v === undefined ? a !== undefined : a === v; });
}
function matches(n, sel, scope) {
  return sel.split(',').some((group) => {
    const parts = group.trim().split(/\s+/).map(parseCompound);
    if (!one(n, parts[parts.length - 1])) return false;
    let cur = n.parentNode;
    for (let i = parts.length - 2; i >= 0; i--) {
      while (cur && cur.nodeType === 1 && !one(cur, parts[i])) { if (cur === scope) return false; cur = cur.parentNode; }
      if (!cur || cur.nodeType !== 1) return false;
      cur = cur.parentNode;
    }
    return true;
  });
}

// ui.html as a tree (the page's markup is simple: no unquoted attributes, no inline script)
function build(html) {
  const root = new Element('html');
  const stack = [root];
  const voids = new Set(['meta', 'link', 'img', 'input', 'br', 'hr']);
  const re = /<!--[\s\S]*?-->|<!doctype[^>]*>|<(\/?)([a-zA-Z][\w-]*)((?:\s+[\w:-]+(?:="[^"]*")?)*)\s*\/?>|([^<]+)/gi;
  let m;
  while ((m = re.exec(html))) {
    if (m[4] !== undefined) { if (m[4].trim()) stack[stack.length - 1].append(m[4]); continue; }
    if (!m[2]) continue;
    const tag = m[2].toLowerCase();
    if (m[1]) { if (tag !== 'html') stack.pop(); continue; }
    if (tag === 'html') { continue; }
    const e = new Element(tag);
    const ar = /([\w:-]+)(?:="([^"]*)")?/g;
    let a;
    while ((a = ar.exec(m[3]))) {
      const k = a[1], v = a[2] === undefined ? '' : a[2];
      if (k === 'class') e.className = v;
      else if (k === 'id') e.id = v;
      else if (k.startsWith('data-')) e.dataset[camel(k.slice(5))] = v;
      else if (k === 'type' || k === 'content' || k === 'name' || k === 'src' || k === 'href') { e[k] = v; e.attrs[k] = v; }
      else if (k === 'checked' || k === 'disabled' || k === 'readonly') e[k] = true;
      else e.attrs[k] = v;
    }
    stack[stack.length - 1].appendChild(e);
    if (!voids.has(tag)) stack.push(e);
  }
  return root;
}

const html = fs.readFileSync(htmlPath, 'utf8').replace('__TOKEN__', 'test-token');
const root = build(html);
const docListeners = {};
doc = {
  documentElement: root,
  activeElement: null,
  hidden: false,
  get body() { return root.querySelector('body'); },
  getElementById(id) { let f = null; walk(root, (n) => { if (!f && n.id === id) f = n; }); return f; },
  querySelector: (s) => root.querySelector(s),
  querySelectorAll: (s) => root.querySelectorAll(s),
  createElement: (t) => new Element(t),
  createTextNode: (t) => new TextNode(t),
  addEventListener(t, f) { (docListeners[t] = docListeners[t] || []).push(f); },
  removeEventListener(t, f) { docListeners[t] = (docListeners[t] || []).filter((x) => x !== f); },
  execCommand: () => true,
};
doc.activeElement = doc.body;
const key = (k, extra) => { const ev = Object.assign({ key: k, preventDefault() {}, shiftKey: false }, extra || {}); (docListeners.keydown || []).slice().forEach((f) => f(ev)); };

// ---- the program's API, stubbed ----------------------------------------------------------------------------------
const state = JSON.parse(fs.readFileSync(statePath, 'utf8'));
const calls = [];
let refuseNextSave = null; // the error the next save answers with
let staleSearch = false;   // the next search answers with an older request number
const scripted = {};       // answers a check scripts by call name: an object, a function of the body, or { __error } for a refusal
const opened = [], copied = [];
const SEARCH = [
  { name: 'Sample Show', year: 2019, kind: 'series', catalog: 'IMDb', entry: 'https://www.imdb.com/title/tt0000003/', poster: 'https://img.example/a.jpg' },
  { name: 'The Sample Show', year: 1998, kind: 'series', catalog: 'IMDb', entry: 'https://www.imdb.com/title/tt0000001/' },
  { name: 'Sample Show', year: 2024, kind: 'series', catalog: 'TVmaze', entry: 'https://www.tvmaze.com/shows/43/sample-show' },
];
function answer(status, body) {
  return { ok: status < 400, status, json: async () => JSON.parse(JSON.stringify(body)), body: { getReader: () => ({ read: () => new Promise(() => {}) }) } };
}
async function fakeFetch(url, init) {
  const name = url.replace(/^\/api\//, '');
  const body = init && init.body ? JSON.parse(init.body) : undefined;
  if (name === 'alive') return answer(200, {}); // held open while the program runs: never ends here
  calls.push({ name, body });
  switch (name) {
    case 'state': return answer(200, state);
    case 'status': return answer(200, state.status);
    case 'save': {
      if (refuseNextSave) { const e = refuseNextSave; refuseNextSave = null; return answer(400, { error: e }); }
      Object.assign(state.values, (body && body.settings) || {});
      Object.assign(state.app, (body && body.app) || {});
      return answer(200, state);
    }
    case 'match-search': return answer(200, { n: staleSearch ? body.n - 1 : body.n, results: (body.q || '').length >= 2 ? SEARCH : [], catalogs: ['IMDb', 'TVmaze', 'AniList'] });
    case 'match-covers': return answer(200, { n: body.n, covers: [{ url: 'https://img.example/other.jpg', catalog: 'TVmaze' }] });
    case 'match-report': return answer(200, { text: 'File name: ' + body.file + '\nThe fix: ' + (body.fix.label || body.fix.search) });
    case 'log': return answer(200, { lines: [] });
    case 'connections': return answer(200, { hosts: [] });
    default: {
      if (!(name in scripted)) return answer(200, {});
      const r = typeof scripted[name] === 'function' ? scripted[name](body) : scripted[name];
      return r && r.__error ? answer(400, { error: r.__error }) : answer(200, r);
    }
  }
}

// ---- run ui.js -----------------------------------------------------------------------------------------------------
// The page runs on its own timers (the status poll every second, a waiting sign-in asked again after two seconds).
// The test runs them, and its own waits below, TIME_SCALE times faster: the order of events is the same, the waiting
// is shorter.
const TIME_SCALE = 4;
const scaled = (ms) => Math.max(0, (Number(ms) || 0) / TIME_SCALE);
const fastTimeout = (f, ms, ...a) => setTimeout(f, scaled(ms), ...a);
const fastInterval = (f, ms, ...a) => setInterval(f, scaled(ms), ...a);
const ctx = {
  document: doc, console, fetch: fakeFetch, setTimeout: fastTimeout, clearTimeout, setInterval: fastInterval, clearInterval,
  history: { replaceState() {} }, location: { pathname: '/' },
  sessionStorage: { getItem: () => null, setItem() {} }, localStorage: { getItem: () => null, setItem() {} },
  navigator: { clipboard: { writeText: async (t) => { copied.push(t); } } },
  Option: function Option(text, value, defSel, sel) { const o = new Element('option'); o.textContent = text; o.value = value; o.selected = !!sel; return o; },
};
ctx.window = ctx;
ctx.window.open = (u) => { opened.push(u); };
ctx.window.close = () => {};
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(jsPath, 'utf8'), ctx, { filename: 'ui.js' });

// ---- the checks ----------------------------------------------------------------------------------------------------
let failed = 0;
const check = (ok, what, detail) => { console.log((ok ? 'ok   ' : 'FAIL ') + what + (ok || detail === undefined ? '' : ': ' + JSON.stringify(detail))); if (!ok) failed++; };
const sleep = (ms) => new Promise((r) => fastTimeout(r, ms));
async function until(cond, ms = 2000) { const end = Date.now() + scaled(ms); while (Date.now() < end) { if (cond()) return true; await sleep(20); } return cond(); }
const $ = (id) => doc.getElementById(id);
const field = (sel) => doc.querySelector(sel);
const saves = () => calls.filter((c) => c.name === 'save');
const lastSave = () => saves()[saves().length - 1];
const change = (el, v) => { if (el.type === 'checkbox') el.checked = v; else el.value = v; el.dispatch('change'); };

(async () => {
  // Only the start: a new install (the welcome card shows) notes the version and shows no What's new box; an update
  // (the welcome card was seen) shows the box once and notes the version.
  if (startup) {
    const welcomeShown = await until(() => !$('welcome').classList.contains('hidden'), 1000);
    const wantWelcome = startup === 'first-run';
    await until(() => saves().length > 0, 1000);
    await sleep(300);
    const box = () => doc.querySelector('.dlg-back');
    check(welcomeShown === wantWelcome, startup + ': the welcome card ' + (wantWelcome ? 'shows' : 'stays closed'));
    check(wantWelcome ? !box() : !!box() && box().textContent.includes("What's new in 9.9.9"), startup + ': the What\'s new box ' + (wantWelcome ? 'does not cover the welcome card' : 'shows'), box() && box().textContent);
    check(saves().length === 1 && JSON.stringify(saves()[0].body) === '{"app":{"seenVersion":"0.0.0"}}', startup + ': the version is saved', saves().map((c) => c.body));
    process.exit(failed ? 1 : 0);
  }

  // 1. the shared table of text lines
  const tab = JSON.parse(fs.readFileSync(linesPath, 'utf8'));
  const L = vm.runInContext('MPRP_LINES', ctx);
  let bad = tab.cases.filter((c) => L.expand(c.tpl, tab.values[c.values]) !== c.want);
  check(tab.cases.length >= 10 && !bad.length, 'the page fills text lines as the program does (' + tab.cases.length + ' cases)', bad.map((c) => [c.tpl, L.expand(c.tpl, tab.values[c.values]), c.want]));

  // 2. the page draws itself from the state
  check(await until(() => $('p-look') && $('p-titles')), 'the page draws the settings tabs');

  // 3. the saver: one setting at a time; a refused value goes back, with the error in the bar
  const rich = field('input[data-key="richInfo"]');
  change(rich, false);
  check(await until(() => saves().length === 1), 'a switch saves at once');
  check(JSON.stringify(lastSave().body) === '{"settings":{"richInfo":false}}', 'only that setting is sent', lastSave().body);
  check(await until(() => $('msg').textContent === 'Saved'), 'the bar says Saved', $('msg').textContent);
  refuseNextSave = 'Check every (ms): enter a number from 1000 to 60000';
  const poll = field('input[data-key="pollInterval"]');
  const before = poll.value;
  change(poll, '5');
  check(await until(() => $('msg').classList.contains('err')), 'a refused value shows its error', $('msg').textContent);
  check(poll.value === String(before) && $('msg').textContent.startsWith('Check every'), 'and goes back to what was saved', poll.value);

  // 4. the status sync: a switch made from the tray shows in the window without a save
  const n = saves().length;
  state.status.hideTitle = true;
  check(await until(() => field('input[data-key="hideTitle"]').checked, 2500), 'Hide what I\'m watching follows the status');
  check(saves().length === n, 'without saving anything');
  state.status.hideTitle = false;
  await until(() => !field('input[data-key="hideTitle"]').checked, 2500);

  // 5. Text lines: Custom shows its lines, filled from the choice before, with a sample; a line saves after a pause
  const choice = field('select[data-key="textLines"]'), custom = field('.tl-custom');
  const epRow = field('input[data-key="episodeInDetails"]').closest('.field');
  check(custom.classList.contains('hidden') && !epRow.classList.contains('hidden'), 'Standard: no custom lines, S01E02 switch shown');
  change(choice, 'custom');
  check(await until(() => saves().some((s) => s.body.settings && s.body.settings.customLines)), 'Custom saves the lines it starts with');
  const cl = saves().find((s) => s.body.settings && s.body.settings.customLines).body.settings.customLines;
  check(cl.episodeDetails === '{episodeTitle}' && cl.movieState === '{rating} · {director}' && cl.movieCover === '{title}[ ({year})]', 'filled with Standard\'s lines', cl);
  check(!custom.classList.contains('hidden') && epRow.classList.contains('hidden'), 'Custom shows the lines and hides the S01E02 switch');
  const ep = field('input[data-line="episodeDetails"]');
  check(custom.querySelector('.tl-l1').textContent === 'Sample Episode', 'the sample shows the first line', custom.querySelector('.tl-l1').textContent);
  ep.value = '{code} · {titel}';
  ep.dispatch('input');
  check(custom.querySelector('.tl-l1').textContent === 'S01E02 · {titel}' && custom.querySelector('.tl-bad').textContent === 'Unknown: {titel}', 'the sample follows the typing and names an unknown placeholder', custom.querySelector('.tl-bad').textContent);
  const chip = [...custom.querySelectorAll('button.chip')].find((b) => b.textContent === '{rating}');
  ep.focus();
  chip.click();
  check(ep.value === '{code} · {titel} · {rating}', 'a placeholder goes in with a separator', ep.value);
  const mc = field('input[data-line="movieCover"]'), mcText = mc.value;
  mc.value = ''; mc.dispatch('input');
  check(custom.querySelector('.tl-covertext').textContent === 'Shown when you point at the cover: ' + L.expand(L.COVER, L.SAMPLE.movie), 'an empty cover text shows the default in the sample', custom.querySelector('.tl-covertext').textContent);
  mc.value = mcText; mc.dispatch('input');
  const k = saves().length;
  check(!(await until(() => saves().length > k, 500)), 'no save on each key');
  check(await until(() => saves().length > k, 1500) && lastSave().body.settings.customLines.episodeDetails === '{code} · {titel} · {rating}', 'the line saves after a pause', lastSave().body);
  change(choice, 'short');
  check(await until(() => custom.classList.contains('hidden')), 'another choice hides the custom lines');

  // 6. Fix a match: the list, Remove and Undo
  const rows = () => [...$('fixes').querySelectorAll('.fix-row')];
  check(rows().length === 2, 'the list shows the fixes', rows().length);
  check(rows()[0].querySelector('.help').textContent === 'Sample Show (2019) · Show · IMDb · episodes +12' && rows()[1].querySelector('.help').textContent === 'Only this file · Your image',
    'each says what it does', rows().map((r) => r.querySelector('.help').textContent));
  rows()[1].querySelectorAll('button')[1].click();
  check(await until(() => rows().length === 1), 'Remove takes the row away');
  check(lastSave().body.settings.matchFixes.length === 1, 'and saves the list without it');
  const undo = $('msg').querySelector('button');
  check(!!undo && $('msg').textContent.startsWith('Fix removed.'), 'the bar offers Undo', $('msg').textContent);
  undo.click();
  check(await until(() => rows().length === 2) && lastSave().body.settings.matchFixes.length === 2, 'Undo brings it back');

  // 7. Fix this match from the preview: what plays, the search as you type, the pick, the cover step
  state.status.match = { file: 'sample.show.s01e02.1080p.mkv', title: 'Sample Show', season: 1, episode: 2, now: 'The Sample Show (1998)', nowEntry: 'https://www.imdb.com/title/tt0000001/' };
  await sleep(1300); // the next status poll
  $('fixMatch').click();
  const sheet = () => doc.querySelector('.sheet');
  check(await until(() => sheet()), 'Wrong title or cover? opens Fix this match');
  const from = sheet().querySelector('.from').textContent;
  check(from === 'From sample.show.s01e02.1080p.mkv, read as Sample Show, season 1, episode 2. Now matched to The Sample Show (1998).', 'it says what was read', from);
  const searches = () => calls.filter((c) => c.name === 'match-search');
  check(await until(() => searches().length === 1 && sheet().querySelectorAll('.res li[role="option"]').length === 4), 'it searches the read title at once', searches().map((c) => c.body));
  check(searches()[0].body.q === 'Sample Show', 'with the read title', searches()[0].body);
  const opts = () => [...sheet().querySelectorAll('.res li[role="option"]')];
  check(opts()[1].textContent.endsWith('Now') && opts()[3].textContent === 'Search as "Sample Show" instead (no entry pinned)', 'the current match says Now; the last row searches under the typed name', opts().map((o) => o.textContent));
  check(sheet().querySelector('.help').textContent.startsWith('Searches IMDb, TVmaze and AniList'), 'it names the catalogs it asks', sheet().querySelector('.help').textContent);
  const use = [...sheet().querySelectorAll('button')].find((b) => b.textContent === 'Use this');
  opts()[1].click();
  check(use.disabled, 'the current match cannot be used again');
  const q = sheet().querySelector('input[type="text"]');
  q.value = 'Sa'; q.dispatch('input');
  q.value = 'Sample'; q.dispatch('input');
  await sleep(150);
  check(searches().length === 1, 'no search before the pause');
  check(await until(() => searches().length === 2, 1000) && searches()[1].body.q === 'Sample' && searches()[1].body.n === 2, 'one search after the pause', searches().map((c) => c.body));
  await until(() => opts().length === 4);
  staleSearch = true;
  q.value = 'Sample Sh'; q.dispatch('input');
  await until(() => searches().length === 3, 1000);
  await sleep(100);
  check(opts().length === 0 || sheet().querySelector('.res li.wait'), 'an answer to an older keystroke is dropped', opts().length);
  staleSearch = false;
  q.value = 'Sample Show'; q.dispatch('input');
  check(await until(() => opts().length === 4, 1500), 'the next answer is drawn');
  opts()[2].click();
  check(!use.disabled, 'a pick can be used');
  const scope = sheet().querySelectorAll('.scope input');
  check(scope.length === 2 && scope[0].checked, 'the fix is for every file read as the title by default');
  use.click();
  check(await until(() => sheet() && sheet().querySelector('h2').textContent === 'Fixed'), 'Use this saves and shows Fixed');
  const saved = lastSave().body.settings.matchFixes;
  const fx = saved.find((x) => x.match === 'Sample Show');
  check(!!fx && fx.entry === 'https://www.tvmaze.com/shows/43/sample-show' && fx.label === 'Sample Show (2024) · Show · TVmaze' && fx.episodeOffset === 12 && saved.length === 2,
    'the fix pins the pick and keeps its offset', saved);
  check(await until(() => calls.some((c) => c.name === 'match-covers') && sheet().querySelectorAll('.covers img').length === 1), 'the cover step asks for the other catalogs\' covers');

  // 8. Tell the project: the report is shown, copied, and GitHub's form opens at its plain address
  [...sheet().querySelectorAll('button')].find((b) => b.textContent === 'Tell the project about this').click();
  check(await until(() => doc.querySelector('textarea.report')), 'Tell the project shows the report');
  const rep = calls.find((c) => c.name === 'match-report').body;
  check(rep.file === 'sample.show.s01e02.1080p.mkv' && rep.before === 'The Sample Show (1998)' && rep.fix.entry === fx.entry, 'built from what plays and the fix', rep);
  const reportText = doc.querySelector('textarea.report').value;
  [...doc.querySelectorAll('.dlg button')].find((b) => b.textContent === 'Copy and open GitHub').click();
  check(await until(() => opened.length === 1), 'Copy and open GitHub opens the issue form');
  check(opened[0] === 'https://github.com/CptPakundo/MPRP/issues/new/choose' && copied[0] === reportText && reportText.startsWith('File name: sample.show'), 'at its plain address, with the text copied', [opened, copied]);
  await until(() => !doc.querySelector('textarea.report') || !doc.querySelector('textarea.report').isConnected);

  // 9. Done without a change saves nothing; Escape closes the dialog
  const s9 = saves().length;
  [...sheet().querySelectorAll('button')].find((b) => b.textContent === 'Done').click();
  check(await until(() => !sheet()) && saves().length === s9, 'Done without a change closes without saving');
  $('fixMatch').click();
  await until(() => sheet());
  key('Escape');
  check(await until(() => !sheet()), 'Escape closes Fix this match');

  // 9b. the arrow keys, the scope radio, a double click on a row, Undo on the Fixed step; and the line when nothing matched yet
  $('fixMatch').click();
  check(await until(() => sheet() && opts().length === 4), 'Fix this match opens again');
  const q2 = sheet().querySelector('input[type="text"]'), use2 = [...sheet().querySelectorAll('button')].find((b) => b.textContent === 'Use this');
  const arrow = (k) => q2.dispatch('keydown', { key: k });
  const picked = () => opts().findIndex((o) => o.getAttribute('aria-selected') === 'true');
  arrow('ArrowDown'); arrow('ArrowDown');
  check(picked() === 1 && use2.disabled, 'the arrow keys walk down the rows (the current match cannot be used)', picked());
  arrow('ArrowUp');
  check(picked() === 0 && !use2.disabled, 'and back up', picked());
  const scope2 = sheet().querySelectorAll('.scope input');
  scope2[1].checked = true; scope2[1].dispatch('change');
  opts()[0].dispatch('dblclick');
  check(await until(() => sheet() && sheet().querySelector('h2').textContent === 'Fixed'), 'a double click on a row uses it');
  const fileFix = lastSave().body.settings.matchFixes.find((x) => x.file && x.match === 'sample.show.s01e02.1080p.mkv');
  check(!!fileFix && fileFix.entry === 'https://www.imdb.com/title/tt0000003/', 'with "Only this file" the fix is for the file', lastSave().body.settings.matchFixes);
  [...sheet().querySelectorAll('button')].find((b) => b.textContent === 'Undo').click();
  check(await until(() => !sheet()) && $('msg').textContent === 'Fix undone.', 'Undo on the Fixed step puts the list back and says so', $('msg').textContent);
  state.status.match.now = '';
  await sleep(1300); // the next status poll
  $('fixMatch').click();
  await until(() => sheet());
  check(sheet().querySelector('.from').textContent === 'From sample.show.s01e02.1080p.mkv, read as Sample Show, season 1, episode 2. Nothing matched it yet.', 'a title with no match yet says so', sheet().querySelector('.from').textContent);
  key('Escape');
  await until(() => !sheet());
  // the first search runs even for a start term too short to search for by typing
  state.status.match = { file: 'x.mkv', title: 'X', season: 0, episode: 0, now: '' };
  await sleep(1300); // the next status poll
  const s0 = searches().length;
  $('fixMatch').click();
  check(await until(() => sheet() && searches().length === s0 + 1) && searches()[s0].body.q === 'X', 'a one-character start term is still searched once at the start', searches().slice(s0).map((c) => c.body));
  const q3 = sheet().querySelector('input[type="text"]');
  q3.value = 'Y'; q3.dispatch('input');
  await sleep(700);
  check(searches().length === s0 + 1, 'typing a one-character term sends no search', searches().length - s0);
  key('Escape');
  await until(() => !sheet());

  // 10. About (Help tab): the version the program reports, and links to the project's own pages only
  check($('aboutVer').textContent === 'Version ' + state.version, 'About shows the version', $('aboutVer').textContent);
  const aboutLinks = $('p-help').querySelectorAll('.about a').map((a) => a.attrs.href);
  check(aboutLinks.length >= 4 && aboutLinks.every((u) => u.startsWith('https://github.com/')) && aboutLinks.includes('https://github.com/CptPakundo/MPRP'),
    'About links to the project page, the licence and the credit', aboutLinks);

  // 11. The sign-in boxes on the Players tab (Plex, Stremio, Jellyfin / Emby): the program keeps the sign-in, the page
  // asks for it with the scripted answers below and draws what comes back
  const players = () => $('p-players'); // drawn again by redraw: look it up each time
  const hid = (e) => e.classList.contains('hidden');
  const callsOf = (name) => calls.filter((c) => c.name === name);
  const lastCall = (name) => { const l = callsOf(name); return l[l.length - 1]; };
  const boxWith = (text) => [...players().querySelectorAll('.field')].find((f) => [...f.querySelectorAll('button')].some((b) => b.textContent === text));
  const dlgOf = (title) => { const h = doc.querySelector('.dlg h2'); return h && h.textContent === title ? doc.querySelector('.dlg') : null; };
  const dlgPress = (text) => [...doc.querySelectorAll('.dlg button')].find((b) => b.textContent === text).click();
  const inputOf = (root, label) => root.querySelectorAll('input').find((i) => i.attrs['aria-label'] === label);
  const redraw = async () => { // the window draws all its boxes again (what a player setup that changed settings does)
    const old = players().querySelector('.actions');
    scripted['player-setup'] = { ok: true, settingsChanged: true, message: 'Done.' };
    $('enableWeb').click();
    return until(() => players().querySelector('.actions') !== old && !old.isConnected);
  };

  // Plex: a button, the wait for approval, the signed-in line with the server list, sign out
  const plex = boxWith('Sign in to Plex');
  check(!!plex, 'Plex: the box asks to sign in');
  const [plexIn, plexAgain, plexOut] = plex.querySelector('.actions').children, plexText = plex.children[0], plexErr = plex.children[1], plexSel = plex.querySelector('select');
  check(plexText.textContent.startsWith('Shows what you play on Plex on any device.') && hid(plexOut) && hid(plexAgain) && hid(plexSel), 'Plex signed out: the intro, no Sign out, no server list');
  scripted['plex-signin'] = () => { scripted.plex = { waiting: true, url: 'https://plex.example/auth/1' }; return scripted.plex; };
  plexIn.click();
  check(await until(() => plexIn.textContent === 'Cancel') && callsOf('plex-signin').length === 1, 'Plex: Sign in sends plex-signin and the button becomes Cancel');
  check(plexText.textContent === 'Approve the sign-in on the page that opened in your browser.' && !hid(plexAgain) && hid(plexOut), 'Plex waiting: the approve text, and Open the sign-in page again', plexText.textContent);
  plexAgain.click();
  check(opened[opened.length - 1] === 'https://plex.example/auth/1', 'Plex: the sign-in page opens again', opened);
  scripted['plex-cancel'] = () => { scripted.plex = {}; return scripted.plex; };
  plexIn.click();
  check(await until(() => callsOf('plex-cancel').length === 1 && plexIn.textContent === 'Sign in to Plex' && hid(plexAgain)), 'Plex: Cancel while waiting sends plex-cancel and the box asks to sign in again');
  plexIn.click();
  check(await until(() => callsOf('plex-signin').length === 2 && plexIn.textContent === 'Cancel'), 'Plex: and signing in again waits again');
  scripted.plex = { signedIn: true, user: 'U', server: 's1', serverName: 'Sample Server' }; // approved: the next refresh sees it
  scripted['plex-servers'] = { servers: [{ id: 's1', name: 'Sample Server', owned: true }, { id: 's2', name: 'Other Server', owned: false }] };
  check(await until(() => plexText.textContent === 'Signed in as U. Server:', 4000), 'Plex: the next refresh shows Signed in as U. Server:', plexText.textContent);
  check(await until(() => plexSel.options.length === 2) && !hid(plexOut) && hid(plexIn) && !hid(plexSel), 'Plex signed in: the server list is filled, Sign out is shown');
  check(plexSel.options.map((o) => o.textContent).join('|') === 'Sample Server|Other Server (shared with you)' && plexSel.value === 's1', 'with the server in use chosen', plexSel.options.map((o) => o.textContent));
  scripted['plex-server'] = () => { scripted.plex = { signedIn: true, user: 'U', server: 's2', serverName: 'Other Server' }; return scripted.plex; };
  change(plexSel, 's2');
  check(await until(() => callsOf('plex-server').length === 1) && JSON.stringify(lastCall('plex-server').body) === '{"id":"s2"}', 'Plex: a change of server sends plex-server with the id', lastCall('plex-server'));
  plexOut.click();
  check(await until(() => dlgOf('Sign out of Plex?')), 'Plex: Sign out asks Sign out of Plex?');
  scripted['plex-signout'] = () => { scripted.plex = {}; return scripted.plex; };
  dlgPress('Sign out');
  check(await until(() => callsOf('plex-signout').length === 1) && await until(() => plexIn.textContent === 'Sign in to Plex' && hid(plexOut)), 'Plex: it signs out and the box asks to sign in again');
  scripted['plex-signin'] = { __error: 'Plex did not answer.' };
  plexIn.click();
  check(await until(() => plexErr.textContent === 'Plex did not answer.' && !hid(plexErr)), 'Plex: a refused call shows its error', plexErr.textContent);
  check(!plexIn.disabled && !plexOut.disabled && plexIn.textContent === 'Sign in to Plex', 'and the buttons come back');

  // Stremio: the same, without the server
  const strem = boxWith('Sign in to Stremio');
  check(!!strem, 'Stremio: the box asks to sign in');
  const [stIn, stAgain, stOut] = strem.querySelector('.actions').children, stText = strem.children[0], stErr = strem.children[1];
  check(stText.textContent.startsWith('Shows what you watch in Stremio on any device.') && hid(stOut) && hid(stAgain) && !strem.querySelector('select'), 'Stremio signed out: the intro, no Sign out, no server list');
  scripted['stremio-signin'] = () => { scripted.stremio = { waiting: true, url: 'https://stremio.example/auth/1' }; return scripted.stremio; };
  stIn.click();
  check(await until(() => stIn.textContent === 'Cancel') && callsOf('stremio-signin').length === 1, 'Stremio: Sign in sends stremio-signin and the button becomes Cancel');
  check(stText.textContent === 'Approve the sign-in on the page that opened in your browser.' && !hid(stAgain), 'Stremio waiting: the approve text, and Open the sign-in page again', stText.textContent);
  scripted.stremio = { signedIn: true };
  check(await until(() => stText.textContent === 'Signed in. Pausing takes the status down; it comes back when you resume.', 4000) && !hid(stOut) && hid(stIn), 'Stremio: the next refresh shows it signed in', stText.textContent);
  stOut.click();
  check(await until(() => dlgOf('Sign out of Stremio?')), 'Stremio: Sign out asks Sign out of Stremio?');
  scripted['stremio-signout'] = () => { scripted.stremio = {}; return scripted.stremio; };
  dlgPress('Sign out');
  check(await until(() => callsOf('stremio-signout').length === 1) && await until(() => stIn.textContent === 'Sign in to Stremio' && hid(stOut)), 'Stremio: it signs out');
  scripted['stremio-signin'] = { __error: 'Stremio did not answer.' };
  stIn.click();
  check(await until(() => stErr.textContent === 'Stremio did not answer.' && !hid(stErr)) && !stIn.disabled && !stOut.disabled, 'Stremio: a refused call shows its error, and the buttons come back', stErr.textContent);

  // Jellyfin / Emby: the address, the Quick Connect code, the password form, sign out
  const jf = boxWith('Sign in to Jellyfin / Emby');
  check(!!jf, 'Jellyfin: the box asks for the address');
  const [jfIn, jfPw, jfCancel, jfOut] = jf.querySelector('.actions').children, jfText = jf.children[0], jfCode = jf.querySelector('.jf-code'), jfPwRow = jf.querySelector('.jf-pw');
  const jfAddr = inputOf(jf, 'Server address'), jfUser = inputOf(jfPwRow, 'User name'), jfPass = inputOf(jfPwRow, 'Password');
  check(!hid(jfAddr.parentNode) && hid(jfPwRow) && hid(jfCode) && hid(jfOut) && hid(jfPw) && hid(jfCancel), 'Jellyfin signed out: only the address form and Sign in');
  jfAddr.value = 'http://media.example:8096';
  scripted['jellyfin-signin'] = () => { scripted.jellyfin = { waiting: true, code: '123456', address: 'http://media.example:8096' }; return scripted.jellyfin; };
  jfIn.click();
  check(await until(() => callsOf('jellyfin-signin').length === 1) && JSON.stringify(lastCall('jellyfin-signin').body) === '{"address":"http://media.example:8096"}', 'Jellyfin: Sign in sends jellyfin-signin with the address', lastCall('jellyfin-signin'));
  check(await until(() => !hid(jfCode)) && jfCode.textContent === '123456' && jfText.textContent === 'Enter this code in Jellyfin: your profile > Quick Connect.' && !hid(jfPw) && !hid(jfCancel) && hid(jfAddr.parentNode),
    'Jellyfin waiting: the code, and Use a password instead', [jfCode.textContent, jfText.textContent]);
  scripted['jellyfin-cancel'] = () => { scripted.jellyfin = {}; return scripted.jellyfin; };
  const wait = async () => { jfIn.click(); return until(() => !hid(jfCode) && !hid(jfCancel)); };
  jfCancel.click(); // Cancel while the code waits
  check(await until(() => callsOf('jellyfin-cancel').length === 1 && !hid(jfAddr.parentNode) && hid(jfCode)) && JSON.stringify(lastCall('jellyfin-cancel').body) === '{}', 'Jellyfin: Cancel while waiting for the code sends jellyfin-cancel and the address form is back', lastCall('jellyfin-cancel'));
  check(await wait(), 'Jellyfin: and signing in again waits again');
  jfPw.click();
  check(await until(() => callsOf('jellyfin-cancel').length === 2), 'Jellyfin: Use a password instead sends jellyfin-cancel');
  check(await until(() => !hid(jfPwRow)) && hid(jfAddr.parentNode) && hid(jfCode) && jfIn.textContent === 'Sign in' && !hid(jfCancel) && hid(jfPw), 'then shows the password form', jfText.textContent);
  jfCancel.click(); // Cancel on the password form
  check(await until(() => callsOf('jellyfin-cancel').length === 3 && !hid(jfAddr.parentNode) && hid(jfPwRow)) && JSON.stringify(lastCall('jellyfin-cancel').body) === '{}', 'Jellyfin: Cancel on the password form sends jellyfin-cancel and the address form is back', lastCall('jellyfin-cancel'));
  check(await wait(), 'Jellyfin: signing in waits once more');
  jfPw.click();
  check(await until(() => callsOf('jellyfin-cancel').length === 4 && !hid(jfPwRow)), 'Jellyfin: and Use a password instead shows the password form again');
  jfUser.value = 'U'; jfPass.value = 'sample-password';
  scripted['jellyfin-password'] = () => { scripted.jellyfin = { signedIn: true, user: 'U', server: 'S', product: 'Jellyfin', address: 'http://media.example:8096' }; return scripted.jellyfin; };
  jfIn.click();
  check(await until(() => callsOf('jellyfin-password').length === 1) && JSON.stringify(lastCall('jellyfin-password').body) === '{"address":"http://media.example:8096","user":"U","password":"sample-password"}',
    'Jellyfin: Sign in sends jellyfin-password with the kept address, the user and the password', lastCall('jellyfin-password'));
  check(await until(() => jfText.textContent === 'Signed in as U on "S" (Jellyfin).') && jfPass.value === '' && !hid(jfOut) && hid(jfIn), 'Jellyfin signed in: the line names the server, and the password field is empty', [jfText.textContent, jfPass.value]);
  jfOut.click();
  check(await until(() => dlgOf('Sign out of Jellyfin?')), 'Jellyfin: Sign out asks Sign out of Jellyfin?');
  scripted['jellyfin-signout'] = () => { scripted.jellyfin = {}; return scripted.jellyfin; };
  dlgPress('Sign out');
  check(await until(() => callsOf('jellyfin-signout').length === 1) && await until(() => jfIn.textContent === 'Sign in to Jellyfin / Emby' && hid(jfOut)), 'Jellyfin: it signs out');
  scripted['jellyfin-signin'] = { __error: 'No server there.' };
  const jfErr = jf.children[1];
  jfPass.value = 'left-over';
  jfIn.click();
  check(await until(() => jfErr.textContent === 'No server there.' && !hid(jfErr)) && !jfIn.disabled && !jfOut.disabled && !jfCancel.disabled && !jfPw.disabled && jfPass.value === '', 'Jellyfin: a refused call shows its error, the buttons come back, the password is cleared', [jfErr.textContent, jfPass.value]);
  // while a call runs the error line is cleared and every button is off (the box shows the previous error until then)
  let jfDuring = null;
  scripted['jellyfin-signin'] = () => { jfDuring = [hid(jfErr), jfIn.disabled, jfOut.disabled, jfCancel.disabled, jfPw.disabled].join(); return {}; };
  jfIn.click();
  check(await until(() => jfDuring !== null) && jfDuring === 'true,true,true,true,true', 'Jellyfin: while a call runs the error line is cleared and all four buttons are off', jfDuring);
  // Emby answers with password: true from the start: the box opens on the password form, and signing out names Emby
  scripted.jellyfin = { password: true, address: 'http://emby.example:8096/emby', product: 'Emby' };
  check(await redraw(), 'the window draws its boxes again');
  const emby = players().querySelector('.jf-pw').parentNode, embyPw = emby.querySelector('.jf-pw');
  check(await until(() => !hid(embyPw)) && hid(inputOf(emby, 'Server address').parentNode) && emby.querySelector('.actions').children[0].textContent === 'Sign in'
    && emby.children[0].textContent === 'Sign in to your server (Emby) with your user name and password. The password goes to your server once and is not kept.', 'Emby (password from the start): the box opens on the password form', emby.children[0].textContent);
  scripted['jellyfin-password'] = () => { scripted.jellyfin = { signedIn: true, user: 'E', server: 'S2', product: 'Emby' }; return scripted.jellyfin; };
  inputOf(emby, 'Password').value = 'sample-password';
  emby.querySelector('.actions').children[0].click();
  check(await until(() => emby.children[0].textContent === 'Signed in as E on "S2" (Emby).'), 'Emby: signed in names the product', emby.children[0].textContent);
  emby.querySelector('.actions').children[3].click();
  check(await until(() => dlgOf('Sign out of Emby?')), 'Emby: Sign out asks Sign out of Emby?');
  key('Escape');
  check(await until(() => !doc.querySelector('.dlg')), 'and Escape leaves it signed in', callsOf('jellyfin-signout').length);

  // 12. The update dialog: a newer version found by the program is offered once; the banner brings it back
  const dlgs = () => doc.querySelectorAll('.dlg-back').length;
  state.status.update = { newer: true, latest: '9.9.9', current: '0.0.0', canInstall: true, notes: '- A sample change', page: 'https://github.com/CptPakundo/MPRP/releases/tag/v9.9.9', url: 'https://example.invalid/MPRP.exe' };
  check(await until(() => dlgOf('MPRP 9.9.9 is available'), 3000), 'a newer version found by the program opens its dialog by itself');
  check([...doc.querySelectorAll('.dlg .row button')].map((b) => b.textContent).join('|') === 'Not now|Update now' && doc.querySelector('.dlg').textContent.includes('You have 0.0.0.') && doc.querySelector('.dlg .chg li').textContent === 'A sample change',
    'it says what is new and offers Not now and Update now', doc.querySelector('.dlg').textContent);
  dlgPress('Not now');
  check(await until(() => !dlgs()), 'Not now closes it');
  await sleep(2300); // two more status polls
  check(!dlgs(), 'it does not come up again by itself for the same version');
  check(!hid($('updBanner')) && $('updBannerText').textContent === 'MPRP 9.9.9 is available.', 'the banner offers it', $('updBannerText').textContent);
  $('updBannerBtn').click();
  check(await until(() => dlgOf('MPRP 9.9.9 is available')), 'the banner brings the dialog back');
  scripted['update-install'] = {};
  dlgPress('Update now');
  check(await until(() => callsOf('update-install').length === 1) && await until(() => doc.querySelector('.dlg p').textContent === 'Downloading… MPRP restarts by itself.'), 'Update now sends update-install and says it downloads', doc.querySelector('.dlg').textContent);

  console.log(failed ? failed + ' failed' : 'all passed');
  process.exit(failed ? 1 : 0);
})().catch((e) => { console.log('FAIL the test itself: ' + (e && e.stack || e)); process.exit(1); });
