// Stage 73.2.11 / 73.2.12 / 73.3.1 / 55.17 - the Loyalty screen (Sales &
// Marketplace -> Loyalty). Lazy module; nothing here loads at start-up.
//
//   Customer - a customer's points: balance, tier and what it gives, every
//              ledger entry in words with the document it came from, and a
//              manual adjustment (a reason, and a manager above the value).
//   Tiers    - the tier rules: threshold, multiplier, benefits, grace days.
//   Movement - the Loyalty Points Movement report for a period: earned,
//              redeemed, given back, taken back, adjusted, expired, closing,
//              and (when points are accrued) the liability in the books.
//   Voucher use (55.17) - each voucher in words (what, for whom, where,
//              when, usable now or why not, what it gave away).
//   Campaign results (55.17) - each campaign (trigger, message, who it
//              picks today, results). Its own page since 288.2.
//   Generate coupons (397.3) - N coupons with the same terms, each with an
//              unguessable code, printed on the receipt roll with a QR. A
//              coupon on Coupon use prints again from its row.
//   The Customer tab also shows the customer's recent bills, returns and
//   usable vouchers (55.17) - the till's own customer context.

let loyTiers = [];

function loyEsc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// What a ledger row was, in words, and whether it added or took points.
function loyEntry(e) {
  const ref = e.reference_id || '';
  if (e.transaction_type === 'Earn') {
    if (e.reference_doctype === 'RefundRequest') return ['Given back on a return', 1];
    if (e.reference_doctype === 'LoyaltyPointAdjustment') return ['Credited by adjustment', 1];
    if (e.reference_doctype === 'LoyaltyPointTransfer') return ['Received from a customer', 1];
    if (ref.endsWith(':REDEMPTION-REVERSAL')) return ['Not needed on the bill - handed back', 1];
    if (e.reference_doctype === 'POSCart') return ['Earned on a sale', 1];
    if (e.reference_doctype === 'SalesOrder') return ['Earned on an online order', 1];
    if (e.reference_doctype === 'LoyaltyOccasion') return [e.reason || 'Occasion points', 1];
    return ['Credited', 1];
  }
  if (e.transaction_type === 'Burn') return e.reference_doctype === 'LoyaltyExpiry' ? ['Expired', -1] : ['Redeemed', -1];
  if (e.transaction_type === 'Reversal') return ['Taken back on a return', -1];
  if (e.transaction_type === 'Adjustment' && e.reference_doctype === 'LoyaltyPointTransfer') return ['Sent to a customer', -1];
  if (e.transaction_type === 'Adjustment') return ['Debited by adjustment', -1];
  return [e.transaction_type, -1];
}

async function loyJSON(url, fallback) {
  const res = await apiFetch(url);
  if (!res || !res.ok) return fallback;
  try { return await res.json(); } catch (e) { return fallback; }
}

