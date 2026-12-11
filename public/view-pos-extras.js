// The parts of the POS screen a cashier opens now and then: the Return tab,
// + New Customer, Check / Redeem Points, and the Packaging and Gift Card
// dialogs (Stage 72). They live here, not in view-pos.js, so the till - the
// first screen, counted in the cold-core budget (cmd/releasebudget,
// NFR-COST-001) - stays inside it. view-pos.js imports this module (same ?v=)
// as soon as the till renders.
//
// posCart and posLocation are app.js globals. The till's own state lives in
// view-pos.js and reaches the dialogs through `till`, which each entry point
// is handed.

let till = null;

// Stage 47.4.6 - the Returns surface, rebuilt.
//
// What it replaced, and why: the Stage 20.11 panel asked the clerk to type the
// SKU, the quantity, the SALE PRICE and the COST PRICE, and posted them to the
// retired POST /api/v1/fulfillment/return. Every one of those four was a
// question the server could answer better - and the two prices were questions
// the client had no business answering at all (audit A-02/A-04).
//
// It now works the other way round: the clerk types the bill number, the server
// says what is still returnable and at what price, and the clerk picks
// quantities. Nothing on this screen can set a price, and the eligibility
// explanation is shown in words so a refusal can be repeated to the customer
// standing at the counter rather than appearing as an unexplained rejection.
//
// This stays a thin, separate panel (its own posReturnCart) rather than a
// mode-toggle on the sale cart above, so a return in progress can never be
// confused with or accidentally merged into an in-progress sale.
let posReturnCart = []; // { sku, qty, unitPrice, remaining }
// 297.1: a new build waits while a return has items in it.
globalThis.holdUpdateWhile?.('pos-return', () => posReturnCart.length > 0);
let posReturnEligibility = null;

export function renderPOSReturnPanel(panel) {
  // Stage 68: the Return tab of the POS screen - same frozen layout, the
  // refund and Raise Return at the top, the bill's lines as the scroller.
  // panel is the empty #pos-return-pane renderPOSView made.
  panel.innerHTML = `
    <div class="txn-head pos-return-head">
      <!-- Stage 85.E4 (77.8): find the bill by its number, the customer's
           mobile or name, or the day - at this store, or any of yours.
           Ask 215 (215.13): an online order's bill too, by the order no.
           (ours or the channel's), the AWB or the OMS bill no., at any store. -->
      <div class="form-group">
        <label class="form-label" for="pos-return-order-id">Bill, order, AWB or mobile</label>
        <input type="text" id="pos-return-order-id" class="form-input" placeholder="Scan the bill or AWB, or type the order no. / mobile" autocomplete="off">
      </div>
      <div class="form-group">
        <label class="form-label" for="pos-return-date">Bill date</label>
        <input type="date" id="pos-return-date" class="form-input">
      </div>
      <div class="form-group pos-return-lookup">
        <label class="s-90ffdf"><input type="checkbox" id="pos-return-all-stores"> All my stores</label>
        <button class="btn btn-outline" id="pos-return-lookup-btn" type="button">Find Bill</button>
      </div>
      <div class="form-group">
        <label class="form-label" for="pos-return-location-display">Return Location</label>
        <input type="text" id="pos-return-location-display" class="form-input" placeholder="Search by store name or code" autocomplete="off">
        <input type="hidden" id="pos-return-location" value="${cfgEsc(posLocation)}">
      </div>
      <div class="pos-return-total">
        <span>Refund if all accepted <b id="pos-return-total">0.00</b></span>
        <button class="btn btn-outline" id="pos-return-all-btn" type="button" disabled>Return all</button>
        <button class="btn btn-outline" id="pos-return-upload-btn" type="button" title="Return quantities from a CSV (Barcode, Qty) for this bill's items">Upload</button>
        <button class="btn btn-primary" id="pos-return-submit-btn" type="button" disabled>Raise Return</button>
      </div>
    </div>
    <div id="pos-return-results" class="hidden pos-search-results"></div>
    <div id="pos-return-eligibility" class="txn-hint"></div>
    <div id="pos-return-error" class="login-error hidden"></div>
    <div class="txn-grid">
      <table>
        <thead>
          <tr>
            <th>SKU</th><th>Sold</th><th>Already Returned</th><th>Still Returnable</th>
            <th>Return Qty</th><th>Price (from the bill)</th><th>Refund</th>
          </tr>
        </thead>
        <tbody id="pos-return-body"></tbody>
      </table>
    </div>
  `;
  attachCodeNamePicker(
    document.getElementById('pos-return-location-display'),
    document.getElementById('pos-return-location'),
    'Location');
  document.getElementById('pos-return-lookup-btn').addEventListener('click', findPOSReturnBill);
  // 346.14: before the Enter search below, so Enter on a highlighted bill picks it.
  posAttachBillSuggest(document.getElementById('pos-return-order-id'), () =>
    `&date=${encodeURIComponent(document.getElementById('pos-return-date').value)}&scope=${document.getElementById('pos-return-all-stores').checked ? 'mine' : ''}`,
  b => { document.getElementById('pos-return-results').classList.add('hidden'); pickPOSReturnBill(b); });
  document.getElementById('pos-return-order-id').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      findPOSReturnBill();
    }
  });
  document.getElementById('pos-return-submit-btn').addEventListener('click', submitPOSReturn);
  // 346.11: every line at its full returnable quantity; a line can still be lowered.
  document.getElementById('pos-return-all-btn').addEventListener('click', () => {
    posReturnCart.forEach(l => { l.qty = l.remaining; });
    renderPOSReturnTable();
  });
  // Stage 85.E8: return quantities from a CSV, for the bill looked up.
  document.getElementById('pos-return-upload-btn').addEventListener('click', async () => {
    if (!posReturnCart.length) { await showCustomAlert('Find the bill first - the upload sets how many of its items come back.', 'Upload'); return; }
    const pickers = await loadViewModule('/view-pickers.js?v=1');
    pickers.openLineUpload({ title: 'Upload return quantities', template: 'sales-return', onRows: async (rows) => {
      const notOnBill = [];
      rows.forEach(r => {
        const line = posReturnCart.find(l => l.sku === r.sku);
        if (!line) { notOnBill.push(r.sku); return; }
        line.qty = Math.min(line.remaining, (line.qty || 0) + r.qty);
      });
      renderPOSReturnTable();
      if (notOnBill.length) await showCustomAlert(`Not on this bill (not added): ${notOnBill.join(', ')}`, 'Upload');
    } });
  });

  // Stage 55.5: a return is taken where the till is. The Return Location
  // follows the till's store whenever that is set and this box is still
  // blank, so a cashier is not asked again for the store they opened the
  // session at. It stays a picker - a return for another store can still be
  // keyed.
  const tillStore = document.getElementById('pos-location');
  const followTillStore = () => {
    const hidden = document.getElementById('pos-return-location');
    const display = document.getElementById('pos-return-location-display');
    if (!tillStore || !hidden || !display || hidden.value.trim() || !tillStore.value.trim()) return;
    hidden.value = tillStore.value.trim();
    display.value = (window.posStoreLabel && window.posStoreLabel()) || hidden.value;
    display.dataset.resolved = '1';
  };
  if (tillStore) tillStore.addEventListener('change', followTillStore);
  followTillStore();

  renderPOSReturnTable();
  if (posReturnPending) openPOSReturnFor(posReturnPending.id, posReturnPending.store);
}

// openPOSReturnFor (ask 215, 215.12) is Sales History's Return: the till's
// Return tab with that bill looked up. Called before the tab is drawn, it
// waits for renderPOSReturnPanel.
let posReturnPending = null;
export function openPOSReturnFor(billID, store = '') {
  posReturnPending = { id: billID, store };
  const box = document.getElementById('pos-return-order-id');
  if (!box) return;
  posReturnPending = null;
  window.txnShowPane('pos-screen:return');
  box.value = billID;
  posReturnBillStore = store || '';
  lookUpPOSReturnBill();
}

// findPOSReturnBill (Stage 85.E4) searches the store's paid bills; one match
// is looked up at once, several are listed to pick from.
let posReturnBillStore = '';
async function findPOSReturnBill() {
  const errorEl = document.getElementById('pos-return-error');
  const list = document.getElementById('pos-return-results');
  errorEl.classList.add('hidden');
  list.classList.add('hidden');
  const q = document.getElementById('pos-return-order-id').value.trim();
  const date = document.getElementById('pos-return-date').value;
  if (!q && !date) {
    errorEl.textContent = 'Type the bill number or the customer\'s mobile, or pick the bill date.';
    errorEl.classList.remove('hidden');
    return;
  }
  const scope = document.getElementById('pos-return-all-stores').checked ? 'mine' : '';
  const res = await apiFetch(`/api/v1/pos/bills?q=${encodeURIComponent(q)}&date=${encodeURIComponent(date)}&scope=${scope}`);
  if (!res) return;
  if (!res.ok) { errorEl.textContent = await getErrorMessage(res, 'Bills could not be searched.'); errorEl.classList.remove('hidden'); return; }
  const bills = await res.json();
  const exact = bills.find(b => [b.cart_number, b.bill_number, b.order_no, b.channel_order_id, b.awb].some(n => n && n.toLowerCase() === q.toLowerCase()));
  if (exact || bills.length === 1) return pickPOSReturnBill(exact || bills[0]);
  if (!bills.length) {
    errorEl.textContent = scope ? 'No paid bill matches at your stores.' : 'No paid bill matches at this store. Tick All my stores to look further.';
    errorEl.classList.remove('hidden');
    return;
  }
  list.innerHTML = bills.map((b, i) => `<button type="button" class="pos-search-result" data-bill="${i}">
    <span><b>${cfgEsc(b.bill_number || b.cart_number)}</b> · ${cfgEsc(b.date)}${b.kind === 'Online' ? ` · Online${b.channel_order_id || b.order_no ? ' ' + cfgEsc(b.channel_order_id || b.order_no) : ''}${b.awb ? ' · AWB ' + cfgEsc(b.awb) : ''}` : ''}</span>
    <span>${cfgEsc(b.customer || 'Walk-in')}${b.phone ? ' · ' + cfgEsc(b.phone) : ''} · ${Number(b.total).toFixed(2)}${b.store !== posLocation ? ' · ' + cfgEsc(b.store) : ''}</span></button>`).join('');
  list.classList.remove('hidden');
  list.querySelectorAll('[data-bill]').forEach(btn => btn.addEventListener('click', () => { list.classList.add('hidden'); pickPOSReturnBill(bills[Number(btn.dataset.bill)]); }));
}

// 346.14: paid bills matching what is typed (three characters or more), at
// most 10, as the cashier types - the search Find Bill runs. Off with the
// Point of Sale setting; Enter still searches.
function posAttachBillSuggest(box, extraQS, onPick) {
  if (!box) return;
  attachTypeahead(box, 'POSCart', { limit: 10, onPick,
    labelFn: b => `${b.bill_number || b.cart_number} · ${b.date} · ${b.customer || 'Walk-in'}${b.phone ? ' · ' + b.phone : ''} · ${Number(b.total).toFixed(2)}${b.store !== posLocation ? ' · ' + b.store : ''}`,
    source: async q => {
      if (q.length < 3 || (typeof posSuggestOn === 'function' && !posSuggestOn())) return null;
      const res = await apiFetch(`/api/v1/pos/bills?q=${encodeURIComponent(q)}${extraQS()}`);
      if (!res || !res.ok) return null;
      const bills = await res.json();
      return Array.isArray(bills) && bills.length ? bills.slice(0, 10) : null;
    } });
}

function pickPOSReturnBill(b) {
  document.getElementById('pos-return-order-id').value = b.cart_number;
  posReturnBillStore = b.store || '';
  return lookUpPOSReturnBill();
}

// lookUpPOSReturnBill asks the server what is returnable for one bill.
async function lookUpPOSReturnBill() {
  const errorEl = document.getElementById('pos-return-error');
  errorEl.classList.add('hidden');
  const orderID = document.getElementById('pos-return-order-id').value.trim();
  posReturnCart = [];
  posReturnEligibility = null;
  if (!orderID) {
    errorEl.textContent = 'Enter the original bill or cart number.';
    errorEl.classList.remove('hidden');
    renderPOSReturnTable();
    return;
  }
  const res = await apiFetch(`/api/v1/returns/eligibility?original_order_id=${encodeURIComponent(orderID)}`);
  if (!res) return;
  if (!res.ok) {
    errorEl.textContent = await getErrorMessage(res, 'That bill could not be looked up.');
    errorEl.classList.remove('hidden');
    renderPOSReturnTable();
    return;
  }
  posReturnEligibility = await res.json();
  // Every returnable line starts at zero: a return is something the clerk
  // chooses line by line with the customer, not a whole-bill default.
  posReturnCart = (posReturnEligibility.lines || [])
    .filter(l => l.remaining_qty > 0)
    .map(l => ({ sku: l.sku, qty: 0, unitPrice: Number(l.unit_price) || 0, remaining: l.remaining_qty, sold: l.sold_qty, returned: l.already_returned, reason: l.reason }));
  renderPOSReturnTable();
}

function updatePOSReturnLine(sku, value) {
  const line = posReturnCart.find(l => l.sku === sku);
  if (!line) return;
  let qty = parseInt(value, 10);
  if (isNaN(qty) || qty < 0) qty = 0;
  // Clamped at the source rather than left for the server to reject: the
  // server still enforces it under a lock, but a spinner that lets a clerk
  // type 99 and only learns at submit time is a worse counter experience.
  if (qty > line.remaining) qty = line.remaining;
  line.qty = qty;
  renderPOSReturnTable();
}

function renderPOSReturnTable() {
  const body = document.getElementById('pos-return-body');
  if (!body) return;
  body.innerHTML = '';

  const explain = document.getElementById('pos-return-eligibility');
  if (explain) {
    if (!posReturnEligibility) {
      explain.innerHTML = '<span class="s-d59bb5">No bill looked up yet.</span>';
    } else {
      const ok = posReturnEligibility.found && posReturnEligibility.within_window;
      explain.innerHTML = `
        <div data-css="padding:10px 12px; border-radius:6px; border:1px solid ${ok ? 'var(--border-color)' : 'var(--warning-soft-border, var(--border-color))'};
                    background: ${ok ? 'var(--bg-color)' : 'var(--warning-soft-bg, var(--bg-color))'};">
          ${cfgEsc(posReturnEligibility.explanation || '')}
          ${posReturnBillStore && posReturnBillStore !== posLocation ? `<div class="s-96ad60"><b>Sold at ${cfgEsc(posReturnBillStore)}.</b> ${posReturnEligibility.centralised ? `Booked there; goods come here by transfer.` : `Goods come back into this store.`}</div>` : ''}
          ${posReturnEligibility.sale_date ? `<span class="s-5872de"> Sold ${cfgEsc(posReturnEligibility.sale_date)}; return window ${posReturnEligibility.window_days} days.</span>` : ''}
          ${posBillCancelArea()}
        </div>`;
    }
  }

  let refund = 0;
  posReturnCart.forEach(line => {
    refund += line.qty * line.unitPrice;
    const tr = document.createElement('tr');
    tr.innerHTML = `
      <td class="s-eed0f8">${cfgEsc(line.sku)}</td>
      <td>${line.sold}</td>
      <td>${line.returned}</td>
      <td>${line.remaining}</td>
      <td><input type="number" min="0" max="${line.remaining}" value="${line.qty}" class="form-input s-34deaa"
                 ${actionAttrs('updatePOSReturnLine', [line.sku, ACTION_ARG_VALUE], { on: 'change' })}></td>
      <td>${line.unitPrice.toFixed(2)}</td>
      <td>${(line.qty * line.unitPrice).toFixed(2)}</td>
    `;
    body.appendChild(tr);
  });

  const totalEl = document.getElementById('pos-return-total');
  if (totalEl) totalEl.textContent = refund.toFixed(2);
  const submitBtn = document.getElementById('pos-return-submit-btn');
  if (submitBtn) submitBtn.disabled = !posReturnCart.some(l => l.qty > 0);
  const allBtn = document.getElementById('pos-return-all-btn');
  if (allBtn) allBtn.disabled = !posReturnCart.some(l => l.qty < l.remaining);
}

