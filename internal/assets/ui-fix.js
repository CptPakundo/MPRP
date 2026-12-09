  // ---- Fix a match (Titles & art, and the preview's "Wrong title or cover?") ----------------------------------------
  let fixList = null, lastMatch = null; // the list while Titles & art is drawn; what plays, as the status says (Status.match)
  const fixesNow = () => (model && Array.isArray(model.values.matchFixes) ? model.values.matchFixes : []);
  const kindName = (k) => (k === 'movie' ? 'Movie' : 'Show');
  const entryLine = (r) => [r.year, kindName(r.kind), r.catalog].filter(Boolean).join(' · ');
  const entryLabel = (r) => r.name + (r.year ? ' (' + r.year + ')' : '') + ' · ' + kindName(r.kind) + ' · ' + r.catalog;
  const signed = (n) => (n > 0 ? '+' + n : String(n));
  const sameFix = (a, b) => !!a.file === !!b.file && a.match.trim().toLowerCase() === b.match.trim().toLowerCase();
  // the list with fx in place of the fix for the same title or file (or added at the end)
  const withFix = (list, fx) => { const i = list.findIndex((x) => sameFix(x, fx)); const out = list.filter((x) => !sameFix(x, fx)); out.splice(i < 0 ? out.length : i, 0, fx); return out; };
  const fixFor = (m) => fixesNow().find((x) => (x.file ? m.file && x.match.toLowerCase() === m.file.toLowerCase() : false))
    || fixesNow().find((x) => !x.file && x.match.trim().toLowerCase() === (m.title || '').trim().toLowerCase());
  // what a fix does, in the list: "Only this file · Your image · Sample Show (2019) · Show · IMDb · episodes +12"
  function fixMeta(fx) {
    const parts = [];
    if (fx.file) parts.push('Only this file');
    if (fx.cover) parts.push('Your image');
    if (fx.entry) parts.push(fx.label || fx.entry);
    else if (fx.search) parts.push('Searched as "' + fx.search + '"');
    if (fx.seasonOffset) parts.push('seasons ' + signed(fx.seasonOffset));
    if (fx.episodeOffset) parts.push('episodes ' + signed(fx.episodeOffset));
    return parts.join(' · ');
  }
  const thumb = (src, cls) => {
    if (!src) return el('span', { className: 'sq' + (cls ? ' ' + cls : '') });
    const i = el('img', { alt: '', src, className: cls || '' });
    i.onerror = () => { i.replaceWith(el('span', { className: 'sq' + (cls ? ' ' + cls : '') })); };
    return i;
  };
  function fixesBox() {
    fixList = el('div', { className: 'fixes', id: 'fixes' });
    drawFixes();
    const add = el('button', { textContent: 'Add a fix' });
    add.onclick = () => openFix({ add: true });
    return el('div', { className: 'field' }, fixList, el('div', { className: 'row actions' }, add, el('span', { className: 'help', textContent: 'A fix applies to every file read as that title, or to one file.' })));
  }
  function drawFixes() {
    if (!fixList) return;
    fixList.textContent = '';
    const list = fixesNow();
    if (!list.length) {
      fixList.append(el('div', { className: 'help fix-empty' }, document.createTextNode('No fixes yet. When the card shows the wrong title or cover, choose '), el('b', { textContent: 'Wrong title or cover?' }), document.createTextNode(' under it.')));
      return;
    }
    list.forEach((fx) => {
      const edit = el('button', { className: 'quiet', textContent: 'Edit' }), rm = el('button', { className: 'quiet', textContent: 'Remove' });
      edit.setAttribute('aria-label', 'Edit the fix for ' + fx.match); rm.setAttribute('aria-label', 'Remove the fix for ' + fx.match);
      edit.onclick = () => openFix({ fix: fx });
      rm.onclick = async () => {
        const before = fixesNow();
        if (await saveFixes(before.filter((x) => !sameFix(x, fx)))) noteUndo('Fix removed.', () => saveFixes(before));
      };
      fixList.append(el('div', { className: 'fix-row' }, thumb(fx.cover || fx.poster),
        el('div', { className: 't' }, el('div', { className: 'n', textContent: fx.match }), el('div', { className: 'help', textContent: fixMeta(fx) })), edit, rm));
    });
  }
  // saves Fix a match's list, in turn like every change, and draws it again; resolves to whether it was saved
  const saveFixes = (next) => new Promise((resolve) => later(async () => {
    note('Saving…');
    saving++;
    try { model = await api('save', { settings: { matchFixes: next } }); note('Saved'); resolve(true); } catch (e) { note(e.message, true); resolve(false); } finally { saving--; drawFixes(); }
  }));
  // a line in the bottom bar with an Undo button, for a few seconds
  function noteUndo(text, undo) {
    clearTimeout(clearTimer);
    const m = $('msg'), b = el('button', { className: 'link', textContent: 'Undo' });
    m.className = 'msg'; m.textContent = '';
    b.onclick = () => { m.textContent = ''; undo(); };
    m.append(document.createTextNode(text + ' '), b);
    clearTimer = setTimeout(() => { m.textContent = ''; }, UNDO_NOTE_MS);
  }
  // a dialog with content of its own (modal() is for a question with buttons). Escape and a click outside close it;
  // Tab stays inside it.
  function sheet(title) {
    const prev = document.activeElement, uid = 'dlg' + (++modalCount);
    const h = el('h2', { textContent: title, id: uid + '-title' }), body = el('div');
    const box = el('div', { className: 'dlg wide sheet' }, h, body);
    box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.setAttribute('aria-labelledby', h.id);
    const back = el('div', { className: 'dlg-back' }, box);
    const top = () => [...document.querySelectorAll('.dlg-back')].pop() === back;
    const close = () => { document.removeEventListener('keydown', key, true); back.remove(); if (prev && prev.focus) prev.focus(); };
    const key = (e) => {
      if (!top()) return;
      if (e.key === 'Escape') { e.preventDefault(); close(); return; }
      if (e.key !== 'Tab') return;
      const all = [...box.querySelectorAll('button, input, select, textarea, summary, li[tabindex]')].filter((x) => !x.disabled && x.getClientRects().length);
      if (!all.length) return;
      const i = all.indexOf(document.activeElement);
      if (e.shiftKey ? i <= 0 : i === all.length - 1) { e.preventDefault(); all[e.shiftKey ? all.length - 1 : 0].focus(); }
    };
    document.addEventListener('keydown', key, true);
    back.onmousedown = (e) => { if (e.target === back) close(); };
    document.body.append(back);
    return { box, h, body, close };
  }
  const boldText = (t) => el('b', { textContent: t }), plainText = (t) => document.createTextNode(t);
  // Fix this match. ctx.match: what plays (Status.match); ctx.fix: a fix to edit; ctx.add: a fix for a title that is not
  // playing. Step 1 searches the catalogs and saves the pick; step 2 (fixedStep) offers the cover and the offsets. The
  // steps share one state object: st.sel the picked row, st.n the number of the last search, st.cats the catalogs that
  // answered, st.timer the typing pause, st.scopeFile the scope radio.
  function openFix(ctx) {
    const playing = ctx.match || null;
    const fix = ctx.fix || (playing ? fixFor(playing) : null) || null;
    const st = { s: sheet('Fix this match'), playing, fix, cats: [], sel: null, n: 0, timer: null, scopeFile: !!(fix && fix.file) };
    const { from, readIn } = fixFromLine(playing, fix);
    st.readIn = readIn;
    st.q = el('input', { type: 'text', spellcheck: false, autocomplete: 'off', value: fixStartTerm(playing, fix) });
    st.q.setAttribute('aria-label', 'Search the catalogs');
    st.qHelp = help('');
    st.res = el('ul', { className: 'res' });
    st.res.setAttribute('role', 'listbox'); st.res.setAttribute('aria-label', 'Results');
    st.use = el('button', { className: 'primary', textContent: 'Use this', disabled: true });
    const cancel = el('button', { className: 'quiet', textContent: 'Cancel' });
    cancel.onclick = st.s.close;
    st.s.body.append(from, st.q, st.qHelp, st.res, el('div', { className: 'foot' }, fixScope(st), cancel, st.use));
    st.nowEntry = playing && playing.nowEntry ? playing.nowEntry : fix && fix.entry ? fix.entry : '';
    const search = fixSearch(st);
    fixUse(st);
    search(true);
    (readIn || st.q).focus();
  }
  // what the search box starts with: the saved search, else the playing title, else the fix's own title
  const fixStartTerm = (playing, fix) => (fix && fix.search) || (playing ? playing.title : fix ? (fix.label ? fix.label.split(' · ')[0].replace(/ \(\d{4}\)$/, '') : fix.match) : '');
  // the "From ..." paragraph; with no file and no fix it holds the typed title's input (returned as readIn)
  function fixFromLine(playing, fix) {
    const from = el('p', { className: 'from' });
    let readIn = null;
    if (playing) {
      const nums = (playing.season ? ', season ' + playing.season : '') + (playing.episode ? ', episode ' + playing.episode : '');
      from.append(plainText('From '), boldText(playing.file || 'this video'), plainText(', read as '), boldText(playing.title), plainText(nums + '. '), plainText(playing.now ? 'Now matched to ' + playing.now + '.' : 'Nothing matched it yet.'));
    } else if (fix) {
      from.append(...(fix.file ? [plainText('For the file '), boldText(fix.match), plainText('.')] : [plainText('For every file read as '), boldText(fix.match), plainText('.')]));
    } else {
      readIn = el('input', { type: 'text', spellcheck: false, autocomplete: 'off', placeholder: 'Sample Show' });
      readIn.id = 'fixRead';
      from.append(el('label', { htmlFor: readIn.id, textContent: 'The title as it is read from the file name (the preview shows it while it plays):' }), readIn);
    }
    return { from, readIn };
  }
  // the scope radio (every file read as the title, or only this file); a spacer when no file plays
  function fixScope(st) {
    const playing = st.playing;
    if (!(playing && playing.file)) return el('span', { className: 'grow' });
    const name = 'scope' + modalCount;
    const r1 = el('input', { type: 'radio', name, checked: !st.scopeFile }), r2 = el('input', { type: 'radio', name, checked: st.scopeFile });
    r1.onchange = () => { st.scopeFile = false; }; r2.onchange = () => { st.scopeFile = true; };
    const scope = el('div', { className: 'scope' }, el('label', {}, r1, el('span', {}, plainText('Every file read as '), boldText(playing.title))), el('label', {}, r2, el('span', {}, plainText('Only this file ('), boldText(playing.file), plainText(')'))));
    scope.setAttribute('role', 'radiogroup'); scope.setAttribute('aria-label', 'Apply the fix to');
    return scope;
  }
  // the result rows: returns render(list, err), which draws the help line, the rows and the "Search as" row
  function fixResults(st) {
    const { res, use, q, qHelp } = st;
    const rows = () => [...res.querySelectorAll('li[role="option"]')];
    const choose = (li, r) => {
      rows().forEach((x) => x.setAttribute('aria-selected', 'false'));
      li.setAttribute('aria-selected', 'true');
      st.sel = r; use.disabled = !!r.now;
    };
    const row = (li, r) => {
      li.setAttribute('role', 'option'); li.setAttribute('aria-selected', 'false'); li.tabIndex = -1;
      li.onclick = () => choose(li, r);
      li.ondblclick = () => { choose(li, r); if (!use.disabled) use.click(); };
      res.append(li);
    };
    return { rows, render(list, err) {
      res.textContent = ''; st.sel = null; use.disabled = true;
      qHelp.textContent = (st.cats.length ? 'Searches ' + st.cats.join(', ').replace(/, ([^,]*)$/, ' and $1') + ' (the catalogs on under Privacy).' : 'All catalogs are off (Privacy).') + (err ? ' ' + err : '');
      const term = q.value.trim();
      if (st.cats.length && term.length >= 2 && !list.length) res.append(el('li', { className: 'wait', textContent: err ? 'No answer.' : 'Nothing found. Try another spelling.' }));
      list.forEach((r) => {
        const now = !!st.nowEntry && r.entry === st.nowEntry;
        row(el('li', {}, thumb(r.poster), el('div', { className: 't' }, el('div', { className: 'n', textContent: r.name }), el('div', { className: 'm', textContent: entryLine(r) })),
          ...(now ? [el('span', { className: 'now', textContent: 'Now' })] : [])), Object.assign({}, r, { now }));
      });
      if (term) row(el('li', { className: 'as' }, el('span', { className: 'sq' }), el('div', { className: 't', textContent: 'Search as "' + term + '" instead (no entry pinned)' })), { search: term });
    } };
  }
  // the search: a pause after typing, each one numbered so that an answer to an older keystroke is dropped, and the arrow
  // keys and Enter in the box. Returns search(first).
  function fixSearch(st) {
    const { q, res, use, s } = st;
    const { rows, render } = fixResults(st);
    async function search(first) {
      clearTimeout(st.timer);
      const term = q.value.trim(), my = ++st.n;
      if (!first && term.length < 2) { render([], ''); return; }
      res.textContent = '';
      res.append(el('li', { className: 'wait', textContent: 'Searching…' }));
      try {
        const r = await api('match-search', { q: term, n: my });
        if (r.n !== my || !s.box.isConnected) return; // an answer to an older keystroke
        st.cats = r.catalogs || [];
        render(r.results || [], r.error || '');
      } catch (e) { if (my === st.n) render([], e.message); }
    }
    q.addEventListener('input', () => { clearTimeout(st.timer); st.timer = setTimeout(() => search(false), SEARCH_DEBOUNCE_MS); });
    q.addEventListener('keydown', (e) => {
      const all = rows(), i = all.findIndex((x) => x.getAttribute('aria-selected') === 'true');
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const to = all[Math.max(0, Math.min(all.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
        if (to) { to.click(); to.scrollIntoView({ block: 'nearest' }); }
      } else if (e.key === 'Enter' && !use.disabled) use.click();
    });
    return search;
  }
  // "Use this": which fix the pick makes (the title or the file, the entry or the search; a re-pick for the same title
  // keeps the cover and the offsets), its place in the list, and its save; then step 2
  function fixUse(st) {
    const { use, readIn, playing, fix } = st;
    use.onclick = async () => {
      const sel = st.sel;
      if (!sel || sel.now) return;
      let match, file = false;
      if (readIn) match = readIn.value.trim();
      else if (playing && playing.file && st.scopeFile) { match = playing.file; file = true; }
      else if (playing) match = playing.title;
      else { match = fix.match; file = !!fix.file; }
      if (!match) { st.qHelp.textContent = 'Type the title as it is read from the file name first.'; readIn.focus(); return; }
      const fx = { match };
      if (file) fx.file = true;
      if (sel.entry) { fx.entry = sel.entry; fx.label = entryLabel(sel); if (sel.poster) fx.poster = sel.poster; } else fx.search = sel.search;
      if (fix && sameFix(fix, fx)) ['cover', 'seasonOffset', 'episodeOffset'].forEach((k) => { if (fix[k]) fx[k] = fix[k]; });
      const before = fixesNow();
      let next = fix && !sameFix(fix, fx) && !playing ? before.filter((x) => !sameFix(x, fix)) : before;
      next = withFix(next, fx);
      use.disabled = true;
      if (await saveFixes(next)) fixedStep(st, fx, before, st.sel); else use.disabled = false;
    };
  }
  // the other catalogs' covers of the picked entry, as images to choose from (cv: the cover controls of step 2)
  function loadCovers(picked, fx, cv) {
    api('match-covers', { name: picked.name, year: picked.year || 0, kind: picked.kind, catalog: picked.catalog, n: 1 }).then((r) => {
      (r.covers || []).forEach((c) => {
        const i = el('img', { alt: 'Cover from ' + c.catalog, src: c.url, title: c.catalog, tabIndex: 0 });
        i.dataset.url = c.url;
        const choose = () => { cv.rCat.checked = false; cv.rOwn.checked = false; cv.pick(c.url); };
        i.onclick = choose;
        i.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); choose(); } };
        i.onerror = () => i.remove();
        cv.picks.push(i); cv.covers.append(i);
      });
      cv.capt.classList.toggle('hidden', !cv.picks.length);
      if (fx.cover) cv.pick(fx.cover);
    }).catch(() => {});
  }
  // step 2: the fix is saved; its cover and its offsets
  function fixedStep(st, fx, before, picked) {
    const { s, playing } = st;
    s.h.textContent = 'Fixed';
    s.body.textContent = '';
    const name = picked.entry ? picked.name : 'Searched as "' + fx.search + '"';
    const head = el('div', { className: 'done-head' }, thumb(fx.cover || fx.poster, 'big'), el('div', {}, el('div', { className: 'n', textContent: name }),
      help(picked.entry ? entryLine(picked) : 'No entry pinned'), help(picked.entry ? 'The card shows it in a moment. Episode titles come from this entry.' : 'The card shows it in a moment.')));
    const group = 'cov' + modalCount;
    const rCat = el('input', { type: 'radio', name: group, checked: !fx.cover, id: group + '-cat' });
    const rOwn = el('input', { type: 'radio', name: group, id: group + '-own' });
    const own = el('input', { type: 'text', value: fx.cover || '', placeholder: 'https://example.com/poster.jpg', spellcheck: false, autocomplete: 'off' });
    own.setAttribute('aria-label', 'Image address');
    const covers = el('div', { className: 'covers' }), capt = help('Covers of this title from the other catalogs on under Privacy:');
    capt.classList.add('hidden');
    const picks = [];
    const pick = (url) => { picks.forEach((x) => x.classList.toggle('sel', x.dataset.url === url)); };
    rCat.onchange = () => pick(''); rOwn.onchange = () => pick('');
    own.addEventListener('focus', () => { rOwn.checked = true; pick(''); });
    if (fx.cover) rOwn.checked = true;
    const bad = el('div', { className: 'help bad hidden' });
    const sOff = el('input', { type: 'number', value: fx.seasonOffset || 0, min: -500, max: 500 }), eOff = el('input', { type: 'number', value: fx.episodeOffset || 0, min: -500, max: 500 });
    sOff.setAttribute('aria-label', 'Season offset'); eOff.setAttribute('aria-label', 'Episode offset');
    const fold = el('details', { className: 'fold', open: !!(fx.seasonOffset || fx.episodeOffset) }, el('summary', { textContent: "Episodes don't line up?" }),
      el('div', { className: 'offs' }, plainText('Season '), sOff, plainText(' episode '), eOff),
      help('Added to the numbers read from the file before the catalogs are asked (0 and 0: no change). Example: a file numbered S01E02 with +12 episodes is looked up as S01E14.'));
    const undo = el('button', { className: 'link', textContent: 'Undo' }), tell = el('button', { className: 'link', textContent: 'Tell the project about this' });
    const done = el('button', { className: 'primary', textContent: 'Done' });
    s.body.append(head,
      el('div', { className: 'opt' }, rCat, el('label', { htmlFor: rCat.id, textContent: picked.entry ? "This entry's cover" : 'The cover the search finds' })),
      capt, covers,
      el('div', { className: 'opt' }, rOwn, el('label', { htmlFor: rOwn.id, textContent: 'An image address' }), own),
      bad, fold, el('div', { className: 'foot' }, undo, el('span', { className: 'help', textContent: '·' }), tell, el('span', { className: 'grow' }), done));
    if (picked.entry) loadCovers(picked, fx, { rCat, rOwn, covers, capt, picks, pick });
    const current = () => {
      const chosen = picks.find((x) => x.classList.contains('sel'));
      const cover = rCat.checked ? '' : rOwn.checked ? own.value.trim() : chosen ? chosen.dataset.url : '';
      const out = Object.assign({}, fx);
      ['cover', 'seasonOffset', 'episodeOffset'].forEach((k) => { delete out[k]; });
      if (cover) out.cover = cover;
      const so = Math.trunc(Number(sOff.value) || 0), eo = Math.trunc(Number(eOff.value) || 0);
      if (so) out.seasonOffset = so;
      if (eo) out.episodeOffset = eo;
      return out;
    };
    undo.onclick = async () => { if (await saveFixes(before)) { s.close(); note('Fix undone.'); } };
    tell.onclick = () => tellProject(current(), playing);
    done.onclick = async () => {
      const out = current();
      if (out.cover && !/^https?:\/\/\S+$/.test(out.cover)) { bad.textContent = 'Enter a web address of an image (starting with https).'; bad.classList.remove('hidden'); own.focus(); return; }
      if (JSON.stringify(out) === JSON.stringify(fx)) { s.close(); return; }
      done.disabled = true;
      if (await saveFixes(withFix(fixesNow(), out))) s.close(); else done.disabled = false;
    };
    done.focus();
  }
  // "Tell the project about this": the report is shown to be looked over, copied, and posted by the user on GitHub's
  // issue form (opened at its plain address: no file name goes into a web address). The program sends nothing.
  async function tellProject(fx, playing) {
    let text = '';
    try {
      text = (await api('match-report', { fix: fx, file: (playing && playing.file) || '', title: (playing && playing.title) || '', season: (playing && playing.season) || 0, episode: (playing && playing.episode) || 0, before: (playing && playing.now) || '' })).text;
    } catch (e) { note(e.message, true); return; }
    const ta = el('textarea', { value: text, spellcheck: false, className: 'report' });
    ta.setAttribute('aria-label', 'Report text');
    const body = el('div', {}, el('p', { textContent: 'If the program should have found this by itself, a report helps it learn the pattern. The program sends nothing: you copy the text, look it over, and post it on GitHub yourself.' }),
      ta, help("Folders, players' addresses and sign-ins are left out. You can edit the text before posting."));
    await modal('Tell the project about this', body, [['Cancel'], ['Copy and open GitHub', 'primary']], true, {
      focus: 1,
      hold: async (i) => {
        if (i !== 1) return true;
        let ok = false;
        try { await navigator.clipboard.writeText(ta.value); ok = true; } catch (_) { ta.focus(); ta.select(); try { ok = document.execCommand('copy'); } catch (_) {} }
        window.open('https://github.com/CptPakundo/MPRP/issues/new/choose', '_blank', 'noopener');
        note(ok ? 'Copied. Paste it into the new issue and look it over before you post it.' : 'Select the text and copy it, then paste it into the new issue.');
        return true;
      },
    });
  }

