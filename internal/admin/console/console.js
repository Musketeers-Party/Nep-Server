'use strict';

const byId = (id) => document.getElementById(id);
const connect = byId('connect');
const tokenForm = byId('token-form');
const signIn = byId('sign-in');
const editor = byId('editor');
const form = byId('gem-form');
const status = byId('status');
const results = byId('results');
const workspace = byId('workspace');
const grafana = byId('grafana');
const grafanaSession = '/operator/grafana/session';
let grafanaEnabled = false;
let dashboard;
const pageSize = 50;
let token = '';
let session = 0;
let view = 'reports';
let offset = 0;
let loadID = 0;
let editing = null;
let working = false;

function el(tag, text) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
}

function announce(text, error = false) {
  status.textContent = text;
  status.classList.toggle('error', error);
}

function button(label, onClick, danger = false) {
  const node = el('button', label);
  node.type = 'button';
  if (danger) node.className = 'danger';
  node.addEventListener('click', onClick);
  return node;
}

async function request(path, method = 'GET', data) {
  const headers = { Accept: 'application/json', Authorization: `Bearer ${token}` };
  if (data !== undefined) headers['Content-Type'] = 'application/json';
  const response = await fetch(`/v1/admin/${path}`, {
    method, headers, body: data === undefined ? undefined : JSON.stringify(data),
    cache: 'no-store', credentials: 'omit', redirect: 'error',
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.code !== 'SUCCESS') {
    const error = new Error(result?.messages ?? `Request unavailable (HTTP ${response.status}). Check your session or refresh the list.`);
    error.status = response.status;
    throw error;
  }
  return result.data;
}

function revokeGrafana(accessToken) {
  fetch(grafanaSession, {
    method: 'DELETE', headers: { Authorization: `Bearer ${accessToken}` }, keepalive: true, redirect: 'error',
  }).catch(() => {});
}

function lock(focus = true) {
  if (dashboard) {
    dashboard.close();
    dashboard = null;
    revokeGrafana(token);
  }
  grafana.hidden = true;
  token = '';
  session += 1;
  loadID += 1;
  editing = null;
  if (editor.open) editor.close();
  form.reset();
  tokenForm.reset();
  signIn.reset();
  workspace.hidden = true;
  byId('lock').hidden = true;
  connect.hidden = false;
  results.replaceChildren();
  results.setAttribute('aria-busy', 'false');
  if (focus) {
    if (signIn.hidden) {
      byId('token-option').open = true;
      tokenForm.elements.token.focus();
    } else {
      signIn.elements.email.focus();
    }
  } else {
    announce('');
  }
}

async function connectWith(getToken) {
  if (!window.isSecureContext) return;
  const started = ++session;
  const buttons = connect.querySelectorAll('button[type="submit"]');
  for (const submit of buttons) submit.disabled = true;
  announce('Connecting…');
  try {
    const accessToken = await getToken();
    if (started !== session) return;
    token = accessToken;
    const data = await request('reports');
    if (started !== session) return;
    connect.hidden = true;
    byId('lock').hidden = false;
    workspace.hidden = false;
    grafana.hidden = !grafanaEnabled;
    chooseView('reports', data);
    byId('view-title').focus();
  } catch (error) {
    if (started !== session) return;
    lock();
    announce(error.status === 404 ? 'Operator access could not be verified.' : error.message, true);
  } finally {
    for (const submit of buttons) submit.disabled = false;
  }
}

tokenForm.addEventListener('submit', (event) => {
  event.preventDefault();
  if (tokenForm.querySelector('button').disabled) return;
  const accessToken = tokenForm.elements.token.value.trim().replace(/^Bearer\s+/i, '');
  tokenForm.reset();
  connectWith(() => accessToken);
});

async function enableSignIn() {
  const options = { cache: 'no-store', credentials: 'omit', redirect: 'error' };
  const response = await fetch('/operator/auth-config', options);
  if (!response.ok) return;
  const { data: { url, publishable_key: key, grafana: enabled } } = await response.json();
  grafanaEnabled = Boolean(enabled);
  grafana.hidden = !grafanaEnabled || workspace.hidden;
  if (!url || !key) return;
  signIn.hidden = false;
  if (!byId('token-option').contains(document.activeElement)) byId('token-option').open = false;
  signIn.addEventListener('submit', (event) => {
    event.preventDefault();
    if (signIn.querySelector('button').disabled) return;
    const { email, password } = Object.fromEntries(new FormData(signIn));
    signIn.elements.password.value = '';
    connectWith(async () => {
      const reply = await fetch(url, {
        ...options, method: 'POST',
        headers: { apikey: key, 'Content-Type': 'application/json' },
        body: JSON.stringify({ email, password }),
      });
      const auth = await reply.json().catch(() => null);
      if (!reply.ok || typeof auth?.access_token !== 'string') {
        throw new Error('Sign-in failed. Check your credentials and try again.');
      }
      return auth.access_token;
    });
  });
}

if (window.isSecureContext) {
  enableSignIn().catch(() => {
    if (!token) announce('Password sign-in is unavailable. You can use an access token.', true);
  });
} else {
  connect.hidden = true;
  announce('Open the console over HTTPS to sign in.', true);
}

byId('view-title').tabIndex = -1;
grafana.addEventListener('click', async () => {
  const started = session;
  const accessToken = token;
  const tab = dashboard && !dashboard.closed ? dashboard : window.open('about:blank', '_blank');
  if (!tab) {
    announce('Allow pop-ups for this site to open Grafana.', true);
    return;
  }
  tab.opener = null;
  dashboard = tab;
  grafana.disabled = true;
  try {
    const response = await fetch(grafanaSession, {
      method: 'POST', headers: { Authorization: `Bearer ${accessToken}` }, redirect: 'error',
    });
    if (started !== session) {
      if (response.ok) revokeGrafana(accessToken);
      return;
    }
    if (!response.ok) throw new Error();
    tab.location.replace('/operator/grafana/');
    tab.focus();
  } catch {
    tab.close();
    if (started === session) announce('Could not open Grafana. Check your session and try again.', true);
  } finally {
    grafana.disabled = false;
  }
});
byId('lock').addEventListener('click', () => { lock(); announce('Console locked.'); });
window.addEventListener('pagehide', () => lock(false));
byId('refresh').addEventListener('click', () => load());
byId('add').addEventListener('click', () => openGem());
byId('cancel').addEventListener('click', () => editor.close());
editor.addEventListener('cancel', (event) => {
  if (form.querySelector('button[type="submit"]').disabled) event.preventDefault();
});
byId('previous').addEventListener('click', () => { offset -= pageSize; load(); });
byId('next').addEventListener('click', () => { offset += pageSize; load(); });
for (const tab of document.querySelectorAll('[data-view]')) {
  tab.addEventListener('click', () => chooseView(tab.dataset.view));
}

function chooseView(name, initial) {
  view = name;
  offset = 0;
  byId('view-title').textContent = name[0].toUpperCase() + name.slice(1);
  byId('add').hidden = name !== 'gems';
  for (const tab of document.querySelectorAll('[data-view]')) {
    tab.setAttribute('aria-pressed', String(tab.dataset.view === view));
  }
  load(initial);
}

async function load(initial, message = 'View updated.') {
  const current = ++loadID;
  byId('pagination').hidden = true;
  results.replaceChildren(el('p', 'Loading…'));
  results.setAttribute('aria-busy', 'true');
  try {
    const data = initial ?? await request(`${view}?offset=${offset}`);
    if (current !== loadID || !token) return;
    results.replaceChildren(listing(data));
    byId('pagination').hidden = offset === 0 && data.length < pageSize;
    byId('page').textContent = `Page ${offset / pageSize + 1}`;
    byId('previous').disabled = offset === 0;
    byId('next').disabled = data.length < pageSize || offset >= 10000;
    announce(message);
  } catch (error) {
    if (current !== loadID) return;
    if (error.status === 404) {
      lock();
      announce('Operator access could not be verified. Connect again.', true);
      return;
    }
    results.replaceChildren();
    announce(error.message, true);
  } finally {
    if (current === loadID) results.setAttribute('aria-busy', 'false');
  }
}

function table(columns, rows) {
  if (!rows.length) return el('p', 'No records on this page.');
  const wrap = el('div');
  wrap.className = 'table';
  const list = el('table');
  const header = list.createTHead().insertRow();
  for (const name of columns) {
    const th = el('th', name);
    th.scope = 'col';
    header.append(th);
  }
  const body = list.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const value of row) {
      const cell = tr.insertCell();
      if (value instanceof Node) cell.append(value);
      else cell.textContent = value ?? '—';
    }
  }
  wrap.append(list);
  return wrap;
}

