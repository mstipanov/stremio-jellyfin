let current = {};

const $ = (id) => document.getElementById(id);

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { 'Content-Type': 'application/json', ...(opts.headers || {}) },
    ...opts,
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(text || res.statusText);
  }
  if (res.status === 204) return null;
  const ct = res.headers.get('content-type') || '';
  return ct.includes('application/json') ? res.json() : res.text();
}

function setMsg(text, isError = false) {
  const el = $('saveMsg');
  el.textContent = text || '';
  el.style.color = isError ? 'var(--red)' : 'var(--muted)';
}

function fillConfig(c) {
  current = c || {};
  $('media_dir').value = c.media_dir || '';
  $('bridge_base_url').value = c.bridge_base_url || '';
  $('http_addr').value = c.http_addr || '';
  $('jellyfin_url').value = c.jellyfin_url || '';
  $('jellyfin_api_key').value = '';
  $('real_debrid_token').value = '';
  $('target_movies').value = c.target_movies || 500;
  $('target_series').value = c.target_series || 500;
  $('sync_time').value = c.sync_time || '04:15';
  $('languages').value = (c.languages || ['hrv', 'eng']).join(',');
  $('subtitles').checked = !!c.subtitles;
  $('images').checked = !!c.images;
  $('exclude_x265').checked = !!c.exclude_x265;
  $('sync_on_start').checked = !!c.sync_on_start;
  $('admin_password').value = '';
}

function payload() {
  const languages = ($('languages').value || 'hrv,eng')
    .split(',').map(s => s.trim()).filter(Boolean);
  return {
    ...current,
    media_dir: $('media_dir').value.trim(),
    bridge_base_url: $('bridge_base_url').value.trim(),
    http_addr: $('http_addr').value.trim(),
    jellyfin_url: $('jellyfin_url').value.trim(),
    jellyfin_api_key: $('jellyfin_api_key').value || (current.jellyfin_api_key ? '********' : ''),
    real_debrid_token: $('real_debrid_token').value || (current.real_debrid_token ? '********' : ''),
    admin_password: $('admin_password').value || (current.admin_password ? '********' : ''),
    target_movies: Number($('target_movies').value) || 500,
    target_series: Number($('target_series').value) || 500,
    sync_time: $('sync_time').value.trim(),
    languages,
    subtitles: $('subtitles').checked,
    images: $('images').checked,
    exclude_x265: $('exclude_x265').checked,
    sync_on_start: $('sync_on_start').checked,
    movie_catalogs: current.movie_catalogs || [],
    series_catalogs: current.series_catalogs || [],
    series_ids: current.series_ids || [],
  };
}

function applyStatus(s) {
  $('movies').textContent = s.movies ?? 0;
  $('shows').textContent = s.shows ?? 0;
  $('episodes').textContent = s.episodes ?? 0;
  const state = $('state');
  state.textContent = s.running ? `Sync: ${s.kind || 'all'}…` : (s.configured ? 'Spremno' : 'Nije konfigurirano');
  state.className = 'badge ' + (s.running ? 'busy' : (s.configured ? 'ok' : ''));
  $('lastSync').textContent = s.last_sync
    ? `Zadnji sync: ${new Date(s.last_sync).toLocaleString()}${s.last_summary ? ' · ' + s.last_summary : ''}`
    : 'Sync još nije pokrenut.';
  $('lastError').textContent = s.last_error || '';
  for (const id of ['syncAll', 'syncMovies', 'syncSeries']) $(id).disabled = !!s.running;
}

async function refreshStatus() {
  try {
    applyStatus(await api('/api/status'));
  } catch (e) {
    console.error(e);
  }
}

async function load() {
  try {
    const [c, h] = await Promise.all([api('/api/config'), api('/health')]);
    fillConfig(c);
    $('version').textContent = 'v' + (h.version || '?');
    applyStatus(h.status || {});
  } catch (e) {
    setMsg(e.message, true);
  }
}

$('configForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  setMsg('Spremam…');
  try {
    await api('/api/config', { method: 'POST', body: JSON.stringify(payload()) });
    setMsg('Spremljeno.');
    await load();
    await refreshStatus();
  } catch (err) {
    setMsg(err.message, true);
  }
});

$('testRd').addEventListener('click', async () => {
  setMsg('Testiram Real-Debrid…');
  try {
    const r = await api('/api/test/rd', { method: 'POST' });
    setMsg(`RD OK: ${r.username} (${r.type})${r.expiration ? ', do ' + r.expiration.slice(0, 10) : ''}`);
  } catch (e) { setMsg('RD: ' + e.message, true); }
});

$('testJf').addEventListener('click', async () => {
  setMsg('Testiram Jellyfin…');
  try {
    await api('/api/test/jellyfin', { method: 'POST' });
    setMsg('Jellyfin OK.');
  } catch (e) { setMsg('Jellyfin: ' + e.message, true); }
});

async function startSync(kind) {
  setMsg('Pokrećem sync…');
  try {
    await api('/api/sync', { method: 'POST', body: JSON.stringify({ kind }) });
    setMsg('Sync pokrenut.');
    await refreshStatus();
  } catch (e) { setMsg(e.message, true); }
}

$('syncAll').addEventListener('click', () => startSync('all'));
$('syncMovies').addEventListener('click', () => startSync('movies'));
$('syncSeries').addEventListener('click', () => startSync('series'));

load();
refreshStatus();
setInterval(refreshStatus, 3000);
