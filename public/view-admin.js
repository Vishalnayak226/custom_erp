// BLD-041: native ES module, loaded on first authorized view visit.
// Shared app services resolve from the classic shell; these named exports
// are published by the loader for legacy cross-view calls.
// Number series screen (Admin -> Prefix Configurations). Stage 60.1 replaced
// the chained prompts with one form: prefix, separator, length, suffix,
// restart, store-in-number, status, a live preview, and a per-store
// prefix/suffix override list - every store appears there as soon as it is
// created, so a new store needs no setup here unless it wants its own prefix.
async function renderPrefixConfigsView(container) {
  const [res, stores] = await Promise.all([apiFetch('/api/v1/prefix'), loadSeriesStores()]);
  if (!res) return;
  if (!res.ok) {
    const msg = await getErrorMessage(res, 'Failed to load number series.');
    renderErrorPanel(container, msg, () => renderView('prefix-configs'));
    return;
  }
  state.prefixConfigs = await res.json();
  state.seriesStores = stores;

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Prefix Configurations</h1>
    </div>
    <div class="s-0da5f4">
      <select id="prefix-group-filter" class="form-input s-7e375a" aria-label="Group"></select>
      <button class="btn btn-primary" ${actionAttrs('addPrefixConfig')}>
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" class="s-7cc88f"><line x1="12" y1="5" x2="12" y2="19"></line><line x1="5" y1="12" x2="19" y2="12"></line></svg>
        <span>New Series</span>
      </button>
    </div>
  `;
  container.appendChild(header);

  const restarts = { ANNUAL: 'Yearly', MONTHLY: 'Monthly', NEVER: 'Never' };
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  let html = `
    <table>
      <thead>
        <tr>
          <th>Transaction</th>
          <th>Prefix</th>
          <th>Length</th>
          <th>Suffix</th>
          <th>Restarts</th>
          <th>Store in number</th>
          <th>Store-wise</th>
          <th>Next number looks like</th>
          <th>Status</th>
          <th>Action</th>
        </tr>
      </thead>
  `;
  // Stage 117.3: one section per group, in the order the drop-down lists them.
  const groups = new Map();
  state.prefixConfigs
    .map(c => ({ c, group: seriesGroup(c.doc_type), name: seriesDisplayName(c.doc_type) }))
    .sort((a, b) => seriesGroupRank(a.group) - seriesGroupRank(b.group) || a.group.localeCompare(b.group) || a.name.localeCompare(b.name))
    .forEach(r => { if (!groups.has(r.group)) groups.set(r.group, []); groups.get(r.group).push(r.c); });
  groups.forEach((rows, group) => {
    html += `<tbody data-series-group="${escapeHTMLText(group)}">
      <tr><td colspan="10" class="s-d04ff7">${escapeHTMLText(group)} <span class="text-muted s-7c8ebd">${rows.length}</span></td></tr>`;
    rows.forEach(c => { html += prefixConfigRow(c, stores, restarts); });
    html += `</tbody>`;
  });
  html += `</table>`;
  panel.innerHTML = html;
  container.appendChild(panel);

  // The group drop-down shows one section or all; the choice is kept for the
  // tab, so it survives the re-render after a series is saved.
  const filter = document.getElementById('prefix-group-filter');
  let kept = '';
  try { kept = sessionStorage.getItem('erp_prefix_group') || ''; } catch (_) { /* storage off */ }
  if (!groups.has(kept)) kept = '';
  filter.innerHTML = `<option value="">All groups</option>` +
    [...groups.keys()].map(g => `<option value="${escapeHTMLText(g)}">${escapeHTMLText(g)}</option>`).join('');
  filter.value = kept;
  const applyGroup = () => {
    panel.querySelectorAll('tbody[data-series-group]').forEach(tb => { tb.hidden = !!filter.value && tb.dataset.seriesGroup !== filter.value; });
    try { sessionStorage.setItem('erp_prefix_group', filter.value); } catch (_) { /* storage off */ }
  };
  filter.addEventListener('change', applyGroup);
  applyGroup();
  // Stage 55.3: arriving from a record form's "Numbering" link opens that
  // record type's series (or a new one for it) straight away.
  let wanted = '';
  try { wanted = sessionStorage.getItem('erp_prefix_for') || ''; sessionStorage.removeItem('erp_prefix_for'); } catch (_) { /* storage off */ }
  if (wanted) {
    if (state.prefixConfigs.some(c => c.doc_type === wanted)) window.editPrefixConfig(wanted);
    else openEditPrefixModal(null, wanted);
  }
}

function prefixConfigRow(c, stores, restarts) {
  const overrides = Object.keys(c.store_overrides || {}).length;
  const tooLong = seriesProblem(c);
  return `
      <tr>
        <td class="s-eed0f8">${escapeHTMLText(seriesDisplayName(c.doc_type))}</td>
        <td class="s-355794">${escapeHTMLText(c.prefix)}</td>
        <td>${c.padding_width}</td>
        <td class="s-355794">${escapeHTMLText(c.suffix || '')}</td>
        <td>${c.record_code ? restarts.NEVER || 'Never' : (isGRNBatchSeries(c) ? GRN_BATCH_RESTARTS : restarts)[c.reset_frequency] || escapeHTMLText(c.reset_frequency)}</td>
        <td>${c.record_code || c.include_store === false ? 'No' : 'Yes'}</td>
        <td>${overrides ? overrides + (overrides === 1 ? ' store' : ' stores') : '-'}</td>
        <td class="s-355794">${escapeHTMLText(prefixConfigSample(c, stores[0]))}${tooLong ? `<div class="series-too-long s-6fa5c6">${tooLong.store ? escapeHTMLText(tooLong.store.name) + ': ' : ''}${tooLong.short}</div>` : ''}</td>
        <td>${c.active_status ? 'Active' : 'Inactive'}</td>
        <td><button class="btn btn-outline btn-sm" ${actionAttrs('editPrefixConfig', [c.doc_type])}>Edit</button></td>
      </tr>
  `;
}

// loadSeriesStores lists every Location for the store-wise override rows. A
// failure leaves the list empty rather than blocking the series screen.
async function loadSeriesStores() {
  try {
    const res = await apiFetch('/api/v1/doc/Location?limit=500');
    if (!res || !res.ok) return [];
    const rows = await res.json();
    return (Array.isArray(rows) ? rows : [])
      .map(r => ({ code: r.code || r.id, name: r.name || r.code || r.id, short_code: String(r.short_code || '').trim() }))
      .sort((a, b) => String(a.name).localeCompare(String(b.name)));
  } catch (_) {
    return [];
  }
}

// seriesStoreSegment mirrors engines.storeNumberSegment for the preview: the
// Short Code when set, else the store code. (The server also falls back to the
// store code when a short code is shared; the Location form refuses a shared
// one, so the preview and the issued number agree.)
function seriesStoreSegment(store) {
  return (store && (store.short_code || store.code)) || 'HQ';
}

// addPrefixConfig (Stage 51.4): a record type with no row here yet (Vendor,
// Item, or any future one) is still auto-numbered by the engine's defaults,
// just not editably. Opens the same form with the transaction field open.
window.addPrefixConfig = function() {
  openEditPrefixModal(null);
};

window.editPrefixConfig = function(docType) {
  const c = state.prefixConfigs.find(x => x.doc_type === docType);
  if (c) openEditPrefixModal(c);
};

// prefixConfigSample previews a series' next number in engines/numbering.go's
// order: <Prefix>/[<Store>/][<Period>/]<Number>[/<Suffix>]. The store segment
// is its Short Code; a store's own prefix/suffix override wins when given.
// Series that number something other than a document. A GRN batch number
// (Stage 61.7) carries the receipt date, so for it "Restarts" means daily /
// monthly / never and the period in the sample is a date, not a year.
const SERIES_DISPLAY_NAMES = {
  GRNBatchSeq: 'GRN batch number',
  PieceCode: 'Piece code',
  PIMBarcodeSeq: 'Barcode (counter)',
  PIMDatedBarcodeSeq: 'Receipt-date barcode (counter)'
};
// Stage 76.11/76.12: the transaction each document series numbers. Names
// only - unlike SERIES_DISPLAY_NAMES, these series keep the 16-character rule.
const SERIES_TRANSACTION_NAMES = {
  PR: 'Purchase requisition', PO: 'Purchase order', GRN: 'Goods receipt', ASN: 'Advance shipping notice', RFQ: 'Request for quotation',
  QTN: 'Vendor quote', PRT: 'Purchase return', TO: 'Transfer order', TI: 'Transfer in', SI: 'Sales invoice', CN: 'Credit note',
  DN: 'Debit note', VCN: 'Vendor credit note', SO: 'Sales order', SR: 'Sales return', RF: 'Refund', JV: 'Journal voucher',
  PI: 'Physical inventory', GP: 'Gate pass', CE: 'Consumption entry', KIT: 'Kit / de-kit', LCV: 'Landed cost voucher',
  CA: 'Customer advance', AVR: 'Advance refund voucher', POSBILL: 'POS bill', EXP: 'Expense claim', PRO: 'Production order',
  ATT: 'Attendance', LV: 'Leave', LOAN: 'Employee loan', GRV: 'Grievance', MI: 'Material issue', MR: 'Material receipt',
  DC: 'Delivery challan', JO: 'Job work out', JR: 'Job work return', CV: 'Store credit voucher', DMG: 'Damage', ADJ: 'Stock adjustment',
  AST: 'Asset', SM: 'Stock location move', TKT: 'Service ticket', OB: 'OMS bill', MAN: 'Manifest', PK: 'Shipping package'
};
// Stage 117.2: a series named after a record type reads as that record's
// plain name - "Design", not "ProductFamily". Others fall back to the record
// type's own label.
const SERIES_RECORD_NAMES = {
  ProductFamily: 'Design', Item: 'Combination ID / item', ItemName: 'Item name', ProductType: 'Product type',
  ItemAttribute: 'Item attribute', LegalEntity: 'Legal entity', CostCenter: 'Cost centre', BackflushRule: 'Backflush rule', MRPRule: 'MRP rule'
};
const GRN_BATCH_RESTARTS = { ANNUAL: 'Daily', MONTHLY: 'Monthly', NEVER: 'Never' };
function seriesDisplayName(docType) {
  if (SERIES_TRANSACTION_NAMES[docType]) return `${SERIES_TRANSACTION_NAMES[docType]} (${docType})`;
  return SERIES_DISPLAY_NAMES[docType] || SERIES_RECORD_NAMES[docType] || getDoctypeLabel(docType);
}

// Stage 117.3: the group a series is listed under on Prefix Configurations -
// the same module names as the setup lists; a record type not named here
// takes its own module.
const SERIES_GROUPS = {
  Procurement: ['PR', 'PO', 'GRN', 'ASN', 'RFQ', 'QTN', 'PRT', 'VCN', 'DN', 'LCV', 'GRNBatchSeq', 'Vendor'],
  Sales: ['SI', 'SR', 'CN', 'RF', 'CA', 'AVR', 'CV', 'DC', 'TKT', 'Customer'],
  OMS: ['SO', 'OB', 'PK', 'MAN'], // 337
  POS: ['POSBILL'],
  Inventory: ['TO', 'TI', 'PI', 'GP', 'ADJ', 'DMG', 'KIT', 'MI', 'MR', 'CE', 'SM'],
  Manufacturing: ['PRO', 'JO', 'JR', 'BackflushRule'],
  Finance: ['JV', 'AST', 'CostCenter'],
  HR: ['ATT', 'LV', 'LOAN', 'GRV', 'EXP', 'Payslip', 'Employee'],
  'Products & barcodes': ['ProductFamily', 'Item', 'ItemName', 'Category', 'ProductType', 'MRPRule', 'Brand', 'ItemAttribute', 'PIMBarcodeSeq', 'PIMDatedBarcodeSeq', 'PieceCode']
};
const SERIES_GROUP_OF = Object.fromEntries(Object.entries(SERIES_GROUPS).flatMap(([g, keys]) => keys.map(k => [k, g])));
const SERIES_GROUP_ORDER = Object.keys(SERIES_GROUPS);
function seriesGroup(docType) {
  if (SERIES_GROUP_OF[docType]) return SERIES_GROUP_OF[docType];
  const d = (state.activeDoctypes || []).find(x => x.name === docType);
  return (d && d.module) || 'Other';
}
function seriesGroupRank(group) {
  const i = SERIES_GROUP_ORDER.indexOf(group);
  return i >= 0 ? i : group === 'Other' ? SERIES_GROUP_ORDER.length + 1 : SERIES_GROUP_ORDER.length;
}
function isGRNBatchSeries(c) {
  return c && c.doc_type === 'GRNBatchSeq';
}

// Stage 126.4: what a series numbers decides what its form offers. A record
// code (a master's code, a payslip id) prints no store and no year, and its
// Restart / Store only pick its counter (the server keeps them); a barcode
// counter's shape is fixed - only its status changes.
const SERIES_BARCODE_COUNTERS = { PIMBarcodeSeq: true, PIMDatedBarcodeSeq: true };
const SERIES_TYPED_CODE_MASTERS = { Currency: true, UOM: true, HSNCode: true };
function seriesIsRecordCode(docType) {
  const c = (state.prefixConfigs || []).find(x => x.doc_type === docType);
  if (c) return !!c.record_code;
  if (docType === 'Payslip' || SERIES_RECORD_NAMES[docType]) return true;
  const d = (state.activeDoctypes || []).find(x => x.name === docType);
  return !!(d && d.document_type === 'Master' && !SERIES_TYPED_CODE_MASTERS[docType]);
}
function seriesKind(docType) {
  if (SERIES_BARCODE_COUNTERS[docType] && (state.prefixConfigs || []).some(x => x.doc_type === docType)) return 'barcode';
  return seriesIsRecordCode(docType) ? 'record' : '';
}

// seriesSamplesSame: two forms of a series print the same numbers at every
// store - a status-only save of a series made before the 16-character rule
// is let through (the server checks the same, 126.4).
function seriesSamplesSame(a, b) {
  const stores = (state.seriesStores || []).length ? state.seriesStores : [null];
  return [null, ...stores].every(st => prefixConfigSample(a, st) === prefixConfigSample(b, st));
}

// seriesKeyFor resolves what was typed in Transaction to the key a series is
// saved under - "purchase order", "po" and "PO" are all PO (126.4: a typed
// "customer" saved a series nothing used, then hid it under Other).
function seriesKnownKeys() {
  const keys = new Set([...Object.keys(SERIES_TRANSACTION_NAMES), ...Object.keys(SERIES_DISPLAY_NAMES), ...Object.keys(SERIES_RECORD_NAMES), 'Payslip']);
  (state.activeDoctypes || []).forEach(d => { if (d.document_type === 'Master' && !SERIES_TYPED_CODE_MASTERS[d.name]) keys.add(d.name); });
  (state.prefixConfigs || []).forEach(c => keys.add(c.doc_type));
  return [...keys];
}
function seriesKeyFor(typed) {
  const t = String(typed || '').trim().toLowerCase();
  if (!t) return '';
  const keys = seriesKnownKeys();
  return keys.find(k => k.toLowerCase() === t)
    || keys.find(k => seriesDisplayName(k).toLowerCase() === t || String(SERIES_TRANSACTION_NAMES[k] || '').toLowerCase() === t)
    || '';
}

// Stage 86.2: how the year prints - engines/numbering.go formatPeriodSegment.
// The counter is keyed by the financial year itself, so a format changed
// mid-year carries the count on.
const SERIES_YEAR_FORMATS = ['FY_SHORT', 'FY_COMPACT', 'FY_LONG', 'START_YY', 'START_YYYY'];
function seriesYearText(format, reset) {
  const d = new Date();
  const fy = d.getMonth() < 3 ? d.getFullYear() - 1 : d.getFullYear();
  const a = String(fy % 100).padStart(2, '0');
  const b = String((fy + 1) % 100).padStart(2, '0');
  const monthly = reset === 'MONTHLY';
  const mm = monthly ? String(d.getMonth() + 1).padStart(2, '0') : '';
  switch (format) {
    case 'FY_COMPACT': return a + b + mm;
    case 'FY_LONG': return fy + '-' + b + (monthly ? '-' + mm : '');
    case 'START_YY': return monthly ? String(d.getFullYear() % 100).padStart(2, '0') + mm : a;
    case 'START_YYYY': return monthly ? d.getFullYear() + mm : String(fy);
    default: return a + '-' + b + (monthly ? '-' + mm : '');
  }
}

// prefixConfigSample is the first number the series prints at a store (null:
// no store yet, "HQ" stands in). The store's own code replaces only the store
// segment; a store prefix saved before 86.2 still replaces the series prefix,
// as the server keeps doing.
function prefixConfigSample(c, store) {
  // A record code is drawn with no store and no year (126.4).
  if (c.record_code) return [c.prefix, String(1).padStart(c.padding_width || 1, '0'), c.suffix].filter(Boolean).join(c.separator || '');
  const o = (store && c.store_overrides && c.store_overrides[store.code]) || {};
  const parts = [o.prefix || c.prefix];
  if (c.include_store !== false) parts.push(o.code || seriesStoreSegment(store));
  const reset = (c.reset_frequency || 'ANNUAL').toUpperCase();
  // NEVER is the only setting with no period segment - it never resets, so
  // there is no period to name.
  let period = '';
  if (isGRNBatchSeries(c)) {
    const d = new Date();
    const yy = String(d.getFullYear()).slice(-2);
    const mm = String(d.getMonth() + 1).padStart(2, '0');
    if (reset === 'MONTHLY') period = yy + '-' + mm;
    else if (reset !== 'NEVER') period = yy + mm + String(d.getDate()).padStart(2, '0');
  } else if (reset !== 'NEVER') period = seriesYearText(c.year_format, reset);
  // Stage 115.1: the year before the number, or at the very end
  // (engines.joinNumberParts lays a number out the same way).
  const atEnd = c.year_position === 'END';
  if (!atEnd) parts.push(period);
  parts.push(String(1).padStart(c.padding_width || 1, '0'));
  const suffix = o.suffix || c.suffix;
  if (suffix) parts.push(suffix);
  if (atEnd) parts.push(period);
  return parts.filter(Boolean).join(c.separator || '');
}

// GST (CGST Rule 46, the e-invoice IRP): a document number has at most 16
// characters, only capital letters, digits, / and -, and does not start with
// 0, / or - (its running number may: TOJAY00001). Every store's number is
// checked; the server refuses the same (ADMINC-0311). Counters (barcode
// digits, batch numbers) are not documents and are left alone.
// Stage 76 D2: another home country gets a product cap of 20 and no GST
// character rule (engines/number_series.go seriesNumberRules says the same).
const seriesIndia = () => !window.FIELD_META || !window.FIELD_META.country || window.FIELD_META.country === 'IN';
const seriesMaxLength = () => (seriesIndia() ? 16 : 20);
const seriesCapRule = () => (seriesIndia() ? 'GST allows' : 'a document number here allows');
const GST_NUMBER_PATTERN = /^[A-Z1-9][A-Z0-9/-]*$/;
const seriesCharsOK = (sample) => !seriesIndia() || GST_NUMBER_PATTERN.test(sample);
// A record's code (a vendor's, an item's) is not a GST document number, so
// it is not held to these rules either (126.4; the server says the same).
function seriesNumberOK(c, sample) {
  return !!SERIES_DISPLAY_NAMES[c.doc_type] || !!c.record_code || (seriesCharsOK(sample) && sample.length <= seriesMaxLength());
}
function seriesProblem(c) {
  if (SERIES_DISPLAY_NAMES[c.doc_type] || c.record_code) return null;
  const stores = c.record_code || c.include_store === false || !(state.seriesStores || []).length ? [null] : state.seriesStores;
  let worst = null;
  for (const store of stores) {
    const sample = prefixConfigSample(c, store);
    const where = store ? store.name + ': ' : '';
    if (!seriesCharsOK(sample)) {
      return { kind: 'chars', store, short: 'not a valid GST number', text: `${where}${sample} - a GST number may use only capital letters, digits, / and -, and may not start with 0, / or -.${store ? ' Give that store a Code in number.' : ''}` };
    }
    if (sample.length > seriesMaxLength() && (!worst || sample.length > worst.sample.length)) worst = { sample, store, where };
  }
  return worst && {
    kind: 'length',
    store: worst.store,
    short: `${worst.sample.length} characters - ${seriesCapRule()} ${seriesMaxLength()}`,
    text: `${worst.where}${worst.sample} is ${worst.sample.length} characters - ${seriesCapRule()} at most ${seriesMaxLength()}. Shorten the prefix, show the year as ${seriesYearText('FY_COMPACT', 'ANNUAL')} or ${seriesYearText('START_YY', 'ANNUAL')}, use fewer digits or leave the separator blank.`
  };
}

// The Number Series form lives here, not in index.html, so it costs nothing
// at startup (NFR-COST-001 cold-core budget); built on first open.
function ensureEditPrefixModal() {
  if (document.getElementById('edit-prefix-modal')) return;
  document.body.insertAdjacentHTML('beforeend', `
<div class="modal-overlay" id="edit-prefix-modal">
  <div class="modal-container s-c06a24">
    <div class="modal-header">
      <h3 class="modal-title" id="edit-prefix-title">Number Series</h3>
      <button type="button" class="modal-close" aria-label="Close dialog" data-act="closeEditPrefixModal">
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
      </button>
    </div>
    <form id="edit-prefix-form" data-act="submitEditPrefix" data-act-on="submit" data-act-args="[&quot;$event&quot;]">
      <div class="modal-body s-64bd62">
        <div class="form-group">
          <label class="form-label" for="edit-prefix-doctype">Transaction</label>
          <input type="text" class="form-input" id="edit-prefix-doctype" required placeholder="Pick a transaction or record type, e.g. Purchase order, Vendor" autocomplete="off" data-act="previewEditPrefix" data-act-on="input">
          <div id="edit-prefix-kind-note" class="text-muted s-0ecbb3"></div>
        </div>
        <div class="s-abb3d2">
          <div class="form-group">
            <label class="form-label" for="edit-prefix-prefix">Prefix</label>
            <input type="text" class="form-input s-3d59ac" id="edit-prefix-prefix" maxlength="20" data-act="previewEditPrefix" data-act-on="input">
          </div>
          <div class="form-group">
            <label class="form-label" for="edit-prefix-separator">Separator</label>
            <select class="form-select" id="edit-prefix-separator" data-act="previewEditPrefix" data-act-on="change">
              <option value="/">/</option>
              <option value="-">-</option>
              <option value="">None</option>
            </select>
          </div>
          <div class="form-group">
            <label class="form-label" for="edit-prefix-padding">Number length (digits)</label>
            <input type="number" class="form-input" id="edit-prefix-padding" min="1" max="12" required data-act="previewEditPrefix" data-act-on="input">
          </div>
          <div class="form-group">
            <label class="form-label" for="edit-prefix-suffix">Suffix (optional)</label>
            <input type="text" class="form-input s-3d59ac" id="edit-prefix-suffix" maxlength="20" data-act="previewEditPrefix" data-act-on="input">
          </div>
        </div>
        <div class="s-6945e1">
          <div class="form-group">
            <label class="form-label" for="edit-prefix-reset">Restart numbering</label>
            <select class="form-select" id="edit-prefix-reset" required data-act="previewEditPrefix" data-act-on="change">
              <option value="ANNUAL">Every financial year</option>
              <option value="MONTHLY">Every month</option>
              <option value="NEVER">Never - no year in the number</option>
            </select>
          </div>
          <div class="form-group" id="edit-prefix-year-group">
            <label class="form-label" for="edit-prefix-year">Year in the number</label>
            <select class="form-select" id="edit-prefix-year" data-act="pickEditPrefixYear" data-act-on="change"></select>
          </div>
          <div class="form-group" id="edit-prefix-yearpos-group">
            <label class="form-label" for="edit-prefix-yearpos">Where the year goes</label>
            <select class="form-select" id="edit-prefix-yearpos" data-act="previewEditPrefix" data-act-on="change">
              <option value="">Before the number</option>
              <option value="END">At the end</option>
            </select>
          </div>
          <div class="form-group">
            <label class="form-label" for="edit-prefix-store">Store in the number</label>
            <select class="form-select" id="edit-prefix-store" data-act="previewEditPrefix" data-act-on="change">
              <option value="yes">Yes - each store numbers separately, its Short Code is printed</option>
              <option value="no">No - one series shared by all stores</option>
            </select>
          </div>
          <div class="form-group">
            <label class="form-label" for="edit-prefix-active">Status</label>
            <select class="form-select" id="edit-prefix-active">
              <option value="yes">Active</option>
              <option value="no">Inactive - this transaction cannot be saved</option>
            </select>
          </div>
        </div>
        <div class="form-group">
          <span class="form-label">Next number looks like</span>
          <div id="edit-prefix-preview" class="s-0b748d"></div>
        </div>
        <div class="form-group" id="edit-prefix-stores-group">
          <span class="form-label">Store-wise code and suffix (optional - blank uses the store's Short Code and the series' suffix)</span>
          <div id="edit-prefix-stores" class="s-7e76f2"></div>
        </div>
        <!-- last in the form (200.2): a problem runs to three lines, and here growing moves nothing -->
        <div id="edit-prefix-length" role="status" aria-live="polite"></div>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-secondary" data-act="closeEditPrefixModal">Cancel</button>
        <button type="submit" class="btn btn-primary">Save Series</button>
      </div>
    </form>
  </div>
</div>`);
}

function openEditPrefixModal(c, presetType = '') {
  ensureEditPrefixModal();
  const modal = document.getElementById('edit-prefix-modal');
  if (!modal) return;
  const isNew = !c;
  // A new series starts inside GST's 16 characters: PO/HO/2627/0001 (126.4 -
  // the old default, ZZ/HO/26-27/00001, was itself refused).
  const s = c || { doc_type: '', prefix: '', separator: '/', padding_width: 4, suffix: '', reset_frequency: 'ANNUAL', include_store: true, active_status: true, store_overrides: {}, year_format: 'FY_COMPACT' };
  const docInput = document.getElementById('edit-prefix-doctype');
  docInput.value = s.doc_type || presetType;
  docInput.readOnly = !isNew;
  // The transactions and record types a series can number, less the ones
  // that already have one (those open with their Edit button).
  const taken = new Set((state.prefixConfigs || []).map(x => x.doc_type));
  attachSuggestList(docInput, isNew // 294.1
    ? seriesKnownKeys().filter(k => !taken.has(k)).map(k => ({ value: k, label: seriesDisplayName(k) }))
      .sort((a, b) => a.label.localeCompare(b.label))
    : []);
  document.getElementById('edit-prefix-title').textContent = isNew ? 'New Number Series' : 'Number Series - ' + seriesDisplayName(s.doc_type);
  document.getElementById('edit-prefix-prefix').value = s.prefix || '';
  // GST allows "/", "-" or none; an older series' other separator is shown
  // as it is, so the form can say what is wrong with it.
  const sepSel = document.getElementById('edit-prefix-separator');
  sepSel.querySelectorAll('option[data-older]').forEach(o => o.remove());
  if (![...sepSel.options].some(o => o.value === (s.separator || ''))) {
    sepSel.insertAdjacentHTML('beforeend', `<option value="${escapeHTMLText(s.separator)}" data-older="1">${escapeHTMLText(s.separator)}</option>`);
  }
  sepSel.value = s.separator || '';
  document.getElementById('edit-prefix-padding').value = s.padding_width || 5;
  document.getElementById('edit-prefix-suffix').value = s.suffix || '';
  // A GRN batch number restarts with its date (Stage 61.7).
  const resetLabels = isGRNBatchSeries(s)
    ? { ANNUAL: 'Every day (receipt date shown, e.g. 261015)', MONTHLY: 'Every month (year and month shown)', NEVER: 'Never - no date in the number' }
    : { ANNUAL: 'Every financial year', MONTHLY: 'Every month', NEVER: 'Never - no year in the number' };
  document.querySelectorAll('#edit-prefix-reset option').forEach(o => { o.textContent = resetLabels[o.value] || o.textContent; });
  document.getElementById('edit-prefix-reset').value = s.reset_frequency || 'ANNUAL';
  // A GRN batch number's period is its receipt date, not a year: no year
  // format, but the date still goes before the number or at the end.
  document.getElementById('edit-prefix-year-group').hidden = isGRNBatchSeries(s);
  document.querySelector('label[for="edit-prefix-yearpos"]').textContent = isGRNBatchSeries(s) ? 'Where the date goes' : 'Where the year goes';
  document.getElementById('edit-prefix-yearpos').value = s.year_position === 'END' ? 'END' : '';
  const yearSel = document.getElementById('edit-prefix-year');
  yearSel.innerHTML = [...SERIES_YEAR_FORMATS, ''].map(f => `<option value="${f}"></option>`).join('');
  yearSel.dataset.format = s.year_format || 'FY_SHORT';
  yearSel.value = yearSel.dataset.format;
  document.getElementById('edit-prefix-store').value = s.include_store === false ? 'no' : 'yes';
  document.getElementById('edit-prefix-active').value = s.active_status === false ? 'no' : 'yes';

  const overrides = s.store_overrides || {};
  const stores = state.seriesStores || [];
  const box = document.getElementById('edit-prefix-stores');
  // A store prefix saved before 86.2 replaced the series prefix. It is no
  // longer offered, but a store that has one keeps it (its numbers must not
  // change) and it can be cleared here.
  const legacy = stores.some(st => (overrides[st.code] || {}).prefix);
  // A counter keeps the case it is typed in; a store's code is always capitals.
  const counter = !!SERIES_DISPLAY_NAMES[s.doc_type];
  ['edit-prefix-prefix', 'edit-prefix-suffix'].forEach(id => { document.getElementById(id).style.textTransform = counter ? 'none' : 'uppercase'; });
  const input = (i, part, value, label, max) =>
    `<input type="text" class="form-input" maxlength="${max}" data-css="text-transform: ${part === 'code' || !counter ? 'uppercase' : 'none'};" data-store-index="${i}" data-store-part="${part}" value="${escapeHTMLText(value || '')}" aria-label="${label}" data-act="previewEditPrefix" data-act-on="input"${part === 'code' ? ` placeholder="${escapeHTMLText(seriesStoreSegment(stores[i]))}"` : ''}>`;
  const rows = stores.map((st, i) => {
    const o = overrides[st.code] || {};
    const label = escapeHTMLText(st.name);
    return `<tr>
      <td>${label}</td>
      <td class="s-355794">${escapeHTMLText(st.short_code || '-')}</td>
      <td>${input(i, 'code', o.code, 'Code in the number for ' + label, 10)}</td>
      ${legacy ? `<td>${input(i, 'prefix', o.prefix, 'Own prefix for ' + label, 20)}</td>` : ''}
      <td>${input(i, 'suffix', o.suffix, 'Suffix for ' + label, 20)}</td>
      <td class="s-355794" data-store-sample="${i}" data-css="white-space: nowrap; overflow: hidden; text-overflow: ellipsis;"></td>
    </tr>`;
  }).join('');
  // Fixed columns (200.2): each Next number refills on every key, and an
  // auto-width table re-fit every column - and every box in it - as you typed.
  box.innerHTML = stores.length
    ? `<table data-css="table-layout: fixed; width: 100%;"><thead><tr><th>Store</th><th>Short Code</th><th>Code in number</th>${legacy ? '<th>Own prefix (older setting)</th>' : ''}<th>Suffix</th><th data-css="width: 30%;">Next number</th></tr></thead><tbody>${rows}</tbody></table>`
    : '<p class="text-muted">No stores yet. Each store appears here once it is created under Setup -> Location.</p>';

  previewEditPrefix();
  modal.inert = false;
  modal.classList.add('open');
  // 294.1: an empty Transaction box opens on its list; a chosen one goes to Prefix.
  (isNew && !docInput.value ? docInput : document.getElementById('edit-prefix-prefix')).focus();
}

function readEditPrefixForm() {
  const overrides = {};
  const stores = state.seriesStores || [];
  const docType = document.getElementById('edit-prefix-doctype').value.trim();
  // A document number is in capitals (the server saves it so); counters keep
  // what they have.
  const text = id => {
    const v = (typeof id === 'string' ? document.getElementById(id).value : id.value).trim();
    return SERIES_DISPLAY_NAMES[docType] ? v : v.toUpperCase();
  };
  document.querySelectorAll('#edit-prefix-stores input[data-store-index]').forEach(input => {
    const st = stores[Number(input.dataset.storeIndex)];
    const v = input.dataset.storePart === 'code' ? input.value.trim().toUpperCase() : text(input);
    if (!st || !v) return;
    overrides[st.code] = overrides[st.code] || {};
    overrides[st.code][input.dataset.storePart] = v;
  });
  const yearSel = document.getElementById('edit-prefix-year');
  return {
    doc_type: docType,
    prefix: text('edit-prefix-prefix'),
    separator: document.getElementById('edit-prefix-separator').value,
    padding_width: parseInt(document.getElementById('edit-prefix-padding').value, 10) || 0,
    suffix: text('edit-prefix-suffix'),
    reset_frequency: document.getElementById('edit-prefix-reset').value,
    include_store: document.getElementById('edit-prefix-store').value === 'yes',
    active_status: document.getElementById('edit-prefix-active').value === 'yes',
    store_overrides: overrides,
    year_format: (yearSel && yearSel.dataset.format) || 'FY_SHORT',
    year_position: (document.getElementById('edit-prefix-yearpos') || {}).value || '',
    record_code: seriesKind(docType) === 'record', // the preview's; the server decides
  };
}

// previewEditPrefix redraws on every keystroke: the next number, each
// store's, and the 16-character check, so a problem shows before Save.
function previewEditPrefix() {
  const el = document.getElementById('edit-prefix-preview');
  if (!el) return;
  // Stage 126.4: a record code offers only its prefix, digits and suffix (its
  // boxes show what applies: never restarts, no store); a barcode counter
  // only its status.
  const docInput = document.getElementById('edit-prefix-doctype');
  const kind = seriesKind(seriesKeyFor(docInput.value) || docInput.value.trim());
  if (kind === 'record') {
    document.getElementById('edit-prefix-reset').value = 'NEVER';
    document.getElementById('edit-prefix-store').value = 'no';
  }
  const reset = document.getElementById('edit-prefix-reset').value;
  const yearSel = document.getElementById('edit-prefix-year');
  if (yearSel.value) yearSel.dataset.format = yearSel.value;
  yearSel.querySelectorAll('option').forEach(o => { o.textContent = o.value ? seriesYearText(o.value, reset) : 'No year'; });
  yearSel.disabled = reset === 'NEVER';
  document.getElementById('edit-prefix-yearpos').disabled = reset === 'NEVER';
  yearSel.value = reset === 'NEVER' ? '' : yearSel.dataset.format;

  const lock =(ids, on) => ids.forEach(id => { const el = document.getElementById(id); if (el && on) el.disabled = true; else if (el && !['edit-prefix-year', 'edit-prefix-yearpos'].includes(id)) el.disabled = false; });
  lock(['edit-prefix-reset', 'edit-prefix-year', 'edit-prefix-yearpos', 'edit-prefix-store'], !!kind);
  lock(['edit-prefix-prefix', 'edit-prefix-separator', 'edit-prefix-padding', 'edit-prefix-suffix'], kind === 'barcode');
  document.querySelectorAll('#edit-prefix-stores input').forEach(i => { i.disabled = kind === 'barcode'; });
  document.getElementById('edit-prefix-stores-group').hidden = kind === 'record';
  document.getElementById('edit-prefix-kind-note').textContent = kind === 'record'
    ? 'A record\'s code: no store or year is printed in it and it never restarts - set its prefix, digits and suffix.'
    : kind === 'barcode' ? 'A barcode counter: its digits are fixed, so barcodes already printed never repeat - only its status can change.' : '';

  const s = readEditPrefixForm();
  const stores = state.seriesStores || [];
  el.textContent = prefixConfigSample(s, stores[0]);
  stores.forEach((st, i) => {
    const cell = document.querySelector(`#edit-prefix-stores [data-store-sample="${i}"]`);
    if (!cell) return;
    cell.textContent = prefixConfigSample(s, st);
    cell.classList.toggle('series-too-long', !seriesNumberOK(s, cell.textContent));
  });
  const status = document.getElementById('edit-prefix-length');
  const problem = seriesProblem(s);
  const stored = docInput.readOnly && (state.prefixConfigs || []).find(c => c.doc_type === s.doc_type);
  const asItIs = !!(problem && problem.kind === 'length' && stored && seriesSamplesSame(s, stored));
  status.className = problem && !asItIs ? 'series-too-long' : 'text-muted';
  status.textContent = problem ? problem.text + (asItIs ? ' This series prints these numbers today, so it can be saved as it is; a change to the number has to fit.' : '')
    : SERIES_DISPLAY_NAMES[s.doc_type] ? '' : `Longest number: ${Math.max(el.textContent.length, ...(s.record_code ? [] : stores.map(st => prefixConfigSample(s, st).length)))} of ${seriesMaxLength()} characters.`;
}
window.previewEditPrefix = previewEditPrefix;