// Stage 155.7: each pane is its own sidebar entry ("loyalty:<pane>").
const LOY_PAGES = { customer: ['menu-loyalty', 'Customer Points'], tiers: ['menu-loyalty-tiers', 'Tiers'], movement: ['menu-loyalty-movement', 'Points Movement'], offers: ['menu-loyalty-offers', 'Coupon use'], campaigns: ['menu-loyalty-campaigns', 'Campaign results'], generate: ['menu-loyalty-generate', 'Generate coupons'] }; // 288.2: offers was vouchers + campaigns; 397.3 generate
export async function renderLoyaltyView(root) {
  const page = LOY_PAGES[currentViewTab] ? currentViewTab : 'customer';
  currentViewTab = page;
  setActiveMenu(LOY_PAGES[page][0]);
  const panel = document.createElement('div');
  panel.className = 'table-panel';
  panel.innerHTML = `
    <div class="page-header s-8ac016"><h1 class="page-title">${LOY_PAGES[page][1].replace('&', '&amp;')}</h1></div>
    <div class="s-6792e0">
      <section data-loy-pane="customer">
        <div class="s-e42572">
          <div class="form-group s-14cd8a"><label class="form-label" for="loy-customer-display">Customer</label>
            <input type="text" id="loy-customer-display" class="form-input" placeholder="Search by name or phone" autocomplete="off">
            <input type="hidden" id="loy-customer"></div>
          <button class="btn btn-outline" type="button" id="loy-adjust" disabled>Adjust points</button>
          <button class="btn btn-outline hidden" type="button" id="loy-transfer">Transfer points</button>
        </div>
        <div id="loy-summary" class="txn-hint s-f4e719">Pick a customer to see their points.</div>
        <div id="loy-context"></div>
        <div class="table-wrapper"><table>
          <thead><tr><th>When</th><th>What</th><th>Points</th><th>From</th><th>Store</th><th>Cashier</th><th>Expires</th></tr></thead>
          <tbody id="loy-ledger"></tbody>
        </table></div>
        <h3 class="s-113139">Adjustments</h3>
        <div class="table-wrapper"><table>
          <thead><tr><th>When</th><th>Points</th><th>Reason</th><th>Note</th><th>Status</th></tr></thead>
          <tbody id="loy-adjustments"></tbody>
        </table></div>
      </section>
      <section data-loy-pane="tiers" class="hidden">
        <div class="table-wrapper"><table>
          <thead><tr><th>Tier</th><th>Spend from</th><th>Earn multiplier</th><th>Benefits (shown at the till)</th><th>Grace days</th><th></th></tr></thead>
          <tbody id="loy-tiers"></tbody>
        </table></div>
        <div class="s-8a77e5"><button class="btn btn-outline btn-sm" type="button" id="loy-tier-add">Add a tier</button></div>
      </section>
      <section data-loy-pane="movement" class="hidden">
        <div class="s-e42572">
          <div class="form-group"><label class="form-label" for="loy-from">From</label><input type="date" id="loy-from" class="form-input"></div>
          <div class="form-group"><label class="form-label" for="loy-to">To</label><input type="date" id="loy-to" class="form-input"></div>
          <button class="btn btn-primary" type="button" id="loy-run">Show</button>
        </div>
        <div class="table-wrapper s-d2c171"><table>
          <thead><tr><th>Movement</th><th>Points</th><th>Value</th></tr></thead>
          <tbody id="loy-movement"><tr><td colspan="3" class="txn-hint">Choose a period and click Show (blank = all time).</td></tr></tbody>
        </table></div>
      </section>
      <section data-loy-pane="offers" class="hidden">
        <div class="table-wrapper"><table>
          <thead><tr><th>Code</th><th>Gives</th><th>For</th><th>Where</th><th>Valid</th><th>Used</th><th>Now</th><th>Discount given</th><th></th></tr></thead>
          <tbody id="loy-vouchers"></tbody>
        </table></div>
        <div class="s-1388c0"><button class="btn btn-outline btn-sm" type="button" data-loy-open="Voucher">Add or edit coupons</button></div>
      </section>
      <section data-loy-pane="campaigns" class="hidden">
        <div class="table-wrapper"><table>
          <thead><tr><th>Campaign</th><th>Trigger</th><th>Sent by</th><th>Status</th><th>Message as sent</th><th>Would pick today</th><th>Skipped: no consent</th><th>Sent to</th><th>Sales since</th><th>Cost</th><th>Return</th></tr></thead>
          <tbody id="loy-campaigns"></tbody>
        </table></div>
        <div class="s-8a77e5"><button class="btn btn-outline btn-sm" type="button" data-loy-open="Campaign">Add or edit campaigns</button></div>
      </section>
      <section data-loy-pane="generate" class="hidden">
        <div class="s-e42572">
          <div class="form-group"><label class="form-label" for="cpn-count">How many</label><input type="number" id="cpn-count" class="form-input" min="1" max="500" value="10"></div>
          <div class="form-group"><label class="form-label" for="cpn-type">Type</label><select id="cpn-type" class="form-input"><option value="Percentage">% off</option><option value="Flat">Rs off</option></select></div>
          <div class="form-group"><label class="form-label" for="cpn-value">Value</label><input type="number" id="cpn-value" class="form-input" min="1"></div>
          <div class="form-group"><label class="form-label" for="cpn-max">Max off Rs (% only)</label><input type="number" id="cpn-max" class="form-input" min="0"></div>
          <div class="form-group"><label class="form-label" for="cpn-min">Min bill Rs</label><input type="number" id="cpn-min" class="form-input" min="0"></div>
        </div>
        <div class="s-e42572">
          <div class="form-group"><label class="form-label" for="cpn-from">From</label><input type="date" id="cpn-from" class="form-input"></div>
          <div class="form-group"><label class="form-label" for="cpn-until">Until</label><input type="date" id="cpn-until" class="form-input"></div>
          <div class="form-group"><label class="form-label" for="cpn-channel">Use at</label><select id="cpn-channel" class="form-input"><option value="">Store and online</option><option value="POS">Store only</option><option value="Online">Online only</option></select></div>
          <div class="form-group"><label class="form-label" for="cpn-uses">Uses per coupon</label><input type="number" id="cpn-uses" class="form-input" min="1" value="1"></div>
          <label class="form-label"><input type="checkbox" id="cpn-nwo"> Not with offers</label>
        </div>
        <div class="s-e42572">
          <div class="form-group"><label class="form-label" for="cpn-stores">Stores</label><input type="text" id="cpn-stores" class="form-input" placeholder="All"></div>
          <div class="form-group"><label class="form-label" for="cpn-cities">Cities</label><input type="text" id="cpn-cities" class="form-input" placeholder="All"></div>
          <div class="form-group"><label class="form-label" for="cpn-brands">Brands</label><input type="text" id="cpn-brands" class="form-input" placeholder="All"></div>
          <div class="form-group"><label class="form-label" for="cpn-categories">Categories</label><input type="text" id="cpn-categories" class="form-input" placeholder="All"></div>
        </div>
        <div class="s-8a77e5"><button class="btn btn-primary" type="button" id="cpn-make">Generate</button></div>
        <div id="cpn-result" class="s-8a77e5"></div>
      </section>
      <div id="loy-error" class="login-error hidden"></div>
    </div>`;
  root.appendChild(panel);
  const q = id => panel.querySelector('#' + id);
  const show = tab => {
    panel.querySelectorAll('[data-loy-pane]').forEach(s => s.classList.toggle('hidden', s.dataset.loyPane !== tab));
    if (tab === 'tiers') loadTiers(panel);
    if (tab === 'offers') loadVouchers(panel);
    if (tab === 'campaigns') loadCampaigns(panel);
  };
  panel.addEventListener('click', e => {
    // Vouchers and campaigns are set up on their own records.
    const open = e.target.dataset.loyOpen;
    if (open) { currentDoctype = open; currentSearchQuery = ''; currentTablePage = 1; renderView('doctype-table'); }
    const one = e.target.dataset.cpnPrint;
    if (one) guardAgainstDoubleSubmit(e.target, 'Printing...', () => printCouponFromList(one));
  });
  q('cpn-make').addEventListener('click', e => guardAgainstDoubleSubmit(e.currentTarget, 'Generating...', () => generateCoupons(panel)));
  attachCodeNamePicker(q('loy-customer-display'), q('loy-customer'), 'Customer');
  q('loy-customer').addEventListener('change', () => loadCustomer(panel));
  q('loy-adjust').addEventListener('click', () => adjustPoints(panel));
  q('loy-transfer').addEventListener('click', () => transferPoints(panel));
  q('loy-run').addEventListener('click', () => runMovement(panel));
  q('loy-tier-add').addEventListener('click', () => { loyTiers.push({ id: 0, tier: '', min_spend: 0, earn_multiplier: 1, benefits: '', grace_days: 0 }); drawTiers(panel); });
  show(page);
}

