// 405.4 OMS -> Online selling (oms:online): one row per SKU, one column per
// channel, and the switch that sends a SKU's stock to that channel or keeps
// it back. Admins switch one cell, the ticked SKUs, every SKU the filter
// picks, or a sheet (sku, channel, stock) checked before it applies.
// 405.5 OMS -> Channels (oms:channels): one row per channel - stock listed,
// revenue and orders, open orders and issues - and, on demand, the stock
// difference between the ERP and the platform.
const Q = new URL(import.meta.url).search;
const esc = (s) => escapeHTMLText(String(s ?? ''));
const num = (v) => Number(v) || 0;
const count = (v) => num(v).toLocaleString('en-IN');
const isAdmin = () => isAdminRoleName(localStorage.getItem('erp_role'));

const SHOW = [['', 'All'], ['on', 'On'], ['off', 'Off'], ['error', 'With error'], ['never', 'Never sent']];
const RESULT_BADGE = { OK: 'badge-success', Error: 'badge-danger', 'Never sent': 'badge-secondary', Off: 'badge-warning' };
const STATE_BADGE = {
  Live: 'badge-success', Waiting: 'badge-info', 'By file': 'badge-info', Paused: 'badge-warning', 'Stock held': 'badge-warning',
  'Map SKUs': 'badge-warning', 'Sign in again': 'badge-danger', Failing: 'badge-danger', 'Not connected': 'badge-secondary',
};
const SIZES = [25, 50, 100, 200];

// The filter and page survive a refresh and a switch, so the list stays put.
const online = { q: '', channel: '', show: '', page: 1, size: 50, picked: new Set() };

async function getJSON(url, failMsg) {
  const res = await apiFetch(url);
  if (!res) return null;
  if (!res.ok) { await showApiError(res, failMsg); return null; }
  try { return await res.json(); } catch (_) { return null; }
}

async function send(url, body, failMsg, headers) {
  const res = await apiFetch(url, { method: 'POST', body, ...(headers ? { headers } : {}) });
  if (!res) return null;
  if (!res.ok) { await showApiError(res, failMsg); return null; }
  try { return await res.json(); } catch (_) { return {}; }
}

function saveFile(name, text) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

