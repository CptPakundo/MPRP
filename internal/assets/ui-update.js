  // Release notes as GitHub writes them (Markdown), shown with their paragraphs, bullet points, bold and code. Built
  // from text nodes only, so nothing in the notes can act as HTML.
  function notesOf(md) {
    const box = el('div', { className: 'notes' });
    const inline = (text) => {
      const out = el('span');
      text.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1').split(/(\*\*[^*]+\*\*|`[^`]+`)/).forEach((part) => {
        if (/^\*\*[^*]+\*\*$/.test(part)) out.append(el('b', { textContent: part.slice(2, -2) }));
        else if (/^`[^`]+`$/.test(part)) out.append(el('code', { textContent: part.slice(1, -1) }));
        else if (part) out.append(document.createTextNode(part));
      });
      return out;
    };
    let list = null, para = null;
    for (const raw of String(md || '').replace(/\r\n/g, '\n').split('\n')) {
      const line = raw.trim();
      const item = /^[-*] +(.*)$/.exec(line);
      if (!line) { list = para = null; continue; }
      if (item) {
        if (!list) { list = el('ul'); box.append(list); para = null; }
        list.append(el('li', {}, inline(item[1])));
        continue;
      }
      const head = /^#{1,6} +(.*)$/.exec(line);
      if (head) { list = para = null; box.append(el('p', {}, el('b', { textContent: head[1] }))); continue; }
      if (list && /^\s{2,}/.test(raw)) { list.lastChild.append(document.createTextNode(' '), inline(line)); continue; }
      list = null;
      if (!para) { para = el('p'); box.append(para); } else para.append(document.createTextNode(' '));
      para.append(inline(line));
    }
    return box;
  }
  function setNotes(md) { const n = $('updNotes'); n.textContent = ''; if (md) n.append(notesOf(md)); }
  // A newer version: shown once per version, whether the window found it (Check now) or the program did by itself
  // (as it starts, then every six hours) while the window is open.
  let updShown = '';
  function showUpdate(u, explain) {
    if (!u || !u.newer) return;
    updShown = u.latest;
    $('updText').textContent = 'Version ' + u.latest + ' is available (you have ' + u.current + ').';
    setNotes(u.notes);
    offerUpdate(u, explain);
    flagUpdate();
    paintUpdBanner(u);
    if (!explain) askUpdate(u, false); // found by the program: ask at once (Check now shows its answer in its card)
  }
  // The dialog for a newer version: what is new in it, and Update now or Not now. It comes up by itself once for each
  // version (after Not now the notice at the top and the Updates card keep offering it), and from the notice's
  // button. It answers whether it was shown.
  let updAsked = '', updAsking = false;
  try { updAsked = localStorage.getItem('updAsked') || ''; } catch (_) {}
  async function askUpdate(u, byHand) {
    if (!u || !u.newer || updAsking || $('installUpd').disabled) return false;
    if (!byHand && updAsked === u.latest) return false;
    const install = !!(u.canInstall || (!osText() && u.url));
    if (!install && !u.page) return false; // nothing to press: the card says why
    updAsking = true;
    try {
      await noDialog(); // what's new in this version, or a question, goes first
      updAsked = u.latest;
      try { localStorage.setItem('updAsked', u.latest); } catch (_) {}
      const say = el('p', { textContent: 'You have ' + u.current + '.' });
      const body = el('div', {}, say);
      if (u.notes) body.append(el('div', { className: 'chg' }, notesOf(u.notes)));
      const self = install && model && model.os !== 'darwin' && model.app.checkUpdates && model.app.autoUpdate;
      const hint = el('p', { textContent: 'Not now: it installs by itself later, once nothing is playing and the app runs without this window.' });
      if (self) body.append(hint);
      await modal('MPRP ' + u.latest + ' is available', body, [['Not now'], [install ? 'Update now' : 'Open the download page', 'primary']], true, {
        focus: 1,
        hold: async (i) => {
          if (i !== 1) return true;
          if (!install) { window.open(u.page, '_blank', 'noopener'); return true; }
          hint.remove();
          if (!await installUpdate((t) => { say.textContent = t; $('updText').textContent = t; })) return false;
          return new Promise(() => {}); // the program restarts and closes this window
        },
      });
    } finally { updAsking = false; }
    return true;
  }
  // Install: download, check, swap, restart. say gets the progress, and the reason when it fails.
  async function installUpdate(say) {
    $('installUpd').disabled = true; say('Downloading… MPRP restarts by itself.');
    try { await api('update-install', {}); return true; } catch (e) { say('Could not update: ' + e.message); $('installUpd').disabled = false; return false; }
  }
  $('checkUpd').onclick = async () => {
    $('updText').textContent = 'Checking…'; $('installUpd').classList.add('hidden'); $('pageUpd').classList.add('hidden'); $('updNotes').textContent = '';
    try {
      await queue; // a change still being saved goes first
      const u = await api('update-check', {});
      if (!u.configured) $('updText').textContent = 'No update source is set (updateRepo in the settings file).';
      else if (u.error) $('updText').textContent = u.error;
      else if (u.newer) showUpdate(u, true);
      else $('updText').textContent = 'You are up to date (' + u.current + ').';
    } catch (e) { $('updText').textContent = 'Could not check: ' + e.message; }
  };
  // Install where the program can update itself; on a Mac (an app bundle) the release page is offered instead.
  let updPage = '';
  function offerUpdate(u, explain) {
    if (u.canInstall || (!osText() && u.url)) $('installUpd').classList.remove('hidden');
    else if (osText() && u.page) { updPage = u.page; $('pageUpd').classList.remove('hidden'); }
    else if (explain) $('updNotes').textContent = 'That release has no program file attached.';
  }
  $('pageUpd').onclick = () => { if (updPage) window.open(updPage, '_blank', 'noopener'); };
  $('installUpd').onclick = () => installUpdate((t) => { $('updText').textContent = t; });
  $('copyDiag').onclick = async () => {
    const msg = $('diagMsg'), box = $('diagText');
    try {
      const { text } = await api('diagnostics');
      box.value = text; box.classList.remove('hidden');
      let ok = false;
      try { await navigator.clipboard.writeText(text); ok = true; } catch (_) { box.focus(); box.select(); try { ok = document.execCommand('copy'); } catch (_) {} }
      msg.textContent = ok ? 'Copied. Look it over before you post it: it names what you played (folder paths, sign-ins and keys are left out).' : 'Select the text below and copy it (' + (osText() ? osText().copyKey : 'Ctrl+C') + ').';
    } catch (e) { msg.textContent = 'Could not build it: ' + e.message; }
  };
  $('reportBtn').onclick = () => window.open('https://github.com/CptPakundo/MPRP/issues/new/choose', '_blank', 'noopener');
  $('ver').onclick = () => showChangelog(true);
  $('aboutNews').onclick = () => showChangelog(true);
  // the preview's "Wrong title or cover?": the Fix this match dialog for what plays, else the list of fixes
  $('fixMatch').onclick = () => {
    if (lastMatch) { openFix({ match: lastMatch }); return; }
    showTab('titles');
    const h = [...document.querySelectorAll('#p-titles h3.grp')].find((x) => x.textContent === 'Fix a match');
    if (h) h.scrollIntoView({ block: 'start' });
  };
  $('statsReset').onclick = async () => {
    if (!await ask('Reset your stats?', 'The counts start again from today.', 'Reset', true)) return;
    try { paintStats(await api('stats-reset', {})); } catch (e) { note(e.message, true); }
  };
  $('quit').onclick = async () => { if (await ask('Quit MPRP?', 'Discord stops showing what you watch.', 'Quit', true)) { try { await api('quit', {}); } catch (_) {} closeWindow(); } };

  if (!TOKEN) { document.body.replaceChildren(el('main', {}, el('p', { textContent: 'Open MPRP from its tray icon or by launching the program again.' }))); return; }
  watchAlive();
  api('state').then((m) => {
    fill(m); paint(m.status);
    // the changelog shows once for each new version; the version button shows it any time. A new install shows the welcome card
    // instead (an install from before it counts as having seen it), so only the version is noted there.
    if (m.app.seenVersion !== m.version) { if (m.app.welcomeSeen) showChangelog(false); later(async () => { try { model = await api('save', { app: { seenVersion: m.version } }); } catch (_) {} }); }
    showUpdate(m.update, false);
  }).catch((e) => { document.body.replaceChildren(el('main', {}, el('p', { textContent: 'Could not reach the program: ' + e.message }))); });
  timers = [setInterval(poll, POLL_MS), setInterval(pollLog, LOG_POLL_MS), setInterval(pollConns, CONNS_POLL_MS)];
  // a hidden window asks for nothing; when it shows again it catches up at once
  document.addEventListener('visibilitychange', () => { if (!document.hidden) { poll(); pollLog(); pollConns(); } });
})();
