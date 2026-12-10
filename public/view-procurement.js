// 297.1: imported with this module's own ?v= (a static import carries none, so a release would not reach it).
// 297.6: this module's helpers all start downloading now, side by side - awaited
// one after another they cost a round trip each on a slow line. An import below
// of the same address joins the download already under way.
const siblingsReady = ['./view-document-links.js', './txn-screen.js', './row-actions.js', './list-columns.js'].map(f => import(f + new URL(import.meta.url).search));
const { documentSearchLink } = await siblingsReady[0];

// Stage 62/63: transaction prints, the print-template studio and this
// screen's GRN/design styles live in trade-docs.js (+ trade-docs.css), loaded
// with this module's own version so a deploy refreshes them together - and
// kept out of the cold-core app.js/styles.css, which have a release budget.
const TRADE_DOCS_QUERY = new URL(import.meta.url).search;
const tradeDocsReady = import('./trade-docs.js' + TRADE_DOCS_QUERY);
// Stage 68: the transaction-screen bar's shared pieces, same version.
const { txnContext, txnMoney, txnRestorePane, txnPageTitle, txnNewButton, txnDone, txnPageOf, txnOnPage, txnPagedSection,
  txnStockFromTo, mountStockFromTo, readStockFromTo, sessionStore, txnPopGroups } = await import('./txn-screen.js' + TRADE_DOCS_QUERY);
// 276.5: a row's main action plus a "⋯" menu for the rest.
const { rowMenu } = await import('./row-actions.js' + TRADE_DOCS_QUERY);
// 276.2: each user chooses the list's columns.
const { columnsButtonHTML, wireColumns } = await import('./list-columns.js' + TRADE_DOCS_QUERY);
// Stage 94: goods receipt in steps - the page a receipt is worked on, loaded
// when first opened, same version.
const grnStepsModule = () => import('./grn-steps.js' + TRADE_DOCS_QUERY);

// BLD-041: native ES module, loaded on first authorized view visit.
// Shared app services resolve from the classic shell; these named exports
// are published by the loader for legacy cross-view calls.
// What the approver decides, where the record's number alone doesn't say.
function approvalRowNote(item) {
  if (item.doctype === 'VendorChange' || item.doctype === 'VendorOnboarding') return item.summary || '';
  if (item.doctype === 'CreditHoldRelease') return `${item.party || item.order_id} · owed ₹${formatMoney(item.exposure)} · limit ₹${formatMoney(item.credit_limit)}`;
  if (item.doctype === 'GLAccountChange') return [item.action, item.account_code, item.account_name].filter(Boolean).join(' ');
  return '';
}

async function renderApprovalsView(container) {
  const res = await apiFetch('/api/v1/approval/pending');
  // BLD-036: apiFetch already surfaces its own connection/timeout dialog on a
  // hard network failure - returning silently here used to leave the screen
  // blank underneath it, with no way back in except navigating away and
  // back. renderErrorPanel gives a real, in-place retry instead.
  if (!res) {
    renderErrorPanel(container, 'Could not reach the server to load pending approvals.', () => renderView('approvals'));
    return;
  }

  const header = document.createElement('div');
  header.className = 'page-header';
  header.innerHTML = `
    <div class="page-title-section">
      <h1 class="page-title">Approvals</h1>
    </div>
  `;
  container.appendChild(header);

  if (!res.ok) {
    // BLD-036: same as the !res branch above - was a dead-end panel with no
    // way to retry short of navigating away and back.
    renderErrorPanel(container, 'Failed to load pending approvals.', () => renderView('approvals'));
    return;
  }

  const items = await res.json();
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  // Stage 139.6e / 340.1: tick rows to decide them together, as one batch.
  // The server says which rows a batch may decide (_approval.batch_ok): a
  // password reset, a client's reset or purge, a manual journal, a period
  // reopen, a write-off, a payment run and the like are decided alone.
  const bulkable = item => !!(item._approval && item._approval.batch_ok);
  let html = `
    <div class="bulk-edit-bar hidden s-be1840" id="appr-bulk">
      <span id="appr-bulk-count"></span>
      <button class="btn btn-sm btn-primary" data-appr-bulk="Approved">Approve ticked</button>
      <button class="btn btn-sm btn-outline" data-appr-bulk="Rejected">Reject ticked</button>
    </div>
    <table>
      <thead>
        <tr>
          <th class="s-387298">${(items || []).some(bulkable) ? '<input type="checkbox" aria-label="Tick every row" data-appr-all>' : ''}</th>
          <th>Record Type</th>
          <th>Document</th>
          <th>Amount</th>
          <th>Location</th>
          <th>Actions</th>
        </tr>
      </thead>
      <tbody>
  `;
  if (!items || items.length === 0) {
    html += `<tr><td colspan="6" class="s-306094">Nothing awaiting approval.</td></tr>`;
  }
  (items || []).forEach(item => {
    const amount = item.total_amount ?? item.amount ?? '';
    const loc = item.location || item.location_code || '';
    const reference = item.code || item.name || item.id;
    const note = approvalRowNote(item);
    html += `
      <tr>
        <td>${bulkable(item) ? `<input type="checkbox" aria-label="Tick ${escapeHTMLText(reference)}" data-appr-pick data-doctype="${escapeHTMLText(item.doctype)}" data-id="${escapeHTMLText(item.id)}" data-version="${escapeHTMLText(item._approval.version)}" data-ref="${escapeHTMLText(reference)}">` : ''}</td>
        <td>${escapeHTMLText(getDoctypeLabel(item.doctype))}</td>
        <td><button type="button" class="link-btn approval-ref" data-appr-open data-doctype="${escapeHTMLText(item.doctype)}" data-id="${escapeHTMLText(item.id)}">${escapeHTMLText(reference)}</button>${reference !== item.id ? `<div class="text-muted s-11a508">Record ${escapeHTMLText(item.id)}</div>` : ''}${note ? `<div class="text-muted s-6cb285">${escapeHTMLText(note)}</div>` : ''}</td>
        <td>${amount !== '' ? formatNumber(amount) : ''}</td>
        <td>${escapeHTMLText(loc)}</td>
        <td>
          <button class="action-btn" ${actionAttrs('decideApproval', [ACTION_ARG_ELEMENT, item.doctype, item.id, 'Approved'])}>Approve</button>
          <button class="action-btn action-btn-danger" ${actionAttrs('decideApproval', [ACTION_ARG_ELEMENT, item.doctype, item.id, 'Rejected'])}>Reject</button>
        </td>
      </tr>
    `;
  });
  html += `</tbody></table>`;
  panel.innerHTML = html;
  container.appendChild(panel);
  const picks = () => [...panel.querySelectorAll('[data-appr-pick]:checked')];
  const syncBar = () => {
    const n = picks().length;
    panel.querySelector('#appr-bulk').classList.toggle('hidden', n === 0);
    panel.querySelector('#appr-bulk-count').textContent = `${n} ticked`;
  };
  panel.addEventListener('change', (e) => {
    if (e.target.matches('[data-appr-all]')) panel.querySelectorAll('[data-appr-pick]').forEach(b => { b.checked = e.target.checked; });
    if (e.target.matches('[data-appr-all], [data-appr-pick]')) syncBar();
  });
  // 340.15: a reference opens what the document will do (approval-drawer.js).
  panel.addEventListener('click', async (e) => {
    const open = e.target.closest('[data-appr-open]');
    if (!open) return;
    const item = (items || []).find(i => i.doctype === open.dataset.doctype && i.id === open.dataset.id);
    if (!item) return;
    const { openApprovalDrawer } = await import('./approval-drawer.js' + TRADE_DOCS_QUERY);
    openApprovalDrawer(item, () => renderView('approvals'));
  });
  panel.querySelectorAll('[data-appr-bulk]').forEach(btn => btn.addEventListener('click', () =>
    guardAgainstDoubleSubmit(btn, 'Working...', () => decideApprovalsTogether(btn.dataset.apprBulk, picks().map(b => b.dataset)))));
}

// 340.1: the ticked rows go as one batch (POST /approval/decide-batch) - each
// rechecked against the version this screen loaded and answered on its own.
// The decision code is shared with Home (view-home-approvals.js).
const homeApprovals = () => import('./view-home-approvals.js' + TRADE_DOCS_QUERY);
async function decideApprovalsTogether(decision, picked) {
  const { decideApprovalBatch } = await homeApprovals();
  if (await decideApprovalBatch(decision, picked)) renderView('approvals');
}

// BLD-036: guards Approve/Reject the same way the generic form and PO
// composer are guarded - a double-click used to be able to fire the same
// decision twice (harmless server-side on Approve, since DecideApproval's own
// row lock + status check makes a second one a no-op, but it still surfaced a
// confusing second error toast for no reason).
async function decideApproval(button, doctype, documentId, decision) {
  const busyLabel = decision === 'Approved' ? 'Approving...' : 'Rejecting...';
  await guardAgainstDoubleSubmit(button, busyLabel, () => decideApprovalInner(doctype, documentId, decision));
}

// 340.2: one decision, shared with Home (view-home-approvals.js decideOneApproval):
// a rejection needs its reason (APPROV-0159), a hook's one-time result shows
// once (49.2.4), and the toast says the real outcome (BLD-035).
async function decideApprovalInner(doctype, documentId, decision) {
  const { decideOneApproval } = await homeApprovals();
  if (await decideOneApproval(doctype, documentId, decision)) renderView('approvals');
}

// ---------------------------------------------------------------------------
// Purchase Orders screen (Stage 13.8's maker side, rebuilt in Stage 40.1).
//
// This screen used to ask for a vendor, a warehouse and one hand-typed
// "Total Amount", and posted items: '[]'. A PO therefore recorded what it
// cost but never what was being bought - so GRN receipt had nothing to match,
// the GST engine had nothing to classify, and there was nothing to send a
// vendor. It now edits real lines.
//
// Everything derived is derived server-side, by design: HSN, GST rate,
// per-line tax and the inter-state decision all come back from
// /api/v1/procurement/purchase-order/preview, which runs the same engine
// functions the save path runs. Nothing here recomputes tax in JavaScript,
// because a second implementation is exactly how a screen ends up showing a
// total the saved document disagrees with.
// ---------------------------------------------------------------------------

// The PO being composed or amended. Module-level rather than passed around so
// the line editor, the preview debounce and the save handler all read one
// object - the same shape the API takes, so saving is a POST of this plus the
// serialised lines and no field-by-field assembly.
// 446.1: it is kept in this browser until it is saved, cancelled or Reset
// (keepWorkOf, app.js), so a reload draws it again; poDraftWho is whose it is.
const poKept = () => { const k = globalThis.keptWork?.('po'); return k && typeof k === 'object' ? { ...newPODraft(), ...k } : null; };
const poHasWork = d => !!d && (!!d.id || d.lines?.length > 0 || !!d.vendor || !!d.contract || !!d.entry?.sku || !!d.entry?.text);
let poDraft = poKept();
let poDraftWho = globalThis.keepWho?.() || '';
// 297.1: a new build waits while a PO is half typed (it outlives a screen change).
globalThis.holdUpdateWhile?.('po', () => poHasWork(poDraft));
let poPreview = null;
let poPreviewTimer = null;

// sku is the picked item's code; text is what the box shows (its name, or a
// SKU typed / scanned without picking).
function newPOEntry() {
  return { sku: '', text: '', qty: '1', rate: '', mrp: '' };
}

// Stage 130.16 (74.3.2, DEC-19): the PO's commercial terms, grouped under
// the header - required when it goes for approval if the client asks for it
// (procurement.po_terms_required), never on a draft.
const PO_TERM_KEYS = ['payment_term', 'payment_terms', 'delivery_terms', 'freight_by', 'vendor_contact', 'quote_valid_until'];
const PO_DELIVERY_TERMS = ['Door delivery', 'Ex-works (EXW)', 'Free carrier (FCA)', 'Free on board (FOB)', 'Cost insurance freight (CIF)', 'Delivered at place (DAP)', 'Delivered duty paid (DDP)'];

function poTermsHTML(d) {
  const e = (v) => escapeHTMLText(v || '');
  const opts = (list, v) => `<option value="">Choose</option>${list.map(x => `<option${x === v ? ' selected' : ''}>${e(x)}</option>`).join('')}`;
  // 410.1: a button in the bar; the terms open in a popup (txnPopGroups).
  return `<details class="txn-pop" id="po-terms-pop" data-pop-title="Commercial terms">
      <summary>Terms</summary>
      <div class="txn-head">
        <div class="form-group"><label class="form-label" for="po-payment-term">Payment term</label><input id="po-payment-term" class="form-input" autocomplete="off" value="${e(d.payment_term)}" placeholder="e.g. NET30"></div>
        <div class="form-group"><label class="form-label" for="po-delivery-terms">Delivery terms</label><select id="po-delivery-terms" class="form-input">${opts(PO_DELIVERY_TERMS, d.delivery_terms)}</select></div>
        <div class="form-group"><label class="form-label" for="po-freight-by">Freight paid by</label><select id="po-freight-by" class="form-input">${opts(['Vendor', 'Buyer'], d.freight_by)}</select></div>
        <div class="form-group"><label class="form-label" for="po-vendor-contact">Vendor contact</label><input id="po-vendor-contact" class="form-input" value="${e(d.vendor_contact)}" placeholder="Name, phone"></div>
        <div class="form-group"><label class="form-label" for="po-quote-valid">Quote valid until</label><input id="po-quote-valid" type="date" class="form-input" value="${e(d.quote_valid_until)}"></div>
      </div>
    </details>`;
}

// Stage 148.8: charge rows on a PO or receipt, in the line editor the record form uses.
const TRADE_CHARGE_COLUMNS = JSON.stringify([
  { key: 'charge_code', label: 'Charge', type: 'link', link: 'TradeChargeCode', required: true },
  { key: 'amount', label: 'Amount', type: 'number', required: true },
  { key: 'only_lines', label: 'Only SKUs', type: 'data' },
  { key: 'exclude_lines', label: 'Leave out SKUs', type: 'data' }
]);

function chargeRowsHTML(id, value) {
  return `<details id="${id}" class="txn-pop"${value && value !== '[]' ? '' : ' hidden'}><summary>Charges</summary></details>`;
}

// Nothing shows until this company has a charge code. A company without one is
// asked again at most once a minute, so a code made just now shows up.
let chargeCodesSeen = false;
let chargeCodesAskedAt = 0;
let chargeCodesAsk = null;
function whenChargeCodesExist(run) {
  if (chargeCodesSeen) { run(); return; }
  if (!canReadDoctype('TradeChargeCode')) return;
  if (!chargeCodesAsk || Date.now() - chargeCodesAskedAt > 60000) {
    chargeCodesAskedAt = Date.now();
    chargeCodesAsk = apiFetch('/api/v1/doc/TradeChargeCode?limit=1').then(r => (r && r.ok ? r.json() : [])).catch(() => []);
  }
  chargeCodesAsk.then(rows => { if (rows && rows.length) { chargeCodesSeen = true; run(); } });
}

function mountChargeRows(id, value, onChange) {
  const holder = document.getElementById(id);
  if (!holder) return;
  renderJSONLineEditor(holder, { fieldname: 'charges', fieldtype: 'JSONTable', options: TRADE_CHARGE_COLUMNS }, value || '');
  const hidden = holder.querySelector('input[name="charges"]');
  ['input', 'change', 'click'].forEach(kind => holder.addEventListener(kind, () => onChange?.(hidden.value)));
  txnPopGroups(holder.parentElement); // 410.1: the rows open in a popup
  whenChargeCodesExist(() => { holder.hidden = false; });
}

// Stage 148.8: Book bill on an entry awaiting its carrier's bill.
function billChargeEntryRow(id, vendor) {
  document.getElementById('charge-bill-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay open';
  overlay.id = 'charge-bill-dialog';
  overlay.innerHTML = `
    <div class="modal-container s-eb7d2f" role="dialog" aria-modal="true" aria-labelledby="charge-bill-title">
      <div class="modal-header"><h3 class="modal-title" id="charge-bill-title">Book bill</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-cb-close>
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button></div>
      <div class="modal-body s-63bcac">
        <div class="form-group"><label class="form-label" for="charge-bill-vendor">Vendor</label><input id="charge-bill-vendor" class="form-input" autocomplete="off" value="${escapeHTMLText(vendor || '')}"></div>
        <div class="form-group"><label class="form-label" for="charge-bill-no">Bill no</label><input id="charge-bill-no" class="form-input" autocomplete="off"></div>
        <div class="form-group"><label class="form-label" for="charge-bill-date">Bill date</label><input id="charge-bill-date" type="date" class="form-input"></div>
        <div class="form-group"><label class="form-label" for="charge-bill-amount">Bill total</label><input id="charge-bill-amount" type="number" min="0" step="0.01" class="form-input num"></div>
        <div class="form-group"><label class="form-label" for="charge-bill-gst">GST in it</label><input id="charge-bill-gst" type="number" min="0" step="0.01" class="form-input num"></div>
      </div>
      <div class="modal-footer"><button type="button" class="btn btn-outline" data-cb-close>Cancel</button>
        <button type="button" class="btn btn-primary" data-cb-save>Book bill</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-cb-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  const vendorInput = overlay.querySelector('#charge-bill-vendor');
  attachLinkTypeahead(vendorInput, 'Vendor', { keepCode: true });
  const save = overlay.querySelector('[data-cb-save]');
  save.addEventListener('click', () => guardAgainstDoubleSubmit(save, 'Saving...', async () => {
    const value = (field) => overlay.querySelector(`#charge-bill-${field}`).value.trim();
    const body = { entry_ids: [id], vendor_id: value('vendor'), invoice_number: value('no'), invoice_date: value('date'), invoice_amount: Number(value('amount')) || 0 };
    if (value('gst') !== '') body.gst_amount = Number(value('gst'));
    const res = await apiFetch('/api/v1/finance/charge-entries/bill', { method: 'POST', body: JSON.stringify(body) });
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'The bill was not booked.'); return; }
    close();
    showToast('Bill booked.', { variant: 'success' });
    renderView('doctype-table');
  }));
}

// Stage 148.8: each line's charges on a receipt, or why it has none.
async function showChargeLinesRow(grnId) {
  const res = await apiFetch(`/api/v1/grn-steps/${encodeURIComponent(grnId)}/charges`);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'The lines could not load.'); return; }
  const { lines } = await res.json();
  const table = document.createElement('table');
  table.innerHTML = '<thead><tr><th>SKU</th><th>Charge</th></tr></thead><tbody></tbody>';
  (lines || []).forEach(l => {
    const tr = table.tBodies[0].insertRow();
    tr.insertCell().textContent = l.sku;
    tr.insertCell().textContent = [...(l.charges || []).map(c => `${c.label || c.code} ${formatMoney(c.paise / 100)}`), ...(l.reasons || [])].join(', ');
  });
  await showCustomAlert(table, 'Charges');
}

function bindPOTerms(d) {
  const term = document.getElementById('po-payment-term');
  if (!term) return;
  attachLinkTypeahead(term, 'PaymentTerm', { keepCode: true, onPick: (doc) => { d.payment_term = doc.code || doc.id; d.payment_terms = doc.name || d.payment_term; } });
  term.addEventListener('change', () => { d.payment_term = term.value.trim(); if (!d.payment_term) d.payment_terms = ''; });
  [['po-delivery-terms', 'delivery_terms'], ['po-freight-by', 'freight_by'], ['po-vendor-contact', 'vendor_contact'], ['po-quote-valid', 'quote_valid_until']]
    .forEach(([id, key]) => document.getElementById(id)?.addEventListener('change', (ev) => { d[key] = ev.target.value.trim(); }));
}

// 146.3.8: the gate entry a receipt was started from; saved with it.
let grnGateEntryId = '';
async function startGRNFromGateEntry(id) {
  const r = await apiFetch(`/api/v1/doc/GateEntry/${encodeURIComponent(id)}`);
  if (!r || !r.ok) return;
  const g = await r.json();
  grnGateEntryId = g.id || id;
  window.txnShowPane('grn-screen:new');
  const set = (el, v) => { const e = document.getElementById(el); if (e && v) e.value = v; };
  set('grn-vendor', g.vendor); set('grn-location', g.location_code); set('grn-lr', g.lr_no);
  set('grn-vehicle', g.vehicle_number); set('grn-transporter', g.transporter); set('grn-packages', g.parcels);
  txnPopGroups(document.getElementById('grn-screen')); // 410.1: recount the filled transport
  if (g.po_id) { set('grn-po', g.po_id); await loadGRNItemsFromPO(); }
}

// grnLogisticsPayload (Stage 130.16) reads the new receipt's challan and transport.
function grnLogisticsPayload() {
  const v = (id) => (document.getElementById(id)?.value || '').trim();
  const out = { vendor_challan_no: v('grn-challan-no'), vendor_challan_date: v('grn-challan-date'), lr_awb_no: v('grn-lr'),
    vehicle_no: v('grn-vehicle'), transporter: v('grn-transporter') };
  if (v('grn-packages')) out.package_count = Number(v('grn-packages')) || 0;
  if (grnGateEntryId) out.gate_entry_id = grnGateEntryId;
  const charges = document.querySelector('#grn-charges input[name="charges"]')?.value;
  if (charges) out.charges = charges;
  return out;
}

function newPODraft() {
  return {
    id: '', vendor: '', target_warehouse: '', location: '',
    // '' means "inherit the tenant default", which the first preview response
    // resolves and displays - the screen never hardcodes Exclusive itself.
    gst_mode: '',
    order_discount_pct: '', order_discount_amt: '', // Stage 148.7
    charges: '', // Stage 148.8
    po_kind: '', contract: '', // 168.1 / 168.2
    retro_grn_id: '', // Stage 148.38
    lines: [],
    // Stage 65.1: the entry row at the top of the composer; Add moves it into lines.
    entry: newPOEntry(),
    wasApproved: false, version: null
  };
}

// Stage 65.8 (the user: "Two page for new and history not in one page") /
// Stage 69 (the standard ERP shape, txn-screen.js): the PO list is the
// landing page, + New Purchase Order opens the composer as a page of its own -
// Edit is the same page with the PO loaded. The page is a browser history
// entry, so Back returns to the list; poDraft keeps a half-typed PO across a
// look at the list. This screen re-renders per page (txnOnPage).
let poPage = 'history';
txnOnPage('po-composer', () => renderView('purchase-orders'));

window.showPOPage = function(page) {
  window.txnShowPane(`po-composer:${page === 'new' ? 'new' : 'history'}`);
};

// + New Purchase Order: a PO left half-typed is picked up again; an Edit left
// unsaved is dropped for a blank PO.
window.newPurchaseOrder = function() {
  if (poDraft && poDraft.id) { poDraft = newPODraft(); poPreview = null; }
  showPOPage('new');
};

// poPageHead is the title both pages share; its list h1 keeps .page-title so a
// detour (Edit store) can name its way back ("Back to Purchase Orders").
function poPageHead(count) {
  const editing = poDraft && poDraft.id;
  return txnPageTitle({ screen: 'po-composer', title: 'Purchase Orders', count,
    page: editing ? `Edit ${escapeHTMLText(poDraft.po_number || poDraft.id)}` : 'New purchase order' });
}

async function renderPurchaseOrdersView(container) {
  // 446.1: a sign-out and in on this page since: the PO is the new person's kept one.
  const who = globalThis.keepWho?.() || '';
  if (who !== poDraftWho) { poDraft = poKept(); poPreview = null; poDraftWho = who; }
  if (!poDraft) poDraft = newPODraft();
  globalThis.keepWorkOf?.('po', () => (poHasWork(poDraft) ? poDraft : null));
  poPage = txnPageOf('po-composer', 'history');

  const screen = document.createElement('div');
  screen.className = poPage === 'history' ? 'txn-screen txn-on-landing' : 'txn-screen';
  screen.id = 'po-composer';
  screen.dataset.landing = 'history';
  screen.dataset.keepsWork = ''; // 446.1: kept whole, so shortcuts.js offers no draft of its own
  container.appendChild(screen);
  if (poPage === 'new') {
    renderPOComposer(screen);
    return;
  }
  if (poPage === 'images') {
    await renderPOImagesPage(screen);
    return;
  }
  if (poPage === 'upload') {
    await renderPOUploadPage(screen);
    return;
  }

  // 234.1: a revisit draws the last list at once and refreshes it behind,
  // redrawing only if it changed. The copy is used only under the same sign-in
  // and with no write since (apiWriteSeq), so a save never shows an old status.
  const fetchOrders = async () => {
    const seq = apiWriteSeq;
    const tok = localStorage.getItem('erp_token');
    // 267.11: last change first - in id order a new PO sat below the first rows drawn, and past 500 never came.
    const res = await apiFetch('/api/v1/doc/PurchaseOrder?sort=recent');
    if (!res) return null;
    const got = { ok: res.ok, orders: res.ok ? await res.json() : [] };
    got.key = JSON.stringify(got.orders);
    if (got.ok && seq === apiWriteSeq) poListLast = { orders: got.orders, key: got.key, seq, tok };
    return got;
  };
  const last = poListLast && poListLast.seq === apiWriteSeq && poListLast.tok === localStorage.getItem('erp_token') ? poListLast : null;
  if (last) {
    drawPOList(screen, last.orders, false);
    fetchOrders().then(got => {
      if (got && got.ok && got.key !== last.key && screen.isConnected && poPage === 'history') drawPOList(screen, got.orders, false);
    }).catch(() => {});
    return;
  }
  const got = await fetchOrders();
  if (!got) return;
  drawPOList(screen, got.orders, !got.ok);
}

let poListLast = null;

function drawPOList(screen, orders, ordersLoadFailed) {
  screen.innerHTML = `<div class="txn-bar">${poPageHead(orders.length)}${txnContext()}
    <div class="txn-actions txn-landing-only">
      ${columnsButtonHTML('po-columns-btn')}
      ${canCreateDoctype('PurchaseOrder') ? `<button type="button" class="btn btn-outline" ${actionAttrs('txnShowPane', ['po-composer:upload'])}>Upload from Excel</button>` : ''}
      <button type="button" class="btn btn-outline" ${actionAttrs('showPOOverdue', [])}>Overdue lines</button>
      <button type="button" class="btn btn-primary" ${actionAttrs('newPurchaseOrder', [])}>+ New Purchase Order</button></div></div>`;
  if (state.modules.enabled?.has('wholesale')) import('./view-wholesale.js' + new URL(import.meta.url).search).then(m => m.addWholesaleButton(screen.querySelector('.txn-actions'), 'Drop-ship shipments', m.openDropShipConfirm)).catch(() => {}); // 148.32
  const panel = document.createElement('div');
  panel.className = 'txn-grid';
  // BLD-036: the New tab still works even if this list failed to load, so
  // this stays a partial-section message rather than a full renderErrorPanel
  // takeover - but it used to have no way back short of navigating away.
  let html = ordersLoadFailed
    ? `<p class="s-89ffe3">Failed to load existing purchase orders. <button class="btn btn-outline btn-sm" ${actionAttrs('renderView', ['purchase-orders'])}>Try Again</button></p>`
    : '';
  html += `
    <div class="table-wrapper">
    <table>
      <thead>
        <tr>
          <th>PO Number</th>
          <th>Source requisition</th>
          <th>Vendor</th>
          <th>Billing address</th>
          <th>Items</th>
          <th class="num">Taxable</th>
          <th class="num">Grand Total</th>
          <th>Status</th>
          <th class="row-actions-cell" data-col-fixed>Actions</th>
        </tr>
      </thead>
      <tbody>
  `;
  if (orders.length === 0) {
    html += `<tr><td colspan="9" class="s-306094">No purchase orders yet.</td></tr>`;
  }
  // 234.4: the first LIST_FIRST_ROWS rows draw with the screen, the rest on scroll (app.js drawRestOfRows).
  const rowHTML = po => {
    let html = '';
    const statusBadge = po.status === 'Approved' ? 'badge-success'
      : po.status === 'Rejected' ? 'badge-danger'
      : po.status === 'Pending Approval' ? 'badge-warning'
      : 'badge-secondary';
    let lineCount = 0;
    try { lineCount = (JSON.parse(po.items || '[]') || []).length; } catch (e) { lineCount = 0; }
    const poNumber = po.po_number || po.code || po.id;
    // Sent-to-vendor is shown next to the status rather than as its own
    // column: it is the answer to "did this actually go out?", which is only
    // ever asked about a PO that is already approved.
    const sent = (po.sent_to_vendor_at
      ? `<div class="po-sent-stamp" title="Sent ${escapeHTMLText(po.sent_to_vendor_at)}">Sent to vendor</div>` : '')
      + (po.auto_cancelled ? `<div class="po-sent-stamp" title="${escapeHTMLText(po.cancel_reason || '')}">Auto-cancelled</div>` : '');
    const live = po.status !== 'Closed' && po.status !== 'Cancelled';
    html += `
      <tr>
        <td class="s-355794">${copyableCell(poNumber, poNumber)}</td>
        <td>${[po.source_requisition_id, ...String(po.source_requisition_ids || '').split(',')].map(s => String(s || '').trim()).filter((s, i, a) => s && a.indexOf(s) === i).map(s => documentSearchLink('PurchaseRequisition', s)).join(' ') || documentSearchLink('PurchaseRequisition', '')}</td>
        <td class="nowrap">${escapeHTMLText(po.vendor || '')}</td>
        <td class="nowrap" data-link-doctype="Location" data-link-ref="${escapeHTMLText(po.location || '')}">${escapeHTMLText(po.location || '')}</td>
        <td class="nowrap">${lineCount === 0 ? '<span class="po-no-lines" title="This PO was raised before line items existed, or was created through the API without them.">No lines</span>' : `${lineCount} item${lineCount === 1 ? '' : 's'}`}</td>
        <td class="num nowrap">${formatMoney(po.total_amount)}</td>
        <td class="num nowrap">${po.grand_total != null ? formatMoney(po.grand_total) : '<span class="text-muted">&mdash;</span>'}</td>
        <td><span class="badge ${statusBadge}">${escapeHTMLText(po.status || '')}</span>${sent}</td>
        <td class="po-row-actions row-actions-cell">
          ${po.status === 'Draft' ? `<button class="action-btn" ${actionAttrs('submitPOForApproval', [po.id])}>Submit for Approval</button>` : ''}
          ${po.status === 'Approved' ? (po.po_kind === 'Service' ? `<button class="action-btn" ${actionAttrs('startServiceEntryFromPO', [po.id])}>Service entry</button>` : `<button class="action-btn" ${actionAttrs('startGRNFromPO', [po.id])}>Receive goods</button>`) : ''}
          ${rowMenu([
            (po.status === 'Approved' || po.status === 'Closed') && { label: 'Balance', act: ['showPOBalance', [po.id]] },
            live && { label: 'Edit', act: ['amendPurchaseOrder', [po.id]] },
            canCreateDoctype('PurchaseOrder') && { label: 'Copy', title: 'A new PO with the same vendor, terms and lines', act: ['copyPurchaseOrder', [po.id]] },
            { label: 'Print', act: ['printPurchaseOrder', [po.id]] },
            (po.status === 'Approved' || po.status === 'Closed') && { label: 'Stickers', act: ['stickersForPO', [po.id]] },
            po.status !== 'Cancelled' && lineCount > 0 && { label: 'Images', act: ['openPOImages', [po.id]] },
            po.status !== 'Draft' && po.status !== 'Cancelled' && { label: 'Send to Vendor', act: ['sendPurchaseOrderToVendor', [po.id]] },
            po.status === 'Approved' && { label: 'Vendor link', act: ['openPOVendorLink', [po.id, poNumber]] },
            live && canUpdateDoctype('PurchaseOrder') && { label: 'Cancel', danger: true, effect: 'Takes no receipts', act: ['cancelPurchaseOrder', [po.id, poNumber]] }, // 484.3
            canDeleteDoctype('PurchaseOrder') && { label: 'Delete', danger: true, effect: 'Hidden from every list', act: ['deletePurchaseOrder', [po.id, poNumber]] },
          ])}
        </td>
      </tr>
    `;
    return html;
  };
  html += orders.slice(0, LIST_FIRST_ROWS).map(rowHTML).join('');
  html += `</tbody></table></div>`;
  panel.innerHTML = html;
  screen.appendChild(panel);
  drawRestOfRows(panel.querySelector('tbody'), orders.slice(LIST_FIRST_ROWS), rowHTML);
  // The walk found Source requisition blank on every row: off unless chosen.
  wireColumns(panel.querySelector('table'), screen.querySelector('#po-columns-btn'), 'purchase-orders', ['Source requisition']);
}

// Stage 95: a PO's Images page - its designs and Combination IDs with their
// images (view-images.js), a page of this screen like New. Which PO it shows
// survives a refresh.
const PO_IMAGES_KEY = 'stage95-po-images';
window.openPOVendorLink = async function(poId, poNumber) {
  const m = await loadViewModule('/view-vendor-link.js');
  m.openVendorLink(poId, poNumber);
};

window.openPOImages = function(poId) {
  try { sessionStorage.setItem(PO_IMAGES_KEY, String(poId)); } catch (_) { /* storage can be disabled */ }
  window.txnShowPane('po-composer:images');
};

async function renderPOImagesPage(screen) {
  let poId = '';
  try { poId = sessionStorage.getItem(PO_IMAGES_KEY) || ''; } catch (_) { /* storage can be disabled */ }
  const head = poNumber => txnPageTitle({ screen: 'po-composer', title: 'Purchase Orders', page: poNumber ? `Images · ${escapeHTMLText(poNumber)}` : 'Images' });
  if (!poId) {
    screen.innerHTML = `<div class="txn-bar">${head('')}</div><p class="text-muted s-287f77">Open a purchase order's <b>Images</b> from the list.</p>`;
    return;
  }
  const m = await loadViewModule('/view-images.js');
  await m.renderPOImages(screen, poId, { head });
}

// Stage 129: Upload from Excel - POs, and the goods receipts of the bills in
// the file, from the client's Bulk Purchase workbook (view-bulk-purchase.js).
async function renderPOUploadPage(screen) {
  const head = txnPageTitle({ screen: 'po-composer', title: 'Purchase Orders', page: 'Upload from Excel' });
  const m = await loadViewModule('/view-bulk-purchase.js');
  await m.renderBulkPurchase(screen, { head });
}

// Stage 65.2: Delete for roles with Delete on Purchase Order (Settings -> Roles).
// Any status, until goods are received against it - the server refuses that
// with PURCHA-0320 and names the receipt.
window.deletePurchaseOrder = async function(poId, poNumber) {
  if (!await showCustomConfirm(`Delete purchase order ${poNumber}? This cannot be undone from this screen.`, 'Delete Purchase Order', { typed: poNumber })) return;
  const res = await apiFetch(`/api/v1/doc/PurchaseOrder/${encodeURIComponent(poId)}`, { method: 'DELETE' });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to delete the purchase order.', 'Delete Purchase Order'); return; }
  if (poDraft && poDraft.id === poId) { poDraft = newPODraft(); poPreview = null; globalThis.keepWorkNow?.(); }
  showToast(`Purchase order ${poNumber} deleted.`);
  renderView('purchase-orders');
};

