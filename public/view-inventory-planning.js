// Item 323.13 (ask 331, 2026-11-28): the planning pages. "All recommended
// approved & Builldall of above" - D12: a Planning Home with the exception
// tiles, and Proposals, Runs and Readiness each on its own page, all under
// Inventory. Policies, events and forecast overrides are record lists
// (PlanningPolicy, PlanningEvent, ForecastOverride) linked from the sidebar.
//
//   inventory-planning            - Home: tiles and Run now.
//   inventory-planning:proposals  - the run's lines: why, review, approve.
//   inventory-planning:runs       - each run, its counts and exceptions.
//   inventory-planning:readiness  - what stops a location or item being planned.
//
// Approving makes Draft purchase orders and stock requests (D10: nothing is
// approved by itself); the engine refuses a line whose stock moved since the
// planner saw it, and the page lists each refusal.

const { txnPagedSection, txnRestorePane } = await import('./txn-screen.js' + new URL(import.meta.url).search);

const VIEW = 'inventory-planning';
const LINES = 'planning-lines';
const RUNS = 'planning-runs';
const READY = 'planning-readiness';

const PLAN_STATUS = {
  Proposed: ['To review', 'badge-warning'], Reviewed: ['Reviewed', 'badge-success'], Converted: ['Approved', 'badge-success'],
  Rejected: ['Rejected', 'badge-danger'], Excluded: ['Excluded', 'badge-secondary']
};

const planFilter = { status: 'Open', loc: '', urgent: false };
let planLines = []; // the Proposals page's rows
let planRuns = []; // the Runs page's rows
let planIssues = []; // the Readiness page's rows

const h = v => escapeHTMLText(v == null ? '' : String(v));
const qty = n => `${Math.round(Number(n) || 0)}`;
const num2 = n => { const v = Number(n) || 0; return Number.isInteger(v) ? `${v}` : v.toFixed(2); };
const mayPlan = () => canDo('update', 'SupplyProposal');
const mayApprove = () => mayPlan() && canDo('create', 'PurchaseOrder') && canDo('create', 'TransferOrder');
const isOpen = p => p.status === 'Proposed' || p.status === 'Reviewed';
const lineQty = p => (p.approved_qty > 0 ? p.approved_qty : p.suggested_qty);

async function planPost(path, body) {
  const res = await apiFetch(path, { method: 'POST', body: JSON.stringify(body || {}) });
  if (!res) return { ok: false, data: null, res };
  let data = null;
  try { data = await res.json(); } catch (e) { data = null; }
  return { ok: res.ok, data, res };
}

const planError = (data, fallback) => (data && (data.detail || data.error)) || fallback;

async function planGet(path) {
  const res = await apiFetch(path);
  if (!res || !res.ok) return null;
  try { return await res.json(); } catch (e) { return null; }
}

async function renderPlanningView(container) {
  if (currentViewTab === 'proposals') return renderPlanningLines(container);
  if (currentViewTab === 'runs') return renderPlanningRuns(container);
  if (currentViewTab === 'readiness') return renderPlanningReadiness(container);
  return renderPlanningHome(container);
}

