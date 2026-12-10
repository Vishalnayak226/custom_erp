// 370.18: Settings › Add-ons - a partner's add-on, installed from its
// versioned manifest. Native ES module. List first; Install add-on is its own
// page (paste or upload the manifest, Test install, Send for approval); an
// add-on's own page holds its access, versions and requests, and the actions:
// Hand over, New secret, Pause / Resume, Roll back, Export, Revoke. Another admin approves
// every install, upgrade and rollback in Approvals; nothing changes before.
// Routes: /api/v1/addons/* (Admin, capability admin.api-credentials).
const search = new URL(import.meta.url).search;
const SCREEN = 'addons';
const BASE = '/api/v1/addons';
const esc = (s) => escapeHTMLText(s);
const { copyText, saveResponse } = await import('./api-docs-viewer.js' + search);

if (!document.querySelector('link[href*="api-access.css"]')) {
  await new Promise(done => {
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = `/api-access.css${search}`;
    link.onload = link.onerror = done;
    document.head.appendChild(link);
  });
}

const STATUS = {
  Pending: ['Waiting for approval', 'badge-secondary'],
  Active: ['Active', 'badge-success'],
  Paused: ['Paused', 'badge-warning'],
  Revoked: ['Revoked', 'badge-secondary'],
  Rejected: ['Rejected', 'badge-danger'],
  Failed: ['Failed', 'badge-danger'],
};
const KEY_STATE = { waiting_developer: 'Waiting for developer', active: 'In use', revoked: 'Revoked' };
const ACTION = { install: 'Install', upgrade: 'Upgrade', rollback: 'Roll back' };

function badge(status) {
  const [label, cls] = STATUS[status] || [status || '—', 'badge-secondary'];
  return `<span class="badge ${cls}">${esc(label)}</span>`;
}

function when(v) {
  if (!v) return '—';
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? String(v) : formatDateTime(d);
}

function send(path, method = 'GET', body) {
  const opts = { method };
  if (body !== undefined) opts.body = body;
  return apiFetch(BASE + path, opts);
}

function permChips(perms) {
  const keys = Object.keys(perms || {}).sort();
  if (!keys.length) return '—';
  return `<span class="api-chips">${keys.map(k => `<span class="api-chip${perms[k] === 'write' ? ' api-chip-write' : ''}">${esc(k)} · ${esc(perms[k] === 'write' ? 'Change' : 'View')}</span>`).join('')}</span>`;
}

// checkHTML is Test install's answer: each problem, or what would change.
function checkHTML(c) {
  if (!c.ok) {
    return `<p class="api-bad">Not ready</p><ul class="api-bad">${(c.problems || []).map(p => `<li>${esc(p)}</li>`).join('')}</ul>`;
  }
  const m = c.manifest || {};
  const head = `<p><strong>${esc(ACTION[c.action] || c.action)}</strong> ${esc(m.name)} ${c.installed_version ? `${esc(c.installed_version)} → ` : ''}${esc(m.version)}${c.wider ? ' <span class="badge badge-warning">Wider access</span>' : ''}</p>`;
  const rows = (c.changes || []).map(ch => `<tr><td>${esc(ch.kind)}</td><td>${esc(ch.what)}</td><td>${esc(ch.from || '—')}</td><td>${esc(ch.to || '—')}</td><td>${ch.wider ? '<span class="badge badge-warning">Wider</span>' : ''}</td></tr>`).join('');
  return head + (rows ? `<div class="table-wrapper"><table><thead><tr><th>Change</th><th>What</th><th>From</th><th>To</th><th></th></tr></thead><tbody>${rows}</tbody></table></div>` : '<p class="api-muted">No change.</p>');
}

