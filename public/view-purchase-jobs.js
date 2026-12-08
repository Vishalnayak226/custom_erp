// Procurement › Purchase to Store (474.8): a file of SKU / Qty / Price /
// Store qty becomes one Draft purchase order; the job then shows each next
// step and who does it, with a link to the screen where that person does it.
// List first; New is its own page, and so is each job.
const { txnPagedSection, txnRestorePane, txnPageOf } = await import('./txn-screen.js' + new URL(import.meta.url).search);

const PJ_API = '/api/v1/procurement/purchase-jobs';
const PJ_SCREEN = 'purchase-jobs-screen';
const PJ_OPEN = 'erp_purchase_job_open';
const pjEsc = v => escapeHTMLText(v == null ? '' : String(v));
const pjBadge = (status, done) => {
  const s = String(status || '').toLowerCase();
  const cls = done ? 'badge-success' : /stopped|cancel|reject|deleted/.test(s) ? 'badge-danger' : 'badge-secondary';
  return `<span class="badge ${cls}">${pjEsc(status || '-')}</span>`;
};

async function renderPurchaseJobsView(container) {
  await loadViewStyles('view-purchase-jobs.css');
  const jobs = await loadJobs();
  if (!jobs) return;
  const list = document.createElement('div');
  list.className = 'table-panel pj-table';
  drawList(list, jobs);

  const form = document.createElement('div');
  form.className = 'table-panel pj-pane';
  form.innerHTML = `<div class="pj-fields">
      <div class="form-group"><label class="form-label" for="pj-vendor">Vendor</label><input id="pj-vendor" class="form-input" autocomplete="off"></div>
      <div class="form-group"><label class="form-label" for="pj-warehouse">Receive at</label><input id="pj-warehouse" class="form-input" autocomplete="off"></div>
      <div class="form-group"><label class="form-label" for="pj-store">Store</label><input id="pj-store" class="form-input" autocomplete="off"></div>
      <div class="form-group"><label class="form-label" for="pj-file">File</label><input id="pj-file" type="file" class="form-input" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"></div>
    </div>
    <div class="pj-bar"><button type="button" class="btn btn-primary" id="pj-check">Check</button>
      <button type="button" class="btn btn-secondary" id="pj-template">Template</button></div>
    <div id="pj-preview"></div>`;

  const jobPane = document.createElement('div');
  jobPane.className = 'hidden';
  jobPane.dataset.pane = 'job';
  jobPane.innerHTML = '<div class="table-panel pj-pane" id="pj-job"></div>';

  const section = txnPagedSection({ id: PJ_SCREEN, title: 'Purchase to Store', page: 'New job', count: jobs.length, newLabel: 'New job', form, list });
  section.appendChild(jobPane);
  container.appendChild(section);
  const pageTitle = section.querySelector('.txn-page-only .txn-title');
  section.querySelector('.page-section-actions button')?.addEventListener('click', () => { if (pageTitle) pageTitle.textContent = 'New job'; });
  txnRestorePane(PJ_SCREEN);
  attachLinkTypeahead(form.querySelector('#pj-vendor'), 'Vendor');
  attachLinkTypeahead(form.querySelector('#pj-warehouse'), 'Location');
  attachLinkTypeahead(form.querySelector('#pj-store'), 'Location');

  const openJob = async (id, push = true) => {
    try { sessionStorage.setItem(PJ_OPEN, id); } catch (_) { /* storage can be disabled */ }
    if (pageTitle) pageTitle.textContent = id;
    if (push) window.txnShowPane(`${PJ_SCREEN}:job`);
    await drawJob(section.querySelector('#pj-job'), id);
  };
  // A reload on a job's page draws that job again.
  if (txnPageOf(PJ_SCREEN, 'list') === 'job') {
    let id = '';
    try { id = sessionStorage.getItem(PJ_OPEN) || ''; } catch (_) { /* storage can be disabled */ }
    if (id) openJob(id, false); else window.txnShowPane(`${PJ_SCREEN}:list`);
  }
  list.addEventListener('click', e => { const row = e.target.closest('[data-pj-open]'); if (row) openJob(row.dataset.pjOpen); });
  list.addEventListener('keydown', e => { const row = e.target.closest('[data-pj-open]'); if (row && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); openJob(row.dataset.pjOpen); } });

  form.querySelector('#pj-template').addEventListener('click', () => {
    const url = URL.createObjectURL(new Blob(['SKU,Qty,Price,Store qty\n'], { type: 'text/csv' }));
    const a = Object.assign(document.createElement('a'), { href: url, download: 'purchase-to-store.csv' });
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
  ['#pj-vendor', '#pj-warehouse', '#pj-store', '#pj-file'].forEach(sel => form.querySelector(sel).addEventListener('change', () => { form.querySelector('#pj-preview').innerHTML = ''; }));

  const send = async dryRun => {
    const file = form.querySelector('#pj-file').files[0];
    if (!file) { showToast('Choose the file.'); return null; }
    const fd = new FormData();
    fd.append('file', file, file.name);
    fd.append('vendor', form.querySelector('#pj-vendor').value.trim());
    fd.append('warehouse', form.querySelector('#pj-warehouse').value.trim());
    fd.append('store', form.querySelector('#pj-store').value.trim());
    fd.append('dry_run', dryRun ? 'true' : 'false');
    const r = await apiUpload(PJ_API, fd);
    if (!r) return null;
    const body = await r.clone().json().catch(() => null);
    if (r.ok || (body && Array.isArray(body.problems) && body.problems.length)) return body;
    await showApiError(r, dryRun ? 'The file could not be checked.' : 'The job could not start.');
    return null;
  };

  form.querySelector('#pj-check').addEventListener('click', e => guardAgainstDoubleSubmit(e.currentTarget, 'Checking...', async () => {
    const p = await send(true);
    if (p) drawPreview(form.querySelector('#pj-preview'), p);
  }));
  form.addEventListener('click', e => {
    const start = e.target.closest('#pj-start');
    if (!start) return;
    guardAgainstDoubleSubmit(start, 'Starting...', async () => {
      const p = await send(false);
      if (!p) return;
      if (p.problems && p.problems.length) { drawPreview(form.querySelector('#pj-preview'), p); return; }
      showToast(p.existing ? 'This file was already started: here is its job.' : `Draft PO ${p.job.po_id} made.`);
      form.querySelector('#pj-preview').innerHTML = '';
      form.querySelector('#pj-file').value = '';
      const fresh = await loadJobs();
      if (fresh) {
        drawList(list, fresh);
        const count = section.querySelector('.txn-count');
        if (count) count.textContent = fresh.length;
      }
      await openJob(p.job.id);
    });
  });
}

async function loadJobs() {
  const res = await apiFetch(PJ_API);
  if (!res) return null;
  if (!res.ok) { await showApiError(res, 'The jobs could not load.'); return null; }
  return (await res.json()).jobs || [];
}

function drawList(list, jobs) {
  list.innerHTML = `<table><thead><tr><th>Job</th><th>Started</th><th>Vendor</th><th>Receive at</th><th>Store</th><th>PO</th><th>PO status</th><th>Transfer</th></tr></thead><tbody>${jobs.length === 0
    ? '<tr><td colspan="8" class="text-muted">No jobs yet.</td></tr>'
    : jobs.map(j => `<tr class="pj-list-row" tabindex="0" data-pj-open="${pjEsc(j.id)}"><td>${pjEsc(j.id)}</td><td>${pjEsc(formatDateTime(j.created_at))}</td>
      <td>${pjEsc(j.vendor_name || j.vendor)}</td><td>${pjEsc(j.warehouse_name || j.warehouse)}</td><td>${pjEsc(j.store_name || '')}</td>
      <td>${pjEsc(j.po_number || j.po_id)}</td><td>${pjBadge(j.po_status)}</td><td>${j.store ? pjBadge(j.transfer_status || 'Not made') : ''}</td></tr>`).join('')}</tbody></table>`;
}

function drawPreview(box, p) {
  const problems = p.problems || [];
  if (problems.length) {
    box.innerHTML = `<p class="pj-bad">${problems.length} problem${problems.length === 1 ? '' : 's'} · fix the file and check again</p>
      <div class="table-wrapper pj-table"><table><thead><tr><th class="num">Row</th><th>Column</th><th>Problem</th></tr></thead><tbody>${
        problems.map(x => `<tr><td class="num">${x.row ? pjEsc(x.row) : '-'}</td><td>${pjEsc(x.column)}</td><td>${pjEsc(x.reason)}</td></tr>`).join('')}</tbody></table></div>`;
    return;
  }
  const rows = p.rows || [];
  const store = document.getElementById('pj-store')?.value.trim();
  box.innerHTML = `<p class="pj-sum">${rows.length} line${rows.length === 1 ? '' : 's'} · ${pjEsc(p.units)} units${store ? ` · ${pjEsc(p.store_units)} to the store` : ''}</p>
    <div class="table-wrapper pj-table"><table><thead><tr><th class="num">Row</th><th>SKU</th><th>Item</th><th class="num">Qty</th><th class="num">Price</th>${store ? '<th class="num">Store qty</th>' : ''}</tr></thead><tbody>${
      rows.map(r => `<tr><td class="num">${pjEsc(r.row)}</td><td>${pjEsc(r.sku)}</td><td>${pjEsc(r.name)}</td><td class="num">${pjEsc(r.qty)}</td>
        <td class="num">${r.has_price ? pjEsc(r.price) : '<span class="text-muted">item cost</span>'}</td>${store ? `<td class="num">${pjEsc(r.store_qty < 0 ? r.qty : r.store_qty)}</td>` : ''}</tr>`).join('')}</tbody></table></div>
    <div class="pj-bar"><button type="button" class="btn btn-primary" id="pj-start">Start</button></div>`;
}

async function drawJob(box, id) {
  box.innerHTML = '<p class="pj-sum">Loading&hellip;</p>';
  const res = await apiFetch(`${PJ_API}/${encodeURIComponent(id)}`);
  if (!box.isConnected) return;
  if (!res) { box.innerHTML = ''; return; }
  if (!res.ok) { box.innerHTML = '<p class="pj-sum">The job could not load.</p>'; await showApiError(res, 'The job could not load.'); return; }
  const j = await res.json();
  const steps = j.steps || [];
  const label = { po: 'Purchase orders', receive: 'Receive', 'make-transfer': 'Make transfer', transfers: 'Stock movement' };
  box.innerHTML = `<p class="pj-sum">${pjEsc(j.vendor_name || j.vendor)} · ${pjEsc(j.warehouse_name || j.warehouse)}${j.store ? ` → ${pjEsc(j.store_name || j.store)}` : ''} · ${pjEsc(j.units)} units · ${pjEsc(j.created_by)} ${pjEsc(formatDateTime(j.created_at))}</p>
    ${j.next ? `<p class="pj-sum">Next: <b>${pjEsc(j.next)}</b></p>` : '<p class="pj-sum"><b>Done</b></p>'}
    <div class="table-wrapper pj-table"><table><thead><tr><th class="num">#</th><th>Step</th><th>Status</th><th>Quantity</th><th>Who</th><th>Documents</th><th></th></tr></thead><tbody>${
      steps.map((s, i) => `<tr><td class="num pj-step-no">${i + 1}</td><td>${pjEsc(s.title)}</td><td>${pjBadge(s.status, s.done)}</td><td>${pjEsc(s.qty)}</td><td>${pjEsc(s.owner)}</td>
        <td><span class="pj-docs">${(s.docs || []).map(d => `<span>${copyableCell(d.number || d.id, d.number || d.id)}${d.status && s.key === 'receive' ? ` <span class="text-muted">${pjEsc(d.status)}</span>` : ''}</span>`).join('')}</span></td>
        <td>${s.action ? `<button type="button" class="btn ${s.action === 'make-transfer' || s.action === 'receive' ? 'btn-primary' : 'btn-secondary'}" data-pj-act="${pjEsc(s.action)}">${label[s.action] || 'Open'}</button>` : ''}</td></tr>`).join('')}</tbody></table></div>
    <div class="pj-bar"><button type="button" class="btn btn-secondary" id="pj-refresh">Refresh</button></div>`;
  box.querySelector('#pj-refresh').addEventListener('click', () => drawJob(box, id));
  box.onclick = async e => {
    const b = e.target.closest('[data-pj-act]');
    if (!b) return;
    const act = b.dataset.pjAct;
    if (act === 'po') { renderView('purchase-orders'); return; }
    if (act === 'receive') {
      try { sessionStorage.setItem('stage55-grn-source-po', String(j.po_id)); } catch (_) { /* storage can be disabled */ }
      renderView('grn');
      return;
    }
    if (act === 'transfers') { renderView('transfers'); return; }
    if (act === 'make-transfer') {
      const step = steps.find(s => s.action === 'make-transfer');
      if (!await showCustomConfirm(`A draft transfer to ${j.store_name || j.store} for what is in stock now (${step ? step.qty : ''}). The warehouse dispatches it on Stock Movement.`, 'Make transfer')) return;
      await guardAgainstDoubleSubmit(b, 'Making...', async () => {
        const r = await apiFetch(`${PJ_API}/${encodeURIComponent(id)}/transfer`, { method: 'POST', commandKey: 'procurement.purchase_job.transfer' });
        if (!r) return;
        if (!r.ok) { await showApiError(r, 'The transfer could not be made.'); return; }
        showToast('Draft transfer made.');
        await drawJob(box, id);
      });
    }
  };
}

export { renderPurchaseJobsView };