// ---------------------------------------------------------------------------
// Home
// ---------------------------------------------------------------------------
async function renderPlanningHome(container) {
  container.innerHTML = `
    <div class="page-section-bar"><h1 class="page-title">Planning</h1>
      <span class="page-section-actions">${mayPlan() ? '<button type="button" class="btn btn-primary" id="plan-run-now">Run now</button>' : ''}</span>
    </div>
    <div class="dashboard-stats-row" id="plan-tiles"><p class="txn-empty">Loading…</p></div>`;
  container.querySelector('#plan-run-now')?.addEventListener('click', e => planningRunNow(e.currentTarget));
  const [open, runs, ready] = await Promise.all([
    planGet('/api/v1/planning/lines?status=Open'), planGet('/api/v1/planning/runs?limit=1'), planGet('/api/v1/planning/readiness')
  ]);
  const host = document.getElementById('plan-tiles');
  if (!host) return;
  const last = (runs || [])[0];
  const tiles = [
    { label: 'To review', val: open ? open.length : '—', go: () => planOpenLines({ status: 'Open', urgent: false }) },
    { label: 'Urgent', val: open ? open.filter(p => p.urgent).length : '—', go: () => planOpenLines({ status: 'Open', urgent: true }) },
    { label: 'Held', val: ready ? ready.open : '—', go: () => planGo('readiness') },
    { label: 'Last run', val: last ? `${last.run_date} · ${last.status}` : 'None', go: () => planGo('runs') }
  ];
  host.innerHTML = tiles.map((t, i) => `<div class="stat-card" data-plan-tile="${i}">
      <span class="stat-label">${h(t.label)}</span><span class="stat-val">${h(t.val)}</span></div>`).join('');
  host.querySelectorAll('[data-plan-tile]').forEach(el => makeClickable(el, tiles[Number(el.dataset.planTile)].go));
}

function planGo(tab) {
  setActiveMenu(`menu-${VIEW}${tab ? `-${tab}` : ''}`);
  renderView(tab ? `${VIEW}:${tab}` : VIEW);
}

function planOpenLines(f) {
  Object.assign(planFilter, f);
  planGo('proposals');
}

async function planningRunNow(button) {
  if (!(await showCustomConfirm('Plan every location now?', 'Run now'))) return;
  await guardAgainstDoubleSubmit(button, 'Running…', async () => {
    const out = await planPost('/api/v1/planning/runs', {});
    if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'The run did not start.'), 'Run now'); return; }
    const r = out.data || {};
    if (r.status === 'Failed') { await showCustomAlert(r.error || 'The run failed.', 'Run now'); return; }
    const c = r.counts || {};
    showToast(`Planned: ${c.transfers || 0} transfers, ${c.purchases || 0} purchases.`, { variant: 'success' });
    renderView(VIEW);
  });
}

// ---------------------------------------------------------------------------
// Proposals
// ---------------------------------------------------------------------------
async function renderPlanningLines(container) {
  const f = planFilter;
  const opt = (v, label) => `<option value="${v}"${f.status === v ? ' selected' : ''}>${label}</option>`;
  const list = document.createElement('div');
  list.className = 'table-panel';
  list.style.padding = '16px 20px';
  list.innerHTML = `<div class="txn-list-bar">
      <select class="form-select" id="plan-status" aria-label="Show">
        ${opt('Open', 'Open')}${opt('Proposed', 'To review')}${opt('Reviewed', 'Reviewed')}${opt('Converted', 'Approved')}${opt('Done', 'Done')}${opt('Rejected', 'Rejected')}${opt('Excluded', 'Excluded')}${opt('', 'All')}
      </select>
      <input type="text" class="form-input" id="plan-loc" value="${h(f.loc)}" placeholder="All locations" aria-label="Location" autocomplete="off">
      <label class="text-muted"><input type="checkbox" id="plan-urgent"${f.urgent ? ' checked' : ''}> Urgent</label>
    </div>
    <div class="table-wrapper" id="plan-lines-body"><p class="txn-empty">Loading…</p></div>`;
  const extra = [
    mayApprove() ? '<button type="button" class="btn btn-primary" id="plan-approve">Approve</button>' : '',
    mayPlan() ? '<button type="button" class="btn btn-outline" id="plan-reject">Reject</button>' : ''
  ].join('');
  const section = txnPagedSection({ id: LINES, title: 'Proposals', count: 0, list, forms: {}, extra });
  container.appendChild(section);
  txnRestorePane(LINES);
  list.querySelector('#plan-status').addEventListener('change', e => { f.status = e.target.value; refreshPlanningLines(); });
  list.querySelector('#plan-urgent').addEventListener('change', e => { f.urgent = e.target.checked; drawPlanningLines(); });
  const locEl = list.querySelector('#plan-loc');
  attachLinkTypeahead(locEl, 'Location', { noSetupHint: true });
  locEl.addEventListener('change', () => { f.loc = locEl.value.trim(); refreshPlanningLines(); });
  section.querySelector('#plan-approve')?.addEventListener('click', e => planningApprove(e.currentTarget));
  section.querySelector('#plan-reject')?.addEventListener('click', planningReject);
  await refreshPlanningLines();
}