// Stage 73.2.4 (D05): one view of a PO end to end - ordered, received,
// accepted, rejected, damaged, returned, short-closed, open, invoiced, paid -
// and the short-close of its open balance. A rejected unit stays open for the
// vendor to replace until the buyer short-closes; the short-close puts the
// rejected / damaged goods still held on a Draft purchase return (the claim).
window.showPOBalance = async function(poId) {
  const res = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/reconciliation`);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'The purchase order balance could not be loaded.', 'PO Balance'); return; }
  const rec = await res.json();
  const n = v => { const x = Number(v) || 0; return x === Math.round(x) ? String(x) : x.toFixed(2); };
  const cell = v => `<td class="num">${n(v)}</td>`;
  const totalOpen = (rec.lines || []).reduce((s, l) => s + (Number(l.open) || 0), 0);
  let reasons = [];
  if (rec.status === 'Approved' && totalOpen > 0) {
    const rr = await apiFetch('/api/v1/doc/ReasonCode?limit=500');
    if (rr && rr.ok) {
      const docs = await rr.json();
      reasons = (Array.isArray(docs) ? docs : (docs.data || [])).filter(d => d.category === 'Cancellation' && (d.status || 'Active') === 'Active');
    }
  }
  document.getElementById('po-balance-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay';
  overlay.id = 'po-balance-dialog';
  overlay.innerHTML = `
    <div class="modal-container s-fddc9b" role="dialog" aria-modal="true" aria-labelledby="po-balance-title">
      <div class="modal-header">
        <h3 class="modal-title" id="po-balance-title">PO ${escapeHTMLText(rec.po_number)} - receipts and balance</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-po-close>
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
        </button>
      </div>
      <div class="modal-body s-a4aea4">
        <p class="s-2a0ca8">${escapeHTMLText(rec.vendor_name || rec.vendor || '')} · <span class="badge ${rec.status === 'Closed' ? 'badge-secondary' : 'badge-success'}">${escapeHTMLText(rec.status)}</span>
          ${rec.short_close_info ? ` · ${escapeHTMLText(rec.short_close_info)}` : ''}</p>
        <div class="table-panel s-987eb2"><table>
          <thead><tr><th>Item</th><th class="num">Ordered</th><th class="num">Received</th><th class="num">Accepted</th><th class="num">Rejected</th><th class="num">Damaged</th><th class="num">Returned</th><th class="num">Short-closed</th><th class="num">Open</th><th class="num">Invoiced</th><th class="num">Paid</th></tr></thead>
          <tbody>${(rec.lines || []).map(l => `<tr><td>${escapeHTMLText(l.name || l.sku)}${l.name ? `<div class="s-428d6b">${escapeHTMLText(l.sku)}</div>` : ''}</td>
            ${cell(l.ordered)}${cell(l.received)}${cell(l.accepted)}${cell(l.rejected)}${cell(l.damaged)}${cell(l.returned)}${cell(l.short_closed)}<td class="num"><b>${n(l.open)}</b></td>${cell(l.invoiced)}${cell(l.paid)}</tr>${rec.status === 'Approved' ? `<tr><td colspan="11" class="s-8e9c4b">${l.stopped ? 'Stopped' : `<button type="button" class="action-btn" data-po-line="control" data-line="${l.line_no}">Control</button>${Number(l.open) > 0 ? ` <button type="button" class="action-btn" data-po-line="stop" data-line="${l.line_no}">Stop</button> <button type="button" class="action-btn" data-po-line="close-rest" data-line="${l.line_no}">Close rest</button>` : ''}`}</td></tr>` : ''}`).join('')}</tbody>
        </table></div>
        <p class="s-2a0ca8">Ordered ₹${formatMoney(rec.ordered_value)} · Accepted ₹${formatMoney(rec.accepted_value)} · Open ₹${formatMoney(rec.open_value)} · Invoiced ₹${formatMoney(rec.invoiced_amount)} · Paid ₹${formatMoney(rec.paid_amount)}</p>
        <p class="s-aeec17">Receipts: ${(rec.grns || []).length ? rec.grns.map(g => `${escapeHTMLText(g.number)}${g.invoices && g.invoices.length ? ` (invoice ${escapeHTMLText(g.invoices.join(', '))})` : ' (not invoiced)'}`).join(' · ') : 'none yet'}
          ${(rec.claims || []).length ? `<br>Claims raised on short-close (Procurement → Purchase Return): ${escapeHTMLText(rec.claims.join(', '))}` : ''}</p>
        ${rec.status === 'Approved' && totalOpen > 0 ? `
        <div class="table-panel s-98141f">
          <b>Short-close the open balance</b>
          <p class="s-84ad38">Closes ${n(totalOpen)} open unit(s); the PO takes no more receipts.</p>
          ${reasons.length ? `<div class="s-d3ed5a">
            <div class="form-group s-2a0ca8"><label class="form-label" for="po-sc-reason">Reason</label>
              <select id="po-sc-reason" class="form-select"><option value="">Choose a reason...</option>${reasons.map(r => `<option value="${escapeHTMLText(r.id)}">${escapeHTMLText(r.code || r.id)}${r.description ? ` - ${escapeHTMLText(r.description)}` : ''}</option>`).join('')}</select></div>
            <div class="form-group s-2a0ca8"><label class="form-label" for="po-sc-note">Note</label><input id="po-sc-note" class="form-input" maxlength="200"></div>
            <button type="button" class="btn btn-primary" id="po-sc-btn">Short-close</button></div>
            <div id="po-sc-error" class="login-error hidden"></div>`
          : `<p class="s-2a0ca8">No active reason codes of type <b>Cancellation</b> yet. <button type="button" class="action-btn" ${actionAttrs('openSetupDoctype', ['ReasonCode'])}>Add a reason code</button></p>`}
        </div>` : ''}
      </div>
      <div class="modal-footer"><button type="button" class="btn btn-outline" data-po-close>Close</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-po-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  overlay.addEventListener('click', e => { if (e.target.closest('[data-act="openSetupDoctype"]')) close(); });
  requestAnimationFrame(() => overlay.classList.add('open'));
  overlay.querySelectorAll('[data-po-line]').forEach(b => b.addEventListener('click', async () => {
    const line = b.dataset.line, kind = b.dataset.poLine;
    if (kind === 'control') { close(); await window.showPOLineControl(poId, Number(line)); return; }
    const reasonId = overlay.querySelector('#po-sc-reason')?.value;
    if (!reasonId) { await showCustomAlert('Choose a reason first.', 'PO line'); return; }
    const r = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/line/${line}/${kind}`, {
      method: 'POST', body: JSON.stringify({ reason_code: reasonId, note: overlay.querySelector('#po-sc-note')?.value.trim() || '' }) });
    if (!r) return;
    if (!r.ok) { close(); await showApiError(r, 'The line could not be changed.', 'PO line'); return; }
    close();
    window.showPOBalance(poId);
  }));
  const btn = overlay.querySelector('#po-sc-btn');
  if (btn) btn.addEventListener('click', () => guardAgainstDoubleSubmit(btn, 'Closing...', async () => {
    const errEl = overlay.querySelector('#po-sc-error');
    errEl.classList.add('hidden');
    const reason = overlay.querySelector('#po-sc-reason').value;
    if (!reason) { errEl.textContent = 'Choose a reason.'; errEl.classList.remove('hidden'); return; }
    if (!(await showCustomConfirm(`Close the remaining ${n(totalOpen)} unit(s) of PO ${rec.po_number}? No more goods can be received against it.`, 'Short-close'))) return;
    const r = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/short-close`, {
      method: 'POST', body: JSON.stringify({ reason_code: reason, note: overlay.querySelector('#po-sc-note').value.trim() }) });
    if (!r) return;
    if (!r.ok) { close(); await showApiError(r, 'The purchase order could not be short-closed.', 'Short-close'); return; }
    const out = await r.json();
    close();
    await showCustomAlert(`PO ${rec.po_number} closed: ${n(out.closed_units)} open unit(s) closed.${(out.claims || []).length ? ` Claim${out.claims.length === 1 ? '' : 's'} raised for the rejected / damaged goods: ${out.claims.join(', ')} (Procurement → Purchase Return, post to send them back).` : ''}`, 'Short-close');
    renderView('purchase-orders');
  }));
};

// Stage 148.11: one PO line's control - vendor confirmation, tolerance (blank =
// the item's), full delivery only, and the instalments (one "qty date" per row).
window.showPOLineControl = async function(poId, lineNo) {
  const res = await apiFetch(`/api/v1/doc/PurchaseOrder/${encodeURIComponent(poId)}`);
  if (!res || !res.ok) { if (res) await showApiError(res, 'The purchase order could not be loaded.', 'Line control'); return; }
  const po = await res.json();
  let l = {};
  try { l = (JSON.parse(po.items || '[]') || [])[lineNo - 1] || {}; } catch (_) { l = {}; }
  const inst = (l.instalments || []).map(i => `${i.qty} ${i.date}`).join('\n');
  const v = x => escapeHTMLText(x == null ? '' : String(x));
  document.getElementById('po-line-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay';
  overlay.id = 'po-line-dialog';
  overlay.innerHTML = `
    <div class="modal-container s-acb48b" role="dialog" aria-modal="true" aria-labelledby="po-line-title">
      <div class="modal-header"><h3 class="modal-title" id="po-line-title">Line ${lineNo} - ${v(l.sku)}</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-pl-close>&times;</button></div>
      <div class="modal-body s-90543b">
        <div class="s-d1956d">
          <div class="form-group s-e3f794"><label class="form-label" for="pl-cno">Vendor confirmation no.</label><input id="pl-cno" class="form-input" value="${v(l.confirmation_no)}"></div>
          <div class="form-group s-2a0ca8"><label class="form-label" for="pl-cdate">Confirmed on</label><input id="pl-cdate" type="date" class="form-input" value="${v(l.confirmation_date)}"></div></div>
        <div class="s-d1956d">
          <div class="form-group s-e3f794"><label class="form-label" for="pl-under">Under %</label><input id="pl-under" type="number" min="0" max="100" step="any" class="form-input" value="${v(l.under_pct)}" placeholder="Item's"></div>
          <div class="form-group s-e3f794"><label class="form-label" for="pl-over">Over %</label><input id="pl-over" type="number" min="0" max="100" step="any" class="form-input" value="${v(l.over_pct)}" placeholder="Item's"></div></div>
        <label><input type="checkbox" id="pl-full" ${l.full_delivery_only ? 'checked' : ''}> Full delivery only</label>
        <div class="form-group s-2a0ca8"><label class="form-label" for="pl-inst">Instalments (qty date)</label><textarea id="pl-inst" class="form-input" rows="4" placeholder="5 2026-11-10">${v(inst)}</textarea></div>
        <div id="pl-error" class="login-error hidden"></div></div>
      <div class="modal-footer"><button type="button" class="btn btn-outline" data-pl-close>Cancel</button><button type="button" class="btn btn-primary" id="pl-save">Save</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-pl-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  requestAnimationFrame(() => overlay.classList.add('open'));
  const save = overlay.querySelector('#pl-save');
  save.addEventListener('click', () => guardAgainstDoubleSubmit(save, 'Saving...', async () => {
    const q = id => overlay.querySelector(id).value.trim();
    const errEl = overlay.querySelector('#pl-error');
    errEl.classList.add('hidden');
    const rows = q('#pl-inst').split('\n').map(s => s.trim()).filter(Boolean).map(s => { const [qty, date] = s.split(/\s+/); return { qty: Number(qty), date: date || '' }; });
    const num = s => (s === '' ? null : Number(s));
    const body = { confirmation_no: q('#pl-cno'), confirmation_date: q('#pl-cdate'), under_pct: num(q('#pl-under')), over_pct: num(q('#pl-over')),
      full_delivery_only: overlay.querySelector('#pl-full').checked, instalments: rows };
    const r = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/line/${lineNo}/control`, { method: 'POST', body: JSON.stringify(body) });
    if (!r) return;
    if (!r.ok) { const j = await r.json().catch(() => ({})); errEl.textContent = j.message || j.error || 'Not saved.'; errEl.classList.remove('hidden'); return; }
    close();
    window.showPOBalance(poId);
  }));
};