async function loadCustomer(panel) {
  const id = panel.querySelector('#loy-customer').value.trim();
  const summary = panel.querySelector('#loy-summary');
  panel.querySelector('#loy-adjust').disabled = !id;
  if (!id) return;
  const [ledger, cust, adj, xfer] = await Promise.all([
    loyJSON(`/api/v1/loyalty/ledger?customer_id=${encodeURIComponent(id)}`, null),
    loyJSON(`/api/v1/doc/Customer/${encodeURIComponent(id)}`, {}),
    loyJSON(`/api/v1/loyalty/adjustments?customer_id=${encodeURIComponent(id)}`, { adjustments: [] }),
    loyJSON('/api/v1/loyalty/transfers', { enabled: false })
  ]);
  panel.querySelector('#loy-transfer').classList.toggle('hidden', !xfer.enabled);
  if (!loyTiers.length) loyTiers = await loyJSON('/api/v1/crm/loyalty-tier-rules', []) || [];
  const data = cust.data || cust;
  const tier = data.loyalty_tier || '';
  const rule = loyTiers.find(t => t.tier === tier);
  if (!ledger) { summary.textContent = 'The points could not be looked up.'; return; }
  summary.innerHTML = `<strong>${loyEsc(data.name || id)}</strong> has <strong>${ledger.balance}</strong> point${ledger.balance === 1 ? '' : 's'}${ledger.balance < 0 ? ' (negative: a return took back points already spent - new purchases pay it back)' : ''}.
    Tier: <strong>${loyEsc(tier || 'none yet')}</strong>${rule && rule.benefits ? ` &middot; ${loyEsc(rule.benefits)}` : ''}${data.loyalty_tier_below_since ? ` &middot; spend below this tier since ${loyEsc(data.loyalty_tier_below_since)} (kept for ${rule ? rule.grace_days : 0} grace days)` : ''}`;
  const entries = ledger.ledger || ledger.entries || [];
  panel.querySelector('#loy-ledger').innerHTML = entries.length ? entries.map(e => {
    const [what, sign] = loyEntry(e);
    return `<tr><td>${loyEsc(String(e.created_at || '').slice(0, 16).replace('T', ' '))}</td><td>${loyEsc(what)}</td>
      <td class="u-fw6 ${sign > 0 ? 'u-good' : 'u-bad'}">${sign > 0 ? '+' : '-'}${e.points}</td>
      <td>${loyEsc(e.reference_id || '')}</td><td>${loyEsc(e.location || '')}</td><td>${loyEsc(e.created_by || '')}</td><td>${loyEsc(e.expires_at ? String(e.expires_at).slice(0, 10) : '')}</td></tr>`;
  }).join('') : '<tr><td colspan="7" class="txn-hint">No points yet.</td></tr>';
  loadCustomerContext(panel, id);
  const list = adj.adjustments || [];
  panel.querySelector('#loy-adjustments').innerHTML = list.length ? list.map(a => `<tr><td>${loyEsc(a.created_at)}</td>
      <td>${a.points > 0 ? '+' : ''}${a.points}</td><td>${loyEsc(a.reason_code)}</td><td>${loyEsc(a.note || '')}</td><td>${loyEsc(a.status)}</td></tr>`).join('')
    : '<tr><td colspan="5" class="txn-hint">No manual adjustments.</td></tr>';
}

