  // "Set up the player connection" at the top of the Players tab: the same call and confirmation as the card that
  // shows when no player is answering
  function playerSetupBox() {
    const msg = el('span', { className: 'help' });
    const btn = el('button', { textContent: 'Set up the player connection' });
    btn.onclick = () => setUpPlayers(btn, msg);
    return el('div', { className: 'field' }, el('div', { className: 'row' }, btn, msg),
      help('Switches on what each player needs. MPC-HC, MPC-BE and VLC are restarted after you confirm.'));
  }

  // the bottom of Advanced: the folder with the settings, and Restore defaults
  function maintenanceBox() {
    const folder = el('button', { textContent: 'Open settings folder' });
    folder.onclick = () => api('open-folder', {}).catch(() => {});
    const reset = el('button', { textContent: 'Restore defaults', className: 'danger' });
    reset.onclick = restoreDefaults;
    return el('div', { className: 'field' }, el('div', { className: 'row' }, folder, reset));
  }

  // the parts of the Privacy tab that are not settings: clearing the cover cache, and what else leaves this PC
  function coverCacheBox() {
    const msg = el('span', { className: 'help' });
    const btn = el('button', { textContent: 'Clear cover cache' });
    btn.onclick = () => later(async () => {
      btn.disabled = true; msg.textContent = '';
      try { await api('clear-cache', {}); msg.textContent = 'Cleared.'; note('Cover cache cleared.'); } catch (e) { msg.textContent = e.message; }
      btn.disabled = false;
    });
    return el('div', { className: 'field' }, el('div', { textContent: 'Cover cache' }),
      help('Remembers what was found for titles you watched, so they show up faster next time. Clearing it makes the next lookups ask the services again.'),
      el('div', { className: 'row actions' }, btn, msg));
  }
  function leavesBox() {
    const all = el('li', {}, document.createTextNode('Every address the program reaches is listed in '),
      el('a', { href: 'https://github.com/CptPakundo/MPRP/blob/master/SECURITY.md#where-it-connects', target: '_blank', rel: 'noopener', textContent: 'SECURITY.md' }),
      document.createTextNode('.'));
    // MPC-HC is Windows-only; its web interface answers every web page (no password, any origin)
    const mpc = osText() ? [] : ["MPC-HC's web interface has no password, and web pages you open can read it and control the player while it is on. Switch it off in MPC-HC when you stop using this program."];
    return el('div', { className: 'field' }, el('ul', { className: 'help leaves' }, ...[
      'Discord: your status. That is the point of the program.',
      'GitHub: asked about new versions while Check for updates is on.',
      'Plex: only while you are signed in. plex.tv is asked for your servers, and your server tells this program what you play.',
      'Stremio: only while you are signed in. It is asked every 20 seconds which library entries changed.',
      'Jellyfin or Emby: only while you are signed in. Your own server is asked every 5 seconds what plays.',
      'Kodi: only once its password is set (Players tab). It is asked at the address there, this computer unless you change it, and listened to on port 9090 there for its pause and play notifications.',
      "The preview at the top loads the cover image from the service that hosts it, or the player's logo from GitHub. Discord loads them the same way for your status.",
      'A file that is just an episode number uses its folder\'s name as the title when "Use the folder name" is on; that name is looked up like any title.',
      'The player (' + players() + ') and Discord are only reached on this computer. No analytics, your stats stay here, and file paths are never sent.',
      ...mpc,
    ].map((t) => el('li', { textContent: t })), all));
  }

  // every computer outside this one the program asked since it started: host, how often, when last (never what for)
  function connsBox() {
    return el('div', { className: 'field' },
      help('Since the program started: every address outside this computer it sent a request to, how often and when last. Never what it asked.'),
      el('ul', { className: 'help leaves', id: 'conns' }, el('li', { textContent: 'None yet.' })));
  }
  function ago(ms) {
    const s = Math.max(0, Math.round((Date.now() - ms) / 1000));
    if (s < 60) return 'just now';
    if (s < 3600) return Math.round(s / 60) + ' min ago';
    return 'at ' + new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }
  async function pollConns() {
    const box = $('conns');
    if (tab !== 'privacy' || !box || document.hidden || gone) return;
    try {
      const { hosts } = await api('connections');
      const rows = (hosts || []).map((h) => [h.host, ' (' + (h.label || 'an address you entered') + '): ' + h.count + (h.count === 1 ? ' time, ' : ' times, ') + 'last ' + ago(h.last) + '.']);
      const sig = rows.map((r) => r.join('')).join('\n');
      if (box.dataset.sig === sig) return; // unchanged: leave the list alone, so a selection in it survives
      box.dataset.sig = sig;
      box.textContent = '';
      if (!rows.length) { box.append(el('li', { textContent: 'None yet.' })); return; }
      rows.forEach(([host, rest]) => box.append(el('li', {}, el('b', { textContent: host }), document.createTextNode(rest))));
    } catch (_) {}
  }

  // A sign-in on the Players tab. The program keeps the sign-in: the page never sees a token or key. o.extra is an
  // element (or a list of them) shown above the buttons; o.reopen adds "Open the sign-in page again"; o.buttons sit
  // between the sign-in and sign-out buttons and, like them, are switched off while a call runs. o.draw(p, parts) fills
  // the box from the program's answer (the default: the approve / signed in / intro texts); o.onShow(p) and
  // o.onBusy(on) let the box's own parts follow. o.clearFirst clears the error line when a call starts, o.after()
  // runs when it ends, o.signOutTitle(p) names the service in the sign-out question (default o.service).
  function signInBox(name, o) {
    const text = help(''), err = el('div', { className: 'help bad hidden' });
    const btn = el('button');
    const again = el('button', { textContent: 'Open the sign-in page again', className: 'hidden' });
    const out = el('button', { textContent: 'Sign out', className: 'hidden' });
    const buttons = o.buttons || [];
    const box = el('div', { className: 'field' }, text, err, ...[].concat(o.extra || []),
      el('div', { className: 'row actions' }, btn, ...(o.reopen ? [again] : []), ...buttons, out));
    let cur = null, timer = null;
    const fail = (m) => { err.textContent = m || ''; err.classList.toggle('hidden', !m); };
    const drawDefault = (p) => {
      again.classList.toggle('hidden', !p.waiting);
      out.classList.toggle('hidden', !p.signedIn || p.waiting);
      btn.className = p.signedIn && !p.waiting ? 'hidden' : ''; // signing in is optional: a plain button
      if (p.waiting) {
        text.textContent = 'Approve the sign-in on the page that opened in your browser.';
        btn.textContent = 'Cancel';
      } else if (p.signedIn) text.textContent = o.signedIn(p);
      else { text.textContent = o.intro; btn.textContent = 'Sign in to ' + o.service; }
    };
    const show = (p) => {
      cur = p;
      clearTimeout(timer);
      fail(p.problem);
      if (o.draw) o.draw(p, { text, btn, out }); else drawDefault(p);
      if (p.waiting) timer = setTimeout(refresh, SIGNIN_REFRESH_MS);
      if (o.onShow) o.onShow(p);
    };
    const refresh = async () => { if (!box.isConnected) return; try { show(await api(name)); } catch (_) { timer = setTimeout(refresh, SIGNIN_RETRY_MS); } };
    const busy = (on) => { [btn, out, ...buttons].forEach((b) => { b.disabled = on; }); if (o.onBusy) o.onBusy(on); };
    const act = (call, body) => later(async () => {
      busy(true);
      if (o.clearFirst) fail('');
      try { show(await api(call, body || {})); } catch (e) { fail(e.message); }
      busy(false);
      if (o.after) o.after();
    });
    btn.onclick = () => act(name + (cur && cur.waiting ? '-cancel' : '-signin'));
    again.onclick = () => { if (cur && cur.url) window.open(cur.url, '_blank', 'noopener'); };
    out.onclick = async () => { if (await ask('Sign out of ' + (o.signOutTitle ? o.signOutTitle(cur) : o.service) + '?', o.signedOut + ' You can sign in again at any time.', 'Sign out')) act(name + '-signout'); };
    setTimeout(refresh); // once the box is on the page (a box from an earlier render stops asking)
    return { box, btn, act, fail, show, current: () => cur };
  }

  // "Sign in to Plex", then the server to follow.
  function plexBox() {
    const sel = el('select', { className: 'hidden' });
    sel.setAttribute('aria-label', 'Plex server');
    let listed = false;
    const listServers = async (cur) => {
      listed = true;
      try {
        const { servers } = await api('plex-servers', {});
        sel.textContent = '';
        servers.forEach((s) => sel.append(new Option(s.name + (s.owned ? '' : ' (shared with you)'), s.id, false, s.id === cur.server)));
        if (!servers.length) sel.append(new Option('No Plex server in this account', '', true, true));
        sel.disabled = servers.length < 2;
      } catch (e) { listed = false; s.fail(e.message); }
    };
    const s = signInBox('plex', {
      service: 'Plex',
      reopen: true,
      intro: 'Shows what you play on Plex on any device. Signing in opens plex.tv; this app never sees your password.',
      signedIn: (p) => 'Signed in as ' + (p.user || 'your Plex account') + '. Server:',
      signedOut: 'Discord stops showing what you play on Plex.',
      extra: el('div', { className: 'ctl' }, sel),
      onShow: (p) => {
        const on = p.signedIn && !p.waiting;
        sel.classList.toggle('hidden', !on);
        if (!on) listed = false;
        else if (!listed) { sel.textContent = ''; sel.append(new Option(p.serverName || 'Loading…', p.server || '', true, true)); listServers(p); }
      },
      onBusy: (on) => { sel.disabled = on || sel.options.length < 2; },
    });
    sel.onchange = () => { if (sel.value) s.act('plex-server', { id: sel.value }); };
    return s.box;
  }

  function stremioBox() {
    return signInBox('stremio', {
      service: 'Stremio',
      reopen: true,
      intro: 'Shows what you watch in Stremio on any device. Signing in opens stremio.com; this app never sees your password.',
      signedIn: () => 'Signed in. Pausing takes the status down; it comes back when you resume.',
      signedOut: 'Discord stops showing what you watch in Stremio.',
    }).box;
  }

  // The Jellyfin / Emby sign-in: the server's address, then a Quick Connect code to approve in a Jellyfin app, or a user
  // name and password (Emby, or Quick Connect off). The password is passed on to the server once and never kept.
  function jellyfinBox() {
    const input = (type, placeholder) => { const i = el('input', { type, spellcheck: false, autocomplete: 'off', placeholder }); i.setAttribute('aria-label', placeholder); return i; };
    const addr = input('text', 'http://192.168.1.20:8096');
    addr.setAttribute('aria-label', 'Server address');
    const user = input('text', 'User name'), pass = input('password', 'Password');
    const code = el('div', { className: 'jf-code hidden' });
    const cancel = el('button', { textContent: 'Cancel', className: 'hidden' });
    const usePw = el('button', { textContent: 'Use a password instead', className: 'hidden' });
    const addrRow = el('div', { className: 'ctl' }, addr);
    const pwRow = el('div', { className: 'ctl jf-pw hidden' }, user, pass);
    let pwMode = false;
    const draw = (p, { text, btn, out }) => {
      const pw = !p.signedIn && !p.waiting && (p.password || pwMode);
      const name = (p.server ? '"' + p.server + '"' : 'your server') + (p.product ? ' (' + p.product + ')' : '');
      addrRow.classList.toggle('hidden', p.signedIn || p.waiting || pw);
      pwRow.classList.toggle('hidden', !pw);
      code.classList.toggle('hidden', !p.waiting);
      out.classList.toggle('hidden', !p.signedIn);
      btn.classList.toggle('hidden', p.signedIn || p.waiting);
      cancel.classList.toggle('hidden', !p.waiting && !pw);
      usePw.classList.toggle('hidden', !p.waiting);
      if (p.waiting) {
        code.textContent = p.code;
        text.textContent = 'Enter this code in Jellyfin: your profile > Quick Connect.';
      } else if (p.signedIn) {
        text.textContent = 'Signed in as ' + (p.user || 'your user') + ' on ' + name + '.';
        pwMode = false;
      } else if (pw) {
        text.textContent = 'Sign in to ' + name + ' with your user name and password. The password goes to your server once and is not kept.';
        btn.textContent = 'Sign in';
        if (!user.value) setTimeout(() => user.focus());
      } else {
        text.textContent = 'Shows what you play on your Jellyfin or Emby server on any device. Enter the address you open it at.';
        btn.textContent = 'Sign in to Jellyfin / Emby';
        if (p.address && !addr.value) addr.value = p.address.replace(/\/emby$/, '');
      }
    };
    const s = signInBox('jellyfin', {
      signedOut: 'Discord stops showing what you play there.',
      signOutTitle: (p) => (p && p.product) || 'Jellyfin',
      extra: [addrRow, code, pwRow],
      buttons: [usePw, cancel],
      clearFirst: true,
      after: () => { pass.value = ''; },
      draw,
    });
    const cur = s.current;
    const address = () => (cur() && cur().address && (cur().password || pwMode) ? cur().address : addr.value);
    s.btn.onclick = () => {
      if (!pwRow.classList.contains('hidden')) s.act('jellyfin-password', { address: address(), user: user.value, password: pass.value });
      else s.act('jellyfin-signin', { address: addr.value });
    };
    [addr, user, pass].forEach((i) => i.addEventListener('keydown', (e) => { if (e.key === 'Enter') s.btn.click(); }));
    cancel.onclick = () => { pwMode = false; s.act('jellyfin-cancel'); };
    usePw.onclick = () => { const a = cur().address; s.act('jellyfin-cancel'); later(() => { pwMode = true; s.show(Object.assign({}, cur(), { address: a, password: true })); }); };
    return s.box;
  }

  let tab = 'general';
  try { tab = localStorage.getItem('tab') || 'general'; } catch (_) {}
  let updFlag = false;
  function buildTabs() {
    const list = [['general', 'General']];
    model.schema.forEach((s) => list.push([s.id, s.title])); // the tab names come from store/schema.go
    list.push(['help', 'Help']);
    if (!list.some((x) => x[0] === tab)) tab = 'general';
    const bar = $('tabs'); bar.textContent = '';
    list.forEach(([id, label]) => {
      const b = el('button', { className: 'tab', textContent: label, id: 'tab-' + id });
      b.setAttribute('role', 'tab'); b.setAttribute('aria-controls', 'p-' + id); b.setAttribute('aria-selected', 'false'); b.dataset.tab = id;
      b.onclick = () => showTab(id);
      b.onkeydown = (e) => { // Left and Right (and Home, End) move between the tabs
        const all = [...bar.querySelectorAll('.tab')], i = all.indexOf(b);
        const to = e.key === 'ArrowRight' ? all[(i + 1) % all.length] : e.key === 'ArrowLeft' ? all[(i + all.length - 1) % all.length] : e.key === 'Home' ? all[0] : e.key === 'End' ? all[all.length - 1] : null;
        if (!to) return;
        e.preventDefault(); to.focus(); to.click();
      };
      bar.append(b);
    });
    document.querySelectorAll('.panel').forEach((p) => { if (!p.hasAttribute('aria-labelledby')) p.setAttribute('aria-labelledby', 'tab-' + p.id.slice(2)); });
    if (updFlag) flagUpdate();
    showTab(tab);
  }
  function showTab(id) {
    tab = id;
    try { localStorage.setItem('tab', id); } catch (_) {}
    document.querySelectorAll('.tab').forEach((b) => { const on = b.dataset.tab === id; b.setAttribute('aria-selected', String(on)); b.tabIndex = on ? 0 : -1; });
    document.querySelectorAll('.panel').forEach((p) => p.classList.toggle('active', p.id === 'p-' + id));
    if (id === 'help') pollLog();
    if (id === 'privacy') pollConns();
    if (id === 'help') api('stats').then(paintStats).catch(() => {});
  }
  function flagUpdate() { updFlag = true; const b = $('tab-general'); if (b) b.classList.add('has'); }

  function fill(m) {
    model = m;
    $('ver').textContent = 'Version ' + m.version;
    $('ver').setAttribute('aria-label', 'Changelog (version ' + m.version + ')');
    $('aboutVer').textContent = 'Version ' + m.version;
    if (!$('updText').textContent) $('updText').textContent = 'Version ' + m.version; // until a check says more
    $('autoStart').checked = !!m.autoStart; $('startPresence').checked = !!m.app.startPresence; $('openWindow').checked = !!m.app.openWindow; $('minimizeToTray').checked = !!m.app.minimizeToTray;
    $('minimizeRow').classList.toggle('hidden', m.os !== 'windows'); // only Windows can tell a minimised window and has a tray for it
    $('checkUpdates').checked = !!m.app.checkUpdates;
    $('autoUpdate').checked = !!m.app.autoUpdate;
    $('autoUpdate').disabled = !m.app.checkUpdates; // installing needs the checks
    $('autoUpdateRow').classList.toggle('hidden', m.os === 'darwin'); // macOS: the app can't replace itself
    applyOsText();
    renderFields(m);
    paintStats(m.stats);
    $('welcome').classList.toggle('hidden', !!m.app.welcomeSeen);
  }
  ['autoStart', 'startPresence', 'openWindow', 'minimizeToTray', 'checkUpdates', 'autoUpdate'].forEach((id) => autosave($(id), 'app', id));
  $('checkUpdates').addEventListener('change', () => { $('autoUpdate').disabled = !$('checkUpdates').checked; });

  const mmss = (sec) => { sec = Math.max(0, Math.floor(sec)); const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), x = sec % 60; return (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(x).padStart(2, '0'); };
  // a picture of the Discord card, built from the activity the program actually sent
  function paintPreview(p) {
    const box = $('preview');
    box.classList.toggle('hidden', !p);
    if (!p) return;
    $('pvName').textContent = (p.listening ? 'Listening to ' : p.watching ? 'Watching ' : 'Playing ') + p.name;
    $('pvDetails').textContent = p.details || '';
    $('pvDetails').classList.toggle('pv-link', !!p.linked);
    $('pvDetails').title = p.linked ? 'Opens the catalog page on Discord (the cover too)' : '';
    $('pvState').textContent = p.state || '';
    const img = $('pvImg'); const src = p.largeImage || '/icon.ico';
    if (img.dataset.src !== src) { img.dataset.src = src; img.onerror = () => { img.onerror = null; img.src = '/icon.ico'; }; img.src = src; }
    img.title = p.largeText || '';
    // the player's logo in the cover's corner, as Discord draws it
    const small = $('pvSmall'), badge = $('pvBadge');
    badge.classList.toggle('hidden', !p.smallImage);
    if (p.smallImage && small.dataset.src !== p.smallImage) { small.dataset.src = p.smallImage; small.onerror = () => { badge.classList.add('hidden'); }; small.src = p.smallImage; }
    badge.title = p.smallText || '';
    const bar = $('pvBar'); const timed = p.start && p.end && p.end > p.start;
    bar.classList.toggle('hidden', !timed);
    if (timed) { const total = (p.end - p.start) / 1000; const done = Math.min(total, Math.max(0, (Date.now() - p.start) / 1000)); $('pvElapsed').textContent = mmss(done); $('pvTotal').textContent = mmss(total); $('pvFill').style.width = (100 * done / total).toFixed(1) + '%'; }
    const btn = $('pvButton'); btn.textContent = p.button || ''; btn.classList.toggle('hidden', !p.button);
    const btn2 = $('pvButton2'); btn2.textContent = p.button2 || ''; btn2.classList.toggle('hidden', !p.button2);
    $('fixMatch').classList.toggle('hidden', !!p.listening); // songs are not looked up
  }

  function paint(s) {
    paintPreview(s.preview);
    lastMatch = s.match || null;
    if (typeof s.hideTitle === 'boolean' && model && !saving && model.values.hideTitle !== s.hideTitle) {
      model.values.hideTitle = s.hideTitle; // switched from the tray or the menu bar
      const box = document.querySelector('input[data-key="hideTitle"]');
      if (box) box.checked = s.hideTitle;
    }
    if (typeof s.streamTitle === 'string' && model && !saving && model.values.streamTitle !== s.streamTitle) {
      model.values.streamTitle = s.streamTitle; // switched from the tray or the menu bar
      const sel = document.querySelector('select[data-key="streamTitle"]');
      if (sel && [...sel.options].some((o) => o.value === s.streamTitle)) sel.value = s.streamTitle;
    }
    // One line says whether the status is on; while it is, a second says how Discord and the player answer (a word as
    // well as a dot), and a third what plays when the preview does not already show it.
    running = !!s.running;
    $('stMain').textContent = s.running ? 'Showing on Discord' : 'Not showing on Discord';
    $('stSub').classList.toggle('hidden', !s.running);
    const d = $('pDiscord'), p = $('pMpc');
    d.textContent = s.discord === 'connected' ? 'Discord connected' : s.discord === 'waiting' ? 'Waiting for Discord' : s.discord === 'standby' ? 'Discord on standby' : 'Discord idle';
    d.title = s.discord === 'standby' ? 'Discord is contacted as soon as something plays.' : s.discord === 'waiting' ? 'Discord was not found yet. Is the desktop app running?' : '';
    d.className = s.discord === 'waiting' ? 'warn' : '';
    p.textContent = s.playerAnswers ? (s.player || 'Player') + ' detected' : 'No player found';
    p.className = s.playerAnswers ? '' : 'warn';
    $('stDot').className = 'dot ' + (s.discord === 'waiting' || !s.playerAnswers ? 'warn' : s.discord === 'connected' ? 'good' : '');
    const now = $('now');
    let line = '';
    if (!s.running) { /* the first line says it */ }
    else if (s.hidden) line = 'The file playing is on your Never show list, so nothing is shown on Discord.';
    else if (s.nowPlaying) {
      const sub = s.paused ? (s.pauseCleared ? 'Paused (hidden on Discord until you play again)' : 'Paused') : 'Playing';
      // while the Discord preview is showing, the title is already there: keep only a note that adds something
      line = s.preview ? (s.paused ? sub : '') : sub + ': ' + s.nowPlaying;
    }
    else if (s.playerAnswers) line = 'Nothing playing. Play something in ' + players() + '.';
    now.textContent = line;
    now.classList.toggle('hidden', !line);
    const t = $('toggle'); t.textContent = s.running ? 'Stop showing' : 'Show on Discord'; t.className = s.running ? '' : 'primary';
    // a short line for screen readers, changed only when the state changes (the status itself changes every second)
    const live = s.running ? d.textContent + '. ' + p.textContent + '.' : 'Not showing on Discord.';
    if ($('liveStatus').textContent !== live) $('liveStatus').textContent = live;
    const dp = $('discordProblem'); dp.textContent = s.discordProblem || ''; dp.classList.toggle('hidden', !s.discordProblem);
    $('playerHelp').classList.toggle('hidden', !(s.running && !s.playerAnswers));
    const hint = $('playerHint'); hint.textContent = s.hint || ''; hint.classList.toggle('hidden', !s.hint);
    if (s.update && s.update.newer && s.update.latest !== updShown && $('installUpd').disabled === false) showUpdate(s.update, false);
    paintUpdBanner(s.update);
  }
  // a one-line notice at the top while an update is available; its button brings the update's dialog back
  let updInfo = null;
  function paintUpdBanner(u) {
    const on = !!(u && u.newer);
    updInfo = on ? u : null;
    $('updBanner').classList.toggle('hidden', !on);
    if (on) $('updBannerText').textContent = 'MPRP ' + u.latest + ' is available.';
  }
  $('updBannerBtn').onclick = async () => { if (!await askUpdate(updInfo, true)) { showTab('general'); $('updates').scrollIntoView({ block: 'start' }); } };

  // The program has quit: nothing is asked any more (a window the browser does not let close would go on asking a
  // port that another program, or the next start, may listen on by then).
  function closeWindow() {
    gone = true; timers.forEach(clearInterval);
    document.body.innerHTML = '<main><p>MPRP has quit. You can close this window.</p></main>';
    try { window.close(); } catch (_) {}
  }
  let polling = false;
  async function poll() {
    if (document.hidden || polling || gone) return;
    polling = true; // one at a time: a slow answer must not pile requests up
    try { paint(await api('status')); } catch (_) {}
    polling = false;
  }
  // A connection the program holds open while it runs: when it ends the program has quit, so the window closes at once.
  // Unless only the connection broke: a program that still answers gets a new one.
  async function watchAlive() {
    for (;;) {
      try {
        const res = await fetch('/api/alive', { headers: { 'X-Token': TOKEN } });
        if (!res.ok) break; // another start of the program answers there now: this window is not its window
        const reader = res.body.getReader();
        while (!(await reader.read()).done) {}
      } catch (_) {}
      if (gone) return;
      try { if (!(await fetch('/api/ping')).ok) break; } catch (_) { break; }
      await new Promise((r) => setTimeout(r, ALIVE_RETRY_MS));
    }
    closeWindow();
  }
  async function pollLog() {
    if (tab !== 'help' || !$('logFold').open || document.hidden || gone) return;
    try {
      const { lines } = await api('log'); const box = $('log'); const sig = lines.join('\n');
      if (box.dataset.sig === sig) return; // unchanged: leave the list alone, so a selection in it survives
      box.dataset.sig = sig;
      const stick = box.scrollTop + box.clientHeight >= box.scrollHeight - 30;
      box.textContent = '';
      lines.forEach((l) => { const m = / (INFO|WARN|ERROR) /.exec(l); box.append(el('div', { className: m ? 'L-' + m[1] : '', textContent: l })); });
      if (stick) box.scrollTop = box.scrollHeight;
    } catch (_) {}
  }

  // Help > Run a check: the program says what works. Every word comes from the program and goes in as text. The state
  // is a word as well as a colour.
  $('runCheck').onclick = async () => {
    const btn = $('runCheck'), list = $('checkList'), msg = $('checkMsg');
    btn.disabled = true; btn.textContent = 'Checking…';
    try {
      const { items } = await api('selfcheck', {});
      list.textContent = '';
      (items || []).forEach((it) => {
        const mark = { ok: 'OK', problem: 'Problem' }[it.state] || 'Note';
        list.append(el('li', { className: it.state }, el('span', { className: 'mark', textContent: mark }),
          el('span', { className: 'what' }, el('b', { textContent: it.group + ': ' }), document.createTextNode(it.text))));
      });
      list.classList.remove('hidden');
      msg.classList.remove('bad'); msg.textContent = 'Checked just now.';
    } catch (e) { msg.classList.add('bad'); msg.textContent = e.message; }
    btn.disabled = false; btn.textContent = 'Run a check';
  };

  // the welcome card: dismissing it is remembered, so it only ever greets a new install
  $('welcomeOk').onclick = () => {
    $('welcome').classList.add('hidden');
    later(async () => { try { model = await api('save', { app: { welcomeSeen: true } }); } catch (e) { note(e.message, true); } });
  };

  $('toggle').onclick = async () => { $('toggle').disabled = true; try { paint(await api(model && running ? 'stop' : 'start', {})); } catch (e) { await ask('Could not change this', e.message, 'OK', false, null); } $('toggle').disabled = false; };
  async function restoreDefaults() {
    if (!await ask('Restore defaults?', 'Every setting goes back to its default. This also turns off ' + autoStartName() + ', signs you out of Plex, Stremio, Jellyfin and Emby, and clears the TMDB key, your fixes (Fix a match) and your Never show list.', 'Restore', true)) return;
    later(async () => {
      try { fill(await api('reset', {})); note('Defaults restored.'); } catch (e) { note(e.message, true); }
    });
  }
  // "Set up the player connection": used by the card shown when no player is answering and by the Players tab.
  // msgEl shows the progress and the result.
  async function setUpPlayers(btn, msgEl) {
    btn.disabled = true;
    msgEl.textContent = 'Working…';
    try {
      let r = await api('player-setup', { closePlayers: false });
      if (r.needsClose) { if (!await ask('Close the player for a moment?', (r.message || 'The player is open and has to be closed for a moment (it will reopen).') + ' Continue?', 'Continue')) { msgEl.textContent = ''; btn.disabled = false; return; } r = await api('player-setup', { closePlayers: true }); }
      msgEl.textContent = r.message || (r.ok ? 'Done.' : 'Could not change it.');
      if (r.settingsChanged) { // the mpv name or VLC's password may have been taken over; the window is drawn again, so say it here too
        // in the queue, like every other change of the window's values: an answer that left before a save still
        // under way must not draw the older values over it
        later(async () => { try { fill(await api('state')); note(msgEl.textContent); } catch (_) {} });
      }
    } catch (e) { msgEl.textContent = e.message; }
    btn.disabled = false;
  }
  $('enableWeb').onclick = () => setUpPlayers($('enableWeb'), $('webMsg'));
  $('logFold').addEventListener('toggle', () => { if ($('logFold').open) { pollLog(); setTimeout(() => { $('log').scrollTop = $('log').scrollHeight; }, LOG_SCROLL_DELAY_MS); } });