// Stage 148.11: PO lines past their due date, with Close rest.
window.showPOOverdue = async function() {
  const [res, rr] = await Promise.all([apiFetch('/api/v1/reports/run/po-overdue-lines'), apiFetch('/api/v1/doc/ReasonCode?limit=500')]);
  if (!res || !res.ok) { if (res) await showApiError(res, 'The overdue lines could not be loaded.', 'Overdue lines'); return; }
  const data = await res.json();
  const rows = Array.isArray(data) ? data : (data.rows || []);
  let reasons = [];
  if (rr && rr.ok) { const d = await rr.json(); reasons = (Array.isArray(d) ? d : (d.data || [])).filter(x => x.category === 'Cancellation' && (x.status || 'Active') === 'Active'); }
  const v = x => escapeHTMLText(x == null ? '' : String(x));
  document.getElementById('po-overdue-dialog')?.remove();
  const overlay = document.createElement('div');
  overlay.className = 'modal-overlay';
  overlay.id = 'po-overdue-dialog';
  overlay.innerHTML = `
    <div class="modal-container s-fddc9b" role="dialog" aria-modal="true" aria-labelledby="po-od-title">
      <div class="modal-header"><h3 class="modal-title" id="po-od-title">Overdue lines</h3>
        <button type="button" class="modal-close" aria-label="Close dialog" data-od-close>&times;</button></div>
      <div class="modal-body s-90543b">
        ${rows.length ? `<div class="form-group s-969b20"><label class="form-label" for="od-reason">Reason for Close rest</label>
          <select id="od-reason" class="form-select"><option value="">Choose a reason...</option>${reasons.map(r => `<option value="${v(r.id)}">${v(r.code || r.id)}</option>`).join('')}</select></div>
        <div class="table-panel s-987eb2"><table><thead><tr><th>PO</th><th>Vendor</th><th>Item</th><th>Due</th><th class="num">Days late</th><th class="num">Still to come</th><th>Confirmation</th><th></th></tr></thead>
        <tbody>${rows.map(r => `<tr><td>${copyableCell(r.po, r.po)}</td><td>${v(r.vendor)}</td><td>${v(r.name || r.sku)}${r.name && r.sku ? `<div class="text-muted">${v(r.sku)}</div>` : ''}</td><td>${v(r.due)}</td><td class="num">${v(r.days_late)}</td><td class="num">${v(r.pending)}</td><td>${copyableCell(r.confirmation_no, r.confirmation_no)}</td>
          <td><button type="button" class="action-btn" data-od-po="${v(r.po_id)}" data-od-line="${v(r.line_no)}">Close rest</button></td></tr>`).join('')}</tbody></table></div>`
        : '<p class="s-2a0ca8">No overdue lines.</p>'}
      </div>
      <div class="modal-footer"><button type="button" class="btn btn-outline" data-od-close>Close</button></div>
    </div>`;
  document.body.appendChild(overlay);
  const close = () => overlay.remove();
  overlay.querySelectorAll('[data-od-close]').forEach(b => b.addEventListener('click', close));
  overlay.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });
  requestAnimationFrame(() => overlay.classList.add('open'));
  overlay.querySelectorAll('[data-od-po]').forEach(b => b.addEventListener('click', async () => {
    const reason = overlay.querySelector('#od-reason').value;
    if (!reason) { await showCustomAlert('Choose a reason first.', 'Overdue lines'); return; }
    const r = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(b.dataset.odPo)}/line/${b.dataset.odLine}/close-rest`, {
      method: 'POST', body: JSON.stringify({ reason_code: reason, note: 'Overdue' }) });
    if (!r) return;
    if (!r.ok) { close(); await showApiError(r, 'The line could not be closed.', 'Overdue lines'); return; }
    close();
    window.showPOOverdue();
  }));
};

// 146.4.6c: Sticker Printing opens on this PO's lines.
window.stickersForPO = function(poId) {
  try { sessionStorage.setItem('erp-sticker-source', JSON.stringify({ doctype: 'PurchaseOrder', id: String(poId) })); } catch (_) { /* storage can be disabled */ }
  renderView('stickers');
};

window.startServiceEntryFromPO = function(poId) {
  try { sessionStorage.setItem('erp-service-entry-po', String(poId)); } catch (_) { /* storage can be disabled */ }
  renderView('service-entry');
};

// A release PO: the New page with the contract's vendor, store and contract filled.
window.newPOFromContract = function(contract, vendor, location) {
  poDraft = newPODraft();
  Object.assign(poDraft, { contract, vendor: vendor || '', location: location || '' });
  poPreview = null;
  if (document.getElementById('po-composer')) showPOPage('new');
  else Promise.resolve(renderView('purchase-orders')).then(() => showPOPage('new'));
};

window.startGRNFromPO = function(poId) {
  try { sessionStorage.setItem('stage55-grn-source-po', String(poId)); } catch (_) { /* storage can be disabled */ }
  renderView('grn');
};

// formatMoney groups the Indian way (12,34,567.89), matching the printed PO
// and engines/amount_words.go's FormatIndianCurrency. en-IN is a built-in
// locale, so this needs no table of its own.
// Stage 148.38: both fields below are hidden by the server until goods before
// PO is switched on, so a screen shows its box only when its doctype has them.
async function docHasField(doctype, field) {
  const res = await apiFetch(`/api/v1/doc/${doctype}/meta`);
  if (!res || !res.ok) return false;
  const fields = await res.json();
  return Array.isArray(fields) && fields.some(f => f.fieldname === field);
}

async function attachPORetroBox(d) {
  if (!await docHasField('PurchaseOrder', 'retro_grn_id')) return;
  const box = document.getElementById('po-retro-box');
  const el = document.getElementById('po-retro-grn');
  if (!box || !el) return;
  box.classList.remove('hidden');
  attachLinkTypeahead(el, 'GRN');
  const read = () => { d.retro_grn_id = el.value.trim(); };
  el.addEventListener('change', read);
  el.addEventListener('blur', read);
}

async function attachGRNBeforePOBox() {
  if (!await docHasField('GRN', 'before_po_reason')) return;
  const { loadReasons } = await import('./reason-picker.js' + new URL(import.meta.url).search);
  const reasons = await loadReasons('Received Before PO');
  const box = document.getElementById('grn-before-po-box');
  if (!box) return;
  box.innerHTML = `<label class="form-label" for="grn-before-po-reason">No PO: reason</label>
    <select id="grn-before-po-reason" class="form-select"><option value=""></option>${(reasons.codes || []).map(c =>
      `<option value="${escapeHTMLText(c.code)}">${escapeHTMLText(c.label || c.description || c.code)}</option>`).join('')}</select>`;
  box.classList.remove('hidden');
}

// Ask 268 (user, 2026-11-25: "Billing and Shipping add will be same as TOP
// store selection It will auto. User can override it."): a new PO's two
// addresses start as the top-bar store. A box still holding that default
// follows a store switch (the redraw comes through here); one the user
// changed stays theirs. An edited PO keeps its own addresses.
function applyPOStoreDefault(d) {
  const store = d.id ? '' : sessionStore();
  if (!store) return;
  if (!d.location || d.location === d.storeDefault) d.location = store;
  if (!d.target_warehouse || d.target_warehouse === d.storeDefault) d.target_warehouse = store;
  d.storeDefault = store;
}

function renderPOComposer(panel) {
  const d = poDraft;
  const editing = !!d.id;
  applyPOStoreDefault(d);
  // Stage 65.8 / 66: the frozen transaction layout (txn-screen.css) - one bar
  // (title, New / History, who and where, totals and tax, actions), the
  // header fields, the entry row, and the lines as the only scroller.
  // Editing an existing PO is this same page with its number fixed.
  panel.innerHTML = `
    <div class="txn-bar">
      ${poPageHead()}
      ${txnContext()}
      <!-- 410.1/410.2: the supply type, a missing GSTIN, the terms and the
           charges are chips in the bar; each opens a popup, so the lines
           keep the room under the head. -->
      <div class="txn-pops">
        <details class="txn-pop" id="po-supply-pop" data-pop-title="Supply type" hidden><summary><span id="po-supply-chip"></span></summary><div id="po-supply-banner" class="po-supply-banner"></div></details>
        <details class="txn-pop txn-pop-warn" id="po-taxid-pop" data-pop-title="Vendor GSTIN" hidden><summary><span id="po-taxid-chip">No GSTIN</span></summary><form id="po-vendor-taxid" class="po-supply-banner po-supply-idle hidden"></form></details>
        ${poTermsHTML(d)}
        ${chargeRowsHTML('po-charges', d.charges)}
      </div>
      <div class="txn-actions po-actions">
        <div id="po-form-error" class="login-error hidden"></div>
        ${editing ? `<button class="btn btn-ghost btn-sm" id="po-cancel-edit">Cancel</button>` : ''}
        <button class="btn btn-primary" id="po-create-btn">${editing ? 'Save changes' : 'Create Draft'}</button>
      </div>
    </div>

    <div class="txn-head">
      ${editing ? `<div class="form-group">
        <label class="form-label" for="po-number">PO Number</label>
        <input type="text" id="po-number" class="form-input" readonly tabindex="-1" value="${escapeHTMLText(d.po_number || d.id)}" title="Editing keeps the same PO number">
      </div>` : autoNumberField('PO Number', 'PO', '100%')}
      <div class="form-group">
        <label class="form-label" for="po-vendor">Vendor</label>
        <input type="text" id="po-vendor" class="form-input" autocomplete="off" placeholder="Click to choose, or type to search">
        ${editing ? '' : '<button type="button" class="btn btn-sm btn-outline" id="po-like-last">Like last time</button>'}
      </div>
      <div class="form-group">
        <label class="form-label" for="po-location">Billing address</label>
        <input type="text" id="po-location" class="form-input" placeholder="Pick a store or warehouse" value="${escapeHTMLText(d.location)}">
        <div class="txn-hint" id="po-bill-addr"></div>
      </div>
      <div class="form-group">
        <label class="form-label" for="po-warehouse">Shipping address</label>
        <input type="text" id="po-warehouse" class="form-input" placeholder="Where the goods are delivered" value="${escapeHTMLText(d.target_warehouse)}">
        <div class="txn-hint" id="po-ship-addr"></div>
      </div>
      <div class="form-group hidden" id="po-retro-box">
        <label class="form-label" for="po-retro-grn">Received before PO: receipt</label>
        <input type="text" id="po-retro-grn" class="form-input" autocomplete="off" value="${escapeHTMLText(d.retro_grn_id || '')}">
      </div>
      <div class="form-group">
        <label class="form-label" for="po-kind">Type</label>
        <select id="po-kind" class="form-input">
          <option value="">Goods</option>
          <option value="Service"${d.po_kind === 'Service' ? ' selected' : ''}>Service</option>
        </select>
      </div>
      <div class="form-group">
        <label class="form-label" for="po-contract">Contract</label>
        <input type="text" id="po-contract" class="form-input" autocomplete="off" value="${escapeHTMLText(d.contract || '')}">
      </div>
      <div class="form-group">
        <label class="form-label" for="po-expected">Expected delivery</label>
        <input type="date" id="po-expected" class="form-input" value="${escapeHTMLText(d.expected_delivery_date || '')}">
      </div>
      <div class="form-group">
        <label class="form-label" for="po-gst-mode">GST treatment of purchase price</label>
        <select id="po-gst-mode" class="form-input">
          <option value="">Tenant default</option>
          <option value="Exclusive"${d.gst_mode === 'Exclusive' ? ' selected' : ''}>Exclusive &mdash; GST added on top</option>
          <option value="Inclusive"${d.gst_mode === 'Inclusive' ? ' selected' : ''}>Inclusive &mdash; price already has GST</option>
        </select>
      </div>
      <!-- 410.2: the order discount, % and amount, in one cell. -->
      <div class="form-group">
        <label class="form-label" for="po-disc-pct">Order discount % · amount</label>
        <div class="txn-pair">
          <input type="number" id="po-disc-pct" class="form-input num" min="0" max="100" step="0.01" placeholder="%" aria-label="Order discount %" value="${escapeHTMLText(d.order_discount_pct)}">
          <input type="number" id="po-disc-amt" class="form-input num" min="0" step="0.01" placeholder="Amount" aria-label="Order discount amount" value="${escapeHTMLText(d.order_discount_amt)}">
        </div>
      </div>
    </div>

    <div class="txn-entry" id="po-entry">
      <div class="form-group txn-entry-main">
        <label class="form-label" for="po-entry-sku">Item name or SKU</label>
        <input type="text" id="po-entry-sku" class="form-input" autocomplete="off" placeholder="Type an item name to choose its colour, size... or scan / search a SKU">
      </div>
      <div class="form-group txn-entry-wide pod-dno-group hidden" id="po-entry-dno-group">
        <label class="form-label" for="pod-dno">Design number</label>
        <input type="text" id="pod-dno" class="form-input" autocomplete="off" placeholder="auto - or type one" title="Leave blank for the next design number, or type the vendor's number (114.1)">
        <div id="pod-dno-suggest" class="pod-suggest hidden"></div>
      </div>
      <div class="form-group">
        <label class="form-label" for="po-entry-qty" id="po-entry-qty-label">Qty</label>
        <input type="number" id="po-entry-qty" class="form-input num" min="1" step="1">
      </div>
      <div class="form-group">
        <label class="form-label" for="po-entry-rate">Purchase price</label>
        <input type="number" id="po-entry-rate" class="form-input num" min="0" step="0.01">
      </div>
      <div class="form-group">
        <label class="form-label" for="po-entry-mrp">MRP <span class="po-optional">optional</span></label>
        <input type="number" id="po-entry-mrp" class="form-input num" min="0" step="1" placeholder="&mdash;">
      </div>
      <button class="btn btn-primary btn-sm" id="po-entry-add" type="button" title="Add to the PO (Enter)">Add</button>
      <button class="btn btn-outline btn-sm" id="po-entry-upload" type="button" title="Design Number, Combination, Qty, Purchase Price, MRP">Upload lines</button>
    </div>
    <div id="po-entry-error" class="po-line-error hidden"></div>
    <div id="po-entry-attrs" class="po-entry-attrs hidden"></div>

    <div class="txn-grid">
      <table class="po-lines">
        <thead><tr id="po-lines-head"></tr></thead>
        <tbody id="po-lines-body"></tbody>
      </table>
    </div>
    <!-- Stage 114.2: the totals under the lines, then the keys. -->
    <div id="po-totals" class="po-totals-strip"></div>
    <div class="po-keys"><kbd>Tab</kbd> next box <kbd>Enter</kbd> confirm / add <kbd>Esc</kbd> close a list <kbd>Ctrl+D</kbd> add the item or design <kbd>Alt+R</kbd> reset (top bar)</div>
  `;
  // Stage 114.2 keys, while this page is open. Replaced on every render, so a
  // module reloaded by Reset never leaves an old handler behind.
  document.removeEventListener('keydown', window.poShortcutKeys);
  window.poShortcutKeys = (e) => {
    if (!document.getElementById('po-entry')?.offsetParent) return;
    const key = (e.key || '').toLowerCase();
    if (e.ctrlKey && !e.altKey && !e.shiftKey && key === 'd') { e.preventDefault(); addPOEntry(); }
    else if (e.altKey && !e.ctrlKey && key === 'r') { e.preventDefault(); document.getElementById('reset-btn')?.click(); }
  };
  document.addEventListener('keydown', window.poShortcutKeys);

  const vendorEl = document.getElementById('po-vendor');
  // Stage 64.7 (the user: "vendor should show me a drop down to select and ask
  // to create if not present"): the shell's standard picker, as Location
  // below - clicking the empty box lists vendors, and text that matches none
  // offers "Create <text>" inline and picks the new vendor.
  attachLinkTypeahead(vendorEl, 'Vendor');
  vendorEl.value = d.vendor || '';
  // Stage 118.2 (the user: "Once vendor selected. It should not change ...
  // until I click the reset button"): once the box holds a real vendor it is
  // fixed for this PO; Reset or Cancel starts a new one with the box open.
  const freezeVendor = async () => {
    if (d.vendor && !vendorEl.readOnly && await lookupLinkDoc('Vendor', d.vendor) && d.vendor === vendorEl.value.trim()) {
      vendorEl.readOnly = true;
      vendorEl.title = 'Fixed for this PO - Reset (top bar) starts a new one';
    }
  };
  freezeVendor();
  renderPOVendorTaxIdAsk();
  vendorEl.addEventListener('change', () => { d.vendor = vendorEl.value.trim(); schedulePOPreview(); freezeVendor(); renderPOVendorTaxIdAsk(); });
  // A pick fires `change`, but a typed-and-blurred value has to be caught
  // too, or a vendor typed by hand never reaches the preview and the supply
  // type silently stays underived.
  vendorEl.addEventListener('blur', () => { if (vendorEl.value.trim() !== d.vendor) { d.vendor = vendorEl.value.trim(); schedulePOPreview(); renderPOVendorTaxIdAsk(); } freezeVendor(); });
  // 496.9: Like last time - this vendor's latest PO as a new draft (the Copy load: lines, store, terms).
  document.getElementById('po-like-last')?.addEventListener('click', async () => {
    const { likeLastTime } = await import('./like-last-time.js' + new URL(import.meta.url).search);
    const last = await likeLastTime({ doctype: 'PurchaseOrder', field: 'vendor', party: vendorEl.value.trim() || d.vendor, partyLabel: 'vendor',
      hasLines: (d.lines || []).some(l => l.sku) });
    if (last) await window.copyPurchaseOrder(last.id);
  });

  attachPORetroBox(d);
  attachPOLineItc();

  const locEl = document.getElementById('po-location');
  const whEl = document.getElementById('po-warehouse');
  attachLinkTypeahead(locEl, 'Location');
  attachLinkTypeahead(whEl, 'Location');
  // Shipping starts as the billing store - the usual case - and stays the
  // user's to change; it is only filled while still empty.
  const commitBilling = () => {
    d.location = locEl.value.trim();
    if (d.location && !d.target_warehouse) { d.target_warehouse = d.location; whEl.value = d.location; }
    schedulePOPreview();
  };
  locEl.addEventListener('change', commitBilling);
  locEl.addEventListener('blur', commitBilling);
  const commitShipping = () => {
    if (whEl.value.trim() === d.target_warehouse) return;
    d.target_warehouse = whEl.value.trim();
    schedulePOPreview();
  };
  whEl.addEventListener('change', commitShipping);
  whEl.addEventListener('blur', commitShipping);

  document.getElementById('po-gst-mode').addEventListener('change', (e) => {
    d.gst_mode = e.target.value;
    schedulePOPreview();
  });
  [['po-disc-pct', 'order_discount_pct'], ['po-disc-amt', 'order_discount_amt']].forEach(([id, k]) => {
    document.getElementById(id)?.addEventListener('change', (e) => { d[k] = e.target.value.trim(); schedulePOPreview(); });
  });
  // Stage 130.10 (78.3 a): the date reminders and late receipts are judged by.
  document.getElementById('po-kind')?.addEventListener('change', (e) => { d.po_kind = e.target.value; });
  const contractEl = document.getElementById('po-contract');
  if (contractEl) {
    attachLinkTypeahead(contractEl, 'PurchaseContract');
    contractEl.addEventListener('change', () => { d.contract = contractEl.value.trim(); });
  }
  document.getElementById('po-expected')?.addEventListener('change', (e) => { d.expected_delivery_date = e.target.value; });
  bindPOTerms(d);
  mountChargeRows('po-charges', d.charges, (value) => { d.charges = value; });
  txnPopGroups(panel); // 410.1: terms, supply type and GSTIN open in popups

  // Stage 65.1 (the user: "my screen will be the create zone always"): one
  // entry row at the top; Add (or Enter) appends it to the list below, which
  // scrolls on its own while the header, totals and this row stay in view.
  // Stage 87 (the user: "It should ask attribute in PO itself"): the box takes
  // an item name or a SKU. A SKU adds one line; an item name opens its
  // attributes under the row (renderPOEntryAttrs) and Add makes the design.
  if (!d.entry) d.entry = newPOEntry();
  if (poDesign) { poDesign = null; d.entry.text = ''; } // not kept across a re-render
  const skuEl = document.getElementById('po-entry-sku');
  attachLinkTypeahead(skuEl, 'ItemName', { source: poEntrySearch, groupBy: '_group', onPick: pickPOEntry, noSetupHint: true });
  skuEl.value = d.entry.text || d.entry.sku || '';
  skuEl.addEventListener('input', () => {
    d.entry.text = skuEl.value;
    d.entry.sku = '';
    skuEl.title = '';
    if (poDesign) leavePODesignMode();
  });
  // Enter adds the line; an open menu takes Enter first (the picker stops it).
  // On an item name, Enter moves on to its purchase price (126.1).
  skuEl.addEventListener('keydown', (e) => {
    // Stage 126.1: a picked item name is a value, not text - Backspace or
    // Delete clears it to choose another.
    if (skuEl.readOnly && poDesign && (e.key === 'Backspace' || e.key === 'Delete')) { e.preventDefault(); clearPOItemName(); return; }
    if (e.key !== 'Enter') return;
    e.preventDefault();
    if (poDesign) podFocus(document.getElementById('po-entry-rate'));
    else addPOEntry();
  });
  ['qty', 'rate', 'mrp'].forEach(field => {
    const el = document.getElementById(`po-entry-${field}`);
    el.value = d.entry[field] || '';
    // With an item name open, these are every combination's defaults.
    // Stage 114.4 (the user: "If I type pp it should come from design"): a
    // price or MRP typed here goes to every variant row, as it is typed; a
    // row changed after that keeps its own.
    const commit = () => {
      d.entry[field] = el.value.trim();
      if (poDesign && poDesign[field] !== d.entry[field]) {
        poDesign[field] = d.entry[field];
        poDesign.vrows.forEach(r => { delete r[field]; });
        renderPOEntryAttrs();
      }
    };
    el.addEventListener('change', commit);
    el.addEventListener('blur', commit);
    if (field !== 'qty') el.addEventListener('input', () => { if (poDesign) commit(); });
    // Stage 126.1 (the user: "It should skip to pp and than mrp than hop to
    // variant section. enter should be hop"): on an item name Enter moves on;
    // Add (or Ctrl+D) adds. A SKU still adds on Enter.
    el.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      e.preventDefault();
      commit();
      if (!poDesign || !poDesign.itemName) addPOEntry();
      else if (field === 'rate') podFocus(document.getElementById('po-entry-mrp'));
      else podHopFrom(el);
    });
  });
  document.getElementById('po-entry-add').addEventListener('click', addPOEntry);
  document.getElementById('po-entry-upload').addEventListener('click', uploadPOLines);
  bindPODesignNumber();
  document.getElementById('po-create-btn').addEventListener('click', savePurchaseOrder);
  const cancelBtn = document.getElementById('po-cancel-edit');
  if (cancelBtn) cancelBtn.addEventListener('click', () => { poDraft = newPODraft(); poPreview = null; showPOPage('history'); });

  renderPOLines();
  renderPOAddresses();
  // Coming back to this page (from History, or from Edit store) re-reads the
  // stores, so a corrected address shows without retyping anything.
  // A new PO previews at once too, to learn the GST mode it starts on.
  // 488.4: the first preview runs at once and F5's copy waits for it, so the
  // GST treatment and place of supply are on the page from its first frame.
  if (!d.id || d.vendor || d.location || d.target_warehouse || d.lines.length) {
    clearTimeout(poPreviewTimer);
    globalThis.holdViewSwap?.(runPOPreview());
  }
}

// renderPOAddresses fills the line under Billing / Shipping address with the
// chosen store's address from the store master, and Edit store - which opens
// that store's page in Settings › Stores and comes back here once it is saved
// (the address is the store's, so it is corrected there, for every document
// that uses it).
function renderPOAddresses() {
  const d = poDraft;
  const fill = (elId, code, store, sameAsBilling) => {
    const el = document.getElementById(elId);
    if (!el) return;
    if (!code) { el.innerHTML = ''; return; }
    const s = store || {};
    const text = sameAsBilling ? 'Same as billing' : !store ? ''
      : [s.address, [s.city, s.pincode].filter(Boolean).join(' '), s.state, s.gstin ? `GSTIN ${s.gstin}` : '']
          .filter(Boolean).join(', ') || 'No address on this store yet';
    el.innerHTML = `<span></span>${canUpdateDoctype('Location') ? ` <a href="#" class="empty-state-link" ${actionAttrs('editPOStore', [code], { prevent: true })}>Edit store</a>` : ''}`;
    el.firstChild.textContent = text;
    el.title = sameAsBilling ? '' : text;
  };
  fill('po-bill-addr', d.location, poPreview && poPreview.bill_to);
  fill('po-ship-addr', d.target_warehouse, poPreview && poPreview.ship_to, !!d.location && d.target_warehouse === d.location);
}

// Item 301.5: the store's page in Settings › Stores (view-stores.js reads the
// hand-off once). Saving there, or Back to PO, returns to this draft.
window.editPOStore = function(code) {
  try { sessionStorage.setItem('erp-store-open', code); } catch (_) { openSetupDoctype('Location', code); return; }
  setActiveMenu('menu-stores');
  renderView('stores');
};

// poEntrySearch is the Add row's list: item names first (pick one to choose
// its attributes), then items by SKU / name. No match offers to create the
// item name, asking its Category, Product Type, HSN and GST once.
const PO_ENTRY_NAMES = 'Item names - choose colour, size...';
const PO_ENTRY_ITEMS = 'Items (SKU)';
async function poEntrySearch(q) {
  if (!q) return null;
  // Only the name / code (and an item's barcode) are matched - "a" finds the
  // names with an "a", not every row whose status reads "Active".
  const list = async (doctype, fields, limit) => {
    const res = await apiFetch(`/api/v1/doc/${doctype}?q=${encodeURIComponent(q)}&q_fields=${fields}&limit=${limit}`).catch(() => null);
    const rows = res && res.ok ? await res.json() : [];
    return Array.isArray(rows) ? rows : [];
  };
  const [names, items] = await Promise.all([list('ItemName', 'name,code', 5), list('Item', 'name,code,barcode,parent_product_code,family', 8)]);
  return [...names.map(doc => ({ ...doc, _group: PO_ENTRY_NAMES })), ...items.map(doc => ({ ...doc, _group: PO_ENTRY_ITEMS }))];
}

// pickPOEntry: an item opens nothing - Enter / Add puts it on the PO; an item
// name (or one just created from the list) opens its attributes.
// Stage 94.22: a plain SKU (not a design's combination) whose item name has
// attributes asked in the PO opens that item name's matrix instead - the
// colour / size are chosen, not skipped. A SKU with no item name has no
// matrix; it goes on as it is, with a hint how to order it in variants.
async function pickPOEntry(doc) {
  const skuEl = document.getElementById('po-entry-sku');
  if (!skuEl || !doc) return;
  const errEl = document.getElementById('po-entry-error');
  if (errEl) errEl.classList.add('hidden');
  if (doc._group === PO_ENTRY_ITEMS && !doc.family && !doc.parent_product_code) {
    if (doc.item_name) {
      const res = await apiFetch(`/api/v1/procurement/design-matrix?item_name=${encodeURIComponent(doc.item_name)}`).catch(() => null);
      const m = res && res.ok ? await res.json() : null;
      if (m && Array.isArray(m.attributes) && m.attributes.length) { enterPODesignMode(doc.item_name); return; }
    } else if (errEl) {
      errEl.textContent = `${doc.name || doc.code || doc.id} has no item name, so it has no colour / size to choose. To order it in variants, create its item name (Setup → Item Name) and pick that from the list.`;
      errEl.classList.remove('hidden');
    }
  }
  if (doc._group === PO_ENTRY_ITEMS) {
    if (poDesign) leavePODesignMode();
    poDraft.entry.sku = doc.code || doc.id;
    poDraft.entry.text = skuEl.value = doc.name || poDraft.entry.sku;
    skuEl.title = poDraft.entry.sku;
    return;
  }
  enterPODesignMode(doc.code || doc.id);
}

async function addPOEntry() {
  if (!poDesign) { await addPOEntryLine(); return; }
  await guardAgainstDoubleSubmit(document.getElementById('po-entry-add'), 'Adding...', createPODesign);
  syncPOEntryButton(); // the guard puts back the label it found
}

// addPOEntryLine moves the entry row into the PO's lines and clears it for the
// next item, keeping the cursor in the item box.
// Text that was typed, not picked, goes on only when it is an item's exact SKU
// or barcode (a scan + Enter) - a name nobody picked or created is refused.
let poEntryAsking = false;

// The rate a contract gives this item, or 0 (a blank price on a release PO takes it).
async function poContractRate(contract, sku) {
  if (!contract) return 0;
  const res = await apiFetch(`/api/v1/procurement/contract/${encodeURIComponent(contract)}/summary`);
  if (!res || !res.ok) return 0;
  const l = ((await res.json()).lines || []).find(x => x.sku === sku);
  return l ? Number(l.rate) || 0 : 0;
}

// The price a vendor agreement gives this line, or null. The preview saves nothing.
async function poAgreementPrice(d, line) {
  if (!d.vendor) return null;
  const res = await apiFetch('/api/v1/procurement/purchase-order/preview', {
    method: 'POST',
    body: JSON.stringify(poDraftPayload({ ...d, lines: [...d.lines, line] }))
  });
  if (!res || !res.ok) return null;
  const out = (await res.json()).lines || [];
  const p = out[out.length - 1];
  return p && p.sku === line.sku && Number(p.rate) > 0 ? p : null;
}

// Stage 85.E8 (77.14): lines from a file - Design Number, Combination, Qty,
// and (447.1) Purchase Price and MRP, as typed in the entry row. The shared
// Upload lines dialog lists every row it cannot use; the rest come onto the PO
// at the file's price, else at the vendor agreement's where one covers them
// (one preview for the lot), else with the price blank to fill in.
async function uploadPOLines() {
  const pickers = await loadViewModule('/view-pickers.js?v=1');
  pickers.openLineUpload({ title: 'Upload PO lines', template: 'purchase-order', design: true, prices: true, onRows: async (rows) => {
    const d = poDraft;
    const lines = rows.map(r => ({ sku: r.sku, qty: String(r.qty), rate: Number(r.rate) > 0 ? String(r.rate) : '', mrp: Number(r.mrp) > 0 ? String(r.mrp) : '' }));
    const unpriced = lines.filter(l => !l.rate);
    if (d.vendor && unpriced.length) {
      const res = await apiFetch('/api/v1/procurement/purchase-order/preview', {
        method: 'POST', body: JSON.stringify(poDraftPayload({ ...d, lines: [...d.lines, ...unpriced] }))
      });
      const out = res && res.ok ? ((await res.json()).lines || []).slice(-unpriced.length) : [];
      unpriced.forEach((l, i) => {
        const p = out[i];
        if (p && p.sku === l.sku && Number(p.rate) > 0) { l.rate = String(p.rate); l.agreement_rate = p.agreement_rate || ''; }
      });
    }
    d.lines.push(...lines);
    renderPOLines();
    schedulePOPreview();
  } });
}

async function addPOEntryLine() {
  const d = poDraft;
  const errEl = document.getElementById('po-entry-error');
  const el = id => document.getElementById(id);
  const typed = el('po-entry-sku').value.trim();
  const refuse = (msg) => {
    errEl.textContent = msg;
    errEl.classList.remove('hidden');
    el('po-entry-sku').focus();
  };
  if (!d.entry.sku && !typed) { refuse('Choose an item first.'); return; }
  const sku = d.entry.sku || await resolvePOEntrySKU(typed);
  if (!sku) {
    refuse(`"${typed}" is not an item. Choose one from the list, or pick + Create to add it.`);
    return;
  }
  const line = {
    sku,
    qty: el('po-entry-qty').value.trim() || '1',
    rate: el('po-entry-rate').value.trim(),
    mrp: el('po-entry-mrp').value.trim()
  };
  if (!(Number(line.qty) > 0)) {
    errEl.textContent = 'Quantity must be at least 1.';
    errEl.classList.remove('hidden');
    el('po-entry-qty').focus();
    return;
  }
  // Stage 114.7 (the user: "PP is mandatory"). Stage 148.6: a blank price takes
  // the vendor agreement's; the server says whether one covers this line.
  if (!(Number(line.rate) > 0)) {
    if (poEntryAsking) return;
    poEntryAsking = true;
    const agreed = await poAgreementPrice(d, line).finally(() => { poEntryAsking = false; });
    const contractRate = agreed ? 0 : await poContractRate(d.contract, line.sku);
    if (!agreed && !contractRate) {
      errEl.textContent = 'Enter the purchase price.';
      errEl.classList.remove('hidden');
      el('po-entry-rate').focus();
      return;
    }
    line.rate = agreed ? agreed.rate : contractRate;
    line.agreement_rate = agreed ? (agreed.agreement_rate || '') : '';
  }
  errEl.classList.add('hidden');
  d.lines.push(line);
  d.entry = newPOEntry();
  ['po-entry-sku', 'po-entry-rate', 'po-entry-mrp'].forEach(id => { el(id).value = ''; });
  el('po-entry-qty').value = d.entry.qty;
  renderPOLines();
  const added = document.querySelector(`[data-po-line="${d.lines.length - 1}"]`);
  if (added) {
    added.classList.add('po-line-just-added');
    setTimeout(() => added.classList.remove('po-line-just-added'), 1600);
  }
  schedulePOPreview();
  el('po-entry-sku').focus();
}

// resolvePOEntrySKU returns the code of the item whose SKU or barcode is
// exactly the typed text, or '' when none is.
async function resolvePOEntrySKU(text) {
  const res = await apiFetch(`/api/v1/doc/Item?q=${encodeURIComponent(text)}&q_fields=code,barcode&limit=20`).catch(() => null);
  const rows = res && res.ok ? await res.json() : [];
  if (!Array.isArray(rows)) return '';
  const same = (v) => String(v || '').toLowerCase() === text.toLowerCase();
  const hit = rows.find(r => (r.code || r.id) === text || r.barcode === text)
    || rows.find(r => same(r.code || r.id) || same(r.barcode));
  return hit ? (hit.code || hit.id) : '';
}

// poLineNotes (Stage 148.6 / 148.7): the rule used, the discounts, the
// commitment meter - all stated by the server, never worked out here.
function poLineNotes(p) {
  const t = (c, s) => (s ? `<div class="${c}">${escapeHTMLText(s)}</div>` : '');
  const meter = p.commit_qty > 0 ? `<progress class="po-meter" value="${Number(p.commit_used_qty) || 0}" max="${p.commit_qty}" title="${Number(p.commit_used_qty) || 0} of ${p.commit_qty}"></progress>`
    : p.commit_value > 0 ? `<progress class="po-meter" value="${Number(p.commit_used_value) || 0}" max="${p.commit_value}" title="${Number(p.commit_used_value) || 0} of ${p.commit_value}"></progress>` : '';
  // 273.3: the vendor's last rate (red above the setting) and a cheaper vendor's.
  return t('po-line-note', p.rule_note) + t('po-line-note', p.discount_note)
    + t(p.last_rate_alert ? 'po-line-error' : 'po-line-note', p.last_rate_note) + t('po-line-note', p.better_rate_note) + meter;
}

// poPackBox (Stage 148.35): packs and the price per pack, only for an item that
// has a purchase unit while inventory.pack_units is on. The server converts to
// pieces; the qty and rate boxes then show the converted figures.
function poPackBox(line, p) {
  const unit = p.pack_unit || p.pack_offer_unit || '';
  const factor = p.pack_factor || line.pack_factor || p.pack_offer_factor || 0;
  if (!unit || !factor) return '';
  const box = (f, ph, v) => `<input type="number" class="form-input num s-8573ba" data-po-field="${f}" min="0" step="any" placeholder="${ph}" value="${escapeHTMLText(v ?? '')}">`;
  return `<div class="po-line-note">${escapeHTMLText(unit)} ${box('pack_qty', '', line.pack_qty)} &times; ${escapeHTMLText(String(factor))}</div><div class="po-line-note">Per ${escapeHTMLText(unit)} ${box('pack_rate', '', line.pack_rate)}</div>`;
}

// renderPOLines redraws the line rows and reattaches their handlers.
//
// Full redraw rather than surgical row patching because a line's derived
// columns (HSN, GST %, tax) all change together when the preview comes back,
// and the row count is small enough - a PO with hundreds of lines is a CSV
// import, not something typed here.
let poLinesRebuilding = false;
// Stage 148.42: a GST credit column on each line, only when the server shows the field.
let poLineItcOn = false;
async function attachPOLineItc() {
  const on = await docHasField('Vendor', 'itc');
  if (on === poLineItcOn) return;
  poLineItcOn = on;
  renderPOLines();
}
function renderPOLines() {
  const body = document.getElementById('po-lines-body');
  if (!body) return;
  const d = poDraft;
  const previewLines = (poPreview && poPreview.lines) || [];
  // Stage 57 (SOP recording): a price preview can land while someone is
  // typing in a line, and this rebuilds every row - which destroyed the box
  // being typed in, cutting the text off mid-word. Keep the focused line
  // field's typed text, caret and focus across the rebuild.
  const focused = body.contains(document.activeElement) ? document.activeElement : null;
  const keep = focused && focused.matches('[data-po-field]') ? {
    line: focused.closest('[data-po-line]')?.getAttribute('data-po-line'),
    field: focused.getAttribute('data-po-field'),
    text: typedTextOf(focused),
    start: focused.selectionStart,
    end: focused.selectionEnd
  } : null;

  // The rebuild below removes the focused input, which fires its blur; that
  // blur must not commit, or it re-prices, re-renders and blurs again - a loop
  // that ran every few hundred ms while someone typed.
  // Stage 87: a column per attribute the lines carry (Colour, Size...), from
  // the preview - the same values the print shows.
  const attrCols = (poPreview && poPreview.attribute_columns) || [];
  const head = document.getElementById('po-lines-head');
  if (head) {
    head.innerHTML = `<th class="num s-387298">#</th>
      <th class="s-7d03ac">Item</th>
      <th class="s-465bfe">Design</th>
      <th class="s-7c07cd">Combination ID</th>
      ${attrCols.map(a => `<th class="s-581be4">${escapeHTMLText(a.label)}</th>`).join('')}
      <th class="num s-8573ba">Qty</th>
      <th class="num s-465bfe">Purchase Price</th>
      <th class="num s-8573ba">Disc %</th>
      <th class="num s-581be4">Disc</th>
      <th class="num s-ec6626">Free</th>
      <th class="num s-607468">MRP <span class="po-optional">optional</span></th>
      <th class="s-581be4">HSN</th>
      <th class="num s-ec6626">GST %</th>
      ${poLineItcOn ? '<th class="s-607468">GST credit</th>' : ''}
      <th class="num s-607468">Taxable</th>
      <th class="num s-db4cf1">Tax</th>
      <th class="num s-465bfe">Line Total</th>
      <th class="s-387298"></th>`;
  }

  poLinesRebuilding = true;
  // Stage 114.2 (the user's sample: an "Added designs" list): lines grouped
  // by design - a heading per design, its combinations under it; an item of
  // no design stands alone. Display order only: each row keeps its own index
  // (data-po-line), so editing and removing are unchanged.
  const cols = 16 + attrCols.length + (poLineItcOn ? 1 : 0);
  const groups = [];
  const byDesign = new Map();
  d.lines.forEach((l, i) => {
    const k = (previewLines[i] || {}).design || '';
    if (!k) { groups.push({ rows: [i] }); return; }
    if (!byDesign.has(k)) { const g = { design: k, rows: [] }; byDesign.set(k, g); groups.push(g); }
    byDesign.get(k).rows.push(i);
  });
  let sr = 0;
  const lineRow = (line, i, g) => {
    sr++;
    const p = previewLines[i] || {};
    const err = p.error ? `<div class="po-line-error">${escapeHTMLText(p.error)}</div>` : '';
    const derived = (v, suffix = '') => (v === undefined || v === null || v === '' ? '<span class="text-muted">&mdash;</span>' : escapeHTMLText(String(v)) + suffix);
    const first = !!(g && g.design && g.rows[0] === i);
    const cls = [p.error && 'po-line-flagged', first && 'po-design-first'].filter(Boolean).join(' ');
    const itemBox = `<input type="text" class="form-input" data-po-field="sku" value="${escapeHTMLText(line.sku)}" placeholder="Search item..." title="${escapeHTMLText(p.item_name || '')}">`;
    // 448.1: a design's first line carries a pencil that changes its item name.
    return `
      <tr data-po-line="${i}"${cls ? ` class="${cls}"` : ''}>
        <td class="po-derived num">${sr}</td>
        <td>
          ${first ? `<span class="po-item-cell">${itemBox}<button type="button" class="po-design-edit" data-po-item-name="${escapeHTMLText(g.design)}" title="Change the item name" aria-label="${escapeHTMLText(`Change the item name of design ${g.design}`)}">✎</button></span>` : itemBox}
          ${err}${poLineNotes(p)}${poPackBox(line, p)}
        </td>
        <td class="po-derived">${first ? designCell(g) : derived(p.design)}</td>
        <td class="po-derived">${derived(line.sku)}</td>
        ${attrCols.map(a => `<td class="po-derived">${derived((p.attributes || {})[a.code])}</td>`).join('')}
        <td><input type="number" class="form-input num" data-po-field="qty" min="1" step="1" value="${escapeHTMLText(line.qty)}"${line.pack_qty ? ' readonly' : ''}></td>
        <td><input type="number" class="form-input num" data-po-field="rate" min="0" step="0.01" value="${escapeHTMLText(line.pack_qty && line.pack_rate && line.rate !== '' ? Number(Number(line.rate).toFixed(4)) : line.rate)}"${line.pack_qty && line.pack_rate ? ' readonly' : ''}></td>
        <td><input type="number" class="form-input num" data-po-field="discount_pct" min="0" max="100" step="0.01" value="${escapeHTMLText(line.discount_pct)}"></td>
        <td><input type="number" class="form-input num" data-po-field="discount_amt" min="0" step="0.01" value="${escapeHTMLText(line.discount_amt)}"></td>
        <td class="po-derived num">${p.free_qty ? escapeHTMLText(String(p.free_qty)) : '<span class="text-muted">&mdash;</span>'}</td>
        <td><input type="number" class="form-input num" data-po-field="mrp" min="0" step="1" value="${escapeHTMLText(line.mrp)}" placeholder="&mdash;"></td>
        <td class="po-derived">${derived(p.hsn_code)}</td>
        <td class="po-derived num">${p.gst_rate ? escapeHTMLText(String(p.gst_rate)) + '%' : (p.tax_treatment && p.tax_treatment !== 'Taxable' ? escapeHTMLText(p.tax_treatment) : '<span class="text-muted">&mdash;</span>')}</td>
        ${poLineItcOn ? `<td><select class="form-input" data-po-field="itc" aria-label="GST credit"><option value=""></option>${['Eligible', 'Blocked'].map(v => `<option${line.itc === v ? ' selected' : ''}>${v}</option>`).join('')}</select></td>` : ''}
        <td class="po-derived num">${p.taxable ? formatMoney(p.taxable) : '<span class="text-muted">&mdash;</span>'}</td>
        <td class="po-derived num">${p.tax_amount ? formatMoney(p.tax_amount) : '<span class="text-muted">&mdash;</span>'}</td>
        <td class="po-derived num po-line-total">${p.line_total ? formatMoney(p.line_total) : '<span class="text-muted">&mdash;</span>'}</td>
        <td><button type="button" class="po-line-remove" data-po-remove="${i}" title="Remove this line" aria-label="Remove line ${sr}">&times;</button></td>
      </tr>
    `;
  };
  // 410.2 (the owner: "edit row can be pencil icon"): no heading row per
  // design - its first line carries a pencil that opens the design in the
  // entry row, and the design's count, qty and total are the pencil's tip.
  const designCell = g => {
    const ps = g.rows.map(i => previewLines[i] || {});
    const qty = g.rows.reduce((s, i) => s + (Number(d.lines[i].qty) || 0), 0);
    const total = ps.reduce((s, p) => s + (Number(p.line_total) || 0), 0);
    const tip = `Edit design ${g.design}: ${g.rows.length} combination${g.rows.length === 1 ? '' : 's'} · Qty ${qty}${total ? ` · ${formatMoney(total)}` : ''}`;
    return `<span class="po-design-cell">${escapeHTMLText(g.design)}<button type="button" class="po-design-edit" data-po-edit-design="${escapeHTMLText(g.design)}" title="${escapeHTMLText(tip)}" aria-label="${escapeHTMLText(`Edit design ${g.design}`)}">✎</button></span>`;
  };
  body.innerHTML = d.lines.length === 0
    ? `<tr><td colspan="${cols}" class="po-lines-empty">No items yet &mdash; type an item name or a SKU above.</td></tr>`
    : groups.map(g => g.rows.map(i => lineRow(d.lines[i], i, g)).join('')).join('');

  body.querySelectorAll('[data-po-line]').forEach(tr => {
    const i = Number(tr.getAttribute('data-po-line'));
    const skuInput = tr.querySelector('[data-po-field="sku"]');
    attachLinkTypeahead(skuInput, 'Item', { filters: { q_fields: 'name,code,barcode,parent_product_code,family' } }); // 147.2: the PO also by name
    tr.querySelectorAll('[data-po-field]').forEach(input => {
      const field = input.getAttribute('data-po-field');
      const commit = () => {
        if (poLinesRebuilding || !input.isConnected) return;
        const v = input.value.trim();
        if ((poDraft.lines[i][field] ?? '') === v) return;
        poDraft.lines[i][field] = v;
        schedulePOPreview();
      };
      input.addEventListener('change', commit);
      input.addEventListener('blur', commit);
    });
  });

  poLinesRebuilding = false;

  if (keep) {
    const again = body.querySelector(`[data-po-line="${keep.line}"] [data-po-field="${keep.field}"]`);
    if (again) {
      // Restore what is visibly typed, not the committed value: the user is
      // still mid-entry, and the typeahead searches from the visible text.
      const native = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
      if (typedTextOf(again) !== keep.text) {
        native.set.call(again, keep.text);
        again.dispatchEvent(new Event('input', { bubbles: true }));
      }
      again.focus();
      try { if (keep.start !== null) again.setSelectionRange(keep.start, keep.end); } catch (e) { /* number inputs have no caret */ }
    }
  }

  body.querySelectorAll('[data-po-edit-design]').forEach(btn => {
    btn.addEventListener('click', () => editPODesign(btn.getAttribute('data-po-edit-design')));
  });
  body.querySelectorAll('[data-po-item-name]').forEach(btn => {
    btn.addEventListener('click', () => changePODesignItemName(btn.getAttribute('data-po-item-name')));
  });

  body.querySelectorAll('[data-po-remove]').forEach(btn => {
    btn.addEventListener('click', () => {
      const i = Number(btn.getAttribute('data-po-remove'));
      poDraft.lines.splice(i, 1);
      renderPOLines();
      schedulePOPreview();
    });
  });

  renderPOTotals();
}

// ---------------------------------------------------------------------------
// Add by item name (Stage 62.5/62.6, reworked in Stage 65.4; in the Add row
// itself since Stage 87 - it was a panel behind "+ Add design" before)
//
// The user: "it should always ask item name and all attributes - parent and
// child. Parent = item name, HSN, tax; child = variant attributes, several
// per parent; once added it auto-creates the design id and combination id.
// HSN once defined for an item name is never asked again."
//
// Parent: an Item Name (Category + Product Type, Stage 65.3) picked in the
// Add row or created from its list; its HSN and GST are shown, not asked. Then a design
// number, typed: the item name's existing designs that START with what is
// typed are suggested in a fixed order, and when none match the list simply
// empties - a new number is a new design. Child: the org's attribute matrix
// (every Active ItemAttribute, the ERP's list) - one value picked is a design attribute,
// several make combinations - with a value, or a whole attribute, addable
// right here (saved to PIM). Add makes the design (ProductFamily, numbered
// Design/..., linked to the item name) and one Item per combination through
// the ordinary record API, adds them as PO lines, and keeps the item name for
// the next design number.
// ---------------------------------------------------------------------------
let poDesign = null;

function newPODesignState(matrix) {
  return {
    matrix, itemName: null, designs: [], designNumber: '', loaded: null,
    rate: '', mrp: '', qty: '1',
    // vrows: one per variant - its attribute values, and qty / rate / mrp
    // only where they differ from the Add row's.
    typed: {}, vrows: [{ values: {} }]
  };
}

// enterPODesignMode: an item name picked in the Add row. The row's qty /
// price / MRP become every combination's defaults.
async function enterPODesignMode(code) {
  await tradeDocsReady.catch(() => null); // styles
  // Stage 89: only the attributes asked in the PO, as the item name's type maps them.
  const res = await apiFetch(`/api/v1/procurement/design-matrix?item_name=${encodeURIComponent(code || '')}`);
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to load the product attributes.'); return; }
  const d = newPODesignState(await res.json());
  const e = poDraft.entry;
  // Qty is asked per variant only (114.4); each row starts at 1.
  d.qty = '1'; d.rate = e.rate || ''; d.mrp = e.mrp || '';
  d.before = { qty: e.qty, rate: e.rate, mrp: e.mrp };
  poDesign = d;
  await pickPOItemName(code);
}

// leavePODesignMode closes the attributes; the box keeps what is typed in it,
// and the row gets back its own qty / price / MRP - a design's price must not
// carry on to the next SKU.
function leavePODesignMode() {
  const before = poDesign && poDesign.before;
  poDesign = null;
  const skuEl = document.getElementById('po-entry-sku');
  if (skuEl) { skuEl.readOnly = false; skuEl.classList.remove('po-entry-picked'); }
  if (before) {
    ['qty', 'rate', 'mrp'].forEach(f => {
      poDraft.entry[f] = before[f] || (f === 'qty' ? '1' : '');
      const el = document.getElementById(`po-entry-${f}`);
      if (el) el.value = poDraft.entry[f];
    });
  }
  renderPOEntryAttrs();
}

// clearPOItemName empties the Add row's item name for the next one.
function clearPOItemName() {
  leavePODesignMode();
  poDraft.entry.text = '';
  poDraft.entry.sku = '';
  const skuEl = document.getElementById('po-entry-sku');
  if (skuEl) { skuEl.value = ''; skuEl.title = ''; skuEl.focus(); }
}

// The Enter path on an item name (Stage 126.1): Purchase price, MRP, then the
// variant cells in reading order, ending on Add. Design number is left out -
// it is clicked into only to type or paste a number.
const POD_HOP = '[data-pod-typed], [data-pod-cell], [data-pod-vrow]';
function podFocus(el) {
  if (!el) return;
  el.focus();
  if (el.tagName === 'INPUT') { try { el.select(); } catch (e) { /* not every input type selects */ } }
}
function podHopFrom(el) {
  const box = document.getElementById('po-entry-attrs');
  const list = box ? [...box.querySelectorAll(POD_HOP)] : [];
  const next = el && el.id === 'po-entry-mrp' ? list[0] : list[list.indexOf(el) + 1];
  podFocus(next || document.getElementById('po-entry-add'));
}

// vrowValue: a variant row's qty / price / MRP, else the design's (the Add
// row's). An emptied row value inherits too - it used to hide the design's
// price, so that row went on with none (114.4, 114.7).
const vrowValue = (d, r, f) => (r[f] !== undefined && r[f] !== null && r[f] !== '' ? r[f] : d[f]);

// poDesignValues: the distinct values the variant rows give an attribute.
function poDesignValues(d, code) {
  return [...new Set(d.vrows.map(r => r.values[code]).filter(Boolean))];
}

// poDesignAxes / poDesignAttributes split the rows' values into combination
// axes (2+ values across the rows) and design-level attributes (one value,
// the same on every row, or typed).
function poDesignAxes(d) {
  return d.matrix.attributes.filter(a => a.value_type === 'Select' && poDesignValues(d, a.code).length > 1);
}
function poDesignAttributes(d) {
  const out = {};
  d.matrix.attributes.forEach(a => {
    if (a.value_type === 'Select') {
      const vals = poDesignValues(d, a.code);
      if (vals.length === 1) out[a.code] = vals[0];
    } else if ((d.typed[a.code] || '').trim()) {
      out[a.code] = d.typed[a.code].trim();
    }
  });
  return out;
}

// poDesignCombinations is one combination per variant row, in row order, with
// its axis values and a stable key ("color:Red;size:M") used to spot a repeated
// row and to match an existing Item of a loaded design.
function poDesignCombinations(d) {
  const axes = poDesignAxes(d);
  return d.vrows.map(r => {
    const c = {};
    axes.forEach(a => { if (r.values[a.code]) c[a.code] = r.values[a.code]; });
    return { values: c, row: r, key: Object.keys(c).sort().map(k => `${k}:${c[k]}`).join(';') };
  });
}

// poDesignRowProblem: why the variant rows cannot be added yet, or ''.
function poDesignRowProblem(d) {
  for (const a of d.matrix.attributes.filter(x => x.value_type === 'Select')) {
    const filled = d.vrows.filter(r => r.values[a.code]).length;
    if (filled && filled < d.vrows.length) return `Choose ${a.label} on every row, or leave it empty on all of them.`;
  }
  const keys = poDesignCombinations(d).map(c => c.key);
  const dup = keys.find((k, i) => keys.indexOf(k) !== i);
  if (dup !== undefined) return `Two rows are the same variant${dup ? ` (${dup.replace(/;/g, ', ')})` : ''} - change one or remove it.`;
  return '';
}

// A combination's values are its own options over the design's attributes:
// a design made with one variant keeps its colour / size on the design, so
// its one combination has none of its own - and without the design's, a
// second colour added later (or on Edit, 126.3) made that first variant again
// under a new combination ID.
function poDesignExistingFor(d, values) {
  if (!d.loaded) return null;
  const want = Object.keys(values).sort().map(k => `${k.toLowerCase()}:${String(values[k]).toLowerCase()}`).join(';');
  const lower = m => Object.fromEntries(Object.entries(m || {}).map(([k, v]) => [k.toLowerCase(), v]));
  values = lower(values);
  return (d.loaded.combinations || []).find(c => {
    const o = { ...lower(d.loaded.attributes), ...lower(c.options) };
    const keys = Object.keys(o).filter(k => o[k] !== '' && Object.prototype.hasOwnProperty.call(values, k));
    const have = keys.sort().map(k => `${k.toLowerCase()}:${String(o[k]).toLowerCase()}`).join(';');
    return keys.length === Object.keys(values).length && have === want;
  }) || null;
}

// The design number a design is known by: the one the buyer typed, else its
// system code (designs made before Stage 65.4 have no typed number).
const poDesignLabel = f => (f.design_number || f.code || f.id || '');

// poDesignSuggestions: the item name's designs whose number starts with what
// is typed, in one fixed order - never re-sorted by the typing, and empty
// (not repopulated with something else) when nothing matches.
function poDesignSuggestions(d, typed) {
  const t = String(typed || '').trim().toLowerCase();
  return d.designs
    .filter(f => !t || poDesignLabel(f).toLowerCase().startsWith(t))
    .slice(0, 8);
}

async function pickPOItemName(code) {
  const d = poDesign;
  if (!d) return;
  if (!code) { leavePODesignMode(); return; }
  const res = await apiFetch(`/api/v1/doc/ItemName/${encodeURIComponent(code)}`);
  if (!res) return;
  if (!res.ok) { poDesign = null; await showApiError(res, 'Could not load that item name.'); return; }
  const doc = await res.json();
  const cat = doc.category ? await lookupLinkDoc('Category', doc.category).catch(() => null) : null;
  d.itemName = { code: doc.code || doc.id, name: doc.name || doc.code, hsn_code: doc.hsn_code || '', gst_rate: doc.gst_rate, category: (cat && cat.name) || doc.category || '' };
  const fRes = await apiFetch(`/api/v1/doc/ProductFamily?item_name=${encodeURIComponent(d.itemName.code)}&limit=500`);
  const fams = fRes && fRes.ok ? await fRes.json() : [];
  d.designs = (Array.isArray(fams) ? fams : []).slice().sort((a, b) => poDesignLabel(a).localeCompare(poDesignLabel(b), undefined, { numeric: true }));
  d.designNumber = '';
  d.loaded = null;
  if (poDesign !== d) return; // the box changed while this loaded
  // Stage 126.1 (the user: "Item name created it shoud not be open text. It
  // should be value"): the box holds the picked name, read-only, until it is
  // cleared; the cursor goes on to the purchase price.
  const skuEl = document.getElementById('po-entry-sku');
  if (skuEl) {
    skuEl.value = poDraft.entry.text = d.itemName.name;
    skuEl.readOnly = true;
    skuEl.classList.add('po-entry-picked');
    skuEl.title = `${d.itemName.name} - Backspace or Delete clears it to choose another`;
  }
  poDraft.entry.sku = '';
  renderPOEntryAttrs();
  const dnoEl = document.getElementById('pod-dno');
  if (dnoEl) dnoEl.value = '';
  podFocus(document.getElementById('po-entry-rate'));
}

// syncPOEntryButton: on an item name, Add says how many combinations it adds
// and is off while every one is removed.
function syncPOEntryButton() {
  const btn = document.getElementById('po-entry-add');
  if (!btn) return;
  const d = poDesign;
  const kept = d && d.itemName ? d.vrows.length : -1;
  const verb = d && d.editing ? 'Update' : 'Add';
  btn.textContent = kept > 1 ? `${verb} ${kept}` : verb;
  btn.disabled = kept === 0;
  btn.title = d && d.editing ? 'Put the changed design back on the PO (Enter)'
    : kept >= 0 ? 'Create the design and add its combinations to the PO (Enter)' : 'Add to the PO (Enter)';
}

// renderPOEntryAttrs draws the picked item name's attributes under the Add
// row: what the item name brings (HSN, GST), the design number's state, a chip
// per value, and - with more than one combination - each combination's qty /
// price / MRP. Nothing when no item name is picked.
function renderPOEntryAttrs() {
  const box = document.getElementById('po-entry-attrs');
  if (!box) return;
  const d = poDesign;
  const inm = d && d.itemName;
  box.classList.toggle('hidden', !inm);
  document.getElementById('po-entry-dno-group')?.classList.toggle('hidden', !inm);
  // Stage 114.4 (the user: "No qty in design only variant level").
  document.getElementById('po-entry-qty')?.closest('.form-group')?.classList.toggle('hidden', !!inm);
  syncPOEntryButton();
  if (!inm) { box.innerHTML = ''; return; }
  // Stage 94.28 (the user: "1 Parent row than varinat columns Variant row. I
  // will choose those matrix and fill"): the Add row is the parent; under it
  // one row per variant, a column per attribute, each value chosen in its cell.
  const selectAttrs = d.matrix.attributes.filter(a => a.value_type === 'Select');
  const otherAttrs = d.matrix.attributes.filter(a => a.value_type !== 'Select');
  const combos = poDesignCombinations(d);
  // Stage 81: a client whose attributes were set up from the library adds
  // values here, never a new attribute.
  const canAddAttr = canCreateDoctype('ItemAttribute') && !(d.matrix && d.matrix.attributes_closed);
  const canAddValue = canUpdateDoctype('ItemAttribute');
  const exact = d.designNumber.trim() && !d.loaded
    ? d.designs.find(f => poDesignLabel(f).toLowerCase() === d.designNumber.trim().toLowerCase()) : null;
  const dnoEl = document.getElementById('pod-dno');
  if (dnoEl) {
    dnoEl.readOnly = !!d.loaded;
    if (d.loaded) dnoEl.value = poDesignLabel(d.loaded);
  }
  const cell = (a, i) => {
    const v = d.vrows[i].values[a.code] || '';
    const opts = (a.options || []).slice();
    if (v && !opts.includes(v)) opts.push(v);
    return `<select class="form-input" data-pod-cell="${i}" data-pod-attr="${escapeHTMLText(a.code)}" aria-label="${escapeHTMLText(a.label)}">
      <option value="">&mdash;</option>
      ${opts.map(o => `<option value="${escapeHTMLText(o)}"${o === v ? ' selected' : ''}>${escapeHTMLText(o)}</option>`).join('')}
      ${canAddValue ? '<option value="__new">+ New value...</option>' : ''}
    </select>`;
  };
  const num = (i, field, step) => `<td><input type="number" class="form-input num" min="0" step="${step}" data-pod-vrow="${i}" data-pod-field="${field}" value="${escapeHTMLText(vrowValue(d, d.vrows[i], field))}"></td>`;
  box.innerHTML = `
    <div class="po-entry-attrs-head">
      <span><strong>${escapeHTMLText(inm.name)}</strong>${inm.category ? ` &middot; <span data-link-doctype="Category" data-link-ref="${escapeHTMLText(inm.category)}">${escapeHTMLText(inm.category)}</span>` : ''} &middot; HSN <strong>${escapeHTMLText(inm.hsn_code || '—')}</strong> &middot; GST <strong>${escapeHTMLText(String(inm.gst_rate ?? '—'))}%</strong></span>
      <span class="po-design-mode">${d.editing
        ? `Editing design <strong>${escapeHTMLText(poDesignLabel(d.loaded || { code: d.editing.design }))}</strong> on this PO &mdash; <b>Update</b> puts it back in place of its lines; a row with qty 0 comes off.`
        : d.loaded
        ? `Adding to design <strong>${escapeHTMLText(poDesignLabel(d.loaded))}</strong> (${escapeHTMLText(d.loaded.code)}) &mdash; its ${(d.loaded.combinations || []).length} existing combination(s) are listed. <button type="button" class="link-btn" id="pod-unload">Another design number</button>`
        : exact ? `Design <strong>${escapeHTMLText(poDesignLabel(exact))}</strong> exists &mdash; <button type="button" class="link-btn" id="pod-use-exact">load it</button>`
        : d.designNumber.trim() ? '<span class="badge badge-secondary">New design</span>'
        : `${d.designs.length} design(s) under this item name.`}</span>
      <button type="button" class="link-btn" id="pod-close">${d.editing ? 'Cancel edit' : 'Clear item name'}</button>
    </div>
    ${otherAttrs.length ? `<div class="po-design-row">${otherAttrs.map(a => `
      <div class="form-group"><label class="form-label">${escapeHTMLText(a.label)}</label><input type="${a.value_type === 'Number' ? 'number' : a.value_type === 'Date' ? 'date' : 'text'}" class="form-input s-7c07cd" data-pod-typed="${escapeHTMLText(a.code)}" value="${escapeHTMLText(d.typed[a.code] || '')}"></div>`).join('')}</div>` : ''}
    ${selectAttrs.length === 0 && otherAttrs.length === 0 ? `<p class="text-muted">No product attributes yet.</p>` : ''}
    <div class="table-wrapper">
      <table class="po-lines pod-variants">
        <thead><tr>${selectAttrs.map(a => `<th>${escapeHTMLText(a.label)}</th>`).join('')}${selectAttrs.length ? '' : '<th>Item</th>'}<th class="num s-581be4">Qty</th><th class="num s-465bfe">Purchase price</th><th class="num s-607468">MRP</th>${d.loaded ? '<th>Combination ID</th>' : ''}<th class="s-387298"></th></tr></thead>
        <tbody>
          ${d.vrows.map((r, i) => {
            const existing = d.loaded ? poDesignExistingFor(d, combos[i].values) : null;
            return `<tr>
              ${selectAttrs.map(a => `<td>${cell(a, i)}</td>`).join('')}${selectAttrs.length ? '' : `<td>${escapeHTMLText(inm.name)}</td>`}
              ${num(i, 'qty', 1)}${num(i, 'rate', 0.01)}${num(i, 'mrp', 0.01)}
              ${d.loaded ? `<td>${existing ? `<span class="badge badge-secondary" title="Already exists - reused">${escapeHTMLText(existing.sku)}</span>` : '<span class="text-muted">new</span>'}</td>` : ''}
              <td><button type="button" class="po-line-remove" data-pod-delrow="${i}" title="Remove this row" aria-label="Remove row">&times;</button></td>
            </tr>`;
          }).join('')}
        </tbody>
      </table>
    </div>
    <div class="pod-combos-head">
      <button type="button" class="btn btn-outline btn-sm" id="pod-add-row" title="Another variant - starts as a copy of the last row">+ Row</button>
      ${canAddAttr ? `<span class="pod-add-attr">
        <input type="text" class="form-input" id="pod-new-attr" placeholder="New attribute, e.g. Stone">
        <input type="text" class="form-input" id="pod-new-attr-value" placeholder="first value, e.g. Ruby">
        <button type="button" class="btn btn-outline btn-sm" id="pod-new-attr-add">+ Attribute</button>
      </span>` : ''}
    </div>
  `;

  document.getElementById('pod-close').addEventListener('click', clearPOItemName);
  const unload = document.getElementById('pod-unload');
  if (unload) unload.addEventListener('click', () => {
    d.loaded = null; d.designNumber = ''; d.vrows = [{ values: {} }];
    if (dnoEl) { dnoEl.readOnly = false; dnoEl.value = ''; }
    renderPOEntryAttrs();
    dnoEl?.focus();
  });
  const useExact = document.getElementById('pod-use-exact');
  if (useExact && exact) useExact.addEventListener('click', () => loadPODesign(exact.code || exact.id));
  // A changed row makes a refusal shown at Add stale.
  const clearErr = () => document.getElementById('po-entry-error')?.classList.add('hidden');
  const cellEl = (i, code) => box.querySelector(`[data-pod-cell="${i}"]${code ? `[data-pod-attr="${CSS.escape(code)}"]` : ''}`);
  const focusCell = (i, code) => cellEl(i, code)?.focus();
  // Stage 126.1 (the user: "Once item selcted it should hop. ... It is all
  // for all attribute color polish etc."): Enter moves on cell by cell and
  // ends on Add, and a value picked from a list moves on by itself. Arrow
  // keys on a closed list still step through its values in place.
  box.querySelectorAll(POD_HOP).forEach(input => input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); podHopFrom(input); return; }
    if (input.tagName === 'SELECT') input.dataset.podListPick = (e.key === ' ' || e.key === 'F4' || (e.altKey && /^Arrow(Up|Down)$/.test(e.key))) ? '1' : '';
  }));
  box.querySelectorAll('[data-pod-cell]').forEach(sel => sel.addEventListener('mousedown', () => { sel.dataset.podListPick = '1'; }));
  box.querySelectorAll('[data-pod-cell]').forEach(sel => sel.addEventListener('change', async () => {
    const i = Number(sel.getAttribute('data-pod-cell'));
    const code = sel.getAttribute('data-pod-attr');
    const hop = sel.dataset.podListPick === '1';
    const after = () => (hop ? podHopFrom(cellEl(i, code)) : focusCell(i, code));
    clearErr();
    if (sel.value === '__new') {
      const a = d.matrix.attributes.find(x => x.code === code) || { label: code };
      const v = await showCustomPrompt(`New ${a.label} value:`, '', `Add a ${a.label}`);
      if (v && String(v).trim()) { await addPODesignAttributeValue(code, '', v, i); after(); }
      else { renderPOEntryAttrs(); focusCell(i, code); }
      return;
    }
    if (sel.value) d.vrows[i].values[code] = sel.value; else delete d.vrows[i].values[code];
    renderPOEntryAttrs();
    after();
  }));
  // Stage 114.3 (the user: "Attribute is not working"): with a box empty the
  // button did nothing at all; it now says which box to fill.
  const newAttrBtn = document.getElementById('pod-new-attr-add');
  if (newAttrBtn) newAttrBtn.addEventListener('click', () => {
    const nameEl = document.getElementById('pod-new-attr');
    const valueEl = document.getElementById('pod-new-attr-value');
    const errEl = document.getElementById('po-entry-error');
    const name = nameEl.value.trim();
    const missing = !name ? [nameEl, 'Type the new attribute first, e.g. Stone, then its first value.']
      : !valueEl.value.trim() ? [valueEl, `Type a first value for ${name}, e.g. Ruby.`] : null;
    if (missing) { errEl.textContent = missing[1]; errEl.classList.remove('hidden'); missing[0].focus(); return; }
    errEl.classList.add('hidden');
    addPODesignAttributeValue('', name, valueEl.value);
  });
  box.querySelectorAll('[data-pod-typed]').forEach(input => input.addEventListener('input', () => {
    d.typed[input.getAttribute('data-pod-typed')] = input.value;
  }));
  box.querySelectorAll('[data-pod-vrow]').forEach(input => input.addEventListener('input', () => {
    d.vrows[Number(input.getAttribute('data-pod-vrow'))][input.getAttribute('data-pod-field')] = input.value;
  }));
  box.querySelectorAll('[data-pod-delrow]').forEach(btn => btn.addEventListener('click', () => {
    clearErr();
    d.vrows.splice(Number(btn.getAttribute('data-pod-delrow')), 1);
    if (!d.vrows.length) d.vrows.push({ values: {} }); // there is always a row to fill
    renderPOEntryAttrs();
  }));
  document.getElementById('pod-add-row').addEventListener('click', () => {
    clearErr();
    const last = d.vrows[d.vrows.length - 1];
    d.vrows.push({ values: { ...(last ? last.values : {}) } });
    renderPOEntryAttrs();
    focusCell(d.vrows.length - 1, selectAttrs[0] && selectAttrs[0].code);
  });
}

// bindPODesignNumber wires the Add row's design-number box once per render of
// the screen. Suggestions update in place while typing (no rebuild, so the
// caret never jumps); the state line follows on blur.
function bindPODesignNumber() {
  const dnoEl = document.getElementById('pod-dno');
  const suggestEl = document.getElementById('pod-dno-suggest');
  if (!dnoEl || !suggestEl) return;
  const paintSuggest = () => {
    const d = poDesign;
    if (!d || d.loaded) { suggestEl.classList.add('hidden'); return; }
    const list = poDesignSuggestions(d, dnoEl.value);
    suggestEl.innerHTML = list.map(f => `<button type="button" class="pod-suggest-item" data-pod-design="${escapeHTMLText(f.code || f.id)}"><strong>${escapeHTMLText(poDesignLabel(f))}</strong>${f.design_number ? ` <span class="text-muted">${escapeHTMLText(f.code || '')}</span>` : ''}</button>`).join('');
    suggestEl.classList.toggle('hidden', list.length === 0);
    suggestEl.querySelectorAll('[data-pod-design]').forEach(btn => btn.addEventListener('mousedown', (e) => {
      e.preventDefault();
      loadPODesign(btn.getAttribute('data-pod-design'));
    }));
  };
  dnoEl.addEventListener('input', () => { if (poDesign) { poDesign.designNumber = dnoEl.value; paintSuggest(); } });
  dnoEl.addEventListener('focus', paintSuggest);
  dnoEl.addEventListener('blur', () => setTimeout(() => { suggestEl.classList.add('hidden'); if (poDesign && !poDesign.loaded) renderPOEntryAttrs(); }, 150));
  // Enter moves on along the row (qty is per variant, so the price is next).
  dnoEl.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); podFocus(document.getElementById('po-entry-rate')); } });
}

// addPODesignAttributeValue saves a new value (or a new attribute with its
// first value) to PIM and sets it on variant row `row` - or, for a new
// attribute, on every row.
async function addPODesignAttributeValue(code, label, value, row) {
  const d = poDesign;
  if (!d) return;
  value = String(value || '').trim();
  label = String(label || '').trim();
  if (!value || (!code && !label)) return;
  const res = await apiFetch('/api/v1/procurement/design-attribute', { method: 'POST', body: JSON.stringify({ code, label, value, item_name: poDesign?.itemName?.code || '' }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Could not add the value.'); return; }
  const attr = await res.json();
  const i = d.matrix.attributes.findIndex(a => a.code === attr.code);
  if (i >= 0) d.matrix.attributes[i] = { ...d.matrix.attributes[i], options: attr.options };
  else d.matrix.attributes.unshift(attr);
  const picked = attr.options.find(o => o.toLowerCase() === value.toLowerCase()) || value;
  if (row != null && d.vrows[row]) d.vrows[row].values[attr.code] = picked;
  else d.vrows.forEach(r => { if (!r.values[attr.code]) r.values[attr.code] = picked; });
  renderPOEntryAttrs();
}

// loadPODesign: an existing design number always takes that same design; its
// attributes and existing combinations come back, and any value picked beyond
// them becomes a new combination.
async function loadPODesign(code) {
  const d = poDesign;
  if (!d || !code) return;
  const res = await apiFetch(`/api/v1/procurement/design/${encodeURIComponent(code)}`);
  if (!res) return;
  if (!res.ok) { await showApiError(res, `Design ${code} was not found.`); return; }
  const design = await res.json();
  const listed = d.designs.find(f => (f.code || f.id) === design.code);
  design.design_number = listed ? listed.design_number : '';
  applyLoadedDesign(d, design);
  // The design's own price / MRP fill the row where it is still empty.
  ['rate', 'mrp'].forEach(f => {
    const el = document.getElementById(`po-entry-${f}`);
    if (el && !el.value && d[f]) el.value = poDraft.entry[f] = d[f];
  });
  renderPOEntryAttrs();
}

// 448.1 (the owner: "Edit of item name not happening if did mistake. i have
// to delete. Do necessary to edit there it self"): the pencil beside a
// design's first item changes its item name. A design this PO made
// (poDraft.made) is renamed in place: it and its combinations take the new
// name, HSN, GST and category, and the lines stay as they are. Any other
// design may be on other records, so it is not touched: it opens in the entry
// row under the new name (editPODesign), and Add makes a new design there.
async function changePODesignItemName(design) {
  const fam = await lookupLinkDoc('ProductFamily', design);
  if (!fam || !fam.item_name) {
    showToast(`Design ${design} has no item name - change its lines instead.`, { variant: 'warning' });
    return;
  }
  const inm = await askPOItemName();
  const code = inm ? (inm.code || inm.id) : '';
  if (!code || code === fam.item_name) return;
  const hsn = String(inm.hsn_code || '').trim();
  const gst = Number(inm.gst_rate);
  if (!hsn || inm.gst_rate === '' || inm.gst_rate == null || isNaN(gst)) {
    await showCustomAlert(`${inm.name} has no HSN / GST yet - open it under Setup and fill them in once; every design under it then uses them.`, 'Change item name');
    return;
  }
  const famId = fam.id || fam.code;
  if (!(poDraft.made || []).some(c => c && [fam.id, fam.code, design].includes(c))) {
    await editPODesign(design, code);
    return;
  }
  const old = await lookupLinkDoc('ItemName', fam.item_name);
  const oldName = String((old && old.name) || '');
  const famName = String(fam.name || '');
  const name = oldName && famName.startsWith(oldName) ? inm.name + famName.slice(oldName.length) : inm.name;
  const res = await apiFetch(`/api/v1/doc/ProductFamily/${encodeURIComponent(famId)}`, {
    method: 'POST', body: JSON.stringify({ item_name: code, name, hsn_code: hsn, gst_rate: gst })
  });
  if (!res) return;
  if (!res.ok) { await showApiError(res, `Design ${design} could not be renamed.`, 'Change item name'); return; }
  const dRes = await apiFetch(`/api/v1/procurement/design/${encodeURIComponent(fam.code || famId)}`);
  const combos = dRes && dRes.ok ? ((await dRes.json()).combinations || []) : [];
  const failed = [];
  for (const c of combos) {
    const r = await apiFetch(`/api/v1/doc/Item/${encodeURIComponent(c.sku)}`, {
      method: 'POST', body: JSON.stringify({ name: inm.name, category: inm.category || undefined, hsn_code: hsn, gst_rate: gst })
    });
    if (!r || !r.ok) failed.push(c.sku);
  }
  // The names shown come from the lookup cache (app.js): drop the old ones.
  if (typeof linkDocCache !== 'undefined') {
    [design, fam.id, fam.code].forEach(k => linkDocCache.delete(`ProductFamily|${k}`));
    combos.forEach(c => linkDocCache.delete(`Item|${c.sku}`));
  }
  renderPOLines();
  schedulePOPreview();
  if (failed.length) showToast(`Design ${design} is now ${inm.name}, but ${failed.join(', ')} kept the old name - try again.`, { variant: 'warning' });
  else showToast(`Design ${design} is now ${inm.name}.`, { variant: 'success' });
}

// askPOItemName: the item name to change to, picked from the list or created
// there (+ Create); null when the dialog is closed.
function askPOItemName() {
  return new Promise(resolve => {
    document.getElementById('po-item-name-dialog')?.remove();
    const overlay = document.createElement('div');
    overlay.className = 'modal-overlay open';
    overlay.id = 'po-item-name-dialog';
    overlay.innerHTML = `
      <div class="modal-container s-6a9c85" role="dialog" aria-modal="true" aria-labelledby="po-item-name-title">
        <div class="modal-header"><h3 class="modal-title" id="po-item-name-title">Change item name</h3>
          <button type="button" class="modal-close" aria-label="Close dialog" data-pin-close>
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
          </button></div>
        <div class="modal-body">
          <div class="form-group"><label class="form-label" for="po-item-name-new">Item name</label>
            <input type="text" id="po-item-name-new" class="form-input" autocomplete="off" placeholder="Pick or create the right one"></div>
        </div>
        <div class="modal-footer"><button type="button" class="btn btn-outline" data-pin-close>Cancel</button>
          <button type="button" class="btn btn-primary" data-pin-ok disabled>Change</button></div>
      </div>`;
    document.body.appendChild(overlay);
    let picked = null;
    const done = (v) => { overlay.remove(); resolve(v); };
    const input = overlay.querySelector('#po-item-name-new');
    const ok = overlay.querySelector('[data-pin-ok]');
    overlay.querySelectorAll('[data-pin-close]').forEach(b => b.addEventListener('click', () => done(null)));
    overlay.addEventListener('keydown', e => { if (e.key === 'Escape') done(null); });
    attachLinkTypeahead(input, 'ItemName', {
      noSetupHint: true,
      onPick: (doc) => { picked = doc; input.value = doc.name || doc.code || doc.id; ok.disabled = false; },
      // + Create opens the item name's own form: this dialog steps aside meanwhile.
      onCreate: (typed) => { overlay.hidden = true; return Promise.resolve(openQuickCreate('ItemName', typed)).finally(() => { overlay.hidden = false; }); },
    });
    input.addEventListener('input', () => { picked = null; ok.disabled = true; });
    ok.addEventListener('click', () => done(picked));
    input.focus();
  });
}

// editPODesign: Stage 126.3 (the user: "Need a edit button once created
// item"). A design already on the PO opens again in the Add row - its item
// name, the design loaded, one variant row per combination on this PO with
// that line's qty / price / MRP. Update puts the rows back where those lines
// were (a new colour or size is a new combination); Cancel edit leaves the
// lines as they were.
// 448.1: with renameTo (another item name) the design opens under that name
// with no design loaded, so Add makes a new design there and its combinations,
// and puts them where the old lines were - the old design is left as it is.
async function editPODesign(design, renameTo = '') {
  const previewLines = (poPreview && poPreview.lines) || [];
  const lines = poDraft.lines.filter((l, i) => (previewLines[i] || {}).design === design);
  if (!lines.length) return;
  if (poDesign && poDesign.itemName && !(await showCustomConfirm(`${poDesign.itemName.name} is open in the entry row and has not been added. Leave it and edit design ${design}?`, 'Edit design'))) return;
  const fam = await lookupLinkDoc('ProductFamily', design);
  if (!fam || !fam.item_name) {
    showToast(`Design ${design} has no item name, so it cannot open in the entry row - change its qty and prices in the lines.`, { variant: 'warning' });
    return;
  }
  await enterPODesignMode(renameTo || fam.item_name);
  const d = poDesign;
  if (!d || !d.itemName) return;
  await loadPODesign(fam.code || fam.id || design);
  if (poDesign !== d || !d.loaded) return;
  // applyLoadedDesign made one row per existing combination, in order; keep
  // the ones on this PO (a combination listed twice becomes one row).
  const combos = d.loaded.combinations || [];
  const rows = [];
  const skus = [];
  lines.forEach(l => {
    const k = combos.findIndex(c => c.sku === l.sku);
    if (k < 0 || !d.vrows[k]) return;
    const seen = skus.indexOf(l.sku);
    if (seen >= 0) { rows[seen].qty = String((Number(rows[seen].qty) || 0) + (Number(l.qty) || 0)); return; }
    skus.push(l.sku);
    rows.push({ values: { ...d.vrows[k].values }, qty: l.qty, rate: l.rate, mrp: l.mrp });
  });
  if (!rows.length) {
    clearPOItemName();
    showToast(`Design ${design}'s lines are not among its combinations - change them in the lines.`, { variant: 'warning' });
    return;
  }
  d.vrows = rows;
  d.editing = { design, skus };
  if (renameTo) { d.loaded = null; d.designNumber = ''; } // 448.1: a new design, numbered on Add
  // The row's price and MRP start as the first line's; each row keeps its own.
  ['rate', 'mrp'].forEach(f => {
    d[f] = rows[0][f] || '';
    poDraft.entry[f] = d[f];
    const el = document.getElementById(`po-entry-${f}`);
    if (el) el.value = d[f];
  });
  renderPOEntryAttrs();
  document.getElementById('po-entry')?.scrollIntoView({ block: 'nearest' });
  podFocus(document.getElementById('po-entry-rate'));
}

