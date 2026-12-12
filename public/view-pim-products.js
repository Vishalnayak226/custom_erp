// Ask 500: PIM's Products - every design received (its GRN posted), in the
// order it needs work.
//  - renderPIMProducts: PIM › Products (500.2) - the list with its stage,
//    search and pager; pim:products?design=X is one product's page (500.4):
//    Details (fields still to fill, filled once for the whole design),
//    Photos (the design's images and AI photo slots) and Publish.
//  - productHomeTiles: PIM Home - how many designs sit at each stage.
// Server side: engines/pim_products.go, internal/server/handlers_pim_products.go.

const QUERY = new URL(import.meta.url).search;
if (!document.getElementById('view-pim-products-css')) {
  const link = document.createElement('link');
  link.id = 'view-pim-products-css';
  link.rel = 'stylesheet';
  link.href = '/view-pim-products.css' + QUERY;
  document.head.appendChild(link);
}
const { txnListBar, txnWireListBar, TXN_LIST_PAGE } = await import('./txn-screen.js' + QUERY);

const esc = v => escapeHTMLText(v == null ? '' : String(v));
const API = '/api/v1/pim/products';
const STAGES = ['To fill', 'Photos', 'AI photos', 'Ready', 'Published'];
const TO_DO = 'To do';
const CORE_LABELS = { name: 'Name', barcode: 'Barcode', category: 'Category', hsn_code: 'HSN code', gst_rate: 'GST rate' };
const listState = { view: TO_DO, q: '', offset: 0 };

async function getJSON(url) {
  const res = await apiFetch(url);
  if (!res || !res.ok) return null;
  return res.json().catch(() => null);
}

function openProduct(design) {
  setViewQuery('pim:products', design ? `design=${encodeURIComponent(design)}` : '', !!design);
  return renderView('pim:products');
}

function stageBadge(stage) {
  return `<span class="pp-stage" data-stage="${esc(stage)}">${esc(stage)}</span>`;
}

export async function renderPIMProducts(container) {
  const design = viewQueryParam('pim:products', 'design');
  if (design) return renderProduct(container, design);
  const host = document.createElement('div');
  container.appendChild(host);
  await paintList(host);
}

// --- the list (500.2) ---------------------------------------------------------------

async function paintList(host) {
  const params = new URLSearchParams({ limit: String(TXN_LIST_PAGE), offset: String(listState.offset) });
  if (listState.view) params.set('stage', listState.view);
  if (listState.q) params.set('q', listState.q);
  const res = await apiFetch(`${API}?${params}`);
  if (!host.isConnected) return;
  if (!res || !res.ok) { host.innerHTML = ''; renderErrorPanel(host, 'Unable to load products.', () => paintList(host)); return; }
  const list = await res.json();
  const rows = list.rows || [];
  if (!rows.length && listState.offset > 0) { listState.offset = Math.max(0, listState.offset - TXN_LIST_PAGE); return paintList(host); }
  const counts = list.counts || {};
  const views = [[TO_DO, `To do · ${list.to_do || 0}`], ...STAGES.map(s => [s, `${s} · ${counts[s] || 0}`]), ['', 'All']];
  const page = { docs: rows, whole: false, total: list.total || 0, estimated: false };
  host.innerHTML = `<section class="table-panel pp-list">
    <div class="page-section-bar"><h2 class="txn-title">Products</h2><span class="txn-count">${esc(list.total || 0)}</span></div>
    ${txnListBar(listState, page, views, 'Search design or name')}
    ${rows.length ? `<div class="table-wrapper"><table class="pp-table"><thead><tr><th>Design</th><th>Name</th><th>Stage</th><th>Next</th><th>Combinations</th><th>Photos</th><th>AI</th></tr></thead><tbody>
      ${rows.map(r => `<tr data-pp-open="${esc(r.design)}" tabindex="0">
        <td><b>${esc(r.design)}</b></td><td>${esc(r.name)}</td><td>${stageBadge(r.stage)}</td><td>${esc(r.next)}</td>
        <td>${esc(r.items)}</td><td>${esc(r.photos)}</td><td>${r.ai_needed ? `${esc(r.ai_made)}/${esc(r.ai_needed)}` : '-'}</td></tr>`).join('')}
    </tbody></table></div>` : `<p class="pp-empty">${listState.q || listState.view ? 'Nothing here.' : 'No products yet. A design joins when its GRN is posted.'}</p>`}
  </section>`;
  txnWireListBar(host, listState, () => paintList(host));
  host.querySelectorAll('[data-pp-open]').forEach(tr => {
    tr.addEventListener('click', () => openProduct(tr.dataset.ppOpen));
    tr.addEventListener('keydown', e => { if (e.key === 'Enter') openProduct(tr.dataset.ppOpen); });
  });
}