async function refreshPlanningLines() {
  const body = document.getElementById('plan-lines-body');
  if (!body) return;
  const q = new URLSearchParams({ status: planFilter.status });
  if (planFilter.loc) q.set('location', planFilter.loc);
  const res = await apiFetch(`/api/v1/planning/lines?${q}`);
  if (!res) return;
  if (!res.ok) { body.innerHTML = '<p class="txn-empty">Proposals could not be loaded.</p>'; return; }
  planLines = (await res.json()) || [];
  drawPlanningLines();
}

function drawPlanningLines() {
  const body = document.getElementById('plan-lines-body');
  if (!body) return;
  const rows = planFilter.urgent ? planLines.filter(p => p.urgent) : planLines;
  const count = document.querySelector(`#${LINES} .txn-count`);
  if (count) count.textContent = rows.length;
  if (!rows.length) {
    body.innerHTML = `<p class="txn-empty">${planFilter.status === 'Open' ? 'Nothing to review.' : 'No proposals.'}</p>`;
    return;
  }
  const pick = rows.some(isOpen) && mayPlan();
  body.innerHTML = `<table>
    <thead><tr>${pick ? '<th><input type="checkbox" id="plan-all" aria-label="Select all"></th>' : ''}<th>Item</th><th>For</th><th>From</th>
      <th class="num">Qty</th><th class="num">Value</th><th>Status</th><th></th></tr></thead>
    <tbody>${rows.map(p => planningLineRow(p, pick)).join('')}</tbody>
  </table>`;
  body.querySelector('#plan-all')?.addEventListener('change', e => {
    body.querySelectorAll('[data-plan-pick]').forEach(cb => { cb.checked = e.target.checked; });
  });
}

function planningLineRow(p, pick) {
  const [label, badge] = p.done ? ['Done', 'badge-success'] : (PLAN_STATUS[p.status] || [p.status, 'badge-secondary']);
  const from = p.action === 'Transfer' ? (p.from_location || '') : `Buy${p.vendor ? ` · ${p.vendor}` : ''}`;
  const q = lineQty(p);
  const moved = isOpen(p) && p.latest_qty > 0 && p.latest_qty !== q ? ` <span class="text-muted" title="The latest run asks for this">now ${qty(p.latest_qty)}</span>` : '';
  const flags = `${p.urgent ? ' <span class="badge badge-danger">Urgent</span>' : ''}${p.pinned ? ' <span class="badge badge-secondary">Pinned</span>' : ''}`;
  const note = p.override_reason || p.reason || (p.exclude_until ? `Until ${p.exclude_until}` : '');
  const target = p.target_id ? `<div class="text-muted">${copyableCell(p.target_id, p.target_id)}${p.target_status ? ` · ${h(p.target_status)}` : ''}</div>` : '';
  const acts = [`<button class="action-btn" ${actionAttrs('planningWhy', [p.id])}>Why</button>`];
  if (isOpen(p) && mayPlan()) acts.push(`<button class="action-btn" ${actionAttrs('planningReview', [p.id])}>Review</button>`);
  return `<tr>
    ${pick ? `<td>${isOpen(p) ? `<input type="checkbox" data-plan-pick="${h(p.id)}" aria-label="Select ${h(p.sku)}">` : ''}</td>` : ''}
    <td>${h(p.item_name || p.sku)}${p.item_name ? `<div class="text-muted">${h(p.sku)}</div>` : ''}</td>
    <td>${h(p.location)}</td>
    <td>${h(from)}</td>
    <td class="num">${qty(q)}${moved}</td>
    <td class="num">${p.value ? h(formatMoney(p.value)) : ''}</td>
    <td><span class="badge ${badge}">${h(label)}</span>${flags}${note ? `<div class="text-muted">${h(note)}</div>` : ''}${target}</td>
    <td>${acts.join(' ')}</td>
  </tr>`;
}