async function adjustPoints(panel) {
  const id = panel.querySelector('#loy-customer').value.trim();
  if (!id) return;
  const codes = (await loyJSON('/api/v1/doc/ReasonCode?limit=500', [])) || [];
  const docs = (Array.isArray(codes) ? codes : (codes.data || codes.documents || [])).map(d => ({ id: d.id, ...(d.data || d) }))
    .filter(d => d.category === 'Loyalty Adjustment' && (d.status || 'Active') === 'Active');
  if (!docs.length) {
    await showCustomAlert('Adjustments need a reason, and no Loyalty Adjustment reason codes exist yet. Add one under Setup -> Reason Codes.', 'Adjust points');
    return;
  }
  const html = `<div class="form-group s-8a77e5"><label class="form-label">Points (+ to credit, - to debit)</label><input type="number" step="1" class="form-input" data-adj="points"></div>
    <div class="form-group"><label class="form-label">Reason</label><select class="form-select" data-adj="reason"><option value="">Choose a reason...</option>
      ${docs.map(c => `<option value="${loyEsc(c.id)}">${loyEsc(c.code || c.id)}${c.description ? ` - ${loyEsc(c.description)}` : ''}</option>`).join('')}</select></div>
    <div class="form-group"><label class="form-label">Note</label><input class="form-input" data-adj="note" placeholder="What happened (for the audit trail)"></div>`;
  const picked = await new Promise(resolve => {
    const backdrop = document.getElementById('custom-dialog-container');
    const extra = document.getElementById('custom-dialog-extra');
    document.getElementById('custom-dialog-title').textContent = 'Adjust points';
    document.getElementById('custom-dialog-message').textContent = 'A new ledger entry is added - nothing is edited. Above the approval value it waits for a manager under Approvals.';
    extra.innerHTML = html;
    extra.classList.remove('hidden');
    document.getElementById('custom-dialog-cancel-btn').style.display = '';
    backdrop.classList.remove('hidden');
    const done = v => {
      backdrop.classList.add('hidden');
      extra.innerHTML = '';
      extra.classList.add('hidden');
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(b => { const el = document.getElementById(b); el.replaceWith(el.cloneNode(true)); });
      resolve(v);
    };
    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => done({
      points: parseInt(extra.querySelector('[data-adj="points"]').value, 10) || 0,
      reason_code: extra.querySelector('[data-adj="reason"]').value,
      note: extra.querySelector('[data-adj="note"]').value.trim()
    }));
    document.getElementById('custom-dialog-cancel-btn').addEventListener('click', () => done(null));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done(null));
  });
  if (!picked) return;
  const res = await apiFetch('/api/v1/loyalty/adjustments', { method: 'POST', body: JSON.stringify({ customer_id: id, ...picked }) });
  if (!res || !res.ok) { await showApiError(res, 'The adjustment was not made.'); return; }
  const a = await res.json();
  await showCustomAlert(a.status === 'Posted'
    ? `${a.points > 0 ? 'Credited' : 'Debited'} ${Math.abs(a.points)} point(s).`
    : `${Math.abs(a.points)} point(s) (worth ${Number(a.points_value).toFixed(2)}) need a ${a.required_role || 'manager'}'s approval - the request is waiting under Approvals.`, 'Adjust points');
  loadCustomer(panel);
}