// --- one product (500.4) ------------------------------------------------------------

async function renderProduct(container, design) {
  const res = await apiFetch(`${API}/${encodeURIComponent(design)}`);
  if (!res || !res.ok) {
    if (res && res.status === 404) { renderErrorPanel(container, `${design} is not on the Products list.`, () => openProduct('')); return; }
    renderErrorPanel(container, 'Unable to load this product.', () => renderView('pim:products'));
    return;
  }
  const p = await res.json();
  const page = document.createElement('div');
  page.className = 'pp-page';
  page.innerHTML = `<div class="page-section-bar"><div class="txn-titlebox">
      <button type="button" class="txn-crumb" data-pp-back>Products</button><span class="txn-crumb-sep" aria-hidden="true">›</span>
      <h2 class="txn-title">${esc(p.design)}${p.name ? ` · ${esc(p.name)}` : ''}</h2></div>
      <span class="pp-head-stage">${stageBadge(p.stage)} <span class="pp-next">${esc(p.next)}</span></span></div>`;
  container.appendChild(page);
  page.querySelector('[data-pp-back]').addEventListener('click', () => openProduct(''));

  const body = document.createElement('div');
  body.className = 'pp-body';
  page.appendChild(body);
  body.appendChild(detailsSection(p));
  // Photos: the design's own images, and each switched-on AI photo kind's slot (499.1)
  const images = await loadViewModule('/view-images.js' + QUERY);
  await images.attachRecordImages(body, 'ProductFamily', { code: p.design });
  body.appendChild(await publishSection(p));
}

function section(title, open = true) {
  const s = document.createElement('details');
  s.className = 'form-section';
  s.open = open;
  s.innerHTML = `<summary>${esc(title)}</summary><div class="pp-section-body"></div>`;
  return s;
}

function detailsSection(p) {
  const s = section('Details', (p.fields || []).length > 0);
  const host = s.querySelector('.pp-section-body');
  const items = p.product_items || [];
  const fields = p.fields || [];
  host.innerHTML = `${fields.length ? fields.map((f, i) => fieldRow(f, i, items.length)).join('') : '<p class="pp-done">All filled.</p>'}
    <div class="table-wrapper"><table class="pp-table"><thead><tr><th>Combination</th><th>Name</th><th>Complete</th><th>Missing</th></tr></thead><tbody>
      ${items.map(it => `<tr><td><button type="button" class="pp-link" data-pp-item="${esc(it.code)}">${esc(it.code)}</button></td><td>${esc(it.name)}</td>
        <td>${esc(Math.round(it.score || 0))}%</td><td>${esc((it.missing || []).map(m => CORE_LABELS[m] || m).join(', ') || '-')}</td></tr>`).join('')}
    </tbody></table></div>`;
  host.querySelectorAll('[data-pp-item]').forEach(b => b.addEventListener('click', () => openWorkbench(b.dataset.ppItem)));
  fields.forEach((f, i) => wireField(host.querySelector(`[data-pp-field="${i}"]`), f, p));
  return s;
}

function openWorkbench(item) {
  setViewQuery('pim:workbench', `item=${encodeURIComponent(item)}`, true);
  setActiveMenu('menu-pim-workbench');
  renderView('pim:workbench');
}