function planPicked() {
  return [...document.querySelectorAll('[data-plan-pick]:checked')].map(cb => cb.dataset.planPick);
}

async function planningApprove(button) {
  const ids = planPicked();
  if (!ids.length) { await showCustomAlert('Tick the lines to approve.', 'Approve'); return; }
  if (!(await showCustomConfirm(`Approve ${ids.length} line${ids.length === 1 ? '' : 's'}? Draft orders and stock requests are made.`, 'Approve'))) return;
  await guardAgainstDoubleSubmit(button, 'Approving…', async () => {
    const out = await planPost('/api/v1/planning/lines/approve', { ids });
    if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'Nothing was approved.'), 'Approve'); return; }
    const r = out.data || {};
    const done = (r.approved || []).length;
    const failed = r.failed || [];
    const lines = [`${done} approved.`];
    if ((r.documents || []).length) lines.push(`Made: ${r.documents.join(', ')}`);
    if (failed.length) lines.push('', 'Not approved:', ...failed.map(x => `${x.sku || x.id}: ${x.message}`));
    await showCustomAlert(lines.join('\n'), 'Approve');
    await refreshPlanningLines();
  });
}

async function planningReject() {
  const ids = planPicked();
  if (!ids.length) { await showCustomAlert('Tick the lines to reject.', 'Reject'); return; }
  const reason = await showCustomPrompt(`Why reject ${ids.length} line${ids.length === 1 ? '' : 's'}?`, '', 'Reject');
  if (reason == null) return;
  if (!reason.trim()) { await showCustomAlert('Give a reason.', 'Reject'); return; }
  const out = await planPost('/api/v1/planning/proposals/reject', { ids, reason: reason.trim() });
  if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'Nothing was rejected.'), 'Reject'); return; }
  showToast('Rejected.', { variant: 'success' });
  await refreshPlanningLines();
}

// planningWhy shows the line's trace: the figures the run planned it from.
function planningWhy(id) {
  const p = planLines.find(x => x.id === id);
  if (!p) return;
  const t = p.trace || {};
  const pos = t.position || {};
  const dem = t.demand || {};
  const saf = t.safety || {};
  const pol = t.policy || {};
  const row = (label, v) => (v === undefined || v === null || v === '' ? '' : `<tr><td>${h(label)}</td><td class="num">${h(v)}</td></tr>`);
  const tiers = Object.entries(t.tiers || {}).filter(([, v]) => Number(v) > 0).map(([k, v]) => row(`For ${k}`, num2(v))).join('');
  const stores = t.stores ? row('Store share a day', num2(t.stores.rate)) + row('Owed', num2(t.stores.owed)) + row('Given', num2(t.stores.given)) : '';
  const body = `<table><tbody>
      ${row('Reason', t.reason || p.reason_code)}
      ${row('On hand', num2(pos.on_hand))}${row('Available', num2(pos.available))}${row('Coming', num2(pos.firm_in))}
      ${row('Late', num2(pos.late_in))}${row('Back orders', num2(pos.back_orders))}${row('Promised', num2(pos.promised))}
      ${row('Position', num2(pos.position))}
      ${row('Sells a day', num2(dem.rate))}${row('Forecast', [dem.method, dem.confidence].filter(Boolean).join(' · '))}
      ${row('Lead days', dem.lead_days !== undefined ? `${num2(dem.lead_days)}${dem.lead_source ? ` (${dem.lead_source})` : ''}` : '')}
      ${row('Review days', dem.review_days)}
      ${row('Safety stock', saf.used !== undefined ? `${num2(saf.used)}${saf.basis ? ` (${saf.basis})` : ''}` : '')}
      ${row('Service target', saf.service_pct ? `${num2(saf.service_pct)}%${saf.service_from ? ` (${saf.service_from})` : ''}` : '')}
      ${row('Display floor', t.display_floor)}
      ${row('Reorder at', num2(t.reorder_at))}${row('Target', num2(t.target))}${row('Need', num2(t.need))}
      ${tiers}${stores}
      ${row('Policy', [pol.level, pol.code, pol.rule].filter(Boolean).join(' · '))}
      ${row('Run', [t.run_id || p.run_id, t.as_of].filter(Boolean).join(' · '))}
    </tbody></table>`;
  planDialog({ title: `${p.sku} · ${p.location}`, body });
}