// Stage 146.2.6: one small form in the shared dialog; resolves with collect(extra) or null.
function loyForm(title, html, collect, wire) {
  return new Promise(resolve => {
    const backdrop = document.getElementById('custom-dialog-container');
    const extra = document.getElementById('custom-dialog-extra');
    document.getElementById('custom-dialog-title').textContent = title;
    document.getElementById('custom-dialog-message').textContent = '';
    extra.innerHTML = html;
    extra.classList.remove('hidden');
    document.getElementById('custom-dialog-cancel-btn').style.display = '';
    backdrop.classList.remove('hidden');
    if (wire) wire(extra);
    const done = v => {
      backdrop.classList.add('hidden');
      extra.innerHTML = '';
      extra.classList.add('hidden');
      ['custom-dialog-ok-btn', 'custom-dialog-cancel-btn', 'custom-dialog-close-btn'].forEach(b => { const el = document.getElementById(b); el.replaceWith(el.cloneNode(true)); });
      resolve(v);
    };
    document.getElementById('custom-dialog-ok-btn').addEventListener('click', () => done(collect(extra)));
    document.getElementById('custom-dialog-cancel-btn').addEventListener('click', () => done(null));
    document.getElementById('custom-dialog-close-btn').addEventListener('click', () => done(null));
  });
}

// Move usable points to another customer: the sender's code, then (above the
// approval value) a manager under Approvals.
async function transferPoints(panel) {
  const id = panel.querySelector('#loy-customer').value.trim();
  if (!id) return;
  const picked = await loyForm('Transfer points', `<div class="form-group s-8a77e5"><label class="form-label">To customer</label>
      <input class="form-input" data-xf="to-display" placeholder="Name or phone" autocomplete="off"><input type="hidden" data-xf="to"></div>
    <div class="form-group"><label class="form-label">Points</label><input type="number" step="1" class="form-input" data-xf="points"></div>`,
  x => ({ to_customer: x.querySelector('[data-xf="to"]').value.trim(), points: parseInt(x.querySelector('[data-xf="points"]').value, 10) || 0 }),
  x => attachCodeNamePicker(x.querySelector('[data-xf="to-display"]'), x.querySelector('[data-xf="to"]'), 'Customer'));
  if (!picked) return;
  const res = await apiFetch('/api/v1/loyalty/transfers', { method: 'POST', body: JSON.stringify({ from_customer: id, ...picked }) });
  if (!res || !res.ok) { await showApiError(res, 'The transfer was not started.'); return; }
  const t = await res.json();
  const code = await loyForm('Code from sender', '<div class="form-group s-8a77e5"><label class="form-label">Code</label><input class="form-input" data-xf="otp" inputmode="numeric" autocomplete="one-time-code"></div>',
    x => x.querySelector('[data-xf="otp"]').value.trim());
  if (!code) return;
  const ok = await apiFetch(`/api/v1/loyalty/transfers/${encodeURIComponent(t.id)}/confirm`, { method: 'POST', body: JSON.stringify({ otp: code }) });
  if (!ok || !ok.ok) { await showApiError(ok, 'The transfer was not made.'); return; }
  const d = await ok.json();
  await showCustomAlert(d.status === 'Posted' ? `Sent ${d.points} point(s).` : `${d.points} point(s) wait for a ${d.required_role || 'manager'}'s approval under Approvals.`, 'Transfer points');
  loadCustomer(panel);
}

async function loadTiers(panel) {
  loyTiers = (await loyJSON('/api/v1/crm/loyalty-tier-rules', [])) || [];
  drawTiers(panel);
}