const csvCell = (v) => (/[",\n\r]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));

function bar(title, actions) {
  const el = document.createElement('div');
  el.className = 'page-section-bar';
  el.innerHTML = `<h1 class="page-title">${esc(title)}</h1><span class="page-section-actions">${actions}</span>`;
  return el;
}

export async function renderOMSChannelsView(container, tab) {
  await import('./txn-screen.js' + Q); // its stylesheet carries .page-section-bar
  if (tab === 'channels') return renderDashboard(container);
  return renderOnline(container);
}

// ---------- 405.4 Online selling ----------

function onlineQuery() {
  const p = new URLSearchParams();
  if (online.q) p.set('q', online.q);
  if (online.channel) p.set('channel', online.channel);
  if (online.show) p.set('show', online.show);
  p.set('page', String(online.page));
  p.set('size', String(online.size));
  return p.toString();
}

function cellHTML(sku, ch, c, admin) {
  if (!c) return '<td class="text-muted">—</td>';
  const tip = [c.channel_sku && c.channel_sku !== sku ? `Channel SKU ${c.channel_sku}` : '', c.store ? `Store ${c.store}` : '',
    c.sent_at ? `Sent ${formatDateTime(c.sent_at)}` : '', c.error || ''].filter(Boolean).join(' · ');
  const sw = admin
    ? `<label class="switch" title="${c.on ? 'Stock is sent' : 'Stock is kept back'}"><input type="checkbox" data-sw-sku="${esc(sku)}" data-sw-ch="${esc(ch)}"${c.on ? ' checked' : ''} aria-label="Send stock of ${esc(sku)} to ${esc(ch)}"><span class="slider"></span></label>`
    : `<span class="badge ${c.on ? 'badge-success' : 'badge-warning'}">${c.on ? 'On' : 'Off'}</span>`;
  const facts = [c.price ? formatMoney(num(c.price)) : '', c.sent_qty !== null && c.sent_qty !== undefined ? `${count(c.sent_qty)} sent` : ''].filter(Boolean).join(' · ');
  return `<td title="${esc(tip)}"><div class="oms-online-cell">${sw}<span class="badge ${RESULT_BADGE[c.result] || 'badge-secondary'}">${esc(c.result)}</span></div>${facts ? `<small class="text-muted">${esc(facts)}</small>` : ''}</td>`;
}

async function renderOnline(container) {
  const admin = isAdmin();
  const data = await getJSON(`/api/v1/oms/online-selling?${onlineQuery()}`, 'Online selling did not load.');
  const again = () => renderView('oms:online');
  container.appendChild(bar('Online selling', `<button type="button" class="btn btn-outline" data-on-refresh>Refresh</button>${admin ? '<button type="button" class="btn btn-outline" data-on-sheet>Sheet</button>' : ''}`));
  container.querySelector('[data-on-refresh]').addEventListener('click', again);
  container.querySelector('[data-on-sheet]')?.addEventListener('click', () => sheetDialog(data, again));
  if (!data) return;

  const channels = data.channels || [];
  const rows = data.rows || [];
  const total = num(data.total);
  const pages = Math.max(1, Math.ceil(total / online.size));
  if (online.page > pages) { online.page = pages; return renderView('oms:online'); }
  const pageSKUs = rows.map(r => r.sku);
  online.picked = new Set([...online.picked].filter(s => pageSKUs.includes(s)));

  const panel = document.createElement('div');
  panel.className = 'table-panel oms-step-panel';
  if (!channels.length) {
    panel.innerHTML = '<p class="text-muted">No active channel. Set one up in OMS settings.</p>';
    container.appendChild(panel);
    return;
  }
  const chOpts = ['<option value="">All channels</option>', ...channels.map(c => `<option value="${esc(c.channel)}"${c.channel === online.channel ? ' selected' : ''}>${esc(c.channel)}</option>`)].join('');
  const showOpts = SHOW.map(([v, l]) => `<option value="${v}"${v === online.show ? ' selected' : ''}>${l}</option>`).join('');
  const shown = online.channel ? channels.filter(c => c.channel === online.channel) : channels;
  const head = shown.map(c => {
    const sub = [c.platform, c.store, c.buffer ? `buffer ${c.buffer}` : '', c.paused ? 'stock paused' : ''].filter(Boolean).join(' · ');
    return `<th>${esc(c.channel)}${sub ? `<br><small class="text-muted">${esc(sub)}</small>` : ''}</th>`;
  }).join('');
  const body = rows.length ? rows.map(r => `<tr>
      ${admin ? `<td><input type="checkbox" data-on-pick="${esc(r.sku)}"${online.picked.has(r.sku) ? ' checked' : ''} aria-label="Pick ${esc(r.sku)}"></td>` : ''}
      <td>${copyableCell(r.sku, r.sku)}</td><td>${esc(r.name || '')}</td>
      ${shown.map(c => cellHTML(r.sku, c.channel, (r.cells || {})[c.channel], admin)).join('')}</tr>`).join('')
    : `<tr><td colspan="${shown.length + (admin ? 3 : 2)}" class="text-muted">No SKU matches.</td></tr>`;
  const from = total ? (online.page - 1) * online.size + 1 : 0;
  const to = Math.min(total, online.page * online.size);

  panel.innerHTML = `
    <div class="oms-filter-row">
      <div class="form-group oms-facet-search"><label class="form-label" for="on-q">SKU or name</label>
        <input type="search" id="on-q" class="form-input" value="${esc(online.q)}"></div>
      <div class="form-group oms-facet"><label class="form-label" for="on-ch">Channel</label>
        <select id="on-ch" class="form-input">${chOpts}</select></div>
      <div class="form-group oms-facet"><label class="form-label" for="on-show">Stock</label>
        <select id="on-show" class="form-input">${showOpts}</select></div>
      ${admin ? `<div class="form-group oms-online-bulk"><span class="form-label" data-on-scope>${online.picked.size ? `${online.picked.size} ticked` : `All ${count(total)}`}</span>
        <span><button type="button" class="btn btn-primary btn-sm" data-on-bulk="1">Turn on</button>
        <button type="button" class="btn btn-outline btn-sm" data-on-bulk="0">Turn off</button></span></div>` : ''}
    </div>
    <div class="table-wrapper"><table class="oms-online-table">
      <thead><tr>${admin ? `<th><input type="checkbox" data-on-all${rows.length && online.picked.size === rows.length ? ' checked' : ''} aria-label="Pick every SKU on this page"></th>` : ''}<th>SKU</th><th>Name</th>${head}</tr></thead>
      <tbody>${body}</tbody>
    </table></div>
    <div class="pagination"><span>${count(from)}–${count(to)} of ${count(total)}</span>
      <span class="pagination-buttons">
        <select class="form-input" data-on-size aria-label="Rows per page">${SIZES.map(s => `<option${s === online.size ? ' selected' : ''}>${s}</option>`).join('')}</select>
        <button type="button" class="pagination-btn" data-on-page="-1"${online.page <= 1 ? ' disabled' : ''}>Prev</button>
        <button type="button" class="pagination-btn" data-on-page="1"${online.page >= pages ? ' disabled' : ''}>Next</button></span></div>`;
  container.appendChild(panel);

  const refilter = () => { online.page = 1; online.picked.clear(); again(); };
  const qBox = panel.querySelector('#on-q');
  let qTimer = null;
  qBox.addEventListener('input', () => { clearTimeout(qTimer); qTimer = setTimeout(() => { online.q = qBox.value.trim(); refilter(); }, 400); });
  qBox.addEventListener('keydown', (e) => { if (e.key === 'Enter') { clearTimeout(qTimer); online.q = qBox.value.trim(); refilter(); } });
  panel.querySelector('#on-ch').addEventListener('change', (e) => { online.channel = e.target.value; refilter(); });
  panel.querySelector('#on-show').addEventListener('change', (e) => { online.show = e.target.value; refilter(); });
  panel.querySelector('[data-on-size]').addEventListener('change', (e) => { online.size = num(e.target.value) || 50; online.page = 1; again(); });
  panel.querySelectorAll('[data-on-page]').forEach(b => b.addEventListener('click', () => { online.page += num(b.dataset.onPage); online.picked.clear(); again(); }));

  if (!admin) return;
  const scope = panel.querySelector('[data-on-scope]');
  const showScope = () => { scope.textContent = online.picked.size ? `${online.picked.size} ticked` : `All ${count(total)}`; };
  panel.querySelectorAll('[data-on-pick]').forEach(box => box.addEventListener('change', () => {
    if (box.checked) online.picked.add(box.dataset.onPick); else online.picked.delete(box.dataset.onPick);
    showScope();
  }));
  panel.querySelector('[data-on-all]')?.addEventListener('change', (e) => {
    panel.querySelectorAll('[data-on-pick]').forEach(box => {
      box.checked = e.target.checked;
      if (box.checked) online.picked.add(box.dataset.onPick); else online.picked.delete(box.dataset.onPick);
    });
    showScope();
  });
  panel.querySelectorAll('[data-sw-sku]').forEach(box => box.addEventListener('change', async () => {
    box.disabled = true;
    const out = await send('/api/v1/oms/online-selling/stock-sync', JSON.stringify({ channel: box.dataset.swCh, skus: [box.dataset.swSku], on: box.checked }), 'The switch did not save.');
    box.disabled = false;
    if (!out) { box.checked = !box.checked; return; }
    showToast(`${box.dataset.swSku} on ${box.dataset.swCh}: stock ${box.checked ? 'on' : 'off'}.`);
    again();
  }));
  panel.querySelectorAll('[data-on-bulk]').forEach(b => b.addEventListener('click', async () => {
    const on = b.dataset.onBulk === '1';
    const where = online.channel ? ` on ${online.channel}` : ' on every channel';
    const picked = [...online.picked];
    const n = picked.length || total;
    if (!n) return;
    if (!(await showCustomConfirm(`Stock ${on ? 'on' : 'off'} for ${count(n)} SKU${n === 1 ? '' : 's'}${where}?`, on ? 'Turn on' : 'Turn off'))) return;
    const body = picked.length
      ? { channel: online.channel, skus: picked, on }
      : { on, all_matching: true, filter: { q: online.q, channel: online.channel, show: online.show } };
    const out = await send('/api/v1/oms/online-selling/stock-sync', JSON.stringify(body), 'The switch did not save.');
    if (!out) return;
    showToast(`${count(out.changed)} switched, ${count(out.skus)} SKUs.`);
    online.picked.clear();
    again();
  }));
}

// sheetDialog downloads a template or this page as a sheet, and checks an
// uploaded sheet before it applies. A sheet with any bad line applies nothing.
async function sheetDialog(data, after) {
  const pageCSV = () => {
    const lines = ['sku,channel,stock'];
    (data?.rows || []).forEach(r => Object.entries(r.cells || {}).forEach(([ch, c]) => lines.push([r.sku, ch, c.on ? 'on' : 'off'].map(csvCell).join(','))));
    return lines.join('\r\n') + '\r\n';
  };
  const { posFormDialog } = await import('./view-pos-extras.js' + Q);
  const file = await posFormDialog('Stock sheet', '', `
    <div class="form-group"><span class="form-label">Download</span>
      <span><button type="button" class="btn btn-outline btn-sm" data-sheet-tpl>Template</button>
      <button type="button" class="btn btn-outline btn-sm" data-sheet-page${data?.rows?.length ? '' : ' disabled'}>This page</button></span></div>
    <div class="form-group"><label class="form-label" for="sheet-file">Sheet (.csv)</label>
      <input type="file" id="sheet-file" class="form-input" accept=".csv,text/csv"></div>`,
  (el) => el.querySelector('#sheet-file').files[0] || null,
  (el) => {
    el.querySelector('[data-sheet-tpl]').addEventListener('click', () => saveFile('online-stock-template.csv', 'sku,channel,stock\r\nSKU-1,AMAZON,on\r\nSKU-2,AMAZON,off\r\n'));
    el.querySelector('[data-sheet-page]').addEventListener('click', () => saveFile('online-stock.csv', pageCSV()));
  });
  if (!file) return;
  const text = await file.text();
  const csv = { 'Content-Type': 'text/csv' };
  const check = await send('/api/v1/oms/online-selling/csv?dry_run=1', text, 'The sheet was not checked.', csv);
  if (!check) return;
  const sum = `${count(check.rows)} rows · ${count(check.turn_on)} on · ${count(check.turn_off)} off · ${count(check.same)} same`;
  if (check.errors && check.errors.length) {
    const list = check.errors.slice(0, 20).map(e => `Line ${e.line}: ${e.message}`).join('\n');
    const more = check.errors.length > 20 ? `\n…and ${check.errors.length - 20} more` : '';
    const msg = document.createElement('div');
    msg.className = 'oms-sheet-msg';
    msg.textContent = `${sum}\nNothing applied. Fix these lines:\n${list}${more}`;
    await showCustomAlert(msg, 'Sheet has errors');
    return;
  }
  if (!num(check.turn_on) && !num(check.turn_off)) { await showCustomAlert(`${sum}. Nothing to change.`, 'Stock sheet'); return; }
  if (!(await showCustomConfirm(`${sum}. Apply?`, 'Stock sheet'))) return;
  const done = await send('/api/v1/oms/online-selling/csv', text, 'The sheet was not applied.', csv);
  if (!done) return;
  showToast(`${count(done.changed)} switched.`);
  if (after) after();
}

// ---------- 405.5 Channels dashboard ----------

function issuesHTML(r) {
  const parts = [
    [r.on_hold, 'on hold', 'badge-warning'], [r.changes_pending, 'changes', 'badge-warning'], [r.sku_exceptions, 'SKU issues', 'badge-danger'],
    [r.failed_syncs_24h, 'failed 24h', 'badge-danger'], [r.stock_not_sent, 'not sent', 'badge-warning'], [r.stock_off, 'stock off', 'badge-secondary'],
  ].filter(([n]) => num(n) > 0).map(([n, l, b]) => `<span class="badge ${b}">${count(n)} ${l}</span>`);
  return parts.length ? parts.join(' ') : '<span class="text-muted">None</span>';
}

const moneyOrders = (v, n) => `${formatMoney(num(v))}<br><small class="text-muted">${count(n)} order${num(n) === 1 ? '' : 's'}</small>`;

async function renderDashboard(container) {
  const again = () => renderView('oms:channels');
  container.appendChild(bar('Channels', '<button type="button" class="btn btn-outline" data-ch-refresh>Refresh</button>'));
  container.querySelector('[data-ch-refresh]').addEventListener('click', again);
  const data = await getJSON('/api/v1/oms/channels-dashboard', 'Channels did not load.');
  if (!data) return;
  const rows = data.channels || [];
  const panel = document.createElement('div');
  panel.className = 'table-panel oms-step-panel';
  if (!rows.length) {
    panel.innerHTML = '<p class="text-muted">No active channel. Set one up in OMS settings.</p>';
    container.appendChild(panel);
    return;
  }
  const sum = (k) => rows.reduce((t, r) => t + num(r[k]), 0);
  const body = rows.map(r => `<tr>
      <td><strong>${esc(r.channel)}</strong><br><small class="text-muted">${esc(r.platform)}</small></td>
      <td><span class="badge ${STATE_BADGE[r.state] || 'badge-secondary'}"${r.last_error ? ` title="${esc(r.last_error)}"` : ''}>${esc(r.state || '—')}</span>
        ${r.last_sync_at ? `<br><small class="text-muted">${esc(formatDateTime(r.last_sync_at))}</small>` : ''}</td>
      <td class="num">${count(r.listed_skus)}<br><small class="text-muted">${count(r.listed_units)} units</small></td>
      <td class="num">${formatMoney(num(r.listed_value))}</td>
      <td class="num">${moneyOrders(r.revenue_today, r.orders_today)}</td>
      <td class="num">${moneyOrders(r.revenue_7d, r.orders_7d)}</td>
      <td class="num">${moneyOrders(r.revenue_30d, r.orders_30d)}</td>
      <td class="num">${count(r.open_orders)}</td>
      <td>${issuesHTML(r)}</td>
      <td><button type="button" class="btn btn-outline btn-sm" data-ch-drift="${esc(r.channel)}">Check difference</button></td></tr>`).join('');
  panel.innerHTML = `
    <div class="table-wrapper"><table>
      <thead><tr><th>Channel</th><th>State</th><th class="num">Listed</th><th class="num">Value</th><th class="num">Today</th><th class="num">7 days</th><th class="num">30 days</th><th class="num">Open</th><th>Issues</th><th></th></tr></thead>
      <tbody>${body}</tbody>
      <tfoot><tr><th>Total</th><th></th>
        <th class="num">${count(sum('listed_skus'))}<br><small class="text-muted">${count(sum('listed_units'))} units</small></th>
        <th class="num">${formatMoney(sum('listed_value'))}</th>
        <th class="num">${moneyOrders(sum('revenue_today'), sum('orders_today'))}</th>
        <th class="num">${moneyOrders(sum('revenue_7d'), sum('orders_7d'))}</th>
        <th class="num">${moneyOrders(sum('revenue_30d'), sum('orders_30d'))}</th>
        <th class="num">${count(sum('open_orders'))}</th><th></th><th></th></tr></tfoot>
    </table></div>`;
  panel.querySelectorAll('[data-ch-drift]').forEach(b => b.addEventListener('click', () => driftDialog(b)));
  container.appendChild(panel);
}

const SOURCE_LABEL = { shopify: 'Shopify', 'last sent': 'Last sent', 'last sheet': 'Last sheet' };

async function driftDialog(btn) {
  const ch = btn.dataset.chDrift;
  btn.disabled = true;
  const label = btn.textContent;
  btn.textContent = 'Checking…';
  const d = await getJSON(`/api/v1/oms/channels-dashboard/${encodeURIComponent(ch)}/drift`, 'The difference was not checked.');
  btn.disabled = false;
  btn.textContent = label;
  if (!d) return;
  const rows = d.rows || [];
  const src = SOURCE_LABEL[d.source] || d.source;
  const head = `${count(d.checked)} checked · ${count(d.different)} different`;
  if (!rows.length) { await showCustomAlert(`${head}. ERP and ${src} match.`, `${ch} difference`); return; }
  const showName = rows.some(r => r.name);
  const showStore = rows.some(r => r.store);
  const showNote = rows.some(r => r.note);
  const html = `<p class="text-muted">${esc(head)}${num(d.different) > rows.length ? ` · first ${count(rows.length)}` : ''}</p>
    <div class="table-wrapper oms-drift-table"><table>
      <thead><tr><th>SKU</th>${showName ? '<th>Name</th>' : ''}${showStore ? '<th>Store</th>' : ''}<th class="num">ERP</th><th class="num">${esc(src)}</th>${showNote ? '<th>Note</th>' : ''}</tr></thead>
      <tbody>${rows.map(r => `<tr><td>${esc(r.sku || r.channel_sku)}</td>${showName ? `<td>${esc(r.name || '')}</td>` : ''}${showStore ? `<td>${esc(r.store || '')}</td>` : ''}
        <td class="num">${count(r.erp)}</td><td class="num">${count(r.platform)}</td>${showNote ? `<td>${esc(r.note || '')}</td>` : ''}</tr>`).join('')}</tbody>
    </table></div>
    <button type="button" class="btn btn-outline btn-sm" data-drift-csv>Download</button>`;
  const { posFormDialog } = await import('./view-pos-extras.js' + Q);
  await posFormDialog(`${ch} difference`, '', html, () => true, (el) => {
    el.querySelector('[data-drift-csv]').addEventListener('click', () => {
      const lines = [['sku', 'channel_sku', 'name', 'store', 'erp', src.toLowerCase(), 'note'].join(',')];
      rows.forEach(r => lines.push([r.sku, r.channel_sku, r.name, r.store, r.erp, r.platform, r.note].map(v => csvCell(v ?? '')).join(',')));
      saveFile(`${ch}-stock-difference.csv`, lines.join('\r\n') + '\r\n');
    });
  });
}