function planningReview(id) {
  const p = planLines.find(x => x.id === id);
  if (!p) return;
  const body = `
    <div class="form-group"><label class="form-label" for="plan-rv-qty">Quantity</label>
      <input type="number" class="form-input" id="plan-rv-qty" min="1" step="1" value="${qty(lineQty(p))}"></div>
    <div class="form-group"><label><input type="checkbox" id="plan-rv-pin"${p.pinned ? ' checked' : ''}> Pin - keep this quantity</label></div>
    <div class="form-group"><label class="form-label" for="plan-rv-until">Exclude until</label>
      <input type="date" class="form-input" id="plan-rv-until"></div>
    <div class="form-group"><label class="form-label" for="plan-rv-reason">Reason</label>
      <input type="text" class="form-input" id="plan-rv-reason" value="${h(p.override_reason || '')}" autocomplete="off"></div>`;
  planDialog({ title: `Review · ${p.sku} · ${p.location}`, body, submitLabel: 'Save', onSubmit: async form => {
    const until = form.querySelector('#plan-rv-until').value;
    const reason = form.querySelector('#plan-rv-reason').value.trim();
    const input = { reason };
    if (until) {
      input.exclude_until = until;
    } else {
      const q = Number(form.querySelector('#plan-rv-qty').value);
      if (q !== Number(qty(lineQty(p)))) input.qty = q;
      const pin = form.querySelector('#plan-rv-pin').checked;
      if (pin !== !!p.pinned) input.pin = pin;
    }
    const out = await planPost(`/api/v1/planning/lines/${encodeURIComponent(p.id)}/review`, input);
    if (!out.ok) return out.res ? planError(out.data, 'The line was not saved.') : 'The line was not saved.';
    showToast('Saved.', { variant: 'success' });
    refreshPlanningLines();
    return '';
  } });
}

// ---------------------------------------------------------------------------
// Runs
// ---------------------------------------------------------------------------
async function renderPlanningRuns(container) {
  const list = document.createElement('div');
  list.className = 'table-panel';
  list.style.padding = '16px 20px';
  list.innerHTML = '<div class="table-wrapper" id="plan-runs-body"><p class="txn-empty">Loading…</p></div>';
  const extra = mayPlan() ? '<button type="button" class="btn btn-outline" id="plan-rebuild">Rebuild history</button>' : '';
  const section = txnPagedSection({ id: RUNS, title: 'Planning Runs', count: 0, list, forms: {}, extra });
  container.appendChild(section);
  txnRestorePane(RUNS);
  section.querySelector('#plan-rebuild')?.addEventListener('click', planningRebuild);
  const res = await apiFetch('/api/v1/planning/runs?limit=60');
  const body = document.getElementById('plan-runs-body');
  if (!res || !body) return;
  if (!res.ok) { body.innerHTML = '<p class="txn-empty">Runs could not be loaded.</p>'; return; }
  planRuns = (await res.json()) || [];
  const count = document.querySelector(`#${RUNS} .txn-count`);
  if (count) count.textContent = planRuns.length;
  if (!planRuns.length) { body.innerHTML = '<p class="txn-empty">No runs yet.</p>'; return; }
  body.innerHTML = `<table>
    <thead><tr><th>Date</th><th>Status</th><th>By</th><th class="num">Transfers</th><th class="num">Purchases</th>
      <th class="num">Urgent</th><th class="num">Held</th><th class="num">Exceptions</th><th></th></tr></thead>
    <tbody>${planRuns.map(r => {
      const c = r.counts || {};
      const badge = r.status === 'Done' ? 'badge-success' : r.status === 'Failed' ? 'badge-danger' : 'badge-warning';
      return `<tr>
        <td>${h(r.run_date)}<div class="text-muted">${h(r.run_id)}</div></td>
        <td><span class="badge ${badge}">${h(r.status)}</span>${r.error ? `<div class="text-muted">${h(r.error)}</div>` : ''}</td>
        <td>${h(r.started_by || 'Nightly')}</td>
        <td class="num">${c.transfers || 0}</td><td class="num">${c.purchases || 0}</td>
        <td class="num">${c.urgent || 0}</td><td class="num">${c.held || 0}</td>
        <td class="num">${(r.exceptions || []).length}</td>
        <td><button class="action-btn" ${actionAttrs('planningRunDetail', [r.run_id])}>Details</button></td>
      </tr>`;
    }).join('')}</tbody>
  </table>`;
}