async function submitPOSReturn() {
  // BLD-036: converted from a bare manual disable/finally to the shared
  // helper for a busy label, consistent with the other guarded composers -
  // the server-side idempotency key below already made a double-click safe,
  // this only makes it clearer to the cashier that it's in flight.
  await guardAgainstDoubleSubmit(document.getElementById('pos-return-submit-btn'), 'Submitting...', submitPOSReturnInner);
}

async function submitPOSReturnInner() {
  const errorEl = document.getElementById('pos-return-error');
  errorEl.classList.add('hidden');
  const orderID = document.getElementById('pos-return-order-id').value.trim();
  const returnLocation = document.getElementById('pos-return-location').value.trim();
  const lines = posReturnCart.filter(l => l.qty > 0);

  if (!orderID || !returnLocation) {
    errorEl.textContent = 'Original bill number and return location are required.';
    errorEl.classList.remove('hidden');
    return;
  }
  if (lines.length === 0) {
    errorEl.textContent = 'Set a return quantity on at least one line.';
    errorEl.classList.remove('hidden');
    return;
  }

  // Stage 47.4.3: one key per bill + line set, so a double-click, a lost
  // response or a second tab raises ONE return. The server refuses a
  // different payload under the same key, which is why the key includes the
  // lines rather than only the bill.
  const idempotencyKey = `${orderID}|${lines.map(l => `${l.sku}:${l.qty}`).sort().join(',')}`;
  const why = await (await import('./reason-picker.js' + new URL(import.meta.url).search)).askReturnReason();
  if (!why) return;
  const res = await apiFetch('/api/v1/returns', {
    method: 'POST',
    body: JSON.stringify({
      ...why,
      request_type: 'Customer Return',
      return_location: returnLocation,
      original_order_id: orderID,
      idempotency_key: idempotencyKey,
      // Selection only. No price, no cost - the server resolves both from
      // the original sale lines.
      items: lines.map(l => ({ sku: l.sku, qty: l.qty }))
    })
  });
  if (!res) return;
  if (!res.ok) {
    errorEl.textContent = await getErrorMessage(res, 'The return could not be raised.');
    errorEl.classList.remove('hidden');
    return;
  }
  const data = await res.json();
  posReturnCart = [];
  posReturnEligibility = null;
  document.getElementById('pos-return-order-id').value = '';
  renderPOSReturnTable();
  // Stage 55.5: say what the customer gets back and where the return goes
  // next, and offer to take the cashier there. 267.12: by its number (SR/...).
  const { back, number } = await describeReturnRefund(data.return_request_id);
  if (data.replayed) {
    await showCustomAlert(`This return was already raised as ${number}. Nothing was duplicated.`, 'Return Raised');
    return;
  }
  const open = await showCustomConfirm(
    `Return ${number} raised.${back ? ` When it is refunded the customer gets back ${back}.` : ''}` +
    ' Next, on Returns: Approve, Receive Goods, Inspect, then Refund - no refund is paid until the goods have been inspected. Open Returns now?',
    'Return Raised');
  if (open) renderView('returns');
}

// defaultPOSStore (Stage 55.5) is gone (Stage 85.A5): the till always works
// at the working store chosen at the top of the screen.

// describeReturnRefund reads the return just raised: its lines carry their
// share of what the bill was paid with (Stage 73.1.1), so the cashier can tell
// the customer "Cash 900.00 and 270 points" before anything is approved.
async function describeReturnRefund(returnID) {
  const res = await apiFetch(`/api/v1/doc/ReturnRequest/${encodeURIComponent(returnID)}`).catch(() => null);
  const doc = res && res.ok ? await res.json().catch(() => null) : null;
  return { back: returnRefundText(doc), number: (doc && doc.code) || returnID };
}

function returnRefundText(doc) {
  const tenders = {};
  let points = 0;
  let plain = 0;
  (Array.isArray(doc?.items) ? doc.items : []).forEach(it => {
    if (it.tenders) {
      Object.entries(it.tenders).forEach(([k, v]) => { if (k !== 'Loyalty Points') tenders[k] = (tenders[k] || 0) + Number(v || 0); });
    } else {
      plain += Number(it.original_unit_price || 0) * Number(it.qty || 0);
    }
    points += Number(it.points || 0);
  });
  const parts = Object.keys(tenders).filter(k => tenders[k] > 0).sort().map(k => `${k} ${(tenders[k] / 100).toFixed(2)}`);
  if (plain > 0) parts.push(plain.toFixed(2));
  if (points > 0) parts.push(`${points} points`);
  return parts.length > 1 ? parts.slice(0, -1).join(', ') + ' and ' + parts[parts.length - 1] : parts.join('');
}

// The quantity box in the Return table calls this through the data-act
// dispatcher, which only resolves names that are own properties of window.
// Stage 130.9: a manager may cancel today's bill outright while nothing on it
// has been returned - the server checks the same and does the reversal.
function posBillCancellable() {
  const e = posReturnEligibility;
  if (!e || !e.found || !posIsManager()) return false;
  const d = new Date();
  const today = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  const lines = e.lines || [];
  return e.sale_date === today && lines.some(l => l.remaining_qty > 0) && lines.every(l => !l.already_returned);
}

// 346.9: a Store Manager's cancel may wait for approval; one approved but not
// done (Error says why) is finished by the same button.
function posBillCancelArea() {
  const e = posReturnEligibility;
  const bc = (e && e.bill_cancel) || {};
  if (bc.pending) return `<div class="s-8a77e5"><span class="s-5872de">Cancel waiting for approval (${cfgEsc(bc.request_id)}).</span></div>`;
  if (bc.approved && posIsManager()) {
    return `<div class="s-8a77e5"><button type="button" class="btn btn-outline btn-sm" ${actionAttrs('cancelWholePOSBill', [])}>Finish the cancel</button> <span class="s-5872de">Approved, not done${bc.error ? `: ${cfgEsc(bc.error)}` : ''}.</span></div>`;
  }
  if (!posBillCancellable()) return '';
  return `<div class="s-8a77e5"><button type="button" class="btn btn-outline btn-sm" ${actionAttrs('cancelWholePOSBill', [])}>Cancel the whole bill</button> <span class="s-5872de">${bc.needs_approval ? 'Needs approval.' : 'Refunds everything.'}</span></div>`;
}

