// Stage 85.B (user, 2026-10-18): "location storewise ... Saleable, Non
// saleable. I should have that control. It is not wms depenednt ... It is
// erp's part. WMS has to adopt and know that from erp."
//
// Two screens over engines/stock_locations.go:
//   Stock Locations (setup)  - the locations, which sell, which each store
//                              uses, and each transaction's from / to.
//   Move Stock               - move an item between two locations of a store
//                              (Main -> Damage, Inward -> Main, ...), list
//                              first and New as its own page (Stage 69).

const { txnTabs, txnRestorePane, txnPagedSection, txnDone, sessionStore } = await import('./txn-screen.js' + new URL(import.meta.url).search);

const esc = (s) => window.escapeHTMLText(String(s ?? ''));

let setup = null;

async function loadSetup() {
  const res = await apiFetch('/api/v1/stock-locations');
  if (!res || !res.ok) return null;
  return res.json();
}

function bucketNote(l) {
  if (l.bucket === 'available') return 'Always sells';
  if (l.bucket === 'custom') return 'Your location - held away from sale';
  if (l.sellable_editable) return 'You decide';
  return 'Never sells';
}

// physicalNote (Stage 107) says why a location's stock is or is not in the store.
function physicalNote(l) {
  if (l.physical_editable) return 'You decide';
  if (l.not_physical) return 'Sent, not yet received';
  return 'On the premises';
}

// --- Stock Locations (setup) ----------------------------------------------

// Stage 155.5: each pane is its own sidebar entry ("stock-locations:<pane>").
const SL_PAGES = { locations: ['menu-stock-locations', 'Stock Locations'], stores: ['menu-stock-loc-stores', 'Locations by Store'], txns: ['menu-stock-loc-txns', 'Locations by Transaction'] };
export async function renderStockLocationsView(container) {
  const pg = SL_PAGES[currentViewTab] ? currentViewTab : 'locations';
  currentViewTab = pg;
  setActiveMenu(SL_PAGES[pg][0]);
  setup = await loadSetup();
  if (!setup) { renderErrorPanel(container, 'Failed to load stock locations.', () => renderView(`stock-locations:${pg}`)); return; }
  const panel = document.createElement('div');
  panel.className = 'txn-screen';
  panel.id = 'stockloc-screen';
  panel.innerHTML = `
    <div class="txn-bar">
      <h1 class="page-title txn-title">${SL_PAGES[pg][1]}</h1>
      ${pg === 'locations' ? '<div class="txn-actions txn-main-only"><button type="button" class="btn btn-primary" id="stockloc-new-btn">+ New Location</button></div>' : ''}
    </div>
    <div class="txn-pane${pg === 'locations' ? '' : ' hidden'}" data-pane="locations"><div class="txn-grid" id="stockloc-locations"></div></div>
    <div class="txn-pane${pg === 'stores' ? '' : ' hidden'}" data-pane="stores"><div class="txn-grid" id="stockloc-stores"></div></div>
    <div class="txn-pane${pg === 'txns' ? '' : ' hidden'}" data-pane="txns"><div class="txn-grid" id="stockloc-txns"></div></div>`;
  container.appendChild(panel);
  drawLocations();
  drawStores();
  drawTxns();
  panel.querySelector('#stockloc-new-btn')?.addEventListener('click', () => editLocation(null));
}

function drawLocations() {
  const host = document.getElementById('stockloc-locations');
  if (!host) return;
  host.innerHTML = `<table>
    <thead><tr><th>Location</th><th>Code</th><th>Sells?</th><th>Physically in store?</th><th>Applies to</th><th>New stores</th><th>WMS bin condition</th><th>Status</th><th></th></tr></thead>
    <tbody>${setup.locations.map(l => `<tr>
      <td><b>${esc(l.name)}</b>${l.description ? `<div class="txn-hint">${esc(l.description)}</div>` : ''}</td>
      <td>${esc(l.code)}</td>
      <td><span class="badge ${l.sellable ? 'badge-success' : 'badge-secondary'}">${l.sellable ? 'Sellable' : 'Not sellable'}</span><div class="txn-hint">${esc(bucketNote(l))}</div></td>
      <td><span class="badge ${l.not_physical ? 'badge-warning' : 'badge-secondary'}">${l.not_physical ? 'Not here' : 'In store'}</span><div class="txn-hint">${esc(physicalNote(l))}</div></td>
      <td>${esc(l.applies_to)}</td>
      <td>${l.default_for_new ? 'Yes' : 'No'}</td>
      <td>${esc(l.wms_condition || '-')}</td>
      <td>${l.active ? 'Active' : 'Off'}</td>
      <td><button type="button" class="action-btn" data-edit-loc="${esc(l.code)}">Edit</button></td>
    </tr>`).join('')}</tbody></table>`;
  host.querySelectorAll('[data-edit-loc]').forEach(b => b.addEventListener('click', () => editLocation(setup.locations.find(l => l.code === b.dataset.editLoc))));
}

