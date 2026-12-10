// Stage 99.2 (user, 2026-10-19: "Shopify Integration"; D1-D6 approved
// 2026-10-21): a Shopify channel's own page, opened from Setup ▸ PIM ▸
// Channel (the Shopify button on a Shopify channel's row).
//
// Connect (shop address, the custom app's admin token, its webhook secret,
// Test connection - which names any access the app is missing), map each
// Shopify location to a store (D3) with a safety buffer, the price list
// Shopify sells at, the sync switches, register the webhooks; then the
// day-to-day buttons: publish designs, link existing products, send prices
// or stock now, the stock mismatch report, pull orders, bring in payouts, and
// the recent runs. Everything goes through /api/v1/shopify/{channel}.

const esc = (s) => window.escapeHTMLText(String(s ?? ''));
// 49.8.5: a credential timestamp on one short line.
const shpWhen = (v) => v ? String(v).slice(0, 16).replace('T', ' ') : '—';
// 386.1/386.2: the modules the link serves, by their API short name.
const SHP_MODULES = { pim: 'PIM', oms: 'OMS', crm: 'CRM' };
let lastCheck = null;

async function call(path, body) {
  const res = await apiFetch(path, body === undefined ? undefined : { method: 'POST', body: JSON.stringify(body) });
  if (!res) return null;
  if (!res.ok) { await showApiError(res, 'Shopify did not answer that.'); return null; }
  return res.json().catch(() => ({}));
}