function fieldRow(f, i, total) {
  const label = CORE_LABELS[f.label] || f.label;
  const scope = f.items.length === total ? `All ${total}` : `${f.items.length} of ${total}`;
  let control;
  if (f.content) {
    control = `<div class="pp-content">
      <div class="pp-titles">${f.items.map(c => `<label class="pp-title-row"><span>${esc(c)}</span><input class="form-input" data-pc-title="${esc(c)}" placeholder="Title" aria-label="Title for ${esc(c)}"></label>`).join('')}</div>
      <label class="pp-lab">Short description<textarea class="form-input" data-pc="short_desc" rows="2"></textarea></label>
      <label class="pp-lab">Long description<textarea class="form-input" data-pc="long_desc" rows="4"></textarea></label>
      <label class="pp-lab">Tags<input class="form-input" data-pc="tags"></label>
      <div class="pp-actions"><button type="button" class="btn btn-outline btn-sm" data-pp-draft>Save draft</button><button type="button" class="btn btn-primary btn-sm" data-pp-submit>Send for approval</button></div>
    </div>`;
  } else if (f.attribute) {
    control = `<div class="pp-inline">${valueControl(f)}<button type="button" class="btn btn-primary btn-sm" data-pp-save>Save</button></div>`;
  } else {
    control = `<div class="pp-inline">${f.items.map(c => `<button type="button" class="btn btn-outline btn-sm" data-pp-item="${esc(c)}">${esc(c)}</button>`).join('')}</div>`;
  }
  return `<div class="pp-field" data-pp-field="${i}"><div class="pp-field-head"><b>${esc(label)}</b><span class="pp-scope">${esc(scope)}</span></div>${control}</div>`;
}

// The value box follows the attribute's type, as on the Workbench (146.5.11).
function valueControl(f) {
  const opts = String(f.options || '').split(',').map(x => x.trim()).filter(Boolean);
  if (f.type === 'Yes / No') return `<select class="form-select" data-pp-value aria-label="${esc(f.label)}"><option value="">-</option><option>Yes</option><option>No</option></select>`;
  if (opts.length) return `<select class="form-select" data-pp-value aria-label="${esc(f.label)}"${f.type === 'Multi-select' ? ` multiple size="${Math.min(4, opts.length)}"` : ''}>${f.type === 'Multi-select' ? '' : '<option value="">-</option>'}${opts.map(o => `<option>${esc(o)}</option>`).join('')}</select>`;
  if (f.type === 'Long text') return `<textarea class="form-input" rows="2" data-pp-value aria-label="${esc(f.label)}"></textarea>`;
  const type = f.type === 'Number' ? 'number' : f.type === 'Date' ? 'date' : f.type === 'URL' ? 'url' : 'text';
  return `<input class="form-input" type="${type}" data-pp-value aria-label="${esc(f.label)}">`;
}

function wireField(row, f, p) {
  if (!row) return;
  row.querySelectorAll('[data-pp-item]').forEach(b => b.addEventListener('click', () => openWorkbench(b.dataset.ppItem)));
  if (f.attribute) row.querySelector('[data-pp-save]').addEventListener('click', () => saveAttribute(row, f));
  if (f.content) wireContent(row, f, p);
}

// 500.1 D2: a design's value is written once to each combination that misses it.
async function saveAttribute(row, f) {
  const el = row.querySelector('[data-pp-value]');
  const value = (el.multiple ? [...el.selectedOptions].map(o => o.value).join(',') : el.value).trim();
  if (!value) { showToast(`Enter ${f.label} first.`, { variant: 'error' }); el.focus(); return; }
  const btn = row.querySelector('[data-pp-save]');
  btn.disabled = true;
  let held = 0;
  for (const item of f.items) {
    const id = `${item}::${f.attribute}`;
    const res = await apiFetch('/api/v1/doc/ProductAttributeValue', {
      method: 'POST',
      body: JSON.stringify({ id, code: id, item, attribute: f.attribute, value, locale: '', channel: '', status: 'Active' })
    });
    if (!res) { btn.disabled = false; return; }
    if (!res.ok) { await showApiError(res, `${f.label} could not be saved for ${item}.`); btn.disabled = false; return; }
    const data = await res.json().catch(() => ({}));
    if (data.held_fields) held++;
  }
  showToast(held ? `${f.label} sent for approval.` : `${f.label} saved.`, { variant: 'success' });
  renderView('pim:products');
}