async function planningRunDetail(id) {
  const r = await planGet(`/api/v1/planning/runs/${encodeURIComponent(id)}`);
  if (!r) { await showCustomAlert('The run could not be opened.', 'Planning run'); return; }
  const c = r.counts || {};
  const row = (label, v) => `<tr><td>${h(label)}</td><td class="num">${h(v)}</td></tr>`;
  const ex = r.exceptions || [];
  const body = `<table><tbody>
      ${row('As of', r.as_of)}${row('Finished', r.finished_at || '')}${row('Policy version', r.policy_version)}${row('Model', r.model_version)}
      ${row('Locations', c.locations || 0)}${row('Held', c.held || 0)}${row('Items checked', c.positions || 0)}
      ${row('Needing stock', c.needing || 0)}${row('Transfers', `${c.transfers || 0} · ${qty(c.transfer_units)} units`)}
      ${c.allocator_gap != null ? row('Allocator gap', `${qty(c.allocator_gap)} units`) : ''}
      ${row('Purchases', `${c.purchases || 0} · ${qty(c.purchase_units)} units`)}${row('Urgent', c.urgent || 0)}
      ${row('Kept from last run', c.kept || 0)}${row('Withdrawn', c.withdrawn || 0)}
    </tbody></table>
    ${ex.length ? `<h3 class="modal-title">Exceptions</h3><table><thead><tr><th>What</th><th>Where</th><th>Item</th><th>Note</th></tr></thead>
      <tbody>${ex.map(e => `<tr><td>${h(e.kind)}</td><td>${h(e.location || '')}</td><td>${h(e.sku || '')}</td><td>${h(e.note)}</td></tr>`).join('')}</tbody></table>` : ''}`;
  planDialog({ title: `Run ${r.run_date} · ${r.status}`, body });
}

async function planningRebuild() {
  if (!(await showCustomConfirm('Rebuild the daily stock history of every location from the ledger?', 'Rebuild history'))) return;
  const out = await planPost('/api/v1/planning/daily-position/rebuild', {});
  if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'The rebuild did not start.'), 'Rebuild history'); return; }
  showToast('Rebuild queued.', { variant: 'success' });
}

// ---------------------------------------------------------------------------
// Readiness
// ---------------------------------------------------------------------------
async function renderPlanningReadiness(container) {
  const list = document.createElement('div');
  list.className = 'table-panel';
  list.style.padding = '16px 20px';
  list.innerHTML = '<div class="table-wrapper" id="plan-ready-body"><p class="txn-empty">Checking…</p></div>';
  const section = txnPagedSection({ id: READY, title: 'Readiness', count: 0, list, forms: {} });
  container.appendChild(section);
  txnRestorePane(READY);
  await refreshPlanningReadiness();
}