function drawTiers(panel) {
  const body = panel.querySelector('#loy-tiers');
  body.innerHTML = loyTiers.length ? loyTiers.map((t, i) => `<tr data-tier="${i}">
      <td><input class="form-input" data-f="tier" value="${loyEsc(t.tier)}" maxlength="50" placeholder="e.g. Gold"></td>
      <td><input type="number" min="0" step="1" class="form-input" data-f="min_spend" value="${t.min_spend}" aria-label="Spend from"></td>
      <td><input type="number" min="0.01" step="0.05" class="form-input" data-f="earn_multiplier" value="${t.earn_multiplier}" aria-label="Earn multiplier"></td>
      <td><input class="form-input" data-f="benefits" value="${loyEsc(t.benefits || '')}" placeholder="e.g. Free alterations"></td>
      <td><input type="number" min="0" step="1" class="form-input" data-f="grace_days" value="${t.grace_days || 0}" aria-label="Grace days"></td>
      <td class="s-86abda"><button class="action-btn" type="button" data-tier-save="${i}">Save</button>
        ${t.id ? `<button class="action-btn action-btn-danger" type="button" data-tier-del="${i}">Delete</button>` : ''}</td></tr>`).join('')
    : '<tr><td colspan="6" class="txn-hint">No tiers yet - add one.</td></tr>';
  body.onclick = async e => {
    const save = e.target.dataset.tierSave, del = e.target.dataset.tierDel;
    if (save !== undefined) {
      const row = body.querySelector(`[data-tier="${save}"]`);
      const val = f => row.querySelector(`[data-f="${f}"]`).value;
      const t = loyTiers[Number(save)];
      const rule = { id: t.id || 0, tier: val('tier').trim(), min_spend: parseFloat(val('min_spend')) || 0, earn_multiplier: parseFloat(val('earn_multiplier')) || 1,
        benefits: val('benefits').trim(), grace_days: parseInt(val('grace_days'), 10) || 0 };
      // 397.1: a saved tier's new name moves everywhere the old one is used.
      if (t.id && rule.tier && rule.tier !== t.tier
        && !await showCustomConfirm(`Rename ${t.tier} to ${rule.tier}? Its customers, offers, segments and journeys move with it.`, 'Rename tier')) return;
      const res = await apiFetch('/api/v1/crm/loyalty-tier-rules', { method: 'POST', body: JSON.stringify(rule) });
      if (!res || !res.ok) { await showApiError(res, 'The tier was not saved.'); return; }
      const out = await res.json().catch(() => ({}));
      const rn = out && out.renamed;
      showToast(rn ? `${rn.from} renamed to ${rn.to} · ${rn.customers} customer${rn.customers === 1 ? '' : 's'} moved.` : `Tier ${rule.tier} saved.`, { variant: 'success' });
      loadTiers(panel);
    }
    if (del !== undefined) {
      const t = loyTiers[Number(del)];
      if (!await showCustomConfirm(`Delete the ${t.tier} tier? Customers on it move to the tier their spend reaches next time they earn.`, 'Delete tier')) return;
      const res = await apiFetch(`/api/v1/crm/loyalty-tier-rules?id=${t.id}`, { method: 'DELETE' });
      if (!res || !res.ok) { await showApiError(res, 'The tier was not deleted.'); return; }
      loadTiers(panel);
    }
  };
}

async function runMovement(panel) {
  const params = new URLSearchParams();
  const from = panel.querySelector('#loy-from').value, to = panel.querySelector('#loy-to').value;
  if (from) params.set('from_date', from);
  if (to) params.set('to_date', to);
  const body = await loyJSON(`/api/v1/reports/run/loyalty-points-movement${params.toString() ? '?' + params : ''}`, null);
  const out = panel.querySelector('#loy-movement');
  if (!body) { out.innerHTML = '<tr><td colspan="3">The report could not be run.</td></tr>'; return; }
  out.innerHTML = (body.rows || []).map(r => {
    const strong = /balance|books/i.test(r.movement) || /DIFFERENCE/.test(r.movement);
    return `<tr${strong ? ' class="u-fw6"' : ''}><td>${loyEsc(r.movement)}</td><td>${r.points == null ? '' : r.points}</td>
      <td>${r.value == null ? '' : (typeof r.value === 'number' ? r.value.toFixed(2) : loyEsc(r.value))}</td></tr>`;
  }).join('');
}