export async function renderShopifyPage(root, channel, from) {
  if (!root) return;
  const base = `/api/v1/shopify/${encodeURIComponent(channel)}`;
  const [ov, storesRes, linksRes, segRes] = await Promise.all([
    call(base),
    apiFetch('/api/v1/doc/Location?limit=500').then(r => (r && r.ok ? r.json() : [])).catch(() => []),
    apiFetch(`${base}/links`).then(r => (r && r.ok ? r.json() : { links: [] })).catch(() => ({ links: [] })),
    apiFetch('/api/v1/crm/segments').then(r => (r && r.ok ? r.json() : { segments: [] })).catch(() => ({ segments: [] })) // 412.1
  ]);
  if (!ov) return;
  const stores = (storesRes || []).filter(s => (s.status || 'Active') === 'Active');
  const links = linksRes.links || [];
  const s = ov.settings || {};
  const saved = [...new Set([...Object.keys(s.locations || {}), ...(s.one_location ? [s.one_location] : [])])];
  const locs = (lastCheck && lastCheck.channel === channel ? lastCheck.locations : null) || saved.map(id => ({ id, name: id.split('/').pop() }));
  const storeOpts = (v) => `<option value="">— not used —</option>${stores.map(st => `<option value="${esc(st.id)}"${st.id === v ? ' selected' : ''}>${esc(st.name || st.id)}</option>`).join('')}`;
  // 407.1: store to store (a location per store) or one location (the stores ticked, added up).
  const oneLayout = s.stock_layout === 'one';
  const oneStores = new Set(s.one_stores || []);
  const locOpts = (v) => `<option value="">— choose —</option>${locs.map(l => `<option value="${esc(l.id)}"${l.id === v ? ' selected' : ''}>${esc(l.name)}</option>`).join('')}`;
  // 386.1: only the parts of the modules this client holds.
  const held = ov.modules?.length ? ov.modules : Object.keys(SHP_MODULES);
  const has = (...ms) => ms.some(m => held.includes(m));
  const apps = ov.apps || {};
  const hide = (on) => (on ? '' : ' hidden');
  const tick = (id, label, on) => `<label class="s-aad788"><input type="checkbox" id="${id}"${on ? ' checked' : ''}> ${label}</label>`;
  // 412.1: CRM's segments, and what each is on Shopify.
  const segs = (segRes.segments || []).filter(g => g.status !== 'Archived');
  const segOn = new Set(s.segments || []);
  const segNote = (id) => {
    const l = (s.segment_links || {})[id];
    if (!l) return '';
    return l.error ? ` <span class="badge badge-danger" title="${esc(l.error)}">Failed</span>`
      : ` <span class="text-muted">· ${l.tagged} tagged · ${l.not_on_shopify} not on Shopify</span>`;
  };
  root.innerHTML = `
    <div class="page-header"><div class="page-title-section"><h1 class="page-title">Shopify — ${esc(ov.name || channel)}</h1></div>
      <div><button type="button" class="btn btn-outline" id="shp-back">← ${from === 'oms' ? 'OMS settings' : 'Channels'}</button></div></div>
    <div class="table-panel s-7effd2">
      <h2 class="card-title">1. Connect</h2>
      <div class="s-aad644">
        <div class="form-group"><label class="form-label" for="shp-domain">Shop address</label><input id="shp-domain" class="form-input s-a20ea0" placeholder="yourstore.myshopify.com" value="${esc(ov.shop_domain || '')}"></div>
        <div class="form-group"><label class="form-label" for="shp-client-id">Client ID</label><input id="shp-client-id" class="form-input s-30196d" autocomplete="off" value="${esc(ov.client_id || '')}"></div>
        <div class="form-group"><label class="form-label" for="shp-client-secret">Client secret</label><input id="shp-client-secret" type="text" class="form-input secret-input s-0fac91" autocomplete="off" spellcheck="false" placeholder="${ov.client_secret_set ? 'saved - type to replace' : ''}"></div>
        <button type="button" class="btn btn-primary" id="shp-save-cred">Save</button>
        <button type="button" class="btn btn-outline" id="shp-check"${ov.credentials_set ? '' : ' disabled'}>Test connection</button>
        ${ov.credentials_set ? '<button type="button" class="btn btn-outline" id="shp-disconnect">Disconnect</button>' : ''}
      </div>
      <details${ov.access_token_set ? ' open' : ''}><summary>Fixed token (older app)</summary><div class="s-aad644">
        <div class="form-group"><label class="form-label" for="shp-token">Admin API access token</label><input id="shp-token" type="text" class="form-input secret-input s-30196d" autocomplete="off" spellcheck="false" placeholder="${ov.access_token_set ? 'saved - type to replace' : 'shpat_...'}"></div>
        <div class="form-group"><label class="form-label" for="shp-secret">Webhook secret</label><input id="shp-secret" type="text" class="form-input secret-input s-0fac91" autocomplete="off" spellcheck="false" placeholder="${ov.webhook_secret_set ? 'saved - type to replace' : 'API secret key'}"></div>
      </div></details>
      ${held.length > 1 ? `<details${Object.keys(apps).length ? ' open' : ''}><summary>Own app per module</summary>${held.map(m => `<div class="s-aad644">
        <div class="form-group"><label class="form-label" for="shp-app-id-${m}">${SHP_MODULES[m]} client ID</label><input id="shp-app-id-${m}" data-shp-app="${m}" class="form-input s-30196d" autocomplete="off" placeholder="blank = the main app" value="${esc((apps[m] || {}).client_id || '')}"></div>
        <div class="form-group"><label class="form-label" for="shp-app-secret-${m}">${SHP_MODULES[m]} client secret</label><input id="shp-app-secret-${m}" type="text" class="form-input secret-input s-0fac91" autocomplete="off" spellcheck="false" placeholder="${(apps[m] || {}).client_secret_set ? 'saved - type to replace' : ''}"></div>
        ${apps[m] ? `<button type="button" class="btn btn-outline" data-shp-app-remove="${m}">Remove</button>` : ''}</div>`).join('')}</details>` : ''}
      ${ov.credentials_set ? `<div class="text-muted s-8a77e5">Owner ${esc((ov.credential || {}).owner || '—')} · Last used ${esc(shpWhen((ov.credential || {}).last_used_at))} · Expires ${(ov.credential || {}).expired ? '<span class="badge badge-danger">Expired</span>' : esc(shpWhen((ov.credential || {}).expires_at))}</div>` : ''}
      <div id="shp-check-out" class="s-d2c171">${s.shop ? `<span class="badge badge-success">Connected to ${esc(s.shop)}</span>` : ''}</div>
    </div>
    <div class="table-panel s-7effd2"${hide(has('pim', 'oms'))}>
      <h2 class="card-title">2. Stores, prices and what syncs</h2>
      <div class="s-f4e719" role="radiogroup" aria-label="Stock layout">
        <label class="s-aad788"><input type="radio" name="shp-layout" value="stores"${oneLayout ? '' : ' checked'}> Store to store</label>
        <label class="s-aad788"><input type="radio" name="shp-layout" value="one"${oneLayout ? ' checked' : ''}> One location</label>
      </div>
      <div id="shp-layout-stores"${hide(!oneLayout)}>
      <table class="dash-table s-224989"><thead><tr><th>Shopify location</th><th>Store</th></tr></thead>
        <tbody>${locs.length ? locs.map(l => `<tr><td>${esc(l.name)}</td><td><select class="form-select" data-shp-loc="${esc(l.id)}">${storeOpts((s.locations || {})[l.id])}</select></td></tr>`).join('') : '<tr><td colspan="2" class="text-muted">Test the connection to list the shop\'s locations.</td></tr>'}</tbody></table>
      </div>
      <div id="shp-layout-one"${hide(oneLayout)}>
        <div class="form-group"><label class="form-label" for="shp-one-loc">Shopify location</label><select id="shp-one-loc" class="form-select">${locOpts(s.one_location)}</select></div>
        <div class="form-label">Stores added up</div>
        <div class="s-f4e719">${stores.map(st => `<label class="s-aad788"><input type="checkbox" data-shp-one-store="${esc(st.id)}"${oneStores.has(st.id) ? ' checked' : ''}> ${esc(st.name || st.id)}</label>`).join('') || '<span class="text-muted">No active stores.</span>'}</div>
      </div>
      <div class="s-1bd0c9">
        <div class="form-group"><label class="form-label" for="shp-buffer">Safety buffer (units kept back)</label><input id="shp-buffer" type="number" min="0" class="form-input s-465bfe" value="${esc(ov.inventory_buffer ?? 0)}"></div>
        <div class="form-group"><label class="form-label" for="shp-pricelist">Price list Shopify sells at</label><input id="shp-pricelist" class="form-input s-2acaf3" placeholder="blank = the item's sale price" value="${esc(s.price_list || '')}"></div>
      </div>
      <div class="s-f4e719">${tick('shp-sync-prices', 'Send prices', s.sync_prices !== false)}${tick('shp-sync-stock', 'Send stock', s.sync_stock !== false)}${has('oms') ? tick('shp-sync-orders', 'Take orders in', s.sync_orders !== false) : ''}</div>
      <div class="s-75816c"><button type="button" class="btn btn-primary" id="shp-save-settings">Save</button>
        <button type="button" class="btn btn-outline" id="shp-make-locs"${ov.credentials_set ? '' : ' disabled'}>Make Shopify locations</button></div>
      <div id="shp-loc-plan"></div>
    </div>
    <div class="table-panel s-7effd2">
      <h2 class="card-title">3. Webhooks</h2>
      <div class="s-0487b9">${esc(s.webhook_url || '')}</div>
      <div>${s.webhooks_registered_at ? `<span class="badge badge-success">Registered ${esc(s.webhooks_registered_at.slice(0, 16).replace('T', ' '))}</span> ` : ''}
        <button type="button" class="btn btn-outline" id="shp-webhooks"${ov.credentials_set ? '' : ' disabled'}>${s.webhooks_registered_at ? 'Register again' : 'Register'}</button></div>
    </div>
    <div class="table-panel s-7effd2"${hide(has('pim', 'oms'))}>
      <h2 class="card-title">4. Products, prices and stock</h2>
      <p class="text-muted s-90fbed">${ov.links} item(s) in ${ov.products} Shopify product(s). Edits made in Shopify are overwritten.</p>
      <div class="s-d3162f"${hide(has('pim'))}>
        <button type="button" class="btn btn-primary" id="shp-publish">Publish designs not on Shopify yet</button>
        <input id="shp-design" class="form-input s-2acaf3" placeholder="or a design / item code">
        <button type="button" class="btn btn-outline" id="shp-publish-one">Publish it</button>
      </div>
      <div class="s-b32917">
        <button type="button" class="btn btn-outline" id="shp-link">Link existing Shopify products (by SKU / barcode)</button>
        <button type="button" class="btn btn-outline" id="shp-prices">Send changed prices</button>
        <button type="button" class="btn btn-outline" id="shp-prices-all">Send all prices</button>
        <button type="button" class="btn btn-outline" id="shp-stock">Send changed stock</button>
        <button type="button" class="btn btn-outline" id="shp-stock-all">Send all stock</button>
        <button type="button" class="btn btn-outline" id="shp-mismatch">Stock mismatch report</button>
      </div>
      <div id="shp-out" class="s-d2c171"></div>
      <details class="s-d2c171"><summary class="s-3b6a3a">Linked items (${links.length})</summary>
        <div class="dash-table s-565fed"><table><thead><tr><th>Combination ID</th><th>Item</th><th>Design</th><th class="num">Price sent</th><th class="num">MRP sent</th><th>Stock sent</th></tr></thead>
          <tbody>${links.map(l => `<tr><td>${esc(l.sku)}</td><td>${esc(l.name)}</td><td>${esc(l.design)}</td><td class="num">${esc(l.last_price || '')}</td><td class="num">${esc(l.last_compare_at || '')}</td>
            <td>${esc(Object.values(l.last_stock || {}).join(' / '))}</td></tr>`).join('') || '<tr><td colspan="6" class="text-muted">Nothing linked yet.</td></tr>'}</tbody></table></div></details>
    </div>
    <div class="table-panel s-7effd2"${hide(has('oms'))}>
      <h2 class="card-title">5. Orders and payouts</h2>
      ${ov.channel_changes ? `<p class="text-muted s-90fbed"><b>${ov.channel_changes}</b> waiting in OMS → <b>Channel changes</b>.</p>` : ''}
      <button type="button" class="btn btn-outline" id="shp-pull">Pull orders now</button>
      <button type="button" class="btn btn-outline" id="shp-payouts">Bring in payouts now</button>
    </div>
    <div class="table-panel s-7effd2"${hide(has('crm'))}>
      <h2 class="card-title">6. Segments and coupon codes</h2>
      <div class="s-f4e719">${tick('shp-sync-codes', 'Send coupon codes', !!s.sync_codes)}</div>
      <div class="form-label">Segments sent</div>
      <div class="s-f4e719">${segs.map(g => `<label class="s-aad788"><input type="checkbox" data-shp-seg="${esc(g.id)}"${segOn.has(g.id) ? ' checked' : ''}> ${esc(g.name)}${segNote(g.id)}</label>`).join('') || '<span class="text-muted">No segments.</span>'}</div>
      <div class="s-75816c"><button type="button" class="btn btn-primary" id="shp-save-crm">Save</button>
        <button type="button" class="btn btn-outline" id="shp-segments"${ov.credentials_set ? '' : ' disabled'}>Send segments now</button>
        <button type="button" class="btn btn-outline" id="shp-codes"${ov.credentials_set ? '' : ' disabled'}>Send changed codes</button>
        <button type="button" class="btn btn-outline" id="shp-codes-all"${ov.credentials_set ? '' : ' disabled'}>Send all codes</button></div>
      <div id="shp-crm-out" class="s-d2c171"></div>
    </div>
    <div class="table-panel s-01b927">
      <h2 class="card-title">Recent runs</h2>
      <div class="dash-table"><table><thead><tr><th>When</th><th>What</th><th>Result</th><th class="num">Done</th><th class="num">Failed</th><th>Error</th></tr></thead>
        <tbody>${(ov.runs || []).map(r => `<tr><td>${esc(r.at)}</td><td>${esc(r.operation)}</td><td>${esc(r.status)}</td><td class="num">${r.processed}</td><td class="num">${r.failed}</td><td title="${esc(r.error)}">${esc((r.error || '').slice(0, 80))}</td></tr>`).join('') || '<tr><td colspan="6" class="text-muted">Nothing has run yet.</td></tr>'}</tbody></table></div>
    </div>`;
  await loadViewStyles('dashboards.css'); // the compact .dash-table
  const $ = (id) => root.querySelector(`#${id}`);
  const out = (html) => { $('shp-out').innerHTML = html; };
  const busy = async (btn, fn) => { btn.disabled = true; try { await fn(); } finally { btn.disabled = false; } };
  const again = () => renderShopifyPage(root, channel, from);

  $('shp-back').addEventListener('click', () => (from === 'oms' ? renderView('oms:settings') : window.openSetupDoctype('Channel')));
  $('shp-save-cred').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    // 381.2: the client ID is sent only when changed, so saving the shop
    // address alone keeps a fixed-token login as it is.
    const id = $('shp-client-id').value.trim();
    // 386.2: a module's own app, sent only when something was typed.
    const own = {};
    root.querySelectorAll('[data-shp-app]').forEach(el => {
      const m = el.dataset.shpApp, appID = el.value.trim(), secret = $(`shp-app-secret-${m}`).value;
      const changedID = appID === ((apps[m] || {}).client_id || '') ? '' : appID;
      if (changedID || secret) own[m] = { client_id: changedID, client_secret: secret };
    });
    const r = await call(`${base}/credentials`, { shop_domain: $('shp-domain').value, client_id: id === (ov.client_id || '') ? '' : id, client_secret: $('shp-client-secret').value, access_token: $('shp-token').value, webhook_secret: $('shp-secret').value, apps: own });
    if (r) { showToast('Saved. Test the connection next.', { variant: 'success' }); again(); }
  }));
  root.querySelectorAll('[data-shp-app-remove]').forEach(btn => btn.addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const m = btn.dataset.shpAppRemove;
    if (!await showCustomConfirm(`Remove the ${SHP_MODULES[m]} app? ${SHP_MODULES[m]} then uses the main app. Register the webhooks again after.`, 'Remove')) return;
    const r = await call(`${base}/credentials`, { apps: { [m]: { remove: true } } });
    if (r) { showToast('Removed.', { variant: 'success' }); again(); }
  })));
  // 49.8.5: Disconnect removes the token and cancels queued syncs; links and settings stay.
  $('shp-disconnect')?.addEventListener('click', (e) => busy(e.currentTarget, async () => {
    if (!await showCustomConfirm('Disconnect this shop? Its webhooks are removed at Shopify, the saved token is removed and queued syncs are cancelled; product links and settings stay.', 'Disconnect')) return;
    const r = await call('/api/v1/integrations/credentials/disconnect', { kind: 'channel', code: channel });
    if (r) { showToast(r.warning ? `Disconnected. ${r.warning}` : 'Disconnected.', { variant: r.warning ? 'warning' : 'success' }); again(); }
  }));
  $('shp-check').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const r = await call(`${base}/do/check`, {});
    if (!r) return;
    lastCheck = { channel, locations: r.locations || [] };
    const appErrors = (r.apps || []).filter(a => a.error);
    // 385.1: ERP prices are rupees; a shop in another currency would show them as its own. Warn, never block.
    const notINR = r.currency && r.currency !== 'INR';
    const warn = r.missing_scopes?.length || appErrors.length || notINR;
    showToast(warn ? 'Connected, but check the notes below.' : `Connected to ${r.shop}.`, { variant: warn ? 'warning' : 'success' });
    await again();
    // 386.2: one line per app when the modules use more than one.
    const appLines = (r.apps || []).length > 1 ? (r.apps || []).map(a => `<div class="${a.error ? 'login-error' : 'text-muted'} s-fe7b49">${esc((a.modules || []).map(m => SHP_MODULES[m] || m).join(' + '))}: ${esc(a.error || (a.missing_scopes?.length ? 'missing ' + a.missing_scopes.join(', ') : 'OK'))}</div>`).join('') : '';
    $('shp-check-out').innerHTML = `<span class="badge badge-success">Connected to ${esc(r.shop)} (${esc(r.domain)})</span> ${(r.locations || []).length} location(s)${r.currency ? ` · ${esc(r.currency)}` : ''}.
      ${notINR ? `<div class="login-error s-8a77e5" id="shp-currency-warn">Shop currency is <b>${esc(r.currency)}</b>, not INR: ERP prices would show as ${esc(r.currency)}. Change it in Shopify: Settings › General › Store defaults.</div>` : ''}
      ${appLines}
      ${r.missing_scopes?.length ? `<div class="login-error s-8a77e5">Missing access: <b>${esc(r.missing_scopes.join(', '))}</b>. In the Dev Dashboard: the app's Versions › Create a version with them, Release, then test again.</div>` : ''}
      ${r.payouts || !has('oms') ? '' : '<div class="text-muted s-fe7b49">Payouts: give the app read_shopify_payments_payouts to bring Shopify Payments payouts in.</div>'}`;
  }));
  root.querySelectorAll('input[name="shp-layout"]').forEach(r => r.addEventListener('change', () => {
    const one = r.value === 'one' && r.checked;
    $('shp-layout-stores').hidden = one;
    $('shp-layout-one').hidden = !one;
  }));
  $('shp-save-settings').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const locations = {};
    root.querySelectorAll('[data-shp-loc]').forEach(sel => { if (sel.value) locations[sel.dataset.shpLoc] = sel.value; });
    const layout = root.querySelector('input[name="shp-layout"]:checked')?.value || 'stores';
    const oneStoresPicked = [...root.querySelectorAll('[data-shp-one-store]:checked')].map(c => c.dataset.shpOneStore);
    const r = await call(`${base}/settings`, { locations, stock_layout: layout, one_location: $('shp-one-loc').value, one_stores: oneStoresPicked,
      price_list: $('shp-pricelist').value, inventory_buffer: Number($('shp-buffer').value) || 0,
      sync_products: true, sync_prices: $('shp-sync-prices').checked, sync_stock: $('shp-sync-stock').checked, sync_orders: $('shp-sync-orders') ? $('shp-sync-orders').checked : s.sync_orders !== false });
    if (r) { showToast('Saved.', { variant: 'success' }); again(); }
  }));
  // 407.2: the ERP makes and links the Shopify locations - the plan first
  // (the shop's room, what each store gets), then Make and link.
  $('shp-make-locs').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const layout = root.querySelector('input[name="shp-layout"]:checked')?.value || 'stores';
    const codes = layout === 'one' ? [...root.querySelectorAll('[data-shp-one-store]:checked')].map(c => c.dataset.shpOneStore) : [];
    const p = await call(`${base}/do/locations`, { layout, codes });
    if (!p) return;
    const rows = p.rows || [];
    const what = (r) => r.problem ? `<span class="badge badge-warning">Skipped</span> <span class="text-muted">${esc(r.problem)}</span>` : (r.reuse ? 'Link' : 'Make');
    const tickBox = (r) => (layout === 'one' || r.problem ? '' : `<input type="checkbox" data-shp-mk="${esc(r.stores[0])}" checked aria-label="${esc(r.stores[0])}">`);
    $('shp-loc-plan').innerHTML = `<p class="text-muted">Shopify plan: ${p.active} of ${p.limit} locations used · ${p.room} free</p>
      ${p.can_write || !p.to_make ? '' : '<div class="login-error">The Shopify app needs write_locations.</div>'}
      ${rows.length ? `<table class="dash-table s-224989"><thead><tr><th></th><th>Store</th><th>Shopify location</th><th></th></tr></thead>
        <tbody>${rows.map(r => `<tr><td>${tickBox(r)}</td><td>${esc(r.stores.join(', '))}</td><td>${esc(r.name)}</td><td>${what(r)}</td></tr>`).join('')}</tbody></table>
        <button type="button" class="btn btn-primary" id="shp-make-go">Make and link</button>`
        : `<p class="text-muted">${layout === 'one' ? 'The one location is linked.' : 'Every store has its Shopify location.'}</p>`}`;
    const go = $('shp-make-go');
    if (go) go.addEventListener('click', (ev) => busy(ev.currentTarget, async () => {
      const picked = layout === 'one' ? codes : [...root.querySelectorAll('[data-shp-mk]:checked')].map(c => c.dataset.shpMk);
      const r = await call(`${base}/do/locations`, { layout, codes: picked, make: true });
      if (!r) return;
      const done = (r.rows || []).filter(x => x.location);
      if (lastCheck && lastCheck.channel === channel) {
        done.forEach(x => { if (!(lastCheck.locations || []).some(l => l.id === x.location)) (lastCheck.locations = lastCheck.locations || []).push({ id: x.location, name: x.name }); });
      }
      showToast(`${done.length} Shopify location(s) linked${r.sent ? ` · ${r.sent} stock line(s) sent` : ''}.`, { variant: 'success' });
      if (r.stock_error) showToast(`Stock not sent: ${r.stock_error}`, { variant: 'warning' });
      again();
    }));
  }));
  $('shp-webhooks').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const r = await call(`${base}/do/webhooks`, {});
    if (r) { showToast(`Webhooks registered: ${(r.topics || []).length}.`, { variant: 'success' }); again(); }
  }));
  const publish = async (btn, codes) => busy(btn, async () => {
    out('<p class="text-muted">Publishing… (a big batch takes a minute)</p>');
    const r = await call(`${base}/do/publish`, { codes });
    if (!r) { out(''); return; }
    out(`<p>${r.products} product(s), ${r.variants} variant(s) sent${r.archived ? `, ${r.archived} archived` : ''}.${r.left ? ` <b>${r.left}</b> more to go - click again.` : ''}</p>
      ${(r.errors || []).length ? `<div class="login-error">${r.errors.map(esc).join('<br>')}</div>` : ''}`);
  });
  $('shp-publish').addEventListener('click', (e) => publish(e.currentTarget, []));
  $('shp-publish-one').addEventListener('click', (e) => { const c = $('shp-design').value.trim(); if (c) publish(e.currentTarget, [c]); });
  $('shp-link').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const r = await call(`${base}/do/link`, {});
    if (r) out(`<p>${r.linked} Shopify variant(s) linked by SKU or barcode; ${r.unmatched} not found in the ERP.</p>`);
  }));
  const send = (path, body, label) => (e) => busy(e.currentTarget, async () => {
    const r = await call(`${base}/do/${path}`, body);
    if (r) out(`<p>${label}: ${r.sent ?? r.processed ?? r.lines ?? 0}${r.failed ? ` (${r.failed} failed)` : ''}.</p>${r.job ? `<p>Shopify is applying ${r.job.variants} prices in one job.</p>` : ''}`);
  });
  $('shp-prices').addEventListener('click', send('prices', {}, 'Prices sent'));
  $('shp-prices-all').addEventListener('click', send('prices', { full: true }, 'Prices sent'));
  $('shp-stock').addEventListener('click', send('stock', { full: false, skus: [] }, 'Stock quantities sent'));
  $('shp-stock-all').addEventListener('click', send('stock', { full: true }, 'Stock quantities sent'));
  $('shp-pull').addEventListener('click', send('pull', {}, 'Orders taken in or updated'));
  $('shp-payouts').addEventListener('click', send('payouts', {}, 'Payout lines brought in'));
  // 412.1: segments and coupon codes.
  const crmOut = (html) => { $('shp-crm-out').innerHTML = html; };
  const crmErrors = (r) => ((r.errors || []).length ? `<div class="login-error">${r.errors.map(esc).join('<br>')}</div>` : '');
  $('shp-save-crm').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    const segments = [...root.querySelectorAll('[data-shp-seg]:checked')].map(c => c.dataset.shpSeg);
    const r = await call(`${base}/do/crm`, { sync_codes: $('shp-sync-codes').checked, segments });
    if (r) { showToast('Saved.', { variant: 'success' }); again(); }
  }));
  $('shp-segments').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    crmOut('<p class="text-muted">Sending segments…</p>');
    const r = await call(`${base}/do/segments`, {});
    if (!r) { crmOut(''); return; }
    crmOut(`<p>${r.segments} segment(s) sent · ${r.tagged} tagged · ${r.untagged} untagged · ${r.not_on_shopify} not on Shopify${r.removed ? ` · ${r.removed} removed` : ''}.</p>${crmErrors(r)}`);
  }));
  const codes = (full) => (e) => busy(e.currentTarget, async () => {
    crmOut('<p class="text-muted">Sending codes…</p>');
    const r = await call(`${base}/do/codes`, { full });
    if (!r) { crmOut(''); return; }
    crmOut(`<p>${r.sent} code(s) sent · ${r.switched_off} switched off · ${r.not_sent} not sent${r.failed ? ` · ${r.failed} failed` : ''}.</p>${crmErrors(r)}
      ${(r.not_sent_why || []).length ? `<div class="text-muted">${r.not_sent_why.map(esc).join('<br>')}</div>` : ''}`);
  });
  $('shp-codes').addEventListener('click', codes(false));
  $('shp-codes-all').addEventListener('click', codes(true));
  $('shp-mismatch').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    out('<p class="text-muted">Reading Shopify…</p>');
    const r = await call(`${base}/mismatch`);
    if (!r) { out(''); return; }
    const rows = r.rows || [];
    const storeName = (code) => (stores.find(s => s.id === code) || {}).name || code;
    out(rows.length ? `<div class="dash-table s-364e47"><table><thead><tr><th><input type="checkbox" id="shp-mm-all" aria-label="All"></th><th>Combination ID</th><th>Item</th><th>Store</th><th class="num">ERP sends</th><th class="num">Shopify shows</th></tr></thead>
      <tbody>${rows.map(m => `<tr><td><input type="checkbox" data-shp-mm="${esc(m.sku)}" aria-label="Send ${esc(m.sku)}"></td><td>${esc(m.sku)}</td><td>${esc(m.name)}</td><td>${esc(storeName(m.store))}</td><td class="num">${m.erp}</td><td class="num">${m.shopify}</td></tr>`).join('')}</tbody></table></div>
      <button type="button" class="btn btn-primary btn-sm s-8a77e5" id="shp-mm-send">Send now</button>`
      : '<p>Shopify shows what the ERP would send, everywhere.</p>');
    root.querySelector('#shp-mm-all')?.addEventListener('change', (ev) => root.querySelectorAll('[data-shp-mm]').forEach(c => { c.checked = ev.target.checked; }));
    root.querySelector('#shp-mm-send')?.addEventListener('click', async (ev) => {
      const skus = [...new Set([...root.querySelectorAll('[data-shp-mm]:checked')].map(c => c.dataset.shpMm))];
      if (!skus.length) { showToast('Tick the items to send.', { variant: 'info' }); return; }
      await busy(ev.currentTarget, async () => {
        const res = await call(`${base}/do/stock`, { skus });
        if (res) showToast(`Sent ${res.sent} quantity(ies).`, { variant: 'success' });
      });
    });
  }));
}