// "No year" is the Never setting: a number that restarted every financial
// year without its year would repeat every April.
window.pickEditPrefixYear = function() {
  if (!document.getElementById('edit-prefix-year').value) document.getElementById('edit-prefix-reset').value = 'NEVER';
  previewEditPrefix();
};

window.closeEditPrefixModal = function() {
  const modal = document.getElementById('edit-prefix-modal');
  if (!modal) return;
  modal.classList.remove('open');
  modal.inert = true;
};

window.submitEditPrefix = async function(e) {
  if (e && e.preventDefault) e.preventDefault();
  const body = readEditPrefixForm();
  if (!body.doc_type) {
    await showCustomAlert('Enter the transaction (record type) this series numbers.');
    return;
  }
  // Stage 126.4: a new series is saved under the key the system numbers by;
  // one that already has a series opens with its Edit button (saving it here
  // replaced it and dropped its store codes).
  const isNew = !document.getElementById('edit-prefix-doctype').readOnly;
  if (isNew) {
    const key = seriesKeyFor(body.doc_type);
    if (key) body.doc_type = key;
    const existing = (state.prefixConfigs || []).find(c => c.doc_type.toLowerCase() === body.doc_type.toLowerCase());
    if (existing) {
      await showCustomAlert(`${seriesDisplayName(existing.doc_type)} already has a number series - close this and use its Edit button.`);
      return;
    }
    if (!key && !(await showCustomConfirm(`"${body.doc_type}" is not a transaction or record type the system numbers, so nothing would use this series. Pick one from the list instead - or save it anyway?`, 'Unknown transaction'))) return;
  }
  const stored = !isNew && (state.prefixConfigs || []).find(c => c.doc_type === body.doc_type);
  const problem = seriesProblem(body);
  if (problem && !(problem.kind === 'length' && stored && seriesSamplesSame(body, stored))) {
    await showCustomAlert(document.getElementById('edit-prefix-length').textContent);
    return;
  }
  const res = await apiFetch('/api/v1/prefix', { method: 'POST', body: JSON.stringify(body) });
  if (!res) return;
  if (res.ok) {
    window.closeEditPrefixModal();
    showToast('Number series for ' + seriesDisplayName(body.doc_type) + ' saved.');
    // The list keeps its group filter; a series saved under another group
    // would be hidden, so the list opens on the saved one's group.
    try {
      const kept = sessionStorage.getItem('erp_prefix_group');
      if (kept && kept !== seriesGroup(body.doc_type)) sessionStorage.setItem('erp_prefix_group', seriesGroup(body.doc_type));
    } catch (_) { /* storage off */ }
    renderView('prefix-configs');
  } else {
    await showApiError(res, 'Failed to save the number series.');
  }
};

// Approval Rules admin screen (Stage 26.3.3). Exposes the amount-slab ->
// required-role routing config (engines/approval.go) for editing - the
// backend (GetApprovalRules/UpsertApprovalRule, Stage 24.8; DeleteApprovalRule,
// added alongside this screen) already existed, this was only ever missing a UI.
async function renderApprovalRulesView(container) {
  const [rulesRes, rolesRes] = await Promise.all([
    apiFetch('/api/v1/approval/rules'),
    apiFetch('/api/v1/admin/roles')
  ]);
  if (!rulesRes) return;
  if (!rulesRes.ok) {
    const msg = await getErrorMessage(rulesRes, 'Failed to load approval rules.');
    renderErrorPanel(container, msg, () => renderView('approval-rules'));
    return;
  }
  state.approvalRules = await rulesRes.json();
  state.approvalRuleRoles = (rolesRes && rolesRes.ok) ? await rolesRes.json() : [];

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Approval Rules</h1>
    </div>
    <button class="btn btn-primary" ${actionAttrs('openApprovalRuleModal')}>
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" class="s-7cc88f"><line x1="12" y1="5" x2="12" y2="19"></line><line x1="5" y1="12" x2="19" y2="12"></line></svg>
      <span>New Rule</span>
    </button>
  `;
  container.appendChild(header);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Doctype</th><th>Min Amount</th><th>Max Amount</th><th>Required Role</th><th class="s-54c2af">Actions</th></tr></thead>
        <tbody>
          ${state.approvalRules.length === 0 ? '<tr><td colspan="5" class="s-306094">No approval rules yet.</td></tr>' : state.approvalRules.map(r => `
            <tr>
              <td class="s-eed0f8" title="${escapeHTMLText(r.doctype)}">${escapeHTMLText(getDoctypeLabel(r.doctype))}</td>
              <td>${escapeHTMLText(String(r.min_amount))}</td>
              <td>${r.max_amount == null ? 'No limit' : escapeHTMLText(String(r.max_amount))}</td>
              <td><span class="badge badge-secondary">${escapeHTMLText(r.required_role)}</span></td>
              <td class="s-54c2af">
                <button class="action-btn s-c6b76b" title="Edit" aria-label="Edit the ${escapeHTMLText(r.doctype)} approval rule" ${actionAttrs('openApprovalRuleModal', [r.id])}>
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/></svg>
                </button>
                <button class="action-btn action-btn-danger" title="Delete" aria-label="Delete the ${escapeHTMLText(r.doctype)} approval rule" ${actionAttrs('deleteApprovalRuleRow', [r.id])}>
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/></svg>
                </button>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(panel);
  renderApprovalRoutingPanel(container, state.approvalRules);
}