// loadCustomerContext (55.17): the customer's sales side next to their
// points - what the points are worth, how far the next tier is, the last
// bills and returns, and the vouchers they can use now. The till's own
// customer context (GET /api/v1/pos/customer-context), so both screens say
// the same; left out quietly for a user without the till.
async function loadCustomerContext(panel, id) {
  const box = panel.querySelector('#loy-context');
  box.innerHTML = '';
  const c = await loyJSON(`/api/v1/pos/customer-context?customer_id=${encodeURIComponent(id)}`, null);
  if (!c || panel.querySelector('#loy-customer').value.trim() !== id) return;
  const money = n => Number(n || 0).toFixed(2);
  const rows = (list, cells, empty, cols) => list.length ? list.map(x => `<tr>${cells(x).map(v => `<td>${v && v.copy !== undefined ? copyableCell(v.copy, v.copy) : loyEsc(v)}</td>`).join('')}</tr>`).join('')
    : `<tr><td colspan="${cols}" class="txn-hint">${empty}</td></tr>`;
  const offers = c.consent_sms || c.consent_whatsapp
    ? `Agreed to offers by ${[c.consent_sms ? 'SMS' : '', c.consent_whatsapp ? 'WhatsApp' : ''].filter(Boolean).join(' and ')}.`
    : 'Has not agreed to offers - no SMS or WhatsApp.';
  box.innerHTML = `<div class="txn-hint s-759e41">${loyEsc(offers)} Points worth <strong>${money(c.points_value)}</strong>${c.expiring_soon ? ` &middot; ${c.expiring_soon} expire in 30 days` : ''}${c.pending ? ` &middot; ${c.pending} pending` : ''}.
      Spend counted for tiers: <strong>${money(c.spend)}</strong>${c.next_tier ? ` &middot; ${money(c.to_next_tier)} more reaches <strong>${loyEsc(c.next_tier)}</strong>` : ''}.</div>
    <div class="s-7edd3d">
      <div class="table-wrapper"><table><thead><tr><th>Last bills</th><th>Date</th><th>Amount</th><th>Lines</th></tr></thead>
        <tbody>${rows(c.recent_bills || [], b => [{ copy: b.cart_number }, b.date, money(b.amount), b.lines], 'No bills yet.', 4)}</tbody></table></div>
      <div class="table-wrapper"><table><thead><tr><th>Returns</th><th>Bill</th><th>Status</th><th>Refund</th></tr></thead>
        <tbody>${rows(c.recent_returns || [], r => [{ copy: r.id }, { copy: r.bill }, r.status, r.refund ? money(r.refund) : '-'], 'No returns.', 4)}</tbody></table></div>
      <div class="table-wrapper"><table><thead><tr><th>Coupons to use</th><th>Gives</th><th>Expires</th></tr></thead>
        <tbody>${rows(c.vouchers || [], v => [v.code, v.offer, v.expires || '-'], 'None right now.', 3)}</tbody></table></div>
    </div>`;
}

// loadVouchers / loadCampaigns (55.17): vouchers and campaigns in words.
const loyMoney = n => Number(n || 0).toFixed(2);

async function loadVouchers(panel) {
  const v = await loyJSON('/api/v1/loyalty/vouchers', null);
  const money = loyMoney;
  const vouchers = (v && v.vouchers) || [];
  panel.querySelector('#loy-vouchers').innerHTML = !v ? '<tr><td colspan="9" class="txn-hint">The coupons could not be looked up.</td></tr>'
    : vouchers.length ? vouchers.map(x => `<tr><td class="s-eed0f8">${loyEsc(x.code)}</td><td>${loyEsc(x.gives)}</td><td>${loyEsc(x.for)}</td><td>${loyEsc(x.where)}</td>
        <td>${loyEsc(x.valid_from || 'now')} to ${loyEsc(x.expiry_date || 'no end')}</td><td>${x.used_count}${x.max_uses ? ` of ${x.max_uses}` : ''}</td>
        <td class="${x.usable ? 'u-good' : 'u-muted'}">${loyEsc(x.state)}</td><td>${money(x.discount_given)}</td>
        <td>${x.printable && x.id ? `<button class="btn btn-outline btn-sm" type="button" data-cpn-print="${loyEsc(x.id)}">Print</button>` : ''}</td></tr>`).join('')
    : '<tr><td colspan="9" class="txn-hint">No coupons yet.</td></tr>';
}

async function loadCampaigns(panel) {
  const c = await loyJSON('/api/v1/loyalty/campaigns', null);
  const money = loyMoney;
  const campaigns = (c && c.campaigns) || [];
  panel.querySelector('#loy-campaigns').innerHTML = !c ? '<tr><td colspan="11" class="txn-hint">The campaigns could not be looked up.</td></tr>'
    : campaigns.length ? campaigns.map(x => `<tr><td class="s-eed0f8">${loyEsc(x.name || x.id)}</td><td>${loyEsc(x.trigger)}</td>
        <td>${x.note ? `<span class="s-a9b0eb">${loyEsc(x.note)}</span>` : loyEsc(x.channel)}</td><td>${loyEsc(x.status)}</td>
        <td>${loyEsc(x.message_preview || '-')}</td><td>${x.note ? 'No one' : x.status === 'Active' ? `${x.picks_today} customer${x.picks_today === 1 ? '' : 's'}` : 'Paused'}</td><td>${x.skipped_no_consent || 0}</td><td>${x.sent_to}</td>
        <td>${money(x.sales_since)}</td><td>${x.cost ? money(x.cost) : '-'}</td><td>${!x.sent_to ? 'Nothing sent yet' : x.roi == null ? '-' : `${Math.round(x.roi * 100)}%`}</td></tr>`).join('')
    : '<tr><td colspan="11" class="txn-hint">No campaigns yet.</td></tr>';
}

