// 419.8: Settings › Migration history. The old system's past documents - a
// Tally day book (XML) or a sheet of voucher lines - from a start date to the
// cut-over (engines/import_migration_history.go). The run is checked first:
// every ledger needs an ERP account, every item a SKU, every godown a
// location; the owner names what was not found. Post sends the documents in
// date order, a slice at a time, while the page is open. Then the old books'
// closing trial balance and stock summary are added; Finish ties out (ledgers
// to the paisa, stock quantities exact, value within Rs 1 a SKU), carries the
// bills still open and locks every period to the cut-over.

const SCREEN = 'migration-history';
const API = '/api/v1/admin/migration/history';
const esc = (s) => escapeHTMLText(String(s ?? ''));
const num = (n) => esc(formatNumber(n || 0));
const when = (v) => { const d = v ? new Date(v) : null; return d && !Number.isNaN(d.getTime()) ? formatDateTime(d) : ''; };
let openRunID = '';
let stepping = ''; // the run this page is posting

adoptCss('migration-history-css', `
.mh-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; padding: 12px 16px; }
.mh-notes { margin: 0; padding: 0 16px 12px 32px; }
.mh-new { padding: 24px; display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; }
.mh-new .form-group, .mh-tools .form-group { margin: 0; }
.mh-tools { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 8px 12px; padding: 12px 16px; }
.mh-bar { width: 100%; max-width: 320px; height: 8px; }
.mh-pick { min-width: 10em; max-width: 260px; }
.mh-stop { color: var(--color-danger, #b42318); }
`);

function openRun(id) {
  openRunID = id || '';
  if (typeof setActiveMenu === 'function') setActiveMenu('menu-migration-history');
  renderView(SCREEN);
}

export async function renderMigrationHistoryView(container) {
  const id = openRunID;
  openRunID = '';
  if (id) { await renderRun(container, id); return; }
  const res = await apiFetch(API);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'History runs not loaded.'); return; }
  const runs = await res.json();
  const { txnPagedSection, txnRestorePane } = await import('./txn-screen.js' + new URL(import.meta.url).search);

  const form = document.createElement('div');
  form.className = 'table-panel mh-new';
  form.innerHTML = `
    <div class="form-group"><label class="form-label" for="mh-start">Start date</label>
      <input id="mh-start" type="date" class="form-input"></div>
    <div class="form-group"><label class="form-label" for="mh-cut">Cut-over date</label>
      <input id="mh-cut" type="date" class="form-input"></div>
    <div class="form-group"><label class="form-label" for="mh-files">Day book</label>
      <input id="mh-files" type="file" class="form-input" multiple accept=".xml,.xlsx,.csv,.txt,.zip"></div>
    <button type="button" class="btn btn-primary" id="mh-read">Read</button>`;
  form.querySelector('#mh-read').addEventListener('click', (event) => {
    const files = [...form.querySelector('#mh-files').files];
    const start = form.querySelector('#mh-start').value;
    const cut = form.querySelector('#mh-cut').value;
    if (!start || !cut) { showToast('Give both dates.'); return; }
    if (!files.length) { showToast('Choose the day book.'); return; }
    guardAgainstDoubleSubmit(event.currentTarget, 'Reading…', async () => {
      const fd = new FormData();
      fd.append('start_date', start);
      fd.append('cutover_date', cut);
      files.forEach(f => fd.append('file', f, f.name));
      const r = await apiUpload(API, fd, 300000).catch(() => null);
      if (!r) { showToast('Files not sent.'); return; }
      if (!r.ok) { await showApiError(r, 'Day book not read.'); return; }
      openRun((await r.json()).id);
    });
  });

  const list = document.createElement('div');
  list.className = 'table-panel';
  list.innerHTML = `<div class="table-wrapper"><table>
    <thead><tr><th>Started</th><th>File</th><th>From</th><th>To</th><th>Status</th><th>Documents</th><th></th></tr></thead>
    <tbody>${runs.length === 0 ? '<tr><td colspan="7" class="text-muted">No history yet</td></tr>' : runs.map(r => `<tr>
      <td>${esc(when(r.created_at || r.started_at))}</td><td>${esc(r.file_name)}</td><td>${esc(r.start_date)}</td><td>${esc(r.cutover_date)}</td>
      <td>${esc(r.status)}</td><td>${num(r.success_rows)} / ${num(r.total_rows)}</td>
      <td><button type="button" class="action-btn" data-mh-open="${esc(r.id)}">Open</button></td></tr>`).join('')}</tbody></table></div>`;
  list.addEventListener('click', (e) => {
    const b = e.target.closest('[data-mh-open]');
    if (b) openRun(b.dataset.mhOpen);
  });

  container.appendChild(txnPagedSection({ id: SCREEN, title: 'Migration history', page: 'New history', count: runs.length,
    newLabel: 'New history', form, list }));
  txnRestorePane(SCREEN);
}