async function refreshPlanningReadiness() {
  const body = document.getElementById('plan-ready-body');
  if (!body) return;
  const rep = await planGet('/api/v1/planning/readiness');
  if (!rep) { body.innerHTML = '<p class="txn-empty">The check could not run.</p>'; return; }
  planIssues = rep.issues || [];
  const count = document.querySelector(`#${READY} .txn-count`);
  if (count) count.textContent = rep.open || 0;
  const head = `<p class="text-muted">${rep.locations || 0} locations · ${rep.open || 0} open · ${rep.excluded || 0} excluded${rep.truncated ? ' · first rows only' : ''}</p>`;
  if (!planIssues.length) { body.innerHTML = `${head}<p class="txn-empty">Ready to plan.</p>`; return; }
  body.innerHTML = `${head}<table>
    <thead><tr><th>What</th><th>Location</th><th>Item</th><th>Detail</th><th></th></tr></thead>
    <tbody>${planIssues.map((is, i) => `<tr>
      <td>${h(is.kind_label || is.kind)}</td>
      <td>${h(is.location_name || is.location_code)}</td>
      <td>${h(is.sku || '')}</td>
      <td>${h(is.detail)}${is.excluded ? `<div class="text-muted">Excluded${is.excluded_reason ? `: ${h(is.excluded_reason)}` : ''}</div>` : ''}</td>
      <td>${mayPlan() ? `<button class="action-btn" ${actionAttrs(is.excluded ? 'planningIssueClear' : 'planningIssueExclude', [i])}>${is.excluded ? 'Clear' : 'Exclude'}</button>` : ''}</td>
    </tr>`).join('')}</tbody>
  </table>`;
}

async function planningIssueExclude(i) {
  const is = planIssues[i];
  if (!is) return;
  const reason = await showCustomPrompt('Why plan without this?', '', 'Exclude');
  if (reason == null) return;
  const out = await planPost('/api/v1/planning/readiness/exclude', { kind: is.kind, location_code: is.location_code, sku: is.sku || '', reason: reason.trim() });
  if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'Not excluded.'), 'Exclude'); return; }
  await refreshPlanningReadiness();
}

async function planningIssueClear(i) {
  const is = planIssues[i];
  if (!is) return;
  const out = await planPost('/api/v1/planning/readiness/clear', { kind: is.kind, location_code: is.location_code, sku: is.sku || '' });
  if (!out.ok) { if (out.res) await showCustomAlert(planError(out.data, 'Not cleared.'), 'Clear'); return; }
  await refreshPlanningReadiness();
}

// ---------------------------------------------------------------------------
// planDialog: one form dialog; without onSubmit it only shows and closes.
// ---------------------------------------------------------------------------
function planDialog({ title, body, submitLabel, onSubmit }) {
  document.getElementById('plan-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay';
  overlay.id = 'plan-dialog';
  overlay.innerHTML = `
    <div class="modal-container" role="dialog" aria-modal="true" aria-labelledby="plan-dialog-title">
      <div class="modal-header">
        <h3 class="modal-title" id="plan-dialog-title">${h(title)}</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-plan-close>
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button>
      </div>
      <form id="plan-dialog-form" novalidate>
        <div class="modal-body"><div class="table-wrapper">${body}</div><div id="plan-dialog-error" class="login-error hidden"></div></div>
        <div class="modal-footer">
          <button type="button" class="btn btn-outline" data-plan-close>${onSubmit ? 'Cancel' : 'Close'}</button>
          ${onSubmit ? `<button type="submit" class="btn btn-primary" id="plan-dialog-submit">${h(submitLabel)}</button>` : ''}
        </div>
      </form>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-plan-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  const form = overlay.querySelector('#plan-dialog-form');
  form.addEventListener('submit', async e => {
    e.preventDefault();
    if (!onSubmit) return;
    const errEl = overlay.querySelector('#plan-dialog-error');
    errEl.classList.add('hidden');
    await guardAgainstDoubleSubmit(overlay.querySelector('#plan-dialog-submit'), 'Saving…', async () => {
      const message = await onSubmit(form);
      if (message) { errEl.textContent = message; errEl.classList.remove('hidden'); return; }
      close();
    });
  });
  requestAnimationFrame(() => overlay.classList.add('open'));
  overlay.querySelector('input, button[type=submit], [data-plan-close]')?.focus();
}

export {
  renderPlanningView,
  planningWhy,
  planningReview,
  planningRunDetail,
  planningIssueExclude,
  planningIssueClear
};