function applyLoadedDesign(d, design) {
  d.loaded = design;
  d.designNumber = poDesignLabel(design);
  if (design.purchase_rate && !d.rate) d.rate = String(design.purchase_rate);
  if (design.mrp && !d.mrp) d.mrp = String(design.mrp);
  const attrs = design.attributes || {};
  const byLower = {};
  d.matrix.attributes.forEach(a => { byLower[a.code.toLowerCase()] = a; });
  const opt = (a, v) => (a.options || []).find(o => o.toLowerCase() === String(v).toLowerCase()) || v;
  const base = {};
  Object.keys(attrs).forEach(k => {
    const a = byLower[k.toLowerCase()];
    if (!a || !attrs[k]) return;
    if (a.value_type === 'Select') base[a.code] = opt(a, attrs[k]);
    else d.typed[a.code] = attrs[k];
  });
  // One row per existing combination (marked with its combination ID); new
  // variants are added as rows next to them.
  const rows = (design.combinations || []).map(c => {
    const values = { ...base };
    Object.keys(c.options || {}).forEach(k => {
      const a = byLower[k.toLowerCase()];
      if (a && a.value_type === 'Select' && c.options[k]) values[a.code] = opt(a, c.options[k]);
    });
    return { values };
  });
  d.vrows = rows.length ? rows : [{ values: base }];
}

// Stage 148.6: what the vendor's agreement prices the grid's rows at, or why not.
// Their items may not exist yet, so a new row goes by design and category.
async function poDesignAgreementPrices(d, kept, designCode) {
  const res = await apiFetch('/api/v1/procurement/purchase-order/preview', { method: 'POST', body: JSON.stringify({
    ...poDraftPayload(d.editing ? { ...poDraft, lines: poDraft.lines.filter(l => !d.editing.skus.includes(l.sku)) } : poDraft),
    design_rows: kept.map(c => ({ sku: poDesignExistingFor(d, c.values)?.sku || '', design: designCode, category: d.itemName.category || '', qty: Number(vrowValue(d, c.row, 'qty')) || 1 }))
  }) });
  return res && res.ok ? (await res.json()).design_rows || [] : [];
}

async function createPODesign() {
  const d = poDesign;
  if (!d) return;
  const errEl = document.getElementById('po-entry-error');
  const fail = (msg) => { errEl.textContent = msg; errEl.classList.remove('hidden'); };
  errEl.classList.add('hidden');
  const inm = d.itemName;
  if (!inm) return fail('Pick the item name first.');
  if (!poDraft.vendor) {
    document.getElementById('po-vendor')?.focus();
    return fail('Pick the vendor first - a new design is recorded as bought from this PO\'s vendor.');
  }
  const hsn = String(inm.hsn_code || '').trim();
  const gst = Number(inm.gst_rate);
  if (!hsn || inm.gst_rate === '' || inm.gst_rate == null || isNaN(gst)) {
    return fail(`${inm.name} has no HSN / GST yet - open it under Setup and fill them in once; every design under it then uses them.`);
  }
  const problem = poDesignRowProblem(d);
  if (problem) return fail(problem);
  const kept = poDesignCombinations(d);
  const attrs = poDesignAttributes(d);
  const attrString = Object.keys(attrs).sort().map(k => `${k}:${attrs[k]}`).join(';');
  const typedNo = d.designNumber.trim();

  // 1. The design: the loaded one, an existing one with this number, a
  // matching one (Reuse mode, no number typed), or a new one.
  if (!d.loaded && typedNo) {
    const same = d.designs.find(f => poDesignLabel(f).toLowerCase() === typedNo.toLowerCase());
    if (same) {
      await loadPODesign(same.code || same.id);
      return fail(`Design ${typedNo} already exists, so it was loaded - check its combinations, then Add again.`);
    }
  }
  let designCode = d.loaded ? d.loaded.code : '';
  if (!designCode && !typedNo && d.matrix.design_number_mode === 'match') {
    const mRes = await apiFetch('/api/v1/procurement/design/match', { method: 'POST', body: JSON.stringify({ name: inm.name, vendor: poDraft.vendor || '', attributes: attrs }) });
    if (mRes && mRes.ok) {
      const m = await mRes.json();
      if (m.code) {
        const gRes = await apiFetch(`/api/v1/procurement/design/${encodeURIComponent(m.code)}`);
        if (gRes && gRes.ok) { d.loaded = await gRes.json(); designCode = d.loaded.code; }
      }
    }
  }
  // Stage 114.7: every combination needs a purchase price before anything is created.
  // Stage 148.6: a blank one takes the vendor agreement's, as a plain line does.
  const agreed = new Map();
  const typedRate = c => Number(vrowValue(d, c.row, 'rate')) > 0;
  if (!kept.every(typedRate)) {
    const answers = await poDesignAgreementPrices(d, kept, designCode);
    for (let i = 0; i < kept.length; i++) {
      if (typedRate(kept[i])) continue;
      const a = answers[i] || {};
      if (!(Number(a.rate) > 0)) {
        document.getElementById('po-entry-rate')?.focus();
        if (a.note) return fail(`${kept.length > 1 ? `Row ${i + 1}: ` : ''}${a.note} - enter the purchase price.`);
        return fail(kept.length > 1 ? `Row ${i + 1} has no purchase price - type it in Purchase price above for every row, or in that row.` : 'Enter the purchase price.');
      }
      agreed.set(kept[i], Number(a.rate));
    }
  }
  let designName = d.loaded ? (d.loaded.name || inm.name) : (typedNo ? `${inm.name} ${typedNo}` : inm.name);
  if (!designCode) {
    const fRes = await apiFetch('/api/v1/doc/ProductFamily', {
      method: 'POST',
      body: JSON.stringify({
        name: designName, status: 'Active', item_name: inm.code, design_number: typedNo || undefined,
        description: attrString ? `Design attributes: ${attrString}` : undefined,
        design_attributes: attrString || undefined, vendor: poDraft.vendor || undefined, hsn_code: hsn,
        gst_rate: gst, mrp: d.mrp === '' ? undefined : Number(d.mrp), purchase_rate: d.rate === '' ? undefined : Number(d.rate)
      })
    });
    if (!fRes) return;
    if (!fRes.ok) return fail(await getErrorMessage(fRes, 'Could not create the design.'));
    const created = await fRes.json();
    designCode = created.id;
    poDraft.made = [...(poDraft.made || []), designCode]; // 448.1: this PO's own, so its item name may be changed in place
    d.designs.push({ code: designCode, id: designCode, design_number: typedNo, name: designName });
    d.designs.sort((a, b) => poDesignLabel(a).localeCompare(poDesignLabel(b), undefined, { numeric: true }));
  }

  // 2. One Item per combination (an existing one is reused, not duplicated).
  const added = [];
  const failures = [];
  for (const c of kept) {
    const row = c.row;
    const qty = Number(vrowValue(d, row, 'qty')) || 0;
    const rate = Number(vrowValue(d, row, 'rate')) || agreed.get(c) || 0;
    const mrpRaw = vrowValue(d, row, 'mrp');
    const existing = poDesignExistingFor(d, c.values);
    let sku = existing ? existing.sku : '';
    if (!sku) {
      // 199.1: named by its item name; the values are its attributes.
      const iRes = await apiFetch('/api/v1/doc/Item', {
        method: 'POST',
        body: JSON.stringify({
          name: inm.name || designName,
          family: designCode, parent_product_code: designCode,
          variant_option_values: c.key || undefined,
          category: inm.category || undefined,
          hsn_code: hsn, gst_rate: gst,
          mrp: mrpRaw === '' || mrpRaw == null ? undefined : Number(mrpRaw),
          standard_cost: rate || undefined
        })
      });
      if (!iRes) return;
      if (!iRes.ok) { failures.push(`${c.key || designName}: ${await getErrorMessage(iRes, 'could not be created')}`); continue; }
      sku = (await iRes.json()).id;
    }
    if (qty > 0) added.push({ sku, qty: String(qty), rate: rate ? String(rate) : '', mrp: mrpRaw === '' || mrpRaw == null ? '' : String(mrpRaw), ...(agreed.has(c) ? { agreement_rate: String(rate) } : {}) });
  }

  // 3. Onto the PO - an edited design back in place of its old lines (126.3).
  if (d.editing) {
    const gone = new Set(d.editing.skus);
    const at = poDraft.lines.findIndex(l => gone.has(l.sku));
    poDraft.lines = poDraft.lines.filter(l => !gone.has(l.sku));
    poDraft.lines.splice(at < 0 ? poDraft.lines.length : at, 0, ...added);
  } else {
    poDraft.lines.push(...added);
  }
  renderPOLines();
  schedulePOPreview();
  const label = typedNo || designCode;
  if (failures.length) {
    fail(`Design ${label}: ${added.length} combination(s) added; ${failures.length} could not be created - ${failures.join('; ')}`);
    if (d.editing) d.editing.skus = added.map(l => l.sku); // already put back; a retry replaces these
    return;
  }
  showToast(`Design ${label}: ${added.length} combination(s) ${d.editing ? 'updated on' : 'added to'} the PO.`, { variant: 'success' });
  // A clean slate for the next item (user, 94.27): the item name, its
  // attributes and the row's qty / price / MRP are all cleared.
  leavePODesignMode();
  poDraft.entry = newPOEntry();
  const el = id => document.getElementById(id);
  ['po-entry-sku', 'po-entry-rate', 'po-entry-mrp'].forEach(id => { if (el(id)) el(id).value = ''; });
  if (el('po-entry-qty')) el('po-entry-qty').value = poDraft.entry.qty;
  if (el('po-entry-sku')) { el('po-entry-sku').title = ''; el('po-entry-sku').focus(); }
  syncPOEntryButton();
}

// schedulePOPreview debounces the pricing call. 250ms is long enough that
// typing a 6-digit price is one request rather than six, and short enough
// that the totals land before the eye moves to them.
function schedulePOPreview() {
  clearTimeout(poPreviewTimer);
  poPreviewTimer = setTimeout(runPOPreview, 250);
}

async function runPOPreview() {
  const d = poDraft;
  if (!d) return;
  const res = await apiFetch('/api/v1/procurement/purchase-order/preview', {
    method: 'POST',
    // 273.3: the PO being edited is not its own last rate.
    body: JSON.stringify({ ...poDraftPayload(d), last_rate_exclude: d.id || '' })
  });
  if (!res) return;
  if (!res.ok) {
    // A preview failure is never fatal - the maker can still save and get the
    // authoritative error from the save path. Showing the derived columns as
    // blank is the honest outcome.
    poPreview = null;
    renderPOLines();
    return;
  }
  poPreview = await res.json();
  // Stage 148.6: a blank price takes the vendor agreement's; a typed one stays.
  (poPreview.lines || []).forEach((p, i) => {
    const l = d.lines[i];
    if (l && p.sku === l.sku && l.pack_qty && p.pack_factor) { // Stage 148.35: the pieces and the price a piece
      l.qty = p.qty; l.pack_factor = p.pack_factor; l.pack_unit = p.pack_unit || '';
      if (l.pack_rate) l.rate = p.rate;
    }
    if (!l || !p.rate || p.sku !== l.sku) return;
    if (l.rate === '' || l.rate == null || (l.agreement_rate && Number(l.rate) === Number(l.agreement_rate))) {
      l.rate = p.rate;
      l.agreement_rate = p.agreement_rate || '';
    }
  });
  // Stage 110.2: a new PO starts on the tenant's default (Inclusive unless an
  // admin chose Exclusive), shown and saved as that choice.
  const modeSel = document.getElementById('po-gst-mode');
  if (!d.id && !d.gst_mode && poPreview.default_gst_mode) {
    d.gst_mode = poPreview.default_gst_mode;
    if (modeSel) modeSel.value = d.gst_mode;
    if (poPreview.gst_mode !== d.gst_mode) { schedulePOPreview(); return; }
  }
  // An older PO saved on '' is resolved by the server; reflect what it
  // chose so the select stops saying "Tenant default" without saying which.
  if (modeSel && !d.gst_mode && poPreview.gst_mode) {
    const opt = modeSel.querySelector('option[value=""]');
    if (opt) opt.textContent = `Tenant default (${poPreview.gst_mode})`;
  }
  renderPOLines();
  renderPOSupplyBanner();
  renderPOAddresses();
}

// poDraftPayload is the one place the draft becomes an API body, so the
// preview call and the save call cannot drift into sending different shapes.
function poDraftPayload(d) {
  const lines = d.lines
    .filter(l => l.sku || l.qty || l.rate)
    .map(l => ({
      sku: l.sku || '',
      qty: Number(l.qty) || 0,
      rate: Number(l.rate) || 0,
      ...(l.mrp !== '' && l.mrp != null ? { mrp: Number(l.mrp) || 0 } : {}),
      ...(Number(l.discount_pct) > 0 ? { discount_pct: Number(l.discount_pct) } : {}),
      ...(Number(l.discount_amt) > 0 ? { discount_amt: Number(l.discount_amt) } : {}),
      ...(l.agreement_rate ? { agreement_rate: Number(l.agreement_rate) } : {}),
      ...(l.price_locked ? { price_locked: true } : {}),
      ...(l.itc ? { itc: l.itc } : {}),
      ...(Number(l.pack_qty) > 0 ? { pack_qty: Number(l.pack_qty), ...(l.pack_rate !== '' && l.pack_rate != null ? { pack_rate: Number(l.pack_rate) } : {}), ...(l.pack_factor ? { pack_factor: Number(l.pack_factor), pack_unit: l.pack_unit || '' } : {}) } : {})
    }));
  return {
    vendor: d.vendor,
    vendor_id: d.vendor,
    target_warehouse: d.target_warehouse,
    location: d.location,
    items: JSON.stringify(lines),
    ...(Number(d.order_discount_pct) > 0 ? { order_discount_pct: Number(d.order_discount_pct) } : {}),
    ...(Number(d.order_discount_amt) > 0 ? { order_discount_amt: Number(d.order_discount_amt) } : {}),
    ...(d.charges ? { charges: d.charges } : {}),
    gst_mode: d.gst_mode,
    expected_delivery_date: d.expected_delivery_date || '',
    ...((d.po_kind || d.id) ? { po_kind: d.po_kind || 'Goods' } : {}),
    ...((d.contract || d.id) ? { contract: d.contract || '' } : {}),
    ...(d.retro_grn_id ? { retro_grn_id: d.retro_grn_id } : {}), // Stage 148.38
    // Stage 130.16 (74.3.2): the commercial terms.
    // 49.5.6b: no interstate / override - the server derives the supply type.
    ...Object.fromEntries(PO_TERM_KEYS.map(k => [k, d[k] || '']))
  };
}

// renderPOSupplyBanner shows what the two addresses decided. This is the
// visible half of "interstate is worked out from the addresses": if it cannot
// be worked out, the banner says exactly which master is missing a GSTIN
// rather than silently defaulting to intra-state. 49.5.6b: no override.
function renderPOSupplyBanner() {
  const el = document.getElementById('po-supply-banner');
  if (!el) return;
  const pos = poPreview && poPreview.place_of_supply;
  const d = poDraft;

  if (!pos || (!pos.derived && !d.vendor && !d.location)) {
    el.className = 'po-supply-banner po-supply-idle';
    el.innerHTML = `<span>Supply type: pick a vendor and billing address.</span>`;
    poSupplyChip('');
    return;
  }

  if (!pos.derived) {
    renderPOStateAsks(el, pos);
    return;
  }
  const kind = pos.interstate ? 'Inter-state' : 'Intra-state';
  const tax = pos.interstate ? 'IGST' : 'CGST + SGST';
  el.className = 'po-supply-banner po-supply-ok';
  el.innerHTML = `<span><strong>${kind} (${tax})</strong> &mdash; vendor in ${escapeHTMLText(pos.vendor_state_label || '?')}, billing address in ${escapeHTMLText(pos.buyer_state_label || '?')}.</span>`;
  poSupplyChip(`${kind} · ${tax}`, 'ok');
}