async function cancelWholePOSBill() {
  const billNo = (posReturnEligibility || {}).original_order_id;
  if (!billNo) return;
  const bc = (posReturnEligibility || {}).bill_cancel || {};
  let reason = '';
  if (!bc.approved) {
    const ask = bc.needs_approval
      ? `Ask to cancel bill ${billNo}? An approver agrees first. Then every item comes back into stock and the money is paid back the way it was paid.`
      : `Cancel bill ${billNo}? Every item comes back into stock and the money is paid back the way it was paid. This cannot be undone.`;
    const picked = await posFormDialog('Cancel Bill', ask,
      '<input class="form-input s-d2c171" data-cancel="reason" placeholder="Why is the bill being cancelled?" autocomplete="off">',
      extra => ({ reason: (extra.querySelector('[data-cancel="reason"]') || {}).value || '' }),
      extra => extra.querySelector('[data-cancel="reason"]')?.focus());
    if (!picked) return;
    reason = picked.reason.trim();
    if (!reason) { await showCustomAlert('Give the reason the bill is being cancelled.', 'Cancel Bill'); return; }
  }
  const res = await apiFetch(`/api/v1/pos/bills/${encodeURIComponent(billNo)}/cancel`, { method: 'POST', body: JSON.stringify({ location: posLocation, reason }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'The bill was not cancelled - nothing changed.', 'Cancel Bill'); return; }
  const r = await res.json();
  if (r.status === 'Pending Approval') {
    await showCustomAlert(`Cancel of bill ${r.bill_no} ${r.replayed ? 'is already' : 'is'} waiting for approval (${r.request_id}). Nothing changes until it is approved.`, 'Sent for Approval');
  } else {
    await showCustomAlert(`Bill ${r.bill_no} ${r.replayed ? 'was already' : 'is'} cancelled. Pay back ${Number(r.refund).toFixed(2)} the way it was paid. Return ${r.return_request_id}.`, 'Bill Cancelled');
  }
  posReturnCart = [];
  posReturnEligibility = null;
  renderPOSReturnTable();
}

Object.assign(window, { updatePOSReturnLine, cancelWholePOSBill });

// quickAddPOSCustomer (Stage 53.5: name + phone in two prompts) is replaced
// by the phone-first customer form in view-pos-customer.js (Stage 85.C3).

// CRM/Loyalty (Stage 13.13d, scoped MVP) - POS integration. Earning
// happens automatically server-side (handleCheckout) once customer_id is
// set; these two actions are the customer-facing "check balance" /
// "redeem" steps a cashier drives manually before completing the sale.
export async function checkPOSLoyaltyBalance() {
  const infoEl = document.getElementById('pos-loyalty-info');
  const customerId = document.getElementById('pos-customer').value.trim();
  if (!customerId) {
    infoEl.textContent = 'Search for the customer by name or phone first, or add them with + New Customer.';
    return;
  }
  // Stage 73.3.2: the customer on the bill, not just a balance - points and
  // their value, tier and what it gives, the way to the next tier, recent
  // bills and returns, and the vouchers they can use now.
  const res = await apiFetch(`/api/v1/pos/customer-context?customer_id=${encodeURIComponent(customerId)}`);
  if (!res) return;
  if (!res.ok) {
    infoEl.textContent = 'Failed to look up the customer.';
    return;
  }
  const c = await res.json();
  infoEl.textContent = `${c.name || customerId} has ${c.balance} loyalty point(s) (worth ${Number(c.points_value).toFixed(2)}).`;
  const money = n => Number(n || 0).toFixed(2);
  const section = (title, rows, empty) => `<h4 class="s-621987">${title}</h4>${rows.length ? '<ul class="s-d8ec74">' + rows.map(r => `<li>${r}</li>`).join('') + '</ul>' : `<div class="txn-hint">${empty}</div>`}`;
  const html = `<div class="s-932645">
      <div><strong>${cfgEsc(c.name || customerId)}</strong>${c.phone ? ` &middot; ${cfgEsc(c.phone)}` : ''}</div>
      <div>Points: <strong>${c.balance}</strong> (worth ${money(c.points_value)})${c.expiring_soon ? `, ${c.expiring_soon} expire in 30 days` : ''}${c.pending ? `, ${c.pending} pending` : ''}${c.balance < 0 ? ' - negative after a return; new purchases pay it back' : ''}</div>
      <div>Tier: <strong>${cfgEsc(c.tier || 'none yet')}</strong>${c.benefits ? ` - ${cfgEsc(c.benefits)}` : ''}</div>
      ${c.favourite_category ? `<div>Buys most: <strong>${cfgEsc(c.favourite_category)}</strong></div>` : ''}
      <div>Offers: ${c.consent_sms || c.consent_whatsapp ? `agreed by ${[c.consent_sms ? 'SMS' : '', c.consent_whatsapp ? 'WhatsApp' : ''].filter(Boolean).join(' and ')}` : 'not agreed - no SMS or WhatsApp offers are sent'}</div>
      <div>${c.next_tier ? `${money(c.to_next_tier)} more to ${cfgEsc(c.next_tier)}` : 'At the top tier'} (spend counted: ${money(c.spend)})${c.below_tier_since ? ` &middot; below this tier since ${cfgEsc(c.below_tier_since)}` : ''}</div>
    </div>`
    + section('Coupons they can use now', (c.vouchers || []).map(v => `<strong>${cfgEsc(v.code)}</strong> - ${cfgEsc(v.offer)}${v.expires ? `, until ${cfgEsc(v.expires)}` : ''}${v.uses_left ? `, ${v.uses_left} use(s) left` : ''}`), 'None issued to this customer.')
    + section('Recent bills', (c.recent_bills || []).map(b => `${cfgEsc(b.date)} &middot; ${copyableCell(b.cart_number, b.cart_number)} &middot; ${money(b.amount)} (${b.lines} line${b.lines === 1 ? '' : 's'})${(b.items || []).length ? ` &middot; ${cfgEsc(b.items.join(', '))}${b.more_items ? ` +${b.more_items}` : ''}` : ''}`), 'No bills yet.')
    + section('Recent returns', (c.recent_returns || []).map(r => `${cfgEsc(r.date)} &middot; ${copyableCell(r.id, r.id)} against ${copyableCell(r.bill, r.bill)} &middot; ${cfgEsc(r.status)}${r.refund ? ` &middot; ${money(r.refund)}` : ''}`), 'No returns.');
  await posFormDialog('Customer', '', html, () => true);
}

export async function redeemPOSLoyaltyPoints(t) {
  till = t;
  const infoEl = document.getElementById('pos-loyalty-info');
  const customerId = document.getElementById('pos-customer').value.trim();
  if (!customerId) {
    infoEl.textContent = 'Search for the customer by name or phone first, or add them with + New Customer.';
    return;
  }
  if (posCart.length === 0) {
    infoEl.textContent = 'Add items to the cart before redeeming points - the discount is applied to this sale.';
    return;
  }

  // Stage 73.1.5: the server prices points - the balance, what one point is
  // worth and the most this bill can take all come from the quote, so the
  // till never assumes 1 point = 1.
  till.redeemPoints = 0;
  till.auth = {};
  await till.quote();
  const l = till.loyalty;
  if (!l) {
    infoEl.textContent = 'Could not price points for this customer - check the connection and try again.';
    return;
  }
  if (l.max_points <= 0) {
    infoEl.textContent = l.balance > 0 ? `${customerId} has ${l.balance} point(s), but none can be used on this bill.` : `${customerId} has no loyalty points to redeem.`;
    return;
  }
  const pointsStr = await showCustomPrompt(`How many points to redeem? ${customerId} has ${l.balance}; 1 point = ${(l.value_paise_per_point / 100).toFixed(2).replace(".00", "")} off. Up to ${l.max_points} here${l.limited ? " (some items not payable by points)" : ""}.`, '', 'Redeem Points', 'number');
  const points = parseInt(pointsStr, 10);
  if (!points || points <= 0) return;
  if (points > l.max_points) {
    infoEl.textContent = `This bill can take at most ${l.max_points} point(s).`;
    return;
  }
  till.redeemPoints = points;
  await till.quote();
  const q = till.loyalty || {};

  // Stage 73.1.4: the controls - the customer's one-time code, and a manager's
  // approval above the approval value. Both are bound to this cart; the sale
  // spends them, and the server checks them again when the points burn.
  if (q.needs_otp || q.needs_approval) {
    let reason = '';
    if (q.needs_approval) {
      reason = await pickLoyaltyReason(q);
      if (reason === null) { till.redeemPoints = 0; till.renderCart(); return; }
    }
    const res = await apiFetch('/api/v1/pos/loyalty/redemption/start', {
      method: 'POST',
      body: JSON.stringify({ customer_id: customerId, points: q.points, cart_number: till.cart, location: till.location, reason_code: reason })
    });
    if (!res || !res.ok) {
      infoEl.textContent = await getErrorMessage(res, 'The redemption could not be started.');
      till.redeemPoints = 0;
      till.renderCart();
      return;
    }
    const started = await res.json();
    const auth = {};
    if (started.challenge_id) {
      const otp = await showCustomPrompt('A one-time code was sent to the customer. Enter the code they read back.');
      if (!otp) { till.redeemPoints = 0; till.renderCart(); return; }
      const v = await apiFetch('/api/v1/pos/loyalty/redemption/verify', { method: 'POST', body: JSON.stringify({ challenge_id: started.challenge_id, otp: otp.trim() }) });
      if (!v || !v.ok) {
        infoEl.textContent = await getErrorMessage(v, 'That code is not right. Choose Redeem Points to send a new one.');
        till.redeemPoints = 0;
        till.renderCart();
        return;
      }
      auth.redemption_challenge_id = started.challenge_id;
    }
    if (started.approval_id) auth.redemption_approval_id = started.approval_id;
    till.auth = auth;
    if (started.approval_id && started.approval_status !== 'Approved') {
      infoEl.textContent = `${q.points} point(s) (${Number(q.value).toFixed(2)} off) need a ${q.approver_role || 'manager'}'s approval - request ${started.approval_id} is waiting under Approvals. Complete the sale once it is approved.`;
      return;
    }
  }

  // Nothing is burned here. The points ride on the cart and are spent by the
  // server only if the sale completes.
  infoEl.textContent = `${q.points} point(s) (${Number(q.value).toFixed(2)} off) will be applied to this sale. They are only deducted once the sale completes.`;
}

// pickLoyaltyReason asks for the reason a large redemption is being made, from
// the active Loyalty Redemption reason codes. Resolves the code, or null.
function pickLoyaltyReason(q) {
  return pickPOSReason('Loyalty Redemption', 'Manager approval needed',
    `${q.points} point(s) (${Number(q.value).toFixed(2)} off) needs a ${q.approver_role || 'manager'}'s approval. Choose the reason; the request goes to Approvals.`);
}

// posReasonCodes lists the active reason codes of one category.
async function posReasonCodes(category) {
  const res = await apiFetch('/api/v1/doc/ReasonCode?limit=500');
  if (!res || !res.ok) return [];
  const payload = await res.json();
  const docs = Array.isArray(payload) ? payload : (payload.data || payload.documents || []);
  return docs.map(d => ({ id: d.id, ...(d.data || d) })).filter(d => d.category === category && (d.status || 'Active') === 'Active');
}

function posReasonSelect(codes) {
  return `<select class="form-select" data-reason><option value="">Choose a reason...</option>${codes.map(c => `<option value="${cfgEsc(c.id)}">${cfgEsc(c.code || c.id)}${c.description ? ` - ${cfgEsc(c.description)}` : ''}</option>`).join('')}</select>`;
}

// pickPOSReason asks for a reason code of one category. With none set up the
// cashier is told who adds them, rather than shown an empty list.
async function pickPOSReason(category, title, message) {
  const codes = await posReasonCodes(category);
  if (!codes.length) {
    await showCustomAlert(`This needs a reason, and no ${category} reason codes exist yet. Ask a manager to add one under Setup -> Reason Codes.`, title);
    return null;
  }
  const picked = await posFormDialog(title, message, posReasonSelect(codes), extra => extra.querySelector('[data-reason]').value);
  if (picked === null) return null;
  if (!picked) {
    await showCustomAlert('Choose a reason to go on.', title);
    return null;
  }
  return picked;
}

// --- Stage 73.2.7: the drawer ---------------------------------------------------
//
// Closing a session, cash in and out between sales, and handing the till to
// the next cashier. The server keeps the drawer's figures; this shows them.

function posCashBreakdown(p) {
  return `Float ${Number(p.opening_cash).toFixed(2)} + cash sales ${Number(p.cash_sales).toFixed(2)} - cash refunds ${Number(p.cash_refunds).toFixed(2)}`
    + ` + paid in ${Number(p.paid_in).toFixed(2)} - paid out ${Number(p.paid_out).toFixed(2)} - safe drops ${Number(p.safe_drops).toFixed(2)}`
    + (p.advances_in || p.advances_out ? ` + advances ${Number(p.advances_in || 0).toFixed(2)} - advance refunds ${Number(p.advances_out || 0).toFixed(2)}` : '')
    // 49.5.6d: cash for offline sales still waiting on POS > Offline Sales.
    + (p.held_offline ? ` + held offline sales ${Number(p.held_offline).toFixed(2)}` : '')
    + ` = ${Number(p.expected_cash).toFixed(2)} expected.`
    // Stage 85.E5: what the session's bills took by each tender - card and
    // UPI to tally with the terminal and the bank, cash counted above.
    + (p.tenders && Object.keys(p.tenders).length ? `
By tender: ${Object.entries(p.tenders).map(([k, v]) => `${k} ${Number(v).toFixed(2)}`).join(' · ')}.` : '');
}

export async function closePOSSessionFlow(t) {
  till = t;
  const sessionId = till.session;
  if (!sessionId) return;
  // 20.13: never close while sales are still waiting to sync, so a synced sale
  // can never land against the next session's cash figures.
  const stillQueued = getOfflineQueue().length;
  if (stillQueued > 0) {
    await showCustomAlert(`${stillQueued} sale${stillQueued === 1 ? '' : 's'} still need${stillQueued === 1 ? 's' : ''} to sync before this session can close. Reconnect and try again, or click the offline badge above to sync now.`, 'Offline Sales Pending');
    return;
  }
  const countedStr = await showCustomPrompt('Counted cash in the till?', '', 'Close Session', 'number');
  if (countedStr === null) return;
  const counted = parseFloat(countedStr);
  // 140.12.12: the terminal's card total and the UPI app's total, asked only
  // when the till's bills took card or UPI - kept beside what the bills say.
  const declared = {};
  const sumRes = await apiFetch(`/api/v1/pos/session/summary?session_id=${encodeURIComponent(sessionId)}`);
  const tenders = (sumRes && sumRes.ok ? (await sumRes.json()).tenders : null) || {};
  for (const [mode, key] of [['Card', 'declared_card'], ['UPI', 'declared_upi']]) {
    if (!tenders[mode]) continue;
    const v = await showCustomPrompt(`${mode} total on the ${mode === 'Card' ? 'card terminal' : 'UPI app'}? (bills say ${Number(tenders[mode]).toFixed(2)})`, '', 'Close Session', 'number');
    if (v === null) return;
    if (String(v).trim() !== '' && !isNaN(parseFloat(v))) declared[key] = parseFloat(v);
  }
  const send = (reason) => apiFetch('/api/v1/pos/session/close', {
    method: 'POST',
    body: JSON.stringify({ session_id: sessionId, counted_cash: isNaN(counted) ? 0 : counted, variance_reason: reason || '', ...declared })
  });
  let res = await send('');
  if (!res) return;
  if (!res.ok) {
    let body = {};
    try { body = await res.clone().json(); } catch (e) {}
    if (body.code !== 'POSOFF-0240') { await showApiError(res, 'Failed to close session.'); return; }
    // The count is off by more than the tolerance: say by how much, and ask why.
    const reason = await showCustomPrompt(`${body.detail || body.error || 'The count is off by more than the tolerance.'}\n\nWhy is it different? A manager approves this close.`, '', 'Cash Variance');
    if (!reason || !reason.trim()) return;
    res = await send(reason.trim());
    if (!res) return;
    if (!res.ok) { await showApiError(res, 'Failed to close session.'); return; }
  }
  const data = await res.json();
  let msg = `Expected: ${Number(data.expected_cash).toFixed(2)}, Counted: ${Number(data.counted_cash).toFixed(2)}, Variance: ${Number(data.variance).toFixed(2)}`;
  // 49.5.6d: part of Expected is cash for offline sales not yet validated.
  if (data.held_offline) msg += `\nExpected includes ${Number(data.held_offline).toFixed(2)} for offline sales waiting on POS > Offline Sales.`;
  if (data.status === 'Pending Approval') {
    msg = `The count is off by more than the tolerance, so a ${data.required_role || 'manager'} has to accept it under Approvals before the session counts as closed. Nothing more can be sold on it.\n\n${msg}`;
  }
  // 24.36: queued offline sales that never arrived, flagged for review.
  if (data.offline_queue_gap && data.offline_queue_gap.length > 0) {
    msg += `\n\nWarning: ${data.offline_queue_gap.length} offline sale(s) were queued but never synced (${data.offline_queue_gap.join(', ')}). This has been flagged for manager review.`;
  }
  await showCustomAlert(msg, data.status === 'Pending Approval' ? 'Waiting for Approval' : 'Session Closed');
  await till.refreshSession();
}

async function openPOSCashMovement() {
  const sessionId = till.session;
  if (!sessionId) {
    await showCustomAlert('Open a session first - cash moves in and out of an open session.', 'Cash in / out');
    return;
  }
  const sumRes = await apiFetch(`/api/v1/pos/session/summary?session_id=${encodeURIComponent(sessionId)}`);
  const pos = sumRes && sumRes.ok ? await sumRes.json() : null;
  const codes = await posReasonCodes('Cash Movement');
  if (!codes.length) {
    await showCustomAlert('Cash movements need a reason, and no Cash Movement reason codes exist yet. Ask a manager to add one under Setup -> Reason Codes.', 'Cash in / out');
    return;
  }
  const html = `<div class="form-group s-8a77e5"><label class="form-label">Type</label>
      <select class="form-select" data-cm="type"><option>Paid In</option><option>Paid Out</option><option>Safe Drop</option></select></div>
    <div class="form-group"><label class="form-label">Amount</label><input type="number" min="0" step="0.01" class="form-input" data-cm="amount" placeholder="0.00"></div>
    <div class="form-group"><label class="form-label">Reason</label>${posReasonSelect(codes)}</div>
    <div class="form-group"><label class="form-label">Reference (voucher, bag no.)</label><input class="form-input" data-cm="ref"></div>`;
  const picked = await posFormDialog('Cash in / out',
    `${pos ? posCashBreakdown(pos) : ''}`,
    html, extra => ({
      movement_type: extra.querySelector('[data-cm="type"]').value,
      amount: parseFloat(extra.querySelector('[data-cm="amount"]').value) || 0,
      reason_code: extra.querySelector('[data-reason]').value,
      reference: extra.querySelector('[data-cm="ref"]').value.trim()
    }));
  if (!picked) return;
  // 495.25: a double tap or a resend after no answer books the movement once.
  const res = await apiFetch('/api/v1/pos/session/cash-movement', { method: 'POST', commandKey: 'pos.cash.movement', body: JSON.stringify({ session_id: sessionId, ...picked }) });
  if (!res || !res.ok) { await showApiError(res, 'The cash movement was not recorded.'); return; }
  const data = await res.json();
  await showCustomAlert(`${picked.movement_type} of ${picked.amount.toFixed(2)} recorded.${data.position ? '\n\n' + posCashBreakdown(data.position) : ''}`, 'Cash in / out');
}

async function openPOSTakeover() {
  if (till.session) {
    await showCustomAlert('You already have this till. To hand it over, the next cashier signs in here and chooses Take over this till.', 'Take over');
    return;
  }
  if (!till.location) {
    await showCustomAlert('Pick the store first.', 'Take over');
    return;
  }
  const countedStr = await showCustomPrompt('Count the cash in the till and type it here. That closes the current cashier\'s session against your count and opens yours with it as the float.', '', 'Take over this till', 'number');
  if (countedStr === null) return;
  const counted = parseFloat(countedStr) || 0;
  const send = (reason) => apiFetch('/api/v1/pos/session/takeover', { method: 'POST', body: JSON.stringify({ location: till.location, counted_cash: counted, variance_reason: reason || '' }) });
  let res = await send('');
  if (res && !res.ok) {
    let body = {};
    try { body = await res.clone().json(); } catch (e) {}
    if (body.code === 'POSOFF-0240') {
      const reason = await showCustomPrompt(`${body.detail || body.error}\n\nWhy is it different? A manager approves the outgoing cashier's close.`, '', 'Cash Variance');
      if (!reason || !reason.trim()) return;
      res = await send(reason.trim());
    }
  }
  if (!res || !res.ok) { await showApiError(res, 'The till was not taken over.'); return; }
  const data = await res.json();
  const prev = data.previous || {};
  await showCustomAlert(`The till is yours, with ${counted.toFixed(2)} as your float. The previous session closed with a variance of ${Number(prev.variance || 0).toFixed(2)}${prev.status === 'Pending Approval' ? ' and waits for a manager under Approvals' : ''}.`, 'Take over');
  await till.refreshSession();
}

// posFormDialog shows the shared dialog (the one showCustomPrompt uses) with a
// small form in its extra area; collect(extraEl) reads the form on OK, before
// the dialog is cleared. Resolves the collected value, or null on cancel.
export function posFormDialog(title, message, html, collect, onOpen, okText) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('custom-dialog-container');
    const extraEl = document.getElementById('custom-dialog-extra');
    const okBtn = document.getElementById('custom-dialog-ok-btn');
    const okWas = okBtn.textContent;
    if (okText) okBtn.textContent = okText; // ask 476.1: "Save bill"
    document.getElementById('custom-dialog-title').textContent = title;
    document.getElementById('custom-dialog-message').textContent = message;
    extraEl.innerHTML = html;
    extraEl.classList.remove('hidden');
    document.getElementById('custom-dialog-cancel-btn').style.display = '';
    backdrop.classList.remove('hidden');
    if (onOpen) onOpen(extraEl);
    const done = (value) => {
      backdrop.classList.add('hidden');
      extraEl.innerHTML = '';
      extraEl.classList.add('hidden');
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(id => {
        const b = document.getElementById(id);
        const fresh = b.cloneNode(true);
        fresh.disabled = false; // a form may hold OK off until it is complete
        b.replaceWith(fresh);
      });
      document.getElementById('custom-dialog-ok-btn').textContent = okWas;
      resolve(value);
    };
    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => done(collect(extraEl)));
    document.getElementById('custom-dialog-cancel-btn').addEventListener('click', () => done(null));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done(null));
  });
}

export async function openPOSPackaging(t) {
  till = t;
  const rows = till.packaging.filter(p => p.override_allowed && ((p.choices || []).length > 1 || p.none_allowed));
  if (!rows.length) return;
  const html = rows.map(p => {
    const key = till.key(p);
    const current = till.choice(p);
    const line = posCart.find(l => l.sku === p.for_sku);
    const opts = (p.choices || []).map(c =>
      `<option value="${cfgEsc(c.component)}" ${c.component === current.component ? 'selected' : ''}>${cfgEsc(c.name || c.component)}${c.component === p.default_component ? ' (default)' : ''}</option>`).join('')
      + (p.none_allowed ? `<option value="" ${current.component === '' ? 'selected' : ''}>None</option>` : '');
    const o = till.overrides[key];
    return `<div data-key="${cfgEsc(key)}" class="s-abad98">
      <div class="s-720d03">${cfgEsc(line ? line.name : p.for_sku)} <span class="s-3650c6">&middot; ${cfgEsc(p.group)} &middot; ${p.qty}</span></div>
      <select class="form-input" data-pkg="choice">${opts}</select>
      <input class="form-input" data-pkg="reason" placeholder="Reason${p.reason_required ? ' (needed if changed)' : ''}" value="${cfgEsc(o ? o.reason : '')}">
    </div>`;
  }).join('');
  const picked = await posFormDialog('Packaging', '', html,
    extra => Array.from(extra.querySelectorAll('[data-key]')).map(el => ({
      key: el.dataset.key,
      component: el.querySelector('[data-pkg="choice"]').value,
      reason: el.querySelector('[data-pkg="reason"]').value.trim()
    })));
  if (!picked) return;
  const missing = [];
  picked.forEach(pick => {
    const p = rows.find(r => till.key(r) === pick.key);
    if (!p) return;
    if (pick.component === p.default_component) {
      delete till.overrides[pick.key];
      return;
    }
    if (p.reason_required && !pick.reason) {
      missing.push(`${p.for_sku} (${p.group})`);
      return;
    }
    const choice = (p.choices || []).find(c => c.component === pick.component);
    till.overrides[pick.key] = { sku: p.for_sku, group: p.group, component: pick.component, reason: pick.reason, name: choice ? choice.name : '' };
  });
  till.renderPackaging();
  if (missing.length) {
    await showCustomAlert(`A reason is needed to change: ${missing.join(', ')}. Those kept their usual packaging.`, 'Packaging');
  }
}