function date(value) {
  return value ? new Date(value).toLocaleString() : '—';
}

function listing(rows) {
  if (view === 'gems') return table(['Gem ID', 'Category', 'Message', 'Position', 'Expires', 'State', 'Actions'],
    rows.map((row) => {
      const actions = el('div');
      if (!row.deleted_at) actions.append(button('Edit', () => openGem(row)), deleteGem(row.id));
      return [row.id, row.category, row.message, `${row.latitude}, ${row.longitude}`, date(row.expires_at),
        row.deleted_at ? 'Deleted' : row.hidden_at ? 'Hidden' : new Date(row.expires_at) <= new Date() ? 'Expired' : row.seeded ? 'Staff seed' : 'Live', actions];
    }));
  if (view === 'reports') return table(['Gem ID', 'Gem message', 'Reason', 'Reported', 'State', 'Actions'],
    rows.map((row) => {
      const actions = el('div');
      actions.append(button(row.resolved_at ? 'Reopen' : 'Resolve', () => change(
        `reports/${row.id}`, 'PATCH', { resolved: !row.resolved_at }, row.resolved_at ? 'Report reopened.' : 'Report resolved.'
      )));
      if (!row.gem_deleted) actions.append(deleteGem(row.gem_id));
      return [row.gem_id, row.message, row.reason, date(row.reported_at), row.resolved_at ? 'Resolved' : 'Open', actions];
    }));
  return table(['User ID', 'Username', 'Access', 'Actions'], rows.map((row) => {
    const action = row.restricted ? 'Restore access' : 'Restrict access';
    return [row.id, row.username || '—', row.restricted ? 'Restricted' : 'Active', button(action, () => {
      if (window.confirm(`${action} for ${row.username || row.id}?`)) {
        change(`users/${row.id}`, 'PATCH', { restricted: !row.restricted }, 'User access updated.');
      }
    }, !row.restricted)];
  }));
}