// poSupplyChip (410.2): the supply type is a chip in the bar, not a
// full-width banner; it opens the full sentence, or the state asks, in a popup.
function poSupplyChip(text, tone) {
  const pop = document.getElementById('po-supply-pop');
  const chip = document.getElementById('po-supply-chip');
  if (!pop || !chip) return;
  if (!text) pop.open = false;
  pop.hidden = !text;
  chip.textContent = text;
  pop.classList.toggle('txn-pop-ok', tone === 'ok');
  pop.classList.toggle('txn-pop-warn', tone === 'warn');
}

// renderPOStateAsks: the supply type could not be worked out. Stage 126.2
// (the user: "It should ask vendor state is missing as config to set up and
// save don't show interstate can't decide"): no Inter-state tick to guess
// with - the vendor or billing store with no state is asked for it, the state
// is saved on that record, and the supply type is worked out again.
function renderPOStateAsks(el, pos) {
  const d = poDraft;
  const asks = [];
  if (d.vendor && !pos.vendor_state_code) {
    asks.push({ doctype: 'Vendor', ref: d.vendor, what: 'vendor', name: typedTextOf(document.getElementById('po-vendor')) || d.vendor });
  }
  if (d.location && !pos.buyer_state_code) {
    asks.push({ doctype: 'Location', ref: d.location, what: 'store', name: (poPreview && poPreview.bill_to && poPreview.bill_to.name) || d.location });
  }
  const pick = [!d.vendor && 'the vendor', !d.location && 'the billing address'].filter(Boolean).join(' and ');
  const regions = (window.FIELD_META && window.FIELD_META.regions) || [];
  const stateBox = (k, a) => regions.length
    ? `<select class="form-input po-state-pick" data-po-state="${k}" aria-label="State of ${escapeHTMLText(a.name)}"><option value="">Choose the state...</option>${regions.map(r => `<option value="${escapeHTMLText(r.name)}">${escapeHTMLText(r.name)}</option>`).join('')}</select>`
    : `<input type="text" class="form-input po-state-pick" data-po-state="${k}" placeholder="State" aria-label="State of ${escapeHTMLText(a.name)}">`;
  el.className = `po-supply-banner ${asks.length ? 'po-supply-warn' : 'po-supply-idle'}`;
  el.innerHTML = asks.map((a, k) => canUpdateDoctype(a.doctype)
    ? `<span class="po-state-ask"><span><strong>${escapeHTMLText(a.name)}</strong> has no state &mdash; choose it, so the PO knows IGST or CGST + SGST:</span>
        ${stateBox(k, a)}<button type="button" class="btn btn-primary btn-sm" data-po-state-save="${k}">Save to ${a.what}</button>${a.doctype === 'Location' ? ` <a href="#" class="empty-state-link" ${actionAttrs('editPOStore', [a.ref], { prevent: true })}>Open store</a>` : ''}</span>`
    : `<span class="po-state-ask"><span><strong>${escapeHTMLText(a.name)}</strong> has no state &mdash; ask an administrator to set it on the ${a.doctype === 'Location' ? 'store in Settings › Stores' : a.what}, so the PO knows IGST or CGST + SGST.</span></span>`).join('')
    + (pick ? `<span>Pick ${pick} &mdash; the supply type is worked out from their states.</span>` : '')
    + (!asks.length && !pick ? `<span><strong>Supply type could not be worked out</strong> &mdash; ${escapeHTMLText(pos.reason || 'a state is missing')}.</span>` : '');
  if (asks.length) poSupplyChip(asks.some(a => a.doctype === 'Vendor') ? 'No vendor state' : 'No store state', 'warn');
  else poSupplyChip(pick ? '' : 'Supply type?', 'warn');

  // Stage 148.48: a store with no Legal Entity cannot be saved (its own rule),
  // so the Legal Entity is chosen right here, beside the state.
  asks.forEach((a, k) => {
    if (a.doctype !== 'Location' || !canUpdateDoctype('Location')) return;
    lookupLinkDoc('Location', a.ref).then(async doc => {
      const slot = el.querySelector(`[data-po-state-save="${k}"]`);
      if (!doc || String(doc.legal_entity || '').trim() || !slot || el.querySelector(`[data-po-le="${k}"]`)) return;
      const res = await apiFetch('/api/v1/doc/LegalEntity?limit=200');
      const list = res && res.ok ? await res.json() : [];
      if (!el.contains(slot)) return;
      const pick = document.createElement('select');
      pick.className = 'form-input';
      pick.setAttribute('data-po-le', k);
      pick.setAttribute('aria-label', 'Legal entity of ' + a.name);
      pick.innerHTML = '<option value="">Legal entity...</option>' + (Array.isArray(list) ? list : []).map(e =>
        `<option value="${escapeHTMLText(e.id || e.code)}">${escapeHTMLText(e.legal_name || e.name || e.code || e.id)}</option>`).join('');
      slot.before(pick);
    }).catch(() => {});
  });
  // 410.5: likewise a vendor with no GSTIN cannot be saved, so its GSTIN (or
  // URP) is asked beside the state.
  asks.forEach((a, k) => {
    if (a.doctype !== 'Vendor' || !canUpdateDoctype('Vendor') || !vendorGSTINRequired()) return;
    lookupLinkDoc('Vendor', a.ref).then(doc => {
      const slot = el.querySelector(`[data-po-state-save="${k}"]`);
      if (!doc || String(doc.gstin || '').trim() || doc.gst_unregistered || !slot || el.querySelector(`[data-po-gstin="${k}"]`)) return;
      const box = document.createElement('input');
      box.type = 'text';
      box.className = 'form-input po-state-pick';
      box.name = 'gstin';
      box.autocomplete = 'off';
      box.setAttribute('data-po-gstin', k);
      box.setAttribute('aria-label', 'GSTIN of ' + a.name);
      markVendorURPInput(box);
      slot.before(box);
      decorateFieldFormats(el);
    }).catch(() => {});
  });

  el.querySelectorAll('[data-po-state-save]').forEach(btn => btn.addEventListener('click', () => {
    const k = btn.getAttribute('data-po-state-save');
    const a = asks[Number(k)];
    const box = el.querySelector(`[data-po-state="${k}"]`);
    const state = box ? box.value.trim() : '';
    const gBox = el.querySelector(`[data-po-gstin="${k}"]`);
    const gstin = gBox ? gBox.value.trim().toUpperCase() : '';
    // 410.5: a real GSTIN alone will do - the server reads the state from it.
    if (!state && !(gstin && gstin !== 'URP')) { box?.focus(); return; }
    const leBox = el.querySelector(`[data-po-le="${k}"]`);
    const le = leBox ? leBox.value.trim() : '';
    if (leBox && !le) { leBox.focus(); return; }
    if (gBox && !poVendorGSTINOK(gBox, gstin)) return;
    guardAgainstDoubleSubmit(btn, 'Saving...', async () => {
      const doc = await lookupLinkDoc(a.doctype, a.ref);
      if (!doc) { showToast(`${a.name} was not found.`, { variant: 'error' }); return; }
      // An update keeps every field it does not send, so only the state (and a missing Legal Entity or GSTIN) goes.
      const body = state ? { state } : {};
      if (le) body.legal_entity = le;
      if (gstin) body.gstin = gstin;
      const res = await apiFetch(`/api/v1/doc/${a.doctype}/${encodeURIComponent(doc.id || a.ref)}`, { method: 'POST', body: JSON.stringify(body) });
      if (!res) return;
      if (!res.ok) { await showApiError(res, `Could not save the state on ${a.name}.`); return; }
      const held = gstin && await poVendorGSTINHeld(res);
      if (held) {
        delete body.gstin; // the vendor keeps no GSTIN until it is approved
        if (poDraft && poDraft.vendor === a.ref) poDraft.taxIdSkipped = a.ref; // asked once on this PO
      }
      rememberLinkDoc(a.doctype, { ...doc, ...body, ...(held ? {} : poVendorGSTINSaved(gstin)) });
      if (held) showToast(`${a.name}: ${state ? `state saved as ${state}` : 'state saved'}; GSTIN sent for approval.`, { variant: 'warning' });
      else showToast(`${a.name}: ${state ? `state saved as ${state}` : 'GSTIN saved'}.`, { variant: 'success' });
      runPOPreview();
    });
  }));
}

// poVendorGSTINOK (410.5): a vendor's GSTIN typed on a PO ask is required -
// a valid GSTIN, or URP where the box takes it. Says what is wrong under the box.
function poVendorGSTINOK(box, gstin) {
  if (!gstin) { showFieldFormatMessage(box, 'GSTIN, or URP if not registered'); box.focus(); return false; }
  if (box.dataset.urp === '1' && gstin === 'URP') return true;
  const spec = fieldFormatFor(box);
  if (spec && !fieldFormatValueIsValid(spec, gstin)) { showFieldFormatMessage(box, spec.hint); box.focus(); return false; }
  return true;
}

// poVendorGSTINSaved is what the server stores for a typed GSTIN: URP is a
// blank GSTIN marked not registered, kept in the link cache the same way.
function poVendorGSTINSaved(gstin) {
  if (!gstin) return {};
  return gstin === 'URP' ? { gstin: '', gst_unregistered: true } : { gstin, gst_unregistered: false };
}

// poVendorGSTINHeld: a GSTIN change on a saved vendor can wait for a second
// person's approval (148.10, Settings › Vendor fields that need approval); the
// save's reply names it in held_fields, and the old value stays until then.
async function poVendorGSTINHeld(res) {
  const out = await res.clone().json().catch(() => null);
  return !!out && String(out.held_fields || '').split(',').some(f => f.trim() === 'gstin');
}

// renderPOVendorTaxIdAsk: Stage 126.6 (the user: "while po we should ask gst
// to fill if not present ... not mandatory but fill it. once filled not ask
// again"). A vendor with no GSTIN gets an optional line to type it and save it
// on the vendor, the same save as the state ask above (a GSTIN also fills a
// blank state). Not now hides it for this PO only; a vendor with one is never
// asked, and neither is a user who cannot edit vendors.
async function renderPOVendorTaxIdAsk() {
  const el = document.getElementById('po-vendor-taxid');
  if (!el) return;
  const d = poDraft;
  const vendor = d.vendor;
  // 410.2: the ask is a "No GSTIN" chip in the bar that opens it in a popup.
  const pop = document.getElementById('po-taxid-pop');
  const hide = () => {
    el.classList.add('hidden'); el.innerHTML = ''; el.onsubmit = null; delete el.dataset.vendor;
    if (pop) { pop.open = false; pop.hidden = true; }
  };
  if (!vendor || d.taxIdSkipped === vendor || !canUpdateDoctype('Vendor')) { hide(); return; }
  const [doc, p] = await Promise.all([lookupLinkDoc('Vendor', vendor), loadPickers().catch(() => null)]);
  if (poDraft !== d || d.vendor !== vendor) return; // the vendor changed while this looked it up
  if (!doc || String(doc.gstin || '').trim() || doc.gst_unregistered) { hide(); return; }
  // 410.5: a GSTIN is required and a vendor with no state is asked for both
  // in the supply-type popup (renderPOStateAsks), so this one steps aside.
  const required = vendorGSTINRequired();
  if (required && !String(doc.state || '').trim()) { hide(); return; }
  // Already asking about this vendor: leaving the Vendor box for this one
  // fires its change again, and a re-draw would wipe what is being typed.
  if (!el.classList.contains('hidden') && el.dataset.vendor === vendor) return;
  el.dataset.vendor = vendor;
  const label = p && p.taxIdLabel ? p.taxIdLabel('gstin', 'GSTIN') : 'GSTIN';
  const name = linkDisplayName(doc) || vendor;
  el.innerHTML = `<span class="po-state-ask"><span><strong>${escapeHTMLText(name)}</strong> has no ${escapeHTMLText(label)} &mdash; add it and it is saved on the vendor${required ? '' : ' (optional)'}:</span>
      <input type="text" name="gstin" class="form-input po-state-pick" autocomplete="off" aria-label="${escapeHTMLText(`${label} of ${name}`)}">
      <button type="submit" class="btn btn-primary btn-sm">Save to vendor</button>
      <button type="button" class="btn btn-ghost btn-sm" data-po-taxid-skip>Not now</button></span>`;
  el.classList.remove('hidden');
  if (pop) {
    const chip = document.getElementById('po-taxid-chip');
    if (chip) chip.textContent = `No ${label}`;
    pop.hidden = false;
  }
  const box = el.querySelector('input[name="gstin"]');
  markVendorURPInput(box); // 410.5: India only
  decorateFieldFormats(el);
  el.querySelector('[data-po-taxid-skip]').addEventListener('click', () => { d.taxIdSkipped = vendor; hide(); });
  el.onsubmit = (e) => {
    e.preventDefault();
    const gstin = box.value.trim().toUpperCase();
    if (!poVendorGSTINOK(box, gstin)) return;
    guardAgainstDoubleSubmit(el.querySelector('button[type="submit"]'), 'Saving...', async () => {
      const res = await apiFetch(`/api/v1/doc/Vendor/${encodeURIComponent(doc.id || vendor)}`, { method: 'POST', body: JSON.stringify({ gstin }) });
      if (!res) return;
      if (!res.ok) { await showApiError(res, `Could not save the ${label} on ${name}.`); return; }
      if (await poVendorGSTINHeld(res)) {
        d.taxIdSkipped = vendor; // asked once on this PO; it shows on the vendor once approved
        showToast(`${name}: ${label} sent for approval.`, { variant: 'warning' });
      } else {
        rememberLinkDoc('Vendor', { ...doc, ...poVendorGSTINSaved(gstin) });
        showToast(`${name}: ${label} saved.`, { variant: 'success' });
      }
      hide();
      runPOPreview();
    });
  };
}

function renderPOTotals() {
  const el = document.getElementById('po-totals');
  if (!el) return;
  // Stage 114.2 (the user's sample): a strip under the lines - designs, items,
  // total qty, purchase cost (before GST), the GST split and the grand total.
  const lines = poDraft.lines.length;
  const qty = poDraft.lines.reduce((s, l) => s + (Number(l.qty) || 0), 0);
  const p = poPreview;
  const designs = new Set(((p && p.lines) || []).map(l => l.design).filter(Boolean)).size;
  const b = (p && p.breakdown) || {};
  const cell = (label, value, cls = '') => `<div class="po-strip-cell${cls}"><span>${label}</span><b>${value}</b></div>`;
  const nonTaxable = (b.exempt_amount || 0) + (b.nil_rated_amount || 0) + (b.zero_rated_amount || 0);
  el.innerHTML = cell('Designs', designs) + cell('Items', lines) + cell('Total qty', qty)
    + cell('Purchase cost', txnMoney((b.taxable_amount || 0) + nonTaxable))
    + (b.interstate ? cell('IGST', txnMoney(b.igst || 0)) : cell('CGST', txnMoney(b.cgst || 0)) + cell('SGST', txnMoney(b.sgst || 0)))
    + (p && p.round_off ? cell('Round off', (p.round_off > 0 ? '+' : '') + Number(p.round_off).toFixed(2)) : '') // Stage 94.15
    + cell('Grand total', txnMoney((p && p.grand_total) || 0), ' po-strip-total');
}

async function savePurchaseOrder() {
  // BLD-036: same double-submit guard as the generic record form - a slow
  // save (or a repeat click on "Save Purchase Order" before the first
  // response returns) used to be able to create two POs from one intent.
  await guardAgainstDoubleSubmit(document.getElementById('po-create-btn'), 'Saving...', savePurchaseOrderInner);
}

async function savePurchaseOrderInner() {
  const errorEl = document.getElementById('po-form-error');
  errorEl.classList.add('hidden');
  const d = poDraft;
  const fail = (msg) => { errorEl.textContent = msg; errorEl.classList.remove('hidden'); };

  // Ask 268: a box left empty takes the top-bar store (Billing) or Billing
  // (Shipping), shown in the boxes so a save that stops below reads true.
  const typed = d.location + '|' + d.target_warehouse;
  if (!d.location) d.location = sessionStore();
  if (!d.target_warehouse) d.target_warehouse = d.location;
  if (d.location + '|' + d.target_warehouse !== typed) {
    const locEl = document.getElementById('po-location'), whEl = document.getElementById('po-warehouse');
    if (locEl) locEl.value = d.location;
    if (whEl) whEl.value = d.target_warehouse;
    schedulePOPreview();
  }

  // Name only what is missing - the addresses are usually filled by now.
  const missing = [!d.vendor && 'Vendor', !d.location && 'Billing address', !d.target_warehouse && 'Shipping address'].filter(Boolean);
  if (missing.length) {
    fail(`${missing.join(', ')} ${missing.length > 1 ? 'are' : 'is'} required.`);
    return;
  }
  const payload = poDraftPayload(d);
  const lines = JSON.parse(payload.items);
  if (lines.length === 0) {
    fail('Add at least one item - a purchase order with no lines cannot be received against.');
    return;
  }
  const bad = lines.findIndex(l => !l.sku || l.qty <= 0);
  if (bad !== -1) {
    fail(`Line ${bad + 1} needs an item and a quantity of at least 1.`);
    return;
  }
  const noPrice = lines.findIndex(l => !(l.rate > 0));
  if (noPrice !== -1) {
    fail(`Line ${noPrice + 1} has no purchase price - every line needs one.`);
    return;
  }
  if (poPreview && poPreview.blocking) {
    fail('One or more lines could not be priced - see the red rows above. Usually the Item is missing its HSN code or GST rate.');
    return;
  }

  // The generic document validator checks PurchaseOrder.total_amount before
  // the server-side GST handler derives the canonical value from `items`.
  // Supply the last server-previewed taxable/non-taxable amount to satisfy
  // that required-field check; the save handler recomputes and overwrites it
  // from the submitted lines before persistence, so this is never the source
  // of truth. A zero fallback is safe for a preview outage for the same
  // reason: the save path still performs its authoritative calculation.
  const breakdown = poPreview && poPreview.breakdown;
  payload.total_amount = breakdown
    ? (Number(breakdown.taxable_amount) || 0) +
      (Number(breakdown.exempt_amount) || 0) +
      (Number(breakdown.nil_rated_amount) || 0) +
      (Number(breakdown.zero_rated_amount) || 0)
    : 0;

  if (d.id) {
    if (d.wasApproved) {
      if (!await showCustomConfirm('This PO is Approved. Saving your changes sends it back to Pending Approval for re-approval. Continue?', 'Edit Purchase Order')) return;
      // PURCHA-0085: the server requires a reason when an Approved PO's
      // items/total actually change. Collected unconditionally here (rather
      // than trying to mirror the server's own before/after diff) so a save
      // never fails on a missing field the composer had no way to fill in -
      // sending it on an edit the server doesn't require it for is harmless.
      const amendReason = await showCustomPrompt('Reason for this change:', '');
      if (amendReason === null) return;
      payload.amendment_reason = amendReason;
    }
    if (typeof d.version === 'number') payload.expected_version = d.version;
    payload.status = d.status || 'Draft';
  } else {
    // The PO number is issued server-side from the PO series (Stage 30.6) and
    // is deliberately not sent.
    payload.status = 'Draft';
  }

  // 496.6: a quantity or rate far from this vendor's history asks first.
  const { confirmUnusual } = await import('./unusual-check.js' + new URL(import.meta.url).search);
  if (!await confirmUnusual('PurchaseOrder', payload, d.id)) return;

  const url = d.id ? `/api/v1/doc/PurchaseOrder/${encodeURIComponent(d.id)}` : '/api/v1/doc/PurchaseOrder';
  const res = await apiFetch(url, { method: 'POST', body: JSON.stringify(payload) });
  if (!res) return;
  if (!res.ok) {
    fail(await getErrorMessage(res, d.id ? 'Failed to save your changes - someone else may have edited this record, refresh and try again.' : 'Failed to create purchase order.'));
    return;
  }
  if (d.id && d.wasApproved) {
    await showCustomAlert('Purchase order saved. It now needs re-approval.', 'Edit Purchase Order');
  } else {
    // BLD-035: every other save through this composer (plain create, plain
    // edit) previously returned to the list with no confirmation at all.
    // Reads the document's real resulting status off the now-truthful
    // generic-doc-engine response instead of assuming Draft, since d.status
    // can carry a later status (e.g. re-saving a Rejected PO) forward.
    const savedData = await res.json().catch(() => null);
    const resultStatus = (savedData && savedData.status) || 'Draft';
    showToast(describeDocumentStatusOutcome(getDoctypeLabel('PurchaseOrder'), resultStatus), {
      variant: resultStatus === 'Pending Approval' ? 'warning' : 'success'
    });
  }
  poDraft = newPODraft();
  poPreview = null;
  globalThis.keepWorkNow?.(); // 446.1: saved, so no longer kept
  // To History, where the saved PO's next steps are (Submit, Print, Send).
  showPOPage('history');
  // Stage 139: the after-save bar (shortcuts.js), as txnDone() raises it.
  window.dispatchEvent(new CustomEvent('erp:txn-done', { detail: { screenId: 'po-composer' } }));
}