// --- Stage 73: the More menu ------------------------------------------------
//
// The till's occasional actions sit behind one More... button so the first
// screen stays inside the cold-core budget. Each entry is a function here.
// 358.1: a panel of buttons in groups; can() greys one that cannot run now
// (395.1: why says so on the tile), and manager hides one from everyone but a
// store manager. 395.1: three groups, each its own colour on the pad.
const POS_MORE_ACTIONS = [
  { key: 'hold', group: 'Bill', label: 'Hold', run: () => holdPOSBill(), can: () => posCart.length > 0, why: 'No lines' },
  { key: 'resume', group: 'Bill', label: 'Resume', run: () => resumePOSBill(), can: () => !posCart.length, why: 'Till has lines' },
  { key: 'exchange', group: 'Bill', label: 'Exchange', run: () => openPOSExchange(), can: () => !till.exchangeActive, why: 'In progress' },
  // Stage 85.E8: a bill's lines from a CSV (Barcode, Qty).
  { key: 'upload', group: 'Bill', label: 'Upload lines', run: () => uploadPOSLines() },
  // Ask 476.1: a split is two amounts in the Payment step; a new tender is added here.
  { key: 'tender', group: 'Money', label: 'Add tender', run: () => addPOSTenderFromTill(), can: () => canCreateDoctype('POSTender'), why: 'Not allowed' },
  { key: 'cash', group: 'Money', label: 'Cash in / out', run: () => openPOSCashMovement() },
  { key: 'takeover', group: 'Staff', label: 'Take over till', run: () => openPOSTakeover() },
  // Stage 130.11 (49.14.3): a shared till - each person by their own PIN.
  { key: 'switch', group: 'Staff', label: 'Switch staff', run: () => switchPOSStaff(false), can: () => !!tillDeviceToken(), why: 'Till not set up' },
  { key: 'pin', group: 'Staff', label: 'Set my PIN', run: () => setMyPOSPin() },
  { key: 'tillpins', group: 'Staff', label: 'Register till', run: () => registerPOSTillForPINs(), manager: true }
];

// --- Stage 130.11 (49.14.3, user decision 2026-10-22): fast staff switch ----
// A shared till is registered once by a store manager, the way a store phone
// is (Stage 102): it then holds a device token, and staff switch in with their
// own name and PIN (/api/v1/store-app/pin/login) - no shared password, and a
// supervisor's override is made under the supervisor's own PIN, then the
// cashier switches back. The bill on screen stays: only the session changes.
// After a few idle minutes the till locks until someone enters their PIN.
const TILL_DEVICE_KEY = 'erp_till_device_token';
const tillDeviceToken = () => { try { return localStorage.getItem(TILL_DEVICE_KEY) || ''; } catch (_) { return ''; } };
let posIdleMinutes = 5;
let posIdleTimer = null;
let posLocked = false;