function deleteGem(id) {
  return button('Delete Gem', () => {
    if (window.confirm('Remove this Gem from the app? Its reports will remain available.')) {
      change(`gems/${id}`, 'DELETE', undefined, 'Gem deleted.');
    }
  }, true);
}

function openGem(row) {
  editing = row?.id ?? null;
  form.reset();
  byId('editor-title').textContent = editing ? 'Edit Gem' : 'Add Gem';
  byId('editor-error').textContent = '';
  if (row) {
    for (const field of ['category', 'message', 'latitude', 'longitude']) form.elements[field].value = row[field];
  }
  editor.showModal();
}

form.addEventListener('submit', (event) => {
  event.preventDefault();
  const fields = new FormData(form);
  const data = {
    category: fields.get('category'), message: fields.get('message'),
    latitude: Number(fields.get('latitude')), longitude: Number(fields.get('longitude')),
  };
  const expiry = fields.get('expires_at');
  if (expiry) data.expires_at = new Date(expiry).toISOString();
  change(editing ? `gems/${editing}` : 'gems', editing ? 'PUT' : 'POST', data, 'Gem saved.', true);
});

async function change(path, method, data, message, fromEditor = false) {
  if (working) return;
  working = true;
  const started = session;
  const save = form.querySelector('button[type="submit"]');
  save.disabled = true;
  byId('cancel').disabled = true;
  byId('editor-error').textContent = '';
  announce('Saving…');
  try {
    await request(path, method, data);
    if (session !== started) return;
    if (fromEditor && editor.open) editor.close();
    await load(undefined, message);
  } catch (error) {
    if (session !== started) return;
    if (fromEditor && editor.open) byId('editor-error').textContent = error.message;
    announce(error.message, true);
  } finally {
    save.disabled = false;
    byId('cancel').disabled = false;
    working = false;
  }
}