// amendPurchaseOrder (the History row's Edit) loads an existing PO back into
// the same composer.
//
// Stage 26.3.6 built this as a chain of four showCustomPrompt() dialogs,
// because the screen had no form worth reusing. It does now - and a prompt
// chain could never have edited the lines, which is the thing an amendment is
// usually about.
window.amendPurchaseOrder = async function(poId, { copy = false } = {}) {
  // 399.1: Edit is the New PO window only until the first goods receipt; the
  // server refuses a line change after it (PURCHA-9364), so say so up front.
  if (!copy) {
    const rr = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/reconciliation`);
    const rec = rr && rr.ok ? await rr.json().catch(() => null) : null;
    // 484.2: a cancelled receipt does not count, as on the server (PurchaseOrderReceipts).
    const grn = rec && (rec.grns || []).find(g => g.status !== 'Cancelled');
    if (grn) {
      if (await showCustomConfirm(`Goods received on GRN ${grn.number || grn.id}. This PO can no longer be edited. Open its balance?`, 'Edit Purchase Order')) {
        window.showPOBalance(poId);
      }
      return;
    }
  }
  const res = await apiFetch(`/api/v1/doc/PurchaseOrder/${encodeURIComponent(poId)}`);
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to load the purchase order for editing.');
    return;
  }
  const record = await res.json();
  let lines = [];
  try { lines = JSON.parse(record.items || '[]') || []; } catch (e) { lines = []; }

  poDraft = {
    id: poId,
    po_number: record.po_number || record.code || poId,
    vendor: record.vendor || record.vendor_id || '',
    target_warehouse: record.target_warehouse || '',
    location: record.location || '',
    gst_mode: record.gst_mode || '',
    expected_delivery_date: record.expected_delivery_date || '',
    po_kind: record.po_kind || '', contract: record.contract || '',
    retro_grn_id: copy ? '' : (record.retro_grn_id || ''), // Stage 148.38
    ...Object.fromEntries(PO_TERM_KEYS.map(k => [k, record[k] || ''])),
    lines: lines.length ? lines.map(l => ({
      sku: l.sku || '', qty: l.qty ?? '', rate: l.rate ?? '', mrp: l.mrp ?? '',
      discount_pct: l.discount_pct ?? '', discount_amt: l.discount_amt ?? '', agreement_rate: l.agreement_rate ?? '', price_locked: !!l.price_locked, itc: l.itc || '',
      pack_qty: l.pack_qty ?? '', pack_rate: l.pack_rate ?? '', pack_factor: l.pack_factor ?? '', pack_unit: l.pack_unit || '' // Stage 148.35
    })) : [],
    order_discount_pct: record.order_discount_pct ?? '', order_discount_amt: record.order_discount_amt ?? '',
    charges: typeof record.charges === 'string' ? record.charges : (record.charges ? JSON.stringify(record.charges) : ''),
    entry: newPOEntry(),
    wasApproved: record.status === 'Approved',
    status: record.status,
    version: typeof record.version === 'number' ? record.version : null
  };
  // Stage 139.6b: Copy is the same load as a new draft - no id, number,
  // status or delivery date, so Save makes a new PO from the same vendor,
  // store, terms and lines.
  if (copy) Object.assign(poDraft, { id: '', po_number: '', expected_delivery_date: '', wasApproved: false, status: undefined, version: null });
  poPreview = null;
  // Stage 65.8 (the user: "Edit of everything ... like a brand new po screen.
  // But PO number will be same"): the New page, every field editable, number
  // fixed. The composer runs its own preview once rendered.
  showPOPage('new');
};

window.copyPurchaseOrder = (poId) => window.amendPurchaseOrder(poId, { copy: true });

// 484.3 (the owner: "I need PO cancelation. It should work" / "If partial grn
// done, partal PO can be closed. Once GRN done can't do anything"): Cancel on
// the list, with a reason. Nothing received: the PO is cancelled. Part
// received: what is still open is closed (the short-close). Fully received:
// nothing is left to cancel. The server decides; this only words the question.
window.cancelPurchaseOrder = async function(poId, poNumber) {
  const n = v => { const x = Number(v) || 0; return x === Math.round(x) ? String(x) : x.toFixed(2); };
  const rr = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/reconciliation`);
  const rec = rr && rr.ok ? await rr.json().catch(() => null) : null;
  const grns = rec ? (rec.grns || []).filter(g => g.status !== 'Cancelled') : [];
  const open = rec ? (rec.lines || []).reduce((s, l) => s + (Number(l.open) || 0), 0) : 0;
  if (grns.length && open <= 0) { await showCustomAlert(`PO ${poNumber} is fully received. Nothing is left to cancel.`, 'Cancel PO'); return; }
  const part = grns.length > 0;
  const picker = await import('./reason-picker.js' + TRADE_DOCS_QUERY).catch(() => null);
  if (!picker) { await showCustomAlert('The reason list could not be loaded. Refresh and try again.', 'Cancel PO'); return; }
  if (part && !((await picker.loadReasons('Cancellation')).codes || []).length) {
    await showCustomAlert('Closing the rest of a PO needs a reason code of type Cancellation. Add one under Masters › Reason Codes.', 'Cancel PO');
    return;
  }
  const reason = await picker.chooseReason({
    category: 'Cancellation', codeRequired: part,
    title: part ? `Cancel the rest of PO ${poNumber}` : `Cancel PO ${poNumber}`,
    question: part ? `Received on ${grns.map(g => g.number || g.id).join(', ')}. Close the ${n(open)} unit(s) still open?` : 'Why is it cancelled?' });
  if (!reason) return;
  const r = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poId)}/cancel`, {
    method: 'POST', body: JSON.stringify({ reason_code: reason.code, note: reason.text }) });
  if (!r) return;
  if (!r.ok) { await showApiError(r, 'The purchase order could not be cancelled.', 'Cancel PO'); return; }
  const out = await r.json().catch(() => ({}));
  if (out.status === 'Closed') {
    await showCustomAlert(`PO ${poNumber} closed: ${n(out.closed_units)} open unit(s) cancelled.${(out.claims || []).length ? ` Claim for the rejected / damaged goods: ${out.claims.join(', ')} (Procurement → Purchase Return).` : ''}`, 'Cancel PO');
  } else {
    showToast(`PO ${poNumber} cancelled`, { variant: 'success' });
  }
  renderView('purchase-orders');
};

// ---------------------------------------------------------------------------
// Printed PO and vendor dispatch (Stage 40.1; designed prints Stage 63)
//
// The print dialog (trade-docs.js): Purchase Order or Vendor PO, the
// best-matching designed template (or the standard layout), the store it is
// generated from, a preview, CSV / Excel / PDF / Send, and Print - straight to
// this computer's PO printer when PrintBridge runs (Stage 98.4; this replaced
// 40.10's silent print of a fixed server layout, so a PO prints in its template).
// ---------------------------------------------------------------------------
window.printPurchaseOrder = async function(poId) {
  const m = await tradeDocsReady;
  await m.printTransactionDocument('PurchaseOrder', poId);
};

// sendPurchaseOrderToVendor (Stage 98.3) sends the Vendor PO as a PDF in its
// best-match template: the ERP emails it to the vendor (address filled in,
// editable), or the PDF is downloaded to send yourself. Either way the PO is
// recorded as sent and PurchaseOrderIssued fires, as before. Sending still
// never needs a vendor email (92.4).
window.sendPurchaseOrderToVendor = async function(poId) {
  const m = await tradeDocsReady;
  await m.openSendDocument('VendorPO', poId, { onDone: () => renderView('purchase-orders') });
};

async function submitPOForApproval(documentId) {
  const res = await apiFetch('/api/v1/approval/submit', {
    method: 'POST',
    body: JSON.stringify({ doctype: 'PurchaseOrder', document_id: documentId })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to submit for approval.');
    return;
  }
  // BLD-035: this used to re-render with no confirmation at all - a maker had
  // no way to tell a submit actually queued the PO for a manager's decision.
  showToast(`${getDoctypeLabel('PurchaseOrder')} submitted for approval.`, { variant: 'info' });
  renderView('purchase-orders');
}

// Generic submit-for-approval (Stage 26.8.8/26.8.10) - Appraisal/Grievance
// have no other doctype-specific behavior around this action, so one
// shared function covers both instead of two near-identical copies.
async function submitDocForApproval(doctype, documentId) {
  const res = await apiFetch('/api/v1/approval/submit', {
    method: 'POST',
    body: JSON.stringify({ doctype, document_id: documentId })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to submit for approval.');
    return;
  }
  // BLD-035: see submitPOForApproval's own note just above - same gap, same fix.
  showToast(`${getDoctypeLabel(doctype)} submitted for approval.`, { variant: 'info' });
  renderView('doctype-table');
}

async function submitQualityInspectionForApproval(documentId) {
  const res = await apiFetch('/api/v1/approval/submit', {
    method: 'POST',
    body: JSON.stringify({ doctype: 'QualityInspection', document_id: documentId })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to submit for approval.');
    return;
  }
  // BLD-035: see submitPOForApproval's own note above - same gap, same fix.
  showToast(`${getDoctypeLabel('QualityInspection')} submitted for approval.`, { variant: 'info' });
  renderView('doctype-table');
}

// Stage 26.9.11: SubcontractOrder row actions (Send/Receive).
async function sendSubcontractOrder(id) {
  const res = await apiFetch('/api/v1/manufacturing/subcontract-order/send', {
    method: 'POST',
    body: JSON.stringify({ id })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to send the subcontract order.');
    return;
  }
  showToast('Raw material sent to subcontractor.', { variant: 'success' });
  renderView('doctype-table');
}

async function receiveSubcontractOrder(id, expectedQty) {
  const qtyStr = await showCustomPrompt('Actual quantity received back from the subcontractor:', expectedQty || '', 'Receive Subcontract Order', 'number');
  if (qtyStr === null) return;
  const qty = Number(qtyStr);
  if (!qty || qty <= 0) {
    await showCustomAlert('Enter a positive quantity.', 'Invalid Quantity');
    return;
  }
  const res = await apiFetch('/api/v1/manufacturing/subcontract-order/receive', {
    method: 'POST',
    body: JSON.stringify({ id, qty })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to receive the subcontract order.');
    return;
  }
  showToast('Processed/finished goods received from subcontractor.', { variant: 'success' });
  renderView('doctype-table');
}

// Stage 26.7.9: Customer merge row action - the clicked row is the
// duplicate; the user supplies which customer id it should merge into.
async function mergeCustomerRow(duplicateId) {
  const primaryId = await showCustomPrompt(`Merge customer "${duplicateId}" into which surviving customer id? All their orders, invoices, vouchers, and loyalty points move to that customer.`, '', 'Merge Customer');
  if (primaryId === null) return;
  if (!primaryId.trim() || primaryId.trim() === duplicateId) {
    await showCustomAlert('Enter a different, valid customer id to merge into.', 'Invalid Customer ID');
    return;
  }
  const confirmed = await showCustomConfirm(`Merge "${duplicateId}" into "${primaryId.trim()}"? This cannot be undone.`, 'Confirm Merge', { typed: duplicateId });
  if (!confirmed) return;
  const res = await apiFetch('/api/v1/crm/customer/merge', {
    method: 'POST',
    body: JSON.stringify({ primary_customer_id: primaryId.trim(), duplicate_customer_id: duplicateId })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'Failed to merge customers.');
    return;
  }
  showToast('Customers merged.', { variant: 'success' });
  renderView('doctype-table');
}

// GRN Workbench (Stage 26.3.1). GRN's own registered schema
// (db/migrations/migrations_phase3.sql) has always had a mandatory received_items JSON
// field but no screen to fill it in - the only prior path was the generic
// doctype form, and GRN is a Transaction (not Master) doctype so it was
// never even reachable from the Setup submenu that path relies on. This
// posts through the exact same /api/v1/doc/GRN endpoint the (nonexistent)
// generic form would have, so it inherits every existing server-side rule
// for free: the GOODSR-0089/0090 accepted/rejected-qty checks and the
// PURCHA-0082/0084/0086/0087/0088 PO cross-checks (engines/
// transactional_validation.go's validateGRNRules), and the inventory-ledger
// posting hook (internal/server/handlers_core_doc_engine.go). Line shape
// matches validateGRNRules' grnReceivedLine exactly: {sku, qty,
// accepted_qty, rejected_qty, rejection_reason} - qty is the physical
// quantity received (what's checked against the PO's open quantity and
// what actually posts to stock), accepted_qty is auto-derived as qty minus
// rejected_qty rather than asked as a separate input, so it can never
// violate GOODSR-0089's accepted-qty-cannot-exceed-received-qty rule by
// construction. ordered_qty/barcode are carried along for this screen's own
// variance display and label preview - extra keys neither validator nor the
// posting hook look at, so they're harmless to store alongside.
let grnLineItems = [];
// grnLoadedASNId (26.5.1) tracks which ASN, if any, a receipt's lines were
// prefilled from, so createGRN can carry that reference through as GRN's
// new optional asn_id field.
let grnLoadedASNId = '';
// Stage 62: the POs this receipt takes lines from - several are allowed, all
// of one vendor - as { id, label, vendor }. Each line carries its own po_id,
// po_rate and gst_rate (ex-GST, from the PO's own pricing preview, which is
// the function the server re-prices with on save) and an editable
// invoice_rate that defaults to the PO rate.
let grnPOs = [];
// Stage 84.4: sku -> { po_id, po_rate, gst_rate } of the loaded POs, so a line
// removed and added back to record rejected / damaged units (USER_GUIDE §6
// step 9) keeps its PO and rates. A SKU on two POs is ambiguous: not carried.
let grnPOLineContext = {};
// Stage 89: the Item fields and attributes the org asks at the GRN (weights,
// purity - Configuration -> Item fields), as a column each on the lines. A
// line keeps them as item_values; posting puts them on its batch.
let grnAskedFields = [];

// 446.2: the New goods receipt is kept in this browser until it is saved or
// Reset (keepWorkOf, app.js), so a reload, or a look at another screen, draws
// it again. Its boxes are kept by id: the head, the challan and transport, and
// the entry row; the charges and the lines as the screen holds them.
let grnReceiptSaved = false;
const grnFieldDefault = f => (f.tagName === 'SELECT' ? (([...f.options].find(o => o.defaultSelected) || f.options[0] || {}).value ?? '') : f.defaultValue);
const grnReceiptFields = screen => [...screen.querySelectorAll(':scope > [data-pane="new"] :is(input, select, textarea)[id], :scope > .txn-bar .txn-pops :is(input, select, textarea)[id]')]
  .filter(f => !f.closest('#grn-charges') && !/^(file|button|submit|hidden)$/.test(f.type));
function grnReceiptWork(screen) {
  if (grnReceiptSaved) return null;
  const fields = {};
  grnReceiptFields(screen).forEach(f => { if (f.value !== grnFieldDefault(f)) fields[f.id] = f.value; });
  const charges = screen.querySelector('#grn-charges input[name="charges"]')?.value || '';
  const poBox = screen.querySelector('#grn-po');
  const work = { fields, lines: grnLineItems, pos: grnPOs, poLineContext: grnPOLineContext, asn: grnLoadedASNId, gate: grnGateEntryId,
    charges: charges === '[]' ? '' : charges, poBox: { id: poBox?.dataset.poId || '', label: poBox?.dataset.poLabel || '' },
    vendorFixed: !!screen.querySelector('#grn-vendor')?.readOnly };
  return work.lines.length || work.pos.length || work.asn || work.gate || work.charges || Object.keys(fields).length ? work : null;
}
function restoreGRNFields(screen, fields) {
  grnReceiptFields(screen).forEach(f => { if (fields[f.id] !== undefined) f.value = fields[f.id]; });
}
function restoreGRNReceipt(screen, kept) {
  grnLineItems = Array.isArray(kept.lines) ? kept.lines : [];
  grnPOs = Array.isArray(kept.pos) ? kept.pos : [];
  grnPOLineContext = kept.poLineContext && typeof kept.poLineContext === 'object' ? kept.poLineContext : {};
  grnLoadedASNId = kept.asn || '';
  grnGateEntryId = kept.gate || '';
  const fields = kept.fields || {};
  restoreGRNFields(screen, fields);
  const poBox = screen.querySelector('#grn-po');
  if (poBox && kept.poBox && kept.poBox.label) { poBox.dataset.poId = kept.poBox.id; poBox.dataset.poLabel = kept.poBox.label; }
  if (kept.vendorFixed) screen.querySelector('#grn-vendor').readOnly = true;
  renderGRNPOChips();
  syncGRNStockTo();
  if (fields['grn-line-sku']) populateGRNBatchRow().catch(() => {});
  txnPopGroups(screen); // 410.1: recount the filled transport
}

async function renderGRNWorkbenchView(container) {
  const res = await apiFetch('/api/v1/doc/GRN?sort=recent'); // 267.11: newest first, past 500 too
  if (!res) return;
  if (!res.ok) { renderErrorPanel(container, 'Failed to load goods receipts.', () => renderView('grn')); return; }
  const grns = await res.json();
  state.docData = grns;
  // 446.2: what the last drawing of this page holds is written first, then
  // read back - the page is drawn from the kept copy.
  globalThis.keepWorkNow?.();
  const kept = globalThis.keptWork?.('grn');
  grnReceiptSaved = false;
  grnLineItems = [];
  grnLoadedASNId = '';
  grnPOs = [];
  grnPOLineContext = {};
  grnAskedFields = [];
  apiFetch('/api/v1/inventory/item-setup').then(r => (r && r.ok ? r.json() : null)).then(setup => {
    if (!setup) return;
    grnAskedFields = setup.fields.filter(r => r.grn && !r.hidden && !(r.kind === 'attribute' && r.linked_field));
    renderGRNLinesList();
  }).catch(() => {});

  // Stage 68: the frozen transaction layout (txn-screen.css). Stage 69: opens
  // on the list; New is its own page, switched in place - the receipt being
  // keyed in lives only in this page (grnLineItems), so it has to survive a
  // look at the list.
  const screen = document.createElement('div');
  screen.className = 'txn-screen';
  screen.id = 'grn-screen';
  screen.dataset.landing = 'history';
  screen.dataset.keepsWork = ''; // 446.2: kept whole, so shortcuts.js offers no draft of its own
  screen.innerHTML = `
    <div class="txn-bar">
      ${txnPageTitle({ screen: 'grn-screen', title: 'Goods Receipt', page: 'New goods receipt', count: grns.length })}
      ${txnContext()}${txnStockFromTo('Goods Receipt', 'txn-main-only')}
      ${txnNewButton({ screen: 'grn-screen', label: 'New Goods Receipt' })}
      <div id="grn-totals" class="txn-sum txn-main-only"></div>
      <!-- 410.1: the charges and the vendor's challan and transport open in
           popups from the bar; the head keeps one shape. -->
      <div class="txn-pops txn-main-only">
        ${chargeRowsHTML('grn-charges', kept?.charges || '')}
        <!-- Stage 130.16 (74.3.2): the vendor's challan and the transport. -->
        <details class="txn-pop" id="grn-logistics" data-pop-title="Supplier documents and transport">
          <summary>Challan &amp; transport</summary>
          <div class="txn-head">
            <div class="form-group"><label class="form-label" for="grn-challan-no">Vendor challan no</label><input type="text" id="grn-challan-no" class="form-input" autocomplete="off"></div>
            <div class="form-group"><label class="form-label" for="grn-challan-date">Challan date</label><input type="date" id="grn-challan-date" class="form-input"></div>
            <div class="form-group"><label class="form-label" for="grn-lr">LR / AWB no</label><input type="text" id="grn-lr" class="form-input" autocomplete="off"></div>
            <div class="form-group"><label class="form-label" for="grn-vehicle">Vehicle no</label><input type="text" id="grn-vehicle" class="form-input" autocomplete="off"></div>
            <div class="form-group"><label class="form-label" for="grn-transporter">Transporter</label><input type="text" id="grn-transporter" class="form-input" autocomplete="off"></div>
            <div class="form-group"><label class="form-label" for="grn-packages">Packages</label><input type="number" id="grn-packages" class="form-input num" min="0" step="1"></div>
          </div>
        </details>
      </div>
      <div class="txn-actions txn-main-only">
        <div id="grn-form-error" class="login-error hidden"></div>
        <button class="btn btn-primary" id="grn-create-btn">Save receipt</button>
      </div>
    </div>

    <div class="txn-pane" data-pane="new">
    <div class="txn-head">
      ${autoNumberField('GRN Number', 'GRN', '100%')}
      <!-- Stage 94.2: the vendor first; their open POs then show to tick. -->
      <div class="form-group">
        <label class="form-label" for="grn-vendor">Vendor</label>
        <input type="text" id="grn-vendor" class="form-input" autocomplete="off" placeholder="Pick the vendor...">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-po">Purchase Order</label>
        <input type="text" id="grn-po" class="form-input" autocomplete="off" placeholder="Search PO...">
      </div>
      <div class="form-group txn-head-btn">
        <button class="btn btn-outline" id="grn-load-po-btn" type="button">Add PO &amp; Load Items</button>
      </div>
      <div class="form-group hidden" id="grn-before-po-box"></div>
      <div class="form-group">
        <label class="form-label" for="grn-location">Receiving Location</label>
        <input type="text" id="grn-location" class="form-input" autocomplete="off">
      </div>
      <!-- Stage 62: the vendor's invoice. Its amount is a control total - the
           lines below carry the invoice price; any difference is shown, never
           a reason to hold the receipt. -->
      <div class="form-group">
        <label class="form-label" for="grn-inv-no">Vendor Invoice No<span class="required">*</span></label>
        <input type="text" id="grn-inv-no" class="form-input" autocomplete="off">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-inv-date">Invoice Date<span class="required">*</span></label>
        <input type="date" id="grn-inv-date" class="form-input">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-inv-amount">Invoice Total (incl. GST)<span class="required">*</span></label>
        <input type="number" id="grn-inv-amount" class="form-input num" min="0" step="0.01">
      </div>
      <div class="form-group hidden" id="grn-memo-box">
        <label class="form-label" for="grn-memo">Memo stock</label>
        <select id="grn-memo" class="form-select"><option value="">No</option><option value="Yes">Yes</option></select>
      </div>
      <!-- Stage 26.5.1: ASN capture ahead of a GRN - an optional prefill
           source alongside the PO one, same "Load Items from X" pattern. -->
      <div class="form-group">
        <label class="form-label" for="grn-asn">ASN Reference (optional)</label>
        <input type="text" id="grn-asn" class="form-input" autocomplete="off">
      </div>
      <div class="form-group txn-head-btn">
        <button class="btn btn-outline" id="grn-load-asn-btn" type="button">Load Items from ASN</button>
      </div>
    </div>
    <div id="grn-po-chips" class="grn-po-chips"></div>
    <div id="grn-po-note" class="txn-hint"></div>
    <div id="grn-asn-note" class="txn-hint"></div>
    <div id="grn-notes-preview" class="txn-hint grn-notes-preview"></div>

    <div class="txn-entry">
      <div class="form-group txn-entry-main">
        <label class="form-label" for="grn-line-sku">SKU</label>
        <input type="text" id="grn-line-sku" class="form-input" autocomplete="off">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-line-ordered">Ordered Qty</label>
        <input type="number" id="grn-line-ordered" class="form-input" min="0">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-line-received">Received Qty</label>
        <input type="number" id="grn-line-received" class="form-input" min="0">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-line-rejected">Rejected Qty</label>
        <input type="number" id="grn-line-rejected" class="form-input" min="0" value="0">
      </div>
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-reject-reason">Rejection Reason</label>
        <input type="text" id="grn-line-reject-reason" class="form-input" placeholder="required if rejected > 0">
      </div>
      <!-- Stage 26.5.2: QC sampling's third bucket - damaged is tracked
           separately from rejected, each with its own required reason, and
           each posts to a different inventory_availability bucket. -->
      <div class="form-group">
        <label class="form-label" for="grn-line-damaged">Damaged Qty</label>
        <input type="number" id="grn-line-damaged" class="form-input" min="0" value="0">
      </div>
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-damage-reason">Damage Reason</label>
        <input type="text" id="grn-line-damage-reason" class="form-input" placeholder="required if damaged > 0">
      </div>
      <button class="btn btn-outline" id="grn-add-line-btn" type="button">Add Line</button>
    </div>

    <!-- Stage 42.1.4: batch/lot capture at receipt, its own row; hidden for
         an item that is not batch-tracked (populateGRNBatchRow below). -->
    <div id="grn-batch-row" class="txn-entry hidden">
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-batch">Batch / Lot No</label>
        <input type="text" id="grn-line-batch" class="form-input" autocomplete="off">
      </div>
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-mfg">Manufacture Date</label>
        <input type="date" id="grn-line-mfg" class="form-input">
      </div>
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-expiry">Expiry Date</label>
        <input type="date" id="grn-line-expiry" class="form-input">
      </div>
      <div class="form-group txn-entry-wide">
        <label class="form-label" for="grn-line-supplier-batch">Supplier Batch No</label>
        <input type="text" id="grn-line-supplier-batch" class="form-input" autocomplete="off">
      </div>
      <div id="grn-batch-note" class="txn-hint"></div>
    </div>

    <!-- Stage 42.1.8: serial capture at receipt - one serial number per
         accepted unit; hidden unless the SKU is serial-tracked. -->
    <div id="grn-serial-row" class="txn-entry hidden">
      <div class="form-group txn-entry-main">
        <label class="form-label" for="grn-line-serials">Serial Numbers (one per unit)</label>
        <textarea id="grn-line-serials" class="form-input s-e1690e" rows="2" placeholder="one per line, or comma-separated"></textarea>
      </div>
      <div id="grn-serial-note" class="txn-hint"></div>
    </div>
    <!-- Stage 42.3.7: catch weight (required for an is_catch_weight item) and
         optional dimensions, offered for every line. -->
    <div id="grn-weight-row" class="txn-entry">
      <div class="form-group">
        <label class="form-label" for="grn-line-weight">Actual Weight</label>
        <input type="number" id="grn-line-weight" class="form-input" min="0" step="0.01">
      </div>
      <div class="form-group">
        <label class="form-label" for="grn-line-weight-uom">Weight UOM</label>
        <input type="text" id="grn-line-weight-uom" class="form-input" placeholder="kg" autocomplete="off">
      </div>
      <div class="form-group txn-entry-narrow">
        <label class="form-label" for="grn-line-length">L</label>
        <input type="number" id="grn-line-length" class="form-input" min="0" step="0.01">
      </div>
      <div class="form-group txn-entry-narrow">
        <label class="form-label" for="grn-line-width">W</label>
        <input type="number" id="grn-line-width" class="form-input" min="0" step="0.01">
      </div>
      <div class="form-group txn-entry-narrow">
        <label class="form-label" for="grn-line-height">H</label>
        <input type="number" id="grn-line-height" class="form-input" min="0" step="0.01">
      </div>
      <div class="form-group txn-entry-narrow">
        <label class="form-label" for="grn-line-dim-uom">Dim UOM</label>
        <input type="text" id="grn-line-dim-uom" class="form-input" placeholder="cm" autocomplete="off">
      </div>
      <div id="grn-weight-note" class="txn-hint"></div>
    </div>
    <div class="txn-grid"><div id="grn-lines-list"></div></div>
    </div>

    <div class="txn-pane hidden" data-pane="history">
      <div class="txn-grid">
        <div id="grn-inbox"></div>
        <h2 class="grn-all-title">All goods receipts</h2>
        <div id="grn-history"></div>
      </div>
    </div>

    <!-- Stage 94: one receipt, worked on step by step (grn-steps.js). -->
    <div class="txn-pane hidden" data-pane="steps">
      <div id="grn-steps-root" class="txn-grid"></div>
    </div>
  `;
  container.appendChild(screen);
  txnOnPage('grn-screen', showGRNScreenPage);

  attachLinkTypeahead(document.getElementById('grn-vendor'), 'Vendor');
  // 446.2: the no-PO reason box is drawn later; a kept reason goes back in then.
  attachGRNBeforePOBox().then(() => { if (kept && kept.fields) restoreGRNFields(screen, kept.fields); }).catch(() => {});
  // Stage 148.16: the server hides this field until the Memo stock module is on.
  docHasField('GRN', 'memo_stock').then(on => document.getElementById('grn-memo-box')?.classList.toggle('hidden', !on));
  mountChargeRows('grn-charges', kept?.charges || '');
  txnPopGroups(screen); // 410.1: the challan and transport open in a popup
  // 410.4: the PO box lists the picked vendor's pending POs only, and opens on
  // that list as soon as the vendor is picked; picking one loads it.
  document.getElementById('grn-vendor').addEventListener('change', () => {
    const poBox = document.getElementById('grn-po');
    if (document.getElementById('grn-vendor').value.trim() && !poBox.value.trim()) setTimeout(() => poBox.focus(), 0);
  });
  attachLinkTypeahead(document.getElementById('grn-po'), 'PurchaseOrder', {
    source: grnPendingPOs, showAllOnFocus: true, noQuickCreate: true, noSetupHint: true, menuWidth: 420,
    emptyText: () => grnPOEmpty,
    labelFn: p => `${p.code} · ${p.date} · ${p.lines} item${p.lines === 1 ? '' : 's'} · ${p.open_qty} open · ${formatMoney(p.open_value)}`,
    onPick: p => { showGRNPOInBox(p.id, p.code); loadGRNItemsFromPO(); },
  });
  attachLinkTypeahead(document.getElementById('grn-location'), 'Location');
  // Stage 106.5: where the goods land, for the receiving store.
  document.getElementById('grn-location').addEventListener('change', syncGRNStockTo);
  syncGRNStockTo();
  attachLinkTypeahead(document.getElementById('grn-asn'), 'ASN');
  attachLinkTypeahead(document.getElementById('grn-line-sku'), 'Item');

  // Stage 42.1.4: the batch row follows whatever SKU is in the line field, so
  // the clerk is asked for a lot number exactly when the item needs one and
  // never otherwise. `change` (not `input`) so the typeahead's resolved value
  // is what gets looked up, matching how grn-po already drives its own reload.
  document.getElementById('grn-line-sku').addEventListener('change', populateGRNBatchRow);
  // Stage 94.2: a scan (or Enter) in the SKU box with no qty typed counts one
  // unit of a line already on the receipt (addGRNLine).
  document.getElementById('grn-line-sku').addEventListener('keydown', e => {
    if (e.key === 'Enter' && document.getElementById('grn-line-received').value === '') { e.preventDefault(); addGRNLine(); }
  });

  document.getElementById('grn-po').addEventListener('change', loadGRNItemsFromPO);
  document.getElementById('grn-load-po-btn').addEventListener('click', loadGRNItemsFromPO);
  document.getElementById('grn-load-asn-btn').addEventListener('click', loadGRNItemsFromASN);
  document.getElementById('grn-add-line-btn').addEventListener('click', addGRNLine);
  document.getElementById('grn-create-btn').addEventListener('click', createGRN);
  document.getElementById('grn-inv-amount').addEventListener('input', renderGRNTotals);

  // Stage 42.1.4: drop the per-SKU tracking cache each time the screen is
  // opened, so an item switched to batch-tracked in Setup is picked up on the
  // clerk's next visit rather than surviving until a page reload.
  grnBatchTracked = {};
  grnBatchShelfLife = {};
  grnSerialTracked = {};
  grnCatchWeight = {};

  if (kept && typeof kept === 'object') restoreGRNReceipt(screen, kept);
  globalThis.keepWorkOf?.('grn', () => grnReceiptWork(screen));
  renderGRNLinesList();

  let html = `
    <table>
      <thead>
        <tr><th>GRN #</th><th>PO</th><th>Location</th><th>Lines</th><th>Received / Rejected / Damaged</th><th>Vendor Invoice</th><th>Price Notes</th><th>Status</th></tr>
      </thead>
      <tbody>
  `;
  if (grns.length === 0) {
    html += `<tr><td colspan="8" class="s-306094">No goods receipts yet.</td></tr>`;
  }
  // Newest first (the list API returns creation order), so a receipt just
  // posted - and the notes it raised - is the row at the top.
  grns.forEach(g => {
    let lines = [];
    try { lines = JSON.parse(g.received_items || '[]'); } catch (e) { lines = []; }
    const receivedTotal = lines.reduce((s, l) => s + (Number(l.qty) || 0), 0);
    const rejectedTotal = lines.reduce((s, l) => s + (Number(l.rejected_qty) || 0), 0);
    const damagedTotal = lines.reduce((s, l) => s + (Number(l.damaged_qty) || 0), 0);
    const statusBadge = g.status === 'Approved' ? 'badge-success' : g.status === 'Cancelled' ? 'badge-danger' : 'badge-warning';
    html += `
      <tr>
        <td class="s-355794">${copyableCell(g.code || g.id, g.code || g.id)}</td>
        <td>${(g.po_ids ? String(g.po_ids).split(',') : [g.po_id]).filter(Boolean).map(p => documentSearchLink('PurchaseOrder', p)).join('<br>')}</td>
        <td>${escapeHTMLText(g.location || '')}</td>
        <td>${lines.length}</td>
        <td>${receivedTotal} / ${rejectedTotal} / ${damagedTotal}</td>
        <td>${g.vendor_invoice_no ? copyableCell(g.vendor_invoice_no, g.vendor_invoice_no) : '<span class="text-muted">&mdash;</span>'}${(g.flow === 'steps' ? g.vendor_invoice_amount : g.invoice_total) ? `<div class="text-muted s-6cb285">${formatMoney(g.flow === 'steps' ? g.vendor_invoice_amount : g.invoice_total)}</div>` : ''}</td>
        <td>${grnNotesCell(g)}</td>
        <td><span class="badge ${statusBadge}">${escapeHTMLText(g.flow === 'steps' && g.grn_step !== 'Posted' ? (g.grn_step || g.status || '') : (g.status || ''))}</span><div>${g.flow === 'steps'
          ? `<button class="action-btn" type="button" data-grn-steps-open="${escapeHTMLText(g.id)}">${g.grn_step === 'Posted' ? 'Open' : 'Edit'}</button>`
          : `<button class="action-btn" ${actionAttrs('startVendorInvoiceFromGRN', [g.id, g.po_id])}>Record vendor invoice</button>`} <button class="action-btn" ${actionAttrs('printTransactionDocument', ['GRN', g.id])}>Print</button> <button class="action-btn" hidden data-grn-charges ${actionAttrs('showChargeLinesRow', [g.id])}>Charges</button></div></td>
      </tr>
    `;
  });
  html += `</tbody></table>`;
  const historyEl = document.getElementById('grn-history');
  historyEl.innerHTML = html;
  whenChargeCodesExist(() => historyEl.querySelectorAll('[data-grn-charges]').forEach(b => { b.hidden = false; }));
  historyEl.addEventListener('click', e => {
    const b = e.target.closest('[data-grn-steps-open]');
    if (b) openGRNStepsPage(b.dataset.grnStepsOpen);
  });
  loadGRNInbox();
  txnRestorePane('grn-screen');

  let sourcePO = '';
  try {
    sourcePO = sessionStorage.getItem('stage55-grn-source-po') || '';
    sessionStorage.removeItem('stage55-grn-source-po');
  } catch (_) { /* storage can be disabled */ }
  let sourceGate = '';
  try { sourceGate = sessionStorage.getItem('erp-grn-gate-entry') || ''; sessionStorage.removeItem('erp-grn-gate-entry'); } catch (_) { /* storage can be disabled */ }
  if (sourceGate) await startGRNFromGateEntry(sourceGate);
  if (sourcePO) {
    window.txnShowPane('grn-screen:new'); // "Receive goods" on a PO opens the New page
    document.getElementById('grn-po').value = sourcePO;
    await loadGRNItemsFromPO();
  }
}

// --- Stage 94: goods receipt in steps ---------------------------------------
// The screen has three pages: the list (with the inbox tabs), New goods
// receipt (step 1, Receive) and one receipt's steps. showGRNScreenPage is the
// screen's page switch (txnOnPage): it reopens the receipt a refresh left
// open, and redraws a list a step has changed.
let grnBlindCount = false;
let grnListStale = false;

function showGRNScreenPage(pane) {
  const screen = document.getElementById('grn-screen');
  if (!screen) return;
  const panes = [...screen.querySelectorAll(':scope > [data-pane]')];
  panes.forEach(p => p.classList.toggle('hidden', p.dataset.pane !== pane));
  screen.classList.toggle('txn-aside', !!panes[0] && panes[0].dataset.pane !== pane);
  screen.classList.toggle('txn-on-landing', pane === screen.dataset.landing);
  const crumb = screen.querySelector('.txn-page-only .txn-title');
  if (crumb && pane === 'new') crumb.textContent = 'New goods receipt';
  if (pane === 'history' && grnListStale) {
    grnListStale = false;
    renderView('grn');
    return;
  }
  if (pane === 'steps') {
    const root = document.getElementById('grn-steps-root');
    let id = '';
    try { id = sessionStorage.getItem('grn-steps-open') || ''; } catch (_) { /* storage can be disabled */ }
    if (root && !root.dataset.grnId && id) openGRNStepsPage(id, true);
  }
}

async function openGRNStepsPage(grnId, alreadyShown) {
  try { sessionStorage.setItem('grn-steps-open', grnId); } catch (_) { /* storage can be disabled */ }
  if (!alreadyShown) window.txnShowPane('grn-screen:steps');
  const root = document.getElementById('grn-steps-root');
  if (!root) return;
  root.dataset.grnId = grnId;
  const m = await grnStepsModule();
  await m.openGRNSteps(grnId, root, { onChanged: () => { grnListStale = true; } });
}

// loadGRNInbox draws the inbox tabs over the list: To verify, To price,
// Ready to pay, Done - each with its count and its oldest receipt's age.
async function loadGRNInbox() {
  const el = document.getElementById('grn-inbox');
  if (!el) return;
  const res = await apiFetch('/api/v1/grn-steps');
  if (!res || !res.ok) return;
  const data = await res.json();
  grnBlindCount = !!data.blind_count;
  renderGRNLinesList();
  if (!(data.rows || []).length) return;
  const m = await grnStepsModule();
  m.renderGRNInbox(el, data.rows, id => openGRNStepsPage(id));
}

// grnPendingPOs (410.4, the owner: "show pending po to load" / "Only that
// vendor po should show") is the PO box's list: the picked vendor's approved
// POs with qty left to receive (94.2's server list), less those already on
// this receipt. It replaced the tick-list under the head. grnPOEmpty says why
// the list is empty.
let grnPOEmpty = '';
async function grnPendingPOs(q) {
  const vendorEl = document.getElementById('grn-vendor');
  const vendor = vendorEl.value.trim();
  const name = typedTextOf(vendorEl).trim() || vendor;
  if (!vendor) { grnPOEmpty = 'Pick the vendor first'; return []; }
  const res = await apiFetch(`/api/v1/grn-steps/open-pos?vendor=${encodeURIComponent(vendor)}`);
  if (!res) return null;
  if (!res.ok) { grnPOEmpty = await getErrorMessage(res, "Could not load the vendor's open POs."); return []; }
  const all = (await res.json()) || [];
  const onReceipt = new Set(grnPOs.map(p => p.id));
  const t = String(q || '').trim().toLowerCase();
  const rows = all.filter(p => !onReceipt.has(p.id) && (!t || String(p.code).toLowerCase().includes(t)));
  if (rows.length) { grnPOEmpty = ''; return rows; }
  if (t) grnPOEmpty = `No pending PO of ${name} matches`;
  else if (all.length) grnPOEmpty = `Every pending PO of ${name} is on this receipt`;
  else grnPOEmpty = await grnNoPendingPO(vendor, name);
  return rows;
}

// grnNoPendingPO says why a vendor has nothing to receive: POs still waiting
// for approval, or POs received in full.
async function grnNoPendingPO(vendor, name) {
  const res = await apiFetch(`/api/v1/doc/PurchaseOrder?vendor=${encodeURIComponent(vendor)}&limit=100`);
  const pos = res && res.ok ? ((await res.json()) || []) : [];
  const waiting = pos.filter(p => p.status === 'Draft' || p.status === 'Pending Approval').length;
  const received = pos.filter(p => p.status === 'Approved').length;
  const closed = pos.filter(p => p.status === 'Closed').length;
  return [`No pending PO of ${name}`, waiting && `${waiting} awaiting approval`, received && `${received} received in full`, closed && `${closed} closed`].filter(Boolean).join(' · ');
}

window.startVendorInvoiceFromGRN = function(grnId, poId) {
  try { sessionStorage.setItem('stage55-invoice-source-grn', JSON.stringify({ grnId, poId })); } catch (_) { /* storage can be disabled */ }
  renderView('vendor-invoices');
};

// Stage 118.3 (the user: "Only The vendor name, Design ID, COmb id. Product
// name ... COlor value"): what each line is, in words, read through the PO
// price preview, which already resolves them for any list of SKUs.
const grnItemInfo = {}; // sku -> { name, design, attrs }; {} while being read
const grnAttrCols = [];
async function readGRNItemInfo() {
  const skus = [...new Set(grnLineItems.map(l => l.sku))].filter(s => s && !(s in grnItemInfo));
  if (!skus.length) return;
  skus.forEach(s => { grnItemInfo[s] = {}; });
  const res = await apiFetch('/api/v1/procurement/purchase-order/preview', { method: 'POST', body: JSON.stringify({ items: JSON.stringify(skus.map(sku => ({ sku, qty: 1, rate: 0 }))) }) });
  if (!res || !res.ok) return;
  const prev = await res.json();
  (prev.lines || []).forEach((l, i) => { grnItemInfo[skus[i]] = { name: l.item_name || '', design: l.design || '', attrs: l.attributes || {} }; });
  (prev.attribute_columns || []).forEach(c => { if (!grnAttrCols.some(x => x.code === c.code)) grnAttrCols.push(c); });
  renderGRNLinesList();
}

function renderGRNLinesList() {
  const el = document.getElementById('grn-lines-list');
  if (!el) return;
  readGRNItemInfo();
  const info = sku => grnItemInfo[sku] || {};
  const attrCols = grnAttrCols.filter(c => grnLineItems.some(l => (info(l.sku).attrs || {})[c.code]));
  if (grnLineItems.length === 0) {
    el.innerHTML = `<p class="txn-empty">No lines added yet &mdash; add a PO above, or a line by SKU.</p>`;
    renderGRNTotals();
    return;
  }
  // Stage 42.1.4/42.1.8: the Batch/Expiry and Serials columns each appear
  // only once a line on this receipt actually carries one.
  const grnHasBatches = grnLineItems.some(l => l.batch_no);
  const grnHasSerials = grnLineItems.some(l => l.serial_numbers && l.serial_numbers.length);
  // Stage 62: the PO column appears once a second PO is on the receipt.
  const grnMultiPO = new Set(grnLineItems.map(l => l.po_id).filter(Boolean)).size > 1;
  const askedCell = (line, idx, f) => {
    const v = String((line.item_values || {})[f.key] ?? '');
    const attrs = `data-grn-ask="${idx}" data-key="${escapeHTMLText(f.key)}" aria-label="${escapeHTMLText(f.label)} for ${escapeHTMLText(line.sku)}"`;
    if (f.options && f.options.length) {
      const opts = v && !f.options.includes(v) ? [...f.options, v] : f.options;
      return `<select class="form-select" ${attrs}><option value="">—</option>${opts.map(o => `<option value="${escapeHTMLText(o)}"${o === v ? ' selected' : ''}>${escapeHTMLText(o)}</option>`).join('')}</select>`;
    }
    return `<input class="form-input${f.type === 'Number' ? ' num' : ''}" type="${f.type === 'Number' ? 'number' : 'text'}" step="any" ${attrs} value="${escapeHTMLText(v)}">`;
  };
  // Stage 94.14: rejected / damaged are set on the row; a reason box opens
  // under the qty once it is above 0. A serial-tracked line keeps them
  // fixed - its serial list is tied to the accepted count (remove and re-add).
  const setAsideCell = (line, idx, kind) => {
    const q = Number(line[`${kind}_qty`]) || 0;
    if (line.serial_numbers && line.serial_numbers.length) return q > 0 ? `<span class="badge badge-danger">${q}</span>` : '0';
    const reasonKey = kind === 'rejected' ? 'rejection_reason' : 'damage_reason';
    const reason = String(line[reasonKey] || '');
    return `<input type="number" class="form-input num grn-qty-input" min="0" step="any" data-grn-setaside="${idx}" data-kind="${kind}" value="${q}" aria-label="${kind === 'rejected' ? 'Rejected' : 'Damaged'} qty for ${escapeHTMLText(line.sku)}">`
      + (q > 0 ? `<input type="text" class="form-input grn-reason-input${reason.trim() ? '' : ' grn-reason-missing'}" data-grn-reason="${idx}" data-kind="${kind}" placeholder="Reason" value="${escapeHTMLText(reason)}" aria-label="${kind === 'rejected' ? 'Rejection' : 'Damage'} reason for ${escapeHTMLText(line.sku)}">` : '');
  };
  const grnPriced = grnLineItems.filter(l => grnHas(l.po_rate));
  const grnAllIncl = grnPriced.length > 0 && grnPriced.every(l => l.gst_inclusive);
  el.innerHTML = `
    <table class="grn-lines-table">
      <thead><tr><th class="num">#</th>${grnMultiPO ? '<th>PO</th>' : ''}<th>Product</th><th>Design</th><th>Combination ID</th>${attrCols.map(c => `<th>${escapeHTMLText(c.label)}</th>`).join('')}${grnHasBatches ? '<th>Batch / Expiry</th>' : ''}${grnHasSerials ? '<th>Serials</th>' : ''}${grnAskedFields.map(f => `<th>${escapeHTMLText(f.label)}${f.grn === 'required' ? '<span class="required">*</span>' : ''}</th>`).join('')}${grnBlindCount ? '' : '<th class="num">Ordered</th>'}<th class="num">Received</th><th class="num" title="Received minus rejected and damaged - goes into stock">Accepted</th><th class="num">Rejected</th><th class="num">Damaged</th>${grnBlindCount ? '' : '<th class="num" title="Ordered minus received - still owed on the PO">Short</th><th class="num" title="Received over the PO - keep or return is decided at Verify">Excess</th>'}<th class="num" title="Quantity the vendor's invoice bills">Invoice Qty</th><th class="num" title="Agreed price per unit from the PO${grnAllIncl ? ', incl. GST' : ' (before GST unless the row says incl. GST)'}">PO Rate${grnAllIncl ? ' (incl. GST)' : ''}</th><th class="num" title="Price per unit on the vendor's invoice${grnAllIncl ? ', incl. GST' : ''}">Invoice Rate${grnAllIncl ? ' (incl. GST)' : ''}</th><th class="num" title="Invoice rate x invoice qty">Value${grnAllIncl ? ' (incl. GST)' : ''}</th><th></th></tr></thead>
      <tbody>
        ${grnLineItems.map((line, idx) => {
          const ordered = line.ordered_qty;
          const hasOrdered = ordered !== null && ordered !== undefined && ordered !== '';
          const short = hasOrdered ? Math.max(0, ordered - line.qty) : null;
          const excess = hasOrdered ? Math.max(0, line.qty - ordered) : null;
          const hasPORate = line.po_rate !== undefined && line.po_rate !== null && line.po_rate !== '';
          const poShown = grnShownPORate(line);
          const invRate = grnShownInvRate(line);
          const diff = hasPORate && invRate !== '' ? Number(invRate) - Number(poShown) : 0;
          const inclNote = line.gst_inclusive && !grnAllIncl ? '<div class="text-muted">incl. GST</div>' : '';
          // Stage 94.14: the row's value is what the invoice bills, so the
          // rows add up to the bar's Invoice value.
          const billed = grnBilledQty(line);
          const value = invRate === '' ? null : grnExactRate(line) * billed;
          const billGap = billed - (Number(line.accepted_qty) || 0);
          return `
            <tr${Math.abs(diff) >= 0.005 ? ' class="grn-rate-diff"' : ''}>
              <td class="num text-muted">${idx + 1}</td>
              ${grnMultiPO ? `<td class="s-fc459a">${copyableCell(line.po_id, line.po_id)}</td>` : ''}
              <td>${escapeHTMLText(info(line.sku).name || '')}</td>
              <td>${escapeHTMLText(info(line.sku).design || '') || '<span class="text-muted">&mdash;</span>'}</td>
              <td class="s-355794">${escapeHTMLText(line.sku)}${line.barcode && line.barcode !== line.sku ? `<div><span class="badge badge-secondary s-263f9c">${line.barcode}</span></div>` : ''}</td>
              ${attrCols.map(c => `<td>${escapeHTMLText((info(line.sku).attrs || {})[c.code] || '')}</td>`).join('')}
              ${grnHasBatches ? `<td>${batchCellHTML({ batch_no: line.batch_no, expiry_date: line.expiry_date })}</td>` : ''}
              ${grnHasSerials ? `<td>${line.serial_numbers && line.serial_numbers.length ? `<span class="badge badge-secondary" title="${line.serial_numbers.map(escapeHTMLText).join(', ')}">${line.serial_numbers.length} unit(s)</span>` : ''}</td>` : ''}
              ${grnAskedFields.map(f => `<td>${askedCell(line, idx, f)}</td>`).join('')}
              ${grnBlindCount ? '' : `<td class="num">${hasOrdered ? ordered : '&mdash;'}</td>`}
              <td class="num"><input type="number" class="form-input num grn-qty-input" min="0" step="any" data-grn-recv="${idx}" value="${escapeHTMLText(String(line.qty))}" aria-label="Received qty for ${escapeHTMLText(line.sku)}">${line.pack_factor ? `<div><input type="number" class="form-input num grn-qty-input" min="0" step="any" data-grn-packqty="${idx}" value="${escapeHTMLText(String(line.pack_qty ?? ''))}" aria-label="${escapeHTMLText(line.pack_unit || 'Packs')} received for ${escapeHTMLText(line.sku)}"><div class="po-line-note">${escapeHTMLText(line.pack_unit || 'Packs')} &times; ${escapeHTMLText(String(line.pack_factor))}</div></div>` : ''}</td>
              <td class="num grn-calc">${line.accepted_qty}</td>
              <td class="num">${setAsideCell(line, idx, 'rejected')}</td>
              <td class="num">${setAsideCell(line, idx, 'damaged')}</td>
              ${grnBlindCount ? '' : `<td class="num grn-calc">${short === null ? '&mdash;' : short > 0 ? `<span class="badge badge-warning">${short}</span>` : '0'}</td>
              <td class="num grn-calc">${excess === null ? '&mdash;' : excess > 0 ? `<span class="badge badge-warning">${excess}</span>` : '0'}</td>`}
              <td class="num"><input type="number" class="form-input num grn-qty-input" min="0" step="any" data-grn-invqty="${idx}" value="${escapeHTMLText(String(line.invoice_qty ?? line.qty))}" aria-label="Invoice qty for ${escapeHTMLText(line.sku)}">${Math.abs(billGap) > 0.0001 ? `<div class="grn-rate-delta up">${billGap > 0 ? '+' : '&minus;'}${Math.round(Math.abs(billGap) * 1000) / 1000} vs accepted</div>` : ''}</td>
              <td class="num">${hasPORate ? formatMoney(poShown) + inclNote : '<span class="text-muted">&mdash;</span>'}</td>
              <td class="num"><input type="number" class="form-input num grn-rate-input" min="0" step="0.01" data-grn-rate="${idx}" value="${escapeHTMLText(String(invRate))}" aria-label="Invoice rate for ${escapeHTMLText(line.sku)}">${line.pack_factor ? `<div><input type="number" class="form-input num grn-rate-input" min="0" step="any" data-grn-packrate="${idx}" value="${escapeHTMLText(String(line.invoice_pack_rate ?? ''))}" aria-label="Price per ${escapeHTMLText(line.pack_unit || 'pack')} for ${escapeHTMLText(line.sku)}"><div class="po-line-note">Per ${escapeHTMLText(line.pack_unit || 'pack')}</div></div>` : ''}${Math.abs(diff) >= 0.005 ? `<div class="grn-rate-delta ${diff > 0 ? 'up' : 'down'}">${diff > 0 ? '+' : '&minus;'}${formatMoney(Math.abs(diff))} vs PO</div>` : ''}</td>
              <td class="num">${value === null ? '<span class="text-muted">&mdash;</span>' : formatMoney(value)}</td>
              <td><button class="action-btn action-btn-danger" type="button" ${actionAttrs('removeGRNLine', [idx])}>Remove</button></td>
            </tr>
          `;
        }).join('')}
      </tbody>
    </table>
  `;
  el.querySelectorAll('[data-grn-ask]').forEach(input => {
    input.addEventListener('change', () => {
      const line = grnLineItems[Number(input.dataset.grnAsk)];
      const v = String(input.value || '').trim();
      line.item_values = { ...(line.item_values || {}) };
      if (v) line.item_values[input.dataset.key] = v; else delete line.item_values[input.dataset.key];
    });
  });
  // Stage 94.2: what actually arrived, keyed against the PO qty. The invoice
  // qty follows it unless it was typed on its own.
  el.querySelectorAll('[data-grn-recv]').forEach(input => {
    input.addEventListener('change', () => {
      const i = Number(input.getAttribute('data-grn-recv'));
      const line = grnLineItems[i];
      const v = input.value.trim();
      const n = Number(v);
      const setAside = (Number(line.rejected_qty) || 0) + (Number(line.damaged_qty) || 0);
      if (v === '' || isNaN(n) || n < setAside) { input.value = line.qty; return; }
      if (line.invoice_qty === undefined || Number(line.invoice_qty) === Number(line.qty)) line.invoice_qty = n;
      line.qty = n;
      delete line.pack_qty; // typed in pieces: the pieces win
      line.accepted_qty = n - setAside;
      renderGRNLinesList();
    });
  });
  // Stage 148.35: packs received; the pieces follow, the server converts again on save.
  el.querySelectorAll('[data-grn-packqty]').forEach(input => {
    input.addEventListener('change', () => {
      const line = grnLineItems[Number(input.getAttribute('data-grn-packqty'))];
      const n = Number(input.value);
      if (!line || input.value.trim() === '' || isNaN(n) || n < 0) { if (line) delete line.pack_qty; renderGRNLinesList(); return; }
      const pcs = Math.round(n * line.pack_factor * 10000) / 10000;
      const setAside = (Number(line.rejected_qty) || 0) + (Number(line.damaged_qty) || 0);
      if (pcs < setAside) { input.value = line.pack_qty ?? ''; return; }
      if (line.invoice_qty === undefined || Number(line.invoice_qty) === Number(line.qty)) line.invoice_qty = pcs;
      line.pack_qty = n; line.qty = pcs; line.accepted_qty = pcs - setAside;
      renderGRNLinesList();
    });
  });
  // Stage 94.2: the vendor's invoice qty, when it differs from what arrived.
  el.querySelectorAll('[data-grn-invqty]').forEach(input => {
    input.addEventListener('change', () => {
      const i = Number(input.getAttribute('data-grn-invqty'));
      const v = input.value.trim();
      if (v === '' || isNaN(Number(v)) || Number(v) < 0) { input.value = grnLineItems[i].invoice_qty ?? grnLineItems[i].qty; return; }
      grnLineItems[i].invoice_qty = Number(v);
      renderGRNLinesList();
    });
  });
  // Stage 94.14: rejected / damaged on the row. Together they can't exceed
  // what arrived; accepted is what is left. Back to 0 clears the reason.
  el.querySelectorAll('[data-grn-setaside]').forEach(input => {
    input.addEventListener('change', () => {
      const i = Number(input.dataset.grnSetaside);
      const kind = input.dataset.kind;
      const line = grnLineItems[i];
      const other = kind === 'rejected' ? (Number(line.damaged_qty) || 0) : (Number(line.rejected_qty) || 0);
      const v = input.value.trim();
      const n = v === '' ? 0 : Number(v);
      if (isNaN(n) || n < 0 || n + other > Number(line.qty)) { input.value = Number(line[`${kind}_qty`]) || 0; return; }
      line[`${kind}_qty`] = n;
      if (n === 0) line[kind === 'rejected' ? 'rejection_reason' : 'damage_reason'] = '';
      line.accepted_qty = Number(line.qty) - n - other;
      renderGRNLinesList();
      if (n > 0) document.querySelector(`[data-grn-reason="${i}"][data-kind="${kind}"]`)?.focus();
    });
  });
  el.querySelectorAll('[data-grn-reason]').forEach(input => {
    input.addEventListener('input', () => {
      const line = grnLineItems[Number(input.dataset.grnReason)];
      line[input.dataset.kind === 'rejected' ? 'rejection_reason' : 'damage_reason'] = input.value.trim();
      input.classList.toggle('grn-reason-missing', !input.value.trim());
    });
  });
  el.querySelectorAll('[data-grn-rate]').forEach(input => {
    input.addEventListener('change', () => {
      const i = Number(input.getAttribute('data-grn-rate'));
      const v = input.value.trim();
      if (v !== '' && (isNaN(Number(v)) || Number(v) < 0)) { input.value = grnShownInvRate(grnLineItems[i]) ?? ''; return; }
      delete grnLineItems[i].invoice_pack_rate; // typed by the piece: the piece price wins
      grnSetInvRate(grnLineItems[i], v === '' ? '' : grnR2(Number(v)));
      renderGRNLinesList();
    });
  });
  // Stage 148.35: the vendor's price per pack; the price a piece follows.
  el.querySelectorAll('[data-grn-packrate]').forEach(input => {
    input.addEventListener('change', () => {
      const line = grnLineItems[Number(input.getAttribute('data-grn-packrate'))];
      const n = Number(input.value);
      if (!line) return;
      if (input.value.trim() === '' || isNaN(n) || n < 0) delete line.invoice_pack_rate;
      else { line.invoice_pack_rate = n; grnSetInvRate(line, grnR2(n / line.pack_factor)); }
      renderGRNLinesList();
    });
  });
  renderGRNTotals();
}

// grnNotesCell lists the debit / credit notes a posted GRN raised for its
// price differences (Stage 62), each printable.
function grnNotesCell(g) {
  const parts = [];
  if (g.debit_note_id) parts.push(`<div>Debit <span class="copyable-cell"><button class="link-btn" type="button" ${actionAttrs('printTransactionDocument', ['DebitNote', g.debit_note_id])}>${escapeHTMLText(g.debit_note_id)}</button>${copyableCell('', g.debit_note_id)}</span></div>`);
  if (g.vendor_credit_note_id) parts.push(`<div>Credit <span class="copyable-cell"><button class="link-btn" type="button" ${actionAttrs('printTransactionDocument', ['VendorCreditNote', g.vendor_credit_note_id])}>${escapeHTMLText(g.vendor_credit_note_id)}</button>${copyableCell('', g.vendor_credit_note_id)}</span></div>`);
  return parts.length ? parts.join('') : '<span class="text-muted">&mdash;</span>';
}

// renderGRNTotals is the "section to see" the difference: value at PO price,
// value at invoice price with GST, the vendor's typed invoice amount, and the
// notes the receipt will raise. Accepted qty only - rejected and damaged units
// are not owed (they go back on a Purchase Return). GST here is an estimate
// at each line's PO GST rate; the server prices the saved receipt itself.
function renderGRNTotals() {
  const el = document.getElementById('grn-totals');
  const notesEl = document.getElementById('grn-notes-preview');
  if (!el) return;
  // Stage 68: the bar's summary - lines and accepted units always, the money
  // once a line is priced; the note preview is the one-line notice below.
  const accepted = grnLineItems.reduce((s, l) => s + (Number(l.accepted_qty) || 0), 0);
  const count = grnLineItems.length ? `<span><b>${grnLineItems.length}</b> line${grnLineItems.length === 1 ? '' : 's'} · Accepted <b>${accepted}</b></span>` : '';
  const priced = grnLineItems.filter(l => l.po_rate !== undefined && l.po_rate !== '' && l.po_rate !== null);
  if (grnLineItems.length === 0 || priced.length === 0) {
    el.innerHTML = count || '<span>Add a PO or a line to see the totals.</span>';
    if (notesEl) notesEl.innerHTML = '';
    return;
  }
  let poValue = 0, invValue = 0, invGST = 0, up = 0, down = 0;
  grnLineItems.forEach(l => {
    const acc = Number(l.accepted_qty) || 0;
    const hasPO = l.po_rate !== undefined && l.po_rate !== '' && l.po_rate !== null;
    const inv = Number(grnShownInvRate(l)) || 0;
    const k = l.gst_inclusive ? 1 : grnGSTFactor(l);
    // Stage 94: the invoice is what it bills - its own qty, not what arrived.
    const billed = grnBilledQty(l);
    const poExact = Number(l.po_pack_rate) > 0 && Number(l.pack_factor) > 0 ? Number(l.po_pack_rate) / Number(l.pack_factor) : 0; // Stage 148.35
    if (hasPO) poValue += l.gst_inclusive ? (poExact || Number(l.po_rate_incl)) * acc / grnGSTFactor(l) : (poExact || Number(l.po_rate)) * acc;
    const m = grnLineMoney(l, billed);
    invValue += m.taxable;
    invGST += m.gst;
    if (hasPO) {
      const d = (inv - Number(grnShownPORate(l))) * acc * k;
      if (d > 0.004) up += d; else if (d < -0.004) down += -d;
    }
  });
  const invTotal = invValue + invGST;
  const typedRaw = document.getElementById('grn-inv-amount')?.value || '';
  const typed = typedRaw === '' ? null : Number(typedRaw);
  const gap = typed === null ? null : typed - invTotal;
  const gapBad = gap !== null && Math.abs(gap) >= 1;
  el.innerHTML = `${count}
    <span title="Value at PO price">PO value <b>${formatMoney(poValue)}</b></span>
    <span title="Value at invoice price">Invoice value <b>${formatMoney(invValue)}</b></span>
    <span>GST ≈ <b>${formatMoney(invGST)}</b></span>
    ${typed === null ? '' : `<span class="${gapBad ? 'grn-gap' : ''}" title="Vendor invoice amount minus these lines">Invoice − lines <b>${formatMoney(gap)}</b></span>`}
    <span class="txn-total" title="Invoice value incl. GST">${formatMoney(invTotal)}</span>`;
  // Stage 94.14: lines whose invoice bills other than the accepted qty, and
  // lines that brought more than the PO asked for.
  const billMismatch = grnLineItems.filter(l => Math.abs(grnBilledQty(l) - (Number(l.accepted_qty) || 0)) > 0.0001)
    .map(l => `${l.sku} (billed ${grnBilledQty(l)}, accepted ${Number(l.accepted_qty) || 0})`);
  const excessLines = grnBlindCount ? [] : grnLineItems.filter(l => l.ordered_qty !== null && l.ordered_qty !== undefined && l.ordered_qty !== '' && Number(l.qty) > Number(l.ordered_qty))
    .map(l => `${l.sku} (+${Number(l.qty) - Number(l.ordered_qty)})`);
  // Stage 94: nothing is settled here - Verify sets what was really received
  // and at what price, and the note is invoice total against that.
  if (notesEl) notesEl.innerHTML = `
      ${up > 0.004 || down > 0.004 ? `<span class="text-muted">Invoice prices differ from the PO on some lines.</span>` : '<span class="text-muted">Invoice prices match the PO.</span>'}
      ${gapBad ? `<span class="grn-gap-note">The bill's total and the items do not add up (${formatMoney(Math.abs(gap))} ${gap < 0 ? 'less' : 'more'} than the items). Verify waits until they match.</span>` : ''}
      ${billMismatch.length ? `<span class="grn-gap-note">Invoice qty is not the accepted qty on ${billMismatch.map(escapeHTMLText).join(', ')}. Check the vendor's invoice before saving.</span>` : ''}
      ${excessLines.length ? `<span class="text-muted">More than the PO arrived on ${excessLines.map(escapeHTMLText).join(', ')}. Keep or return is decided at Verify.</span>` : ''}`;
}

// grnBilledQty is the qty the vendor's invoice bills for a line - its own
// invoice qty once typed, otherwise what arrived.
// Stage 110.1: a line from a PO whose prices include GST shows and takes its
// PO rate, invoice rate and value incl. GST, as the PO does. invoice_rate
// stays the ex-GST rate the server prices stock with; invoice_rate_incl is
// what was typed.
const grnHas = v => v !== '' && v !== undefined && v !== null;
const grnR2 = v => Math.round(v * 100) / 100;
function grnGSTFactor(l) { return 1 + (Number(l.gst_rate) || 0) / 100; }
function grnShownPORate(l) { return l.gst_inclusive ? l.po_rate_incl : l.po_rate; }
function grnShownInvRate(l) {
  if (l.gst_inclusive) return grnHas(l.invoice_rate_incl) ? Number(l.invoice_rate_incl) : (grnHas(l.invoice_rate) ? grnR2(Number(l.invoice_rate) * grnGSTFactor(l)) : l.po_rate_incl);
  return grnHas(l.invoice_rate) ? l.invoice_rate : (grnHas(l.po_rate) ? l.po_rate : '');
}
function grnSetInvRate(l, v) {
  if (!l.gst_inclusive) { l.invoice_rate = v; return; }
  l.invoice_rate_incl = v;
  l.invoice_rate = v === '' ? '' : (Math.abs(v - Number(l.po_rate_incl)) < 0.005 ? l.po_rate : grnR2(v / grnGSTFactor(l)));
}
// grnExactRate is the shown rate, or a pack price's exact rate a piece while the
// box still shows it (Stage 148.35): 50 of 144 at Rs 1,000 is Rs 50,000, not 49,968.
function grnExactRate(l) {
  const shown = Number(grnShownInvRate(l)) || 0;
  const exact = Number(l.invoice_pack_rate) > 0 && Number(l.pack_factor) > 0 ? Number(l.invoice_pack_rate) / Number(l.pack_factor) : 0;
  return exact && Math.abs(grnR2(exact) - shown) < 0.005 ? exact : shown;
}
// grnLineMoney is a line's taxable value and GST for qty units at its invoice rate.
function grnLineMoney(l, qty) {
  const shown = grnExactRate(l);
  if (l.gst_inclusive) {
    const gross = shown * qty;
    const taxable = gross / grnGSTFactor(l);
    return { taxable, gst: gross - taxable };
  }
  return { taxable: shown * qty, gst: shown * qty * ((Number(l.gst_rate) || 0) / 100) };
}

function grnBilledQty(l) {
  return l.invoice_qty === undefined || l.invoice_qty === '' || l.invoice_qty === null ? (Number(l.qty) || 0) : Number(l.invoice_qty);
}

// renderGRNPOChips shows the POs on this receipt, each removable (with its lines).
function renderGRNPOChips() {
  const el = document.getElementById('grn-po-chips');
  if (!el) return;
  el.innerHTML = grnPOs.map((p, i) => `
    <span class="grn-po-chip">${escapeHTMLText(p.label)}
      <button type="button" class="grn-po-chip-x" ${actionAttrs('removeGRNPO', [i])} aria-label="Remove ${escapeHTMLText(p.label)}">&times;</button>
    </span>`).join('');
  const vendorEl = document.getElementById('grn-vendor');
  if (vendorEl) {
    // Stage 94.2: once a PO is on the receipt, its vendor is the receipt's -
    // and stays so until Reset (118.2), even if that PO is taken off again.
    if (grnPOs.length && grnPOs[0].vendor) vendorEl.value = grnPOs[0].vendor;
    if (grnPOs.length) vendorEl.readOnly = true;
  }
}

window.removeGRNPO = function(i) {
  const p = grnPOs[i];
  if (!p) return;
  grnPOs.splice(i, 1);
  grnLineItems = grnLineItems.filter(l => l.po_id !== p.id);
  Object.keys(grnPOLineContext).forEach(sku => { if (grnPOLineContext[sku].po_id === p.id) delete grnPOLineContext[sku]; });
  renderGRNPOChips();
  renderGRNLinesList();
};

// Best-effort barcode lookup for the line-list preview badge - falls back
// to the SKU itself on any miss, same degrade-gracefully behavior
// engines.PrintStickers already uses server-side for an unregistered SKU.
async function lookupGRNBarcode(sku) {
  const item = await findGRNItem(sku);
  return (item && item.barcode) || sku;
}

// findGRNItem (356.1): the line box holds an Item code once a pick commits,
// but its change event can fire on the name shown before that, a scan puts a
// barcode there, and an Item's id is not always its code - so /doc/Item/<box>
// answered 404. Ask by code, then exact name, then barcode (equality filters);
// a name two items share stays unknown, and the server's own check decides.
async function findGRNItem(text) {
  const t = String(text || '').trim();
  if (!t) return null;
  for (const field of ['code', 'name', 'barcode']) {
    const res = await apiFetch(`/api/v1/doc/Item?${field}=${encodeURIComponent(t)}&limit=2`).catch(() => null);
    const rows = res && res.ok ? await res.json().catch(() => null) : null;
    if (Array.isArray(rows) && rows.length === 1) return rows[0];
    if (Array.isArray(rows) && rows.length > 1) return null;
  }
  return null;
}

// grnScanBeep: one short tone per counted unit (Stage 94.2), quiet when the
// browser has no audio.
let grnAudio = null;
function grnScanBeep() {
  try {
    grnAudio = grnAudio || new (window.AudioContext || window.webkitAudioContext)();
    const osc = grnAudio.createOscillator();
    const gain = grnAudio.createGain();
    osc.frequency.value = 1200;
    gain.gain.value = 0.05;
    osc.connect(gain).connect(grnAudio.destination);
    osc.start();
    osc.stop(grnAudio.currentTime + 0.06);
  } catch (_) { /* no audio - counting still works */ }
}

async function addGRNLine() {
  const skuEl = document.getElementById('grn-line-sku');
  const orderedEl = document.getElementById('grn-line-ordered');
  const receivedEl = document.getElementById('grn-line-received');
  const rejectedEl = document.getElementById('grn-line-rejected');
  const reasonEl = document.getElementById('grn-line-reject-reason');
  const damagedEl = document.getElementById('grn-line-damaged');
  const damageReasonEl = document.getElementById('grn-line-damage-reason');
  const errorEl = document.getElementById('grn-form-error');
  errorEl.classList.add('hidden');

  const sku = skuEl.value.trim();
  const ordered = orderedEl.value === '' ? null : parseInt(orderedEl.value, 10);
  const qty = parseInt(receivedEl.value, 10);
  const rejectedQty = parseInt(rejectedEl.value, 10) || 0;
  const rejectionReason = reasonEl.value.trim();
  const damagedQty = parseInt(damagedEl.value, 10) || 0;
  const damageReason = damageReasonEl.value.trim();

  // Stage 94.2: a scan of an item already on the receipt, with no qty typed,
  // counts one more unit of it - received, accepted and (unless the invoice
  // qty was typed separately) invoiced - with a short beep.
  if (sku && receivedEl.value === '') {
    const lower = sku.toLowerCase();
    const line = grnLineItems.find(l => String(l.sku).toLowerCase() === lower || String(l.barcode || '').toLowerCase() === lower);
    if (line) {
      const before = Number(line.qty) || 0;
      if (line.invoice_qty === undefined || Number(line.invoice_qty) === before) line.invoice_qty = before + 1;
      line.qty = before + 1;
      line.accepted_qty = (Number(line.accepted_qty) || 0) + 1;
      skuEl.value = '';
      grnScanBeep();
      renderGRNLinesList();
      skuEl.focus();
      return;
    }
  }
  if (!sku || isNaN(qty) || qty < 0) return;
  if (rejectedQty + damagedQty > qty) {
    errorEl.textContent = 'Rejected plus Damaged qty cannot exceed Received qty.';
    errorEl.classList.remove('hidden');
    return;
  }
  if (rejectedQty > 0 && !rejectionReason) {
    errorEl.textContent = 'A rejection reason is required when Rejected qty is greater than 0.';
    errorEl.classList.remove('hidden');
    return;
  }
  if (damagedQty > 0 && !damageReason) {
    errorEl.textContent = 'A damage reason is required when Damaged qty is greater than 0.';
    errorEl.classList.remove('hidden');
    return;
  }

  // Stage 42.1.4: batch capture. The mandatory check is repeated server-side
  // in PostGRNReceiptWithQC (INVENT-0115) - this copy exists only so the clerk
  // finds out while the carton is still in their hands, not after posting.
  const batchEl = document.getElementById('grn-line-batch');
  const mfgEl = document.getElementById('grn-line-mfg');
  const expiryEl = document.getElementById('grn-line-expiry');
  const supplierBatchEl = document.getElementById('grn-line-supplier-batch');
  const batchNo = (batchEl?.value || '').trim();
  const mfgDate = (mfgEl?.value || '').trim();
  const expiryDate = (expiryEl?.value || '').trim();
  const supplierBatch = (supplierBatchEl?.value || '').trim();

  if (grnBatchTracked[sku] && !batchNo) {
    errorEl.textContent = `${sku} is batch-tracked - enter the batch/lot number printed on the carton before adding this line.`;
    errorEl.classList.remove('hidden');
    return;
  }
  if (mfgDate && expiryDate && expiryDate <= mfgDate) {
    errorEl.textContent = 'Expiry date must be after the manufacture date.';
    errorEl.classList.remove('hidden');
    return;
  }

  // Stage 42.1.8: serial capture. Same "server re-checks, this copy is so the
  // clerk finds out with the carton still in hand" reasoning as batch above -
  // the server-side gate is ValidateReceiptSerialLine (INVENT-0115).
  const serialsEl = document.getElementById('grn-line-serials');
  const acceptedQty = qty - rejectedQty - damagedQty;
  const serialNumbers = (serialsEl?.value || '')
    .split(/[\n,]/).map(s => s.trim()).filter(Boolean);
  if (grnSerialTracked[sku] && acceptedQty > 0) {
    const unique = new Set(serialNumbers);
    if (unique.size !== serialNumbers.length) {
      errorEl.textContent = `${sku} has a serial number listed more than once - each unit needs its own serial number.`;
      errorEl.classList.remove('hidden');
      return;
    }
    if (serialNumbers.length !== acceptedQty) {
      errorEl.textContent = `${sku} is serial-tracked - ${acceptedQty} unit(s) accepted but ${serialNumbers.length} serial number(s) entered. List exactly one per accepted unit.`;
      errorEl.classList.remove('hidden');
      return;
    }
  }

  // Stage 42.3.7: catch weight + dimensions. The mandatory check is repeated
  // server-side in ValidateReceiptCatchWeightLine (GOODSR-0098) - same
  // "clerk finds out with the carton still in hand" reasoning as batch/
  // serial above.
  const weightEl = document.getElementById('grn-line-weight');
  const weightUomEl = document.getElementById('grn-line-weight-uom');
  const lengthEl = document.getElementById('grn-line-length');
  const widthEl = document.getElementById('grn-line-width');
  const heightEl = document.getElementById('grn-line-height');
  const dimUomEl = document.getElementById('grn-line-dim-uom');
  const actualWeight = (weightEl?.value || '') === '' ? null : parseFloat(weightEl.value);
  const weightUom = (weightUomEl?.value || '').trim();
  const length = (lengthEl?.value || '') === '' ? null : parseFloat(lengthEl.value);
  const width = (widthEl?.value || '') === '' ? null : parseFloat(widthEl.value);
  const height = (heightEl?.value || '') === '' ? null : parseFloat(heightEl.value);
  const dimUom = (dimUomEl?.value || '').trim();

  if (grnCatchWeight[sku] && (actualWeight === null || actualWeight <= 0)) {
    errorEl.textContent = `${sku} is a catch weight item - enter the actual weight before adding this line.`;
    errorEl.classList.remove('hidden');
    return;
  }

  const barcode = await lookupGRNBarcode(sku);
  const line = {
    sku, ordered_qty: ordered, qty,
    accepted_qty: acceptedQty,
    rejected_qty: rejectedQty,
    rejection_reason: rejectionReason,
    damaged_qty: damagedQty,
    damage_reason: damageReason,
    barcode
  };
  // Only set when present, so a non-traceability receipt posts the exact same
  // received_items JSON it always has.
  if (batchNo) line.batch_no = batchNo;
  if (mfgDate) line.mfg_date = mfgDate;
  if (expiryDate) line.expiry_date = expiryDate;
  if (supplierBatch) line.supplier_batch = supplierBatch;
  if (serialNumbers.length) line.serial_numbers = serialNumbers;
  if (actualWeight !== null) line.actual_weight = actualWeight;
  if (weightUom) line.weight_uom = weightUom;
  if (length !== null) line.length = length;
  if (width !== null) line.width = width;
  if (height !== null) line.height = height;
  if (dimUom) line.dim_uom = dimUom;
  const poLine = grnPOLineContext[sku];
  if (poLine && !poLine.ambiguous) {
    line.po_id = poLine.po_id;
    if (poLine.po_rate !== undefined) Object.assign(line, { po_rate: poLine.po_rate, gst_rate: poLine.gst_rate, invoice_rate: poLine.po_rate,
      ...(poLine.gst_inclusive ? { gst_inclusive: true, po_rate_incl: poLine.po_rate_incl, invoice_rate_incl: poLine.po_rate_incl } : {}) });
  }
  grnLineItems.push(line);

  skuEl.value = '';
  orderedEl.value = '';
  receivedEl.value = '';
  rejectedEl.value = '0';
  reasonEl.value = '';
  damagedEl.value = '0';
  damageReasonEl.value = '';
  if (batchEl) batchEl.value = '';
  if (mfgEl) mfgEl.value = '';
  if (expiryEl) expiryEl.value = '';
  if (supplierBatchEl) supplierBatchEl.value = '';
  if (serialsEl) serialsEl.value = '';
  if (weightEl) weightEl.value = '';
  if (weightUomEl) weightUomEl.value = '';
  if (lengthEl) lengthEl.value = '';
  if (widthEl) widthEl.value = '';
  if (heightEl) heightEl.value = '';
  if (dimUomEl) dimUomEl.value = '';
  populateGRNBatchRow();
  renderGRNLinesList();
}

// Stage 42.1.4: which SKUs are batch-tracked, cached per screen visit so
// re-typing the same SKU does not re-fetch the Item. Keyed by SKU, value is
// the boolean - an absent key means "not looked up yet".
let grnBatchTracked = {};

// populateGRNBatchRow shows or hides the batch/lot row for whatever SKU is
// currently in the line field, and says WHY it is showing - a receiving clerk
// should not have to know which items someone configured as batch-tracked.
async function populateGRNBatchRow() {
  const row = document.getElementById('grn-batch-row');
  const note = document.getElementById('grn-batch-note');
  const batchEl = document.getElementById('grn-line-batch');
  const serialRow = document.getElementById('grn-serial-row');
  const serialNote = document.getElementById('grn-serial-note');
  if (!row) return;
  const sku = (document.getElementById('grn-line-sku')?.value || '').trim();
  if (!sku) {
    row.classList.add('hidden');
    if (serialRow) serialRow.classList.add('hidden');
    return;
  }

  if (!(sku in grnBatchTracked)) {
    // A miss here is "unknown", never "not tracked" - the server-side gate
    // still catches a genuinely batch-tracked item whose lookup failed.
    // 356.1: found by code, name or barcode, not by id (findGRNItem).
    const item = await findGRNItem(sku);
    let mode = '';
    let shelfLife = 0;
    let catchWeight = false;
    if (item) {
      mode = item.tracking_mode || '';
      shelfLife = Number(item.shelf_life_days) || 0;
      catchWeight = item.is_catch_weight === 'Yes';
    }
    grnBatchTracked[sku] = (mode === 'Batch' || mode === 'Batch and Serial');
    grnBatchShelfLife[sku] = shelfLife;
    grnSerialTracked[sku] = (mode === 'Serial' || mode === 'Batch and Serial');
    grnCatchWeight[sku] = catchWeight;
  }

  const tracked = grnBatchTracked[sku];
  row.classList.remove('hidden');
  if (batchEl) batchEl.placeholder = tracked ? 'required for this item' : 'auto if blank';
  if (note) {
    const shelfLife = grnBatchShelfLife[sku] || 0;
    note.innerHTML = tracked
      ? `<b>${escapeHTMLText(sku)}</b> is batch-tracked &mdash; a lot number is required.${shelfLife > 0 ? ` If you enter a manufacture date and leave Expiry blank, expiry is derived as manufacture + ${shelfLife} days.` : ''}`
      : `<b>${escapeHTMLText(sku)}</b> is not batch-tracked. Leave Batch / Lot No blank and it gets a batch number with today's date (e.g. B-261015-0001) when the GRN is saved - unless batch numbers are switched off for it - or type your own.`;
  }

  // Stage 42.1.8: the serial row only shows for a Serial / Batch and Serial
  // item - unlike the batch row above, which stays visible (but optional)
  // for every item, since recording a stray serial on an untracked item has
  // no use the way a stray batch number does.
  const serialTracked = grnSerialTracked[sku];
  if (serialRow) serialRow.classList.toggle('hidden', !serialTracked);
  if (serialNote && serialTracked) {
    serialNote.innerHTML = `<b>${escapeHTMLText(sku)}</b> is serial-tracked &mdash; list exactly one serial number per accepted unit.`;
  }

  // Stage 42.3.7: catch weight. The row itself always shows (dimensions are
  // a free capture for any item), but only a catch-weight item's note/
  // placeholder says weight is required - addGRNLine is what actually
  // enforces it.
  const catchWeight = grnCatchWeight[sku];
  const weightEl = document.getElementById('grn-line-weight');
  const weightNote = document.getElementById('grn-weight-note');
  if (weightEl) weightEl.placeholder = catchWeight ? 'required for this item' : 'optional';
  if (weightNote) {
    weightNote.innerHTML = catchWeight
      ? `<b>${escapeHTMLText(sku)}</b> is a catch weight item &mdash; the actual weight is required.`
      : '';
  }
}