function locationDialog(title, body, onSave) {
  document.getElementById('stockloc-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'stockloc-dialog';
  overlay.innerHTML = `
    <div class="modal-container s-6a9c85" role="dialog" aria-modal="true" aria-labelledby="stockloc-dialog-title">
      <div class="modal-header"><h3 class="modal-title" id="stockloc-dialog-title">${esc(title)}</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-sl-close>
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button></div>
      <div class="modal-body s-a4aea4">${body}</div>
      <div class="modal-footer"><button type="button" class="btn btn-outline" data-sl-close>Cancel</button>
        <button type="button" class="btn btn-primary" data-sl-save>Save</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-sl-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  const save = overlay.querySelector('[data-sl-save]');
  save.addEventListener('click', () => guardAgainstDoubleSubmit(save, 'Saving...', async () => { if (await onSave(overlay)) close(); }));
  overlay.querySelector('input:not([readonly]), select')?.focus();
}

function editLocation(l) {
  const isNew = !l;
  l = l || { code: '', name: '', bucket: 'custom', sellable: false, not_physical: false, physical_editable: true, applies_to: 'Both', default_for_new: true, active: true, display_order: 100, description: '' };
  const sellableField = l.sellable_editable
    ? `<label class="form-label" for="sl-sellable">Sells?</label>
       <select id="sl-sellable" class="form-input"><option value="1" ${l.sellable ? 'selected' : ''}>Sellable - the till and online channels may sell it</option><option value="0" ${l.sellable ? '' : 'selected'}>Not sellable</option></select>`
    : `<div class="form-label">Sells?</div><div>${l.sellable ? 'Sellable' : 'Not sellable'} <span class="txn-hint">(${esc(bucketNote(l))})</span></div>`;
  // Stage 107: whether the stock is physically in the store. Only the
  // client's own locations choose; In-Transit is never here.
  const physicalField = l.physical_editable
    ? `<label class="form-label" for="sl-physical">Physically in the store?</label>
       <select id="sl-physical" class="form-input"><option value="0" ${l.not_physical ? '' : 'selected'}>In the store - a stock count expects it</option><option value="1" ${l.not_physical ? 'selected' : ''}>Not in the store (e.g. at a repair shop) - a stock count leaves it out</option></select>`
    : `<div class="form-label">Physically in the store?</div><div>${l.not_physical ? 'Not in the store' : 'In the store'} <span class="txn-hint">(${esc(physicalNote(l))})</span></div>`;
  locationDialog(isNew ? 'New stock location' : `Stock location - ${l.name}`, `
    <div class="form-group"><label class="form-label" for="sl-code">Code</label>
      <input id="sl-code" class="form-input" value="${esc(l.code)}" ${isNew ? 'placeholder="e.g. ALTERATION" maxlength="30"' : 'readonly'} autocomplete="off"></div>
    <div class="form-group"><label class="form-label" for="sl-name">Name</label>
      <input id="sl-name" class="form-input" value="${esc(l.name)}" maxlength="80" autocomplete="off"></div>
    <div class="form-group">${sellableField}</div>
    <div class="form-group">${physicalField}</div>
    <div class="form-group"><label class="form-label" for="sl-applies">Applies to</label>
      <select id="sl-applies" class="form-input">${['Both', 'Store', 'Warehouse'].map(v => `<option ${v === l.applies_to ? 'selected' : ''}>${v}</option>`).join('')}</select></div>
    <label class="s-29ba4b"><input type="checkbox" id="sl-default" ${l.default_for_new ? 'checked' : ''}> Give this location to every new store</label>
    ${l.bucket === 'available' ? '' : `<label class="s-29ba4b"><input type="checkbox" id="sl-active" ${l.active ? 'checked' : ''}> In use</label>`}
    <div class="form-group"><label class="form-label" for="sl-desc">What it is for</label>
      <input id="sl-desc" class="form-input" value="${esc(l.description)}" autocomplete="off"></div>`,
  async (o) => {
    const body = {
      code: o.querySelector('#sl-code').value.trim(), name: o.querySelector('#sl-name').value.trim(),
      sellable: o.querySelector('#sl-sellable') ? o.querySelector('#sl-sellable').value === '1' : l.sellable,
      not_physical: o.querySelector('#sl-physical') ? o.querySelector('#sl-physical').value === '1' : !!l.not_physical,
      applies_to: o.querySelector('#sl-applies').value, default_for_new: o.querySelector('#sl-default').checked,
      active: o.querySelector('#sl-active') ? o.querySelector('#sl-active').checked : true,
      display_order: l.display_order, description: o.querySelector('#sl-desc').value.trim(),
    };
    const res = await apiFetch('/api/v1/stock-locations', { method: 'POST', body: JSON.stringify(body) });
    if (!res) return false;
    if (!res.ok) { await showApiError(res, 'The location was not saved.'); return false; }
    showToast('Stock location saved.', { variant: 'success' });
    renderView('stock-locations');
    return true;
  });
}

function drawStores() {
  const host = document.getElementById('stockloc-stores');
  if (!host) return;
  const locs = setup.locations.filter(l => l.active);
  if (!setup.stores.length) { host.innerHTML = '<div class="empty-state-hint s-ac532f">No stores yet. Add them in Setup &rarr; Location.</div>'; return; }
  host.innerHTML = `<table>
    <thead><tr><th>Store</th>${locs.map(l => `<th title="${esc(l.sellable ? 'Sellable' : 'Not sellable')}">${esc(l.name)}</th>`).join('')}<th></th></tr></thead>
    <tbody>${setup.stores.map(s => {
      const uses = new Set(setup.uses[s.code] || []);
      const own = !!setup.own_list[s.code];
      return `<tr data-store="${esc(s.code)}">
        <td><b>${esc(s.name)}</b><div class="txn-hint">${esc(s.type || '')}${own ? '' : ' · using the defaults'}</div></td>
        ${locs.map(l => `<td><input type="checkbox" aria-label="${esc(s.name)}: ${esc(l.name)}" data-loc="${esc(l.code)}" ${uses.has(l.code) ? 'checked' : ''} ${l.bucket === 'available' ? 'disabled' : ''}></td>`).join('')}
        <td><button type="button" class="action-btn" data-save-store>Save</button></td>
      </tr>`;
    }).join('')}</tbody></table>`;
  host.querySelectorAll('[data-save-store]').forEach(btn => btn.addEventListener('click', () => guardAgainstDoubleSubmit(btn, 'Saving...', async () => {
    const tr = btn.closest('tr');
    const locations = [...tr.querySelectorAll('input[data-loc]:checked')].map(c => c.dataset.loc);
    const res = await apiFetch('/api/v1/stock-locations/stores', { method: 'POST', body: JSON.stringify({ store: tr.dataset.store, locations }) });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The store was not saved.'); return; }
    showToast('Store locations saved.', { variant: 'success' });
  })));
}

function locationOptions(selected, filter) {
  return setup.locations.filter(l => l.active && filter(l))
    .map(l => `<option value="${esc(l.code)}" ${l.code === selected ? 'selected' : ''}>${esc(l.name)}</option>`).join('');
}

function drawTxns() {
  const host = document.getElementById('stockloc-txns');
  if (!host) return;
  const name = (code) => (setup.locations.find(l => l.code === code) || {}).name || code || '-';
  host.innerHTML = `<table>
    <thead><tr><th>Transaction</th><th>From</th><th>To</th><th>How it works</th><th></th></tr></thead>
    <tbody>${setup.defaults.map(d => `<tr data-txn="${esc(d.txn_type)}">
      <td><b>${esc(d.txn_type)}</b></td>
      <td>${d.from_editable ? `<select class="form-input" data-from aria-label="${esc(d.txn_type)}: from">${locationOptions(d.from_location, l => l.movable && (d.txn_type !== 'POS Sale' || l.sellable))}</select>` : esc(name(d.from_location))}</td>
      <td>${d.to_editable ? `<select class="form-input" data-to aria-label="${esc(d.txn_type)}: to">${locationOptions(d.to_location, l => l.movable)}</select>` : esc(name(d.to_location))}</td>
      <td><div class="txn-hint">${esc(d.note)}</div></td>
      <td>${d.from_editable || d.to_editable ? '<button type="button" class="action-btn" data-save-txn>Save</button>' : ''}</td>
    </tr>`).join('')}</tbody></table>`;
  host.querySelectorAll('[data-save-txn]').forEach(btn => btn.addEventListener('click', () => guardAgainstDoubleSubmit(btn, 'Saving...', async () => {
    const tr = btn.closest('tr');
    const body = { txn_type: tr.dataset.txn, from_location: tr.querySelector('[data-from]')?.value || '', to_location: tr.querySelector('[data-to]')?.value || '' };
    const res = await apiFetch('/api/v1/stock-locations/defaults', { method: 'POST', body: JSON.stringify(body) });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The default was not saved.'); return; }
    showToast(`${body.txn_type} default saved.`, { variant: 'success' });
  })));
}

// --- Move Stock -------------------------------------------------------------

// moveItemCell is a move's item, or its item count and source when it moved a
// document's lines together (ask 432).
function moveItemCell(m) {
  let lines = m.lines;
  if (typeof lines === 'string') { try { lines = JSON.parse(lines); } catch (e) { lines = null; } }
  const src = m.source_doc ? ` · ${esc(m.source_doc)}` : '';
  if (!Array.isArray(lines) || !lines.length) return `${esc(m.item_name || m.sku)}<div class="txn-hint">${esc(m.sku)}${src}</div>`;
  const names = lines.map(l => l.item_name || l.sku).join(', ');
  return `<span title="${esc(names)}">${lines.length} items</span><div class="txn-hint">${esc(names.length > 60 ? names.slice(0, 57) + '...' : names)}${src}</div>`;
}

export async function renderStockMovesView(container) {
  const [movesRes, data, working] = await Promise.all([
    apiFetch('/api/v1/doc/StockMove?sort=recent&limit=100'), // 432.1: newest first, so a saved move shows on top
    loadSetup(),
    loadViewModule('/view-store.js?v=1').then(m => m.ensureWorkingStore()).catch(() => ({ code: sessionStore() })),
  ]);
  const store = working.code || sessionStore();
  if (!movesRes || !data) { renderErrorPanel(container, 'Failed to load stock moves.', () => renderView('stock-moves')); return; }
  setup = data;
  const moves = movesRes.ok ? await movesRes.json().catch(() => []) : [];
  const name = (code) => (setup.locations.find(l => l.code === code) || {}).name || code;
  const storeName = (code) => (setup.stores.find(s => s.code === code) || {}).name || code;
  const uses = setup.uses[store] || ['MAIN'];
  const movable = setup.locations.filter(l => l.active && l.movable && uses.includes(l.code));
  const moveDefault = setup.defaults.find(d => d.txn_type === 'Stock Move') || {};
  // From and To never start on the same location.
  const fromCode = movable.some(l => l.code === moveDefault.from_location) ? moveDefault.from_location : (movable[0] || {}).code;
  const toCode = movable.some(l => l.code === moveDefault.to_location && l.code !== fromCode) ? moveDefault.to_location : (movable.find(l => l.code !== fromCode) || {}).code;

  const list = document.createElement('div');
  list.className = 'table-panel';
  list.innerHTML = `<table>
    <thead><tr><th>Move</th><th>Store</th><th>Item</th><th>Qty</th><th>From</th><th>To</th><th>Reason</th><th>By</th></tr></thead>
    <tbody>${(Array.isArray(moves) ? moves : []).map(m => `<tr>
      <td>${copyableCell(m.id, m.id)}</td><td>${esc(storeName(m.location))}</td><td>${moveItemCell(m)}</td>
      <td>${esc(m.qty)}</td><td>${esc(name(m.from_location))}</td><td>${esc(name(m.to_location))}</td><td>${esc(m.reason || '')}</td><td>${esc(m.moved_by || '')}</td>
    </tr>`).join('') || '<tr><td colspan="8" class="s-306094">No stock moves yet.</td></tr>'}</tbody></table>`;

  const form = document.createElement('div');
  form.className = 'table-panel';
  form.style.padding = '24px';
  form.innerHTML = `
    <p class="txn-hint s-1ff0dd">At <b>${esc(storeName(store))}</b>.</p>
    <div class="s-270dd3 s-1ff0dd">
      <div class="form-group s-ef0b7a"><label class="form-label" for="sm-doc">By transaction</label>
        <input type="text" id="sm-doc" class="form-input" placeholder="GRN, TI or TO number" autocomplete="off"></div>
      <div><button type="button" class="btn btn-outline" id="sm-doc-load">Load items</button></div>
    </div>
    <div id="sm-doc-box" class="s-1ff0dd" hidden></div>
    <div class="s-270dd3">
      <div class="form-group s-ef0b7a sm-one"><label class="form-label" for="sm-item-display">Item</label>
        <input type="text" id="sm-item-display" class="form-input" placeholder="Scan or search the item" autocomplete="off">
        <input type="hidden" id="sm-item"></div>
      <div class="form-group s-ef0b7a sm-one"><label class="form-label" for="sm-qty">Quantity</label>
        <input type="number" id="sm-qty" class="form-input" min="1" step="1" value="1"></div>
      <div class="form-group s-ef0b7a"><label class="form-label" for="sm-from">From</label>
        <select id="sm-from" class="form-input">${movable.map(l => `<option value="${esc(l.code)}" ${l.code === fromCode ? 'selected' : ''}>${esc(l.name)}</option>`).join('')}</select></div>
      <div class="form-group s-ef0b7a"><label class="form-label" for="sm-to">To</label>
        <select id="sm-to" class="form-input">${movable.map(l => `<option value="${esc(l.code)}" ${l.code === toCode ? 'selected' : ''}>${esc(l.name)}</option>`).join('')}</select></div>
      <div class="form-group s-ef0b7a"><label class="form-label" for="sm-reason">Reason</label>
        <input type="text" id="sm-reason" class="form-input" placeholder="e.g. found torn on the shelf" autocomplete="off"></div>
    </div>
    <div id="sm-balance" class="txn-hint s-4bb900"></div>
    <div class="s-4c0544"><button type="button" class="btn btn-primary" id="sm-save">Move Stock</button></div>`;

  container.appendChild(txnPagedSection({ id: 'stock-moves-screen', title: 'Move Stock', page: 'New move', count: Array.isArray(moves) ? moves.length : 0, newLabel: 'New Move', form, list }));
  txnRestorePane('stock-moves-screen');

  attachCodeNamePicker(document.getElementById('sm-item-display'), document.getElementById('sm-item'), 'Item');
  const showBalance = async () => {
    const sku = document.getElementById('sm-item').value.trim();
    const el = document.getElementById('sm-balance');
    if (!sku) { el.textContent = ''; return; }
    const res = await apiFetch(`/api/v1/stock-locations/balance?sku=${encodeURIComponent(sku)}`);
    if (!res || !res.ok) { el.textContent = ''; return; }
    const b = await res.json();
    el.textContent = (b.locations || []).map(l => `${l.name} ${l.qty}${l.sellable ? ' (sells)' : ''}`).join(' · ') || 'No stock of this item here.';
  };
  document.getElementById('sm-item').addEventListener('change', showBalance);

  // Ask 432: by transaction - a GRN, a TI (its TO number) or a TO loads its
  // items, and they move together under one number.
  let doc = null;
  const box = document.getElementById('sm-doc-box');
  const pick = (id, code, not) => {
    const sel = document.getElementById(id);
    const ok = movable.some(l => l.code === code && l.code !== not);
    const alt = (movable.find(l => l.code !== not) || {}).code;
    if (ok) sel.value = code; else if (sel.value === not && alt) sel.value = alt;
  };
  const drawDoc = () => {
    form.querySelectorAll('.sm-one').forEach(el => { el.hidden = !!doc; });
    box.hidden = !doc;
    if (!doc) { box.innerHTML = ''; return; }
    const units = doc.lines.reduce((s, l) => s + (Number(l.qty) || 0), 0);
    box.innerHTML = `<p class="txn-hint">${esc(doc.kind)} <b>${esc(doc.number)}</b> · ${doc.lines.length} item${doc.lines.length === 1 ? '' : 's'} · ${units} units
      <button type="button" class="btn btn-outline btn-sm" data-sm-clear>Clear</button></p>
      <table><thead><tr><th>Item</th><th class="num">Qty</th><th></th></tr></thead><tbody>${doc.lines.map((l, i) => `<tr>
        <td>${esc(l.name || l.sku)}<div class="txn-hint">${esc(l.sku)}</div></td>
        <td class="num"><input type="number" class="form-input" min="0" step="1" value="${esc(l.qty)}" data-sm-qty="${i}" aria-label="Qty of ${esc(l.sku)}"></td>
        <td><button type="button" class="action-btn action-btn-danger" data-sm-remove="${i}">Remove</button></td></tr>`).join('')}</tbody></table>`;
  };
  box.addEventListener('click', (e) => {
    if (e.target.closest('[data-sm-clear]')) { doc = null; drawDoc(); return; }
    const rm = e.target.closest('[data-sm-remove]');
    if (rm) { doc.lines.splice(Number(rm.dataset.smRemove), 1); if (!doc.lines.length) doc = null; drawDoc(); }
  });
  box.addEventListener('change', (e) => {
    const q = e.target.closest('[data-sm-qty]');
    if (q && doc) { doc.lines[Number(q.dataset.smQty)].qty = Math.max(0, parseInt(q.value, 10) || 0); drawDoc(); }
  });
  const loadDoc = async () => {
    const number = document.getElementById('sm-doc').value.trim();
    if (!number) return;
    const res = await apiFetch(`/api/v1/stock-locations/doc-lines?for=move&store=${encodeURIComponent(store)}&doc=${encodeURIComponent(number)}`);
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The items were not loaded.'); return; }
    doc = await res.json();
    pick('sm-from', doc.from_location, '');
    pick('sm-to', doc.to_location, document.getElementById('sm-from').value);
    document.getElementById('sm-doc').value = '';
    drawDoc();
  };
  document.getElementById('sm-doc-load').addEventListener('click', () => guardAgainstDoubleSubmit(document.getElementById('sm-doc-load'), 'Loading...', loadDoc));
  document.getElementById('sm-doc').addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); document.getElementById('sm-doc-load').click(); } });

  document.getElementById('sm-save').addEventListener('click', () => guardAgainstDoubleSubmit(document.getElementById('sm-save'), 'Moving...', async () => {
    const body = {
      store, sku: document.getElementById('sm-item').value.trim(), qty: parseInt(document.getElementById('sm-qty').value, 10) || 0,
      from_location: document.getElementById('sm-from').value, to_location: document.getElementById('sm-to').value,
      reason: document.getElementById('sm-reason').value.trim(),
    };
    if (doc) {
      const lines = doc.lines.filter(l => Number(l.qty) > 0).map(l => ({ sku: l.sku, qty: Number(l.qty) }));
      if (!lines.length) { showToast('Every quantity is 0: nothing to move.', { variant: 'danger' }); return; }
      Object.assign(body, { sku: '', qty: 0, lines, source_doc: doc.number });
    }
    const res = await apiFetch('/api/v1/stock-locations/move', { method: 'POST', body: JSON.stringify(body) });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The stock was not moved.'); return; }
    const out = await res.json();
    const what = body.lines ? `${body.lines.length} item${body.lines.length === 1 ? '' : 's'}` : body.qty;
    showToast(`${out.id}: ${what} moved from ${name(body.from_location)} to ${name(body.to_location)}.`, { variant: 'success' });
    txnDone('stock-moves-screen');
    renderView('stock-moves');
  }));
}
