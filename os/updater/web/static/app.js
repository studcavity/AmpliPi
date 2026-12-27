import { newKey, signRequest } from './sign.js';

const $ = (id) => document.getElementById(id);
const say = (m) => { $('msg').textContent = m; };
const KEY = 'amplipi-updater-key'; // the P-384 secret, as hex, in this browser only

async function call(method, path, obj) {
  const body = obj === undefined ? '' : JSON.stringify(obj);
  const headers = signRequest({ method, url: location.origin + path, body, secret: localStorage.getItem(KEY) });
  if (body) headers['Content-Type'] = 'application/json';
  const r = await fetch(path, { method, headers, body: body || undefined });
  const text = await r.text();
  let data = {};
  try { data = text ? JSON.parse(text) : {}; } catch { data = { error: text }; }
  if (!r.ok) throw new Error(data.error || `${r.status}`);
  return data;
}
const act = (fn) => async () => { try { say(''); await fn(); await refresh(); } catch (e) { say(e.message); } };

async function refresh() {
  const [st, ssh, keys] = await Promise.all([call('GET', '/api/status'), call('GET', '/api/ssh-keys'), call('GET', '/api/keys')]);
  $('status').textContent = JSON.stringify(st, null, 2);
  if (document.activeElement !== $('settings') && st.settings) $('settings').value = JSON.stringify(st.settings, null, 2);
  if (document.activeElement !== $('ssh')) $('ssh').value = ssh.authorized_keys || '';
  $('keys').textContent = keys.map((k) => `${k.id}  ${k.name}  ${k.alg}`).join('\n');
}

async function show() {
  const have = !!localStorage.getItem(KEY);
  $('login').hidden = have; $('main').hidden = !have;
  if (have) { try { await refresh(); setInterval(() => refresh().catch(() => {}), 10000); } catch (e) { say(e.message); } }
}

$('do-login').onclick = async () => {
  try {
    const k = newKey();
    const r = await fetch('/login', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password: $('pw').value, name: $('name').value, public_key: k.pem }) });
    if (!r.ok) throw new Error((await r.json()).error || `${r.status}`);
    localStorage.setItem(KEY, k.secret); $('pw').value = ''; await show();
  } catch (e) { say(e.message); }
};
$('check').onclick = act(() => call('POST', '/api/container/check'));
$('apply').onclick = act(() => call('POST', '/api/container/apply', { version: $('ver').value }));
$('rollback').onclick = act(() => call('POST', '/api/container/rollback', { restore_config: false }));
$('rollback-restore').onclick = act(() => call('POST', '/api/container/rollback', { restore_config: true }));
$('save-settings').onclick = act(() => call('PUT', '/api/settings', JSON.parse($('settings').value)));
$('save-ssh').onclick = act(() => call('PUT', '/api/ssh-keys', { authorized_keys: $('ssh').value }));
$('chpw').onclick = act(async () => { await call('POST', '/api/password', { current: $('cur').value, new: $('new').value }); $('cur').value = $('new').value = ''; say('Password changed'); });
$('rm').onclick = act(() => call('DELETE', '/api/keys/' + encodeURIComponent($('rmkey').value)));
show();