// Shelf life per SKU, cached alongside grnBatchTracked, so the note above can
// explain the derive-expiry-from-manufacture-date behaviour concretely rather
// than in the abstract.
let grnBatchShelfLife = {};

// Stage 42.1.8: which SKUs are serial-tracked, same per-screen-visit cache
// shape as grnBatchTracked.
let grnSerialTracked = {};

// Stage 42.3.7: which SKUs are catch-weight items, same per-screen-visit
// cache shape as grnBatchTracked.
let grnCatchWeight = {};

window.removeGRNLine = function(idx) {
  grnLineItems.splice(idx, 1);
  renderGRNLinesList();
};

// loadGRNItemsFromPO pre-fills lines from the PO's own "items" JSON (Received
// Qty defaulting to the ordered qty - the common case where everything
// ordered showed up intact; the maker adjusts Received/Rejected per line for
// any actual variance before posting). A PO with no item lines at all is not
// an error here, it just falls through to manual line entry below - but that
// is now the exception rather than the rule: Stage 40.1 rebuilt the PO
// composer to save real lines (poDraftPayload sends items: JSON.stringify
// (lines), and savePurchaseOrder refuses a PO with none), so only POs raised
// before 40.1, or created through the API without lines, arrive empty. The
// note this comment used to carry - "the PO create screen only ever saves
// items: '[]'" - described the pre-40.1 screen and was left stale; it cost a
// later session a wrong first hypothesis, hence this correction.
// Reentrancy-guarded: this fires from both the PO field's own 'change'
// event (typeahead pick, or tabbing off a typed value) and the explicit
// "Load Items from PO" button, so a user picking a PO and immediately
// clicking the button (or a script driving both in the same tick) can
// launch two overlapping calls - each does `grnLineItems = []` then awaits
// a barcode lookup per line, so an interleaved second call's reset/pushes
// land on the same shared array the first call resumes into, duplicating
// every line. Caught live while verifying this screen (Playwright triggered
// exactly this sequence), not a theoretical case.
let grnPOLoadInFlight = false;
async function loadGRNItemsFromPO() {
  if (grnPOLoadInFlight) return;
  grnPOLoadInFlight = true;
  try {
    await loadGRNItemsFromPOInner();
  } finally {
    grnPOLoadInFlight = false;
  }
}

// Stage 84.2: the PO box shows the PO's number, never its internal id (on
// older POs the id is not the number). The id it was loaded by is kept on
// the box, so loading and posting still use the id.
function showGRNPOInBox(id, label) {
  const el = document.getElementById('grn-po');
  el.value = label;
  el.dataset.poLabel = label;
  el.dataset.poId = id;
}

function grnPOBoxRef() {
  const el = document.getElementById('grn-po');
  const typed = el.value.trim();
  return typed && typed === el.dataset.poLabel ? (el.dataset.poId || typed) : typed;
}

// fetchGRNSourcePO reads a PO by id, else by its number (what the box's
// picker fills in). undefined = the request itself was cut off.
async function fetchGRNSourcePO(ref) {
  const byId = await apiFetch(`/api/v1/doc/PurchaseOrder/${encodeURIComponent(ref)}`);
  if (!byId) return undefined;
  if (byId.ok) return byId.json();
  const search = await apiFetch(`/api/v1/doc/PurchaseOrder?q=${encodeURIComponent(ref)}&limit=10`);
  if (!search || !search.ok) return null;
  const lower = ref.toLowerCase();
  const hit = ((await search.json()) || []).find(d => [d.po_number, d.code, d.id].some(v => String(v || '').toLowerCase() === lower));
  if (!hit || !hit.id) return null;
  const res = await apiFetch(`/api/v1/doc/PurchaseOrder/${encodeURIComponent(hit.id)}`);
  return res && res.ok ? res.json() : null;
}

