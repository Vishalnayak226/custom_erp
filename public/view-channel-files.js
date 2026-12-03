// Ask 402.4: a channel that runs on files (Myntra until its API, any
// marketplace without keys). Its order report in, its stock and dispatch
// sheets out, and the layout that reads them. Opened from the channel
// health table in the OMS view.

const STOCK_KEYS = [['sku', 'SKU'], ['quantity', 'Quantity'], ['product_id', 'Product id'], ['price', 'Price']]; // 405.2: the channel's price list
const DISPATCH_KEYS = [['order_id', 'Order id'], ['order_item_id', 'Order item id'], ['sku', 'SKU'], ['quantity', 'Quantity'],
  ['ship_date', 'Ship date'], ['carrier', 'Carrier'], ['tracking', 'Tracking']];
const FORMATS = [['csv', 'CSV'], ['tsv', 'Tab-separated (.txt)'], ['xlsx', 'Excel']];

const localToday = () => {
  const d = new Date();
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
};

// The server refuses a layout change from anyone else; this only hides the controls.
const isAdmin = () => ['superadmin', 'hr/admin', 'hradmin', 'admin'].includes(String(localStorage.getItem('erp_role') || '').toLowerCase().replace(/\s+/g, ''));

export async function showChannelFiles(host, channel) {
  const base = `/api/v1/marketplace/channels/${encodeURIComponent(channel)}`;
  const esc = escapeHTMLText;
  host.querySelector('[data-channel-files-panel]')?.remove();
  const panel = document.createElement('div');
  panel.dataset.channelFilesPanel = '1';
  panel.className = 'table-panel';
  panel.style.cssText = 'padding:12px 16px;margin-top:10px;';
  host.appendChild(panel);
  const today = localToday();
  panel.innerHTML = `<div class="s-73d754">
      <strong>${esc(channel)} files</strong>
      <button class="btn btn-outline btn-sm" data-cf-import>Import orders</button>
      <input type="file" accept=".csv,.txt,.tsv,.xlsx" hidden data-cf-file>
      <button class="btn btn-outline btn-sm" data-cf-stock>Stock sheet</button>
      <input type="date" class="form-input s-30e741" value="${today}" aria-label="From" data-cf-from>
      <input type="date" class="form-input s-30e741" value="${today}" aria-label="To" data-cf-to>
      <button class="btn btn-outline btn-sm" data-cf-dispatch>Dispatch sheet</button>
      <button class="btn btn-outline btn-sm" data-cf-layout>Layout</button>
      <button class="btn btn-outline btn-sm" data-cf-close>Close</button></div>
    <div data-cf-body></div>`;
  const body = panel.querySelector('[data-cf-body]');
  const fileInput = panel.querySelector('[data-cf-file]');
  panel.querySelector('[data-cf-close]').addEventListener('click', () => panel.remove());

  const busy = async (btn, fn) => { btn.disabled = true; try { await fn(); } finally { btn.disabled = false; } };

  const download = async (url, fallback, failMsg) => {
    const res = await apiFetch(url);
    if (!res) return;
    if (!res.ok) { await showApiError(res, failMsg); return; }
    const m = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') || '');
    (await import('./print-pdf.js' + new URL(import.meta.url).search)).downloadBlob(await res.blob(), m ? m[1] : fallback);
  };

  panel.querySelector('[data-cf-stock]').addEventListener('click', e => busy(e.target, () =>
    download(`${base}/stock-sheet`, `${channel}-stock.csv`, 'Could not make the stock sheet.')));
  panel.querySelector('[data-cf-dispatch]').addEventListener('click', e => busy(e.target, () => {
    const from = panel.querySelector('[data-cf-from]').value, to = panel.querySelector('[data-cf-to]').value;
    return download(`${base}/dispatch-sheet?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`, `${channel}-dispatch.csv`, 'Could not make the dispatch sheet.');
  }));

  // Import: a preview first, then the same file again to apply.
  panel.querySelector('[data-cf-import]').addEventListener('click', () => { fileInput.value = ''; fileInput.click(); });
  fileInput.addEventListener('change', async () => {
    const file = fileInput.files && fileInput.files[0];
    if (file) await sendOrders(file, false);
  });

  const sendOrders = async (file, apply) => {
    const fd = new FormData();
    fd.append('file', file, file.name);
    body.innerHTML = `<p class="text-muted s-8a77e5">${apply ? 'Importing' : 'Reading'} ${esc(file.name)}…</p>`;
    const res = await apiUpload(`${base}/order-file${apply ? '?apply=1' : ''}`, fd);
    if (!res || !res.ok) { body.innerHTML = ''; if (res) await showApiError(res, 'The file could not be read.'); return; }
    renderOrders(await res.json(), file);
  };

  const renderOrders = (r, file) => {
    const counts = Object.entries(r.counts || {}).sort((a, b) => b[1] - a[1]);
    const orders = r.orders || [];
    const issues = r.issues || [];
    const badge = action => action === 'New' ? 'badge-success' : action === 'Cancel' ? 'badge-danger' : 'badge-secondary';
    const resultBadge = res => res === 'Failed' || /^failed/i.test(res) ? 'badge-danger' : res === 'Imported' || res === 'Cancelled' ? 'badge-success' : 'badge-secondary';
    const canApply = !r.applied && orders.some(o => o.action === 'New' || o.action === 'Cancel');
    body.innerHTML = `<div class="s-73d754 s-8a77e5">
        <span>${esc(file.name)} · ${r.rows} rows · ${r.orders_total} orders${r.guessed ? ' · layout guessed' : ''}</span>
        ${r.applied
          ? `<span class="badge badge-success">${r.imported} imported</span> <span class="badge badge-secondary">${r.cancelled} cancelled</span>
             <span class="badge badge-warning">${r.waiting} waiting</span> <span class="badge badge-danger">${r.failed} failed</span>`
          : counts.map(([a, n]) => `<span class="badge ${badge(a)}">${n} ${esc(a)}</span>`).join(' ')}
        ${canApply ? '<button class="btn btn-primary btn-sm" data-cf-apply>Import</button>' : ''}</div>
      ${issues.length ? `<div class="table-wrapper s-8a77e5"><table><thead><tr><th>Row</th><th>Problem</th></tr></thead>
        <tbody>${issues.map(i => `<tr><td>${i.row || '—'}</td><td>${esc(i.message)}</td></tr>`).join('')}</tbody></table></div>` : ''}
      ${orders.length ? `<div class="table-wrapper s-8a77e5"><table><thead><tr><th>Order</th><th>Customer</th><th>Lines</th><th>Units</th><th>Value</th><th>Action</th>${r.applied ? '<th>Result</th>' : ''}<th>Unknown SKUs</th></tr></thead>
        <tbody>${orders.map(o => `<tr><td>${esc(o.channel_order_id)}</td><td>${esc(o.customer || '—')}</td><td>${o.lines}</td><td>${o.units}</td>
          <td>${Number(o.value || 0).toFixed(2)}</td><td><span class="badge ${badge(o.action)}">${esc(o.action)}</span></td>
          ${r.applied ? `<td>${o.result ? `<span class="badge ${resultBadge(o.result)}">${esc(o.result)}</span>` : '—'}</td>` : ''}
          <td>${(o.unknown_skus || []).length ? `<span class="badge badge-warning">${esc(o.unknown_skus.join(', '))}</span>` : '—'}</td></tr>`).join('')}</tbody></table></div>`
        : '<p class="text-muted s-8a77e5">No orders in this file.</p>'}
      ${r.orders_total > orders.length ? `<p class="text-muted">First ${orders.length} of ${r.orders_total} shown.</p>` : ''}`;
    body.querySelector('[data-cf-apply]')?.addEventListener('click', e => busy(e.target, () => sendOrders(file, true)));
  };

  // Layout: which column holds what, in the report and in the two sheets.
  panel.querySelector('[data-cf-layout]').addEventListener('click', e => busy(e.target, showLayout));

  const showLayout = async () => {
    const res = await apiFetch(`${base}/file-profile`);
    if (!res || !res.ok) { if (res) await showApiError(res, 'The layout could not be loaded.'); return; }
    const { profile = {}, saved, fields = [] } = await res.json();
    drawLayout(profile, saved, fields, []);
  };

  const drawLayout = (p, saved, fields, headers) => {
    const admin = isAdmin();
    const list = v => (v || []).join(', ');
    const input = (attr, key, value, label) => `<div class="form-group"><label class="form-label">${esc(label)}</label>
      <input class="form-input" list="cf-headers" ${attr}="${esc(key)}" value="${esc(value || '')}"${admin ? '' : ' readonly'}></div>`;
    body.innerHTML = `<div class="s-73d754 s-8a77e5"><strong>Layout</strong>
        ${saved ? `<span class="text-muted">${esc([p.saved_by, (p.saved_at || '').slice(0, 10)].filter(Boolean).join(' · '))}</span>` : '<span class="badge badge-warning">Not saved</span>'}
        ${admin ? `<button class="btn btn-outline btn-sm" data-cf-sample>Read a sample</button>
          <input type="file" accept=".csv,.txt,.tsv,.xlsx" hidden data-cf-sample-file>
          <button class="btn btn-primary btn-sm" data-cf-save>Save</button>` : ''}</div>
      <datalist id="cf-headers">${headers.map(h => `<option value="${esc(h)}">`).join('')}</datalist>
      <div data-cf-missing></div>
      <p class="s-8a77e5"><strong>Order report</strong></p>
      <div class="s-c7b32e">${fields.map(f => input('data-cf-col', f.key, list((p.columns || {})[f.key]), f.label + (f.required ? ' *' : ''))).join('')}</div>
      <div class="s-c7b32e">
        ${input('data-cf-values', 'cancelled_values', list(p.cancelled_values), 'Cancelled')}
        ${input('data-cf-values', 'skip_values', list(p.skip_values), 'Left out')}
        ${input('data-cf-values', 'channel_ship_values', list(p.channel_ship_values), 'Shipped by the channel')}</div>
      <p class="s-8a77e5"><strong>Stock sheet</strong></p>
      <div class="s-c7b32e">${STOCK_KEYS.map(([k, l]) => input('data-cf-stockcol', k, (p.stock_columns || {})[k], l)).join('')}</div>
      <p class="s-8a77e5"><strong>Dispatch sheet</strong></p>
      <div class="s-c7b32e">${DISPATCH_KEYS.map(([k, l]) => input('data-cf-dispatchcol', k, (p.dispatch_columns || {})[k], l)).join('')}</div>
      <div class="form-group s-8a77e5"><label class="form-label">Sheet format</label>
        <select class="form-select s-30e741" data-cf-format${admin ? '' : ' disabled'}>${FORMATS.map(([v, t]) => `<option value="${v}"${v === p.sheet_format ? ' selected' : ''}>${t}</option>`).join('')}</select></div>`;
    if (!admin) return;

    const sampleFile = body.querySelector('[data-cf-sample-file]');
    body.querySelector('[data-cf-sample]').addEventListener('click', () => { sampleFile.value = ''; sampleFile.click(); });
    sampleFile.addEventListener('change', async () => {
      const file = sampleFile.files && sampleFile.files[0];
      if (!file) return;
      const fd = new FormData();
      fd.append('file', file, file.name);
      const r = await apiUpload(`${base}/file-profile/sample`, fd);
      if (!r || !r.ok) { if (r) await showApiError(r, 'The sample could not be read.'); return; }
      const g = await r.json();
      drawLayout({ ...collect(), columns: g.profile.columns }, saved, fields, g.headers || []);
      const missing = g.missing || [];
      if (missing.length) body.querySelector('[data-cf-missing]').innerHTML = `<p class="s-8a77e5"><span class="badge badge-warning">Not found: ${esc(missing.join(', '))}</span></p>`;
    });
    body.querySelector('[data-cf-save]').addEventListener('click', e => busy(e.target, async () => {
      const r = await apiFetch(`${base}/file-profile`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(collect()) });
      if (!r || !r.ok) { if (r) await showApiError(r, 'The layout could not be saved.'); return; }
      const out = await r.json();
      drawLayout(out.profile || collect(), true, fields, headers);
    }));
  };

  // collect reads the layout form back into a profile.
  const collect = () => {
    const split = v => String(v || '').split(',').map(s => s.trim()).filter(Boolean);
    const p = { columns: {}, stock_columns: {}, dispatch_columns: {}, sheet_format: body.querySelector('[data-cf-format]')?.value || 'csv' };
    body.querySelectorAll('[data-cf-col]').forEach(i => { const v = split(i.value); if (v.length) p.columns[i.dataset.cfCol] = v; });
    body.querySelectorAll('[data-cf-values]').forEach(i => { p[i.dataset.cfValues] = split(i.value); });
    body.querySelectorAll('[data-cf-stockcol]').forEach(i => { if (i.value.trim()) p.stock_columns[i.dataset.cfStockcol] = i.value.trim(); });
    body.querySelectorAll('[data-cf-dispatchcol]').forEach(i => { if (i.value.trim()) p.dispatch_columns[i.dataset.cfDispatchcol] = i.value.trim(); });
    return p;
  };
}
