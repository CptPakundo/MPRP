// Shows a made-up "Sample Show" playing in the settings window, for the README screenshots (docs/images). take.js
// runs it in the page of a throwaway copy (see "Screenshots" in docs/maintaining.md); nothing is sent to Discord or a player. It only
// changes what the page is told (the status line, the preview of the Discord card and Your stats) and shows the switches the
// throwaway copy has off as a new install has them: on. Nothing is saved.
(() => {
  const real = window.__realFetch || window.fetch;
  window.__realFetch = real;
  const start = Date.now() - 744000; // 12:24 into a 48-minute episode
  const status = {
    running: true, discord: 'connected', mpc: true, playerAnswers: true, player: 'MPC-HC', nowPlaying: 'Sample Show - S01E02 - Episode title',
    paused: false, pauseCleared: false, hidden: false, lastError: null, since: start,
    preview: {
      watching: true, name: 'Sample Show', details: 'S01E02 · Episode title', state: 'Drama, Mystery · ★ 8.1',
      largeText: 'Season 1, Episode 2', start, end: start + 2880000, button: 'View on IMDb', button2: 'View on TVmaze',
      smallImage: 'https://raw.githubusercontent.com/CptPakundo/MPRP/master/docs/players/mpc-hc.png', smallText: 'Media Player Classic',
    },
  };
  const stats = { since: '2026-10-01', videos: 14, matched: 11, watchedMs: 19260000, players: { 'MPC-HC': 9, Plex: 4, VLC: 1 } };
  const answer = (v) => Promise.resolve(new Response(JSON.stringify(v), { headers: { 'Content-Type': 'application/json' } }));
  window.fetch = (url, opts) => {
    const u = String(url);
    if (u.endsWith('/api/status')) return answer(status);
    if (u.endsWith('/api/stats')) return answer(stats);
    return real(url, opts);
  };
  for (const id of ['openWindow', 'startPresence', 'checkUpdates', 'autoUpdate']) document.getElementById(id).checked = true;
  document.getElementById('autoUpdate').disabled = false;
})();