async function registerPOSTillForPINs() {
  if (!posIsManager()) { await showCustomAlert('A store manager registers the till for staff PINs.', 'Staff PINs'); return; }
  const res = await apiFetch('/api/v1/store-app/devices', { method: 'POST', body: JSON.stringify({ label: `Till ${posLocation || ''}`.trim() }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'The till was not registered.', 'Staff PINs'); return; }
  const r = await res.json();
  try { localStorage.setItem(TILL_DEVICE_KEY, r.device_token); } catch (_) { /* storage blocked: nothing to keep it in */ }
  await showCustomAlert('This till is registered. Each person sets their PIN once (More… → Set my PIN), then switches in with it (More… → Switch staff). The till locks after a few idle minutes.', 'Staff PINs');
  startPOSIdleLock();
}

async function setMyPOSPin() {
  const picked = await posFormDialog('Set my PIN', '',
    `<input class="form-input s-d2c171" data-pin="pass" type="password" placeholder="Your password" autocomplete="current-password">
     <input class="form-input s-8a77e5" data-pin="pin" type="password" inputmode="numeric" placeholder="New PIN (4-8 digits)" autocomplete="new-password">`,
    extra => ({ password: extra.querySelector('[data-pin="pass"]').value, pin: extra.querySelector('[data-pin="pin"]').value.trim() }),
    extra => extra.querySelector('[data-pin="pass"]')?.focus());
  if (!picked) return;
  const res = await apiFetch('/api/v1/store-app/pin', { method: 'POST', body: JSON.stringify(picked) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'Your PIN was not set.', 'Set my PIN'); return; }
  showToast('Your PIN is set.', { variant: 'success' });
}

async function switchPOSStaff(locked) {
  const device = tillDeviceToken();
  if (!device) { await showCustomAlert('A store manager first registers this till for staff PINs (More… → Register till).', 'Switch staff'); return false; }
  const title = locked ? 'Till locked' : 'Switch staff';
  const picked = await posFormDialog(title, 'The bill on screen is kept.',
    `<input class="form-input s-d2c171" data-sw="user" placeholder="Username" autocomplete="off">
     <input class="form-input s-8a77e5" data-sw="pin" type="password" inputmode="numeric" placeholder="PIN" autocomplete="off">`,
    extra => ({ user: extra.querySelector('[data-sw="user"]').value.trim(), pin: extra.querySelector('[data-sw="pin"]').value.trim() }),
    extra => extra.querySelector('[data-sw="user"]')?.focus());
  if (!picked || !picked.user || !picked.pin) return false;
  // A plain fetch: a wrong PIN is a 401, which apiFetch would treat as a lost session.
  const res = await fetch('/api/v1/store-app/pin/login', { method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Tenant-ID': localStorage.getItem('erp_tenant_id') || 'default' },
    body: JSON.stringify({ device_token: device, username: picked.user, pin: picked.pin }) }).catch(() => null);
  if (!res || !res.ok) {
    const msg = res ? ((await res.json().catch(() => ({}))).error || 'Wrong name or PIN.') : 'The till is offline.';
    if (res && res.status === 401 && /no longer registered/i.test(msg)) { try { localStorage.removeItem(TILL_DEVICE_KEY); } catch (_) {} }
    await showCustomAlert(msg, title);
    return false;
  }
  const s = await res.json();
  localStorage.setItem('erp_token', s.token);
  localStorage.setItem('erp_role', s.role);
  localStorage.setItem('erp_username', s.user);
  posIdleMinutes = Number(s.idle_minutes) || 5;
  await Promise.all([window.fetchAndApplyPermissions?.(), window.fetchAndApplyProfile?.()].map(p => Promise.resolve(p).catch(() => {})));
  if (typeof updateSidebarUserInfo === 'function') updateSidebarUserInfo();
  showToast(`${s.user} is at the till.`, { variant: 'success' });
  startPOSIdleLock();
  return true;
}

function bumpPOSIdle() {
  if (posLocked) return;
  clearTimeout(posIdleTimer);
  posIdleTimer = setTimeout(lockPOSTill, posIdleMinutes * 60000);
}

async function lockPOSTill() {
  if (posLocked || !tillDeviceToken() || !document.getElementById('pos-checkout-btn')) return;
  posLocked = true;
  // Kept across a reload, so reloading the page does not get past the lock.
  try { localStorage.setItem('erp_till_locked', '1'); } catch (_) {}
  let ok = false;
  while (!ok) {
    ok = await switchPOSStaff(true);
    if (!ok && !tillDeviceToken()) break;
  }
  posLocked = false;
  try { localStorage.removeItem('erp_till_locked'); } catch (_) {}
  bumpPOSIdle();
}

// startPOSIdleLock arms the idle lock on a registered till.
export function startPOSIdleLock() {
  if (!tillDeviceToken()) return;
  if (!window.__posIdleWired) {
    window.__posIdleWired = true;
    ['pointerdown', 'keydown'].forEach(ev => document.addEventListener(ev, bumpPOSIdle, { passive: true }));
  }
  let lockedBefore = false;
  try { lockedBefore = localStorage.getItem('erp_till_locked') === '1'; } catch (_) {}
  if (lockedBefore) { lockPOSTill(); return; }
  bumpPOSIdle();
}

// uploadPOSLines adds uploaded lines to the cart the way a scan does (price
// and stock from the server), then sets each line's quantity.
async function uploadPOSLines() {
  const pickers = await loadViewModule('/view-pickers.js?v=1');
  pickers.openLineUpload({ title: 'Upload bill lines', template: 'pos-bill', onRows: async (rows) => {
    const short = []; // 262.2: lines the store has too little of
    for (const r of rows) {
      const before = (posCart.find(l => l.sku === r.sku) || {}).qty || 0;
      await window.addResolvedItemToPOSCart(r.sku, r.name);
      const line = posCart.find(l => l.sku === r.sku);
      if (!line || line.qty === before) { short.push(`${r.name || r.sku}: none`); continue; }
      // An add taken with 0 available is an item that keeps no stock.
      const want = before + r.qty;
      line.qty = line.available > 0 ? Math.min(want, line.available) : want;
      if (line.qty < want) short.push(`${r.name || r.sku}: ${line.qty - before} of ${r.qty}`);
    }
    window.renderPOSCartTable();
    if (short.length) await showCustomAlert(`Not in stock here:\n${short.join('\n')}`, 'Upload bill lines');
  } });
}

// Stage 73.2.6: exchange. The items coming back are returned (received and
// inspected here, at the counter); their value becomes a credit that pays
// this bill. The customer pays only the difference - or gets it back.
async function openPOSExchange() {
  const infoEl = document.getElementById('pos-loyalty-info');
  if (!till.location) { infoEl.textContent = 'Pick the store first.'; return; }
  if (till.exchangeActive) { await showCustomAlert('This bill already has an exchange credit on it.', 'Exchange'); return; }
  const asked = showCustomPrompt('Bill number the items were bought on (from the receipt)?', '', 'Exchange');
  const billBox = document.getElementById('custom-dialog-prompt-input');
  posAttachBillSuggest(billBox, () => '&scope=mine', b => { billBox.value = b.cart_number; });
  const billNo = await asked;
  if (!billNo || !billNo.trim()) return;
  const eRes = await apiFetch(`/api/v1/returns/eligibility?original_order_id=${encodeURIComponent(billNo.trim())}`);
  if (!eRes || !eRes.ok) { await showApiError(eRes, 'That bill could not be looked up.'); return; }
  const elig = await eRes.json();
  const open = (elig.lines || []).filter(l => l.remaining_qty > 0);
  if (!elig.found || !open.length) { await showCustomAlert(elig.explanation || 'Nothing on that bill can be returned.', 'Exchange'); return; }
  const html = open.map(l => `<div data-ex="${cfgEsc(l.sku)}" class="s-bfac7e">
      <span>${cfgEsc(l.sku)} <span class="s-5872de">&middot; ${Number(l.unit_price).toFixed(2)} each, ${l.remaining_qty} can come back</span></span>
      <input type="number" min="0" max="${l.remaining_qty}" step="1" class="form-input" data-exq placeholder="Qty">
      <select class="form-select" data-exc><option>Sellable</option><option>Damaged</option><option>Repairable</option></select></div>`).join('');
  const picked = await posFormDialog('Exchange', `${elig.explanation || ''}`, html,
    extra => Array.from(extra.querySelectorAll('[data-ex]')).map(el => ({ sku: el.dataset.ex, qty: parseInt(el.querySelector('[data-exq]').value, 10) || 0, cond: el.querySelector('[data-exc]').value })).filter(x => x.qty > 0));
  if (!picked || !picked.length) return;
  const res = await apiFetch('/api/v1/pos/exchange/start', {
    method: 'POST',
    body: JSON.stringify({
      original_order_id: billNo.trim(), location: till.location, idempotency_key: `exchange:${billNo.trim()}:${Date.now()}`,
      lines: picked.map(p => ({ sku: p.sku, qty: p.qty })), dispositions: Object.fromEntries(picked.map(p => [p.sku, p.cond]))
    })
  });
  if (!res || !res.ok) { await showApiError(res, 'The exchange could not be started.'); return; }
  const credit = await res.json();
  let row = document.getElementById('pos-exchange-row');
  if (!row) {
    row = document.createElement('span');
    row.id = 'pos-exchange-row';
    document.getElementById('pos-giftcard-row').after(row);
  }
  till.exchange = { id: credit.id, amount: Number(credit.amount) || 0 };
  infoEl.textContent = `Taken back against ${billNo.trim()}: ${Number(credit.amount).toFixed(2)} credit${credit.points_restored ? ` and ${credit.points_restored} points back to the customer` : ''}. Ring up what they take instead; they pay only the difference.`;
}

// Stage 73.2.5: hold and resume. A held bill keeps its bill number, so when it
// is resumed and paid it posts under that number, once. Points, a split and
// gift cards are not kept - add them again after resuming.
// Stage 148.1: a code naming one piece or batch rings up as that piece or batch,
// and the sale books its own cost. It lives here, not in view-pos.js, for the
// cold-core budget: the till only calls it, and reads what it leaves on the line.
// An item has one line, so a piece scanned twice or a second batch on that line
// is refused: costing it as the first would be wrong.
export async function posNamedScan(t, term, addToCart) {
  const res = await apiFetch(`/api/v1/store-app/item?code=${encodeURIComponent(term)}`);
  const found = res && res.ok ? await res.json() : null;
  if (found?.matched_on !== 'serial' && found?.matched_on !== 'batch') return false;
  const sku = found.code;
  const serial = found.serial_no || '';
  const batch = found.batch?.batch_no || '';
  const had = posCart.find(l => l.sku === sku);
  const refusal = !had ? ''
    : serial && had.namedSerials?.includes(serial) ? `${serial} is already on this sale.`
    : batch && had.namedBatch !== batch ? `Sell batch ${batch} on its own sale, or remove this item's line.` : '';
  if (refusal) {
    const errorEl = document.getElementById('pos-scan-error');
    errorEl.textContent = refusal;
    errorEl.classList.remove('hidden');
    return true;
  }
  const qtyBefore = had?.qty || 0;
  await addToCart(sku, found.name || '', term);
  const line = posCart.find(l => l.sku === sku);
  if (line && line.qty > qtyBefore) {
    nameLineStock(line, serial, batch);
    t.renderCart(true);
  }
  return true;
}

function nameLineStock(line, serial, batch) {
  if (serial) line.namedSerials = [...(line.namedSerials || []), serial];
  if (batch) line.namedBatch = batch;
  const pieces = () => (line.namedSerials || []).slice(0, line.qty);
  line.namedFields = () => ({ serial_nos: pieces(), batch_no: line.namedBatch || '' });
  line.namedCell = () => `<div class="s-40ab95">${cfgEsc([...pieces(), line.namedBatch].filter(Boolean).join(', '))}</div>`;
}

async function holdPOSBill() {
  const infoEl = document.getElementById('pos-loyalty-info');
  if (!posCart.length) {
    infoEl.textContent = 'There is nothing on the bill to hold.';
    return;
  }
  const note = await showCustomPrompt('Hold this bill? Add a note so it is easy to find (optional) - e.g. the customer\'s name.', '', 'Hold this bill');
  if (note === null) return;
  const customerId = document.getElementById('pos-customer').value.trim();
  const coupon = (document.getElementById('pos-coupon-code') || {}).value || '';
  const res = await apiFetch('/api/v1/pos/held-bills', {
    method: 'POST',
    body: JSON.stringify({
      cart_number: till.cart, location: till.location, customer_id: customerId, note: note.trim(),
      coupon_codes: coupon.split(/[,\s]+/).map(c => c.trim()).filter(Boolean),
      total: parseFloat(document.getElementById('pos-cart-total').textContent) || 0,
      lines: posCart.map(l => ({ sku: l.sku, name: l.name, qty: l.qty, unit_price: l.unpriced ? l.salePrice : 0 }))
    })
  });
  if (!res || !res.ok) { await showApiError(res, 'The bill was not held.'); return; }
  const bill = await res.json();
  till.clear();
  till.renderCart();
  document.getElementById('pos-loyalty-info').textContent = `Bill ${bill.cart_number} held (${bill.line_count} item line${bill.line_count === 1 ? '' : 's'}). Resume it from More… → Resume.`;
}

async function resumePOSBill() {
  if (posCart.length) {
    await showCustomAlert('Finish or hold the bill on the till first - a held bill comes back onto an empty till.', 'Resume a held bill');
    return;
  }
  const listRes = await apiFetch(`/api/v1/pos/held-bills?location=${encodeURIComponent(till.location)}`);
  if (!listRes || !listRes.ok) { await showApiError(listRes, 'Held bills could not be listed.'); return; }
  const bills = (await listRes.json()).bills || [];
  if (!bills.length) {
    await showCustomAlert('No bills are held at this store.', 'Resume a held bill');
    return;
  }
  // Stage 102.4.2: a basket built on the store app is a held bill here too; its
  // number (PB-<store>-<code>) can be typed or scanned into Find a basket.
  const basketCode = (b) => String(b.cart_number || '').split('-').pop();
  const html = `<div class="form-group"><label class="form-label">Find a basket (type or scan its number)</label><input class="form-input" data-held="find" autocomplete="off"></div>`
    + bills.map((b, i) => `<label class="s-0baad5"><input type="radio" name="pos-held" value="${cfgEsc(b.id)}" ${i === 0 ? 'checked' : ''}>
      ${cfgEsc(b.note || b.customer_id || 'Walk-in')} &middot; ${cfgEsc(basketCode(b))} &middot; ${b.line_count} line(s) &middot; ${Number(b.total).toFixed(2)}
      <span class="s-5872de">&middot; ${cfgEsc(b.cashier)}, ${cfgEsc(b.held_at || '')}</span></label>`).join('')
    + `<div class="form-group s-56f435"><label class="form-label">Do</label><select class="form-select" data-held="act"><option value="resume">Resume it on this till</option><option value="discard">Discard it (the customer is not coming back)</option></select></div>
       <input class="form-input" data-held="reason" placeholder="Reason (needed to discard)">`;
  const picked = await posFormDialog('Resume a held bill', '', html, extra => {
    const find = extra.querySelector('[data-held="find"]').value.trim().toUpperCase();
    const match = find ? bills.find(b => String(b.cart_number).toUpperCase() === find || basketCode(b).toUpperCase() === find) : null;
    return {
      id: find ? (match || {}).id : (extra.querySelector('input[name="pos-held"]:checked') || {}).value,
      find,
      act: extra.querySelector('[data-held="act"]').value,
      reason: extra.querySelector('[data-held="reason"]').value.trim()
    };
  });
  if (picked && picked.find && !picked.id) {
    await showCustomAlert(`No bill held at this store has the number ${picked.find}.`, 'Resume a held bill');
    return;
  }
  if (!picked || !picked.id) return;
  const res = await apiFetch(`/api/v1/pos/held-bills/${encodeURIComponent(picked.id)}/${picked.act}`, {
    method: 'POST', body: JSON.stringify({ location: till.location, reason: picked.reason })
  });
  if (!res || !res.ok) { await showApiError(res, picked.act === 'discard' ? 'The held bill was not discarded.' : 'The bill could not be resumed.'); return; }
  if (picked.act === 'discard') {
    document.getElementById('pos-loyalty-info').textContent = 'Held bill discarded.';
    return;
  }
  const bill = await res.json();
  till.cartNumber = bill.cart_number;
  const lines = [];
  for (const l of bill.lines || []) {
    const a = await apiFetch(`/api/v1/availability?sku=${encodeURIComponent(l.sku)}&location=${encodeURIComponent(till.location)}`);
    const av = a && a.ok ? await a.json() : {};
    lines.push({ sku: l.sku, name: l.name || l.sku, qty: l.qty, available: av.ats ?? av.available ?? 0,
      withheld: (av.qc_hold || 0) + (av.damaged || 0) + (av.blocked || 0) + (av.hold_qty || 0),
      salePrice: l.unit_price || 0, referencePrice: 0, priceSource: '', overrideId: '', unpriced: !!l.unit_price });
  }
  posCart = lines;
  const coupon = document.getElementById('pos-coupon-code');
  if (coupon) coupon.value = (bill.coupon_codes || []).join(' ');
  const cust = document.getElementById('pos-customer');
  const custDisplay = document.getElementById('pos-customer-display');
  if (cust && bill.customer_id) {
    cust.value = bill.customer_id;
    if (custDisplay) custDisplay.value = bill.customer_id;
    cust.dispatchEvent(new Event('change'));
  }
  till.renderCart();
  document.getElementById('pos-loyalty-info').textContent = `Bill ${bill.cart_number} resumed - prices are checked again. Add any points, split or gift card again before completing.`;
}

// 323.17 (ask 331): "Asked, not in stock". At a store that records lost sales
// (Location: Asked, Not in Stock = Yes), an item the till cannot sell offers a
// button that records the ask; if the item has a substitute, the same prompt
// can sell that instead and records the substitution. Whether the store
// records is asked once every five minutes.
const posAskedStore = new Map(); // store -> { on, at }

export async function posAskedNotInStock(t, host, items, addToCart, current) {
  till = t;
  const store = posLocation;
  if (!store || !items.length || !host) return;
  let seen = posAskedStore.get(store);
  if (!seen || Date.now() - seen.at > 300000) {
    const res = await apiFetch(`/api/v1/pos/lost-sales/offer?store=${encodeURIComponent(store)}`).catch(() => null);
    if (!res || !res.ok) return;
    seen = { on: !!(await res.json()).capture, at: Date.now() };
    posAskedStore.set(store, seen);
  }
  if (!seen.on || store !== posLocation || !host.isConnected || (current && !current())) return;
  const box = document.createElement('div');
  box.className = 'pos-asked';
  box.innerHTML = items.map((r, i) => `<div class="pos-asked-row">${items.length > 1 || host.id === 'pos-search-results'
    ? `<span>${cfgEsc(r.name || r.code || r.id || '')}</span>` : ''}<button type="button" class="btn btn-secondary btn-sm" data-asked="${i}">Asked, not in stock</button></div>`).join('');
  box.querySelectorAll('[data-asked]').forEach(b => b.addEventListener('click', (e) => {
    e.stopPropagation();
    const r = items[Number(b.dataset.asked)];
    recordPOSAsked(r.code || r.id, r.name || '', addToCart);
  }));
  host.appendChild(box);
}

async function recordPOSAsked(sku, name, addToCart) {
  const store = posLocation;
  const res = await apiFetch(`/api/v1/pos/lost-sales/offer?store=${encodeURIComponent(store)}&sku=${encodeURIComponent(sku)}`);
  const offer = res && res.ok ? await res.json() : {};
  const html = `<div class="form-group">
      <label class="form-label" for="pos-asked-qty">Qty</label>
      <input type="number" min="1" step="1" value="1" id="pos-asked-qty" class="form-input">
    </div>${offer.substitute ? `<label class="s-0baad5"><input type="checkbox" id="pos-asked-sub"> Sell ${cfgEsc(offer.substitute_name || offer.substitute)} instead</label>` : ''}`;
  const picked = await posFormDialog('Asked, not in stock', name || sku, html, extra => ({
    qty: parseFloat(extra.querySelector('#pos-asked-qty').value) || 1,
    sub: !!(extra.querySelector('#pos-asked-sub') || {}).checked,
  }));
  if (!picked) return;
  const substitute = picked.sub ? offer.substitute : '';
  const saved = await apiFetch('/api/v1/pos/lost-sales', { method: 'POST',
    body: JSON.stringify({ sku, location: store, qty: picked.qty, substitute }) });
  if (!saved || !saved.ok) { await showApiError(saved, 'The ask was not recorded.', 'Asked, not in stock'); return; }
  const errorEl = document.getElementById('pos-scan-error');
  if (errorEl) errorEl.classList.add('hidden');
  showToast(substitute ? `Recorded · ${offer.substitute_name || substitute} offered` : `Recorded · ${name || sku}`, { variant: 'success' });
  if (substitute && addToCart) await addToCart(substitute, offer.substitute_name || '');
}

// 395.1: one line-icon per More action (24-unit box, drawn with currentColor
// so each group's colour carries through).
const POS_PAD_ICONS = {
  hold: '<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>',
  resume: '<path d="M3 12a9 9 0 1 0 3-6.7"/><path d="M3 4v5h5"/><path d="M10 9l5 3-5 3z"/>',
  exchange: '<path d="M8 3 4 7l4 4"/><path d="M4 7h16"/><path d="m16 21 4-4-4-4"/><path d="M20 17H4"/>',
  upload: '<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/>',
  split: '<path d="M12 21v-7"/><path d="M12 14 5 7"/><path d="m12 14 7-7"/><path d="M5 12V7h5"/><path d="M19 12V7h-5"/>',
  cash: '<rect x="2" y="6" width="20" height="12" rx="2"/><circle cx="12" cy="12" r="2.5"/><path d="M6 12h.01M18 12h.01"/>',
  takeover: '<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4"/><path d="m10 17 5-5-5-5"/><path d="M15 12H3"/>',
  switch: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0"/><path d="M16 4.6a3.5 3.5 0 0 1 0 6.8"/><path d="M18.5 14.5a6.5 6.5 0 0 1 3 5.5"/>',
  pin: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/><path d="M12 15v2"/>',
  tillpins: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/><path d="m9 10 2 2 4-4"/>'
};

// 358.1: one tap, or the number key beside the button, runs the action - no
// radio list and no OK. The dialog's OK button is hidden and pressed for it.
// 395.1: drawn as a POS function pad - a tile per action with its icon and
// key, coloured by group; a greyed tile says in a few words why.
export async function openPOSMore(t) {
  till = t;
  const shown = POS_MORE_ACTIONS.filter(a => !a.manager || posIsManager());
  const groups = [...new Set(shown.map(a => a.group))];
  const tile = (a) => {
    const n = shown.indexOf(a);
    const key = n < 9 ? String(n + 1) : n === 9 ? '0' : '';
    const off = a.can && !a.can();
    return `<button type="button" class="pos-pad-tile" data-more="${a.key}" data-more-key="${key}"${off ? ' disabled' : ''}>`
      + (key ? `<kbd class="pos-pad-key">${key}</kbd>` : '')
      + `<svg class="pos-pad-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${POS_PAD_ICONS[a.key] || ''}</svg>`
      + `<span class="pos-pad-label">${cfgEsc(a.label)}</span>`
      + (off && a.why ? `<span class="pos-pad-why">${cfgEsc(a.why)}</span>` : '')
      + '</button>';
  };
  const html = `<div class="pos-pad">${groups.map(g => `<section class="pos-pad-group" data-tone="${g.toLowerCase()}"><h4 class="pos-pad-head">${g}</h4><div class="pos-pad-grid">${
    shown.filter(a => a.group === g).map(tile).join('')}</div></section>`).join('')}</div>`;
  let picked = null;
  const ok = document.getElementById('custom-dialog-ok-btn');
  const pick = (btn) => { if (btn && !btn.disabled) { picked = btn.dataset.more; document.getElementById('custom-dialog-ok-btn').click(); } };
  const onKey = (e) => {
    if (e.ctrlKey || e.altKey || e.metaKey || !/^[0-9]$/.test(e.key)) return;
    const btn = document.querySelector(`#custom-dialog-extra [data-more-key="${e.key}"]`);
    if (btn) { e.preventDefault(); e.stopPropagation(); pick(btn); }
  };
  document.addEventListener('keydown', onKey, true);
  await posFormDialog('More', '', html, () => picked, extra => {
    ok.classList.add('hidden');
    // 430.1: on the pad, which goes when the dialog clears. One on the shared
    // extra area outlived it and pressed OK on every later open before that
    // open's own pick was kept, so the pad closed and ran nothing.
    extra.querySelector('.pos-pad').addEventListener('click', e => pick(e.target.closest('[data-more]')));
    extra.querySelector('[data-more]:not([disabled])')?.focus();
  });
  document.removeEventListener('keydown', onKey, true);
  document.getElementById('custom-dialog-ok-btn').classList.remove('hidden');
  const action = POS_MORE_ACTIONS.find(a => a.key === picked);
  if (action) await action.run();
}

// renderPOSSavings (358.2): every discount on the quote, one row each, with x
// to take off a coupon, the bill discount, points or (D2) an automatic offer.
// The till computes no amount here; each comes from the quote.
export function renderPOSSavings(t, f) {
  till = t;
  const row = document.getElementById('pos-offers-row');
  if (!row) return;
  const money = (v) => Number(v || 0).toFixed(2);
  const x = (kind, arg, what) => `<button type="button" class="action-btn" data-savings-x="${kind}" data-arg="${cfgEsc(arg)}" data-name="${cfgEsc(what)}" aria-label="Remove ${cfgEsc(what)}" title="Remove">&times;</button>`;
  const rows = [];
  f.offers.forEach(o => {
    if (o.offer_type === 'Manual') rows.push([`Bill discount`, `-${money(o.discount)}`, x('bill', '', 'bill discount')]);
    else if (o.coupon_code) rows.push([`${cfgEsc(o.name)} <span class="pos-chip">${cfgEsc(o.coupon_code)}</span>`, `-${money(o.discount)}`, x('coupon', o.coupon_code, o.coupon_code)]);
    else rows.push([`${cfgEsc(o.name)} <span class="pos-chip">Auto</span>`, `-${money(o.discount)}`, x('auto', o.offer_id, o.name || 'offer')]);
  });
  f.unmatched.forEach(([code, why]) => rows.push([`<span class="pos-chip">${cfgEsc(code)}</span> <span class="pos-savings-warn">${cfgEsc(why || 'Did not apply')}</span>`, '', x('coupon', code, code)]));
  t.skipped.forEach((name, id) => rows.push([`<s>${cfgEsc(name || id)}</s> <span class="pos-chip">Removed</span>`, '', `<button type="button" class="action-btn" data-savings-x="undo" data-arg="${cfgEsc(id)}">Undo</button>`]));
  if (f.itemDisc > 0.004) rows.push(['Item discounts', `-${money(f.itemDisc)}`, '']);
  if (f.pointsValue > 0.004) rows.push(['Points', `-${money(f.pointsValue)}`, x('points', '', 'points')]);
  const saved = f.offers.reduce((s, o) => s + (Number(o.discount) || 0), 0) + (f.itemDisc > 0.004 ? f.itemDisc : 0) + (f.pointsValue || 0);
  const paid = [];
  if (f.giftPaid > 0.004) paid.push(['Gift card', `-${money(f.giftPaid)}`, '']);
  if (f.advanceUsed > 0.004) paid.push(['Advance / credit', `-${money(f.advanceUsed)}`, '']);
  const li = ([a, b, c]) => `<li><span>${a}</span><span class="pos-savings-amt">${b}</span><span>${c}</span></li>`;
  row.innerHTML = rows.length || paid.length ? `<div class="s-2c237e">Savings</div><ul>${rows.map(li).join('')}${
    saved > 0.004 ? `<li class="pos-savings-total"><span>Saved</span><span class="pos-savings-amt">-${money(saved)}</span><span></span></li>` : ''}${paid.map(li).join('')}</ul>` : '';
  row.onclick = (e) => {
    const b = e.target.closest('[data-savings-x]');
    if (!b) return;
    const arg = b.dataset.arg || '';
    const fire = (id, v) => { const el = document.getElementById(id); el.value = v; el.dispatchEvent(new Event('change')); };
    if (b.dataset.savingsX === 'bill') fire('pos-discount-pct', '0');
    else if (b.dataset.savingsX === 'coupon') {
      const el = document.getElementById('pos-coupon-code');
      fire('pos-coupon-code', el.value.split(/[\s,]+/).filter(c => c && c.toUpperCase() !== arg.toUpperCase()).join(', '));
    } else if (b.dataset.savingsX === 'auto') {
      if (arg) { t.skipped.set(arg, b.dataset.name || ''); t.quote(); }
    } else if (b.dataset.savingsX === 'undo') { t.skipped.delete(arg); t.quote(); }
    else if (b.dataset.savingsX === 'points') { t.redeemPoints = 0; t.auth = {}; t.quote(); }
  };
}

// --- Ask 476: the Payment step and Edit payment -----------------------------
//
// 476.1: Complete Sale asks for the money and the salesman in one step: an
// amount box per tender the store takes (85.E2), the whole bill on the tender
// used last, the balance as it is typed, cash received and change. A split is
// two amounts (73.1.6): the cash part, or else the first, takes the rest, so
// the server posts each part to its own clearing account and a return pays
// each back the way it came. Payment Mode, Cash tendered and Salesman stay on
// the till, hidden, as its state: the step fills them and the sale, the
// receipt and an offline bill read them as before.
// 476.2: Edit payment puts a saved bill's split and salesman right while its
// till is open (engines/pos_bill_correct.go), in the same form.

const payRound = v => Math.round((parseFloat(v) || 0) * 100) / 100;
const POS_DEFAULT_TENDERS = ['Cash', 'Card', 'UPI'].map(k => ({ name: k, kind: k, needs_reference: k !== 'Cash' }));

// posPayForm draws the form. amounts and refs are by tender name; cashReceived
// null leaves out the cash received row, reason adds the reason box.
function posPayForm({ tenders, salesmen, salesmanMode, salesman, amounts, refs, cashReceived = null, reason = false }) {
  let html = '';
  if (salesmanMode !== 'Off' || salesman) {
    const list = !salesman || salesmen.some(s => s.id === salesman) ? salesmen : [{ id: salesman, name: salesman }, ...salesmen];
    html += `<div class="form-group"><label class="form-label" for="pos-pay-salesman">Salesman${salesmanMode === 'Mandatory' ? '<span class="required">*</span>' : ''}</label>
      <select id="pos-pay-salesman" class="form-input">${salesmanMode === 'Mandatory' && salesman ? '' : '<option value="">-</option>'}${list.map(s => `<option value="${cfgEsc(s.id)}"${s.id === salesman ? ' selected' : ''}>${cfgEsc(s.name)}</option>`).join('')}</select></div>`;
  }
  html += '<div class="pos-pay-rows">' + tenders.map((t, i) => `
      <label class="form-label" for="pos-pay-${i}">${cfgEsc(t.name)}</label>
      <input type="number" min="0" step="0.01" inputmode="decimal" id="pos-pay-${i}" class="form-input" data-pay="${i}" placeholder="0.00" autocomplete="off" value="${amounts[t.name] > 0 ? amounts[t.name].toFixed(2) : ''}">
      ${t.needs_reference ? `<input id="pos-pay-ref-${i}" class="form-input" data-pay-ref="${i}" placeholder="Ref" aria-label="${cfgEsc(t.name)} reference" autocomplete="off" maxlength="40" value="${cfgEsc(refs[t.name] || '')}">` : '<span></span>'}`).join('') + '</div>';
  html += '<div id="pos-pay-balance" class="pos-pay-balance" role="status"></div>';
  if (cashReceived !== null) {
    html += `<div class="pos-pay-rows" id="pos-pay-cash-row"><label class="form-label" for="pos-pay-received">Cash received</label>
      <input type="number" min="0" step="0.01" inputmode="decimal" id="pos-pay-received" class="form-input" placeholder="0.00" autocomplete="off" value="${cashReceived > 0 ? cashReceived.toFixed(2) : ''}">
      <span id="pos-pay-change" class="pos-pay-change"></span></div>`;
  }
  if (reason) html += '<div class="form-group"><label class="form-label" for="pos-pay-reason">Reason<span class="required">*</span></label><input id="pos-pay-reason" class="form-input" maxlength="200" autocomplete="off"></div>';
  return html;
}

// wirePOSPayForm keeps the balance, the reference boxes and the change up to
// date, and Save off until the parts add up to the bill. An empty box takes
// what is still due, so 100 in cash and 100 by card is: type 100, Tab.
function wirePOSPayForm(extra, { due, tenders, salesmanMode, reason = false }) {
  const ok = document.getElementById('custom-dialog-ok-btn');
  const boxes = [...extra.querySelectorAll('[data-pay]')];
  const sum = () => payRound(boxes.reduce((s, b) => s + payRound(b.value), 0));
  const cashBox = boxes.find(b => tenders[b.dataset.pay].kind === 'Cash');
  const update = () => {
    const left = payRound(due - sum());
    const bal = extra.querySelector('#pos-pay-balance');
    bal.textContent = left > 0 ? `Balance ${left.toFixed(2)}` : left < 0 ? `Over by ${(-left).toFixed(2)}` : 'Paid in full';
    bal.classList.toggle('is-off', left !== 0);
    extra.querySelectorAll('[data-pay-ref]').forEach(r => { r.hidden = !(payRound(extra.querySelector(`[data-pay="${r.dataset.payRef}"]`).value) > 0); });
    const row = extra.querySelector('#pos-pay-cash-row');
    if (row) {
      const cash = cashBox ? payRound(cashBox.value) : 0;
      const got = extra.querySelector('#pos-pay-received').value;
      row.hidden = !(cash > 0);
      extra.querySelector('#pos-pay-change').textContent = got === '' ? '' : payRound(got) >= cash ? `Change ${(payRound(got) - cash).toFixed(2)}` : `Short ${(cash - payRound(got)).toFixed(2)}`;
    }
    const sm = extra.querySelector('#pos-pay-salesman');
    ok.disabled = left !== 0 || (salesmanMode === 'Mandatory' && sm && !sm.value) || (reason && !extra.querySelector('#pos-pay-reason').value.trim());
  };
  extra.addEventListener('input', update);
  extra.addEventListener('change', update);
  extra.addEventListener('focusin', e => {
    const b = e.target.closest('[data-pay]');
    const left = payRound(due - sum());
    if (b && b.value === '' && left > 0) { b.value = left.toFixed(2); update(); b.select(); }
  });
  extra.addEventListener('keydown', e => {
    if (e.key === 'Enter' && e.target.tagName === 'INPUT') { e.preventDefault(); if (!ok.disabled) ok.click(); }
  });
  update();
  const first = boxes.find(b => b.value) || boxes[0];
  if (first) { first.focus(); first.select(); }
}

// collectPOSPay is the form's answer: the parts paid, the one that takes the
// rest (cash when there is cash - change is counted on it - else the first),
// the others as fixed parts, the salesman, cash received and the reason.
function collectPOSPay(extra, tenders) {
  const parts = tenders.map((t, i) => ({ mode: t.kind, name: t.name, amount: payRound(extra.querySelector(`[data-pay="${i}"]`).value),
    reference: ((extra.querySelector(`[data-pay-ref="${i}"]`) || {}).value || '').trim() })).filter(p => p.amount > 0);
  const rest = parts.find(p => p.mode === 'Cash') || parts[0] || null;
  return { parts, rest, fixed: parts.filter(p => p !== rest), salesman: (extra.querySelector('#pos-pay-salesman') || {}).value || '',
    received: payRound((extra.querySelector('#pos-pay-received') || {}).value), reason: ((extra.querySelector('#pos-pay-reason') || {}).value || '').trim() };
}

// openPOSPaymentStep is Complete Sale's Payment step. Resolves { reference }
// (the rest's slip / UTR, '' to ask as before) to go on, or null to stop.
export async function openPOSPaymentStep(t) {
  till = t;
  const custMod = await import('./view-pos-customer.js' + new URL(import.meta.url).search);
  const due = Math.max(0, payRound(document.getElementById('pos-cart-total').textContent));
  const tenders = custMod.posStoreTenders().length ? custMod.posStoreTenders() : POS_DEFAULT_TENDERS;
  const salesmanMode = custMod.posSalesmanMode();
  const smSel = document.getElementById('pos-salesman');
  if (due <= 0 && salesmanMode === 'Off') return { reference: '' };
  const salesmen = smSel ? [...smSel.options].filter(o => o.value).map(o => ({ id: o.value, name: o.textContent })) : [];
  // The split already chosen for this bill, else the whole bill on the tender used last.
  const sel = document.getElementById('pos-payment-mode');
  let last = sel && sel.selectedOptions[0] ? (sel.selectedOptions[0].dataset.tender || sel.value) : '';
  if (!tenders.some(x => x.name === last)) last = tenders[0].name;
  const amounts = {}, refs = {};
  const fixed = (till.split || []).filter(p => p.amount > 0);
  const fixedSum = payRound(fixed.reduce((s, p) => s + p.amount, 0));
  if (fixed.length && fixedSum < due) {
    fixed.forEach(p => { const n = p.name || p.mode; amounts[n] = payRound((amounts[n] || 0) + p.amount); if (p.reference) refs[n] = p.reference; });
    amounts[last] = payRound((amounts[last] || 0) + due - fixedSum);
  } else if (due > 0) amounts[last] = due;
  const tendered = (document.getElementById('pos-cash-tendered') || {}).value;
  const html = posPayForm({ tenders, salesmen, salesmanMode, salesman: smSel ? smSel.value : '', amounts, refs, cashReceived: payRound(tendered) });
  const picked = await posFormDialog('Payment', `Bill ${due.toFixed(2)}`, html, extra => collectPOSPay(extra, tenders),
    extra => wirePOSPayForm(extra, { due, tenders, salesmanMode }), 'Save bill');
  if (!picked) return null;
  if (sel && picked.rest) {
    const opt = [...sel.options].find(o => (o.dataset.tender || o.value) === picked.rest.name);
    if (opt && !opt.selected) { opt.selected = true; sel.dispatchEvent(new Event('change', { bubbles: true })); }
  }
  till.split = picked.fixed.map(p => ({ mode: p.mode, name: p.name, amount: p.amount, reference: p.reference }));
  const tenderedEl = document.getElementById('pos-cash-tendered');
  if (tenderedEl) tenderedEl.value = picked.rest && picked.rest.mode === 'Cash' && picked.received > 0 ? picked.received.toFixed(2) : '';
  if (smSel) smSel.value = picked.salesman;
  return { reference: picked.rest ? picked.rest.reference : '' };
}

const posPartsText = parts => (parts || []).map(p => `${p.name || p.mode} ${Number(p.amount).toFixed(2)}`).join(' + ');

// openPOSBillCorrection is Edit payment on a saved bill (476.2): the till
// after a sale, and Sales History. Resolves the server's answer, or null.
export async function openPOSBillCorrection(id, onDone) {
  const enc = encodeURIComponent;
  const res = await apiFetch(`/api/v1/pos/bills/${enc(id)}/correction`);
  if (!res) return null;
  if (!res.ok) { await showApiError(res, 'The bill could not be opened.', 'Edit payment'); return null; }
  const st = await res.json();
  if (!st.can) {
    await showCustomAlert(`${String(st.why || '').charAt(0).toUpperCase()}${String(st.why || '').slice(1)}.`, 'Edit payment');
    return null;
  }
  const [tRes, sRes] = await Promise.all([apiFetch(`/api/v1/pos/tenders?store=${enc(st.store)}`).catch(() => null),
    apiFetch(`/api/v1/pos/salesmen?store=${enc(st.store)}`).catch(() => null)]);
  const listed = tRes && tRes.ok ? (await tRes.json().catch(() => [])) || [] : [];
  const tenders = listed.length ? [...listed] : [...POS_DEFAULT_TENDERS];
  const amounts = {}, refs = {};
  (st.parts || []).forEach(p => {
    const n = p.name || p.mode;
    // A tender the bill was paid by that the store no longer lists still shows.
    if (!tenders.some(x => x.name === n)) tenders.push({ name: n, kind: p.mode, needs_reference: !!p.reference });
    amounts[n] = payRound((amounts[n] || 0) + p.amount);
    if (p.reference) refs[n] = p.reference;
  });
  const sm = sRes && sRes.ok ? (await sRes.json().catch(() => ({}))) || {} : {};
  const salesmanMode = sm.mode || 'Off';
  const due = payRound(st.money_due);
  const html = posPayForm({ tenders, salesmen: sm.salesmen || [], salesmanMode, salesman: st.salesman_id || '', amounts, refs, reason: true });
  const picked = await posFormDialog('Edit payment', `Bill ${st.bill_no} · ${due.toFixed(2)}`, html, extra => collectPOSPay(extra, tenders),
    extra => wirePOSPayForm(extra, { due, tenders, salesmanMode, reason: true }), 'Save');
  if (!picked) return null;
  const rest = picked.rest || { mode: 'Cash', name: '', reference: '' };
  const r = await apiFetch(`/api/v1/pos/bills/${enc(id)}/correct`, { method: 'POST', commandKey: 'pos.bill.correct', body: JSON.stringify({
    tenders: picked.fixed.map(p => ({ mode: p.mode, name: p.name, amount: p.amount, reference: p.reference })),
    payment_mode: rest.mode, payment_tender: rest.name, payment_reference: rest.reference, salesman_id: picked.salesman, reason: picked.reason }) });
  if (!r) return null;
  if (!r.ok) { await showApiError(r, 'The bill was not changed.', 'Edit payment'); return null; }
  const out = await r.json();
  showToast(out.changed && out.changed.length ? `Bill ${out.bill_no} saved.` : `Bill ${out.bill_no}: nothing changed.`, { variant: 'success' });
  // The till's finished bill shows the payment it has now.
  const shown = document.getElementById('pos-done-pay');
  if (shown && shown.dataset.bill === id) shown.textContent = posPartsText(out.parts);
  if (onDone) onDone(out);
  return out;
}

// addPOSTenderFromTill opens the POS Tender form (85.E2) and, after a save,
// lists the new tender on the till and makes it the one the Payment step
// starts on (More... -> Add tender).
async function addPOSTenderFromTill() {
  const sel = document.getElementById('pos-payment-mode');
  const doc = await openQuickCreate('POSTender');
  if (!doc || !sel) return;
  const custMod = await import('./view-pos-customer.js' + new URL(import.meta.url).search).catch(() => null);
  if (!custMod || !sel.isConnected) return;
  await custMod.posLoadTillOptions(posLocation);
  const added = [...sel.options].find(o => o.dataset.tender === String(doc.name || '').trim());
  if (added && !added.selected) { added.selected = true; sel.dispatchEvent(new Event('change', { bubbles: true })); }
  if (!added) await showCustomAlert(`${doc.name || 'The tender'} is saved but not taken at this store, or not Active. Check it under Setup › Masters › POS Tender.`, 'Add tender');
}

// --- Stage 72.8: gift cards --------------------------------------------------
//
// A gift card is stored value, not merchandise: it is never a bill line.
// Pay - takes part or all of THIS bill off a card (checked now, redeemed by the
// server inside the sale). Issue - loads a card once the customer has paid, on
// its own receipt. Balance - what is left. A manager also blocks / releases a
// card, cancels an unused issue, and registers new cards.

function posIsManager() {
  const role = localStorage.getItem('erp_role') || '';
  return role === 'Store Manager' || (typeof isAdminRoleName === 'function' && isAdminRoleName(role));
}

export async function openPOSGiftCard(t) {
  till = t;
  const manager = posIsManager();
  const actions = [['pay', 'Pay this bill with a gift card'], ['issue', 'Issue / add value (customer pays now)'], ['balance', 'Check balance']];
  if (till.tenders.length) actions.push(['remove', 'Remove the gift cards from this bill']);
  if (manager) actions.push(['block', 'Block a card'], ['unblock', 'Release a blocked card'], ['cancel', 'Cancel an unused issue (refund)'], ['reinstate', 'Reinstate an expired card'], ['register', 'Register new cards']);
  // Stage 130.8: a lost card's number, shown again to an administrator only.
  if (typeof isAdminRoleName === 'function' && isAdminRoleName(localStorage.getItem('erp_role') || '')) actions.push(['reveal', "Show a lost card's full number"]);
  const mode = (document.getElementById('pos-payment-mode') || {}).value || 'Cash';
  const html = `
    <div class="s-de7015">
      <select class="form-input" data-gc="action">${actions.map(([v, l]) => `<option value="${v}">${cfgEsc(l)}</option>`).join('')}</select>
      <input class="form-input" data-gc="card" data-show="pay issue balance block unblock cancel reinstate" placeholder="Scan or type the card number" autocomplete="off">
      <input class="form-input" data-gc="amount" data-show="pay issue" type="number" min="0" step="0.01" placeholder="Amount (pay: blank = as much as the card covers)">
      <select class="form-input" data-gc="mode" data-show="issue">${['Cash', 'Card', 'UPI'].map(m => `<option ${m === mode ? 'selected' : ''}>${m}</option>`).join('')}</select>
      <input class="form-input" data-gc="reason" data-show="block unblock cancel reinstate" placeholder="Reason">
      <input class="form-input" data-gc="expires" data-show="reinstate" type="date" title="New expiry date">
      <input class="form-input" data-gc="cardid" data-show="reveal" placeholder="Card ID (Reports > Gift Card Liability)" autocomplete="off">
      <input class="form-input" data-gc="profile" data-show="register" value="Standard Gift Card" placeholder="Gift card profile">
      <input class="form-input" data-gc="generate" data-show="register" type="number" min="0" step="1" placeholder="How many new numbers to generate (or list printed numbers below)">
      <textarea class="form-input" data-gc="numbers" data-show="register" rows="3" placeholder="Printed card numbers, one per line"></textarea>
    </div>`;
  const syncFields = (extra) => {
    const action = extra.querySelector('[data-gc="action"]').value;
    extra.querySelectorAll('[data-show]').forEach(el => { el.style.display = el.dataset.show.split(' ').includes(action) ? '' : 'none'; });
  };
  const picked = await posFormDialog('Gift Card', '', html,
    extra => {
      const v = k => (extra.querySelector(`[data-gc="${k}"]`) || {}).value || '';
      return { action: v('action'), card: v('card').trim(), amount: parseFloat(v('amount')) || 0, mode: v('mode'), reason: v('reason').trim(), profile: v('profile').trim(), generate: parseInt(v('generate'), 10) || 0, numbers: v('numbers'), cardId: v('cardid').trim(), expires: v('expires') };
    },
    extra => {
      syncFields(extra);
      extra.querySelector('[data-gc="action"]').addEventListener('change', () => syncFields(extra));
      const cardEl = extra.querySelector('[data-gc="card"]');
      if (cardEl) cardEl.focus();
    });
  if (!picked) return;
  switch (picked.action) {
    case 'pay': return posPayWithGiftCard(picked);
    case 'issue': return posIssueGiftCard(picked);
    case 'balance': return posGiftCardBalance(picked.card);
    case 'remove':
      till.tenders = [];
      till.renderCart(true);
      return;
    case 'register': return posRegisterGiftCards(picked);
    default: return posGiftCardAction(picked);
  }
}

async function posGiftCardBalanceOf(card) {
  const res = await apiFetch('/api/v1/pos/gift-card/balance', { method: 'POST', body: JSON.stringify({ card_number: card }) });
  if (!res) return null;
  if (!res.ok) { await showApiError(res, 'This gift card could not be checked.', 'Gift Card'); return null; }
  return res.json();
}

async function posGiftCardBalance(card) {
  if (!card) return;
  const v = await posGiftCardBalanceOf(card);
  if (!v) return;
  await showCustomAlert(`${v.card} - ${v.status}\nBalance ${Number(v.balance).toFixed(2)} of ${Number(v.loaded).toFixed(2)} loaded${v.expires_on ? `\nValid until ${v.expires_on}` : ''}${v.part_use_allowed ? '' : '\nMust be used in full in one bill'}`, 'Gift Card Balance');
}

async function posPayWithGiftCard(p) {
  if (!posCart.length) { await showCustomAlert('Add the items to the bill first, then pay with the gift card.', 'Gift Card'); return; }
  if (!p.card) return;
  const v = await posGiftCardBalanceOf(p.card);
  if (!v) return;
  if (v.status !== 'Active' && v.status !== 'Partially redeemed') {
    await showCustomAlert(`${v.card} is ${v.status.toLowerCase()} and cannot pay.`, 'Gift Card');
    return;
  }
  // What is still due, giving back this card's own earlier amount if it is being re-applied.
  const sameCard = till.tenders.filter(g => g.card_number === p.card).reduce((s, g) => s + g.amount, 0);
  const due = Math.max(0, (parseFloat(document.getElementById('pos-cart-total').textContent) || 0) + sameCard);
  let amount = p.amount > 0 ? p.amount : Math.min(Number(v.balance), due);
  if (!v.part_use_allowed) amount = Number(v.balance);
  if (amount <= 0 || amount > Number(v.balance) || amount > due + 0.001) {
    await showCustomAlert(`${v.card} has ${Number(v.balance).toFixed(2)}; ${due.toFixed(2)} is still due. Choose an amount within both.`, 'Gift Card');
    return;
  }
  till.tenders = till.tenders.filter(g => g.card_number !== p.card);
  till.tenders.push({ card_number: p.card, card: v.card, amount: Math.round(amount * 100) / 100 });
  till.renderCart(true);
  showToast(`${v.card}: ${amount.toFixed(2)} will be taken when the sale completes.`, { variant: 'success', title: 'Gift Card' });
}

async function posIssueGiftCard(p) {
  if (!posLocation) { await showCustomAlert('Choose the store first.', 'Gift Card'); return; }
  if (!p.card || !(p.amount > 0)) { await showCustomAlert('Scan the card and enter the amount the customer is paying.', 'Gift Card'); return; }
  const ok = await showCustomConfirm(`Load ${p.amount.toFixed(2)} on card ending ${p.card.slice(-4)}, paid by ${p.mode}? Take the payment first - the card is funded only now.`, 'Issue Gift Card');
  if (!ok) return;
  const key = `gc-${posLocation}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  const res = await apiFetch('/api/v1/pos/gift-card/issue', { method: 'POST', commandKey: 'pos.gift-card.issue', body: JSON.stringify({
    card_number: p.card, amount: p.amount, payment_mode: p.mode, location: posLocation,
    customer_id: (document.getElementById('pos-customer') || {}).value || '', idempotency_key: key }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'The gift card was not issued - nothing was charged to it.', 'Gift Card'); return; }
  const r = await res.json();
  // 510.3: the card's sale may have opened the till by itself; show it.
  if (till && !till.session) till.refreshSession().catch(() => {});
  posPrintGiftCardReceipt(r);
}

// The issue receipt is separate from any sale bill (blueprint 16.1).
async function posPrintGiftCardReceipt(r) {
  const store = till.storeLabel();
  const slip = `<div class="s-fcd485">GIFT CARD ${r.event === 'RELOAD' ? 'TOP-UP' : 'ISSUE'}</div>
    <div class="s-91a870">${cfgEsc(store)}</div><hr>
    <div>Card: ${cfgEsc(r.card)}</div><div>Amount: ${Number(r.amount).toFixed(2)}</div><div>Balance: ${Number(r.balance).toFixed(2)}</div>
    ${r.expires_on ? `<div>Valid until: ${cfgEsc(r.expires_on)}</div>` : ''}<div>Paid by: ${cfgEsc(r.payment_mode || '')}</div>
    <div>Ref: GC-${r.entry_id}</div><div>${cfgEsc(formatDateTime(r.at))}</div><hr>
    <div class="s-11a508">Keep this card safe - its balance is spent by whoever presents it.</div>`;
  const browser = () => {
    const w = window.open('', '_blank', 'width=360,height=520');
    if (!w) { showCustomAlert(`${r.card} loaded with ${Number(r.amount).toFixed(2)}. Balance ${Number(r.balance).toFixed(2)}.`, 'Gift Card Issued'); return; }
    w.document.write(`<!doctype html><title>Gift Card</title><body>${slip}</body>`);
    w.document.close();
    // 49.4.3: CSSOM, which the strict style-src this window inherits allows.
    w.document.body.style.cssText = 'font-family:monospace; font-size:13px; padding:12px;';
    // BLD-041: printed from here - the window inherits script-src 'self', so
    // an inline print() in it was refused and the slip never printed.
    w.focus();
    w.print();
  };
  // Stage 143.4: the slip is shown first; Close prints nothing.
  const v = new URL(import.meta.url).search;
  const pc = await import('./view-pos-customer.js' + v).catch(() => null);
  if (pc && !await pc.previewVoucher(slip)) return;
  // Stage 127.2: on the receipt printer like the bill, no browser dialog once set up.
  import('./trade-docs.js' + v)
    .then(docs => docs.printSlip(slip, `GC-${r.entry_id}`, browser))
    .catch(e => { console.debug('[POS] gift card slip unavailable, using the browser', e); browser(); });
}

async function posGiftCardAction(p) {
  if (!p.card && !(p.action === 'reveal' && p.cardId)) return;
  const res = await apiFetch('/api/v1/stored-value/cards/action', { method: 'POST', body: JSON.stringify({ card_number: p.card, action: p.action, reason: p.reason, location: posLocation, instrument_id: p.cardId, expires_on: p.expires || '' }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'That did not go through.', 'Gift Card'); return; }
  const r = await res.json();
  if (p.action === 'reveal') {
    await showCustomAlert(`Card ${r.instrument_id} (${r.profile}): ${String(r.card_number).replace(/(.{4})/g, '$1 ').trim()}. This look-up is recorded in the audit log.`, 'Gift Card Number');
  } else if (p.action === 'cancel') {
    await showCustomAlert(`${r.card} cancelled. Refund ${Number(r.amount).toFixed(2)} by ${r.payment_mode || 'the original payment mode'}.`, 'Gift Card');
  } else {
    await showCustomAlert(`${r.card} is now ${r.status}.`, 'Gift Card');
  }
}

async function posRegisterGiftCards(p) {
  const numbers = p.numbers.split(/[\s,;]+/).map(s => s.trim()).filter(Boolean);
  const res = await apiFetch('/api/v1/stored-value/cards', { method: 'POST', body: JSON.stringify({ profile: p.profile, generate: numbers.length ? 0 : p.generate, numbers }) });
  if (!res) return;
  if (!res.ok) { await showApiError(res, 'No cards were registered.', 'Gift Card'); return; }
  const r = await res.json();
  if (r.numbers && r.numbers.length) {
    // Shown once, for printing - after this only an administrator can show a
    // number again, for a lost card (Stage 130.8).
    const w = window.open('', '_blank', 'width=420,height=600');
    if (w) {
      w.document.write(`<!doctype html><title>New gift cards</title><body><h3>${r.registered} new ${cfgEsc(p.profile)} numbers</h3><p>Print them on the cards now - after this only an administrator can show a number again.</p><ol>${r.numbers.map(n => `<li>${cfgEsc(n.replace(/(.{4})/g, '$1 ').trim())}</li>`).join('')}</ol></body>`);
      w.document.close();
      w.document.body.style.cssText = 'font-family:monospace; padding:12px;'; // 49.4.3: CSSOM, not markup
    }
  }
  await showCustomAlert(`${r.registered} card(s) registered as not yet issued.`, 'Gift Card');
}

// 346.4: the receipt's offer-type lines, in BuildReceiptPayload's order and words.
const RECEIPT_DISCOUNTS = [['manual_bill', 'Manual bill discount'], ['offer_bill', 'Offer bill discount'],
  ['offer_item', 'Offer item discount'], ['coupon', 'Coupon discount'], ['voucher', 'Issued coupon discount']];

// Stage 20.14: reuses the sticker-print-area's hidden-until-printing @media
// print pattern (styles.css) rather than a new PDF/print dependency. This is
// the fallback behind the 31.1.9 PrintBridge path - what prints when PrintBridge is not
// running, or when no printer is set as Default For Receipt.
//
// 31.1.9 fix: offerDiscount was missing here. Checkout returns amount_due as
// sale_total - loyalty_discount - offer_discount, so a sale with a Stage 30.7
// offer applied printed a receipt whose total was higher than the cash
// actually collected. Kept as a defaulted parameter so the shape of the call
// is unchanged for anything that does not pass it.
export function printPOSReceipt(t, cartNumber, location, paymentMode, items, saleTotal, loyaltyDiscount = 0, offerDiscount = 0, remarks = '', discountTypes = null, nextCoupon = '') {
  till = t;
  const posStoreProfile = till.storeProfile;
  const area = document.getElementById('receipt-print-area');
  if (!area) return;
  // Stage 53.12: name the product the way the customer recognises it. The code
  // stays as the fallback for a line whose name never resolved.
  const lines = items.map(it => `
    <div class="receipt-line"><span>${cfgEsc(it.name || it.sku)} x${it.qty}</span><span>${(it.qty * it.sale_price).toFixed(2)}</span></div>
  `).join('');
  // Stage 30.2.5: points spent on the sale are shown on the receipt as their
  // own line, so the customer can see what their points paid for and the
  // printed total matches what was actually collected.
  const subtotalLine = (loyaltyDiscount > 0 || offerDiscount > 0) ? `
      <div class="receipt-line"><span>Subtotal</span><span>${Number(saleTotal).toFixed(2)}</span></div>
  ` : '';
  // 346.4: the offer discount by type, named as BuildReceiptPayload names
  // it; one line when the types do not add up to it (an older bill).
  const dt = discountTypes || {};
  const typed = RECEIPT_DISCOUNTS.filter(([k]) => Number(dt[k]) > 0).map(([k, label]) => [label, Number(dt[k])]);
  const typedPaise = typed.reduce((n, [, v]) => n + Math.round(v * 100), 0);
  const offerRows = typed.length && typedPaise === Math.round(Number(offerDiscount) * 100) ? typed
    : (offerDiscount > 0 ? [['Offer discount', Number(offerDiscount)]] : []);
  const receiptRow = (label, value) => `
      <div class="receipt-line"><span>${cfgEsc(label)}</span><span>${value}</span></div>`;
  const offerLine = offerRows.map(([label, v]) => receiptRow(label, `-${v.toFixed(2)}`)).join('');
  const manualItemLine = Number(dt.manual_item) > 0 ? receiptRow('Manual item (in price)', Number(dt.manual_item).toFixed(2)) : '';
  const loyaltyLine = loyaltyDiscount > 0 ? receiptRow('Loyalty discount', `-${Number(loyaltyDiscount).toFixed(2)}`) : '';
  const returnLine = Number(dt.return_redemption) > 0 ? receiptRow('Return redemption', Number(dt.return_redemption).toFixed(2)) : '';
  const amountDue = Number(saleTotal) - Number(loyaltyDiscount) - Number(offerDiscount);
  // Stage 53.12: the header says WHICH SHOP and WHICH COMPANY, not just a
  // location code. Kept deliberately in step with BuildReceiptPayload's
  // ESC-POS header (engines/print_agent_payload.go) - a receipt that reads differently
  // depending on which printer it reached is the same class of defect as
  // 31.1.9's missing offer line.
  const p = posStoreProfile && posStoreProfile.code === location ? posStoreProfile : null;
  const storeName = p ? p.name : location;
  const header = `
      <div class="receipt-title">${cfgEsc(p && p.entityName ? p.entityName : 'Sales Receipt')}</div>
      ${p && p.entityName ? '<div>Sales Receipt</div>' : ''}
      <div>${cfgEsc(storeName)}</div>
      ${p && p.gstin ? `<div>GSTIN ${cfgEsc(p.gstin)}</div>` : ''}
      ${p && p.stateName ? `<div>${cfgEsc(p.stateName)}</div>` : ''}
      <div>${cfgEsc(cartNumber)}</div>
      <div>${formatDateTime(new Date())}</div>
      ${p && p.cashier ? `<div>Cashier: ${cfgEsc(p.cashier)}</div>` : ''}`;
  area.innerHTML = `
    <div class="receipt">
      <div class="receipt-header">
        ${header}
      </div>
      <hr>
      ${lines}
      <hr>
      ${manualItemLine}
      ${subtotalLine}
      ${offerLine}
      ${loyaltyLine}
      <div class="receipt-line receipt-total"><span>Total (${cfgEsc(paymentMode)})</span><span>${amountDue.toFixed(2)}</span></div>
      ${returnLine}
      ${remarks ? `<div>Remarks: ${cfgEsc(remarks)}</div>` : ''}
      ${nextCoupon ? `<div><b>${cfgEsc(nextCoupon)}</b></div>` : ''}
    </div>
  `;
  applyDataCss(area); // 49.4.3: before print(), which runs in this task
  area.classList.add('printing');
  window.print();
  setTimeout(() => area.classList.remove('printing'), 500);
}

// Moved from view-pos.js (cold-core budget, ask 219): the price override
// with its line-discount dialog, and the reprint of the frozen bill.

// openPOSPriceOverride raises the capability-gated override command. It is
// deliberately NOT a way to edit the price box: the server resolves its own
// reference price, measures the real reduction against it, checks that against
// the tenant's approval slab and writes immutable evidence - so a supervisor
// granting a discount and a supervisor exceeding their limit are different
// outcomes, and both are recorded.
export async function openPOSPriceOverride(t, sku) {
  const line = posCart.find(l => l.sku === sku);
  if (!line) return;
  const newPrice = await posLineDiscountDialog(line);
  if (newPrice === null) return;
  // Stage 74.1.1: a reason from the reason codes, with an optional note.
  const rp = await import('./reason-picker.js' + new URL(import.meta.url).search);
  const picked = await rp.chooseReason({ category: 'Price Override', title: 'Override Reason', question: `Why is ${sku} being sold below its list price?` });
  if (!picked) return;
  const res = await apiFetch('/api/v1/pos/price-override', {
    method: 'POST',
    body: JSON.stringify({
      cart_number: t.cart,
      sku,
      qty: line.qty,
      location: posLocation,
      customer_id: (document.getElementById('pos-customer') || {}).value || '',
      override_price: newPrice,
      reason: picked.text,
      reason_code: picked.code
    })
  });
  if (!res) return;
  if (!res.ok) {
    await showApiError(res, 'The price override was not applied.');
    await t.quote();
    return;
  }
  await t.quote();
  showToast(`Override recorded for ${sku}.`, { variant: 'success', title: 'Price Override' });
}

// posLineDiscountDialog (215.6) asks for the line's discount the way a
// cashier says it - % off, rupees off each, or a new price - always measured
// from the list price, and shows the price it comes to before Apply. It
// resolves to the new unit price, or null when cancelled. The override is
// still one server command, so approval limits and evidence are unchanged.
function posLineDiscountDialog(line) {
  const base = Number(line.referencePrice) || Number(line.salePrice) || 0;
  const r2 = n => Math.round(n * 100) / 100;
  const sku = window.escapeHTMLText(String(line.sku));
  return new Promise(resolve => {
    const returnFocus = document.activeElement;
    document.getElementById('pos-line-discount')?.remove();
    const overlay = document.createElement('div');
    overlay.className = 'modal-overlay open quick-create-overlay';
    overlay.id = 'pos-line-discount';
    overlay.innerHTML = `
      <div class="modal-container customer-form" role="dialog" aria-modal="true" aria-labelledby="pos-ld-title">
        <div class="modal-header"><h3 class="modal-title" id="pos-ld-title">Line discount · ${sku}</h3>
          <button type="button" class="modal-close" aria-label="Close">&times;</button></div>
        <form novalidate>
          <div class="modal-body">
            <div class="login-error hidden" role="alert" data-ld-error></div>
            <div class="form-section-grid">
              <div class="form-group"><label class="form-label" for="pos-ld-mode">Discount</label>
                <select id="pos-ld-mode" name="mode" class="form-select">
                  <option value="pct">% off</option><option value="amt">₹ off each</option><option value="price">New price</option></select></div>
              <div class="form-group"><label class="form-label" for="pos-ld-value">Value</label>
                <input id="pos-ld-value" name="value" type="number" inputmode="decimal" min="0" step="0.01" class="form-input" autocomplete="off"></div>
            </div>
            <p class="text-muted" data-ld-preview>List ${base.toFixed(2)}</p>
          </div>
          <div class="modal-footer"><button type="button" class="btn btn-secondary" data-ld-cancel>Cancel</button>
            <button type="submit" class="btn btn-primary">Apply</button></div>
        </form>
      </div>`;
    const form = overlay.querySelector('form');
    const f = form.elements;
    const errorEl = overlay.querySelector('[data-ld-error]');
    const preview = overlay.querySelector('[data-ld-preview]');
    // price works out the new unit price, or returns why it cannot.
    const price = () => {
      const raw = String(f.value.value).trim();
      if (raw === '') return { why: 'Enter a value.' };
      const v = Number(raw);
      if (!Number.isFinite(v) || v < 0) return { why: 'Enter a number, 0 or more.' };
      if (f.mode.value === 'pct') return v > 100 ? { why: 'At most 100%.' } : { p: r2(base * (1 - v / 100)) };
      if (f.mode.value === 'amt') return v > base ? { why: `At most ${base.toFixed(2)}.` } : { p: r2(base - v) };
      return { p: r2(v) };
    };
    const show = () => {
      const r = price();
      preview.textContent = r.why || r.p === undefined
        ? `List ${base.toFixed(2)}`
        : `List ${base.toFixed(2)} → ${r.p.toFixed(2)} each${base > r.p ? ` · -${(base - r.p).toFixed(2)}` : ''}`;
    };
    f.mode.addEventListener('change', () => { f.value.value = ''; errorEl.classList.add('hidden'); show(); f.value.focus(); });
    f.value.addEventListener('input', () => { errorEl.classList.add('hidden'); show(); });
    const done = v => {
      overlay.remove();
      if (returnFocus && typeof returnFocus.focus === 'function' && document.contains(returnFocus)) returnFocus.focus();
      resolve(v);
    };
    overlay.querySelector('.modal-close').addEventListener('click', () => done(null));
    overlay.querySelector('[data-ld-cancel]').addEventListener('click', () => done(null));
    overlay.addEventListener('keydown', e => { if (e.key === 'Escape') done(null); });
    form.addEventListener('submit', e => {
      e.preventDefault();
      const r = price();
      if (r.why) {
        errorEl.textContent = r.why;
        errorEl.classList.remove('hidden');
        f.value.focus();
        return;
      }
      done(r.p);
    });
    document.body.appendChild(overlay);
    f.value.focus();
  });
}

// printCompletedPOSSale reprints the frozen bill. Same two-path behaviour the
// old inline confirm had (31.1.9): the server's own ESC-POS rebuild first, the
// browser print sheet as the fallback. Moved onto a button so a receipt can be
// printed twice - a customer asking for one after saying no is not an error
// state the cashier should have to re-ring a sale to recover from.
export async function printCompletedPOSSale(t) {
  const sale = t.completedSale;
  if (!sale) return;
  // Stage 106.3: the roll tax invoice (trade-docs.js); below is the fallback.
  try {
    const docs = await import('./trade-docs.js' + new URL(import.meta.url).search);
    if (await docs.printPOSBill(sale.cartNumber, sale.cashTendered)) return;
  } catch (e) {
    console.debug('[POS] roll bill unavailable, using the plain receipt', e);
  }
  // 31.1.9: silent path first - the server rebuilds the receipt from the
  // Paid POSCart, so a thermal till printer gets ESC-POS with no browser
  // dialog in the cashier's way. quiet: true because a shop with no
  // Receipt printer configured is the normal case, not an error, and
  // must simply fall through to the print sheet below.
  // Stage 127.2: set up for silent print, a failure explains itself instead.
  const routing = await loadViewModule('./print-routing.js');
  await routing.printNoDialog('Receipt', posLocation,
    (why) => agentTryPrint('Receipt', { documentRef: sale.cartNumber, quiet: true, why }),
    () => printPOSReceipt(t, sale.billNumber || sale.cartNumber, posLocation, sale.paymentMode, sale.items,
      sale.saleTotal, sale.loyaltyDiscount || 0, sale.offerDiscount || 0, sale.remarks || '', sale.discountTypes || null, sale.nextCoupon || ''));
}

// 338.1/338.2: each cart line's picture - the item's main image, or its
// design's when it has none - looked up once a session. Images come as blobs:
// an <img> cannot send the session's token. Hover or focus shows the picture
// large beside the line; a click or tap opens it to zoom in (458.1).
const posThumbLoading = new Set();

async function posFetchLineThumb(sku) {
  const res = await apiFetch(`/api/v1/images?doctype=Item&fallback=design&code=${encodeURIComponent(sku)}`);
  if (!res) throw new Error('no answer');
  if (!res.ok) return null;
  const list = await res.json().catch(() => []);
  const id = Array.isArray(list) && list[0] && list[0].id;
  if (!id) return null;
  const img = await apiFetch(`/api/v1/images/${encodeURIComponent(id)}/thumbnail`);
  if (!img) throw new Error('no answer');
  return img.ok ? { id, thumb: URL.createObjectURL(await img.blob()) } : null;
}

export function posLoadLineThumbs(body, thumbs) {
  posWireThumbZoom(body, thumbs);
  const fill = sku => body.querySelectorAll('.pos-line-thumb').forEach(b => {
    if (b.dataset.posThumb !== sku) return;
    const t = thumbs.get(sku);
    if (!t) { b.remove(); return; }
    if (!b.firstChild) { const img = document.createElement('img'); img.src = t.thumb; img.alt = ''; b.appendChild(img); }
    b.hidden = false;
  });
  for (const sku of new Set(posCart.map(l => l.sku))) {
    if (thumbs.has(sku) || posThumbLoading.has(sku)) continue;
    posThumbLoading.add(sku);
    posFetchLineThumb(sku)
      .then(t => { thumbs.set(sku, t); fill(sku); })
      .catch(() => {}) // offline or no answer: asked again on the next redraw
      .finally(() => posThumbLoading.delete(sku));
  }
}

function posThumbFull(t) {
  t.fullLoad ||= apiFetch(`/api/v1/images/${encodeURIComponent(t.id)}/file`)
    .then(async r => (r && r.ok ? URL.createObjectURL(await r.blob()) : ''))
    .catch(() => '')
    .then(url => (t.full = url || t.thumb));
  return t.fullLoad;
}

function posWireThumbZoom(body, thumbs) {
  if (body.dataset.thumbZoom) {
    body._thumbZoomCheck?.();
    return;
  }
  body.dataset.thumbZoom = '1';
  let box = null, at = null;
  const hide = () => { box?.remove(); box = null; at = null; };
  const show = btn => {
    const t = thumbs.get(btn.dataset.posThumb);
    if (!t || at === btn) return;
    hide();
    at = btn;
    box = document.createElement('div');
    box.className = 'pos-thumb-zoom';
    const img = document.createElement('img');
    img.alt = btn.getAttribute('aria-label') || '';
    img.src = t.full || t.thumb;
    box.appendChild(img);
    document.body.appendChild(box);
    const place = () => {
      if (!box || at !== btn) return;
      const r = btn.getBoundingClientRect(), w = box.offsetWidth, h = box.offsetHeight;
      let left = r.right + 8;
      if (left + w > innerWidth - 8) left = Math.max(8, r.left - w - 8);
      box.style.left = `${left}px`;
      box.style.top = `${Math.max(8, Math.min(r.top, innerHeight - h - 8))}px`;
    };
    img.addEventListener('load', place);
    place();
    if (!t.full) posThumbFull(t).then(url => { if (at === btn && box) img.src = url; });
  };
  const thumbOf = e => e.target.closest?.('.pos-line-thumb');
  // 458.1: a click, a tap or Enter opens the picture over the screen, to zoom
  // in; the sharp file replaces the thumbnail there once it arrives.
  let closedAt = 0;
  const openLarge = async btn => {
    const t = thumbs.get(btn.dataset.posThumb);
    if (!t) return;
    hide();
    const { openImageViewer } = await import('./image-viewer.js' + new URL(import.meta.url).search);
    const viewer = openImageViewer(t.full || t.thumb, { label: btn.getAttribute('aria-label') || '', onClose: () => { closedAt = Date.now(); } });
    if (!t.full) posThumbFull(t).then(url => viewer.setSrc(url));
  };
  // A redraw replaces the rows: a picture left open for a row that went goes too.
  body._thumbZoomCheck = () => { if (at && !at.isConnected) hide(); };
  body.addEventListener('mouseover', e => { const b = thumbOf(e); if (b) show(b); });
  body.addEventListener('mouseout', e => { const b = thumbOf(e); if (b && !b.contains(e.relatedTarget)) hide(); });
  // Focus coming back from the closed viewer does not pop the preview up again.
  body.addEventListener('focusin', e => { const b = thumbOf(e); if (b && Date.now() - closedAt > 400) show(b); });
  body.addEventListener('focusout', e => { if (thumbOf(e)) hide(); });
  body.addEventListener('click', e => { const b = thumbOf(e); if (b) openLarge(b); });
  body.addEventListener('keydown', e => { if (e.key === 'Escape' && at) hide(); });
  window.addEventListener('scroll', () => { if (at) hide(); }, { capture: true, passive: true });
}