// Stage 55.21: what the rules above actually do. Per record type, the
// amount bands in order with any gap (an amount no rule covers is refused at
// submit, ADMINC-0032), and a check: type an amount, see who must approve.
// The pick mirrors engines.requiredApproverRole exactly - of the bands that
// contain the amount, the one with the highest minimum wins.
function approvalRoleFor(rules, doctype, amount) {
  const hits = rules.filter(r => r.doctype === doctype && Number(r.min_amount) <= amount && (r.max_amount == null || Number(r.max_amount) >= amount));
  hits.sort((a, b) => Number(b.min_amount) - Number(a.min_amount));
  return hits.length ? hits[0].required_role : '';
}

function renderApprovalRoutingPanel(container, rules) {
  if (!rules.length) return;
  const byType = {};
  rules.forEach(r => { (byType[r.doctype] = byType[r.doctype] || []).push(r); });
  const coverage = Object.keys(byType).sort().map(dt => {
    const bands = byType[dt].slice().sort((a, b) => Number(a.min_amount) - Number(b.min_amount));
    const notes = [];
    let reach = 0;
    bands.forEach((b, i) => {
      const min = Number(b.min_amount);
      if (i === 0 && min > 0) notes.push(`below ${min} no approval is routed - submitting is refused`);
      else if (i > 0 && reach !== Infinity && min > reach) notes.push(`${reach} to ${min} is not covered`);
      if (i > 0 && min <= reach) notes.push(`bands overlap from ${min} - the higher band's role decides`);
      reach = Math.max(reach, b.max_amount == null ? Infinity : Number(b.max_amount));
    });
    if (reach !== Infinity) notes.push(`above ${reach} is not covered`);
    const text = bands.map(b => `${b.min_amount}–${b.max_amount == null ? 'any amount' : b.max_amount}: ${b.required_role}`).join('; ');
    return `<li><strong>${escapeHTMLText(dt)}</strong> - ${escapeHTMLText(text)}${notes.length ? ` <span class="badge badge-warning">${escapeHTMLText(notes.join('; '))}</span>` : ''}</li>`;
  }).join('');
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.style.cssText = 'padding:16px 24px;margin-top:24px;';
  panel.innerHTML = `
    <h2 class="s-78a190">Who approves what</h2>
    <ul class="s-d93bcd">${coverage}</ul>
    <div class="s-58cada">
      <div class="form-group s-ef0b7a"><label class="form-label" for="approval-check-type">Record type</label>
        <select id="approval-check-type" class="form-select">${Object.keys(byType).sort().map(dt => `<option value="${escapeHTMLText(dt)}">${escapeHTMLText(dt)}</option>`).join('')}</select></div>
      <div class="form-group s-ef0b7a"><label class="form-label" for="approval-check-amount">Amount</label>
        <input id="approval-check-amount" type="number" min="0" step="0.01" class="form-input s-830eb9"></div>
      <p id="approval-check-result" role="status" class="s-ad7f18"></p>
    </div>
    <p class="s-d870e8"><a href="#" id="approval-rule-history">Rule changes are in the Activity Log (SAVE_APPROVAL_RULE / DELETE_APPROVAL_RULE)</a></p>`;
  container.appendChild(panel);
  const typeEl = panel.querySelector('#approval-check-type');
  const amountEl = panel.querySelector('#approval-check-amount');
  const out = panel.querySelector('#approval-check-result');
  const check = () => {
    if (amountEl.value === '') { out.textContent = ''; return; }
    const role = approvalRoleFor(rules, typeEl.value, Number(amountEl.value));
    out.textContent = role
      ? `${typeEl.value} for ${amountEl.value}: needs approval by ${role} (not the person who submitted it).`
      : `${typeEl.value} for ${amountEl.value}: no rule covers this amount - submitting it for approval is refused until a band covers it.`;
  };
  typeEl.addEventListener('change', check);
  amountEl.addEventListener('input', check);
  panel.querySelector('#approval-rule-history').addEventListener('click', e => { e.preventDefault(); setActiveMenu('menu-audit-logs'); renderView('audit-logs'); });
}

// openApprovalRuleModal: same real-form-modal pattern as the PIM bulk-edit
// modal (.modal-overlay/.modal-container, a <form> with a submit handler) -
// ruleId omitted opens it in create mode, otherwise pre-fills from
// state.approvalRules (looked up by id rather than embedding the row's JSON
// into an inline onclick attribute, which would need escaping doctype/role
// values that could contain quotes).
window.openApprovalRuleModal = function(ruleId) {
  const rule = ruleId != null ? state.approvalRules.find(r => r.id === ruleId) : null;
  const roleOptions = (state.approvalRuleRoles || []).length > 0
    ? state.approvalRuleRoles.map(role => `<option value="${escapeHTMLText(role)}" ${rule && rule.required_role === role ? 'selected' : ''}>${escapeHTMLText(role)}</option>`).join('')
    : `<option value="Store Manager">Store Manager</option><option value="Super Admin">Super Admin</option>`;

  document.getElementById('approval-rule-modal')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'approval-rule-modal';
  overlay.innerHTML = `
    <div class="modal-container">
      <div class="modal-header"><h3 class="modal-title">${rule ? 'Edit' : 'New'} Approval Rule</h3><button type="button" class="modal-close" aria-label="Close">×</button></div>
      <form>
        <div class="modal-body">
          <div class="form-group"><label class="form-label">Doctype</label><input type="text" class="form-input" id="ar-doctype" value="${rule ? escapeHTMLText(rule.doctype) : ''}" placeholder="e.g. PurchaseOrder" required></div>
          <div class="form-group"><label class="form-label">Min Amount</label><input type="number" step="0.01" class="form-input" id="ar-min" value="${rule ? rule.min_amount : '0'}" required></div>
          <div class="form-group"><label class="form-label">Max Amount (blank = no upper bound)</label><input type="number" step="0.01" class="form-input" id="ar-max" value="${rule && rule.max_amount != null ? rule.max_amount : ''}"></div>
          <div class="form-group"><label class="form-label">Required Role</label><select class="form-select" id="ar-role">${roleOptions}</select></div>
        </div>
        <div class="modal-footer"><button type="button" class="btn btn-secondary">Cancel</button><button type="submit" class="btn btn-primary">Save Rule</button></div>
      </form>
    </div>`;
  document.body.appendChild(overlay);

  const close = () => overlay.remove();
  overlay.querySelector('.modal-close').addEventListener('click', close);
  overlay.querySelector('.btn-secondary').addEventListener('click', close);
  overlay.querySelector('form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const doctype = document.getElementById('ar-doctype').value.trim();
    const minAmount = Number(document.getElementById('ar-min').value);
    const maxRaw = document.getElementById('ar-max').value.trim();
    const requiredRole = document.getElementById('ar-role').value;
    if (!doctype) return;
    const res = await apiFetch('/api/v1/approval/rules', {
      method: 'POST',
      body: JSON.stringify({
        id: rule ? rule.id : undefined,
        doctype, min_amount: minAmount,
        max_amount: maxRaw === '' ? null : Number(maxRaw),
        required_role: requiredRole
      })
    });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'Failed to save approval rule.');
      return;
    }
    close();
    renderView('approval-rules');
  });
};

window.deleteApprovalRuleRow = async function(ruleId) {
  if (!await showCustomConfirm('Delete this approval rule? Documents whose amount only matched this slab will no longer be approval-gated once it is removed.')) return;
  const res = await apiFetch(`/api/v1/approval/rules?id=${encodeURIComponent(ruleId)}`, { method: 'DELETE' });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to delete approval rule.');
    return;
  }
  renderView('approval-rules');
};

// Render Dynamic Labels view
function renderDynamicLabelsView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Dynamic Labels</h1>
    </div>
    <button class="btn btn-primary" ${actionAttrs('addNewLabelReplacement')}>
      <span>Add Translation Rule</span>
    </button>
  `;
  container.appendChild(header);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  let html = `
    <table>
      <thead>
        <tr>
          <th>Original Label</th>
          <th>Custom Overlay Translation</th>
          <th>Actions</th>
        </tr>
      </thead>
      <tbody>
  `;
  for (const [orig, custom] of Object.entries(state.labels)) {
    html += `
      <tr>
        <td>${escapeHTMLText(orig)}</td>
        <td class="s-7f6c47">${escapeHTMLText(custom)}</td>
        <td>
          <button class="action-btn action-btn-danger" ${actionAttrs('deleteLabelReplacement', [orig])}>Remove</button>
        </td>
      </tr>
    `;
  }
  html += `</tbody></table>`;
  panel.innerHTML = html;
  container.appendChild(panel);
}

window.addNewLabelReplacement = async function() {
  const orig = await showCustomPrompt('Enter original word/label (exact case-insensitive match, e.g. Brand):');
  if (!orig) return;
  const custom = await showCustomPrompt('Enter replacement overlay label (e.g. Material Grade):');
  if (!custom) return;
  
  const res = await apiFetch('/api/v1/labels', {
    method: 'POST',
    body: JSON.stringify({ original_text: orig, custom_text: custom })
  });
  if (!res) return;
  if (res.ok) {
    await fetchLabels();
    renderView('dynamic-labels');
  } else {
    await showApiError(res, 'Failed to add label translation.');
  }
};

window.deleteLabelReplacement = async function(orig) {
  if (await showCustomConfirm(`Remove label mapping for "${orig}"?`)) {
    const res = await apiFetch(`/api/v1/labels?original_text=${encodeURIComponent(orig)}`, {
      method: 'DELETE'
    });
    if (!res) return;
    if (res.ok) {
      await fetchLabels();
      renderView('dynamic-labels');
    } else {
      await showApiError(res, 'Failed to remove label translation.');
    }
  }
};

// Extension Hooks (client extension-layer admin, docs/extension_hooks_checklist.md
// gap found 2026-07-22): Stage 14.17-14.20 built the whole hook/token
// mechanism (engines/extensions.go) API-only - no screen existed anywhere in
// public/, so an admin needed curl/Postman to register a hook or issue a
// scoped token for a client's own hired developer. Reuses the same
// .table-panel/inline-form conventions Accounting Periods (Stage 20.34)
// already established for this shape of screen (a small create-form panel
// above a list table).
async function renderExtensionHooksView(container) {
  // 288.2: issuing a token is its own page (extension-hooks:tokens).
  if (currentViewTab === 'tokens') return renderExtensionTokensView(container);
  const res = await apiFetch('/api/v1/admin/extension/hooks');
  if (!res) return;

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Extension Hooks</h1>
    </div>
  `;
  container.appendChild(header);

  if (!res.ok) {
    renderErrorPanel(container, 'Failed to load extension hooks.', () => renderView('extension-hooks'));
    return;
  }
  const hooks = await res.json();

  const hookFormPanel = document.createElement('div');
  hookFormPanel.className = 'table-panel';
  hookFormPanel.style.padding = '24px';
  hookFormPanel.style.marginBottom = '24px';
  hookFormPanel.innerHTML = `
    <h2 class="s-bfc163">Register a Hook</h2>
    <div class="s-8a0cfa">
      <div class="form-group s-50435f">
        <label class="form-label" for="hook-point">Hook Point</label>
        <select id="hook-point" class="form-select s-771bd0">
          <option value="document.before_save">document.before_save</option>
          <option value="document.after_save">document.after_save</option>
        </select>
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="hook-doctype">Doctype</label>
        <input type="text" id="hook-doctype" class="form-input s-0fff9b" placeholder="e.g. Item, or * for every doctype">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="hook-target-url">Target URL (https://)</label>
        <input type="text" id="hook-target-url" class="form-input s-4810b3" placeholder="https://client-endpoint.example.com/hook">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="hook-timeout">Timeout (ms)</label>
        <input type="number" id="hook-timeout" class="form-input s-da190a" value="3000" min="1" max="10000">
      </div>
      <button class="btn btn-primary" id="hook-register-btn">Register Hook</button>
    </div>
    <div id="hook-form-error" class="login-error hidden s-50435f"></div>
  `;
  container.appendChild(hookFormPanel);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.style.marginBottom = '24px';
  panel.innerHTML = `
    <table>
      <thead><tr><th>Hook Point</th><th>Doctype</th><th>Target URL</th><th>Enabled</th><th>Timeout</th><th>Created By</th><th>Created</th><th>Actions</th></tr></thead>
      <tbody>
        ${hooks.length === 0
          ? `<tr><td colspan="8" class="s-306094">No extension hooks yet.</td></tr>`
          : hooks.map(h => `
            <tr>
              <td>${escapeHTMLText(h.hook_point)}${h.api_version ? ` <span class="text-muted">v${Number(h.api_version)}${h.api_sunset ? `, served until ${escapeHTMLText(h.api_sunset)}` : ''}</span>` : ''}</td>
              <td class="s-eed0f8" title="${escapeHTMLText(h.doctype)}">${h.doctype === '*' ? 'Every record type' : escapeHTMLText(getDoctypeLabel(h.doctype))}</td>
              <td class="s-e6d304">${escapeHTMLText(h.target_url)}</td>
              <td><span class="badge ${h.enabled ? 'badge-success' : 'badge-secondary'}">${h.enabled ? 'Enabled' : 'Disabled'}</span></td>
              <td>${h.timeout_ms}ms</td>
              <td>${h.created_by || ''}</td>
              <td>${h.created_at ? formatDateTime(h.created_at) : ''}</td>
              <td>
                <button class="action-btn" ${actionAttrs('viewExtensionHookLog', [h.id])}>View Log</button>
                <button class="action-btn action-btn-danger" ${actionAttrs('deleteExtensionHookRow', [h.id])}>Delete</button>
              </td>
            </tr>
          `).join('')}
      </tbody>
    </table>
  `;
  container.appendChild(panel);

  document.getElementById('hook-register-btn').addEventListener('click', async () => {
    const errorEl = document.getElementById('hook-form-error');
    errorEl.classList.add('hidden');
    const hookPoint = document.getElementById('hook-point').value;
    const doctype = document.getElementById('hook-doctype').value.trim();
    const targetUrl = document.getElementById('hook-target-url').value.trim();
    const timeoutMs = parseInt(document.getElementById('hook-timeout').value, 10) || 3000;
    if (!doctype || !targetUrl) {
      errorEl.textContent = 'Doctype and target URL are both required.';
      errorEl.classList.remove('hidden');
      return;
    }
    const createRes = await apiFetch('/api/v1/admin/extension/hooks', {
      method: 'POST',
      body: JSON.stringify({ hook_point: hookPoint, doctype, target_url: targetUrl, timeout_ms: timeoutMs })
    });
    if (!createRes) return;
    if (!createRes.ok) {
      errorEl.textContent = await getErrorMessage(createRes, 'Failed to register hook.');
      errorEl.classList.remove('hidden');
      return;
    }
    const created = await createRes.json();
    await showOneTimeSecretDialog(
      'Hook Registered',
      'HMAC signing secret - shown once, store it now. It is not persisted in plaintext anywhere and cannot be retrieved again:',
      created.secret
    );
    renderView('extension-hooks');
  });
}

// 288.2: Extension tokens - a short-lived token scoped to one doctype, for a
// client's own developer. Split out of Extension Hooks onto its own page.
function renderExtensionTokensView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = '<div class="page-title-section"><h1 class="page-title">Extension tokens</h1></div>';
  container.appendChild(header);
  const tokenPanel = document.createElement('div');
  tokenPanel.className = 'table-panel';
  tokenPanel.style.padding = '24px';
  tokenPanel.innerHTML = `
    <div class="s-8a0cfa">
      <div class="form-group s-50435f">
        <label class="form-label" for="token-scope-doctype">Scope Doctype</label>
        <input type="text" id="token-scope-doctype" class="form-input s-0fff9b" placeholder="e.g. Item">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="token-ttl">TTL (minutes, max 1440)</label>
        <input type="number" id="token-ttl" class="form-input s-da190a" value="60" min="1" max="1440">
      </div>
      <button class="btn btn-primary" id="token-issue-btn">Issue Token</button>
    </div>
    <div id="token-form-error" class="login-error hidden s-50435f"></div>
  `;
  container.appendChild(tokenPanel);

  document.getElementById('token-issue-btn').addEventListener('click', async () => {
    const errorEl = document.getElementById('token-form-error');
    errorEl.classList.add('hidden');
    const scopeDoctype = document.getElementById('token-scope-doctype').value.trim();
    const ttlMinutes = parseInt(document.getElementById('token-ttl').value, 10) || 60;
    if (!scopeDoctype) {
      errorEl.textContent = 'Scope doctype is required.';
      errorEl.classList.remove('hidden');
      return;
    }
    const tokenRes = await apiFetch('/api/v1/admin/extension/token', {
      method: 'POST',
      body: JSON.stringify({ scope_doctype: scopeDoctype, ttl_minutes: ttlMinutes })
    });
    if (!tokenRes) return;
    if (!tokenRes.ok) {
      errorEl.textContent = await getErrorMessage(tokenRes, 'Failed to issue token.');
      errorEl.classList.remove('hidden');
      return;
    }
    const data = await tokenRes.json();
    await showOneTimeSecretDialog(
      'Extension Token Issued',
      `Scoped to doctype "${data.scope_doctype}", expires in ${data.expires_in_minutes} minutes. Shown once - store it now:`,
      data.token
    );
  });
}

// Stage 38.2d / 55.21: API keys, OAuth clients and AI assistants - how an
// outside system connects. Ask 191: their own page, because they are the
// client's administration (admin.api-credentials, which Admin holds) while
// Extension Hooks is the platform's Super Admin screen. Loaded through the
// shell so each module is the one the loader published.
async function renderAPIAccessView(container) {
  const apiAccess = await loadViewModule('/view-api-access.js' + new URL(import.meta.url).search);
  await apiAccess.renderAPIAccessPanel(container);
  // Stage 148.37: AI assistants (shown only when the ai_access module is on).
  const aiAccess = await loadViewModule('/view-ai-access.js' + new URL(import.meta.url).search);
  await aiAccess.renderAIAccessPanel(container);
}

window.deleteExtensionHookRow = async function(hookId) {
  if (await showCustomConfirm('Delete this extension hook? Any 3rd-party integration depending on it will stop being called immediately.')) {
    const res = await apiFetch(`/api/v1/admin/extension/hooks/${hookId}`, { method: 'DELETE' });
    if (!res) return;
    if (res.ok) {
      renderView('extension-hooks');
    } else {
      await showApiError(res, 'Failed to delete extension hook.');
    }
  }
};

// The log belongs to one hook. The chosen hook is also kept for this tab, so
// a reload of #/view/extension-hook-log (which restores the screen, not the
// hook) still shows it; opened with no hook at all, the screen says how to
// pick one instead of requesting /hooks//log (49.4.4a: a 404 in the sweep).
const HOOK_LOG_KEY = 'erp_extension_hook_log_id';

window.viewExtensionHookLog = function(hookId) {
  currentExtensionHookLogId = hookId;
  try { sessionStorage.setItem(HOOK_LOG_KEY, hookId); } catch (e) { /* storage blocked - this visit still works */ }
  renderView('extension-hook-log');
};