// generateCoupons (397.3): POST /api/v1/loyalty/coupons/generate with the
// form's terms. The codes come back this once, so the result offers Print all.
async function generateCoupons(panel) {
  const q = id => panel.querySelector('#' + id);
  const num = id => q(id).value === '' ? undefined : Number(q(id).value);
  const terms = {
    discount_type: q('cpn-type').value, discount_value: num('cpn-value'), max_discount: num('cpn-max'), min_bill: num('cpn-min'),
    valid_from: q('cpn-from').value, expiry_date: q('cpn-until').value, channel: q('cpn-channel').value, max_uses: num('cpn-uses'),
    stores: q('cpn-stores').value.trim(), cities: q('cpn-cities').value.trim(), brands: q('cpn-brands').value.trim(),
    categories: q('cpn-categories').value.trim(), not_with_offers: q('cpn-nwo').checked
  };
  Object.keys(terms).forEach(k => { if (terms[k] === undefined || terms[k] === '' || terms[k] === false) delete terms[k]; });
  const res = await apiFetch('/api/v1/loyalty/coupons/generate', { method: 'POST', body: JSON.stringify({ count: Number(q('cpn-count').value), terms }) });
  if (!res || !res.ok) { await showApiError(res, 'The coupons were not made.'); return; }
  const b = await res.json();
  const box = q('cpn-result');
  box.innerHTML = `<div class="txn-hint">${b.coupons.length} coupons · ${loyEsc(b.gives)} · ${loyEsc(b.status)} · ${loyEsc(b.batch)}</div>
    <div class="s-8a77e5"><button class="btn btn-primary btn-sm" type="button" data-cpn-all>Print all</button></div>
    <div class="table-wrapper s-8a77e5"><table><thead><tr><th>Code</th></tr></thead>
      <tbody>${b.coupons.map(c => `<tr><td class="s-eed0f8">${loyEsc(c.code)}</td></tr>`).join('')}</tbody></table></div>`;
  box.querySelector('[data-cpn-all]').addEventListener('click', e => guardAgainstDoubleSubmit(e.currentTarget, 'Printing...', () => printCoupons(b)));
  showToast(`${b.coupons.length} coupons made.`, { variant: 'success' });
}

// printCouponFromList prints one coupon again from Coupon use (its slip
// words come from GET /api/v1/loyalty/coupons/{id}/slip).
async function printCouponFromList(id) {
  const res = await apiFetch(`/api/v1/loyalty/coupons/${encodeURIComponent(id)}/slip`);
  if (!res || !res.ok) { await showApiError(res, 'The coupon could not be printed.'); return; }
  await printCoupons(await res.json());
}

// printCoupons puts every coupon of b on one roll slip, a cut line between
// them: what it gives, a QR of the code, the code, when, and its terms.
async function printCoupons(b) {
  const v = new URL(import.meta.url).search;
  const { encodeQR } = await import('./sticker-engine.js' + v);
  const qr = text => {
    const m = encodeQR(text, 'M');
    if (!m) return '';
    const n = m.size, pad = 4, cells = [];
    m.modules.forEach((row, y) => row.forEach((on, x) => { if (on) cells.push(`M${x + pad},${y + pad}h1v1h-1z`); }));
    return `<svg class="cpn-qr" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${n + 2 * pad} ${n + 2 * pad}" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#fff"/><path d="${cells.join('')}" fill="#000"/></svg>`;
  };
  const shop = loyEsc((window.erpWorkingStore || {}).name || '');
  const html = b.coupons.map(c => `${shop ? `<div class="cpn-small">${shop}</div>` : ''}<div class="cpn-head">${loyEsc(b.gives)}</div>
    ${qr(c.code)}<div class="cpn-code">${loyEsc(c.code)}</div>
    ${b.valid ? `<div class="cpn-small">${loyEsc(b.valid)}</div>` : ''}${(b.terms || []).map(t => `<div class="cpn-small">${loyEsc(t)}</div>`).join('')}`).join('<hr>');
  const browser = () => {
    const area = document.getElementById('receipt-print-area');
    if (!area) return;
    area.innerHTML = `<div class="tdp-slip">${html}</div>`;
    area.classList.add('printing');
    window.print();
    setTimeout(() => area.classList.remove('printing'), 500);
  };
  try {
    const docs = await import('./trade-docs.js' + v);
    await docs.printSlip(html, b.batch || (b.coupons[0] || {}).id || 'Coupon', browser);
  } catch (e) {
    console.debug('[Loyalty] coupon slip unavailable, using the browser', e);
    browser();
  }
}