async function renderAddonsView(container) {
  const { txnPagedSection, txnDone, txnRestorePane, txnPageOf } = await import('./txn-screen.js' + search);

  // ---- List -----------------------------------------------------------------
  const list = document.createElement('div');
  list.className = 'table-panel api-pad';
  list.innerHTML = '<div id="addon-list-body"><p class="api-muted">Loading…</p></div>';

  // ---- Install add-on ----------------------------------------------------
  const form = document.createElement('div');
  form.className = 'table-panel api-pad';
  form.innerHTML = `<div class="form-group"><label class="form-label" for="addon-manifest">Manifest</label>
      <textarea id="addon-manifest" class="form-input api-mono" rows="14" spellcheck="false"></textarea></div>
    <div class="api-actions"><label class="btn btn-outline">Upload<input type="file" id="addon-file" accept=".json,application/json" hidden></label>
      <button type="button" class="btn btn-outline" id="addon-test">Test install</button>
      <button type="button" class="btn btn-primary" id="addon-send" disabled>Send for approval</button></div>
    <div id="addon-check"></div>`;
  const q = (sel) => form.querySelector(sel);
  let testedText = null;
  const resetCheck = () => { testedText = null; q('#addon-send').disabled = true; };
  q('#addon-manifest').addEventListener('input', resetCheck);
  q('#addon-file').addEventListener('change', async (e) => {
    const file = e.target.files && e.target.files[0];
    if (!file) return;
    q('#addon-manifest').value = await file.text();
    e.target.value = '';
    resetCheck();
  });
  q('#addon-test').addEventListener('click', async () => {
    const text = q('#addon-manifest').value;
    const out = q('#addon-check');
    out.innerHTML = '<p class="api-muted">Checking…</p>';
    const r = await send('/check', 'POST', text);
    if (!r) return;
    if (!r.ok) { out.innerHTML = ''; await showApiError(r, 'The manifest was not checked.'); return; }
    const c = await r.json();
    out.innerHTML = checkHTML(c);
    testedText = c.ok ? text : null;
    q('#addon-send').disabled = !c.ok;
  });
  q('#addon-send').addEventListener('click', async () => {
    const text = q('#addon-manifest').value;
    if (testedText === null || text !== testedText) { resetCheck(); return; }
    q('#addon-send').disabled = true;
    const r = await send('', 'POST', text);
    if (!r) { q('#addon-send').disabled = false; return; }
    if (!r.ok) { q('#addon-send').disabled = false; await showApiError(r, 'The request was not sent.'); return; }
    q('#addon-manifest').value = '';
    q('#addon-check').innerHTML = '';
    resetCheck();
    showToast('Sent to Approvals.');
    txnDone(SCREEN);
    refreshList();
  });

  // ---- Add-on page --------------------------------------------------------
  const detail = document.createElement('div');
  const section = txnPagedSection({ id: SCREEN, title: 'Add-ons', page: 'Install add-on', count: 0,
    newLabel: 'Install add-on', form, list });
  const pane = document.createElement('div');
  pane.dataset.pane = 'detail';
  pane.className = 'hidden';
  pane.appendChild(detail);
  section.appendChild(pane);
  container.appendChild(section);
  // An add-on's own page is not rebuilt from history: a re-render lands on the list.
  if (txnPageOf(SCREEN, 'list') === 'detail') window.txnShowPane(`${SCREEN}:list`);
  else txnRestorePane(SCREEN);

  const setTitle = (text) => {
    const h = section.querySelector('.txn-page-only h1.txn-title');
    if (h) h.textContent = text;
  };
  section.querySelector('.page-section-actions').addEventListener('click', () => setTitle('Install add-on'));
  section.addEventListener('click', (e) => {
    if (e.target.closest('.txn-crumb')) refreshList();
  });

  let rows = [];
  async function refreshList() {
    const body = list.querySelector('#addon-list-body');
    const r = await send('');
    if (!r) return;
    if (!r.ok) { body.innerHTML = `<p class="api-muted">${r.status === 403 ? 'No access.' : 'Add-ons could not be loaded.'}</p>`; return; }
    rows = await r.json();
    const count = section.querySelector('.txn-count');
    if (count) count.textContent = String(rows.length);
    body.innerHTML = rows.length === 0 ? '<p class="api-muted">No add-ons yet.</p>'
      : `<div class="table-wrapper"><table><thead><tr><th>Add-on</th><th>Version</th><th>Status</th><th>Key</th><th>Changed</th></tr></thead><tbody>${rows.map(a => `<tr>
        <td><button type="button" class="api-link" data-open="${esc(a.id)}">${esc(a.name)}</button><div class="api-muted">${esc(a.publisher)}</div></td>
        <td>${esc(a.version || '—')}${a.pending_request ? ' <span class="badge badge-secondary">Request waiting</span>' : ''}</td>
        <td>${badge(a.status)}</td><td>${esc(KEY_STATE[a.key_state] || '—')}</td><td>${esc(when(a.updated_at))}</td></tr>`).join('')}</tbody></table></div>`;
  }
  list.addEventListener('click', (e) => {
    const open = e.target.closest('[data-open]');
    if (open) openDetail(open.dataset.open);
  });

  async function openDetail(id) {
    const row = rows.find(a => a.id === id);
    setTitle(row ? row.name : 'Add-on');
    window.txnShowPane(`${SCREEN}:detail`);
    detail.className = 'table-panel api-pad';
    detail.innerHTML = '<p class="api-muted">Loading…</p>';
    const r = await send('/' + encodeURIComponent(id));
    if (!r) return;
    if (!r.ok) { detail.innerHTML = ''; await showApiError(r, 'The add-on could not be loaded.'); return; }
    const a = await r.json();
    setTitle(a.name);
    const m = a.manifest || {};
    const inUse = a.status === 'Active' || a.status === 'Paused';
    const acts = [];
    if (inUse && a.key_state === 'waiting_developer') acts.push('<button type="button" class="btn btn-primary" data-addon-act="handover">Hand over</button>');
    if (inUse && a.webhook_id) acts.push('<button type="button" class="btn btn-outline" data-addon-act="secret">New secret</button>'); // 370.18
    if (a.status === 'Active') acts.push('<button type="button" class="btn btn-outline" data-addon-act="pause">Pause</button>');
    if (a.status === 'Paused') acts.push('<button type="button" class="btn btn-primary" data-addon-act="resume">Resume</button>');
    if (inUse && a.rollback_to && !a.pending_request) acts.push(`<button type="button" class="btn btn-outline" data-addon-act="rollback">Roll back to ${esc(a.rollback_to)}</button>`);
    acts.push('<button type="button" class="btn btn-outline" data-addon-act="export">Export</button>');
    if (a.status !== 'Revoked') acts.push('<button type="button" class="btn btn-danger" data-addon-act="revoke">Revoke</button>');
    const placements = (m.placements || []).map(p => `${esc(p.doctype)}: ${esc(p.title)}`).join(', ');
    detail.innerHTML = `<p>${badge(a.status)} <span class="api-muted">${esc(a.publisher)} · ${esc(a.version || '—')} · Key: ${esc(KEY_STATE[a.key_state] || '—')}</span></p>
      ${a.pending_request ? `<p class="api-muted">Waiting in Approvals: ${esc(a.pending_request)}</p>` : ''}
      ${a.last_error ? `<p class="api-bad">${esc(a.last_error)}</p>` : ''}
      <div class="table-wrapper"><table><tbody>
        <tr><th>Modules</th><td>${permChips(m.permissions)}</td></tr>
        <tr><th>Stores</th><td>${esc((m.stores || []).join(', ') || 'All stores')}</td></tr>
        <tr><th>Events</th><td>${esc((m.events || []).join(', ') || '—')}</td></tr>
        <tr><th>Webhook</th><td class="api-mono">${esc(m.webhook_url || '—')}</td></tr>
        <tr><th>Shown on</th><td>${placements || '—'}</td></tr></tbody></table></div>
      <div class="api-actions">${acts.join('')}</div>
      <div id="addon-handover"></div>
      <h2 class="section-title">Versions</h2>
      ${(a.versions || []).length ? `<div class="table-wrapper"><table><thead><tr><th>Version</th><th>Applied</th><th>Asked by</th><th>Approved by</th></tr></thead><tbody>${a.versions.map(v => `<tr>
        <td>${esc(v.version)}</td><td>${esc(when(v.applied_at))}</td><td>${esc(v.requested_by)}</td><td>${esc(v.approved_by)}</td></tr>`).join('')}</tbody></table></div>` : '<p class="api-muted">None applied yet.</p>'}
      <h2 class="section-title">Requests</h2>
      ${(a.requests || []).length ? `<div class="table-wrapper"><table><thead><tr><th>Request</th><th>Change</th><th>Status</th><th>Asked by</th><th>When</th></tr></thead><tbody>${a.requests.map(x => `<tr>
        <td class="api-mono">${esc(x.id)}</td><td>${esc(ACTION[x.action] || x.action)} ${esc(x.version)}</td><td>${esc(x.status)}</td><td>${esc(x.requested_by)}</td><td>${esc(when(x.created_at))}</td></tr>`).join('')}</tbody></table></div>` : '<p class="api-muted">None.</p>'}`;
    detail.querySelector('.api-actions').addEventListener('click', (e) => {
      const btn = e.target.closest('[data-addon-act]');
      if (btn) act(a, btn.dataset.addonAct);
    });
  }

  async function act(a, what) {
    const path = '/' + encodeURIComponent(a.id) + '/' + what;
    if (what === 'export') {
      const r = await send(path);
      if (!r) return;
      if (!r.ok) { await showApiError(r, 'The export was not made.'); return; }
      await saveResponse(r, `addon-${a.id}.json`);
      return;
    }
    if (what === 'revoke' && !(await showCustomConfirm(`Revoke ${a.name}? Its key and webhook stop for good.`))) return;
    if (what === 'pause' && !(await showCustomConfirm(`Pause ${a.name}? Its key and webhook stop until you resume it.`))) return;
    if (what === 'secret' && !(await showCustomConfirm(`New webhook secret for ${a.name}? The old one stops at once.`))) return;
    const r = await send(path, 'POST');
    if (!r) return;
    if (!r.ok) { await showApiError(r, 'That did not work.'); return; }
    if (what === 'handover' || what === 'secret') {
      const h = await r.json();
      const box = detail.querySelector('#addon-handover');
      box.innerHTML = `${h.developer_link ? `<p class="api-muted">One use. Valid until ${esc(when(h.expires_at))}.</p>
        <div class="api-keybox"><span class="api-mono">${esc(h.developer_link)}</span><button type="button" class="btn btn-primary btn-sm" data-copy="${esc(h.developer_link)}">Copy</button></div>` : ''}
        ${h.webhook_secret ? `<p class="api-muted">Webhook signing secret${h.developer_link ? '' : ' · shown once'}</p><div class="api-keybox"><span class="api-mono">${esc(h.webhook_secret)}</span><button type="button" class="btn btn-outline btn-sm" data-copy="${esc(h.webhook_secret)}">Copy</button></div>` : ''}`;
      box.onclick = async (e) => {
        const btn = e.target.closest('[data-copy]');
        if (btn) showToast(await copyText(btn.dataset.copy) ? 'Copied.' : 'Select and copy.');
      };
      return;
    }
    showToast(what === 'rollback' ? 'Sent to Approvals.' : 'Done.');
    await openDetail(a.id);
    refreshList();
  }

  await refreshList();
}

export { renderAddonsView };