// ---- one run ----------------------------------------------------------------

async function loadRun(id) {
  const r = await apiFetch(API + '/' + encodeURIComponent(id));
  if (!r) return null;
  if (!r.ok) { await showApiError(r, 'History run not loaded.'); return null; }
  return r.json();
}

const KIND_LABEL = { ledger: 'Ledger', type: 'Voucher type', item: 'Item', location: 'Godown' };
const CHOICE_KEY = { ledger: 'ledgers', type: 'types', item: 'items', location: 'locations' };

async function renderRun(container, id) {
  let run = await loadRun(id);
  if (!run) return;
  const panel = document.createElement('div');
  container.appendChild(panel);
  const choices = JSON.parse(JSON.stringify(run.choices || {}));
  let dirty = false;
  let found = null; // documents found by the search
  let query = '';

  const pickFor = (u, i) => {
    const key = CHOICE_KEY[u.kind];
    const cur = (choices[key] || {})[u.name] || '';
    const label = `${KIND_LABEL[u.kind] || u.kind} ${u.name}`;
    if (u.kind === 'ledger') {
      return `<select class="form-select mh-pick" data-mh-pick="${i}" aria-label="Account for ${esc(label)}">
        <option value="">Choose…</option>${(run.accounts || []).map(a => `<option value="${esc(a.code)}"${a.code === cur ? ' selected' : ''}>${esc(a.code)} · ${esc(a.name)}</option>`).join('')}</select>`;
    }
    if (u.kind === 'type') {
      return `<select class="form-select mh-pick" data-mh-pick="${i}" aria-label="Class for ${esc(label)}">
        <option value="">Choose…</option>${(run.classes || []).map(c => `<option${c === cur ? ' selected' : ''}>${esc(c)}</option>`).join('')}</select>`;
    }
    if (u.kind === 'location' && u.name === '(no godown)') {
      return `<input class="form-input mh-pick" data-mh-default value="${esc(choices.location || '')}" placeholder="Location code" aria-label="Location for lines with no godown">`;
    }
    return `<input class="form-input mh-pick" data-mh-pick="${i}" value="${esc(cur)}" placeholder="${u.kind === 'item' ? 'SKU' : 'Location code'}" aria-label="${esc(label)}">`;
  };

  const draw = () => {
    const rep = run.report || {};
    const st = run.status;
    const checked = st === 'Checked';
    const posting = st === 'Posting';
    const tying = st === 'Posted' || st === 'Mismatch';
    const unknown = rep.unknown || [];
    const toFix = unknown.length + (rep.problem_count || 0);
    const classes = Object.entries(rep.by_class || {}).map(([k, n]) => `${esc(k)} ${num(n)}`).join(' · ');
    const to = run.tieout;
    const pct = run.total_rows ? Math.floor((run.success_rows || 0) * 100 / run.total_rows) : 0;
    panel.innerHTML = `<div class="page-section-bar"><h1 class="page-title">Migration history · ${esc(run.file_name)}</h1>
        <span class="page-section-actions"><button type="button" class="btn btn-secondary" data-mh-back>Back</button>
        ${checked ? `<button type="button" class="btn btn-secondary" data-mh-discard>Discard</button>
          <button type="button" class="btn ${dirty ? 'btn-primary' : 'btn-secondary'}" data-mh-check>Check again</button>
          <button type="button" class="btn btn-primary" data-mh-post${toFix && !dirty ? ' disabled' : ''}>Post</button>` : ''}
        ${posting && stepping !== id ? '<button type="button" class="btn btn-primary" data-mh-go>Continue</button>' : ''}
        ${tying && to ? '<button type="button" class="btn btn-primary" data-mh-finish>Finish</button>' : ''}</span></div>
      <div class="table-panel"><div class="mh-head"><strong>${esc(rep.source)}</strong>
        <span>${esc(run.start_date)} to ${esc(run.cutover_date)}</span><span>${esc(st)}</span>
        <span class="text-muted">${esc(run.message)}</span></div>
        ${classes ? `<div class="mh-head text-muted">${classes}</div>` : ''}
        ${posting || st === 'Posted' ? `<div class="mh-head"><progress class="mh-bar" max="100" value="${pct}" aria-label="Posted"></progress>
          <span>${num(run.success_rows)} / ${num(run.total_rows)}</span></div>` : ''}
        ${run.stopped ? `<div class="mh-head mh-stop">${esc(run.stopped)}</div>` : ''}
        ${(rep.notes || []).length ? `<ul class="mh-notes text-muted">${rep.notes.map(n => `<li>${esc(n)}</li>`).join('')}</ul>` : ''}</div>
      ${checked && unknown.length ? `<div class="table-panel"><div class="mh-head"><strong>Not found</strong></div><div class="table-wrapper"><table>
        <thead><tr><th>Kind</th><th>Name</th><th>Lines</th><th>Use</th></tr></thead>
        <tbody>${unknown.map((u, i) => `<tr><td>${esc(KIND_LABEL[u.kind] || u.kind)}</td><td>${esc(u.name)}</td><td>${num(u.count)}</td><td>${pickFor(u, i)}</td></tr>`).join('')}</tbody></table></div></div>` : ''}
      ${(rep.problems || []).length ? `<div class="table-panel"><div class="mh-head"><strong>Problems · ${num(rep.problem_count)}</strong></div>
        <ul class="mh-notes">${rep.problems.map(p => `<li>${esc(p)}</li>`).join('')}</ul></div>` : ''}
      ${tying ? `<div class="table-panel"><div class="mh-tools">
        <div class="form-group"><label class="form-label" for="mh-closing">Closing figures</label>
          <input id="mh-closing" type="file" class="form-input" accept=".xlsx,.csv,.txt,.zip"></div>
        <button type="button" class="btn btn-secondary" data-mh-closing>Tie out</button>
        ${to && to.value_only ? `<button type="button" class="btn btn-secondary" data-mh-values>Use old stock values · ${num(to.value_only)}</button>` : ''}</div></div>` : ''}
      ${to ? `<div class="table-panel"><div class="mh-head"><strong>Tie-out at ${esc(to.at)}</strong>
        <span>Ledgers ${num(to.accounts)} · SKUs ${num(to.skus)}</span>
        <span>${to.matched ? 'All agree' : `${num((to.diffs || []).length)} differ`}</span>
        ${to.open_bills ? `<span class="text-muted">${esc(to.open_bills)}</span>` : ''}
        ${(to.locked || []).length ? `<span class="text-muted">Locked: ${esc(to.locked.join(', '))}</span>` : ''}</div>
        ${(to.diffs || []).length ? `<div class="table-wrapper"><table><thead><tr><th>Kind</th><th>Name</th><th>Old books</th><th>ERP</th><th></th></tr></thead>
          <tbody>${to.diffs.map(d => `<tr><td>${esc(d.kind === 'stock' ? 'Stock' : 'Ledger')}</td><td>${esc(d.name)}</td><td>${esc(d.source)}</td><td>${esc(d.erp)}</td><td>${esc(d.note)}</td></tr>`).join('')}</tbody></table></div>` : ''}</div>` : ''}
      ${!checked && st !== 'Discarded' ? `<div class="table-panel"><div class="mh-tools">
        <div class="form-group"><label class="form-label" for="mh-q">Find a document</label>
          <input id="mh-q" type="search" class="form-input" value="${esc(query)}" placeholder="Number, party or type"></div>
        <button type="button" class="btn btn-secondary" data-mh-find>Find</button></div>
        ${found ? `<div class="table-wrapper"><table><thead><tr><th>Date</th><th>Type</th><th>Number</th><th>Party</th><th>Total</th><th>Series</th></tr></thead>
          <tbody>${found.length === 0 ? '<tr><td colspan="6" class="text-muted">None found</td></tr>' : found.map(d => `<tr><td>${esc(d.date)}</td><td>${esc(d.type)}</td>
            <td>${esc(d.number)}</td><td>${esc(d.party)}</td><td>${esc(formatNumber(d.total || 0))}</td><td>${esc(d.series)}</td></tr>`).join('')}</tbody></table></div>` : ''}</div>` : ''}`;
  };

  const changed = () => {
    dirty = true;
    const b = panel.querySelector('[data-mh-check]');
    if (b) { b.classList.add('btn-primary'); b.classList.remove('btn-secondary'); }
    const p = panel.querySelector('[data-mh-post]');
    if (p) p.disabled = false;
  };

  panel.addEventListener('change', (e) => {
    const t = e.target;
    if (t.dataset.mhDefault !== undefined) { choices.location = t.value.trim(); changed(); return; }
    if (t.dataset.mhPick === undefined) return;
    const u = (run.report.unknown || [])[Number(t.dataset.mhPick)];
    if (!u) return;
    const key = CHOICE_KEY[u.kind];
    choices[key] = choices[key] || {};
    if (t.value.trim()) choices[key][u.name] = t.value.trim();
    else delete choices[key][u.name];
    changed();
  });

  const call = async (path, body, failText) => {
    const r = await apiFetch(API + '/' + encodeURIComponent(id) + '/' + path, { method: 'POST', body: JSON.stringify(body || {}) });
    if (!r) return false;
    if (!r.ok) { await showApiError(r, failText); run = await loadRun(id) || run; draw(); return false; }
    run = await r.json();
    return true;
  };

  const check = async () => {
    if (!await call('check', { choices }, 'Not checked.')) return false;
    dirty = false;
    draw();
    return true;
  };

  // post calls the server until every document is posted or one stops it;
  // it stops too when the page shows something else.
  const post = async () => {
    stepping = id;
    draw();
    try {
      while (stepping === id && panel.isConnected) {
        if (!await call('post', {}, 'Posting stopped.')) break;
        if (panel.isConnected) draw();
        if (run.status !== 'Posting' || run.stopped) break;
      }
    } finally {
      if (stepping === id) stepping = '';
      if (panel.isConnected) draw();
    }
    if (run.status === 'Posted') showToast(run.message);
  };

  panel.addEventListener('click', async (e) => {
    if (e.target.closest('[data-mh-back]')) { stepping = ''; openRun(''); return; }
    const b = e.target.closest('[data-mh-check],[data-mh-post],[data-mh-go],[data-mh-discard],[data-mh-closing],[data-mh-values],[data-mh-finish],[data-mh-find]');
    if (!b) return;
    if (b.matches('[data-mh-find]')) {
      query = panel.querySelector('#mh-q').value.trim();
      const r = await apiFetch(API + '/' + encodeURIComponent(id) + '/documents?q=' + encodeURIComponent(query));
      if (!r) return;
      if (!r.ok) { await showApiError(r, 'Not found.'); return; }
      found = await r.json();
      draw();
      return;
    }
    b.disabled = true;
    if (b.matches('[data-mh-check]')) { if (!await check()) b.disabled = false; return; }
    if (b.matches('[data-mh-go]')) { await post(); return; }
    if (b.matches('[data-mh-discard]')) {
      if (!await showCustomConfirm('Discard this run? Nothing was posted.', 'Discard')) { b.disabled = false; return; }
      if (await call('discard', {}, 'Not discarded.')) openRun('');
      return;
    }
    if (b.matches('[data-mh-post]')) {
      if (dirty && !await check()) { b.disabled = false; return; }
      const n = (run.report || {}).vouchers || 0;
      if ((run.report.unknown || []).length || run.report.problem_count) { showToast('Fix what is listed first.'); draw(); return; }
      if (!await showCustomConfirm(`Post ${formatNumber(n)} documents from ${run.start_date} to ${run.cutover_date}? Each goes on its own date.`, 'Post')) { draw(); return; }
      await post();
      return;
    }
    if (b.matches('[data-mh-closing]')) {
      const f = (panel.querySelector('#mh-closing').files || [])[0];
      if (!f) { showToast('Choose the closing file.'); b.disabled = false; return; }
      const fd = new FormData();
      fd.append('file', f, f.name);
      const r = await apiUpload(API + '/' + encodeURIComponent(id) + '/closing', fd, 120000).catch(() => null);
      if (!r) { showToast('File not sent.'); draw(); return; }
      if (!r.ok) { await showApiError(r, 'Closing figures not read.'); draw(); return; }
      run = await r.json();
      draw();
      return;
    }
    if (b.matches('[data-mh-values]')) {
      if (!await showCustomConfirm('Set these SKUs to the old books’ closing value? Quantities stay as they are.', 'Use old values')) { draw(); return; }
      if (await call('stock-values', {}, 'Values not taken.')) draw();
      return;
    }
    if (b.matches('[data-mh-finish]')) {
      if (!await showCustomConfirm(`Finish? Every period from ${run.start_date} to ${run.cutover_date} is locked.`, 'Finish')) { draw(); return; }
      if (await call('finish', {}, 'Not finished.')) { draw(); showToast(run.message); }
    }
  });

  draw();
}