async function loadGRNItemsFromPOInner() {
  const poId = grnPOBoxRef();
  const noteEl = document.getElementById('grn-po-note');
  if (!poId) { noteEl.textContent = ''; return; }

  const po = await fetchGRNSourcePO(poId);
  if (po === undefined) return;
  if (!po) {
    noteEl.textContent = 'Could not find that PO - enter lines manually below.';
    return;
  }
  const poKey = po.id || poId;
  const poLabel = po.po_number || po.code || poKey;
  const poVendor = po.vendor || po.vendor_id || '';
  showGRNPOInBox(poKey, poLabel);

  // Stage 62: several POs may go on one receipt, but only of one vendor
  // (GOODSR-0318 on the server says the same).
  if (grnPOs.some(p => p.id === poKey)) {
    noteEl.textContent = `PO ${poLabel} is already on this receipt.`;
    document.getElementById('grn-po').value = '';
    return;
  }
  const vendorBox = document.getElementById('grn-vendor');
  const receiptVendor = (grnPOs[0] && grnPOs[0].vendor) || (vendorBox.readOnly ? vendorBox.value : '');
  if (poVendor && receiptVendor && poVendor !== receiptVendor) {
    const nameOf = async v => linkDisplayName(await lookupLinkDoc('Vendor', v)) || v;
    noteEl.textContent = `PO ${poLabel} is for ${await nameOf(poVendor)}, but this receipt is for ${await nameOf(receiptVendor)}. Receive it on its own goods receipt, or Reset to start over.`;
    return;
  }

  const locationEl = document.getElementById('grn-location');
  if (!locationEl.value && (po.location || po.target_warehouse)) {
    locationEl.value = po.target_warehouse || po.location;
    syncGRNStockTo();
  }

  let items = [];
  try { items = JSON.parse(po.items || '[]'); } catch (e) { items = []; }
  if (items.length === 0) {
    noteEl.textContent = `PO ${poLabel} has no recorded item lines - add lines manually below.`;
    return;
  }

  // PO rate and GST rate per SKU, ex-GST, from the same preview the PO screen
  // shows - the server re-reads them on save, so this is display only.
  const rates = {};
  const prevRes = await apiFetch('/api/v1/procurement/purchase-order/preview', {
    method: 'POST',
    body: JSON.stringify({ vendor: poVendor, vendor_id: poVendor, location: po.location || '', target_warehouse: po.target_warehouse || '', items: po.items || '[]', gst_mode: po.gst_mode || '' })
  });
  if (prevRes && prevRes.ok) {
    const prev = await prevRes.json();
    const acc = {};
    const incl = prev.gst_mode === 'Inclusive';
    (prev.lines || []).forEach(l => {
      if (!l.sku || l.error || !(l.qty > 0)) return;
      const a = acc[l.sku] || (acc[l.sku] = { taxable: 0, gross: 0, qty: 0, gst: 0 });
      a.taxable += Number(l.taxable) || 0; a.gross += Number(l.line_total) || 0; a.qty += Number(l.qty) || 0; a.gst = Number(l.gst_rate) || 0;
    });
    Object.keys(acc).forEach(sku => {
      rates[sku] = { rate: grnR2(acc[sku].taxable / acc[sku].qty), gst: acc[sku].gst, ...(incl ? { incl: true, gross: grnR2(acc[sku].gross / acc[sku].qty) } : {}) };
    });
  }

  // Stage 73.2.4 (D05): the open quantity comes from the server - ordered
  // less ACCEPTED (a rejected unit stays open for its replacement) less any
  // short-closed balance - so this screen and the receipt check agree.
  const openBySku = {};
  let recGRNs = [];
  const recRes = await apiFetch(`/api/v1/procurement/purchase-order/${encodeURIComponent(poKey)}/reconciliation`);
  if (recRes && recRes.ok) {
    const rec = await recRes.json();
    if (rec.status === 'Closed') {
      noteEl.textContent = `PO ${poLabel} is closed${rec.short_closed ? ' (short-closed)' : ''} - nothing more can be received against it.`;
      return;
    }
    (rec.lines || []).forEach(l => { openBySku[l.sku] = Number(l.open) || 0; });
    recGRNs = rec.grns || [];
  }

  let added = 0, closed = 0;
  const seenSku = {};
  for (const it of items) {
    const sku = it.sku || it.item_id || '';
    if (!sku || seenSku[sku]) continue;
    seenSku[sku] = true;
    const orderedQty = items.filter(x => (x.sku || x.item_id) === sku).reduce((n, x) => n + (Number(x.qty) || 0), 0);
    const open = sku in openBySku ? openBySku[sku] : orderedQty;
    if (open <= 0) { closed++; continue; }
    const barcode = await lookupGRNBarcode(sku);
    const r = rates[sku];
    const known = grnPOLineContext[sku];
    grnPOLineContext[sku] = known && known.po_id !== poKey ? { ambiguous: true }
      : { po_id: poKey, ...(r ? { po_rate: r.rate, gst_rate: r.gst, ...(r.incl ? { gst_inclusive: true, po_rate_incl: r.gross } : {}) } : {}) };
    // Stage 114.5 (the user: "If i type mrp, It should go to grn and but
    // overwritten"): the PO line's MRP fills the MRP step's box, still editable.
    const poMRP = Number((items.find(x => (x.sku || x.item_id) === sku && Number(x.mrp) > 0) || {}).mrp) || 0;
    grnLineItems.push({
      po_id: poKey, sku, ordered_qty: open, qty: open, accepted_qty: open, rejected_qty: 0, rejection_reason: '', damaged_qty: 0, damage_reason: '', barcode,
      ...(poMRP ? { mrp: poMRP } : {}),
      ...(Number(it.pack_factor) > 0 ? { pack_unit: it.pack_unit || '', pack_factor: Number(it.pack_factor),
        ...(Number.isInteger(open / Number(it.pack_factor)) ? { pack_qty: open / Number(it.pack_factor) } : {}),
        ...(Number(it.pack_rate) > 0 && items.filter(x => (x.sku || x.item_id) === sku).length === 1 ? { invoice_pack_rate: Number(it.pack_rate), po_pack_rate: Number(it.pack_rate) } : {}) } : {}), // Stage 148.35
      ...(r ? { po_rate: r.rate, gst_rate: r.gst, invoice_rate: r.rate, ...(r.incl ? { gst_inclusive: true, po_rate_incl: r.gross, invoice_rate_incl: r.gross } : {}) } : {})
    });
    added++;
  }
  if (added === 0) {
    // 410.3 (the owner: "loading is not working in grn"): a PO received in
    // full says on which receipt, in a popup, and offers its balance.
    document.getElementById('grn-po').value = '';
    if (!closed) { noteEl.textContent = `PO ${poLabel} has nothing left to receive.`; return; }
    noteEl.textContent = '';
    const on = recGRNs.map(g => g.number || g.id).filter(Boolean).join(', ');
    if (await showCustomConfirm(`PO ${poLabel} is received in full${on ? ` on ${on}` : ''}. Open its balance?`, 'Nothing to receive')) window.showPOBalance(poKey);
    return;
  }
  grnPOs.push({ id: poKey, label: poLabel, vendor: poVendor });
  grnLoadedASNId = '';
  document.getElementById('grn-po').value = '';
  noteEl.textContent = `Loaded ${added} open line(s) from PO ${poLabel}${closed ? ` (${closed} already fully received)` : ''}. Add another PO of the same vendor, or adjust quantities and invoice rates, then Save receipt.`;
  renderGRNPOChips();
  renderGRNLinesList();
}

// loadGRNItemsFromASN (26.5.1) mirrors loadGRNItemsFromPOInner exactly, off
// ASN's expected_items instead of a PO's items - the ASN's own po_id is
// used to fill the PO Reference field too if it isn't already set, so the
// GRN still cross-checks against the right PO (validateASNRules already
// confirmed at ASN-creation time that these SKUs belong to that PO).
async function loadGRNItemsFromASN() {
  const asnId = document.getElementById('grn-asn').value.trim();
  const noteEl = document.getElementById('grn-asn-note');
  if (!asnId) { noteEl.textContent = ''; return; }

  const res = await apiFetch(`/api/v1/doc/ASN/${encodeURIComponent(asnId)}`);
  if (!res) return;
  if (!res.ok) {
    noteEl.textContent = 'Could not find that ASN - enter lines manually below.';
    return;
  }
  const asn = await res.json();

  const poEl = document.getElementById('grn-po');
  if (!poEl.value && asn.po_id) {
    poEl.value = asn.po_id;
    const po = await fetchGRNSourcePO(asn.po_id);
    if (po) showGRNPOInBox(po.id || asn.po_id, po.po_number || po.code || asn.po_id);
  }

  let items = [];
  try { items = JSON.parse(asn.expected_items || '[]'); } catch (e) { items = []; }
  if (items.length === 0) {
    noteEl.textContent = `ASN ${asnId} has no recorded expected items - add lines manually below.`;
    return;
  }

  grnLineItems = [];
  grnPOs = [];
  grnPOLineContext = {};
  renderGRNPOChips();
  for (const it of items) {
    const sku = it.sku || '';
    const expectedQty = Number(it.qty) || 0;
    if (!sku) continue;
    const barcode = await lookupGRNBarcode(sku);
    grnLineItems.push({ sku, ordered_qty: expectedQty, qty: expectedQty, accepted_qty: expectedQty, rejected_qty: 0, rejection_reason: '', damaged_qty: 0, damage_reason: '', barcode });
  }
  grnLoadedASNId = asnId;
  noteEl.textContent = `Loaded ${grnLineItems.length} line(s) from ASN ${asnId}. Adjust Received/Rejected/Damaged qty for any variance, then Save receipt.`;
  renderGRNLinesList();
}

// BLD-036: same double-submit guard as the generic record form and PO
// composer - a slow post (or a repeat click on "Post Receipt" before the
// first response returns) used to be able to post two GRNs from one intent.
async function createGRN() {
  await guardAgainstDoubleSubmit(document.getElementById('grn-create-btn'), 'Saving...', createGRNInner);
}

async function createGRNInner() {
  const errorEl = document.getElementById('grn-form-error');
  errorEl.classList.add('hidden');

  // Stage 62: the POs added above; a PO typed but not added (or one an ASN
  // filled in) still counts as the receipt's PO.
  const typedPO = grnPOBoxRef();
  const poIds = grnPOs.length ? grnPOs.map(p => p.id) : (typedPO ? [typedPO] : []);
  const poId = poIds.join(', ');
  const location = document.getElementById('grn-location').value.trim();
  // Stage 148.38: where the setting is on, a reason stands in for the PO.
  const beforePOBox = document.getElementById('grn-before-po-reason');
  const beforePOReason = poIds.length === 0 && beforePOBox ? beforePOBox.value : '';

  if ((poIds.length === 0 && !beforePOReason) || !location || grnLineItems.length === 0) {
    errorEl.textContent = beforePOBox
      ? 'A Purchase Order or a reason, the Receiving Location, and at least one line item are all required.'
      : 'A Purchase Order, the Receiving Location, and at least one line item are all required.';
    errorEl.classList.remove('hidden');
    return;
  }
  // Stage 94.2: the vendor's invoice is keyed in full - number, date and
  // total - and the receipt saves as step 1; nothing posts until step 4.
  const invNo = document.getElementById('grn-inv-no').value.trim();
  const invDate = document.getElementById('grn-inv-date').value;
  const invAmountRaw = document.getElementById('grn-inv-amount').value.trim();
  if (!invNo || !invDate || invAmountRaw === '' || isNaN(Number(invAmountRaw)) || Number(invAmountRaw) <= 0) {
    errorEl.textContent = "Enter the vendor invoice number, date and total (incl. GST) from the vendor's invoice.";
    errorEl.classList.remove('hidden');
    return;
  }
  // Stage 94.14: rejected / damaged set on the row need their reason too.
  const noReason = grnLineItems.find(l => (Number(l.rejected_qty) > 0 && !String(l.rejection_reason || '').trim()) || (Number(l.damaged_qty) > 0 && !String(l.damage_reason || '').trim()));
  if (noReason) {
    errorEl.textContent = `${noReason.sku}: enter the reason for the rejected or damaged qty.`;
    errorEl.classList.remove('hidden');
    return;
  }

  // 496.6: a received qty or invoice rate far from this item's history asks first.
  const { confirmUnusual } = await import('./unusual-check.js' + new URL(import.meta.url).search);
  if (!await confirmUnusual('GRN', { vendor: beforePOReason ? document.getElementById('grn-vendor').value.trim() : '', received_items: grnLineItems })) return;

  const res = await apiFetch('/api/v1/doc/GRN', {
    method: 'POST',
    body: JSON.stringify({
      flow: 'steps',
      ...(beforePOReason
        ? { before_po_reason: beforePOReason, vendor: document.getElementById('grn-vendor').value.trim() }
        : { po_id: poIds[0], po_ids: poIds.join(',') }),
      asn_id: grnLoadedASNId || undefined,
      location,
      vendor_invoice_no: invNo,
      vendor_invoice_date: invDate,
      vendor_invoice_amount: Number(invAmountRaw),
      ...grnLogisticsPayload(),
      received_items: JSON.stringify(grnLineItems.map(l => ({ ...l, po_id: l.po_id || poIds[0] }))),
      ...(document.getElementById('grn-memo')?.value ? { memo_stock: 'Yes' } : {}),
      ...readStockFromTo(document.getElementById('grn-screen'))
    })
  });
  if (!res) return;
  if (!res.ok) {
    errorEl.textContent = await getErrorMessage(res, 'Failed to save the goods receipt.');
    errorEl.classList.remove('hidden');
    return;
  }
  let saved = {};
  try { saved = await res.json(); } catch (e) { saved = {}; }
  showToast(`Goods receipt saved - nothing is in stock yet. Verify it next.`, { variant: 'success' });
  const memoBox = document.getElementById('grn-memo');
  if (memoBox) memoBox.value = ''; // never carried to the next receipt: it changes who owns the goods
  grnLineItems = [];
  grnPOs = [];
  grnListStale = true;
  grnGateEntryId = '';
  // 446.2: saved, so no longer kept. The New page is drawn afresh from the list.
  grnReceiptSaved = true;
  globalThis.keepWorkNow?.();
  if (saved.id) {
    await openGRNStepsPage(saved.id, false);
    return;
  }
  txnDone('grn-screen');
  renderView('grn');
}

// Stage 26.5.1: ASN (Advance Shipment Notice) capture - a lightweight
// counterpart to the GRN Workbench above (same line-list pattern, just
// sku/expected_qty instead of a full accept/reject/damage split, since an
// ASN is what the vendor SAID is coming, not what actually arrived).
let asnLineItems = [];

async function renderASNView(container) {
  const res = await apiFetch('/api/v1/doc/ASN');
  if (!res) return;
  if (!res.ok) { renderErrorPanel(container, 'Failed to load ASNs.', () => renderView('asn')); return; }
  const asns = await res.json();
  asnLineItems = [];

  const formPanel = document.createElement('div');
  formPanel.className = 'table-panel';
  formPanel.style.padding = '24px';
  formPanel.style.marginBottom = '24px';
  // ASN's asn_number/status/location fields (and the Expected/Received/
  // Cancelled status vocabulary) are the doctype's original, pre-Stage-26.5
  // fields (db/migrations/migration.sql) - reused here rather than duplicated, per
  // this repo's "extend the existing doctype, don't build a parallel one"
  // rule. po_id/vendor/carrier/tracking_number/expected_date/expected_items
  // are this Stage's additive fields.
  formPanel.innerHTML = `
    <div class="s-608a43">
      ${autoNumberField('ASN Number', 'ASN', '160px')}
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-po">PO Reference</label>
        <input type="text" id="asn-po" class="form-input s-0a9e77" autocomplete="off">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-location">Location</label>
        <input type="text" id="asn-location" class="form-input s-21b277" autocomplete="off">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-vendor">Vendor</label>
        <input type="text" id="asn-vendor" class="form-input s-0a9e77" autocomplete="off">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-carrier">Carrier</label>
        <input type="text" id="asn-carrier" class="form-input s-27652d">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-tracking">Tracking Number</label>
        <input type="text" id="asn-tracking" class="form-input s-0a9e77">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-expected-date">Expected Date</label>
        <input type="date" id="asn-expected-date" class="form-input s-0a9e77">
      </div>
    </div>
    <div class="s-a46e91">
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-line-sku">SKU</label>
        <input type="text" id="asn-line-sku" class="form-input s-0a9e77" autocomplete="off">
      </div>
      <div class="form-group s-50435f">
        <label class="form-label" for="asn-line-qty">Expected Qty</label>
        <input type="number" id="asn-line-qty" class="form-input s-da190a" min="1">
      </div>
      <button class="btn btn-outline" id="asn-add-line-btn" type="button">Add Line</button>
    </div>
    <div id="asn-lines-list" class="s-53321a"></div>
    <div id="asn-form-error" class="login-error hidden s-5beb8f"></div>
    <button class="btn btn-primary" id="asn-create-btn">Save ASN</button>
  `;

  const listPanel = document.createElement('div');
  listPanel.className = 'table-panel';
  let html = `
    <table>
      <thead><tr><th>ASN #</th><th>PO</th><th>Location</th><th>Vendor</th><th>Carrier</th><th>Expected Date</th><th>Lines</th><th>Status</th></tr></thead>
      <tbody>
  `;
  if (asns.length === 0) {
    html += `<tr><td colspan="8" class="s-306094">No ASNs yet.</td></tr>`;
  }
  asns.forEach(a => {
    let lines = [];
    try { lines = JSON.parse(a.expected_items || '[]'); } catch (e) { lines = []; }
    html += `
      <tr>
        <td class="s-355794">${copyableCell(a.asn_number || a.id, a.asn_number || a.id)}</td>
        <td>${copyableCell(a.po_id || a.po_number, a.po_id || a.po_number)}</td>
        <td>${escapeHTMLText(a.location || '')}</td>
        <td>${escapeHTMLText(a.vendor || '')}</td>
        <td>${escapeHTMLText(a.carrier || '')}</td>
        <td>${escapeHTMLText(a.expected_date || '')}</td>
        <td>${lines.length}</td>
        <td><span class="badge badge-secondary">${escapeHTMLText(a.status)}</span></td>
      </tr>
    `;
  });
  html += `</tbody></table>`;
  listPanel.innerHTML = html;
  // Stage 69: the ASN list is the page; + New ASN opens the form as a page of
  // its own (txn-screen.js, the standard ERP shape).
  container.appendChild(txnPagedSection({ id: 'asn-screen', title: 'Advance Shipment Notices (ASN)', page: 'New ASN',
    count: asns.length, newLabel: 'New ASN', form: formPanel, list: listPanel }));
  txnRestorePane('asn-screen');

  attachLinkTypeahead(document.getElementById('asn-po'), 'PurchaseOrder', { valueFields: ['po_number', 'code', 'id'] });
  attachLinkTypeahead(document.getElementById('asn-location'), 'Location');
  attachLinkTypeahead(document.getElementById('asn-vendor'), 'Vendor');
  attachLinkTypeahead(document.getElementById('asn-line-sku'), 'Item');
  document.getElementById('asn-add-line-btn').addEventListener('click', addASNLine);
  document.getElementById('asn-create-btn').addEventListener('click', createASN);
  renderASNLinesList();
}

function renderASNLinesList() {
  const el = document.getElementById('asn-lines-list');
  if (!el) return;
  if (asnLineItems.length === 0) {
    el.innerHTML = `<p class="s-8cef07">No lines added yet.</p>`;
    return;
  }
  el.innerHTML = `
    <table class="s-6b1f0d">
      <thead><tr><th>SKU</th><th>Expected Qty</th><th></th></tr></thead>
      <tbody>
        ${asnLineItems.map((line, idx) => `
          <tr>
            <td class="s-355794">${line.sku}</td>
            <td>${line.qty}</td>
            <td><button class="action-btn action-btn-danger" type="button" ${actionAttrs('removeASNLine', [idx])}>Remove</button></td>
          </tr>
        `).join('')}
      </tbody>
    </table>
  `;
}

function addASNLine() {
  const skuEl = document.getElementById('asn-line-sku');
  const qtyEl = document.getElementById('asn-line-qty');
  const sku = skuEl.value.trim();
  const qty = parseInt(qtyEl.value, 10);
  if (!sku || isNaN(qty) || qty <= 0) return;
  asnLineItems.push({ sku, qty });
  skuEl.value = '';
  qtyEl.value = '';
  renderASNLinesList();
}

window.removeASNLine = function(idx) {
  asnLineItems.splice(idx, 1);
  renderASNLinesList();
};

async function createASN() {
  // BLD-036: guard against a double-click creating two ASNs.
  await guardAgainstDoubleSubmit(document.getElementById('asn-create-btn'), 'Saving...', createASNInner);
}

async function createASNInner() {
  const errorEl = document.getElementById('asn-form-error');
  errorEl.classList.add('hidden');

  const poId = document.getElementById('asn-po').value.trim();
  const location = document.getElementById('asn-location').value.trim();
  if (!poId || !location || asnLineItems.length === 0) {
    errorEl.textContent = 'PO Reference, Location, and at least one line item are all required.';
    errorEl.classList.remove('hidden');
    return;
  }

  // asn_number is issued server-side from the ASN series (Stage 30.6).
  // po_number stays the referenced PO's number - despite the name it is this
  // ASN's link to its purchase order, not its own identifier.
  const res = await apiFetch('/api/v1/doc/ASN', {
    method: 'POST',
    body: JSON.stringify({
      po_number: poId,
      po_id: poId,
      location,
      vendor: document.getElementById('asn-vendor').value.trim(),
      carrier: document.getElementById('asn-carrier').value.trim(),
      tracking_number: document.getElementById('asn-tracking').value.trim(),
      expected_date: document.getElementById('asn-expected-date').value,
      expected_items: JSON.stringify(asnLineItems),
      status: 'Expected'
    })
  });
  if (!res) return;
  if (!res.ok) {
    errorEl.textContent = await getErrorMessage(res, 'Failed to save ASN.');
    errorEl.classList.remove('hidden');
    return;
  }
  txnDone('asn-screen');
  renderView('asn');
}

// Purchase Return (Stage 57.15): return goods to the vendor against the GRN
// they arrived on. The return is an ordinary PurchaseReturn document (saved
// through the generic doc API, which checks it against the GRN); this screen
// adds what that form cannot: the GRN's returnable lines, and Post, which
// moves the stock out and raises the vendor's debit note.
let prtContext = null;

async function renderPurchaseReturnsView(container) {
  const [listRes, ctxRes, grnRes, reasonPicker] = await Promise.all([
    apiFetch('/api/v1/doc/PurchaseReturn'),
    apiFetch('/api/v1/procurement/purchase-returns/context'),
    apiFetch('/api/v1/doc/GRN'),
    import('./reason-picker.js' + TRADE_DOCS_QUERY).catch(() => null)
  ]);
  // Stage 74.1.1: the reason codes for a return to the vendor.
  const prtReasons = reasonPicker ? await reasonPicker.loadReasons('Purchase Return') : null;
  if (!listRes || !ctxRes || !grnRes) return;
  if (!listRes.ok || !ctxRes.ok) {
    renderErrorPanel(container, 'Failed to load purchase returns.', () => renderView('purchase-returns'));
    return;
  }
  const returns = await listRes.json();
  const approvalRequired = !!(await ctxRes.json()).approval_required;
  const grns = grnRes.ok ? (await grnRes.json()).filter(g => g.status !== 'Cancelled') : [];
  prtContext = null;

  const badge = s => s === 'Posted' ? 'badge-success' : (s === 'Cancelled' || s === 'Rejected') ? 'badge-danger' : 'badge-secondary';
  const actions = r => {
    const out = [];
    if ((r.status === 'Draft' && !approvalRequired) || r.status === 'Approved') {
      out.push(`<button class="action-btn" ${actionAttrs('postPurchaseReturn', [r.id])}>Post</button>`);
    }
    if (r.status === 'Draft' && approvalRequired) {
      out.push(`<button class="action-btn" ${actionAttrs('submitPurchaseReturnForApproval', [r.id])}>Submit for approval</button>`);
    }
    if (r.status === 'Draft' || r.status === 'Rejected') {
      out.push(`<button class="action-btn" ${actionAttrs('cancelPurchaseReturn', [r.id])}>Cancel</button>`);
    }
    // Stage 71: the Return to Vendor print (trade-docs.js).
    if (r.status !== 'Cancelled') {
      out.push(`<button class="action-btn" ${actionAttrs('printTransactionDocument', ['PurchaseReturn', r.id])}>Print</button>`);
    }
    return out.join(' ');
  };

  // Stage 68: the frozen transaction layout (txn-screen.css). Stage 69: opens
  // on the list; New is its own page, switched in place so a half-entered
  // return survives a look at the list.
  const screen = document.createElement('div');
  screen.className = 'txn-screen';
  screen.id = 'prt-screen';
  screen.dataset.landing = 'history';
  screen.innerHTML = `
    <div class="txn-bar">
      ${txnPageTitle({ screen: 'prt-screen', title: 'Purchase Return', page: 'New purchase return', count: returns.length })}
      ${txnContext()}${txnStockFromTo('Purchase Return', 'txn-main-only')}
      ${txnNewButton({ screen: 'prt-screen', label: 'New Purchase Return' })}
      <div id="prt-sum" class="txn-sum txn-main-only"><span>Choose a GRN to see what can be returned.</span></div>
      <div class="txn-actions txn-main-only">
        <div id="prt-form-error" class="login-error hidden"></div>
        <button class="btn btn-primary" id="prt-save-btn" disabled title="${approvalRequired
          ? 'Returns need approval before they can be posted.'
          : 'Saved as a Draft; nothing moves until you Post it.'}">Save Return</button>
      </div>
    </div>

    <div class="txn-pane" data-pane="new">
      <div class="txn-head">
        <div class="form-group">
          <label class="form-label" for="prt-grn">Goods Receipt (GRN)<span class="required">*</span></label>
          <select id="prt-grn" class="form-input">
            <option value="">Choose the GRN the goods came in on</option>
            ${grns.map(g => `<option value="${escapeHTMLText(g.id)}">${escapeHTMLText(g.id)}${g.vendor ? ' - ' + escapeHTMLText(g.vendor) : ''}${g.po_id ? ' (PO ' + escapeHTMLText(g.po_id) + ')' : ''}</option>`).join('')}
          </select>
        </div>
        <div class="form-group">
          <label class="form-label" for="prt-reason-code">Reason for Return<span class="required">*</span></label>
          ${reasonPicker ? reasonPicker.reasonSelectHTML(prtReasons, { attrs: 'id="prt-reason-code"', label: 'Reason for return' }) : ''}
          <input type="text" id="prt-reason" class="form-input" placeholder="${reasonPicker ? 'note (optional)' : 'e.g. wrong size supplied, QC rejected'}" autocomplete="off" aria-label="Reason for return, note">
        </div>
      </div>
      <div class="txn-grid"><div id="prt-lines" class="txn-empty">Choose a GRN to see what can be returned.</div></div>
    </div>

    <div class="txn-pane hidden" data-pane="history">
      <div class="txn-grid">
        <table>
          <thead><tr><th>Return #</th><th>GRN</th><th>Vendor</th><th>Reason</th><th>Value (ex-GST)</th><th>Debit Note</th><th>Status</th><th>Actions</th></tr></thead>
          <tbody>
            ${returns.length === 0
              ? `<tr><td colspan="8" class="s-306094">No purchase returns yet.</td></tr>`
              : returns.map(r => `
                <tr>
                  <td class="s-355794">${copyableCell(r.code || r.id, r.code || r.id)}</td>
                  <td class="s-355794">${copyableCell(r.grn_id, r.grn_id)}</td>
                  <td>${escapeHTMLText(r.vendor_id || '')}</td>
                  <td>${escapeHTMLText(r.reason || '')}</td>
                  <td>${formatMoney(r.total_amount || 0)}</td>
                  <td class="s-355794">${copyableCell(r.debit_note_id, r.debit_note_id)}</td>
                  <td><span class="badge ${badge(r.status)}">${escapeHTMLText(r.status || '')}</span></td>
                  <td>${actions(r)}</td>
                </tr>`).join('')}
          </tbody>
        </table>
      </div>
    </div>
  `;
  container.appendChild(screen);

  document.getElementById('prt-grn').addEventListener('change', e => loadPurchaseReturnLines(e.target.value));
  document.getElementById('prt-save-btn').addEventListener('click', savePurchaseReturn);
  document.getElementById('prt-lines').addEventListener('input', renderPurchaseReturnSum);
  txnRestorePane('prt-screen');
}

// renderPurchaseReturnSum is the bar's summary for the return being keyed in:
// lines and units going back, and their value at cost (display only - the
// server values the saved return itself).
function renderPurchaseReturnSum() {
  const el = document.getElementById('prt-sum');
  if (!el || !prtContext) return;
  let lines = 0, units = 0, value = 0;
  document.querySelectorAll('.prt-qty').forEach(input => {
    const qty = Number(input.value) || 0;
    if (qty <= 0) return;
    const l = prtContext.lines[Number(input.dataset.line)] || {};
    lines += 1;
    units += qty;
    if (l.stock_bucket === 'Accepted') value += qty * (Number(l.unit_cost) || 0);
  });
  el.innerHTML = `<span><b>${lines}</b> line${lines === 1 ? '' : 's'} · Units <b>${units}</b></span>
    <span class="txn-total" title="Value going back, ex-GST">${txnMoney(value)}</span>`;
}

async function loadPurchaseReturnLines(grnID) {
  const linesEl = document.getElementById('prt-lines');
  const saveBtn = document.getElementById('prt-save-btn');
  document.getElementById('prt-form-error').classList.add('hidden');
  prtContext = null;
  saveBtn.disabled = true;
  linesEl.className = 'txn-empty';
  const sumEl = document.getElementById('prt-sum');
  if (sumEl) sumEl.innerHTML = '<span>Choose a GRN to see what can be returned.</span>';
  if (!grnID) {
    linesEl.textContent = 'Choose a GRN to see what can be returned.';
    return;
  }
  linesEl.textContent = 'Loading...';
  const res = await apiFetch(`/api/v1/procurement/purchase-returns/context?grn_id=${encodeURIComponent(grnID)}`);
  if (!res) return;
  if (!res.ok) {
    linesEl.textContent = await getErrorMessage(res, 'Could not load that GRN.');
    return;
  }
  prtContext = (await res.json()).returnable;
  // Stage 106.5: the From for the store the goods leave.
  const prtScreen = document.getElementById('prt-screen');
  if (prtScreen) mountStockFromTo(prtScreen, prtContext.location || '');
  const lines = prtContext.lines || [];
  if (!lines.some(l => l.returnable > 0)) {
    linesEl.textContent = `Nothing left to return on ${grnID} - everything it received is already on a purchase return.`;
    return;
  }
  linesEl.className = '';
  linesEl.innerHTML = `
    <div class="txn-hint prt-context">Vendor <b data-link-doctype="Vendor" data-link-ref="${escapeHTMLText(prtContext.vendor_id || '')}">${escapeHTMLText(prtContext.vendor_id || '-')}</b>, returning from <b data-link-doctype="Location" data-link-ref="${escapeHTMLText(prtContext.location || '')}">${escapeHTMLText(prtContext.location || '-')}</b>.</div>
    <table>
      <thead><tr><th>SKU</th><th>Lot</th><th>Stock</th><th>Received</th><th>Returned</th><th>On open returns</th><th>Can return</th><th>Unit cost (ex-GST)</th><th>Return qty</th></tr></thead>
      <tbody>
        ${lines.map((l, i) => `
          <tr>
            <td class="s-355794">${escapeHTMLText(l.sku)}</td>
            <td class="s-355794">${escapeHTMLText(l.batch_no || '')}</td>
            <td>${escapeHTMLText(l.stock_bucket)}</td>
            <td>${l.received}</td>
            <td>${l.returned}</td>
            <td>${l.on_open_returns}</td>
            <td><b>${l.returnable}</b></td>
            <td>${l.stock_bucket === 'Accepted' ? formatMoney(l.unit_cost) : '<span title="Set aside at receipt and never costed, so it carries no debit note value">-</span>'}</td>
            <td><input type="number" class="form-input prt-qty s-34deaa" data-line="${i}" min="0" max="${l.returnable}" step="1" value="0" ${l.returnable > 0 ? '' : 'disabled'} aria-label="Return quantity for ${escapeHTMLText(l.sku)}"></td>
          </tr>`).join('')}
      </tbody>
    </table>
  `;
  saveBtn.disabled = false;
  renderPurchaseReturnSum();
}

// Stage 106.5: the GRN's To follows its receiving store.
function syncGRNStockTo() {
  const screen = document.getElementById('grn-screen');
  if (screen) mountStockFromTo(screen, document.getElementById('grn-location')?.value.trim() || '');
}

async function savePurchaseReturn() {
  const errorEl = document.getElementById('prt-form-error');
  errorEl.classList.add('hidden');
  const showError = msg => { errorEl.textContent = msg; errorEl.classList.remove('hidden'); };
  if (!prtContext) { showError('Choose a GRN first.'); return; }
  const reason = document.getElementById('prt-reason').value.trim();
  const reasonCode = (document.getElementById('prt-reason-code') || {}).value || '';
  if (!reason && !reasonCode) { showError('Choose or type the reason the goods are going back.'); return; }
  const items = [];
  document.querySelectorAll('.prt-qty').forEach(input => {
    const qty = Number(input.value);
    if (qty > 0) {
      const l = prtContext.lines[Number(input.dataset.line)];
      items.push({ sku: l.sku, batch_no: l.batch_no || '', stock_bucket: l.stock_bucket, qty });
    }
  });
  if (items.length === 0) { showError('Enter a return quantity on at least one line.'); return; }

  const res = await apiFetch('/api/v1/doc/PurchaseReturn', {
    method: 'POST',
    body: JSON.stringify({ grn_id: prtContext.grn_id, reason, reason_code: reasonCode || undefined, return_items: JSON.stringify(items), status: 'Draft',
      ...readStockFromTo(document.getElementById('prt-screen')) })
  });
  if (!res) return;
  if (!res.ok) { showError(await getErrorMessage(res, 'Failed to save the purchase return.')); return; }
  const saved = await res.json();
  showToast(`Purchase return ${saved.id} saved as a draft.`, { variant: 'info' });
  txnDone('prt-screen');
  renderView('purchase-returns');
}

async function postPurchaseReturn(id) {
  const confirmed = await showCustomConfirm(`Post purchase return ${id}? The stock leaves now and the vendor's debit note is raised and posted. This cannot be undone.`, 'Confirm Post');
  if (!confirmed) return;
  const res = await apiFetch(`/api/v1/procurement/purchase-returns/${encodeURIComponent(id)}/post`, { method: 'POST' });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to post the purchase return.'); return; }
  const result = await res.json();
  if (result.pending_approval) {
    showToast(`Purchase return ${id} needs approval - the reason is high severity. Nothing has moved yet.`, { variant: 'info' });
    renderView('purchase-returns');
    return;
  }
  if (result.debit_note_warning) {
    showToast(result.debit_note_warning, { variant: 'error', title: 'Debit note not posted' });
  } else if (result.debit_note_id) {
    const gstNote = result.gst_reversed ? ` Input GST of ${formatMoney(result.gst_reversed)} already claimed on these goods was reversed.` : '';
    showToast(`Posted. Debit note ${result.debit_note_id} for ${formatMoney(result.return_value)} raised and posted to the vendor.${gstNote}`, { variant: 'success' });
  } else {
    showToast('Posted. Only set-aside (rejected/damaged) stock went back, so no debit note was needed.', { variant: 'success' });
  }
  renderView('purchase-returns');
}

async function submitPurchaseReturnForApproval(id) {
  const res = await apiFetch('/api/v1/approval/submit', { method: 'POST', body: JSON.stringify({ doctype: 'PurchaseReturn', document_id: id }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to submit for approval.'); return; }
  showToast(`Purchase return ${id} submitted for approval.`, { variant: 'info' });
  renderView('purchase-returns');
}

async function cancelPurchaseReturn(id) {
  const confirmed = await showCustomConfirm(`Cancel purchase return ${id}? Its quantities become returnable again.`, 'Cancel Return');
  if (!confirmed) return;
  const getRes = await apiFetch(`/api/v1/doc/PurchaseReturn/${encodeURIComponent(id)}`);
  if (!getRes) return;
  if (!getRes.ok) { await showApiError(getRes, 'Failed to load the purchase return.'); return; }
  const doc = await getRes.json();
  doc.status = 'Cancelled';
  const res = await apiFetch(`/api/v1/doc/PurchaseReturn/${encodeURIComponent(id)}`, { method: 'POST', body: JSON.stringify(doc) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Failed to cancel the purchase return.'); return; }
  renderView('purchase-returns');
}

export { billChargeEntryRow, showChargeLinesRow, renderApprovalsView, decideApproval, decideApprovalInner, newPODraft, renderPurchaseOrdersView, renderPOComposer, renderPOLines, schedulePOPreview, runPOPreview, poDraftPayload, renderPOSupplyBanner, renderPOTotals, savePurchaseOrder, savePurchaseOrderInner, submitPOForApproval, submitDocForApproval, submitQualityInspectionForApproval, sendSubcontractOrder, receiveSubcontractOrder, mergeCustomerRow, renderGRNWorkbenchView, renderGRNLinesList, lookupGRNBarcode, addGRNLine, populateGRNBatchRow, loadGRNItemsFromPO, loadGRNItemsFromPOInner, loadGRNItemsFromASN, createGRN, createGRNInner, renderASNView, renderASNLinesList, addASNLine, createASN, createASNInner, renderPurchaseReturnsView, loadPurchaseReturnLines, savePurchaseReturn, postPurchaseReturn, submitPurchaseReturnForApproval, cancelPurchaseReturn };