// The content draft comes pre-filled from Content assist; a person reads it,
// then saves it or sends it for approval - nothing is written by itself.
// Descriptions and tags are the design's, one for every combination; each
// combination keeps its own title (two products may not share one: 26.4.2)
// and its own suggested SEO title, both from its own draft.
const SHARED = ['short_desc', 'long_desc', 'tags'];
async function wireContent(row, f, p) {
  const language = (f.label.match(/\(([^)]+)\)/) || [])[1] || 'en';
  const box = name => row.querySelector(`[data-pc="${name}"]`);
  const titleBox = item => row.querySelector(`[data-pc-title="${CSS.escape(item)}"]`);
  // Content already saved (a draft, or one sent back) is shown as saved; Content
  // assist only fills what nobody has written yet.
  const drafts = {}, saved = {};
  await Promise.all(f.items.map(async item => {
    [drafts[item], saved[item]] = await Promise.all([
      getJSON(`/api/v1/pim/content-assist/${encodeURIComponent(item)}?language=${encodeURIComponent(language)}&shape=standard`),
      getJSON(`/api/v1/doc/ProductContent/${encodeURIComponent(`${item}::${language}`)}`)
    ]);
  }));
  if (!row.isConnected) return;
  const first = drafts[f.items[0]], firstSaved = saved[f.items[0]];
  // The design's text, not the first combination's: its title in the draft becomes the design's name.
  const designText = s => (p.name && first && first.title ? String(s).split(first.title).join(p.name) : s);
  SHARED.forEach(k => {
    if (box(k).value) return;
    if (firstSaved && firstSaved[k]) box(k).value = firstSaved[k];
    else if (first && first[k]) box(k).value = designText(first[k]);
  });
  f.items.forEach(item => {
    const t = (saved[item] && saved[item].title) || (drafts[item] && drafts[item].title);
    if (t && !titleBox(item).value) titleBox(item).value = t;
  });
  const save = async submit => {
    const shared = {};
    SHARED.forEach(k => { shared[k] = box(k).value.trim(); });
    const empty = f.items.find(item => !titleBox(item).value.trim());
    if (empty) { showToast(`Title is required for ${empty}.`, { variant: 'error' }); titleBox(empty).focus(); return; }
    row.querySelectorAll('button').forEach(b => { b.disabled = true; });
    for (const item of f.items) {
      const id = `${item}::${language}`;
      const had = saved[item] || {};
      const payload = { ...shared, language, status: 'Draft', title: titleBox(item).value.trim(),
        seo_title: had.seo_title || (drafts[item] && drafts[item].seo_title) || '', owner: had.owner || '', sla_due_date: had.sla_due_date || '' };
      const res = await apiFetch('/api/v1/doc/ProductContent', { method: 'POST', body: JSON.stringify({ ...payload, id, code: id, product_id: item }) });
      if (!res || !res.ok) { if (res) await showApiError(res, `Content could not be saved for ${item}.`); row.querySelectorAll('button').forEach(b => { b.disabled = false; }); return; }
      if (!submit) continue;
      const sub = await apiFetch('/api/v1/approval/submit', { method: 'POST', body: JSON.stringify({ doctype: 'ProductContent', document_id: id }) });
      if (!sub || !sub.ok) { if (sub) await showApiError(sub, `Content could not be sent for approval for ${item}.`); row.querySelectorAll('button').forEach(b => { b.disabled = false; }); return; }
    }
    showToast(submit ? 'Content sent for approval.' : 'Content draft saved.', { variant: 'success' });
    renderView('pim:products');
  };
  row.querySelector('[data-pp-draft]').addEventListener('click', () => save(false));
  row.querySelector('[data-pp-submit]').addEventListener('click', () => save(true));
}