async function renderExtensionHookLogView(container) {
  let hookId = currentExtensionHookLogId;
  if (!hookId) {
    try { hookId = sessionStorage.getItem(HOOK_LOG_KEY) || ''; } catch (e) { hookId = ''; }
    currentExtensionHookLogId = hookId;
  }
  const res = hookId ? await apiFetch(`/api/v1/admin/extension/hooks/${encodeURIComponent(hookId)}/log`) : null;
  if (hookId && !res) return;

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Hook Call Log</h1>
    </div>
    <button class="btn btn-outline" ${actionAttrs('renderView', ['extension-hooks'])}>Back to Extension Hooks</button>
  `;
  container.appendChild(header);

  if (!hookId) {
    const empty = document.createElement('div');
    empty.className = 'table-panel';
    empty.innerHTML = `<p class="s-de2e81">No hook chosen. Open <strong>Extension Hooks</strong> and press <strong>View Log</strong> on the hook whose calls you want to see.</p>`;
    container.appendChild(empty);
    return;
  }
  if (!res.ok) {
    renderErrorPanel(container, 'Failed to load hook log.', () => renderView('extension-hook-log'));
    return;
  }
  const entries = await res.json();

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.innerHTML = `
    <table>
      <thead><tr><th>Called At</th><th>Response Status</th><th>Latency</th><th>Error</th></tr></thead>
      <tbody>
        ${entries.length === 0
          ? `<tr><td colspan="4" class="s-306094">No calls logged yet for this hook. Entries appear here the first time its event fires.</td></tr>`
          : entries.map(e => `
            <tr>
              <td>${e.called_at ? formatDateTime(e.called_at) : ''}</td>
              <td>${e.response_status != null ? `<span class="badge ${e.response_status >= 200 && e.response_status < 300 ? 'badge-success' : 'badge-danger'}">${e.response_status}</span>` : '<span class="badge badge-secondary">-</span>'}</td>
              <td>${e.latency_ms}ms</td>
              <td class="s-25f4ca">${escapeHTMLText(e.error || '')}</td>
            </tr>
          `).join('')}
      </tbody>
    </table>
  `;
  container.appendChild(panel);
}

// showOneTimeSecretDialog: a 4th use of the existing custom-dialog chrome
// (alongside showCustomAlert/Confirm/Prompt) for the "generated, shown once,
// never retrievable again" pattern extension hook secrets and tokens both
// need - a readonly, pre-selected input so the value can't be accidentally
// edited but is one click away from being copied. Built with DOM property
// assignment (not innerHTML interpolation) specifically because this value
// is a live credential, not just display data.
function showOneTimeSecretDialog(title, message, secretValue) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    const titleEl = document.getElementById('custom-dialog-title');
    const msgEl = document.getElementById('custom-dialog-message');
    const extraEl = document.getElementById('custom-dialog-extra');
    const okBtn = document.getElementById('custom-dialog-ok-btn');
    const cancelBtn = document.getElementById('custom-dialog-cancel-btn');
    const closeBtn = document.getElementById('custom-dialog-close-btn');

    titleEl.textContent = title;
    msgEl.textContent = message;

    extraEl.innerHTML = '';
    const input = document.createElement('input');
    input.type = 'text';
    input.className = 'form-input';
    input.style.cssText = 'width: 100%; margin-top: 12px; font-family: Consolas, Monaco, monospace;';
    input.readOnly = true;
    input.value = secretValue;
    input.addEventListener('click', () => input.select());
    extraEl.appendChild(input);
    extraEl.classList.remove('hidden');
    cancelBtn.style.display = 'none';
    backdrop.classList.remove('hidden');

    input.focus();
    input.select();

    const cleanUp = () => {
      backdrop.classList.add('hidden');
      extraEl.innerHTML = '';
      extraEl.classList.add('hidden');
      cancelBtn.style.display = '';
      okBtn.replaceWith(okBtn.cloneNode(true));
      closeBtn.replaceWith(closeBtn.cloneNode(true));
    };

    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => { cleanUp(); resolve(true); });
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => { cleanUp(); resolve(true); });
  });
}

// 193: an edit is logged as "<Doctype> Fields changed: {json} for Document ID: <id>".
// Show it as "Task <id>: packed weight kg - to 1" rather than the raw JSON.
function auditDetailText(details) {
  // 319.11: a create or delete row is the trigger's "Created Document ID: <id> with
  // data: {json}" ("Deleted ... having data:"); show the id and its first fields.
  const c = /^(Created|Deleted) Document ID: (\S+) (?:with|having) data: (\{.*\})\s*$/s.exec(details || '');
  if (c) {
    let data;
    try { data = JSON.parse(c[3]); } catch { return `${c[1]} ${c[2]}`; }
    const parts = Object.entries(data || {})
      .filter(([k, v]) => k !== 'id' && v !== null && v !== '' && typeof v !== 'object' && !(k === 'code' && v === c[2]))
      .map(([k, v]) => `${k.replace(/_/g, ' ')} ${v}`);
    const more = parts.length > 4 ? `; +${parts.length - 4} more` : '';
    return `${c[1]} ${c[2]}${parts.length ? ': ' + parts.slice(0, 4).join('; ') + more : ''}`;
  }
  const m = /^(.*?)\s*Fields changed: (\{.*\}) for Document ID: (\S+)(.*)$/s.exec(details || '');
  if (!m) return details;
  let diff;
  try { diff = JSON.parse(m[2]); } catch { return details; }
  const val = v => (v === null || v === undefined || v === '' ? '-' : String(v));
  // 319.11: a changed list or group (match details, lines) reads "changed", not raw JSON.
  const isObj = v => v !== null && typeof v === 'object';
  const parts = Object.entries(diff).map(([k, d]) => (isObj(d && d.old) || isObj(d && d.new)
    ? `${k.replace(/_/g, ' ')} changed`
    : `${k.replace(/_/g, ' ')} ${val(d && d.old)} to ${val(d && d.new)}`));
  return `${m[1] ? m[1] + ' ' : ''}${m[3]}: ${parts.join('; ')}${m[4] || ''}`;
}

// Render Activity Log (internal name still Log Hub) & panic dashboard logs
// Stage 155.3: each log is its own sidebar entry ("audit-logs:<log>").
// Ask 311 (288.3(c)): Security Events is five pages, one job each; view-security.js draws them.
const LOG_PAGES = { audit: 'Activity Log', system: 'System Errors', integration: 'Integration Payloads', jobs: 'Async Jobs', security: 'Security Events',
  'security-access': 'Access Review', 'security-trace': 'Trace & Evidence', 'security-notify': 'Breach Notifications', 'security-emergency': 'Emergency Controls' };
// Ask 191: the logs a role may lack even when it opens this screen (Admin holds no system.logs,
// Stage 125). Neither is fetched without its capability, so no 403 lands in the console.
const LOG_CAPABILITY = { system: 'system.logs', jobs: 'jobs.view' };
const canSeeLog = tab => !LOG_CAPABILITY[tab] || state.permissions.capabilities.has(LOG_CAPABILITY[tab]);
async function renderLogHubView(container) {
  const logTab = LOG_PAGES[currentViewTab] && canSeeLog(currentViewTab) ? currentViewTab : 'audit';
  currentViewTab = logTab;
  setActiveMenu(logTab === 'audit' ? 'menu-audit-logs' : `menu-log-${logTab}`);
  // 496.17: each log page loads only its own list (the Security pages none),
  // not all four one after another before any page draws.
  const auditRes = logTab === 'audit' ? await apiFetch('/api/v1/logs/audit') : null;
  const auditLoadFailed = !!auditRes && !auditRes.ok;
  const auditLogs = auditRes && auditRes.ok ? await auditRes.json() : [];

  const sysRes = logTab === 'system' ? await apiFetch('/api/v1/logs/system') : null;
  const sysLoadFailed = !!sysRes && !sysRes.ok;
  const systemLogs = sysRes && sysRes.ok ? await sysRes.json() : [];

  // Stage 9.2: Integration payload logs - wire the existing backend endpoint
  // that was previously unreachable from the UI.
  const intRes = logTab === 'integration' ? await apiFetch('/api/v1/integration/logs') : null;
  const intLoadFailed = !!intRes && !intRes.ok;
  const intLogs = (intRes && intRes.ok ? await intRes.json() : null) || [];

  // Stage 38.6: the async job runner's visibility screen, same pane pattern.
  const jobsRes = logTab === 'jobs' ? await apiFetch('/api/v1/jobs') : null;
  let jobsLoadFailed = !!jobsRes && !jobsRes.ok;
  let jobs = jobsRes && jobsRes.ok ? ((await jobsRes.json()).jobs || []) : [];

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">${LOG_PAGES[logTab]}</h1>
    </div>
  `;
  container.appendChild(header);

  // Tab content container
  const tabContent = document.createElement('div');
  tabContent.id = 'log-hub-tab-content';
  container.appendChild(tabContent);
  tabContent.addEventListener('click', (event) => {
    const retry = event.target.closest('[data-integration-retry-id]');
    if (retry) {
      retryIntegrationEvent(retry.dataset.integrationRetryId);
      return;
    }
    // 206.3: the fix list's two actions sit inside the clickable row.
    const copyFix = event.target.closest('[data-fault-copy]');
    if (copyFix) { copyFaultBrief(copyFix); return; }
    const resolve = event.target.closest('[data-fault-resolve]');
    if (resolve) { resolveFault(resolve.dataset.faultResolve); return; }
    const logRow = event.target.closest('[data-log-id]');
    if (logRow && window.viewStackTrace) window.viewStackTrace(logRow.dataset.logId);
  });
  tabContent.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    if (event.target.closest('button')) return;
    const logRow = event.target.closest('[data-log-id]');
    if (logRow && window.viewStackTrace) {
      event.preventDefault();
      window.viewStackTrace(logRow.dataset.logId);
    }
  });

  function renderAuditPane() {
    tabContent.innerHTML = `
      <div class="table-panel">
        <h3 class="s-d965ea">Audit Logs</h3>
        ${auditLoadFailed ? `<p class="s-3b614c">Failed to load audit logs. <button class="btn btn-outline btn-sm" ${actionAttrs('renderView', ['audit-logs'])}>Try Again</button></p>` : ''}
        <div class="table-wrapper">
          <table>
            <thead>
              <tr>
                <th>User</th>
                <th>Action</th>
                <th>Details</th>
                <th>Timestamp</th>
              </tr>
            </thead>
            <tbody>
              ${auditLogs.length === 0 ? '<tr><td colspan="4" class="s-306094">No audit logs found for the current filter. Widen the date range or clear the filter above.</td></tr>' : auditLogs.map(l => `
                <tr>
                  <td>${escapeHTMLText(l.user_id)}</td>
                  <td>${escapeHTMLText(l.action)}</td>
                  <td class="s-6cb285" title="${escapeHTMLText(String(l.details || '').slice(0, 2000))}">${escapeHTMLText(auditDetailText(l.details))}</td>
                  <td class="s-73e1c9">${escapeHTMLText(l.created_at ? formatDateTime(l.created_at) : '')}</td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  // 206.2/206.3: open faults only, one row per fault (the server groups them).
  // Copy for fix hands the fault to a developer; Resolve (Super Admin) hides it
  // until it happens again.
  function renderSystemPane() {
    const canResolve = !!state.permissions.isSuperAdmin;
    tabContent.innerHTML = `
      <div class="table-panel">
        <h3 class="s-d965ea">Open errors</h3>
        ${sysLoadFailed ? `<p class="s-3b614c">Failed to load system logs. <button class="btn btn-outline btn-sm" ${actionAttrs('renderView', ['audit-logs'])}>Try Again</button></p>` : ''}
        <div class="table-wrapper">
          <table>
            <thead>
              <tr>
                <th>Severity</th>
                <th>Module</th>
                <th>Error Message</th>
                <th>Count</th>
                <th>Last seen</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              ${systemLogs.length === 0 ? '<tr><td colspan="6" class="s-306094">No open errors.</td></tr>' : systemLogs.map(l => `
                <tr class="s-3b6a3a" data-log-id="${escapeHTMLText(l.log_id)}" tabindex="0" role="button">
                  <td><span class="badge badge-secondary">${escapeHTMLText(l.severity)}</span></td>
                  <td>${escapeHTMLText(l.module_source)}</td>
                  <td class="s-8cadba">${escapeHTMLText(l.error_message)}</td>
                  <td>${escapeHTMLText(String(l.count || 1))}</td>
                  <td class="s-73e1c9">${escapeHTMLText(l.created_at ? formatDateTime(l.created_at) : '')}</td>
                  <td>
                    <button type="button" class="btn btn-sm btn-outline" data-fault-copy="${escapeHTMLText(l.log_id)}">Copy for fix</button>
                    ${canResolve ? `<button type="button" class="btn btn-sm btn-outline" data-fault-resolve="${escapeHTMLText(l.log_id)}">Resolve</button>` : ''}
                  </td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  // 206.3: a ready brief to paste to the developer (or Claude) - which
  // client, what failed, how often, and the trace.
  function faultBrief(l) {
    const seen = (l.count || 1) > 1
      ? `${l.count} times, first ${formatDateTime(l.first_seen)}, last ${formatDateTime(l.created_at)}`
      : `once, ${formatDateTime(l.created_at)}`;
    return [
      `Fix this ERP system error (System Errors on ${location.host}).`,
      `Module: ${l.module_source}`,
      `Severity: ${l.severity}`,
      `Error: ${l.error_message}`,
      `Seen: ${seen}`,
      `Reference: ${l.correlation_id || l.log_id}`,
      '',
      'Trace:',
      l.stack_trace || 'No trace available.',
    ].join('\n');
  }

  function copyFaultBrief(btn) {
    const log = systemLogs.find(x => x.log_id === btn.dataset.faultCopy);
    if (!log) return;
    btn.dataset.copyValue = encodeURIComponent(faultBrief(log));
    window.copyValueToClipboard(btn);
  }

  async function resolveFault(logId) {
    if (!await showCustomConfirm('Resolve this error? It comes back if it happens again.')) return;
    const res = await apiFetch('/api/v1/logs/system/resolve', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ log_id: logId }),
    });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Could not resolve this error.'); return; }
    const i = systemLogs.findIndex(x => x.log_id === logId);
    if (i >= 0) systemLogs.splice(i, 1);
    showToast('Resolved.');
    renderSystemPane();
  }

  function renderIntegrationPane() {
    tabContent.innerHTML = `
      <div class="table-panel">
        <h3 class="s-d965ea">Integration Payloads</h3>
        ${intLoadFailed ? `<p class="s-3b614c">Failed to load integration logs. <button class="btn btn-outline btn-sm" ${actionAttrs('renderView', ['audit-logs'])}>Try Again</button></p>` : ''}
        <div class="table-wrapper">
          <table>
            <thead>
              <tr>
                <th>Event</th>
                <th>Status</th>
                <th>Attempts</th>
                <th>Payload</th>
                <th>Timestamp</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              ${intLogs.length === 0 ? '<tr><td colspan="6" class="s-306094">No integration payloads found for the current filter. Widen the date range or clear the filter above.</td></tr>' : intLogs.map(l => `
                <tr>
                  <td class="s-eed0f8">${escapeHTMLText(l.event_name)}</td>
                  <td><span class="badge ${l.status === 'Dispatched' || l.status === 'Success' ? 'badge-success' : l.status === 'Failed' ? 'badge-danger' : 'badge-secondary'}">${escapeHTMLText(l.status)}</span></td>
                  <td>${escapeHTMLText(l.attempts)}</td>
                  <td class="s-9a3fc7" title="${escapeHTMLText(JSON.stringify(l.payload || {}))}">${escapeHTMLText(JSON.stringify(l.payload || {}))}</td>
                  <td class="s-73e1c9">${escapeHTMLText(l.created_at)}</td>
                  <td>
                    ${l.status === 'Failed' ? `<button class="btn btn-sm btn-outline" data-integration-retry-id="${escapeHTMLText(l.id)}">Retry</button>` : '<span class="s-adb23a">-</span>'}
                  </td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  function jobStatusBadgeClass(status) {
    if (status === 'Succeeded') return 'badge-success';
    if (status === 'DeadLettered' || status === 'Failed') return 'badge-danger';
    if (status === 'Cancelled') return 'badge-secondary';
    if (status === 'Quarantined') return 'badge-warning';
    return 'badge-secondary'; // Pending, Leased
  }

  async function reloadJobs() {
    const res = await apiFetch('/api/v1/jobs');
    // BLD-036: jobsLoadFailed must be reassigned here (see its `let` above),
    // not just `jobs` - otherwise a successful retry still rendered the
    // stale "Failed to load" message because the pane re-render only ever
    // reads the closure variable, never recomputes it.
    jobsLoadFailed = !!res && !res.ok;
    jobs = res && res.ok ? ((await res.json()).jobs || []) : [];
    renderJobsPane();
  }

  function renderJobsPane() {
    // 49.3.1: Retry / Replay / Cancel need jobs.manage (Admin, Super Admin); an
    // Auditor sees the list only. The server refuses anyone else either way.
    const manage = state.permissions.isAdmin || state.permissions.capabilities.has('jobs.manage');
    tabContent.innerHTML = `
      <div class="table-panel">
        <h3 class="s-d965ea">Async Jobs</h3>
        ${jobsLoadFailed ? `<p class="s-3b614c">Failed to load async jobs. <button class="btn btn-outline btn-sm" id="log-hub-jobs-retry-btn">Try Again</button></p>` : ''}
        <div class="table-wrapper">
          <table>
            <thead>
              <tr>
                <th>Type</th>
                <th>Actor</th>
                <th>Status</th>
                <th>Attempts</th>
                <th>Progress</th>
                <th>Last Error</th>
                <th>Updated</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              ${jobs.length === 0 ? '<tr><td colspan="8" class="s-306094">No async jobs found for the current filter.</td></tr>' : jobs.map(j => `
                <tr>
                  <td class="s-eed0f8">${escapeHTMLText(j.job_type)}</td>
                  <td class="s-11a508">${escapeHTMLText(j.actor || '-')}</td>
                  <td><span class="badge ${jobStatusBadgeClass(j.status)}">${escapeHTMLText(j.status)}</span></td>
                  <td>${j.attempts}/${j.max_attempts}</td>
                  <td>${j.progress_pct}%</td>
                  <td class="s-c6e5af" title="${escapeHTMLText(j.last_error || '')}">${escapeHTMLText(j.last_error || '-')}</td>
                  <td class="s-73e1c9">${j.updated_at}</td>
                  <td>
                    ${manage && (j.status === 'Failed' || j.status === 'DeadLettered' || j.status === 'Cancelled') ? `<button class="btn btn-sm btn-outline" data-job-action="retry" data-job-id="${escapeHTMLText(j.id)}">Retry</button>` : ''}
                    ${manage && j.status === 'Quarantined' ? `<button class="btn btn-sm btn-outline" data-job-action="retry" data-job-id="${escapeHTMLText(j.id)}">Replay</button>` : ''}
                    ${manage && (j.status === 'Pending' || j.status === 'Leased') ? `<button class="btn btn-sm btn-outline" data-job-action="cancel" data-job-id="${escapeHTMLText(j.id)}">Cancel</button>` : ''}
                    ${(j.status === 'Succeeded') ? '<span class="s-adb23a">-</span>' : ''}
                  </td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </div>
    `;
    const retryBtn = document.getElementById('log-hub-jobs-retry-btn');
    if (retryBtn) retryBtn.addEventListener('click', reloadJobs);
    tabContent.querySelectorAll('[data-job-action]').forEach(button => {
      button.addEventListener('click', () => {
        if (button.dataset.jobAction === 'retry') retryAsyncJob(button.dataset.jobId);
        else if (button.dataset.jobAction === 'cancel') cancelAsyncJob(button.dataset.jobId);
      });
    });
  }

  window.retryAsyncJob = async function(jobId) {
    if (!await showCustomConfirm('Retry this job?')) return;
    const res = await apiFetch(`/api/v1/jobs/${encodeURIComponent(jobId)}/retry`, { method: 'POST' });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Failed to retry this job.'); return; }
    showToast('Job queued for retry.');
    reloadJobs();
  };

  window.cancelAsyncJob = async function(jobId) {
    if (!await showCustomConfirm('Cancel this job?')) return;
    const res = await apiFetch(`/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`, { method: 'POST' });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Failed to cancel this job.'); return; }
    showToast('Job cancelled.');
    reloadJobs();
  };

  if (logTab.startsWith('security')) import('./view-security.js' + new URL(import.meta.url).search).then(m => m.renderSecurityPane(tabContent, logTab));
  else ({ audit: renderAuditPane, system: renderSystemPane, integration: renderIntegrationPane, jobs: renderJobsPane })[logTab]();

  window.viewStackTrace = async function(logId) {
    const log = systemLogs.find(x => x.log_id === logId);
    if (!log) return;
    // 47.14.1: named by module and time, not by the log row's UUID (kept as the last line for support).
    // 206.2: a grouped fault also says how often it happened.
    const seen = (log.count || 1) > 1 ? `\n${log.count} times since ${formatDateTime(log.first_seen)}` : '';
    await showCustomAlert(`${log.module_source || 'System'} - ${log.created_at ? formatDateTime(log.created_at) : ''}${seen}

${log.stack_trace || 'No trace available.'}

Reference: ${logId}`, 'Stack Trace');
  };
}

// Stage 9.2: Retry button handler for failed integration events
window.retryIntegrationEvent = async function(eventId) {
  if (!await showCustomConfirm('Retry this failed integration event?')) return;
  const res = await apiFetch('/api/v1/integration/retry', {
    method: 'POST',
    body: JSON.stringify({ event_id: eventId })
  });
  if (!res) return;
  if (res.ok) {
    await showCustomAlert('Integration event queued for retry.', 'Retry Initiated');
    renderView('audit-logs:integration');
  } else {
    await showApiError(res, 'Failed to retry integration event.');
  }
};

// Ask 192 (191.1): no "Test Panic Recovery" button here any more. The route
// /api/v1/debug/panic is registered only outside production, so the button
// ended in an error on every live site; dev / test call the route directly.

// Configuration (Stage 28.1): the module-by-module admin Settings screen.
// Fully generic - it renders whatever engines/settings_registry.go declares,
// one section per module, each setting drawn by its declared type (number/
// toggle/text/select). Registering a setting on the backend makes it appear
// here with no frontend change. HR/Admin only (GET/PUT /api/v1/admin/settings
// enforce requireHRAdmin server-side).
let configSettings = [];       // full definitions+values from the server
let configDirty = {};          // key -> new value, only for changed keys
let configSelectedModule = '';
let configSearch = '';      // Stage 55.21: filters every module at once

// Stage 55.3: the core masters in dependency order (GET /api/v1/setup/path),
// recomputed from live data each visit, so it resumes wherever the client is.
// Stage 91.3 (decided 2026-10-21): the guided setup - company and legal
// entity, stores, tax, number series, users and roles, items, approval rules,
// print formats, in that order. Each step says what it asks and opens its
// plain form (codes are given on save); the Next one is lit; optional steps
// never hold the setup open.
async function renderSetupPathPanel(host) {
  const res = await apiFetch('/api/v1/setup/path');
  if (!res || !res.ok) return; // the settings below still work without it
  const { steps = [] } = await res.json();
  const remaining = steps.filter(s => !s.done && !s.optional).length;
  const label = Object.fromEntries(steps.map(s => [s.id, s.label]));
  const details = document.createElement('details');
  details.className = 'table-panel setup-guide';
  details.id = 'setup-guide';
  details.style.cssText = 'padding:12px 20px;margin-bottom:24px;';
  // Stage 144: folded to one line with a Continue button; Home's "Continue
  // setup" opens it unfolded - a window flag, because Home imports this file
  // under another URL, which makes it a second copy of this module.
  details.open = !!window.configOpenSetupGuide && remaining > 0;
  window.configOpenSetupGuide = false;
  const next = remaining > 0 ? steps.find(s => s.next && !s.done) : null;
  // 47.12.4 (ask 179): one badge per step - a step with records that fails its
  // checks reads its state (Invalid, Awaiting Approval...), not a green Done beside it.
  const stateShown = s => s.state && !['Ready', 'Draft'].includes(s.state);
  const badge = s => s.done && stateShown(s) ? [s.state === 'Invalid' ? 'badge-danger' : 'badge-warning', s.state]
    : s.done ? ['badge-success', 'Done'] : s.next ? ['badge-warning', 'Next']
    : s.optional ? ['', 'Optional'] : s.waiting_for.length ? ['', 'Waiting'] : ['', 'To do'];
  const toCheck = steps.reduce((n, s) => n + setupFailingChecks(s).length, 0);
  details.innerHTML = `
    <summary class="s-160dd9">Guided setup - ${remaining === 0 ? (toCheck ? 'all steps entered' : 'everything a client needs is in place') : `${remaining} step${remaining === 1 ? '' : 's'} to go`}${toCheck
      ? ` <span class="badge badge-warning s-391ef1">${toCheck} to check</span>` : ''}${next
      ? ` <span class="text-muted s-7e3a94">· Next: ${escapeHTMLText(next.label)}</span> <button type="button" class="btn btn-primary btn-sm s-78fa54" data-setup-next>Continue</button>` : ''}</summary>
    <ol class="s-5c6f1c">${steps.map(s => {
      const [cls, text] = badge(s);
      return `<li data-step-id="${escapeHTMLText(s.id)}"${s.next ? ' class="u-fw5"' : ''}>
        <span class="badge ${cls}">${text}</span>
        <strong>${escapeHTMLText(s.label)}</strong>
        <span class="text-muted">${s.count ? `(${escapeHTMLText(String(s.count))})` : ''}${!s.done && s.waiting_for.length ? ` - after ${escapeHTMLText(s.waiting_for.map(w => label[w] || w).join(', '))}` : ''}${(s.owners || []).length ? ` · Owner: ${escapeHTMLText(s.owners.join(', '))}` : ''}</span>
        ${s.view
          ? `<button class="${s.next ? 'btn btn-primary btn-sm' : 'action-btn'}" data-setup-view="${escapeHTMLText(s.view)}">${s.next ? 'Start here' : 'Open'}</button>`
          : (s.doctypes || []).map(dt => `<button class="${s.next ? 'btn btn-primary btn-sm' : 'action-btn'}" data-setup-doctype="${escapeHTMLText(dt)}">${escapeHTMLText(getDoctypeLabel(dt))}</button>`).join(' ')}
        ${s.note ? `<div class="text-muted s-269fff">${escapeHTMLText(s.note)}</div>` : ''}
        ${!s.done && stateShown(s) ? `<span class="badge ${s.state === 'Invalid' ? 'badge-danger' : ''}" data-setup-state>${escapeHTMLText(s.state)}</span>` : ''}
        <button type="button" class="action-btn" data-setup-history="${escapeHTMLText(s.id)}">History</button>
        ${setupCheckLines(s)}
        <div data-setup-history-box="${escapeHTMLText(s.id)}" class="hidden"></div>
      </li>`;
    }).join('')}</ol>
    <div class="s-5c6f1c"><div><button type="button" class="action-btn" data-setup-try title="Sample PO, receipt and sale; nothing saved">Try it</button></div>
    <ul class="s-5c6f1c hidden" data-setup-try-list></ul></div>`;
  host.replaceChildren(details);
  details.querySelectorAll('[data-setup-view]').forEach(btn => btn.addEventListener('click', () => {
    setActiveMenu(`menu-${btn.dataset.setupView}`);
    renderView(btn.dataset.setupView);
  }));
  // The master's list, with a way back here (the Stage 57.2 detour).
  details.querySelectorAll('[data-setup-doctype]').forEach(btn => btn.addEventListener('click', () => window.openSetupDoctype(btn.dataset.setupDoctype)));
  // Stage 47.12.4: a step's state history (who, when, from, to) and a note.
  details.querySelectorAll('[data-setup-history]').forEach(btn => btn.addEventListener('click', () => toggleSetupHistory(details, btn.dataset.setupHistory)));
  // 370.10: Try it runs a sample purchase order, goods receipt and sale.
  const tryBtn = details.querySelector('[data-setup-try]');
  tryBtn.addEventListener('click', () => runSetupTry(details, tryBtn));
  // Continue = the next step's own first button.
  const nextBtn = details.querySelector('[data-setup-next]');
  if (nextBtn) nextBtn.addEventListener('click', event => {
    event.preventDefault();
    const row = [...details.querySelectorAll('li[data-step-id]')].find(li => li.dataset.stepId === next.id);
    const target = row && row.querySelector('[data-setup-view], [data-setup-doctype]');
    if (target) target.click(); else details.open = true;
  });
}

// 370.10: GET /api/v1/setup/path?try=1 builds a sample purchase order, goods
// receipt and sale from the client's own first store, vendor and item and runs
// each through the save checks; nothing is saved. Each line reads OK, Refused
// (the check's message) or Waiting (what to add first, with its button).
async function runSetupTry(details, btn) {
  const list = details.querySelector('[data-setup-try-list]');
  btn.disabled = true;
  const res = await apiFetch('/api/v1/setup/path?try=1');
  btn.disabled = false;
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Could not run the try.'); return; }
  const tries = (await res.json()).try || [];
  const badge = { ok: ['badge-success', 'OK'], refused: ['badge-danger', 'Refused'], waiting: ['badge-warning', 'Waiting'] };
  list.innerHTML = tries.map(t => {
    const [cls, text] = badge[t.state] || ['', t.state];
    return `<li data-try-id="${escapeHTMLText(t.id)}"><span class="badge ${cls}">${text}</span> <strong>${escapeHTMLText(t.label)}</strong>${t.doctype
      ? ` <button type="button" class="action-btn" data-setup-doctype="${escapeHTMLText(t.doctype)}">${escapeHTMLText(getDoctypeLabel(t.doctype))}</button>` : ''}${t.view
      ? ` <button type="button" class="action-btn" data-setup-view="${escapeHTMLText(t.view)}">Open</button>` : ''}${t.detail
      ? `<div class="text-muted s-269fff">${escapeHTMLText(t.detail)}</div>` : ''}</li>`;
  }).join('');
  list.classList.remove('hidden');
  list.querySelectorAll('[data-setup-doctype]').forEach(b => b.addEventListener('click', () => window.openSetupDoctype(b.dataset.setupDoctype)));
  list.querySelectorAll('[data-setup-view]').forEach(b => b.addEventListener('click', () => {
    setActiveMenu(`menu-${b.dataset.setupView}`);
    renderView(b.dataset.setupView);
  }));
}

async function toggleSetupHistory(details, stepId) {
  const box = details.querySelector(`[data-setup-history-box="${stepId}"]`);
  box.classList.toggle('hidden');
  if (box.classList.contains('hidden')) return;
  const res = await apiFetch(`/api/v1/setup/path/${encodeURIComponent(stepId)}/history`);
  if (!res || !res.ok) { box.textContent = 'Could not load.'; return; }
  const { history = [] } = await res.json();
  const line = h => h.kind === 'Note'
    ? `<li><b>Note</b> ${escapeHTMLText(h.note)}${h.attachment ? ` <span class="text-muted">[${escapeHTMLText(h.attachment)}]</span>` : ''} <span class="text-muted">- ${escapeHTMLText(h.changed_by)}, ${escapeHTMLText(h.changed_at)}</span></li>`
    : `<li>${h.from_state ? `${escapeHTMLText(h.from_state)} &rarr; ` : ''}<b>${escapeHTMLText(h.to_state)}</b> <span class="text-muted">- ${escapeHTMLText(h.changed_by)}, ${escapeHTMLText(h.changed_at)}</span></li>`;
  box.innerHTML = `<ul data-setup-history-list class="s-1e202e">${history.map(line).join('') || '<li class="text-muted">Nothing yet.</li>'}</ul>
    <div class="s-a65a69">
      <input class="form-input s-b8f210" data-setup-note placeholder="Note" maxlength="2000">
      <input class="form-input s-300ade" data-setup-attach placeholder="Attachment" maxlength="500">
      <button type="button" class="btn btn-outline btn-sm" data-setup-note-add>Add</button></div>`;
  box.querySelector('[data-setup-note-add]').addEventListener('click', async () => {
    const note = box.querySelector('[data-setup-note]').value, attachment = box.querySelector('[data-setup-attach]').value;
    const r = await apiFetch(`/api/v1/setup/path/${encodeURIComponent(stepId)}/note`, { method: 'POST', body: JSON.stringify({ note, attachment }) });
    if (!r) return;
    if (!r.ok) { showCustomAlert(await getErrorMessage(r, 'Could not add the note.'), 'Note'); return; }
    box.classList.add('hidden');
    toggleSetupHistory(details, stepId);
  });
}

// Stage 47.16.4h.2 (47.12.4's screen part): what a step's records still fail,
// from the same checks GET /api/v1/setup/path returns. A warning never holds
// the step; a blocking check is shown once the step has records - on a step
// not started its "none yet" is already the To do badge.
function setupFailingChecks(s) {
  const started = s.state !== 'Draft' && s.state !== 'Waived';
  return (s.checks || []).filter(c => !c.passed && (c.severity !== 'Blocking' || started));
}

function setupCheckLines(s) {
  const lines = setupFailingChecks(s).map(c => {
    const warn = c.severity !== 'Blocking';
    return `<div data-setup-check="${escapeHTMLText(c.id)}" class="s-f35a6a">
      <span class="badge ${warn ? 'badge-warning' : 'badge-danger'}">${warn ? 'Warning' : 'Fix'}</span>
      ${escapeHTMLText(c.label)}${c.detail ? `<span class="text-muted"> - ${escapeHTMLText(c.detail)}</span>` : ''}</div>`;
  });
  if (s.state === 'Awaiting Approval') {
    lines.unshift('<div class="s-f35a6a"><span class="badge">Awaiting approval</span></div>');
  }
  return lines.join('');
}

// mountSetupGuideCard (91.3) puts "finish setting up" on an admin's Home
// while a step is left - after a reset and for every new client.
async function mountSetupGuideCard(host) {
  // 162.5: Home already painted the last-known card (view-dashboards.js, before
  // this module loads); this corrects it and remembers the new state.
  const key = `erp_setup_card:${localStorage.getItem('erp_tenant_id') || ''}:${localStorage.getItem('erp_username') || ''}`;
  const paint = (n, label) => {
    host.innerHTML = `<div class="table-panel s-6da4d3">
    <div class="s-cdf035"><strong>Finish setting up</strong> <span class="text-muted">- ${n} step${n === 1 ? '' : 's'} to go. Next: ${escapeHTMLText(label)}.</span></div>
    <button type="button" class="btn btn-primary btn-sm" id="setup-guide-go">Continue setup</button></div>`;
    host.querySelector('#setup-guide-go').addEventListener('click', () => {
      window.configOpenSetupGuide = true;
      setActiveMenu('menu-configuration');
      renderView('configuration');
    });
  };
  const remember = (v) => { try { localStorage.setItem(key, JSON.stringify(v)); } catch (_) { /* private window: no memory */ } };
  const res = await apiFetch('/api/v1/setup/path').catch(() => null);
  if (!res || !res.ok) return;
  const { steps = [] } = await res.json();
  const left = steps.filter(s => !s.done && !s.optional);
  if (!left.length) { host.innerHTML = ''; remember({ n: 0 }); return; }
  const next = left.find(s => s.next) || left[0];
  remember({ n: left.length, label: next.label });
  paint(left.length, next.label);
}

// Stage 144 (user, 2026-10-29: "Setting page is not good, Make it easy UI. 1st
// some config menu then 10 sub menu not looks good and diff to understand"):
// Configuration opens on an overview - every module as a card under a few
// plain headings, Guided setup folded to one line - and a module opens as its
// own page, configuration:<module>, so the address, a refresh and browser Back
// follow it. This replaced a 26-row rail under the 12-step setup list. A
// module the registry gains later shows under "Other" until it is filed here.
const CONFIG_GROUPS = [
  { title: 'Company', modules: ['Industry', 'Setup Workbook', 'App branding', 'Localization', 'Printing'] },
  { title: 'Go-live', modules: ['Go-live scope', 'Structure', 'Finance start', 'Cutover', 'Go-live gate'] }, // 47.12 / 49.17.3
  { title: 'Selling', modules: ['Point of Sale', 'Store app', 'Sales & Returns', 'OMS', 'CRM', 'Loyalty'] },
  { title: 'Buying and stock', modules: ['Procurement', 'Procurement & GRN', 'Inventory', 'Item fields', 'Warehouse', 'Stock Transfer', 'PIM', 'Manufacturing'] },
  { title: 'Money and tax', modules: ['Finance', 'GST & Compliance', 'HR & Payroll'] },
  { title: 'System', modules: ['Security', 'Platform', 'Reports', 'Integrations'] }
];
const CONFIG_HINTS = {
  'Industry': 'Your business type',
  'Setup Workbook': 'Everything from one Excel',
  'App branding': 'Logo · colour',
  'Localization': 'Country · date order',
  'Printing': 'Reprints · print rules',
  'Point of Sale': 'Till · cash · discounts',
  'Store app': 'Shared phone lock',
  'Sales & Returns': 'Return window',
  'OMS': 'Channel orders · settlements',
  'CRM': 'Messages · quiet hours · churn',
  'Loyalty': 'Points · tiers · redemption',
  'Procurement': 'Purchase orders · goods receipt',
  'Procurement & GRN': 'Delivery dates · late receipts',
  'Inventory': 'Barcodes · batches · e-way bill',
  'Item fields': 'What the item form asks',
  'Go-live scope': 'Five-minute questions',
  'Structure': 'Entity · location · dimension',
  'Finance start': 'Periods · chart · opening',
  'Cutover': 'Totals · backup · sign-off',
  'Go-live gate': 'Support · keys · acceptance',
  'Warehouse': 'Cycle counts · stock ownership',
  'Stock Transfer': 'Transfers in transit',
  'PIM': 'Bulk edit · thumbnails',
  'Manufacturing': 'BOM · MRP · cost variance',
  'Finance': 'Currency · dunning',
  'GST & Compliance': 'Input credit deadline',
  'HR & Payroll': 'ESI ceiling',
  'Security': 'Passwords · sign-in · approvals',
  'Platform': 'Limits · retention · outside calls',
  'Reports': 'Dashboard refresh',
  'Integrations': 'Payment and channel links'
};
let configModules = [];           // the modules this person can open
let configRenderToken = -1;       // app.js viewRenderToken at the last Configuration render

async function renderConfigurationView(container) {
  if (currentViewTab === 'data-governance') return (await loadViewModule('/view-data-governance.js' + new URL(import.meta.url).search)).renderDataGovernanceView(container);
  if (currentViewTab === 'credentials') return (await loadViewModule('/view-integration-credentials.js' + new URL(import.meta.url).search)).renderIntegrationCredentialsView(container); // 49.8.5
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Configuration</h1>
    </div>
  `;
  container.appendChild(header);

  const res = await apiFetch('/api/v1/admin/settings');
  if (!res) return;
  if (!res.ok) {
    // BLD-036: the header above already rendered, so this stays an appended
    // partial-section message (same shape as renderSystemStatusView's own
    // fix for this) rather than a full renderErrorPanel takeover that would
    // wipe it - and unlike the previous showApiError-only modal, it leaves a
    // permanent way back instead of navigate-away-and-back being the only
    // recovery once the modal is dismissed.
    const msg = await getErrorMessage(res, 'Failed to load configuration.');
    const err = document.createElement('p');
    err.style.cssText = 'color:var(--danger-color); font-size:13.5px; margin-bottom:16px;';
    err.textContent = msg + ' ';
    const retryBtn = document.createElement('button');
    retryBtn.className = 'btn btn-outline btn-sm';
    retryBtn.textContent = 'Try Again';
    retryBtn.addEventListener('click', () => renderView('configuration'));
    err.appendChild(retryBtn);
    container.appendChild(err);
    return;
  }
  const fresh = await res.json();
  // Back / Forward between the overview and a module renders this screen
  // again; an unsaved change survives that, not a visit to another screen.
  const token = typeof viewRenderToken === 'number' ? viewRenderToken : -2;
  const sameScreen = token === configRenderToken + 1;
  configRenderToken = token;
  if (!sameScreen || !Array.isArray(fresh)) configDirty = {};
  else Object.keys(configDirty).forEach(key => {
    const s = fresh.find(x => x.key === key);
    if (!s || String(s.value) === configDirty[key]) delete configDirty[key];
  });
  configSettings = fresh;
  configSearch = '';

  if (!Array.isArray(configSettings) || configSettings.length === 0) {
    const empty = document.createElement('p');
    empty.className = 'page-subtitle';
    empty.textContent = 'No configurable settings are registered.';
    container.appendChild(empty);
    return;
  }

  const modules = [];
  configSettings.forEach(s => { if (!modules.includes(s.module)) modules.push(s.module); });
  // Stage 30.7: Integrations is a synthetic module beside the registry's.
  // Its values (Pine Labs terminals, Unicommerce middleware stores) are
  // multi-row credential records rather than single scalars, so they can't
  // live in the key/value settings registry - but they belong on this screen
  // with everything else. Rendered by renderConfigIntegrations().
  // 132.15: payment and channel credentials stay with an administrator.
  if (state.permissions.isAdmin) modules.push(CONFIG_INTEGRATIONS_MODULE);
  // Stage 89: where each item field is asked - its own page.
  modules.push(CONFIG_ITEM_FIELDS_MODULE);
  // Stage 82: the industry; Stage 128: the Setup Workbook - everything at once.
  modules.unshift(CONFIG_INDUSTRY_MODULE, CONFIG_SETUP_WORKBOOK_MODULE);
  if (state.permissions.isAdmin) modules.push(...Object.keys(CONFIG_GOLIVE_MODULES)); // 47.12 / 49.17.3: admin only
  configModules = modules;
  // The address names the module (configuration:<module>); an unknown or
  // unavailable one opens the overview, and the address says so.
  const tab = typeof currentViewTab === 'string' ? currentViewTab : '';
  configSelectedModule = modules.includes(tab) ? tab : '';
  if (tab && !configSelectedModule) {
    currentViewTab = '';
    try { history.replaceState(history.state, '', deepLinkForView('configuration')); } catch (e) { /* not addressable */ }
  }

  const screen = document.createElement('div');
  screen.id = 'config-screen';
  // Stage 122.1: no overflow on anything here - a scroll box that never
  // scrolls makes a table's frozen header (styles.css th) leave with the rows.
  screen.innerHTML = `
    <div class="config-toolbar">
      <button type="button" class="btn btn-outline btn-sm" id="config-back" hidden>&larr; All settings</button>
      <input type="search" id="config-search" class="form-input" placeholder="Find a setting" aria-label="Find a setting">
    </div>
    <div id="config-body"></div>
    <div class="config-savebar" id="config-savebar" hidden>
      <button class="btn btn-primary" id="config-save-btn" disabled>Save Changes</button>
      <span id="config-dirty-note" class="text-muted"></span>
    </div>
  `;
  container.appendChild(screen);

  renderConfigBody();
  document.getElementById('config-save-btn').addEventListener('click', saveConfiguration);
  document.getElementById('config-back').addEventListener('click', () => openConfigModule(''));
  // Stage 55.21: search across every module, and a guard against leaving
  // with unsaved changes.
  document.getElementById('config-search').addEventListener('input', e => { configSearch = e.target.value.trim().toLowerCase(); renderConfigBody(); });
  installConfigLeaveGuard();
}

function configGroups() {
  const filed = new Set(CONFIG_GROUPS.flatMap(g => g.modules));
  return CONFIG_GROUPS.map(g => ({ title: g.title, modules: g.modules.filter(m => configModules.includes(m)) }))
    .concat({ title: 'Other', modules: configModules.filter(m => !filed.has(m)) })
    .filter(g => g.modules.length);
}

// renderConfigBody draws whichever page is current: search results, one
// module (its group's other modules as pills above it), or the overview.
function renderConfigBody() {
  const body = document.getElementById('config-body');
  if (!body) return;
  const back = document.getElementById('config-back');
  if (back) back.hidden = !configSelectedModule && !configSearch;
  if (!configSearch && !configSelectedModule) {
    body.innerHTML = `<div id="config-setup-path"></div>${configOverviewHtml()}<div id="config-more"></div>`;
    renderSetupPathPanel(document.getElementById('config-setup-path'));
    renderConfigMore(document.getElementById('config-more'));
  } else {
    const group = configSearch ? null : configGroups().find(g => g.modules.includes(configSelectedModule));
    const pills = group && group.modules.length > 1
      ? `<div class="config-pills">${group.modules.map(m => {
          const on = m === configSelectedModule;
          return `<button type="button" class="config-pill${on ? ' active' : ''}" data-config-module="${cfgEsc(m)}"${on ? ' aria-current="page"' : ''}>${cfgEsc(m)}</button>`;
        }).join('')}</div>`
      : '';
    body.innerHTML = `${configSearch ? '' : `<h2 class="config-module-title">${cfgEsc(configSelectedModule)}</h2>${pills}`}
      <div class="table-panel config-fields-panel"><div id="config-fields"></div></div>`;
    renderConfigFields();
  }
  body.querySelectorAll('[data-config-module]').forEach(el => el.addEventListener('click', () => openConfigModule(el.dataset.configModule)));
  updateConfigDirtyState();
}

function configOverviewHtml() {
  const moduleOf = key => (configSettings.find(s => s.key === key) || {}).module;
  return configGroups().map(g => `
    <section class="config-group">
      <h2 class="config-group-title">${cfgEsc(g.title)}</h2>
      <div class="config-cards">${g.modules.map(m => {
        const unsaved = Object.keys(configDirty).filter(k => moduleOf(k) === m).length;
        const hint = CONFIG_HINTS[m];
        return `<button type="button" class="config-card" data-config-module="${cfgEsc(m)}">
          <span class="config-card-name">${cfgEsc(m)}</span>
          ${hint ? `<span class="config-card-hint">${cfgEsc(hint)}</span>` : ''}
          ${unsaved ? `<span class="config-card-unsaved">${unsaved} unsaved</span>` : ''}
        </button>`;
      }).join('')}</div>
    </section>`).join('');
}

// The other Settings screens this person can open, read from the sidebar's
// own Settings menu - so a screen added there shows here too, and one the
// role cannot open (perm-hidden / module-hidden) does not.
function renderConfigMore(host) {
  if (!host) return;
  const items = [...document.querySelectorAll('#module-admin + .menu-flyout .menu-item[id]')]
    .filter(a => a.id !== 'menu-configuration' && !a.closest('.perm-hidden, .module-hidden'));
  if (!items.length) { host.remove(); return; }
  host.className = 'config-group';
  host.innerHTML = `<h2 class="config-group-title">More settings</h2>
    <div class="config-links">${items.map(a => `<button type="button" class="btn btn-outline btn-sm" data-config-menu="${cfgEsc(a.id)}">${cfgEsc(a.textContent.trim())}</button>`).join('')}</div>`;
  // The sidebar item's own click: same screen, same leave-with-unsaved guard.
  host.querySelectorAll('[data-config-menu]').forEach(btn => btn.addEventListener('click', () => {
    const item = document.getElementById(btn.dataset.configMenu);
    if (item) item.click();
  }));
}

// openConfigModule('') is the overview. app.js saveNavState writes
// configuration:<module> to the address as a new history entry.
function openConfigModule(module) {
  configSelectedModule = module;
  configSearch = '';
  const search = document.getElementById('config-search');
  if (search) search.value = '';
  currentViewTab = module;
  saveNavState();
  renderConfigBody();
  const root = document.getElementById('view-root');
  if (root) root.scrollTop = 0;
}

function configInputId(key) { return 'config-input-' + key; }

// --- Industry (Stage 82) -------------------------------------------------
// The user (2026-10-18): "Give industry change in config. This will be shown
// to the admin of that org. access can be hidden to normal role user.
// Changing method can be better." The industry used to be a dropdown in every
// user's top bar; once set it was disabled, and changing it meant an Override
// button asking for a typed code. It lives here now - Configuration is for the
// org's admin only - as named industries with what each covers, what a change
// does, and the reason asked for in the panel itself. Same endpoints
// (GET /admin/industries, GET /admin/industry/lock, POST /admin/industry).
const CONFIG_INDUSTRY_MODULE = 'Industry';
// Stage 89: Configuration -> Item fields (view-item-form.js renderConfigItemFields).
const CONFIG_ITEM_FIELDS_MODULE = 'Item fields';
// Stage 128: the whole setup from one Excel file (view-setup-workbook.js).
const CONFIG_SETUP_WORKBOOK_MODULE = 'Setup Workbook';
// 47.12 / 49.17.3: the go-live pages, lazy (view-golive.js).
const CONFIG_GOLIVE_MODULES = { 'Go-live scope': 'scope', 'Structure': 'graph', 'Finance start': 'finance', 'Cutover': 'cutover', 'Go-live gate': 'golive' };

async function renderConfigIndustry(host) {
  host.innerHTML = '<p class="text-muted">Loading…</p>';
  const [listRes, lockRes] = await Promise.all([apiFetch('/api/v1/admin/industries'), apiFetch('/api/v1/admin/industry/lock')]);
  if (!listRes || !lockRes) return;
  if (!listRes.ok || !lockRes.ok) {
    host.innerHTML = '<p class="text-muted">The industry could not be loaded. </p>';
    const retry = document.createElement('button');
    retry.className = 'btn btn-outline btn-sm';
    retry.textContent = 'Try Again';
    retry.addEventListener('click', () => renderConfigIndustry(host));
    host.firstChild.appendChild(retry);
    return;
  }
  const list = await listRes.json();
  const lock = await lockRes.json();
  if (configSelectedModule !== CONFIG_INDUSTRY_MODULE) return; // moved on meanwhile
  const current = lock.locked ? String(lock.industry_code || '').toUpperCase() : '';
  const nameOf = code => (list.find(i => i.code === code) || {}).name || code;
  const setOn = lock.set_at ? formatDateTime(lock.set_at, true) : '';
  host.innerHTML = `
    <h3 class="s-b20fe6">Industry</h3>
    <p class="s-f6bdf1">${current
      ? `Current: <b>${cfgEsc(nameOf(current))}</b> <span class="text-muted">· set by ${cfgEsc(lock.set_by || '')}${setOn ? ` on ${cfgEsc(setOn)}` : ''}${lock.override_count ? ` · changed ${cfgEsc(String(lock.override_count))} time(s) since` : ''}</span>`
      : 'No industry chosen yet.'}</p>
    <div role="radiogroup" aria-label="Industry" class="s-c7b32e">
      ${list.map(i => `
        <label data-cfg-industry="${cfgEsc(i.code)}" data-css="display:flex; gap:10px; align-items:flex-start; padding:12px; border:1px solid ${i.code === current ? 'var(--primary-color)' : 'var(--border-color)'}; border-radius:8px; cursor:pointer; background:var(--panel-bg);">
          <input type="radio" name="cfg-industry" value="${cfgEsc(i.code)}"${i.code === current ? ' checked' : ''} class="s-c00d39">
          <span><b>${cfgEsc(i.name)}</b>${i.code === current ? ' <span class="badge badge-success">Current</span>' : ''}
            ${i.focus ? `<span class="text-muted s-55d9e7">${cfgEsc(i.focus)}</span>` : ''}</span>
        </label>`).join('')}
    </div>
    <div id="cfg-industry-change" class="hidden s-22059c">
      <p id="cfg-industry-effect" class="s-7d6706"></p>
      ${current ? `<label class="form-label" for="cfg-industry-reason">Reason for the change<span class="required">*</span></label>
      <textarea id="cfg-industry-reason" class="form-input s-41f41e" rows="2" placeholder="Kept in the audit log, e.g. client moved from clothing to jewellery"></textarea>` : ''}
      <button type="button" class="btn btn-primary" id="cfg-industry-apply"></button>
    </div>`;

  const box = host.querySelector('#cfg-industry-change');
  const chosen = () => (host.querySelector('input[name="cfg-industry"]:checked') || {}).value || '';
  const paint = () => {
    const code = chosen();
    host.querySelectorAll('[data-cfg-industry]').forEach(el => {
      el.style.borderColor = el.getAttribute('data-cfg-industry') === code ? 'var(--primary-color)' : 'var(--border-color)';
    });
    box.classList.toggle('hidden', !code || code === current);
    if (!code || code === current) return;
    const to = nameOf(code);
    host.querySelector('#cfg-industry-effect').innerHTML = `${current ? 'Changing to' : 'Choosing'} <b>${cfgEsc(to)}</b> adds its fields to Item and the setup lists, replaces the screen labels with its own, and adds its common HSN codes. ${current
      ? `Nothing is deleted: the ${cfgEsc(nameOf(current))} fields and every record stay as they are.`
      : 'Nothing that already exists is changed.'} Everyone sees the new fields after they refresh.`;
    host.querySelector('#cfg-industry-apply').textContent = `${current ? 'Change industry to' : 'Set industry to'} ${to}`;
  };
  host.querySelector('[role="radiogroup"]').addEventListener('change', paint);
  host.querySelector('#cfg-industry-apply').addEventListener('click', async e => {
    const btn = e.currentTarget; // null once the handler awaits
    const code = chosen();
    const reasonBox = host.querySelector('#cfg-industry-reason');
    const reason = reasonBox ? reasonBox.value.trim() : '';
    if (current && !reason) { await showCustomAlert('Enter the reason for changing the industry.', 'Industry'); reasonBox.focus(); return; }
    if (!await showCustomConfirm(`${current ? `Change the industry from ${nameOf(current)} to ${nameOf(code)}` : `Set the industry to ${nameOf(code)}`}?`, 'Industry')) return;
    btn.disabled = true;
    const res = await apiFetch('/api/v1/admin/industry', {
      method: 'POST',
      body: JSON.stringify(current ? { industry_code: code.toLowerCase(), override: true, override_reason: reason } : { industry_code: code.toLowerCase() })
    });
    btn.disabled = false;
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The industry could not be changed.'); return; }
    showToast(`Industry set to ${nameOf(code)}.`, { variant: 'success' });
    await fetchLabels();
    await fetchRegisteredDoctypes();
    renderConfigIndustry(host);
  });
  paint();
}

// --- Integrations (Stage 30.7) -------------------------------------------
// Endpoint/credential config for the two external systems this ERP talks to:
// Pine Labs (card terminals, keyed by terminal_id) and Unicommerce (the OMS
// middleware, keyed by store_code). Both already had save/list endpoints and a
// DB table but no screen at all, so a base URL could only be changed with a
// hand-rolled API call. Each save POSTs to the existing endpoint, which
// upserts - so re-saving the same terminal/store updates it in place, and the
// running workers pick the new URL up on their next call (they read the
// credential row per call, never cache it at startup).
const CONFIG_INTEGRATIONS_MODULE = 'Integrations';

const CONFIG_INTEGRATION_DEFS = [
  {
    id: 'pinelabs',
    title: 'Pine Labs payment terminals',
    blurb: 'Plutus terminal credentials used by POS card payments and the reconciliation worker. One entry per terminal.',
    listUrl: '/api/v1/pinelabs/credentials',
    saveUrl: '/api/v1/pinelabs/credentials',
    keyField: 'terminal_id',
    fields: [
      { name: 'terminal_id', label: 'Terminal ID' },
      { name: 'merchant_id', label: 'Merchant ID' },
      { name: 'api_key', label: 'API key', secret: true },
      { name: 'base_url', label: 'Base URL', wide: true }
    ]
  },
  {
    id: 'unicommerce',
    title: 'Unicommerce (OMS middleware)',
    blurb: 'Not connected yet: logins are saved, nothing is sent. One entry per store code.',
    listUrl: '/api/v1/unicommerce/credentials',
    saveUrl: '/api/v1/unicommerce/credentials',
    keyField: 'store_code',
    fields: [
      { name: 'store_code', label: 'Store code' },
      { name: 'api_key', label: 'API key', secret: true },
      { name: 'api_secret', label: 'API secret', secret: true },
      { name: 'base_url', label: 'Base URL', wide: true }
    ]
  },
  {
    // 185.3: payment links on sales invoices; the webhook URL goes into Razorpay.
    id: 'razorpay',
    title: 'Razorpay payment links',
    listUrl: '/api/v1/razorpay/credentials',
    saveUrl: '/api/v1/razorpay/credentials',
    keyField: 'code',
    fields: [
      { name: 'key_id', label: 'Key ID' },
      { name: 'key_secret', label: 'Key secret', secret: true },
      { name: 'webhook_secret', label: 'Webhook secret', secret: true }
    ],
    listOnly: [{ name: 'webhook_url', label: 'Webhook URL' }]
  }
];

async function renderConfigIntegrations(host) {
  host.innerHTML = '<p class="page-subtitle">Loading integrations…</p>';
  const results = await Promise.all(CONFIG_INTEGRATION_DEFS.map(async def => {
    try {
      const res = await apiFetch(def.listUrl);
      if (!res || !res.ok) return { def, rows: [], unavailable: true };
      const body = await res.json();
      return { def, rows: Array.isArray(body) ? body : (body && Array.isArray(body.data) ? body.data : []) };
    } catch (e) {
      return { def, rows: [], unavailable: true };
    }
  }));

  host.innerHTML = results.map(r => configIntegrationSectionHtml(r.def, r.rows, r.unavailable)).join('');
  results.forEach(r => wireConfigIntegrationSection(r.def));
  // Stage 95: the client's own image drive for Design / Combination ID images.
  const drive = document.createElement('div');
  host.prepend(drive);
  loadViewModule('/view-images.js').then(m => m.renderImageDriveSection(drive));
}

// 49.8.5: a credential's owner, last use and expiry on one short line.
const cfgWhen = (v) => v ? String(v).slice(0, 16).replace('T', ' ') : '—';
const cfgCredentialMeta = (row) => `${cfgEsc(row.saved_by || '—')} · ${cfgWhen(row.last_used_at)} · ${row.expired ? '<span class="badge badge-danger">Expired</span>' : cfgWhen(row.expires_at)}`;

function configIntegrationSectionHtml(def, rows, unavailable) {
  const existing = rows.length
    ? `<table class="data-table s-781285">
         <thead><tr>${def.fields.concat(def.listOnly || []).map(f => `<th>${cfgEsc(f.label)}</th>`).join('')}<th>Active</th><th>Owner · Last used · Expires</th><th></th></tr></thead>
         <tbody>${rows.map(row => `<tr>${def.fields.concat(def.listOnly || []).map(f => {
           const v = row[f.name] == null ? '' : String(row[f.name]);
           return `<td>${f.secret && v ? '••••••' : cfgEsc(v)}</td>`;
         }).join('')}<td>${row.active === false ? 'No' : 'Yes'}</td><td>${cfgCredentialMeta(row)}</td>
         <td><button type="button" class="action-btn" data-cfgint-disconnect="${cfgEsc(String(row[def.keyField] || ''))}">Disconnect</button></td></tr>`).join('')}</tbody>
       </table>`
    : `<p class="page-subtitle s-de149b">${unavailable
        ? 'This integration is not enabled for your account, or its credentials could not be read.'
        : 'No entries configured yet.'}</p>`;

  const inputs = def.fields.map(f => `
    <div class="form-group" data-css="margin:0 0 12px; ${f.wide ? 'grid-column:1/-1;' : ''}">
      <label class="form-label" for="cfgint-${def.id}-${f.name}">${cfgEsc(f.label)}</label>
      <input type="${f.secret ? 'password' : 'text'}" class="form-input"
             id="cfgint-${def.id}-${f.name}" autocomplete="off"
             ${f.name === 'base_url' ? 'placeholder="https://…"' : ''}>
    </div>`).join('');

  return `
    <section class="s-438c47" data-cfgint-section="${cfgEsc(def.id)}">
      <h3 class="s-aa7fd9">${cfgEsc(def.title)}</h3>
      ${existing}
      <div class="s-bd5cff">${inputs}
        <div class="form-group s-249d01"><label class="form-label" for="cfgint-${def.id}-expires_at">Expires (optional)</label>
          <input type="date" class="form-input" id="cfgint-${def.id}-expires_at"></div>
      </div>
      <button class="btn btn-secondary" id="cfgint-save-${def.id}">Save ${cfgEsc(def.title.split(' ')[0])} entry</button>
    </section>`;
}

function wireConfigIntegrationSection(def) {
  const btn = document.getElementById(`cfgint-save-${def.id}`);
  if (!btn) return;
  // 49.8.5: Disconnect removes the credential and cancels its queued jobs; mappings stay.
  document.querySelectorAll(`[data-cfgint-section="${CSS.escape(def.id)}"] [data-cfgint-disconnect]`).forEach(b => b.addEventListener('click', async () => {
    const code = b.dataset.cfgintDisconnect;
    if (!await showCustomConfirm(`Disconnect ${code}? Its credential is removed and its queued jobs are cancelled; mappings stay.`, 'Disconnect')) return;
    b.disabled = true;
    const res = await apiFetch('/api/v1/integrations/credentials/disconnect', { method: 'POST', body: JSON.stringify({ kind: def.id, code }) });
    b.disabled = false;
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Could not disconnect.'); return; }
    const out = await res.json().catch(() => ({}));
    showToast(out.warning ? `${code} disconnected. ${out.warning}` : `${code} disconnected.`, { variant: out.warning ? 'warning' : 'success' });
    renderConfigFields();
  }));
  btn.addEventListener('click', async () => {
    const payload = {};
    for (const f of def.fields) {
      const el = document.getElementById(`cfgint-${def.id}-${f.name}`);
      payload[f.name] = el ? el.value.trim() : '';
      if (!payload[f.name]) {
        showToast(`${f.label} is required.`, { variant: 'error' });
        if (el) el.focus();
        return;
      }
    }
    const expires = document.getElementById(`cfgint-${def.id}-expires_at`);
    if (expires && expires.value) payload.expires_at = expires.value;
    btn.disabled = true;
    const res = await apiFetch(def.saveUrl, { method: 'POST', body: JSON.stringify(payload) });
    btn.disabled = false;
    if (!res) return;
    if (!res.ok) { await showApiError(res, `Failed to save ${def.title}.`); return; }
    showToast(`${def.title} saved.`, { variant: 'success' });
    renderConfigFields();
  });
}

function renderConfigFields() {
  const host = document.getElementById('config-fields');
  if (!host) return;
  if (!configSearch && configSelectedModule === CONFIG_INTEGRATIONS_MODULE) {
    renderConfigIntegrations(host);
    updateConfigDirtyState();
    return;
  }
  if (!configSearch && configSelectedModule === CONFIG_INDUSTRY_MODULE) {
    renderConfigIndustry(host);
    updateConfigDirtyState();
    return;
  }
  if (!configSearch && configSelectedModule === CONFIG_ITEM_FIELDS_MODULE) {
    loadViewModule('/view-item-form.js').then(m => m.renderConfigItemFields(host));
    updateConfigDirtyState();
    return;
  }
  if (!configSearch && configSelectedModule === CONFIG_SETUP_WORKBOOK_MODULE) {
    loadViewModule('/view-setup-workbook.js').then(m => m.renderSetupWorkbook(host));
    updateConfigDirtyState();
    return;
  }
  if (!configSearch && CONFIG_GOLIVE_MODULES[configSelectedModule]) {
    const page = CONFIG_GOLIVE_MODULES[configSelectedModule];
    loadViewModule('/view-golive.js').then(m => page === 'scope' ? m.renderGoLiveScope(host) : page === 'graph' ? m.renderGoLiveGraph(host) : m.renderGoLivePack(host, page));
    updateConfigDirtyState();
    return;
  }
  const items = configSearch
    ? configSettings.filter(s => `${s.label} ${s.description || ''} ${s.key} ${s.module}`.toLowerCase().includes(configSearch))
    : configSettings.filter(s => s.module === configSelectedModule);
  host.innerHTML = items.length ? items.map(configFieldHtml).join('') : `<p class="text-muted">No setting matches "${cfgEsc(configSearch)}".</p>`;
  // Stage 134.10: App branding adds the logo and the operator's switch below its setting.
  if (!configSearch && configSelectedModule === 'App branding') loadViewModule('/view-branding.js').then(m => m.renderBrandingPanel(host)).catch(() => {});
  items.forEach(s => {
    const input = document.getElementById(configInputId(s.key));
    if (!input) return;
    const evt = (input.tagName === 'SELECT' || input.type === 'checkbox') ? 'change' : 'input';
    input.addEventListener(evt, () => {
      const val = input.type === 'checkbox' ? String(input.checked) : String(input.value);
      if (val === String(s.value)) delete configDirty[s.key];
      else configDirty[s.key] = val;
      updateConfigDirtyState();
    });
  });
  updateConfigDirtyState();
}

function configFieldHtml(s) {
  const id = configInputId(s.key);
  // An unsaved edit survives switching module or searching: the control
  // shows what Save will write, not the stored value.
  if (Object.prototype.hasOwnProperty.call(configDirty, s.key)) s = { ...s, value: configDirty[s.key] };
  const unit = s.unit ? `<span class="s-d08563">${cfgEsc(s.unit)}</span>` : '';
  let control = '';
  if (s.type === 'bool') {
    const checked = String(s.value) === 'true' ? 'checked' : '';
    control = `<label class="s-404e10">
        <input type="checkbox" id="${id}" ${checked} class="s-6b1bde">
        <span class="s-b14cdc">Enabled when checked</span>
      </label>`;
  } else if (s.type === 'select') {
    const opts = (s.options || []).map(o => `<option value="${cfgEsc(o.value)}" ${String(o.value) === String(s.value) ? 'selected' : ''}>${cfgEsc(o.label)}</option>`).join('');
    control = `<select id="${id}" class="form-select s-2f3f7d">${opts}</select>${unit}`;
  } else if (s.type === 'int' || s.type === 'float') {
    const min = (s.min !== null && s.min !== undefined) ? `min="${s.min}"` : '';
    const max = (s.max !== null && s.max !== undefined) ? `max="${s.max}"` : '';
    // float settings (tolerances, rupee thresholds) accept decimals; int stays whole-number.
    const step = s.type === 'float' ? 'step="any"' : 'step="1"';
    // Stage 127.1: an optional number may be left blank - its description says what blank means.
    const blank = s.optional ? 'placeholder="Blank: the rule described"' : '';
    control = `<input type="number" id="${id}" class="form-input s-e9d117" value="${cfgEsc(s.value)}" ${min} ${max} ${step} ${blank}>${unit}`;
  } else {
    control = `<input type="text" id="${id}" class="form-input s-a1233e" value="${cfgEsc(s.value)}">${unit}`;
  }
  return `
    <div class="form-group s-d28718">
      <label class="form-label s-eed0f8" for="${id}">${cfgEsc(s.label)}${configSearch ? ` <span class="badge">${cfgEsc(s.module)}</span>` : ''}</label>
      ${s.description ? `<p class="page-subtitle s-1fa41a">${cfgEsc(s.description)}</p>` : ''}
      <div>${control}</div>
      ${s.default !== undefined && String(s.default) !== String(s.value) ? `<p class="text-muted s-4a2dc7">Default: ${cfgEsc(s.default)}${s.unit ? ' ' + cfgEsc(s.unit) : ''}${s.changed_at ? ` · ${s.changed_by ? cfgEsc(s.changed_by) + ', ' : ''}${cfgEsc(s.changed_at)}` : ''}</p>` : ''}
    </div>
  `;
}

function updateConfigDirtyState() {
  const btn = document.getElementById('config-save-btn');
  const note = document.getElementById('config-dirty-note');
  const n = Object.keys(configDirty).length;
  if (btn) btn.disabled = n === 0;
  if (note) note.textContent = n === 0 ? 'No unsaved changes.' : `${n} unsaved change${n === 1 ? '' : 's'}.`;
  const bar = document.getElementById('config-savebar');
  if (bar) bar.hidden = n === 0 && !configSearch && !configSettings.some(s => s.module === configSelectedModule);
}

// Stage 55.21: leaving Configuration (sidebar, Home, reload) with unsaved
// changes asks first. A capture-phase click handler stops the navigation
// until the person confirms; installed once, inert when nothing is dirty or
// the screen is gone.
let configLeaveGuardInstalled = false;
function installConfigLeaveGuard() {
  if (configLeaveGuardInstalled) return;
  configLeaveGuardInstalled = true;
  const dirtyHere = () => Object.keys(configDirty).length > 0 && document.getElementById('config-save-btn');
  document.addEventListener('click', async event => {
    const link = event.target.closest('.menu-item, .submenu-item, a[href^="#/"]');
    // Opening a menu group or a sub-menu heading is not leaving (Stage 144).
    if (!link || link.matches('.menu-item-group, .submenu-parent') || !dirtyHere() || link.closest('#config-fields') || link.dataset.configLeaveOk) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    const n = Object.keys(configDirty).length;
    if (!await showCustomConfirm(`You have ${n} unsaved setting change${n === 1 ? '' : 's'}. Leave without saving?`, 'Unsaved changes')) return;
    configDirty = {};
    link.dataset.configLeaveOk = '1';
    link.click();
    delete link.dataset.configLeaveOk;
  }, true);
  window.addEventListener('beforeunload', event => {
    if (dirtyHere()) { event.preventDefault(); event.returnValue = ''; }
  });
}

async function saveConfiguration() {
  if (Object.keys(configDirty).length === 0) return;
  const btn = document.getElementById('config-save-btn');
  if (btn) btn.disabled = true;
  const res = await apiFetch('/api/v1/admin/settings', { method: 'PUT', body: JSON.stringify(configDirty) });
  if (!res) { if (btn) btn.disabled = false; return; }
  if (!res.ok) { await showApiError(res, 'Failed to save configuration.'); if (btn) btn.disabled = false; return; }
  showToast('Configuration saved.', { variant: 'success' });
  // Re-render fresh so persisted values show and dirty tracking resets -
  // on the module you were on (Stage 144).
  configDirty = {};
  setActiveMenu('menu-configuration');
  renderView(configSelectedModule ? `configuration:${configSelectedModule}` : 'configuration');
}

// System Status dashboard (Stage 26.1.2, PDF "SLO/status-page dashboard").
// Pure frontend: wires the existing Stage 25.8 deployment-status/
// backup-status endpoints (which already compute the DR-0213/DR-0214
// overdue warnings off the Stage 17.10 error catalog) into one HR/Admin
// screen. No new backend route or table.
// 288.2: the two histories are their own pages (system-status:deployments,
// system-status:backups); the status page keeps the cards and latest per environment.
async function renderSystemStatusView(container) {
  const tab = currentViewTab === 'deployments' || currentViewTab === 'backups' ? currentViewTab : '';
  const view = tab ? `system-status:${tab}` : 'system-status';
  const [deployRes, backupRes, alertRes] = await Promise.all([
    apiFetch('/api/v1/ops/deployment-status'),
    apiFetch('/api/v1/ops/backup-status'),
    apiFetch('/api/v1/ops/alerting-status')
  ]);
  const alerting = alertRes && alertRes.ok ? await alertRes.json() : null;

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">${tab === 'deployments' ? 'Deployment history' : tab === 'backups' ? 'Backup history' : 'System Status'}</h1>
    </div>
  `;
  container.appendChild(header);

  // BLD-036: used to leave just the bare title with no explanation or retry
  // if the connection itself failed (apiFetch already showed its own dialog,
  // but dismissing it landed on a permanently empty page).
  if (!deployRes || !backupRes) {
    renderErrorPanel(container, 'Could not reach the server to load system status.', () => renderView(view));
    return;
  }

  const deployFailed = !deployRes.ok;
  const backupFailed = !backupRes.ok;
  const deployData = deployFailed ? { latest_by_environment: {}, history: [] } : await deployRes.json();
  const backupData = backupFailed ? { warnings: [], history: [] } : await backupRes.json();

  if (deployFailed || backupFailed) {
    // BLD-036: the rest of the dashboard still renders (with empty history
    // for whichever half failed), so this stays a partial-section message
    // rather than a full renderErrorPanel takeover - but it used to have no
    // way back short of navigating away and back.
    const err = document.createElement('p');
    err.style.cssText = 'color:var(--danger-color); font-size:13.5px; margin-bottom:16px;';
    err.textContent = deployFailed && backupFailed
      ? 'Failed to load deployment and backup status.'
      : deployFailed ? 'Failed to load deployment status.' : 'Failed to load backup status.';
    const retryBtn = document.createElement('button');
    retryBtn.className = 'btn btn-outline btn-sm';
    retryBtn.style.marginLeft = '8px';
    retryBtn.textContent = 'Try Again';
    retryBtn.addEventListener('click', () => renderView(view));
    err.appendChild(retryBtn);
    container.appendChild(err);
  }

  const warnings = backupData.warnings || [];
  if (warnings.length > 0) {
    const banner = document.createElement('div');
    banner.style.cssText = 'display:flex; flex-direction:column; gap:8px; margin-bottom:20px;';
    banner.innerHTML = warnings.map(w => `
      <div class="badge ${w.code === 'DR-0214' ? 'badge-danger' : 'badge-warning'} s-b8d9fd">
        <span class="s-c8e27a">${escapeHTMLText(w.code)}</span> ${escapeHTMLText(w.message)}
      </div>
    `).join('');
    if (tab !== 'deployments') container.appendChild(banner);
  }

  const envCount = Object.keys(deployData.latest_by_environment || {}).length;
  const backupOverdue = warnings.some(w => w.code === 'DR-0214');
  const drillOverdue = warnings.some(w => w.code === 'DR-0213');
  const statsRow = document.createElement('div');
  statsRow.className = 'dashboard-stats-row';
  statsRow.innerHTML = `
    <div class="stat-card">
      <span class="stat-label">Environments Tracked</span>
      <span class="stat-val">${envCount}</span>
    </div>
    <div class="stat-card">
      <span class="stat-label">Last Backup</span>
      <div class="s-96ad60"><span class="badge ${backupOverdue ? 'badge-danger' : backupData.last_backup_at ? 'badge-success' : 'badge-warning'}">${backupData.last_backup_at ? escapeHTMLText(backupData.last_backup_at) : 'Never recorded'}</span></div>
    </div>
    <div class="stat-card">
      <span class="stat-label">Last Restore Drill</span>
      <div class="s-96ad60"><span class="badge ${drillOverdue || !backupData.last_restore_drill_at ? 'badge-warning' : 'badge-success'}">${backupData.last_restore_drill_at ? escapeHTMLText(backupData.last_restore_drill_at) : 'Never recorded'}</span></div>
    </div>
    ${alerting ? `<div class="stat-card">
      <span class="stat-label">Incident alerts</span>
      <div class="s-96ad60"><span class="badge ${alerting.delivery_would_be_sent && alerting.responder_configured ? 'badge-success' : 'badge-warning'}">${alerting.delivery_would_be_sent ? (alerting.responder_configured ? `Delivered to ${escapeHTMLText(alerting.responder)}` : 'Delivered - no responder named') : alerting.webhook_configured ? 'Configured, not sent (external side effects off here)' : 'Never configured'}</span></div>
      ${(alerting.unconfigured_variables || []).length ? `<div class="text-muted s-30e0ac">Set ${escapeHTMLText(alerting.unconfigured_variables.join(', '))} on the server - runbook: docs/operations/incident-runbook.md</div>` : ''}
    </div>` : ''}
  `;
  if (!tab) container.appendChild(statsRow);

  const envRows = Object.values(deployData.latest_by_environment || {});
  const envPanel = document.createElement('div');
  envPanel.className = 'table-panel';
  envPanel.style.marginTop = '20px';
  envPanel.innerHTML = `
    <h3 class="s-280765">Latest Deployment by Environment</h3>
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Environment</th><th>Build Status</th><th>Git Commit</th><th>App Version</th><th>Promoted By</th><th>Promoted At</th></tr></thead>
        <tbody>
          ${envRows.length === 0 ? '<tr><td colspan="6" class="s-306094">No deployments recorded yet. Rows appear here after a promote or deploy run records its result.</td></tr>' : envRows.map(d => `
            <tr>
              <td class="s-b44fff">${escapeHTMLText(d.environment)}</td>
              <td>
                <span class="badge ${d.build_status === 'passed' ? 'badge-success' : d.build_status === 'failed' ? 'badge-danger' : 'badge-secondary'}">${escapeHTMLText(d.build_status)}</span>
                ${d.code ? `<div class="s-292a21">${escapeHTMLText(d.code)}: ${escapeHTMLText(d.message)}</div>` : ''}
              </td>
              <td class="s-3aae58">${escapeHTMLText((d.git_commit || '').slice(0, 10))}</td>
              <td>${escapeHTMLText(d.app_version || '')}</td>
              <td>${escapeHTMLText(d.promoted_by || '')}</td>
              <td class="s-73e1c9">${escapeHTMLText(d.promoted_at || '')}</td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
  if (!tab) container.appendChild(envPanel);

  const historyPanel = document.createElement('div');
  historyPanel.className = 'table-panel';
  historyPanel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Environment</th><th>Build Status</th><th>Git Commit</th><th>Promoted By</th><th>Promoted At</th><th>Notes</th></tr></thead>
        <tbody>
          ${(deployData.history || []).length === 0 ? '<tr><td colspan="6" class="s-306094">No deployment history yet. Rows appear here after a promote or deploy run records its result.</td></tr>' : deployData.history.map(d => `
            <tr>
              <td class="s-6fedee">${escapeHTMLText(d.environment)}</td>
              <td><span class="badge ${d.build_status === 'passed' ? 'badge-success' : d.build_status === 'failed' ? 'badge-danger' : 'badge-secondary'}">${escapeHTMLText(d.build_status)}</span></td>
              <td class="s-3aae58">${escapeHTMLText((d.git_commit || '').slice(0, 10))}</td>
              <td>${escapeHTMLText(d.promoted_by || '')}</td>
              <td class="s-73e1c9">${escapeHTMLText(d.promoted_at || '')}</td>
              <td class="s-8cadba">${escapeHTMLText(d.notes || '')}</td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
  if (tab === 'deployments') container.appendChild(historyPanel);

  const backupPanel = document.createElement('div');
  backupPanel.className = 'table-panel';
  backupPanel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Type</th><th>Environment</th><th>Status</th><th>Detail</th><th>Started</th><th>Finished</th></tr></thead>
        <tbody>
          ${(backupData.history || []).length === 0 ? '<tr><td colspan="6" class="s-306094">No backup/restore runs recorded yet. Backups are driven by the deployment scripts &mdash; see the Admin Guide.</td></tr>' : backupData.history.map(o => `
            <tr>
              <td class="s-6fedee">${(o.run_type || '').replace('_', ' ')}</td>
              <td class="s-6fedee">${escapeHTMLText(o.environment || '')}</td>
              <td>
                <span class="badge ${o.status === 'success' ? 'badge-success' : o.status === 'failed' ? 'badge-danger' : 'badge-secondary'}">${escapeHTMLText(o.status || '')}</span>
                ${o.code ? `<div class="s-292a21">${escapeHTMLText(o.code)}: ${escapeHTMLText(o.message || '')}</div>` : ''}
              </td>
              <td class="s-8cadba">${escapeHTMLText(o.detail || '')}</td>
              <td class="s-73e1c9">${o.started_at || ''}</td>
              <td class="s-73e1c9">${o.finished_at || ''}</td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
  if (tab === 'backups') container.appendChild(backupPanel);
}

// Tenant Entitlements admin screen (Stage 26.1.4). HR/Admin-only. Lets an
// admin pick a tenant, apply a whole product plan in one action (reuses
// Stage 27's engines.ProductPackages/ApplyPackageSelection via the new
// GET /api/v1/admin/packages + POST /api/v1/admin/tenant/package endpoints),
// or fine-tune individual module toggles (the pre-existing Stage 14
// GET/POST .../tenant/module-entitlement(s) endpoints) - no new engine
// mechanism, just a screen over what already existed server-side.
async function renderTenantEntitlementsView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Tenant Entitlements</h1>
    </div>
  `;
  container.appendChild(header);

  const [tenantsRes, packagesRes] = await Promise.all([
    apiFetch('/api/v1/admin/tenants'),
    apiFetch('/api/v1/admin/packages')
  ]);
  if (!tenantsRes || !packagesRes) return;
  if (!tenantsRes.ok || !packagesRes.ok) {
    renderErrorPanel(container, 'Failed to load tenants/plans.', () => renderView('tenant-entitlements'));
    return;
  }
  const tenants = await tenantsRes.json();
  const packages = await packagesRes.json();

  // 27.8 fast-follow: a picker over engines.ProductPackages for
  // handleProvisionTenant's `packages` field - the endpoint itself
  // (POST /api/v1/admin/tenant/provision) has existed since Stage 27 but
  // had no browser UI at all, only ever reachable via curl/scripts.
  // Collapsed by default since provisioning a brand-new tenant is a rare
  // action compared to adjusting an existing one below.
  const provisionPanel = document.createElement('div');
  provisionPanel.className = 'table-panel';
  provisionPanel.style.padding = '16px';
  provisionPanel.style.marginBottom = '20px';
  provisionPanel.innerHTML = `
    <div id="provision-tenant-toggle" class="s-705e30">
      <h3 class="s-dc34d8">+ Provision New Tenant</h3>
      <span id="provision-tenant-chevron" class="s-5872de">&#9656;</span>
    </div>
    <div id="provision-tenant-form" class="hidden s-989ca5">
      <div class="s-c79bb0">
        <div class="form-group s-ef0b7a">
          <label class="form-label" for="provision-tenant-id">Tenant ID</label>
          <input type="text" id="provision-tenant-id" class="form-input s-0fac91" placeholder="e.g. acme_co">
        </div>
        <div class="form-group s-ef0b7a">
          <label class="form-label" for="provision-schema-name">Schema Name</label>
          <input type="text" id="provision-schema-name" class="form-input s-0fac91" placeholder="e.g. tenant_acme">
        </div>
        <div class="form-group s-ef0b7a">
          <label class="form-label" for="provision-trial-days">Free trial (days)</label>
          <input type="number" id="provision-trial-days" class="form-input s-830eb9" min="0" max="365" value="30">
          <div class="text-muted s-30e0ac">0 = paying client; paused when the trial ends.</div>
        </div>
      </div>
      <div>
        <label class="stat-label s-3bcc24">Packages (leave all unchecked to provision the full suite)</label>
        <div class="s-627a69">
          ${packages.filter(p => p.package_key !== 'erp_full').map(p => `
            <label class="s-be3876">
              <input type="checkbox" class="provision-package-checkbox" value="${p.package_key}"> ${p.display_name}
            </label>
          `).join('')}
        </div>
      </div>
      <div id="provision-tenant-error" class="login-error hidden s-ef0b7a"></div>
      <div>
        <button class="btn btn-primary" id="provision-tenant-btn">Provision Tenant</button>
      </div>
    </div>
  `;
  container.appendChild(provisionPanel);

  document.getElementById('provision-tenant-toggle').addEventListener('click', () => {
    document.getElementById('provision-tenant-form').classList.toggle('hidden');
    const chevron = document.getElementById('provision-tenant-chevron');
    chevron.innerHTML = document.getElementById('provision-tenant-form').classList.contains('hidden') ? '&#9656;' : '&#9662;';
  });

  document.getElementById('provision-tenant-btn').addEventListener('click', async () => {
    const errorEl = document.getElementById('provision-tenant-error');
    errorEl.classList.add('hidden');
    const tenantId = document.getElementById('provision-tenant-id').value.trim();
    const schemaName = document.getElementById('provision-schema-name').value.trim();
    if (!tenantId || !schemaName) {
      errorEl.textContent = 'Tenant ID and schema name are both required.';
      errorEl.classList.remove('hidden');
      return;
    }
    const selectedPackages = Array.from(document.querySelectorAll('.provision-package-checkbox:checked')).map(cb => cb.value);
    // Stage 65.6: optional free trial; empty means none.
    const trialDays = Number.parseInt(document.getElementById('provision-trial-days').value || '0', 10);
    if (!(trialDays >= 0 && trialDays <= 365)) {
      errorEl.textContent = 'Free trial is 0 (none) to 365 days.';
      errorEl.classList.remove('hidden');
      return;
    }
    const res = await apiFetch('/api/v1/admin/tenant/provision', {
      method: 'POST',
      body: JSON.stringify({ tenant_id: tenantId, schema_name: schemaName, packages: selectedPackages, trial_days: trialDays })
    });
    if (!res) return;
    if (!res.ok) {
      errorEl.textContent = await getErrorMessage(res, 'Failed to provision tenant.');
      errorEl.classList.remove('hidden');
      return;
    }
    const data = await res.json();
    await showOneTimeSecretDialog(
      'Tenant Provisioned',
      `Tenant "${data.tenant_id}" is ready${data.trial_ends_at ? `, on a free trial until ${formatDateTime(data.trial_ends_at, true)}` : ''}. Admin login is username "${data.admin_username}", password shown once below - store it now, it cannot be retrieved again:`,
      data.admin_password
    );
    renderView('tenant-entitlements');
  });

  const pickerPanel = document.createElement('div');
  pickerPanel.className = 'table-panel';
  pickerPanel.style.padding = '16px';
  pickerPanel.innerHTML = `
    <label class="stat-label s-3bcc24" for="tenant-entitlements-select">Tenant</label>
    <select id="tenant-entitlements-select" class="form-select s-43f22a">
      <option value="">Select a tenant...</option>
      ${tenants.map(t => `<option value="${t.tenant_id}">${t.name} (${t.tenant_id})</option>`).join('')}
    </select>
  `;
  container.appendChild(pickerPanel);

  const bodyContainer = document.createElement('div');
  bodyContainer.id = 'tenant-entitlements-body';
  container.appendChild(bodyContainer);

  function renderBody(tenantId, modules) {
    bodyContainer.innerHTML = `
      <div class="table-panel s-a26bda">
        <h3 class="s-edd1fb">Apply a Plan</h3>
        <div class="s-09c84b">
          ${packages.map(p => `<button class="btn btn-outline btn-sm" title="${(p.modules || []).join(', ')}" ${actionAttrs('applyTenantPackage', [tenantId, p.package_key])}>${p.display_name}</button>`).join('')}
        </div>
      </div>
      <div class="table-panel s-a26bda">
        <h3 class="s-280765">Module Entitlements</h3>
        <div class="table-wrapper">
          <table>
            <thead><tr><th>Module</th><th class="s-db4cf1">Status</th></tr></thead>
            <tbody>
              ${modules.length === 0 ? '<tr><td colspan="2" class="s-306094">No modules yet.</td></tr>' : modules.map(m => `
                <tr>
                  <td>${m.display_name}${m.is_core ? '<span class="badge badge-secondary s-5dd2a6">Always On</span>' : ''}</td>
                  <td>
                    ${m.is_core
                      ? `<span class="badge badge-success">Enabled</span>`
                      : `<label class="switch"><input type="checkbox" ${m.enabled ? 'checked' : ''} ${actionAttrs('toggleTenantModule', [tenantId, m.module_key, ACTION_ARG_CHECKED], { on: 'change' })}><span class="slider"></span></label>`
                    }
                  </td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </div>
    `;
  }

  async function loadTenant(tenantId, liveBody = null) {
    const targetBody = liveBody?.isConnected ? liveBody : bodyContainer;
    targetBody.innerHTML = '';
    if (!tenantId) return;
    const res = await apiFetch(`/api/v1/admin/tenant/module-entitlements?tenant_id=${encodeURIComponent(tenantId)}`);
    if (!res) return;
    if (!res.ok) {
      renderErrorPanel(targetBody, 'Failed to load this tenant\'s module entitlements.', retryBody => loadTenant(tenantId, retryBody));
      return;
    }
    renderBody(tenantId, await res.json());
  }

  document.getElementById('tenant-entitlements-select').addEventListener('change', (e) => loadTenant(e.target.value));

  window.applyTenantPackage = async function(tenantId, packageKey) {
    const pkg = packages.find(p => p.package_key === packageKey);
    // 50.12 / BLD-024: show what the change does before it is confirmed.
    let preview = '';
    const imp = await apiFetch('/api/v1/admin/tenant/package/impact', {
      method: 'POST',
      body: JSON.stringify({ tenant_id: tenantId, packages: [packageKey] })
    });
    if (imp && imp.ok) {
      const d = await imp.json();
      const names = (list) => (list && list.length ? list.join(', ') : 'none');
      preview = `\nGained: ${names(d.enable)}\nLost: ${names(d.disable)}`;
      if (d.supported === false) preview += `\nNot a sold bundle: ${d.reason || 'unsupported'}`;
      if (d.open_work && d.open_work.length) {
        preview += '\nOpen work frozen: ' + d.open_work.map(w => `${w.count} ${w.doctype}`).join(', ');
      }
      preview += '\nRecords are kept and come back when a module is switched on again.\n';
    }
    if (!await showCustomConfirm(`Apply the "${pkg ? pkg.display_name : packageKey}" plan to this tenant?${preview} Every other optional module will be disabled to match.`)) return;
    const res = await apiFetch('/api/v1/admin/tenant/package', {
      method: 'POST',
      body: JSON.stringify({ tenant_id: tenantId, packages: [packageKey] })
    });
    if (!res) return;
    if (res.ok) {
      const data = await res.json();
      renderBody(tenantId, data.modules);
    } else {
      await showApiError(res, 'Failed to apply plan.');
    }
  };

  window.toggleTenantModule = async function(tenantId, moduleKey, enabled) {
    const res = await apiFetch('/api/v1/admin/tenant/module-entitlement', {
      method: 'POST',
      body: JSON.stringify({ tenant_id: tenantId, module_key: moduleKey, enabled })
    });
    if (!res) return;
    if (!res.ok) {
      await showApiError(res, 'Failed to update module entitlement.');
      await loadTenant(tenantId); // revert the checkbox to actual server state
    }
  };
}

// Tenant Usage/health dashboard (Stage 26.1.5). HR/Admin-only. Reads the
// single GET /api/v1/admin/tenant-usage endpoint, which reuses Stage 24.30's
// live per-tenant concurrency limiter and Stage 25.8's tenant_limits table -
// no new metering mechanism, just a screen over what already existed.
async function renderTenantUsageView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Tenant Usage</h1>
    </div>
  `;
  container.appendChild(header);

  const res = await apiFetch('/api/v1/admin/tenant-usage');
  if (!res) return;
  if (!res.ok) {
    renderErrorPanel(container, 'Failed to load tenant usage.', () => renderView('tenant-usage'));
    return;
  }
  const rows = await res.json();

  const totalInFlight = rows.reduce((sum, t) => sum + t.in_flight_requests, 0);
  const atCapCount = rows.filter(t => t.concurrency_cap > 0 && t.in_flight_requests >= t.concurrency_cap).length;
  const statsRow = document.createElement('div');
  statsRow.className = 'dashboard-stats-row';
  statsRow.innerHTML = `
    <div class="stat-card">
      <span class="stat-label">Tenants</span>
      <span class="stat-val">${rows.length}</span>
    </div>
    <div class="stat-card">
      <span class="stat-label">In-Flight Requests (all tenants)</span>
      <span class="stat-val">${totalInFlight}</span>
    </div>
    <div class="stat-card">
      <span class="stat-label">Tenants At Concurrency Cap</span>
      <div class="s-96ad60"><span class="badge ${atCapCount > 0 ? 'badge-danger' : 'badge-success'}">${atCapCount}</span></div>
    </div>
  `;
  container.appendChild(statsRow);

  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.style.marginTop = '20px';
  panel.innerHTML = `
    <div class="table-wrapper">
      <table>
        <thead><tr><th>Tenant</th><th>Active Users</th><th>In-Flight Requests</th><th>Configured Limits</th></tr></thead>
        <tbody>
          ${rows.length === 0 ? '<tr><td colspan="4" class="s-306094">No tenants found. Tenants are created by the control-plane provisioning flow &mdash; see the Admin Guide.</td></tr>' : rows.map(t => {
            const pctOfCap = t.concurrency_cap > 0 ? t.in_flight_requests / t.concurrency_cap : 0;
            const concurrencyBadge = pctOfCap >= 1 ? 'badge-danger' : pctOfCap >= 0.5 ? 'badge-warning' : 'badge-success';
            const maxUsers = t.configured_limits && t.configured_limits.max_users;
            const usersBadge = maxUsers != null && t.active_users >= maxUsers ? 'badge-danger' : 'badge-secondary';
            const otherLimits = Object.entries(t.configured_limits || {}).filter(([k]) => k !== 'max_users');
            return `
              <tr>
                <td class="s-eed0f8">${t.name} <span class="s-9b0454">(${t.tenant_id})</span></td>
                <td><span class="badge ${usersBadge}">${t.active_users}${maxUsers != null ? ' / ' + maxUsers : ''}</span></td>
                <td><span class="badge ${concurrencyBadge}">${t.in_flight_requests} / ${t.concurrency_cap}</span></td>
                <td>${otherLimits.length === 0 ? '<span class="s-adb23a">-</span>' : otherLimits.map(([k, v]) => `<span class="badge badge-secondary s-c6b76b">${k}: ${v}</span>`).join('')}</td>
              </tr>
            `;
          }).join('')}
        </tbody>
      </table>
    </div>
  `;
  container.appendChild(panel);
}



// Data Console (Stage 60.6): a platform operator browses and fixes any
// client's data. Every record type (Purchase Order, GRN, Vendor, Item...) is
// offered as its own table with one column per field; the raw database tables
// are listed after them. Who may use it, what is masked and what is refused
// are decided on the server (engines/platform_console.go); this screen shows
// what the server returns and sends back only what the operator changed.
const consoleState = { tenant: '', table: '', q: '', offset: 0, limit: 50, page: null };

async function renderPlatformConsoleView(container) {
  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Data Console</h1>
    </div>`;
  container.appendChild(header);

  const meRes = await apiFetch('/api/v1/platform/me');
  const me = meRes && meRes.ok ? await meRes.json() : { operator: false };
  if (!me.operator) {
    const panel = document.createElement('div');
    panel.className = 'table-panel';
    panel.style.cssText = 'padding: 16px; min-height: 0;';
    panel.innerHTML = `<p>Only a platform operator can use the Data Console. An operator is a Super Admin whose client and username are listed in the server setting <code>ERP_PLATFORM_OPERATORS</code> (for example <code>default:admin</code>). Ask whoever runs the server to add you, then sign in again.</p>`;
    container.appendChild(panel);
    return;
  }

  const tenantsRes = await apiFetch('/api/v1/platform/tenants');
  if (!tenantsRes || !tenantsRes.ok) {
    const msg = tenantsRes ? await getErrorMessage(tenantsRes, 'Could not load clients.') : 'Could not load clients.';
    renderErrorPanel(container, msg, () => renderView('platform-console'));
    return;
  }
  const tenants = await tenantsRes.json();
  if (!consoleState.tenant && tenants.length) consoleState.tenant = tenants[0].tenant_id;

  const controls = document.createElement('div');
  controls.className = 'table-panel';
  controls.style.cssText = 'padding: 16px; min-height: 0;';
  controls.innerHTML = `
    <div class="s-270dd3">
      <div class="form-group"><label class="form-label" for="pc-tenant">Client</label>
        <select id="pc-tenant" class="form-select">${tenants.map(t => `<option value="${escapeHTMLText(t.tenant_id)}" ${t.tenant_id === consoleState.tenant ? 'selected' : ''}>${escapeHTMLText(t.name || t.tenant_id)}</option>`).join('')}</select></div>
      <div class="form-group s-87c5d4"><label class="form-label" for="pc-table">Table</label>
        <select id="pc-table" class="form-select"></select></div>
      <div class="form-group"><label class="form-label" for="pc-q">Find</label>
        <input id="pc-q" class="form-input" placeholder="number, code or name" value="${escapeHTMLText(consoleState.q)}"></div>
      <div class="form-group"><button class="btn btn-primary" id="pc-load">Show rows</button></div>
    </div>`;
  container.appendChild(controls);

  const results = document.createElement('div');
  results.id = 'pc-results';
  container.appendChild(results);

  const tenantSel = controls.querySelector('#pc-tenant');
  const tableSel = controls.querySelector('#pc-table');
  const load = () => {
    consoleState.table = tableSel.value;
    consoleState.q = controls.querySelector('#pc-q').value.trim();
    consoleState.offset = 0;
    loadConsoleRows(results);
  };
  tenantSel.addEventListener('change', async () => {
    consoleState.tenant = tenantSel.value;
    consoleState.table = '';
    await loadConsoleTables(tableSel);
    results.innerHTML = '';
  });
  tableSel.addEventListener('change', load);
  controls.querySelector('#pc-load').addEventListener('click', load);
  controls.querySelector('#pc-q').addEventListener('keydown', e => { if (e.key === 'Enter') load(); });

  await loadConsoleTables(tableSel);
  if (consoleState.table) loadConsoleRows(results);
}

// Table choices: "rec:<RecordType>" for one record type as a table, and
// "tbl:<table>" for a raw database table.
async function loadConsoleTables(tableSel) {
  const base = `/api/v1/platform/tenants/${encodeURIComponent(consoleState.tenant)}`;
  const [recRes, tblRes] = await Promise.all([apiFetch(`${base}/records`), apiFetch(`${base}/tables`)]);
  const records = recRes && recRes.ok ? await recRes.json() : [];
  const tables = tblRes && tblRes.ok ? await tblRes.json() : [];
  const byModule = {};
  records.forEach(r => { (byModule[r.module || 'Other'] = byModule[r.module || 'Other'] || []).push(r); });
  const opt = (value, text) => `<option value="${escapeHTMLText(value)}" ${value === consoleState.table ? 'selected' : ''}>${escapeHTMLText(text)}</option>`;
  tableSel.innerHTML = '<option value="">Choose a table...</option>'
    + Object.keys(byModule).sort().map(m => `<optgroup label="${escapeHTMLText(m)} - one table per record type">${byModule[m].map(r => opt('rec:' + r.doctype, `${r.doctype} (${r.rows})`)).join('')}</optgroup>`).join('')
    + `<optgroup label="Database tables">${tables.map(t => opt('tbl:' + t.name, `${t.name} (~${t.rows})${t.read_only ? ' - view only' : ''}`)).join('')}</optgroup>`;
}

function consoleCellText(v) {
  if (v === null || v === undefined) return '';
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

function consoleIsRecord() {
  return consoleState.table.startsWith('rec:');
}

async function loadConsoleRows(results) {
  if (!consoleState.table) { results.innerHTML = ''; return; }
  const name = consoleState.table.slice(4);
  const params = new URLSearchParams({ limit: consoleState.limit, offset: consoleState.offset });
  if (consoleState.q) params.set('q', consoleState.q);
  const base = `/api/v1/platform/tenants/${encodeURIComponent(consoleState.tenant)}`;
  const url = consoleIsRecord() ? `${base}/records/${encodeURIComponent(name)}?${params}` : `${base}/tables/${encodeURIComponent(name)}?${params}`;
  const res = await apiFetch(url);
  if (!res) return;
  if (!res.ok) {
    renderErrorPanel(results, await getErrorMessage(res, 'Could not load rows.'), () => loadConsoleRows(results));
    return;
  }
  const page = await res.json();
  consoleState.page = page;
  const cols = page.columns || [];
  const canEdit = !page.read_only && cols.some(c => c.editable);
  const from = page.total ? consoleState.offset + 1 : 0;
  const to = consoleState.offset + (page.rows || []).length;
  results.innerHTML = `
    <div class="table-panel s-a3ee3e">
      <div class="s-566928">
        <div><b>${escapeHTMLText(page.table)}</b> - rows ${from}-${to} of ${page.total}${page.read_only ? ' - view only' : ''}</div>
        <div>
          <button class="btn btn-outline btn-sm" id="pc-prev" ${consoleState.offset === 0 ? 'disabled' : ''}>Previous</button>
          <button class="btn btn-outline btn-sm" id="pc-next" ${to >= page.total ? 'disabled' : ''}>Next</button>
        </div>
      </div>
      <div class="s-987eb2">
        <table>
          <thead><tr>${canEdit ? '<th></th>' : ''}${cols.map(c => `<th title="${escapeHTMLText(c.name + ' (' + c.type + ')')}">${escapeHTMLText(c.label || c.name)}${c.key ? ' (key)' : ''}</th>`).join('')}</tr></thead>
          <tbody>${(page.rows || []).map((r, i) => `<tr>${canEdit ? `<td><button class="btn btn-outline btn-sm" data-pc-edit="${i}">Edit</button></td>` : ''}${cols.map(c => {
            const text = consoleCellText(r[c.name]);
            return `<td class="s-a58ace" title="${escapeHTMLText(text.slice(0, 500))}">${escapeHTMLText(text.slice(0, 160))}</td>`;
          }).join('')}</tr>`).join('') || `<tr><td colspan="${cols.length + 1}">No rows.</td></tr>`}</tbody>
        </table>
      </div>
      <div id="pc-editor"></div>
    </div>`;
  results.querySelector('#pc-prev').addEventListener('click', () => { consoleState.offset = Math.max(0, consoleState.offset - consoleState.limit); loadConsoleRows(results); });
  results.querySelector('#pc-next').addEventListener('click', () => { consoleState.offset += consoleState.limit; loadConsoleRows(results); });
  results.querySelectorAll('[data-pc-edit]').forEach(btn => btn.addEventListener('click', () => openConsoleEditor(results, page.rows[Number(btn.dataset.pcEdit)])));
}

function consoleValueText(v) {
  return v !== null && typeof v === 'object' ? JSON.stringify(v, null, 2) : (v === null || v === undefined ? '' : String(v));
}

// consoleInput is the editor box for one column: a dropdown for a Select
// field, a record picker for a Link field, a large box for JSON, else text.
function consoleInput(c, text) {
  const attrs = `class="form-input" data-pc-col="${escapeHTMLText(c.name)}"`;
  if (c.type === 'Check') {
    return `<select class="form-select" data-pc-col="${escapeHTMLText(c.name)}"><option value=""></option>${['true', 'false'].map(o => `<option ${o === text ? 'selected' : ''}>${o}</option>`).join('')}</select>`;
  }
  if (c.type === 'Select' && c.options) {
    const opts = c.options.split(',').map(o => o.trim());
    if (text && !opts.includes(text)) opts.unshift(text);
    return `<select class="form-select" data-pc-col="${escapeHTMLText(c.name)}"><option value=""></option>${opts.map(o => `<option ${o === text ? 'selected' : ''}>${escapeHTMLText(o)}</option>`).join('')}</select>`;
  }
  if (c.type.startsWith('json') || c.type === 'JSONTable' || c.type === 'JSONMap' || text.length > 80) {
    return `<textarea class="form-textarea s-fc459a" rows="${Math.min(16, text.split('\n').length + 1)}" data-pc-col="${escapeHTMLText(c.name)}">${escapeHTMLText(text)}</textarea>`;
  }
  // Stage 127.1: a Number field or a numeric column takes a number.
  if (c.type === 'Number' || /^(integer|bigint|smallint|numeric|real|double precision|decimal)/.test(c.type)) {
    return `<input type="number" step="any" ${attrs} value="${escapeHTMLText(text)}">`;
  }
  return `<input ${attrs} value="${escapeHTMLText(text)}">`;
}

function openConsoleEditor(results, row) {
  const page = consoleState.page;
  const isRecord = consoleIsRecord();
  const editor = results.querySelector('#pc-editor');
  const key = {};
  page.columns.filter(c => c.key).forEach(c => { key[c.name] = consoleCellText(row[c.name]); });
  const fieldFor = c => {
    const text = consoleValueText(row[c.name]);
    const label = escapeHTMLText(c.label || c.name);
    if (!c.editable) {
      return `<div class="form-group"><span class="form-label">${label}</span><div class="text-muted s-1c67ca">${c.masked ? 'hidden' : escapeHTMLText(text.slice(0, 300))}${c.key ? ' (key)' : ''}</div></div>`;
    }
    return `<div class="form-group"><label class="form-label">${label} <span class="text-muted">(${escapeHTMLText(c.type)})</span></label>${consoleInput(c, text)}
      <label class="s-11fcdc"><input type="checkbox" data-pc-null="${escapeHTMLText(c.name)}" ${row[c.name] === null || row[c.name] === undefined ? 'checked' : ''}> empty</label></div>`;
  };
  editor.innerHTML = `
    <div class="s-09d86d">
      <h3 class="s-49f975">Edit ${escapeHTMLText(page.table)} ${escapeHTMLText(Object.values(key).join(' / '))}</h3>
      <p class="text-muted">Screen rules are not re-run.</p>
      <div class="s-1ed4bd">${page.columns.map(fieldFor).join('')}</div>
      <div class="s-5c223c">
        <button class="btn btn-primary" id="pc-save">Save changes</button>
        <button class="btn btn-secondary" id="pc-cancel">Cancel</button>
      </div>
    </div>`;
  // Typing into a field that was empty clears its "empty" tick.
  const clearEmpty = e => {
    const col = e.target.dataset && e.target.dataset.pcCol;
    const tick = col && editor.querySelector(`[data-pc-null="${CSS.escape(col)}"]`);
    if (tick) tick.checked = false;
  };
  editor.addEventListener('input', clearEmpty);
  editor.addEventListener('change', clearEmpty);
  // Link fields get the app's own record picker, which shows names but keeps
  // the record's id as the value.
  if (isRecord) {
    page.columns.filter(c => c.editable && c.type === 'Link' && c.options).forEach(c => {
      const input = editor.querySelector(`input[data-pc-col="${CSS.escape(c.name)}"]`);
      if (input && typeof attachLinkTypeahead === 'function') attachLinkTypeahead(input, c.options);
    });
  }
  editor.scrollIntoView({ behavior: 'smooth', block: 'start' });
  editor.querySelector('#pc-cancel').addEventListener('click', () => { editor.innerHTML = ''; });
  editor.querySelector('#pc-save').addEventListener('click', async () => {
    const set = {};
    page.columns.filter(c => c.editable).forEach(c => {
      const input = editor.querySelector(`[data-pc-col="${CSS.escape(c.name)}"]`);
      const isEmpty = editor.querySelector(`[data-pc-null="${CSS.escape(c.name)}"]`).checked;
      const v = row[c.name];
      const wasEmpty = v === null || v === undefined;
      const before = consoleValueText(v);
      if (isEmpty && !wasEmpty) set[c.name] = null;
      else if (!isEmpty && (input.value !== before || wasEmpty) && !(wasEmpty && input.value === '')) set[c.name] = input.value;
    });
    if (!Object.keys(set).length) { showToast('Nothing changed.'); return; }
    const where = isRecord ? `${page.table} ${key.id}` : `${page.table}`;
    const ok = await showCustomConfirm(`Change ${Object.keys(set).join(', ')} on ${where} in client "${consoleState.tenant}"? This writes live data directly and is recorded in that client's Activity Log.`, 'Save to live data');
    if (!ok) return;
    const base = `/api/v1/platform/tenants/${encodeURIComponent(consoleState.tenant)}`;
    const res = isRecord
      ? await apiFetch(`${base}/records/${encodeURIComponent(page.table)}/${encodeURIComponent(key.id)}`, { method: 'POST', body: JSON.stringify({ set }) })
      : await apiFetch(`${base}/tables/${encodeURIComponent(page.table)}/row`, { method: 'POST', body: JSON.stringify({ key, set }) });
    if (!res) return;
    if (res.ok) {
      showToast('Saved.');
      loadConsoleRows(results);
    } else {
      await showApiError(res, 'The change was not saved.');
    }
  });
}

export { mountSetupGuideCard, renderPrefixConfigsView, renderApprovalRulesView, renderDynamicLabelsView, renderExtensionHooksView, renderAPIAccessView, renderExtensionHookLogView, showOneTimeSecretDialog, renderLogHubView, renderConfigurationView, renderConfigBody, openConfigModule, configInputId, renderConfigIntegrations, configIntegrationSectionHtml, wireConfigIntegrationSection, renderConfigFields, configFieldHtml, updateConfigDirtyState, saveConfiguration, renderSystemStatusView, renderTenantEntitlementsView, renderTenantUsageView, renderPlatformConsoleView };