// --- publish (500.1 D5: by a click) ---------------------------------------------------

async function publishSection(p) {
  const s = section('Publish', p.stage === 'Ready' || p.stage === 'Published');
  const host = s.querySelector('.pp-section-body');
  const channels = (await getJSON('/api/v1/doc/Channel?limit=200')) || [];
  if (!channels.length) { host.innerHTML = '<p class="pp-empty">No channel set up.</p>'; return s; }
  host.innerHTML = `<div class="pp-inline"><select class="form-select" data-pp-channel aria-label="Channel">${channels.map(c => `<option value="${esc(c.code || c.id)}">${esc(c.name || c.code || c.id)}</option>`).join('')}</select>
    <button type="button" class="btn btn-primary btn-sm" data-pp-publish disabled>Publish</button></div><div class="pp-ready" role="status"></div>`;
  const select = host.querySelector('[data-pp-channel]');
  const btn = host.querySelector('[data-pp-publish]');
  const out = host.querySelector('.pp-ready');
  let ready = [];
  const check = async () => {
    const channel = select.value;
    btn.disabled = true;
    out.textContent = 'Checking…';
    const results = await Promise.all((p.product_items || []).map(async it => {
      const r = await getJSON(`/api/v1/pim/completeness/${encodeURIComponent(it.code)}?channel=${encodeURIComponent(channel)}`);
      return { code: it.code, readiness: r && r.publish_readiness };
    }));
    if (select.value !== channel || !s.isConnected) return;
    ready = results.filter(r => r.readiness && r.readiness.ready).map(r => r.code);
    const notReady = results.filter(r => !(r.readiness && r.readiness.ready));
    btn.disabled = !ready.length || p.stage !== 'Ready' && p.stage !== 'Published';
    btn.textContent = ready.length === results.length ? 'Publish' : `Publish ${ready.length} ready`;
    out.innerHTML = notReady.length
      ? `<ul class="pp-missing">${notReady.map(r => `<li><b>${esc(r.code)}</b> ${esc(r.readiness ? (r.readiness.missing_fields || []).map(m => CORE_LABELS[m] || m).join(', ') : 'not checked')}</li>`).join('')}</ul>`
      : '';
    if (p.stage !== 'Ready' && p.stage !== 'Published') out.insertAdjacentHTML('afterbegin', `<p class="pp-empty">${esc(p.next)} first.</p>`);
  };
  select.addEventListener('change', check);
  btn.addEventListener('click', async () => {
    btn.disabled = true;
    let queued = 0;
    for (const code of ready) {
      const res = await apiFetch('/api/v1/pim/publish', { method: 'POST', body: JSON.stringify({ item_code: code, channel: select.value }) });
      if (!res) break;
      if (!res.ok) { await showApiError(res, `${code} could not be published.`); break; }
      queued++;
    }
    if (queued) showToast(`${queued} sent to ${select.selectedOptions[0]?.textContent || select.value}.`, { variant: 'success' });
    renderView('pim:products');
  });
  check();
  return s;
}

// --- PIM Home --------------------------------------------------------------------

export async function productHomeTiles(grid) {
  const list = await getJSON(`${API}?limit=1`);
  if (!grid || !grid.isConnected || !list) return;
  const counts = list.counts || {};
  const tiles = [[TO_DO, list.to_do || 0], ...STAGES.map(s => [s, counts[s] || 0])];
  grid.insertAdjacentHTML('afterbegin', tiles.map(([stage, n]) =>
    `<button class="table-panel pim-dashboard-card s-d5a21b" data-pp-tile="${esc(stage)}"><div class="text-muted s-6cb285">${esc(stage === TO_DO ? 'Products to do' : stage)}</div><div class="s-de7088">${esc(n)}</div></button>`).join(''));
  grid.querySelectorAll('[data-pp-tile]').forEach(tile => tile.addEventListener('click', () => {
    listState.view = tile.dataset.ppTile;
    listState.offset = 0;
    setActiveMenu('menu-pim-products');
    openProduct('');
  }));
}
